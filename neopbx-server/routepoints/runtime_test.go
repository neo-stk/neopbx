package routepoints

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

var start = time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

// pointDirectory is a memory directory that knows route point numbers.
type pointDirectory struct {
	*engine.MemoryDirectory
	numbers map[string]engine.Ref
}

func (d *pointDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if ref, ok := d.numbers[number]; ok {
		return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
	}
	return d.MemoryDirectory.ResolveNumber(ctx, number)
}

type harness struct {
	t       *testing.T
	clk     *clock.Manual
	ast     *fake.Fake
	dir     *pointDirectory
	journal *engine.MemoryJournal
	eng     *engine.Engine
	rt      *Runtime
	db      *store.DB
	bus     *events.Bus
	offers  *events.Subscriber
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWith(t, nil)
}

// newHarnessWith is newHarness with the engine's routing data.
func newHarnessWith(t *testing.T, routing *engine.Routing) *harness {
	t.Helper()
	h := &harness{t: t, clk: clock.NewManual(start), journal: engine.NewMemoryJournal(), bus: events.NewBus(), db: storetest.Migrated(t)}
	h.ast = fake.New(h.clk, fake.Options{})
	h.dir = &pointDirectory{MemoryDirectory: engine.NewMemoryDirectory(), numbers: map[string]engine.Ref{}}
	h.offers = h.bus.SubscribeBuffered(BusType, 100)
	h.rt = NewRuntime(h.db, h.bus, nil)
	dests := engine.NewDestinations(30 * time.Second)
	h.rt.Register(dests)
	ids := 0
	cfg := engine.Config{
		Asterisk: h.ast, Directory: h.dir, Journal: h.journal, Clock: h.clk, RingTimeout: 30 * time.Second, Destinations: dests,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewID:  func() string { ids++; return fmt.Sprintf("c%d", ids) },
	}
	if routing != nil {
		cfg.Routing = engine.StaticRouting{R: routing}
	}
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.eng = eng
	h.rt.Attach(eng)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- eng.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return h
}

func (h *harness) settle() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.eng.Sync(ctx); err != nil {
		h.t.Fatal(err)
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

func (h *harness) user(id, number string, b fake.Behaviour) *fake.Phone {
	h.dir.AddExtension(engine.Extension{ID: id, Number: number, Name: "Person " + number, DepartmentID: "1"})
	h.dir.AddDevice(engine.Device{ID: id + "a", ExtensionID: id})
	return h.ast.AddPhone(engine.EndpointPrefix+id+"a", asterisk.Party{Name: "Person " + number, Number: number}, b)
}

// point stores a route point and makes its number known to the engine.
func (h *harness) point(number string, timeout int, fallback *calling.Destination) RoutePoint {
	h.t.Helper()
	var p RoutePoint
	err := h.db.InTx(context.Background(), func(tx *store.Tx) error {
		var err error
		p, err = Create(context.Background(), tx, Input{DepartmentID: 1, Number: number, Name: "Hotline " + number,
			TimeoutSeconds: timeout}, start)
		if err != nil || fallback == nil {
			return err
		}
		// the engine's extensions live in the memory directory, not the store
		_, err = tx.Exec(context.Background(), `UPDATE route_points SET fallback_destination_kind = ?, fallback_destination_id = ? WHERE id = ?`,
			fallback.Kind, fallback.ID, p.Key())
		return err
	})
	if err != nil {
		h.t.Fatal(err)
	}
	h.dir.numbers[number] = engine.Ref{Kind: Kind, ID: p.ID}
	return p
}

func (h *harness) segment(id string) engine.Segment {
	h.t.Helper()
	rec, ok := h.journal.Get(id)
	if !ok {
		h.t.Fatalf("no record of %s", id)
	}
	for _, s := range rec.Segments {
		if s.Kind == SegmentKind {
			return s
		}
	}
	h.t.Fatalf("call %s has no route point segment: %+v", id, rec.Segments)
	return engine.Segment{}
}

func TestAnApplicationRoutesAWaitingCall(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "200", fake.Behaviour{})
	callee := h.user("2", "201", fake.Behaviour{AnswerAfter: time.Second})
	p := h.point("250", 10, nil)
	caller.Dial("250")
	h.advance(500 * time.Millisecond)
	if got := caller.Hears(); got != "ringback" {
		t.Fatalf("the caller hears %q while the call waits", got)
	}
	select {
	case ev := <-h.offers.Ch:
		o := ev.Payload.(*Offer)
		if o.Call.Call.ID != "c1" || o.Call.RoutePointID != p.ID || o.Department != 1 || !o.Call.TimeoutAt.Equal(start.Add(10*time.Second)) {
			t.Fatalf("offer %+v", o)
		}
	default:
		t.Fatal("no offer on the bus")
	}
	if w := h.rt.Waiting(p.ID); len(w) != 1 || w[0].CallID != "c1" || w[0].From.Extension != "200" {
		t.Fatalf("waiting %+v", w)
	}
	ctx := context.Background()
	if err := h.rt.Route(ctx, "999", "c1", Target{Number: "201"}); !errors.Is(err, ErrNotWaiting) {
		t.Fatalf("routing through another route point: %v", err)
	}
	if err := h.rt.Route(ctx, p.ID, "c1", Target{Number: "250"}); !errors.Is(err, ErrTarget) {
		t.Fatalf("routing to itself: %v", err)
	}
	if err := h.rt.Route(ctx, p.ID, "c1", Target{Number: "201"}); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if !caller.TalksTo(callee) {
		t.Fatal("the caller does not talk to the target")
	}
	if s := h.segment("c1"); s.Result != ResultRouted || s.Detail != "extension:2" {
		t.Fatalf("segment %+v", s)
	}
	if w := h.rt.Waiting(p.ID); len(w) != 0 {
		t.Fatalf("a routed call still waits: %+v", w)
	}
	if err := h.rt.Route(ctx, p.ID, "c1", Target{Number: "201"}); !errors.Is(err, ErrNotWaiting) {
		t.Fatalf("routing a call twice: %v", err)
	}
}

func TestACallNobodyRoutesGoesToTheFallback(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "200", fake.Behaviour{})
	fallback := h.user("3", "202", fake.Behaviour{AnswerAfter: time.Second})
	h.point("250", 5, &calling.Destination{Kind: calling.KindExtension, ID: "3"})
	caller.Dial("250")
	h.advance(4 * time.Second)
	if fallback.Ringing() {
		t.Fatal("the fallback rings before the timeout")
	}
	h.advance(3 * time.Second)
	if !caller.TalksTo(fallback) {
		t.Fatal("the call did not go to the fallback")
	}
	if s := h.segment("c1"); s.Result != ResultTimeout {
		t.Fatalf("segment %+v", s)
	}
}

func TestACallNobodyRoutesEndsWithoutAFallback(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "200", fake.Behaviour{})
	h.point("250", 3, nil)
	caller.Dial("250")
	h.advance(4 * time.Second)
	rec, _ := h.journal.Get("c1")
	if caller.Calls() != 0 || rec.Outcome != engine.OutcomeNoAnswer {
		t.Fatalf("calls %d, outcome %s", caller.Calls(), rec.Outcome)
	}
}

func TestAnApplicationRejectsAWaitingCall(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "200", fake.Behaviour{})
	p := h.point("250", 10, nil)
	caller.Dial("250")
	h.advance(time.Second)
	if err := h.rt.Reject(context.Background(), p.ID, "c1"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	rec, _ := h.journal.Get("c1")
	if caller.Calls() != 0 || rec.Cause != asterisk.CauseRejected {
		t.Fatalf("calls %d, record %+v", caller.Calls(), rec)
	}
	if s := h.segment("c1"); s.Result != ResultRejected {
		t.Fatalf("segment %+v", s)
	}
}

func TestRoutingWithoutAnEngineSaysAsteriskIsOff(t *testing.T) {
	rt := NewRuntime(nil, nil, nil)
	if err := rt.Route(context.Background(), "1", "c1", Target{Number: "201"}); !errors.Is(err, ErrOff) {
		t.Fatalf("%v", err)
	}
}

func TestTheStoreChecksRoutePoints(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	try := func(in Input) error {
		return db.InTx(ctx, func(tx *store.Tx) error {
			_, err := Create(ctx, tx, in, start)
			return err
		})
	}
	if err := try(Input{DepartmentID: 1, Number: "250", Name: "Hotline", TimeoutSeconds: 301}); !errors.Is(err, ErrTimeout) {
		t.Errorf("timeout 301: %v", err)
	}
	if err := try(Input{DepartmentID: 1, Number: "250", Name: "Hotline", Fallback: &calling.Destination{Kind: calling.KindExtension, ID: "99"}}); err == nil {
		t.Error("a fallback that does not exist was taken")
	}
	if err := try(Input{DepartmentID: 1, Number: "250", Name: "Hotline"}); err != nil {
		t.Fatal(err)
	}
	if err := try(Input{DepartmentID: 1, Number: "250", Name: "Other"}); !errors.Is(err, calling.ErrNumberTaken) {
		t.Errorf("a taken number: %v", err)
	}
	e, taken, err := calling.Lookup(ctx, db, "250")
	if err != nil || !taken || e.Kind != Kind {
		t.Fatalf("the number space: %+v %v %v", e, taken, err)
	}
	if err := db.InTx(ctx, func(tx *store.Tx) error { _, err := Delete(ctx, tx, 1); return err }); err != nil {
		t.Fatal(err)
	}
	if _, taken, _ := calling.Lookup(ctx, db, "250"); taken {
		t.Error("the number stays taken after the delete")
	}
}

// A route point's fallback lies in the route point's company, also for a
// call without a company of its own: a fallback in another company ends
// the call instead.
func TestARoutePointsFallbackStaysInItsCompany(t *testing.T) {
	for _, where := range []string{"own company", "another company"} {
		t.Run(where, func(t *testing.T) {
			dept := "1"
			if where == "another company" {
				dept = "2"
			}
			r := &engine.Routing{MultiCompany: true,
				Departments:     map[engine.Ref]string{{Kind: engine.DestinationExtension, ID: "3"}: dept},
				DepartmentKinds: map[engine.DestinationKind]bool{engine.DestinationExtension: true}}
			h := newHarnessWith(t, r)
			// A caller of no department
			h.dir.AddExtension(engine.Extension{ID: "9", Number: "209", Name: "Person 209"})
			h.dir.AddDevice(engine.Device{ID: "9a", ExtensionID: "9"})
			caller := h.ast.AddPhone(engine.EndpointPrefix+"9a", asterisk.Party{Name: "Person 209", Number: "209"}, fake.Behaviour{})
			fallback := h.user("3", "202", fake.Behaviour{AnswerAfter: time.Second})
			h.point("250", 5, &calling.Destination{Kind: calling.KindExtension, ID: "3"})
			caller.Dial("250")
			h.advance(7 * time.Second)
			if caller.TalksTo(fallback) != (where == "own company") {
				t.Fatalf("the caller reached the fallback in the %s: %v", where, caller.TalksTo(fallback))
			}
			if where == "another company" && caller.Calls() != 0 {
				t.Fatal("the call did not end")
			}
		})
	}
}
