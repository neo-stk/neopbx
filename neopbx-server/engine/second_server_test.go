package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// newSecondHarness is the routing harness with a second server on line 1
// (#213): the fake answers its endpoint trk-1-2 as a phone of its own.
func newSecondHarness(t *testing.T, down func(string) bool, change ...func(*Routing)) (*routingHarness, *fake.Phone) {
	t.Helper()
	h := newRoutingHarness(t, append([]func(*Routing){func(r *Routing) {
		tr := r.Trunks["1"]
		tr.Second = true
		r.Trunks["1"] = tr
	}}, change...)...)
	if down != nil {
		h.stopEngine()
		h.cfg.TrunkDown = down
		h.startEngine()
	}
	second := h.ast.AddPhone("trk-1"+SecondServerSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	return h, second
}

// An outside call the line's first server cannot take (503) goes to the
// line's second server before the next line, with the line's caller ID
// and in the line's record; a busy number does not.
func TestAnOutsideCallTheFirstServerCannotTakeGoesToTheSecond(t *testing.T) {
	h, second := newSecondHarness(t, nil)
	h.carrierA.SetNumber("+494066969503", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("04066969503")
	h.advance(2 * time.Second)
	if len(h.carrierA.Dials()) != 1 || len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 0 || !h.a1.TalksTo(second) {
		t.Fatalf("503 on the first server: first %v, second %v, next line %v", h.carrierA.Dials(), second.Dials(), h.carrierB.Dials())
	}
	if d := second.Dials()[0]; d.Number != "+494066969503" || d.CallerID.Number != "+493023125001" {
		t.Errorf("the second server got %+v, want the number and Alice's caller ID as the line sends them", d)
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.TrunkID != "1" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}

	// Both servers fail: the next line
	h.carrierA.SetNumber("+494066969504", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	second.SetNumber("+494066969504", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("04066969504")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 2 || len(h.carrierB.Dials()) != 1 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("both servers failed: second %v, next line %v", second.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.settle()

	// Busy is the person's answer: no other server
	h.carrierA.SetNumber("+494066969486", fake.Behaviour{Busy: true})
	h.a1.Dial("04066969486")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 2 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("a busy number went on: second %v, next line %v", second.Dials(), h.carrierB.Dials())
	}
	if rec := h.call("c3"); rec.Outcome != OutcomeBusy {
		t.Fatalf("busy: %+v", rec)
	}
	h.assertClean()
}

// While the line's first server is down the call goes to its second at
// once; a second server that is down too passes the call to the next
// line.
func TestAnOutsideCallGoesToTheSecondServerWhileTheFirstIsDown(t *testing.T) {
	down := map[string]bool{"1": true}
	h, second := newSecondHarness(t, func(id string) bool { return down[id] })
	h.a1.Dial("04066969123")
	h.advance(2 * time.Second)
	if len(h.carrierA.Dials()) != 0 || len(second.Dials()) != 1 || !h.a1.TalksTo(second) {
		t.Fatalf("first down: first %v, second %v", h.carrierA.Dials(), second.Dials())
	}
	h.a1.HangUp()
	h.settle()

	down["1"+SecondServerSuffix] = true
	h.a1.Dial("04066969124")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("both down: second %v, next line %v", second.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// The line's call limit counts the second server's calls, and a full line
// does not go to its second server.
func TestTheSecondServerIsTheLinesForLimits(t *testing.T) {
	h, second := newSecondHarness(t, func(id string) bool { return id == "1" }, func(r *Routing) {
		tr := r.Trunks["1"]
		tr.CallLimit = 1
		r.Trunks["1"] = tr
	})
	h.a1.Dial("04066969123")
	h.advance(2 * time.Second)
	h.b1.Dial("04066969124")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("limit 1: second %v, next line %v", second.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.b1.HangUp()
	h.assertClean()
}

// An emergency call tries the line's second server right after the line,
// after any failure, busy included, and before the next line; it ignores
// the line's limits and registrations for both servers, as for the line.
// The call there is marked as an emergency call, carries the emergency
// caller ID, and survives an engine restart (#213).
func TestAnEmergencyCallTriesTheLinesSecondServerRightAfterTheLine(t *testing.T) {
	for _, b := range []fake.Behaviour{{Busy: true}, {FailCause: asterisk.CauseRejected}, {FailCause: asterisk.CauseCongestion}} {
		h, second := newSecondHarness(t, nil)
		h.carrierA.SetNumber("112", b)
		h.a1.Dial("112")
		h.advance(2 * time.Second)
		if len(h.carrierA.Dials()) != 1 || len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 0 || !h.a1.TalksTo(second) {
			t.Fatalf("%+v at the line: line %v, second %v, next line %v", b, h.carrierA.Dials(), second.Dials(), h.carrierB.Dials())
		}
		if d := second.Dials()[0]; d.Number != "112" || d.CallerID.Number != "+493023125000" {
			t.Errorf("%+v: the second server got %+v, want 112 with the emergency caller ID", b, d)
		}
		h.a1.HangUp()
		h.settle()
		if rec := h.call("c1"); !rec.Emergency || rec.TrunkID != "1" || rec.Outcome != OutcomeAnswered {
			t.Fatalf("%+v: record %+v", b, rec)
		}
		h.assertClean()
	}

	// Both servers fail: the next line
	h, second := newSecondHarness(t, nil)
	h.carrierA.SetNumber("112", fake.Behaviour{Busy: true})
	second.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 1 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("both servers failed: second %v, next line %v", second.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()

	// The line down and full: an emergency call still tries both servers
	h, second = newSecondHarness(t, func(string) bool { return true }, func(r *Routing) {
		tr := r.Trunks["1"]
		tr.CallLimit = 1
		r.Trunks["1"] = tr
	})
	h.b1.Dial("04066969123")
	h.advance(2 * time.Second)
	h.carrierA.SetNumber("112", fake.Behaviour{Busy: true})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if len(h.carrierA.Dials()) != 1 || !h.a1.TalksTo(second) {
		t.Fatalf("line down and full: line %v, second %v, next line %v", h.carrierA.Dials(), second.Dials(), h.carrierB.Dials())
	}
	app, err := h.ast.Application(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, id := range app.Channels {
		if v, _ := h.ast.Variable(context.Background(), id, EmergencyVar); strings.HasSuffix(v, ":callee") {
			marked++
		}
	}
	if marked != 1 {
		t.Errorf("%d channels carry the emergency callee mark, want the second server's leg", marked)
	}
	// The leg's own flag, which the snapshot and the takeover read
	if !secondLegIsEmergency(t, h, app.Channels) {
		t.Error("the second server's leg is not an emergency leg in the snapshot")
	}
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(5 * time.Second)
	if !h.a1.TalksTo(second) {
		t.Fatalf("the emergency call at the second server did not survive the restart: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.b1.HangUp()
	h.assertClean()
}

// A call at the line's second server survives a restart of the engine as
// the line's call: it keeps talking, counts on the line and ends in its
// record (#213).
func TestACallAtTheSecondServerIsAdoptedAsTheLinesAcrossARestart(t *testing.T) {
	h, second := newSecondHarness(t, func(id string) bool { return id == "1" })
	h.a1.Dial("04066969123")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(second) {
		t.Fatalf("no call at the second server: %v", h.ast.Leftovers())
	}
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(5 * time.Second)
	if !h.a1.TalksTo(second) {
		t.Fatalf("the call did not survive the restart: %v", h.ast.Leftovers())
	}
	states, _ := h.eng.TrunkStates(context.Background())
	if states["1"].Calls != 1 || states["1"+SecondServerSuffix].Calls != 0 {
		t.Errorf("trunk states after the restart %+v, want the call on line 1", states)
	}
	live := h.liveCalls()
	if len(live) != 1 {
		t.Fatalf("live calls %+v", live)
	}
	h.a1.HangUp()
	h.settle()
	if rec, ok := h.journal.Get(live[0].ID); !ok || rec.TrunkID != "1" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// An emergency call at the line's second server whose snapshot is gone is
// still taken over after a restart from its marked channels, as the
// line's call (#213, rule of #2016).
func TestAnEmergencyCallAtTheSecondServerWithoutASnapshotIsTakenOver(t *testing.T) {
	h, second := newSecondHarness(t, nil)
	h.carrierA.SetNumber("112", fake.Behaviour{Busy: true})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(second) {
		t.Fatalf("no emergency call at the second server: %v", h.ast.Leftovers())
	}
	ctx := context.Background()
	h.stopEngine()
	app, err := h.ast.Application(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range app.Channels {
		if err := h.ast.SetGlobalVariable(ctx, SnapshotVar(id), ""); err != nil {
			t.Fatal(err)
		}
	}
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(5 * time.Second)
	if !h.a1.TalksTo(second) {
		t.Fatalf("the emergency call did not survive the restart: %v", h.ast.Leftovers())
	}
	live := h.liveCalls()
	if len(live) != 1 || !live[0].Emergency {
		t.Fatalf("live calls %+v", live)
	}
	states, _ := h.eng.TrunkStates(ctx)
	if states["1"].Calls != 1 {
		t.Errorf("trunk states %+v, want the call on line 1", states)
	}
	h.a1.HangUp()
	h.assertClean()
}

// secondLegIsEmergency reads the snapshot the engine keeps in Asterisk and
// reports whether the leg at line 1 is an emergency leg.
func secondLegIsEmergency(t *testing.T, h *routingHarness, channels []asterisk.ChannelID) bool {
	t.Helper()
	ctx := context.Background()
	for _, id := range channels {
		v, _ := h.ast.GlobalVariable(ctx, SnapshotVar(id))
		if v == "" {
			continue
		}
		var snap struct {
			Legs []adoptLeg `json:"legs"`
		}
		if err := json.Unmarshal([]byte(v), &snap); err != nil {
			t.Fatal(err)
		}
		for _, l := range snap.Legs {
			if l.Trunk == "1" {
				return l.Emergency
			}
		}
	}
	return false
}

// While the line runs on its second server, an emergency call tries that
// server first and the line's first right after it, then the next line;
// once the line is back on its first, the first comes first again
// (#213, the lead's ruling on review 95).
func TestAnEmergencyCallTriesTheServerTheLineRunsOnFirst(t *testing.T) {
	onSecond := true
	h, second := newSecondHarness(t, nil)
	h.stopEngine()
	h.cfg.OnSecondServer = func(id string) bool { return id == "1" && onSecond }
	h.startEngine()
	h.settle()
	second.SetNumber("112", fake.Behaviour{Busy: true})
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 1 || len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 0 || !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("on the second: second %v, first %v, next line %v", second.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
	}
	if !secondCameFirst(h, second) {
		t.Error("the first server was dialled before the second the line runs on")
	}
	h.a1.HangUp()
	h.settle()

	// Both busy: the next line
	h.carrierA.SetNumber("112", fake.Behaviour{Busy: true})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 2 || len(h.carrierA.Dials()) != 2 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("both busy: second %v, first %v, next line %v", second.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.settle()

	// Back on the first: first, then second
	onSecond = false
	h.carrierA.SetNumber("112", fake.Behaviour{Busy: true})
	second.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if len(h.carrierA.Dials()) != 3 || len(second.Dials()) != 3 || !h.a1.TalksTo(second) {
		t.Fatalf("back on the first: first %v, second %v", h.carrierA.Dials(), second.Dials())
	}
	if secondCameFirst(h, second) {
		t.Error("back on the first, the second server was dialled first")
	}
	h.a1.HangUp()
	h.assertClean()
}

// secondCameFirst reports whether the last emergency call's first two
// dials went to the second server first, from the fake's log.
func secondCameFirst(h *routingHarness, second *fake.Phone) bool {
	var dials []string
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "originate ") && strings.Contains(a, "PJSIP/112@trk-1") {
			dials = append(dials, a)
		}
	}
	if len(dials) < 2 {
		return false
	}
	return strings.HasSuffix(dials[len(dials)-2], "@trk-1"+SecondServerSuffix)
}
