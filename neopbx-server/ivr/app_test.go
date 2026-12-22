package ivr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The engine with menus on the fake Asterisk. Alice (201), Bob (202) and
// Carol (203) have one phone each; menus have numbers 5xx.

type menus map[int64]Menu

func (m menus) Menu(_ context.Context, id int64) (Menu, error) {
	x, ok := m[id]
	if !ok {
		return Menu{}, ErrNotFound
	}
	return x, nil
}

// directory resolves the menus' numbers besides the users.
type directory struct {
	*engine.MemoryDirectory
	menus menus
}

func (d directory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	for id, m := range d.menus {
		if m.Number == number {
			return engine.Destination{Kind: Kind, ID: fmt.Sprint(id), Number: number}, nil
		}
	}
	return d.MemoryDirectory.ResolveNumber(ctx, number)
}

type hours map[string]engine.HoursState

func (h hours) HoursState(_ context.Context, id string, _ time.Time) (engine.HoursState, error) {
	return h[id], nil
}

type harness struct {
	t                 *testing.T
	clk               *clock.Manual
	ast               *fake.Fake
	dir               *engine.MemoryDirectory
	journal           *engine.MemoryJournal
	eng               *engine.Engine
	menus             menus
	hours             hours
	alice, bob, carol *fake.Phone
	trunk             *fake.Phone
	speaker           ToneSpeaker
	ids               int
	routing           *engine.Routing
	dests             *engine.Destinations
	res               *Resolver
	cfg               engine.Config
	// users are the extensions callers may dial in a menu; nil is
	// alice, bob and carol of department 1.
	users []engine.Extension
	// down makes the menus unreadable, as a database that does not answer.
	down atomic.Bool
	stop context.CancelFunc
	done chan struct{}
}

const extBob = "202"

func dest(kind, id string) *calling.Destination { return &calling.Destination{Kind: kind, ID: id} }

func toExt(id string) *calling.Destination { return dest(calling.KindExtension, id) }

func newHarness(t *testing.T, ms ...Menu) *harness {
	t.Helper()
	h := &harness{t: t, menus: menus{}, hours: hours{}}
	for _, m := range ms {
		if m.TimeoutSeconds == 0 {
			m.TimeoutSeconds = 5
		}
		if m.MaxInvalid == 0 {
			m.MaxInvalid = 3
		}
		h.menus[m.ID] = m
	}
	h.clk = clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC))
	h.ast = fake.New(h.clk, fake.Options{MediaLength: 2 * time.Second})
	h.dir = engine.NewMemoryDirectory()
	h.journal = engine.NewMemoryJournal()
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	routing := &engine.Routing{Plan: plan, Hours: h.hours,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
			InboundFormat: numbering.FormatE164, InboundSource: "request_uri"}},
		DIDs: map[string]engine.DID{"+493023125100": {Number: "+493023125100", TrunkID: "1", DepartmentID: "1",
			Destination: engine.Ref{Kind: Kind, ID: "1"}}},
	}
	h.speaker = ToneSpeaker{Dir: "/t", Tones: map[string]float64{
		"ivr.welcome": 1550, "ivr.option_sales": 1700, "general.invalid_choice": 1900, "general.goodbye": 2000,
		"general.too_many_attempts": 2200, "ivr.dial_extension": 2500, "general.no_choice": 2700,
		"de:ivr.welcome": 2800,
	}, Language: true}
	res := &Resolver{Menus: flakyMenus{h}, Speaker: h.speaker, Recordings: &Recordings{Dir: "/r"},
		Extensions: func(context.Context) ([]engine.Extension, error) {
			if h.users != nil {
				return h.users, nil
			}
			return []engine.Extension{
				{ID: "alice", Number: "201", DepartmentID: "1"},
				{ID: "bob", Number: "202", DepartmentID: "1"},
				{ID: "carol", Number: "2030", DepartmentID: "1"},
			}, nil
		}}
	dests := engine.NewDestinations(30 * time.Second)
	dests.Register(Kind, res)
	h.routing, h.dests, h.res = routing, dests, res
	h.cfg = engine.Config{
		Asterisk: h.ast, Directory: directory{h.dir, h.menus}, Journal: h.journal, Clock: h.clk,
		Routing: engine.StaticRouting{R: routing}, Destinations: dests,
		Logger: slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		NewID: func() string {
			h.ids++
			return fmt.Sprintf("c%d", h.ids)
		},
	}
	h.run()
	t.Cleanup(func() { h.stop(); <-h.done })
	for _, u := range []struct{ id, ext, name string }{{"alice", "201", "Alice"}, {"bob", "202", "Bob"}, {"carol", "2030", "Carol"}} {
		h.dir.AddExtension(engine.Extension{ID: u.id, Number: u.ext, Name: u.name, DepartmentID: "1"})
		h.dir.AddDevice(engine.Device{ID: u.id[:1] + "1", ExtensionID: u.id})
	}
	h.alice = h.ast.AddPhone("dev-a1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})
	h.bob = h.ast.AddPhone("dev-b1", asterisk.Party{Name: "Bob", Number: "202"}, fake.Behaviour{})
	h.carol = h.ast.AddPhone("dev-c1", asterisk.Party{Name: "Carol", Number: "2030"}, fake.Behaviour{})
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
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	h.stop, h.done = cancel, done
	go func() { _ = eng.Run(ctx); close(done) }()
}

// restart stops the engine as a server restart does and starts a fresh
// one on the same Asterisk and journal (#2016).
func (h *harness) restart() {
	h.t.Helper()
	h.stop()
	<-h.done
	h.run()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
}

// flakyMenus are the test's menus, unreadable while down is set.
type flakyMenus struct{ h *harness }

func (f flakyMenus) Menu(ctx context.Context, id int64) (Menu, error) {
	if f.h.down.Load() {
		return Menu{}, errors.New("the database does not answer")
	}
	return f.h.menus.Menu(ctx, id)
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

func (h *harness) record(id string) engine.CallRecord {
	h.t.Helper()
	r, ok := h.journal.Get(id)
	if !ok {
		h.t.Fatalf("no record of %s", id)
	}
	return r
}

// plays lists the tones of the playbacks so far, in order.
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

func ivrSegments(rec engine.CallRecord) []engine.Segment {
	var out []engine.Segment
	for _, s := range rec.Segments {
		if s.Kind == SegmentIVR {
			out = append(out, s)
		}
	}
	return out
}

func mainMenu() Menu {
	return Menu{ID: 1, Number: "500", DepartmentID: 1, Name: "Main",
		Greetings: []Greeting{{Prompt: "ivr.welcome"}},
		Options: []Option{
			{Key: "1", Action: ActionDestination, Destination: toExt("bob"), Prompt: "ivr.option_sales"},
			{Key: "9", Action: ActionEndCall},
		}}
}

func TestAKeySendsTheCallerToTheOptionsDestination(t *testing.T) {
	h := newHarness(t, mainMenu())
	h.alice.Dial("500")
	h.settle()
	if got := h.plays(); len(got) != 1 || got[0] != "1550+1700" {
		t.Fatalf("greeting: %v", got)
	}
	h.advance(time.Second)
	h.alice.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatal("bob does not ring after 1")
	}
	if !h.ast.Did("stop-playback") {
		t.Error("the greeting went on after the key")
	}
	h.bob.Answer()
	h.settle()
	// The caller was answered by the menu: Asterisk plays the ringing
	// tone into the call, which stops once Bob answers.
	if !h.ast.Did("stop-ring") || h.alice.Hears() != "PJSIP/dev-b1" {
		t.Errorf("after the answer the caller hears %s; actions %v", h.alice.Hears(), h.ast.Actions())
	}
	h.alice.HangUp()
	h.settle()
	rec := h.record("c1")
	segs := ivrSegments(rec)
	if rec.Outcome != engine.OutcomeAnswered || len(segs) != 1 || segs[0].Result != ResultKey || segs[0].Detail != "1" ||
		segs[0].Target != (engine.Ref{Kind: Kind, ID: "1"}) {
		t.Fatalf("record %s %+v", rec.Outcome, rec.Segments)
	}
	h.clean()
}

func TestDirectDialReachesAnExtensionAndWaitsForMoreDigits(t *testing.T) {
	m := mainMenu()
	m.DirectDial = true
	m.Options = append(m.Options, Option{Key: "2", Action: ActionDestination, Destination: toExt("alice")})
	h := newHarness(t, m)
	h.alice.Dial("500")
	h.settle()
	if got := h.plays(); got[0] != "1550+1700+2500" {
		t.Fatalf("the spoken menu does not say callers may dial an extension: %v", got)
	}
	// "2" is an option and the start of 202 and 2030: the menu waits.
	h.alice.SendDTMF("20")
	h.settle()
	if h.bob.Ringing() || h.carol.Ringing() {
		t.Fatal("rang before the number was complete")
	}
	h.alice.SendDTMF("2")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatal("202 does not ring")
	}
	h.alice.HangUp()
	h.settle()
	if segs := ivrSegments(h.record("c1")); segs[0].Result != ResultDirectDial || segs[0].Detail != "202" {
		t.Fatalf("segments %+v", segs)
	}
	h.clean()

	// "203" may become 2030: after the digit timeout it is no number and
	// counts as wrong; "2" alone after the timeout is the option.
	h.bob.Dial("500")
	h.settle()
	h.bob.SendDTMF("2")
	h.advance(3 * time.Second)
	if !h.alice.Ringing() {
		t.Fatal("option 2 did not take the call after the digit timeout")
	}
	h.bob.HangUp()
	h.settle()
	h.clean()
}

func TestNoKeyRepeatsTheMenuThenTakesTheTimeoutDestination(t *testing.T) {
	m := mainMenu()
	m.Repeats = 1
	m.TimeoutDestination = toExt("carol")
	h := newHarness(t, m)
	h.alice.Dial("500")
	h.advance(4*time.Second + 5*time.Second) // the greeting of two prompts, then the wait
	if n := len(h.plays()); n != 2 {
		t.Fatalf("the greeting played %d times after one timeout", n)
	}
	if h.carol.Ringing() {
		t.Fatal("left after the first timeout")
	}
	h.advance(4*time.Second + 5*time.Second)
	if !h.carol.Ringing() {
		t.Fatalf("the timeout destination does not ring: %v", h.plays())
	}
	h.alice.HangUp()
	h.settle()
	if segs := ivrSegments(h.record("c1")); segs[0].Result != ResultTimeout {
		t.Fatalf("segments %+v", segs)
	}
	h.clean()
}

func TestWrongKeysSayInvalidAndEndTheCallAfterTheLastTry(t *testing.T) {
	m := mainMenu()
	m.MaxInvalid = 2
	h := newHarness(t, m)
	h.alice.Dial("500")
	h.settle()
	h.alice.SendDTMF("7")
	h.settle()
	if got := h.plays(); got[len(got)-1] != "1900" {
		t.Fatalf("no invalid notice: %v", got)
	}
	if !h.ast.Did("stop-playback c1-p1") {
		t.Fatal("the greeting plays on under the notice")
	}
	h.advance(2 * time.Second) // the notice, then the greeting again
	if got := h.plays(); got[len(got)-1] != "1550+1700" {
		t.Fatalf("the menu does not play again: %v", got)
	}
	h.alice.SendDTMF("8")
	h.settle()
	if got := h.plays(); got[len(got)-1] != "2200" {
		t.Fatalf("no last notice: %v", got)
	}
	h.advance(2 * time.Second)
	if h.alice.Calls() != 0 {
		t.Fatal("the call goes on after the last wrong key")
	}
	rec := h.record("c1")
	if segs := ivrSegments(rec); segs[0].Result != ResultInvalid || segs[0].Detail != "7,8" || rec.Outcome != engine.OutcomeAnswered {
		t.Fatalf("record %s %+v", rec.Outcome, segs)
	}
	h.clean()
}

func TestNestedMenusGoDeeperAndBack(t *testing.T) {
	main := mainMenu()
	main.Options = append(main.Options, Option{Key: "2", Action: ActionDestination, Destination: dest(Kind, "2")})
	sub := Menu{ID: 2, Number: "501", DepartmentID: 1, Name: "Support", Greetings: []Greeting{{Prompt: "general.no_choice"}},
		Options: []Option{{Key: "*", Action: ActionBack}, {Key: "1", Action: ActionDestination, Destination: toExt("carol")}}}
	h := newHarness(t, main, sub)
	h.alice.Dial("500")
	h.settle()
	h.alice.SendDTMF("2")
	h.settle()
	h.alice.SendDTMF("*")
	h.settle()
	h.alice.SendDTMF("2")
	h.settle()
	h.alice.SendDTMF("1")
	h.settle()
	if !h.carol.Ringing() {
		t.Fatalf("carol does not ring; plays %v", h.plays())
	}
	h.alice.HangUp()
	h.settle()
	var path []string
	for _, s := range ivrSegments(h.record("c1")) {
		path = append(path, s.Target.ID+":"+s.Result+":"+s.Detail)
	}
	if strings.Join(path, " ") != "1:key:2 2:back:* 1:key:2 2:key:1" {
		t.Fatalf("path %v", path)
	}
	h.clean()
}

func TestMenusThatSendCallersRoundEndTheCall(t *testing.T) {
	a := mainMenu()
	a.TimeoutDestination = dest(Kind, "2")
	a.Repeats = 0
	b := Menu{ID: 2, Number: "501", DepartmentID: 1, Name: "B", TimeoutDestination: dest(Kind, "1")}
	h := newHarness(t, a, b)
	h.alice.Dial("500")
	h.advance(10 * time.Minute)
	if h.alice.Calls() != 0 {
		t.Fatal("the call still goes round")
	}
	segs := ivrSegments(h.record("c1"))
	if len(segs) != MaxVisits+1 || segs[len(segs)-1].Result != ResultLoopLimit {
		t.Fatalf("%d segments, last %+v", len(segs), segs[len(segs)-1])
	}
	h.clean()
}

// A language rule's caller pattern written in international or national
// form picks the same callers as its E.164 form (#1944).
func TestALanguageRuleReadsThePatternInAnyForm(t *testing.T) {
	for _, pattern := range []string{"0043*", "+43*"} {
		t.Run(pattern, func(t *testing.T) {
			m := mainMenu()
			m.Greetings = []Greeting{{Prompt: "ivr.welcome"}, {Language: "de", Prompt: "ivr.welcome"}}
			m.LanguageRules = []LanguageRule{{CallerPattern: pattern, Language: "de"}}
			h := newHarness(t, m)
			h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+4310345678"}, nil)
			h.settle()
			// 2800 is the German greeting's tone
			if got := h.plays(); len(got) != 1 || !strings.HasPrefix(got[0], "2800") {
				t.Fatalf("an Austrian caller hears %v with the rule %s", got, pattern)
			}
			h.trunk.HangUp()
			h.settle()
			h.clean()
		})
	}
}

func TestTheLanguageComesFromTheCallersNumberOrAKey(t *testing.T) {
	m := mainMenu()
	m.Greetings = []Greeting{{Prompt: "ivr.welcome"}, {Language: "de", Prompt: "ivr.welcome"}}
	m.Options = []Option{{Key: "8", Action: ActionLanguage, Language: "de"}}
	m.LanguageRules = []LanguageRule{{CallerPattern: "+43*", Language: "de"}}
	h := newHarness(t, m)
	// A caller from Austria hears the German greeting.
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+4310345678"}, nil)
	h.settle()
	if got := h.plays(); len(got) != 1 || got[0] != "2800" {
		t.Fatalf("an Austrian caller hears %v", got)
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
	// A caller from Germany hears English, presses 8 and hears German.
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125999"}, nil)
	h.settle()
	h.trunk.SendDTMF("8")
	h.settle()
	got := h.plays()
	if got[len(got)-2] != "1550" || got[len(got)-1] != "2800" {
		t.Fatalf("after the language key: %v", got)
	}
	h.trunk.HangUp()
	h.settle()
	if segs := ivrSegments(h.record("c2")); segs[0].Result != ResultLanguage || len(segs) != 2 {
		t.Fatalf("segments %+v", segs)
	}
	h.clean()
}

func TestAnUploadedGreetingReplacesTheSpokenMenu(t *testing.T) {
	m := mainMenu()
	m.Greetings = []Greeting{{Prompt: "ivr.welcome", HasRecording: true}}
	h := newHarness(t, m)
	h.alice.Dial("500")
	h.settle()
	if got := h.plays(); len(got) != 1 || got[0] != "sound:/r/ivr-1-default" {
		t.Fatalf("plays %v", got)
	}
	h.alice.HangUp()
	h.clean()
}

func TestOutsideItsHoursTheMenuSendsTheCallOnWithoutAGreeting(t *testing.T) {
	m := mainMenu()
	m.ScheduleID, m.ClosedDestination = "7", toExt("carol")
	h := newHarness(t, m)
	h.hours["7"] = engine.HoursClosed
	h.alice.Dial("500")
	h.settle()
	if !h.carol.Ringing() || len(h.plays()) != 0 {
		t.Fatalf("carol ringing %v, plays %v", h.carol.Ringing(), h.plays())
	}
	h.alice.HangUp()
	h.clean()
	h.hours["7"] = engine.HoursOpen
	h.alice.Dial("500")
	h.settle()
	if h.carol.Ringing() || len(h.plays()) != 1 {
		t.Fatalf("open: carol ringing %v, plays %v", h.carol.Ringing(), h.plays())
	}
	h.alice.HangUp()
	h.clean()
}

func TestTheEndCallKeySaysGoodbye(t *testing.T) {
	h := newHarness(t, mainMenu())
	h.alice.Dial("500")
	h.settle()
	h.alice.SendDTMF("9")
	h.settle()
	if got := h.plays(); got[len(got)-1] != "2000" {
		t.Fatalf("plays %v", got)
	}
	h.advance(2 * time.Second)
	if h.alice.Calls() != 0 {
		t.Fatal("the call goes on")
	}
	h.clean()
}

func TestACallerWhoHangsUpInTheMenuLeavesNothing(t *testing.T) {
	h := newHarness(t, mainMenu())
	h.alice.Dial("500")
	h.settle()
	h.alice.HangUp()
	h.settle()
	if rec := h.record("c1"); rec.Outcome != engine.OutcomeCancelled {
		t.Errorf("outcome %s", rec.Outcome)
	}
	h.clean()
}

// A menu sends a call on only within its own company, also a call without
// a company of its own (one the server's default destination or a call
// flow of another department handed over): a key whose destination lies
// in another company ends the call instead.
func TestAMenuSendsACallOnOnlyWithinItsCompany(t *testing.T) {
	for _, where := range []string{"own company", "another company"} {
		t.Run(where, func(t *testing.T) {
			h := newHarness(t, mainMenu())
			bobs := "1"
			if where == "another company" {
				bobs = "2"
			}
			h.routing.MultiCompany = true
			h.routing.Departments = map[engine.Ref]string{
				{Kind: Kind, ID: "1"}:                          "1",
				{Kind: engine.DestinationExtension, ID: "bob"}: bobs,
			}
			h.routing.DepartmentKinds = map[engine.DestinationKind]bool{Kind: true, engine.DestinationExtension: true}
			// A number of the fake provider whose calls belong to no
			// department, to the menu
			h.routing.DIDs["+493023125101"] = engine.DID{Number: "+493023125101", TrunkID: "1", Destination: engine.Ref{Kind: Kind, ID: "1"}}
			h.trunk.CallIn("+493023125101", asterisk.Party{Number: "+493023125017"}, nil)
			h.settle()
			h.advance(time.Second)
			h.trunk.SendDTMF("1")
			h.settle()
			if h.bob.Ringing() != (where == "own company") {
				t.Fatalf("Bob in the %s rings: %v", where, h.bob.Ringing())
			}
			if where == "another company" {
				// The menu answered the caller: they hear why before the
				// end, as a queue's caller does (#1484)
				h.advance(5 * time.Second)
				if !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "tone:congestion") {
					t.Errorf("the refused caller heard nothing: %v", h.plays())
				}
				if rec := h.record("c1"); rec.EndedAt.IsZero() || rec.Outcome != engine.OutcomeNoRoute {
					t.Fatalf("the call did not end: %s", rec.Outcome)
				}
			} else {
				h.trunk.HangUp()
				h.settle()
			}
			h.clean()
		})
	}
}

// Every way a menu hands a call on keeps it in the menu's company, for a
// call without a company of its own: office hours, direct dial, the
// timeout destination and a language key's destination, besides the key
// above. Bob lies in another company, so none of them rings him, and the
// call ends refused.
func TestEveryMenuHandOverStaysInItsCompany(t *testing.T) {
	for _, tc := range []struct {
		name  string
		menu  func(m *Menu)
		hours bool
		act   func(h *harness)
	}{
		{name: "office hours", hours: true, menu: func(m *Menu) { m.ScheduleID, m.ClosedDestination = "7", toExt("bob") },
			act: func(h *harness) {}},
		{name: "direct dial", menu: func(m *Menu) { m.DirectDial = true },
			act: func(h *harness) { h.trunk.SendDTMF("202"); h.advance(5 * time.Second) }},
		{name: "timeout", menu: func(m *Menu) { m.TimeoutDestination = toExt("bob") },
			act: func(h *harness) { h.advance(time.Minute) }},
		{name: "language key", menu: func(m *Menu) {
			m.Greetings = []Greeting{{Prompt: "ivr.welcome"}, {Language: "de", Prompt: "ivr.welcome"}}
			m.Options = []Option{{Key: "8", Action: ActionLanguage, Language: "de", Destination: toExt("bob")}}
		}, act: func(h *harness) { h.trunk.SendDTMF("8") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := mainMenu()
			tc.menu(&m)
			h := newHarness(t, m)
			if tc.hours {
				h.hours["7"] = engine.HoursClosed
			}
			h.routing.MultiCompany = true
			h.routing.Departments = map[engine.Ref]string{
				{Kind: Kind, ID: "1"}:                          "1",
				{Kind: engine.DestinationExtension, ID: "bob"}: "2",
			}
			h.routing.DepartmentKinds = map[engine.DestinationKind]bool{Kind: true, engine.DestinationExtension: true}
			h.routing.DIDs["+493023125101"] = engine.DID{Number: "+493023125101", TrunkID: "1", Destination: engine.Ref{Kind: Kind, ID: "1"}}
			h.trunk.CallIn("+493023125101", asterisk.Party{Number: "+493023125017"}, nil)
			h.settle()
			h.advance(time.Second)
			tc.act(h)
			h.settle()
			if h.bob.Ringing() || h.bob.Calls() != 0 {
				t.Fatal("Bob in another company rings")
			}
			h.advance(10 * time.Second)
			if rec := h.record("c1"); rec.EndedAt.IsZero() || rec.Outcome != engine.OutcomeNoRoute {
				t.Fatalf("the call did not end refused: %s", rec.Outcome)
			}
			h.clean()
		})
	}
}

// A caller who reaches a department's menu over a bridge limited to that
// department reaches by direct dialling only what the bridge reaches: an
// extension of its department, not one of another (#2529). Other callers
// dial every extension, as before.
func TestABridgeCallerDialsInAMenuOnlyWhatTheBridgeReaches(t *testing.T) {
	m := mainMenu()
	m.DirectDial = true
	h := newHarness(t, m)
	h.users = []engine.Extension{{ID: "alice", Number: "201", DepartmentID: "1"}, {ID: "bob", Number: "202", DepartmentID: "2"}}
	h.routing.Departments = map[engine.Ref]string{{Kind: Kind, ID: "1"}: "1"}
	h.routing.Trunks["b7"] = engine.Trunk{ID: "b7", Name: "Berlin office", Enabled: true, Inbound: true, Outbound: true,
		Departments: map[string]int{"1": 0}, Bridge: &engine.BridgeLink{Prefix: "8", LocalID: "srvhere"}}
	other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{})
	dial := func(from *fake.Phone, number string) {
		t.Helper()
		if from == other {
			other.CallIn("500", asterisk.Party{Number: "301"}, nil)
		} else {
			from.Dial("500")
		}
		h.settle()
		h.advance(time.Second)
		from.SendDTMF(number)
		h.settle()
	}
	dial(other, "202")
	if h.bob.Ringing() {
		t.Fatal("a caller over a bridge limited to department 1 reached 202 of department 2")
	}
	other.HangUp()
	h.settle()
	h.clean()
	dial(other, "201")
	if !h.alice.Ringing() {
		t.Fatal("a caller over the bridge did not reach 201 of the menu's department")
	}
	other.HangUp()
	h.settle()
	h.clean()
	dial(h.alice, "202")
	if !h.bob.Ringing() {
		t.Fatal("an internal caller did not reach 202 from the menu")
	}
	h.alice.HangUp()
	h.settle()
	h.clean()
}
