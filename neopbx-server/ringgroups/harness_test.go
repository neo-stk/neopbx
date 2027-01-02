package ringgroups

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
	"github.com/neo-stk/neopbx/neopbx-server/events"
	"github.com/neo-stk/neopbx/neopbx-server/internal/clock"
	"github.com/neo-stk/neopbx/neopbx-server/numbering"
)

var start = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

// harness runs the engine with this package's applications against the
// fake Asterisk on a manual clock. Users are extensions whose ids are
// digits, as the store's are; group numbers resolve through numbers.
type harness struct {
	t       *testing.T
	clk     *clock.Manual
	ast     *fake.Fake
	dir     *groupDirectory
	journal *engine.MemoryJournal
	eng     *engine.Engine
	src     *MemorySource
	rt      *Runtime
	bus     *events.Bus
	sub     *events.Subscriber
	stop    context.CancelFunc
	done    chan error
	ids     int
	routing *engine.Routing
	// depts are the departments of the extensions by id.
	depts map[string]string
}

// groupDirectory is a memory directory that also knows group numbers.
type groupDirectory struct {
	*engine.MemoryDirectory
	numbers map[string]engine.Ref
}

func (d *groupDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if ref, ok := d.numbers[number]; ok {
		return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
	}
	return d.MemoryDirectory.ResolveNumber(ctx, number)
}

type options struct {
	availability Availability
	vendorOf     VendorOf
	intn         func(int) int
	routing      bool
	tune         func(*engine.Config)
}

func newHarness(t *testing.T, opts ...func(*options)) *harness {
	t.Helper()
	var o options
	for _, fn := range opts {
		fn(&o)
	}
	h := &harness{t: t, clk: clock.NewManual(start), journal: engine.NewMemoryJournal(), bus: events.NewBus()}
	h.ast = fake.New(h.clk, fake.Options{})
	h.dir = &groupDirectory{MemoryDirectory: engine.NewMemoryDirectory(), numbers: map[string]engine.Ref{}}
	h.src = &MemorySource{Ring: map[string]RingGroup{}, Paging: map[string]PagingGroup{}}
	h.sub = h.bus.SubscribeBuffered("", 1000)
	h.rt = &Runtime{Source: h.src, Availability: o.availability, VendorOf: o.vendorOf, Intn: o.intn, Bus: h.bus}
	dests := engine.NewDestinations(30 * time.Second)
	h.rt.Register(dests)
	cfg := engine.Config{
		Asterisk:     h.ast,
		Directory:    h.rt.Directory(h.dir),
		Journal:      h.journal,
		Clock:        h.clk,
		Logger:       slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		RingTimeout:  30 * time.Second,
		Destinations: dests,
		NewID: func() string {
			h.ids++
			return fmt.Sprintf("c%d", h.ids)
		},
	}
	if o.tune != nil {
		o.tune(&cfg)
	}
	if o.routing {
		plan, err := numbering.Get("DE")
		if err != nil {
			t.Fatal(err)
		}
		h.routing = &engine.Routing{
			Plan: plan,
			Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
				MainNumber: "+493023125000", Domain: "carrier.example", NetworkHeader: "pai",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164, InboundFormat: numbering.FormatNational,
				InboundSource: "request_uri"}},
			DIDs:      map[string]engine.DID{},
			Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
		}
		cfg.Routing = engine.StaticRouting{R: h.routing}
		h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	}
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.eng = eng
	ctx, cancel := context.WithCancel(context.Background())
	h.stop, h.done = cancel, make(chan error, 1)
	go func() { h.done <- eng.Run(ctx) }()
	t.Cleanup(func() {
		h.stop()
		<-h.done
		h.bus.Unsubscribe(h.sub)
	})
	return h
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

func (h *harness) settle() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.eng.Sync(ctx); err != nil {
		h.t.Fatalf("sync: %v", err)
	}
}

func (h *harness) advance(d time.Duration) {
	h.t.Helper()
	target := h.clk.Now().Add(d)
	for {
		h.settle()
		next, ok := h.clk.Next()
		if !ok || next.After(target) {
			break
		}
		h.clk.Set(next)
	}
	h.clk.Set(target)
	h.settle()
}

// user adds an extension of department d1 with one device per behaviour;
// the devices are <id>a, <id>b, ...
func (h *harness) user(id, number string, devices ...fake.Behaviour) []*fake.Phone {
	return h.userIn("1", id, number, devices...)
}

func (h *harness) userIn(dept, id, number string, devices ...fake.Behaviour) []*fake.Phone {
	u := engine.Extension{ID: id, Number: number, Name: "Person " + number, DepartmentID: dept}
	h.dir.AddExtension(u)
	if h.depts == nil {
		h.depts = map[string]string{}
	}
	h.depts[id] = dept
	var out []*fake.Phone
	for i, b := range devices {
		dev := fmt.Sprintf("%s%c", id, 'a'+i)
		h.dir.AddDevice(engine.Device{ID: dev, ExtensionID: id, Name: dev})
		out = append(out, h.ast.AddPhone(engine.EndpointPrefix+dev, asterisk.Party{Name: u.Name, Number: number}, b))
	}
	return out
}

func members(ids ...int64) []Member {
	out := make([]Member, len(ids))
	for i, id := range ids {
		out[i] = Member{ExtensionID: id}
	}
	return out
}

func (h *harness) ringGroup(g RingGroup) {
	if g.RingSeconds == 0 {
		g.RingSeconds = DefaultRingSeconds
	}
	if g.DepartmentID == 0 {
		g.DepartmentID = 1
	}
	h.src.Ring[idText(g.ID)] = g
	h.dir.numbers[g.Number] = engine.Ref{Kind: KindRingGroup, ID: idText(g.ID)}
}

func (h *harness) pagingGroup(g PagingGroup) {
	if g.Senders == "" {
		g.Senders = SendersEveryone
	}
	h.src.Paging[idText(g.ID)] = g
	h.dir.numbers[g.Number] = engine.Ref{Kind: KindPagingGroup, ID: idText(g.ID)}
}

func (h *harness) call(id string) engine.CallRecord {
	h.t.Helper()
	r, ok := h.journal.Get(id)
	if !ok {
		h.t.Fatalf("no journal record for call %s", id)
	}
	return r
}

// memberSegments returns the ring_group_member segments as
// "<extension>:<result>".
func memberSegments(rec engine.CallRecord) []string {
	var out []string
	for _, s := range rec.Segments {
		if s.Kind == segmentMember {
			out = append(out, s.ExtensionID+":"+s.Result)
		}
	}
	return out
}

func (h *harness) legOf(rec engine.CallRecord, device string) engine.LegRecord {
	h.t.Helper()
	for _, l := range rec.Legs {
		if l.DeviceID == device && l.Role == engine.RoleCallee {
			return l
		}
	}
	h.t.Fatalf("call %s has no leg for %s: %+v", rec.ID, device, rec.Legs)
	return engine.LegRecord{}
}

func (h *harness) assertClean() {
	h.t.Helper()
	h.advance(3 * time.Second)
	if left := h.ast.Leftovers(); len(left) != 0 {
		h.t.Errorf("left in Asterisk: %v", left)
	}
	st, err := h.eng.Stats(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	if st != (engine.Stats{}) {
		h.t.Errorf("left in the engine: %+v", st)
	}
}

// events returns the bus events of a type published so far.
func (h *harness) events(t events.Type) []events.Event {
	var out []events.Event
	for {
		select {
		case ev := <-h.sub.Ch:
			if ev.Type == t {
				out = append(out, ev)
			}
		default:
			return out
		}
	}
}

var _ = calling.KindExtension
