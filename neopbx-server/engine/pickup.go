package engine

import (
	"context"
	"sort"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Pickup sets how a device picks up a call that rings at another
// extension. Code followed by an extension's number picks up the call that
// has rung longest at that extension (directed pickup); Code alone picks
// up the call that has rung longest at any extension the caller may pick up
// (group pickup).
//
// The device's channel joins the ringing call in place of the devices that
// rang: they stop with "answered elsewhere", the call is answered and the
// journal records the picking device as a leg with the role "pickup" and
// as the one who answered. A pickup that finds nothing, or that is not
// allowed, is a call of its own that ends at once with the outcome
// nothing_to_pick_up or pickup_refused. A directed pickup is refused
// before anything is looked up, so a refusal says nothing about whether a
// call rings there (#352).
type Pickup struct {
	// Code starts a pickup, such as "*20*". Empty turns pickup off. With
	// Config.DialCodes the code is the table's (FeaturePickup) instead,
	// and a table without it turns pickup off.
	Code string
	// Allowed says whether picker may pick up a call that rings at target.
	// Nil allows extensions of the same department.
	Allowed func(ctx context.Context, picker, target Extension) bool
}

// Pickable is implemented by applications that keep their own per-member or
// per-agent answer accounting when a pickup code connects a leg to the call.
type Pickable interface {
	PickedUp(c *Call, leg *Leg)
}

func (p Pickup) allowed(ctx context.Context, picker, target Extension) bool {
	if picker.ID != "" && picker.ID == target.ID {
		return true
	}
	if p.Allowed == nil {
		return picker.DepartmentID != "" && picker.DepartmentID == target.DepartmentID
	}
	return p.Allowed(ctx, picker, target)
}

// pickupCode returns the code that starts a pickup: the dial code
// table's when the engine has one, else Pickup.Code.
func (e *Engine) pickupCode(ctx context.Context) string {
	if e.cfg.DialCodes == nil {
		return e.cfg.Pickup.Code
	}
	code, _ := e.cfg.DialCodes.Code(ctx, FeaturePickup)
	return code
}

// pickup handles a call c of a device that dialled a pickup code. rest is
// what follows the code: an extension's number, or nothing.
func (e *Engine) pickup(c *Call, from Extension, dialled, rest string) {
	c.rec.To = Party{Number: dialled}
	ctx, cancel := e.command()
	defer cancel()
	refused := false
	var target *Call
	if rest != "" {
		dest, err := e.cfg.Directory.ResolveNumber(ctx, rest)
		if err == nil && dest.Kind == DestinationExtension {
			c.rec.To = Party{ExtensionID: dest.Extension.ID, Extension: dest.Extension.Number, Name: dest.Extension.Name, Number: dialled}
			if e.cfg.Pickup.allowed(ctx, from, dest.Extension) {
				target = e.ringingAt(dest.Extension.ID, from.ID)
			} else {
				refused = true
			}
		}
	} else {
		target = e.groupPickup(ctx, from)
	}
	if target == nil || !e.takeOver(c, target) {
		c.publish(LiveCallStarted)
		if refused {
			c.End(OutcomePickupRefused, EndedBySystem, asterisk.CauseRejected)
		} else {
			c.End(OutcomeNothingToPickUp, EndedBySystem, asterisk.CauseUnallocated)
		}
	}
}

// ringingAt returns the call that has rung longest at a device of the
// extension userID, leaving out calls the picker made itself.
func (e *Engine) ringingAt(userID, pickerID string) *Call {
	var best *Call
	var bestKey ringKey
	for _, t := range e.order {
		if userID == pickerID && !t.ended && !t.precall && t.state != CallTalking && t.state != CallEnded && t.app != nil && t.rec.From.ExtensionID != pickerID {
			for _, device := range t.wakeDevices {
				if device.ExtensionID == userID {
					if k := (ringKey{waiting: true, since: t.rec.StartedAt}); best == nil || k.before(bestKey) {
						best, bestKey = t, k
					}
				}
			}
		}
		if !pickable(t, pickerID) {
			continue
		}
		for _, l := range t.legs {
			if ringingLeg(l) && l.Device.ExtensionID == userID {
				if k := keyOf(l); best == nil || k.before(bestKey) {
					best, bestKey = t, k
				}
			}
		}
	}
	return best
}

// groupPickup returns the call that has rung longest at an extension the
// picker may pick up: the ringing legs from the longest ringing on, the
// first one at an extension the picker may pick up.
func (e *Engine) groupPickup(ctx context.Context, picker Extension) *Call {
	type candidate struct {
		call *Call
		ext  string
		key  ringKey
	}
	var all []candidate
	for _, t := range e.order {
		if !pickable(t, picker.ID) {
			continue
		}
		for _, l := range t.legs {
			id := l.Device.ExtensionID
			if !ringingLeg(l) || id == "" || id == picker.ID {
				continue
			}
			all = append(all, candidate{call: t, ext: id, key: keyOf(l)})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].key.before(all[j].key) })
	decided := map[string]bool{}
	for _, c := range all {
		ok, seen := decided[c.ext]
		if !seen {
			target, err := e.cfg.Directory.Extension(ctx, c.ext)
			ok = err == nil && e.cfg.Pickup.allowed(ctx, picker, target)
			decided[c.ext] = ok
		}
		if ok {
			return c.call
		}
	}
	return nil
}

// ringKey orders ringing legs: a leg that rings comes before one that is
// still being dialled, and among them the one that started first.
type ringKey struct {
	waiting bool
	since   time.Time
}

func keyOf(l *Leg) ringKey {
	if !l.RingingAt.IsZero() {
		return ringKey{since: l.RingingAt}
	}
	return ringKey{waiting: true, since: l.StartedAt}
}

func (k ringKey) before(o ringKey) bool {
	if k.waiting != o.waiting {
		return !k.waiting
	}
	return k.since.Before(o.since)
}

// pickable reports whether a call rings and someone else than the picker
// made it.
func pickable(t *Call, pickerID string) bool {
	return !t.ended && !t.precall && t.state == CallRinging && t.app != nil && t.rec.From.ExtensionID != pickerID
}

func ringingLeg(l *Leg) bool {
	return l.Role == RoleCallee && !l.Gone && l.State != LegUp && l.Device.ID != ""
}

// takeOver moves the caller's channel of c into the ringing call t and
// connects it there. c was never published or saved, so it disappears.
// It reports false when the channel could not be answered; c is then
// still the device's call.
func (e *Engine) takeOver(c *Call, t *Call) bool {
	leg := c.caller
	err := c.Do("answer pickup", func(ctx context.Context, p asterisk.Port) error {
		return p.Answer(ctx, leg.Channel)
	})
	if err != nil {
		return false
	}
	delete(e.calls, c.ID)
	for i, oc := range e.order {
		if oc == c {
			e.order = append(e.order[:i:i], e.order[i+1:]...)
			break
		}
	}
	c.ended = true
	leg.Role = RolePickup
	leg.State = LegNew
	t.addLeg(leg)
	leg.up(e.now())
	t.syncLeg(leg)
	t.pickedUp = true
	t.handedOn = true
	t.Logger().Info("picked up", "device", leg.Device.ID, "extension", leg.Device.ExtensionID)
	if p, ok := t.app.(Pickable); ok {
		p.PickedUp(t, leg)
		return true
	}
	t.Connect(leg)
	return true
}
