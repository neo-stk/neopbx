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
	if c.ended || c.rec.Emergency || c.precall || c.caller == nil || c.caller.Gone {
		return false
	}
	return c.state == CallRinging || (c.state == CallRouting && c.app != nil)
}

// Divert sends a call that waits to be answered (it rings, or waits in a
// queue) to number, as the receptionist's switchboard does: the number is
// resolved like one byExtensionID dials, with its rights, and the call
// leaves where it waited. A divert to the receptionist's own number is
// how the switchboard picks a call up. Emergency calls are never
// diverted.
func (e *Engine) Divert(ctx context.Context, callID, number, byExtensionID string) error {
	out := make(chan error, 1)
	if !e.post(func() {
		c, ok := e.calls[callID]
		if !ok || c.ended {
			out <- ErrCallNotFound
			return
		}
		err := c.divert(number, byExtensionID)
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
	c.closeSegment("diverted")
	c.state = CallRouting
	// Someone else chose where the call goes now (P147a)
	taken = true
	if d.Kind == DecideInternal {
		c.dest = d.Destination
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
	c.dest = dest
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
func (e *Engine) HangUpRinging(ctx context.Context, callID, extensionID string) error {
	out := make(chan error, 1)
	if !e.post(func() {
		c, ok := e.calls[callID]
		if !ok || c.ended {
			out <- ErrCallNotFound
			return
		}
		var ringing []*Leg
		for _, l := range c.legs {
			if !l.Gone && l.Role == RoleCallee && l.State != LegUp && l.Device.ExtensionID == extensionID {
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
	if isDirect {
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
