package queues

import (
	"context"
	"sort"
	"time"
)

// Counters are a queue's live statistics since Since: the last reset or
// the server's start. Every count comes from the engine's own state.
type Counters struct {
	Since time.Time
	// Calls counts the callers who came to the queue.
	Calls int
	// Answered counts callers an agent answered; AnsweredInSLA those of
	// them who waited no longer than the SLA time.
	Answered      int
	AnsweredInSLA int
	// Abandoned counts callers who hung up while they waited.
	Abandoned int
	// TimedOut counts callers who reached the maximum wait.
	TimedOut int
	// Full counts callers turned away because the queue was full,
	// NoAgents those sent on because no agent was logged in.
	Full     int
	NoAgents int
	// Missed counts offers an agent did not answer.
	Missed int
	// SLABreached counts callers who waited longer than the SLA time.
	SLABreached int
	// The callbacks: booked by callers, placed and answered by the caller,
	// and failed (the agent took it but the caller did not answer).
	CallbacksBooked   int
	CallbacksAnswered int
	CallbacksFailed   int
	// WaitMS is the wait of the answered callers, TalkMS the talk time of
	// the queue's calls that ended, both summed; Talked counts those calls.
	WaitMS int64
	TalkMS int64
	Talked int
}

// AgentState is what an agent does in one queue.
type AgentState string

// The agent states.
const (
	AgentLoggedOut AgentState = "logged_out"
	AgentAvailable AgentState = "available"
	AgentRinging   AgentState = "ringing"
	AgentBusy      AgentState = "busy"
	AgentWrapUp    AgentState = "wrap_up"
	AgentOnBreak   AgentState = "on_break"
)

// AgentStates lists the states in the order the console counts them.
var AgentStates = []AgentState{AgentAvailable, AgentRinging, AgentBusy, AgentWrapUp, AgentOnBreak, AgentLoggedOut}

// LiveSummary is a queue's live numbers: what the queue list and the event
// bus show.
type LiveSummary struct {
	QueueID string
	Waiting int
	// LongestSince is when the caller who waits longest came; zero when
	// nobody waits.
	LongestSince time.Time
	// Agents counts the agents by state.
	Agents   map[AgentState]int
	Counters Counters
	// Members is the state of each agent of the queue by extension id, and
	// At the engine's time of the summary; the reports keep how long agents
	// spend in each state from them.
	Members map[string]AgentState
	At      time.Time
	// ChatsOnly says the summary went out only because the queue's chats
	// changed (ChatsChanged): its call numbers are those of the last one.
	// The pages read the chats anew; the queue.changed webhook skips it.
	ChatsOnly bool
}

// OnDuty counts the agents who are logged in and not on a break.
func (s LiveSummary) OnDuty() int {
	n := 0
	for state, count := range s.Agents {
		if state != AgentLoggedOut && state != AgentOnBreak {
			n += count
		}
	}
	return n
}

// LiveCaller is one caller waiting.
type LiveCaller struct {
	CallID      string
	Position    int
	Number      string
	Name        string
	Since       time.Time
	Priority    bool
	SLABreached bool
	Callback    bool
	// Ringing are the extensions that ring for the caller now.
	Ringing []string
}

// LiveAgent is one agent of a queue.
type LiveAgent struct {
	ExtensionID string
	Skill       int
	State       AgentState
	// WrapUpUntil is when the wrap-up ends; zero outside it.
	WrapUpUntil time.Time
	Answered    int
	TalkMS      int64
	MissedInRow int
}

// LiveQueue is a queue's whole live state.
type LiveQueue struct {
	LiveSummary
	Callers []LiveCaller
	Members []LiveAgent
}

// AgentQueue is one queue of an agent, for the agent's own page.
type AgentQueue struct {
	QueueID  string
	LoggedIn bool
	State    AgentState
	Waiting  int
}

func (m *Manager) agentState(q *queueState, mb *member, busy map[string]bool, now time.Time) AgentState {
	a := m.agents[mb.ext]
	switch {
	case !mb.loggedIn:
		return AgentLoggedOut
	case a.onBreak:
		return AgentOnBreak
	case a.offer != nil:
		return AgentRinging
	case busy[mb.ext]:
		return AgentBusy
	case now.Before(a.wrapUntil):
		return AgentWrapUp
	}
	return AgentAvailable
}

func (m *Manager) summary(q *queueState, busy map[string]bool, now time.Time) LiveSummary {
	s := LiveSummary{QueueID: q.cfg.ID, Agents: map[AgentState]int{}, Counters: q.stats, Members: map[string]AgentState{}, At: now}
	for _, st := range AgentStates {
		s.Agents[st] = 0
	}
	for _, cl := range m.waiting {
		if cl.q != q {
			continue
		}
		s.Waiting++
		if s.LongestSince.IsZero() || cl.arrived.Before(s.LongestSince) {
			s.LongestSince = cl.arrived
		}
	}
	for _, mb := range q.members {
		st := m.agentState(q, mb, busy, now)
		s.Agents[st]++
		s.Members[mb.ext] = st
	}
	return s
}

// publish sends a queue's live numbers.
func (m *Manager) publish(q *queueState) {
	if m.opts.Publish == nil || m.eng == nil {
		return
	}
	s := m.summary(q, m.eng.BusyExtensions(), m.eng.Now())
	q.published = s.Members
	m.opts.Publish(s)
}

// republish sends the numbers of each queue whose agents' states differ
// from its last summary: after a call ended, an agent who still had a leg
// on it when the queue last published is free now. It runs after every
// leg that comes or goes (#541), so it builds a summary only for a queue
// that changed.
func (m *Manager) republish() {
	if m.opts.Publish == nil || m.eng == nil {
		return
	}
	busy, now := m.eng.BusyExtensions(), m.eng.Now()
	for _, q := range m.queues {
		if !m.changed(q, busy, now) {
			continue
		}
		s := m.summary(q, busy, now)
		q.published = s.Members
		m.opts.Publish(s)
	}
}

// republishFor sends the numbers of the queues the extensions are agents of
// whose states changed with busy, the engine's busy set now: what the
// engine's OnBusyChange hands over after a leg came or went (#541).
func (m *Manager) republishFor(exts []string, busy map[string]bool) {
	if m.opts.Publish == nil || m.eng == nil {
		return
	}
	now := m.eng.Now()
	for _, q := range m.queues {
		hit := false
		for _, ext := range exts {
			if q.byExt[ext] != nil {
				hit = true
				break
			}
		}
		if !hit || !m.changed(q, busy, now) {
			continue
		}
		s := m.summary(q, busy, now)
		q.published = s.Members
		m.opts.Publish(s)
	}
}

// changed reports whether a queue's agents' states differ from its last
// summary, without building one.
func (m *Manager) changed(q *queueState, busy map[string]bool, now time.Time) bool {
	if len(q.published) != len(q.members) {
		return true
	}
	for _, mb := range q.members {
		if st, ok := q.published[mb.ext]; !ok || st != m.agentState(q, mb, busy, now) {
			return true
		}
	}
	return false
}

// publishAgent sends the live numbers of every queue an agent is in.
func (m *Manager) publishAgent(ext string) {
	for _, q := range m.queues {
		if q.byExt[ext] != nil {
			m.publish(q)
		}
	}
}

// estimatedWait is how long the caller at pos will wait: the queue's mean
// handling time (talk and wrap-up) times the callers ahead per agent,
// rounded up to ten seconds and at most 30 minutes. ok is false while the
// queue has no ended call to learn from.
func (m *Manager) estimatedWait(q *queueState, pos int) (time.Duration, bool) {
	if q.stats.Talked == 0 {
		return 0, false
	}
	handle := time.Duration(q.stats.TalkMS/int64(q.stats.Talked))*time.Millisecond + q.cfg.WrapUp
	agents := max(1, m.loggedIn(q))
	rounds := (pos + agents - 1) / agents
	ewt := time.Duration(rounds) * handle
	if r := ewt % (10 * time.Second); r != 0 {
		ewt += 10*time.Second - r
	}
	return min(ewt, 30*time.Minute), true
}

// Summaries returns the live numbers of every queue. Any goroutine.
func (m *Manager) Summaries(ctx context.Context) (map[string]LiveSummary, error) {
	out := map[string]LiveSummary{}
	err := m.exec(ctx, func() {
		busy, now := m.eng.BusyExtensions(), m.eng.Now()
		for id, q := range m.queues {
			out[id] = m.summary(q, busy, now)
		}
	})
	if err != nil {
		return nil, err // the loop may still fill out
	}
	return out, nil
}

// Live returns one queue's live state. Any goroutine.
func (m *Manager) Live(ctx context.Context, queueID string) (LiveQueue, error) {
	var out LiveQueue
	found := false
	err := m.exec(ctx, func() {
		q := m.queues[queueID]
		if q == nil {
			return
		}
		found = true
		busy, now := m.eng.BusyExtensions(), m.eng.Now()
		out.LiveSummary = m.summary(q, busy, now)
		pos := 0
		for _, cl := range m.waiting {
			if cl.q != q {
				continue
			}
			pos++
			callID := ""
			if cl.call != nil {
				callID = cl.call.ID
			}
			lc := LiveCaller{CallID: callID, Position: pos, Number: cl.number, Name: cl.name, Since: cl.arrived,
				Priority: cl.priority > 0, SLABreached: cl.slaBreached, Callback: cl.callback != nil, Ringing: []string{}}
			for ext := range cl.ringers {
				lc.Ringing = append(lc.Ringing, ext)
			}
			if cl.callback != nil && cl.callback.agent != "" {
				lc.Ringing = append(lc.Ringing, cl.callback.agent)
			}
			sort.Strings(lc.Ringing)
			out.Callers = append(out.Callers, lc)
		}
		for _, mb := range q.members {
			a := m.agents[mb.ext]
			la := LiveAgent{ExtensionID: mb.ext, Skill: mb.skill, State: m.agentState(q, mb, busy, now),
				Answered: mb.answered, TalkMS: mb.talk.Milliseconds(), MissedInRow: mb.missedRow}
			if now.Before(a.wrapUntil) {
				la.WrapUpUntil = a.wrapUntil
			}
			out.Members = append(out.Members, la)
		}
	})
	if err != nil {
		return LiveQueue{}, err // the loop may still fill out
	}
	if !found {
		return out, ErrUnknownQueue
	}
	return out, nil
}

// AgentQueues returns the queues an extension is an agent of, with its
// state in each. Any goroutine.
func (m *Manager) AgentQueues(ctx context.Context, ext string) (map[string]AgentQueue, error) {
	out := map[string]AgentQueue{}
	err := m.exec(ctx, func() {
		busy, now := m.eng.BusyExtensions(), m.eng.Now()
		for id, q := range m.queues {
			mb := q.byExt[ext]
			if mb == nil {
				continue
			}
			out[id] = AgentQueue{QueueID: id, LoggedIn: mb.loggedIn, State: m.agentState(q, mb, busy, now), Waiting: m.waitingIn(q)}
		}
	})
	if err != nil {
		return nil, err // the loop may still fill out
	}
	return out, nil
}

// ResetCounters starts a queue's counters again. Any goroutine.
func (m *Manager) ResetCounters(ctx context.Context, queueID string) error {
	found := false
	err := m.exec(ctx, func() {
		if q := m.queues[queueID]; q != nil {
			found = true
			m.resetCounters(q)
		}
	})
	if err == nil && !found {
		return ErrUnknownQueue
	}
	return err
}

// nextReset returns the next midnight a schedule resets at, in loc.
func nextReset(r Reset, now time.Time, loc *time.Location) (time.Time, bool) {
	t := now.In(loc)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	switch r {
	case ResetDaily:
		return day.AddDate(0, 0, 1), true
	case ResetWeekly:
		days := (8 - int(day.Weekday())) % 7
		if days == 0 {
			days = 7
		}
		return day.AddDate(0, 0, days), true
	case ResetMonthly:
		return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc), true
	}
	return time.Time{}, false
}
