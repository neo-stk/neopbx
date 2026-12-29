package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// ErrNotWaiting is returned by Divert for a call that is answered by a
// person: such a call is transferred, not diverted.
var ErrNotWaiting = errors.New("engine: the call does not wait to be answered")

// Waiting reports whether a call waits for someone to take it: it rings,
// or its caller waits in a queue or another application that holds the
// caller without a person on the line.
func (c *Call) waiting() bool {
	if c.ended || c.rec.Emergency || c.precall || c.caller == nil || c.caller.Gone || c.connecting() {
		return false
	}
	return c.state == CallRinging || (c.state == CallRouting && c.app != nil)
}

// Divert sends a call that waits to be answered (it rings, or waits in a
// queue) to number, as the receptionist's switchboard does: the number is
// resolved like one byExtensionID dials, with its rights, and the call
// leaves where it waited. A divert to the receptionist's own number is
// how the switchboard picks a call up. Emergency calls are never
// diverted. ForAnother says that whoever asks is not the extension's person.
func (e *Engine) Divert(ctx context.Context, callID, number, byExtensionID string, opts ...ControlOption) error {
	out := make(chan error, 1)
	if !e.post(func() {
		c, ok := e.calls[callID]
		if !ok || c.ended {
			out <- ErrCallNotFound
			return
		}
		err := c.steer(opts, func() error { return c.divert(number, byExtensionID) })
		e.saveDirty()
		out <- err
	}) {
		return ErrStopped
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-e.done:
		return ErrStopped
	}
}

func (c *Call) divert(number, byExtensionID string) error {
	return c.divertChecked(number, byExtensionID, nil)
}

// divertByPhone sends a call that rings x alone to number because one of
// x's devices asked for it with a redirect (SIP 302, its forward key):
// the divert x would make through the API, with x's rights (#282). It
// counts as a forward of the call, so it never goes back to x, to a place
// the call was at, or past MaxForwards. An error leaves the call as it
// was, and the redirect is the device's decline.
func (c *Call) divertByPhone(number string, x Extension) error {
	self := Ref{Kind: DestinationExtension, ID: x.ID}
	return c.divertChecked(number, x.ID, func(d Decision) error {
		to := Ref{Kind: "number", ID: d.Number}
		if d.Kind == DecideInternal {
			to = Ref{Kind: d.Destination.Kind, ID: d.Destination.ID}
		}
		if to == self {
			return fmt.Errorf("%w: back to the extension itself", ErrTransferRefused)
		}
		if why := c.Forward(self, to); why != "" {
			return fmt.Errorf("%w: %s", ErrTransferRefused, why)
		}
		return nil
	})
}

// TakeRedirect deals with a device's redirect (SIP 302, its forward key)
// on a call that rings x alone; the application that rings x calls it
// for each of x's legs while nobody answered or declined (#282). It
// reports true when the call left for the number the device named, as
// x's divert would send it; false leaves the leg to end as the device's
// decline. Each redirect is dealt with once.
func (c *Call) TakeRedirect(leg *Leg, x Extension) bool {
	if leg == nil || leg.forward == "" || leg.redirectSeen {
		return false
	}
	leg.redirectSeen = true
	if leg.Device.Only != "" || x.EmergencyOnly || leg.Device.ExtensionID != x.ID || c.ringsSomebodyElse(x.ID) {
		// A device that was taken away, or whose person's account is disabled,
		// hands no call on, and nobody takes
		// the emergency service's call back from the others it rings
		return false
	}
	if err := c.divertByPhone(leg.forward, x); err != nil {
		c.Logger().Info("a device's redirect is taken as its decline", "extension", x.ID,
			"number", c.e.loggable(leg.forward), "err", err)
		return false
	}
	return true
}

// divertChecked is divert; check, when set, may refuse the resolved
// decision before anything changes.
func (c *Call) divertChecked(number, byExtensionID string, check func(Decision) error) error {
	if c.fromBlocked {
		return ErrFromBlocked
	}
	if !c.waiting() {
		return ErrNotWaiting
	}
	ctx, cancel := c.e.command()
	defer cancel()
	u, err := c.Directory().Extension(ctx, byExtensionID)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	routing, err := c.e.routing(ctx)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	d, err := Decide(ctx, c.Directory(), routing, u, Device{ExtensionID: u.ID}, number, false)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	// The destination resolves for a call someone else hands on (P147a);
	// a refused divert leaves the call as it was.
	was, taken := c.handedOn, false
	c.handedOn = true
	defer func() {
		if !taken {
			c.handedOn = was
		}
	}()
	var app Application
	switch d.Kind {
	case DecideInternal:
		if c.caller.Device.ExtensionID != "" && d.Destination.Kind == DestinationExtension && d.Destination.Extension.ID == c.caller.Device.ExtensionID {
			// Back to the caller itself.
			return ErrTransferRefused
		}
		app = c.e.cfg.Route(c, d.Destination)
	case DecideOutbound:
		app = newOutboundDial(d, false)
	}
	if app == nil {
		return ErrTransferRefused
	}
	if check != nil {
		if err := check(d); err != nil {
			return err
		}
	}
	c.closeSegment("diverted")
	c.state = CallRouting
	// Someone else chose where the call goes now (P147a)
	taken = true
	if d.Kind == DecideInternal {
		c.goesTo(d.Destination)
		if d.Destination.Kind == DestinationExtension {
			x := d.Destination.Extension
			c.rec.To = Party{ExtensionID: x.ID, Extension: x.Number, Name: x.Name, Number: d.Dialled}
		}
	}
	c.Logger().Info("diverted", "by", byExtensionID, "number", c.e.loggable(number), "kind", d.Kind)
	c.publish(LiveCallChanged)
	c.Enter(app)
	return nil
}

// DivertTo sends a waiting call straight to dest, such as the callee's own
// voicemail box ("Send to voicemail"). Emergency calls are never diverted.
func (e *Engine) DivertTo(ctx context.Context, callID string, dest Destination, byExtensionID string) error {
	out := make(chan error, 1)
	if !e.post(func() {
		c, ok := e.calls[callID]
		if !ok || c.ended {
			out <- ErrCallNotFound
			return
		}
		err := c.divertTo(dest, byExtensionID)
		e.saveDirty()
		out <- err
	}) {
		return ErrStopped
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-e.done:
		return ErrStopped
	}
}

func (c *Call) divertTo(dest Destination, byExtensionID string) error {
	if !c.waiting() {
		return ErrNotWaiting
	}
	var ownLegs []*Leg
	if byExtensionID != "" {
		for _, l := range c.legs {
			if !l.Gone && l.Role == RoleCallee && l.State != LegUp && l.Device.ExtensionID == byExtensionID {
				ownLegs = append(ownLegs, l)
			}
		}
		isDirect := c.app != nil && c.app.Name() == "ring_extension" &&
			((c.dest.Kind == DestinationExtension && c.dest.Extension.ID == byExtensionID) ||
				(len(ownLegs) > 0 && c.rec.To.ExtensionID == byExtensionID))
		if len(ownLegs) == 0 && !isDirect {
			return ErrNotParty
		}
		if c.app == nil || c.app.Name() != "ring_extension" {
			return ErrTransferRefused
		}
		if c.state != CallRinging {
			return ErrNotWaiting
		}
		if c.ringsSomebodyElse(byExtensionID) {
			// The emergency service may be calling back somebody else: they
			// decline for themselves and send nothing away
			return ErrTransferRefused
		}
	}
	// The destination resolves for a call someone else hands on (P147a)
	was := c.handedOn
	c.handedOn = true
	app := c.e.cfg.Route(c, dest)
	if app == nil {
		c.handedOn = was
		return ErrTransferRefused
	}
	if len(ownLegs) > 0 {
		DeclineElsewhere(c, ownLegs)
	}
	if byExtensionID != "" {
		c.DeclineWake(byExtensionID)
	}
	c.closeSegment("diverted")
	c.state = CallRouting
	c.goesTo(dest)
	c.Logger().Info("diverted", "by", byExtensionID, "dest_kind", dest.Kind)
	c.publish(LiveCallChanged)
	c.Enter(app)
	return nil
}

// DeclineRinging ends a waiting call on behalf of extensionID (after
// replying with a message). A direct call to extensionID ends as busy; a
// group or queue call ringing several extensions stops ringing extensionID's
// devices only.
func (e *Engine) DeclineRinging(ctx context.Context, callID, extensionID string) error {
	out := make(chan error, 1)
	if !e.post(func() {
		c, ok := e.calls[callID]
		if !ok || c.ended {
			out <- ErrCallNotFound
			return
		}
		err := c.declineRinging(extensionID)
		e.saveDirty()
		out <- err
	}) {
		return ErrStopped
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-e.done:
		return ErrStopped
	}
}

// HangUpRinging stops the devices of extensionID that ring for the call,
// and nothing else: the person the call rings for (after a transfer, or in
// a group or a queue) declines their part, and the call goes on as when
// they let it ring out. ErrNotParty when none of their devices rings.
func (e *Engine) HangUpRinging(ctx context.Context, callID, extensionID string, opts ...ControlOption) error {
	rule, out := controlRuleOf(opts), make(chan error, 1)
	if !e.post(func() {
		c, ok := e.calls[callID]
		if !ok || c.ended {
			out <- ErrCallNotFound
			return
		}
		var ringing []*Leg
		for _, l := range c.legs {
			if !l.Gone && l.Role == RoleCallee && l.State != LegUp && l.Device.ExtensionID == extensionID && rule.mine(l) {
				ringing = append(ringing, l)
			}
		}
		if len(ringing) == 0 {
			out <- ErrNotParty
			return
		}
		for _, l := range ringing {
			c.Hangup(l, asterisk.CauseRejected, LegRejected)
		}
		c.DeclineWake(extensionID)
		e.saveDirty()
		out <- nil
	}) {
		return ErrStopped
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-e.done:
		return ErrStopped
	}
}

func (c *Call) declineRinging(extensionID string) error {
	if !c.waiting() {
		return ErrNotWaiting
	}
	var ownLegs []*Leg
	for _, l := range c.legs {
		if !l.Gone && l.Role == RoleCallee && l.State != LegUp && l.Device.ExtensionID == extensionID {
			ownLegs = append(ownLegs, l)
		}
	}
	isDirect := c.app != nil && c.app.Name() == "ring_extension" &&
		((c.dest.Kind == DestinationExtension && c.dest.Extension.ID == extensionID) ||
			(len(ownLegs) > 0 && c.rec.To.ExtensionID == extensionID))
	if len(ownLegs) == 0 && !isDirect {
		return ErrNotParty
	}
	if isDirect && !c.ringsSomebodyElse(extensionID) {
		if len(ownLegs) > 0 {
			DeclineElsewhere(c, ownLegs)
		}
		c.DeclineWake(extensionID)
		c.End(OutcomeBusy, EndedByCallee, asterisk.CauseBusy)
		return nil
	}
	for _, l := range ownLegs {
		c.Hangup(l, asterisk.CauseAnsweredElsewhere, LegRejected)
	}
	c.DeclineWake(extensionID)
	return nil
}
