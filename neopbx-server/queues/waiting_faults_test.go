package queues

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A caller whose longest wait ends while the introduction still plays gets
// a callback that agents are offered: the introduction held the offers back
// for the caller on the line only.
func TestACallbackBookedDuringTheIntroIsOffered(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	// The fake plays the introduction for two seconds
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.Intro, q.IntroFull = "queue.welcome", true
		q.MaxWait, q.CallbackOnTimeout = time.Second, true
	}))
	k[0].Dial("801")
	h.advance(5 * time.Second)
	if c := h.counters("q1"); c.CallbacksBooked != 1 || k[0].Calls() != 0 {
		t.Fatalf("no callback is booked: %+v, %d calls", c, k[0].Calls())
	}
	if !ag[0].Ringing() {
		t.Fatal("the agent does not ring for the callback")
	}
	ag[0].Answer()
	h.settle()
	k[0].Answer()
	h.settle()
	if !k[0].TalksTo(ag[0]) {
		t.Fatal("agent and caller do not talk")
	}
	k[0].HangUp()
	h.settle()
	if w := h.live("q1").Waiting; w != 0 {
		t.Fatalf("%d still wait", w)
	}
	h.assertClean()
}

// With skill levels by time an agent of a level that is not on offer does
// not keep the agents of the level that is from being asked again.
func TestTimedSkillLevelsAskTheirAgentsAgain(t *testing.T) {
	for _, tc := range []struct {
		mode Escalation
		// after is how long the caller waited, offline the agent who comes
		// back then, want who is asked again and again from there on
		after   time.Duration
		offline int
		want    string
	}{
		{EscalateTime, 20 * time.Second, 0, "a2"},
		{EscalateTime, 0, -1, "a1"},
		{EscalateCumulative, 0, -1, "a1"},
	} {
		t.Run(fmt.Sprint(tc.mode, tc.after), func(t *testing.T) {
			h := newHarness(t)
			ag := h.agents(2, fake.Behaviour{})
			k := h.callers(1)
			h.load(h.queue("q1", "801", SkillsRingAll, 2, func(q *Queue) {
				q.Agents[0].Skill, q.Agents[1].Skill = 1, 2
				q.Escalation, q.EscalationAfter, q.Ring = tc.mode, max(tc.after, 200*time.Second), 5*time.Second
				if tc.after > 0 {
					q.EscalationAfter = tc.after
				}
			}))
			if tc.offline >= 0 {
				ag[tc.offline].SetOnline(false)
			}
			k[0].Dial("801")
			h.advance(tc.after)
			if tc.offline >= 0 {
				ag[tc.offline].SetOnline(true)
			}
			for round := range 4 {
				if got := h.ringing(); !slices.Equal(got, []string{tc.want}) {
					t.Fatalf("round %d rings %v, want %s", round+1, got, tc.want)
				}
				// The ring time ends, and the next round starts
				h.advance(5 * time.Second)
				h.advance(h.m.opts.RetryPause)
			}
			k[0].HangUp()
			h.assertClean()
		})
	}
}

// The interval of the announcements may change while callers wait: none at
// all stops them, a new one starts them.
func TestTheAnnouncementsFollowAChangeWhileCallersWait(t *testing.T) {
	for _, kind := range []string{"position", "comfort", "comfort without prompts"} {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			rec := &heard{}
			h.m.opts.Announcer = rec
			ag := h.agents(1, fake.Behaviour{})
			k := h.callers(1)
			ag[0].SetOnline(false)
			q := func(every time.Duration) Queue {
				return h.queue("q1", "801", RingAll, 1, func(q *Queue) {
					switch {
					case kind == "position":
						q.PositionEvery = every
					case every > 0:
						q.Comfort, q.ComfortEvery = []string{"queue.still_busy"}, every
					case kind == "comfort":
						q.Comfort = []string{"queue.still_busy"}
					}
				})
			}
			h.load(q(10 * time.Second))
			k[0].Dial("801")
			h.advance(10 * time.Second)
			if got := rec.take(); len(got) != 1 {
				t.Fatalf("played %v, want one announcement", got)
			}
			h.load(q(0))
			// Step by step: a timer that starts itself again without a
			// delay would never let the time pass
			end := h.clk.Now().Add(30 * time.Second)
			for step := 0; ; step++ {
				next, ok := h.clk.Next()
				if !ok || next.After(end) {
					break
				}
				if step > 200 {
					t.Fatal("a timer runs again and again without a pause")
				}
				h.clk.Set(next)
				h.settle()
			}
			h.clk.Set(end)
			h.settle()
			if got := rec.take(); len(got) != 0 {
				t.Fatalf("played %v after the announcements were turned off", got)
			}
			h.load(q(15 * time.Second))
			h.advance(15 * time.Second)
			if got := rec.take(); len(got) != 1 {
				t.Fatalf("played %v after the announcements were turned on, want one", got)
			}
			// A change of something else starts no interval again
			h.advance(10 * time.Second)
			h.load(q(15 * time.Second))
			h.advance(5 * time.Second)
			if got := rec.take(); len(got) != 1 {
				t.Fatalf("played %v, want the next one on time", got)
			}
			k[0].HangUp()
			h.assertClean()
		})
	}
}

// An agent who hands their call on is free although that call goes on: the
// waiting caller rings them at once, unless they have a break or wrap-up.
func TestAnAgentWhoHandsTheirCallOnGetsTheWaitingCaller(t *testing.T) {
	for _, tc := range []struct {
		name   string
		live   bool
		breaks bool
		// queueCall: the call the agent hands on came from the queue, whose
		// wrap-up holds then
		queueCall bool
	}{
		{name: "own call", live: true},
		{name: "own call, no live board"},
		{name: "on a break", live: true, breaks: true},
		{name: "queue call", live: true, queueCall: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			if !tc.live {
				h.m.opts.Publish = nil
			}
			ag := h.agents(1, fake.Behaviour{})
			x := h.ext("x1", "250", fake.Behaviour{})
			k := h.callers(2)
			h.breaks["a1"] = tc.breaks
			q := h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.WrapUp = 20 * time.Second })
			h.load(q)
			if tc.queueCall {
				k[0].Dial("801")
			} else {
				k[0].Dial("201")
			}
			h.settle()
			ag[0].Answer()
			h.settle()
			h.advance(30 * time.Second)
			k[1].Dial("801")
			h.settle()
			if err := h.eng.Transfer(context.Background(), "c1", "a1", "250"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			x.Answer()
			h.settle()
			if !k[0].TalksTo(x) {
				t.Fatal("the call does not go on")
			}
			switch {
			case tc.breaks:
				if ag[0].Ringing() {
					t.Fatal("the agent rings on their break")
				}
			case tc.queueCall:
				if ag[0].Ringing() {
					t.Fatal("the agent rings in their wrap-up")
				}
				if s := h.live("q1").Members[0].State; s != AgentWrapUp {
					t.Fatalf("the agent is %s, want the wrap-up", s)
				}
				if c := h.counters("q1"); c.Talked != 1 || c.TalkMS != 30000 {
					t.Fatalf("counters %+v, want the agent's own 30 s", c)
				}
				h.advance(20 * time.Second)
				fallthrough
			default:
				if !ag[0].Ringing() {
					t.Fatal("the agent does not ring for the waiting caller")
				}
				ag[0].Answer()
				h.settle()
				if !k[1].TalksTo(ag[0]) {
					t.Fatal("the waiting caller does not get the agent")
				}
			}
			// The end of the call handed on is nothing to the agent
			before := h.counters("q1")
			k[0].HangUp()
			h.settle()
			if c := h.counters("q1"); c.Talked != before.Talked || c.TalkMS != before.TalkMS {
				t.Fatalf("counters %+v after the call handed on ended, %+v before", c, before)
			}
			if s := h.live("q1").Members[0].State; !tc.breaks && s != AgentBusy {
				t.Fatalf("the agent is %s, want busy", s)
			}
			k[1].HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// An agent who gets the queue call back they handed on, because nobody took
// it, has their wrap-up after it as after any queue call.
func TestAQueueCallThatComesBackHasItsWrapUp(t *testing.T) {
	// A transfer nobody takes comes back after 20 seconds
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	h.ext("x1", "250", fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.WrapUp = 10 * time.Second }))
	k[0].Dial("801")
	h.settle()
	ag[0].Answer()
	h.advance(5 * time.Second)
	if err := h.eng.Transfer(context.Background(), "c1", "a1", "250"); err != nil {
		t.Fatal(err)
	}
	h.advance(31 * time.Second)
	if !ag[0].Ringing() {
		t.Fatal("the call does not come back")
	}
	ag[0].Answer()
	h.advance(5 * time.Second)
	k[0].HangUp()
	h.settle()
	if s := h.live("q1").Members[0].State; s != AgentWrapUp {
		t.Fatalf("the agent is %s, want the wrap-up", s)
	}
	if c := h.counters("q1"); c.Talked != 1 || c.TalkMS != 10000 {
		t.Fatalf("counters %+v", c)
	}
	h.assertClean()
}

// An agent who hands a callback's caller on is free as well.
func TestAnAgentWhoHandsACallbackOnGetsTheNextCaller(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	x := h.ext("x1", "250", fake.Behaviour{})
	k := h.callers(2)
	h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.MaxWait, q.CallbackOnTimeout = 5*time.Second, true }))
	ag[0].SetOnline(false)
	k[0].Dial("801")
	h.advance(8 * time.Second)
	ag[0].SetOnline(true)
	h.advance(3 * time.Second)
	ag[0].Answer()
	h.settle()
	k[0].Answer()
	h.advance(4 * time.Second)
	if !k[0].TalksTo(ag[0]) {
		t.Fatal("agent and caller do not talk")
	}
	k[1].Dial("801")
	h.settle()
	var id string
	for _, r := range h.journal.All() {
		if r.EndedAt.IsZero() && r.From.ExtensionID == "a1" {
			id = r.ID
		}
	}
	if err := h.eng.Transfer(context.Background(), id, "a1", "250"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	x.Answer()
	h.settle()
	if c := h.counters("q1"); c.CallbacksAnswered != 1 || c.TalkMS != 4000 {
		t.Fatalf("counters %+v", c)
	}
	if !ag[0].Ringing() {
		t.Fatal("the agent does not ring for the next caller")
	}
	k[0].HangUp()
	h.settle()
	if c := h.counters("q1"); c.CallbacksAnswered != 1 || c.TalkMS != 4000 {
		t.Fatalf("the callback counts twice: %+v", c)
	}
	k[1].HangUp()
	h.settle()
	h.assertClean()
}

// The callback's key does nothing once the queue sends the caller on: they
// left the line, and they go where the queue sends them.
func TestTheCallbackKeyDoesNothingWhileTheQueueSendsTheCallerOn(t *testing.T) {
	h := newHarness(t)
	rec := &heard{}
	h.m.opts.Announcer = rec
	ag := h.agents(1, fake.Behaviour{})
	op := h.ext("op", "290", fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.Callback, q.CallbackAfter, q.CallbackKey = CallbackOffer, 5*time.Second, "2"
		q.MaxWait, q.LeavePrompts = 20*time.Second, true
		q.Timeout = engine.Ref{Kind: engine.DestinationExtension, ID: "op"}
	}))
	ag[0].SetOnline(false)
	k[0].Dial("801")
	h.advance(20 * time.Second)
	if got := rec.take(); !slices.Contains(got, PromptNoAgents) {
		t.Fatalf("played %v", got)
	}
	k[0].SendDTMF("2")
	h.settle()
	if got := rec.take(); len(got) != 0 {
		t.Errorf("played %v after the key", got)
	}
	h.advance(3 * time.Second)
	if !op.Ringing() {
		t.Fatal("the timeout destination does not ring")
	}
	if c := h.counters("q1"); c.CallbacksBooked != 0 || c.TimedOut != 1 {
		t.Fatalf("counters %+v", c)
	}
	k[0].HangUp()
	h.settle()
	h.assertClean()
}

// A caller somebody transferred into the queue is the one who waits there:
// their name and number show, and a callback goes to them.
func TestACallerTransferredIntoTheQueueIsTheOneWhoWaits(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	bob := h.ext("bob", "290", fake.Behaviour{})
	k := h.callers(1)
	q := h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.MaxWait, q.CallbackOnTimeout = 60*time.Second, true
		q.PriorityCallers = []string{"3001"}
	})
	h.load(q)
	ag[0].SetOnline(false)
	// Bob calls the caller and transfers them into the queue
	bob.Dial("3001")
	h.settle()
	k[0].Answer()
	h.settle()
	if err := h.eng.Transfer(context.Background(), "c1", "bob", "801"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	check := func(when string) {
		t.Helper()
		l := h.live("q1")
		if len(l.Callers) != 1 || l.Callers[0].Number != "3001" || l.Callers[0].Name != "Ext 3001" {
			t.Fatalf("%s waits %+v, want 3001", when, l.Callers)
		}
	}
	check("after the transfer")
	h.restart(2 * time.Second)
	h.load(q)
	check("after a restart")
	h.advance(65 * time.Second)
	ag[0].SetOnline(true)
	h.advance(3 * time.Second)
	ag[0].Answer()
	h.settle()
	if bob.Ringing() || !k[0].Ringing() {
		t.Fatalf("the callback rings Bob: %v, the caller: %v", bob.Ringing(), k[0].Ringing())
	}
	k[0].Answer()
	h.settle()
	k[0].HangUp()
	h.settle()
	h.assertClean()
}

// Only a number that can be dialled is offered a callback.
func TestOnlyANumberThatCanBeDialledIsCalledBack(t *testing.T) {
	for number, want := range map[string]bool{"+493023125000": true, "03023125000": true, "3001": true,
		"": false, "+": false, "anonymous": false, "alice@example.org": false} {
		if got := (&caller{number: number}).callable(); got != want {
			t.Errorf("%q: %v, want %v", number, got, want)
		}
	}
}

// An agent who moves a queue call to another phone of theirs or to their
// mobile is on it all the time: no wrap-up starts and nobody else rings them
// until the call ends, and then their whole talk counts.
func TestAQueueCallMovedToTheMobileStaysTheAgents(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		t.Run(fmt.Sprint("mobile ", mobile), func(t *testing.T) {
			h, carrier, _ := mobileHarness(t)
			h.m.opts.Announcer = &heard{}
			ag := h.agents(1, fake.Behaviour{})
			h.dir.AddDevice(engine.Device{ID: "da1b", ExtensionID: "a1"})
			other := h.ast.AddPhone(engine.EndpointPrefix+"da1b", asterisk.Party{Name: "Ext 201", Number: "201"}, fake.Behaviour{})
			k := h.callers(2)
			h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.WrapUp = 10 * time.Second }))
			k[0].Dial("801")
			h.settle()
			ag[0].Answer()
			h.advance(5 * time.Second)
			k[1].Dial("801")
			h.settle()
			h.mu.Lock()
			h.published = nil
			h.mu.Unlock()
			req := engine.MoveRequest{CallID: "c1", ExtensionID: "a1", DeviceID: "da1b"}
			to := other
			if mobile {
				req.DeviceID, req.Number = "", mobileA1
				to = carrier
			}
			if _, err := h.eng.MoveCall(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			h.settle()
			to.Answer()
			h.advance(5 * time.Second)
			if !k[0].TalksTo(to) || ag[0].Calls() != 0 {
				t.Fatal("the call did not move")
			}
			if s := h.live("q1").Members[0].State; s != AgentBusy {
				t.Errorf("the agent is %s after the move, want busy", s)
			}
			h.mu.Lock()
			for _, p := range h.published {
				if s := p.Members["a1"]; s != AgentBusy {
					t.Errorf("the agent was %s on the way", s)
				}
			}
			h.mu.Unlock()
			if ag[0].Ringing() {
				t.Error("the next caller rings the agent who still talks")
			}
			k[0].HangUp()
			h.settle()
			if s := h.live("q1").Members[0].State; s != AgentWrapUp {
				t.Errorf("the agent is %s after the call, want the wrap-up", s)
			}
			if c := h.counters("q1"); c.Talked != 1 || c.TalkMS != 10000 {
				t.Errorf("counters %+v, want one talk of 10 s", c)
			}
			h.advance(10 * time.Second)
			if !ag[0].Ringing() {
				t.Error("the next caller does not ring after the wrap-up")
			}
			k[1].HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// An agent on two calls who hands the queue's one on has their talk time and
// wrap-up counted then, not when that call ends without them.
func TestAQueueCallHandedOnBesideAnotherCallIsOver(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	x := h.ext("x1", "250", fake.Behaviour{})
	y := h.ext("y1", "251", fake.Behaviour{AnswerAfter: time.Second})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.WrapUp = 10 * time.Second }))
	k[0].Dial("801")
	h.settle()
	ag[0].Answer()
	h.advance(5 * time.Second)
	ag[0].Hold()
	ag[0].Dial("251")
	h.advance(5 * time.Second)
	if !ag[0].TalksTo(y) {
		t.Fatal("the agent's second call is not up")
	}
	if err := h.eng.Transfer(context.Background(), "c1", "a1", "250"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	x.Answer()
	h.settle()
	if c := h.counters("q1"); c.Talked != 1 || c.TalkMS != 10000 {
		t.Errorf("counters %+v, want one talk of 10 s", c)
	}
	if s := h.live("q1").Members[0].State; s != AgentBusy {
		t.Errorf("the agent is %s, want busy with the other call", s)
	}
	h.advance(60 * time.Second)
	k[0].HangUp()
	h.settle()
	if c := h.counters("q1"); c.Talked != 1 || c.TalkMS != 10000 {
		t.Errorf("counters %+v after the call handed on ended", c)
	}
	y.HangUp()
	h.settle()
	if s := h.live("q1").Members[0].State; s != AgentAvailable {
		t.Errorf("the agent is %s, want available", s)
	}
	h.assertClean()
}
