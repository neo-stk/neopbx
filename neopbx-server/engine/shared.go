package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// This file holds what features that work across calls need from the
// engine: queues hand callers to agents that other calls compete for,
// so they run code in the loop that belongs to no call, keep timers of
// their own, ask which extensions are on a call, place new calls and learn
// when a call ends.
//
// Methods marked "loop only" may only be called from the engine's loop:
// from an application, a timer set with AfterFunc, or a function run with
// Exec.

// Exec runs fn in the engine's loop and returns once it ran. It returns
// ErrStopped when the engine does not run and ctx's error when ctx ends
// first; fn may still run later then.
func (e *Engine) Exec(ctx context.Context, fn func()) error {
	done := make(chan struct{})
	if !e.post(func() { fn(); close(done) }) {
		return ErrStopped
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-e.done:
		return ErrStopped
	}
}

// AfterFunc runs fn in the loop once d has passed and returns a function
// that cancels it. Loop only. The timer counts in Stats until it fired
// or was cancelled.
func (e *Engine) AfterFunc(d time.Duration, fn func()) (cancel func()) {
	tm := e.after(d, fn)
	return func() { e.cancel(tm) }
}

// AfterFuncAt runs fn in the loop at the time at, on the engine clock,
// and returns a function that cancels it. Loop only. A deadline read from
// Now stays the deadline when the clock moves before the timer is made.
func (e *Engine) AfterFuncAt(at time.Time, fn func()) (cancel func()) {
	tm := e.timer(fn, func(f func()) clock.Timer { return clock.AfterFuncAt(e.clock, at, f) })
	return func() { e.cancel(tm) }
}

// Now returns the engine clock's time.
func (e *Engine) Now() time.Time { return e.now() }

// BusyExtensions returns the extensions that have a leg on a call that is
// not over: talking, ringing or calling, or talking on their own mobile.
// Loop only.
func (e *Engine) BusyExtensions() map[string]bool {
	out := map[string]bool{}
	for _, l := range e.legs {
		if l.Gone || l.call.ended {
			continue
		}
		switch {
		case l.Device.ExtensionID != "":
			out[l.Device.ExtensionID] = true
		case l.mobileOf.ID != "" && l.State == LegUp:
			// The extension talks on its mobile (#313)
			out[l.mobileOf.ID] = true
		}
	}
	return out
}

// Place makes a call for an extension as MakeCall does (it rings the
// extension's devices and dials Number from the one that answers) and
// returns the call. onEnd, when set, runs when the call ends. Loop only.
func (e *Engine) Place(req CallRequest, onEnd func(CallRecord)) (*Call, error) {
	id, err := e.makeCall(req)
	if err != nil {
		return nil, err
	}
	c := e.calls[id]
	if c == nil {
		return nil, ErrCallNotFound
	}
	if onEnd != nil {
		c.OnEnd(func(c *Call) { onEnd(c.Record()) })
	}
	return c, nil
}

// Engine returns the engine the call belongs to.
func (c *Call) Engine() *Engine { return c.e }

// OnEnd adds a function that runs once when the call ends, after its last
// record was saved. A call that already ended runs it at once.
func (c *Call) OnEnd(fn func(*Call)) {
	if c.ended {
		fn(c)
		return
	}
	c.onEnd = append(c.onEnd, fn)
}

func (c *Call) runOnEnd() {
	fns := c.onEnd
	c.onEnd = nil
	for _, fn := range fns {
		fn(c)
	}
	for _, fn := range c.e.endWatchers {
		fn(c)
	}
}

// OpenSegmentFor starts a stretch of the call in the journal for an
// extension and device, such as "queue" while the caller waits in the
// queue target; it closes the one that was open.
func (c *Call) OpenSegmentFor(kind string, target Ref, userID, deviceID string) {
	c.openSegment(kind, userID, deviceID)
	c.rec.Segments[c.segment].Target = target
}

// SegmentKind returns the kind of the open segment, "" when none is open.
func (c *Call) SegmentKind() string {
	if c.segment < 0 {
		return ""
	}
	return c.rec.Segments[c.segment].Kind
}

// OnCallEnd adds a function that runs when any call ends, after the call's
// own OnEnd functions. Loop only, or before Run.
func (e *Engine) OnCallEnd(fn func(*Call)) {
	e.endWatchers = append(e.endWatchers, fn)
}

// OnBusyChange adds fn to what runs when extensions became busy or free
// (BusyExtensions): after a loop step in which a leg came or went or a
// call on an extension's mobile was answered, with the extensions whose
// state changed and the busy set now. A part that shows who is busy (the
// queues' agent states) learns it at once, not at its own next change,
// and looks only at what changed (#541). Loop only, or before Run.
func (e *Engine) OnBusyChange(fn func(changed []string, busy map[string]bool)) {
	e.busyWatchers = append(e.busyWatchers, fn)
}

// OnLegsChange adds fn to what runs after a loop step in which a leg came or
// went, before OnBusyChange's: for whoever follows who takes part in a call
// (Call.Has). It runs often, so it looks only at what it follows. Loop only,
// or before Run.
func (e *Engine) OnLegsChange(fn func()) { e.legWatchers = append(e.legWatchers, fn) }

// Of reports whether the leg is an extension's: one of its devices or the
// person's mobile.
func (l *Leg) Of(extensionID string) bool {
	return extensionID != "" && (l.Device.ExtensionID == extensionID || l.mobileOf.ID == extensionID)
}

// Has reports whether an extension has a leg on the call.
func (c *Call) Has(extensionID string) bool {
	return slices.ContainsFunc(c.legs, func(l *Leg) bool { return !l.Gone && l.Of(extensionID) })
}

// busyChanged runs the busy watchers when a leg came or went and the busy
// set differs from the one they last saw.
func (e *Engine) busyChanged() {
	if !e.busyDue {
		return
	}
	e.busyDue = false
	for _, fn := range e.legWatchers {
		fn()
	}
	if len(e.busyWatchers) == 0 {
		return
	}
	now := e.BusyExtensions()
	var changed []string
	for ext := range now {
		if !e.busy[ext] {
			changed = append(changed, ext)
		}
	}
	for ext := range e.busy {
		if !now[ext] {
			changed = append(changed, ext)
		}
	}
	e.busy = now
	if len(changed) == 0 {
		return
	}
	for _, fn := range e.busyWatchers {
		fn(changed, now)
	}
}

// Adopted reports whether the engine had its first connect to Asterisk,
// at which it took over the calls a former one left (#2016). Call it
// from the loop.
func (e *Engine) Adopted() bool { return e.adopted }

// OnConnect adds fn to what runs in the loop each time the link to
// Asterisk is up again, after the park lamps: lamps of the server's own
// go out again then. Call it from the loop.
func (e *Engine) OnConnect(fn func()) {
	e.connectWatchers = append(e.connectWatchers, fn)
}

// SetLamp sets a device state of the server's own that a hint follows
// ("Stasis:<name>"): on is in use, off not in use. Call it from the loop.
func (e *Engine) SetLamp(name string, on bool) {
	state := asterisk.DeviceNotInUse
	if on {
		state = asterisk.DeviceInUse
	}
	e.setDeviceState(name, state)
}

// HoldID returns the id of the call's holding bridge, "" when it has none.
func (c *Call) HoldID() asterisk.BridgeID {
	if !c.holdBridgeAlive {
		return ""
	}
	return c.holdBridge
}

// WaitWithMusic answers the caller and puts them into a holding bridge of
// their own with music on hold of class ("" is the default class), where
// they wait until Connect moves them into the call's mixing bridge or
// ReleaseHold lets them go. Prompts played to the caller's leg interrupt
// the music for them alone.
func (c *Call) WaitWithMusic(class string) error {
	if err := c.AnswerAsService(); err != nil {
		return err
	}
	if !c.holdBridgeAlive {
		// A call that goes from one queue to the next waits in a new
		// bridge each time, while the last one's BridgeDestroyed may still
		// be on its way.
		c.holds++
		id := asterisk.BridgeID(c.ID + "-hold")
		if c.holds > 1 {
			id = asterisk.BridgeID(fmt.Sprintf("%s-hold%d", c.ID, c.holds))
		}
		if err := c.Do("create holding bridge", func(ctx context.Context, p asterisk.Port) error {
			_, err := p.CreateBridge(ctx, asterisk.BridgeRequest{ID: id, Type: asterisk.BridgeHolding, Name: "wait " + c.ID})
			return err
		}); err != nil {
			if unanswered(err) {
				c.e.lateBridge(id)
			}
			return err
		}
		c.holdBridge, c.holdBridgeAlive = id, true
		c.e.bridges[id] = c
	}
	caller := c.caller.Channel
	if err := c.Do("add to holding bridge", func(ctx context.Context, p asterisk.Port) error {
		return p.AddToBridge(ctx, c.holdBridge, caller, asterisk.BridgeOptions{Role: "participant"})
	}); err != nil {
		return err
	}
	return c.Do("start bridge music on hold", func(ctx context.Context, p asterisk.Port) error {
		return p.StartBridgeMOH(ctx, c.holdBridge, class)
	})
}

// ReleaseHold destroys the call's holding bridge; the caller stays in the
// call without music. A call that moves on to another destination calls
// it first.
func (c *Call) ReleaseHold() {
	if !c.holdBridgeAlive {
		return
	}
	err := c.Do("destroy holding bridge", func(ctx context.Context, p asterisk.Port) error {
		return p.DestroyBridge(ctx, c.holdBridge)
	})
	if err == nil || errors.Is(err, asterisk.ErrNotFound) {
		c.holdBridgeAlive = false
		if err == nil && c.caller != nil && !c.caller.Gone && c.caller.bridge == c.holdBridge {
			// The caller leaves it a moment later (ChannelLeftBridge)
			c.leavingHold = c.holdBridge
		}
	}
}

// Ringer rings the devices of one extension as legs of a call that stays in
// its application: the shared "ring an extension" step of queues and ring
// groups. The application hands it the events of its legs (Update) and
// stops it when it moves on (Stop). It rings the extension's own devices
// and never follows the extension's forwarding.
type Ringer struct {
	Extension Extension
	Legs      []*Leg
	wake      []string
	declined  bool
}

// RingOutcome is what an event meant for a Ringer.
type RingOutcome int

// The outcomes of Ringer.Update.
const (
	// RingPending: still ringing, or the event was not about it.
	RingPending RingOutcome = iota
	// RingAnswered: a device answered; Update returns its leg.
	RingAnswered
	// RingFailed: no device rings any more; Update returns why.
	RingFailed
)

// RingDevices dials the devices of x as RingExtension does, each with
// Asterisk's ring limit set from timeout. It returns nil when no device
// could ring.
func (c *Call) RingDevices(x Extension, timeout time.Duration) *Ringer {
	ctx, cancel := c.e.command()
	devices, err := c.devicesToRing(ctx, x.ID, false)
	cancel()
	if err != nil {
		c.Logger().Warn("could not list the extension's devices", "extension", x.ID, "err", err)
		return nil
	}
	r := &Ringer{Extension: x}
	for _, dev := range devices {
		known, on := endpointState(c, dev)
		if !known {
			continue
		}
		leg, err := c.Dial(dev, timeout)
		if err != nil {
			if !on {
				c.dropLeg(leg)
				if c.OfferWake(dev) {
					r.wake = append(r.wake, dev.ID)
				}
			}
			continue
		}
		r.Legs = append(r.Legs, leg)
		if c.OfferSilentWake(dev) {
			r.wake = append(r.wake, dev.ID)
		}
	}
	if len(r.wake) != 0 {
		c.publish(LiveCallChanged)
	}
	if len(r.Legs) == 0 && len(r.wake) == 0 {
		return nil
	}
	return r
}

// Owns reports whether the leg is one of the ringer's.
func (r *Ringer) Owns(l *Leg) bool {
	for _, m := range r.Legs {
		if m == l {
			return true
		}
	}
	return false
}

// Update looks at the ringer's legs after an event. It hangs up a leg
// whose dial ended without an answer. RingAnswered comes with the leg that
// answered; RingFailed with the result that sums up why nobody answered
// (busy, rejected, no answer or unavailable).
func (r *Ringer) Update(c *Call) (RingOutcome, *Leg, LegResult) {
	for _, l := range r.Legs {
		if l.State == LegUp && !l.Gone {
			return RingAnswered, l, ""
		}
	}
	alive := 0
	var rejected *Leg
	for _, l := range r.Legs {
		if !l.Gone && l.DialStatus.Final() && l.DialStatus != asterisk.DialAnswer {
			c.Hangup(l, asterisk.CauseNormal, resultFor(l))
		}
		if l.Gone && l.Result == LegRejected {
			rejected = l
		}
		if !l.Gone {
			alive++
		}
	}
	if rejected != nil && !r.declined && !c.DeclinedOn(rejected, r.Legs) {
		r.declined = true
		r.wake = nil
		alive = 0
		for _, l := range r.Legs {
			if !l.Gone {
				alive++
			}
		}
	}
	if alive > 0 || len(r.wake) != 0 {
		return RingPending, nil, ""
	}
	result := LegUnavailable
	for _, l := range r.Legs {
		switch l.Result {
		case LegBusy:
			result = LegBusy
		case LegRejected:
			if result != LegBusy {
				result = LegRejected
			}
		case LegNoAnswer:
			if result == LegUnavailable {
				result = LegNoAnswer
			}
		}
	}
	return RingFailed, nil, result
}

// Stop hangs up every leg that still rings, except keep, with result.
func (r *Ringer) Stop(c *Call, keep *Leg, cause asterisk.Cause, result LegResult) {
	if keep == nil && result != LegAnsweredElsewhere {
		c.EndWake(r.wake)
	}
	for _, l := range r.Legs {
		if l == keep || l.Gone {
			continue
		}
		c.Hangup(l, cause, result)
	}
}
