package engine

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The providers of both lines answer checks and take no call. The caller hears the
// announcement after a time, and not the ringing tone for as long as they wait.
func TestAnEmergencyCallNobodyTakesEnds(t *testing.T) {
	for name, does := range map[string]fake.Behaviour{"they say nothing": saysNothing, "one rings now and then": rings} {
		t.Run(name, func(t *testing.T) {
			last := DefaultEmergencyRing
			h, _, _ := checkedHarness(t)
			endsAtTwoMinutes(h)
			onlyLines(h, "1", "2")
			h.carrierA.SetNumber("112", saysNothing)
			h.carrierB.SetNumber("112", saysNothing)
			h.a1.Dial("112")
			h.advance(twoLines - 20*time.Second)
			if h.a1.Calls() != 1 {
				t.Fatalf("the call ended early: %q", lineDials(h))
			}
			h.carrierA.SetNumber("112", does)
			h.carrierB.SetNumber("112", does)
			if !does.Unreachable {
				last = h.eng.cfg.OutboundRingTimeout
			}
			h.advance(20*time.Second + last + 15*time.Second)
			if h.a1.Calls() != 0 {
				t.Errorf("the call goes on: %q", lineDials(h))
			}
			if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed && (does.Unreachable || rec.Outcome != OutcomeNoAnswer) {
				t.Errorf("the call ended as %s, want the end with the announcement", rec.Outcome)
			}
			h.assertClean()
		})
	}
}

// A line that answers a moment before the time is over has the call, also after it.
func TestALineThatRingsAsTheTimeIsOverKeepsItsRingTime(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	late := fake.Behaviour{AnswerAfter: 20 * time.Second}
	h.carrierA.SetNumber("112", saysNothing)
	h.carrierB.SetNumber("112", saysNothing)
	h.a1.Dial("112")
	h.advance(225 * time.Second)
	h.carrierA.SetNumber("112", late)
	h.carrierB.SetNumber("112", late)
	h.advance(50 * time.Second)
	if !h.a1.TalksTo(h.carrierA) && !h.a1.TalksTo(h.carrierB) {
		t.Errorf("nobody has the call, dialled %q", lineDials(h))
	}
	h.overAndClean()
}

// Each line of a long route has its whole turn, however long that takes.
func TestEveryLineOfALongRouteHasItsTurn(t *testing.T) {
	h, _, _ := checkedHarness(t)
	h.eng.cfg.LineAnswers = func(context.Context, string, bool) (bool, error) { return false, nil }
	o := newEmergencyDial(Decision{Kind: DecideEmergency, Number: "112", Trunks: make([]TrunkChoice, 20)}, Extension{}, Device{})
	for i := range o.d.Trunks {
		o.d.Trunks[i].TrunkID = "1"
	}
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		if most, want := o.mostTime(h.eng.calls["c1"]), 20*(DefaultEmergencyRing+connectSilence); most != want {
			t.Errorf("twenty lines have %s, want %s", most, want)
		}
	}); err != nil {
		t.Fatal(err)
	}
	h.overAndClean()
}

// The last line rings for two minutes and nobody answers. Before the call ends, a line Asterisk
// refused has its try by address: its provider takes the call.
func TestARefusedLineIsDialledByItsAddressAfterTheLastOneRang(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1")
	onlyLines(h, "1", "2")
	line := h.r.Trunks["1"]
	line.Address = "sip:203.0.113.10:5060"
	h.r.Trunks["1"] = line
	l.away["trk-1"] = true
	h.carrierA.SetNumber("112", answers)
	h.carrierB.SetNumber("112", rings)
	h.a1.Dial("112")
	h.advance(h.eng.cfg.OutboundRingTimeout - 5*time.Second)
	if h.carrierB.Calls() != 1 {
		t.Fatalf("line 2 does not ring: %q", lineDials(h))
	}
	h.advance(60 * time.Second)
	wantTalk(t, h, h.carrierA, "by its address")
	h.overAndClean()
}

// twoLines is how long a call goes on over two lines from which nobody takes it, with the
// default ring times: 30 and 30, 30 and 32, and 120 seconds, and 8 each on top.
const twoLines = 258 * time.Second

// overdueHarness is an emergency call with two lines that have an address. Their providers
// say nothing, and answer the checks that checks lets them answer.
func overdueHarness(t *testing.T, checks func(endpoint string) bool) *routingHarness {
	t.Helper()
	return overdueLines(t, checks, "1", "2")
}

func overdueLines(t *testing.T, checks func(endpoint string) bool, lines ...string) *routingHarness {
	t.Helper()
	h, third, _ := checkedHarness(t)
	onlyLines(h, lines...)
	third.SetNumber("112", saysNothing)
	for _, id := range lines {
		line := h.r.Trunks[id]
		line.Address = "sip:203.0.113.1" + id + ":5060"
		h.r.Trunks[id] = line
	}
	h.stopEngine()
	h.cfg.LineAnswers = func(_ context.Context, at string, _ bool) (bool, error) { return checks(at), nil }
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("112", saysNothing)
	h.carrierB.SetNumber("112", saysNothing)
	h.a1.Dial("112")
	h.settle()
	return h
}

// byAddress lists the lines that were dialled by their address.
func byAddress(h *routingHarness) (lines []string) {
	for _, a := range h.ast.Actions() {
		if _, at, ok := strings.Cut(a, "PJSIP/trk-"); ok && strings.HasPrefix(a, "originate ") {
			if line, _, ok := strings.Cut(at, "/sip:"); ok {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func always(string) bool { return true }

// One line has its turn as the time is over, and the other one, whose provider answers checks,
// would have been next. It has one try by address before the call ends, and the call when it
// takes it then.
func TestASilentLineHasItsTryByAddressWhenTheTimeIsOver(t *testing.T) {
	for name, takes := range map[string]bool{"one takes the call": true, "none does": false} {
		t.Run(name, func(t *testing.T) {
			h := overdueHarness(t, always)
			h.advance(twoLines - time.Second)
			if by := byAddress(h); len(by) != 0 {
				t.Fatalf("dialled by address before the time was over: %q", by)
			}
			waits, line := h.carrierA, "1"
			if h.carrierA.Calls() > 0 {
				waits, line = h.carrierB, "2"
			}
			if takes {
				waits.SetNumber("112", answers)
			}
			h.advance(DefaultEmergencyRing + 3*connectSilence)
			if takes {
				wantTalk(t, h, waits, "by its address")
				h.overAndClean()
				return
			}
			if by := byAddress(h); !slices.Equal(by, []string{line}) || h.a1.Calls() != 0 {
				t.Errorf("dialled by address %q, want line %s once; the caller has %d calls", by, line, h.a1.Calls())
			}
			h.assertClean()
		})
	}
}

// A line that rings at its try by address, as the only one that ever did, has two minutes there:
// the emergency service may answer late.
func TestATryByAddressThatRingsHasTwoMinutes(t *testing.T) {
	h := overdueHarness(t, always)
	endsAtTwoMinutes(h)
	h.advance(twoLines - time.Second)
	for range 40 {
		if len(byAddress(h)) > 0 {
			break
		}
		h.advance(time.Second)
		h.carrierA.SetNumber("112", rings)
		h.carrierB.SetNumber("112", rings)
	}
	h.advance(h.eng.cfg.OutboundRingTimeout - 5*time.Second)
	if h.carrierA.Calls()+h.carrierB.Calls() != 1 {
		t.Fatalf("the try does not ring for two minutes: %q", byAddress(h))
	}
	h.advance(10 * time.Second)
	if h.a1.Calls() != 0 {
		t.Error("the try rings on")
	}
	h.advance(time.Minute)
	h.assertClean()
}

// Nobody is checked any more once the time is over, while the last line still rings.
func TestTheChecksStopWhenTheTimeIsOver(t *testing.T) {
	var asked atomic.Int64
	h := overdueHarness(t, func(string) bool { asked.Add(1); return true })
	h.advance(time.Minute)
	// The time is over two seconds after a line was dialled for its whole ring time
	for before := lineDials(h); lineDials(h) == before; {
		h.advance(time.Second)
	}
	if err := h.eng.Exec(t.Context(), func() {
		h.eng.calls["c1"].app.(*OutboundDial).until = h.clk.Now().Add(2 * time.Second)
	}); err != nil {
		t.Fatal(err)
	}
	before := asked.Load()
	h.advance(connectSilence)
	now := asked.Load()
	if before == 0 {
		t.Fatal("no line was checked before the time was over")
	}
	h.advance(DefaultEmergencyRing - connectSilence - 2*time.Second)
	if h.a1.Calls() != 1 || h.carrierA.Calls()+h.carrierB.Calls() != 1 {
		t.Fatal("the line did not keep its ring time")
	}
	if after := asked.Load(); after != now {
		t.Errorf("%d checks after the time was over", after-now)
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// The server restarts again and again during the call: each one goes on with the time the
// call has, and the caller hears the announcement when it would have without them.
func TestARestartDoesNotGiveTheCallItsTimeAnew(t *testing.T) {
	h := overdueHarness(t, always)
	for range 5 {
		h.advance(twoLines / 6)
		h.restart(nil)
	}
	h.advance(twoLines/6 - 10*time.Second)
	if h.a1.Calls() != 1 {
		t.Fatalf("the call ended early: %q", lineDials(h))
	}
	h.advance(10*time.Second + DefaultEmergencyRing + 3*connectSilence + inviteLasts)
	if h.a1.Calls() != 0 {
		t.Errorf("the call goes on: %q", lineDials(h))
	}
	h.advance(time.Minute)
	h.assertClean()
}

// The time of the call was over by the talk, and an old hang-up ends the line that answered.
// The call goes on with its next line, for a time of its own, also when that happens while no
// server runs.
func TestACallWhoseLineWasCutHasItsTimeAnew(t *testing.T) {
	for name, restart := range map[string]bool{"the server runs": false, "during a restart": true} {
		t.Run(name, func(t *testing.T) {
			h, line := leftAsItAnswers(t)
			h.carrierA.Answer()
			h.settle()
			wantTalk(t, h, h.carrierA, "before the hang-up")
			past := h.clk.Now().Add(-time.Second)
			if restart {
				h.restart(func() {
					editSnapshots(t, h, func(m map[string]any) { m["dial"].(map[string]any)["time_left"] = 0 })
					hangsUpLate(t, h, line)
				})
			} else {
				if err := h.eng.Exec(t.Context(), func() { h.eng.calls["c1"].unsure.dial.until = past }); err != nil {
					t.Fatal(err)
				}
				hangsUpLate(t, h, line)
			}
			h.advance(2 * time.Second)
			wantDials(t, h, "1 2")
			h.carrierB.Answer()
			h.settle()
			wantTalk(t, h, h.carrierB, "after the hang-up")
			h.overAndClean()
		})
	}
}

// changeDial changes the place of the dial in every saved state.
func changeDial(t *testing.T, h *routingHarness, f func(dial map[string]any)) {
	t.Helper()
	editSnapshots(t, h, func(m map[string]any) { f(m["dial"].(map[string]any)) })
}

func untilOf(t *testing.T, h *routingHarness) (until time.Time) {
	t.Helper()
	if err := h.eng.Exec(t.Context(), func() { until = h.eng.calls["c1"].app.(*OutboundDial).until }); err != nil {
		t.Fatal(err)
	}
	return until
}

// The server that takes a call over goes on with the time that is left, whatever its own clock
// says. It gives the call one ring time at least, and never more than a new call would have.
func TestTheTimeThatIsLeftCountsFromTheTakeover(t *testing.T) {
	for name, tc := range map[string]struct {
		clock time.Duration // how far the next server's clock is ahead
		saved any           // put into the saved state, nil for what is there
		least time.Duration
		most  time.Duration
	}{
		"as it was":                  {least: twoLines - 70*time.Second, most: twoLines - 50*time.Second},
		"its clock is an hour ahead": {clock: time.Hour, least: twoLines - 70*time.Second, most: twoLines - 50*time.Second},
		"nothing is left":            {saved: 0, least: DefaultEmergencyRing, most: DefaultEmergencyRing},
		"far too much is saved":      {saved: 1000000, least: time.Minute, most: twoLines},
	} {
		t.Run(name, func(t *testing.T) {
			h := overdueHarness(t, always)
			h.advance(time.Minute)
			h.restart(func() {
				if tc.saved != nil {
					changeDial(t, h, func(dial map[string]any) { dial["time_left"] = tc.saved })
				}
				h.clk.Advance(tc.clock)
			})
			if left := untilOf(t, h).Sub(h.clk.Now()); left < tc.least || left > tc.most {
				t.Errorf("%s are left, want %s to %s", left, tc.least, tc.most)
			}
			h.overAndClean()
		})
	}
}

// The server restarts every 15 seconds, while each line rings for longer and nothing of the
// call changes: the time that is left goes down all the same.
func TestTheTimeThatIsLeftIsSavedWhileALineRings(t *testing.T) {
	h := overdueHarness(t, always)
	h.advance(time.Minute)
	before := untilOf(t, h).Sub(h.clk.Now())
	for range 6 {
		h.advance(15 * time.Second)
		h.restart(nil)
	}
	// Each restart may give back the seconds since the last save
	if left := untilOf(t, h).Sub(h.clk.Now()); before-left < 45*time.Second {
		t.Errorf("after 90 seconds %s are left of %s", left, before)
	}
	h.overAndClean()
}

// One line had its try by address and the next one has it now, as the server restarts: the
// next server gives neither of them another.
func TestARestartGivesNoLineItsTryByAddressAgain(t *testing.T) {
	h := overdueLines(t, always, "1", "2", "3")
	h.advance(time.Minute)
	if err := h.eng.Exec(t.Context(), func() { h.eng.calls["c1"].app.(*OutboundDial).until = h.clk.Now() }); err != nil {
		t.Fatal(err)
	}
	for range 60 {
		if h.advance(time.Second); len(byAddress(h)) == 2 {
			break
		}
	}
	if by := byAddress(h); len(by) != 2 {
		t.Fatalf("dialled by address %q, want two lines", by)
	}
	h.restart(nil)
	h.advance(3*DefaultEmergencyRing + 3*connectSilence)
	by := byAddress(h)
	if slices.Sort(by); len(slices.Compact(slices.Clone(by))) != len(by) || h.a1.Calls() != 0 {
		t.Errorf("dialled by address %q, the caller has %d calls", by, h.a1.Calls())
	}
	h.advance(time.Minute)
	h.assertClean()
}

// A line that rang had the call already: it gets no try by address when the time is over.
func TestALineThatRangHasNoTryByAddress(t *testing.T) {
	h := overdueHarness(t, func(at string) bool { return at == "trk-2" })
	h.carrierA.SetNumber("112", rings)
	h.advance(time.Minute)
	if err := h.eng.Exec(t.Context(), func() {
		o := h.eng.calls["c1"].app.(*OutboundDial)
		if !slices.ContainsFunc(o.left, func(ch TrunkChoice) bool { return ch.TrunkID == "1" && ch.rang }) {
			t.Errorf("line 1 did not ring and was not left: %+v", o.left)
		}
		o.until = h.clk.Now()
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(2*DefaultEmergencyRing + 3*connectSilence)
	if by := byAddress(h); slices.Contains(by, "1") {
		t.Errorf("dialled by address %q", by)
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// While the server stops, a call no line took begins its route again: with the time it has.
func TestTheRouteThatBeginsAgainKeepsTheTime(t *testing.T) {
	h := overdueHarness(t, func(string) bool { return false })
	h.advance(20 * time.Second)
	until := untilOf(t, h)
	h.eng.Leaving()
	h.carrierA.SetNumber("112", refuses)
	h.carrierB.SetNumber("112", refuses)
	h.carrierA.Refuse(asterisk.CauseCongestion)
	h.carrierB.Refuse(asterisk.CauseCongestion)
	for range 60 {
		h.advance(time.Second)
	}
	stays := 0
	if err := h.eng.Exec(t.Context(), func() { stays = h.eng.calls["c1"].app.(*OutboundDial).stays }); err != nil {
		t.Fatal(err)
	}
	if now := untilOf(t, h); stays == 0 || !now.Equal(until) {
		t.Errorf("the route began again %d times, the time ends at %s, before at %s", stays, now, until)
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// longRoute is three lines, each with a second server, that do on 112 what does says.
func longRoute(t *testing.T, does map[string]fake.Behaviour) *routingHarness {
	t.Helper()
	h, _, _ := checkedHarness(t)
	for _, id := range []string{"1", "2", "3"} {
		line := h.r.Trunks[id]
		line.Second = true
		h.r.Trunks[id] = line
		h.ast.AddPhone("trk-"+id+SecondServerSuffix, asterisk.Party{}, fake.Behaviour{})
		for _, server := range []string{"", SecondServerSuffix} {
			h.ast.Phone("trk-"+id+server).SetNumber("112", does[id])
		}
	}
	return h
}

// The emergency service rings, or plays that all its lines are busy, and answers late. On a long
// route each server rings for the ring time per line only, so before the call ends the one that
// rang last does so for the outbound ring time.
func TestAnEmergencyServiceThatAnswersLateHasTheCallOnALongRoute(t *testing.T) {
	for name, does := range map[string]fake.Behaviour{
		"rings for 45 seconds":  {AnswerAfter: 45 * time.Second},
		"plays for 110 seconds": {Progress: true, AnswerAfter: 110 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			h := longRoute(t, map[string]fake.Behaviour{"1": does, "2": saysNothing, "3": saysNothing})
			h.a1.Dial("112")
			service := []*fake.Phone{h.carrierA, h.ast.Phone("trk-1" + SecondServerSuffix)}
			for range 60 {
				if h.advance(10 * time.Second); h.a1.TalksTo(service[0]) || h.a1.TalksTo(service[1]) {
					h.overAndClean()
					return
				}
			}
			t.Errorf("the emergency service does not have the call: %q", lineDials(h))
		})
	}
}

// The line that rings as the time is over goes on ringing, and the caller keeps their place there.
// When a line rests that was not dialled by its address yet, that comes first as before, and then
// the call goes back to the one that rang.
func TestALineThatRingsAsTheTimeIsOverRingsOn(t *testing.T) {
	for name, tc := range map[string]struct {
		rests bool
		dials string
	}{
		"nothing else is left": {dials: "1"},
		"another line rests":   {rests: true, dials: "1 1"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			line := h.r.Trunks["2"]
			if tc.rests {
				line.Address = "sip:203.0.113.20:5060"
			}
			h.r.Trunks["2"] = line
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 100 * time.Second})
			h.carrierB.SetNumber("112", saysNothing)
			h.a1.Dial("112")
			h.settle()
			if err := h.eng.Exec(t.Context(), func() {
				o := h.eng.calls["c1"].app.(*OutboundDial)
				o.until = h.clk.Now().Add(20 * time.Second)
				if tc.rests {
					o.resting = append(o.resting, o.d.Trunks[1])
				}
			}); err != nil {
				t.Fatal(err)
			}
			h.advance(DefaultEmergencyRing + 105*time.Second + time.Minute)
			wantDials(t, h, tc.dials)
			if got := strings.Count(strings.Join(h.ast.Actions(), "\n"), "sip:112@203.0.113.20"); got != 0 != tc.rests {
				t.Errorf("line 2 was dialled by its address %d times", got)
			}
			wantTalk(t, h, h.carrierA, "after its two minutes")
			h.overAndClean()
		})
	}
}

// Nobody answers there either: the line has its two minutes once, and the call ends.
func TestTheLineThatRingsLastDoesSoOnce(t *testing.T) {
	h := longRoute(t, map[string]fake.Behaviour{"1": rings, "2": saysNothing, "3": saysNothing})
	endsAtTwoMinutes(h)
	h.a1.Dial("112")
	h.settle()
	for began := h.clk.Now(); h.a1.Calls() == 1; h.advance(time.Second) {
		if h.clk.Now().Sub(began) > 10*time.Minute {
			t.Fatalf("the call goes on: %q", lineDials(h))
		}
	}
	h.assertClean()
}

// The server restarts while a line is dialled by its address: the next one still knows that the
// other line rang, and that one has its two minutes.
func TestTheNextServerKnowsWhichLineRang(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	line := h.r.Trunks["2"]
	line.Address = "sip:203.0.113.20:5060"
	h.r.Trunks["2"] = line
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 100 * time.Second})
	h.carrierB.SetNumber("112", saysNothing)
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		h.eng.calls["c1"].app.(*OutboundDial).until = h.clk.Now().Add(20 * time.Second)
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(DefaultEmergencyRing + 2*time.Second)
	if by := byAddress(h); !slices.Equal(by, []string{"2"}) {
		t.Fatalf("dialled by address %q, want line 2", by)
	}
	h.restart(nil)
	for range 20 {
		h.advance(10 * time.Second)
	}
	wantTalk(t, h, h.carrierA, "after the restart")
	h.overAndClean()
}

// Asterisk did not answer the first dial of a line on a long route. As the time is over that
// line has its try by address like any other, and the emergency service, which answers late, has
// its two minutes.
func TestADialWithoutAnAnswerDoesNotShortenTheLastRing(t *testing.T) {
	h := longRoute(t, map[string]fake.Behaviour{"1": {AnswerAfter: 45 * time.Second}, "2": saysNothing, "3": saysNothing})
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		o := h.eng.calls["c1"].app.(*OutboundDial)
		lost := o.d.Trunks[len(o.d.Trunks)-1]
		o.silent, o.silentUntil = append(o.silent, lost), h.clk.Now()
		o.until = h.clk.Now().Add(20 * time.Second)
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(DefaultEmergencyRing + 50*time.Second)
	wantTalk(t, h, h.ast.Phone("trk-1"+SecondServerSuffix), "after 45 seconds")
	h.overAndClean()
}

// The only line that is there rings for the ring time while another one is still to try. Then
// Asterisk refuses it, its try by address is over too, and the call would end long before its
// time is over. Before that, the line has its two minutes, at its address.
func TestALineThatRangHasTwoMinutesWhateverEndsTheCall(t *testing.T) {
	h, _, l := checkedHarness(t)
	onlyLines(h, "1", "2")
	for _, id := range []string{"1", "2"} {
		line := h.r.Trunks[id]
		line.Address = "sip:203.0.113.1" + id + ":5060"
		h.r.Trunks[id] = line
	}
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 45 * time.Second})
	h.carrierB.SetNumber("112", refuses)
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	if err := h.eng.Exec(t.Context(), func() {
		o := h.eng.calls["c1"].app.(*OutboundDial)
		o.wasAddressed(o.choice)
		o.left, o.limited, o.ends = append(o.left, o.d.Trunks[1]), true, h.clk.Now().Add(DefaultEmergencyRing)
		h.eng.calls["c1"].After("outbound", DefaultEmergencyRing)
	}); err != nil {
		t.Fatal(err)
	}
	l.away["trk-1"] = true
	h.carrierA.SetOnline(false)
	h.advance(DefaultEmergencyRing - 4*time.Second)
	for range 12 {
		h.advance(10 * time.Second)
	}
	wantTalk(t, h, h.carrierA, "at its address")
	h.overAndClean()
}

// A line that had its two minutes has them once, however the call goes on.
func TestTheTwoMinutesAreGivenOnce(t *testing.T) {
	h, _, _ := checkedHarness(t)
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		o := c.app.(*OutboundDial)
		o.rangLong = true
		o.leaveRinging(c)
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.eng.Exec(t.Context(), func() {
		if o := h.eng.calls["c1"].app.(*OutboundDial); o.longRing != nil || o.ringsLast() {
			t.Error("a line has the two minutes again")
		}
	}); err != nil {
		t.Fatal(err)
	}
	h.overAndClean()
}

// Many lines that still have their try by address, and one that rang and stays last, end the
// rounds sooner, and a line that is back is dialled once more only as long as there is time: a
// call nobody takes stays under 14 minutes.
func TestTheEndOfALongCallIsTakenFromItsRounds(t *testing.T) {
	h := longRoute(t, map[string]fake.Behaviour{"1": rings, "2": saysNothing, "3": saysNothing})
	for _, id := range []string{"1", "2", "3"} {
		line := h.r.Trunks[id]
		line.Address, line.SecondAddress = "sip:203.0.113.1"+id+":5060", "sip:203.0.113.2"+id+":5060"
		h.r.Trunks[id] = line
	}
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		o := c.app.(*OutboundDial)
		var tries []TrunkChoice
		for _, second := range []bool{false, true} {
			for _, ch := range o.d.Trunks[1:] {
				ch.Second = second
				tries = append(tries, ch)
			}
		}
		o.d.Trunks, o.next, o.second, o.resting = o.d.Trunks[:1], 1, nil, slices.Repeat(tries, 3)
		// The ring time, a check, twelve tries by address with 8 seconds and the last with 32, another dial and the stay
		end := DefaultEmergencyRing + lineCheckFor + 11*connectSilence + inviteLasts + DefaultEmergencyRing + h.eng.lineStays()
		longer := mostRings*DefaultEmergencyRing + end - 835*time.Second
		if got := o.endTakesLonger(c); got != longer || longer <= 0 {
			t.Errorf("the rounds end %s sooner, want %s", got, longer)
		}
		if o.until = h.eng.now().Add(longer + time.Second); o.overdue(c) {
			t.Error("the time is over a second early")
		}
		if o.until = h.eng.now().Add(longer); !o.overdue(c) {
			t.Error("the time is not over")
		}
		o.longRing = &tries[0]
		for left, want := range map[time.Duration]bool{0: true, time.Second: false} {
			o.began = h.eng.now().Add(DefaultEmergencyRing + h.eng.lineStays() - left - 835*time.Second)
			if o.hasTimeFor(c) != want {
				t.Errorf("%s short: there is time for one more dial %v", left, !want)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	h.overAndClean()
}
