package livepush_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/livepush"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// directory is the engine's memory directory with the routing the hub
// asks for.
type directory struct{ *engine.MemoryDirectory }

func (directory) Holder(_ context.Context, id string, _ time.Time) (int64, error) {
	return strconv.ParseInt(id, 10, 64)
}

func (directory) Routing(context.Context) (*engine.Routing, error) { return &engine.Routing{}, nil }

// viewer is one browser: what it got, and the live calls it shows after
// applying each frame as the console does.
type viewer struct {
	frames, bytes, resyncs, events, biggest int
	calls                                   map[string]live.Call
	hub                                     *live.Hub
	sees                                    func(live.Call) bool
}

func (v *viewer) send(b []byte) {
	v.frames++
	v.bytes += len(b)
	var f struct {
		Type   string          `json:"type"`
		Call   *live.Call      `json:"call"`
		Events []*live.Message `json:"events"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		panic(err)
	}
	switch f.Type {
	case livepush.TypeResync:
		// The page loads GET /api/calls/live again.
		v.resyncs++
		v.calls = map[string]live.Call{}
		for _, c := range v.hub.Snapshot().Calls {
			if v.sees(c) {
				v.calls[c.ID] = c
			}
		}
		return
	case livepush.TypeBatch:
		v.events += len(f.Events)
		v.biggest = max(v.biggest, len(f.Events))
		for _, m := range f.Events {
			v.apply(m.Type, m.Call)
		}
	default:
		v.events++
		v.biggest = max(v.biggest, 1)
		v.apply(f.Type, f.Call)
	}
}

func (v *viewer) apply(typ string, c *live.Call) {
	if c == nil {
		return
	}
	if typ == live.TypeCallEnded {
		delete(v.calls, c.ID)
		return
	}
	v.calls[c.ID] = *c
}

// loadRun is 200 calls at once: 400 extensions in two departments, each
// with one phone, the callers dialling ten at a time every 250 ms, the
// callees answering after two seconds and talking for a minute. Three
// browsers watch: an owner, a manager of department 1, and the person
// at extension 1000.
type loadRun struct {
	clk     *clock.Manual
	eng     *engine.Engine
	hub     *live.Hub
	push    *livepush.Service
	sub     *events.Subscriber
	ctx     context.Context
	owner   *viewer
	manage  *viewer
	user    *viewer
	flushes int
}

const loadCalls = 200

func newLoadRun(tb testing.TB) *loadRun {
	tb.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	tb.Cleanup(cancel)
	clk := clock.NewManual(time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
	ast := fake.New(clk, fake.Options{})
	dir := directory{engine.NewMemoryDirectory()}
	bus := events.NewBus()
	hub := live.NewHub(live.Options{Bus: bus, Lookup: dir, Now: clk.Now})
	ids := 0
	eng, err := engine.New(engine.Config{
		Asterisk: ast, Directory: dir, Journal: engine.NewMemoryJournal(), Sink: hub, Clock: clk,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), RingTimeout: 30 * time.Second,
		NewID: func() string { ids++; return fmt.Sprintf("c%d", ids) },
	})
	if err != nil {
		tb.Fatal(err)
	}
	go hub.Run(ctx)
	go func() { _ = eng.Run(ctx) }()
	r := &loadRun{clk: clk, eng: eng, hub: hub, ctx: ctx, push: livepush.New(livepush.Options{}),
		sub: bus.SubscribeBuffered(live.BusType, 100000)}
	callers := make([]*fake.Phone, 0, loadCalls)
	for i := range 2 * loadCalls {
		id := fmt.Sprint(1000 + i)
		dept := fmt.Sprint(1 + i%2)
		dir.AddExtension(engine.Extension{ID: id, Number: id, Name: "Person " + id, DepartmentID: dept})
		dir.AddDevice(engine.Device{ID: "d" + id, ExtensionID: id, Name: "Desk"})
		b := fake.Behaviour{}
		if i >= loadCalls {
			b = fake.Behaviour{AnswerAfter: 2 * time.Second, HangUpAfter: time.Minute}
		}
		ph := ast.AddPhone(engine.EndpointPrefix+"d"+id, asterisk.Party{Name: "Person " + id, Number: id}, b)
		if i < loadCalls {
			callers = append(callers, ph)
		}
	}
	all := func(live.Call) bool { return true }
	r.owner = &viewer{calls: map[string]live.Call{}, hub: hub, sees: all}
	r.manage = &viewer{calls: map[string]live.Call{}, hub: hub, sees: func(c live.Call) bool { return c.DepartmentID == "1" }}
	r.user = &viewer{calls: map[string]live.Call{}, hub: hub, sees: func(c live.Call) bool { return slices.Contains(c.Accounts(), 1000) }}
	ownerGrants := access.TestGrants(map[int64][]string{1: {"call.view"}, 2: {"call.view"}})
	r.push.AddForTest(r.owner.send, ownerGrants, "")
	r.push.AddForTest(r.manage.send, access.TestGrants(map[int64][]string{1: {"call.view"}}), "")
	user := access.TestGrants(nil)
	user.AccountID = 1000
	r.push.AddForTest(r.user.send, user, "1000")
	// Callers dial ten at a time; the 200th call starts after five seconds.
	for i, ph := range callers {
		if i > 0 && i%10 == 0 {
			r.step(tb)
		}
		ph.Dial(fmt.Sprint(1000 + loadCalls + i))
	}
	return r
}

// step moves the clock by one flush interval, lets the engine and the
// hub finish, hands what the bus got to the push and flushes it.
func (r *loadRun) step(tb testing.TB) {
	tb.Helper()
	r.clk.Advance(livepush.FlushEvery)
	if err := r.eng.Sync(r.ctx); err != nil {
		tb.Fatal(err)
	}
	if err := r.hub.Sync(r.ctx); err != nil {
		tb.Fatal(err)
	}
	for {
		select {
		case ev := <-r.sub.Ch:
			r.push.Handle(ev.Payload.(*live.Message))
			continue
		default:
		}
		break
	}
	r.push.Flush()
	r.flushes++
}

func (r *loadRun) until(tb testing.TB, d time.Duration) {
	for range int(d / livepush.FlushEvery) {
		r.step(tb)
	}
}

func TestTwoHundredCallsMakeABoundedStream(t *testing.T) {
	r := newLoadRun(t)
	r.until(t, 5*time.Second)
	calls, err := r.eng.Calls(r.ctx)
	if err != nil || len(calls) != loadCalls {
		t.Fatalf("%d calls up, want %d (%v)", len(calls), loadCalls, err)
	}
	for _, v := range []*viewer{r.owner, r.manage, r.user} {
		if v.frames > r.flushes {
			t.Errorf("%d frames in %d flushes", v.frames, r.flushes)
		}
		if v.biggest > livepush.MaxBatch {
			t.Errorf("a frame held %d messages", v.biggest)
		}
	}
	if len(r.owner.calls) != loadCalls || len(r.manage.calls) != loadCalls/2 || len(r.user.calls) != 1 {
		t.Errorf("shown: owner %d, manager %d, user %d", len(r.owner.calls), len(r.manage.calls), len(r.user.calls))
	}
	for _, c := range r.owner.calls {
		if c.State != string(engine.CallTalking) {
			t.Fatalf("call %s shown as %s", c.ID, c.State)
		}
	}
	// The owner's stream per call: started and ringing go out in the
	// same flush and fold into one message; answered comes later.
	if per := float64(r.owner.events) / loadCalls; per > 2.5 {
		t.Errorf("%.1f messages per call for the owner", per)
	}
	if r.owner.bytes > 4_000_000 {
		t.Errorf("%d bytes for the owner", r.owner.bytes)
	}
	t.Logf("owner: %d frames, %d messages, %d bytes, %d resyncs; manager: %d frames; user: %d frames, %d messages",
		r.owner.frames, r.owner.events, r.owner.bytes, r.owner.resyncs, r.manage.frames, r.user.frames, r.user.events)

	// After a minute every call ends; the stream says so and stops.
	r.until(t, 61*time.Second)
	if len(r.owner.calls) != 0 || len(r.user.calls) != 0 {
		t.Errorf("still shown after the end: owner %d, user %d", len(r.owner.calls), len(r.user.calls))
	}
	before := r.owner.frames
	r.until(t, 5*time.Second)
	if r.owner.frames != before {
		t.Errorf("%d frames while nothing happened", r.owner.frames-before)
	}
}

func BenchmarkLivePushOf200Calls(b *testing.B) {
	var frames, bytes, messages int
	for b.Loop() {
		r := newLoadRun(b)
		r.until(b, 66*time.Second)
		frames += r.owner.frames
		bytes += r.owner.bytes
		messages += r.owner.events
	}
	b.ReportMetric(float64(frames)/float64(b.N), "frames/op")
	b.ReportMetric(float64(messages)/float64(b.N), "messages/op")
	b.ReportMetric(float64(bytes)/float64(b.N), "bytes/op")
}
