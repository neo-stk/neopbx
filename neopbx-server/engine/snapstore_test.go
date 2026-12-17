package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// snapshotGlobals are the global variables of the snapshots and their
// index.
func (h *harness) snapshotGlobals() map[string]string {
	return h.ast.Globals("NPBX_ADOPT")
}

// The snapshots live in global variables while their calls talk and go
// with them: after many calls none is left, nor any index (#2016).
func TestSnapshotGlobalsGoWithTheirCalls(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	for i := range 20 {
		s.a1.Dial("202")
		s.advance(time.Second)
		if !s.a1.TalksTo(s.b1) {
			t.Fatalf("call %d does not talk", i)
		}
		if i == 0 {
			app, _ := s.ast.Application(context.Background())
			for _, id := range app.Channels {
				if v := s.snapshotGlobals()[SnapshotVar(id)]; !strings.Contains(v, `"state":"talking"`) {
					t.Fatalf("no snapshot for %s while the call talks: %q", id, v)
				}
				if idx := s.snapshotGlobals()[snapIndexVar(snapShard(id))]; !strings.Contains(idx, string(id)) {
					t.Fatalf("the index does not list %s: %q", id, idx)
				}
			}
		}
		s.a1.Hold()
		s.advance(time.Second)
		s.a1.Resume()
		s.advance(time.Second)
		if i%2 == 0 {
			s.a1.HangUp()
		} else {
			s.b1.HangUp()
		}
		s.settle()
	}
	if left := s.snapshotGlobals(); len(left) != 0 {
		t.Fatalf("%d snapshot globals left after the calls: %v", len(left), left)
	}
	s.assertClean()
}

// A started engine removes the snapshots of channels that ended while no
// engine ran, and of channels it did not take over (#2016).
func TestAStartedEngineRemovesTheSnapshotsOfEndedChannels(t *testing.T) {
	s := talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) {
		// A leftover of a call long gone, and alice hangs up while no
		// engine runs: bob's channel is not taken over then
		ctx := context.Background()
		gone := asterisk.ChannelID("1700000000.9")
		if err := s.ast.SetGlobalVariable(ctx, SnapshotVar(gone), `{"v":2}`); err != nil {
			t.Fatal(err)
		}
		idx := snapIndexVar(snapShard(gone))
		v, _ := s.ast.GlobalVariable(ctx, idx)
		if err := s.ast.SetGlobalVariable(ctx, idx, strings.Trim(v+","+string(gone), ",")); err != nil {
			t.Fatal(err)
		}
		s.a1.HangUp()
	})
	s.advance(5 * time.Second)
	if left := s.snapshotGlobals(); len(left) != 0 {
		t.Fatalf("snapshot globals left after the start: %v", left)
	}
	s.advance(time.Minute)
	s.assertClean()
}

// A snapshot counts only for a channel it names: one put under another
// call's channel is not taken over (#2016).
func TestASnapshotUnderAnotherChannelsNameIsNotTaken(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.user("alice", "201", "Alice"), h.user("bob", "202", "Bob")
	carol, dave := h.user("carol", "203", "Carol"), h.user("dave", "204", "Dave")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	c1 := h.device(carol, "c1", fake.Behaviour{})
	h.device(dave, "d1", fake.Behaviour{AnswerAfter: time.Second})
	first := a1.Dial("202")
	second := c1.Dial("204")
	h.advance(2 * time.Second)
	if !a1.TalksTo(b1) || len(h.liveCalls()) != 2 {
		t.Fatalf("the calls do not talk: %v", h.ast.Leftovers())
	}
	h.stopEngine()
	ctx := context.Background()
	v, _ := h.ast.GlobalVariable(ctx, SnapshotVar(first))
	if v == "" {
		t.Fatal("no snapshot")
	}
	for name := range h.ast.Globals("NPBX_ADOPT") {
		_ = h.ast.SetGlobalVariable(ctx, name, "")
	}
	// Alice's call's snapshot under carol's channel only
	_ = h.ast.SetGlobalVariable(ctx, SnapshotVar(second), v)
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(5 * time.Second)
	if a1.Calls() != 0 || b1.Calls() != 0 {
		t.Fatalf("a snapshot under another call's channel was taken over: %v", h.ast.Leftovers())
	}
	h.advance(time.Minute)
	h.assertClean()
}

// A snapshot that a version up to 0.0.531 wrote into the channels is still
// taken over, and cleared from the channel then (#2016).
func TestASnapshotInTheChannelOfAnOlderVersionIsTakenOver(t *testing.T) {
	var chans []asterisk.ChannelID
	s := talkThenRestart(t, func(s *twoUsers, ids []asterisk.ChannelID) {
		ctx := context.Background()
		chans = ids
		for _, id := range ids {
			v, _ := s.ast.GlobalVariable(ctx, SnapshotVar(id))
			_ = s.ast.SetGlobalVariable(ctx, SnapshotVar(id), "")
			if err := s.ast.SetVariable(ctx, id, AdoptVar, v); err != nil {
				t.Fatal(err)
			}
		}
	})
	s.advance(3 * time.Second)
	if !s.a1.TalksTo(s.b1) || len(s.liveCalls()) != 1 {
		t.Fatalf("the call was not taken over: %v", s.ast.Leftovers())
	}
	for _, id := range chans {
		if v, _ := s.ast.Variable(context.Background(), id, AdoptVar); v != "" {
			t.Errorf("the old snapshot stays in channel %s", id)
		}
		if v := s.snapshotGlobals()[SnapshotVar(id)]; v == "" {
			t.Errorf("no snapshot global for %s after the takeover", id)
		}
	}
	s.a1.HangUp()
	s.settle()
	if left := s.snapshotGlobals(); len(left) != 0 {
		t.Errorf("snapshot globals left: %v", left)
	}
	s.assertClean()
}
