package queues

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Options are what a Manager is made of. Every field is optional.
type Options struct {
	// Announcer plays the prompts; nil plays DefaultTones.
	Announcer Announcer
	// Location answers the time zone the counters reset in; nil is UTC. A
	// Load after it changed sets the next reset again.
	Location func() *time.Location
	// Publish gets the live state of a queue after each change. It is
	// called from the engine's loop and must not block.
	Publish func(LiveSummary)
	// Persist gets the changes the engine makes to agents (a feature code,
	// an automatic logout) for the store. It is called from the engine's
	// loop and must not block.
	Persist func(AgentChange)
	// Mobile answers whether an offer to the agent rings their mobile too
	// and how to dial it, for a queue that rings mobiles (#313); nil rings
	// none. It is called from the engine's loop and must answer quickly.
	Mobile func(c *engine.Call, extensionID string) (engine.Decision, bool)
	// Notify gets the notices a queue's supervisors may be mailed about
	// (#307). It is called from the engine's loop and must not block; nil
	// drops them.
	Notify func(Notice)
	// Rand picks agents for the random strategies; nil seeds one.
	Rand *rand.Rand
	// Logger gets warnings; nil is slog.Default.
	Logger *slog.Logger
	// RetryPause is how long a caller who was offered to every free agent
	// waits before the next round of offers. The default is two seconds.
	RetryPause time.Duration
}

// Snapshot is the queues' configuration from the store: the queues with
// their agents, and the extensions on a break.
type Snapshot struct {
	Queues []Queue
	Breaks map[string]bool
	// Lamps are the queue login keys' lamps the phones show (#308).
	Lamps []Lamp
}

// AgentChange is a change of an agent the engine made: LoggedIn is set for
// a login or logout (in QueueID, or in all the agent's queues when
// QueueID is ""), OnBreak for a break.
type AgentChange struct {
	QueueID     string
	ExtensionID string
	LoggedIn    *bool
	OnBreak     *bool
	// Reason is "feature_code", "call_flow" or "missed_calls".
	Reason string
	// CallID is the call that made the change, FlowID the call flow whose
	// step did, "" for none.
	CallID string
	FlowID string
	// At is when the engine made the change: the store keeps a person's
	// own change made after it (#362).
	At time.Time
}

// ErrNotRunning is returned while the Manager has no engine.
var ErrNotRunning = errors.New("queues: the call engine does not run")

// ErrUnknownQueue is returned for a queue the Manager does not know.
var ErrUnknownQueue = errors.New("queues: unknown queue")

// Manager runs the queues inside the call engine. Make one with New,
// register its destinations (Register), wrap the engine's directory
// (Directory), then Attach the engine. Everything below runs in the
// engine's loop unless it says otherwise.
type Manager struct {
	opts Options
	log  *slog.Logger

	mu      sync.Mutex
	eng     *engine.Engine
	pending *Snapshot
	numbers map[string]string // queue number -> queue id, for the directory

	// Owned by the engine's loop.
	queues  map[string]*queueState
	agents  map[string]*agentState
	waiting []*caller
	seq     int
	overlay map[overlayKey]overlaid
	// lamps are the queue login keys' lamps to keep set, lampState what
	// each was set to last (#308).
	lamps       []Lamp
	lampState   map[Lamp]bool
	dispatching bool
	again       bool
	dests       *engine.Destinations
}

type overlayKey struct{ queue, ext string }

// overlaid is a login state the engine changed, and when.
type overlaid struct {
	in bool
	at time.Time
}

// queueState is one queue with its counters.
type queueState struct {
	cfg     Queue
	members []*member
	byExt   map[string]*member
	stats   Counters
	// rr is the place in the agent list where round robin goes on.
	rr          int
	resetCancel func()
	nextReset   time.Time
	resetZone   string
	// published holds the agents' states of the last summary sent.
	published map[string]AgentState
}

// member is an agent in one queue, with its counters in that queue.
type member struct {
	ext       string
	skill     int
	loggedIn  bool
	pos       int
	answered  int
	talk      time.Duration
	missedRow int
}

// agentState is one extension that is an agent somewhere.
type agentState struct {
	ext        string
	onBreak    bool
	wrapUntil  time.Time
	wrapCancel func()
	freeSince  time.Time
	// serves are the queue's calls the agent took that still go on, with
	// them or with whoever they handed the call to.
	serves []*service
	// unreachableUntil holds back an agent none of whose devices could
	// ring, for RetryPause, and one whose mobile rang alone and gave up,
	// until that offer's ring time is over (holdBack).
	unreachableUntil time.Time
	unreachCancel    func()
	// offer is the caller the agent rings for now, or whose callback it
	// places.
	offer *caller
}

// caller is one caller waiting, or a booked callback that keeps a place.
type caller struct {
	seq      int
	q        *queueState
	call     *engine.Call
	app      *waitApp
	arrived  time.Time
	priority int
	number   string
	// internal is set when number is an extension's number, which a
	// callback dials as it is.
	internal bool
	// noCallBack is set when calling number reaches nobody
	// (engine.LineParty.NoCallBack).
	noCallBack bool
	name       string
	ringers    map[string]*engine.Ringer
	// mobiles are the outside legs of offers to agents' mobiles (#313),
	// by extension; each lives only while its offer does.
	mobiles map[string]*mobileOffer
	tried   map[string]bool
	start   int
	// holdOffers is set while an intro that must be heard in full plays.
	holdOffers  bool
	retryCancel func()
	escalate    func()
	slaBreached bool
	callback    *callbackState
	gone        bool
}

type callbackState struct {
	number  string
	booked  time.Time
	placing *engine.Call
	agent   string
}

// New returns a Manager.
func New(opts Options) *Manager {
	if opts.Announcer == nil {
		opts.Announcer = DefaultTones
	}
	if opts.Location == nil {
		opts.Location = func() *time.Location { return time.UTC }
	}
	if opts.Rand == nil {
		opts.Rand = rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 7))
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.RetryPause <= 0 {
		opts.RetryPause = 2 * time.Second
	}
	return &Manager{
		opts: opts, log: opts.Logger,
		numbers: map[string]string{},
		queues:  map[string]*queueState{}, agents: map[string]*agentState{},
		overlay: map[overlayKey]overlaid{}, lampState: map[Lamp]bool{},
	}
}

// SetMobile sets Options.Mobile: how an offer rings the agent's mobile
// (#313). Call it before Attach.
func (m *Manager) SetMobile(fn func(c *engine.Call, extensionID string) (engine.Decision, bool)) {
	m.opts.Mobile = fn
}

// Attach starts the Manager on an engine: it loads the configuration
// given to Load so far. It may be called from any goroutine, before or
// after the engine's Run.
func (m *Manager) Attach(ctx context.Context, eng *engine.Engine) error {
	m.mu.Lock()
	m.eng = eng
	snap := m.pending
	m.pending = nil
	m.mu.Unlock()
	return eng.Exec(ctx, func() {
		eng.OnCallEnd(func(*engine.Call) {
			m.dispatch()
			m.republish()
		})
		// A call outside the queue makes its agents busy or free too: the
		// states and the agent state report see it at once (#541), and an
		// agent who is free again gets the next caller
		eng.OnBusyChange(m.busyChanged)
		eng.OnConnect(func() { m.syncLamps(true) })
		if snap != nil {
			m.apply(*snap)
		}
	})
}

func (m *Manager) engine() *engine.Engine {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.eng
}

// exec runs fn in the engine's loop.
func (m *Manager) exec(ctx context.Context, fn func()) error {
	eng := m.engine()
	if eng == nil {
		return ErrNotRunning
	}
	if err := eng.Exec(ctx, fn); err != nil {
		if errors.Is(err, engine.ErrStopped) {
			return ErrNotRunning
		}
		return err
	}
	return nil
}

// Load gives the Manager the configuration from the store. Before Attach
// it is kept for Attach. It may be called from any goroutine.
func (m *Manager) Load(ctx context.Context, snap Snapshot) error {
	nums := map[string]string{}
	for _, q := range snap.Queues {
		nums[q.Number] = q.ID
	}
	m.mu.Lock()
	m.numbers = nums
	eng := m.eng
	if eng == nil {
		m.pending = &snap
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()
	err := eng.Exec(ctx, func() { m.apply(snap) })
	if errors.Is(err, engine.ErrStopped) {
		return ErrNotRunning
	}
	return err
}

// apply takes a new configuration, keeping the counters, the agents'
// states and the waiting callers.
func (m *Manager) apply(snap Snapshot) {
	now := m.eng.Now()
	seen := map[string]bool{}
	for _, cfg := range snap.Queues {
		seen[cfg.ID] = true
		q := m.queues[cfg.ID]
		if q == nil {
			q = &queueState{stats: Counters{Since: now}}
			m.queues[cfg.ID] = q
		}
		resetChanged := q.cfg.StatsReset != cfg.StatsReset
		old := q.byExt
		q.cfg = cfg
		q.members = q.members[:0]
		q.byExt = map[string]*member{}
		for i, a := range cfg.Agents {
			mb := &member{ext: a.ExtensionID}
			if o, ok := old[a.ExtensionID]; ok {
				*mb = *o
			}
			mb.skill, mb.pos = a.Skill, i
			mb.loggedIn = m.overlaid(cfg.ID, a.ExtensionID, a.LoggedIn, a.ChangedAt)
			q.members = append(q.members, mb)
			q.byExt[a.ExtensionID] = mb
			if m.agents[a.ExtensionID] == nil {
				m.agents[a.ExtensionID] = &agentState{ext: a.ExtensionID, freeSince: now}
			}
		}
		if q.rr >= len(q.members) {
			q.rr = 0
		}
		if resetChanged || q.resetCancel == nil || q.resetZone != m.opts.Location().String() {
			m.scheduleReset(q)
		}
	}
	for id, q := range m.queues {
		if !seen[id] {
			m.dropQueue(q)
			delete(m.queues, id)
		}
	}
	// An engine change the store never took (the queue or the agent went
	// meanwhile) does not outlive the membership (#362)
	for k := range m.overlay {
		if q := m.queues[k.queue]; q == nil || q.byExt[k.ext] == nil {
			delete(m.overlay, k)
		}
	}
	for ext, a := range m.agents {
		a.onBreak = snap.Breaks[ext]
	}
	m.sortWaiting()
	for _, cl := range m.waiting {
		if cl.call != nil {
			cl.app.announceEvery(cl.call)
		}
	}
	for _, q := range m.queues {
		m.publish(q)
	}
	m.setLamps(snap.Lamps)
	m.dispatch()
	if m.dests != nil {
		// The callers a restart left waiting are taken over now
		m.dests.Ready(Kind)
	}
}

// overlaid answers a login state the engine changed and the store has not
// written yet, so a reload in between does not undo it. A stored change
// made after the engine's (a person logging in or out themselves) wins
// (#362).
func (m *Manager) overlaid(queue, ext string, stored bool, storedAt time.Time) bool {
	k := overlayKey{queue, ext}
	v, ok := m.overlay[k]
	if !ok {
		return stored
	}
	if v.in == stored || storedAt.After(v.at) {
		delete(m.overlay, k)
		return stored
	}
	return v.in
}

// dropQueue ends the waiting of the callers of a deleted queue.
func (m *Manager) dropQueue(q *queueState) {
	if q.resetCancel != nil {
		q.resetCancel()
		q.resetCancel = nil
	}
	for _, cl := range append([]*caller(nil), m.waiting...) {
		if cl.q != q {
			continue
		}
		if cl.call == nil {
			m.remove(cl, "deleted")
			continue
		}
		m.overflow(cl, engine.Ref{}, "deleted")
	}
}

// Register adds the destination kinds queue and the agents' feature codes
// to the registry.
func (m *Manager) Register(dests *engine.Destinations) {
	m.dests = dests
	// A restarted server reads the queues after its engine connected: the
	// callers who waited are taken over once they are here (Load)
	dests.Wait(Kind)
	dests.Register(Kind, engine.ResolverFunc(m.resolveQueue))
	dests.Register(KindAgentCode, engine.ResolverFunc(m.resolveCode))
}

// maxQueueHops is how many queues one call may pass through before the
// next one refuses it, so overflows cannot loop.
const maxQueueHops = 5

func (m *Manager) resolveQueue(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	if m.queues[ref.ID] == nil {
		return nil, engine.ErrUnknown
	}
	// A caller taken over after a restart stays in their queue: no new
	// entry
	if !c.TakingOver() && queueEntries(c.Record()) >= maxQueueHops {
		return nil, errors.New("queues: the call went through too many queues")
	}
	return &waitApp{m: m, queueID: ref.ID}, nil
}

// queueEntries counts the times a call entered a queue, however many
// offers it saw there: within one stay waiting and offers take turns, so
// a queue segment starts an entry when its queue differs from the last
// one's, or when it waits right after waiting (the call came back).
func queueEntries(rec engine.CallRecord) int {
	n, last, lastKind := 0, "", ""
	for _, s := range rec.Segments {
		if (s.Kind != SegmentWait && s.Kind != SegmentOffer) || s.Target.Kind != Kind {
			continue
		}
		if s.Target.ID != last || (s.Kind == SegmentWait && lastKind == SegmentWait) {
			n++
		}
		last, lastKind = s.Target.ID, s.Kind
	}
	return n
}

// The journal segments of a queue call.
const (
	// SegmentWait is a caller waiting while no agent rings for them.
	SegmentWait = "queue"
	// SegmentOffer is a caller waiting while agents ring for them; its
	// extension is set when one agent rings.
	SegmentOffer = "queue_offer"
	// SegmentCallback is a callback call the queue placed for a caller.
	SegmentCallback = "queue_callback"
)

func (q *queueState) ref() engine.Ref { return engine.Ref{Kind: Kind, ID: q.cfg.ID} }

// sortWaiting orders the waiting callers: queues with a higher priority
// first, then priority callers, then by arrival.
func (m *Manager) sortWaiting() {
	sort.SliceStable(m.waiting, func(i, j int) bool { return before(m.waiting[i], m.waiting[j]) })
}

func before(a, b *caller) bool {
	if a.q.cfg.Priority != b.q.cfg.Priority {
		return a.q.cfg.Priority > b.q.cfg.Priority
	}
	if a.priority != b.priority {
		return a.priority > b.priority
	}
	if !a.arrived.Equal(b.arrived) {
		return a.arrived.Before(b.arrived)
	}
	return a.seq < b.seq
}

func (m *Manager) insert(cl *caller) {
	i := sort.Search(len(m.waiting), func(i int) bool { return before(cl, m.waiting[i]) })
	m.waiting = append(m.waiting, nil)
	copy(m.waiting[i+1:], m.waiting[i:])
	m.waiting[i] = cl
}

// remove takes a caller out of the queue and stops what was set for them.
func (m *Manager) remove(cl *caller, why string) {
	if cl.gone {
		return
	}
	cl.gone = true
	for i, w := range m.waiting {
		if w == cl {
			m.waiting = append(m.waiting[:i:i], m.waiting[i+1:]...)
			break
		}
	}
	if cl.retryCancel != nil {
		cl.retryCancel()
		cl.retryCancel = nil
	}
	if cl.escalate != nil {
		cl.escalate()
		cl.escalate = nil
	}
	for ext := range cl.ringers {
		if a := m.agents[ext]; a != nil && a.offer == cl {
			a.offer = nil
		}
	}
	if cl.callback != nil && cl.callback.agent != "" {
		if a := m.agents[cl.callback.agent]; a != nil && a.offer == cl {
			a.offer = nil
		}
	}
	m.log.Debug("caller left the queue", "queue", cl.q.cfg.ID, "why", why)
	m.publish(cl.q)
}

// position is the caller's place in their queue, from 1.
func (m *Manager) position(cl *caller) int {
	n := 0
	for _, w := range m.waiting {
		if w.q == cl.q {
			n++
			if w == cl {
				return n
			}
		}
	}
	return n
}

// waitingIn counts the callers of a queue, booked callbacks included.
func (m *Manager) waitingIn(q *queueState) int {
	n := 0
	for _, w := range m.waiting {
		if w.q == q {
			n++
		}
	}
	return n
}

// loggedIn counts the agents of a queue who are logged in and not on a
// break.
func (m *Manager) loggedIn(q *queueState) int {
	n := 0
	for _, mb := range q.members {
		if mb.loggedIn && !m.agents[mb.ext].onBreak {
			n++
		}
	}
	return n
}

// free reports whether an agent of a queue can be offered a call now.
func (m *Manager) free(mb *member, busy map[string]bool, now time.Time) bool {
	a := m.agents[mb.ext]
	return mb.loggedIn && !a.onBreak && a.offer == nil && !busy[mb.ext] && !now.Before(a.wrapUntil) && !now.Before(a.unreachableUntil)
}

// unreachable holds an agent back whose devices could not ring, and looks
// again after RetryPause.
func (m *Manager) unreachable(ext string) { m.holdBack(ext, m.eng.Now().Add(m.opts.RetryPause)) }

// holdBack offers an agent no call before until; a hold that is on stays.
func (m *Manager) holdBack(ext string, until time.Time) {
	a := m.agents[ext]
	if a == nil || a.unreachCancel != nil || !until.After(m.eng.Now()) {
		return
	}
	a.unreachableUntil = until
	a.unreachCancel = m.eng.AfterFunc(until.Sub(m.eng.Now()), func() {
		a.unreachCancel = nil
		a.unreachableUntil = time.Time{}
		m.dispatch()
	})
}

// dispatch offers waiting callers to free agents. It is called after
// every change that can free an agent or bring a caller.
func (m *Manager) dispatch() {
	if m.eng == nil {
		return
	}
	if m.dispatching {
		m.again = true
		return
	}
	m.dispatching = true
	defer func() { m.dispatching = false }()
	for i := 0; i < 100; i++ {
		m.again = false
		m.dispatchOnce()
		if !m.again {
			return
		}
	}
}

func (m *Manager) dispatchOnce() {
	if len(m.waiting) == 0 {
		return
	}
	busy := m.eng.BusyExtensions()
	now := m.eng.Now()
	for _, cl := range append([]*caller(nil), m.waiting...) {
		if cl.gone || cl.holdOffers {
			continue
		}
		if cl.callback != nil && cl.callback.placing != nil {
			continue
		}
		q := cl.q
		var open, cands, tried []*member
		for _, mb := range q.members {
			if m.free(mb, busy, now) {
				open = append(open, mb)
			}
		}
		if q.timedLevels() {
			// Only the levels on offer now count: an agent of another one
			// is no reason to wait with the next round
			open = m.levels(cl, open, now)
		}
		for _, mb := range open {
			if cl.tried[mb.ext] {
				tried = append(tried, mb)
				continue
			}
			cands = append(cands, mb)
		}
		if len(cands) == 0 {
			if len(cl.ringers) == 0 && len(tried) > 0 && cl.retryCancel == nil {
				m.scheduleRetry(cl)
			}
			continue
		}
		for len(cands) > 0 {
			picks := m.pick(cl, cands, now)
			if len(picks) == 0 {
				break
			}
			placed := false
			for _, mb := range picks {
				ok := false
				if cl.callback != nil {
					ok = m.placeCallback(cl, mb)
				} else {
					ok = m.offer(cl, mb)
				}
				if ok {
					busy[mb.ext] = true
					placed = true
					if cl.callback != nil {
						break
					}
				} else {
					// None of the agent's devices could ring.
					delete(cl.tried, mb.ext)
					m.unreachable(mb.ext)
				}
			}
			if placed || len(picks) == len(cands) {
				break
			}
			cands = slices.DeleteFunc(cands, func(mb *member) bool { return slices.Contains(picks, mb) })
		}
	}
}

// scheduleRetry starts the next round of offers for a caller who was
// offered to every free agent.
func (m *Manager) scheduleRetry(cl *caller) {
	cl.retryCancel = m.eng.AfterFunc(m.opts.RetryPause, func() {
		cl.retryCancel = nil
		if cl.gone {
			return
		}
		clear(cl.tried)
		m.dispatch()
	})
}

// pick chooses the agents a caller is offered to now, from the free
// agents nobody offered them to in this round (cands, in list order).
func (m *Manager) pick(cl *caller, cands []*member, now time.Time) []*member {
	q := cl.q
	skills, inner := q.cfg.Strategy.skills()
	if skills {
		cands = m.levels(cl, cands, now)
		if len(cands) == 0 {
			return nil
		}
	}
	if cl.callback != nil && inner == RingAll {
		inner = Hunt
	}
	if inner != RingAll && len(cl.ringers) > 0 {
		// One offer at a time; the next when this one ends.
		return nil
	}
	switch inner {
	case RingAll:
		return cands
	case Hunt:
		return cands[:1]
	case HuntRandomStart:
		return []*member{cyclic(cands, cl.start%max(1, len(q.members)))}
	case RoundRobin:
		mb := cyclic(cands, q.rr)
		q.rr = (mb.pos + 1) % max(1, len(q.members))
		return []*member{mb}
	case LongestWaiting:
		best := cands[0]
		for _, mb := range cands[1:] {
			if m.agents[mb.ext].freeSince.Before(m.agents[best.ext].freeSince) {
				best = mb
			}
		}
		return []*member{best}
	case LeastTalkTime:
		best := cands[0]
		for _, mb := range cands[1:] {
			if mb.talk < best.talk {
				best = mb
			}
		}
		return []*member{best}
	case FewestAnswered:
		best := cands[0]
		for _, mb := range cands[1:] {
			if mb.answered < best.answered {
				best = mb
			}
		}
		return []*member{best}
	case HuntByThreesPrioritized:
		return cands[:min(3, len(cands))]
	case HuntByThreesRandom:
		out := append([]*member(nil), cands...)
		m.opts.Rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
		out = out[:min(3, len(out))]
		sort.Slice(out, func(i, j int) bool { return out[i].pos < out[j].pos })
		return out
	}
	return cands[:1]
}

// cyclic returns the first candidate at or after place pos in the agent
// list, wrapping around.
func cyclic(cands []*member, pos int) *member {
	for _, mb := range cands {
		if mb.pos >= pos {
			return mb
		}
	}
	return cands[0]
}

// timedLevels reports whether the time a caller waited decides which skill
// levels they reach.
func (q *queueState) timedLevels() bool {
	skills, _ := q.cfg.Strategy.skills()
	return skills && (q.cfg.Escalation == EscalateTime || q.cfg.Escalation == EscalateCumulative)
}

// levels keeps the candidates of the skill levels the caller may reach
// now, by the queue's escalation.
func (m *Manager) levels(cl *caller, cands []*member, now time.Time) []*member {
	q := cl.q
	var have []int
	seen := map[int]bool{}
	for _, mb := range q.members {
		if mb.loggedIn && !seen[mb.skill] {
			seen[mb.skill] = true
			have = append(have, mb.skill)
		}
	}
	sort.Ints(have)
	if len(have) == 0 {
		return nil
	}
	allowed := map[int]bool{}
	switch q.cfg.Escalation {
	case EscalateTime, EscalateCumulative:
		step := 1
		if q.cfg.EscalationAfter > 0 {
			step += int(now.Sub(cl.arrived) / q.cfg.EscalationAfter)
		}
		step = min(step, len(have))
		if q.cfg.Escalation == EscalateTime {
			allowed[have[step-1]] = true
		} else {
			for _, l := range have[:step] {
				allowed[l] = true
			}
		}
	default:
		best := MaxSkill + 1
		for _, mb := range cands {
			best = min(best, mb.skill)
		}
		allowed[best] = true
	}
	var out []*member
	for _, mb := range cands {
		if allowed[mb.skill] {
			out = append(out, mb)
		}
	}
	return out
}

// offer rings an agent for a caller. It reports whether the agent rings.
func (m *Manager) offer(cl *caller, mb *member) bool {
	c := cl.call
	cl.tried[mb.ext] = true
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	u, err := c.Directory().Extension(ctx, mb.ext)
	cancel()
	if err != nil {
		m.log.Warn("queue agent is no extension", "queue", cl.q.cfg.ID, "extension", mb.ext, "err", err)
		return false
	}
	if !c.MayReach(engine.Ref{Kind: engine.DestinationExtension, ID: mb.ext}) {
		// An agent that moved to another company takes no calls of this
		// one (multi-company mode).
		return false
	}
	r := c.RingDevices(u, cl.q.cfg.Ring)
	// An agent whose only device is a phone app their status keeps asleep
	// still has their mobile
	alone := r == nil && c.KeptAsleep(mb.ext)
	if r == nil && !alone {
		return false
	}
	if !m.ringMobile(cl, mb.ext, alone) && alone {
		return false
	}
	if alone {
		r = &engine.Ringer{Extension: u}
	}
	cl.ringers[mb.ext] = r
	m.agents[mb.ext].offer = cl
	c.AfterDials(offerTimer+mb.ext, cl.q.cfg.Ring)
	cl.app.segment(c)
	// Whom it rings for now: the push to a browser without an open tab
	// follows it (#2677)
	c.PublishChanged()
	m.publish(cl.q)
	return true
}

const offerTimer = "offer:"

// overflow sends a caller on to a destination and out of the queue; a
// zero Ref gives up with no answer.
func (m *Manager) overflow(cl *caller, ref engine.Ref, why string) {
	c := cl.call
	cl.app.why = why
	m.remove(cl, why)
	if c == nil || c.Ended() {
		return
	}
	c.CloseSegment(why)
	c.ReleaseHold()
	if ref.IsZero() || m.dests == nil {
		c.GiveUp(engine.OutcomeNoAnswer, causeNoAnswer)
		return
	}
	if !c.MayReachFrom(cl.q.cfg.DepartmentID, ref) {
		m.log.Warn("queue destination lies in another company", "queue", cl.q.cfg.ID, "kind", ref.Kind, "id", ref.ID)
		c.GiveUp(engine.OutcomeNoAnswer, causeNoAnswer)
		return
	}
	app, err := m.dests.Application(c, ref)
	if err != nil || app == nil {
		m.log.Warn("queue destination does not resolve", "queue", cl.q.cfg.ID, "kind", ref.Kind, "id", ref.ID, "err", err)
		c.GiveUp(engine.OutcomeNoAnswer, causeNoAnswer)
		return
	}
	c.Trace(engine.TraceDestination, ref, "")
	c.Enter(app)
}

// answered connects a caller with the agent whose leg answered.
func (m *Manager) answered(cl *caller, ext string, leg *engine.Leg) {
	q := cl.q
	now := m.eng.Now()
	wait := now.Sub(cl.arrived)
	q.stats.Answered++
	q.stats.WaitMS += wait.Milliseconds()
	if q.cfg.SLA > 0 && !cl.slaBreached {
		q.stats.AnsweredInSLA++
	}
	if mb := q.byExt[ext]; mb != nil {
		mb.answered++
		mb.missedRow = 0
	}
	c := cl.call
	cl.app.winner = leg
	cl.app.why = "answered"
	m.remove(cl, "answered")
	m.serve(&service{queueID: q.cfg.ID, ext: ext, call: c})
	c.Connect(leg)
}

// talkEnded counts an agent's talk time and starts the wrap-up. again is
// set for a call that counted already and came back to the agent.
func (m *Manager) talkEnded(queueID, ext string, talk time.Duration, again bool) {
	q := m.queues[queueID]
	a := m.agents[ext]
	if q == nil {
		m.dispatch()
		return
	}
	if talk > 0 { // 0 for a callback the caller did not answer
		q.stats.TalkMS += talk.Milliseconds()
		if !again {
			q.stats.Talked++
		}
	}
	if a == nil {
		m.dispatch()
		return
	}
	if mb := q.byExt[ext]; mb != nil {
		mb.talk += talk
	}
	now := m.eng.Now()
	a.freeSince = now
	if q.cfg.WrapUp > 0 {
		if a.wrapCancel != nil {
			a.wrapCancel()
		}
		a.wrapUntil = now.Add(q.cfg.WrapUp)
		a.freeSince = a.wrapUntil
		a.wrapCancel = m.eng.AfterFunc(q.cfg.WrapUp, func() {
			a.wrapCancel = nil
			a.wrapUntil = time.Time{}
			m.publishAgent(ext)
			m.dispatch()
		})
	}
	m.publishAgent(ext)
	m.dispatch()
}

// offerEnded handles an offer that ended without an answer.
func (m *Manager) offerEnded(cl *caller, ext string, result engine.LegResult) {
	delete(cl.ringers, ext)
	m.dropMobile(cl.call, cl, ext, engine.LegCancelled)
	cl.call.Cancel(offerTimer + ext)
	if a := m.agents[ext]; a != nil && a.offer == cl {
		a.offer = nil
	}
	if result == engine.LegNoAnswer || result == engine.LegRejected {
		m.missed(cl.q, ext)
	}
	cl.app.segmentEnded(cl.call, string(result))
	m.publish(cl.q)
	m.dispatch()
}

// missed counts an offer the agent did not take and logs the agent out
// after the queue's limit.
func (m *Manager) missed(q *queueState, ext string) {
	mb := q.byExt[ext]
	if mb == nil {
		return
	}
	mb.missedRow++
	q.stats.Missed++
	if q.cfg.MissedLogout > 0 && mb.missedRow >= q.cfg.MissedLogout && mb.loggedIn {
		mb.missedRow = 0
		m.setLogin(q, mb, false, AgentChange{Reason: "missed_calls"})
		m.notice(Notice{Kind: NoticeAgentLoggedOut, QueueID: q.cfg.ID, ExtensionID: ext, At: m.eng.Now()})
	}
}

// setLogin logs an agent in or out of one queue on the engine's account
// and tells the store.
func (m *Manager) setLogin(q *queueState, mb *member, in bool, by AgentChange) {
	if mb.loggedIn == in {
		return
	}
	mb.loggedIn = in
	if in {
		mb.missedRow = 0
		if a := m.agents[mb.ext]; a != nil {
			a.freeSince = m.eng.Now()
		}
	}
	now := m.eng.Now()
	m.overlay[overlayKey{q.cfg.ID, mb.ext}] = overlaid{in: in, at: now}
	by.At = now
	if m.opts.Persist != nil {
		v := in
		by.QueueID, by.ExtensionID, by.LoggedIn = q.cfg.ID, mb.ext, &v
		m.opts.Persist(by)
	}
	m.publish(q)
	m.syncLamps(false)
}

// loginAll logs an extension in or out of every queue it is an agent of,
// or of one queue by its number. It reports whether it is an agent there,
// and closed when it asked to log in and every such queue is closed by its
// office hours (#308).
func (m *Manager) loginAll(ext, number string, in bool, callID string) (found, closed bool) {
	return m.loginWhere(ext, func(q *queueState) bool { return number == "" || q.cfg.Number == number }, in,
		AgentChange{Reason: "feature_code", CallID: callID})
}

// AgentLogin logs an extension in or out of one queue by its id, or of
// every queue it is an agent of (queueID ""), for the agent login step of
// flow flowID on call callID (#544). It runs in the engine's loop and
// reports whether the extension is an agent there.
func (m *Manager) AgentLogin(ext, queueID string, in bool, flowID, callID string) bool {
	found, _ := m.loginWhere(ext, func(q *queueState) bool { return queueID == "" || q.cfg.ID == queueID }, in,
		AgentChange{Reason: "call_flow", CallID: callID, FlowID: flowID})
	return found
}

// loginWhere logs the extension in or out of the matching queues it is an
// agent of. A queue closed by its office hours takes no login (#308);
// closed reports that every matching queue was.
func (m *Manager) loginWhere(ext string, match func(*queueState) bool, in bool, by AgentChange) (found, closed bool) {
	open := false
	for _, q := range m.queues {
		if !match(q) {
			continue
		}
		mb := q.byExt[ext]
		if mb == nil {
			continue
		}
		found = true
		if in && q.cfg.Closed {
			continue
		}
		open = true
		m.setLogin(q, mb, in, by)
	}
	m.dispatch()
	return found, found && in && !open
}

// scheduleReset sets the timer of the next counter reset.
func (m *Manager) scheduleReset(q *queueState) {
	if q.resetCancel != nil {
		q.resetCancel()
		q.resetCancel = nil
	}
	now := m.eng.Now()
	zone := m.opts.Location()
	next, ok := nextReset(q.cfg.StatsReset, now, zone)
	q.nextReset, q.resetZone = next, zone.String()
	if !ok {
		return
	}
	q.resetCancel = m.eng.AfterFuncAt(next, func() {
		q.resetCancel = nil
		m.resetCounters(q)
		m.scheduleReset(q)
	})
}

// resetCounters starts the counters of a queue again.
func (m *Manager) resetCounters(q *queueState) {
	q.stats = Counters{Since: m.eng.Now()}
	for _, mb := range q.members {
		mb.answered, mb.talk = 0, 0
	}
	m.publish(q)
}

// Stop ends the Manager's timers. Calls go on; it is for tests and the
// server's stop. Loop only through StopTimers.
func (m *Manager) stopTimers() {
	for _, q := range m.queues {
		if q.resetCancel != nil {
			q.resetCancel()
			q.resetCancel = nil
		}
	}
	for _, a := range m.agents {
		if a.wrapCancel != nil {
			a.wrapCancel()
			a.wrapCancel = nil
		}
		if a.unreachCancel != nil {
			a.unreachCancel()
			a.unreachCancel = nil
		}
	}
	for _, cl := range m.waiting {
		if cl.retryCancel != nil {
			cl.retryCancel()
			cl.retryCancel = nil
		}
		if cl.escalate != nil {
			cl.escalate()
			cl.escalate = nil
		}
	}
}

// StopTimers stops every timer of the Manager in the engine's loop.
func (m *Manager) StopTimers(ctx context.Context) error {
	return m.exec(ctx, m.stopTimers)
}
