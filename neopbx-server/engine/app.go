package engine

import (
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Application is something a call can be in: ringing an extension, talking,
// and later a queue, an IVR menu, voicemail, parking or a conference.
//
// A call is in one application at a time. The engine calls the methods
// from its loop, one at a time, so an application needs no locks. An
// application talks to Asterisk and changes the call only through the
// *Call it is given.
//
// An application ends in one of three ways:
//
//   - It hands the call to another one with Call.Enter (the ring
//     application does this through Call.Connect when someone answers).
//   - It gives up with Call.GiveUp: nobody answered, everyone was busy.
//     The engine then asks Config.Next for the next application
//     (forwarding, voicemail) or ends the call.
//   - It ends the call with Call.End.
//
// Before the call moves on or ends, the engine calls Leave, where the
// application stops what it started (hangs up legs it dialled, stops
// playbacks). Leave must not call Enter, GiveUp or End.
type Application interface {
	// Name is a short lowercase name for logs, such as "ring_extension".
	Name() string
	// Enter starts the application for the call.
	Enter(c *Call)
	// Event handles an event about one of the call's legs, or about a
	// playback or recording the call started (Call.Play, Call.Record).
	// leg is the leg the event is about; for playbacks and recordings
	// it is their target leg, or nil when the target is the call's
	// bridge. The engine has already updated the leg (state, times, Gone)
	// when this runs.
	Event(c *Call, leg *Leg, ev asterisk.Event)
	// Timer handles a timer the application set with Call.After.
	Timer(c *Call, name string)
	// Leave stops the application.
	Leave(c *Call)
}

// BridgeMusicKeeper is an application that keeps the music on hold a
// blind transfer or a parked call's return plays into the bridge, because
// the caller only waits while it rings someone. Every other application
// starts with the music stopped (Call.Enter).
type BridgeMusicKeeper interface {
	KeepsBridgeMusic() bool
}

// Route picks the application a call enters for a destination. It
// returns nil when no application handles the destination.
type Route func(c *Call, dest Destination) Application

// Next picks the application a call enters after the current one gave
// up with an outcome, such as voicemail after no answer. It returns nil to
// end the call.
type Next func(c *Call, outcome Outcome) Application

// DefaultRoute handles the destinations phase 0 knows: an extension rings
// all of its devices, for its ring time or ringTimeout when it has none.
func DefaultRoute(ringTimeout time.Duration) Route {
	return func(c *Call, dest Destination) Application {
		switch dest.Kind {
		case DestinationExtension:
			t := dest.Extension.RingTimeout
			if t <= 0 {
				t = ringTimeout
			}
			return NewRingExtension(dest.Extension, t)
		}
		return nil
	}
}
