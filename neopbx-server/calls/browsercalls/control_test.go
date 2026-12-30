//go:build browsercalls

package browsercalls

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/docker"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// control is the small HTTP API the specs use for what happens outside
// the browser: the phones of the farm, their audio checks, the engine's
// state, and breaking the browser's socket. Every step waits for its
// condition up to stepTimeout and answers 409 with what went wrong.
type control struct {
	pbx *calls.PBX
	// operator is the emergency operator's phone at the carrier: the
	// emergency sink rings it, so a spec checks an emergency call's audio
	// (#1883).
	operator *phonefarm.Phone
	console  *liveConsole
	db       *store.DB
	sec      *security.Service
	sb       *sandbox.Sandbox

	mu    sync.Mutex
	calls map[string]*phonefarm.Call
	n     int
	// joined holds the offline devices a spec registered; idle registers
	// only these of them again.
	joined map[string]bool
	// lossy stops the loss a phone's call makes (loss-start), by call.
	lossy map[string]func()
	// relay is the TURN relay's container once the relay run starts.
	relay string
	// restore puts Ada's removed browser device back.
	restore func()
}

// controlServer is the control API and where it listens.
type controlServer struct {
	url string
	c   *control
	mux http.Handler
}

const stepTimeout = 20 * time.Second

func startControl(t *testing.T, sb *sandbox.Sandbox, pbx *calls.PBX, live *liveConsole, db *store.DB, sec *security.Service) controlServer {
	t.Helper()
	c := &control{
		pbx:     pbx,
		console: live,
		db:      db,
		sec:     sec,
		sb:      sb,
		calls:   map[string]*phonefarm.Call{},
		joined:  map[string]bool{},
		lossy:   map[string]func(){},
	}
	if pbx.Carrier != nil {
		op, err := pbx.Carrier.RegisterPhone(pbx.Context(), pbx.Farm, emergencyOperator)
		if err != nil {
			t.Fatal(err)
		}
		c.operator = op
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /phones/{dev}/tone", c.tone)
	mux.HandleFunc("POST /phones/{dev}/dial", c.dial)
	mux.HandleFunc("POST /phones/{dev}/wait-call", c.waitCall)
	mux.HandleFunc("POST /calls/{call}/{action}", c.act)
	mux.HandleFunc("POST /sockets/drop", c.drop)
	mux.HandleFunc("POST /sockets/cut", c.cut)
	mux.HandleFunc("POST /server/restart", c.restart)
	mux.HandleFunc("GET /keeper", c.keeper)
	mux.HandleFunc("GET /calls/latest", c.latest)
	mux.HandleFunc("POST /relay/{action}", c.relayAction)
	mux.HandleFunc("GET /devices/{dev}/state", c.deviceState)
	mux.HandleFunc("POST /browser-device/remove", c.removeDevice)
	mux.HandleFunc("POST /browser-device/restore", c.restoreDevice)
	mux.HandleFunc("POST /emergency-service/call-back", c.callBack)
	mux.HandleFunc("POST /browser-address/{action}", c.blockBrowser)
	mux.HandleFunc("GET /outside-calls", c.outsideCalls)
	mux.HandleFunc("POST /idle", c.idle)
	mux.HandleFunc("POST /asterisk", c.cli)
	mux.HandleFunc("POST /phones/{dev}/register", c.register)
	mux.HandleFunc("POST /phones/{dev}/unregister", c.unregister)
	mux.HandleFunc("GET /own-calls/{ext}", c.ownCalls)
	mux.HandleFunc("POST /own-calls/{ext}/move", c.move)
	mux.HandleFunc("POST /own-calls/{ext}/open-door", c.openDoor)
	return controlServer{url: serveHTTP(t, mux, sb.IP), c: c, mux: mux}
}

// serveHTTP serves the handler on plain HTTP at the address.
func serveHTTP(t *testing.T, h http.Handler, ip string) string {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(ln) }()
	t.Cleanup(func() { _ = hs.Close() })
	return "http://" + ln.Addr().String()
}

type stepBody struct {
	Target  string  `json:"target"`
	Keys    string  `json:"keys"`
	Hz      float64 `json:"hz"`
	Held    bool    `json:"held"`
	Take    bool    `json:"take"`
	Seconds float64 `json:"seconds"`
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func body(r *http.Request) stepBody {
	var b stepBody
	_ = json.NewDecoder(r.Body).Decode(&b)
	return b
}

// isBrowser says whether a device is a browser's: it has no phone of the
// farm.
func isBrowser(dev string) bool {
	switch dev {
	case browserDevice, secondDevice, videoDevice, audioDevice:
		return true
	}
	return false
}

func (c *control) phone(dev string) (*phonefarm.Phone, error) {
	if dev == emergencyOperator && c.operator != nil {
		return c.operator, nil
	}
	for _, d := range c.pbx.Devices() {
		// The browsers' devices have no phone of the farm
		if d == dev && !isBrowser(d) {
			return c.pbx.Phone(dev), nil
		}
	}
	return nil, fmt.Errorf("no phone %q", dev)
}

// register registers an offline phone of the farm, unregister takes it
// away again, so it rings only in the spec that wants it.
func (c *control) register(w http.ResponseWriter, r *http.Request) {
	dev := r.PathValue("dev")
	ph, err := c.phone(dev)
	if err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	if err := ph.Register(ctx); err != nil {
		fail(w, err)
		return
	}
	if err := c.pbx.WaitOnline(ctx, dev); err != nil {
		fail(w, err)
		return
	}
	c.mu.Lock()
	c.joined[dev] = true
	c.mu.Unlock()
	answer(w, map[string]bool{"ok": true})
}

func (c *control) unregister(w http.ResponseWriter, r *http.Request) {
	dev := r.PathValue("dev")
	ph, err := c.phone(dev)
	if err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	if err := ph.Unregister(ctx); err != nil {
		fail(w, err)
		return
	}
	c.mu.Lock()
	delete(c.joined, dev)
	c.mu.Unlock()
	answer(w, map[string]bool{"ok": true})
}

// ownCalls answers the engine's live calls of an extension with the
// device each is on, as GET /api/me/calls has them (docs/own-devices.md).
func (c *control) ownCalls(w http.ResponseWriter, r *http.Request) {
	list, err := c.pbx.Engine().OwnCalls(r.Context(), engine.Person{{ExtensionID: r.PathValue("ext")}})
	if err != nil {
		fail(w, err)
		return
	}
	type row struct {
		ID       string `json:"id"`
		State    string `json:"state"`
		DeviceID string `json:"device_id"`
		Video    bool   `json:"video"`
		Door     string `json:"door"`
		Opens    bool   `json:"door_opens"`
	}
	out := []row{}
	for _, oc := range list {
		out = append(out, row{ID: oc.Call.ID, State: string(oc.Call.State), DeviceID: oc.DeviceID, Video: oc.Call.Video, Door: oc.DoorID, Opens: oc.DoorOpens})
	}
	answer(w, map[string]any{"calls": out})
}

// move moves the extension's answered call to a device, as POST
// /api/me/calls/{id}/move does.
func (c *control) move(w http.ResponseWriter, r *http.Request) {
	ext := r.PathValue("ext")
	list, err := c.pbx.Engine().OwnCalls(r.Context(), engine.Person{{ExtensionID: ext}})
	if err != nil {
		fail(w, err)
		return
	}
	for _, oc := range list {
		if !oc.Movable {
			continue
		}
		b := body(r)
		st, err := c.pbx.Engine().MoveCall(r.Context(), engine.MoveRequest{CallID: oc.Call.ID, ExtensionID: ext, DeviceID: b.Target, Take: b.Take})
		if err != nil {
			fail(w, err)
			return
		}
		answer(w, map[string]any{"call_id": st.CallID, "from_device_id": st.FromDeviceID, "to_device_id": st.ToDeviceID, "state": st.State, "take": st.Take})
		return
	}
	fail(w, errors.New("no call of the extension may move"))
}

// openDoor opens the door on the extension's call, as POST
// /api/calls/{id}/door/open does.
func (c *control) openDoor(w http.ResponseWriter, r *http.Request) {
	door, err := c.pbx.Engine().OpenDoor(r.Context(), body(r).Target, r.PathValue("ext"))
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]string{"door": door})
}

func (c *control) keep(call *phonefarm.Call) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	id := fmt.Sprintf("p%d", c.n)
	c.calls[id] = call
	return id
}

func (c *control) tone(w http.ResponseWriter, r *http.Request) {
	ph, err := c.phone(r.PathValue("dev"))
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]float64{"hz": ph.Tone()})
}

func (c *control) dial(w http.ResponseWriter, r *http.Request) {
	ph, err := c.phone(r.PathValue("dev"))
	if err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	call, err := ph.Dial(ctx, body(r).Target)
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]string{"call": c.keep(call)})
}

func (c *control) waitCall(w http.ResponseWriter, r *http.Request) {
	ph, err := c.phone(r.PathValue("dev"))
	if err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	call, err := ph.WaitCall(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	rem := call.Remote()
	answer(w, map[string]string{"call": c.keep(call), "from": rem.User, "name": rem.DisplayName})
}

func (c *control) act(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	call := c.calls[r.PathValue("call")]
	c.mu.Unlock()
	if call == nil {
		fail(w, errors.New("no such call"))
		return
	}
	b := body(r)
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	var err error
	switch r.PathValue("action") {
	case "ring":
		err = call.Ring(ctx)
	case "answer":
		err = call.Answer(ctx)
	case "hangup":
		err = call.Hangup(ctx)
	case "hold":
		err = call.Hold(ctx)
	case "resume":
		err = call.Resume(ctx)
	case "mute":
		call.Mute(true)
	case "unmute":
		call.Mute(false)
	case "dtmf":
		err = call.SendDTMF(ctx, b.Keys)
	case "dtmf-inband":
		err = call.SendDTMFInband(ctx, b.Keys)
	case "transfer":
		err = call.Transfer(ctx, b.Target)
	case "wait-ringing":
		err = call.WaitRinging(ctx)
	case "wait-answered":
		err = call.WaitAnswered(ctx)
	case "wait-ended":
		err = call.WaitEnded(ctx)
	case "offer-sdp":
		answer(w, map[string]string{"sdp": call.OfferSDP()})
		return
	case "wait-failed":
		var code int
		code, err = call.WaitFailed(ctx)
		if err == nil {
			answer(w, map[string]int{"status": code})
			return
		}
	case "wait-dtmf":
		err = call.WaitDTMF(ctx, b.Keys)
	case "wait-remote-hold":
		err = call.WaitRemoteHold(ctx, b.Held)
	case "hears":
		err = call.Hears(ctx, b.Hz)
	case "hears-only":
		err = call.HearsOnly(ctx, b.Hz)
	case "hears-silence":
		err = call.HearsSilence(ctx)
	case "hears-other":
		err = call.HearsOtherAudio(ctx)
	case "loss-start":
		c.startLoss(r.PathValue("call"), call)
	case "loss-stop":
		c.stopLoss(r.PathValue("call"))
	case "pause-rtp":
		call.PauseRTP(true)
	case "resume-rtp":
		call.PauseRTP(false)
	default:
		fail(w, fmt.Errorf("no action %q", r.PathValue("action")))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]bool{"ok": true})
}

func (c *control) drop(w http.ResponseWriter, r *http.Request) {
	p := c.console.proxy()
	if p == nil {
		fail(w, errors.New("the server restarts"))
		return
	}
	n := p.Open()
	p.DropAll()
	answer(w, map[string]int{"dropped": n})
}

// The loss a phone makes on purpose: of every lossEvery, it sends nothing
// for lossGap, so the browser misses 30 % of the far end's audio in short
// bursts, as on a congested link.
const (
	lossEvery = 200 * time.Millisecond
	lossGap   = 60 * time.Millisecond
)

// startLoss makes the phone's call drop its audio in bursts until
// stopLoss.
func (c *control) startLoss(id string, call *phonefarm.Call) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lossy[id] != nil {
		return
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		defer call.PauseRTP(false)
		t := time.NewTicker(lossEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				call.PauseRTP(true)
				time.Sleep(lossGap)
				call.PauseRTP(false)
			}
		}
	}()
	c.lossy[id] = func() { close(done); <-stopped }
}

func (c *control) stopLoss(id string) {
	c.mu.Lock()
	stop := c.lossy[id]
	delete(c.lossy, id)
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// cut breaks every web caller socket and refuses new ones for the seconds
// asked, as a network that is gone for a while. The audio does not use
// the socket and keeps its path.
func (c *control) cut(w http.ResponseWriter, r *http.Request) {
	d := time.Duration(body(r).Seconds * float64(time.Second))
	p := c.console.proxy()
	if p == nil {
		fail(w, errors.New("the server restarts"))
		return
	}
	answer(w, map[string]int{"dropped": p.RefuseFor(d)})
}

// latest answers the newest call of the browser's device as the console's
// call journal has it (GET /api/calls/{id}), with the quality summaries on
// its legs.
func (c *control) latest(w http.ResponseWriter, r *http.Request) {
	recs := c.pbx.Journal.All()
	for i := len(recs) - 1; i >= 0; i-- {
		mine := false
		for _, l := range recs[i].Legs {
			mine = mine || l.DeviceID == browserDevice
		}
		if !mine {
			continue
		}
		call, found, err := calling.GetCall(r.Context(), c.db, recs[i].ID)
		if err != nil || !found {
			fail(w, fmt.Errorf("call %s is not in the console's journal yet: %v", recs[i].ID, err))
			return
		}
		answer(w, call)
		return
	}
	fail(w, errors.New("no call of the browser yet"))
}

// relayAction pauses or resumes the TURN relay's container: a paused relay
// keeps its allocations but passes no packet, as a path that went away.
func (c *control) relayAction(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	id := c.relay
	c.mu.Unlock()
	if id == "" {
		fail(w, errors.New("no relay in this run"))
		return
	}
	var err error
	switch r.PathValue("action") {
	case "pause":
		err = c.sb.Docker.PauseContainer(r.Context(), id)
	case "resume":
		// Resuming a relay that runs is no error: every spec resumes it
		// when it ends.
		var ct docker.Container
		if ct, err = c.sb.Docker.InspectContainer(r.Context(), id); err == nil && ct.State.Status == "paused" {
			err = c.sb.Docker.UnpauseContainer(r.Context(), id)
		}
	default:
		err = fmt.Errorf("no relay action %q", r.PathValue("action"))
	}
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]bool{"ok": true})
}

// outsideCalls answers how many calls reached the carrier so far, emergency
// calls among them.
func (c *control) outsideCalls(w http.ResponseWriter, r *http.Request) {
	recs, err := c.pbx.Carrier.Records(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]int{"calls": len(recs)})
}

func (c *control) deviceState(w http.ResponseWriter, r *http.Request) {
	state, err := c.pbx.EndpointState(r.Context(), r.PathValue("dev"))
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]string{"state": state})
}

// blockBrowser blocks the address the browser's container calls from, as an
// admin does, or takes the block away.
func (c *control) blockBrowser(w http.ResponseWriter, r *http.Request) {
	address, _, _ := net.SplitHostPort(r.RemoteAddr)
	err := c.db.InTx(r.Context(), func(tx *store.Tx) error {
		if r.PathValue("action") != "block" {
			_, err := tx.Exec(r.Context(), `DELETE FROM security_addresses`)
			return err
		}
		_, err := security.CreateEntry(r.Context(), tx, time.Now(), security.NewEntry{Action: security.ActionBlock, Address: address, Source: security.SourceManual})
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	c.sec.Changed(r.Context())
	answer(w, map[string]string{"address": address})
}

// removeDevice takes Ada's browser device away, as when an administrator
// removes it or her extension goes to somebody else; restoreDevice puts it
// back for the next spec.
func (c *control) removeDevice(w http.ResponseWriter, r *http.Request) {
	dev, err := c.pbx.Directory.DeviceByResource(r.Context(), engine.EndpointPrefix+browserDevice)
	if err != nil {
		fail(w, err)
		return
	}
	putBack := c.console.devices.Remove(c.console.account)
	c.pbx.Directory.RemoveDevice(browserDevice)
	c.mu.Lock()
	c.restore = func() { putBack(); c.pbx.Directory.AddDevice(dev) }
	c.mu.Unlock()
	c.console.proxy().Drop(browserDevice)
	answer(w, map[string]bool{"ok": true})
}

func (c *control) restoreDevice(w http.ResponseWriter, _ *http.Request) {
	c.mu.Lock()
	restore := c.restore
	c.restore = nil
	c.mu.Unlock()
	if restore != nil {
		restore()
	}
	answer(w, map[string]bool{"ok": true})
}

// callBack calls Ada's outside number, as the emergency service does after
// her call.
func (c *control) callBack(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	if _, err := c.pbx.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Address, To: carriersim.AddressDID(0),
		From: "+493023125999", Tone: carriersim.EmergencyTone}); err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]float64{"hz": carriersim.EmergencyTone})
}

// idle hangs up every call a phone still has and waits until the engine
// and Asterisk hold nothing, so the next spec starts clean.
func (c *control) idle(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	c.mu.Lock()
	lossy := make([]string, 0, len(c.lossy))
	for id := range c.lossy {
		lossy = append(lossy, id)
	}
	c.mu.Unlock()
	for _, id := range lossy {
		c.stopLoss(id)
	}
	c.mu.Lock()
	open := make([]*phonefarm.Call, 0, len(c.calls))
	for id, call := range c.calls {
		open = append(open, call)
		delete(c.calls, id)
	}
	c.mu.Unlock()
	for _, call := range open {
		if call.State() != phonefarm.Ended {
			_ = call.Hangup(ctx)
		}
	}
	// The phones of the farm do not refresh their registrations (#8), and
	// a long run outlives the 300 seconds they ask for: register again.
	c.mu.Lock()
	joined := map[string]bool{}
	for d := range c.joined {
		joined[d] = true
	}
	c.mu.Unlock()
	for _, dev := range c.pbx.Devices() {
		if isBrowser(dev) || (dev == deskDevice && !joined[dev]) {
			continue
		}
		ph, err := c.phone(dev)
		if err != nil {
			fail(w, err)
			return
		}
		if err := ph.Register(ctx); err != nil {
			fail(w, fmt.Errorf("register %s again: %w", dev, err))
			return
		}
		if err := c.pbx.WaitOnline(ctx, dev); err != nil {
			fail(w, err)
			return
		}
	}
	// The emergency operator's phone at the carrier too: a run longer
	// than its registration left emergency calls without an operator
	if c.operator != nil {
		if err := c.operator.Register(ctx); err != nil {
			fail(w, fmt.Errorf("register the operator again: %w", err))
			return
		}
	}
	var last string
	for {
		if last = c.pbx.Leftovers(ctx); last == "" {
			answer(w, map[string]bool{"ok": true})
			return
		}
		select {
		case <-ctx.Done():
			fail(w, fmt.Errorf("left over: %s", last))
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// cli runs an Asterisk console command, for a spec that has to show
// Asterisk's view when it fails.
func (c *control) cli(w http.ResponseWriter, r *http.Request) {
	out, err := c.pbx.Asterisk.CLI(r.Context(), body(r).Target)
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]string{"output": out})
}

// restart stops the console as an update does, keeps it down for the
// seconds given and starts it again (#2356). It answers once the new
// console serves, with how many connections the SIP keeper held before.
func (c *control) restart(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	held, err := sipkeep.Status(ctx, c.console.keeper)
	cancel()
	if err != nil {
		fail(w, fmt.Errorf("the SIP keeper: %w", err))
		return
	}
	d := time.Duration(body(r).Seconds * float64(time.Second))
	if err := c.console.restart(d); err != nil {
		fail(w, err)
		return
	}
	answer(w, map[string]int{"held": held})
}

// keeper answers what the SIP keeper holds and how many connections to
// Asterisk it ended so far: a socket the browser renews must leave its
// connection to the keeper (4010, #2356).
func (c *control) keeper(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	held, err := sipkeep.Status(ctx, c.console.keeper)
	if err != nil {
		fail(w, fmt.Errorf("the SIP keeper: %w", err))
		return
	}
	answer(w, map[string]int64{"held": int64(held), "ended": c.console.keeperEnds.Load()})
}
