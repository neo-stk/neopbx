package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// hides are the ways a line says that the caller withholds their number,
// each with the number still in the call (#2886).
var hides = []struct {
	what    string
	pres    string
	headers map[string]string
}{
	{"Asterisk read Privacy: id", "prohib_not_screened", nil},
	{"an anonymous From", "", map[string]string{"From": `"Anonymous" <sip:anonymous@anonymous.invalid>;tag=1`}},
	{"an anonymous From without a name", "", map[string]string{"From": `<sip:Anonymous@carrier-a.example>;tag=1`}},
	{"a From at anonymous.invalid", "", map[string]string{"From": `<sip:c8oqz84zk7z@anonymous.invalid;user=phone>;tag=1`}},
	{"a display name that says so", "", map[string]string{"From": `Anonymous <sip:04066969123@carrier-a.example>;tag=1`}},
	{"a Privacy header for the From", "", map[string]string{"From": `<sip:04066969123@carrier-a.example>;tag=1`, "Privacy": "user;id;critical"}},
	{"Privacy: header", "", map[string]string{"Privacy": "Header"}},
	{"Remote-Party-ID", "", map[string]string{"Remote-Party-ID": `"Max Weber" <sip:04066969123@carrier-a.example>;party=calling;screen=yes;privacy=full`}},
	{"Remote-Party-ID for the number", "", map[string]string{"Remote-Party-ID": `<sip:04066969123@carrier-a.example>;Privacy="uri"`}},
}

// names records the numbers a name was asked for.
type askedNames struct{ asked chan string }

func (a askedNames) CallerName(_ context.Context, _, number string) string {
	a.asked <- number
	return "Clara Fernhill"
}

// A caller who withholds their number is an anonymous one in the record, in
// what goes to the apps and web callers, on the phones and for the lookup,
// whichever way the line says it and whatever number it passes on (#2886).
func TestACallerWhoHidesTheirNumberIsAnonymousEverywhere(t *testing.T) {
	for _, tc := range hides {
		t.Run(tc.what, func(t *testing.T) {
			names := askedNames{make(chan string, 4)}
			sink := &hiddenSink{}
			h := newRoutingHarnessWith(t, func(c *Config) { c.CallerNames = names; c.Sink = sink })
			id := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Max Weber"}, tc.headers)
			if tc.pres != "" {
				if err := h.ast.SetVariable(t.Context(), id, "CALLERID(num-pres)", tc.pres); err != nil {
					t.Fatal(err)
				}
			}
			h.settle()
			if !h.a1.Ringing() {
				t.Fatal("alice does not ring")
			}
			if got := h.a1.ShownCaller(); got.Number != "anonymous" || got.Name != "" {
				t.Errorf("a1 shows %+v", got)
			}
			h.a1.Answer()
			h.advance(time.Second)
			if got := h.a1.ConnectedLine(); strings.Contains(got, "66969123") || strings.Contains(got, "Weber") {
				t.Errorf("a1 shows %q once it answered", got)
			}
			h.carrierA.HangUp()
			h.settle()
			rec := h.call("c1")
			if !rec.Anonymous || rec.CallerIDReceived != "anonymous" {
				t.Errorf("record received %q anonymous %v", rec.CallerIDReceived, rec.Anonymous)
			}
			if all := fmt.Sprintf("%+v %+v", rec, sink.seen); strings.Contains(all, "66969123") || strings.Contains(all, "Weber") {
				t.Errorf("the caller is in %s", all)
			}
			select {
			case n := <-names.asked:
				t.Errorf("a name was looked up for %q", n)
			default:
			}
			h.assertClean()
		})
	}
}

// hiddenSink keeps what the engine publishes.
type hiddenSink struct{ seen []CallSnapshot }

func (s *hiddenSink) Publish(ev LiveEvent) {
	if ev.Call != nil {
		s.seen = append(s.seen, *ev.Call)
	}
}

// A caller who hides nothing stays known, whatever else the headers say.
func TestACallerWhoHidesNothingIsKnown(t *testing.T) {
	for _, headers := range []map[string]string{
		nil,
		{"Privacy": "none"},
		{"Privacy": "session"},
		{"Privacy": "history;critical"},
		{"From": `"Anonymous Bakery" <sip:04066969123@carrier-a.example>;tag=1`},
		{"Remote-Party-ID": `<sip:04066969123@carrier-a.example>;party=calling;screen=yes;privacy=off`},
	} {
		h := newRoutingHarness(t, func(r *Routing) {
			r.Blocked = []Block{{Pattern: "anonymous", Direction: "inbound"}}
		})
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Max Weber"}, headers)
		h.settle()
		if got := h.a1.ShownCaller(); got.Number != "04066969123" || got.Name != "Max Weber" {
			t.Errorf("%v: a1 shows %+v", headers, got)
		}
		h.carrierA.HangUp()
		h.settle()
		if rec := h.call("c1"); rec.Anonymous || rec.From.Number != "+494066969123" {
			t.Errorf("%v: record from %+v, anonymous %v", headers, rec.From, rec.Anonymous)
		}
	}
}

// A hidden caller is blocked as an anonymous one and as the number the line
// passes on, in every form a block reads, and the row in the log is the same for
// both: nothing in it says which block it was, or who called. The rule for
// anonymous callers takes the call, and one for the number does not.
func TestAHiddenCallerMeetsTheBlocksAndTheRuleForAnonymousCallers(t *testing.T) {
	call := func(number string, change func(*Routing)) (*routingHarness, *hiddenSink, CallRecord) {
		sink := &hiddenSink{}
		h := newRoutingHarnessWith(t, func(c *Config) { c.Sink = sink }, change)
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: number, Name: "Max Weber"}, map[string]string{"Privacy": "id"})
		h.settle()
		h.advance(time.Second)
		return h, sink, h.call("c1")
	}
	block := func(b Block) func(*Routing) {
		return func(r *Routing) { b.Direction = "inbound"; r.Blocked = []Block{b} }
	}
	h, _, anonymous := call("04066969123", block(Block{Pattern: "anonymous"}))
	if h.a1.Ringing() || anonymous.Outcome != OutcomeBlocked {
		t.Errorf("with a block for anonymous callers: rings %v, outcome %q", h.a1.Ringing(), anonymous.Outcome)
	}
	for _, tc := range []struct {
		sent    string
		block   Block
		blocked bool
	}{
		{"04066969123", Block{Pattern: "+494066969123"}, true},
		{"04066969123", Block{Pattern: "040669*"}, true},
		{"04066969123x5", Block{Pattern: "+494066969123"}, true},
		{"04066969123", Block{Pattern: "+494066969123", DepartmentID: "d1"}, true},
		{"04066969123", Block{Pattern: "+494066969123", DepartmentID: "d2"}, false},
		{"04066969123", Block{Pattern: "+494066969124"}, false},
	} {
		h, sink, rec := call(tc.sent, block(tc.block))
		if h.a1.Ringing() == tc.blocked || (rec.Outcome == OutcomeBlocked) != tc.blocked {
			t.Errorf("%q with a block of %+v: rings %v, outcome %q", tc.sent, tc.block, h.a1.Ringing(), rec.Outcome)
		}
		if !tc.blocked {
			continue
		}
		h.assertClean()
		if got, want := fmt.Sprintf("%+v", rec), fmt.Sprintf("%+v", anonymous); got != want {
			t.Errorf("the record differs from an anonymous block's:\n%s\n%s", got, want)
		}
		if all := fmt.Sprintf("%+v %+v %v", rec, sink.seen, h.ast.Actions()); strings.Contains(all, "66969123") || strings.Contains(all, "Weber") {
			t.Errorf("the caller is in %s", all)
		}
	}
	rule := func(pattern string) func(*Routing) {
		return func(r *Routing) {
			r.Inbound = []InboundRule{{ID: "7", DID: "+493023125001", Pattern: pattern, Destination: Ref{Kind: DestinationExtension, ID: "bob"}}}
		}
	}
	if h, _, _ = call("04066969123", rule("anonymous")); !h.b1.Ringing() {
		t.Error("the rule for anonymous callers did not take the call")
	}
	if h, _, _ = call("04066969123", rule("+494066969123")); h.b1.Ringing() || !h.a1.Ringing() {
		t.Error("a rule of the number took the hidden call")
	}
}

// For an hour after an emergency call, a hidden caller may be the emergency
// service calling back: neither the blocks, for anonymous callers or for the
// number, nor the rule for anonymous callers keeps them from the person.
func TestAHiddenCallBackReachesThePerson(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Blocked = []Block{{Pattern: "anonymous", Direction: "inbound"}, {Pattern: "+494066969123", Direction: "inbound"}}
		r.Inbound = []InboundRule{{ID: "7", DID: "+493023125001", Pattern: "anonymous", Destination: Ref{Kind: DestinationExtension, ID: "bob"}}}
	})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	h.a1.HangUp()
	h.settle()
	for _, headers := range []map[string]string{nil, {"Privacy": "id"}} {
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: map[bool]string{true: "anonymous", false: "04066969123"}[headers == nil]}, headers)
		h.settle()
		if !h.a1.Ringing() || h.b1.Ringing() {
			t.Errorf("%v: a1 rings %v, b1 rings %v", headers, h.a1.Ringing(), h.b1.Ringing())
		}
		h.carrierA.HangUp()
		h.settle()
	}
	h.advance(EmergencyCallBackWindow + time.Minute)
	for _, number := range []string{"anonymous", "04066969123"} {
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: number}, map[string]string{"Privacy": "id"})
		h.settle()
		if h.a1.Ringing() || h.b1.Ringing() {
			t.Error("the blocks do not hold after the hour")
		}
	}
}

// When Asterisk does not say whether the caller hides their number, nobody
// sees it, and the call is not refused for it. A block of the number holds
// either way.
func TestACallerAsteriskSaysNothingAboutIsHiddenAndRings(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) { r.Blocked = []Block{{Pattern: "anonymous", Direction: "inbound"}} })
	id := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Max Weber"}, nil)
	h.ast.FailVariableReads(id, 1000)
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("alice does not ring")
	}
	if got := h.a1.ShownCaller(); got.Number != "anonymous" || got.Name != "" {
		t.Errorf("a1 shows %+v", got)
	}
	h = newRoutingHarness(t, func(r *Routing) { r.Blocked = []Block{{Pattern: "+494066969123", Direction: "inbound"}} })
	id = h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.ast.FailVariableReads(id, 1000)
	h.settle()
	if h.a1.Ringing() {
		t.Error("the block of the number does not hold")
	}
}

// When Asterisk does not forget who calls, the phones ring all the same and
// Asterisk is never asked to say who it is: no dial names the caller's channel,
// and no channel joins the bridge in a way that tells the others (#2886).
func TestACallerAsteriskDoesNotForgetIsShownToNobody(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fails int
		keeps bool
	}{
		{"never", 1000, true},
		{"only at first", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRoutingHarness(t)
			id := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Max Weber"}, map[string]string{"Privacy": "id"})
			h.ast.FailVariableWrites(id, tc.fails)
			h.settle()
			for _, p := range []*fake.Phone{h.a1, h.a2} {
				if got := p.ShownCaller(); !p.Ringing() || got.Number != "anonymous" || got.Name != "" {
					t.Errorf("%s rings %v and shows %+v", p.Endpoint(), p.Ringing(), got)
				}
				if ch := p.CallerChannel(); (ch == "") != tc.keeps {
					t.Errorf("the dial of %s names the caller's channel %q", p.Endpoint(), ch)
				}
			}
			h.a1.Answer()
			h.advance(time.Second)
			if !h.a1.TalksTo(h.carrierA) {
				t.Fatal("alice does not talk to the caller")
			}
			joins, quiet := 0, 0
			for _, a := range h.ast.Actions() {
				if strings.HasPrefix(a, "bridge-add ") {
					joins++
				}
				if strings.HasPrefix(a, "bridge-add-keep-names ") {
					quiet++
				}
			}
			if joins != 2 || tc.keeps != (quiet == joins) || !tc.keeps && quiet != 0 {
				t.Errorf("%d joins, %d of them tell nobody who is there", joins, quiet)
			}
			h.carrierA.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// While such a caller is on the server, the other calls go on as ever: Asterisk
// tells their phones who they talk to, and nobody waits for another try to hide
// that caller.
func TestACallerAsteriskDoesNotForgetLeavesOtherCallsAlone(t *testing.T) {
	h := newRoutingHarness(t)
	id := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Max Weber"}, map[string]string{"Privacy": "id"})
	h.ast.FailVariableWrites(id, 1000)
	h.settle()
	h.a1.Answer()
	h.advance(time.Second)
	before := len(h.ast.Actions())
	carol := Extension{ID: "carol", Number: "209", Name: "Carol", DepartmentID: "d1", OutboundCalls: OutboundAll}
	h.dir.AddExtension(carol)
	c1 := h.device(carol, "c1", fake.Behaviour{})
	h.b1.Dial("209")
	h.settle()
	c1.Answer()
	h.advance(time.Second)
	if !h.b1.TalksTo(c1) || !h.a1.TalksTo(h.carrierA) {
		t.Fatal("the calls do not talk")
	}
	joins := 0
	for _, a := range h.ast.Actions()[before:] {
		if strings.HasPrefix(a, "bridge-add ") {
			joins++
		}
		if strings.HasPrefix(a, "bridge-add-keep-names ") {
			t.Errorf("a join of another call tells nobody who is there: %s", a)
		}
	}
	if joins != 2 {
		t.Errorf("%d joins, want 2", joins)
	}
	h.b1.HangUp()
	h.carrierA.HangUp()
	h.settle()
	h.assertClean()
}

// Over a bridge the same: the other server passes the caller's wish on, and
// the block for anonymous callers takes such a call.
func TestAHiddenCallerOverABridgeIsAnonymous(t *testing.T) {
	for _, tc := range []struct{ caller, block string }{
		{"anonymous", "anonymous"}, {"+494066969123", "anonymous"}, {"+494066969123", "+494066969123"}, {"301", "301"},
	} {
		caller := asterisk.Party{Number: tc.caller}
		h := newRoutingHarness(t, withBridge(), func(r *Routing) { r.Blocked = []Block{{Pattern: tc.block, Direction: "inbound"}} })
		other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
		other.CallIn("202", caller, map[string]string{"Privacy": "id"})
		h.settle()
		if h.b1.Ringing() {
			t.Errorf("%q: a hidden caller rings bob in spite of the block of %q", tc.caller, tc.block)
		}
	}
	h := newRoutingHarness(t, withBridge())
	other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	other.CallIn("202", asterisk.Party{Number: "+494066969123", Name: "Max Weber"}, map[string]string{"Privacy": "id"})
	h.settle()
	if got := h.b1.ShownCaller(); got.Number != "anonymous" || got.Name != "" {
		t.Errorf("b1 shows %+v", got)
	}
	other.HangUp()
	h.settle()
	if rec := h.call("c1"); !rec.Anonymous || rec.CallerIDReceived != "anonymous" || rec.From.Number != "" || rec.From.Name != "" {
		t.Errorf("record %+v", rec)
	}
}
