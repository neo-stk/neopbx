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

// snapshotGlobals are the global variables of the snapshots and their
// index.
func (h *harness) snapshotGlobals() map[string]string {
	out := h.ast.Globals("NPBX_ADOPT")
	delete(out, snapMarkerVar)
	return out
}

// phantom is a channel id of a call long gone whose index shard is n.
func phantom(n int) asterisk.ChannelID {
	for i := 0; ; i++ {
		id := asterisk.ChannelID(fmt.Sprintf("1700000000.%d", i))
		if snapShard(id) == n {
			return id
		}
	}
}

// leave puts a snapshot for a channel that is gone into Asterisk, with its
// index entry, as a former engine left it.
func leave(t *testing.T, ast *fake.Fake, id asterisk.ChannelID) {
	t.Helper()
	ctx := context.Background()
	if err := ast.SetGlobalVariable(ctx, SnapshotVar(id), `{"v":2}`); err != nil {
		t.Fatal(err)
	}
	idx := snapIndexVar(snapShard(id))
	v, _ := ast.GlobalVariable(ctx, idx)
	if err := ast.SetGlobalVariable(ctx, idx, strings.Trim(v+","+string(id), ",")); err != nil {
		t.Fatal(err)
	}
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
		leave(t, s.ast, "1700000000.9")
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

// Every emergency call is taken over before the store reads its index and
// the other calls' snapshots (rule P163): here 200 snapshots of gone
// channels wait in the index (#2016).
func TestEmergencyCallsAreTakenOverBeforeTheSnapshotsAreRead(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a2.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	if !h.a2.TalksTo(h.carrierA) {
		t.Fatalf("the emergency call does not talk: %v", h.ast.Leftovers())
	}
	h.a1.Dial("202")
	h.advance(2 * time.Second)
	h.stopEngine()
	for i := range 200 {
		leave(t, h.ast, phantom(i%snapIndexShards+0*i))
		_ = h.ast.SetGlobalVariable(context.Background(), SnapshotVar(asterisk.ChannelID(fmt.Sprintf("1700000001.%d", i))), `{"v":2}`)
	}
	before := len(h.ast.Actions())
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	acts := h.ast.Actions()[before:]
	emergency, index := -1, -1
	for i, a := range acts {
		if emergency < 0 && strings.HasPrefix(a, "set ") && strings.Contains(a, EmergencyVar+"=c1:") {
			emergency = i
		}
		if index < 0 && strings.HasPrefix(a, "get-global "+snapIndexPrefix) && !strings.HasPrefix(a, "get-global "+snapMarkerVar) {
			index = i
		}
	}
	if emergency < 0 || index < 0 || emergency > index {
		t.Fatalf("the emergency call was taken over at %d, the index read at %d: want the emergency call first", emergency, index)
	}
	if !h.a2.TalksTo(h.carrierA) {
		t.Fatalf("the emergency call did not survive the restart: %v", h.ast.Leftovers())
	}
	h.a2.HangUp()
	h.a1.HangUp()
	h.settle()
}

// A snapshot a version up to 0.0.531 left in a channel is read once, at
// the first start of a version that keeps them in globals: after the call
// left that state on the new version, a restart does not take the old one
// (#2016).
func TestAnOldChannelSnapshotDoesNotComeBack(t *testing.T) {
	var chans []asterisk.ChannelID
	var old string
	s := talkThenRestart(t, func(s *twoUsers, ids []asterisk.ChannelID) {
		ctx := context.Background()
		chans = ids
		for _, id := range ids {
			old, _ = s.ast.GlobalVariable(ctx, SnapshotVar(id))
			_ = s.ast.SetGlobalVariable(ctx, SnapshotVar(id), "")
			_ = s.ast.SetVariable(ctx, id, AdoptVar, old)
		}
		_ = s.ast.SetGlobalVariable(ctx, snapMarkerVar, "")
	})
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatalf("the call was not taken over from the old snapshot: %v", s.ast.Leftovers())
	}
	// The call's global snapshot goes, as when the call leaves the state
	// it describes, and the old value is in the channels again (a clear
	// that never landed)
	s.stopEngine()
	for _, id := range chans {
		_ = s.ast.SetGlobalVariable(context.Background(), SnapshotVar(id), "")
		_ = s.ast.SetVariable(context.Background(), id, AdoptVar, old)
	}
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	s.advance(5 * time.Second)
	if s.a1.Calls() != 0 || s.b1.Calls() != 0 {
		t.Fatalf("the old snapshot in the channels was taken over again: %v", s.ast.Leftovers())
	}
}

// A removal Asterisk does not take is tried again: neither the snapshot
// nor its index entry is left (#2016).
func TestAFailedRemovalIsTriedAgain(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CommandTimeout = 50 * time.Millisecond })
	s := &twoUsers{harness: h}
	s.alice, s.bob = h.user("alice", "201", "Alice"), h.user("bob", "202", "Bob")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	s.a1.Dial("202")
	s.advance(2 * time.Second)
	if len(s.snapshotGlobals()) == 0 {
		t.Fatal("no snapshot while the call talks")
	}
	h.ast.Stall("set global variable", 1)
	s.a1.HangUp()
	s.settle()
	if len(s.snapshotGlobals()) == 0 {
		t.Fatal("the stalled removal went through")
	}
	s.advance(snapRetry + time.Second)
	if left := s.snapshotGlobals(); len(left) != 0 {
		t.Fatalf("left after the retry: %v", left)
	}
	s.assertClean()
}

// An index shard that cannot be read at the start is not written over
// from what the engine knows; it is read again later, and what it names
// for gone channels goes then (#2016).
func TestAnUnreadableShardIsKeptAndReadAgain(t *testing.T) {
	gone := phantom(0)
	s := talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) {
		leave(t, s.ast, gone)
		// The marker's read and the first shard's read fail
		s.cfg.CommandTimeout = 50 * time.Millisecond
		s.ast.Stall("get global variable", 2)
	})
	if v := s.snapshotGlobals()[snapIndexVar(0)]; !strings.Contains(v, string(gone)) {
		t.Fatalf("shard 0 was written over: %q", v)
	}
	s.advance(snapRetry + time.Second)
	if v := s.snapshotGlobals()[SnapshotVar(gone)]; v != "" {
		t.Fatalf("the gone channel's snapshot is left after the shard was read again")
	}
	if v := s.snapshotGlobals()[snapIndexVar(0)]; strings.Contains(v, string(gone)) {
		t.Fatalf("shard 0 still names the gone channel: %q", v)
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// A server that stops while its first connect still reads the snapshots
// sends nothing more to Asterisk: no marker, no index and no removal, so a
// server stopped right after its start leaves every snapshot the next
// start needs.
func TestAStopDuringTheFirstReadingSendsNothingMore(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	gone := phantom(0)
	leave(t, s.ast, gone)
	kept := s.snapshotGlobals()
	s.stopEngine()
	s.ast.Stall("get global variable", 1)
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	// The first connect reads the marker and waits there
	for deadline := time.Now().Add(5 * time.Second); !s.ast.Did("stalled get global variable"); {
		if time.Now().After(deadline) {
			t.Fatal("the first connect did not read the snapshots' marker")
		}
		time.Sleep(time.Millisecond)
	}
	before := len(s.ast.Actions())
	s.stopEngine()
	for _, a := range s.ast.Actions()[before:] {
		if strings.HasPrefix(a, "set-global") || strings.HasPrefix(a, "get-global") || strings.HasPrefix(a, "hangup") {
			t.Errorf("after the stop began the engine sent %q", a)
		}
	}
	got := s.snapshotGlobals()
	for name, v := range kept {
		if got[name] != v {
			t.Errorf("%s was %q before the stop, %q after", name, v, got[name])
		}
	}
	// The next start finds them
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	if v := s.snapshotGlobals()[SnapshotVar(gone)]; v != "" {
		t.Errorf("the next start did not read the gone channel's snapshot: %q", v)
	}
	s.assertClean()
}
