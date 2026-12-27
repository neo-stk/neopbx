package engine

import (
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Calls from a blocked address (#3205, docs/security.md). Asterisk lets a
// call through from there when it dials an emergency number of any country
// and company of the server. Whether it is one for the device that calls is
// decided here: with sites in two countries, one's emergency number may be the
// other's extension.

// BlockedCall is an emergency call from a blocked address.
type BlockedCall struct {
	CallID string
	// Address is where the call came from.
	Address string
	// Extension is the caller's number, Number the emergency number.
	Extension, Number string
}

// ErrFromBlocked refuses what would take a call from a blocked address
// anywhere but to its emergency number.
var ErrFromBlocked = ErrEmergencyCall

// mayPlaceFromBlocked reports whether the call of dev may go on although it
// came from the blocked address, or from one nobody knows (""): only one to an
// emergency number of the device does. It ends any other.
func (c *Call) mayPlaceFromBlocked(address string, dev Device, from Extension, dialled string) bool {
	e := c.e
	c.fromBlocked = true
	if address != "" {
		c.Trace(TraceBlockedAddress, Ref{Kind: TargetAddress, ID: address}, "")
	}
	ctx, cancel := e.command()
	r, err := e.routing(ctx)
	cancel()
	if err != nil {
		// The failsafe passes emergency numbers and nothing else
		c.toFailsafe(dialled, err)
		return false
	}
	number, ok := r.EmergencyNumber(dialled, from.DepartmentID, dev)
	if ok {
		if e.cfg.BlockedCall != nil && address != "" {
			e.cfg.BlockedCall(BlockedCall{CallID: c.ID, Address: address, Extension: from.Number, Number: number})
		}
		return true
	}
	if e.isHelpLine(dialled, dev) {
		c.markHelpLine()
	} else {
		c.rec.To = Party{Number: dialled}
	}
	if address != "" {
		e.log.Warn("a call from a blocked address is no emergency call of its device", "call", c.ID, "device", dev.ID)
	} else {
		e.log.Warn("nobody knows where a web caller or an app called from, so only an emergency call could go on", "call", c.ID, "device", dev.ID)
	}
	c.publish(LiveCallStarted)
	c.Refuse(OutcomeBarred, asterisk.CauseRejected, PromptBarred)
	return false
}
