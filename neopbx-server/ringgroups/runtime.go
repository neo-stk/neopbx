package ringgroups

import (
	"context"
	"errors"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// Source gives the engine's applications the groups and settings. The
// engine asks from its loop, so answers must be quick: the Store keeps
// them in memory until a write; tests use a MemorySource.
type Source interface {
	RingGroup(ctx context.Context, id string) (RingGroup, bool, error)
	PagingGroup(ctx context.Context, id string) (PagingGroup, bool, error)
	Intercom(ctx context.Context) (IntercomSettings, error)
}

// Availability says whether a member takes ring group calls now. The part
// that builds statuses and forwarding (EXT-06 to EXT-15) implements it: a
// member whose status refuses ring group calls (do not disturb, or
// "ignore ring group calls") is left out, as 3CX does. A ring group never
// follows a member's own forwarding. A call that may be the emergency
// service calling back rings every member (engine.Call.MayBeCallBack). Nil
// lets every member take them.
type Availability interface {
	TakesGroupCalls(extensionID string) bool
}

// VendorOf names the phone vendor of a device (an id of autoanswer.json),
// so a page and an intercom call send that vendor's auto-answer headers.
// Provisioning knows the model of a desk phone and implements it; nil and
// "" send the generic headers, which most phones read.
type VendorOf func(deviceID string) string

// Runtime is what the applications of this package share: the source,
// the engine's destination registry (for the no-answer destination), the
// seams to the status and provisioning parts and the event bus.
type Runtime struct {
	Source       Source
	Destinations *engine.Destinations
	Availability Availability
	VendorOf     VendorOf
	// Bus gets the live state of ring group calls and pages; nil drops it.
	Bus *events.Bus
	// Intn picks the first member of a hunt; nil uses math/rand.
	Intn func(n int) int
	// PageAnswerTimeout is how long a paged device has to answer by
	// itself; zero means 15 seconds. IntercomTimeout is the same for an
	// intercom call; zero means 20 seconds.
	PageAnswerTimeout time.Duration
	IntercomTimeout   time.Duration
}

// The live events on the bus. Data: ring_group_id or paging_group_id,
// call_id, state, and for a ring group the extensions that ring now
// (ringing, comma-separated ids) and who answered (answered_by).
const (
	EventRingGroupCall  events.Type = "ring_group_call"
	EventPagingCall     events.Type = "paging_call"
	EventIntercomCall   events.Type = "intercom_call"
	maxDestinationHops              = 8
	segmentMember                   = "ring_group_member"
	segmentPage                     = "page"
	defaultPageAnswer               = 15 * time.Second
	defaultIntercomWait             = 20 * time.Second
)

func (rt *Runtime) publish(t events.Type, data map[string]string) {
	if rt.Bus == nil {
		return
	}
	rt.Bus.Publish(events.Event{Type: t, Data: data})
	// The console's sockets get the same as a live message (#319)
	switch t {
	case EventRingGroupCall:
		var ringing []string
		if data["ringing"] != "" {
			ringing = strings.Split(data["ringing"], ",")
		}
		live.PublishRingGroupCall(rt.Bus, live.RingGroupCall{RingGroupID: data["ring_group_id"], DepartmentID: data["department_id"],
			CallID: data["call_id"], State: data["state"], Ringing: ringing, AnsweredBy: data["answered_by"]})
	case EventPagingCall:
		devices, _ := strconv.Atoi(data["devices"])
		answered, _ := strconv.Atoi(data["answered"])
		live.PublishPagingCall(rt.Bus, live.PagingCall{PagingGroupID: data["paging_group_id"], DepartmentID: data["department_id"],
			CallID: data["call_id"], State: data["state"], Devices: devices, Answered: answered})
	}
}

func (rt *Runtime) takes(extensionID string) bool {
	return rt.Availability == nil || rt.Availability.TakesGroupCalls(extensionID)
}

func (rt *Runtime) vendor(deviceID string) string {
	if rt.VendorOf == nil {
		return ""
	}
	return rt.VendorOf(deviceID)
}

func (rt *Runtime) intn(n int) int {
	if rt.Intn != nil {
		return rt.Intn(n)
	}
	return rand.IntN(n)
}

func (rt *Runtime) pageAnswer() time.Duration {
	if rt.PageAnswerTimeout > 0 {
		return rt.PageAnswerTimeout
	}
	return defaultPageAnswer
}

func (rt *Runtime) intercomWait() time.Duration {
	if rt.IntercomTimeout > 0 {
		return rt.IntercomTimeout
	}
	return defaultIntercomWait
}

func quick() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

// Register adds the destination kinds ring_group, paging_group and
// intercom to the engine's registry, and remembers the registry for the
// no-answer destinations.
func (rt *Runtime) Register(d *engine.Destinations) {
	rt.Destinations = d
	d.Register(KindRingGroup, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
		return rt.ringGroup(ref.ID)
	}))
	d.Register(KindPagingGroup, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
		ctx, cancel := quick()
		defer cancel()
		g, ok, err := rt.Source.PagingGroup(ctx, ref.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, engine.ErrUnknown
		}
		return &pageApp{rt: rt, g: g}, nil
	}))
	d.Register(KindIntercom, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
		ctx, cancel := quick()
		defer cancel()
		u, err := c.Directory().Extension(ctx, ref.ID)
		if err != nil {
			return nil, err
		}
		set, err := rt.Source.Intercom(ctx)
		if err != nil {
			return nil, err
		}
		return &intercomApp{rt: rt, target: u, scope: set.Scope}, nil
	}))
}

func (rt *Runtime) ringGroup(id string) (engine.Application, error) {
	ctx, cancel := quick()
	defer cancel()
	g, ok, err := rt.Source.RingGroup(ctx, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, engine.ErrUnknown
	}
	return &ringGroupApp{rt: rt, g: g}, nil
}

// next resolves a no-answer destination. The call's visits to ring
// groups are counted when one starts (ringGroupApp.Enter), whatever kinds
// lie between them (#364).
func (rt *Runtime) next(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	if ref.Kind == KindRingGroup {
		return rt.ringGroup(ref.ID)
	}
	if rt.Destinations == nil {
		return nil, engine.ErrNoResolver
	}
	return rt.Destinations.Application(c, ref)
}

// Directory wraps the engine's directory with the intercom code: the code
// and an extension's number ("*9201") lead to an intercom call to that
// extension, the code and a paging group's number to the page.
func (rt *Runtime) Directory(base engine.Directory) engine.Directory {
	return &intercomDirectory{Directory: base, rt: rt}
}

type intercomDirectory struct {
	engine.Directory
	rt *Runtime
}

func (d *intercomDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if number != "" && (number[0] == '*' || number[0] == '#') {
		set, err := d.rt.Source.Intercom(ctx)
		if err != nil {
			return engine.Destination{}, err
		}
		// A code and a number that is neither an extension nor a paging
		// group is left to the directory, so other codes that start with
		// the same digits still work.
		if rest, ok := strings.CutPrefix(number, set.Code); ok && rest != "" && !set.Off && set.Code != "" {
			dest, err := d.Directory.ResolveNumber(ctx, rest)
			if err != nil && !errors.Is(err, engine.ErrUnknown) {
				return dest, err
			}
			switch {
			case err != nil:
			case dest.Kind == engine.DestinationExtension:
				return engine.Destination{Kind: KindIntercom, ID: dest.Extension.ID, Number: number, Extension: dest.Extension}, nil
			case dest.Kind == KindPagingGroup:
				dest.Number = number
				return dest, nil
			}
		}
	}
	return d.Directory.ResolveNumber(ctx, number)
}

// The Store as a Source.

type snapshot struct {
	ring     map[string]RingGroup
	paging   map[string]PagingGroup
	intercom IntercomSettings
	// models are the catalogue models of the provisioned phones, by the
	// device each uses; a DECT base's handsets have the base's.
	models map[string]string
}

var _ Source = (*Store)(nil)

func (s *Store) current(ctx context.Context) (*snapshot, error) {
	return s.cache.Get(ctx)
}

func (s *Store) load(ctx context.Context) (*snapshot, error) {
	db := s.calls.DB()
	all := access.Scope{All: true}
	snap := &snapshot{ring: map[string]RingGroup{}, paging: map[string]PagingGroup{}}
	rings, _, err := ListRingGroups(ctx, db, all, Filter{}, 1000000, 0)
	if err != nil {
		return nil, err
	}
	for _, g := range rings {
		snap.ring[idText(g.ID)] = g
	}
	pages, _, err := ListPagingGroups(ctx, db, all, Filter{}, 1000000, 0)
	if err != nil {
		return nil, err
	}
	for _, g := range pages {
		snap.paging[idText(g.ID)] = g
	}
	if snap.intercom, err = GetIntercom(ctx, db); err != nil {
		return nil, err
	}
	if snap.models, err = phoneModels(ctx, db); err != nil {
		return nil, err
	}
	return snap, nil
}

func phoneModels(ctx context.Context, q store.Querier) (map[string]string, error) {
	rows, err := q.Query(ctx, `SELECT device_id, model FROM phones WHERE device_id IS NOT NULL
		UNION ALL SELECT h.device_id, p.model FROM phone_handsets h JOIN phones p ON p.id = h.phone_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var device int64
		var model string
		if err := rows.Scan(&device, &model); err != nil {
			return nil, err
		}
		out[idText(device)] = model
	}
	return out, rows.Err()
}

// PhoneModel is the catalogue model of the provisioned phone that uses a
// device, "" for any other device and while the phones do not read.
func (s *Store) PhoneModel(ctx context.Context, deviceID string) string {
	snap, err := s.current(ctx)
	if err != nil {
		return ""
	}
	return snap.models[deviceID]
}

// RingGroup returns a ring group by id.
func (s *Store) RingGroup(ctx context.Context, id string) (RingGroup, bool, error) {
	snap, err := s.current(ctx)
	if err != nil {
		return RingGroup{}, false, err
	}
	g, ok := snap.ring[id]
	return g, ok, nil
}

// PagingGroup returns a paging group by id.
func (s *Store) PagingGroup(ctx context.Context, id string) (PagingGroup, bool, error) {
	snap, err := s.current(ctx)
	if err != nil {
		return PagingGroup{}, false, err
	}
	g, ok := snap.paging[id]
	return g, ok, nil
}

// Intercom returns the intercom settings.
func (s *Store) Intercom(ctx context.Context) (IntercomSettings, error) {
	snap, err := s.current(ctx)
	if err != nil {
		return IntercomSettings{}, err
	}
	return snap.intercom, nil
}

// MemorySource is a Source in memory, for tests.
type MemorySource struct {
	Ring     map[string]RingGroup
	Paging   map[string]PagingGroup
	Settings IntercomSettings
}

// RingGroup returns a ring group by id.
func (m *MemorySource) RingGroup(_ context.Context, id string) (RingGroup, bool, error) {
	g, ok := m.Ring[id]
	return g, ok, nil
}

// PagingGroup returns a paging group by id.
func (m *MemorySource) PagingGroup(_ context.Context, id string) (PagingGroup, bool, error) {
	g, ok := m.Paging[id]
	return g, ok, nil
}

// Intercom returns the settings, with the defaults for empty fields.
func (m *MemorySource) Intercom(context.Context) (IntercomSettings, error) {
	s := m.Settings
	if s.Code == "" {
		s.Code = DefaultIntercomCode
	}
	if s.Scope == "" {
		s.Scope = IntercomDepartment
	}
	return s, nil
}
