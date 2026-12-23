package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// traceOf writes a trace as "kind target:id result cause", one per line.
func traceOf(rec CallRecord) string {
	var out []string
	for _, s := range rec.Trace {
		l := string(s.Kind)
		if s.Target.Kind != "" {
			l += " " + string(s.Target.Kind) + ":" + s.Target.ID
		}
		if s.Result != "" {
			l += " " + s.Result
		}
		if s.Cause != 0 {
			l += fmt.Sprintf(" %d", s.Cause)
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// The trace of a call says what the engine decided: the rules that matched
// and the lines tried, with why each did not take the call (#537).
func TestTheTraceOfAnOutsideCallNamesTheRulesAndTheLines(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Outbound = []OutboundRule{{ID: "r0", TrunkIDs: []string{"9"}}, {ID: "r1", TrunkIDs: []string{"1", "2"}}}
		r.Trunks["9"] = Trunk{ID: "9", Outbound: true}
	})
	h.carrierA.SetNumber("+493023125100", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.carrierB.SetNumber("03023125100", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("03023125100")
	h.advance(5 * time.Second)
	h.a1.HangUp()
	h.settle()
	want := `dialled outbound
outbound_rule outbound_rule:r0 no_line
line trunk:9 disabled
outbound_rule outbound_rule:r1 used
line trunk:1 tried
line trunk:1 unavailable 34
line trunk:2 tried`
	if got := traceOf(h.journal.All()[0]); got != want {
		t.Errorf("the trace:\n%s\nwant:\n%s", got, want)
	}
	h.assertClean()
}

// An incoming call's trace names the inbound rule that took it, and the one
// before it that matched but is closed.
func TestTheTraceOfAnIncomingCallNamesTheRuleThatTookIt(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Hours = fixedHours{"7": HoursClosed}
		r.Inbound = []InboundRule{
			{ID: "i1", DID: "+493023125001", Pattern: "030*", Hours: Hours{Schedule: "7"}, Destination: Ref{Kind: DestinationExtension, ID: "alice"}},
			{ID: "i2", DID: "+493023125001", Pattern: "*", Destination: Ref{Kind: DestinationExtension, ID: "bob"}},
		}
	})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	h.carrierA.HangUp()
	h.settle()
	want := `number known
incoming_line trunk:1 taken
hours schedule:7 closed
inbound_rule inbound_rule:i1 closed_next
inbound_rule inbound_rule:i2 used
destination extension:bob`
	if got := traceOf(h.journal.All()[0]); got != want {
		t.Errorf("the trace:\n%s\nwant:\n%s", got, want)
	}
	h.assertClean()
}

// A call to a help line keeps no number and nothing it can be read from:
// neither the record nor its trace names the outbound rule, which may be
// there for that one number (decision P86).
func TestTheTraceOfAHelpLineCallNamesNoRule(t *testing.T) {
	s := newHelpLineHarness(t, "DE", func(r *Routing) {
		r.Outbound = []OutboundRule{{ID: "r116123", Prefix: "116123", TrunkIDs: []string{"1"}}}
	})
	s.carrier.SetNumber("116123", fake.Behaviour{AnswerAfter: time.Second})
	s.a1.Dial("116123")
	s.advance(2 * time.Second)
	s.a1.HangUp()
	s.settle()
	rec := s.call("c1")
	got := traceOf(rec)
	if !rec.HelpLine || rec.OutboundRuleID != "" || strings.Contains(got, "116123") {
		t.Errorf("rule %q, the trace:\n%s", rec.OutboundRuleID, got)
	}
	if !strings.Contains(got, "outbound_rule outbound_rule: used\nline trunk:1 tried") {
		t.Errorf("the trace no longer says a rule and a line took the call:\n%s", got)
	}
	s.noLeak("116123")
	s.assertClean()
}

// Whatever a caller of Trace hands over, a trace holds words of its lists
// and row ids only: no number, code, password or address.
func TestATraceHoldsNoFreeText(t *testing.T) {
	secret := "4711"
	got := CleanTrace([]TraceStep{
		{Kind: TraceForward, Target: Ref{Kind: "external_number", ID: "+493023125100"}, Result: "https://example.com/?token=" + secret},
		{Kind: TraceDestination, Target: Ref{Kind: DestinationParkCode, ID: secret}, Result: secret},
		{Kind: TraceDestination, Target: Ref{Kind: "invented", ID: secret}},
		{Kind: TraceKind(secret), Target: Ref{Kind: DestinationExtension, ID: "7"}},
		{Kind: TraceDestination, Target: Ref{Kind: DestinationExtension, ID: "7"}},
	}, false)
	want := "forward external_number:\ndestination park:\ndestination\ndestination extension:7"
	if s := traceOf(CallRecord{Trace: got}); s != want {
		t.Errorf("the trace:\n%s\nwant:\n%s", s, want)
	}
}

// A trace holds 200 steps, and one more that says the rest is missing,
// however long the call goes on deciding (#2778).
func TestATraceEndsAfterItsStepsAndSaysSo(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.user("alice", "201", "Alice Example"), h.user("bob", "202", "Bob Example")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(2 * time.Second)
	steps := func(n int) {
		t.Helper()
		if err := h.eng.WithCall(t.Context(), "c1", func(c *Call) error {
			for range n {
				c.Trace(TraceHours, Ref{Kind: DestinationSchedule, ID: "7"}, "open")
			}
			c.saveIfDirty()
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	check := func(when string, want int, cut bool) {
		t.Helper()
		got := CleanTrace(h.call("c1").Trace, false)
		if len(got) != want || (got[want-1].Kind == TraceCut) != cut {
			t.Fatalf("%s: %d steps, the last %+v; want %d, cut %v", when, len(got), got[len(got)-1], want, cut)
		}
	}
	steps(maxTraceSteps - len(h.call("c1").Trace))
	check("a full trace", maxTraceSteps, false)
	steps(300)
	check("a longer one", maxTraceSteps+1, true)
	b1.HangUp()
	h.settle()
}
