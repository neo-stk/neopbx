package forwarding_test

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The numbers come from the Bundesnetzagentur's ranges for made-up
// numbers (decision P24): Berlin +49 30 23125 xxx, Hamburg +49 40 66969
// xxx.

var start = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC) // a Monday

const (
	mobileAlice = "+493023125090"
	mobileBob   = "+493023125091"
	outsideNum  = "+494066969123"
)

// harness runs the engine with this package's destinations and dial codes
// on the fake Asterisk: four extensions in department d1, one trunk "1"
// with an outbound rule for every number and a DID for Alice.
type harness struct {
	t       *testing.T
	clk     *clock.Manual
	ast     *fake.Fake
	dir     *engine.MemoryDirectory
	src     *forwarding.MemorySource
	journal *engine.MemoryJournal
	routing *engine.Routing
	cfg     engine.Config
	eng     *engine.Engine
	stop    context.CancelFunc
	done    chan struct{}
	ids     int

	alice, bob, carol, dave engine.Extension
	a1, b1, c1, d1          *fake.Phone
	carrier                 *fake.Phone

	mu       sync.Mutex
	set      []string
	wakeable map[string]bool
	silent   map[string]bool
	// hasNow is engine.Config.HasNow by extension
	hasNow map[string][]string
}

func newHarness(t *testing.T, change ...func(*engine.Routing)) *harness {
	t.Helper()
	h := &harness{t: t, wakeable: map[string]bool{}, silent: map[string]bool{}}
	h.clk = clock.NewManual(start)
	h.ast = fake.New(h.clk, fake.Options{})
	h.dir = engine.NewMemoryDirectory()
	h.src = forwarding.NewMemorySource()
	h.journal = engine.NewMemoryJournal()
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	h.routing = &engine.Routing{
		Plan: plan,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
			MainNumber: "+493023125000", Numbers: []string{"+493023125000", "+493023125001"}, Domain: "carrier.example",
			NetworkHeader: "pai", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164,
			InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}},
		DIDs: map[string]engine.DID{"+493023125001": {Number: "+493023125001", TrunkID: "1", DepartmentID: "d1",
			Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "alice"}}},
		Outbound:  []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	for _, fn := range change {
		fn(h.routing)
	}
	dests := engine.NewDestinations(30 * time.Second)
	forwarding.Register(dests, forwarding.Options{Source: h.src})
	features := engine.NewDialCodes(engine.StaticDialCodes{
		{Code: "*30", Feature: forwarding.FeatureAvailable}, {Code: "*31", Feature: forwarding.FeatureAway},
		{Code: "*32", Feature: forwarding.FeatureDND}, {Code: "*33", Feature: forwarding.FeatureCustom1},
		{Code: "*34", Feature: forwarding.FeatureCustom2}, {Code: "*35", Feature: forwarding.FeatureDNDToggle},
	})
	forwarding.RegisterFeatures(features, h.src, func(id string, st forwarding.Status, code string) {
		h.mu.Lock()
		h.set = append(h.set, id+" "+string(st)+" "+code)
		h.mu.Unlock()
		h.src.SetStatus(id, st)
	})
	h.cfg = engine.Config{
		Asterisk: h.ast, Directory: h.dir, Journal: h.journal, Clock: h.clk,
		Logger:       slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelInfo})),
		RingTimeout:  30 * time.Second,
		Routing:      engine.StaticRouting{R: h.routing},
		Destinations: dests,
		DialCodes:    features,
		Wakeable:     func(id string) bool { return h.wakeable[id] },
		Silent:       func(id string) bool { return h.silent[id] },
		PushOff:      forwarding.PushOff(h.src, h.clk.Now),
		HasNow:       func(id string, _ time.Time) []string { return h.hasNow[id] },
		NewID: func() string {
			h.ids++
			return fmt.Sprintf("c%d", h.ids)
		},
	}
	h.startEngine()
	t.Cleanup(func() {
		h.stop()
		<-h.done
	})
	h.alice = h.user("alice", "201", "Alice")
	h.bob = h.user("bob", "202", "Bob")
	h.carol = h.user("carol", "203", "Carol")
	h.dave = h.user("dave", "204", "Dave")
	h.a1 = h.device(h.alice, "a1", fake.Behaviour{})
	h.b1 = h.device(h.bob, "b1", fake.Behaviour{})
	h.c1 = h.device(h.carol, "c1", fake.Behaviour{})
	h.d1 = h.device(h.dave, "d1", fake.Behaviour{})
	h.carrier = h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	return h
}

// startEngine runs a fresh engine on the harness's Asterisk.
func (h *harness) startEngine() {
	h.t.Helper()
	eng, err := engine.New(h.cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	h.eng, h.stop, h.done = eng, cancel, done
	go func() { _ = eng.Run(ctx); close(done) }()
}

// restart stops the engine and starts a fresh one that connects.
func (h *harness) restart() {
	h.t.Helper()
	h.stop()
	<-h.done
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

func (h *harness) user(id, ext, name string) engine.Extension {
	u := engine.Extension{ID: id, Number: ext, Name: name, DepartmentID: "d1", OutboundCalls: engine.OutboundAll}
	h.dir.AddExtension(u)
	return u
}

func (h *harness) device(u engine.Extension, id string, b fake.Behaviour) *fake.Phone {
	h.dir.AddDevice(engine.Device{ID: id, ExtensionID: u.ID, Name: id})
	return h.ast.AddPhone(engine.EndpointPrefix+id, asterisk.Party{Name: u.Name, Number: u.Number}, b)
}

// state saves a state for an extension, starting from the default.
func (h *harness) state(id string, fn func(*forwarding.State)) {
	st := forwarding.DefaultState(id)
	st.Profiles = map[forwarding.Status]forwarding.Profile{}
	for _, s := range forwarding.Statuses {
		st.Profiles[s] = forwarding.DefaultProfile(s)
	}
	fn(&st)
	h.src.Set(st)
}

// profile changes one status profile of a state.
func profile(st *forwarding.State, s forwarding.Status, fn func(*forwarding.Profile)) {
	p := st.Profile(s)
	fn(&p)
	if st.Profiles == nil {
		st.Profiles = map[forwarding.Status]forwarding.Profile{}
	}
	st.Profiles[s] = p
}

func to(kind, id string) *forwarding.Target { return &forwarding.Target{Kind: kind, ID: id} }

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

func (h *harness) call(id string) engine.CallRecord {
	h.t.Helper()
	r, ok := h.journal.Get(id)
	if !ok {
		h.t.Fatalf("no journal record for call %s", id)
	}
	return r
}

// segments writes a call's segments as "kind:extension:result" for
// comparisons.
func segments(r engine.CallRecord) string {
	var out []string
	for _, s := range r.Segments {
		out = append(out, s.Kind+":"+s.ExtensionID+":"+s.Result)
	}
	return strings.Join(out, " ")
}

func (h *harness) assertClean() {
	h.t.Helper()
	h.settle()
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
