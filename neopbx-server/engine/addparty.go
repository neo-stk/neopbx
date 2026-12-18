package engine

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Adding a number to an answered call of two directly (#283, CALL-16).
// The engine places the number as the adding extension's own call, from a
// stand-in of the extension's leg: a snoop channel on it that hears and
// says nothing, so the second call has a caller without a second call on
// the person's phone. It follows every rule of the person's own call
// (outbound rules, caller ID, limits, forwarding at the far end). Once it
// is answered, it is merged into the first call as Merge does, the rules
// for a party who joins a recorded call included, and the stand-in ends
// with the second call. While it rings, the first call names it (Adding)
// and the person can cancel it (CancelAdd); the two keep talking and hear
// no tone.

// ErrOnHold is returned for a request a call on hold does not take; it is
// one of ErrNotPossibleForThisCall.
var ErrOnHold = fmt.Errorf("%w: the call is on hold", ErrNotPossibleForThisCall)

// AddParty dials number for extensionID's answered call of two and adds
// the party who answers to it. It returns the id of the call that rings
// the number. Refused: a call that is not of two (ErrNotTwoParties), on
// hold (ErrOnHold), already adding someone (ErrNotPossibleForThisCall), a
// call the extension is not on (ErrNotParty), and an emergency number or
// one the extension may not call (ErrTransferRefused).
func (e *Engine) AddParty(ctx context.Context, callID, extensionID, number string) (string, error) {
	var added string
	err := e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		id, err := c.addParty(l, number)
		added = id
		return err
	})
	return added, err
}

// CancelAdd ends the call AddParty placed for extensionID's call while it
// still rings. ErrNotPossibleForThisCall when nothing is being added.
func (e *Engine) CancelAdd(ctx context.Context, callID, extensionID string) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		a := c.adding
		if a == nil || a.ended || a.addFor == nil || a.addFor.by != l {
			return ErrNotPossibleForThisCall
		}
		a.Logger().Info("adding the party cancelled", "to", c.ID)
		a.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
		return nil
	})
}

// Adding is a number being added to a call while it rings.
type Adding struct {
	CallID string
	// By is the extension that adds it.
	By string
	To Party
}

func (c *Call) addingSnapshot() *Adding {
	a := c.adding
	if a == nil || a.ended || a.addFor == nil {
		return nil
	}
	return &Adding{CallID: a.ID, By: a.addFor.by.Device.ExtensionID, To: a.rec.To}
}

func (c *Call) addsTo() string {
	if c.addFor == nil {
		return ""
	}
	return c.addFor.to.ID
}

// addTarget ties the call that rings an added number to the call it adds
// to.
type addTarget struct {
	to *Call
	// by is the adding extension's leg in to
	by *Leg
	// standIn is the second call's caller, the snoop on by
	standIn *Leg
	merged  bool
}

func (c *Call) addParty(x *Leg, number string) (string, error) {
	if err := c.mayControl(x); err != nil {
		return "", err
	}
	if len(c.parties) != 2 {
		return "", ErrNotTwoParties
	}
	if c.holder != nil {
		return "", ErrOnHold
	}
	if c.adding != nil && !c.adding.ended {
		return "", ErrNotPossibleForThisCall
	}
	if x.Device.ExtensionID == "" || !plainNumber(number) {
		return "", ErrTransferRefused
	}
	ctx, cancel := c.e.command()
	defer cancel()
	u, err := c.Directory().Extension(ctx, x.Device.ExtensionID)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	routing, err := c.e.routing(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	d, err := DecideOwn(ctx, c.Directory(), routing, u, x.Device, number, false)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	if d.Kind != DecideInternal && d.Kind != DecideOutbound {
		// An emergency number goes out as the person's own call, never
		// into another one
		return "", ErrTransferRefused
	}
	e := c.e
	a := &Call{ID: e.cfg.NewID(), e: e, state: CallRinging, timers: map[string]*timer{}, segment: -1}
	a.rec = CallRecord{ID: a.ID, StartedAt: e.now(), Direction: DirectionInternal, DepartmentID: u.DepartmentID,
		From: Party{ExtensionID: u.ID, Extension: u.Number, Name: u.Name, DeviceID: x.Device.ID}, To: Party{Number: number}}
	a.precall = true
	a.personal = true
	target := &addTarget{to: c, by: x}
	a.addFor = target
	e.calls[a.ID] = a
	e.order = append(e.order, a)
	a.seq++
	standIn := &Leg{Channel: asterisk.ChannelID(fmt.Sprintf("%s-%d", a.ID, a.seq)), Role: RoleCaller, Device: x.Device,
		State: LegNew, StartedAt: e.now()}
	a.addLeg(standIn)
	target.standIn = standIn
	a.app = &addStandIn{target: target, extension: u, number: number}
	if err := a.Do("stand-in for an added party", func(ctx context.Context, p asterisk.Port) error {
		_, err := p.Snoop(ctx, asterisk.SnoopRequest{ID: standIn.Channel, Channel: x.Channel, Spy: asterisk.DirectionNone,
			Whisper: asterisk.DirectionNone, AppArgs: []string{"leg", a.ID}})
		return err
	}); err != nil {
		standIn.Result = LegFailed
		standIn.gone(e.now())
		standIn.Destroyed = true
		a.syncLeg(standIn)
		a.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return "", fmt.Errorf("engine: add a party: %w", err)
	}
	c.adding = a
	a.OnEnd(func(a *Call) {
		if c.adding == a {
			c.adding = nil
			c.publish(LiveCallChanged)
		}
	})
	a.Logger().Info("adding a party", "to", c.ID, "number", e.loggable(number))
	c.publish(LiveCallChanged)
	a.publish(LiveCallStarted)
	a.save()
	return a.ID, nil
}

// plainNumber reports a number of digits, with a leading + at most: a dial
// code or anything else a phone would do something with is no party.
func plainNumber(n string) bool {
	if len(n) > 0 && n[0] == '+' {
		n = n[1:]
	}
	if n == "" {
		return false
	}
	for _, r := range n {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// addStandIn is the second call while its stand-in caller enters: then
// it dials the number as the extension's own call.
type addStandIn struct {
	target    *addTarget
	extension Extension
	number    string
	started   bool
}

func (a *addStandIn) Name() string { return "add_party" }

func (a *addStandIn) Enter(c *Call) {}

func (a *addStandIn) Event(c *Call, leg *Leg, ev asterisk.Event) {
	s := a.target.standIn
	if leg != s {
		return
	}
	if leg.Gone {
		c.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
		return
	}
	if _, in := ev.(asterisk.StasisStart); !in || a.started {
		return
	}
	// The snoop is up when it enters: the call starts from it
	a.started = true
	leg.up(c.e.now())
	c.caller = leg
	c.precall = false
	c.syncLeg(leg)
	c.app = nil
	c.setCaller(leg.Device, a.extension)
	c.Attach(&addMerger{target: a.target})
	c.e.routeNumber(c, leg.Device, a.extension, a.number, false)
}

func (a *addStandIn) Timer(c *Call, name string) {}

func (a *addStandIn) Leave(c *Call) {}

// addMerger merges the second call into the first once it is answered.
type addMerger struct{ target *addTarget }

func (m *addMerger) Name() string { return "add_party" }

func (m *addMerger) Changed(c *Call) {
	t := m.target
	if t.merged || c.state != CallTalking || t.to.ended {
		return
	}
	t.merged = true
	if err := c.e.join(t.by, t.standIn, false, true); err != nil {
		c.Logger().Info("the added party could not join the call", "to", t.to.ID, "err", err)
		c.End(OutcomeCancelled, EndedBySystem, asterisk.CauseNormal)
	}
}

func (m *addMerger) Event(c *Call, leg *Leg, ev asterisk.Event) {}

func (m *addMerger) End(c *Call) {}
