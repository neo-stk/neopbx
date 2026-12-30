package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Helpers for a call that listens to another call: listen, whisper and
// barge (package monitor, docs/supervisor.md). The monitoring call is a
// call of its own, with the supervisor's device as its caller and a snoop
// channel on one party of the other call as a second leg. The other call's
// legs, parties, record and live events stay as they are; only a barge,
// which puts the supervisor's voice into it, is told to its companions
// (Barging), so its recording can end first.

// RoleSnoop is a snoop channel that a monitoring call made on a party of
// another call.
const RoleSnoop LegRole = "snoop"

// Monitor marks a call that listens to another call.
type Monitor struct {
	// Mode is listen, whisper or barge.
	Mode string
	// CallID is the call listened to, ExtensionID the party whose channel
	// is snooped, DepartmentID that call's department.
	CallID       string
	ExtensionID  string
	DepartmentID string
}

// valueMonitor keeps a call's Monitor among its values.
const valueMonitor = "engine.monitor"

// ErrMonitorRefused is returned for a call that may not be listened to:
// an emergency call, a call that listens itself, or the supervisor's own
// call.
var ErrMonitorRefused = errors.New("engine: this call may not be listened to")

// SetMonitor marks the call as a monitoring call, or clears the mark with
// nil. The live events of a marked call carry it, so they go only to
// those who may listen in (package live).
func (c *Call) SetMonitor(m *Monitor) {
	if m == nil {
		c.SetValue(valueMonitor, nil)
	} else {
		cp := *m
		c.SetValue(valueMonitor, &cp)
	}
	c.dirty = true
	c.publish(LiveCallChanged)
}

// MonitorOf returns the call's Monitor, nil for a call that listens to
// nothing.
func (c *Call) MonitorOf() *Monitor {
	m, _ := c.Value(valueMonitor).(*Monitor)
	if m == nil {
		return nil
	}
	cp := *m
	return &cp
}

// Target is a party of a live call that another call may listen to.
type Target struct {
	CallID       string
	DepartmentID string
	Emergency    bool
	// Monitoring is set when the call itself listens to another call.
	Monitoring bool
	// Party is the party listened to; Parties are everyone who talks.
	Party   Party
	Parties []Party
	// Queues are the ids of the queues the call went through, newest
	// last.
	Queues []string
	// AnsweredAt is when the call was answered.
	AnsweredAt time.Time

	channel asterisk.ChannelID
}

// TargetOf finds a party of a live call for c to listen to. With callID
// empty it takes the newest answered call in which the extension talks;
// with extensionID empty it takes the party that answered the call, else
// the first party with an extension. A call that does not exist or has
// ended answers ErrCallNotFound, one that is not answered ErrNotAnswered,
// an extension that does not talk in it ErrNotParty.
func (c *Call) TargetOf(callID, extensionID string) (Target, error) {
	return c.e.targetOf(c, callID, extensionID)
}

func (e *Engine) targetOf(self *Call, callID, extensionID string) (Target, error) {
	var t *Call
	if callID == "" {
		if extensionID == "" {
			return Target{}, ErrCallNotFound
		}
		for i := len(e.order) - 1; i >= 0; i-- {
			oc := e.order[i]
			if oc == self || oc.ended || oc.state != CallTalking {
				continue
			}
			if partyLegOf(oc, extensionID) != nil {
				t = oc
				break
			}
		}
		if t == nil {
			return Target{}, ErrCallNotFound
		}
	} else {
		oc, ok := e.calls[callID]
		if !ok || oc.ended {
			return Target{}, ErrCallNotFound
		}
		t = oc
	}
	if t.state != CallTalking {
		return Target{}, ErrNotAnswered
	}
	if t.helpLine {
		return Target{}, ErrNotPossibleForThisCall
	}
	if t.consult != nil {
		// Who the person asks has nothing to do with the call that is listened to
		return Target{}, ErrMonitorRefused
	}
	if t.fax {
		return Target{}, ErrFaxCall
	}
	var leg *Leg
	if extensionID != "" {
		leg = partyLegOf(t, extensionID)
	} else {
		if t.rec.AnsweredBy != nil && t.rec.AnsweredBy.ExtensionID != "" {
			leg = partyLegOf(t, t.rec.AnsweredBy.ExtensionID)
		}
		for _, l := range t.parties {
			if leg == nil && !l.Gone && l.Device.ExtensionID != "" {
				leg = l
			}
		}
	}
	if leg == nil {
		return Target{}, ErrNotParty
	}
	out := Target{
		CallID: t.ID, DepartmentID: t.rec.DepartmentID, Emergency: t.rec.Emergency,
		Monitoring: t.MonitorOf() != nil, Party: t.partyOf(leg), AnsweredAt: t.rec.AnsweredAt, channel: leg.Channel,
	}
	for _, l := range t.parties {
		out.Parties = append(out.Parties, t.partyOf(l))
	}
	for _, s := range t.rec.Segments {
		if s.Target.Kind == "queue" && s.Target.ID != "" && (len(out.Queues) == 0 || out.Queues[len(out.Queues)-1] != s.Target.ID) {
			out.Queues = append(out.Queues, s.Target.ID)
		}
	}
	if self != nil && self.caller != nil {
		for _, p := range out.Parties {
			if p.ExtensionID != "" && p.ExtensionID == self.caller.Device.ExtensionID {
				return out, ErrMonitorRefused
			}
		}
	}
	if out.Emergency || out.Monitoring {
		return out, ErrMonitorRefused
	}
	return out, nil
}

// partyLegOf returns the extension's leg among a call's parties.
func partyLegOf(c *Call, extensionID string) *Leg {
	for _, l := range c.parties {
		if !l.Gone && l.Device.ExtensionID == extensionID {
			return l
		}
	}
	return nil
}

// Snoop makes a snoop channel on the target's party and adds it to c as
// a leg with the role snoop. spy is the audio of the party's channel the
// snoop channel hears (both: what the party says and what it hears),
// whisper the direction the snoop channel's own audio goes into that
// channel (out: to the party's phone only; both: also into the party's
// call). The target is checked again, so a call that ended or turned into
// an emergency call in the meantime is refused. A barge (whisper both)
// ends the call's recording first: call Snoop inside Guarded, which runs
// it again once a recording stop is answered; a recording that does not
// stop refuses the barge (ErrRecordingNotStopped) without a word to the
// call.
func (c *Call) Snoop(t Target, spy, whisper asterisk.Direction) (*Leg, error) {
	if c.ended {
		return nil, ErrCallNotFound
	}
	cur, err := c.e.targetOf(c, t.CallID, t.Party.ExtensionID)
	if err != nil {
		return nil, err
	}
	// A barge puts the supervisor's voice into the call: what was
	// recorded so far ends first, and the recorder decides about the call
	// with the supervisor in it (Barging)
	var into *Call
	if whisper == asterisk.DirectionBoth {
		into = c.e.calls[cur.CallID]
	}
	if into != nil {
		// A refusal is told to the supervisor, not into the call
		if err := into.guardParties(PartyChange{Quiet: true}); err != nil {
			refusedChange(err, into)
			return nil, err
		}
	}
	c.seq++
	now := c.e.now()
	l := &Leg{
		Channel:   asterisk.ChannelID(fmt.Sprintf("%s-s%d", c.ID, c.seq)),
		Role:      RoleSnoop,
		State:     LegUp,
		StartedAt: now,
		// A snoop channel is up from the start.
		AnsweredAt: now,
	}
	c.addLeg(l)
	err = c.Do("snoop channel", func(ctx context.Context, p asterisk.Port) error {
		_, err := p.Snoop(ctx, asterisk.SnoopRequest{ID: l.Channel, Channel: cur.channel, Spy: spy, Whisper: whisper,
			AppArgs: []string{"snoop", c.ID}})
		return err
	})
	if err != nil {
		l.Result = LegFailed
		l.gone(now)
		l.Destroyed = true
		c.syncLeg(l)
		if into != nil {
			into.partiesChanged()
		}
		return l, err
	}
	if into != nil {
		l.bargeInto = into.ID
		into.partiesChanged()
	}
	return l, nil
}

// Barging lists the extensions of the supervisors who barge into the call
// now: their voice goes into it through a snoop channel.
func (c *Call) Barging() []string {
	var out []string
	for _, m := range c.e.calls {
		for _, l := range m.legs {
			if l.bargeInto == c.ID && !l.Gone {
				if mon := m.MonitorOf(); mon != nil && m.caller != nil {
					out = append(out, m.caller.Device.ExtensionID)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// PlayInto plays media into the bridge of another live call, such as the
// tone that tells its parties someone listens in. The playback's events
// go to c's application.
func (c *Call) PlayInto(callID string, media ...string) (asterisk.PlaybackID, error) {
	t, ok := c.e.calls[callID]
	if !ok || t.ended || t.bridge == "" {
		return "", ErrCallNotFound
	}
	c.seq++
	id := asterisk.PlaybackID(fmt.Sprintf("%s-p%d", c.ID, c.seq))
	req := asterisk.PlayRequest{ID: id, Bridge: t.bridge, Media: media}
	key := playbackKey(id)
	c.e.media[key] = &mediaRef{call: c}
	err := c.Do("play", func(ctx context.Context, p asterisk.Port) error { return p.Play(ctx, req) })
	if err != nil {
		delete(c.e.media, key)
		return "", err
	}
	return id, nil
}

// Await runs fn outside the engine's loop, for work that may wait on the
// database (a permission check), and hands its result back in the loop:
// the result is kept as the call's value name (Value) and the
// application's Timer runs with name. Nothing happens when the call ended
// or moved to another application in the meantime. fn gets a context
// that ends after timeout.
func (c *Call) Await(name string, timeout time.Duration, fn func(ctx context.Context) any) {
	app, e := c.app, c.e
	ctx, cancel := context.WithTimeout(e.runCtx, timeout)
	go func() {
		v := fn(ctx)
		cancel()
		e.post(func() {
			if c.ended || app == nil || c.app != app {
				return
			}
			c.SetValue(name, v)
			app.Timer(c, name)
			if !c.ended && c.dirty {
				c.save()
			}
		})
	}()
}

// App returns the application the call is in, nil between two.
func (c *Call) App() Application { return c.app }

// BridgeLeg adds a leg of the call to the call's own mixing bridge, which
// it makes on first use. The caller is answered first.
func (c *Call) BridgeLeg(leg *Leg) error { return c.Join(leg, false) }

// Target returns the target of a live call for a request from outside
// the loop, as TargetOf does for an application: the newest answered
// call of extensionID when callID is empty, the party that answered when
// extensionID is empty. selfExtensionID is the extension that wants to
// listen; a call it talks in is refused.
func (e *Engine) Target(ctx context.Context, callID, extensionID, selfExtensionID string) (Target, error) {
	type result struct {
		t   Target
		err error
	}
	out := make(chan result, 1)
	if !e.post(func() {
		var self *Call
		if selfExtensionID != "" {
			self = &Call{caller: &Leg{Device: Device{ExtensionID: selfExtensionID}}}
		}
		t, err := e.targetOf(self, callID, extensionID)
		out <- result{t, err}
	}) {
		return Target{}, ErrStopped
	}
	select {
	case r := <-out:
		return r.t, r.err
	case <-ctx.Done():
		return Target{}, ctx.Err()
	case <-e.done:
		return Target{}, ErrStopped
	}
}

// SetSegmentTarget names what the open journal segment is about and adds
// a detail, such as the call and the party a supervisor listens to. It
// does nothing when no segment is open.
func (c *Call) SetSegmentTarget(target Ref, detail string) {
	if c.segment < 0 {
		return
	}
	c.rec.Segments[c.segment].Target = target
	c.rec.Segments[c.segment].Detail = detail
	c.dirty = true
}
