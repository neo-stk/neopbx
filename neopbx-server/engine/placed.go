package engine

import (
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Asterisk gives a recording only about half of the audio of a channel it
// dialled itself until that channel was in a bridge (measured on Asterisk 24,
// #2787). So before the first recording of a person the server called (click
// to call, "Call me", a callback) the channel goes through the call's bridge.

// bridgedLimit is how long throughBridge waits for Asterisk's bridge events.
const bridgedLimit = 2 * time.Second

// throughBridge puts a leg into the call's bridge and takes it out again,
// then runs then, also when the leg went or Asterisk's events did not come
// within bridgedLimit. It reports false, and then does not run, when the leg
// cannot go into the bridge.
func (c *Call) throughBridge(l *Leg, then func()) bool {
	if l.Gone || l.bridged != nil {
		return false
	}
	if err := c.ensureBridge(); err != nil {
		return false
	}
	if err := c.addToBridge(l); err != nil {
		return false
	}
	l.bridged = then
	l.bridgedTimer = c.e.after(bridgedLimit, func() {
		c.Logger().Warn("no word that the phone went through the bridge before it is recorded", "channel", l.Channel)
		if !c.ended {
			_ = c.LeaveBridge(l)
		}
		c.bridgeDone(l)
	})
	return true
}

// bridgedEvent follows a leg on its way through the bridge. It reports true
// for an event that is of no concern to the application.
func (c *Call) bridgedEvent(l *Leg, ev asterisk.Event) bool {
	switch ev.(type) {
	case asterisk.ChannelEnteredBridge:
		if err := c.LeaveBridge(l); err != nil {
			c.bridgeDone(l)
		}
		return true
	case asterisk.ChannelLeftBridge:
		c.bridgeDone(l)
		return true
	}
	return false
}

// dropThroughBridge ends a leg's way through the bridge when the call goes
// to another application: what it was for does not run, and the leg is out
// of the bridge, so the next application puts it there when it needs to.
func (c *Call) dropThroughBridge() {
	for _, l := range c.legs {
		if l.bridged != nil {
			c.e.cancel(l.bridgedTimer)
			l.bridged, l.bridgedTimer = nil, nil
			_ = c.LeaveBridge(l)
		}
	}
}

func (c *Call) bridgeDone(l *Leg) {
	then := l.bridged
	if then == nil {
		return
	}
	c.e.cancel(l.bridgedTimer)
	l.bridged, l.bridgedTimer, l.placed = nil, nil, false
	then()
	if !c.ended && c.dirty {
		c.save()
	}
}
