// Package queues is NeoPBX's call queues: callers wait with music in a
// holding bridge while the engine offers them to agents by a strategy,
// with wrap-up times, skills, priorities, announcements, callbacks, SLA
// flags and live counters. docs/queues.md describes it.
//
// The engine side is the Manager: a state machine that runs inside the
// call engine's loop (engine.Engine.Exec, AfterFunc), so it shares no
// locks with the calls it works on. The store side (Store) keeps the
// queues, their agents and who is logged in; the server loads it into the
// Manager after every change.
package queues

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Kind is the destination kind of a queue, and the kind of its row in the
// number space.
const Kind = "queue"

// KindAgentCode is the destination kind the agents' feature codes lead to.
const KindAgentCode engine.DestinationKind = "queue_agent_code"

// Strategy says which agents a waiting caller is offered to.
type Strategy string

// The polling strategies. Every strategy offers a caller only to agents who
// are logged in, not on a break, out of wrap-up and on no other call, and
// never offers one agent two calls at once.
const (
	// RingAll rings every free agent at once.
	RingAll Strategy = "ring_all"
	// Hunt rings one agent at a time in the order of the agent list.
	Hunt Strategy = "hunt"
	// HuntRandomStart rings one agent at a time in the list's order, from
	// a random place for each caller.
	HuntRandomStart Strategy = "hunt_random_start"
	// RoundRobin rings one agent at a time, starting after the agent the
	// queue offered a call to last.
	RoundRobin Strategy = "round_robin"
	// LongestWaiting rings the agent who has been free the longest.
	LongestWaiting Strategy = "longest_waiting"
	// LeastTalkTime rings the agent with the least talk time in this
	// queue since the counters were reset.
	LeastTalkTime Strategy = "least_talk_time"
	// FewestAnswered rings the agent who answered the fewest calls of
	// this queue since the counters were reset.
	FewestAnswered Strategy = "fewest_answered"
	// HuntByThreesRandom rings three agents at a time, picked at random.
	HuntByThreesRandom Strategy = "hunt_by_threes_random"
	// HuntByThreesPrioritized rings three agents at a time in the order of
	// the agent list.
	HuntByThreesPrioritized Strategy = "hunt_by_threes_prioritized"
	// The skills-based strategies offer a caller to the agents of one
	// skill level (1 is the best) and move to the next level by the
	// queue's escalation; within the levels they work like ring all, hunt
	// with a random start, round robin and fewest answered.
	SkillsRingAll         Strategy = "skills_ring_all"
	SkillsHuntRandomStart Strategy = "skills_hunt_random_start"
	SkillsRoundRobin      Strategy = "skills_round_robin"
	SkillsFewestAnswered  Strategy = "skills_fewest_answered"
)

// Strategies lists every strategy in the order the console shows them.
var Strategies = []Strategy{
	RingAll, Hunt, HuntRandomStart, RoundRobin, LongestWaiting, LeastTalkTime, FewestAnswered,
	HuntByThreesRandom, HuntByThreesPrioritized,
	SkillsRingAll, SkillsHuntRandomStart, SkillsRoundRobin, SkillsFewestAnswered,
}

// skills reports whether the strategy routes by skill level, and the
// strategy it uses within the levels.
func (s Strategy) skills() (bool, Strategy) {
	switch s {
	case SkillsRingAll:
		return true, RingAll
	case SkillsHuntRandomStart:
		return true, HuntRandomStart
	case SkillsRoundRobin:
		return true, RoundRobin
	case SkillsFewestAnswered:
		return true, FewestAnswered
	}
	return false, s
}

// Escalation says how a skills-based queue moves from one skill level to
// the next.
type Escalation string

// The escalation modes.
const (
	// EscalateAvailability offers a caller to the best level that has a
	// free agent.
	EscalateAvailability Escalation = "availability"
	// EscalateTime offers a caller to level 1 first and moves to the next
	// level every EscalationAfter of waiting.
	EscalateTime Escalation = "time"
	// EscalateCumulative starts with level 1 and adds the next level every
	// EscalationAfter, until every level rings.
	EscalateCumulative Escalation = "cumulative"
)

// Escalations lists the escalation modes.
var Escalations = []Escalation{EscalateAvailability, EscalateTime, EscalateCumulative}

// CallbackMode says whether callers may ask to be called back.
type CallbackMode string

// The callback modes.
const (
	CallbackOff CallbackMode = "off"
	// CallbackOffer offers a callback after CallbackAfter of waiting:
	// "press 2 and we call you back". The caller keeps their place.
	CallbackOffer CallbackMode = "offer"
)

// Reset says when the live counters start again.
type Reset string

// The reset schedules. Resets happen at midnight in the server's time
// zone; weekly on Monday, monthly on the first.
const (
	ResetNever   Reset = "never"
	ResetDaily   Reset = "daily"
	ResetWeekly  Reset = "weekly"
	ResetMonthly Reset = "monthly"
)

// Resets lists the reset schedules.
var Resets = []Reset{ResetNever, ResetDaily, ResetWeekly, ResetMonthly}

// MaxSkill is the worst skill level; 1 is the best.
const MaxSkill = 5

// Queue is one queue as the engine runs it.
type Queue struct {
	ID           string
	Number       string
	Name         string
	DepartmentID string

	Strategy        Strategy
	Escalation      Escalation
	EscalationAfter time.Duration
	// Ring is how long one offer rings an agent.
	Ring time.Duration
	// MaxWait is how long a caller waits before the queue sends them to
	// Timeout; zero waits without limit.
	MaxWait time.Duration
	// MaxCallers is how many callers may wait; zero is no limit. A caller
	// beyond it goes to Full.
	MaxCallers int
	// WrapUp is the pause after a queue call before the agent gets the
	// next one.
	WrapUp time.Duration
	// Priority orders queues for agents in several of them: an agent gets
	// the callers of the queue with the higher priority first.
	Priority int
	// SLA is the wait the queue aims to answer within; zero sets none.
	SLA time.Duration
	// MissedLogout logs an agent out after that many offers in a row they
	// did not answer; zero never does.
	MissedLogout int

	// Music is the music on hold class; "" is the default class.
	Music string
	// Language is the language of the prompts; "" is the server's.
	Language string
	// PromptSet is the prompt set the queue speaks with, 0 for its
	// department's.
	PromptSet int64
	// Intro is a prompt played when the caller enters; IntroFull holds
	// back every offer until it has played.
	Intro     string
	IntroFull bool
	// PositionEvery announces the caller's place in the queue at that
	// interval; AnnounceWait adds the expected wait.
	PositionEvery time.Duration
	AnnounceWait  bool
	// Comfort prompts play one at a time every ComfortEvery, in order or
	// at random.
	Comfort       []string
	ComfortEvery  time.Duration
	ComfortRandom bool

	Callback      CallbackMode
	CallbackAfter time.Duration
	// CallbackKey is the key that asks for the callback.
	CallbackKey string
	// CallbackOnTimeout books a callback instead of sending the caller to
	// Timeout when the maximum wait is reached.
	CallbackOnTimeout bool
	// CallbackPrefix is dialled before the caller's number, as an outside
	// line prefix.
	CallbackPrefix string
	// ShowName is where the queue's name goes on the agents' ringing
	// devices (engine.LineName).
	ShowName engine.ShowName
	// RingMobiles rings an agent's mobile number together with their
	// devices, while the agent's status rings the mobile (#313). The agent
	// takes the call there with 1 after an announcement.
	RingMobiles bool
	// Closed is set while the queue's office hours are closed (#308): no
	// agent logs in to it until they open.
	Closed bool
	// LeavePrompts tells a caller why the queue sends them on: queue.full
	// when it is full, queue.no_agents when no agent is logged in or the
	// longest wait has passed. The queue answers the call for it.
	LeavePrompts bool

	// PriorityCallers are caller number patterns ("+4930*", "*1234", a
	// whole number) whose callers wait ahead of everyone else.
	PriorityCallers []string

	// Where callers go when the queue does not take or keep them. A zero
	// Ref ends the call with no answer.
	Timeout  engine.Ref
	Full     engine.Ref
	NoAgents engine.Ref

	StatsReset Reset

	// Agents in the queue's order, which hunting follows.
	Agents []Agent
}

// Agent is an extension in a queue.
type Agent struct {
	ExtensionID string
	// Skill is the skill level, 1 (best) to MaxSkill, for the skills-based
	// strategies.
	Skill    int
	LoggedIn bool
	// ChangedAt is when the store last changed the login; zero for never.
	ChangedAt time.Time
}

// Validate checks a queue's settings.
func (q Queue) Validate() error {
	if !slices.Contains(Strategies, q.Strategy) {
		return fmt.Errorf("queues: unknown strategy %q", q.Strategy)
	}
	if q.Escalation != "" && !slices.Contains(Escalations, q.Escalation) {
		return fmt.Errorf("queues: unknown escalation %q", q.Escalation)
	}
	if q.Ring <= 0 {
		return fmt.Errorf("queues: the ring time must be positive")
	}
	for _, a := range q.Agents {
		if a.Skill < 1 || a.Skill > MaxSkill {
			return fmt.Errorf("queues: skill level %d of agent %s is not 1 to %d", a.Skill, a.ExtensionID, MaxSkill)
		}
	}
	return nil
}

// MatchCaller reports whether a caller number matches one of the patterns:
// "*" matches any number, a "*" at the start or the end any digits there,
// anything else the whole number.
func MatchCaller(patterns []string, number string) bool {
	if number == "" {
		return false
	}
	for _, p := range patterns {
		switch {
		case p == "*":
			return true
		case strings.HasPrefix(p, "*"):
			if strings.HasSuffix(number, p[1:]) {
				return true
			}
		case strings.HasSuffix(p, "*"):
			if strings.HasPrefix(number, p[:len(p)-1]) {
				return true
			}
		case p == number:
			return true
		}
	}
	return false
}

// says is a prompt as the queue says it: with its department and its set.
func (q Queue) says(p Prompt) Prompt {
	p.Department, p.Set = q.DepartmentID, q.PromptSet
	return p
}

// SendsOn reports whether the queue sends a new caller on to NoAgents at once:
// it has that destination and none of its agents is on duty (logged in and not
// on a break). The queue asks it for every caller, and the console's path of a
// number shows what it answers (package incoming).
func (q Queue) SendsOn(onDuty int) bool { return !q.NoAgents.IsZero() && onDuty == 0 }
