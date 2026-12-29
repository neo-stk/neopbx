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
// follows it: a leg is gone, the bridge goes after the hang-ups, a call to the same phone or on
// the same full line is placed (afterHangup, awaitPlace).

// moment is how long a step of the loop waits for such answers, all together. While an older
// request is without its answer for that long, no step waits at all: Asterisk stands still, and
// a hundred calls that end then would each take another moment.
const moment = 250 * time.Millisecond

// standsStill reports whether a request of soon has been out for longer than a moment.
func (e *Engine) standsStill() bool {
	for _, began := range e.soonOut {
		if time.Since(began) >= moment {
			return true
		}
	}
	return false
}

// soon asks Asterisk beside the loop and runs done in it with the answer: at once when it comes
// in a moment, else later (late). It reports whether done has run.
func (e *Engine) soon(ask func(ctx context.Context, p asterisk.Port) error, done func(err error, late bool)) bool {
	e.stopsOut.Add(1)
	port, parent, timeout := e.port, e.runCtx, e.cfg.CommandTimeout
	answer, began := make(chan error, 1), time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		answer <- ask(ctx, port)
	}()
	if left := moment - e.stepWaited; left > 0 && !e.standsStill() {
		wait := time.NewTimer(left)
		select {
		case err := <-answer:
			wait.Stop()
			e.stepWaited += time.Since(began)
			e.stopsOut.Add(-1)
			done(err, false)
			return true
		case <-wait.C:
			e.stepWaited = moment // the rest of the step does not wait
		}
	}
	if e.soonOut == nil {
		e.soonOut = map[chan error]time.Time{}
	}
	e.soonOut[answer] = began
	go func() {
		err := <-answer
		if !e.post(func() {
			defer e.stopsOut.Add(-1)
			delete(e.soonOut, answer)
			done(err, true)
		}) {
			e.stopsOut.Add(-1)
		}
	}()
	return false
}

// hangupSoon hangs up a leg of a call that ends.
func (c *Call) hangupSoon(l *Leg, cause asterisk.Cause) {
	id := l.Channel
	if !c.e.soon(func(ctx context.Context, p asterisk.Port) error { return p.Hangup(ctx, id, cause) }, func(err error, late bool) {
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			c.Logger().Warn("Asterisk command failed", "op", "hang up", "err", err)
		}
		c.hungUp(l, cause, err)
		if late {
			l.hangsUp = false
			l.busyChanged()
			l.runAfterHangup()
			c.hangups--
			c.cleanedUp()
		}
	}) {
		l.hangsUp = true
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
	if !l.onTrunk || l.call == nil || l.call.e == nil {
		return
	}
	// Whoever waits for a place on a line looks again, in their order
	fns, l.call.e.placeWaits = l.call.e.placeWaits, nil
	for _, fn := range fns {
		fn()
	}
}

// holds reports whether a leg of an ended call still takes its phone or its place on a line:
// the first hang-up is out. When that got no answer the leg does not count while it is tried
// again.
func (l *Leg) holds() bool { return l.hangsUp && !l.Gone && l.call.retries == 0 }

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

// forHelp reports whether the dial of a device waits for nothing: the call is an emergency call
// or becomes one once the device answers, or it may be the emergency service calling back.
func (c *Call) forHelp(dev Device) bool {
	if c.rec.Emergency || c.MayBeCallBack() {
		return true
	}
	click, ok := c.app.(*clickToCall)
	r := c.e.lastRouting()
	if !ok || r == nil || r.Plan == nil {
		return false
	}
	_, emergency := r.EmergencyNumber(click.req.Number, c.rec.DepartmentID, dev)
	return emergency
}

// lineHangsUp reports whether a line has no place now and gets one once a hang-up that is out is
// answered: the provider counts that ended call still, and refuses another. Legs that wait for
// their place do not count, nor does but.
func (e *Engine) lineHangsUp(trunkID string, limit int, but *Leg) bool {
	n, out := 0, false
	for _, l := range e.legs {
		switch {
		case l == but || l.awaitsPlace || !l.onTrunk || l.Trunk != trunkID:
		case l.holds():
			out = true
			n++
		case l.counts(trunkID):
			n++
		}
	}
	return out && limit > 0 && n >= limit
}

// awaitPlace has a leg wait for its place on the line, if that is still a hang-up away, and
// reports whether it does. The other calls go on meanwhile. No emergency call waits: it has no
// limit.
func (c *Call) awaitPlace(l *Leg, limit int, req asterisk.OriginateRequest) bool {
	if l.emergency || c.rec.Emergency || !c.e.lineHangsUp(l.Trunk, limit, l) {
		return false
	}
	c.held++
	l.unmade, l.awaitsPlace = true, true
	c.takePlace(l, limit, req)
	return true
}

// takePlace dials a leg that waited for its place once the line has one.
func (c *Call) takePlace(l *Leg, limit int, req asterisk.OriginateRequest) {
	if !c.ended && !l.Gone && c.e.lineHangsUp(l.Trunk, limit, l) {
		c.e.placeWaits = append(c.e.placeWaits, func() { c.takePlace(l, limit, req) })
		return
	}
	l.awaitsPlace = false
	if l.word != nil {
		// The provider's time to say something begins now
		c.e.cancel(l.word)
		c.LeaveSilent(l, l.rest)
	}
	c.tryDial(l, req, c.e.now().Add(dialAgainFor))
}

// afterDial is After for a time that begins with the dial of a leg.
func (c *Call) afterDial(l *Leg, name string, d time.Duration) {
	if l.awaitsPlace {
		c.AfterDials(name, d)
		return
	}
	c.After(name, d)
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
		c.e.stepWaited = moment // the loop does not wait again for this call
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
