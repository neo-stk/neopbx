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

// The block and the inbound rule for anonymous callers take such a call; a
// block or a rule of the number itself does not, or it would tell who
// called.
func TestAHiddenCallerMeetsTheBlockAndTheRuleForAnonymousCallers(t *testing.T) {
	hidden := map[string]string{"Privacy": "id"}
	call := func(change func(*Routing)) (*routingHarness, CallRecord) {
		h := newRoutingHarness(t, change)
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, hidden)
		h.settle()
		h.advance(time.Second)
		return h, h.call("c1")
	}
	h, rec := call(func(r *Routing) { r.Blocked = []Block{{Pattern: "anonymous", Direction: "inbound"}} })
	if h.a1.Ringing() || rec.Outcome != OutcomeBlocked {
		t.Errorf("with a block for anonymous callers: rings %v, outcome %q", h.a1.Ringing(), rec.Outcome)
	}
	h, _ = call(func(r *Routing) { r.Blocked = []Block{{Pattern: "+494066969123", Direction: "inbound"}} })
	if !h.a1.Ringing() {
		t.Error("a block of the number refused the hidden call")
	}
	rule := func(pattern string) func(*Routing) {
		return func(r *Routing) {
			r.Inbound = []InboundRule{{ID: "7", DID: "+493023125001", Pattern: pattern, Destination: Ref{Kind: DestinationExtension, ID: "bob"}}}
		}
	}
	if h, _ = call(rule("anonymous")); !h.b1.Ringing() {
		t.Error("the rule for anonymous callers did not take the call")
	}
	if h, _ = call(rule("+494066969123")); h.b1.Ringing() {
		t.Error("a rule of the number took the hidden call")
	}
}

// For an hour after an emergency call, a hidden caller may be the emergency
// service calling back: neither the block nor the rule for anonymous
// callers keeps them from the person.
func TestAHiddenCallBackReachesThePerson(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Blocked = []Block{{Pattern: "anonymous", Direction: "inbound"}}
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
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "anonymous"}, nil)
	h.settle()
	if h.a1.Ringing() || h.b1.Ringing() {
		t.Error("the block for anonymous callers does not hold after the hour")
	}
}

// When Asterisk does not say whether the caller hides their number, nobody
// sees it, and the call is not refused for it.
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
}

// Over a bridge the same: the other server passes the caller's wish on, and
// the block for anonymous callers takes such a call.
func TestAHiddenCallerOverABridgeIsAnonymous(t *testing.T) {
	block := func(r *Routing) { r.Blocked = []Block{{Pattern: "anonymous", Direction: "inbound"}} }
	for _, caller := range []asterisk.Party{{Number: "anonymous"}, {Number: "+494066969123"}} {
		h := newRoutingHarness(t, withBridge(), block)
		other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
		other.CallIn("202", caller, map[string]string{"Privacy": "id"})
		h.settle()
		if h.b1.Ringing() {
			t.Errorf("%q: a blocked anonymous caller rings bob", caller.Number)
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
