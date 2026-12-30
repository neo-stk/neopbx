package queues

import (
	"context"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

const causeNoAnswer = asterisk.CauseNoAnswer

// The timers of a waiting caller (offer timers are offerTimer+extension).
const (
	timerMaxWait  = "max_wait"
	timerSLA      = "sla"
	timerPosition = "position"
	timerComfort  = "comfort"
	timerCallback = "callback_offer"
	timerPrompt   = "prompt"
)

// waitApp is a caller in a queue: the call's application from the moment
// it enters the queue until an agent answers, the caller leaves or the
// queue sends them on.
type waitApp struct {
	m       *Manager
	queueID string
	cl      *caller

	// winner is the agent's leg that answered.
	winner *engine.Leg
	// why says why the caller left, for the journal and the counters.
	why string
	// playback is the prompt that plays to the caller now.
	playback asterisk.PlaybackID
	intro    bool
	comfort  int
	// offered is set once the callback was offered.
	offered bool
	// booked is set when the caller booked a callback; the call ends
	// after the confirmation.
	booked bool
	// positionEvery and comfortEvery are the intervals the announcement
	// timers run at now; 0 while they do not.
	positionEvery, comfortEvery time.Duration
	// leaving is where the caller goes once the prompt that tells them
	// why ends (Queue.LeavePrompts); nil while they wait.
	leaving *leaving
}

// leaving is a caller the queue sends on after a prompt: to ref (zero:
// it gives up) because of why. overflow is set for a caller who waited
// in the queue (the timeout), unset for one turned away on entry.
type leaving struct {
	ref      engine.Ref
	why      string
	overflow bool
}

func (a *waitApp) Name() string { return "queue" }

func (a *waitApp) PickedUp(_ *engine.Call, leg *engine.Leg) {
	a.m.answered(a.cl, leg.Device.ExtensionID, leg)
}

func (a *waitApp) Enter(c *engine.Call) {
	m := a.m
	q := m.queues[a.queueID]
	if q == nil {
		c.GiveUp(engine.OutcomeNoRoute, asterisk.CauseNoRoute)
		return
	}
	now := c.Now()
	q.stats.Calls++
	number, name, internal := onTheLine(c)
	m.seq++
	cl := &caller{
		seq: m.seq, q: q, call: c, app: a, arrived: now,
		number: number, internal: internal, noCallBack: c.LineCaller().NoCallBack, name: name,
		ringers: map[string]*engine.Ringer{}, mobiles: map[string]*mobileOffer{}, tried: map[string]bool{},
		start: m.opts.Rand.IntN(max(1, len(q.members))),
	}
	if MatchCaller(q.cfg.PriorityCallers, cl.number) {
		cl.priority = 1
	}
	a.cl = cl
	c.ShowQueue(engine.LineName{Name: q.cfg.Name, Show: q.cfg.ShowName, DepartmentID: q.cfg.DepartmentID})
	switch {
	case q.cfg.MaxCallers > 0 && m.waitingIn(q) >= q.cfg.MaxCallers:
		q.stats.Full++
		a.turnAway(c, q.cfg.Full, "full", PromptFull)
		return
	case !q.cfg.NoAgents.IsZero() && m.loggedIn(q) == 0:
		q.stats.NoAgents++
		a.turnAway(c, q.cfg.NoAgents, "no_agents", PromptNoAgents)
		return
	}
	if err := c.WaitWithMusic(q.cfg.Music); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	m.insert(cl)
	if q.cfg.MaxWait > 0 {
		c.After(timerMaxWait, q.cfg.MaxWait)
	}
	if q.cfg.SLA > 0 {
		c.After(timerSLA, q.cfg.SLA)
	}
	a.announceEvery(c)
	if q.cfg.Callback == CallbackOffer && cl.callable() {
		c.After(timerCallback, q.cfg.CallbackAfter)
	}
	if skills, _ := q.cfg.Strategy.skills(); skills && q.cfg.Escalation != EscalateAvailability && q.cfg.Escalation != "" && q.cfg.EscalationAfter > 0 {
		a.escalate(cl)
	}
	if q.cfg.Intro != "" {
		a.intro = true
		cl.holdOffers = q.cfg.IntroFull
		a.play(c, Prompt{ID: q.cfg.Intro})
		if a.playback == "" {
			cl.holdOffers = false
		}
	}
	m.dispatch()
	if !cl.gone && cl.call != nil && c.SegmentKind() != SegmentOffer {
		c.OpenSegmentFor(SegmentWait, q.ref(), "", "")
	}
	m.publish(q)
}

// announceEvery sets the timers of the announcements at the queue's
// intervals: when the caller comes, and when the queue's settings change
// while they wait. A timer whose interval stays runs on.
func (a *waitApp) announceEvery(c *engine.Call) {
	cfg := a.cl.q.cfg
	comfort := cfg.ComfortEvery
	if len(cfg.Comfort) == 0 {
		comfort = 0
	}
	set := func(name string, now *time.Duration, every time.Duration) {
		every = max(every, 0)
		if *now == every {
			return
		}
		*now = every
		if every == 0 {
			c.Cancel(name)
			return
		}
		c.After(name, every)
	}
	set(timerPosition, &a.positionEvery, cfg.PositionEvery)
	set(timerComfort, &a.comfortEvery, comfort)
}

// onTheLine is who waits: the one on the line now as the caller, who after
// a transfer is the party transferred in, never whoever started the call.
// The number is "" for one who hid it; internal says it is an extension's.
func onTheLine(c *engine.Call) (number, name string, internal bool) {
	if p := c.LineCaller(); !p.Original {
		return p.Number, p.Name, p.ExtensionID != ""
	}
	rec := c.Record()
	number, internal = rec.From.Extension, true
	if number == "" {
		number, internal = rec.From.Number, false
	}
	if rec.Anonymous {
		number = ""
	}
	return number, rec.From.Name, internal
}

// callable reports whether the caller has a number a callback can dial.
func (cl *caller) callable() bool {
	if cl.noCallBack {
		return false
	}
	digits := 0
	for i, r := range cl.number {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' && i == 0, strings.ContainsRune(" -./()*#", r):
		default:
			return false
		}
	}
	return digits > 0
}

// escalate looks for agents of the next skill level each time the
// escalation interval passes.
func (a *waitApp) escalate(cl *caller) {
	cl.escalate = a.m.eng.AfterFunc(cl.q.cfg.EscalationAfter, func() {
		cl.escalate = nil
		if cl.gone {
			return
		}
		a.escalate(cl)
		a.m.dispatch()
	})
}

// leaveAt sends a caller who never waited to a destination.
func (a *waitApp) leaveAt(c *engine.Call, ref engine.Ref, why string) {
	c.ShowQueue(engine.LineName{})
	a.why = why
	a.cl.gone = true
	c.OpenSegmentFor(SegmentWait, a.cl.q.ref(), "", "")
	c.CloseSegment(why)
	a.m.publish(a.cl.q)
	if ref.IsZero() || a.m.dests == nil || !c.MayReachFrom(a.cl.q.cfg.DepartmentID, ref) {
		c.GiveUp(engine.OutcomeNoAnswer, causeNoAnswer)
		return
	}
	app, err := a.m.dests.Application(c, ref)
	if err != nil || app == nil {
		c.GiveUp(engine.OutcomeNoAnswer, causeNoAnswer)
		return
	}
	c.Trace(engine.TraceDestination, ref, "")
	c.Enter(app)
}

// turnAway sends a caller who arrives at a full queue, or one without
// agents, on to ref. With LeavePrompts the queue answers and tells them
// why first (#310).
func (a *waitApp) turnAway(c *engine.Call, ref engine.Ref, why, prompt string) {
	q := a.cl.q
	if !q.cfg.LeavePrompts {
		a.leaveAt(c, ref, why)
		return
	}
	a.why = why
	a.cl.gone = true
	if err := c.WaitWithMusic(q.cfg.Music); err != nil {
		a.leaveAt(c, ref, why)
		return
	}
	a.leaving = &leaving{ref: ref, why: why}
	if !a.play(c, Prompt{ID: prompt}) {
		a.leaving = nil
		a.leaveAt(c, ref, why)
	}
}

// timeOut sends a caller who waited the longest wait on: with
// LeavePrompts the agents' phones stop and queue.no_agents tells them why
// first (#310), then they go to the timeout destination.
func (a *waitApp) timeOut(c *engine.Call) {
	m := a.m
	cl := a.cl
	q := cl.q
	if !q.cfg.LeavePrompts {
		m.overflow(cl, q.cfg.Timeout, "timeout")
		return
	}
	a.why = "timeout"
	m.remove(cl, "timeout")
	m.dropMobiles(c, cl, engine.LegCancelled)
	for ext, r := range cl.ringers {
		r.Stop(c, nil, asterisk.CauseNormal, engine.LegCancelled)
		c.Cancel(offerTimer + ext)
	}
	clear(cl.ringers)
	for _, t := range []string{timerMaxWait, timerSLA, timerPosition, timerComfort, timerCallback} {
		c.Cancel(t)
	}
	if a.playback != "" {
		pb := a.playback
		_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, pb) })
		a.playback = ""
	}
	m.republish()
	a.leaving = &leaving{ref: q.cfg.Timeout, why: "timeout", overflow: true}
	if !a.play(c, Prompt{ID: PromptNoAgents}) {
		a.leaving = nil
		m.overflow(cl, q.cfg.Timeout, "timeout")
	}
}

// play plays prompts to the caller unless another prompt plays.
func (a *waitApp) play(c *engine.Call, prompts ...Prompt) bool {
	if a.playback != "" {
		return false
	}
	for i := range prompts {
		prompts[i] = a.cl.q.cfg.says(prompts[i])
	}
	id, err := a.m.opts.Announcer.Play(c, c.Caller(), a.cl.q.cfg.Language, prompts...)
	if err != nil {
		a.m.log.Warn("queue prompt did not play", "queue", a.queueID, "err", err)
		return false
	}
	a.playback = id
	if b, ok := a.m.opts.Announcer.(Bounded); ok {
		c.After(timerPrompt, b.Length(prompts...))
	}
	return true
}

// stopPrompt stops the prompt that plays; PlaybackFinished follows.
func stopPrompt(c *engine.Call, id asterisk.PlaybackID) {
	if id == "" {
		return
	}
	_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
}

// segment opens the journal segment that fits: an offer while agents ring
// for the caller, waiting otherwise.
func (a *waitApp) segment(c *engine.Call) {
	cl := a.cl
	want, user := SegmentWait, ""
	if len(cl.ringers) > 0 {
		want = SegmentOffer
		if len(cl.ringers) == 1 {
			for ext := range cl.ringers {
				user = ext
			}
		}
	}
	if c.SegmentKind() == want && want == SegmentWait {
		return
	}
	if c.SegmentKind() == SegmentOffer && want == SegmentOffer {
		// More agents joined a ring-all offer: one segment for all of them.
		if len(cl.ringers) > 1 {
			return
		}
	}
	c.OpenSegmentFor(want, cl.q.ref(), user, "")
}

// segmentEnded closes an offer segment once no agent rings any more.
func (a *waitApp) segmentEnded(c *engine.Call, result string) {
	if len(a.cl.ringers) > 0 || c.SegmentKind() != SegmentOffer {
		return
	}
	c.CloseSegment(result)
	c.OpenSegmentFor(SegmentWait, a.cl.q.ref(), "", "")
}

func (a *waitApp) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	m := a.m
	cl := a.cl
	if f, ok := ev.(asterisk.PlaybackFinished); ok {
		if f.Playback.ID == a.playback {
			a.playbackDone(c)
		}
		return
	}
	if leg != nil && leg == c.Caller() {
		if leg.Gone {
			// A caller who hangs up while the queue tells them why it
			// sends them on is no abandoned call: they were sent on
			if !a.booked && a.leaving == nil {
				cl.q.stats.Abandoned++
				a.why = "abandoned"
				m.callerNotice(NoticeAbandoned, cl, c.Now())
			}
			c.End(engine.OutcomeCancelled, engine.EndedByCaller, asterisk.CauseNormal)
			return
		}
		if d, ok := ev.(asterisk.ChannelDTMF); ok {
			a.dtmf(c, d.Digit)
		}
		return
	}
	if leg == nil || a.booked {
		return
	}
	if ext, mo := cl.mobileOf(leg); mo != nil {
		a.mobileEvent(c, ext, mo, leg, ev)
		return
	}
	for ext, r := range cl.ringers {
		if !r.Owns(leg) {
			continue
		}
		switch out, won, result := r.Update(c); out {
		case engine.RingAnswered:
			m.answered(cl, ext, won)
		case engine.RingFailed:
			a.offerFailed(c, ext, r, result)
		}
		return
	}
}

// offerFailed ends an offer none of whose devices rings any more. One that
// was not answered waits while the agent's woken phone, whose person
// pressed Answer, still connects.
func (a *waitApp) offerFailed(c *engine.Call, ext string, r *engine.Ringer, result engine.LegResult) {
	cl := a.cl
	if result == engine.LegNoAnswer && c.AwaitPendingAnswer(ext, func() {
		if cl.ringers[ext] == r {
			a.offerFailed(c, ext, r, result)
		}
	}) {
		return
	}
	a.m.offerEnded(cl, ext, result)
}

// playbackDone goes on after the prompt that played: the call ends after
// a callback's confirmation, offers start after an intro.
func (a *waitApp) playbackDone(c *engine.Call) {
	a.playback = ""
	if l := a.leaving; l != nil {
		a.leaving = nil
		if l.overflow {
			a.m.overflow(a.cl, l.ref, l.why)
		} else {
			a.leaveAt(c, l.ref, l.why)
		}
		return
	}
	if a.booked {
		c.End(engine.OutcomeCancelled, engine.EndedBySystem, asterisk.CauseNormal)
		return
	}
	if a.intro {
		a.intro = false
		if a.cl.holdOffers {
			a.cl.holdOffers = false
			a.m.dispatch()
		}
	}
}

// dtmf books a callback when the caller presses the queue's key after the
// offer.
func (a *waitApp) dtmf(c *engine.Call, digit string) {
	q := a.cl.q
	if a.leaving != nil || a.cl.gone {
		// The queue sends the caller on already: they have no place left
		// that a callback could keep
		return
	}
	if q.cfg.Callback != CallbackOffer || !a.offered || digit != q.cfg.CallbackKey || a.booked {
		return
	}
	a.book(c)
}

// book turns the caller into a booked callback that keeps their place,
// confirms it and ends the call.
func (a *waitApp) book(c *engine.Call) {
	m := a.m
	cl := a.cl
	q := cl.q
	a.booked = true
	a.why = "callback"
	q.stats.CallbacksBooked++
	m.dropMobiles(c, cl, engine.LegCancelled)
	for ext, r := range cl.ringers {
		r.Stop(c, nil, asterisk.CauseNormal, engine.LegCancelled)
		c.Cancel(offerTimer + ext)
		if ag := m.agents[ext]; ag != nil && ag.offer == cl {
			ag.offer = nil
		}
	}
	clear(cl.ringers)
	clear(cl.tried)
	// An introduction that still plays holds nothing back any more: the
	// agents talk to a caller who is called back
	a.intro, cl.holdOffers = false, false
	cl.call = nil
	cl.callback = &callbackState{number: cl.number, booked: c.Now()}
	m.callerNotice(NoticeCallbackBooked, cl, c.Now())
	c.CloseSegment("callback")
	for _, t := range []string{timerMaxWait, timerSLA, timerPosition, timerComfort, timerCallback} {
		c.Cancel(t)
	}
	if a.playback != "" {
		pb := a.playback
		_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, pb) })
		a.playback = ""
	}
	m.publish(q)
	if !a.play(c, Prompt{ID: PromptCallbackBooked}) {
		c.End(engine.OutcomeCancelled, engine.EndedBySystem, asterisk.CauseNormal)
		return
	}
	m.dispatch()
}

func (a *waitApp) Timer(c *engine.Call, name string) {
	m := a.m
	cl := a.cl
	q := cl.q
	if ext, ok := strings.CutPrefix(name, mobileTimer); ok {
		// No key in time: the mobile leg goes, the devices ring on
		mo := cl.mobiles[ext]
		m.dropMobile(c, cl, ext, engine.LegNoAnswer)
		if mo != nil {
			m.mobileEnded(cl, ext, mo, engine.LegNoAnswer)
		}
		return
	}
	if len(name) > len(offerTimer) && name[:len(offerTimer)] == offerTimer {
		ext := name[len(offerTimer):]
		r := cl.ringers[ext]
		if r == nil {
			return
		}
		if c.AwaitPendingAnswer(ext, func() {
			if cl.ringers[ext] == r {
				a.Timer(c, name)
			}
		}) {
			// The agent pressed Answer on a woken phone in time: the
			// offer is no missed call yet.
			return
		}
		result := engine.LegNoAnswer
		if r.WaitsForApps(c) {
			// Nothing rang: the agent's app is not back from the server's
			// restart, so they missed nothing
			result = engine.LegUnavailable
		}
		r.Stop(c, nil, asterisk.CauseNormal, result)
		m.offerEnded(cl, ext, result)
		return
	}
	switch name {
	case timerPrompt:
		stopPrompt(c, a.playback)
	case timerMaxWait:
		if c.AwaitPendingAnswer("", func() { a.Timer(c, name) }) {
			// An agent pressed Answer on a woken phone in time: the
			// caller is no timeout yet.
			return
		}
		if q.cfg.CallbackOnTimeout && cl.callable() {
			q.stats.TimedOut++
			a.book(c)
			return
		}
		q.stats.TimedOut++
		a.timeOut(c)
	case timerSLA:
		cl.slaBreached = true
		c.SnapshotChanged()
		q.stats.SLABreached++
		m.callerNotice(NoticeSLABreached, cl, c.Now())
		m.publish(q)
	case timerPosition:
		a.announcePosition(c)
		c.After(timerPosition, a.positionEvery)
	case timerComfort:
		a.playComfort(c)
		c.After(timerComfort, a.comfortEvery)
	case timerCallback:
		if q.cfg.Callback != CallbackOffer {
			// The queue offers none any more
			return
		}
		key := q.cfg.CallbackKey
		if a.play(c, Prompt{ID: PromptCallbackOffer, Key: key}) {
			a.offered = true
			c.SnapshotChanged()
		} else {
			// Another prompt plays: offer it a little later.
			c.After(timerCallback, 5*time.Second)
		}
	}
}

// announcePosition says the caller's place and, when the queue says so,
// the expected wait.
func (a *waitApp) announcePosition(c *engine.Call) {
	m := a.m
	cl := a.cl
	pos := m.position(cl)
	var prompts []Prompt
	if pos <= 1 {
		prompts = append(prompts, Prompt{ID: PromptPositionNext})
	} else {
		prompts = append(prompts, Prompt{ID: PromptPosition, Vars: map[string]int64{"position": int64(pos)}})
	}
	if cl.q.cfg.AnnounceWait {
		if ewt, ok := m.estimatedWait(cl.q, pos); ok {
			if ewt < time.Minute {
				prompts = append(prompts, Prompt{ID: PromptWaitUnderMinute})
			} else {
				minutes := int64((ewt + time.Minute - 1) / time.Minute)
				prompts = append(prompts, Prompt{ID: PromptWaitMinutes, Vars: map[string]int64{"minutes": minutes}})
			}
		}
	}
	a.play(c, prompts...)
}

// playComfort plays the next comfort prompt, in order or at random.
func (a *waitApp) playComfort(c *engine.Call) {
	list := a.cl.q.cfg.Comfort
	if len(list) == 0 {
		return
	}
	i := a.comfort % len(list)
	if a.cl.q.cfg.ComfortRandom {
		i = a.m.opts.Rand.IntN(len(list))
	}
	if a.play(c, Prompt{ID: list[i]}) {
		a.comfort++
		c.SnapshotChanged()
	}
}

// Leave stops the offers; a caller who did not book a callback leaves the
// queue.
func (a *waitApp) Leave(c *engine.Call) {
	m := a.m
	cl := a.cl
	if cl == nil {
		return
	}
	c.ShowQueue(engine.LineName{})
	if a.winner != nil {
		m.dropMobiles(c, cl, engine.LegAnsweredElsewhere)
	} else {
		m.dropMobiles(c, cl, engine.LegCancelled)
	}
	for ext, r := range cl.ringers {
		if a.winner != nil {
			r.Stop(c, a.winner, asterisk.CauseAnsweredElsewhere, engine.LegAnsweredElsewhere)
		} else {
			r.Stop(c, nil, asterisk.CauseNormal, engine.LegCancelled)
		}
		if ag := m.agents[ext]; ag != nil && ag.offer == cl {
			ag.offer = nil
		}
	}
	rang := len(cl.ringers) > 0
	clear(cl.ringers)
	if rang && cl.gone {
		// The caller left the queue (and the queue published) before the
		// agents' phones stopped: they are free again now, not busy with
		// a call that goes on elsewhere.
		defer m.republish()
	}
	if a.playback != "" {
		pb := a.playback
		_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, pb) })
		a.playback = ""
	}
	if a.booked {
		m.dispatch()
		return
	}
	if !cl.gone {
		if c.FaxCall() && a.why == "" {
			// A fax machine took the place: no caller of the queue, so
			// it counts in none of its numbers (docs/fax.md).
			if cl.q.stats.Calls > 0 {
				cl.q.stats.Calls--
			}
			a.why = "fax"
		}
		if a.why == "" {
			a.why = "left"
		}
		if c.SegmentKind() == SegmentWait || c.SegmentKind() == SegmentOffer {
			c.CloseSegment(a.why)
		}
		m.remove(cl, a.why)
	}
	if a.winner == nil {
		c.ReleaseHold()
	}
	m.dispatch()
}
