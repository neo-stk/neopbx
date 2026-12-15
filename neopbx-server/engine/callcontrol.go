package engine

import "context"

// The call control requests of the API: hold, resume, transfer, join and
// merge. Each names the call and the extension whose part in it acts; the
// API checks who may ask for which extension.

// Hold puts a live call on hold for an extension's party: the other party
// hears music on hold and the extension's device hears nothing until
// Resume.
func (e *Engine) Hold(ctx context.Context, callID, extensionID string) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error { return c.hold(l) })
}

// Resume takes a call off the hold Hold put it on.
func (e *Engine) Resume(ctx context.Context, callID, extensionID string) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error { return c.resume(l) })
}

// Transfer hands the other party of an extension's call to number (a
// blind transfer). The number is resolved like one the extension dials.
func (e *Engine) Transfer(ctx context.Context, callID, extensionID, number string) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error { return c.blindTransfer(l, number, false) })
}

// JoinCalls connects the other parties of two calls of an extension with
// each other and takes the extension out of both (an attended transfer).
func (e *Engine) JoinCalls(ctx context.Context, callID, otherID, extensionID string) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		y, err := e.partyLeg(otherID, extensionID)
		if err != nil {
			return err
		}
		return e.join(l, y, false, false)
	})
}

// Merge makes a conference of three from two calls of an extension: the
// other party of the second call joins the first call, and the second
// call ends.
func (e *Engine) Merge(ctx context.Context, callID, otherID, extensionID string) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		y, err := e.partyLeg(otherID, extensionID)
		if err != nil {
			return err
		}
		return e.join(l, y, false, true)
	})
}

// partyLeg finds the extension's leg among a call's parties, or its leg
// that placed a call that still rings.
func (e *Engine) partyLeg(callID, extensionID string) (*Leg, error) {
	c, ok := e.calls[callID]
	if !ok || c.ended {
		return nil, ErrCallNotFound
	}
	for _, l := range c.parties {
		if !l.Gone && extensionID != "" && l.Device.ExtensionID == extensionID {
			return l, nil
		}
	}
	if c.state != CallTalking && c.caller != nil && !c.caller.Gone && extensionID != "" && c.caller.Device.ExtensionID == extensionID {
		return c.caller, nil
	}
	if c.state != CallTalking {
		return nil, ErrNotAnswered
	}
	return nil, ErrNotParty
}

// control runs a request on the extension's leg of a call in the loop.
func (e *Engine) control(ctx context.Context, callID, extensionID string, fn func(c *Call, l *Leg) error) error {
	out := make(chan error, 1)
	if !e.post(func() {
		// A change of parties may wait for a recording to stop; it then
		// runs again, from the lookup of the call on (guarded), unless
		// the request ended meanwhile.
		e.guarded(ctx, func() error {
			if c, ok := e.calls[callID]; ok && !c.ended && c.fax {
				// A fax is only ended, never held or handed on.
				return ErrFaxCall
			}
			l, err := e.partyLeg(callID, extensionID)
			if err != nil {
				return err
			}
			return fn(l.call, l)
		}, func(err error) {
			e.saveDirty()
			out <- err
		})
	}) {
		return ErrStopped
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		// The request ended: a round still to come carries nothing out
		// (guarded). One the loop ran meanwhile has its answer in out.
		return e.settleAfter(ctx, out)
	case <-e.done:
		return ErrStopped
	}
}

// settleAfter answers a request whose context ended while it waited for
// the loop: once the loop has handled everything before, the answer it
// gave stands; without one, ctx's error, and nothing more is carried out
// for the request.
func (e *Engine) settleAfter(ctx context.Context, out chan error) error {
	synced := make(chan struct{})
	if e.post(func() { close(synced) }) {
		select {
		case <-synced:
		case <-e.done:
			return ErrStopped
		}
	}
	select {
	case err := <-out:
		return err
	default:
		return ctx.Err()
	}
}
