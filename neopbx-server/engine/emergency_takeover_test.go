package engine

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// restart stops the engine and starts a fresh one over the same Asterisk;
// between lets the test change things while no engine runs.
func (h *routingHarness) restart(between func()) {
	h.t.Helper()
	h.stopEngine()
	if between != nil {
		between()
	}
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
}

// ringingAt dials 112 from a1 while line 1 (carrier A) rings for an hour
// and line 2 (carrier B) answers after a second.
func ringingAt(t *testing.T, h *routingHarness, first fake.Behaviour) {
	t.Helper()
	h.carrierA.SetNumber("112", first)
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	if h.carrierA.Calls() != 1 || h.carrierB.Calls() != 0 {
		t.Fatalf("line 1 does not ring alone: %v", h.ast.Leftovers())
	}
}

// reachedLine2 checks that the emergency call went on to line 2, which
// answered, and that line 1 was dialled once.
func reachedLine2(t *testing.T, h *routingHarness, what string) {
	t.Helper()
	if !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("%s: the call did not go on to line 2: line 1 %d dials, line 2 %d; %v", what,
			len(h.carrierA.Dials()), len(h.carrierB.Dials()), h.ast.Leftovers())
	}
	if n := len(h.carrierA.Dials()); n != 1 {
		t.Errorf("%s: line 1 was dialled %d times, want once", what, n)
	}
	live := h.liveCalls()
	if len(live) != 1 || !live[0].Emergency {
		t.Fatalf("%s: live calls %+v", what, live)
	}
	h.a1.HangUp()
	h.settle()
	rec, ok := h.journal.Get(live[0].ID)
	if !ok || !rec.Emergency || rec.TrunkID != "2" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("%s: record %+v", what, rec)
	}
	h.assertClean()
}

// An emergency call whose line rang when the engine restarted goes on to
// the next line when that line then fails, refused or busy, or when it
// never answers at all, as it would have without the restart (#2358).
func TestAnEmergencyCallTakenOverWhileRingingGoesOnWhenItsLineFails(t *testing.T) {
	for _, c := range []struct {
		name  string
		first fake.Behaviour
		after func(h *routingHarness)
	}{
		{"declined", fake.Behaviour{AnswerAfter: time.Hour}, func(h *routingHarness) { h.carrierA.HangUp() }},
		{"no answer from the provider", fake.Behaviour{Unreachable: true, UnreachableAfter: 40 * time.Second},
			func(h *routingHarness) { h.advance(40 * time.Second) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newRoutingHarness(t)
			ringingAt(t, h, c.first)
			h.restart(nil)
			h.advance(time.Second)
			if h.carrierA.Calls() != 1 {
				t.Fatalf("the takeover ended the ringing line: %v", h.ast.Leftovers())
			}
			c.after(h)
			h.settle()
			h.advance(2 * time.Second)
			reachedLine2(t, h, c.name)
		})
	}
}

// The line's second server comes after a line that fails after the
// takeover; a restart while the second server rings goes on to the next
// line, never back to the first server.
func TestAnEmergencyCallTakenOverGoesOnToTheLinesSecondServerAndThenTheNextLine(t *testing.T) {
	h, second := newSecondHarness(t, nil)
	second.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(nil)
	h.carrierA.HangUp()
	h.settle()
	h.advance(time.Second)
	if second.Calls() != 1 || h.carrierB.Calls() != 0 {
		t.Fatalf("after line 1 failed: second server %d calls, line 2 %d", second.Calls(), h.carrierB.Calls())
	}
	h.restart(nil)
	h.advance(time.Second)
	second.HangUp()
	h.settle()
	h.advance(2 * time.Second)
	if len(second.Dials()) != 1 {
		t.Errorf("the second server was dialled %d times", len(second.Dials()))
	}
	reachedLine2(t, h, "second server")
}

// A line removed while the engine was down is not tried again, and the
// call goes on with the lines its place had not reached yet.
func TestAnEmergencyCallTakenOverAfterItsLineWasRemovedGoesOnWithTheOthers(t *testing.T) {
	h := newRoutingHarness(t)
	ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(func() {
		delete(h.r.Trunks, "1")
		h.r.Outbound[0].TrunkIDs = []string{"2"}
		h.r.Emergency.TrunkID = "2"
	})
	h.carrierA.HangUp()
	h.settle()
	h.advance(2 * time.Second)
	reachedLine2(t, h, "line removed")
}

// A snapshot without the dial's place (written before #2358), emergency
// channels with no snapshot at all, and a ringing line that left while
// the engine was down: each goes on with the next line instead of ending.
func TestAnEmergencyCallTakenOverWithoutItsPlaceStillGoesOn(t *testing.T) {
	ctx := context.Background()
	forEach := func(h *routingHarness, f func(id asterisk.ChannelID, v string) string) {
		app, err := h.ast.Application(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range app.Channels {
			v, _ := h.ast.GlobalVariable(ctx, SnapshotVar(id))
			if v == "" {
				continue
			}
			if err := h.ast.SetGlobalVariable(ctx, SnapshotVar(id), f(id, v)); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("old snapshot", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() {
			forEach(h, func(_ asterisk.ChannelID, v string) string {
				var m map[string]any
				if err := json.Unmarshal([]byte(v), &m); err != nil {
					t.Fatal(err)
				}
				if _, ok := m["dial"]; !ok {
					t.Fatal("the snapshot has no dial to take away")
				}
				delete(m, "dial")
				b, _ := json.Marshal(m)
				return string(b)
			})
		})
		h.carrierA.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		reachedLine2(t, h, "old snapshot")
	})
	t.Run("no snapshot", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() { forEach(h, func(asterisk.ChannelID, string) string { return "" }) })
		h.advance(emergencyPairWait + time.Second)
		if h.carrierA.Calls() != 1 {
			t.Fatalf("the paired call lost its ringing line: %v", h.ast.Leftovers())
		}
		h.carrierA.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		reachedLine2(t, h, "no snapshot")
	})
	t.Run("line left during the restart", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() { h.carrierA.HangUp() })
		h.advance(2 * time.Second)
		reachedLine2(t, h, "line left")
	})
}

// The ringing hop keeps the rest of its time across the restart: the call
// gives up when it would have without the restart (the engine's ring time
// of an outside call, #2264), not later and not at once.
func TestAnEmergencyCallTakenOverKeepsTheRestOfItsRingTime(t *testing.T) {
	h := newRoutingHarness(t)
	ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(nil)
	left := h.eng.cfg.OutboundRingTimeout - 2*time.Second
	h.advance(left - time.Second)
	live := h.liveCalls()
	if len(live) != 1 || h.carrierA.Calls() != 1 {
		t.Fatalf("a second before its ring time ran out: live %+v, line 1 %d calls", live, h.carrierA.Calls())
	}
	h.advance(2 * time.Second)
	if h.carrierA.Calls() != 0 || len(h.liveCalls()) != 0 {
		t.Fatalf("after its ring time: line 1 %d calls, live %+v", h.carrierA.Calls(), h.liveCalls())
	}
	h.assertClean()
}

// An emergency call the service was handed on to a phone for (a blind
// transfer to 202) that rings when the engine restarts is no dial of its
// lines: when Bob declines, the emergency number is not dialled again,
// as without the restart (review 97, B1).
func TestAnEmergencyCallRingingAPhoneAtARestartIsNotDialledAgain(t *testing.T) {
	for _, restart := range []bool{false, true} {
		h := newRoutingHarness(t)
		h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.a1.Dial("112")
		h.settle()
		h.advance(2 * time.Second)
		if !h.a1.TalksTo(h.carrierA) {
			t.Fatal("no answer from line 1")
		}
		if err := h.eng.Transfer(context.Background(), "c1", "alice", "202"); err != nil {
			t.Fatalf("transfer: %v", err)
		}
		h.advance(time.Second)
		if !h.b1.Ringing() {
			t.Fatal("Bob's phone does not ring")
		}
		if restart {
			h.restart(nil)
			h.advance(time.Second)
		}
		h.b1.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		if n := len(h.carrierA.Dials()) + len(h.carrierB.Dials()); n != 1 {
			t.Errorf("restart %v: the emergency number went out %d times, want once", restart, n)
		}
	}
}

// A snapshot behind the dial (the engine stopped after it dialled line 2
// and before the snapshot naming that leg was written) does not dial line
// 2 again: the takeover finds the ringing leg in Asterisk, keeps it past
// the pairing's clean-up, and its answer connects (review 97, B2).
func TestAnEmergencyCallTakenOverFromASnapshotBehindTheDialKeepsTheRingingHop(t *testing.T) {
	ctx := context.Background()
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.a1.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	old := map[asterisk.ChannelID]string{}
	app, _ := h.ast.Application(ctx)
	for _, id := range app.Channels {
		if v, _ := h.ast.GlobalVariable(ctx, SnapshotVar(id)); v != "" {
			old[id] = v
		}
	}
	h.carrierA.HangUp()
	h.settle()
	h.advance(time.Second)
	if h.carrierB.Calls() != 1 {
		t.Fatalf("line 2 does not ring: %d", h.carrierB.Calls())
	}
	h.restart(func() {
		app, _ := h.ast.Application(ctx)
		for _, id := range app.Channels {
			_ = h.ast.SetGlobalVariable(ctx, SnapshotVar(id), old[id])
		}
		for id, v := range old {
			_ = h.ast.SetGlobalVariable(ctx, SnapshotVar(id), v)
		}
	})
	h.advance(emergencyPairWait + time.Second)
	if n := len(h.carrierB.Dials()); n != 1 || h.carrierB.Calls() != 1 {
		t.Fatalf("line 2 was dialled %d times and has %d calls, want its one ringing call kept", n, h.carrierB.Calls())
	}
	h.carrierB.Answer()
	h.settle()
	if !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("the answer on line 2 did not connect: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A ringing line leg Asterisk cannot tell about at the takeover is not
// taken for gone: nothing else is dialled while it may ring, and once
// Asterisk answers again the call goes on as the leg is (review 97, B2).
func TestAnEmergencyCallTakenOverWithAnUnreadableLineLegWaitsForIt(t *testing.T) {
	ctx := context.Background()
	h := newRoutingHarness(t)
	ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
	var line asterisk.ChannelID
	app, _ := h.ast.Application(ctx)
	for _, id := range app.Channels {
		if ch, _ := h.ast.Channel(ctx, id); trunkOfEndpoint(ch.Endpoint()) == "1" {
			line = id
		}
	}
	if line == "" {
		t.Fatal("no line channel")
	}
	h.restart(func() { h.ast.FailChannelReads(line, 3) })
	h.advance(time.Second)
	if h.carrierB.Calls() != 0 || h.carrierA.Calls() != 1 {
		t.Fatalf("while line 1 could not be read: line 1 %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
	}
	h.advance(2 * recheckEvery)
	if h.carrierB.Calls() != 0 {
		t.Fatal("line 2 was dialled while line 1 still rang")
	}
	h.carrierA.HangUp()
	h.settle()
	h.advance(2 * time.Second)
	reachedLine2(t, h, "unreadable leg")
}

// An outside call Bob transferred to 112 keeps Bob's emergency caller ID
// on the next line after a restart: the route is built again for Bob, not
// for the outside caller (review 97, B3).
func TestATransferredEmergencyCallKeepsItsCallerIDAfterARestart(t *testing.T) {
	for _, restart := range []bool{false, true} {
		h := newRoutingHarness(t)
		h.bob.EmergencyCallerID = "+493023125002"
		h.dir.AddExtension(h.bob)
		h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.carrierB.CallIn("+494066969002", asterisk.Party{Number: "+494066969123"}, nil)
		h.settle()
		h.b1.Answer()
		h.advance(time.Second)
		if err := h.eng.Transfer(context.Background(), "c1", "bob", "112"); err != nil {
			t.Fatal(err)
		}
		h.advance(2 * time.Second)
		if restart {
			h.restart(nil)
		}
		h.carrierA.HangUp()
		h.settle()
		h.advance(time.Second)
		db := h.carrierB.Dials()
		if len(db) != 1 || db[0].CallerID.Number != "03023125002" {
			t.Errorf("restart %v: line 2 got %+v, want one dial with Bob's emergency caller ID", restart, db)
		}
	}
}

// A line that ran on its second server tried that server first; after a
// restart the first server is still to try, also from an older snapshot
// (which server rang is read from the channel) and also when the second
// server was taken off the line meanwhile (review 97, N2 and N6).
func TestAnEmergencyCallTakenOverAtTheSecondServerStillTriesTheFirst(t *testing.T) {
	for _, c := range []struct {
		name    string
		between func(h *routingHarness)
	}{
		{"place", nil},
		{"older snapshot", func(h *routingHarness) {
			ctx := context.Background()
			app, _ := h.ast.Application(ctx)
			for _, id := range app.Channels {
				v, _ := h.ast.GlobalVariable(ctx, SnapshotVar(id))
				if v == "" {
					continue
				}
				var m map[string]any
				_ = json.Unmarshal([]byte(v), &m)
				delete(m, "dial")
				b, _ := json.Marshal(m)
				_ = h.ast.SetGlobalVariable(ctx, SnapshotVar(id), string(b))
			}
		}},
		{"second server taken off", func(h *routingHarness) {
			tr := h.r.Trunks["1"]
			tr.Second = false
			h.r.Trunks["1"] = tr
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, second := newSecondHarness(t, nil)
			h.stopEngine()
			h.cfg.OnSecondServer = func(id string) bool { return id == "1" }
			h.startEngine()
			h.settle()
			second.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			h.a1.Dial("112")
			h.settle()
			h.advance(2 * time.Second)
			if second.Calls() != 1 || len(h.carrierA.Dials()) != 0 {
				t.Fatalf("the second server does not ring first: second %d, first %d", second.Calls(), len(h.carrierA.Dials()))
			}
			h.restart(func() {
				if c.between != nil {
					c.between(h)
				}
			})
			second.HangUp()
			h.settle()
			h.advance(2 * time.Second)
			if len(second.Dials()) != 1 || len(h.carrierA.Dials()) != 1 || !h.a1.TalksTo(h.carrierA) {
				t.Fatalf("after the second server failed: second %d dials, first %d; want the first server once",
					len(second.Dials()), len(h.carrierA.Dials()))
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}
