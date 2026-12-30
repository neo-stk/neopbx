// Package sipws carries the web caller's SIP to Asterisk. The browser
// opens a secure WebSocket on the console's own origin, /ws/sip, with the
// subprotocol "sip" (RFC 7118); the server checks the session and the
// device and passes each message on to Asterisk's plain WebSocket
// transport on the loopback address, and Asterisk's messages back. Audio
// does not pass through here: it runs between the browser and Asterisk
// with ICE and DTLS-SRTP.
//
// The route POST /api/webcaller/credentials hands a signed-in person the
// SIP user and password of their own web device, which expire
// (CredentialTTL); POST /api/webcaller/quality takes the quality summary
// of a call from the person's own web or app device (quality.go). Devices is where they come from; core calling's store
// provides it, MemoryDevices stands in for tests.
//
// What the socket enforces:
//
//   - The upgrade comes from an allowed origin (the registry's check) with
//     the session cookie of an active account, not while signed in as
//     someone else, from an address the console's allow list takes.
//   - ?device= names a web device of that account, switched on, whose
//     credentials have not run out.
//   - One socket per device: a newer one closes the older (4000).
//   - Each message from the browser is at most MaxMessageBytes, at most
//     MessagesPerSecond on average (Burst at once), a SIP request of a
//     method a web caller uses or a response, and a request outside a
//     dialog names the device's own user in From and in its credentials.
//     A message that breaks a rule closes the socket (1008 or 1009).
//   - Every CheckEvery the session and the device are checked again; a
//     sign-out, a disabled account or a disabled device close the socket
//     (4401, 4403). An open socket keeps the session from going idle.
//   - A client that is gone for good leaves no call behind: the server
//     hangs up the calls the device placed or answered, emergency calls
//     aside (goneForGood, awayWait).
//   - A socket whose device is on an emergency call stays open over a
//     sign-out and over the end of its device (emergency.go).
//
// docs/web-caller.md describes the whole path.
package sipws

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ws"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// Path is the socket's address on the console's origin.
const Path = "/ws/sip"

// Subprotocol is the WebSocket subprotocol of SIP (RFC 7118).
const Subprotocol = "sip"

// The limits of a socket.
const (
	// MaxMessageBytes is the largest message the browser may send. An
	// INVITE from a browser with its SDP and ICE candidates is a few
	// kilobytes.
	MaxMessageBytes = 64 << 10
	// MaxUpstreamBytes is the largest message Asterisk may send.
	MaxUpstreamBytes = 1 << 20
	// MessagesPerSecond is how many messages the browser may send per
	// second on average, and Burst how many at once.
	MessagesPerSecond = 20
	Burst             = 60
	// DefaultCheckEvery is how often an open socket's session and device
	// are checked again.
	DefaultCheckEvery = 5 * time.Second
	// dialTimeout is how long the connection to Asterisk may take.
	dialTimeout = 5 * time.Second
	// SilentAfter is how long a socket may carry nothing from its device
	// before Silent reports it. The phone app sends a keep-alive every 25
	// seconds (RFC 5626); a phone that froze the app (Android's cached app
	// freezer, a suspended iPhone app) keeps the socket open, and Asterisk
	// keeps its registration, but nothing reaches the app (#868).
	SilentAfter = 40 * time.Second
)

// The close codes the browser gets besides the standard ones. The web
// caller stops reconnecting on each of them.
const (
	// CloseReplaced: a newer socket of the same device took over.
	CloseReplaced = ws.CloseReplaced
	// CloseSignedOut: the session ended or the account was disabled.
	CloseSignedOut = 4401
	// CloseDeviceGone: the device was disabled.
	CloseDeviceGone = 4403
	// CloseDeviceRemoved: the device was removed.
	CloseDeviceRemoved = 4404
	// ClosePolicy: a message broke a rule (1008).
	ClosePolicy = 1008
	// CloseAsterisk: Asterisk closed its side or went away (1013, try
	// again later). The web caller reconnects.
	CloseAsterisk = 1013
	// CloseRestartHeld: the server restarts and the SIP keeper holds the
	// client's connection to Asterisk (4012). Sent only on a link through
	// the keeper; the apps reconnect at once and keep the phone ready
	// (#2311). Every other stop is going away (1001), a lost connection.
	CloseRestartHeld = 4012
)

// viaKeeper is how a socket reaches Asterisk when the SIP keeper holds its
// connection.
const viaKeeper = "attached to the SIP keeper"

// CloseComingBack is the close a client sends when it gives up a socket
// that stalled and opens a new one at once (4010, #2311): the server then
// leaves the connection to Asterisk to the SIP keeper, as at its own stop,
// instead of ending it.
const CloseComingBack = 4010

// CloseLeaving is the close a web caller sends when its page unloads with
// calls up (4014): a closed tab or window, or a reload.
const CloseLeaving = 4014

// How long the calls of a client that left wait for its device to come
// back before the server hangs them up. A page that said it leaves may be
// a reload. A bare 1001 says less: Firefox sends it for a page that stays,
// when a link or a redirect turns into a download, and a reverse proxy for
// every socket when it reloads (Caddy); such a page is back within
// seconds, and the web caller gives its calls 30.
const (
	leavingWait   = 5 * time.Second
	goingAwayWait = 30 * time.Second
)

// Sessions is the part of the sign-in service the socket uses.
type Sessions interface {
	SessionOfSocket(r *http.Request) (authn.SocketSession, string, bool)
	SocketSessionActive(ctx context.Context, ss authn.SocketSession) bool
	// EndingSessions are the sessions whose person signed out during an
	// emergency call, and EndSession ends one of them after it (ending.go).
	EndingSessions(ctx context.Context) ([]authn.EndingSession, error)
	EndSession(ctx context.Context, id int64) error
}

// Options configure the web caller's routes and socket.
type Options struct {
	// Devices holds the web devices; nil is an empty MemoryDevices.
	Devices Devices
	// Upstream is Asterisk's WebSocket transport, "ws://127.0.0.1:8088/ws".
	// Empty means the address of NEOPBX_ASTERISK_ARI_URL with path /ws.
	Upstream string
	// CheckEvery overrides DefaultCheckEvery, for tests.
	CheckEvery time.Duration
	// Sessions overrides the sign-in service, for tests.
	Sessions Sessions
	// Now is the clock of the rate limit; nil is time.Now.
	Now func() time.Time
	// Keeper is the SIP keeper's socket (package sipkeep); "" is
	// sipkeep.DefaultSocket. Without a keeper there the socket dials
	// Asterisk itself, and a server restart ends the browser's calls.
	Keeper string
	// MoveEvery overrides DefaultMoveEvery, for tests.
	MoveEvery time.Duration
}

// Proxy is the web caller's socket and route.
type Proxy struct {
	d        *kit.Deps
	devices  Devices
	sessions Sessions
	upstream string
	keeper   string
	every    time.Duration
	now      func() time.Time
	// started is when the proxy started: a keeper from before #2319 takes
	// the sockets of its first minute (legacyKeeperFirst)
	started time.Time
	// attachedTo is the keeper each device and owner is attached to, or
	// whose park still holds its connection, as far as this process knows:
	// a keeper from before #2319 cannot say what it holds, so a returning
	// device goes back to it while something can still be there (review
	// 107)
	keeperMu   sync.Mutex
	attachedTo map[string]keeperEntry
	metrics    *metrics.SIPSocketMetrics

	// The moves off old keepers (move.go): the ones that may still end
	// and the failed ones, by device and owner
	moveMu    sync.Mutex
	calls     MoveCalls
	moves     map[string]*keeperMove
	fails     map[string]moveFails
	moveEvery time.Duration
	// moveApart, moveCalm and registerWait override moveApart, the hour of
	// calm and engine.MoveWait for the REGISTER's answer, for tests
	moveApart    time.Duration
	moveCalm     time.Duration
	registerWait time.Duration
	// failsafeSeen is when a call was last seen in Asterisk's failsafe
	failsafeSeen time.Time

	mu   sync.Mutex
	open map[string]*link
	// deviceCalls ends the calls of a client that is gone for good; nil
	// leaves them to Asterisk's audio timeout
	deviceCalls DeviceCalls
	// emergencyOnly says of a client's address that its socket is there for
	// an emergency call alone (SetEmergencyOnly); nil for none
	emergencyOnly func(address string) bool
	// calledFrom is where the client of each device sent its last INVITE from
	// (Address)
	calledFrom map[string]calledFrom
	// away are the devices whose client left with 4014 or 1001 and is not
	// back yet, with the number of the socket it left
	away  map[string]int64
	nextN int64
	// kept are the devices whose socket stayed open for an emergency call
	// (emergency.go)
	kept map[string]keptDevice
	// noting are the devices whose last seen time is being saved (noteSeen)
	noting map[string]bool
	// leavingWait and goingAwayWait override the constants, for tests
	leavingWait   time.Duration
	goingAwayWait time.Duration
	// refuseUntil: until then every upgrade is refused (RefuseFor).
	refuseUntil time.Time
}

// link is one client socket and its connection to Asterisk.
type link struct {
	n       int64
	dev     Device
	browser *ws.Conn
	ast     *websocket.Conn
	recheck chan struct{}
	// heard is when the device last sent something, in p.now's nanoseconds.
	heard atomic.Int64
	// reason is why the link ended, for the metrics; the first one set wins.
	once   sync.Once
	reason string
	// serverClosed is set when the server closed the browser's socket: a
	// client's "coming back" (4010) in answer to that close does not keep
	// its connection to Asterisk (#2311)
	serverClosed atomic.Bool
	// keeper is the SIP keeper socket the link goes through ("" straight
	// to Asterisk), and owner the owner it attached as
	keeper string
	owner  string
	// address is where the client connects from
	address string
	// sip follows the SIP each way, for moves (move.go)
	sip sipState
	// fwd is held while a message is noted (sipState.saw) and while a
	// move decides (moveAway): moved is set under it, and no message of
	// the client goes to Asterisk after that. ending says the
	// server ends the Asterisk side itself; over that the link ended
	fwd    sync.Mutex
	moved  atomic.Bool
	ending atomic.Bool
	over   atomic.Bool
	keptState
}

// closeBrowser closes the browser's socket from the server's side.
func (l *link) closeBrowser(code int, reason string) {
	l.serverClosed.Store(true)
	l.browser.Close(code, reason)
}

func (l *link) setReason(reason string) {
	l.once.Do(func() { l.reason = reason })
}

// DeviceCalls is the part of the server's link to Asterisk that ends a device's
// calls, also the ones whose INVITE just went out, by its Call-ID
// (engine.HangUpDevice), has a device that is back checked, and knows the
// devices that stay for an emergency call.
type DeviceCalls interface {
	HangUpDevice(ctx context.Context, deviceID string, invites []string) (int, error)
	// HoldLost puts the calls of a page that went on hold until the next page
	// of the device takes them back (engine.HoldLost).
	HoldLost(ctx context.Context, deviceID string) (int, error)
	EndOtherCalls(ctx context.Context, deviceID string, invites []string) (int, error)
	EmergencyDevices(ctx context.Context) (map[string]engine.EmergencyDevice, error)
	KeptLogin(ctx context.Context, owner string) (pbx.KeptLogin, bool)
	// DeviceBack says that a device's socket is attached to Asterisk again, or
	// goes on after its line stood still.
	DeviceBack(deviceID string)
}

// EndCallsThrough sets how the calls of a client that is gone for good end.
func (p *Proxy) EndCallsThrough(calls DeviceCalls) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.deviceCalls = calls
}

// endCallsTimeout bounds the wait for the engine's hang-ups.
const endCallsTimeout = 5 * time.Second

// deviceBack says that a device can be reached again, so that Asterisk looks at
// once and not a minute later.
func (p *Proxy) deviceBack(deviceID string) {
	p.mu.Lock()
	calls := p.deviceCalls
	p.mu.Unlock()
	if calls != nil {
		calls.DeviceBack(deviceID)
	}
}

// goneForGood reports whether the server closed the socket with a code every
// client takes as final and ends its calls on: signed out, the device
// disabled or removed, a broken rule.
func (l *link) goneForGood() bool {
	switch l.reason {
	case "signed_out", "device", "rate", "refused_message", "too_big":
		return !l.browser.ServerStopping() && !l.moved.Load()
	}
	return false
}

// awayWait is how long the calls of a client that closed its own socket with
// code wait for its device; 0 leaves them alone. Everything but 4014 and
// 1001 is, or may be, a lost connection, whose calls go on: a socket that
// just dropped, one the client renews (4010), a server that stops, a move.
// An app's 1001 is one too.
func (p *Proxy) awayWait(code websocket.StatusCode, app bool) time.Duration {
	switch {
	case app:
		return 0
	case code == CloseLeaving:
		return p.leavingWait
	case code == websocket.StatusGoingAway:
		return p.goingAwayWait
	}
	return 0
}

// endCallsUnlessBack hangs up the device's calls after wait, unless a new
// socket of the device opened by then or the server stops.
func (p *Proxy) endCallsUnlessBack(deviceID string, l *link, wait time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.deviceCalls == nil || p.open[deviceID] != l || l.browser.ServerStopping() || l.moved.Load() {
		return
	}
	p.away[deviceID] = l.n
	time.AfterFunc(wait, func() {
		p.mu.Lock()
		gone := p.away[deviceID] == l.n
		if gone {
			delete(p.away, deviceID)
		}
		p.mu.Unlock()
		if gone && !l.browser.ServerStopping() {
			p.hangUp(deviceID, l)
		}
	})
}

// holdCalls puts the calls of a page that went on hold: after a reload the next
// page takes them back. The reader of the socket does not wait for it.
func (p *Proxy) holdCalls(deviceID string, l *link) {
	p.mu.Lock()
	calls, current := p.deviceCalls, p.open[deviceID] == l
	p.mu.Unlock()
	if calls == nil || !current {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), endCallsTimeout)
		defer cancel()
		if n, err := calls.HoldLost(ctx, deviceID); err != nil {
			logging.Logf("sipws", "WARN: device %s: its page went (#%d) and its calls could not be put on hold: %v", deviceID, l.n, err)
		} else if n > 0 {
			logging.Logf("sipws", "device %s: its page went (#%d); %d of its calls wait on hold", deviceID, l.n, n)
		}
	}()
}

// endCalls hangs up the calls of a client the server sent away for good.
func (p *Proxy) endCalls(deviceID string, l *link) {
	p.mu.Lock()
	current := p.open[deviceID] == l
	p.mu.Unlock()
	// A newer socket of the device may carry the call already
	if current {
		p.hangUp(deviceID, l)
	}
}

// hangUp ends what the device of a client that is gone placed or answered,
// but no emergency call. The client cannot: its page or its socket is gone,
// and Asterisk keeps a call whose transport closed until it heard no audio
// for 45 seconds (#1834).
func (p *Proxy) hangUp(deviceID string, l *link) {
	p.mu.Lock()
	calls := p.deviceCalls
	p.mu.Unlock()
	if calls == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), endCallsTimeout)
	defer cancel()
	n, err := calls.HangUpDevice(ctx, deviceID, l.sip.openINVITEs())
	if err != nil {
		logging.Logf("sipws", "WARN: device %s: its client is gone (#%d) and its calls could not be hung up; Asterisk ends them once it hears no audio: %v", deviceID, l.n, err)
	}
	if n > 0 {
		logging.Logf("sipws", "device %s: its client is gone (%s, #%d); hung up %d of its calls", deviceID, l.reason, l.n, n)
	}
}

// Register adds the credentials route and the socket. a is the sign-in
// service (nil on a server without a store: nothing is registered).
func Register(d *kit.Deps, a *authn.Service, o Options) *Proxy {
	p := &Proxy{d: d, devices: o.Devices, sessions: o.Sessions, upstream: o.Upstream, keeper: o.Keeper, every: o.CheckEvery, now: o.Now, open: map[string]*link{}, away: map[string]int64{}, moveEvery: o.MoveEvery, leavingWait: leavingWait, goingAwayWait: goingAwayWait}
	if p.keeper == "" {
		p.keeper = sipkeep.DefaultSocket
	}
	if p.devices == nil {
		p.devices = NewMemoryDevices(nil)
	}
	if p.sessions == nil && a != nil {
		p.sessions = a
	}
	if p.every <= 0 {
		p.every = DefaultCheckEvery
	}
	if p.now == nil {
		p.now = time.Now
	}
	p.started = p.now()
	if p.upstream == "" && d.Config != nil && d.Config.Asterisk && d.Config.ARIHost != "" {
		p.upstream = "ws://" + net.JoinHostPort(d.Config.ARIHost, strconv.Itoa(d.Config.ARIPort)) + "/ws"
	}
	if d.Metrics != nil {
		p.metrics = d.Metrics.SIPSockets()
	}
	if a == nil && o.Sessions == nil {
		return p
	}
	if a != nil {
		a.SetOnEmergency(p.onEmergency)
		d.Router.Post("/api/webcaller/credentials", p.credentials, d.RequireAuth, a.SessionOnly)
		d.Router.Post("/api/app/sip-credentials", p.credentials, d.RequireAuth)
		// Sessions, app sessions and API tokens: the phone apps send theirs too.
		if d.Store != nil {
			d.Router.Post(QualityPath, p.quality, d.RequireAuth)
		}
	}
	if d.Sockets != nil {
		d.Sockets.Handle(Path, p.socket)
	}
	return p
}

// Connected reports whether a browser holds the device's socket now. The
// web push notifier asks it: a device with an open socket rings in its
// tab, so its person needs no push.
func (p *Proxy) Connected(deviceID string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.open[deviceID]
	return ok
}

// Silent reports whether the device holds a socket that carried nothing
// from it for SilentAfter. The mobile push sends such a device a wake as
// well as ringing it over SIP: its app may be frozen.
func (p *Proxy) Silent(deviceID string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	l := p.open[deviceID]
	p.mu.Unlock()
	return l != nil && p.now().Sub(time.Unix(0, l.heard.Load())) > SilentAfter
}

// Drop closes the socket of a device at once, as when the device was
// removed (4404). It does nothing when the device has none, and leaves one
// that stays for an emergency call to the socket's checks (emergency.go).
func (p *Proxy) Drop(deviceID string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	l := p.open[deviceID]
	p.mu.Unlock()
	if l != nil && !p.keep(context.Background(), l.dev, l, keptRemoved) {
		l.setReason("device")
		l.closeBrowser(CloseDeviceRemoved, "the device was removed")
	}
}

// CheckNow asks every open socket to check its session and device at once,
// so a device that was switched off or removed closes without waiting for
// the periodic check.
func (p *Proxy) CheckNow() {
	if p == nil {
		return
	}
	p.mu.Lock()
	links := make([]*link, 0, len(p.open))
	for _, l := range p.open {
		links = append(links, l)
	}
	p.mu.Unlock()
	for _, l := range links {
		select {
		case l.recheck <- struct{}{}:
		default:
		}
	}
}

// Open is the number of open sockets.
func (p *Proxy) Open() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.open)
}

// DropAll ends every socket at once without a closing handshake, as a
// network that went away does. For the browser call tests.
func (p *Proxy) DropAll() {
	p.mu.Lock()
	links := make([]*link, 0, len(p.open))
	for _, l := range p.open {
		links = append(links, l)
	}
	p.mu.Unlock()
	for _, l := range links {
		l.setReason("server")
		l.browser.CloseNow()
	}
}

type appDevices interface {
	IssueApp(ctx context.Context, sess appsession.Session, audit func(*store.Tx, Credential) error) (Credential, error)
	AppDevice(ctx context.Context, sess appsession.Session, deviceID string) (Device, error)
}

func (p *Proxy) socketDevice(ctx context.Context, ss authn.SocketSession, id string) (Device, error) {
	if ss.App != nil {
		apps, ok := p.devices.(appDevices)
		if !ok {
			return Device{}, ErrNotYours
		}
		return apps.AppDevice(ctx, *ss.App, id)
	}
	return p.devices.Device(ctx, ss.AccountID, id)
}

// RefuseFor ends every socket at once and refuses new ones for d, as a
// network that is gone for a while. For the browser call tests: the web
// caller must keep its call and come back when the time is over.
func (p *Proxy) RefuseFor(d time.Duration) int {
	p.mu.Lock()
	p.refuseUntil = p.now().Add(d)
	p.mu.Unlock()
	n := p.Open()
	p.DropAll()
	return n
}

func (p *Proxy) refusing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.now().Before(p.refuseUntil)
}

type credentialsAnswer struct {
	DeviceID    string     `json:"device_id"`
	DeviceName  string     `json:"device_name"`
	ClientKind  string     `json:"client_kind"`
	Username    string     `json:"username"`
	Password    string     `json:"password"`
	Extension   string     `json:"extension"`
	DisplayName string     `json:"display_name"`
	Domain      string     `json:"domain"`
	SocketPath  string     `json:"socket_path"`
	ExpiresAt   httpx.Time `json:"expires_at"`
}

// credentials hands out the SIP credentials of the person's own web
// device. A new password is a change of state and writes an audit entry;
// handing out the current one again does not.
func (p *Proxy) credentials(w http.ResponseWriter, r *http.Request) {
	pr := authn.From(r)
	var c Credential
	var err error
	if r.URL.Path == "/api/app/sip-credentials" {
		if pr.App == nil {
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.token_not_allowed", "token_not_allowed")
			return
		}
		apps, ok := p.devices.(appDevices)
		if !ok {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.webcaller_no_extension", "no_extension")
			return
		}
		c, err = apps.IssueApp(r.Context(), *pr.App, func(tx *store.Tx, c Credential) error {
			if c.Created {
				if err := auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{
					Action: "device.client_added", TargetType: "device", TargetID: c.DeviceID, DepartmentID: c.DepartmentID,
					Details: map[string]any{"name": c.DeviceName, "client_kind": c.ClientKind},
				}); err != nil {
					return err
				}
			}
			return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{
				Action: "app_session.sip_credentials_issued", TargetType: "device", TargetID: c.DeviceID, DepartmentID: c.DepartmentID,
				Details: map[string]any{"expires_at": httpx.TimeOf(c.ExpiresAt)}})
		})
	} else {
		var in clientIn
		if !kit.BindOptional(w, r, &in) {
			return
		}
		client, ok := clientOf(r, in)
		if !ok {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.client_invalid", "client_invalid")
			return
		}
		// After a sign-out during an emergency call: only for that call's device
		ending := ""
		if pr.Session != nil {
			ending = pr.Session.EndingDevice
		}
		c, err = p.devices.Issue(r.Context(), pr.Account.ID, client, func(tx *store.Tx, device Credential) error {
			if ending != "" && device.DeviceID != ending {
				return ErrNotYours
			}
			var writer store.Querier = tx
			if tx == nil {
				if p.d.Store == nil {
					return nil
				}
				writer = p.d.Store
			}
			if device.Created && client.ID != "" {
				if err := auditlog.Write(r.Context(), writer, authn.Actor(r), auditlog.Entry{
					Action: "device.client_added", TargetType: "device", TargetID: device.DeviceID, DepartmentID: device.DepartmentID,
					Details: map[string]any{"name": device.DeviceName, "client_kind": device.ClientKind},
				}); err != nil {
					return err
				}
			}
			return auditlog.Write(r.Context(), writer, authn.Actor(r), auditlog.Entry{
				Action: "webcaller.credentials_issued", TargetType: "device", TargetID: device.DeviceID, DepartmentID: device.DepartmentID,
				Details: map[string]any{"expires_at": httpx.TimeOf(device.ExpiresAt)},
			})
		})
	}
	if err == nil && pr.Session != nil && pr.Session.EndingDevice != "" && c.DeviceID != pr.Session.EndingDevice {
		err = ErrNotYours
	}
	if errors.Is(err, ErrNoExtension) || errors.Is(err, ErrDisabled) {
		if kept, ok := p.keptCredential(r.Context(), pr); ok {
			c, err = kept, nil
		}
	}
	switch {
	case errors.Is(err, ErrLimit):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.device_limit", "device_limit")
		return
	case errors.Is(err, ErrNoExtension):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.webcaller_no_extension", "no_extension")
		return
	case errors.Is(err, ErrNotYours):
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.token_invalid", "token_invalid")
		return
	case errors.Is(err, ErrDisabled):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.webcaller_device_disabled", "device_disabled")
		return
	case err != nil:
		routeutil.Internal(w, r, "web caller credentials", err)
		return
	}
	host := kit.Host(r)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		host = "localhost"
	}
	kit.OK(w, r, credentialsAnswer{
		DeviceID: c.DeviceID, DeviceName: c.DeviceName, ClientKind: c.ClientKind, Username: c.Username, Password: c.Password, Extension: c.Extension,
		DisplayName: c.DisplayName, Domain: host, SocketPath: Path, ExpiresAt: httpx.TimeOf(c.ExpiresAt),
	})
}

// offersSIP reports whether the upgrade asks for the subprotocol sip.
func offersSIP(r *http.Request) bool {
	for _, v := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), Subprotocol) {
				return true
			}
		}
	}
	return false
}

func (p *Proxy) socket(u *ws.Upgrade) {
	if !u.CheckOrigin() {
		return
	}
	if p.refusing() {
		p.refuse(u, http.StatusServiceUnavailable, "unavailable")
		return
	}
	r := u.R
	if p.sessions == nil {
		p.refuse(u, http.StatusUnauthorized, "signed_out")
		return
	}
	ss, reason, ok := p.sessions.SessionOfSocket(r)
	if !ok {
		switch reason {
		case authn.SocketSignedOut:
			p.refuse(u, http.StatusUnauthorized, "signed_out")
		case authn.SocketUnavailable:
			p.refuse(u, http.StatusServiceUnavailable, "unavailable")
		default:
			p.refuse(u, http.StatusForbidden, "signed_out")
		}
		return
	}
	if !offersSIP(r) {
		p.refuse(u, http.StatusBadRequest, "device")
		return
	}
	deviceID := r.URL.Query().Get("device")
	if ss.Ending != "" && !p.mayReturn(r.Context(), ss, deviceID) {
		p.refuse(u, http.StatusUnauthorized, "signed_out")
		return
	}
	dev, err := p.socketDevice(r.Context(), ss, deviceID)
	why := keptNot
	if ss.Ending != "" {
		why = keptSignedOut
	}
	if errors.Is(err, ErrNotYours) || errors.Is(err, ErrDisabled) {
		if kept, ok := p.keptFor(r.Context(), deviceID, keeperOwner(ss)); ok {
			dev, why, err = kept, keptRemoved, nil
		}
	}
	switch {
	case errors.Is(err, ErrNotYours):
		p.refuse(u, http.StatusNotFound, "device")
		return
	case errors.Is(err, ErrDisabled):
		p.refuse(u, http.StatusForbidden, "device")
		return
	case errors.Is(err, ErrExpired):
		p.refuse(u, http.StatusUnauthorized, "device")
		return
	case err != nil:
		logging.Logf("sipws", "ERROR: check device %q: %v", deviceID, err)
		p.refuse(u, http.StatusServiceUnavailable, "unavailable")
		return
	}
	dialed := time.Now()
	ast, via, keeperSocket, moving, ok := p.dialAsterisk(r.Context(), dev.ID, keeperOwner(ss))
	took := time.Since(dialed)
	held := via == viaKeeper
	if !ok {
		p.refuse(u, http.StatusServiceUnavailable, "unavailable")
		return
	}
	ast.SetReadLimit(MaxUpstreamBytes)
	conn, ok := u.Accept(ws.AcceptOptions{Kind: "sip", Subject: "account:" + strconv.FormatInt(ss.AccountID, 10), MaxPayload: MaxMessageBytes, Subprotocols: []string{Subprotocol}})
	if !ok {
		_ = ast.CloseNow()
		return
	}
	defer conn.Wait()
	if held {
		conn.SetStopClose(CloseRestartHeld, "the server restarts; the phone system connection is held")
	}
	l := p.add(dev, conn, ast, keeperSocket, keeperOwner(ss), kit.ClientIP(r))
	l.kept.CompareAndSwap(keptNot, why)
	if keeperSocket != "" {
		p.rememberKeeper(dev.ID, keeperOwner(ss), keeperSocket, l.n)
	}
	if moving != nil {
		p.watchRegister(moving, dev.ID, l)
	}
	p.deviceBack(dev.ID)
	p.noteSeen(dev.ID)
	p.metrics.Opened()
	// The socket's number ties its lines together: how it reached Asterisk,
	// its first message each way, and how long its end took (#2311)
	logging.Logf("sipws", "device %s: socket open (#%d, %s in %s)", dev.ID, l.n, via, ms(took))
	p.run(l, ss, dev)
	p.remove(dev.ID, l)
	p.metrics.Closed(l.reason)
	logging.Logf("sipws", "device %s: socket closed (%s, #%d)%s", dev.ID, l.reason, l.n, endDetail(l.reason))
}

// seenTimeout bounds saving when a device was last seen.
const seenTimeout = 30 * time.Second

// noteSeen saves when the device was last seen beside its socket: a store that
// is slow to write holds up no registration and no call. A device that comes back
// while its last one still waits adds none, so a client that connects again and
// again leaves no queue.
func (p *Proxy) noteSeen(deviceID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.noting[deviceID] {
		return
	}
	if p.noting == nil {
		p.noting = map[string]bool{}
	}
	p.noting[deviceID] = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), seenTimeout)
		defer cancel()
		p.devices.Seen(ctx, deviceID)
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.noting, deviceID)
	}()
}

// endDetail says more about a reason in the log: a PC that went to sleep or
// lost its network, not an app that closed its socket (#2467).
func endDetail(reason string) string {
	if reason == "heartbeat" {
		return ": no answer to two pings"
	}
	return ""
}

// ms is a duration in whole milliseconds, for the log.
func ms(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) + " ms" }

// keeperOwner names the owner of a socket for the SIP keeper: the account
// and its sign-in session. The keeper hands a held connection only to an
// attach for the same device, account and session: after a sign-out, in
// another browser or for another account the device's dialogs stay where
// they are and the socket gets a new connection.
func keeperOwner(ss authn.SocketSession) string {
	if ss.App != nil {
		return strconv.FormatInt(ss.AccountID, 10) + ":app:" + ss.App.ID
	}
	return strconv.FormatInt(ss.AccountID, 10) + ":web:" + strconv.FormatInt(ss.SessionID, 10)
}

// keeperTimeout bounds the attach to the SIP keeper, a local socket: a
// keeper that does not answer must not hold up the direct dial.
const keeperTimeout = time.Second

// dialAsterisk opens the device's connection to Asterisk: through the SIP
// keeper when it runs, so the connection outlives a server restart and a
// reconnect takes the same one over (#2016), else straight to Asterisk's
// WebSocket transport.
//
// A moving device's socket that went to another keeper comes back as the
// move (move.go), whose REGISTER the server then waits for.
func (p *Proxy) dialAsterisk(ctx context.Context, deviceID, owner string) (*websocket.Conn, string, string, *keeperMove, bool) {
	keepers := p.keepers(ctx, deviceID, owner)
	// A device the server moves goes to another keeper than its old one,
	// unless a call went to its old contact meanwhile (move.go)
	m := p.moveOf(deviceID, owner)
	if m != nil && p.movesOn(ctx, deviceID) {
		keepers = movedOff(keepers, m.from)
	}
	for _, k := range keepers {
		kctx, cancel := context.WithTimeout(ctx, keeperTimeout)
		c, err := sipkeep.Dial(kctx, k.socket, deviceID, owner)
		cancel()
		if err != nil {
			logging.Logf("sipws", "WARN: device %s: the SIP keeper at %s does not answer: %v", deviceID, k.socket, err)
			continue
		}
		// A new connection goes to a draining keeper only while no newer one answers
		if k.state.Draining && !k.state.Holds {
			logging.Logf("sipws", "WARN: device %s: the newer SIP keeper does not answer; attached to the one an update drains", deviceID)
		}
		var moving *keeperMove
		if m != nil && p.moveAttached(m, k.socket) {
			moving = m
		}
		return c, viaKeeper, k.socket, moving, true
	}
	if len(keepers) > 0 {
		logging.Logf("sipws", "WARN: device %s: no SIP keeper answers, so a restart ends its calls", deviceID)
	}
	if p.upstream == "" {
		return nil, "", "", nil, false
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	ast, resp, err := websocket.Dial(dctx, p.upstream, &websocket.DialOptions{Subprotocols: []string{Subprotocol}})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		logging.Logf("sipws", "WARN: device %s: Asterisk's WebSocket transport does not answer: %v", deviceID, err)
		return nil, "", "", nil, false
	}
	if ast.Subprotocol() != Subprotocol {
		_ = ast.CloseNow()
		logging.Logf("sipws", "WARN: Asterisk's WebSocket transport did not take the subprotocol sip")
		return nil, "", "", nil, false
	}
	return ast, "connected to Asterisk", "", m, true
}

// legacyKeeperFirst is how long after the server's start a keeper from
// before #2319 takes every socket: the devices that come back after a
// restart, whose connections it may hold. A keeper parks a connection 30
// seconds from the old server's stop, so counted from this server's start
// that covers every parked connection, with a margin for a slow start. A
// device that comes back later lost its parked connection already.
const legacyKeeperFirst = time.Minute

// keeperEntry is the keeper a device's socket n went to; parkedUntil is
// zero while the socket is open, else when the keeper's park ends.
type keeperEntry struct {
	socket      string
	n           int64
	parkedUntil time.Time
}

// rememberKeeper notes the keeper the device's socket n was attached to.
func (p *Proxy) rememberKeeper(deviceID, owner, socket string, n int64) {
	p.keeperMu.Lock()
	defer p.keeperMu.Unlock()
	if p.attachedTo == nil {
		p.attachedTo = map[string]keeperEntry{}
	}
	p.attachedTo[deviceID+"\x00"+owner] = keeperEntry{socket: socket, n: n}
}

// keeperParked: socket n ended and its keeper parks the connection (the
// server stops, or the client comes back on a new socket): it may be
// there until the park ends.
func (p *Proxy) keeperParked(deviceID, owner string, n int64) {
	p.keeperMu.Lock()
	defer p.keeperMu.Unlock()
	k := deviceID + "\x00" + owner
	if e, ok := p.attachedTo[k]; ok && e.n == n {
		e.parkedUntil = p.now().Add(sipkeep.ParkFor)
		p.attachedTo[k] = e
	}
}

// keeperForget: socket n ended for good (the client left, or the keeper
// or Asterisk ended its side): nothing of the device is left there. A
// newer socket of the device keeps its own entry.
func (p *Proxy) keeperForget(deviceID, owner string, n int64) {
	p.keeperMu.Lock()
	defer p.keeperMu.Unlock()
	k := deviceID + "\x00" + owner
	if e, ok := p.attachedTo[k]; ok && e.n == n {
		delete(p.attachedTo, k)
	}
}

// keeperOf is the keeper socket that may hold the device's connection for
// owner, as far as this process knows: the one its socket is attached to,
// or whose park has not run out. "" for none.
func (p *Proxy) keeperOf(deviceID, owner string) string {
	p.keeperMu.Lock()
	defer p.keeperMu.Unlock()
	e, ok := p.attachedTo[deviceID+"\x00"+owner]
	if !ok || (!e.parkedUntil.IsZero() && !p.now().Before(e.parkedUntil)) {
		return ""
	}
	return e.socket
}

// keeper is a SIP keeper that answered, and what it said.
type keeper struct {
	socket string
	state  sipkeep.State
}

// keepers are the SIP keepers that answer, in the order a device's socket
// tries them (#2319): the one that holds the device's connection for this
// owner, so a call or registration stays where it is (a keeper from before
// #2319 cannot say: it counts as that in the server's first minute and for
// a device this process last attached to it); then those an update does
// not drain, newest first; then a draining one, which takes sockets while
// the newer keeper does not answer.
func (p *Proxy) keepers(ctx context.Context, deviceID, owner string) []keeper {
	var out []keeper
	for _, socket := range sipkeep.Sockets(p.keeper) {
		if _, err := os.Stat(socket); err != nil {
			continue
		}
		kctx, cancel := context.WithTimeout(ctx, keeperTimeout)
		st, err := sipkeep.StatusFor(kctx, socket, deviceID, owner)
		cancel()
		if err != nil {
			logging.Logf("sipws", "WARN: device %s: the SIP keeper at %s does not answer: %v", deviceID, socket, err)
			continue
		}
		// A keeper from before #2319 names no version and cannot say what it
		// holds. In the server's first minute, the reconnects after its
		// restart, it may hold the device's call, so it comes first; later
		// sockets go to the newer keeper, so it empties and an update
		// replaces it
		if st.Version == "" && (p.now().Sub(p.started) < legacyKeeperFirst || p.keeperOf(deviceID, owner) == socket) {
			st.Holds = true
		}
		out = append(out, keeper{socket, st})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].state, out[j].state
		if a.Holds != b.Holds {
			return a.Holds
		}
		if a.Draining != b.Draining {
			return !a.Draining
		}
		return a.Started.After(b.Started)
	})
	return out
}

func (p *Proxy) refuse(u *ws.Upgrade, status int, reason string) {
	p.metrics.Refused(reason)
	u.Refuse(status)
}

// add makes l the device's socket and closes the one it replaces.
func (p *Proxy) add(dev Device, browser *ws.Conn, ast *websocket.Conn, keeper, owner, address string) *link {
	deviceID := dev.ID
	p.mu.Lock()
	p.nextN++
	l := &link{n: p.nextN, dev: dev, browser: browser, ast: ast, recheck: make(chan struct{}, 1), keeper: keeper, owner: owner, address: address}
	l.heard.Store(p.now().UnixNano())
	old := p.open[deviceID]
	p.open[deviceID] = l
	delete(p.away, deviceID)
	p.mu.Unlock()
	if old != nil {
		old.setReason("replaced")
		old.closeBrowser(CloseReplaced, "replaced by a newer connection")
	}
	return l
}

func (p *Proxy) remove(deviceID string, l *link) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open[deviceID] == l {
		delete(p.open, deviceID)
	}
}

// run carries messages both ways until either side ends, a rule is
// broken, or a check fails.
func (p *Proxy) run(l *link, ss authn.SocketSession, dev Device) {
	ctx, cancel := context.WithCancel(l.browser.Context())
	defer cancel()
	// The reads from Asterisk have their own context: a read whose context
	// ends breaks the connection, and its close should be a clean one.
	actx, acancel := context.WithCancel(context.Background())
	defer acancel()
	var wg sync.WaitGroup
	wg.Add(3)
	// When the server stops, the Asterisk side goes first, as "going
	// away": the SIP keeper keeps it for the browser's reconnect, and no
	// message read from it is lost on a browser socket that is closing
	// (#2016).
	go func() {
		defer wg.Done()
		select {
		case <-l.browser.ServerDone():
		case <-ctx.Done():
		}
		if l.browser.ServerStopping() {
			l.ending.Store(true)
			_ = l.ast.Close(websocket.StatusGoingAway, "the server stops")
		}
	}()
	opened := p.now()
	// Asterisk to the browser
	go func() {
		defer wg.Done()
		defer cancel()
		first := true
		for {
			typ, data, err := l.ast.Read(actx)
			if err == nil && first {
				first = false
				logging.Logf("sipws", "device %s: socket #%d: first message from Asterisk after %s", dev.ID, l.n, ms(p.now().Sub(opened)))
			}
			if err != nil {
				switch {
				case l.ending.Load():
				case websocket.CloseStatus(err) == sipkeep.CloseReplaced:
					// A newer socket of the device took the keeper's
					// connection over: the same as a replacement here.
					l.setReason("replaced")
					l.closeBrowser(CloseReplaced, "replaced by a newer connection")
				default:
					l.setReason("asterisk")
					l.closeBrowser(CloseAsterisk, "the phone system closed the connection")
				}
				return
			}
			if hiddenWhileKept(l.kept.Load(), data) {
				continue
			}
			if p.forEmergencyOnly(l) {
				if hiddenWhileKept(keptRemoved, data) {
					continue
				}
				if p.ringsInVain(actx, dev.ID, data) {
					_ = l.ast.Write(actx, typ, refusal(data, "480 Temporarily Unavailable"))
					continue
				}
			}
			p.metrics.Message("to_browser", len(data))
			l.fwd.Lock()
			registered := l.sip.saw(data, false, p.now())
			l.fwd.Unlock()
			if !l.browser.SendWait(typ == websocket.MessageBinary, data) {
				return
			}
			// The client has the REGISTER's answer before the engine sends a
			// held call to the new contact
			if registered {
				p.moveRegistered(dev.ID, l)
			}
		}
	}()
	// The checks
	go func() {
		defer wg.Done()
		t := time.NewTicker(p.every)
		defer t.Stop()
		// end closes the socket for good, unless it stays for an emergency
		// call; it reports whether the checks go on
		end := func(why int32, reason string, code int, text string) bool {
			if p.keep(ctx, dev, l, why) {
				return true
			}
			l.setReason(reason)
			l.closeBrowser(code, text)
			return false
		}
		check := func() bool {
			if !p.sessions.SocketSessionActive(ctx, ss) {
				if ctx.Err() != nil {
					return false
				}
				if end(keptSignedOut, "signed_out", CloseSignedOut, "signed out") {
					return true
				}
				p.endSession(ss.SessionID)
				return false
			}
			_, err := p.socketDevice(ctx, ss, dev.ID)
			if errors.Is(err, ErrDisabled) {
				return end(keptRemoved, "device", CloseDeviceGone, "the device was disabled")
			} else if errors.Is(err, ErrNotYours) {
				// An app session's device goes with the session. When the
				// session ended after the check above, the device is gone
				// because of it: that is a sign-out, which the apps take as
				// final (#786)
				if !p.sessions.SocketSessionActive(ctx, ss) && ctx.Err() == nil {
					return end(keptSignedOut, "signed_out", CloseSignedOut, "signed out")
				}
				return end(keptRemoved, "device", CloseDeviceRemoved, "the device was removed")
			}
			if err == nil {
				// Not removed, or switched on again
				l.kept.Store(keptNot)
			}
			return true
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !check() {
					return
				}
			case <-l.recheck:
				if !check() {
					return
				}
			}
		}
	}()
	// The browser to Asterisk, here
	bucket := newBucket(p.now(), MessagesPerSecond, Burst)
	sent := false
	comingBack := false
	var away time.Duration
	leaving := false // its page went with calls up
	for {
		binary, data, err := l.browser.Read()
		if err == nil {
			l.heard.Store(p.now().UnixNano())
		}
		if err != nil {
			// Only a client's own close: never its answer to one of the server's
			comingBack = websocket.CloseStatus(err) == CloseComingBack && !l.serverClosed.Load()
			if !l.serverClosed.Load() {
				away = p.awayWait(websocket.CloseStatus(err), ss.App != nil)
				leaving = websocket.CloseStatus(err) == CloseLeaving && ss.App == nil
			}
			switch {
			case errors.Is(err, ws.ErrTooBig):
				l.setReason("too_big")
			case errors.Is(err, ws.ErrInvalidText):
				l.setReason("refused_message")
			case l.browser.HeartbeatLost():
				l.setReason("heartbeat")
			default:
				l.setReason("browser")
			}
			break
		}
		if !bucket.take(p.now()) {
			l.setReason("rate")
			l.closeBrowser(ClosePolicy, "too many messages")
			break
		}
		if err := checkFromBrowser(data, dev.Username); err != nil {
			l.setReason("refused_message")
			logging.Logf("sipws", "WARN: device %s sent %v; closing its socket", dev.ID, err)
			l.closeBrowser(ClosePolicy, "message refused")
			break
		}
		if l.refusesWhileKept(data) || p.forEmergencyOnly(l) && refusesWhileBlocked(data) {
			if !l.browser.SendWait(binary, refusal(data, "403 Forbidden")) {
				break
			}
			continue
		}
		p.metrics.Message("to_asterisk", len(data))
		typ := websocket.MessageText
		if binary {
			typ = websocket.MessageBinary
		}
		// Under the lock only the check and the note: once the message is
		// noted the socket is not idle, and a move leaves it alone
		l.fwd.Lock()
		if l.moved.Load() {
			// The move took the socket after its last check: a client that
			// knows 4013 sends this again on its new socket
			l.fwd.Unlock()
			break
		}
		l.sip.saw(data, true, p.now())
		l.fwd.Unlock()
		p.noteCall(dev.ID, l.address, data)
		wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
		err = l.ast.Write(wctx, typ, data)
		wcancel()
		if err != nil {
			if !l.moved.Load() {
				l.setReason("asterisk")
				l.closeBrowser(CloseAsterisk, "the phone system closed the connection")
			}
			break
		}
		if !sent {
			sent = true
			logging.Logf("sipws", "device %s: socket #%d: first message to Asterisk after %s", dev.ID, l.n, ms(p.now().Sub(opened)))
		}
		if l.sip.cameBack(p.now()) {
			logging.Logf("sipws", "device %s: socket #%d: its line stood still and goes on", dev.ID, l.n)
			p.deviceBack(dev.ID)
		}
	}
	l.ending.Store(true)
	l.over.Store(true)
	cancel()
	if l.goneForGood() {
		p.endCalls(dev.ID, l)
	} else if away > 0 {
		if leaving {
			p.holdCalls(dev.ID, l)
		}
		p.endCallsUnlessBack(dev.ID, l, away)
	}
	// Close waits for Asterisk's answer (at most five seconds); the reader
	// above takes it. When the server stops, the SIP keeper keeps the
	// Asterisk side for the browser's reconnect: a normal close would
	// tell it the browser left (#2016). A client that gave up a stalled
	// socket and opens a new one is coming back too (#2311).
	closing := time.Now()
	if l.browser.ServerStopping() || l.moved.Load() {
		_ = l.ast.Close(websocket.StatusGoingAway, "the server stops")
		p.keeperParked(dev.ID, keeperOwner(ss), l.n)
	} else if comingBack {
		_ = l.ast.Close(websocket.StatusGoingAway, "the client comes back on a new socket")
		p.keeperParked(dev.ID, keeperOwner(ss), l.n)
	} else {
		_ = l.ast.Close(websocket.StatusNormalClosure, "")
		p.keeperForget(dev.ID, keeperOwner(ss), l.n)
	}
	if d := time.Since(closing); d > time.Second {
		// The other side did not answer the close: the keeper's or
		// Asterisk's end of this socket was stuck
		logging.Logf("sipws", "WARN: device %s: socket #%d: the Asterisk side took %s to answer the close", dev.ID, l.n, ms(d))
	}
	acancel()
	wg.Wait()
	_ = l.ast.CloseNow()
}

// bucket is a token bucket: rate tokens per second, at most burst.
type bucket struct {
	tokens float64
	rate   float64
	burst  float64
	last   time.Time
}

func newBucket(now time.Time, rate, burst float64) *bucket {
	return &bucket{tokens: burst, rate: rate, burst: burst, last: now}
}

func (b *bucket) take(now time.Time) bool {
	if d := now.Sub(b.last).Seconds(); d > 0 {
		b.tokens = min(b.burst, b.tokens+d*b.rate)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
