package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A number with tones after it goes out without them, and the tones
// follow once the outside number answers: each comma waits TonePause
// (#1234).
func TestTonesAfterTheNumberGoOutAfterTheAnswer(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.Dial("030 23125000,,5,1#")
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("no audio between the caller and the carrier")
	}
	if dials := h.carrierA.Dials(); len(dials) != 1 || dials[0].Number != "+493023125000" {
		t.Fatalf("carrier A got %+v", dials)
	}
	for _, step := range []struct {
		after time.Duration
		want  string
	}{
		{2*TonePause - 100*time.Millisecond, ""},
		{200 * time.Millisecond, "5"},
		{TonePause - 200*time.Millisecond, "5"},
		{200 * time.Millisecond, "51#"},
		{10 * TonePause, "51#"},
	} {
		h.advance(step.after)
		if got := h.carrierA.ReceivedDTMF(); got != step.want {
			t.Fatalf("the carrier got %q, want %q", got, step.want)
		}
	}
	if got := h.a1.ReceivedDTMF(); got != "" {
		t.Errorf("the caller got tones %q", got)
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.To.Number != "+493023125000" || rec.Outcome != OutcomeAnswered {
		t.Errorf("record to %q, outcome %s", rec.To.Number, rec.Outcome)
	}
	h.assertClean()
}

// An emergency number with tones after it is an emergency call, and the
// tones are never sent (#1234).
func TestAnEmergencyCallSendsNoTones(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.Dial("112,,5")
	h.advance(time.Second)
	if dials := h.carrierA.Dials(); len(dials) != 1 || dials[0].Number != "112" {
		t.Fatalf("carrier A got %+v", dials)
	}
	h.advance(10 * TonePause)
	if got := h.carrierA.ReceivedDTMF(); got != "" {
		t.Errorf("the emergency service got tones %q", got)
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); !rec.Emergency || rec.To.Number != "112" {
		t.Errorf("record emergency %v to %q", rec.Emergency, rec.To.Number)
	}
	h.assertClean()
}

// A call whose tones are still waiting sends none once it is an emergency
// call: Alice's outside call with tones after long pauses, which she
// transfers to 112 before they are due.
func TestACallThatBecameAnEmergencyCallSendsNoMoreTones(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.Dial("030 23125000,,,,5")
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("no audio between the caller and the carrier")
	}
	if err := h.eng.Transfer(context.Background(), "c1", "alice", "112"); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if rec := h.call("c1"); !rec.Emergency {
		t.Fatalf("the call sent to 112 is no emergency call: %+v", rec)
	}
	h.advance(10 * TonePause)
	if got := h.carrierA.ReceivedDTMF(); got != "" {
		t.Errorf("tones went into the emergency call: %q", got)
	}
	h.carrierA.HangUp()
	h.settle()
}

// What Decide reads from a dialled string: *31# shows the caller's number
// and #31# hides it (#1233), URI parameters and a send key are dropped,
// tones go with outside numbers only, and anything else after a comma is
// no number (#1234).
func TestDecideReadsTheDialledString(t *testing.T) {
	h := newRoutingHarness(t)
	ctx := context.Background()
	for _, c := range []struct {
		in        string
		anonymous bool
		kind      DecisionKind
		number    string
		tones     string
		hidden    bool
	}{
		{"*31#03023125000", false, DecideOutbound, "+493023125000", "", false},
		{"*31# 030 23125000", false, DecideOutbound, "+493023125000", "", false},
		{"*31#03023125000", true, DecideOutbound, "+493023125000", "", true},
		{"#31#03023125000", false, DecideOutbound, "+493023125000", "", true},
		{"03023125000;phone-context=+49", false, DecideOutbound, "+493023125000", "", false},
		{"03023125000#", false, DecideOutbound, "+493023125000", "", false},
		{"+49 30 23125000,,5", false, DecideOutbound, "+493023125000", ",,5", false},
		{"+49 30 23125000 x 5", false, DecideOutbound, "+493023125000", ",5", false},
		{"*31#03023125000,1", false, DecideOutbound, "+493023125000", ",1", false},
		{"03023125000,5p", false, DecideOutbound, "+493023125000", ",5,", false},
		{"03023125000 ext 5", false, DecideOutbound, "+493023125000", ",5", false},
		{"03023125000,5q", false, DecideUnknown, "", "", false},
		{"202,5", false, DecideInternal, "202", "", false},
		{"202#", false, DecideInternal, "202", "", false},
		{"*67 03023125000", false, DecideUnknown, "", "", false},
	} {
		d, err := h.eng.Route(ctx, "alice", "a1", c.in, c.anonymous)
		if err != nil || d.Kind != c.kind || d.Number != c.number || d.Tones != c.tones || d.Anonymous != c.hidden {
			t.Errorf("Route(%q, anonymous %v) = %s %q tones %q anonymous %v %v; want %s %q tones %q anonymous %v",
				c.in, c.anonymous, d.Kind, d.Number, d.Tones, d.Anonymous, err, c.kind, c.number, c.tones, c.hidden)
		}
	}
	h.assertClean()
}

// A dial code ended with a phone's send key runs as the code, and an
// emergency number ended with one is still an emergency call, even after a
// code someone saved that would take it as an argument (#1234).
func TestADialCodeMatchesWithoutTheSendKey(t *testing.T) {
	ran := 0
	var got FeatureCall
	features := NewDialCodes(StaticDialCodes{{Code: "*30", Feature: "status.available"}, {Code: "*31#", Feature: "x"}})
	features.Handle("status.available", false, func(c *Call, fc FeatureCall) Application {
		got = fc
		return endNow{&ran}
	})
	features.Handle("x", true, func(c *Call, fc FeatureCall) Application { return endNow{&ran} })
	h := newHarness(t, func(c *Config) {
		c.DialCodes = features
		c.Routing = StaticRouting{R: &Routing{Plan: germany(t), Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
			Trunks: map[string]Trunk{"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125000"}}}}
	})
	alice := h.user("alice", "201", "Alice")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("*30#")
	h.settle()
	if ran != 1 || got.Code.Feature != "status.available" {
		t.Fatalf("*30# ran %d, got %+v", ran, got)
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeFeature || rec.To.Number != "*30" {
		t.Fatalf("record %+v", rec)
	}
	a1.Dial("*31#112#")
	h.advance(2 * time.Second)
	if ran != 1 {
		t.Fatal("an emergency number ran a feature")
	}
	if d := carrier.Dials(); len(d) != 1 || d[0].Number != "112" || !a1.TalksTo(carrier) {
		t.Fatalf("the emergency call did not go out: %+v", d)
	}
	a1.HangUp()
	h.assertClean()
}
