package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The engine runs every Asterisk command from its one loop. A request
// Asterisk does not answer holds the loop until the command timeout, then
// the call it belongs to fails and every other call goes on (issue #55).
// Each operation the engine sends is stalled once here; a command sent
// without a deadline would hold the loop for good and fail the test in
// settle.
func TestTheEngineKeepsServingCallsWhileARequestHangs(t *testing.T) {
	ops := []string{
		"get endpoint", "originate", "ring channel", "answer channel",
		"create bridge", "add channel to bridge", "hang up channel", "destroy bridge",
	}
	for _, op := range ops {
		t.Run(op, func(t *testing.T) {
			h := newHarness(t, func(c *Config) { c.CommandTimeout = 50 * time.Millisecond })
			alice := h.user("alice", "201", "Alice Example")
			bob := h.user("bob", "202", "Bob Example")
			carol := h.user("carol", "203", "Carol Example")
			dave := h.user("dave", "204", "Dave Example")
			a1 := h.device(alice, "a1", fake.Behaviour{})
			b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 5 * time.Second})
			c1 := h.device(carol, "c1", fake.Behaviour{})
			d1 := h.device(dave, "d1", fake.Behaviour{})

			// Another call talks while the stalled one runs.
			c1.Dial("204")
			h.settle()
			d1.Answer()
			h.settle()
			if !c1.TalksTo(d1) {
				t.Fatal("c1 does not talk to d1")
			}

			h.ast.Stall(op, 1)
			began := time.Now()
			a1.Dial("202")
			h.advance(7 * time.Second)
			if took := time.Since(began); took > 2*time.Second {
				t.Errorf("the calls took %v of real time", took)
			}
			if !h.ast.Did("stalled " + op) {
				t.Fatalf("the engine never sent %q: %v", op, h.ast.Actions())
			}
			if !c1.TalksTo(d1) {
				t.Fatalf("the other call does not talk: %v", h.ast.Leftovers())
			}
			rec := h.call("c2")
			if !rec.Ended() {
				t.Fatalf("the call with the stalled request did not end: %+v", rec)
			}
			// A new call after the stall works as usual.
			a1.Dial("202")
			h.advance(time.Second)
			if !a1.TalksTo(b1) {
				t.Fatalf("a new call does not talk: %v", h.ast.Leftovers())
			}
			a1.HangUp()
			h.settle()

			c1.HangUp()
			h.settle()
			// A stalled hang-up or bridge removal is tried again: nothing
			// is left without a reconnect (#91).
			h.advance(2 * time.Second)
			if st, _ := h.eng.Stats(t.Context()); st != (Stats{}) {
				t.Errorf("left in the engine before any reconnect: %+v; in Asterisk: %v", st, h.ast.Leftovers())
			}
			if left := h.ast.Leftovers(); len(left) != 0 {
				t.Errorf("left in Asterisk before any reconnect: %v", left)
			}
			h.ast.Disconnect()
			h.ast.Reconnect()
			h.advance(3 * time.Second)
			if a1.Calls() != 0 || b1.Calls() != 0 {
				t.Errorf("phones still have calls: %v", h.ast.Leftovers())
			}
			h.assertClean()
		})
	}
}

// A device whose dial hangs is dialled again and holds up no other one.
func TestADialThatHangsLeavesTheOtherDeviceRinging(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CommandTimeout = 50 * time.Millisecond })
	alice := h.user("alice", "201", "Alice Example")
	bob := h.user("bob", "202", "Bob Example")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	h.device(bob, "b1", fake.Behaviour{})
	b2 := h.device(bob, "b2", fake.Behaviour{AnswerAfter: time.Second})
	h.ast.Stall("originate", 1)
	a1.Dial("202")
	h.advance(time.Second)
	if !a1.TalksTo(b2) {
		t.Fatalf("caller does not talk to b2: %v", h.ast.Leftovers())
	}
	rec := h.call("c1")
	if got := h.legResult(rec, "b1"); got.Result != LegAnsweredElsewhere {
		t.Errorf("b1's leg %+v, want answered elsewhere", got)
	}
	a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.Cause != asterisk.CauseNormal {
		t.Errorf("record %+v", rec)
	}
	h.assertClean()
}

// A hang-up that keeps failing is tried cleanupTries times; then the
// engine forgets the call and the orphan check removes the channel (#91).
func TestACleanupThatKeepsFailingEndsInTheOrphanCheck(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CommandTimeout = 20 * time.Millisecond })
	alice := h.user("alice", "201", "Alice Example")
	bob := h.user("bob", "202", "Bob Example")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(time.Second)
	if !a1.TalksTo(b1) {
		t.Fatal("call does not talk")
	}
	h.ast.Stall("hang up channel", 1+cleanupTries)
	b1.HangUp()
	h.advance(15 * time.Second)
	if st, _ := h.eng.Stats(t.Context()); st.Calls != 1 {
		t.Fatalf("the engine gave up too early: %+v", st)
	}
	h.advance(20 * time.Second)
	if n := h.ast.Count("stalled hang up channel"); n != 1+cleanupTries {
		t.Errorf("%d stalled hang-ups, want %d", n, 1+cleanupTries)
	}
	if a1.Calls() != 0 {
		t.Fatalf("the orphan check did not hang up the caller: %v", h.ast.Leftovers())
	}
	h.assertClean()
}
