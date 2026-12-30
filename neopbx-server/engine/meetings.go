package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// This file holds what video meetings (package meetings, docs/meetings.md)
// need from the engine: a leg to an Asterisk endpoint that is no device
// (the meeting's room through LiveKit SIP), work outside the loop whose
// result comes back into it, and a call that starts from such a leg and
// then dials a number with an extension's rules (dial-out).

// DialEndpoint makes a callee leg to any endpoint Asterisk dials, such as
// PJSIP/meet-sfu/sip:room@127.0.0.1:5070. number names what the leg
// reaches in the journal. vars are set on the channel before the dial.
func (c *Call) DialEndpoint(endpoint, number string, shown asterisk.Party, timeout time.Duration, vars map[string]string) (*Leg, error) {
	c.seq++
	now := c.e.now()
	l := &Leg{
		endpoint:  true,
		Channel:   asterisk.ChannelID(fmt.Sprintf("%s-%d", c.ID, c.seq)),
		Role:      RoleCallee,
		Number:    number,
		State:     LegNew,
		StartedAt: now,
	}
	c.addLeg(l)
	backstop := time.Duration(0)
	if timeout > 0 {
		backstop = timeout + 5*time.Second
	}
	err := c.Do("originate", func(ctx context.Context, p asterisk.Port) error {
		_, err := p.Originate(ctx, asterisk.OriginateRequest{
			ID:        l.Channel,
			Endpoint:  endpoint,
			CallerID:  shown,
			Timeout:   backstop,
			AppArgs:   []string{"leg", c.ID},
			Variables: vars,
		})
		return err
	})
	if err != nil {
		l.Result = LegUnavailable
		l.gone(now)
		l.Destroyed = true
		c.syncLeg(l)
		return l, err
	}
	return l, nil
}

// ToEndpoint reports a leg to an endpoint that is no device and no line
// (DialEndpoint), such as a meeting's room.
func (l *Leg) ToEndpoint() bool { return l.endpoint }

// EndpointCall asks the engine for a call that starts with a leg to an
// endpoint and, once that leg answers, dials Number from there with every
// rule an extension's own call has: its outbound rules, barring, caller
// ID and limits.
type EndpointCall struct {
	ExtensionID string
	Number      string
	// Endpoint is what Asterisk dials first; Name names it in the journal
	// and the caller ID the far end sees comes from the extension.
	Endpoint string
	Name     string
	// Variables are set on the first leg before it is dialled.
	Variables map[string]string
	// Values are the call's from its start (Call.Value), for its companions.
	Values map[string]any
	// BeforeAnswer runs in the loop as the person at Number answers, before they
	// and the endpoint hear each other. It must not end the call.
	BeforeAnswer func(c *Call, leg *Leg)
}

type endpointFirst struct {
	req       EndpointCall
	extension Extension
	leg       *Leg
}

func (a *endpointFirst) Name() string { return "endpoint_first" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (a *endpointFirst) KeepsBridgeMusic() bool { return true }

func (a *endpointFirst) Enter(c *Call) {}

func (a *endpointFirst) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg != a.leg {
		return
	}
	if leg.Gone {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	if leg.State != LegUp {
		return
	}
	c.Cancel("endpoint")
	c.caller = leg
	c.precall = false
	leg.Role = RoleCaller
	c.syncLeg(leg)
	c.app = nil
	c.setCaller(Device{}, a.extension)
	c.e.routeNumber(c, Device{}, a.extension, a.req.Number, false)
}

func (a *endpointFirst) Timer(c *Call, name string) {
	if name == "endpoint" {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseNoAnswer)
	}
}

func (a *endpointFirst) Leave(c *Call) {}

// CallFromEndpoint starts an EndpointCall and returns its id once the
// first leg is dialled.
func (e *Engine) CallFromEndpoint(ctx context.Context, req EndpointCall) (string, error) {
	type result struct {
		id  string
		err error
	}
	out := make(chan result, 1)
	if !e.post(func() {
		id, err := e.callFromEndpoint(req)
		out <- result{id, err}
	}) {
		return "", ErrStopped
	}
	select {
	case r := <-out:
		return r.id, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-e.done:
		return "", ErrStopped
	}
}

func (e *Engine) callFromEndpoint(req EndpointCall) (string, error) {
	ctx, cancel := e.command()
	u, err := e.cfg.Directory.Extension(ctx, req.ExtensionID)
	cancel()
	if err != nil {
		return "", err
	}
	c := &Call{ID: e.cfg.NewID(), e: e, state: CallRinging, timers: map[string]*timer{}, segment: -1}
	c.rec = CallRecord{ID: c.ID, StartedAt: e.now(), Direction: DirectionOutbound, DepartmentID: u.DepartmentID,
		From: Party{ExtensionID: u.ID, Extension: u.Number, Name: u.Name}, To: Party{Number: req.Number}}
	app := &endpointFirst{req: req, extension: u}
	c.precall = true
	// The meeting places this call, not the person: it goes out with the
	// number shown, whatever the person's setting says (P161a (4)).
	c.handedOn = true
	c.beforeAnswer = req.BeforeAnswer
	for k, v := range req.Values {
		c.SetValue(k, v)
	}
	e.calls[c.ID] = c
	e.order = append(e.order, c)
	c.app = app
	leg, err := c.DialEndpoint(req.Endpoint, req.Name, asterisk.Party{Name: u.Name, Number: u.Number}, e.cfg.RingTimeout, req.Variables)
	c.caller = leg
	app.leg = leg
	if err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return "", err
	}
	c.After("endpoint", e.cfg.RingTimeout)
	c.publish(LiveCallStarted)
	c.save()
	return c.ID, nil
}
