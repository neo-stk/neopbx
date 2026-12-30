package engine

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A web page that is loaded anew loses the calls it had: the sound and the keys
// of a call live in the page (#3579). The leg of such a call is still up in
// Asterisk with nobody behind it. The page that comes after it asks for the call
// back (MoveRequest.Back): a move to the device the call is on already. It rings
// the device as a new leg, which takes the lost one's place.
//
// Until then the others hear that they are on hold. An emergency call is never
// put on hold, and never ended here: it stays as it is until it is taken back or
// Asterisk hears nothing from the lost leg for too long. A call that may be the
// emergency service calling back counts as one.

const (
	// comeBackFor is how long a call waits for its person after their page went:
	// then it ends, as if they had hung up.
	comeBackFor = time.Minute
	// comeBackRing is how long the page may take to answer.
	comeBackRing = 30 * time.Second
	// comeBackQuiet: a page that is quick is back before the others hear music.
	comeBackQuiet = 2 * time.Second
)

// urgent reports whether nothing may be done to the call for a page that went.
func (c *Call) urgent() bool { return c.rec.Emergency || c.MayBeCallBack() }

// HoldLost puts the calls a device is in on hold, as its page went with them and
// may come back, and returns how many. A call nobody comes back to ends after
// comeBackFor.
func (e *Engine) HoldLost(ctx context.Context, deviceID string) (int, error) {
	return inLoop(ctx, e, func() (int, error) {
		n := 0
		for _, c := range append([]*Call(nil), e.order...) {
			if c.ended || c.state != CallTalking {
				continue
			}
			for _, l := range c.parties {
				if !l.Gone && deviceID != "" && l.Device.ID == deviceID {
					if c.loseLeg(l) {
						n++
					}
					break
				}
			}
			c.saveIfDirty()
		}
		return n, nil
	})
}

// loseLeg notes that nobody is behind a leg any more.
func (c *Call) loseLeg(l *Leg) bool {
	if c.urgent() || c.lost == l {
		return false
	}
	c.lost = l
	c.holdLost(l)
	c.cancelTimer(&c.lostEnd)
	c.lostEnd = c.e.after(comeBackFor, func() {
		c.lostEnd = nil
		if c.ended || c.lost != l || l.Gone || c.move != nil && c.move.back || c.urgent() {
			return
		}
		c.endLost(l)
	})
	return true
}

// holdLost lets the others hear music, unless they do already: the phone of the
// lost leg had them on hold. A conference room goes on without it.
func (c *Call) holdLost(l *Leg) {
	if _, talks := c.app.(*Talk); !talks || c.holdingLeg() != nil {
		return
	}
	if err := c.hold(l); err != nil {
		c.Logger().Info("a call whose page went is not on hold", "err", err)
	}
	c.dirty = true
}

// endLost hangs a lost leg up as its phone would have: the events of Asterisk end
// the call for the others.
func (c *Call) endLost(l *Leg) {
	c.Logger().Info("nobody came back to a call after its page went", "device", l.Device.ID)
	c.Do("hang up", func(ctx context.Context, p asterisk.Port) error {
		return p.Hangup(ctx, l.Channel, asterisk.CauseNormal)
	})
}

// comeBack begins the way back: an earlier try of the same device, whose page
// went as well, gives way.
func (c *Call) comeBack(x *Leg) {
	if m := c.move; m != nil && m.back && m.from == x {
		if m.leg != nil && !m.leg.Gone {
			c.Hangup(m.leg, asterisk.CauseNormal, LegCancelled)
		}
		c.cancelMoveTimers(m)
		c.move = nil
	}
}

// comingBack holds the call once the page takes longer than a moment.
func (c *Call) comingBack(m *moving) {
	m.quiet = c.e.after(comeBackQuiet, func() {
		m.quiet = nil
		if c.move == m && !c.ended && !m.from.Gone {
			c.loseLeg(m.from)
			c.saveIfDirty()
		}
	})
}

// cameBack ends the hold for a lost leg as another one takes its place.
func (c *Call) cameBack(x *Leg) {
	c.lost = nil
	c.cancelTimer(&c.lostEnd)
	if c.holder == x {
		c.stopBridgeMOH()
		c.holder = nil
		c.holdChanged()
	}
}

// notBack follows a page that did not take its call back after it asked for it.
// One that said nothing, or whose person declined, ends the call. One that could
// not answer, as without a microphone, may ask again for comeBackFor. An
// emergency call stays in any case.
func (c *Call) notBack(m *moving) {
	switch {
	case c.ended:
	case m.from.Gone:
		c.endIfMoveLeftNobody(m)
	case c.urgent():
	case m.leg != nil && m.leg.Result == LegRejected, c.e.now().Sub(m.started) >= comeBackRing:
		c.endLost(m.from)
	case c.lostEnd == nil:
		c.lost = nil
		c.loseLeg(m.from)
	}
}
