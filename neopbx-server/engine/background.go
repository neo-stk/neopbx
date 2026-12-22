package engine

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Background runs work outside the engine's loop, so an application can
// wait for the database or a file without holding up every other call,
// and then runs done in the loop with work's error. done does not run when
// the call ended in the meantime. work gets a context that ends when the
// engine stops or after timeout; it must not touch the call.
//
// Voicemail uses it to check a PIN, read a box's messages and save a
// recording.
func (c *Call) Background(timeout time.Duration, work func(ctx context.Context) error, done func(c *Call, err error)) {
	c.BackgroundSettled(timeout, work, done, nil)
}

// BackgroundSettled is Background with settled, which runs in the loop
// right after done, or in its place when the call has ended, so a caller
// that counts its work knows the result was handled. It also runs when
// the engine stopped before the result came back.
func (c *Call) BackgroundSettled(timeout time.Duration, work func(ctx context.Context) error, done func(c *Call, err error), settled func()) {
	e := c.e
	parent := e.runCtx
	go func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		err := work(ctx)
		cancel()
		posted := e.post(func() {
			if settled != nil {
				defer settled()
			}
			if c.ended {
				return
			}
			done(c, err)
			if !c.ended && c.dirty {
				c.save()
			}
		})
		if !posted && settled != nil {
			settled()
		}
	}()
}

// DialAs places the call to number as extension from dials it from dev:
// Decide with the extension's barring, block lists, refused ranges and
// outbound rules, then the destination or the trunks, as for a number
// dialled on a phone. The current application leaves when the call moves
// on. Voicemail calls a message's caller back with it.
func (c *Call) DialAs(dev Device, from Extension, number string) {
	if c.ended {
		return
	}
	// The call back from a voicemail menu is the person's own call, also
	// when the call reached the menu by a transfer or a forward: their
	// setting for the number applies (P161a (4)).
	c.personal = true
	c.e.routeNumber(c, dev, from, number, false)
}

// NumberReading is what a number is before anyone dials it with DialAs.
type NumberReading struct {
	Emergency, HelpLine bool
}

// ReadNumber reads a number as DialAs would for the extension at dev: as
// dialled, after an outside line's prefix and as a rule rewrites it. A help
// line of any country the server has departments in counts. It reports false
// when there is no data to read it with; the failsafe would then take the
// call, emergency numbers included.
func (c *Call) ReadNumber(dev Device, from Extension, number string) (NumberReading, bool) {
	ctx, cancel := c.e.command()
	defer cancel()
	r, err := c.e.routing(ctx)
	if err != nil || r == nil || r.Plan == nil {
		return NumberReading{}, false
	}
	if _, ok := r.EmergencyNumber(number, from.DepartmentID, dev); ok {
		return NumberReading{Emergency: true}, true
	}
	d, err := Decide(ctx, c.e.cfg.Directory, r, from, dev, number, false)
	if err != nil {
		return NumberReading{}, false
	}
	help := d.HelpLine || c.e.isHelpLine(number, dev) || r.helpLineAhead(d.Dialled, dev, from.DepartmentID)
	for _, p := range r.plansInUse() {
		for _, n := range []string{number, d.Number} {
			if _, ok := p.HelpLine(n); ok && n != "" {
				help = true
			}
		}
	}
	return NumberReading{Emergency: d.Kind == DecideEmergency, HelpLine: help}, true
}

// StartSegment opens a segment of the call record of kind for an
// extension ("voicemail" for the box of extensionID), closing the one
// that is open.
func (c *Call) StartSegment(kind, extensionID string) {
	c.openSegment(kind, extensionID, "")
	c.dirty = true
}

// EndSegment closes the open segment with result.
func (c *Call) EndSegment(result string) {
	c.closeSegment(result)
	c.dirty = true
}

// LeaveBridge takes a leg out of the call's bridge, so an application can
// play to it and record it alone: voicemail after a blind transfer, whose
// waiting party sits in the bridge with music on hold. A leg that is in no
// bridge is left as it is.
func (c *Call) LeaveBridge(l *Leg) error {
	if l == nil || l.bridge == "" || l.Gone {
		return nil
	}
	bridge, ch := l.bridge, l.Channel
	err := c.Do("remove from bridge", func(ctx context.Context, p asterisk.Port) error {
		if err := p.StopBridgeMOH(ctx, bridge); err != nil && !errors.Is(err, asterisk.ErrNotFound) && !errors.Is(err, asterisk.ErrInvalidState) {
			c.Logger().Debug("bridge music did not stop", "err", err)
		}
		return p.RemoveFromBridge(ctx, bridge, ch)
	})
	if err == nil || errors.Is(err, asterisk.ErrNotFound) || errors.Is(err, asterisk.ErrInvalidState) {
		l.bridge = ""
		return nil
	}
	return err
}
