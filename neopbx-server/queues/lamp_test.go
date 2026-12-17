package queues

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A queue login key (#308) dials *64<queue>*<own number>: each press
// toggles the agent's login to the queue and its lamp follows, the key of
// all queues logs out of every queue while the agent is in any, a key with
// another extension's number changes nothing, and a login from elsewhere
// (the console, through a reload) moves the lamp too.
func TestALoginKeyTogglesTheLoginAndItsLampFollows(t *testing.T) {
	h := newHarness(t)
	h.m.opts.Announcer = &heard{}
	ag := h.agents(2, fake.Behaviour{})
	q1 := h.queue("q1", "801", RingAll, 2)
	q2 := h.queue("q2", "802", RingAll, 1)
	one, all := Lamp{QueueID: "q1", ExtensionID: "a1"}, Lamp{ExtensionID: "a1"}
	load := func(qs ...Queue) {
		t.Helper()
		if err := h.m.Load(context.Background(), Snapshot{Queues: qs, Breaks: h.breaks, Lamps: []Lamp{one, all}}); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	load(q1, q2)
	lamps := func(wantOne, wantAll asterisk.DeviceState) {
		t.Helper()
		if got1, gotAll := h.ast.DeviceState(one.Name()), h.ast.DeviceState(all.Name()); got1 != wantOne || gotAll != wantAll {
			t.Fatalf("lamps %s %s, want %s %s", got1, gotAll, wantOne, wantAll)
		}
	}
	in := func(q, ext string) bool {
		for _, mb := range h.live(q).Members {
			if mb.ExtensionID == ext {
				return mb.State != AgentLoggedOut
			}
		}
		t.Fatalf("%s is no agent of %s", ext, q)
		return false
	}
	press := func(p *fake.Phone, number string) {
		t.Helper()
		p.Dial(number)
		h.advance(3 * time.Second)
	}
	lamps(asterisk.DeviceInUse, asterisk.DeviceInUse)

	press(ag[0], "*64801*201")
	if in("q1", "a1") || !in("q2", "a1") {
		t.Fatal("the key did not log a1 out of 801 alone")
	}
	lamps(asterisk.DeviceNotInUse, asterisk.DeviceInUse)
	press(ag[0], "*64801*201")
	if !in("q1", "a1") {
		t.Fatal("the second press did not log a1 back in")
	}
	lamps(asterisk.DeviceInUse, asterisk.DeviceInUse)

	// a2 presses a key with a1's number: nobody changes, the call is refused
	press(ag[1], "*64801*201")
	if !in("q1", "a1") || !in("q1", "a2") {
		t.Fatal("a key with another extension's number changed a login")
	}
	if r := h.rec("c3"); r.Outcome != engine.OutcomeBlocked {
		t.Fatalf("the foreign key's call ended %s, want blocked", r.Outcome)
	}

	// The key of all queues: in somewhere, so out of every queue
	press(ag[0], "*64*201")
	if in("q1", "a1") || in("q2", "a1") {
		t.Fatal("the all-queues key left a1 logged in")
	}
	lamps(asterisk.DeviceNotInUse, asterisk.DeviceNotInUse)
	// The plain code toggles as well, as a key typed in by hand dials it
	press(ag[0], "*64802")
	if !in("q2", "a1") || in("q1", "a1") {
		t.Fatal("*64802 did not log a1 into 802 alone")
	}
	lamps(asterisk.DeviceNotInUse, asterisk.DeviceInUse)

	// The store writes what the keys did, then a login from the console
	// reaches the engine as a reload
	q1.Agents[0].LoggedIn = false
	load(q1, q2)
	lamps(asterisk.DeviceNotInUse, asterisk.DeviceInUse)
	q1.Agents[0].LoggedIn = true
	load(q1, q2)
	lamps(asterisk.DeviceInUse, asterisk.DeviceInUse)
	h.assertClean()
}
