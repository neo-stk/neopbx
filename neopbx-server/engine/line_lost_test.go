package engine

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A call Asterisk ended because the other side of its line was gone says so,
// and names nobody who ended it: a call out and one that came in, for both
// ways Asterisk learns it. A line that hangs up, and a phone here that is
// gone, are none (#2959).
func TestACallSaysThatItsLineWasGone(t *testing.T) {
	for _, tc := range []struct {
		name   string
		in     bool
		sip    int // 0 hangs up
		phone  bool
		result LegResult
		by     EndedBy
	}{
		{"out, no answer", false, 408, false, LegLineLost, EndedBySystem},
		{"out, no such call", false, 481, false, LegLineLost, EndedBySystem},
		{"in, no answer", true, 408, false, LegLineLost, EndedBySystem},
		{"in, no such call", true, 481, false, LegLineLost, EndedBySystem},
		{"out, hung up", false, 0, false, LegAnswered, EndedByCallee},
		{"in, hung up", true, 0, false, LegHungUp, EndedByCaller},
		{"out, the phone here is gone", false, 408, true, LegHungUp, EndedByCaller},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRoutingHarness(t)
			h.carrierA.SetNumber("04066969123", fake.Behaviour{AnswerAfter: time.Second})
			if tc.in {
				h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
				h.advance(time.Second)
				h.a1.Answer()
			} else {
				h.a1.Dial("04066969123")
			}
			h.advance(5 * time.Second)
			if !h.a1.TalksTo(h.carrierA) {
				t.Fatalf("no call: %+v", h.call("c1"))
			}
			ends := h.carrierA
			if tc.phone {
				ends = h.a1
			}
			if tc.sip == 0 {
				ends.HangUp()
			} else {
				ends.IsGone(tc.sip)
			}
			h.settle()
			rec := h.call("c1")
			leg := rec.Legs[0]
			if !tc.in && !tc.phone {
				leg = rec.Legs[1]
			}
			if leg.Result != tc.result || rec.EndedBy != tc.by || rec.Outcome != OutcomeAnswered {
				t.Errorf("the leg ended %q, the call %q by %q; want %q by %q", leg.Result, rec.Outcome, rec.EndedBy, tc.result, tc.by)
			}
		})
	}
}

// Asterisk never asks the line of an emergency call, and so never ends it for
// silence: the engine marks the line's channel of a dialled one and of a call
// that may be the emergency service calling back, and of no other (#2959).
func TestOnlyAnEmergencyCallsLineIsNeverAsked(t *testing.T) {
	h := newRoutingHarness(t)
	marked := func(what string, want string, on ...int) {
		t.Helper()
		app, err := h.ast.Application(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		lines := 0
		for _, id := range app.Channels {
			ch, err := h.ast.Channel(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			v, _ := h.ast.Variable(context.Background(), id, astconf.LineStaysVar)
			if !strings.Contains(ch.Name, "/"+TrunkEndpointPrefix) && !strings.Contains(ch.Name, "@"+TrunkEndpointPrefix) {
				if v != "" {
					t.Errorf("%s: the phone's channel %s is marked", what, ch.Name)
				}
				continue
			}
			lines++
			if v != want {
				t.Errorf("%s: %s has the mark %q, want %q", what, ch.Name, v, want)
			}
		}
		if n := append(on, 1)[0]; lines != n {
			t.Errorf("%s: %d channels on a line, want %d", what, lines, n)
		}
	}
	from := asterisk.Party{Number: "04066969123"}
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.carrierA.CallIn("03023125001", from, nil)
	h.settle()
	marked("an ordinary call in", "")
	h.carrierA.HangUp()
	h.settle()
	h.a1.Dial("04066969123")
	h.settle()
	marked("an ordinary call out", "")
	h.a1.HangUp()
	h.settle()
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	marked("an emergency call", "1")
	h.a1.HangUp()
	h.settle()
	// The failsafe learns from Asterisk when it was (#2976)
	at, err := h.ast.GlobalVariable(context.Background(), astconf.EmergencyAtVar)
	if want := strconv.FormatInt(h.eng.now().Unix(), 10); err != nil || at != want {
		t.Errorf("Asterisk has %q as the time of the last emergency call, want %q (%v)", at, want, err)
	}
	// One that started again has forgotten it and is told once more
	if err := h.ast.SetGlobalVariable(context.Background(), astconf.EmergencyAtVar, ""); err != nil {
		t.Fatal(err)
	}
	h.ast.Disconnect()
	h.settle()
	h.ast.Reconnect()
	h.settle()
	if again, err := h.ast.GlobalVariable(context.Background(), astconf.EmergencyAtVar); err != nil || again != at {
		t.Errorf("after a reconnect Asterisk has %q as the time of the last emergency call, want %q (%v)", again, at, err)
	}
	h.carrierA.CallIn("03023125001", from, nil)
	h.settle()
	marked("a call that may be the emergency service calling back", "1")
	h.a1.Answer()
	h.settle()
	h.a1.Transfer("04066969123")
	h.settle()
	marked("that call passed on to a number outside", "1", 2)
	h.carrierA.HangUp()
	h.settle()
}
