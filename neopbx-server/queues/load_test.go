package queues

import (
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

// TestLoad200CallersAnd50Agents plays 200 callers arriving within a minute
// into a queue of 50 agents who answer after one to ten seconds and talk
// for half a minute to two minutes. It checks after every simulated second
// that no agent has two calls, and at the end that every caller was
// served, first come first offered, and that nothing is left.
func TestLoad200CallersAnd50Agents(t *testing.T) {
	for _, s := range []Strategy{RingAll, RoundRobin, FewestAnswered, SkillsHuntRandomStart} {
		t.Run(string(s), func(t *testing.T) {
			h := newHarness(t)
			agents := make([]*fake.Phone, 50)
			for i := range agents {
				id := fmt.Sprintf("a%d", i+1)
				agents[i] = h.ext(id, fmt.Sprintf("%d", 201+i), fake.Behaviour{
					AnswerAfter: time.Duration(1+i%10) * time.Second,
					HangUpAfter: time.Duration(30+(i*7)%91) * time.Second,
				})
			}
			callers := h.callers(200)
			q := h.queue("q1", "801", s, 50, func(q *Queue) {
				q.WrapUp = 5 * time.Second
				for i := range q.Agents {
					q.Agents[i].Skill = 1 + i%3
				}
			})
			h.load(q)
			arrival := map[string]int{}
			for i, p := range callers {
				p.Dial("801")
				arrival[fmt.Sprintf("c%d", i+1)] = i
				if i%4 == 3 {
					h.advance(time.Second)
					checkOneCallEach(t, agents)
				}
			}
			for range 1200 {
				h.advance(time.Second)
				checkOneCallEach(t, agents)
				if h.waitingCount() == 0 && h.liveCount() == 0 {
					break
				}
			}
			c := h.counters("q1")
			if c.Calls != 200 || c.Answered != 200 || c.Abandoned != 0 {
				t.Fatalf("counters %+v", c)
			}
			// First come, first offered: the first offer of each caller
			// starts no earlier than that of a caller who came before.
			type first struct {
				call string
				at   time.Time
			}
			var firsts []first
			for _, r := range h.journal.All() {
				for _, l := range r.Legs {
					if l.Role == engine.RoleCallee {
						firsts = append(firsts, first{r.ID, l.StartedAt})
						break
					}
				}
			}
			sort.SliceStable(firsts, func(i, j int) bool { return arrival[firsts[i].call] < arrival[firsts[j].call] })
			if s == RingAll || s == RoundRobin || s == FewestAnswered {
				for i := 1; i < len(firsts); i++ {
					if firsts[i].at.Before(firsts[i-1].at) {
						t.Fatalf("%s was offered at %s before %s at %s, who came first",
							firsts[i].call, firsts[i].at, firsts[i-1].call, firsts[i-1].at)
					}
				}
			}
			h.assertClean()
		})
	}
}

func checkOneCallEach(t *testing.T, agents []*fake.Phone) {
	t.Helper()
	for i, p := range agents {
		if n := p.Calls(); n > 1 {
			t.Fatalf("agent a%d has %d calls at once", i+1, n)
		}
	}
}

func (h *harness) waitingCount() int {
	n := 0
	_ = h.eng.Exec(h.t.Context(), func() { n = len(h.m.waiting) })
	return n
}

func (h *harness) liveCount() int {
	n := 0
	_ = h.eng.Exec(h.t.Context(), func() { n = len(h.eng.BusyExtensions()) })
	return n
}
