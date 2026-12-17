package queues

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The chat side reads an agent on a call, in wrap-up, and the counters
// the strategies order by (#523).
func TestChatAgentStatesFollowTheCalls(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2, func(q *Queue) { q.WrapUp = 20 * time.Second }))
	ctx := context.Background()
	state := func() map[string]ChatAgentState {
		t.Helper()
		st, err := h.m.ChatAgentStates(ctx, "q1")
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := state(); st["a1"].Busy() || st["a2"].Busy() || len(st) != 2 {
		t.Fatalf("before a call %+v", st)
	}
	// A call outside the queue makes the agent busy too.
	k[0].Dial("202")
	h.settle()
	if st := state(); !st["a2"].OnCall || st["a1"].Busy() {
		t.Fatalf("a2 rings for a call outside the queue: %+v", st)
	}
	k[0].HangUp()
	h.settle()
	if st := state(); st["a2"].Busy() {
		t.Fatalf("a2 after the outside call: %+v", st)
	}
	k[0].Dial("801")
	h.settle()
	if st := state(); !st["a1"].OnCall || st["a2"].Busy() {
		t.Fatalf("a1 rings: %+v", st)
	}
	ag[0].Answer()
	h.advance(10 * time.Second)
	k[0].HangUp()
	h.settle()
	st := state()
	if st["a1"].OnCall || !st["a1"].WrapUp || st["a1"].Answered != 1 || st["a1"].Talk != 10*time.Second {
		t.Fatalf("a1 in wrap-up: %+v", st["a1"])
	}
	if !st["a1"].FreeSince.After(st["a2"].FreeSince) {
		t.Errorf("a1 free since %v, a2 since %v", st["a1"].FreeSince, st["a2"].FreeSince)
	}
	h.advance(20 * time.Second)
	if st := state(); st["a1"].Busy() {
		t.Errorf("a1 after the wrap-up: %+v", st["a1"])
	}
	all, err := h.m.ChatAgentStates(ctx, "")
	if err != nil || len(all) != 2 {
		t.Errorf("every agent: %v %v", all, err)
	}
	if _, err := h.m.ChatAgentStates(ctx, "nope"); !errors.Is(err, ErrUnknownQueue) {
		t.Errorf("an unknown queue: %v", err)
	}
}

func TestChatOrderFollowsTheStrategy(t *testing.T) {
	at := start
	cands := []ChatCandidate{
		{ExtensionID: "a", Pos: 0, Skill: 2, ChatAgentState: ChatAgentState{FreeSince: at.Add(-time.Minute), Talk: time.Hour, Answered: 3}},
		{ExtensionID: "b", Pos: 2, Skill: 1, ChatAgentState: ChatAgentState{FreeSince: at.Add(-time.Hour), Talk: time.Minute, Answered: 9}},
		{ExtensionID: "c", Pos: 3, Skill: 1, ChatAgentState: ChatAgentState{FreeSince: at.Add(-2 * time.Minute), Talk: 2 * time.Hour, Answered: 1}},
	}
	before := slices.Clone(cands)
	order := func(s Strategy, start, next int) string {
		out := ""
		for _, c := range ChatOrder(s, cands, 4, start, next) {
			out += c.ExtensionID
		}
		return out
	}
	for _, tc := range []struct {
		s           Strategy
		start, next int
		want        string
	}{
		{RingAll, 0, 0, "abc"},
		{SkillsRingAll, 0, 0, "abc"},
		{Hunt, 0, 0, "abc"},
		{HuntByThreesPrioritized, 0, 0, "abc"},
		{HuntRandomStart, 1, 0, "bca"},
		{HuntRandomStart, 7, 0, "cab"},
		{RoundRobin, 0, 3, "cab"},
		{RoundRobin, 0, 4, "abc"},
		{LongestWaiting, 0, 0, "bca"},
		{LeastTalkTime, 0, 0, "bac"},
		{FewestAnswered, 0, 0, "cab"},
		{SkillsHuntRandomStart, 0, 0, "bc"},
		{SkillsFewestAnswered, 0, 0, "cb"},
		{SkillsRoundRobin, 0, 3, "cb"},
	} {
		if got := order(tc.s, tc.start, tc.next); got != tc.want {
			t.Errorf("%s (start %d, next %d): %s, want %s", tc.s, tc.start, tc.next, got, tc.want)
		}
	}
	// The random hunt by threes is a fixed shuffle of one chat.
	a, b := order(HuntByThreesRandom, 5, 0), order(HuntByThreesRandom, 5, 0)
	if a != b || len(a) != 3 {
		t.Errorf("the random hunt by threes: %s then %s", a, b)
	}
	if !slices.Equal(cands, before) {
		t.Error("ChatOrder changed its input")
	}
}

// A change of a queue's chats publishes its live numbers again, for the
// pages that follow queue.changed, and changes none of its call counters
// (#523).
func TestChatsChangedRepublishesTheCallNumbersUnchanged(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 1), h.queue("q2", "802", Hunt, 1))
	k[0].Dial("801")
	h.settle()
	ag[0].Answer()
	h.advance(10 * time.Second)
	k[0].HangUp()
	h.settle()
	before, err := h.m.Live(context.Background(), "q1")
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	n := len(h.published)
	h.mu.Unlock()
	h.m.ChatsChanged("q1")
	var got []LiveSummary
	deadline := time.Now().Add(5 * time.Second)
	for len(got) == 0 && time.Now().Before(deadline) {
		h.settle()
		h.mu.Lock()
		got = slices.Clone(h.published[n:])
		h.mu.Unlock()
	}
	if len(got) != 1 || got[0].QueueID != "q1" {
		t.Fatalf("after ChatsChanged published %+v, want q1 once", got)
	}
	// Marked as a chat change, so the queue.changed webhook skips it; the
	// call side's own summaries are not.
	if !got[0].ChatsOnly {
		t.Error("the summary of a chat change is not marked ChatsOnly")
	}
	h.mu.Lock()
	for _, s := range h.published[:n] {
		if s.ChatsOnly {
			t.Errorf("a summary of the calls is marked ChatsOnly: %+v", s)
		}
	}
	h.mu.Unlock()
	if got[0].Counters != before.Counters || got[0].Waiting != before.Waiting {
		t.Errorf("the call numbers changed: %+v, before %+v", got[0].Counters, before.Counters)
	}
	if before.Counters.Calls != 1 || before.Counters.Answered != 1 {
		t.Errorf("the call counters %+v, want the one call", before.Counters)
	}
	// An unknown queue publishes nothing.
	h.m.ChatsChanged("q9")
	time.Sleep(50 * time.Millisecond)
	h.settle()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.published) != n+1 {
		t.Errorf("an unknown queue published %+v", h.published[n+1:])
	}
}
