package engine

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// The end of a call beside the loop (#3221). What ends a call goes to Asterisk outside the
// loop, and the loop waits a moment for the answer. A healthy Asterisk answers within that, and
// all is as if the loop had asked: the record, the order, and who is free by the next step.
// Without an answer the loop goes on with the other calls, and what depends on the answer
// follows it: a leg is gone, the bridge goes after the hang-ups, a call to the same phone is
// placed (afterHangup).

// moment is how long a step of the loop waits for such answers, all together.
const moment = 250 * time.Millisecond

// soon asks Asterisk beside the loop and runs done in it with the answer: at once when it comes
// in a moment, else later (late). It reports whether done has run. After a step that waited
// in vain nothing else of that step waits (hurried).
func (e *Engine) soon(ask func(ctx context.Context, p asterisk.Port) error, done func(err error, late bool)) bool {
	e.stopsOut.Add(1)
	port, parent, timeout := e.port, e.runCtx, e.cfg.CommandTimeout
	answer := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		answer <- ask(ctx, port)
	}()
	if !e.hurried {
		wait := time.NewTimer(moment)
		select {
		case err := <-answer:
			wait.Stop()
			e.stopsOut.Add(-1)
			done(err, false)
			return true
		case <-wait.C:
			e.hurried = true
		}
	}
	go func() {
		err := <-answer
		if !e.post(func() {
			defer e.stopsOut.Add(-1)
			done(err, true)
		}) {
			e.stopsOut.Add(-1)
		}
	}()
	return false
}

// hangupSoon hangs up a leg of a call that ends.
func (c *Call) hangupSoon(l *Leg, cause asterisk.Cause) {
	id, over := l.Channel, make(chan struct{})
	if !c.e.soon(func(ctx context.Context, p asterisk.Port) error {
		defer close(over)
		return p.Hangup(ctx, id, cause)
	}, func(err error, late bool) {
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			c.Logger().Warn("Asterisk command failed", "op", "hang up", "err", err)
		}
		c.hungUp(l, cause, err)
		if late {
			l.hangsUp = nil
			l.busyChanged()
			l.runAfterHangup()
			c.hangups--
			c.cleanedUp()
		}
	}) {
		l.hangsUp = over
		c.hangups++
	}
}

// runAfterHangup goes on with what waited for the leg's channel to be gone.
func (l *Leg) runAfterHangup() {
	fns := l.afterHangup
	l.afterHangup = nil
	for _, fn := range fns {
		fn()
	}
}

// holds reports whether a leg of an ended call still takes its phone or its place on a line:
// the first hang-up is out. When that got no answer the leg does not count while it is tried
// again.
func (l *Leg) holds() bool { return l.hangsUp != nil && !l.Gone && l.call.retries == 0 }

// hangsUpOn is a leg of a device whose call is over and whose hang-up is out, nil for none: a
// call to the device would find it with the old one still up.
func (e *Engine) hangsUpOn(deviceID string) *Leg {
	if deviceID == "" {
		return nil
	}
	for _, l := range e.legs {
		if l.holds() && l.Device.ID == deviceID {
			return l
		}
	}
	return nil
}

// awaitLine waits for the hang-ups that are out on a line, when it would have no place without
// them: the provider counts those calls still. No emergency call comes here.
func (e *Engine) awaitLine(trunkID string, limit int, except *Call) {
	var out []*Leg
	for _, l := range e.legs {
		if l.holds() && l.onTrunk && l.Trunk == trunkID {
			out = append(out, l)
		}
	}
	for _, l := range out {
		if limit > 0 && e.trunkCallsExcept(trunkID, "", except)+len(out) >= limit {
			<-l.hangsUp // the request has the command timeout
		}
	}
}

// cleanupOut reports whether answers to the clean-up of an ended call are still to come.
func (c *Call) cleanupOut() bool { return c.hangups > 0 || c.bridgesOut > 0 }

// cleanupBridges destroys the bridges of an ended call, once its legs were hung up.
func (c *Call) cleanupBridges() {
	c.bridgesDue = false
	destroy := func(op string, id asterisk.BridgeID, gone func(err error)) {
		if !c.e.soon(func(ctx context.Context, p asterisk.Port) error { return p.DestroyBridge(ctx, id) }, func(err error, late bool) {
			if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
				c.Logger().Warn("Asterisk command failed", "op", op, "err", err)
			} else {
				gone(err)
			}
			if late {
				c.bridgesOut--
				c.cleanedUp()
			}
		}) {
			c.bridgesOut++
		}
	}
	gone := func(error) {
		if c.bridgeAlive = false; c.bridgeAsked {
			c.bridgeAsked = false
			c.e.lateBridge(asterisk.BridgeID(c.ID))
		}
	}
	if c.bridgeAlive {
		destroy("destroy bridge", c.bridge, gone)
	} else {
		gone(nil)
	}
	if c.holdBridgeAlive {
		destroy("destroy holding bridge", c.holdBridge, c.holdReleased)
	}
}

// cleanedUp goes on with the end of a call as the answers to its clean-up come in: with the
// bridges after the last hang-up, and with another try when something is left.
func (c *Call) cleanedUp() {
	if !c.ended || c.cleanupOut() {
		return
	}
	if c.bridgesDue {
		c.e.hurried = true
		if c.cleanupBridges(); c.cleanupOut() {
			return
		}
	}
	if c.dirty {
		c.save()
	}
	c.e.maybeRemove(c)
	if _, ok := c.e.calls[c.ID]; !ok || !c.unclean() {
		return
	}
	if c.retries >= cleanupTries {
		c.Logger().Warn("could not clean up an ended call; leaving it to the orphan check")
		c.e.forgetCall(c)
		c.e.findOrphans()
		return
	}
	c.retryCleanup()
}
