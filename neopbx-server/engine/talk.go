package engine

import (
	"errors"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Talk is the answered call: its parties in the call's bridge, two of
// them or three in a conference of three. When a party hangs up and fewer
// than two are left, the call ends.
type Talk struct {
	// Callee is the party that answered when the call entered Talk.
	Callee *Leg
}

// Name returns "talk".
func (t *Talk) Name() string { return "talk" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (t *Talk) KeepsBridgeMusic() bool { return true }

// Enter does nothing; Call.Connect has bridged the two legs.
func (t *Talk) Enter(c *Call) {}

// Event ends the call when a party hangs up and only one is left, unless
// the answering party left and the call names where the caller goes on
// (ValueAfterCall). In a conference of three the other two go on talking.
func (t *Talk) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg == nil || !leg.Gone || !c.isParty(leg) {
		return
	}
	if m := c.move; m != nil && m.from == leg && (m.awaiting || m.back) {
		// The person moves the call and hung up the old device while the
		// move waits for a recording to stop, or the page that had the call
		// went and the next one takes it: the move takes over
		return
	}
	c.dropParty(leg)
	if len(c.parties) >= 2 {
		if leg == c.caller {
			c.caller = c.parties[0]
		}
		if leg == c.builder {
			// The one who made the call of three left: the other two stay
			// connected only as a transfer of theirs would leave them
			// (the call's companions, such as a recording without
			// consent for the two, may refuse; #283)
			c.builder = nil
			if err := c.beforePartyChange(c.rec.Emergency); err != nil && !errors.Is(err, errStopPending) {
				c.closeSegment("transfer_refused")
				c.Logger().Info("the other two of a call of three are not left connected", "err", err)
				c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
				return
			}
		}
		if leg == c.holder {
			c.holder = nil
			c.holdChanged()
		} else if c.holder != nil && len(c.parties) == 2 {
			// The one who stepped out of a call of three holds a call of
			// two now: the other hears the music
			c.startBridgeMOH()
		}
		if slices.ContainsFunc(c.parties, func(l *Leg) bool { return l.exposed }) {
			// Asterisk told the two who are left who the other is when the
			// third went, also a caller who hides their number (Call.hide)
			c.showEachOther()
		}
		c.closeSegment("left")
		c.openTalk()
		c.partiesChanged()
		c.publish(LiveCallChanged)
		return
	}
	if c.lineCut(leg, ev) {
		return
	}
	if leg != c.caller && c.caller != nil && !c.caller.Gone {
		// The other side hung up first: a call that asked to go on after
		// the call goes there with the caller, once (ValueAfterCall).
		if ref, ok := c.Value(ValueAfterCall).(Ref); ok && !ref.IsZero() {
			c.SetValue(ValueAfterCall, nil)
			c.closeSegment("left")
			c.stopBridgeMOH()
			c.holder = nil
			c.notifyCompanions()
			if c.ended {
				// A companion ended the call: nothing goes on, and its
				// record keeps whom it was for
				return
			}
			c.publish(LiveCallChanged)
			c.sendTo(ref)
			return
		}
	}
	by := EndedByCallee
	if leg == c.caller {
		by = EndedByCaller
	}
	c.End(OutcomeAnswered, by, asterisk.CauseNormal)
}

// Timer does nothing.
func (t *Talk) Timer(c *Call, name string) {}

// Leave does nothing; End hangs up both sides.
func (t *Talk) Leave(c *Call) {}

// isParty reports whether a leg talks in the call.
func (c *Call) isParty(l *Leg) bool {
	for _, p := range c.parties {
		if p == l {
			return true
		}
	}
	return false
}

// dropParty takes a leg out of the call's parties.
func (c *Call) dropParty(l *Leg) {
	for i, p := range c.parties {
		if p == l {
			c.parties = append(c.parties[:i:i], c.parties[i+1:]...)
			return
		}
	}
}

// other returns the one party that is not l in a call of two, or nil.
func (c *Call) other(l *Leg) *Leg {
	if len(c.parties) != 2 {
		return nil
	}
	for _, p := range c.parties {
		if p != l {
			return p
		}
	}
	return nil
}
