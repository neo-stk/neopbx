package engine

import (
	"context"
	"errors"
	"slices"
)

// The call control requests of the API: hold, resume, transfer, join and
// merge. Each names the call and the extension whose part in it acts; the
// API checks who may ask for which extension.

// ErrEmergencyCall refuses a request on an emergency call: nobody but the
// people on it holds, transfers, merges, parks or ends it or sends tones
// into it (ForAnother), and nobody is added to it.
var ErrEmergencyCall = errors.New("engine: not possible for an emergency call")

// ControlOption says more about who asks for a call control request.
type ControlOption func(*controlRule)

type controlRule struct {
	another bool
	// asker is the extension of whoever asks and askerMobile their mobile
	// number, set when they may not listen in on the call (NotListening).
	asker, askerMobile string
	// person, when set, is who asks for themselves (As).
	person *Person
}

// ErrMayNotListen refuses to put someone on a colleague's call who may not
// listen in on it (#2671).
var ErrMayNotListen = errors.New("engine: whoever asks may not listen in on this call")

// ForAnother says that the request comes from someone who acts for the
// extension, not from its own person. An emergency call refuses it with
// ErrEmergencyCall: whoever is on the line with the emergency service
// keeps it. A call to a help line refuses it with
// ErrNotPossibleForThisCall, except to end it: a transfer or a merge would
// put someone else on the line, who may not listen in either (decision P86).
func ForAnother() ControlOption { return func(r *controlRule) { r.another = true } }

// NotListening says that whoever acts for the extension may not listen in on
// its call. They then cannot put themselves on it, by adding their own
// extension, mobile number or direct number, or by merging it with a call they are on:
// ErrMayNotListen.
func NotListening(extensionID, mobile string) ControlOption {
	return func(r *controlRule) { r.asker, r.askerMobile = extensionID, mobile }
}

// isAsker reports whether adding d would put whoever asks on the call.
func (r controlRule) isAsker(routing *Routing, d Decision) bool {
	switch {
	case d.Kind == DecideInternal:
		return r.asker != "" && d.Destination.Extension.ID == r.asker
	case d.Kind != DecideOutbound || r.asker == "" || routing == nil || routing.Plan == nil:
		return false
	case routing.DIDs[d.Number].Destination == Ref{Kind: DestinationExtension, ID: r.asker}:
		return true
	case r.askerMobile == "":
		return false
	}
	mobile, err := routing.Plan.Dialled(r.askerMobile, routing.AreaCode)
	return err == nil && mobile == d.Number
}

func controlRuleOf(opts []ControlOption) controlRule {
	var r controlRule
	for _, o := range opts {
		o(&r)
	}
	return r
}

// refuse says why the rule keeps the request off the call, nil when it
// does not.
func (r controlRule) refuse(c *Call) error {
	switch {
	case !r.another || c == nil || c.ended:
		return nil
	case c.rec.Emergency:
		return ErrEmergencyCall
	case c.helpLine:
		return ErrNotPossibleForThisCall
	}
	return nil
}

// Hold puts a live call on hold for an extension's party: the other party
// hears music on hold and the extension's device hears nothing until
// Resume.
func (e *Engine) Hold(ctx context.Context, callID, extensionID string, opts ...ControlOption) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error { return c.hold(l) }, opts...)
}

// Resume takes a call off the hold Hold put it on.
func (e *Engine) Resume(ctx context.Context, callID, extensionID string, opts ...ControlOption) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error { return c.resume(l) }, opts...)
}

// Transfer hands the other party of an extension's call to number (a
// blind transfer). The number is resolved like one the extension dials.
func (e *Engine) Transfer(ctx context.Context, callID, extensionID, number string, opts ...ControlOption) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		return c.steer(opts, func() error { return c.blindTransfer(l, number, false) })
	}, opts...)
}

// JoinCalls connects the other parties of two calls of an extension with
// each other and takes the extension out of both (an attended transfer).
func (e *Engine) JoinCalls(ctx context.Context, callID, otherID, extensionID string, opts ...ControlOption) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		if err := controlRuleOf(opts).refuse(e.calls[otherID]); err != nil {
			return err
		}
		y, err := e.partyLeg(otherID, extensionID, controlRuleOf(opts))
		if err != nil {
			return err
		}
		return c.steer(opts, func() error { return e.join(l, y, false, false) })
	}, opts...)
}

// Merge makes a conference of three from two calls of an extension: the
// other party of the second call joins the first call, and the second
// call ends.
func (e *Engine) Merge(ctx context.Context, callID, otherID, extensionID string, opts ...ControlOption) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		if err := controlRuleOf(opts).refuse(e.calls[otherID]); err != nil {
			return err
		}
		y, err := e.partyLeg(otherID, extensionID, controlRuleOf(opts))
		if err != nil {
			return err
		}
		if asker := controlRuleOf(opts).asker; asker != "" {
			on := func(p *Leg) bool { return !p.Gone && p.Device.ExtensionID == asker }
			if slices.ContainsFunc(c.parties, on) || slices.ContainsFunc(y.call.parties, on) {
				return ErrMayNotListen
			}
		}
		return c.steer(opts, func() error { return e.join(l, y, false, true) })
	}, opts...)
}

// partyLeg finds the extension's leg among a call's parties, or its leg
// that placed a call that still rings, as far as rule lets the request act
// on it.
func (e *Engine) partyLeg(callID, extensionID string, rule controlRule) (*Leg, error) {
	c, ok := e.calls[callID]
	if !ok || c.ended {
		return nil, ErrCallNotFound
	}
	if c.consult != nil {
		// The keys alone say how a transfer with the code goes on
		return nil, ErrAddInProgress
	}
	for _, l := range c.parties {
		if !l.Gone && extensionID != "" && l.Device.ExtensionID == extensionID && rule.mine(l) {
			return l, nil
		}
	}
	if c.state != CallTalking && c.caller != nil && !c.caller.Gone && extensionID != "" && c.caller.Device.ExtensionID == extensionID && rule.mine(c.caller) {
		return c.caller, nil
	}
	if c.state != CallTalking {
		return nil, ErrNotAnswered
	}
	return nil, ErrNotParty
}

// control runs a request on the extension's leg of a call in the loop.
func (e *Engine) control(ctx context.Context, callID, extensionID string, fn func(c *Call, l *Leg) error, opts ...ControlOption) error {
	rule := controlRuleOf(opts)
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
			if err := rule.refuse(e.calls[callID]); err != nil {
				return err
			}
			l, err := e.partyLeg(callID, extensionID, rule)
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
