package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// The errors of the call control requests.
var (
	ErrNoDevice = errors.New("engine: the extension has no device that is online")
	// ErrNotRegistered: Dial found the device offline with no contact
	// Asterisk could dial (#255).
	ErrNotRegistered = errors.New("engine: the device has no contact to dial")
	ErrCallNotFound  = errors.New("engine: no live call with this id")
)

// CallRequest asks the engine to make a call for an extension: it rings
// the extension's device (DeviceID, or every online device), and once
// someone answers it dials Number from there as if the device had dialled
// it, so every rule of a dialled call applies.
type CallRequest struct {
	ExtensionID string
	DeviceID    string
	Number      string
	Anonymous   bool
	// Then, when set, is the application the call enters once a device
	// answers, instead of dialling Number from it (a supervisor's device
	// that rings to listen in, package monitor).
	Then Application
	// Own says the extension's own person asked for the call (click to
	// call, their own call from the console). Any other call the server
	// places for an extension (a flow's make_call, a queue callback, a
	// call made for someone else) is handed on: it changes none of the
	// extension's settings (Call.DialledBy, P147a).
	Own bool
	// CallerID is the number (E.164) the person chose to show on an
	// outside call (#402); "" shows the usual one. It counts only when it
	// is one of Routing.CallerIDs for the extension.
	CallerID string
	// Personal says the person placed the call themselves, also through a
	// click to call token they paired: their setting for the number on
	// outside calls applies (P161 (1)). Own implies it. A flow's call, a
	// queue callback or a call made for someone else is not personal and
	// shows the number as before.
	Personal bool
	// AnswersItself says the person sits at the device and asked for the call
	// from it: a desk phone set up for it answers by itself, so they need
	// not lift the handset first (Config.AnswersItself). Only a request of the
	// person themselves sets it, never a token of somebody else, an
	// administrator signed in as them or the server.
	AnswersItself bool
	// Notice marks a call that tells somebody about an emergency call. Its
	// dials wait for Asterisk beside the loop, where the emergency call's own
	// timers run; it rings nobody who is on an emergency call themselves
	// (ErrInEmergencyCall); and it stands in nobody's call list.
	Notice bool
	// Rang, when set, is called in the engine's loop once a device rings.
	Rang func()
	// pickup is the ringing call the devices ring for (PickUp): they show
	// its caller.
	pickup *Call
}

// ErrInEmergencyCall refuses a Notice for somebody who is on an emergency
// call.
var ErrInEmergencyCall = errors.New("engine: the person is on an emergency call")

// clickToCall rings the extension's devices and, when one answers, places
// the call to the number from it.
type clickToCall struct {
	req       CallRequest
	extension Extension
	legs      []*Leg
}

func (a *clickToCall) Name() string { return "click_to_call" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (a *clickToCall) KeepsBridgeMusic() bool { return true }

func (a *clickToCall) Enter(c *Call) {}

func (a *clickToCall) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg == nil {
		return
	}
	if (leg.State == LegRinging || leg.State == LegUp) && !leg.Gone && a.req.Rang != nil {
		a.req.Rang()
		a.req.Rang = nil
	}
	if leg.State == LegUp && !leg.Gone {
		// This device is the caller now; the others stop ringing.
		for _, l := range a.legs {
			if l != leg && !l.Gone {
				c.Hangup(l, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
			}
		}
		c.caller = leg
		c.precall = false
		leg.Role = RoleCaller
		leg.placed = true
		c.syncLeg(leg)
		c.app = nil
		c.setCaller(leg.Device, a.extension)
		if a.req.Then != nil {
			c.Enter(a.req.Then)
			return
		}
		c.e.routeNumber(c, leg.Device, a.extension, a.req.Number, a.req.Anonymous)
		return
	}
	for _, l := range a.legs {
		if !l.Gone {
			return
		}
	}
	c.End(OutcomeNoAnswer, EndedByCaller, asterisk.CauseNoAnswer)
}

func (a *clickToCall) Timer(c *Call, name string) {
	if name == "click" {
		c.End(OutcomeNoAnswer, EndedBySystem, asterisk.CauseNoAnswer)
	}
}

func (a *clickToCall) Leave(c *Call) {
	for _, l := range a.legs {
		if !l.Gone && l != c.caller {
			c.Hangup(l, asterisk.CauseNormal, LegCancelled)
		}
	}
}

// MakeCall starts a call for an extension (see CallRequest) and returns
// its id once the extension's devices ring.
func (e *Engine) MakeCall(ctx context.Context, req CallRequest) (string, error) {
	type result struct {
		id  string
		err error
	}
	out := make(chan result, 1)
	if !e.post(func() {
		id, err := e.makeCall(req)
		out <- result{id, err}
	}) {
		return "", ErrStopped
	}
	select {
	case r := <-out:
		return r.id, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-e.done:
		return "", ErrStopped
	}
}

func (e *Engine) makeCall(req CallRequest) (string, error) {
	ctx, cancel := e.command()
	u, err := e.cfg.Directory.Extension(ctx, req.ExtensionID)
	if err != nil {
		cancel()
		return "", err
	}
	devices, err := e.cfg.Directory.Devices(ctx, u.ID)
	cancel()
	if err != nil {
		return "", err
	}
	now := e.now()
	c := &Call{ID: e.cfg.NewID(), e: e, state: CallRinging, timers: map[string]*timer{}, segment: -1}
	c.rec = CallRecord{ID: c.ID, StartedAt: now, Direction: DirectionInternal, DepartmentID: u.DepartmentID,
		From: Party{ExtensionID: u.ID, Extension: u.Number, Name: u.Name}, To: Party{Number: req.Number}}
	if c.notice = req.Notice; c.notice && c.ExtensionInEmergencyCall(u.ID) {
		return "", ErrInEmergencyCall
	}
	app := &clickToCall{req: req, extension: u}
	// The call needs a caller leg before anything rings: the first
	// device leg stands in until one answers.
	c.shownNumber = req.Number
	c.placed = true
	if req.pickup != nil {
		shown := req.pickup.shownCaller(Device{})
		c.shown, c.rec.To = &shown, req.pickup.rec.To
	}
	if e.isHelpLine(req.Number, devices...) {
		// The phone that rings first shows no number either.
		c.markHelpLine()
	}
	c.precall = true
	c.handedOn = !req.Own
	c.personal = req.Own || req.Personal
	c.callerID = req.CallerID
	e.calls[c.ID] = c
	e.order = append(e.order, c)
	c.app = app
	ask := e.asksToAnswer(c, req, u, devices)
	for _, dev := range devices {
		if req.DeviceID != "" && dev.ID != req.DeviceID {
			continue
		}
		known, on := true, true
		if !c.notice {
			known, on = endpointState(c, dev)
		}
		if !known {
			continue
		}
		leg, err := c.DialWith(dev, e.cfg.RingTimeout, ask)
		if err != nil && !on {
			// Not registered: nothing rang, so the record does not list it.
			c.dropLeg(leg)
			continue
		}
		if c.caller == nil {
			c.caller = leg
		}
		if err == nil {
			app.legs = append(app.legs, leg)
		}
	}
	if len(app.legs) == 0 {
		if c.caller == nil {
			// Nothing was dialled: the call never existed.
			delete(e.calls, c.ID)
			e.order = e.order[:len(e.order)-1]
			return "", ErrNoDevice
		}
		c.End(OutcomeUnavailable, EndedBySystem, asterisk.CauseSubscriberAbsent)
		return "", ErrNoDevice
	}
	c.AfterDials("click", e.cfg.RingTimeout)
	c.publish(LiveCallStarted)
	c.save()
	return c.ID, nil
}

// asksToAnswer are the headers that ask the extension's phone to answer the
// call its own person placed (CallRequest.AnswersItself), nil when it rings:
// more than one device would ring, the phone or the person is in a call, or
// the number may be an emergency number, which nobody but a person calls.
func (e *Engine) asksToAnswer(c *Call, req CallRequest, u Extension, devices []Device) map[string]string {
	if !req.AnswersItself || e.cfg.AnswersItself == nil || req.Then != nil || req.pickup != nil || c.ExtensionInEmergencyCall(u.ID) {
		return nil
	}
	var one []Device
	for _, dev := range devices {
		if req.DeviceID != "" && dev.ID != req.DeviceID {
			continue
		}
		if c.DeviceInCall(dev.ID) {
			return nil
		}
		if known, _ := endpointState(c, dev); known {
			one = append(one, dev)
		}
	}
	if len(one) != 1 {
		return nil
	}
	r := e.lastRouting()
	if r == nil || r.Plan == nil || e.isHelpLine(req.Number, one...) {
		return nil
	}
	if _, emergency := r.EmergencyNumber(req.Number, u.DepartmentID, one[0]); emergency {
		return nil
	}
	return e.cfg.AnswersItself(one[0])
}

// HangUp ends a live call for every party. With ForAnother it refuses an
// emergency call with ErrEmergencyCall: only the people on it end it.
func (e *Engine) HangUp(ctx context.Context, id string, opts ...ControlOption) error {
	out := make(chan error, 1)
	if !e.post(func() {
		c, ok := e.calls[id]
		if !ok || c.ended {
			out <- ErrCallNotFound
			return
		}
		if controlRuleOf(opts).another && c.rec.Emergency {
			out <- ErrEmergencyCall
			return
		}
		outcome := OutcomeCancelled
		if !c.rec.AnsweredAt.IsZero() {
			outcome = OutcomeAnswered
		}
		c.End(outcome, EndedBySystem, asterisk.CauseNormal)
		out <- nil
	}) {
		return ErrStopped
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-e.done:
		return ErrStopped
	}
}

// Route decides what a number would do for a call the server places for an
// extension, such as a meeting's dial-out, without placing it. It decides
// as Decide does: the extension's own setting for its number does not
// apply, as it does not to the call itself (P161a (4)).
func (e *Engine) Route(ctx context.Context, extensionID, deviceID, number string, anonymous bool) (Decision, error) {
	u, err := e.cfg.Directory.Extension(ctx, extensionID)
	if err != nil {
		return Decision{}, fmt.Errorf("engine: %w", err)
	}
	var dev Device
	if deviceID != "" {
		if dev, err = e.cfg.Directory.DeviceByResource(ctx, EndpointPrefix+deviceID); err != nil {
			return Decision{}, fmt.Errorf("engine: %w", err)
		}
	}
	r, err := e.routing(ctx)
	if err != nil {
		return Decision{}, err
	}
	return Decide(ctx, e.cfg.Directory, r, u, dev, number, anonymous)
}
