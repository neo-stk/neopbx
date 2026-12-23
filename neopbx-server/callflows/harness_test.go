package callflows

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The engine with call flows on the fake Asterisk. Alice (201) and Bob
// (202) have one phone each; flow 1 has the number 700, flow 2 the number
// 701. A call from the trunk to +493023125100 reaches flow 1.

type flows map[int64]*Running

func (f flows) Running(_ context.Context, id int64) (*Running, error) {
	r, ok := f[id]
	if !ok {
		return nil, ErrNotFound
	}
	if r.Program == nil {
		return r, ErrNotPublished
	}
	return r, nil
}

type directory struct {
	*engine.MemoryDirectory
	numbers map[string]int64
}

func (d directory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if id, ok := d.numbers[number]; ok {
		return engine.Destination{Kind: Kind, ID: fmt.Sprint(id), Number: number}, nil
	}
	return d.MemoryDirectory.ResolveNumber(ctx, number)
}

type hours map[string]engine.HoursState

func (h hours) HoursState(_ context.Context, id string, _ time.Time) (engine.HoursState, error) {
	return h[id], nil
}

// requests answers HTTP requests from a table, by URL.
type requests struct {
	mu      sync.Mutex
	answers map[string]Response
	seen    []Request
	block   bool
}

func (r *requests) Do(ctx context.Context, req Request) Response {
	r.mu.Lock()
	r.seen = append(r.seen, req)
	block := r.block
	res, ok := r.answers[req.URL]
	r.mu.Unlock()
	if block {
		<-ctx.Done()
		return Response{Err: ctx.Err()}
	}
	if !ok {
		return Response{Err: errors.New("connection refused")}
	}
	return res
}

func (r *requests) all() []Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Request(nil), r.seen...)
}

type mailer struct {
	mu   sync.Mutex
	sent []string
	fail bool
}

func (m *mailer) Send(_ context.Context, x Mail) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("no mail settings")
	}
	line := x.To + "|" + x.Subject + "|" + x.Body
	if x.Recording != "" {
		line += "|" + x.Recording
	}
	m.sent = append(m.sent, line)
	return nil
}

type phonebook map[string]LookupResult

func (p phonebook) Lookup(_ context.Context, _ int64, number string) (LookupResult, bool, error) {
	r, ok := p[number]
	return r, ok, nil
}

type speech struct{ heard string }

func (s speech) Synthesize(_ context.Context, language, text string) (string, error) {
	return "sound:/tts/" + language + "-" + strings.ReplaceAll(text, " ", "_"), nil
}

func (s speech) Recognize(_ context.Context, _, recording string) (string, error) {
	if s.heard == "" {
		return "", nil
	}
	return s.heard, nil
}

// external records calls sent to outside numbers.
type external struct{ refs *[]string }

func (e external) Resolve(_ *engine.Call, ref engine.Ref) (engine.Application, error) {
	*e.refs = append(*e.refs, string(ref.Kind)+":"+ref.ID)
	if id, ok := strings.CutPrefix(ref.ID, "back:"); ok {
		return backApp{flow: id}, nil
	}
	return endApp{}, nil
}

// backApp sends the call straight back to a flow, as a ring group, queue
// or voice menu whose destination is that flow.
type backApp struct{ flow string }

func (backApp) Name() string { return "back" }
func (b backApp) Enter(c *engine.Call) {
	c.SendTo(engine.Ref{Kind: Kind, ID: b.flow})
}
func (backApp) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (backApp) Timer(*engine.Call, string)                      {}
func (backApp) Leave(*engine.Call)                              {}

type endApp struct{}

func (endApp) Name() string { return "external" }
func (endApp) Enter(c *engine.Call) {
	c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
}
func (endApp) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (endApp) Timer(*engine.Call, string)                      {}
func (endApp) Leave(*engine.Call)                              {}

type harness struct {
	t          *testing.T
	clk        *clock.Manual
	ast        *fake.Fake
	dir        *engine.MemoryDirectory
	journal    *engine.MemoryJournal
	eng        *engine.Engine
	rt         *Runtime
	flows      flows
	hours      hours
	requests   *requests
	mailer     *mailer
	externals  []string
	traces     []TraceEvent
	alice, bob *fake.Phone
	trunk      *fake.Phone
	ids        int
	multi      bool
	routing    *engine.Routing
	dests      *engine.Destinations
	states     map[string]string
	// menus are voice menus the test runs beside its flows (ivr.Kind).
	menus ivrMenus
	cfg   engine.Config
	stop  context.CancelFunc
	done  chan struct{}
	// down makes the flows unreadable, as a database that does not answer.
	down atomic.Bool
	vars *memVars
}

// memVars keeps the flows' variables in memory, as the server's table.
// saves counts the writes; a call in broken has a row whose seal is
// broken; while gate is set, writes wait for it to close.
type memVars struct {
	mu     sync.Mutex
	rows   map[string][]byte
	saves  int
	broken map[string]bool
	gate   chan struct{}
}

func (m *memVars) SaveVars(_ context.Context, id string, vars []byte) error {
	m.mu.Lock()
	gate := m.gate
	m.mu.Unlock()
	if gate != nil {
		<-gate
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saves++
	m.rows[id] = append([]byte(nil), vars...)
	return nil
}

func (m *memVars) LoadVars(_ context.Context, id string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.rows[id]
	if ok && m.broken[id] {
		return nil, false, fmt.Errorf("%w: message authentication failed", ErrVarsUnreadable)
	}
	return b, ok, nil
}

// hold makes the writes wait until the returned func is called.
func (m *memVars) hold() func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	gate := make(chan struct{})
	m.gate = gate
	return func() {
		m.mu.Lock()
		m.gate = nil
		m.mu.Unlock()
		close(gate)
	}
}

func (m *memVars) row(id string) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]byte(nil), m.rows[id]...)
}

func (m *memVars) put(id string, b []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[id] = b
}

func (m *memVars) writes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.saves
}

func (m *memVars) DeleteVars(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, id)
	return nil
}

func (m *memVars) CallsWithVars(context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for id := range m.rows {
		ids = append(ids, id)
	}
	return ids, nil
}

func (m *memVars) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rows)
}

// flakyFlows are the test's flows, unreadable while down is set.
type flakyFlows struct{ h *harness }

func (f flakyFlows) Running(ctx context.Context, id int64) (*Running, error) {
	if f.h.down.Load() {
		return nil, errors.New("the database does not answer")
	}
	return f.h.flows.Running(ctx, id)
}

// ivrMenus gives the voice menus of a test.
type ivrMenus map[int64]ivr.Menu

func (m ivrMenus) Menu(_ context.Context, id int64) (ivr.Menu, error) {
	x, ok := m[id]
	if !ok {
		return ivr.Menu{}, ivr.ErrNotFound
	}
	return x, nil
}

var tones = map[string]float64{
	"ivr.welcome": 1000, "general.goodbye": 1100, "general.invalid_choice": 1200, "flow.enter_digits": 1300,
	"flow.not_available": 1400, "ivr.option_sales": 1500, "flow.say_number": 1600, "flow.record_after_tone": 1700, "tone.beep": 1800,
	"general.no_choice": 1900, "general.too_many_attempts": 2000,
}

// run publishes doc as flow 1 (and more docs as 2, 3, ...), checked.
func newHarness(t *testing.T, docs ...Document) *harness {
	t.Helper()
	h := &harness{t: t, flows: flows{}, hours: hours{}, requests: &requests{answers: map[string]Response{}}, mailer: &mailer{},
		states: map[string]string{}}
	numbers := map[string]int64{}
	for i, d := range docs {
		id := int64(i + 1)
		prog, fs := Check(d, Env{Secrets: []string{"api_key"}, Providers: Providers, TextToSpeech: true, SpeechToText: true})
		if HasErrors(fs) {
			t.Fatalf("flow %d has problems: %s", id, show(fs))
		}
		h.flows[id] = &Running{Flow: Flow{ID: id, Number: fmt.Sprint(699 + id), DepartmentID: 1, PublishedVersion: 1},
			Program: prog, Secrets: map[string]string{"api_key": "k-123-secret"}, Hosts: map[string]string{"api_key": "crm.example"}}
		numbers[fmt.Sprint(699+id)] = id
	}
	h.clk = clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC)) // a Wednesday
	h.ast = fake.New(h.clk, fake.Options{MediaLength: 2 * time.Second})
	h.dir = engine.NewMemoryDirectory()
	h.journal = engine.NewMemoryJournal()
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	routing := &engine.Routing{Plan: plan, AreaCode: "30", Hours: h.hours,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
			InboundFormat: numbering.FormatE164, InboundSource: "request_uri"}},
		DIDs: map[string]engine.DID{"+493023125100": {Number: "+493023125100", TrunkID: "1", DepartmentID: "1",
			Destination: engine.Ref{Kind: Kind, ID: "1"}}},
	}
	h.routing = routing
	h.vars = &memVars{rows: map[string][]byte{}, broken: map[string]bool{}}
	h.rt = &Runtime{Flows: flakyFlows{h}, Vars: h.vars, Speaker: ToneSpeaker{Dir: "/t", Tones: tones}, Requests: h.requests,
		Lookups: map[string]LookupProvider{"phonebook": phonebook{"+493023125017": {Name: "Ben Schulz", Company: "Fernhill IT"}}},
		Mailer:  h.mailer,
		Outbox:  &scriptMessages{},
		ExtensionState: func(id string) string {
			if s, ok := h.states[id]; ok {
				return s
			}
			return "idle"
		},
		Trace: func(_ string, ev TraceEvent) { h.traces = append(h.traces, ev) }}
	dests := engine.NewDestinations(30 * time.Second)
	dests.Register(Kind, h.rt)
	dests.Register(KindExternal, external{refs: &h.externals})
	h.menus = ivrMenus{}
	dests.Register(ivr.Kind, &ivr.Resolver{Menus: h.menus, Speaker: ivr.ToneSpeaker{Dir: "/t", Tones: tones},
		Extensions: func(context.Context) ([]engine.Extension, error) {
			return []engine.Extension{{ID: "alice", Number: "201", DepartmentID: "1"}, {ID: "bob", Number: "202", DepartmentID: "1"}}, nil
		}})
	h.dests = dests
	h.cfg = engine.Config{
		Asterisk: h.ast, Directory: directory{h.dir, numbers}, Journal: h.journal, Clock: h.clk,
		Routing: engine.StaticRouting{R: routing}, Destinations: dests,
		Logger: slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		NewID: func() string {
			h.ids++
			return fmt.Sprintf("c%d", h.ids)
		},
	}
	h.run()
	t.Cleanup(func() { h.rt.Wait(); h.stop(); <-h.done })
	for _, u := range []struct{ id, ext, name string }{{"alice", "201", "Alice"}, {"bob", "202", "Bob"}} {
		h.dir.AddExtension(engine.Extension{ID: u.id, Number: u.ext, Name: u.name, DepartmentID: "1"})
		h.dir.AddDevice(engine.Device{ID: u.id[:1] + "1", ExtensionID: u.id})
	}
	h.alice = h.ast.AddPhone("dev-a1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})
	h.bob = h.ast.AddPhone("dev-b1", asterisk.Party{Name: "Bob", Number: "202"}, fake.Behaviour{})
	h.trunk = h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	return h
}

func (h *harness) run() {
	h.t.Helper()
	eng, err := engine.New(h.cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	h.eng = eng
	// As the server: the kept variables are read before the engine starts
	if err := h.rt.PreloadVars(context.Background()); err != nil {
		h.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	h.stop, h.done = cancel, done
	go func() { _ = eng.Run(ctx); close(done) }()
}

// restart stops the engine as a server restart does and starts a fresh
// one on the same Asterisk and journal (#2016).
func (h *harness) restart() {
	h.t.Helper()
	h.rt.Wait()
	h.restartNow()
}

// restartNow restarts while the flow's requests may still be out.
func (h *harness) restartNow() {
	h.t.Helper()
	h.stop()
	<-h.done
	h.run()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

func (h *harness) settle() {
	h.t.Helper()
	for range 3 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := h.eng.Sync(ctx)
		cancel()
		if err != nil {
			h.t.Fatal(err)
		}
		h.rt.Wait()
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

// callIn places a call from the outside to flow 1's DID.
func (h *harness) callIn() {
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125017", Name: "Ben Schulz"}, nil)
	h.settle()
}

func (h *harness) record(id string) engine.CallRecord {
	h.t.Helper()
	r, ok := h.journal.Get(id)
	if !ok {
		h.t.Fatalf("no record of %s", id)
	}
	return r
}

// plays lists the prompts played so far by their tone, in order.
func (h *harness) plays() []string {
	var out []string
	for _, a := range h.ast.Actions() {
		if !strings.HasPrefix(a, "play ") {
			continue
		}
		f := strings.Fields(a)
		media := strings.Split(f[len(f)-1], ",")
		for i, m := range media {
			media[i] = strings.TrimPrefix(m, "sound:/t/")
		}
		out = append(out, strings.Join(media, "+"))
	}
	return out
}

func (h *harness) flowSegment(rec engine.CallRecord) engine.Segment {
	h.t.Helper()
	for _, s := range rec.Segments {
		if s.Kind == SegmentCallFlow {
			return s
		}
	}
	h.t.Fatalf("no call flow segment in %+v", rec.Segments)
	return engine.Segment{}
}

func (h *harness) ports() string {
	var out []string
	for _, ev := range h.traces {
		if ev.Event == "port" {
			out = append(out, ev.NodeID+"."+ev.Port)
		}
	}
	return strings.Join(out, " ")
}

func (h *harness) clean() {
	h.t.Helper()
	h.settle()
	if left := h.ast.Leftovers(); len(left) != 0 {
		h.t.Errorf("left in Asterisk: %v", left)
	}
	if st, _ := h.eng.Stats(context.Background()); st != (engine.Stats{}) {
		h.t.Errorf("left in the engine: %+v", st)
	}
}
