package queues

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
)

// rounds lets nobody answer and returns who rings in each ring period of
// 15 seconds (the harness's ring time), n periods long.
func rounds(h *harness, n int) []string {
	var out []string
	for range n {
		out = append(out, strings.Join(h.ringing(), " "))
		h.advance(15 * time.Second)
	}
	return out
}

func TestEveryStrategyOffersInItsOrder(t *testing.T) {
	cases := []struct {
		s    Strategy
		want []string
	}{
		{RingAll, []string{"a1 a2 a3 a4", ""}},
		{Hunt, []string{"a1", "a2", "a3", "a4", ""}},
		{HuntByThreesPrioritized, []string{"a1 a2 a3", "a4", ""}},
		{LongestWaiting, []string{"a1", "a2", "a3", "a4", ""}},
		{LeastTalkTime, []string{"a1", "a2", "a3", "a4", ""}},
		{FewestAnswered, []string{"a1", "a2", "a3", "a4", ""}},
		{RoundRobin, []string{"a1", "a2", "a3", "a4", ""}},
	}
	for _, tc := range cases {
		t.Run(string(tc.s), func(t *testing.T) {
			h := newHarness(t)
			h.agents(4, fake.Behaviour{})
			k := h.callers(1)
			h.load(h.queue("q1", "801", tc.s, 4))
			k[0].Dial("801")
			h.settle()
			got := rounds(h, len(tc.want))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("rings %q, want %q", got, tc.want)
			}
			// After the retry pause the next round starts again.
			rang := false
			for range 20 {
				h.advance(time.Second)
				rang = rang || len(h.ringing()) > 0
			}
			if !rang {
				t.Fatal("no next round after the pause")
			}
			k[0].HangUp()
			h.assertClean()
		})
	}
}

func TestHuntByThreesRandomRingsThreeDifferentAgentsAtATime(t *testing.T) {
	h := newHarness(t)
	h.agents(7, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", HuntByThreesRandom, 7))
	k[0].Dial("801")
	h.settle()
	seen := map[string]int{}
	for i, r := range rounds(h, 3) {
		agents := strings.Fields(r)
		want := 3
		if i == 2 {
			want = 1
		}
		if len(agents) != want {
			t.Fatalf("round %d rings %v, want %d agents", i, agents, want)
		}
		for _, a := range agents {
			seen[a]++
		}
	}
	if len(seen) != 7 {
		t.Fatalf("one round of offers reached %d agents, want all 7 once: %v", len(seen), seen)
	}
	k[0].HangUp()
	h.assertClean()
}

func TestHuntRandomStartGoesOnInListOrderFromItsStart(t *testing.T) {
	h := newHarness(t)
	h.agents(5, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", HuntRandomStart, 5))
	k[0].Dial("801")
	h.settle()
	got := rounds(h, 5)
	var first int
	fmt.Sscanf(got[0], "a%d", &first)
	for i, r := range got {
		want := fmt.Sprintf("a%d", (first-1+i)%5+1)
		if r != want {
			t.Fatalf("round %d rings %q, want %q (all %v)", i, r, want, got)
		}
	}
	k[0].HangUp()
	h.assertClean()
}

func TestHuntRandomStartSpreadsCallersOverTheAgents(t *testing.T) {
	starts := map[string]bool{}
	for i := range 8 {
		h := newHarness(t)
		h.m.opts.Rand = rand.New(rand.NewPCG(uint64(i), 9))
		h.agents(4, fake.Behaviour{})
		k := h.callers(1)
		h.load(h.queue("q1", "801", HuntRandomStart, 4))
		k[0].Dial("801")
		h.settle()
		starts[strings.Join(h.ringing(), " ")] = true
		k[0].HangUp()
		h.assertClean()
	}
	if len(starts) < 2 {
		t.Fatalf("every caller started at the same agent: %v", starts)
	}
}

// answerFirst makes the next ringing agent answer, talk for talk and hang
// up, and returns the agent.
func answerFirst(t *testing.T, h *harness, talk time.Duration) string {
	t.Helper()
	r := h.ringing()
	if len(r) == 0 {
		t.Fatal("nobody rings")
	}
	p := h.agentDev[r[0]]
	p.Answer()
	h.advance(talk)
	p.HangUp()
	h.settle()
	return r[0]
}

func TestRoundRobinGoesOnAfterTheLastAgentOffered(t *testing.T) {
	h := newHarness(t)
	h.agents(3, fake.Behaviour{})
	k := h.callers(4)
	h.load(h.queue("q1", "801", RoundRobin, 3))
	var got []string
	for i := range 4 {
		k[i].Dial("801")
		h.settle()
		got = append(got, answerFirst(t, h, 10*time.Second))
	}
	if want := []string{"a1", "a2", "a3", "a1"}; !slices.Equal(got, want) {
		t.Fatalf("answered by %v, want %v", got, want)
	}
	h.assertClean()
}

func TestHuntAlwaysStartsWithTheFirstFreeAgent(t *testing.T) {
	h := newHarness(t)
	h.agents(3, fake.Behaviour{})
	k := h.callers(3)
	h.load(h.queue("q1", "801", Hunt, 3))
	var got []string
	for i := range 3 {
		k[i].Dial("801")
		h.settle()
		got = append(got, answerFirst(t, h, 10*time.Second))
	}
	if want := []string{"a1", "a1", "a1"}; !slices.Equal(got, want) {
		t.Fatalf("answered by %v, want %v", got, want)
	}
	h.assertClean()
}

func TestFewestAnsweredAndLeastTalkTimeBalanceTheAgents(t *testing.T) {
	for _, s := range []Strategy{FewestAnswered, LeastTalkTime} {
		t.Run(string(s), func(t *testing.T) {
			h := newHarness(t)
			h.agents(3, fake.Behaviour{})
			k := h.callers(6)
			h.load(h.queue("q1", "801", s, 3))
			var got []string
			for i := range 6 {
				k[i].Dial("801")
				h.settle()
				got = append(got, answerFirst(t, h, time.Duration(10+i)*time.Second))
			}
			if want := []string{"a1", "a2", "a3", "a1", "a2", "a3"}; !slices.Equal(got, want) {
				t.Fatalf("answered by %v, want %v", got, want)
			}
			h.assertClean()
		})
	}
}

func TestLongestWaitingPicksTheAgentFreeTheLongest(t *testing.T) {
	h := newHarness(t)
	h.agents(3, fake.Behaviour{})
	k := h.callers(4)
	h.load(h.queue("q1", "801", LongestWaiting, 3))
	var got []string
	for i := range 4 {
		k[i].Dial("801")
		h.settle()
		got = append(got, answerFirst(t, h, 10*time.Second))
	}
	if want := []string{"a1", "a2", "a3", "a1"}; !slices.Equal(got, want) {
		t.Fatalf("answered by %v, want %v", got, want)
	}
	h.assertClean()
}

func TestSkillsRingTheBestLevelThatIsFree(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(4, fake.Behaviour{})
	k := h.callers(2)
	q := h.queue("q1", "801", SkillsRingAll, 4, func(q *Queue) {
		q.Agents[0].Skill, q.Agents[1].Skill, q.Agents[2].Skill, q.Agents[3].Skill = 2, 1, 1, 3
	})
	h.load(q)
	k[0].Dial("801")
	h.settle()
	if got := h.ringing(); !slices.Equal(got, []string{"a2", "a3"}) {
		t.Fatalf("rings %v, want the level 1 agents a2 a3", got)
	}
	ag[1].Answer()
	h.settle()
	// a3 is free again and level 1; the next caller gets a3 alone.
	k[1].Dial("801")
	h.settle()
	if got := h.ringing(); !slices.Equal(got, []string{"a3"}) {
		t.Fatalf("rings %v, want a3", got)
	}
	ag[2].Answer()
	h.settle()
	k[0].HangUp()
	k[1].HangUp()
	h.settle()
	h.assertClean()
}

func TestSkillsEscalateToTheNextLevelWhenTheBestIsBusy(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(3, fake.Behaviour{})
	k := h.callers(2)
	q := h.queue("q1", "801", SkillsHuntRandomStart, 3, func(q *Queue) {
		q.Agents[0].Skill, q.Agents[1].Skill, q.Agents[2].Skill = 1, 2, 2
	})
	h.load(q)
	k[0].Dial("801")
	h.settle()
	if got := h.ringing(); !slices.Equal(got, []string{"a1"}) {
		t.Fatalf("rings %v, want a1", got)
	}
	ag[0].Answer()
	h.settle()
	k[1].Dial("801")
	h.settle()
	if got := h.ringing(); len(got) != 1 || got[0] == "a1" {
		t.Fatalf("rings %v, want one agent of level 2", got)
	}
	k[0].HangUp()
	k[1].HangUp()
	h.assertClean()
}

func TestTimeDrivenEscalationAddsTheNextLevel(t *testing.T) {
	for _, mode := range []Escalation{EscalateTime, EscalateCumulative} {
		t.Run(string(mode), func(t *testing.T) {
			h := newHarness(t)
			h.agents(3, fake.Behaviour{})
			k := h.callers(1)
			q := h.queue("q1", "801", SkillsRingAll, 3, func(q *Queue) {
				q.Agents[0].Skill, q.Agents[1].Skill, q.Agents[2].Skill = 1, 2, 3
				q.Escalation, q.EscalationAfter, q.Ring = mode, 20*time.Second, 90*time.Second
			})
			h.load(q)
			k[0].Dial("801")
			h.settle()
			if got := h.ringing(); !slices.Equal(got, []string{"a1"}) {
				t.Fatalf("rings %v, want a1", got)
			}
			h.advance(19 * time.Second)
			if got := h.ringing(); !slices.Equal(got, []string{"a1"}) {
				t.Fatalf("after 19 s rings %v, want a1", got)
			}
			h.advance(time.Second)
			if got := h.ringing(); !slices.Equal(got, []string{"a1", "a2"}) {
				t.Fatalf("after 20 s rings %v, want a1 a2", got)
			}
			k[0].HangUp()
			h.assertClean()
		})
	}
}

func TestEscalationPicksTheLevels(t *testing.T) {
	mk := func(skills ...int) *queueState {
		q := &queueState{byExt: map[string]*member{}}
		for i, s := range skills {
			mb := &member{ext: fmt.Sprintf("a%d", i+1), skill: s, loggedIn: true, pos: i}
			q.members = append(q.members, mb)
			q.byExt[mb.ext] = mb
		}
		return q
	}
	names := func(ms []*member) string {
		var out []string
		for _, mb := range ms {
			out = append(out, mb.ext)
		}
		return strings.Join(out, " ")
	}
	m := New(Options{})
	cases := []struct {
		mode   Escalation
		waited time.Duration
		free   []int // indexes of the free agents
		want   string
	}{
		{EscalateAvailability, 0, []int{0, 1, 2, 3}, "a1"},
		{EscalateAvailability, 0, []int{1, 2, 3}, "a2 a3"},
		{EscalateAvailability, 0, []int{3}, "a4"},
		{EscalateTime, 0, []int{0, 1, 2, 3}, "a1"},
		{EscalateTime, 0, []int{1, 2, 3}, ""},
		{EscalateTime, 25 * time.Second, []int{0, 1, 2, 3}, "a2 a3"},
		{EscalateTime, 45 * time.Second, []int{0, 1, 2, 3}, "a4"},
		{EscalateTime, 10 * time.Minute, []int{0, 1, 2, 3}, "a4"},
		{EscalateCumulative, 0, []int{0, 1, 2, 3}, "a1"},
		{EscalateCumulative, 25 * time.Second, []int{0, 1, 2, 3}, "a1 a2 a3"},
		{EscalateCumulative, 45 * time.Second, []int{1, 3}, "a2 a4"},
	}
	for _, tc := range cases {
		q := mk(1, 2, 2, 3)
		q.cfg.Escalation, q.cfg.EscalationAfter = tc.mode, 20*time.Second
		cl := &caller{q: q, arrived: start}
		var cands []*member
		for _, i := range tc.free {
			cands = append(cands, q.members[i])
		}
		if got := names(m.levels(cl, cands, start.Add(tc.waited))); got != tc.want {
			t.Errorf("%s after %s with %v free: %q, want %q", tc.mode, tc.waited, tc.free, got, tc.want)
		}
	}
}
