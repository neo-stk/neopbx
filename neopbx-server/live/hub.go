package live

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Lookup answers who a device, an extension and a trunk are.
// calling.Directory is one.
type Lookup interface {
	DeviceByResource(ctx context.Context, resource string) (engine.Device, error)
	Extension(ctx context.Context, id string) (engine.Extension, error)
	Routing(ctx context.Context) (*engine.Routing, error)
}

// Registration is what Asterisk says about a trunk's registration.
type Registration struct {
	// Status is Asterisk's word ("Registered", "Unregistered",
	// "Rejected"), "" for a trunk that does not register.
	Status string
	// Reachable is nil when Asterisk does not check the provider.
	Reachable *bool
}

// QueueSize is how many changes wait for the hub's goroutine. A change
// that finds the queue full is dropped and counted; the push service
// then tells the browsers to load the state again.
const QueueSize = 8192

// Hub keeps the live state and publishes its changes. Its inputs never
// block: the call engine calls Publish from its loop.
type Hub struct {
	bus  *events.Bus
	look Lookup
	now  func() time.Time
	in   chan func()

	mu        sync.Mutex
	calls     map[string]Call
	devices   map[string]Device // by device id
	trunks    map[string]Trunk
	presence  map[string]Presence
	connected *bool
	// seeds are the trunks that existed when the server started, with
	// their last change in the event log (SeedTrunks); each is used once.
	seeds map[string]TrunkMark

	dropped atomic.Int64
}

// Options configure a Hub.
type Options struct {
	Bus    *events.Bus
	Lookup Lookup
	// Now stands in for the clock in tests; nil is time.Now.
	Now func() time.Time
}

// NewHub returns a hub without state. Run starts it.
func NewHub(o Options) *Hub {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Hub{
		bus: o.Bus, look: o.Lookup, now: o.Now, in: make(chan func(), QueueSize),
		calls: map[string]Call{}, devices: map[string]Device{}, trunks: map[string]Trunk{}, presence: map[string]Presence{},
	}
}

var _ engine.Sink = (*Hub)(nil)

// enqueue hands a change to Run without waiting.
func (h *Hub) enqueue(fn func()) {
	if h == nil {
		return
	}
	select {
	case h.in <- fn:
	default:
		if h.dropped.Add(1)%1000 == 1 {
			logging.Logf("live", "WARN: the live state falls behind; %d changes dropped", h.dropped.Load())
		}
	}
}

// Dropped counts the changes the hub could not take. A nil hub dropped
// none.
func (h *Hub) Dropped() int64 {
	if h == nil {
		return 0
	}
	return h.dropped.Load()
}

// Run works through the changes until ctx ends.
func (h *Hub) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case fn := <-h.in:
			fn()
		}
	}
}

// Sync returns once every change queued before it has been handled, for
// tests.
func (h *Hub) Sync(ctx context.Context) error {
	done := make(chan struct{})
	select {
	case h.in <- func() { close(done) }:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// lookupTimeout bounds the directory questions of one change.
const lookupTimeout = 5 * time.Second

// Publish takes a live event of the call engine.
func (h *Hub) Publish(ev engine.LiveEvent) {
	h.enqueue(func() { h.engineEvent(ev) })
}

// DeviceRegistered takes a device's registration: resource is its PJSIP
// endpoint (dev-<id>). Other endpoints are left alone.
func (h *Hub) DeviceRegistered(resource string, online bool) {
	h.enqueue(func() { h.device(resource, online) })
}

// DevicesRegistered takes every device's registration at once, after a
// connect: online holds the endpoints that are registered, and every
// device known before and not in it counts as not registered.
func (h *Hub) DevicesRegistered(online map[string]bool) {
	copied := make(map[string]bool, len(online))
	for k, v := range online {
		copied[k] = v
	}
	h.enqueue(func() {
		h.mu.Lock()
		known := make([]string, 0, len(h.devices))
		for id := range h.devices {
			known = append(known, engine.EndpointPrefix+id)
		}
		h.mu.Unlock()
		for _, r := range known {
			if !copied[r] {
				h.device(r, false)
			}
		}
		for r, on := range copied {
			h.device(r, on)
		}
	})
}

// TrunkMark is the last change of a trunk's state the event log holds:
// the state it went into (TrunkUp, TrunkDown) and when; zero when it holds
// none.
type TrunkMark struct {
	State string
	At    time.Time
}

// SeedTrunks names the trunks that exist when the server starts, by id,
// each with its last change in the event log. The first state the hub sees
// of such a trunk began at that change when it is the same state; else the
// hub cannot tell when it began, and its since is when the hub first saw
// it, marked as at least (Trunk.SinceAtLeast). A trunk made later starts
// when the hub first sees it. Call it before Run.
func (h *Hub) SeedTrunks(marks map[string]TrunkMark) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seeds = make(map[string]TrunkMark, len(marks))
	for id, m := range marks {
		h.seeds[id] = m
	}
}

// TrunksRegistered takes the registrations of trunks by endpoint name
// (trk-<id>), as the link polls them.
func (h *Hub) TrunksRegistered(regs map[string]Registration) {
	copied := make(map[string]Registration, len(regs))
	for k, v := range regs {
		copied[k] = v
	}
	h.enqueue(func() {
		for r, reg := range copied {
			h.trunk(r, reg)
		}
	})
}

func (h *Hub) publish(m *Message) {
	m.At = httpx.TimeOf(h.now())
	h.bus.Publish(events.Event{Type: BusType, Payload: m})
}

func (h *Hub) engineEvent(ev engine.LiveEvent) {
	switch ev.Type {
	case engine.LiveAsteriskLost, engine.LiveAsteriskRestored:
		up := ev.Type == engine.LiveAsteriskRestored
		h.mu.Lock()
		same := h.connected != nil && *h.connected == up
		h.connected = &up
		h.mu.Unlock()
		if !same {
			h.publish(&Message{Type: TypeLink, Link: &LinkState{Connected: up}})
		}
		return
	}
	if ev.Type == engine.LiveCallMove && ev.Move != nil {
		// Only the person who moves the call, and who may see the call
		// anyway, learn of it.
		m := MoveOf(*ev.Move)
		h.publish(&Message{Type: TypeCallMove, Move: &m,
			Audience: Audience{Permission: "call.view", Department: parseID(ev.Move.DepartmentID), Extensions: []string{ev.Move.ExtensionID}}})
		return
	}
	if ev.Call == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	c := CallOf(*ev.Call, nil)
	var line TrunkAccess
	if c.TrunkID != "" && h.look != nil {
		if routing, err := h.look.Routing(ctx); err == nil && routing != nil {
			trunk := routing.Trunks[c.TrunkID]
			c.TrunkName = trunk.Name
			line = AccessToTrunk(trunk, routing.MultiCompany)
		}
	}
	h.fillAnswered(ctx, &c)
	h.mu.Lock()
	before, had := h.calls[c.ID]
	if ev.Type == engine.LiveCallEnded {
		delete(h.calls, c.ID)
	} else {
		h.calls[c.ID] = c
	}
	h.mu.Unlock()
	audience := Audience{Permission: "call.view", Department: c.Department(), Extensions: c.Extensions()}
	if had && ev.Type == engine.LiveCallEnded {
		// Nobody is on an ended call: its end goes to whoever had it
		for _, id := range before.Extensions() {
			if !slices.Contains(audience.Extensions, id) {
				audience.Extensions = append(audience.Extensions, id)
			}
		}
	}
	if m := ev.Call.Monitor; m != nil {
		// A supervisor listening in: only those who may listen in, and
		// the supervisor, learn of it (docs/supervisor.md).
		audience = Audience{Permission: "call.listen", Department: parseID(m.DepartmentID), Extensions: []string{c.From.ExtensionID}}
	}
	h.publish(&Message{Type: string(ev.Type), Call: &c, Audience: audience, CallLine: line})
	if had && ev.Call.Monitor == nil {
		// Whoever the call left (a person who handed it on) gets it taken
		// off their own views, as they last saw it, and nothing more
		var left []string
		for _, id := range before.Extensions() {
			if !slices.Contains(audience.Extensions, id) {
				left = append(left, id)
			}
		}
		if len(left) > 0 && ev.Type != engine.LiveCallEnded {
			gone := before
			gone.State = string(engine.CallEnded)
			h.publish(&Message{Type: TypeCallEnded, Call: &gone, CallLine: line,
				Audience: Audience{Extensions: left, UnlessPermission: "call.view", Department: before.Department()}})
		}
	}
	if c.TrunkID != "" || (had && before.TrunkID != "") {
		if had && before.TrunkID != c.TrunkID {
			h.trunkCalls(ctx, before.TrunkID, c.TrunkID)
		} else if !had || ev.Type == engine.LiveCallEnded {
			h.trunkCalls(ctx, c.TrunkID)
		}
	}
	exts := c.Extensions()
	if had {
		exts = append(exts, before.Extensions()...)
	}
	for _, x := range exts {
		h.presenceOf(ctx, x)
	}
}

// fillAnswered names the extension that answered: the engine knows only
// its id and the device.
func (h *Hub) fillAnswered(ctx context.Context, c *Call) {
	if c.AnsweredBy == nil || c.AnsweredBy.ExtensionID == "" || h.look == nil {
		return
	}
	if c.AnsweredBy.ExtensionID == c.To.ExtensionID {
		c.AnsweredBy.Extension, c.AnsweredBy.Name = c.To.Extension, c.To.Name
		return
	}
	if u, err := h.look.Extension(ctx, c.AnsweredBy.ExtensionID); err == nil {
		c.AnsweredBy.Extension, c.AnsweredBy.Name = u.Number, u.Name
	}
}

func (h *Hub) device(resource string, online bool) {
	id, ok := strings.CutPrefix(resource, engine.EndpointPrefix)
	if !ok || h.look == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	dev, err := h.look.DeviceByResource(ctx, resource)
	if err != nil {
		return
	}
	u, err := h.look.Extension(ctx, dev.ExtensionID)
	if err != nil {
		return
	}
	d := Device{ID: id, ExtensionID: dev.ExtensionID, DepartmentID: u.DepartmentID, Registered: online}
	h.mu.Lock()
	before, had := h.devices[id]
	h.devices[id] = d
	h.mu.Unlock()
	if had && before == d {
		return
	}
	if !had && !online {
		// Not registered, and nobody was told otherwise: nothing changed.
		return
	}
	h.publish(&Message{Type: TypeDevice, Device: &d,
		Audience: Audience{Permission: "device.view", Department: parseID(u.DepartmentID), Extensions: []string{dev.ExtensionID}}})
	h.presenceOf(ctx, dev.ExtensionID)
}

func (h *Hub) trunk(resource string, reg Registration) {
	id, ok := strings.CutPrefix(resource, engine.TrunkEndpointPrefix)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	t := Trunk{ID: id, State: trunkState(reg), Registration: reg.Status, Reachable: reg.Reachable}
	h.mu.Lock()
	t.Testing = h.trunks[id].Testing
	h.mu.Unlock()
	h.publishTrunk(ctx, TypeTrunk, t)
}

// TrunkTesting marks a trunk (its endpoint name) as under a connection
// test, or no longer. The trunk keeps its state and since when; the
// message says only that the test runs.
func (h *Hub) TrunkTesting(resource string, testing bool) {
	id, ok := strings.CutPrefix(resource, engine.TrunkEndpointPrefix)
	if !ok {
		return
	}
	h.enqueue(func() {
		ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
		defer cancel()
		h.mu.Lock()
		t, had := h.trunks[id]
		h.mu.Unlock()
		if !had {
			t = Trunk{ID: id, State: TrunkUnknown}
		}
		t.Testing = testing
		h.publishTrunk(ctx, TypeTrunkTesting, t)
	})
}

// trunkCalls publishes a trunk's number of calls when a call on it
// started or ended (TypeTrunkCalls), so a list of lines shows its calls
// without asking again. A trunk Asterisk said nothing about yet counts as
// unknown.
func (h *Hub) trunkCalls(ctx context.Context, ids ...string) {
	for _, id := range ids {
		if id == "" {
			continue
		}
		h.mu.Lock()
		t, had := h.trunks[id]
		h.mu.Unlock()
		if !had {
			t = Trunk{ID: id, State: TrunkUnknown}
		}
		h.publishTrunk(ctx, TypeTrunkCalls, t)
	}
}

// publishTrunk keeps a trunk's state and publishes it when it changed:
// its since moves only with the state, its calls are counted here.
func (h *Hub) publishTrunk(ctx context.Context, typ string, t Trunk) {
	// A trunk is seen by trunk.view in the departments it is assigned to,
	// as GET /api/trunks lists it; one without departments (or a routing
	// that does not answer) only by system roles.
	var depts []int64
	if h.look != nil {
		if r, err := h.look.Routing(ctx); err == nil && r != nil {
			t.Name = r.Trunks[t.ID].Name
			for d := range r.Trunks[t.ID].Departments {
				if n := parseID(d); n > 0 {
					depts = append(depts, n)
				}
			}
			slices.Sort(depts)
		}
	}
	h.mu.Lock()
	before, had := h.trunks[t.ID]
	t.CallsUp = 0
	for _, c := range h.calls {
		if c.TrunkID == t.ID {
			t.CallsUp++
		}
	}
	switch {
	case had && before.State == t.State:
		t.Since, t.SinceAtLeast = before.Since, before.SinceAtLeast
	case t.State != TrunkUnknown:
		since := httpx.TimeOf(h.now())
		t.Since, t.SinceAtLeast = &since, false
		// The first state seen of a trunk that was there at the start.
		if seed, ok := h.seeds[t.ID]; ok && (!had || before.State == TrunkUnknown) {
			delete(h.seeds, t.ID)
			if seed.State == t.State && !seed.At.IsZero() && !seed.At.After(since.Time) {
				at := httpx.TimeOf(seed.At)
				t.Since = &at
			} else {
				t.SinceAtLeast = true
			}
		}
	}
	h.trunks[t.ID] = t
	h.mu.Unlock()
	if had && sameTrunk(before, t) {
		return
	}
	h.publish(&Message{Type: typ, Trunk: &t, Audience: Audience{Permission: "trunk.view", Departments: depts}})
}

func trunkState(reg Registration) string {
	switch reg.Status {
	case "Registered":
		return TrunkUp
	case "Rejected", "Unregistered":
		return TrunkDown
	}
	if reg.Reachable != nil {
		if *reg.Reachable {
			return TrunkUp
		}
		return TrunkDown
	}
	return TrunkUnknown
}

func sameTrunk(a, b Trunk) bool {
	if a.Name != b.Name || a.State != b.State || a.SinceAtLeast != b.SinceAtLeast || a.Registration != b.Registration || a.CallsUp != b.CallsUp || a.Testing != b.Testing {
		return false
	}
	if (a.Reachable == nil) != (b.Reachable == nil) {
		return false
	}
	return a.Reachable == nil || *a.Reachable == *b.Reachable
}

// presenceOf works an extension's presence out again and publishes it
// when it changed.
func (h *Hub) presenceOf(ctx context.Context, ext string) {
	if ext == "" {
		return
	}
	p := Presence{ID: ext}
	if h.look != nil {
		if u, err := h.look.Extension(ctx, ext); err == nil {
			p.Extension, p.DepartmentID = u.Number, u.DepartmentID
		}
	}
	h.mu.Lock()
	for _, d := range h.devices {
		if d.ExtensionID == ext && d.Registered {
			p.RegisteredDevices++
		}
	}
	ringing, talking, held := false, false, false
	for _, c := range h.calls {
		switch {
		case c.OnCall(ext):
			// Calling out counts as busy from the first moment; whoever
			// handed the call on is no longer on it.
			p.Calls++
			if c.OnHold {
				held = true
			} else {
				talking = true
			}
		case c.RingsFor(ext):
			p.Calls++
			ringing = true
		}
	}
	switch {
	case talking:
		p.State = PresenceOnCall
	case held:
		p.State = PresenceOnHold
	case ringing:
		p.State = PresenceRinging
	case p.RegisteredDevices > 0 || p.Calls > 0:
		p.State = PresenceIdle
	default:
		p.State = PresenceOffline
	}
	before, had := h.presence[ext]
	h.presence[ext] = p
	h.mu.Unlock()
	if (had && before == p) || (!had && p.State == PresenceOffline) {
		return
	}
	h.publish(&Message{Type: TypePresence, Extension: &p,
		Audience: Audience{Permission: "presence.view", Department: parseID(p.DepartmentID), Extensions: []string{ext}}})
}

// State is the live state at one moment.
type State struct {
	Calls     []Call
	Devices   []Device
	Trunks    []Trunk
	Presence  []Presence
	Connected *bool
}

// Snapshot returns the current state, sorted by id. A nil hub has none.
func (h *Hub) Snapshot() State {
	var s State
	if h == nil {
		return s
	}
	h.mu.Lock()
	for _, c := range h.calls {
		s.Calls = append(s.Calls, c)
	}
	for _, d := range h.devices {
		s.Devices = append(s.Devices, d)
	}
	for _, t := range h.trunks {
		s.Trunks = append(s.Trunks, t)
	}
	for _, p := range h.presence {
		s.Presence = append(s.Presence, p)
	}
	if h.connected != nil {
		up := *h.connected
		s.Connected = &up
	}
	h.mu.Unlock()
	sort.Slice(s.Calls, func(i, j int) bool { return s.Calls[i].ID < s.Calls[j].ID })
	sort.Slice(s.Devices, func(i, j int) bool { return s.Devices[i].ID < s.Devices[j].ID })
	sort.Slice(s.Trunks, func(i, j int) bool { return s.Trunks[i].ID < s.Trunks[j].ID })
	sort.Slice(s.Presence, func(i, j int) bool { return s.Presence[i].ID < s.Presence[j].ID })
	return s
}

// Registered reports whether a device (by id) is registered now.
func (h *Hub) Registered(deviceID string) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.devices[deviceID].Registered
}

// TrunkOf returns a trunk's state, and false when Asterisk said nothing
// about it yet.
func (h *Hub) TrunkOf(id string) (Trunk, bool) {
	if h == nil {
		return Trunk{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.trunks[id]
	return t, ok
}
