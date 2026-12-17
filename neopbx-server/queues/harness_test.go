package queues

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

var start = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

// harness runs the engine with the queue Manager on the fake Asterisk
// and a manual clock.
type harness struct {
	t       testing.TB
	clk     *clock.Manual
	ast     *fake.Fake
	dir     *engine.MemoryDirectory
	journal *engine.MemoryJournal
	eng     *engine.Engine
	m       *Manager
	dests   *engine.Destinations
	stop    context.CancelFunc
	done    chan struct{}
	ids     int
	queues  []Queue
	breaks  map[string]bool

	opts Options
	cfg  engine.Config

	mu        sync.Mutex
	changes   []AgentChange
	published []LiveSummary
	notices   []Notice
	agentDev  map[string]*fake.Phone
}

func newHarness(t testing.TB, change ...func(*engine.Config)) *harness {
	t.Helper()
	h := &harness{t: t, breaks: map[string]bool{}, agentDev: map[string]*fake.Phone{}}
	h.clk = clock.NewManual(start)
	h.ast = fake.New(h.clk, fake.Options{})
	h.dir = engine.NewMemoryDirectory()
	h.journal = engine.NewMemoryJournal()
	h.opts = Options{
		Rand:   rand.New(rand.NewPCG(1, 2)),
		Logger: slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		Publish: func(s LiveSummary) {
			h.mu.Lock()
			h.published = append(h.published, s)
			h.mu.Unlock()
		},
		Persist: func(c AgentChange) {
			h.mu.Lock()
			h.changes = append(h.changes, c)
			h.mu.Unlock()
		},
		Notify: func(n Notice) {
			h.mu.Lock()
			h.notices = append(h.notices, n)
			h.mu.Unlock()
		},
	}
	h.m = New(h.opts)
	h.dests = engine.NewDestinations(30 * time.Second)
	h.m.Register(h.dests)
	cfg := engine.Config{
		Asterisk:     h.ast,
		Directory:    h.m.Directory(h.dir),
		Journal:      h.journal,
		Clock:        h.clk,
		Destinations: h.dests,
		Logger:       slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		RingTimeout:  30 * time.Second,
		NewID: func() string {
			h.ids++
			return fmt.Sprintf("c%d", h.ids)
		},
	}
	for _, fn := range change {
		fn(&cfg)
	}
	h.cfg = cfg
	h.run()
	t.Cleanup(func() {
		h.stop()
		<-h.done
	})
	return h
}

// run starts the engine of h.cfg and attaches the Manager.
func (h *harness) run() {
	h.t.Helper()
	eng, err := engine.New(h.cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	h.eng = eng
	ctx, cancel := context.WithCancel(context.Background())
	h.stop = cancel
	done := make(chan struct{})
	h.done = done
	go func() { defer close(done); _ = eng.Run(ctx) }()
	if err := h.m.Attach(context.Background(), eng); err != nil {
		h.t.Fatal(err)
	}
}

// restart stops the engine and the Manager as a server restart does and
// starts fresh ones on the same Asterisk, journal and clock. gap is the
// time the server was away, during what happens meanwhile. As in the
// server, the new Manager gets the queues only after the engine
// connected: call load for that (#2016).
func (h *harness) restart(gap time.Duration, during ...func()) {
	h.t.Helper()
	h.stop()
	<-h.done
	for _, fn := range during {
		fn()
	}
	h.clk.Set(h.clk.Now().Add(gap))
	h.m = New(h.opts)
	h.dests = engine.NewDestinations(30 * time.Second)
	h.m.Register(h.dests)
	h.cfg.Directory = h.m.Directory(h.dir)
	h.cfg.Destinations = h.dests
	h.run()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
}

type testWriter struct{ t testing.TB }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

func (h *harness) settle() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := h.eng.Sync(ctx); err != nil {
		h.t.Fatalf("sync: %v", err)
	}
}

// advance moves the clock one timer at a time.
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

// ext adds an extension with one device and returns its phone.
func (h *harness) ext(id, number string, b fake.Behaviour) *fake.Phone {
	h.dir.AddExtension(engine.Extension{ID: id, Number: number, Name: "Ext " + number})
	h.dir.AddDevice(engine.Device{ID: "d" + id, ExtensionID: id})
	p := h.ast.AddPhone(engine.EndpointPrefix+"d"+id, asterisk.Party{Name: "Ext " + number, Number: number}, b)
	h.agentDev[id] = p
	return p
}

// agents adds n agent extensions a1..an with numbers 201.. and returns
// their phones.
func (h *harness) agents(n int, b fake.Behaviour) []*fake.Phone {
	out := make([]*fake.Phone, n)
	for i := range n {
		out[i] = h.ext(fmt.Sprintf("a%d", i+1), fmt.Sprintf("%d", 201+i), b)
	}
	return out
}

// callers adds n caller extensions k1..kn with numbers 301..
func (h *harness) callers(n int) []*fake.Phone {
	out := make([]*fake.Phone, n)
	for i := range n {
		out[i] = h.ext(fmt.Sprintf("k%d", i+1), fmt.Sprintf("%d", 3001+i), fake.Behaviour{})
	}
	return out
}

// queue makes a queue with defaults and the agents a1..an logged in.
func (h *harness) queue(id, number string, s Strategy, agents int, change ...func(*Queue)) Queue {
	q := Queue{ID: id, Number: number, Name: "Queue " + id, Strategy: s, Ring: 15 * time.Second, StatsReset: ResetNever}
	for i := range agents {
		q.Agents = append(q.Agents, Agent{ExtensionID: fmt.Sprintf("a%d", i+1), Skill: 1, LoggedIn: true})
	}
	for _, fn := range change {
		fn(&q)
	}
	if err := q.Validate(); err != nil {
		h.t.Fatal(err)
	}
	return q
}

// load gives the manager the queues.
func (h *harness) load(qs ...Queue) {
	h.t.Helper()
	h.queues = qs
	if err := h.m.Load(context.Background(), Snapshot{Queues: qs, Breaks: h.breaks}); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
}

// ringing lists the agent extensions whose phone rings, sorted by id.
func (h *harness) ringing() []string {
	var out []string
	for i := 1; ; i++ {
		p, ok := h.agentDev[fmt.Sprintf("a%d", i)]
		if !ok {
			break
		}
		if p.Ringing() {
			out = append(out, fmt.Sprintf("a%d", i))
		}
	}
	return out
}

func (h *harness) live(id string) LiveQueue {
	h.t.Helper()
	l, err := h.m.Live(context.Background(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return l
}

func (h *harness) counters(id string) Counters { return h.live(id).Counters }

func (h *harness) rec(id string) engine.CallRecord {
	h.t.Helper()
	r, ok := h.journal.Get(id)
	if !ok {
		h.t.Fatalf("no record of call %s", id)
	}
	return r
}

// stopTimers ends the Manager's own timers so assertClean can count.
func (h *harness) assertClean() {
	h.t.Helper()
	// Let the timers that end by themselves (wrap-up, retries) run out.
	h.advance(time.Minute)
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
	var waiting int
	_ = h.eng.Exec(context.Background(), func() { waiting = len(h.m.waiting) })
	if waiting != 0 {
		h.t.Errorf("%d callers still wait", waiting)
	}
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
