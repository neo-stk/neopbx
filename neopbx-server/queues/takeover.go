package queues

import (
	"encoding/json"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A caller waiting in a queue goes on across a server restart (#2016): the
// caller waits in the queue's holding bridge, so Asterisk keeps playing the
// wait music, and the new engine gives the call back to a fresh waitApp of
// the same queue (engine.AppTakeover). The caller keeps their place and
// their waiting time, and the queue offers them again; agents that rang for
// them at the restart stop and are rung again by the queue's strategy.

// takeoverState is what a waiting caller needs to go on.
type takeoverState struct {
	Arrived  time.Time `json:"arrived"`
	Priority int       `json:"priority,omitempty"`
	// Offered is set once the callback was offered, Comfort counts the
	// comfort prompts played and SLA says the service level was missed.
	Offered bool `json:"offered,omitempty"`
	Comfort int  `json:"comfort,omitempty"`
	SLA     bool `json:"sla,omitempty"`
}

// TakeoverSnapshot hands a plainly waiting caller over a restart: not one
// whose callback is booked, who is being sent on, or whom an agent
// answered (engine.AppTakeover).
func (a *waitApp) TakeoverSnapshot() (engine.Ref, []byte, []*engine.Leg, bool) {
	cl := a.cl
	if cl == nil || cl.gone || cl.call == nil || a.booked || a.leaving != nil || a.winner != nil {
		return engine.Ref{}, nil, nil, false
	}
	var legs []*engine.Leg
	for _, r := range cl.ringers {
		legs = append(legs, r.Legs...)
	}
	b, err := json.Marshal(takeoverState{Arrived: cl.arrived, Priority: cl.priority, Offered: a.offered, Comfort: a.comfort,
		SLA: cl.slaBreached})
	if err != nil {
		return engine.Ref{}, nil, nil, false
	}
	return cl.q.ref(), b, legs, true
}

// Resume goes on with a caller who waited in this queue when the server
// restarted (engine.AppTakeover).
func (a *waitApp) Resume(c *engine.Call, state []byte, legs []*engine.Leg) {
	m := a.m
	q := m.queues[a.queueID]
	var st takeoverState
	if q == nil || json.Unmarshal(state, &st) != nil || st.Arrived.IsZero() {
		c.GiveUp(engine.OutcomeNoRoute, asterisk.CauseNoRoute)
		return
	}
	rec := c.Record()
	number, internal := rec.From.Extension, true
	if number == "" {
		number, internal = rec.From.Number, false
	}
	m.seq++
	cl := &caller{
		seq: m.seq, q: q, call: c, app: a, arrived: st.Arrived, priority: st.Priority,
		number: number, internal: internal, name: rec.From.Name,
		ringers: map[string]*engine.Ringer{}, mobiles: map[string]*mobileOffer{}, tried: map[string]bool{},
		start: m.opts.Rand.IntN(max(1, len(q.members))), slaBreached: st.SLA,
	}
	if rec.Anonymous {
		cl.number = ""
	}
	a.cl, a.offered, a.comfort = cl, st.Offered, st.Comfort
	m.insert(cl)
	// An agent who answered during the restart talks to the caller; the
	// other agents that rang stop. Agents that still ring are rung again
	// by the queue's strategy.
	var won *engine.Leg
	for _, l := range legs {
		if won == nil && l.State == engine.LegUp && !l.Gone && l.Device.ExtensionID != "" {
			won = l
		}
	}
	for _, l := range legs {
		switch {
		case l == won:
		case won != nil:
			c.Hangup(l, asterisk.CauseAnsweredElsewhere, engine.LegAnsweredElsewhere)
		default:
			c.Hangup(l, asterisk.CauseNormal, engine.LegCancelled)
		}
	}
	if won != nil {
		m.answered(cl, won.Device.ExtensionID, won)
		m.publish(q)
		return
	}
	// An offer that was on at the restart goes back to waiting
	switch c.SegmentKind() {
	case SegmentWait:
	case SegmentOffer:
		c.CloseSegment(string(engine.LegCancelled))
		c.OpenSegmentFor(SegmentWait, q.ref(), "", "")
	default:
		c.OpenSegmentFor(SegmentWait, q.ref(), "", "")
	}
	waited := c.Now().Sub(st.Arrived)
	if q.cfg.MaxWait > 0 && waited >= q.cfg.MaxWait {
		// The longest wait ran out during the restart: the caller goes on
		// at once, no agent rings first
		m.publish(q)
		a.Timer(c, timerMaxWait)
		return
	}
	if q.cfg.MaxWait > 0 {
		c.After(timerMaxWait, q.cfg.MaxWait-waited)
	}
	if q.cfg.SLA > 0 && !st.SLA {
		c.After(timerSLA, max(q.cfg.SLA-waited, 0))
	}
	if q.cfg.PositionEvery > 0 {
		c.After(timerPosition, q.cfg.PositionEvery)
	}
	if q.cfg.ComfortEvery > 0 && len(q.cfg.Comfort) > 0 {
		c.After(timerComfort, q.cfg.ComfortEvery)
	}
	if q.cfg.Callback == CallbackOffer && cl.number != "" && !st.Offered {
		c.After(timerCallback, max(q.cfg.CallbackAfter-waited, 0))
	}
	if skills, _ := q.cfg.Strategy.skills(); skills && q.cfg.Escalation != EscalateAvailability && q.cfg.Escalation != "" && q.cfg.EscalationAfter > 0 {
		a.escalate(cl)
	}
	m.dispatch()
	m.publish(q)
}

var _ engine.AppTakeover = (*waitApp)(nil)
