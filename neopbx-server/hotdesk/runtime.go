package hotdesk

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// KindCode is the destination kind of the dial code. Ref.ID is what was
// dialled after the code: an extension's number, or "".
const KindCode engine.DestinationKind = "hotdesk"

// The outcomes of a call to the dial code.
const (
	OutcomeLoggedIn  engine.Outcome = "hotdesk_logged_in"
	OutcomeLoggedOut engine.Outcome = "hotdesk_logged_out"
	OutcomeRefused   engine.Outcome = "hotdesk_refused"
)

// The audit actor of what phones and the server do by themselves.
var (
	phoneActor = auditlog.Actor{Via: auditlog.ViaSystem, Name: "phone"}
	autoActor  = auditlog.Actor{Via: auditlog.ViaSystem, Name: "automatic logout"}
)

// writes counts the writes from the engine that are not committed yet,
// so a test can wait for them (Wait). It is a counter under a lock, not a
// sync.WaitGroup: the engine starts writes while a test may be waiting,
// which a WaitGroup does not allow.
var writes = struct {
	mu   sync.Mutex
	cond *sync.Cond
	n    int
}{}

func init() { writes.cond = sync.NewCond(&writes.mu) }

func writeStarted() {
	writes.mu.Lock()
	writes.n++
	writes.mu.Unlock()
}

func writeDone() {
	writes.mu.Lock()
	writes.n--
	if writes.n == 0 {
		writes.cond.Broadcast()
	}
	writes.mu.Unlock()
}

// Wait returns once every login, logout and lockout a phone started is in
// the store.
func Wait() {
	writes.mu.Lock()
	for writes.n > 0 {
		writes.cond.Wait()
	}
	writes.mu.Unlock()
}

type directory struct {
	engine.Directory
	s *Store
}

// Directory wraps the engine's directory: a shared phone with someone
// logged in is a device of that person's extension, rings with it and
// calls as it; the dial code resolves to hot desking.
func (s *Store) Directory(inner engine.Directory) engine.Directory {
	return directory{Directory: inner, s: s}
}

func (d directory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if snap, err := d.s.load(ctx); err == nil && snap.code != "" && strings.HasPrefix(number, snap.code) {
		rest := number[len(snap.code):]
		if rest == "" || strings.Trim(rest, "0123456789") == "" {
			return engine.Destination{Kind: KindCode, ID: rest, Number: number}, nil
		}
	}
	return d.Directory.ResolveNumber(ctx, number)
}

func (d directory) DeviceByResource(ctx context.Context, resource string) (engine.Device, error) {
	dev, err := d.Directory.DeviceByResource(ctx, resource)
	if err != nil {
		return dev, err
	}
	if snap, err := d.s.load(ctx); err == nil {
		if st, ok := snap.devices[dev.ID]; ok && st.loggedIn != "" {
			dev.ExtensionID = st.loggedIn
		} else if ok && st.idleCalls == IdleEmergency {
			dev.Only = KindCode
		} else if ok {
			// Its home extension's person has a disabled account: others log in
			// at it all the same
			if home, err := d.Directory.Extension(ctx, dev.ExtensionID); err == nil && home.EmergencyOnly {
				dev.Only = KindCode
			}
		}
	}
	return dev, nil
}

func (d directory) Devices(ctx context.Context, extensionID string) ([]engine.Device, error) {
	list, err := d.Directory.Devices(ctx, extensionID)
	if err != nil {
		return list, err
	}
	snap, err := d.s.load(ctx)
	if err != nil || len(snap.devices) == 0 {
		return list, nil
	}
	out := make([]engine.Device, 0, len(list))
	for _, dev := range list {
		// A shared phone someone else is logged in at rings for them.
		if st, ok := snap.devices[dev.ID]; ok && st.loggedIn != "" && st.loggedIn != extensionID {
			continue
		}
		out = append(out, dev)
	}
	for id, st := range snap.devices {
		if st.loggedIn != extensionID || st.home == extensionID {
			continue
		}
		dev, err := d.Directory.DeviceByResource(ctx, engine.EndpointPrefix+id)
		if err != nil {
			continue
		}
		dev.ExtensionID = extensionID
		out = append(out, dev)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// LoggedIn says who is logged in at a device: "" for nobody, or when the
// device is no shared phone.
func (s *Store) LoggedIn(ctx context.Context, deviceID string) string {
	snap, _ := s.fresh(ctx)
	return snap.devices[deviceID].loggedIn
}

// Register adds the dial code's destination kind to the engine's
// registry; speak plays its prompts.
func (s *Store) Register(d *engine.Destinations, speak engine.Speaker) {
	d.Register(KindCode, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
		if c.HandedOn() {
			// Someone else put the call here (P147a).
			return engine.NotFromThisCall(), nil
		}
		if c.State() == engine.CallTalking || len(c.Legs()) != 1 || c.Caller().Device.ID == "" {
			// Not a phone's own call (a transfer, a call from outside).
			return nil, engine.ErrUnknown
		}
		return &loginApp{s: s, speak: speak, number: ref.ID}, nil
	}))
}

// loginApp is a phone's call to the dial code.
type loginApp struct {
	s      *Store
	speak  engine.Speaker
	number string

	device   string
	dept     string
	ext      engine.Extension
	step     string // "extension", "pin", "closing"
	digits   string
	tries    int
	playback asterisk.PlaybackID
	then     func()
}

func (a *loginApp) Name() string { return "hotdesk" }

func (a *loginApp) say(c *engine.Call, then func(), items ...engine.Say) {
	a.then, a.playback = then, ""
	if a.speak != nil {
		if media, err := a.speak(c, items...); err == nil && len(media) > 0 {
			if id, err := c.Play(c.Caller(), media...); err == nil {
				a.playback = id
				return
			}
		}
	}
	a.then = nil
	then()
}

func (a *loginApp) end(c *engine.Call, outcome engine.Outcome, key string) {
	a.step = "closing"
	a.say(c, func() { c.End(outcome, engine.EndedBySystem, asterisk.CauseNormal) }, engine.Say{Key: key})
}

func (a *loginApp) Enter(c *engine.Call) {
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	snap, _ := a.s.load(ctx)
	cancel()
	a.device = c.Caller().Device.ID
	st, ok := snap.devices[a.device]
	if !ok {
		a.end(c, OutcomeRefused, "phone.hotdesk_refused")
		return
	}
	a.dept = st.department
	switch {
	case a.number != "":
		a.forExtension(c, a.number)
	case st.loggedIn != "":
		a.s.phoneLogout(a.device, st.loggedIn, st.department, "phone")
		a.end(c, OutcomeLoggedOut, "phone.hotdesk_out")
	default:
		a.ask(c, "extension", "voicemail.enter_mailbox")
	}
}

func (a *loginApp) ask(c *engine.Call, step, key string) {
	a.step, a.digits = step, ""
	a.say(c, func() {}, engine.Say{Key: key})
	c.After("digits", 15*time.Second)
}

// forExtension checks that the extension may log in here and asks for
// its PIN.
func (a *loginApp) forExtension(c *engine.Call, number string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	dest, err := c.Directory().ResolveNumber(ctx, number)
	if err != nil || dest.Kind != engine.DestinationExtension {
		a.end(c, OutcomeRefused, "phone.hotdesk_refused")
		return
	}
	snap, _ := a.s.load(ctx)
	u := snap.users[dest.Extension.ID]
	if !u.allowed || u.pinHash == "" || dest.Extension.EmergencyOnly || (snap.multi && dest.Extension.DepartmentID != a.dept) {
		a.end(c, OutcomeRefused, "phone.hotdesk_refused")
		return
	}
	if u.lockedUntil.After(a.s.now()) {
		a.end(c, OutcomeRefused, "voicemail.wrong_pin")
		return
	}
	a.ext = dest.Extension
	a.ask(c, "pin", "voicemail.enter_pin")
}

func (a *loginApp) checkPIN(c *engine.Call) {
	c.Cancel("digits")
	pin := a.digits
	a.digits = ""
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	snap, _ := a.s.load(ctx)
	cancel()
	u := snap.users[a.ext.ID]
	a.s.mu.Lock()
	h := a.s.hasher
	a.s.mu.Unlock()
	if h != nil && !u.lockedUntil.After(a.s.now()) && h.Match(pinScope(a.ext.ID), pin, u.pinHash) {
		a.s.phoneLogin(a.device, a.ext.ID, a.dept)
		a.step = "closing"
		a.say(c, func() { c.End(OutcomeLoggedIn, engine.EndedBySystem, asterisk.CauseNormal) },
			engine.Say{Key: "phone.hotdesk_in", Digits: map[string]string{"extension": a.ext.Number}})
		return
	}
	locked := a.s.phoneFailure(a.ext.ID, a.dept)
	a.tries++
	if locked || a.tries >= 3 {
		a.end(c, OutcomeRefused, "voicemail.wrong_pin")
		return
	}
	a.say(c, func() { a.ask(c, "pin", "voicemail.enter_pin") }, engine.Say{Key: "voicemail.wrong_pin"})
}

func (a *loginApp) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	switch ev := ev.(type) {
	case asterisk.PlaybackFinished:
		if a.playback != "" && ev.Playback.ID == a.playback {
			a.playback = ""
			if then := a.then; then != nil {
				a.then = nil
				then()
			}
		}
	case asterisk.ChannelDTMF:
		if leg != c.Caller() || (a.step != "extension" && a.step != "pin") {
			return
		}
		if ev.Digit != "#" {
			if len(a.digits) < 16 {
				a.digits += ev.Digit
			}
			c.After("digits", 15*time.Second)
			return
		}
		a.entered(c)
	}
}

// entered takes the digits after # (or after the pause).
func (a *loginApp) entered(c *engine.Call) {
	switch a.step {
	case "extension":
		c.Cancel("digits")
		number := a.digits
		if number == "" {
			a.end(c, OutcomeRefused, "phone.hotdesk_refused")
			return
		}
		a.forExtension(c, number)
	case "pin":
		a.checkPIN(c)
	}
}

func (a *loginApp) Timer(c *engine.Call, name string) {
	if name != "digits" {
		return
	}
	if a.digits == "" {
		a.end(c, OutcomeRefused, "phone.hotdesk_refused")
		return
	}
	a.entered(c)
}

func (a *loginApp) Leave(c *engine.Call) {}

// phoneLogin logs an extension in at a shared phone for a phone's call:
// the engine sees it at once, the store gets it in the background.
func (s *Store) phoneLogin(deviceID, extensionID, dept string) {
	saved := s.hold(deviceID, extensionID)
	var moved int64
	s.background(saved, func(ctx context.Context, tx *store.Tx) error {
		dev, _ := parseID(deviceID)
		ext, _ := parseID(extensionID)
		var err error
		if moved, err = s.Login(ctx, tx, dev, ext); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hotdesk_users SET failures = 0, locked_until = NULL WHERE extension_id = ?`, ext); err != nil {
			return err
		}
		details := map[string]any{"device_id": deviceID, "extension_id": extensionID, "via": "phone"}
		if moved != 0 {
			details["moved_from_device_id"] = idText(moved)
		}
		return auditlog.Write(ctx, tx, phoneActor, auditlog.Entry{Action: "hotdesk.logged_in", TargetType: "device",
			TargetID: deviceID, DepartmentID: mustID(dept), Details: details})
	}, func() {
		if moved != 0 {
			// The phone they left goes back to nobody
			if d, err := GetDevice(context.Background(), s.db, moved); err == nil {
				s.Publish(d.DeviceID, "", d.DepartmentID, "roaming")
			}
		}
		s.Publish(deviceID, extensionID, dept, "phone")
	})
}

// hold has the engine see a login, or a logout for "", before it is written.
// What it returns runs with the change that has it in the store, or that says
// what the store has after an error.
func (s *Store) hold(deviceID, extensionID string) (saved func(change uint64)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes++
	n := s.writes
	s.pending[deviceID] = pendingLogin{extensionID: extensionID, write: n}
	return func(change uint64) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if p, ok := s.pending[deviceID]; ok && p.write == n {
			p.since = change
			s.pending[deviceID] = p
		}
	}
}

// phoneLogout logs a shared phone out for a phone's call.
func (s *Store) phoneLogout(deviceID, extensionID, dept, by string) {
	s.background(s.hold(deviceID, ""), func(ctx context.Context, tx *store.Tx) error {
		dev, _ := parseID(deviceID)
		if _, err := s.Logout(ctx, tx, dev); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, phoneActor, auditlog.Entry{Action: "hotdesk.logged_out", TargetType: "device",
			TargetID: deviceID, DepartmentID: mustID(dept), Details: map[string]any{"extension_id": extensionID, "via": by}})
	}, func() { s.Publish(deviceID, "", dept, by) })
}

// phoneFailure counts a wrong PIN; the MaxFailures-th in a row locks the
// extension out for LockoutTime. It reports whether it is locked now.
func (s *Store) phoneFailure(extensionID, dept string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	snap, _ := s.load(ctx)
	cancel()
	u := snap.users[extensionID]
	if !u.lockedUntil.IsZero() && !u.lockedUntil.After(s.now()) {
		// The lockout is over: the count starts again
		u.failures, u.lockedUntil = 0, time.Time{}
	}
	u.failures++
	locked := u.failures >= MaxFailures
	if locked {
		u.lockedUntil = s.now().Add(LockoutTime)
	}
	failures, until := u.failures, u.lockedUntil
	s.mu.Lock()
	s.writes++
	n := s.writes
	s.failed[extensionID] = pendingFailures{failures: failures, lockedUntil: until, write: n}
	s.mu.Unlock()
	saved := func(change uint64) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if p, ok := s.failed[extensionID]; ok && p.write == n {
			p.since = change
			s.failed[extensionID] = p
		}
	}
	s.background(saved, func(ctx context.Context, tx *store.Tx) error {
		ext, _ := parseID(extensionID)
		var lock any
		if locked {
			lock = store.TimeValue(until)
		}
		if _, err := tx.Exec(ctx, `UPDATE hotdesk_users SET failures = ?, locked_until = ? WHERE extension_id = ?`, failures, lock, ext); err != nil {
			return err
		}
		if !locked {
			return nil
		}
		return auditlog.Write(ctx, tx, phoneActor, auditlog.Entry{Action: "hotdesk.locked", TargetType: "extension",
			TargetID: extensionID, DepartmentID: mustID(dept), Details: map[string]any{"failures": failures}})
	}, nil)
	return locked
}

func mustID(v string) int64 {
	id, _ := parseID(v)
	return id
}

// background runs a write of the engine outside its loop, then saved with the
// change that has it, and tells the directory and Asterisk.
func (s *Store) background(saved func(change uint64), fn func(ctx context.Context, tx *store.Tx) error, after func()) {
	writeStarted()
	go func() {
		defer writeDone()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := s.db.InTx(ctx, func(tx *store.Tx) error { return fn(ctx, tx) })
		if err != nil {
			logging.Logf("hotdesk", "ERROR: a phone's hot desking change was not saved: %v", err)
		}
		saved(s.cache.Change())
		s.Changed()
		if err == nil && after != nil {
			after()
		}
	}()
}

// RunAutoLogout logs shared phones out at their logout time, every 30
// seconds, until ctx ends.
func (s *Store) RunAutoLogout(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		n, err := s.AutoLogout(ctx, s.now())
		if err != nil && ctx.Err() == nil {
			logging.Logf("hotdesk", "WARN: the automatic logout: %v", err)
		}
		if n > 0 {
			logging.Logf("hotdesk", "logged %d shared phones out at their logout time", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// AutoLogout logs out every shared phone whose logout time has come since
// its login, and returns how many. A phone whose logout fails holds up no
// other one; the error names each.
func (s *Store) AutoLogout(ctx context.Context, now time.Time) (int, error) {
	list, _, err := ListDevices(ctx, s.db, access.Scope{All: true}, 1_000_000, 0)
	if err != nil {
		return 0, err
	}
	n := 0
	var failed []error
	for _, d := range list {
		if ctx.Err() != nil {
			break
		}
		if d.ExtensionID == nil || d.LogoutTime == "" || d.LoggedInAt == nil {
			continue
		}
		loc := serverzone.Location()
		if dept, found, err := access.GetDepartment(ctx, s.db, mustID(d.DepartmentID)); err == nil && found && dept.TimeZone != "" {
			if l, err := time.LoadLocation(dept.TimeZone); err == nil {
				loc = l
			}
		}
		if !due(d.LogoutTime, d.LoggedInAt.Time, now, loc) {
			continue
		}
		dev := mustID(d.DeviceID)
		err := s.db.InTx(ctx, func(tx *store.Tx) error {
			ext, err := s.Logout(ctx, tx, dev)
			if err != nil || ext == 0 {
				return err
			}
			return auditlog.Write(ctx, tx, autoActor, auditlog.Entry{Action: "hotdesk.logged_out", TargetType: "device",
				TargetID: d.DeviceID, DepartmentID: mustID(d.DepartmentID),
				Details: map[string]any{"extension_id": idText(ext), "via": "automatic", "logout_time": d.LogoutTime}})
		})
		if err != nil {
			failed = append(failed, fmt.Errorf("shared phone %s: %w", d.DeviceID, err))
			continue
		}
		n++
		s.Publish(d.DeviceID, "", d.DepartmentID, "automatic")
	}
	if n > 0 {
		s.Changed()
	}
	return n, errors.Join(failed...)
}

// due reports whether the daily logout time hhmm (in loc) came after the
// login and by now.
func due(hhmm string, loggedIn, now time.Time, loc *time.Location) bool {
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		return false
	}
	n := now.In(loc)
	at := time.Date(n.Year(), n.Month(), n.Day(), t.Hour(), t.Minute(), 0, 0, loc)
	if at.After(n) {
		at = at.AddDate(0, 0, -1)
	}
	return loggedIn.Before(at)
}

// Part is the pbx.Part of hot desking: a shared phone someone is logged in
// at carries that person's caller ID and is one of the devices of their
// extension's hint. Presence's part gives it their message lamp and BLF
// scope. Add it after the parts of core calling and presence.
type Part struct{ s *Store }

var _ pbx.Part = Part{}

// Part returns the store's pbx.Part.
func (s *Store) Part() Part { return Part{s: s} }

// Fill moves the logged-in phones to their people.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	// Not an older reading: Asterisk would keep who was logged in before until
	// the next change. After an error the configuration is made again.
	if _, err := p.s.cache.Fresh(ctx); err != nil {
		return err
	}
	snap, err := p.s.load(ctx)
	if err != nil {
		return err
	}
	type person struct{ number, name string }
	people := map[string]person{}
	moved := map[string]string{} // device id -> extension number
	for id, st := range snap.devices {
		if st.loggedIn == "" {
			continue
		}
		pp, ok := people[st.loggedIn]
		if !ok {
			x, err := calling.GetExtension(ctx, p.s.db, mustID(st.loggedIn))
			if err != nil {
				continue
			}
			pp = person{number: x.Number, name: x.Name}
			people[st.loggedIn] = pp
		}
		moved[id] = pp.number
	}
	if len(moved) == 0 {
		return nil
	}
	cfg := &m.Asterisk
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		number, ok := moved[d.ID]
		if !ok {
			continue
		}
		for _, pp := range people {
			if pp.number == number {
				d.DisplayName = pp.name
			}
		}
		d.Extension = number
	}
	hints := cfg.Hints[:0]
	for _, h := range cfg.Hints {
		ids := h.DeviceIDs[:0:0]
		for _, id := range h.DeviceIDs {
			if _, isMoved := moved[id]; !isMoved {
				ids = append(ids, id)
			}
		}
		for id, number := range moved {
			if number == h.Extension {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		h.DeviceIDs = ids
		if len(ids) > 0 || h.CustomState {
			hints = append(hints, h)
		}
	}
	cfg.Hints = hints
	for i := range m.Devices {
		if st, ok := snap.devices[m.Devices[i].ID]; ok && st.loggedIn != "" {
			m.Devices[i].ExtensionID = st.loggedIn
		}
	}
	return nil
}
