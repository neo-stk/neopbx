package queues

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// agentApp gives agent a1 a sleeping phone app the push can wake.
func agentApp(h *harness) *fake.Phone {
	h.dir.AddDevice(engine.Device{ID: "da1-app", ExtensionID: "a1"})
	p := h.ast.AddPhone(engine.EndpointPrefix+"da1-app", asterisk.Party{Number: "201", Name: "Ext 201"}, fake.Behaviour{})
	p.SetOnline(false)
	return p
}

func wakeAgentApp(c *engine.Config) { c.Wakeable = func(id string) bool { return id == "da1-app" } }

// The queue offers the caller to agent 1 for 20 s; the agent presses
// Answer on the woken app 2 s before the offer ends. The offer is no
// missed call while the app connects: agent 2 does not ring and agent 1,
// whom one missed call logs out, stays logged in. When the app answers,
// the queue counts an answered call; when it does not, the miss counts
// once the app's own ring time is over (#1075).
func TestAWokenAgentThatPressedAnswerHoldsTheOffer(t *testing.T) {
	for _, answers := range []bool{true, false} {
		name := "answers"
		if !answers {
			name = "does not answer"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, wakeAgentApp)
			ag := h.agents(2, fake.Behaviour{})
			app := agentApp(h)
			k := h.callers(1)
			h.load(h.queue("q1", "801", Hunt, 2, func(q *Queue) {
				q.Ring = 20 * time.Second
				q.MissedLogout = 1
			}))

			k[0].Dial("801")
			h.settle()
			if !ag[0].Ringing() || ag[1].Ringing() {
				t.Fatalf("ringing %v", h.ringing())
			}
			h.advance(18 * time.Second)
			app.SetOnline(true)
			if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c1", ExtensionID: "a1", DeviceID: "da1-app"}); err != nil {
				t.Fatalf("AnswerPending: %v", err)
			}
			h.settle()
			h.advance(5 * time.Second)
			if !app.Ringing() || ag[1].Ringing() {
				t.Fatalf("23 s: the app rings %v, agent 2 rings %v", app.Ringing(), ag[1].Ringing())
			}
			if c := h.counters("q1"); c.Missed != 0 {
				t.Fatalf("23 s: %d missed", c.Missed)
			}

			if answers {
				if !app.Answer() {
					t.Fatal("the app could not answer")
				}
				h.settle()
				if !k[0].TalksTo(app) || ag[1].Ringing() {
					t.Fatal("the caller does not talk to agent 1's app")
				}
				if c := h.counters("q1"); c.Answered != 1 || c.Missed != 0 {
					t.Errorf("counters %+v", c)
				}
				k[0].HangUp()
				h.settle()
				if l := h.live("q1"); l.Agents[AgentLoggedOut] != 0 {
					t.Errorf("agents %+v: agent 1 was logged out", l.Agents)
				}
				h.assertClean()
				return
			}

			// The app's own 30 s end 48 s into the call: then the miss,
			// and agent 2 rings.
			h.advance(24 * time.Second)
			if !app.Ringing() || ag[1].Ringing() {
				t.Fatalf("47 s: the app rings %v, agent 2 rings %v", app.Ringing(), ag[1].Ringing())
			}
			h.advance(time.Second)
			if app.Ringing() || !ag[1].Ringing() {
				t.Fatalf("48 s: the app rings %v, agent 2 rings %v", app.Ringing(), ag[1].Ringing())
			}
			if c := h.counters("q1"); c.Missed != 1 {
				t.Errorf("counters %+v", c)
			}
			k[0].HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// The caller may wait 30 s; agent 1's offer rings longer. The agent
// presses Answer on the woken app 2 s before the 30 s end. The caller is
// no timeout while the app connects: the queue keeps the caller and counts
// an answered call. When the app does not answer, the timeout counts once
// the app's own ring time is over and the call ends (#1075).
func TestAWokenAgentThatPressedAnswerHoldsTheMaximumWait(t *testing.T) {
	for _, answers := range []bool{true, false} {
		name := "answers"
		if !answers {
			name = "does not answer"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, wakeAgentApp)
			ag := h.agents(1, fake.Behaviour{})
			app := agentApp(h)
			k := h.callers(1)
			h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
				q.Ring = 2 * time.Minute
				q.MaxWait = 30 * time.Second
			}))

			k[0].Dial("801")
			h.settle()
			if !ag[0].Ringing() {
				t.Fatal("agent 1 does not ring")
			}
			h.advance(28 * time.Second)
			app.SetOnline(true)
			if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c1", ExtensionID: "a1", DeviceID: "da1-app"}); err != nil {
				t.Fatalf("AnswerPending: %v", err)
			}
			h.settle()
			h.advance(5 * time.Second)
			if !app.Ringing() || k[0].Calls() != 1 {
				t.Fatalf("33 s: the app rings %v, the caller has %d calls", app.Ringing(), k[0].Calls())
			}
			if c := h.counters("q1"); c.TimedOut != 0 {
				t.Fatalf("33 s: counters %+v", c)
			}

			if answers {
				if !app.Answer() {
					t.Fatal("the app could not answer")
				}
				h.settle()
				if !k[0].TalksTo(app) {
					t.Fatal("the caller does not talk to agent 1's app")
				}
				if c := h.counters("q1"); c.Answered != 1 || c.TimedOut != 0 {
					t.Errorf("counters %+v", c)
				}
				k[0].HangUp()
				h.settle()
				h.assertClean()
				return
			}

			h.advance(24 * time.Second)
			if !app.Ringing() || k[0].Calls() != 1 {
				t.Fatalf("57 s: the app rings %v, the caller has %d calls", app.Ringing(), k[0].Calls())
			}
			h.advance(time.Second)
			// The caller hears why for a moment before the call ends (#1484)
			h.advance(5 * time.Second)
			if app.Ringing() || k[0].Calls() != 0 {
				t.Fatalf("58 s: the app rings %v, the caller has %d calls", app.Ringing(), k[0].Calls())
			}
			if c := h.counters("q1"); c.TimedOut != 1 || c.Answered != 0 {
				t.Errorf("counters %+v", c)
			}
			if rec := h.rec("c1"); rec.Outcome != engine.OutcomeNoAnswer {
				t.Errorf("outcome %q", rec.Outcome)
			}
			h.assertClean()
		})
	}
}

// Agent 1's offer is over and waits for the app agent 1 pressed Answer on.
// Agent 2's offer started later and still runs: agent 2's woken app may
// still answer it.
func TestAnotherAgentStillAnswersWhileAnOfferWaits(t *testing.T) {
	h := newHarness(t, func(c *engine.Config) {
		c.Wakeable = func(id string) bool { return id == "da1-app" || id == "da2-app" }
	})
	ag := h.agents(2, fake.Behaviour{})
	app1 := agentApp(h)
	h.dir.AddDevice(engine.Device{ID: "da2-app", ExtensionID: "a2"})
	app2 := h.ast.AddPhone(engine.EndpointPrefix+"da2-app", asterisk.Party{Number: "202", Name: "Ext 202"}, fake.Behaviour{})
	app2.SetOnline(false)
	k := h.callers(2)
	h.load(h.queue("q1", "801", RingAll, 2, func(q *Queue) { q.Ring = 20 * time.Second }))

	// Agent 2 is in another call for the first 10 s.
	ag[1].Dial("3002")
	h.settle()
	k[1].Answer()
	h.settle()
	k[0].Dial("801")
	h.settle()
	if !ag[0].Ringing() || ag[1].Ringing() {
		t.Fatalf("ringing %v", h.ringing())
	}
	h.advance(10 * time.Second)
	k[1].HangUp()
	h.settle()
	if !ag[1].Ringing() {
		t.Fatalf("10 s: agent 2 is not offered the caller: %v", h.ringing())
	}
	h.advance(8 * time.Second)
	app1.SetOnline(true)
	if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c2", ExtensionID: "a1", DeviceID: "da1-app"}); err != nil {
		t.Fatalf("18 s: agent 1's AnswerPending: %v", err)
	}
	h.settle()
	h.advance(7 * time.Second)
	// 25 s: agent 1's offer ended at 20 s and waits; agent 2's runs to 30 s.
	app2.SetOnline(true)
	if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c2", ExtensionID: "a2", DeviceID: "da2-app"}); err != nil {
		t.Fatalf("25 s: agent 2 pressed Answer within the offer and got %v", err)
	}
	h.settle()
	if !app2.Answer() {
		t.Fatal("agent 2's app could not answer")
	}
	h.settle()
	if !k[0].TalksTo(app2) {
		t.Fatal("the caller does not talk to agent 2's app")
	}
	k[0].HangUp()
	h.settle()
	h.assertClean()
}

// Agent 1 takes the offer on a computer that was not rung ("answer here"
// from another client): AnswerPending dials it because the agent's desk
// phone has the offer. The desk phone then gives up by itself with no
// answer (480 after its own ring limit) before the offer's 20 s are over,
// so no device of the offer rings any more. The offer is no missed call
// while the computer connects: agent 2 does not ring, and the queue counts
// an answered call once the computer answers (#1161).
func TestAnOfferWhoseDevicesStoppedWaitsForTheAgentsAnswerElsewhere(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(2, fake.Behaviour{})
	ag[0].SetBehaviour(fake.Behaviour{FailCause: asterisk.CauseNoAnswer, RespondAfter: 19 * time.Second})
	h.dir.AddDevice(engine.Device{ID: "da1-pc", ExtensionID: "a1"})
	pc := h.ast.AddPhone(engine.EndpointPrefix+"da1-pc", asterisk.Party{Number: "201", Name: "Ext 201"}, fake.Behaviour{})
	pc.SetOnline(false)
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2, func(q *Queue) {
		q.Ring = 20 * time.Second
		q.MissedLogout = 1
	}))

	k[0].Dial("801")
	h.settle()
	if ag[1].Ringing() || pc.Ringing() {
		t.Fatalf("agent 2 rings %v, the computer %v", ag[1].Ringing(), pc.Ringing())
	}
	h.advance(18 * time.Second)
	pc.SetOnline(true)
	if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c1", ExtensionID: "a1", DeviceID: "da1-pc"}); err != nil {
		t.Fatalf("AnswerPending: %v", err)
	}
	h.settle()
	// 19 s: the desk phone gives up; 20 s: the offer's time ends.
	h.advance(5 * time.Second)
	if !pc.Ringing() || ag[1].Ringing() {
		t.Fatalf("23 s: computer %v, agent 2 %v", pc.Ringing(), ag[1].Ringing())
	}
	if c := h.counters("q1"); c.Missed != 0 {
		t.Fatalf("23 s: counters %+v", c)
	}
	if !pc.Answer() {
		t.Fatal("the computer could not answer")
	}
	h.settle()
	if !k[0].TalksTo(pc) || ag[1].Ringing() {
		t.Fatal("the caller does not talk to agent 1's computer")
	}
	if c := h.counters("q1"); c.Answered != 1 || c.Missed != 0 {
		t.Errorf("counters %+v", c)
	}
	if l := h.live("q1"); l.Agents[AgentLoggedOut] != 0 {
		t.Errorf("agents %+v: agent 1 was logged out", l.Agents)
	}
	k[0].HangUp()
	h.settle()
	h.assertClean()
}

// An agent whose only device in reach is a sleeping phone app closes that
// app and answers in the browser the push opened: the browser is rung for
// the offer although nothing woke it (#2677).
func TestAnAgentTakesAnOfferInTheBrowserItsPushOpened(t *testing.T) {
	h := newHarness(t, func(c *engine.Config) { c.Wakeable = func(id string) bool { return id == "da1" } })
	h.agents(1, fake.Behaviour{})[0].SetOnline(false)
	h.dir.AddDevice(engine.Device{ID: "da1-web", ExtensionID: "a1"})
	web := h.ast.AddPhone(engine.EndpointPrefix+"da1-web", asterisk.Party{Number: "201", Name: "Ext 201"}, fake.Behaviour{AnswerAfter: time.Second})
	web.SetOnline(false)
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 1))
	k[0].Dial("801")
	h.settle()
	web.SetOnline(true)
	if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c1", ExtensionID: "a1", DeviceID: "da1-web"}); err != nil {
		t.Fatalf("AnswerPending: %v", err)
	}
	h.advance(2 * time.Second)
	if !k[0].TalksTo(web) || h.counters("q1").Answered != 1 {
		t.Errorf("the browser talks %v, counters %+v", k[0].TalksTo(web), h.counters("q1"))
	}
	k[0].HangUp()
	h.settle()
	h.assertClean()
}
