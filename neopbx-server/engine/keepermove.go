package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A web caller's or app's device that the server moves to another SIP
// keeper (#2319): it gets a new connection to Asterisk and registers its
// contact there. Until the new REGISTER is answered, its contact still
// points at the connection the old keeper parked, where nobody listens. So
// a dial to a moving device waits for the move to end, at most MoveWait,
// and then goes to whatever contact Asterisk has: the new one, or the old
// one when the move failed and the device went back to its parked
// connection, whose keeper hands the call over on its return.

// MoveWait is the longest a dial to a moving device waits, and how long a
// move lasts that DeviceMoved does not end.
const MoveWait = 5 * time.Second

// deferredDial is a leg Dial made for a moving device that is not
// originated yet; tm originates it when it waited MoveWait.
type deferredDial struct {
	c   *Call
	l   *Leg
	req asterisk.OriginateRequest
	tm  *timer
	// kept: the dial waits for an app the keeper kept (kept.go). The ring time
	// runs on, and the wait ends with the keeper's, so tm is nil.
	kept bool
}

// DeviceMoving tells the engine the server is about to move the device's
// connection, or that the device came back on its new connection and
// registers there. It answers false, and nothing changes, while the
// device has a leg in a call (up, ringing, or dialled), not counting a
// dial that waits for this move, while its app is not back from the server's
// restart (kept.go), and while the engine has no connection to
// Asterisk, whose failsafe rings devices without it: a move must not start then, and a device
// whose call went to its old connection goes back there. A move that
// DeviceMoved does not end ends after MoveWait; calling DeviceMoving again
// starts that time anew, while each dial still waits at most MoveWait.
func (e *Engine) DeviceMoving(ctx context.Context, deviceID string) (bool, error) {
	return inLoop(ctx, e, func() (bool, error) {
		// Without its connection the engine does not see the failsafe's
		// calls, which ring devices with a plain Dial
		if !e.connected || e.kept[deviceID] != nil || e.deviceInCall(deviceID) {
			return false, nil
		}
		if e.keeperMoves == nil {
			e.keeperMoves = map[string]*timer{}
		}
		e.cancel(e.keeperMoves[deviceID])
		e.keeperMoves[deviceID] = e.after(MoveWait, func() {
			delete(e.keeperMoves, deviceID)
			e.log.Info("a moving device is not back on its new keeper in time; its dials go to the contact Asterisk has", "device", deviceID)
			e.endMove(deviceID)
		})
		return true, nil
	})
}

// DeviceInCall reports whether the device has a leg in a call (up,
// ringing, or dialled), a dial that waits for its move included. It
// changes nothing.
func (e *Engine) DeviceInCall(ctx context.Context, deviceID string) (bool, error) {
	return inLoop(ctx, e, func() (bool, error) {
		waits := slices.ContainsFunc(e.keeperWaits[deviceID], func(d deferredDial) bool { return !d.c.ended && !d.l.Gone })
		return waits || e.deviceInCall(deviceID), nil
	})
}

// HangUpDevice ends the device's part in every call it placed or
// answered, as if its phone had hung up, and returns how many. The web
// caller's socket asks for it once its client is gone for good (a closed
// tab, a session that ended): the client can no longer send its BYE, and
// Asterisk would hold the far side until its audio timeout (#1834). A call
// that only rings on the device is left alone: it goes on ringing on the
// person's other devices. An emergency call is never ended here: it stays up
// as long as Asterisk keeps it.
//
// invites are the SIP Call-IDs of the INVITEs the client had just sent and
// that nobody answered yet: a call of one of them that reaches the engine
// only after this is hung up as soon as it is here (#2599).
func (e *Engine) HangUpDevice(ctx context.Context, deviceID string, invites []string) (int, error) {
	return e.hangUpDevice(ctx, deviceID, invites, false)
}

// EndOtherCalls is HangUpDevice for a device whose client is still there and
// keeps its socket for an emergency call: a call that may be the emergency
// service calling back the device stays too, as one EmergencyDevices counts
// as OnCall.
func (e *Engine) EndOtherCalls(ctx context.Context, deviceID string, invites []string) (int, error) {
	return e.hangUpDevice(ctx, deviceID, invites, true)
}

func (e *Engine) hangUpDevice(ctx context.Context, deviceID string, invites []string, keepCallBack bool) (int, error) {
	return inLoop(ctx, e, func() (int, error) {
		if deviceID == "" {
			return 0, nil
		}
		n := 0
		e.expectGone(deviceID, invites)
		var failed error
		_, called := e.emergencyDevices[deviceID]
		for _, c := range e.calls {
			if c.ended || c.rec.Emergency || keepCallBack && called && c.MayBeCallBack() {
				continue
			}
			for _, l := range c.legs {
				if l.Gone || l.Device.ID != deviceID || (l.Role != RoleCaller && l.State != LegUp) {
					continue
				}
				// Not Call.Hangup, which counts the leg as gone by the engine's
				// own will: Asterisk's events end the call for the others, as
				// after a phone's BYE
				err := c.Do("hang up", func(ctx context.Context, p asterisk.Port) error {
					return p.Hangup(ctx, l.Channel, asterisk.CauseNormal)
				})
				switch {
				case err == nil:
					n++
				case !errors.Is(err, asterisk.ErrNotFound):
					failed = err
				}
			}
		}
		return n, failed
	})
}

// goneINVITEWait is how long an INVITE of a client that is gone may take
// to reach the engine: SIP's transaction timeout (RFC 3261, timer B).
const goneINVITEWait = 32 * time.Second

// goneINVITE is an INVITE whose client is gone, by its Call-ID.
type goneINVITE struct {
	device string
	until  time.Time
}

// expectGone remembers the INVITEs of a client that is gone.
func (e *Engine) expectGone(deviceID string, invites []string) {
	now := e.now()
	for id, g := range e.goneINVITEs {
		if !now.Before(g.until) {
			delete(e.goneINVITEs, id)
		}
	}
	for _, id := range invites {
		if e.goneINVITEs == nil {
			e.goneINVITEs = map[string]goneINVITE{}
		}
		e.goneINVITEs[id] = goneINVITE{device: deviceID, until: now.Add(goneINVITEWait)}
	}
}

// hangUpIfGone hangs up a device's own call whose client was gone before
// the engine had the call, as HangUpDevice does, and never an emergency
// call.
func (e *Engine) hangUpIfGone(l *Leg) {
	g, ok := e.goneINVITEs[l.SIPCallID]
	if !ok || g.device != l.Device.ID {
		return
	}
	delete(e.goneINVITEs, l.SIPCallID)
	c := l.call
	if !e.now().Before(g.until) || c.ended || c.rec.Emergency || l.Gone {
		return
	}
	c.Logger().Info("the call's client left as it dialled; hanging up", "device", g.device)
	_ = c.Do("hang up", func(ctx context.Context, p asterisk.Port) error {
		return p.Hangup(ctx, l.Channel, asterisk.CauseNormal)
	})
}

// releaseHeld sends the call's dials that wait for a move out at once: the
// call became an emergency call, whose dials never wait.
func (e *Engine) releaseHeld(c *Call) {
	for device, waits := range e.keeperWaits {
		kept := waits[:0]
		var out []deferredDial
		for _, d := range waits {
			if d.c == c {
				out = append(out, d)
				continue
			}
			kept = append(kept, d)
		}
		if len(kept) == 0 {
			delete(e.keeperWaits, device)
		} else {
			e.keeperWaits[device] = kept
		}
		for _, d := range out {
			e.cancel(d.tm)
			c.originateDeferred(d)
		}
	}
}

// DeviceMoved tells the engine the device's move ended: its new contact
// is registered, or the move gave up. Dials that waited go out now.
func (e *Engine) DeviceMoved(ctx context.Context, deviceID string) error {
	return e.inLoop(ctx, func() error {
		e.endMove(deviceID)
		return nil
	})
}

func (e *Engine) endMove(deviceID string) {
	e.cancel(e.keeperMoves[deviceID])
	delete(e.keeperMoves, deviceID)
	e.releaseWaits(deviceID)
}

// releaseWaits sends the dials that wait for a device out.
func (e *Engine) releaseWaits(deviceID string) {
	waits := e.keeperWaits[deviceID]
	delete(e.keeperWaits, deviceID)
	for _, d := range waits {
		e.cancel(d.tm)
		d.c.originateDeferred(d)
	}
}

// deferIfMoving keeps a dial to a moving device until its move ends.
func (e *Engine) deferIfMoving(c *Call, l *Leg, dev Device, req asterisk.OriginateRequest) bool {
	if _, ok := e.keeperMoves[dev.ID]; !ok {
		return false
	}
	if e.keeperWaits == nil {
		e.keeperWaits = map[string][]deferredDial{}
	}
	c.held++
	d := deferredDial{c: c, l: l, req: req}
	d.tm = e.after(MoveWait, func() {
		waits := e.keeperWaits[dev.ID]
		for i := range waits {
			if waits[i].l == l {
				e.keeperWaits[dev.ID] = append(waits[:i:i], waits[i+1:]...)
				break
			}
		}
		if len(e.keeperWaits[dev.ID]) == 0 {
			delete(e.keeperWaits, dev.ID)
		}
		c.originateDeferred(d)
	})
	e.keeperWaits[dev.ID] = append(e.keeperWaits[dev.ID], d)
	c.Logger().Info("the device moves to another SIP keeper; its dial waits for its new contact", "device", dev.ID)
	return true
}

// originateDeferred dials a leg that waited for its device's move. A call
// that ended or a leg hung up meanwhile is left alone; a dial Asterisk
// does not answer is tried again (dialAgain), and one it refuses ends the
// leg as unavailable, as the application learns from the destroyed channel.
func (c *Call) originateDeferred(d deferredDial) {
	went := c.dialWent
	if d.kept {
		went = func() {}
		d.l.unmade = false
		c.dirty = true // the snapshot says that the leg waits
	}
	if c.ended || d.l.Gone {
		went()
		return
	}
	var err error
	if d.kept && c.e.contacts.Refused(d.l.Device.Resource()) {
		// Asterisk would refuse it with two errors in its log (#255)
		err = ErrNotRegistered
	} else {
		err = c.Do("originate", func(ctx context.Context, p asterisk.Port) error {
			_, err := p.Originate(ctx, d.req)
			return err
		})
	}
	again := unanswered(err) && !c.rec.Emergency
	if again {
		c.dialAgain(d.l, d.req)
	}
	went()
	if err != nil && !again {
		d.l.Result = LegUnavailable
		c.e.dispatch(d.l, asterisk.ChannelDestroyed{At: asterisk.At{At: c.e.now()}, Channel: asterisk.Channel{ID: d.l.Channel}, Cause: asterisk.CauseSubscriberAbsent})
	}
	if c.dirty && !c.ended {
		c.save()
	}
}

// deviceInCall reports whether a call has a leg of the device that is not
// gone: up, ringing, or dialled. A dial that waits for the device's move
// does not count.
func (e *Engine) deviceInCall(deviceID string) bool {
	waiting := map[*Leg]bool{}
	for _, d := range e.keeperWaits[deviceID] {
		waiting[d.l] = true
	}
	for _, c := range e.calls {
		if c.ended {
			continue
		}
		for _, l := range c.legs {
			if !l.Gone && l.Device.ID == deviceID && !waiting[l] {
				return true
			}
		}
	}
	return false
}
