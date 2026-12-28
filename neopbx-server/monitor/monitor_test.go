package monitor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

var start = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

// harness runs the engine with the monitor service on the fake Asterisk.
type harness struct {
	t       *testing.T
	clk     *clock.Manual
	ast     *fake.Fake
	dir     *engine.MemoryDirectory
	journal *engine.MemoryJournal
	eng     *engine.Engine
	s       *Service
	ids     int
	phones  map[string]*fake.Phone
	sink    *engine.MemorySink

	mu      sync.Mutex
	changes []Change
	// allow is what Authorize answers; nil allows.
	allow error
	tone  bool
	asked []string
}

type options struct {
	routing         *engine.Routing
	snoopEnterDelay time.Duration
}

func newHarness(t *testing.T, opts ...func(*options)) *harness {
	t.Helper()
	var o options
	for _, fn := range opts {
		fn(&o)
	}
	h := &harness{t: t, phones: map[string]*fake.Phone{}, sink: &engine.MemorySink{}}
	h.clk = clock.NewManual(start)
	h.ast = fake.New(h.clk, fake.Options{SnoopEnterDelay: o.snoopEnterDelay})
	h.dir = engine.NewMemoryDirectory()
	h.journal = engine.NewMemoryJournal()
	h.s = New(Options{
		Authorize: func(ctx context.Context, sup string, t engine.Target) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.asked = append(h.asked, sup+">"+t.Party.ExtensionID)
			return h.allow
		},
		Record: func(c Change) {
			h.mu.Lock()
			h.changes = append(h.changes, c)
			h.mu.Unlock()
		},
		Tone: func() bool {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.tone
		},
		Media: func(c *engine.Call, key string) []string { return []string{"sound:/" + key} },
	})
	codes := engine.NewDialCodes(engine.StaticDialCodes{
		{Code: "*80", Feature: FeatureListen}, {Code: "*81", Feature: FeatureWhisper}, {Code: "*82", Feature: FeatureBarge},
	})
	h.s.RegisterFeatures(codes)
	cfg := engine.Config{
		Asterisk:    h.ast,
		Directory:   h.dir,
		Journal:     h.journal,
		Sink:        h.sink,
		Clock:       h.clk,
		DialCodes:   codes,
		Logger:      slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		RingTimeout: 30 * time.Second,
		NewID: func() string {
			h.ids++
			return fmt.Sprintf("c%d", h.ids)
		},
	}
	if o.routing != nil {
		cfg.Routing = engine.StaticRouting{R: o.routing}
	}
	eng, err := engine.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.eng = eng
	h.s.Attach(eng)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = eng.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := h.eng.Sync(ctx); err != nil {
		h.t.Fatalf("sync: %v", err)
	}
}

// settleAsync waits for work that runs outside the loop (Await) to come
// back into it.
func (h *harness) settleAsync(cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		h.settle()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatal("condition not met")
		}
		time.Sleep(5 * time.Millisecond)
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

// ext adds an extension with one device.
func (h *harness) ext(id, number string) *fake.Phone {
	h.dir.AddExtension(engine.Extension{ID: id, Number: number, Name: "Ext " + number, DepartmentID: "d1"})
	h.dir.AddDevice(engine.Device{ID: "d" + id, ExtensionID: id})
	p := h.ast.AddPhone(engine.EndpointPrefix+"d"+id, asterisk.Party{Name: "Ext " + number, Number: number}, fake.Behaviour{})
	h.phones[id] = p
	return p
}

func (h *harness) changeKinds() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, c := range h.changes {
		k := c.Kind
		if c.Reason != "" {
			k += ":" + c.Reason
		}
		if c.Kind == "started" || c.Kind == "mode_changed" {
			k += ":" + string(c.Session.Mode)
		}
		out = append(out, k)
	}
	return out
}

func (h *harness) assertClean() {
	h.t.Helper()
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
}

// talking sets up an answered call from the caller 301 to the agent 201
// and the supervisor 900, and returns their phones.
func (h *harness) talking() (caller, agent, sup *fake.Phone) {
	h.t.Helper()
	caller, agent, sup = h.ext("k", "301"), h.ext("a", "201"), h.ext("s", "900")
	caller.Dial("201")
	h.settle()
	agent.Answer()
	h.settle()
	if !caller.TalksTo(agent) {
		h.t.Fatal("the call is not up")
	}
	return caller, agent, sup
}

// audible names the devices a phone hears, as PJSIP/<device id>.
func audible(p *fake.Phone) string {
	return strings.ReplaceAll(strings.Join(p.Audible(), ","), "PJSIP/"+engine.EndpointPrefix, "PJSIP/")
}

func (h *harness) waitForStart(supervisor *fake.Phone) {
	h.t.Helper()
	h.settleAsync(func() bool { return audible(supervisor) != "" && len(h.changeKinds()) > 0 })
}

func TestListenHearsBothAndNobodyHearsTheSupervisor(t *testing.T) {
	h := newHarness(t)
	caller, agent, sup := h.talking()
	sup.Dial("*80201")
	h.waitForStart(sup)
	if got := audible(sup); got != "PJSIP/da,PJSIP/dk" {
		t.Fatalf("supervisor hears %q, want both parties", got)
	}
	if got := audible(agent); got != "PJSIP/dk" {
		t.Fatalf("agent hears %q, want only the caller", got)
	}
	if got := audible(caller); got != "PJSIP/da" {
		t.Fatalf("caller hears %q, want only the agent", got)
	}
	if !caller.TalksTo(agent) {
		t.Fatal("the call listened to lost its audio")
	}
	if k := h.changeKinds(); !slices.Equal(k, []string{"started:listen"}) {
		t.Fatalf("changes %v", k)
	}
	if h.ast.Did("play") {
		t.Fatal("a tone played without the setting")
	}
	// The call listened to knows nothing of it.
	rec, _ := h.journal.Get("c1")
	for _, l := range rec.Legs {
		if l.Role == RoleSnoopForTest {
			t.Fatal("the snoop channel is a leg of the call listened to")
		}
	}
	for _, ev := range h.sink.Events() {
		if ev.Call != nil && ev.Call.ID == "c1" && ev.Type == engine.LiveCallChanged {
			t.Fatal("the call listened to changed")
		}
	}
	sup.HangUp()
	h.settle()
	mon, _ := h.journal.Get("c2")
	if mon.Outcome != engine.OutcomeAnswered || len(mon.Segments) == 0 {
		t.Fatalf("monitoring record %+v", mon)
	}
	seg := mon.Segments[len(mon.Segments)-1]
	if seg.Kind != "listen" || seg.Target != (engine.Ref{Kind: "call", ID: "c1"}) || seg.Detail != "a" {
		t.Fatalf("segment %+v", seg)
	}
	if k := h.changeKinds(); !slices.Equal(k, []string{"started:listen", "ended"}) {
		t.Fatalf("changes %v", k)
	}
	if !caller.TalksTo(agent) {
		t.Fatal("the call ended with the session")
	}
	caller.HangUp()
	h.assertClean()
}

// RoleSnoopForTest is the snoop role as the journal writes it.
const RoleSnoopForTest = engine.RoleSnoop

func TestWhisperReachesOnlyTheAgent(t *testing.T) {
	h := newHarness(t)
	caller, agent, sup := h.talking()
	sup.Dial("*81201")
	h.waitForStart(sup)
	if got := audible(sup); got != "PJSIP/da,PJSIP/dk" {
		t.Fatalf("supervisor hears %q", got)
	}
	if got := audible(agent); got != "PJSIP/dk,PJSIP/ds" {
		t.Fatalf("agent hears %q, want the caller and the supervisor", got)
	}
	if got := audible(caller); got != "PJSIP/da" {
		t.Fatalf("caller hears %q, want only the agent", got)
	}
	caller.HangUp()
	h.settle()
	// The supervisor's call ends with the call listened to.
	if sup.Calls() != 0 {
		t.Fatal("the supervisor is still connected")
	}
	if k := h.changeKinds(); !slices.Equal(k, []string{"started:whisper", "ended"}) {
		t.Fatalf("changes %v", k)
	}
	h.assertClean()
}

func TestBargeJoinsAllThree(t *testing.T) {
	h := newHarness(t)
	caller, agent, sup := h.talking()
	sup.Dial("*82201")
	h.waitForStart(sup)
	if got := audible(sup); got != "PJSIP/da,PJSIP/dk" {
		t.Fatalf("supervisor hears %q", got)
	}
	if got := audible(agent); got != "PJSIP/dk,PJSIP/ds" {
		t.Fatalf("agent hears %q", got)
	}
	if got := audible(caller); got != "PJSIP/da,PJSIP/ds" {
		t.Fatalf("caller hears %q", got)
	}
	agent.HangUp()
	h.settle()
	if sup.Calls() != 0 || caller.Calls() != 0 {
		t.Fatal("calls left after the agent hung up")
	}
	h.assertClean()
}

func TestSupervisorSwitchesModesWithKeys(t *testing.T) {
	h := newHarness(t)
	caller, agent, sup := h.talking()
	sup.Dial("*80201")
	h.waitForStart(sup)
	sup.SendDTMF("5")
	h.settle()
	if got := audible(agent); got != "PJSIP/dk,PJSIP/ds" {
		t.Fatalf("after 5 the agent hears %q", got)
	}
	if got := audible(caller); got != "PJSIP/da" {
		t.Fatalf("after 5 the caller hears %q", got)
	}
	sup.SendDTMF("6")
	h.settle()
	if got := audible(caller); got != "PJSIP/da,PJSIP/ds" {
		t.Fatalf("after 6 the caller hears %q", got)
	}
	sup.SendDTMF("4")
	h.settle()
	if got := audible(caller) + "|" + audible(agent); got != "PJSIP/da|PJSIP/dk" {
		t.Fatalf("after 4 the parties hear %q", got)
	}
	if k := h.changeKinds(); !slices.Equal(k, []string{"started:listen", "mode_changed:whisper", "mode_changed:barge", "mode_changed:listen"}) {
		t.Fatalf("changes %v", k)
	}
	// The API changes the mode too.
	if err := h.s.SetMode(context.Background(), "c2", Barge); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := audible(caller); got != "PJSIP/da,PJSIP/ds" {
		t.Fatalf("after the API's barge the caller hears %q", got)
	}
	ss, err := h.s.Sessions(context.Background())
	if err != nil || len(ss) != 1 || ss[0].Mode != Barge || ss[0].TargetCallID != "c1" || ss[0].SupervisorExtensionID != "s" {
		t.Fatalf("sessions %+v %v", ss, err)
	}
	if err := h.s.SetMode(context.Background(), "c1", Listen); !errors.Is(err, ErrNotSession) {
		t.Fatalf("a mode for a call that is no session: %v", err)
	}
	sup.HangUp()
	caller.HangUp()
	h.assertClean()
}

func TestRefusedWhenAuthorizeSaysNo(t *testing.T) {
	h := newHarness(t)
	h.allow = errors.New("no")
	caller, agent, sup := h.talking()
	sup.Dial("*82201")
	h.settleAsync(func() bool { return len(h.changeKinds()) > 0 })
	if k := h.changeKinds(); !slices.Equal(k, []string{"refused:not_allowed"}) {
		t.Fatalf("changes %v", k)
	}
	if got := audible(caller); got != "PJSIP/da" {
		t.Fatalf("caller hears %q", got)
	}
	if h.ast.Count("snoop") != 0 {
		t.Fatal("a snoop channel was made before the check")
	}
	if got := sup.Hears(); got != "silence" && !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "status.monitor_refused") {
		t.Fatalf("supervisor hears %q and no refusal played", got)
	}
	h.advance(30 * time.Second)
	if sup.Calls() != 0 {
		t.Fatal("refused call still up")
	}
	_ = agent
	caller.HangUp()
	h.assertClean()
}

// In multi-company mode the codes answer the same at every extension of
// another company: one prompt and the same live events. The audit log has
// the reason. Whoever may listen there listens, and that call is marked.
func TestTheCodesAnswerTheSameAtAnotherCompanysExtensions(t *testing.T) {
	h := newHarness(t, func(o *options) {
		ref := func(id string) engine.Ref { return engine.Ref{Kind: engine.DestinationExtension, ID: id} }
		o.routing = &engine.Routing{MultiCompany: true, Departments: map[engine.Ref]string{ref("a"): "d1", ref("k"): "d1", ref("b"): "d1", ref("s"): "d2"},
			DepartmentKinds: map[engine.DestinationKind]bool{engine.DestinationExtension: true}}
	})
	h.allow = errors.New("no")
	caller, _, sup := h.talking()
	h.ext("b", "202")
	h.dir.AddExtension(engine.Extension{ID: "s", Number: "900", Name: "Ext 900", DepartmentID: "d2"})
	for i, code := range []string{"*80201", "*80202"} {
		sup.Dial(code)
		h.settleAsync(func() bool { return len(h.changeKinds()) > i })
		h.advance(30 * time.Second)
	}
	if k := h.changeKinds(); !slices.Equal(k, []string{"refused:not_allowed", "refused:no_call"}) {
		t.Fatalf("changes %v", k)
	}
	did := strings.Join(h.ast.Actions(), "\n")
	if strings.Count(did, PromptNoCall) != 2 || strings.Contains(did, PromptRefused) {
		t.Errorf("the prompts differ: %s", did)
	}
	if one, two := h.sink.Types("c2"), h.sink.Types("c3"); len(one) == 0 || !slices.Equal(one, two) {
		t.Errorf("the live events differ: %v and %v", one, two)
	}
	one, _ := h.journal.Get("c2")
	two, _ := h.journal.Get("c3")
	if one.Outcome != two.Outcome || one.Cause != two.Cause || len(one.Segments) != len(two.Segments) || one.To.Name+two.To.Name != "" {
		t.Errorf("the records differ: %+v and %+v", one, two)
	}
	h.mu.Lock()
	h.allow = nil
	h.mu.Unlock()
	sup.Dial("*80201")
	h.waitForStart(sup)
	if audible(sup) == "" {
		t.Fatal("whoever may listen there hears nothing")
	}
	calls, err := h.eng.Calls(t.Context())
	if err != nil || !slices.ContainsFunc(calls, func(c engine.CallSnapshot) bool {
		return c.ID == "c4" && c.Monitor != nil && c.Monitor.CallID == "c1" && c.Monitor.DepartmentID == "d1"
	}) {
		t.Errorf("the session is not marked: %+v, %v", calls, err)
	}
	sup.HangUp()
	caller.HangUp()
	h.assertClean()
}

func TestNoCallToListenTo(t *testing.T) {
	h := newHarness(t)
	h.ext("a", "201")
	sup := h.ext("s", "900")
	sup.Dial("*80201")
	h.settle()
	if k := h.changeKinds(); !slices.Equal(k, []string{"refused:no_call"}) {
		t.Fatalf("changes %v", k)
	}
	if !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "status.monitor_no_call") {
		t.Fatalf("no prompt: %v", h.ast.Actions())
	}
	h.advance(30 * time.Second)
	// A number that is no extension, and the code alone.
	sup.Dial("*80999")
	h.settle()
	sup.Dial("*80")
	h.advance(30 * time.Second)
	if k := h.changeKinds(); !slices.Equal(k, []string{"refused:no_call", "refused:no_call", "refused:no_call"}) {
		t.Fatalf("changes %v", k)
	}
	h.assertClean()
}

func TestOwnCallIsRefused(t *testing.T) {
	h := newHarness(t)
	caller, agent, _ := h.talking()
	// The caller tries to listen to the agent it talks to from a second
	// device of its own.
	h.dir.AddDevice(engine.Device{ID: "dk2", ExtensionID: "k"})
	k2 := h.ast.AddPhone(engine.EndpointPrefix+"dk2", asterisk.Party{Number: "301"}, fake.Behaviour{})
	k2.Dial("*80201")
	h.settle()
	if k := h.changeKinds(); !slices.Equal(k, []string{"refused:not_allowed"}) {
		t.Fatalf("changes %v", k)
	}
	h.advance(30 * time.Second)
	caller.HangUp()
	_ = agent
	h.assertClean()
}

func TestToneTellsThePartiesWhenTheSettingAsks(t *testing.T) {
	h := newHarness(t)
	h.tone = true
	caller, _, sup := h.talking()
	sup.Dial("*80201")
	// The supervisor is bridged before the tone is played: wait for the play
	// itself, not for the supervisor hearing the call
	tone := func() bool {
		for _, a := range h.ast.Actions() {
			if strings.HasPrefix(a, "play") && strings.Contains(a, "tone.monitor") {
				return true
			}
		}
		return false
	}
	h.settleAsync(func() bool { return audible(sup) != "" && tone() })
	sup.HangUp()
	caller.HangUp()
	h.assertClean()
}

func TestAPISessionRingsTheSupervisorFirst(t *testing.T) {
	h := newHarness(t)
	caller, agent, sup := h.talking()
	id, err := h.s.Start(context.Background(), StartRequest{SupervisorExtensionID: "s", Mode: Whisper, CallID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !sup.Ringing() {
		t.Fatal("the supervisor's device does not ring")
	}
	if h.ast.Count("snoop") != 0 {
		t.Fatal("snoop before the supervisor answered")
	}
	sup.Answer()
	h.settle()
	if got := audible(agent); got != "PJSIP/dk,PJSIP/ds" {
		t.Fatalf("agent hears %q", got)
	}
	if got := audible(caller); got != "PJSIP/da" {
		t.Fatalf("caller hears %q", got)
	}
	h.mu.Lock()
	asked := len(h.asked)
	src := h.changes[0].Session.Source
	h.mu.Unlock()
	if asked != 0 || src != SourceAPI {
		t.Fatalf("the API's session asked Authorize %d times, source %q", asked, src)
	}
	if err := h.eng.HangUp(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !caller.TalksTo(agent) {
		t.Fatal("the call ended with the session")
	}
	caller.HangUp()
	h.assertClean()
}

func TestTargetPicksTheAnsweringParty(t *testing.T) {
	h := newHarness(t)
	caller, _, _ := h.talking()
	tg, err := h.s.Target(context.Background(), "c1", "", "s")
	if err != nil || tg.Party.ExtensionID != "a" || len(tg.Parties) != 2 {
		t.Fatalf("target %+v %v", tg, err)
	}
	if _, err := h.s.Target(context.Background(), "c1", "", "k"); !errors.Is(err, engine.ErrMonitorRefused) {
		t.Fatalf("a party's own call: %v", err)
	}
	if _, err := h.s.Target(context.Background(), "c9", "", "s"); !errors.Is(err, engine.ErrCallNotFound) {
		t.Fatalf("no call: %v", err)
	}
	caller.HangUp()
	h.assertClean()
}

func germany(t *testing.T) *numbering.Plan {
	p, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEmergencyCallIsNeverListenedTo(t *testing.T) {
	var r *engine.Routing
	h := newHarness(t, func(o *options) {
		r = &engine.Routing{
			Plan: germany(t),
			Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
				MainNumber: "+493023125000", Numbers: []string{"+493023125000"}, Domain: "carrier.example", NetworkHeader: "pai",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164, InboundFormat: numbering.FormatNational,
				InboundSource: "request_uri"}},
			Outbound:  []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
			Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
		}
		o.routing = r
	})
	agent, sup := h.ext("a", "201"), h.ext("s", "900")
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	agent.Dial("112")
	h.advance(2 * time.Second)
	if !agent.TalksTo(carrier) {
		t.Fatal("the emergency call is not up")
	}
	for _, code := range []string{"*80201", "*81201", "*82201"} {
		sup.Dial(code)
		h.advance(30 * time.Second)
	}
	if k := h.changeKinds(); !slices.Equal(k, []string{"refused:emergency", "refused:emergency", "refused:emergency"}) {
		t.Fatalf("changes %v", k)
	}
	if h.ast.Count("snoop") != 0 {
		t.Fatal("a snoop channel on an emergency call")
	}
	if _, err := h.s.Start(context.Background(), StartRequest{SupervisorExtensionID: "s", Mode: Listen, CallID: "c1"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	sup.Answer()
	h.settle()
	if h.ast.Count("snoop") != 0 || sup.Calls() != 0 {
		t.Fatal("the API listened to an emergency call")
	}
	agent.HangUp()
	h.assertClean()
}

// The agent moves the call to another device: the supervisor goes on
// hearing both, now through the new device (docs/own-devices.md).
func TestListeningFollowsTheAgentToAnotherDevice(t *testing.T) {
	h := newHarness(t)
	caller, agent, sup := h.talking()
	h.dir.AddDevice(engine.Device{ID: "da2", ExtensionID: "a"})
	agent2 := h.ast.AddPhone(engine.EndpointPrefix+"da2", asterisk.Party{Name: "Ext 201", Number: "201"}, fake.Behaviour{})
	sup.Dial("*80201")
	h.waitForStart(sup)
	if _, err := h.eng.MoveCall(context.Background(), engine.MoveRequest{CallID: "c1", ExtensionID: "a", DeviceID: "da2"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	agent2.Answer()
	h.settle()
	if !caller.TalksTo(agent2) || agent.Calls() != 0 {
		t.Fatal("the call did not move")
	}
	if got := audible(sup); got != "PJSIP/da2,PJSIP/dk" {
		t.Fatalf("supervisor hears %q after the move, want the new device and the caller", got)
	}
	if sup.Calls() != 1 {
		t.Fatal("the listening call ended")
	}
	if got := audible(caller); got != "PJSIP/da2" {
		t.Fatalf("caller hears %q", got)
	}
	sup.HangUp()
	caller.HangUp()
	h.assertClean()
}

// Asterisk 24 returns from POST /channels/{id}/snoop before the new snoop
// channel enters Stasis. Connecting, switching modes by DTMF or API, and
// following a moved party must wait for the snoop channel's StasisStart
// before bridging it (#629).
func TestMonitorWaitsForSnoopStasisStart(t *testing.T) {
	const delay = 5 * time.Millisecond
	h := newHarness(t, func(o *options) { o.snoopEnterDelay = delay })
	caller, agent, sup := h.talking()
	h.dir.AddDevice(engine.Device{ID: "da2", ExtensionID: "a"})
	agent2 := h.ast.AddPhone(engine.EndpointPrefix+"da2", asterisk.Party{Name: "Ext 201", Number: "201"}, fake.Behaviour{})

	// Initial barge connect waits for StasisStart.
	sup.Dial("*82201")
	h.settleAsync(func() bool { return h.ast.Count("snoop") == 1 })
	h.advance(delay)
	if got := audible(caller); got != "PJSIP/da,PJSIP/ds" {
		t.Fatalf("after initial barge caller hears %q, want agent and supervisor", got)
	}
	if got := audible(sup); got != "PJSIP/da,PJSIP/dk" {
		t.Fatalf("after initial barge supervisor hears %q, want agent and caller", got)
	}

	// Switching from barge to listen via DTMF waits for the new snoop's StasisStart.
	sup.SendDTMF("4")
	h.settle()
	h.advance(delay)
	if sup.Calls() != 1 {
		t.Fatal("supervisor call ended on DTMF mode switch")
	}
	if got := audible(sup); got != "PJSIP/da,PJSIP/dk" {
		t.Fatalf("after DTMF 4 supervisor hears %q, want both parties", got)
	}
	if got := audible(caller) + "|" + audible(agent); got != "PJSIP/da|PJSIP/dk" {
		t.Fatalf("after DTMF 4 parties hear %q", got)
	}

	// Rapid mode switches before the earlier snoop enters Stasis: only the
	// newest snoop is bridged and the superseded one does not end the session.
	sup.SendDTMF("5")
	h.settle()
	sup.SendDTMF("6")
	h.settle()
	h.advance(delay)
	if sup.Calls() != 1 {
		t.Fatal("supervisor call ended on rapid DTMF mode switches")
	}
	if got := audible(caller); got != "PJSIP/da,PJSIP/ds" {
		t.Fatalf("after rapid 5->6 caller hears %q, want agent and supervisor", got)
	}

	// API SetMode also waits for the new snoop's StasisStart.
	if err := h.s.SetMode(context.Background(), "c2", Listen); err != nil {
		t.Fatal(err)
	}
	h.advance(delay)
	if got := audible(caller) + "|" + audible(agent); got != "PJSIP/da|PJSIP/dk" {
		t.Fatalf("after API SetMode(listen) parties hear %q", got)
	}

	// Following a moved party also waits for the new snoop's StasisStart.
	if _, err := h.eng.MoveCall(context.Background(), engine.MoveRequest{CallID: "c1", ExtensionID: "a", DeviceID: "da2"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	agent2.Answer()
	h.settle()
	h.advance(delay)
	if sup.Calls() != 1 {
		t.Fatal("supervisor call ended when the agent moved")
	}
	if got := audible(sup); got != "PJSIP/da2,PJSIP/dk" {
		t.Fatalf("after move supervisor hears %q, want new device and caller", got)
	}

	sup.HangUp()
	caller.HangUp()
	_ = agent
	h.assertClean()
}

// If the target call hangs up before the initial snoop channel enters
// Stasis, the monitoring attempt is refused cleanly without leftovers.
func TestMonitorRefusesWhenTargetEndsBeforeSnoopStasisStart(t *testing.T) {
	const delay = 5 * time.Millisecond
	h := newHarness(t, func(o *options) { o.snoopEnterDelay = delay })
	caller, _, sup := h.talking()

	sup.Dial("*80201")
	h.settleAsync(func() bool { return h.ast.Count("snoop") == 1 })
	caller.HangUp()
	h.settle()
	h.advance(30 * time.Second)
	if k := h.changeKinds(); !slices.Equal(k, []string{"refused:no_call"}) {
		t.Fatalf("changes %v, want [refused:no_call]", k)
	}
	if sup.Calls() != 0 {
		t.Fatal("supervisor call still up after refusal")
	}
	h.assertClean()
}
