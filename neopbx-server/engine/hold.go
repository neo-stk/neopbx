package engine

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Hold comes two ways:
//
//   - A phone holds the call (SIP re-INVITE with sendonly or inactive).
//     Asterisk sends ChannelHold and its mixing bridge plays music on hold
//     to the other parties by itself, in the class the holding endpoint
//     suggests (moh_suggest). The engine only journals it.
//   - The API holds the call for a party (Engine.Hold). The engine takes
//     that party's channel out of the bridge, so it hears nothing, and
//     plays music on hold into the bridge in the class of the features.
//
// Either way the journal closes the talk segment with "held" and opens a
// "hold" segment for the holding party, and resuming opens a new talk
// segment.

// phoneHold follows a party's phone holding the call or taking it off
// hold.
func (c *Call) phoneHold(l *Leg) {
	if c.state != CallTalking || !c.isParty(l) {
		return
	}
	c.holdChanged()
}

// holdingLeg returns the party that holds the call, nil when nobody does.
func (c *Call) holdingLeg() *Leg {
	if c.holder != nil {
		return c.holder
	}
	for _, l := range c.parties {
		if l.held && !l.Gone {
			return l
		}
	}
	return nil
}

// Holding returns the party that has the call on hold, nil when nobody does.
// A companion that plays something to one party asks it first: whoever holds
// the call hears nothing of it.
func (c *Call) Holding() *Leg { return c.holdingLeg() }

// holdChanged opens a hold segment when the call went on hold and a talk
// segment when it came off.
func (c *Call) holdChanged() {
	h := c.holdingLeg()
	open := c.segment >= 0 && c.rec.Segments[c.segment].Kind == "hold"
	switch {
	case h != nil && !open:
		c.closeSegment("held")
		c.openSegment("hold", h.Device.ExtensionID, h.Device.ID)
		c.rec.Segments[c.segment].TrunkID = h.Trunk
		c.publish(LiveCallHeld)
	case h == nil && open:
		c.closeSegment("resumed")
		c.openTalk()
		c.publish(LiveCallResumed)
	}
}

// hold puts the call on hold for party l through the API.
func (c *Call) hold(l *Leg) error {
	if err := c.mayControl(l); err != nil {
		return err
	}
	three := len(c.parties) == 3
	if len(c.parties) != 2 && !three {
		return ErrNotTwoParties
	}
	if c.holder == l {
		return nil
	}
	if c.holder != nil {
		return ErrHeldByOther
	}
	if err := c.Do("remove from bridge", func(ctx context.Context, p asterisk.Port) error {
		return p.RemoveFromBridge(ctx, c.bridge, l.Channel)
	}); err != nil {
		return fmt.Errorf("engine: hold: %w", err)
	}
	l.bridge = ""
	c.holder = l
	if !three {
		// In a call of three the holder steps out: the other two go on
		// talking, without music (#283)
		c.startBridgeMOH()
	}
	c.holdChanged()
	return nil
}

// resume takes the call off the hold party l put it on.
func (c *Call) resume(l *Leg) error {
	if err := c.mayControl(l); err != nil {
		return err
	}
	if c.holder == nil {
		if l.held {
			// Only the phone takes back a hold of its own
			return ErrHeldByPhone
		}
		return nil
	}
	if c.holder != l {
		return ErrHeldByOther
	}
	c.stopBridgeMOH()
	if err := c.addToBridge(l); err != nil {
		return fmt.Errorf("engine: resume: %w", err)
	}
	c.holder = nil
	c.holdChanged()
	return nil
}

// mayControl checks that the call is answered and l is one of its parties.
func (c *Call) mayControl(l *Leg) error {
	if c.ended {
		return ErrCallNotFound
	}
	if c.state != CallTalking {
		return ErrNotAnswered
	}
	if !c.isParty(l) || l.Gone {
		return ErrNotParty
	}
	return nil
}

// startBridgeMOH plays music on hold into the call's bridge.
func (c *Call) startBridgeMOH() {
	if c.bridgeMOH || !c.bridgeAlive {
		return
	}
	class := c.e.features().MusicClass
	if err := c.Do("start music on hold", func(ctx context.Context, p asterisk.Port) error {
		return p.StartBridgeMOH(ctx, c.bridge, class)
	}); err == nil {
		c.bridgeMOH = true
	}
}

// stopBridgeMOH stops the music startBridgeMOH started.
func (c *Call) stopBridgeMOH() {
	if !c.bridgeMOH {
		return
	}
	c.bridgeMOH = false
	if !c.bridgeAlive {
		return
	}
	c.Do("stop music on hold", func(ctx context.Context, p asterisk.Port) error {
		return p.StopBridgeMOH(ctx, c.bridge)
	})
}

// partyOf says who a leg is, the way the journal and the live list name
// parties.
func (c *Call) partyOf(l *Leg) Party {
	if l.who != nil {
		return *l.who
	}
	p := Party{ExtensionID: l.Device.ExtensionID, DeviceID: l.Device.ID, TrunkID: l.Trunk, Number: l.Number}
	switch {
	case l.Device.ExtensionID != "":
		ctx, cancel := c.e.command()
		u, err := c.Directory().Extension(ctx, l.Device.ExtensionID)
		cancel()
		if err == nil {
			p.Extension, p.Name, p.Number = u.Number, u.Name, u.Number
		}
	case l.Trunk != "" && l.Role == RoleCaller && c.rec.Direction == DirectionInbound:
		// The outside caller: the form devices show and can dial back.
		p.Name = c.rec.From.Name
		if c.shownNumber != "" {
			p.Number = c.shownNumber
		}
	}
	l.who = &p
	return p
}

// shownParty is how a leg shows on another phone's display.
func (c *Call) shownParty(l *Leg) asterisk.Party {
	p := c.partyOf(l)
	return asterisk.Party{Name: p.Name, Number: p.Number}
}

// showTo tells the phone behind leg l who it talks to now (connected
// line). Asterisk sends it to the phone in a re-INVITE or UPDATE with
// P-Asserted-Identity. Only devices get it; a provider is not told.
func (c *Call) showTo(l *Leg, who asterisk.Party) {
	if l == nil || l.Gone || l.Device.ID == "" || who.Number == "" {
		return
	}
	value := "<" + who.Number + ">"
	if who.Name != "" {
		value = `"` + who.Name + `" ` + value
	}
	id := l.Channel
	c.Do("set connected line", func(ctx context.Context, p asterisk.Port) error {
		return p.SetVariable(ctx, id, "CONNECTEDLINE(all)", value)
	})
}

// presentAs makes a leg's channel carry its own party as caller ID.
// Asterisk tells each phone of a bridge of two who the other is from the
// other channel's caller ID (it updates the connected line when the bridge
// changes), and a channel the engine dialled carries the identity it
// presented to that phone, the other side's. Without this the caller's
// phone would show its own number once the call is answered.
func (c *Call) presentAs(l *Leg) {
	if l == nil || l.Gone {
		return
	}
	value := c.ownName(l)
	if value == "" {
		return
	}
	id := l.Channel
	c.Do("set caller id", func(ctx context.Context, p asterisk.Port) error {
		return p.SetVariable(ctx, id, "CALLERID(all)", value)
	})
}

// ownName is the caller ID presentAs gives a leg's channel, "" for none.
func (c *Call) ownName(l *Leg) string {
	who := c.shownParty(l)
	switch {
	case who.Number == "":
		return ""
	case who.Name != "":
		return `"` + who.Name + `" <` + who.Number + ">"
	}
	return "<" + who.Number + ">"
}

// showEachOther updates the connected line of both parties of a call of
// two.
func (c *Call) showEachOther() {
	if len(c.parties) != 2 {
		return
	}
	a, b := c.parties[0], c.parties[1]
	c.showTo(a, c.shownParty(b))
	c.showTo(b, c.shownParty(a))
}

// takeTransfers makes Asterisk hand a phone's transfers (SIP REFER) on the
// leg to the engine instead of carrying them out itself.
func (c *Call) takeTransfers(l *Leg) {
	id := l.Channel
	c.Do("set transfer handling", func(ctx context.Context, p asterisk.Port) error {
		return p.SetVariable(ctx, id, asterisk.TransferHandlingVar, asterisk.TransferHandlingARI)
	})
}
