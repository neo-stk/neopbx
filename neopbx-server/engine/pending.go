package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Answering a specific pending call on a waking device (#654).
//
// A sleeping phone app woken for one pending call registers over SIP and
// asks to answer that exact call by id. The engine verifies that the
// device belongs to the extension and is authorized for this ringing call
// (either offered a wake for it, or the extension currently has a ringing
// leg on it), then dials only that device with TakeHeader set to the call
// id so the app answers it automatically without touching any other call
// ringing at the same extension.
//
// Desk phones and the web caller keep directed pickup (*20*<ext>) as it is.

var (
	// ErrCallNotRinging: the call is no longer ringing (already answered or ended).
	ErrCallNotRinging = errors.New("engine: the call is not ringing")
	// ErrAnswerInProgress: this device already rings for the call.
	ErrAnswerInProgress = errors.New("engine: this device is already answering the call")
)

// AnswerPendingRequest asks the engine to ring one registered device of
// ExtensionID so it can take the exact ringing call CallID.
type AnswerPendingRequest struct {
	CallID      string
	ExtensionID string
	DeviceID    string
	// Timeout is how long the device rings; zero takes the extension's ring time.
	Timeout time.Duration
	// Person, when set, is who asks: the call must ring for them.
	Person Person
	// Kept says DeviceID was taken away and stays for an emergency call
	// back: the call woke it, and no extension is asked for (#2858).
	Kept bool
}

// AnswerPendingState is returned once the engine starts ringing the device.
type AnswerPendingState struct {
	CallID       string
	ExtensionID  string
	DepartmentID string
	DeviceID     string
	State        string
	StartedAt    time.Time
}

type pendingAnswer struct {
	deviceID string
	leg      *Leg
	ring     *timer
	started  time.Time
}

// AnswerPending dials req.DeviceID with TakeHeader so a woken app device
// takes the exact pending call req.CallID, even when several calls ring at
// req.ExtensionID at once.
func (e *Engine) AnswerPending(ctx context.Context, req AnswerPendingRequest) (AnswerPendingState, error) {
	return inLoop(ctx, e, func() (AnswerPendingState, error) {
		c, ok := e.calls[req.CallID]
		if !ok || c.ended {
			return AnswerPendingState{}, ErrCallNotFound
		}
		return c.startPendingAnswer(req)
	})
}

func (c *Call) startPendingAnswer(req AnswerPendingRequest) (AnswerPendingState, error) {
	if c.ended || c.precall || c.MonitorOf() != nil {
		return AnswerPendingState{}, ErrCallNotFound
	}
	if c.connecting() {
		return AnswerPendingState{}, ErrCallNotRinging
	}
	if req.Kept {
		dev, ok := c.wakeDevices[req.DeviceID]
		switch {
		case !ok || dev.Only != onlyEmergency:
			return AnswerPendingState{}, ErrNotParty
		case c.state != CallRinging || c.app == nil || c.waitsFor(c.calledBackAt[req.DeviceID]):
			return AnswerPendingState{}, ErrCallNotRinging
		}
		return c.dialPending(dev, req)
	}
	if req.ExtensionID == "" || req.DeviceID == "" {
		return AnswerPendingState{}, ErrDeviceNotMine
	}
	if c.rec.Emergency || c.rec.From.ExtensionID == req.ExtensionID {
		return AnswerPendingState{}, ErrNotParty
	}
	// The app of a device that was taken away may have a new one since
	moved := c.wakesPerson(req.Person)
	if req.Person != nil && !moved && !c.rangFor(req.Person, req.ExtensionID) {
		return AnswerPendingState{}, ErrNotParty
	}

	ctx, cancel := c.e.command()
	devices, err := c.Directory().Devices(ctx, req.ExtensionID)
	cancel()
	if err != nil {
		return AnswerPendingState{}, err
	}
	var dev *Device
	for i := range devices {
		if devices[i].ID == req.DeviceID {
			dev = &devices[i]
			break
		}
	}
	if dev == nil {
		return AnswerPendingState{}, ErrDeviceNotMine
	}

	if a := c.adding; a != nil && a.extension == req.ExtensionID {
		return c.answerAdd(a, *dev, req)
	}
	if c.state == CallTalking {
		if partyLegOf(c, req.ExtensionID) != nil || (c.rec.AnsweredBy != nil && c.rec.AnsweredBy.ExtensionID == req.ExtensionID) {
			return AnswerPendingState{}, ErrCallNotRinging
		}
		return AnswerPendingState{}, ErrNotParty
	}
	if c.state == CallEnded || c.app == nil {
		return AnswerPendingState{}, ErrCallNotFound
	}
	if c.waitsFor(req.ExtensionID) {
		// The ring time is over and the call waits only for the phones
		// that pressed Answer in time; a later one would keep it ringing.
		// A wait for another person (a queue's offer to another agent)
		// leaves this person's own ring time alone.
		return AnswerPendingState{}, ErrCallNotRinging
	}

	// Device authorization: the call rings for the person now. One of their
	// devices holds an active wake offer for it, or has a ringing callee leg:
	// a browser its push opened answers for the app that sleeps (#2677). A
	// device that declined the call has no say in it any more.
	authorized := moved || c.wakesFor(req.ExtensionID)
	alreadyRinging := false
	for _, l := range c.legs {
		if ringingLeg(l) && l.Device.ExtensionID == req.ExtensionID {
			authorized = true
			if l.Device.ID == dev.ID {
				alreadyRinging = true
			}
		}
	}
	if !authorized || c.declinedWake[dev.ID] {
		return AnswerPendingState{}, ErrNotParty
	}
	if alreadyRinging {
		return AnswerPendingState{}, ErrAnswerInProgress
	}
	return c.dialPending(*dev, req)
}

// wakesPerson reports whether the call woke a device that was taken away from
// the person after their emergency call.
func (c *Call) wakesPerson(p Person) bool {
	for id, dev := range c.wakeDevices {
		if d, ok := c.e.emergencyDevices[id]; ok && dev.Only == onlyEmergency && p.Had(d.dev.ExtensionID, d.began) {
			return true
		}
	}
	return false
}

// dialPending rings the one device that takes the call.
func (c *Call) dialPending(dev Device, req AnswerPendingRequest) (AnswerPendingState, error) {
	for _, pa := range c.pendingAnswers {
		if pa.deviceID == dev.ID && !pa.leg.Gone {
			return AnswerPendingState{}, ErrAnswerInProgress
		}
	}

	if known, _ := endpointState(c, dev); !known {
		return AnswerPendingState{}, ErrDeviceOffline
	}

	timeout := req.Timeout
	if timeout <= 0 {
		uctx, ucancel := c.e.command()
		if u, err := c.Directory().Extension(uctx, req.ExtensionID); err == nil && u.RingTimeout > 0 {
			timeout = u.RingTimeout
		}
		ucancel()
	}
	if timeout <= 0 {
		timeout = c.e.cfg.RingTimeout
	}

	shown := c.shownParty(c.caller)
	vars := map[string]string{"PJSIP_HEADER(add," + TakeHeader + ")": c.ID}
	leg, err := c.dialAs(dev, timeout, vars, &shown)
	if err != nil {
		c.dropLeg(leg)
		return AnswerPendingState{}, ErrDeviceOffline
	}
	leg.Role = RolePickup
	c.syncLeg(leg)

	now := c.e.now()
	pa := &pendingAnswer{deviceID: dev.ID, leg: leg, started: now}
	if c.pendingAnswers == nil {
		c.pendingAnswers = make(map[*Leg]*pendingAnswer)
	}
	c.pendingAnswers[leg] = pa
	pa.ring = c.e.after(timeout, func() {
		pa.ring = nil
		if c.pendingAnswers[leg] != pa || c.ended {
			return
		}
		delete(c.pendingAnswers, leg)
		if !leg.Gone {
			c.Hangup(leg, asterisk.CauseNormal, LegNoAnswer)
		}
		c.releaseWaits()
		c.saveIfDirty()
	})
	c.Logger().Info("answering pending call", "device", dev.ID, "extension", req.ExtensionID)
	return AnswerPendingState{
		CallID:       c.ID,
		ExtensionID:  req.ExtensionID,
		DepartmentID: c.rec.DepartmentID,
		DeviceID:     dev.ID,
		State:        MoveRinging,
		StartedAt:    now,
	}, nil
}

// pendingAnswerEvent handles ARI events for a leg dialed by AnswerPending.
func (c *Call) pendingAnswerEvent(pa *pendingAnswer, _ asterisk.Event) {
	leg := pa.leg
	if leg.State == LegUp && !leg.Gone {
		c.cancelTimer(&pa.ring)
		delete(c.pendingAnswers, leg)
		if c.ended || c.state == CallTalking || c.state == CallEnded || c.app == nil {
			c.Hangup(leg, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
			return
		}
		c.abortPendingAnswers(leg, true)
		leg.up(c.e.now())
		c.syncLeg(leg)
		c.pickedUp = true
		c.Logger().Info("answered pending call", "device", leg.Device.ID, "extension", leg.Device.ExtensionID)
		if p, ok := c.app.(Pickable); ok {
			p.PickedUp(c, leg)
			return
		}
		c.Connect(leg)
		return
	}
	if !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, resultFor(leg))
	}
	if leg.Gone {
		c.cancelTimer(&pa.ring)
		delete(c.pendingAnswers, leg)
		c.releaseWaits()
	}
}

// A phone that a push woke and whose person pressed Answer asks for the
// call with AnswerPending; it then starts, registers and answers the leg
// AnswerPending dialed: seconds a phone needs, which may run past the ring
// time. An application that would act on "no answer" meanwhile (close the
// ringing's records, tell the live board, send the call to a forward, the
// next member or destination, or end it) would drop that phone although
// its person answered in time (#929, #1075). So every such step goes
// through AwaitPendingAnswer, which holds it while such a leg rings. The
// application's other devices ring on meanwhile.
//
// Nothing rings without end: a wait lasts while legs that AnswerPending
// dialed before it still ring, each for its own ring time at most, and
// while a wait is set AnswerPending refuses further phones of the person
// it waits for (of everyone for a wait of the whole call).

// noAnswerWait is a step of the application held by AwaitPendingAnswer.
type noAnswerWait struct {
	extensionID string
	then        func()
}

// AwaitPendingAnswer holds a step an application takes at "no answer"
// while a phone of extensionID ("" for any) whose person pressed Answer
// still rings for the call. It then reports true and runs then once no
// such leg is left; the application does nothing else until then. An
// answer, Connect, Enter and End drop the step. Without such a leg it
// reports false, and the application goes on at once.
func (c *Call) AwaitPendingAnswer(extensionID string, then func()) bool {
	if c.ended || !c.answerPendingFor(extensionID) {
		return false
	}
	c.noAnswerWaits = append(c.noAnswerWaits, &noAnswerWait{extensionID: extensionID, then: then})
	c.Logger().Info("no answer waits for a woken phone that answers", "extension", extensionID)
	return true
}

// answerPending reports whether a leg AnswerPending dialed still rings.
func (c *Call) answerPending() bool { return c.answerPendingFor("") }

// answerPendingFor reports whether a leg AnswerPending dialed for a device
// of extensionID ("" for any) still rings.
func (c *Call) answerPendingFor(extensionID string) bool {
	for leg := range c.pendingAnswers {
		if !leg.Gone && (extensionID == "" || leg.Device.ExtensionID == extensionID || c.calledBackAt[leg.Device.ID] == extensionID) {
			return true
		}
	}
	return false
}

// releaseWaits runs the held steps whose phones are gone, oldest first. A
// step may enter another application or end the call, which drops the
// steps after it.
func (c *Call) releaseWaits() {
	for !c.ended {
		i := slices.IndexFunc(c.noAnswerWaits, func(w *noAnswerWait) bool { return !c.answerPendingFor(w.extensionID) })
		if i < 0 {
			return
		}
		w := c.noAnswerWaits[i]
		c.noAnswerWaits = slices.Delete(c.noAnswerWaits, i, i+1)
		w.then()
	}
}

// waitsFor reports whether a held step waits at the ring time of
// extensionID: one held for that extension or for any.
func (c *Call) waitsFor(extensionID string) bool {
	return slices.ContainsFunc(c.noAnswerWaits, func(w *noAnswerWait) bool {
		return w.extensionID == "" || w.extensionID == extensionID
	})
}

// dropWaits forgets the held steps: the call was answered, moved on or
// ended.
func (c *Call) dropWaits() { c.noAnswerWaits = nil }

// abortPendingAnswers cancels any in-flight AnswerPending dials except winner.
func (c *Call) abortPendingAnswers(winner *Leg, answered bool) {
	if len(c.pendingAnswers) == 0 {
		return
	}
	cause, result := asterisk.CauseNormal, LegCancelled
	if answered {
		cause, result = asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere
	}
	for leg, pa := range c.pendingAnswers {
		if leg == winner {
			continue
		}
		c.cancelTimer(&pa.ring)
		delete(c.pendingAnswers, leg)
		if !leg.Gone {
			c.Hangup(leg, cause, result)
		}
	}
}

// abortPendingAnswersFor cancels in-flight AnswerPending dials for specific device ids.
func (c *Call) abortPendingAnswersFor(deviceIDs []string, declined bool) {
	if len(c.pendingAnswers) == 0 || len(deviceIDs) == 0 {
		return
	}
	stop := make(map[string]bool, len(deviceIDs))
	for _, id := range deviceIDs {
		stop[id] = true
	}
	cause, result := asterisk.CauseNormal, LegCancelled
	if declined {
		cause, result = asterisk.CauseAnsweredElsewhere, LegDeclinedElsewhere
	}
	stopped := false
	for leg, pa := range c.pendingAnswers {
		if !stop[pa.deviceID] {
			continue
		}
		c.cancelTimer(&pa.ring)
		delete(c.pendingAnswers, leg)
		if !leg.Gone {
			c.Hangup(leg, cause, result)
		}
		stopped = true
	}
	if stopped && len(c.noAnswerWaits) > 0 {
		// A held step waited for these phones. It runs once the caller
		// of this (an application's event, a decline) is done, not in
		// the middle of it.
		c.e.after(0, func() {
			if !c.ended {
				c.releaseWaits()
				c.saveIfDirty()
			}
		})
	}
}
