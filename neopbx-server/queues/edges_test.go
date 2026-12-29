package queues

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func TestNoAgentRingsForTwoCallersAtOnce(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(2)
	h.load(h.queue("q1", "801", RingAll, 1))
	k[0].Dial("801")
	k[1].Dial("801")
	h.settle()
	if n := h.ast.Count("originate"); n != 1 {
		t.Fatalf("%d originates, want one for the one agent", n)
	}
	l := h.live("q1")
	if l.Waiting != 2 || !slices.Equal(l.Callers[0].Ringing, []string{"a1"}) || len(l.Callers[1].Ringing) != 0 {
		t.Fatalf("live %+v", l.Callers)
	}
	ag[0].Answer()
	h.settle()
	if !k[0].TalksTo(ag[0]) {
		t.Fatal("the first caller does not talk to the agent")
	}
	if k[1].Hears() != "moh" {
		t.Fatalf("the second caller hears %s", k[1].Hears())
	}
	k[0].HangUp()
	k[1].HangUp()
	h.assertClean()
}

func TestAnAgentOnAnotherCallIsSkipped(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(2, fake.Behaviour{})
	other := h.ext("x1", "250", fake.Behaviour{AnswerAfter: time.Second})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2))
	ag[0].Dial("250")
	h.advance(time.Second)
	k[0].Dial("801")
	h.settle()
	if got := h.ringing(); !slices.Equal(got, []string{"a2"}) {
		t.Fatalf("rings %v, want a2 (a1 is on a call)", got)
	}
	_ = other
	ag[0].HangUp()
	k[0].HangUp()
	h.assertClean()
}

func TestAnAgentFreedByTheirOwnCallGetsTheWaitingCaller(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	h.ext("x1", "250", fake.Behaviour{AnswerAfter: time.Second})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 1))
	ag[0].Dial("250")
	h.advance(time.Second)
	k[0].Dial("801")
	h.settle()
	if len(h.ringing()) != 0 {
		t.Fatal("the busy agent rings")
	}
	ag[0].HangUp()
	h.settle()
	if !ag[0].Ringing() {
		t.Fatal("the agent does not ring once their call ended")
	}
	k[0].HangUp()
	h.assertClean()
}

func TestCallersArrivingTogetherAreServedInArrivalOrder(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(3)
	h.load(h.queue("q1", "801", RingAll, 1))
	for _, p := range k {
		p.Dial("801")
	}
	h.settle()
	var order []string
	for range 3 {
		ag[0].Answer()
		h.settle()
		for i, p := range k {
			if p.TalksTo(ag[0]) {
				order = append(order, fmt.Sprintf("k%d", i+1))
				p.HangUp()
			}
		}
		h.settle()
	}
	if want := []string{"k1", "k2", "k3"}; !slices.Equal(order, want) {
		t.Fatalf("served %v, want %v", order, want)
	}
	h.assertClean()
}

func TestWrapUpHoldsTheAgentBack(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(2)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.WrapUp = 20 * time.Second }))
	k[0].Dial("801")
	h.settle()
	ag[0].Answer()
	h.advance(10 * time.Second)
	k[0].HangUp()
	h.settle()
	k[1].Dial("801")
	h.settle()
	if ag[0].Ringing() {
		t.Fatal("the agent rings during the wrap-up")
	}
	if l := h.live("q1"); l.Members[0].State != AgentWrapUp || !l.Members[0].WrapUpUntil.Equal(h.clk.Now().Add(20*time.Second)) {
		t.Fatalf("agent %+v", l.Members[0])
	}
	h.advance(19 * time.Second)
	if ag[0].Ringing() {
		t.Fatal("the agent rings before the wrap-up ends")
	}
	h.advance(time.Second)
	if !ag[0].Ringing() {
		t.Fatal("the agent does not ring after the wrap-up")
	}
	k[1].HangUp()
	h.assertClean()
}

func TestAgentOnABreakIsSkipped(t *testing.T) {
	h := newHarness(t)
	h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.breaks["a1"] = true
	h.load(h.queue("q1", "801", Hunt, 2))
	k[0].Dial("801")
	h.settle()
	if got := h.ringing(); !slices.Equal(got, []string{"a2"}) {
		t.Fatalf("rings %v, want a2", got)
	}
	if l := h.live("q1"); l.Members[0].State != AgentOnBreak {
		t.Fatalf("a1 is %s", l.Members[0].State)
	}
	k[0].HangUp()
	h.assertClean()
}

func TestLoggedOutAgentsAreNotRung(t *testing.T) {
	h := newHarness(t)
	h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 2, func(q *Queue) { q.Agents[0].LoggedIn = false }))
	k[0].Dial("801")
	h.settle()
	if got := h.ringing(); !slices.Equal(got, []string{"a2"}) {
		t.Fatalf("rings %v, want a2", got)
	}
	k[0].HangUp()
	h.assertClean()
}

func TestAgentsWhoMissCallsAreLoggedOut(t *testing.T) {
	h := newHarness(t)
	h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2, func(q *Queue) { q.MissedLogout = 2 }))
	k[0].Dial("801")
	h.settle()
	// a1, a2, pause, a1 again: a1 missed twice.
	h.advance(15 * time.Second)
	h.advance(15 * time.Second)
	h.advance(3 * time.Second)
	if got := h.ringing(); !slices.Equal(got, []string{"a1"}) {
		t.Fatalf("rings %v, want a1 the second time", got)
	}
	h.advance(15 * time.Second)
	l := h.live("q1")
	if l.Members[0].State != AgentLoggedOut {
		t.Fatalf("a1 is %s after missing two calls", l.Members[0].State)
	}
	if l.Counters.Missed < 3 {
		t.Fatalf("missed %d", l.Counters.Missed)
	}
	h.mu.Lock()
	changes := append([]AgentChange(nil), h.changes...)
	h.mu.Unlock()
	if len(changes) != 1 || changes[0].ExtensionID != "a1" || *changes[0].LoggedIn || changes[0].Reason != "missed_calls" {
		t.Fatalf("persisted %+v", changes)
	}
	// A reload with the store's old state does not log a1 back in.
	h.load(h.queues...)
	if l := h.live("q1"); l.Members[0].State != AgentLoggedOut {
		t.Fatalf("a1 is %s after a reload", l.Members[0].State)
	}
	k[0].HangUp()
	h.assertClean()
}

func TestRejectedOfferMovesToTheNextAgent(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2))
	k[0].Dial("801")
	h.settle()
	ag[0].HangUp()
	h.settle()
	if got := h.ringing(); !slices.Equal(got, []string{"a2"}) {
		t.Fatalf("rings %v, want a2 after a1 declined", got)
	}
	k[0].HangUp()
	h.settle()
	rec := h.rec("c1")
	var res []string
	for _, l := range rec.Legs {
		if l.Role == engine.RoleCallee {
			res = append(res, l.ExtensionID+":"+string(l.Result))
		}
	}
	if want := []string{"a1:rejected", "a2:cancelled"}; !slices.Equal(res, want) {
		t.Fatalf("legs %v, want %v", res, want)
	}
	h.assertClean()
}

func TestAgentWithoutADeviceOnlineIsPassedOver(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(2, fake.Behaviour{})
	ag[0].SetOnline(false)
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2))
	k[0].Dial("801")
	h.settle()
	if got := h.ringing(); !slices.Equal(got, []string{"a2"}) {
		t.Fatalf("rings %v, want a2", got)
	}
	k[0].HangUp()
	h.assertClean()
}

func TestPriorityCallersWaitAhead(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(3)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.PriorityCallers = []string{"3003"} }))
	ag[0].SetOnline(false)
	for _, p := range k {
		p.Dial("801")
		h.advance(time.Second)
	}
	l := h.live("q1")
	if l.Callers[0].Number != "3003" || !l.Callers[0].Priority || l.Callers[1].Number != "3001" {
		t.Fatalf("order %+v", l.Callers)
	}
	for _, p := range k {
		p.HangUp()
	}
	h.assertClean()
}

func TestAnAgentInTwoQueuesServesTheHigherPriorityFirst(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(2)
	low := h.queue("q1", "801", RingAll, 1)
	high := h.queue("q2", "802", RingAll, 1, func(q *Queue) { q.Priority = 5 })
	h.load(low, high)
	ag[0].SetOnline(false)
	k[0].Dial("801")
	h.advance(10 * time.Second)
	k[1].Dial("802")
	h.settle()
	ag[0].SetOnline(true)
	h.advance(3 * time.Second)
	ag[0].Answer()
	h.settle()
	if !k[1].TalksTo(ag[0]) {
		t.Fatal("the agent did not get the caller of the queue with the higher priority")
	}
	k[0].HangUp()
	k[1].HangUp()
	h.assertClean()
}

func TestMaxWaitSendsTheCallerToTheTimeoutDestination(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	op := h.ext("op", "290", fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.MaxWait = 40 * time.Second
		q.Timeout = engine.Ref{Kind: engine.DestinationExtension, ID: "op"}
	}))
	k[0].Dial("801")
	h.advance(39 * time.Second)
	if op.Ringing() {
		t.Fatal("the timeout destination rings early")
	}
	h.advance(time.Second)
	if !op.Ringing() || len(h.ringing()) != 0 {
		t.Fatalf("operator rings %v, agents ring %v", op.Ringing(), h.ringing())
	}
	op.Answer()
	h.settle()
	if !k[0].TalksTo(op) {
		t.Fatal("the caller does not talk to the timeout destination")
	}
	k[0].HangUp()
	h.settle()
	if c := h.counters("q1"); c.TimedOut != 1 || c.Abandoned != 0 {
		t.Fatalf("counters %+v", c)
	}
	rec := h.rec("c1")
	found := false
	for _, s := range rec.Segments {
		if s.Target.Kind == Kind && s.Result == "timeout" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no queue segment ended with timeout: %+v", rec.Segments)
	}
	h.assertClean()
}

func TestMaxWaitWithoutADestinationGivesUp(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.MaxWait = 30 * time.Second }))
	k[0].Dial("801")
	h.advance(30 * time.Second)
	// The caller, whom the queue answered, hears why before the call ends
	// (#1484): the congestion tone here, as the harness has no prompts
	if !h.ast.Did("play c1-") || !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "tone:congestion") {
		t.Fatalf("the caller heard nothing before the end: %v", h.ast.Actions())
	}
	h.advance(5 * time.Second)
	if k[0].Calls() != 0 {
		t.Fatal("the caller still waits")
	}
	if rec := h.rec("c1"); rec.Outcome != engine.OutcomeNoAnswer {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	h.assertClean()
}

func TestAFullQueueSendsCallersOn(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	op := h.ext("op", "290", fake.Behaviour{})
	k := h.callers(3)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.MaxCallers = 2
		q.Full = engine.Ref{Kind: engine.DestinationExtension, ID: "op"}
	}))
	for _, p := range k {
		p.Dial("801")
	}
	h.settle()
	if !op.Ringing() {
		t.Fatal("the third caller did not go to the full destination")
	}
	if l := h.live("q1"); l.Waiting != 2 || l.Counters.Full != 1 || l.Counters.Calls != 3 {
		t.Fatalf("live %+v", l.LiveSummary)
	}
	for _, p := range k {
		p.HangUp()
	}
	h.assertClean()
}

func TestNoAgentLoggedInSendsCallersToTheNoAgentsDestination(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	op := h.ext("op", "290", fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.Agents[0].LoggedIn = false
		q.NoAgents = engine.Ref{Kind: engine.DestinationExtension, ID: "op"}
	}))
	k[0].Dial("801")
	h.settle()
	if !op.Ringing() {
		t.Fatal("the no agents destination does not ring")
	}
	if c := h.counters("q1"); c.NoAgents != 1 {
		t.Fatalf("counters %+v", c)
	}
	k[0].HangUp()
	h.assertClean()
}

func TestQueuesThatOverflowIntoEachOtherStop(t *testing.T) {
	h := newHarness(t)
	// The queues are resolved through a counter: should the runtime guard
	// break, the call would bounce between the two queues inside one turn
	// of the engine and this test would hang until go test's timeout. Past
	// a bound the counter refuses the queue, so the test ends and fails at
	// once (#363).
	resolves := 0
	h.dests.Register(Kind, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
		resolves++
		if resolves > 4*maxQueueHops {
			return nil, errors.New("test: the queues resolved too often")
		}
		return h.m.resolveQueue(c, ref)
	}))
	k := h.callers(1)
	a := h.queue("q1", "801", RingAll, 0, func(q *Queue) {
		q.NoAgents = engine.Ref{Kind: Kind, ID: "q2"}
	})
	b := h.queue("q2", "802", RingAll, 0, func(q *Queue) {
		q.NoAgents = engine.Ref{Kind: Kind, ID: "q1"}
	})
	h.load(a, b)
	k[0].Dial("801")
	h.settle()
	if k[0].Calls() != 0 {
		t.Fatal("the call still goes on")
	}
	if c := h.counters("q1"); c.NoAgents < 2 || c.NoAgents > maxQueueHops {
		t.Fatalf("q1 saw the call %d times", c.NoAgents)
	}
	if resolves > maxQueueHops+1 {
		t.Fatalf("the queues were resolved %d times; the guard allows %d entries", resolves, maxQueueHops)
	}
	h.assertClean()
}

func TestSLABreachIsFlaggedAndCounted(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(2)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.SLA = 20 * time.Second }))
	k[0].Dial("801")
	h.advance(10 * time.Second)
	ag[0].Answer()
	h.settle()
	k[1].Dial("801")
	h.advance(20 * time.Second)
	l := h.live("q1")
	if !l.Callers[0].SLABreached || l.Counters.SLABreached != 1 || l.Counters.AnsweredInSLA != 1 {
		t.Fatalf("live %+v %+v", l.Callers, l.Counters)
	}
	k[0].HangUp()
	h.settle()
	ag[0].Answer()
	h.settle()
	if c := h.counters("q1"); c.Answered != 2 || c.AnsweredInSLA != 1 {
		t.Fatalf("counters %+v", c)
	}
	k[1].HangUp()
	h.assertClean()
}

func TestCountersResetAtMidnight(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.StatsReset = ResetDaily }))
	k[0].Dial("801")
	h.settle()
	ag[0].Answer()
	h.advance(time.Minute)
	k[0].HangUp()
	h.settle()
	if c := h.counters("q1"); c.Answered != 1 {
		t.Fatalf("counters %+v", c)
	}
	midnight := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	h.advance(midnight.Sub(h.clk.Now()) - time.Second)
	if c := h.counters("q1"); c.Answered != 1 {
		t.Fatal("the counters reset before midnight")
	}
	h.advance(time.Second)
	if c := h.counters("q1"); c.Answered != 0 || !c.Since.Equal(midnight) {
		t.Fatalf("after midnight %+v", c)
	}
	if err := h.m.StopTimers(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.assertClean()
}

func TestCountersResetAtMidnightOfAChangedZone(t *testing.T) {
	h := newHarness(t)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	zone := time.UTC
	h.m.opts.Location = func() *time.Location { return zone }
	h.agents(1, fake.Behaviour{})
	q := h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.StatsReset = ResetDaily })
	h.load(q)
	h.settle()
	zone = berlin
	h.load(q)
	midnight := time.Date(2026, 12, 8, 0, 0, 0, 0, berlin)
	h.advance(midnight.Sub(h.clk.Now()))
	if c := h.counters("q1"); !c.Since.Equal(midnight) {
		t.Fatalf("after midnight in Berlin %+v", c)
	}
	if err := h.m.StopTimers(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.assertClean()
}

func TestNextReset(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 12, 9, 15, 0, 0, 0, berlin) // a Wednesday
	for _, tc := range []struct {
		r    Reset
		want time.Time
		ok   bool
	}{
		{ResetNever, time.Time{}, false},
		{ResetDaily, time.Date(2026, 12, 10, 0, 0, 0, 0, berlin), true},
		{ResetWeekly, time.Date(2026, 12, 14, 0, 0, 0, 0, berlin), true},
		{ResetMonthly, time.Date(2027, 1, 1, 0, 0, 0, 0, berlin), true},
	} {
		got, ok := nextReset(tc.r, now, berlin)
		if ok != tc.ok || !got.Equal(tc.want) {
			t.Errorf("%s: %s %v, want %s", tc.r, got, ok, tc.want)
		}
	}
	monday := time.Date(2026, 12, 14, 0, 0, 0, 0, berlin)
	if got, _ := nextReset(ResetWeekly, monday, berlin); !got.Equal(monday.AddDate(0, 0, 7)) {
		t.Errorf("weekly from a Monday midnight: %s", got)
	}
}

func TestManualResetClearsTheCounters(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1))
	k[0].Dial("801")
	h.settle()
	k[0].HangUp()
	h.settle()
	if err := h.m.ResetCounters(t.Context(), "q1"); err != nil {
		t.Fatal(err)
	}
	if c := h.counters("q1"); c.Calls != 0 || c.Abandoned != 0 {
		t.Fatalf("counters %+v", c)
	}
	if err := h.m.ResetCounters(t.Context(), "nope"); err != ErrUnknownQueue {
		t.Fatalf("unknown queue: %v", err)
	}
	h.assertClean()
}

func TestDeletingAQueueEndsItsWaitingCalls(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1))
	k[0].Dial("801")
	h.settle()
	h.load()
	h.advance(5 * time.Second)
	if k[0].Calls() != 0 {
		t.Fatal("the caller still waits in a deleted queue")
	}
	h.assertClean()
}

func TestReloadKeepsWaitingCallersAndCounters(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 1))
	k[0].Dial("801")
	h.settle()
	h.load(h.queue("q1", "801", Hunt, 2, func(q *Queue) { q.Name = "Renamed" }))
	if l := h.live("q1"); l.Waiting != 1 || l.Counters.Calls != 1 {
		t.Fatalf("live %+v", l.LiveSummary)
	}
	ag[0].Answer()
	h.settle()
	if !k[0].TalksTo(ag[0]) {
		t.Fatal("the offer did not survive the reload")
	}
	k[0].HangUp()
	h.assertClean()
}

func TestLiveSummariesArePublished(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1))
	k[0].Dial("801")
	h.settle()
	h.mu.Lock()
	last := h.published[len(h.published)-1]
	h.mu.Unlock()
	if last.QueueID != "q1" || last.Waiting != 1 || last.Agents[AgentRinging] != 1 || !last.LongestSince.Equal(start) {
		t.Fatalf("last published %+v", last)
	}
	k[0].HangUp()
	h.settle()
	h.mu.Lock()
	last = h.published[len(h.published)-1]
	h.mu.Unlock()
	if last.Waiting != 0 || last.Agents[AgentAvailable] != 1 {
		t.Fatalf("last published %+v", last)
	}
	h.assertClean()
}

func TestWokenAgentDevicePicksUpQueueOfferAndSettlesStats(t *testing.T) {
	h := newHarness(t, func(c *engine.Config) {
		c.Pickup.Code = "*20*"
		c.Wakeable = func(id string) bool { return id == "da1" }
	})
	ag := h.agents(2, fake.Behaviour{})
	ag[0].SetOnline(false)
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 2, func(q *Queue) { q.WrapUp = 10 * time.Second }))

	k[0].Dial("801")
	h.settle()
	if !ag[1].Ringing() {
		t.Fatal("online agent device did not ring")
	}
	ag[0].SetOnline(true)
	ag[0].Dial("*20*201")
	h.settle()
	if !k[0].TalksTo(ag[0]) || ag[1].Ringing() {
		t.Fatal("woken agent device did not connect to the queue caller")
	}
	if c := h.counters("q1"); c.Answered != 1 {
		t.Fatalf("queue answered counter = %d, want 1", c.Answered)
	}
	// Agent 2 (whose offer was answered elsewhere) cannot hijack the live call via late pickup.
	ag[1].Dial("*20*202")
	h.settle()
	if !k[0].TalksTo(ag[0]) || k[0].TalksTo(ag[1]) {
		t.Fatal("other agent hijacked the answered queue call")
	}
	k[0].HangUp()
	h.settle()
	rec, ok := h.journal.Get("c1")
	if !ok {
		t.Fatal("missing call record c1")
	}
	for _, l := range rec.Legs {
		if l.DeviceID == "da2" && l.Result != engine.LegAnsweredElsewhere {
			t.Fatalf("other agent leg result = %q, want %q", l.Result, engine.LegAnsweredElsewhere)
		}
	}
	if l := h.live("q1"); l.Agents[AgentWrapUp] != 1 {
		t.Fatalf("agent did not enter wrap-up after pickup: %+v", l.Agents)
	}
	h.advance(10 * time.Second)
	h.assertClean()
}

func TestDecliningQueueAgentClearsOwnWakeAndAdvancesOffer(t *testing.T) {
	h := newHarness(t, func(c *engine.Config) {
		c.Pickup.Code = "*20*"
		c.Wakeable = func(id string) bool { return id == "da1-mobile" }
	})
	ag := h.agents(2, fake.Behaviour{})
	h.dir.AddDevice(engine.Device{ID: "da1-mobile", ExtensionID: "a1"})
	ag1Mobile := h.ast.AddPhone(engine.EndpointPrefix+"da1-mobile", asterisk.Party{Number: "201", Name: "Ext 201"}, fake.Behaviour{})
	ag1Mobile.SetOnline(false)

	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2))
	k[0].Dial("801")
	h.settle()
	if !ag[0].Ringing() {
		t.Fatal("first hunt agent did not ring")
	}
	// Agent 1 declines on their online desk phone: da1-mobile's wake clears and the queue offers Agent 2 at once.
	ag[0].HangUp()
	h.settle()
	if !ag[1].Ringing() {
		t.Fatal("queue did not advance to second agent when first agent declined with a wakeable mobile device")
	}
	live, err := h.eng.Calls(context.Background())
	if err != nil || len(live) != 1 || len(live[0].WakeDevices) != 0 || len(live[0].DeclinedWake) != 1 || live[0].DeclinedWake[0] != "da1-mobile" {
		t.Fatalf("unexpected queue wake snapshot after agent decline: %+v (%v)", live, err)
	}
	// Agent 1's woken mobile device comes online late and cannot hijack the call now ringing Agent 2.
	ag1Mobile.SetOnline(true)
	ag1Mobile.Dial("*20*201")
	h.settle()
	if k[0].TalksTo(ag1Mobile) || !ag[1].Ringing() {
		t.Fatal("declined agent's woken phone hijacked the queue call after advancing")
	}
	if !ag[1].Answer() {
		t.Fatal("second agent could not answer")
	}
	h.settle()
	k[0].HangUp()
	h.settle()
	h.assertClean()
}

// An agent whose only device is a sleeping phone app and whose status has
// push off cannot be woken (#400): the next agent rings at once.
func TestAQueuePassesAnAgentWhoseAppIsNotWokenAtOnce(t *testing.T) {
	h := newHarness(t, func(c *engine.Config) {
		c.Wakeable = func(id string) bool { return id == "da1" }
		c.PushOff = func(id string) bool { return id == "a1" }
	})
	ag := h.agents(2, fake.Behaviour{})
	ag[0].SetOnline(false)
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2))
	k[0].Dial("801")
	h.settle()
	if !ag[1].Ringing() {
		t.Error("the caller waits for an agent nobody wakes")
	}
	k[0].HangUp()
	h.settle()
	h.assertClean()
}
