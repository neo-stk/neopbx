package queues

import (
	"cmp"
	"context"
	"math/rand/v2"
	"slices"
	"time"
)

// A queue offers its chats (package chat) by the same strategy as its
// calls (#523). The chat keeps its offers in the store; this file only
// answers what it needs from the call side: the agents' live state and
// the strategy's order. Nothing here changes a call.

// ChatAgentState is what the call side knows of an agent of a queue.
type ChatAgentState struct {
	// OnCall: on a call, ringing for one, or offered a queue call now.
	OnCall bool
	// WrapUp: in the wrap-up after a queue call.
	WrapUp bool
	// FreeSince is when the agent's last queue call ended (with its
	// wrap-up), or when they logged in; longest waiting orders by it.
	FreeSince time.Time
	// Talk and Answered are the agent's talk time and answered calls in
	// the queue since the counters were reset, for least talk time and
	// fewest answered.
	Talk     time.Duration
	Answered int
}

// Busy reports an agent a queue that offers no chats during calls
// skips: on a call or in wrap-up.
func (a ChatAgentState) Busy() bool { return a.OnCall || a.WrapUp }

// ChatsChanged tells the Manager that the chats of a queue changed (one
// started waiting, was taken, handed on or ended): it publishes the
// queue's live numbers again, so the pages that follow queue.changed read
// its chat numbers anew. Any goroutine; it does not wait for the engine.
func (m *Manager) ChatsChanged(queueID string) {
	if m.opts.Publish == nil || m.engine() == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = m.exec(ctx, func() {
			if q := m.queues[queueID]; q != nil && m.eng != nil {
				s := m.summary(q, m.eng.BusyExtensions(), m.eng.Now())
				s.ChatsOnly = true
				q.published = s.Members
				m.opts.Publish(s)
			}
		})
	}()
}

// ChatAgentStates answers the state of a queue's agents by extension id,
// or of every agent of every queue for queueID "". It may be called from
// any goroutine; ErrNotRunning without the call engine, ErrUnknownQueue
// for a queue the Manager does not run.
func (m *Manager) ChatAgentStates(ctx context.Context, queueID string) (map[string]ChatAgentState, error) {
	var out map[string]ChatAgentState
	var unknown bool
	err := m.exec(ctx, func() {
		busy := m.eng.BusyExtensions()
		now := m.eng.Now()
		res := map[string]ChatAgentState{}
		state := func(ext string) ChatAgentState {
			a := m.agents[ext]
			st := ChatAgentState{OnCall: busy[ext]}
			if a != nil {
				st.OnCall = st.OnCall || a.offer != nil
				st.WrapUp = now.Before(a.wrapUntil)
				st.FreeSince = a.freeSince
			}
			return st
		}
		if queueID == "" {
			for ext := range m.agents {
				res[ext] = state(ext)
			}
			out = res
			return
		}
		q := m.queues[queueID]
		if q == nil {
			unknown = true
			return
		}
		for _, mb := range q.members {
			st := state(mb.ext)
			st.Talk, st.Answered = mb.talk, mb.answered
			res[mb.ext] = st
		}
		out = res
	})
	if err != nil {
		return nil, err
	}
	if unknown {
		return nil, ErrUnknownQueue
	}
	return out, nil
}

// ChatCandidate is an agent a chat of a queue may be offered to now.
type ChatCandidate struct {
	ExtensionID string
	// Pos is the agent's place in the queue's agent list, from 0.
	Pos   int
	Skill int
	ChatAgentState
}

// ChatOffersAll reports a strategy that offers a chat to every agent who
// may take it at once (ring all, also skills-based, whatever the level)
// instead of to one agent at a time.
func ChatOffersAll(s Strategy) bool { return s == RingAll || s == SkillsRingAll }

// ChatOrder answers the order in which a queue offers a chat to the
// candidates, one at a time, by the queue's strategy: the first is
// offered the chat first. cands are in list order; members is the length
// of the agent list. start places a random start (hunt with a random
// start, the random hunt by threes) and is the same for every offer of
// one chat; next is the place where round robin goes on. The
// skills-based strategies keep the best level among the candidates and
// order it by their strategy within the levels. A strategy that offers to
// everyone (ChatOffersAll) answers the candidates as they are.
func ChatOrder(s Strategy, cands []ChatCandidate, members, start, next int) []ChatCandidate {
	out := slices.Clone(cands)
	slices.SortStableFunc(out, func(a, b ChatCandidate) int { return a.Pos - b.Pos })
	if len(out) == 0 || ChatOffersAll(s) {
		return out
	}
	members = max(members, 1)
	if skills, inner := s.skills(); skills {
		best := MaxSkill + 1
		for _, c := range out {
			best = min(best, c.Skill)
		}
		out = slices.DeleteFunc(out, func(c ChatCandidate) bool { return c.Skill != best })
		s = inner
	}
	switch s {
	case HuntRandomStart:
		return rotate(out, start%members)
	case RoundRobin:
		return rotate(out, next%members)
	case LongestWaiting:
		slices.SortStableFunc(out, func(a, b ChatCandidate) int { return a.FreeSince.Compare(b.FreeSince) })
	case LeastTalkTime:
		slices.SortStableFunc(out, func(a, b ChatCandidate) int { return cmp.Compare(a.Talk, b.Talk) })
	case FewestAnswered:
		slices.SortStableFunc(out, func(a, b ChatCandidate) int { return a.Answered - b.Answered })
	case HuntByThreesRandom:
		r := rand.New(rand.NewPCG(uint64(max(start, 0)), 523))
		r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	}
	// Hunt and the prioritized hunt by threes go down the list.
	return out
}

// rotate answers the candidates from the first at or after place pos in
// the agent list, wrapping around.
func rotate(cands []ChatCandidate, pos int) []ChatCandidate {
	i := slices.IndexFunc(cands, func(c ChatCandidate) bool { return c.Pos >= pos })
	if i <= 0 {
		return cands
	}
	return append(slices.Clone(cands[i:]), cands[:i]...)
}
