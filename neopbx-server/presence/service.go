package presence

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Status is the status a person set (from the status part).
type Status struct {
	// State is StatusAvailable, StatusAway, StatusDND or the name of
	// another status, such as "lunch".
	State   string
	Message string
}

// The statuses presence treats in a special way. Every other status
// counts as away for phones.
const (
	StatusAvailable = "available"
	StatusAway      = "away"
	StatusDND       = "dnd"
)

// Statuses is where presence reads the statuses people set. The status
// part implements it and calls Service.StatusChanged after a change.
type Statuses interface {
	// Statuses returns the set statuses by extension id. An extension
	// without one is available.
	Statuses(ctx context.Context) (map[int64]Status, error)
}

// Mailboxes is where presence reads which extensions have a voicemail
// box. The voicemail part implements it, calls the link's Changed after a
// box was added or removed, and sets the counts with
// Service.SetMessages.
type Mailboxes interface {
	Mailboxes(ctx context.Context) (map[int64]bool, error)
}

// The line states of an extension.
const (
	LineOffline = "offline"
	LineIdle    = "idle"
	LineRinging = "ringing"
	LineCalling = "calling"
	LineInCall  = "in_call"
	LineOnHold  = "on_hold"
)

// Entry is the presence of one extension.
type Entry struct {
	ExtensionID    int64    `json:"extension_id,string"`
	Number         string   `json:"number"`
	Name           string   `json:"name"`
	DepartmentID   int64    `json:"department_id,string"`
	DepartmentName string   `json:"department_name"`
	Numbers        []Number `json:"numbers"`
	Status         string   `json:"status"`
	StatusMessage  string   `json:"status_message"`
	// Line is what the extension's devices do: LineOffline (no device
	// registered), LineIdle, LineRinging (a call rings there),
	// LineCalling (its own call rings elsewhere), LineInCall or
	// LineOnHold.
	Line string `json:"line"`
	// Ringing is set while a call rings at the extension, also during
	// another call.
	Ringing       bool `json:"ringing"`
	DevicesOnline int  `json:"devices_online"`
	// Calls is how many calls the extension is on or that ring there.
	Calls int `json:"-"`
	// Hidden is set for an extension hidden in the phonebook.
	Hidden bool `json:"-"`
	// ChangedAt is when the line or the status last changed, or when the
	// server started for an extension that has not changed since.
	ChangedAt httpx.Time `json:"changed_at"`
}

// Live is the entry as the live events and the call control API show it
// (extension.presence, docs/live-events.md).
func (e Entry) Live() live.Presence {
	return live.Presence{ID: strconv.FormatInt(e.ExtensionID, 10), Extension: e.Number, DepartmentID: strconv.FormatInt(e.DepartmentID, 10),
		State: liveState(e.Line), Ringing: e.Ringing, Status: e.Status, StatusMessage: e.StatusMessage,
		RegisteredDevices: e.DevicesOnline, Calls: e.Calls}
}

// liveState is a line in the words of the live events, which count an
// extension's own call as on_call from its first moment.
func liveState(line string) string {
	switch line {
	case LineRinging:
		return live.PresenceRinging
	case LineCalling, LineInCall:
		return live.PresenceOnCall
	case LineOnHold:
		return live.PresenceOnHold
	case LineIdle:
		return live.PresenceIdle
	}
	return live.PresenceOffline
}

// Link is what the service needs of the link to Asterisk; *pbx.Service
// has it.
type Link interface {
	Port() asterisk.Port
	OnlineDevices() map[string]bool
	// DevicesKnown is false for the moment after a connect in which
	// OnlineDevices does not know who is registered. An
	// asterisk.ContactsListed event follows.
	DevicesKnown() bool
	Changed()
}

// Options are what a Service is made of. DB is required.
type Options struct {
	DB  *store.DB
	Bus *events.Bus
	// Statuses and Mailboxes come from the status and voicemail parts;
	// nil means everyone is available and no device has a message lamp.
	Statuses  Statuses
	Mailboxes Mailboxes
	// LoggedIn says which extension a person is logged in with at a shared
	// phone (hot desking), "" for none: the phone then counts for that
	// extension. SetLoggedIn sets it later.
	LoggedIn func(ctx context.Context, deviceID string) string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Refresh is how often the service reads the store again to notice
	// changes of roles and memberships. Zero means 15 seconds.
	Refresh time.Duration
}

// Service follows the presence of every extension. Make one with New,
// give it the link with Attach and run it with Run.
type Service struct {
	o Options

	mu      sync.Mutex
	link    Link
	world   *World
	worldAt time.Time
	// stale is set by Invalidate: world is kept for what may wait for the
	// next step, but a pickup reads the store again first.
	stale bool
	// changes counts Invalidate, so a reading that began before a change
	// does not pass for one after it.
	changes int
	calls   map[string]engine.CallSnapshot
	last    map[int64]Entry
	pushed  map[string]string // extension number -> what Asterisk got
	resync  bool
	// unlisted is set until the states Asterisk kept from before are
	// listed and the stale ones removed (forget). Only push uses it.
	unlisted bool
	sig      string
	started  bool
	// onEntries gets every extension's presence after each step.
	onEntries func([]Entry)

	kick chan struct{}
	// grantsLoader replaces access.Load in tests.
	grantsLoader func(ctx context.Context, account int64) (*access.Grants, error)
	// since is when the service started; an entry that has not changed
	// since then says so in ChangedAt.
	since time.Time
}

// New returns a service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Refresh <= 0 {
		o.Refresh = 15 * time.Second
	}
	return &Service{o: o, calls: map[string]engine.CallSnapshot{}, last: map[int64]Entry{},
		pushed: map[string]string{}, kick: make(chan struct{}, 1), since: o.Now().UTC()}
}

// Attach gives the service the link to Asterisk.
func (s *Service) Attach(l Link) {
	s.mu.Lock()
	s.link = l
	s.resync = true
	s.mu.Unlock()
	s.poke()
}

// SetLoggedIn sets Options.LoggedIn. Call it before Run.
func (s *Service) SetLoggedIn(fn func(ctx context.Context, deviceID string) string) {
	s.o.LoggedIn = fn
}

// OnEntries has fn called with the presence of every extension whenever
// it is worked out: the bridges share it from there. Set it before Run; fn
// must not block or change the entries.
func (s *Service) OnEntries(fn func([]Entry)) { s.onEntries = fn }

func (s *Service) poke() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Invalidate makes the service read the store again: core calling calls
// it after every change of extensions and devices.
func (s *Service) Invalidate() {
	s.mu.Lock()
	s.worldAt, s.stale = time.Time{}, true
	s.changes++
	s.mu.Unlock()
	s.poke()
}

// StatusChanged tells the service that a status changed.
func (s *Service) StatusChanged() { s.poke() }

// Publish takes the call engine's live events (engine.Sink). It never
// blocks.
func (s *Service) Publish(ev engine.LiveEvent) {
	if ev.Call == nil {
		return
	}
	s.mu.Lock()
	if ev.Type == engine.LiveCallEnded || ev.Call.State == engine.CallEnded {
		delete(s.calls, ev.Call.ID)
	} else {
		s.calls[ev.Call.ID] = *ev.Call
	}
	s.mu.Unlock()
	s.poke()
}

// Observe takes the events of Asterisk (pbx.Options.Observe): a
// registration changes the line, a new connection sends everything again.
// The calls stay: the engine ends those that are gone after a new
// connection, and says nothing about those that go on. It never blocks.
func (s *Service) Observe(ev asterisk.Event) {
	switch ev.(type) {
	case asterisk.ConnectionRestored:
		s.mu.Lock()
		s.resync = true
		s.mu.Unlock()
		s.poke()
	case asterisk.EndpointStateChange, asterisk.ContactStatusChange, asterisk.ContactsListed:
		s.poke()
	}
}

// MayPickUp is the engine's pickup rule (engine.Pickup.Allowed) for one
// target: MayPickUpAll.
func (s *Service) MayPickUp(ctx context.Context, picker, target engine.Extension) bool {
	return s.MayPickUpAll(ctx, picker, []engine.Extension{target})[target.ID]
}

// MayPickUpAll is the engine's pickup rule (engine.Pickup.AllowedAll). The
// engine asks it beside its loop (#1053). It decides on the extensions
// and rules the service holds, read again first when a change of
// extensions or devices made them stale, and on the picker's grants as
// the store has them now, read once for all targets, so a role that lost
// call.control picks up nothing from that moment (#352).
func (s *Service) MayPickUpAll(ctx context.Context, picker engine.Extension, targets []engine.Extension) map[string]bool {
	out := map[string]bool{}
	s.mu.Lock()
	w, stale := s.world, s.stale
	s.mu.Unlock()
	if w == nil || stale {
		var err error
		if w, err = s.FreshWorld(ctx); err != nil {
			logging.Logf("presence", "WARN: read the store for a pickup: %v", err)
			return out
		}
	}
	p, err := strconv.ParseInt(picker.ID, 10, 64)
	if err != nil {
		return out
	}
	var grants *access.Grants
	loaded := false
	grantsOf := func(account int64) *access.Grants {
		if !loaded {
			loaded = true
			g, err := s.loadGrants(ctx, account)
			if err != nil {
				logging.Logf("presence", "WARN: read the grants of account %d for a pickup: %v", account, err)
			}
			grants = g
		}
		return grants
	}
	for _, target := range targets {
		t, err := strconv.ParseInt(target.ID, 10, 64)
		if err != nil {
			continue
		}
		out[target.ID] = w.mayPickUp(p, t, grantsOf)
	}
	return out
}

// loadGrants reads an account's grants; tests count the reads.
func (s *Service) loadGrants(ctx context.Context, account int64) (*access.Grants, error) {
	if s.grantsLoader != nil {
		return s.grantsLoader(ctx, account)
	}
	return access.Load(ctx, s.o.DB, account)
}

// worldMaxAge is how long World answers from its last reading. Changes
// of extensions, devices, memberships and multi-company mode empty it at
// once (Invalidate, events.TypeAccessChanged); changes of departments and
// roles show after this time.
const worldMaxAge = 5 * time.Second

// World returns a recent reading of the store.
func (s *Service) World(ctx context.Context) (*World, error) {
	s.mu.Lock()
	w, at := s.world, s.worldAt
	s.mu.Unlock()
	if w != nil && s.o.Now().Sub(at) < worldMaxAge {
		return w, nil
	}
	return s.FreshWorld(ctx)
}

// FreshWorld reads the store now, for a change that must be checked
// against the current state.
func (s *Service) FreshWorld(ctx context.Context) (*World, error) {
	s.mu.Lock()
	before := s.changes
	s.mu.Unlock()
	w, err := Load(ctx, s.o.DB)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.keepLocked(w, before)
	s.mu.Unlock()
	return w, nil
}

// keepLocked keeps a reading that began when changes was before. One that
// a change overtook never replaces a reading made after that change; without
// one it is kept as stale, and the next question reads again.
func (s *Service) keepLocked(w *World, before int) {
	if s.changes == before {
		s.world, s.worldAt, s.stale = w, s.o.Now(), false
	} else if s.world == nil || s.stale {
		s.world = w
	}
}

// ErrNoExtension is returned for an extension that does not exist.
var ErrNoExtension = errors.New("presence: no such extension")

// SetMessages sets the counts of an extension's mailbox: its devices'
// message lamps light while new is above 0. Without Asterisk it does
// nothing.
func (s *Service) SetMessages(ctx context.Context, extensionID int64, newMessages, oldMessages int) error {
	w, err := s.World(ctx)
	if err != nil {
		return err
	}
	x, ok := w.Extensions[extensionID]
	if !ok {
		return ErrNoExtension
	}
	port := s.port()
	if port == nil {
		return nil
	}
	return port.SetMailbox(ctx, Mailbox(x.Number), asterisk.MailboxState{New: newMessages, Old: oldMessages})
}

func (s *Service) port() asterisk.Port {
	s.mu.Lock()
	l := s.link
	s.mu.Unlock()
	if l == nil {
		return nil
	}
	return l.Port()
}

// Run follows changes until ctx ends: it works out every extension's
// presence, publishes what changed as live events (extension.presence) and
// sets the custom state and presence in Asterisk.
func (s *Service) Run(ctx context.Context) error {
	tick := time.NewTicker(s.o.Refresh)
	defer tick.Stop()
	// A move between companies reads the store again at once (#766)
	var moved <-chan events.Event
	if s.o.Bus != nil {
		sub := s.o.Bus.Subscribe(events.TypeAccessChanged)
		defer s.o.Bus.Unsubscribe(sub)
		moved = sub.Ch
	}
	// Asterisk gets the states beside this loop: after a new connection they
	// are two requests for every extension, and the live events and the
	// call flows' answers must not wait for those.
	type job struct {
		entries []Entry
		all     bool
	}
	jobs, done := make(chan job, 1), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case j := <-jobs:
				s.push(ctx, j.entries, j.all)
			}
		}
	}()
	defer func() { <-done }()
	step := func() {
		entries, all, ok := s.work(ctx)
		if !ok {
			return
		}
		// Only the newest entries matter, but everything asked for stays so
		select {
		case waiting := <-jobs:
			all = all || waiting.all
		default:
		}
		jobs <- job{entries, all}
	}
	step()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.kick:
		case <-moved:
			s.refresh(ctx)
		case <-tick.C:
			s.refresh(ctx)
		}
		step()
	}
}

// refresh reads the store again and tells the link when the subscribe
// scopes changed (a role or membership changed who sees whom).
func (s *Service) refresh(ctx context.Context) {
	s.mu.Lock()
	before := s.changes
	s.mu.Unlock()
	w, err := Load(ctx, s.o.DB)
	if err != nil {
		logging.Logf("presence", "WARN: read the store: %v", err)
		return
	}
	sig := signature(w)
	s.mu.Lock()
	s.keepLocked(w, before)
	changed := s.sig != "" && s.sig != sig
	s.sig = sig
	l := s.link
	s.mu.Unlock()
	if changed && l != nil {
		l.Changed()
	}
}

// step works out the presence and sends what changed, also to Asterisk.
func (s *Service) step(ctx context.Context) {
	if entries, all, ok := s.work(ctx); ok {
		s.push(ctx, entries, all)
	}
}

// work works out the presence and publishes what changed. It answers what
// push needs: the entries, and whether Asterisk gets all of them.
func (s *Service) work(ctx context.Context) (entries []Entry, all, ok bool) {
	s.mu.Lock()
	l := s.link
	s.mu.Unlock()
	if l != nil && !l.DevicesKnown() {
		// Everybody would go offline for a moment (#3064)
		return nil, false, false
	}
	w, entries, err := s.read(ctx)
	if err != nil {
		logging.Logf("presence", "WARN: work out presence: %v", err)
		return nil, false, false
	}
	s.mu.Lock()
	if s.sig == "" && s.world != nil {
		s.sig = signature(s.world)
	}
	resync := s.resync
	s.resync = false
	first := !s.started
	s.started = true
	var changed []Entry
	now := httpx.Time{Time: s.o.Now().UTC()}
	seen := map[int64]bool{}
	for _, e := range entries {
		seen[e.ExtensionID] = true
		old, ok := s.last[e.ExtensionID]
		if ok && old.Line == e.Line && old.Status == e.Status && old.StatusMessage == e.StatusMessage &&
			old.Ringing == e.Ringing && old.DevicesOnline == e.DevicesOnline && old.Calls == e.Calls && old.Number == e.Number &&
			old.Name == e.Name && old.DepartmentID == e.DepartmentID {
			continue
		}
		e.ChangedAt = now
		s.last[e.ExtensionID] = e
		// A new name alone is no live event
		if (ok || !first) && old.Live() != e.Live() {
			changed = append(changed, e)
		}
	}
	for id, e := range s.last {
		if seen[id] {
			continue
		}
		// Deleted or switched off: whoever saw it sees it go offline
		delete(s.last, id)
		gone := Entry{ExtensionID: id, Number: e.Number, DepartmentID: e.DepartmentID, Status: StatusAvailable, Line: LineOffline}
		if e.Live() != gone.Live() {
			changed = append(changed, gone)
		}
	}
	s.mu.Unlock()
	sight := w.Sight()
	for _, e := range changed {
		live.PublishPresence(s.o.Bus, e.Live(), sight.Audience(e.ExtensionID, e.DepartmentID))
	}
	if s.onEntries != nil {
		s.onEntries(entries)
	}
	return entries, resync, true
}

// push sets each extension's custom state and presence in Asterisk where
// it changed since the last push, or everywhere after a new connection.
func (s *Service) push(ctx context.Context, entries []Entry, all bool) {
	port := s.port()
	if port == nil {
		return
	}
	failed := false
	for _, e := range entries {
		state, pres := asteriskState(e)
		want := string(state) + "|" + string(pres.State) + "|" + pres.Subtype + "|" + pres.Message
		s.mu.Lock()
		had := s.pushed[e.Number]
		s.mu.Unlock()
		if had == want && !all {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := PushStatus(cctx, port, e.Number, Status{State: e.Status, Message: e.StatusMessage})
		cancel()
		if err != nil {
			failed = true
			continue
		}
		s.mu.Lock()
		s.pushed[e.Number] = want
		s.mu.Unlock()
	}
	if all {
		s.unlisted = true
	}
	if err := s.forget(ctx, port, entries); err != nil {
		logging.Logf("presence", "WARN: remove the states of extensions that are gone from Asterisk: %v", err)
	}
	if failed {
		// Asterisk was not there: send everything once it is back.
		s.mu.Lock()
		s.resync = true
		s.mu.Unlock()
	}
}

// forget removes from Asterisk the custom state and presence of numbers no
// enabled extension has: those this service set, and after a new connection
// also those Asterisk kept from before (an extension deleted or renumbered
// while the server was down). Asterisk's database keeps them otherwise
// (#298). The lamps of parking slots stay. What fails is tried again with the next step.
func (s *Service) forget(ctx context.Context, port asterisk.Port, entries []Entry) error {
	lister, ok := port.(asterisk.StateLister)
	if !ok {
		return nil
	}
	has := make(map[string]bool, len(entries))
	for _, e := range entries {
		has[e.Number] = true
	}
	gone := map[string]bool{}
	s.mu.Lock()
	for number := range s.pushed {
		if !has[number] {
			gone[number] = true
		}
	}
	s.mu.Unlock()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if s.unlisted {
		names, err := lister.DeviceStates(cctx)
		if err != nil {
			return err
		}
		// A parking slot's lamp has the same name (engine.ParkLamp). The
		// slots are read after the list, so a new one's lamp stays too.
		slots := map[string]bool{}
		if err := eachRow(cctx, s.o.DB, `SELECT number FROM park_slots`, func(r scanner) error {
			var number string
			err := r.Scan(&number)
			slots[number] = true
			return err
		}); err != nil {
			return err
		}
		for _, name := range names {
			number, ok := strings.CutPrefix(name, astconf.CustomStatePrefix)
			if ok && !has[number] && !slots[number] && number != "" && strings.Trim(number, "0123456789") == "" {
				gone[number] = true
			}
		}
	}
	for number := range gone {
		// The presence first: the device state is what a later list finds
		if err := lister.DeletePresence(cctx, number); err != nil {
			return err
		}
		if err := port.DeleteDeviceState(cctx, astconf.CustomStateName(number)); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			return err
		}
		s.mu.Lock()
		delete(s.pushed, number)
		s.mu.Unlock()
	}
	s.unlisted = false
	return nil
}

// PushStatus sets an extension's custom state and presence in Asterisk
// for a status: what the service sends for every extension.
func PushStatus(ctx context.Context, port asterisk.Port, number string, st Status) error {
	state, pres := asteriskState(Entry{Status: st.State, StatusMessage: st.Message})
	if err := port.SetDeviceState(ctx, astconf.CustomStateName(number), state); err != nil {
		return err
	}
	if setter, ok := port.(asterisk.PresenceSetter); ok {
		return setter.SetPresence(ctx, number, pres)
	}
	return nil
}

// asteriskState is what Asterisk gets for an entry. The custom state is
// busy for do not disturb and unavailable otherwise: Asterisk takes the
// busiest state of a hint, so unavailable leaves the devices' own states
// to speak, and makes an extension without a registered device show as
// offline.
func asteriskState(e Entry) (asterisk.DeviceState, asterisk.Presence) {
	state := asterisk.DeviceUnavailable
	p := asterisk.Presence{State: asterisk.PresenceAvailable, Message: e.StatusMessage}
	switch e.Status {
	case StatusAvailable:
	case StatusDND:
		state = asterisk.DeviceBusy
		p.State = asterisk.PresenceDND
	case StatusAway:
		p.State = asterisk.PresenceAway
	default:
		p.State = asterisk.PresenceAway
		p.Subtype = e.Status
	}
	return state, p
}

// Entries works out the presence of every enabled extension, by number.
func (s *Service) Entries(ctx context.Context) ([]Entry, error) {
	_, out, err := s.read(ctx)
	return out, err
}

// read is Entries with the world they come from, so that who sees an entry
// is decided on the departments the entry has.
func (s *Service) read(ctx context.Context) (*World, []Entry, error) {
	w, err := s.World(ctx)
	if err != nil {
		return nil, nil, err
	}
	var statuses map[int64]Status
	if s.o.Statuses != nil {
		if statuses, err = s.o.Statuses.Statuses(ctx); err != nil {
			return nil, nil, err
		}
	}
	s.mu.Lock()
	l := s.link
	calls := make([]engine.CallSnapshot, 0, len(s.calls))
	for _, c := range s.calls {
		calls = append(calls, c)
	}
	last := s.last
	changedAt := map[int64]httpx.Time{}
	for id, e := range last {
		changedAt[id] = e.ChangedAt
	}
	s.mu.Unlock()
	online := map[string]bool{}
	if l != nil {
		online = l.OnlineDevices()
	}
	out := entries(w, statuses, calls, s.extensionsOf(ctx, w, online), changedAt)
	for i := range out {
		if out[i].ChangedAt.IsZero() {
			out[i].ChangedAt = httpx.Time{Time: s.since}
		}
	}
	return w, out, nil
}

// LiveSeenBy returns every extension an account with these grants may see
// and its own extension ("" for none), by number, as the live events show
// them: exactly those whose extension.presence its open socket gets.
func (s *Service) LiveSeenBy(ctx context.Context, g *access.Grants, own string) ([]live.Presence, error) {
	w, all, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	seen := w.SeenBy(g)
	out := []live.Presence{}
	for _, e := range all {
		if p := e.Live(); seen.Contains(e.DepartmentID) || (own != "" && p.ID == own) {
			out = append(out, p)
		}
	}
	return out, nil
}

// LiveState is what an extension does, in the words of the live events, as
// the service last worked it out. It reads nothing, so the call engine may
// ask it.
func (s *Service) LiveState(extensionID string) string {
	id, err := strconv.ParseInt(extensionID, 10, 64)
	if err != nil {
		return live.PresenceOffline
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return liveState(s.last[id].Line)
}

// extensionsOf counts the registered devices of each extension. online
// holds their endpoint names. A shared phone counts for the person logged
// in at it, as in the call engine.
func (s *Service) extensionsOf(ctx context.Context, w *World, online map[string]bool) map[int64]int {
	out := map[int64]int{}
	for id, d := range w.Devices {
		dev := strconv.FormatInt(id, 10)
		if !d.Enabled || !online[astconf.DeviceEndpoint(dev)] {
			continue
		}
		ext := d.ExtensionID
		if s.o.LoggedIn != nil {
			if n, err := strconv.ParseInt(s.o.LoggedIn(ctx, dev), 10, 64); err == nil {
				ext = n
			}
		}
		out[ext]++
	}
	return out
}

// entries is Entries on what was read. registered counts the registered
// devices of each extension. Who is on a call and whom it rings for is the
// engine's word (engine.CallSnapshot.OnCall, RingingForIDs; decision P144).
func entries(w *World, statuses map[int64]Status, calls []engine.CallSnapshot, registered map[int64]int, changedAt map[int64]httpx.Time) []Entry {
	type line struct{ calls, ringing, calling, talking, held int }
	lines := map[int64]*line{}
	get := func(id int64) *line {
		if lines[id] == nil {
			lines[id] = &line{}
		}
		return lines[id]
	}
	devExt := func(id string) (int64, bool) {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return 0, false
		}
		d, ok := w.Devices[n]
		return d.ExtensionID, ok
	}
	extID := func(id string) (int64, bool) {
		n, err := strconv.ParseInt(id, 10, 64)
		return n, err == nil && id != ""
	}
	for _, c := range calls {
		// A fax call has no phone of a person in it: the sender of a fax
		// is the call's From, but is neither calling nor talking (#1523)
		if c.Fax != nil {
			continue
		}
		held := map[int64]bool{}
		if h := c.HeldBy; c.Held && h != nil {
			if x, ok := extID(h.ExtensionID); ok {
				held[x] = true
			} else if x, ok := devExt(h.DeviceID); ok {
				held[x] = true
			}
		}
		on := c.OnCall()
		for _, p := range on {
			x, ok := extID(p)
			if !ok {
				continue
			}
			get(x).calls++
			switch {
			case held[x]:
				get(x).held++
			case c.State == engine.CallTalking:
				get(x).talking++
			default:
				get(x).calling++
			}
		}
		var rings []string
		for _, p := range c.RingingForIDs {
			// Each extension once, however many of its devices ring
			if x, ok := extID(p); ok && !slices.Contains(rings, p) {
				rings = append(rings, p)
				get(x).ringing++
				if !slices.Contains(on, p) {
					get(x).calls++
				}
			}
		}
	}
	out := make([]Entry, 0, len(w.Extensions))
	for id, x := range w.Extensions {
		if !x.Enabled {
			continue
		}
		e := Entry{ExtensionID: id, Number: x.Number, Name: x.Name, DepartmentID: x.DepartmentID, Hidden: x.Hidden,
			DepartmentName: w.DepartmentNames[x.DepartmentID], Numbers: []Number{},
			Status: StatusAvailable, DevicesOnline: registered[id], Line: LineIdle, ChangedAt: changedAt[id]}
		if st, ok := statuses[id]; ok && st.State != "" {
			e.Status, e.StatusMessage = st.State, st.Message
		}
		if l := lines[id]; l != nil {
			e.Ringing, e.Calls = l.ringing > 0, l.calls
			switch {
			case l.talking > 0:
				e.Line = LineInCall
			case l.held > 0:
				e.Line = LineOnHold
			case l.ringing > 0:
				e.Line = LineRinging
			case l.calling > 0:
				e.Line = LineCalling
			}
		}
		if e.Line == LineIdle && e.DevicesOnline == 0 {
			e.Line = LineOffline
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}

// Filter narrows a list of presence entries.
type Filter struct {
	DepartmentID int64
	// Search matches the number or the name.
	Search string
}

// List returns the entries an account with these grants may see, by
// number, and their total. It is the directory of the web caller and the
// apps, so an extension hidden in the phonebook is in nobody's list but its
// own person's.
func (s *Service) List(ctx context.Context, g *access.Grants, f Filter, limit, offset int) ([]Entry, int, error) {
	w, all, err := s.read(ctx)
	if err != nil {
		return nil, 0, err
	}
	seen := w.SeenBy(g)
	q := strings.ToLower(strings.TrimSpace(f.Search))
	var items []Entry
	for _, e := range all {
		if !seen.Contains(e.DepartmentID) || (f.DepartmentID != 0 && e.DepartmentID != f.DepartmentID) {
			continue
		}
		if x := w.Extensions[e.ExtensionID]; x.Hidden && (x.AccountID == nil || *x.AccountID != g.AccountID) {
			continue
		}
		if q != "" && !strings.Contains(e.Number, q) && !strings.Contains(strings.ToLower(e.Name), q) {
			continue
		}
		items = append(items, e)
	}
	total := len(items)
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)
	page := append([]Entry{}, items[offset:end]...)
	if err := s.fillNumbers(ctx, g, w, seen, page); err != nil {
		return nil, 0, err
	}
	return page, total, nil
}

// Visible returns every entry an account with these grants may see, by
// number, without the extra numbers List adds to its page: the People
// list, the switchboard and the supervisor's board show none of them, and
// working them out reads the phonebooks for every entry.
func (s *Service) Visible(ctx context.Context, g *access.Grants) ([]Entry, error) {
	w, all, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	seen := w.SeenBy(g)
	out := make([]Entry, 0, len(all))
	for _, e := range all {
		if seen.Contains(e.DepartmentID) {
			e.Numbers = []Number{}
			out = append(out, e)
		}
	}
	return out, nil
}

// Get returns one extension's entry when the grants may see it.
func (s *Service) Get(ctx context.Context, g *access.Grants, extensionID int64) (Entry, bool, error) {
	w, all, err := s.read(ctx)
	if err != nil {
		return Entry{}, false, err
	}
	seen := w.SeenBy(g)
	for _, e := range all {
		if e.ExtensionID == extensionID && seen.Contains(e.DepartmentID) {
			one := []Entry{e}
			if err := s.fillNumbers(ctx, g, w, seen, one); err != nil {
				return Entry{}, false, err
			}
			return one[0], true, nil
		}
	}
	return Entry{}, false, nil
}
