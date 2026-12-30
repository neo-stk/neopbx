package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// lastDial is an emergency call at its very last dial: line 1 by its address, where nothing comes
// back for slow, 0 for never. Line 2 rests, and both answer no check.
func lastDial(t *testing.T, slow, answers time.Duration) (*routingHarness, *checkedLines) {
	t.Helper()
	h, _, l := checkedHarness(t)
	onlyLines(h, "1", "2")
	for id, address := range map[string]string{"1": "sip:203.0.113.10:5060", "2": "sip:203.0.113.11:5060"} {
		line := h.r.Trunks[id]
		line.Address = address
		h.r.Trunks[id] = line
	}
	l.away["trk-1"], l.away["trk-2"] = true, true
	h.carrierA.SetNumber("112", saysNothing)
	if slow > 0 {
		h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: answers, FirstWordAfter: slow})
	}
	h.carrierB.SetNumber("112", saysNothing)
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		o := c.app.(*OutboundDial)
		o.Leave(c)
		first, second := o.d.Trunks[0], o.d.Trunks[1]
		*o = OutboundDial{d: o.d, emergency: true, forExtension: o.forExtension, forDevice: o.forDevice, next: len(o.d.Trunks), pass: 1,
			looked: true, until: h.eng.now(), // the call had its time
			resting: []TrunkChoice{first, second}, addressed: map[string]bool{hopEndpoint(second): true}}
		o.tryNext(c)
	}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	return h, l
}

// The very last line of an emergency call needs long for its first word: the call waits for it
// for as long as Asterisk repeats the call, and the caller hears the ringing tone.
func TestTheLastDialOfAnEmergencyCallWaitsForASlowLine(t *testing.T) {
	h, _ := lastDial(t, 20*time.Second, time.Second)
	for range 19 {
		h.advance(time.Second)
		if got := h.a1.Hears(); got != "ringback" {
			t.Fatalf("the caller hears %q", got)
		}
	}
	h.advance(3 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Errorf("the call does not wait for line 1: %+v", h.call("c1"))
	}
	h.overAndClean()
}

// Nothing ever comes back: the call ends after the 32 seconds, with the announcement.
func TestTheLastDialOfAnEmergencyCallEnds(t *testing.T) {
	h, _ := lastDial(t, 0, 0)
	h.advance(inviteLasts - time.Second)
	if h.call("c1").Ended() || h.carrierA.Calls() != 1 {
		t.Fatalf("the call left its last line: %+v", h.call("c1"))
	}
	h.advance(30 * time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed {
		t.Errorf("the call ended %q", rec.Outcome)
	}
	h.assertClean()
}

// Line 2 is back while line 1 has its long time: it is dialled at once, but not once line 1 has
// said anything.
func TestALineThatIsBackDuringTheLastDialHasTheCall(t *testing.T) {
	for _, said := range []bool{false, true} {
		h, l := lastDial(t, map[bool]time.Duration{true: 9 * time.Second}[said], 25*time.Second)
		h.advance(connectSilence + 3*time.Second)
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: 100 * time.Millisecond})
		l.mu.Lock()
		l.away["trk-2"] = false
		l.mu.Unlock()
		h.advance(quietAgain + ownFirst + 3*time.Second)
		if h.a1.TalksTo(h.carrierB) == said {
			t.Errorf("line 1 said something %v: the call is on line 2: %v", said, !said)
		}
		h.overAndClean()
	}
}

// The last line had its whole ring time before and said nothing, and line 1 never had it, since
// Asterisk refused it each time: line 1 has the long time.
func TestTheLongLastDialGoesToALineThatNeverHadItsTime(t *testing.T) {
	h, _ := lastDial(t, 10*time.Second, time.Second)
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		o := c.app.(*OutboundDial)
		o.Leave(c)
		first, second := o.d.Trunks[0], o.d.Trunks[1]
		o.leg, o.choice, o.resting = nil, TrunkChoice{}, []TrunkChoice{second, first}
		o.addressed, o.hadTime = map[string]bool{hopEndpoint(first): true}, map[string]bool{hopEndpoint(second): true}
		o.tryNext(c)
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(connectSilence + 3*time.Second)
	if h.carrierA.Calls() != 1 || h.carrierB.Calls() != 0 {
		t.Fatalf("line 1 has %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
	}
	h.advance(10 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Errorf("the call does not wait for line 1: %+v", h.call("c1"))
	}
	h.overAndClean()
}

// Line 2 is back during the long time of line 1 and refuses the call: line 1 is dialled again.
func TestTheLongLastDialIsNotLostToALineThatRefuses(t *testing.T) {
	h, l := lastDial(t, 0, 0)
	h.advance(connectSilence + 3*time.Second)
	h.carrierB.SetNumber("112", refuses)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second, FirstWordAfter: 12 * time.Second})
	l.mu.Lock()
	l.away["trk-2"] = false
	l.mu.Unlock()
	h.advance(quietAgain + ownFirst + 20*time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 1 {
		t.Errorf("line 2 was dialled %d times; the call: %+v", len(h.carrierB.Dials()), h.call("c1"))
	}
	h.overAndClean()
}

// A line that said nothing until Asterisk gave it up had its whole time.
func TestALineThatSaidNothingToTheEndHadItsTime(t *testing.T) {
	h, _ := lastDial(t, 0, 0)
	var o *OutboundDial
	if err := h.eng.Exec(t.Context(), func() { o = h.eng.calls["c1"].app.(*OutboundDial) }); err != nil {
		t.Fatal(err)
	}
	h.advance(inviteLasts + time.Second)
	if err := h.eng.Exec(t.Context(), func() {
		if !o.hadTime["trk-1"] || o.hadTime["trk-2"] {
			t.Errorf("the lines that had their time: %v", o.hadTime)
		}
	}); err != nil {
		t.Fatal(err)
	}
	h.overAndClean()
}

// Nothing came back during the long time, and line 1 answers the last check after it: it is
// dialled once more, as after a short last dial.
func TestTheLastLookFollowsTheLongLastDial(t *testing.T) {
	h, l := lastDial(t, 0, 0)
	if err := h.eng.Exec(t.Context(), func() { h.eng.calls["c1"].app.(*OutboundDial).looked = false }); err != nil {
		t.Fatal(err)
	}
	h.advance(inviteLasts - time.Second)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	l.mu.Lock()
	l.away["trk-1"] = false
	l.mu.Unlock()
	h.advance(5 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Errorf("line 1 is not dialled once more: %+v", h.call("c1"))
	}
	h.overAndClean()
}

// Asterisk does not answer the last dial of line 1 by its address, and the call used up its wait
// for Asterisk before: the line has that dial again.
func TestALastDialWithoutAnAnswerIsDialledAgain(t *testing.T) {
	h, _ := lastDial(t, 0, 0)
	port := &noAnswers{Port: h.ast, next: 2}
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		o := c.app.(*OutboundDial)
		o.Leave(c)
		h.eng.port = port
		first, second := o.d.Trunks[0], o.d.Trunks[1]
		*o = OutboundDial{d: o.d, emergency: true, forExtension: o.forExtension, forDevice: o.forDevice, next: len(o.d.Trunks), pass: 1,
			looked: true, silentUntil: h.eng.now(), resting: []TrunkChoice{first, second},
			addressed: map[string]bool{hopEndpoint(second): true}}
		o.tryNext(c)
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Errorf("line 1 is not dialled again: %+v", h.call("c1"))
	}
	h.overAndClean()
}

// Asterisk never answers a last dial: the line has it four times, and the call ends then.
func TestALastDialWithoutAnAnswerEndsAfterFourTries(t *testing.T) {
	h, _ := lastDial(t, 0, 0)
	port := &noAnswers{Port: h.ast, next: 1000}
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		o := c.app.(*OutboundDial)
		o.Leave(c)
		h.eng.port = port
		first, second := o.d.Trunks[0], o.d.Trunks[1]
		*o = OutboundDial{d: o.d, emergency: true, forExtension: o.forExtension, forDevice: o.forDevice, next: len(o.d.Trunks), pass: 1,
			looked: true, silentUntil: h.eng.now(), until: h.eng.now(), resting: []TrunkChoice{first, second},
			addressed: map[string]bool{hopEndpoint(second): true}}
		o.tryNext(c)
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(3 * time.Minute)
	if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed {
		t.Errorf("the call ended %q", rec.Outcome)
	}
	port.mu.Lock()
	defer port.mu.Unlock()
	if n := 1000 - port.next; n != 4 {
		t.Errorf("the line was dialled %d times", n)
	}
	h.assertClean()
}

// The server restarts in the middle of the long time: the next one stays at the line, which has
// the call once it answers.
func TestTheLongLastDialGoesOnAcrossARestart(t *testing.T) {
	h, _ := lastDial(t, 20*time.Second, time.Second)
	h.advance(connectSilence + 4*time.Second)
	dials := len(h.carrierA.Dials())
	h.restart(nil)
	if h.carrierA.Calls() != 1 {
		t.Fatalf("line 1 has %d calls after the restart: %v", h.carrierA.Calls(), h.ast.Leftovers())
	}
	h.advance(12 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierA.Dials()) != dials {
		t.Errorf("line 1 was dialled %d times more, and has the call %v: %+v", len(h.carrierA.Dials())-dials, h.a1.TalksTo(h.carrierA), h.call("c1"))
	}
	h.overAndClean()
}

// However many lines there are, up to what each needs for a whole turn, they are dialled in turn
// for 13 ring times: that keeps a call nobody takes under ten minutes.
func TestTheLinesAreDialledInTurnForThirteenRingTimes(t *testing.T) {
	h, _, _ := checkedHarness(t)
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		o := newEmergencyDial(Decision{Kind: DecideEmergency, Number: "112", Trunks: make([]TrunkChoice, 6)}, Extension{}, Device{})
		if most := o.mostTime(h.eng.calls["c1"]); most != 13*DefaultEmergencyRing {
			t.Errorf("six lines are dialled in turn for %s", most)
		}
	}); err != nil {
		t.Fatal(err)
	}
	h.overAndClean()
}
