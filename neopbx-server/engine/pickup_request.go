package engine

import (
	"context"
	"errors"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Errors of PickUp.
var (
	// ErrPickupRefused: the picker may not pick up where the call rings, by
	// the rule of the pickup code (Pickup.Allowed).
	ErrPickupRefused = errors.New("engine: the extension may not pick up this call")
	// ErrNothingToPickUp: no call the picker may take rings there now.
	ErrNothingToPickUp = errors.New("engine: no call rings there")
)

// PickupRequest asks to pick up a ringing call from one of an extension's
// own devices, as the pickup code does from a phone: the devices ring, and
// the one that answers takes the call over.
type PickupRequest struct {
	// ExtensionID is who picks up; DeviceID rings only that device of
	// theirs, "" every one.
	ExtensionID, DeviceID string
	// CallID names the ringing call. TargetID names an extension instead:
	// the call that has rung longest there. With neither it is the call
	// that has rung longest anywhere the picker may pick up.
	CallID, TargetID string
}

// PickedCall is what a pickup request started: ID is the call that rings
// the picker's devices, CallID the ringing call they take, DepartmentID its
// department.
type PickedCall struct {
	ID, CallID, DepartmentID string
}

// PickUp carries out a pickup request. Who may pick up what is the rule of the
// pickup code, asked beside the loop. ErrNothingToPickUp and
// ErrPickupRefused say why nothing rings.
func (e *Engine) PickUp(ctx context.Context, req PickupRequest) (PickedCall, error) {
	type asked struct {
		picker  Extension
		targets []Extension
	}
	who, err := inLoop(ctx, e, func() (a asked, err error) {
		a.picker, a.targets, err = e.pickupTargets(req)
		return a, err
	})
	if err != nil {
		return PickedCall{}, err
	}
	if len(who.targets) == 0 {
		if req.TargetID != "" {
			// As an extension the picker may not pick up at: the answer does
			// not say which ids exist
			return PickedCall{}, ErrPickupRefused
		}
		return PickedCall{}, ErrNothingToPickUp
	}
	rctx, cancel := context.WithTimeout(ctx, pickupRuleWait)
	allowed := e.cfg.Pickup.allowedAll(rctx, who.picker, who.targets)
	late := rctx.Err()
	cancel()
	if late != nil {
		return PickedCall{}, late
	}
	return inLoop(ctx, e, func() (PickedCall, error) {
		if err := ctx.Err(); err != nil {
			// The request ended meanwhile: no phone rings for it
			return PickedCall{}, err
		}
		return e.placePickup(req, who.picker, who.targets, allowed)
	})
}

// inLoop runs fn in the engine's loop and answers what it answered.
func inLoop[T any](ctx context.Context, e *Engine, fn func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	var none T
	out := make(chan result, 1)
	if !e.post(func() {
		v, err := fn()
		e.saveDirty()
		out <- result{v, err}
	}) {
		return none, ErrStopped
	}
	select {
	case r := <-out:
		return r.v, r.err
	case <-ctx.Done():
		return none, ctx.Err()
	case <-e.done:
		return none, ErrStopped
	}
}

// pickupTargets are the extensions a request may take a call from. Loop
// only.
func (e *Engine) pickupTargets(req PickupRequest) (Extension, []Extension, error) {
	ctx, cancel := e.command()
	defer cancel()
	picker, err := e.cfg.Directory.Extension(ctx, req.ExtensionID)
	if err != nil {
		return picker, nil, err
	}
	var ids []string
	switch {
	case req.CallID != "":
		if t := e.calls[req.CallID]; t != nil && pickable(t, picker.ID) {
			ids = ringsAt(t)
		}
	case req.TargetID != "":
		ids = []string{req.TargetID}
	default:
		ids = e.ringingExtensions(picker.ID)
	}
	var out []Extension
	for _, id := range ids {
		if x, err := e.cfg.Directory.Extension(ctx, id); err == nil {
			out = append(out, x)
		}
	}
	return picker, out, nil
}

// ringsAt are the extensions whose devices a call rings now.
func ringsAt(t *Call) []string {
	var out []string
	for _, l := range t.legs {
		if id := l.Device.ExtensionID; ringingLeg(l) && id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// placePickup picks the call and rings the picker's devices for it. Loop
// only.
func (e *Engine) placePickup(req PickupRequest, picker Extension, targets []Extension, allowed map[string]bool) (PickedCall, error) {
	may := func(x Extension) bool { return allowed[x.ID] }
	if !slices.ContainsFunc(targets, may) {
		if req.CallID == "" && req.TargetID == "" {
			return PickedCall{}, ErrNothingToPickUp
		}
		return PickedCall{}, ErrPickupRefused
	}
	var t *Call
	switch {
	case req.CallID != "":
		if t = e.calls[req.CallID]; t != nil && !pickable(t, picker.ID) {
			t = nil
		}
	case req.TargetID != "":
		t = e.ringingAt(req.TargetID, picker.ID)
	default:
		t = e.groupPickup(picker, allowed)
	}
	p := &pickupCall{allowed: allowed}
	if t == nil || !p.takes(t, picker.ID) {
		return PickedCall{}, ErrNothingToPickUp
	}
	p.callID, p.pickerID, p.deviceID = t.ID, picker.ID, req.DeviceID
	for id, old := range e.pickups {
		if old.callID == p.callID && old.pickerID == p.pickerID && old.deviceID == p.deviceID && old.takes(t, picker.ID) {
			// Asked twice: the devices ring for it already
			return PickedCall{ID: id, CallID: t.ID, DepartmentID: t.rec.DepartmentID}, nil
		}
	}
	id, err := e.makeCall(CallRequest{ExtensionID: picker.ID, DeviceID: req.DeviceID, Then: p, Own: true, pickup: t})
	if err != nil {
		return PickedCall{}, err
	}
	if e.pickups == nil {
		e.pickups = map[string]*pickupCall{}
	}
	e.pickups[id] = p
	return PickedCall{ID: id, CallID: t.ID, DepartmentID: t.rec.DepartmentID}, nil
}

// pickupCall is a call that rings the picker's own devices; the device that
// answers takes the ringing call over.
type pickupCall struct {
	callID, pickerID, deviceID string
	allowed                    map[string]bool
}

// takes reports whether the call still rings where the picker may pick up.
func (p *pickupCall) takes(t *Call, pickerID string) bool {
	return t != nil && pickable(t, pickerID) && slices.ContainsFunc(ringsAt(t), func(id string) bool { return p.allowed[id] })
}

func (p *pickupCall) Name() string { return "pickup" }

func (p *pickupCall) Enter(c *Call) {
	delete(c.e.pickups, c.ID)
	t := c.e.calls[p.callID]
	if !p.takes(t, c.rec.From.ExtensionID) || !c.e.takeOver(c, t) {
		c.End(OutcomeNothingToPickUp, EndedBySystem, asterisk.CauseUnallocated)
	}
}

func (p *pickupCall) Event(*Call, *Leg, asterisk.Event) {}
func (p *pickupCall) Timer(*Call, string)               {}
func (p *pickupCall) Leave(*Call)                       {}

// endPickups stops the picker's devices once the call they ring for was
// answered, given up or moved on. It runs after each step of the loop that
// changed a call.
func (e *Engine) endPickups() {
	for id, p := range e.pickups {
		c := e.calls[id]
		switch {
		case c == nil || c.ended:
			delete(e.pickups, id)
		case c.precall && !p.takes(e.calls[p.callID], c.rec.From.ExtensionID):
			delete(e.pickups, id)
			c.End(OutcomeNothingToPickUp, EndedBySystem, asterisk.CauseAnsweredElsewhere)
		}
	}
}
