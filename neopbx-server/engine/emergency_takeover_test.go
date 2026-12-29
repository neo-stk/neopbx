package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The tests of the takeover of an emergency call that rings at the start
// (#2358), one per rule of docs/engine.md ("An emergency call that rings
// at the start").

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

// ringingAt dials 112 from a1 while line 1 (carrier A) behaves as first
// says and line 2 (carrier B) answers after a second.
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

// snapshots reads every snapshot the channels carry.
func snapshots(h *routingHarness) map[asterisk.ChannelID]string {
	ctx := context.Background()
	out := map[asterisk.ChannelID]string{}
	app, _ := h.ast.Application(ctx)
	for _, id := range app.Channels {
		if v, _ := h.ast.GlobalVariable(ctx, SnapshotVar(id)); v != "" {
			out[id] = v
		}
	}
	return out
}

// putSnapshots puts snapshots back, and clears those of channels it has
// none for: the snapshot the engine had written while line 1 rang, behind
// the dial.
func putSnapshots(h *routingHarness, old map[asterisk.ChannelID]string) {
	ctx := context.Background()
	app, _ := h.ast.Application(ctx)
	for _, id := range app.Channels {
		_ = h.ast.SetGlobalVariable(ctx, SnapshotVar(id), old[id])
	}
	for id, v := range old {
		_ = h.ast.SetGlobalVariable(ctx, SnapshotVar(id), v)
	}
}

// editSnapshots changes every snapshot's JSON.
func editSnapshots(t *testing.T, h *routingHarness, f func(m map[string]any)) {
	t.Helper()
	ctx := context.Background()
	for id, v := range snapshots(h) {
		var m map[string]any
		if err := json.Unmarshal([]byte(v), &m); err != nil {
			t.Fatal(err)
		}
		f(m)
		b, _ := json.Marshal(m)
		_ = h.ast.SetGlobalVariable(ctx, SnapshotVar(id), string(b))
	}
}

// lineChannel is the live channel of the call on a line.
func lineChannel(h *routingHarness, trunk string) asterisk.ChannelID {
	ctx := context.Background()
	app, _ := h.ast.Application(ctx)
	for _, id := range app.Channels {
		if ch, err := h.ast.Channel(ctx, id); err == nil && trunkOfEndpoint(ch.Endpoint()) == trunk {
			return id
		}
	}
	return ""
}

// behindTheDial rings line 1, keeps the snapshot of then, lets line 1
// fail so line 2 is dialled, and restarts the engine with the snapshot
// of then: the engine stopped before it wrote the one naming line 2's leg.
func behindTheDial(t *testing.T, h *routingHarness, between func()) {
	t.Helper()
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.a1.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	old := snapshots(h)
	h.carrierA.HangUp()
	h.settle()
	h.advance(time.Second)
	if h.carrierB.Calls() != 1 {
		t.Fatalf("line 2 does not ring: %d", h.carrierB.Calls())
	}
	h.restart(func() {
		putSnapshots(h, old)
		if between != nil {
			between()
		}
	})
}

// strayLeg puts a live line 1 channel of call c1 into Asterisk that no
// engine knows of: an originate whose answer the former engine missed.
func strayLeg(t *testing.T, h *routingHarness) {
	t.Helper()
	strayLegOn(t, h, "1")
}

// strayLegOn is strayLeg for a leg on another line.
func strayLegOn(t *testing.T, h *routingHarness, trunk string) {
	t.Helper()
	ctx := context.Background()
	if _, err := h.ast.Originate(ctx, asterisk.OriginateRequest{ID: "c1-9", Endpoint: "PJSIP/112@" + TrunkEndpointPrefix + trunk,
		AppArgs: []string{"leg", "c1"}, Variables: map[string]string{EmergencyVar: "c1:callee"}}); err != nil {
		t.Fatal(err)
	}
	for h.ast.Pending() > 0 {
		<-h.ast.Events()
	}
}

// withLine3 adds a third line (carrier C) to the routing; the phone
// behind it rings for an hour on 112.
func withLine3(t *testing.T) (*routingHarness, *fake.Phone) {
	t.Helper()
	h := newRoutingHarness(t, func(r *Routing) {
		r.Trunks["3"] = Trunk{ID: "3", Name: "Carrier C", Enabled: true, Outbound: true, MainNumber: "+493023125900",
			Numbers: []string{"+493023125900"}, Domain: "carrier-c.example", NetworkHeader: "pai",
			CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164}
	})
	third := h.ast.AddPhone("trk-3", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Hour})
	third.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	return h, third
}

// Rule 1: only a call whose own emergency dial wrote the place resumes as
// a dial; for one release also an older snapshot whose ringing callee is a
// line leg to the emergency number. A phone or an outside number the
// emergency service was handed on to, and channels paired without a
// snapshot, keep the plain ringing takeover and end at the first failure.
func TestTakeoverRule1ResumesOnlyAnEmergencyDial(t *testing.T) {
	t.Run("the emergency dial's place", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(nil)
		h.carrierA.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		reachedLine2(t, h, "place")
	})
	t.Run("an older snapshot with a line leg to the emergency number", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() { editSnapshots(t, h, func(m map[string]any) { delete(m, "dial") }) })
		h.carrierA.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		reachedLine2(t, h, "older snapshot")
	})
	t.Run("a phone the service was handed on to", func(t *testing.T) {
		for _, restart := range []bool{false, true} {
			h := newRoutingHarness(t)
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
			h.a1.Dial("112")
			h.settle()
			h.advance(2 * time.Second)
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
	})
	t.Run("an outside number the service was handed on to", func(t *testing.T) {
		for _, restart := range []bool{false, true} {
			h := newRoutingHarness(t, func(r *Routing) { r.Outbound[0].TrunkIDs = []string{"2", "1"} })
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			h.carrierB.SetNumber("04066969123", fake.Behaviour{AnswerAfter: time.Hour})
			h.carrierA.SetNumber("+494066969123", fake.Behaviour{AnswerAfter: time.Hour})
			h.a1.Dial("112")
			h.settle()
			h.advance(2 * time.Second)
			if err := h.eng.Transfer(context.Background(), "c1", "alice", "04066969123"); err != nil {
				t.Fatalf("transfer: %v", err)
			}
			h.advance(time.Second)
			if h.carrierA.Calls() != 2 {
				t.Fatal("the outside number does not ring")
			}
			if restart {
				h.restart(nil)
				h.advance(time.Second)
			}
			h.carrierA.HangUp()
			h.settle()
			h.advance(2 * time.Second)
			outside, emergency := 0, 0
			for _, d := range append(h.carrierA.Dials(), h.carrierB.Dials()...) {
				if d.Number == "112" {
					emergency++
				} else {
					outside++
				}
			}
			if outside != 1 || emergency != 1 {
				t.Errorf("restart %v: the outside number went out %d times and 112 %d; want once each", restart, outside, emergency)
			}
		}
	})
	t.Run("channels paired without a snapshot ring on, and go on with the next line", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() { putSnapshots(h, nil) })
		h.advance(emergencyPairWait + time.Second)
		if h.carrierA.Calls() != 1 {
			t.Fatalf("the paired call lost its ringing line: %v", h.ast.Leftovers())
		}
		h.carrierA.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		if len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 1 || len(h.liveCalls()) != 1 {
			t.Errorf("line 1 has %d dials, line 2 %d, live %d; want one each", len(h.carrierA.Dials()), len(h.carrierB.Dials()), len(h.liveCalls()))
		}
	})
}

// Rule 2: the call's line legs are every live channel marked as its callee
// on a line endpoint, named in the snapshot or not; one that cannot be read
// counts as alive. A channel whose mark cannot be read holds the next hop
// for the pair wait at most, and the engine never hangs it up.
func TestTakeoverRule2TheCallsLineLegs(t *testing.T) {
	t.Run("a leg the snapshot does not name", func(t *testing.T) {
		h := newRoutingHarness(t)
		behindTheDial(t, h, nil)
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
	})
	t.Run("a named leg that cannot be read", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		line := lineChannel(h, "1")
		h.restart(func() { h.ast.FailChannelReads(line, 3) })
		h.advance(2 * recheckEvery)
		if h.carrierB.Calls() != 0 || h.carrierA.Calls() != 1 {
			t.Fatalf("while line 1 could not be read: line 1 %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
		}
		h.carrierA.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		reachedLine2(t, h, "unreadable named leg")
	})
	t.Run("a leg the snapshot does not name that cannot be read", func(t *testing.T) {
		h := newRoutingHarness(t)
		behindTheDial(t, h, func() { h.ast.FailChannelReads(lineChannel(h, "2"), 1) })
		h.advance(time.Second)
		h.advance(emergencyPairWait)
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
	})
	t.Run("a channel whose mark cannot be read for a while", func(t *testing.T) {
		h := newRoutingHarness(t)
		// Read at the start, at the takeover and at the first recheck
		behindTheDial(t, h, func() { h.ast.FailVariableReads(lineChannel(h, "2"), 3) })
		h.advance(recheckEvery)
		if n := len(h.carrierB.Dials()); n != 1 {
			t.Fatalf("the next hop went out while a channel's mark could not be read: line 2 %d dials", n)
		}
		h.advance(emergencyPairWait)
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
	})
	t.Run("a channel whose mark cannot be read past the pair wait", func(t *testing.T) {
		h := newRoutingHarness(t)
		var stray asterisk.ChannelID
		behindTheDial(t, h, func() {
			stray = lineChannel(h, "2")
			h.ast.FailVariableReads(stray, 1000)
		})
		h.advance(emergencyPairWait + recheckEvery + time.Second)
		if n := len(h.carrierB.Dials()); n != 2 || h.carrierB.Calls() != 2 {
			t.Fatalf("after the hold: line 2 %d dials, %d calls; want the next hop out and the doubtful channel kept", n, h.carrierB.Calls())
		}
		h.advance(2 * recheckEvery)
		if _, err := h.ast.Channel(context.Background(), stray); err != nil {
			t.Fatalf("the doubtful channel was ended: %v", err)
		}
		// Its mark can be read again: it is this call's, and joins the dial
		h.ast.FailVariableReads(stray, 0)
		h.advance(recheckEvery + time.Second)
		h.carrierB.Answer()
		h.settle()
		h.advance(time.Second)
		if !h.a1.TalksTo(h.carrierB) || h.carrierB.Calls() != 1 {
			t.Fatalf("an answer on line 2 did not connect alone: line 2 %d calls; %v", h.carrierB.Calls(), h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
	// The mark tells that it is the call's, but the channel itself cannot be
	// read then: it may be a line that rings
	for name, marks := range map[string]int{"as it joins the dial": 3, "as the clean-up asks about it": 9} {
		t.Run("a channel that cannot be read "+name, func(t *testing.T) {
			h, third := withLine3(t)
			var first asterisk.ChannelID
			var reads *readsFail
			behindTheDial(t, h, func() {
				first = lineChannel(h, "2")
				h.ast.FailVariableReads(first, marks)
				reads = &readsFail{Port: h.ast, id: first, from: 1, to: 1}
				h.cfg.Asterisk = reads
			})
			h.advance(emergencyPairWait - time.Second)
			if n := len(h.carrierB.Dials()) + len(third.Dials()); n != 1 {
				t.Fatalf("within the hold: lines 2 and 3 were dialled %d times, want line 2's one ringing call", n)
			}
			h.advance(4 * recheckEvery)
			if reads.n < 2 {
				t.Fatalf("the channel was read %d times, want again after the failed read", reads.n)
			}
			if _, err := h.ast.Channel(context.Background(), first); err != nil {
				t.Fatalf("the ringing line leg was ended: %v", err)
			}
			h.carrierB.Answer()
			h.settle()
			h.advance(time.Second)
			if !h.a1.TalksTo(h.carrierB) || h.carrierB.Calls() != 1 || third.Calls() != 0 {
				t.Fatalf("its answer did not connect alone: line 2 %d calls, line 3 %d; %v", h.carrierB.Calls(), third.Calls(), h.ast.Leftovers())
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
	// As with a mark that cannot be read: the call moves on after the hold, and
	// the channel joins once it is read
	for name, beside := range map[string]bool{"alone": false, "beside the snapshot's leg": true} {
		t.Run("a channel that cannot be read for long, "+name, func(t *testing.T) {
			h, third := withLine3(t)
			var id asterisk.ChannelID
			if beside {
				ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
				h.restart(func() {
					id = "c1-9"
					h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
					strayLegOn(t, h, "2")
					h.ast.FailChannelReads(id, 1000)
				})
				h.advance(DefaultEmergencyRing - 2*time.Second)
			} else {
				behindTheDial(t, h, func() {
					id = lineChannel(h, "2")
					h.ast.FailChannelReads(id, 1000)
				})
				h.advance(emergencyPairWait - time.Second)
				if n := len(h.carrierB.Dials()) + len(third.Dials()); n != 1 {
					t.Fatalf("within the hold: lines 2 and 3 were dialled %d times", n)
				}
			}
			h.advance(recheckEvery + time.Second)
			// Nobody knows whose line it is on: line 2 is next in the route
			if n := len(h.carrierB.Dials()); n != 2 || h.carrierB.Calls() != 2 || h.carrierA.Calls() != 0 {
				t.Fatalf("after it: line 2 %d dials, %d calls, line 1 %d calls", n, h.carrierB.Calls(), h.carrierA.Calls())
			}
			h.carrierB.Answer() // the first of the two
			h.settle()
			h.ast.FailChannelReads(id, 0)
			h.advance(recheckEvery + time.Second)
			if !h.a1.TalksTo(h.carrierB) || h.carrierB.Calls() != 1 || third.Calls() != 0 {
				t.Fatalf("its answer did not connect alone: line 2 %d calls; %v", h.carrierB.Calls(), h.ast.Leftovers())
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
	// Version 1.2 kept such a channel as a leg without a line
	t.Run("a leg without a line in the snapshot", func(t *testing.T) {
		h := newRoutingHarness(t)
		behindTheDial(t, h, nil)
		h.advance(time.Second)
		h.restart(func() {
			editSnapshots(t, h, func(m map[string]any) {
				for _, l := range m["legs"].([]any)[1:] {
					delete(l.(map[string]any), "trunk")
				}
			})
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
	})
	t.Run("a channel whose mark is read only after the caller talks is released", func(t *testing.T) {
		h := newRoutingHarness(t)
		var stray asterisk.ChannelID
		behindTheDial(t, h, func() {
			stray = lineChannel(h, "2")
			h.ast.FailVariableReads(stray, 1000)
		})
		h.advance(emergencyPairWait + recheckEvery + time.Second)
		if h.carrierB.Calls() != 2 {
			t.Fatalf("after the hold: line 2 %d calls", h.carrierB.Calls())
		}
		h.carrierB.AnswerNewest()
		h.settle()
		h.advance(time.Second)
		if !h.a1.TalksTo(h.carrierB) || h.carrierB.Calls() != 2 {
			t.Fatalf("the next hop's answer: talks %v, line 2 %d calls", h.a1.TalksTo(h.carrierB), h.carrierB.Calls())
		}
		h.ast.FailVariableReads(stray, 0)
		h.advance(recheckEvery + time.Second)
		if h.carrierB.Calls() != 1 || !h.a1.TalksTo(h.carrierB) {
			t.Fatalf("the late line leg was not released, or the call was touched: line 2 %d calls; %v", h.carrierB.Calls(), h.ast.Leftovers())
		}
		if !slices.ContainsFunc(h.ast.Actions(), func(a string) bool {
			return strings.HasPrefix(a, "hangup "+string(stray)) && strings.Contains(a, "answered_elsewhere")
		}) {
			t.Errorf("the late line leg was not released as answered elsewhere: %v", h.ast.Actions())
		}
		h.a1.HangUp()
		h.assertClean()
	})
}

// Rule 3: all line legs are taken over; an answer on any of them connects
// the caller, and the others are ended as answered elsewhere only after
// that; a leg that cannot be read is asked about again until a read works.
func TestTakeoverRule3WhatHappensToTheLineLegs(t *testing.T) {
	// answerOn answers on line pt (its phone p) while line ot (phone
	// other) rings too: the caller is connected to pt, and the other leg
	// is hung up, in any way, only after the caller is in the bridge with
	// the leg that answered
	answerOn := func(t *testing.T, h *routingHarness, p *fake.Phone, pt string, other *fake.Phone, ot string) {
		t.Helper()
		winner, loser := lineChannel(h, pt), lineChannel(h, ot)
		if winner == "" || loser == "" {
			t.Fatalf("no live legs on lines %s and %s", pt, ot)
		}
		p.Answer()
		h.settle()
		h.advance(time.Second)
		if !h.a1.TalksTo(p) {
			t.Fatalf("the answer did not connect: %v", h.ast.Leftovers())
		}
		if other.Calls() != 0 {
			t.Errorf("the other line leg was not ended after the answer: %d calls", other.Calls())
		}
		acts := h.ast.Actions()
		added, ended := -1, -1
		for i, a := range acts {
			f := strings.Fields(a)
			switch {
			case len(f) == 3 && f[0] == "bridge-add" && f[2] == string(winner) && added < 0:
				added = i
			case len(f) >= 2 && (f[0] == "hangup" || f[0] == "request-hangup") && f[1] == string(loser) && ended < 0:
				ended = i
			}
		}
		if added < 0 || ended < 0 || ended < added {
			t.Errorf("the other line leg was hung up before the caller was connected (bridge-add at %d, hang-up at %d): %v", added, ended, acts)
		}
		h.a1.HangUp()
		h.assertClean()
	}
	t.Run("two live legs, the one the snapshot names answers", func(t *testing.T) {
		h := newRoutingHarness(t)
		h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.a1.Dial("112")
		h.settle()
		h.advance(2 * time.Second)
		h.carrierA.HangUp()
		h.settle()
		h.advance(time.Second)
		h.restart(func() { strayLeg(t, h) })
		h.advance(emergencyPairWait + time.Second)
		if h.carrierA.Calls() != 1 || h.carrierB.Calls() != 1 {
			t.Fatalf("a live line leg was ended: line 1 %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
		}
		answerOn(t, h, h.carrierB, "2", h.carrierA, "1")
	})
	t.Run("two live legs no snapshot names, either answers", func(t *testing.T) {
		// The fake lists the channels in no fixed order: both orders come up
		for i := range 10 {
			h := newRoutingHarness(t)
			behindTheDial(t, h, func() { strayLeg(t, h) })
			if i < 2 {
				// Within the pair wait: every leg is the call's from the
				// takeover on, not only once the clean-up has run
				h.advance(time.Second)
			} else {
				h.advance(emergencyPairWait + time.Second)
			}
			if h.carrierA.Calls() != 1 || h.carrierB.Calls() != 1 || len(h.carrierB.Dials()) != 1 {
				t.Fatalf("run %d: line 1 %d calls, line 2 %d calls and %d dials; want both legs kept and nothing dialled",
					i, h.carrierA.Calls(), h.carrierB.Calls(), len(h.carrierB.Dials()))
			}
			if i%2 == 0 {
				answerOn(t, h, h.carrierB, "2", h.carrierA, "1")
			} else {
				answerOn(t, h, h.carrierA, "1", h.carrierB, "2")
			}
		}
	})
	t.Run("a leg that cannot be read is asked again after a second failed read", func(t *testing.T) {
		// Line 1's leg ended while no engine ran, so no event will tell;
		// Asterisk cannot say so for a while: only asking again finds out
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		line := lineChannel(h, "1")
		h.restart(func() {
			h.carrierA.HangUp()
			h.ast.FailChannelReads(line, 1000)
		})
		h.advance(3*recheckEvery + time.Second)
		if len(h.carrierB.Dials()) != 0 {
			t.Fatal("line 2 was dialled while line 1 could not be read")
		}
		h.ast.FailChannelReads(line, 0)
		h.advance(recheckEvery + 2*time.Second)
		reachedLine2(t, h, "asked again")
	})
}

// Rule 4: a live leg rings for its own start plus the ring time: the
// place's end for the hop it names, the channel's start for one it does
// not; then the dial gives up as without the restart (#2264).
func TestTakeoverRule4ALiveLegsRingTime(t *testing.T) {
	t.Run("the hop the place names keeps the rest of its time", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(nil)
		// Line 2 is still to go: the emergency ring time (#2264)
		left := DefaultEmergencyRing - 2*time.Second
		h.advance(left - time.Second)
		if len(h.liveCalls()) != 1 || h.carrierA.Calls() != 1 || h.carrierB.Calls() != 0 {
			t.Fatalf("a second before its ring time ran out: live %d, line 1 %d calls, line 2 %d", len(h.liveCalls()), h.carrierA.Calls(), h.carrierB.Calls())
		}
		h.advance(2 * time.Second)
		if h.carrierA.Calls() != 0 {
			t.Fatalf("after its ring time: line 1 %d calls", h.carrierA.Calls())
		}
		h.advance(2 * time.Second)
		reachedLine2(t, h, "after line 1's ring time")
	})
	t.Run("the hop of an older snapshot rings from its own start", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		var hopStart time.Time
		h.restart(func() {
			// A line 1 leg the former engine missed, dialled 10 s before
			// the hop the older snapshot names
			strayLeg(t, h)
			hopStart = h.clk.Now().Add(10 * time.Second)
			editSnapshots(t, h, func(m map[string]any) {
				delete(m, "dial")
				for _, l := range m["legs"].([]any) {
					if l := l.(map[string]any); l["role"] == string(RoleCallee) {
						l["started"] = hopStart
					}
				}
			})
		})
		ends := hopStart.Add(DefaultEmergencyRing)
		h.advance(ends.Sub(h.clk.Now()) - time.Second)
		if len(h.liveCalls()) != 1 || h.carrierA.Calls() == 0 || h.carrierB.Calls() != 0 {
			t.Fatalf("a second before the hop's ring time ran out: live %d, line 1 %d calls, line 2 %d", len(h.liveCalls()), h.carrierA.Calls(), h.carrierB.Calls())
		}
		h.advance(3 * time.Second)
		if h.carrierA.Calls() != 0 || !h.a1.TalksTo(h.carrierB) {
			t.Fatalf("the dial did not move on after the hop's ring time: line 1 %d calls; %v", h.carrierA.Calls(), h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("a hop the snapshot does not name rings from its own start", func(t *testing.T) {
		h := newRoutingHarness(t)
		var dialled time.Time
		behindTheDial(t, h, func() {
			// Line 2 was dialled a second before the engine stopped, and
			// no engine ran for 30 s
			dialled = h.clk.Now().Add(-time.Second)
			h.clk.Advance(30 * time.Second)
		})
		ends := dialled.Add(h.eng.cfg.OutboundRingTimeout)
		h.advance(ends.Sub(h.clk.Now()) - 2*time.Second)
		if len(h.liveCalls()) != 1 || h.carrierB.Calls() != 1 {
			t.Fatalf("before line 2's ring time ran out: live %d, line 2 %d calls", len(h.liveCalls()), h.carrierB.Calls())
		}
		h.advance(3 * time.Second)
		if h.carrierB.Calls() != 0 || len(h.liveCalls()) != 0 {
			t.Fatalf("after line 2's own ring time: line 2 %d calls, live %d", h.carrierB.Calls(), len(h.liveCalls()))
		}
		h.assertClean()
	})
}

// A line leg Asterisk cannot tell about as its ring time runs out may have
// answered while no engine ran: the dial asks again for the pair wait at most.
func TestTakeoverRule4ALegUnreadAtItsRingTime(t *testing.T) {
	// The restart lasts until past the ring time and the pair wait
	over := func(t *testing.T, between func(h *routingHarness)) *routingHarness {
		h := newRoutingHarness(t)
		h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.a1.Dial("112")
		h.advance(2 * time.Second)
		h.restart(func() {
			h.clk.Advance(DefaultEmergencyRing + emergencyPairWait)
			between(h)
		})
		return h
	}
	t.Run("it answered", func(t *testing.T) {
		h := over(t, func(h *routingHarness) {
			line := lineChannel(h, "1")
			h.carrierA.Answer()
			for h.ast.Pending() > 0 {
				<-h.ast.Events()
			}
			h.ast.FailChannelReads(line, 4)
		})
		h.advance(emergencyPairWait)
		if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
			t.Fatalf("line 1's answer did not connect: line 2 %d dials; %v", len(h.carrierB.Dials()), h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("it cannot be read any more", func(t *testing.T) {
		h := over(t, func(h *routingHarness) { h.ast.FailChannelReads(lineChannel(h, "1"), 1000) })
		h.advance(emergencyPairWait - time.Second)
		if h.carrierA.Calls() != 1 || h.carrierB.Calls() != 0 {
			t.Fatalf("within the pair wait: line 1 %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
		}
		h.advance(recheckEvery + time.Second)
		if h.carrierA.Calls() != 0 || h.carrierB.Calls() != 1 {
			t.Fatalf("after it: line 1 %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
		}
		h.a1.HangUp()
		h.advance(stockAgain) // the check after the reconnect asks no more
		h.assertClean()
	})
}

// A line leg the dial learns of only after the takeover, because Asterisk
// failed a read, has the ring time of rule 4 too: with another line to go
// the dial moves on after the emergency ring time, else the leg rings on.
func TestTakeoverRule4ALegLearnedLate(t *testing.T) {
	unread := map[string]func(h *routingHarness){
		"its channel could not be read": func(h *routingHarness) { h.ast.FailChannelReads(lineChannel(h, "2"), 1) },
		"its mark could not be read":    func(h *routingHarness) { h.ast.FailVariableReads(lineChannel(h, "2"), 3) },
	}
	for name, fail := range unread {
		t.Run(name+", another line to go", func(t *testing.T) {
			h, third := withLine3(t)
			behindTheDial(t, h, func() { fail(h) })
			h.advance(DefaultEmergencyRing - 5*time.Second)
			if h.carrierB.Calls() != 1 || third.Calls() != 0 {
				t.Fatalf("within its ring time: line 2 %d calls, line 3 %d", h.carrierB.Calls(), third.Calls())
			}
			h.advance(6 * time.Second)
			if h.carrierB.Calls() != 0 || third.Calls() != 1 {
				t.Fatalf("after its ring time: line 2 %d calls, line 3 %d", h.carrierB.Calls(), third.Calls())
			}
			third.Answer()
			h.settle()
			if !h.a1.TalksTo(third) {
				t.Fatalf("the answer on line 3 did not connect: %v", h.ast.Leftovers())
			}
			h.a1.HangUp()
			h.assertClean()
		})
		t.Run(name+", the last line", func(t *testing.T) {
			h := newRoutingHarness(t)
			behindTheDial(t, h, func() { fail(h) })
			h.advance(h.eng.cfg.OutboundRingTimeout - 5*time.Second)
			if n := len(h.carrierB.Dials()); n != 1 || h.carrierB.Calls() != 1 {
				t.Fatalf("line 2 was dialled %d times and has %d calls, want its one ringing call kept", n, h.carrierB.Calls())
			}
			h.advance(6 * time.Second)
			if n := len(h.carrierB.Dials()); n != 2 || h.carrierB.Calls() != 1 {
				t.Fatalf("after the ring time: line 2 %d dials, %d calls; want it dialled again", n, h.carrierB.Calls())
			}
			// Line 1 failed before the restart: the dial does not go back to it
			h.advance(h.eng.cfg.OutboundRingTimeout + 10*time.Second)
			if n := len(h.carrierA.Dials()); n != 1 {
				t.Fatalf("line 1, which failed, was dialled %d times", n)
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// The ring time of a line leg learned late (rule 4) beside what else goes on
// with the dial: another leg that rings, fails or runs out of time before, and
// the other server of a line. An answer is never cut, and no line that was not
// tried waits behind one that was.
func TestTakeoverRule4ALegLearnedLateBesideOthers(t *testing.T) {
	hour := fake.Behaviour{AnswerAfter: time.Hour}
	// rings checks which lines ring, each with one call, and that no other does
	rings := func(t *testing.T, h *routingHarness, when string, on ...*fake.Phone) {
		t.Helper()
		all := 0
		for id := range h.r.Trunks {
			for _, ep := range []string{id, id + SecondServerSuffix} {
				if ch := lineChannelAt(h, TrunkEndpointPrefix+ep); ch != "" {
					all++
				}
			}
		}
		for _, p := range on {
			if p.Calls() != 1 {
				t.Fatalf("%s: a line that should ring has %d calls; %v", when, p.Calls(), h.ast.Leftovers())
			}
		}
		if all != len(on) || len(h.liveCalls()) != 1 {
			t.Fatalf("%s: %d lines ring, want %d; %d live calls; %v", when, all, len(on), len(h.liveCalls()), h.ast.Leftovers())
		}
	}
	// markReadAt makes the reads of the stray leg's mark fail until the
	// recheck n: it is read at the start and at the takeover before
	markReadAt := func(h *routingHarness, n int) { h.ast.FailVariableReads("c1-9", 1+n) }
	// line1Rings rings line 1 for d with every other line ringing on
	line1Rings := func(h *routingHarness, d time.Duration) {
		h.carrierA.SetNumber("112", hour)
		h.carrierB.SetNumber("112", hour)
		h.a1.Dial("112")
		h.advance(d)
	}
	// line1StartedLater moves the start of line 1's leg in the snapshots
	line1StartedLater := func(t *testing.T, h *routingHarness, d time.Duration) {
		editSnapshots(t, h, func(m map[string]any) {
			dial := m["dial"].(map[string]any)
			ends, err := time.Parse(time.RFC3339Nano, dial["ends"].(string))
			if err != nil {
				t.Fatal(err)
			}
			dial["ends"] = ends.Add(d)
		})
	}

	t.Run("another line rings: both ring to the later end", func(t *testing.T) {
		h, third := withLine3(t)
		line1Rings(h, 10*time.Second)
		h.restart(func() { strayLegOn(t, h, "2"); markReadAt(h, 2) })
		h.advance(DefaultEmergencyRing - 2*time.Second)
		rings(t, h, "before the later end", h.carrierA, h.carrierB)
		h.advance(3 * time.Second)
		rings(t, h, "after it", third)
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("the other line's time ran out before, and its own is over", func(t *testing.T) {
		h, third := withLine3(t)
		line1Rings(h, 2*time.Second)
		h.restart(func() {
			strayLegOn(t, h, "2")
			line1StartedLater(t, h, 3*time.Second)
			h.clk.Advance(27 * time.Second)
			markReadAt(h, 3)
		})
		h.advance(2*recheckEvery - time.Second)
		rings(t, h, "after line 1's ring time", h.carrierB)
		h.advance(2*recheckEvery + time.Second)
		rings(t, h, "once line 2's leg was read", third)
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("the other line failed before: its own time counts", func(t *testing.T) {
		h, third := withLine3(t)
		line1Rings(h, 2*time.Second)
		h.restart(func() {
			strayLegOn(t, h, "2")
			line1StartedLater(t, h, 10*time.Second)
			markReadAt(h, 2)
		})
		h.carrierA.HangUp()
		h.advance(DefaultEmergencyRing - time.Second)
		rings(t, h, "within its ring time", h.carrierB)
		h.advance(2 * time.Second)
		rings(t, h, "after its ring time", third)
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("the last hop failed and its time ran out before", func(t *testing.T) {
		h := newRoutingHarness(t)
		line1Rings(h, 2*time.Second)
		h.carrierA.HangUp()
		h.advance(h.eng.cfg.OutboundRingTimeout - 4*time.Second)
		h.restart(func() { strayLeg(t, h); markReadAt(h, 3) })
		h.carrierB.HangUp()
		h.advance(2 * recheckEvery)
		rings(t, h, "after line 2's ring time", h.carrierA)
		h.advance(2 * recheckEvery)
		h.carrierA.Answer()
		h.settle()
		if !h.a1.TalksTo(h.carrierA) {
			t.Fatalf("line 1's answer did not connect: %v", h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("a leg that cannot be read yet may have answered", func(t *testing.T) {
		h, third := withLine3(t)
		behindTheDial(t, h, func() {
			strayLegOn(t, h, "3")
			h.clk.Advance(DefaultEmergencyRing + time.Second)
			third.Answer()
			for h.ast.Pending() > 0 {
				<-h.ast.Events()
			}
			h.ast.FailChannelReads(lineChannel(h, "2"), 1)
			h.ast.FailChannelReads("c1-9", 1000)
		})
		h.advance(4 * recheckEvery)
		h.ast.FailChannelReads("c1-9", 0)
		h.advance(recheckEvery)
		if !h.a1.TalksTo(third) || h.carrierB.Calls() != 0 {
			t.Fatalf("line 3's answer did not connect alone: line 2 %d calls; %v", h.carrierB.Calls(), h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
	// Its first read tells the answer, no read after it works
	for name, marks := range map[string]int{"as it joins": 3, "at the takeover": 0} {
		t.Run("a leg that answered and cannot be read again "+name, func(t *testing.T) {
			h, third := withLine3(t)
			behindTheDial(t, h, func() {
				id := lineChannel(h, "2")
				h.clk.Advance(DefaultEmergencyRing)
				h.carrierB.Answer()
				for h.ast.Pending() > 0 {
					<-h.ast.Events()
				}
				h.ast.FailVariableReads(id, marks)
				h.cfg.Asterisk = &readsFail{Port: h.ast, id: id, from: 2, to: 1000}
			})
			h.advance(4 * recheckEvery)
			if !h.a1.TalksTo(h.carrierB) || len(third.Dials()) != 0 {
				t.Fatalf("line 2's answer did not connect: line 3 %d dials; %v", len(third.Dials()), h.ast.Leftovers())
			}
			h.a1.HangUp()
			h.advance(stockAgain) // the check after the reconnect asks no more
			h.assertClean()
		})
	}
	t.Run("both lines left ring: neither is cut for the other", func(t *testing.T) {
		h, third := withLine3(t)
		behindTheDial(t, h, func() {
			strayLegOn(t, h, "3")
			h.ast.FailChannelReads(lineChannel(h, "2"), 1)
			h.ast.FailChannelReads("c1-9", 1)
		})
		h.advance(h.eng.cfg.OutboundRingTimeout - 5*time.Second)
		rings(t, h, "with no line left that does not ring", h.carrierB, third)
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("the second server of the snapshot's line: the next line follows", func(t *testing.T) {
		h, second := newSecondHarness(t, nil)
		second.SetNumber("112", hour)
		line1Rings(h, 2*time.Second)
		old := snapshots(h)
		h.carrierA.HangUp()
		h.advance(time.Second)
		h.restart(func() {
			putSnapshots(h, old)
			h.ast.FailChannelReads(lineChannel(h, "1"), 2)
		})
		h.advance(DefaultEmergencyRing - 3*time.Second)
		rings(t, h, "within the second server's ring time", second)
		h.advance(3 * time.Second)
		rings(t, h, "after it", h.carrierB)
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("the snapshot's line has a second server: an untried line goes first", func(t *testing.T) {
		h, third := withLine3(t)
		second := secondServerOf(h, "1")
		line1Rings(h, 2*time.Second)
		old := snapshots(h)
		h.carrierA.HangUp()
		h.settle()
		second.HangUp()
		h.advance(time.Second)
		h.restart(func() {
			putSnapshots(h, old)
			h.ast.FailChannelReads(lineChannel(h, "2"), 1)
		})
		h.advance(DefaultEmergencyRing - 3*time.Second)
		rings(t, h, "within line 2's ring time", h.carrierB)
		h.advance(3 * time.Second)
		rings(t, h, "after it", third)
		// Never dropped (P42): line 2 again, then line 1's second server
		h.advance(2 * DefaultEmergencyRing)
		rings(t, h, "once the route is through", second)
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("the line's own second server is next", func(t *testing.T) {
		h := newRoutingHarness(t)
		second := secondServerOf(h, "2")
		behindTheDial(t, h, func() { h.ast.FailChannelReads(lineChannel(h, "2"), 1) })
		h.advance(DefaultEmergencyRing + time.Second)
		rings(t, h, "after the first server's ring time", second)
		h.a1.HangUp()
		h.assertClean()
	})
}

// secondServerOf gives a line a second server, which rings for an hour on 112.
func secondServerOf(h *routingHarness, trunk string) *fake.Phone {
	tr := h.r.Trunks[trunk]
	tr.Second = true
	h.r.Trunks[trunk] = tr
	p := h.ast.AddPhone(TrunkEndpointPrefix+trunk+SecondServerSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Hour})
	p.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	return p
}

// lineChannelAt is the live channel on a line's endpoint.
func lineChannelAt(h *routingHarness, endpoint string) asterisk.ChannelID {
	ctx := context.Background()
	app, _ := h.ast.Application(ctx)
	for _, id := range app.Channels {
		if ch, err := h.ast.Channel(ctx, id); err == nil && strings.HasSuffix(ch.Endpoint(), endpoint) {
			return id
		}
	}
	return ""
}

// readsFail is an Asterisk that cannot tell about a channel from one time it
// is asked to another; n counts the times.
type readsFail struct {
	asterisk.Port
	id          asterisk.ChannelID
	from, to, n int
}

func (p *readsFail) Channel(ctx context.Context, id asterisk.ChannelID) (asterisk.Channel, error) {
	if id == p.id {
		if p.n++; p.n >= p.from && p.n <= p.to {
			return asterisk.Channel{}, &asterisk.Error{Op: "get channel", Kind: asterisk.ErrFailed, Status: 500}
		}
	}
	return p.Port.Channel(ctx, id)
}

// Rule 5: the next hop goes out only when no line leg is alive: the first
// hop of the route built again for the place's extension, device and
// number whose line neither the place nor a live leg has reached, the
// line's other server first when the place or a leg says it is still to
// try.
func TestTakeoverRule5TheNextHop(t *testing.T) {
	t.Run("after the ringing line fails", func(t *testing.T) {
		for _, c := range []struct {
			name  string
			first fake.Behaviour
			after func(h *routingHarness)
		}{
			{"declined", fake.Behaviour{AnswerAfter: time.Hour}, func(h *routingHarness) { h.carrierA.HangUp() }},
			{"no answer from the provider", fake.Behaviour{Unreachable: true, UnreachableAfter: 40 * time.Second},
				func(h *routingHarness) { h.advance(40 * time.Second) }},
		} {
			h := newRoutingHarness(t)
			ringingAt(t, h, c.first)
			h.restart(nil)
			h.advance(time.Second)
			if h.carrierA.Calls() != 1 {
				t.Fatalf("%s: the takeover ended the ringing line: %v", c.name, h.ast.Leftovers())
			}
			c.after(h)
			h.settle()
			h.advance(2 * time.Second)
			reachedLine2(t, h, c.name)
		}
	})
	t.Run("the line's second server, then the next line", func(t *testing.T) {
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
	})
	t.Run("the server the line runs on first, then the other", func(t *testing.T) {
		for _, c := range []struct {
			name    string
			between func(h *routingHarness)
		}{
			{"place", nil},
			{"older snapshot", func(h *routingHarness) {
				editSnapshots(t, h, func(m map[string]any) { delete(m, "dial") })
			}},
			{"second server taken off", func(h *routingHarness) {
				tr := h.r.Trunks["1"]
				tr.Second = false
				h.r.Trunks["1"] = tr
			}},
		} {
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
				t.Fatalf("%s: the second server does not ring first", c.name)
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
				t.Fatalf("%s: after the second server failed: second %d dials, first %d; want the first server once",
					c.name, len(second.Dials()), len(h.carrierA.Dials()))
			}
			h.a1.HangUp()
			h.assertClean()
		}
	})
	t.Run("a line removed meanwhile is not tried again", func(t *testing.T) {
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
	})
	t.Run("built for whom the route was built", func(t *testing.T) {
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
	})
	t.Run("the place keeps the number of a call transferred to it", func(t *testing.T) {
		// The caller's channel dialled the line's number, not 112: only
		// the place has it
		h := newRoutingHarness(t)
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
		h.restart(func() {
			editSnapshots(t, h, func(m map[string]any) {
				for _, l := range m["legs"].([]any) {
					delete(l.(map[string]any), "number")
					delete(l.(map[string]any), "e164")
				}
				m["head"].(map[string]any)["To"] = map[string]any{}
			})
		})
		h.carrierA.HangUp()
		h.settle()
		h.advance(time.Second)
		if db := h.carrierB.Dials(); len(db) != 1 || db[0].Number != "112" {
			t.Fatalf("line 2 got %+v, want 112 from the place", db)
		}
	})
	t.Run("the place keeps the number", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() {
			editSnapshots(t, h, func(m map[string]any) {
				for _, l := range m["legs"].([]any) {
					delete(l.(map[string]any), "number")
					delete(l.(map[string]any), "e164")
				}
				head := m["head"].(map[string]any)
				head["To"] = map[string]any{}
			})
		})
		h.carrierA.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		if db := h.carrierB.Dials(); len(db) != 1 || db[0].Number != "112" {
			t.Fatalf("line 2 got %+v, want 112 from the place", db)
		}
		reachedLine2(t, h, "number from the place")
	})
	t.Run("a hop that fails beside another live line leg leaves the call alone", func(t *testing.T) {
		h, third := withLine3(t)
		h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.a1.Dial("112")
		h.settle()
		h.advance(2 * time.Second)
		h.carrierA.HangUp()
		h.settle()
		h.advance(time.Second)
		// Line 2 rings; the restart finds a line 1 leg the former engine
		// missed beside it
		h.restart(func() { strayLeg(t, h) })
		h.advance(time.Second)
		h.carrierB.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		if len(h.liveCalls()) != 1 || h.carrierA.Calls() != 1 {
			t.Fatalf("line 2's failure ended the call or line 1's leg: %d live, line 1 %d calls; %v",
				len(h.liveCalls()), h.carrierA.Calls(), h.ast.Leftovers())
		}
		if n := len(third.Dials()); n != 0 {
			t.Fatalf("line 3 was dialled %d times while line 1 still rang", n)
		}
		h.carrierA.Answer()
		h.settle()
		if !h.a1.TalksTo(h.carrierA) {
			t.Fatalf("line 1's answer did not connect: %v", h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("a line learned after the takeover is tried after the untried ones", func(t *testing.T) {
		h, third := withLine3(t)
		// Line 2's leg cannot be read at the takeover: its line is learned
		// at the recheck
		behindTheDial(t, h, func() { h.ast.FailChannelReads(lineChannel(h, "2"), 1) })
		h.advance(2 * recheckEvery)
		var order []string
		dials := func() {
			for len(order) < len(h.carrierA.Dials())+len(h.carrierB.Dials())+len(third.Dials()) {
				switch {
				case len(h.carrierA.Dials()) > count(order, "1"):
					order = append(order, "1")
				case len(h.carrierB.Dials()) > count(order, "2"):
					order = append(order, "2")
				default:
					order = append(order, "3")
				}
			}
		}
		dials()
		for _, p := range []*fake.Phone{h.carrierB, third, h.carrierB} {
			if p.Calls() != 1 {
				t.Fatalf("no ringing leg where one was expected; dials %v; %v", order, h.ast.Leftovers())
			}
			p.HangUp()
			h.settle()
			h.advance(2 * time.Second)
			dials()
		}
		// Line 1, reached before the takeover, is not in the remaining hops
		// (rule 5); line 2 stays in them as the last resort
		if !slices.Equal(order, []string{"1", "2", "3", "2"}) {
			t.Errorf("dials %v, want line 1, line 2, line 3, then line 2 again", order)
		}
		if n := len(h.liveCalls()); n != 0 {
			t.Fatalf("%d calls live after the last hop failed", n)
		}
		h.assertClean()
	})
	t.Run("a ringing line that left during the restart", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() { h.carrierA.HangUp() })
		h.advance(2 * time.Second)
		reachedLine2(t, h, "line left")
	})
}

// Rule 6: the call ends only when no hop is left, or by the hop's ring
// time (rule 4).
func TestTakeoverRule6Ending(t *testing.T) {
	h := newRoutingHarness(t)
	ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(nil)
	h.carrierA.HangUp()
	h.settle()
	h.advance(time.Second)
	if len(h.liveCalls()) != 1 || h.carrierB.Calls() != 1 {
		t.Fatalf("with line 2 left the call ended: live %d, line 2 %d calls", len(h.liveCalls()), h.carrierB.Calls())
	}
	h.carrierB.HangUp()
	h.settle()
	h.advance(5 * time.Second)
	if len(h.liveCalls()) != 0 {
		t.Fatalf("with no hop left the call goes on: %+v", h.liveCalls())
	}
	rec, ok := h.journal.Get("c1")
	if !ok || !rec.Emergency || rec.Outcome != OutcomeTrunksFailed {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func count(s []string, v string) int {
	n := 0
	for _, x := range s {
		if x == v {
			n++
		}
	}
	return n
}

// An emergency call that was answered is never ended by a takeover, whatever
// its last snapshot says and whatever Asterisk cannot tell at the start
// (#2625): the engine goes on with the bridge that is there.
func TestATakeoverNeverEndsAnAnsweredEmergencyCall(t *testing.T) {
	ctx := context.Background()
	// answered dials 112 and lets line 1 answer; the snapshots are those of
	// the time it rang
	answered := func(t *testing.T, h *routingHarness, byAPI bool) (ringing map[asterisk.ChannelID]string) {
		t.Helper()
		h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		if byAPI {
			if _, err := h.eng.MakeCall(ctx, CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "112"}); err != nil {
				t.Fatal(err)
			}
			h.settle()
			h.a1.Answer()
		} else {
			h.a1.Dial("112")
		}
		h.settle()
		h.advance(2 * time.Second)
		if ringing = snapshots(h); len(ringing) == 0 {
			t.Fatal("no snapshot while the line rings")
		}
		h.carrierA.Answer()
		h.settle()
		if !h.a1.TalksTo(h.carrierA) {
			t.Fatalf("the call does not talk before the restart: %v", h.ast.Leftovers())
		}
		return ringing
	}
	// goesOn checks that the call talks for longer than any wait and ring
	// time of a takeover, and that the caller's hang-up ends all of it
	goesOn := func(t *testing.T, h *routingHarness, known bool) {
		t.Helper()
		h.advance(2 * time.Minute)
		if !h.a1.TalksTo(h.carrierA) {
			t.Fatalf("the takeover ended the call: %v", h.ast.Leftovers())
		}
		if n := h.carrierB.Calls(); n != 0 {
			t.Errorf("line 2 has %d calls", n)
		}
		if live := h.liveCalls(); known && (len(live) != 1 || !live[0].Emergency || live[0].State != CallTalking) {
			t.Errorf("live calls %+v", live)
		}
		h.a1.HangUp()
		h.settle()
		h.advance(emergencyPairWait + time.Second)
		h.assertClean()
	}
	for _, byAPI := range []bool{false, true} {
		name := map[bool]string{false: "dialled on the phone", true: "placed by the API"}[byAPI]
		t.Run("the snapshot says it rings, "+name, func(t *testing.T) {
			h := newRoutingHarness(t)
			ringing := answered(t, h, byAPI)
			added := h.ast.Count("bridge-add")
			h.restart(func() { putSnapshots(h, ringing) })
			if n := h.ast.Count("bridge-add"); n != added {
				t.Errorf("%d channels were put into a bridge again", n-added)
			}
			goesOn(t, h, true)
		})
	}
	t.Run("no snapshot", func(t *testing.T) {
		h := newRoutingHarness(t)
		answered(t, h, false)
		h.restart(func() { putSnapshots(h, nil) })
		goesOn(t, h, true)
	})
	t.Run("stopped between the line and the caller", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringing := answered(t, h, false)
		h.restart(func() {
			putSnapshots(h, ringing)
			app, _ := h.ast.Application(ctx)
			for _, id := range app.Channels {
				if id != lineChannel(h, "1") {
					if err := h.ast.RemoveFromBridge(ctx, "c1", id); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
		goesOn(t, h, true)
	})
	t.Run("another line leg is up too", func(t *testing.T) {
		// The fake lists the channels in no fixed order: both orders come up
		for range 6 {
			h := newRoutingHarness(t)
			answered(t, h, false)
			h.restart(func() {
				if _, err := h.ast.Originate(ctx, asterisk.OriginateRequest{ID: "c1-0", Endpoint: "PJSIP/112@trk-2",
					AppArgs: []string{"leg", "c1"}, Variables: map[string]string{EmergencyVar: "c1:callee"}}); err != nil {
					t.Fatal(err)
				}
				h.clk.Advance(2 * time.Second)
				if !h.carrierB.Answer() {
					t.Fatal("line 2 does not ring")
				}
				for h.ast.Pending() > 0 {
					<-h.ast.Events()
				}
				// No snapshot names either leg
				putSnapshots(h, nil)
			})
			goesOn(t, h, true)
		}
	})
	t.Run("the line's channel cannot be read and its ring time is over", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringing := answered(t, h, false)
		h.advance(3 * time.Minute)
		h.restart(func() {
			putSnapshots(h, ringing)
			h.ast.FailChannelReads(lineChannel(h, "1"), 1000)
		})
		goesOn(t, h, true)
	})
	t.Run("the bridge cannot be read and takes no command", func(t *testing.T) {
		h := newRoutingHarnessWith(t, func(c *Config) { c.CommandTimeout = 100 * time.Millisecond })
		ringing := answered(t, h, false)
		h.restart(func() {
			putSnapshots(h, ringing)
			h.ast.Stall("get bridge", 1)
			h.ast.Stall("add channel to bridge", 2)
		})
		goesOn(t, h, true)
	})
	t.Run("the caller's channel cannot be read", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringing := answered(t, h, false)
		h.restart(func() {
			app, _ := h.ast.Application(ctx)
			for _, id := range app.Channels {
				if id != lineChannel(h, "1") {
					h.ast.FailChannelReads(id, 1000)
				}
			}
			putSnapshots(h, ringing)
		})
		goesOn(t, h, false)
	})
}
