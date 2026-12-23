package engine

import (
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// FeatureTake is the dial code feature that brings the person's own call
// from another of their devices to the phone that dials it (#678), as
// Take it here does in the apps. The code takes nothing after it. The
// engine runs it itself, so it has no handler.
const FeatureTake = "call.take"

// dialsTake reports whether a device dialled the code of FeatureTake, also
// followed by a phone's send key. An emergency number never is one.
func (e *Engine) dialsTake(dialled string, from Extension, dev Device) bool {
	if e.cfg.DialCodes == nil {
		return false
	}
	ctx, cancel := e.command()
	defer cancel()
	code, on := e.cfg.DialCodes.Code(ctx, FeatureTake)
	if !on {
		return false
	}
	if dialled != code {
		if d, _, _ := numbering.SplitDialled(dialled); d != code {
			return false
		}
	}
	return !e.emergencyNumber(ctx, dialled, from.DepartmentID, dev)
}

// takeOwnCall handles a call c of a device that dialled the take code: its
// channel takes the place of the person's other device in their live call,
// as a move that has already been answered. The other party hears no ring
// and no music. Without such a call c ends as a pickup that found nothing,
// and when the take fails the live call stays where it was.
func (e *Engine) takeOwnCall(c *Call, from Extension, dialled string) {
	c.rec.To = Party{Number: dialled}
	t, x := e.takeable(from, c.caller.Device.ID)
	if t != nil {
		shown := t.moveShown(x)
		if leg, ok := e.joinCall(c, t, RoleMove); ok {
			if t.rec.Emergency {
				// No orphan clean-up ends the new channel (#2016)
				t.markEmergency()
			}
			t.takeTransfers(leg)
			m := &moving{req: MoveRequest{CallID: t.ID, ExtensionID: from.ID, DeviceID: leg.Device.ID, Take: true},
				from: x, leg: leg, started: e.now()}
			t.move = m
			t.publishMove(t.moveState(m, MoveRinging, ""))
			t.Logger().Info("taking a call by dial code", "from", x.Device.ID, "to_device", leg.Device.ID)
			t.showTo(leg, shown)
			t.completeMove()
			t.saveIfDirty()
			return
		}
	}
	c.publish(LiveCallStarted)
	c.End(OutcomeNothingToPickUp, EndedBySystem, asterisk.CauseUnallocated)
}

// takeable is the person's live call on another device than dev that a take
// brings over, with their leg in it: one that talks before one their phone
// holds, and among them the one answered last. Only calls the extension
// itself takes part in count (moverLeg), never one it listens to, one that
// moves already, one held through the API, or one of who had the extension
// before (#2777).
func (e *Engine) takeable(from Extension, dev string) (*Call, *Leg) {
	var best *Call
	var leg *Leg
	if from.ID == "" {
		return nil, nil
	}
	for _, t := range e.order {
		x, err := t.moverLeg(from.ID)
		if err != nil || x.Device.ID == dev || t.move != nil || t.holder == x || x.StartedAt.Before(from.HandedAt) {
			continue
		}
		if best == nil || leg.held && !x.held || leg.held == x.held && t.rec.AnsweredAt.After(best.rec.AnsweredAt) {
			best, leg = t, x
		}
	}
	return best, leg
}
