package engine

import (
	"context"
	"slices"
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
// call rings there (#352). At an extension of another company, where the
// caller may not pick up, it finds nothing, as at a number nobody has.
type Pickup struct {
	// Code starts a pickup, such as "*20*". Empty turns pickup off. With
	// Config.DialCodes the code is the table's (FeaturePickup) instead,
	// and a table without it turns pickup off.
	Code string
	// Allowed says whether picker may pick up a call that rings at target.
	// Nil allows extensions of the same department. The engine asks it
	// beside its loop, so it may read the store (#1053).
	Allowed func(ctx context.Context, picker, target Extension) bool
	// AllowedAll answers Allowed for several targets at once, by
	// extension id, so a group pickup reads what the rule needs once (the
	// picker's grants). Nil asks Allowed for each.
	AllowedAll func(ctx context.Context, picker Extension, targets []Extension) map[string]bool
}

// Pickable is implemented by applications that keep their own per-member or
// per-agent answer accounting when a pickup code connects a leg to the call.
type Pickable interface {
	PickedUp(c *Call, leg *Leg)
}

// allowedAll says for each target whether picker may pick up a call that
// rings there, by extension id.
func (p Pickup) allowedAll(ctx context.Context, picker Extension, targets []Extension) map[string]bool {
	out := map[string]bool{}
	var ask []Extension
	for _, t := range targets {
		switch {
		case picker.ID != "" && picker.ID == t.ID:
			out[t.ID] = true
		case p.Allowed == nil && p.AllowedAll == nil:
			out[t.ID] = picker.DepartmentID != "" && picker.DepartmentID == t.DepartmentID
		default:
			ask = append(ask, t)
		}
	}
	switch {
	case len(ask) == 0:
	case p.AllowedAll != nil:
		for id, ok := range p.AllowedAll(ctx, picker, ask) {
			out[id] = ok
		}
	default:
		for _, t := range ask {
			out[t.ID] = p.Allowed(ctx, picker, t)
		}
	}
	return out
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
	directed := rest != ""
	var targets []Extension
	if directed {
		dest, err := e.cfg.Directory.ResolveNumber(ctx, rest)
		if err == nil && dest.Kind == DestinationExtension {
			targets = []Extension{dest.Extension}
			if c.MayReach(Ref{Kind: DestinationExtension, ID: dest.Extension.ID}) {
				c.rec.To = pickedAt(dest.Extension, dialled)
			}
		}
	} else {
		for _, id := range e.ringingExtensions(from.ID) {
			if t, err := e.cfg.Directory.Extension(ctx, id); err == nil {
				targets = append(targets, t)
			}
		}
	}
	cancel()
	if len(targets) == 0 {
		e.pickUp(c, from, directed, nil, nil)
		return
	}
	// The rule may read the store (a role's rights): it is asked beside
	// the loop, and the pickup goes on in it with the answer (#1053). A
	// rule that does not answer in pickupRuleWait, whatever it does with
	// its context, ends the pickup as one that finds nothing; its late
	// answer is dropped. settled is read and set in the loop only.
	rule := e.cfg.Pickup
	settled := false
	e.writesOut.Add(1)
	timer := e.after(pickupRuleWait, func() {
		if settled {
			return
		}
		settled = true
		e.writesOut.Add(-1)
		e.log.Warn("the pickup rule did not answer in time", "call", c.ID)
		if !c.ended {
			e.pickUp(c, from, directed, nil, nil)
		}
	})
	go func() {
		ctx, cancel := context.WithTimeout(e.runCtx, e.cfg.CommandTimeout)
		ok := rule.allowedAll(ctx, from, targets)
		cancel()
		e.post(func() {
			if settled {
				return
			}
			settled = true
			e.writesOut.Add(-1)
			e.cancel(timer)
			// A picker who hung up meanwhile takes nothing over
			if !c.ended {
				e.pickUp(c, from, directed, targets, ok)
			}
		})
	}()
}

// pickedAt is the party a directed pickup names.
func pickedAt(x Extension, dialled string) Party {
	return Party{ExtensionID: x.ID, Extension: x.Number, Name: x.Name, Number: dialled}
}

// pickupRuleWait is how long a pickup waits for the rule's answer.
const pickupRuleWait = 5 * time.Second

// pickUp ends a pickup once the rule answered: ok says by extension id
// whether the picker may pick up there.
func (e *Engine) pickUp(c *Call, from Extension, directed bool, targets []Extension, ok map[string]bool) {
	refused := false
	var target *Call
	switch {
	case directed && len(targets) == 1:
		if ok[targets[0].ID] {
			c.rec.To = pickedAt(targets[0], c.rec.To.Number)
			target = e.ringingAt(targets[0].ID, from)
		} else {
			// Another company's extension is an unknown number
			refused = c.rec.To.ExtensionID != ""
		}
	case !directed:
		target = e.groupPickup(from, ok)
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
// extension userID, leaving out calls the picker made itself and, at the
// picker's own extension, those that rang there for who had it before
// (#2777).
func (e *Engine) ringingAt(userID string, picker Extension) *Call {
	pickerID := picker.ID
	before := func(at time.Time) bool { return userID == pickerID && at.Before(picker.HandedAt) }
	var best *Call
	var bestKey ringKey
	for _, t := range e.order {
		if userID == pickerID && !t.ended && !t.precall && t.state != CallTalking && t.state != CallEnded && t.app != nil && t.rec.From.ExtensionID != pickerID {
			for _, device := range t.wakeDevices {
				if device.ExtensionID == userID && !before(t.wokenAt) {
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
			if l.Device.ExtensionID == userID && offered(l, picker) {
				if k := keyOf(l); best == nil || k.before(bestKey) {
					best, bestKey = t, k
				}
			}
		}
	}
	return best
}

// ringingExtensions are the extensions other than the picker's where a
// call the picker may take over rings now.
func (e *Engine) ringingExtensions(pickerID string) []string {
	var out []string
	for _, t := range e.order {
		if !pickable(t, pickerID) {
			continue
		}
		for _, l := range t.legs {
			id := l.Device.ExtensionID
			if ringingLeg(l) && id != "" && id != pickerID && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// groupPickup returns the call that has rung longest at an extension the
// picker may pick up (allowed, by extension id): the ringing legs from
// the longest ringing on, the first one at such an extension. One that
// began to ring while the rule was asked is not among them.
func (e *Engine) groupPickup(picker Extension, allowed map[string]bool) *Call {
	type candidate struct {
		call *Call
		key  ringKey
	}
	var all []candidate
	for _, t := range e.order {
		if !pickable(t, picker.ID) {
			continue
		}
		for _, l := range t.legs {
			id := l.Device.ExtensionID
			if !ringingLeg(l) || id == "" || id == picker.ID || !allowed[id] {
				continue
			}
			all = append(all, candidate{call: t, key: keyOf(l)})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].key.before(all[j].key) })
	if len(all) == 0 {
		return nil
	}
	return all[0].call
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

// offered reports whether a leg rings where the picker may be offered its
// call at all, before the rule is asked who may pick up there: at their own
// extension only what began to ring since they have it (#2777). The pickup
// code and the API both go by it.
func offered(l *Leg, picker Extension) bool {
	return ringingLeg(l) && (l.Device.ExtensionID != picker.ID || !l.began().Before(picker.HandedAt))
}

func ringingLeg(l *Leg) bool {
	return l.Role == RoleCallee && !l.Gone && l.State != LegUp && l.Device.ID != ""
}

// takeOver moves the caller's channel of c into the ringing call t and
// connects it there. c was never published or saved, so it disappears.
// It reports false when the channel could not be answered; c is then
// still the device's call.
func (e *Engine) takeOver(c *Call, t *Call) bool {
	leg, ok := e.joinCall(c, t, RolePickup)
	if !ok {
		return false
	}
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

// joinCall answers the caller's channel of c and makes it a leg of t with
// the role; c disappears with it. It reports false when the channel could
// not be answered: c is then still the device's call and t is untouched.
// A call the API placed (c.placed) stays in the journal and ends instead.
func (e *Engine) joinCall(c, t *Call, role LegRole) (*Leg, bool) {
	leg := c.caller
	if c.placed {
		// The device answered already, and everyone knows of its call: it
		// ends as a used feature code does, once its leg is out of it
		c.moveOut(leg, LegTransferred)
		c.caller = &Leg{call: c, Device: leg.Device, index: leg.index, Gone: true, Result: LegTransferred}
		leg.Result = ""
		leg.Role = role
		t.addLeg(leg)
		t.syncLeg(leg)
		c.End(OutcomeFeature, EndedBySystem, asterisk.CauseNormal)
		return leg, true
	}
	err := c.Do("answer pickup", func(ctx context.Context, p asterisk.Port) error {
		return p.Answer(ctx, leg.Channel)
	})
	if err != nil {
		return nil, false
	}
	delete(e.calls, c.ID)
	for i, oc := range e.order {
		if oc == c {
			e.order = append(e.order[:i:i], e.order[i+1:]...)
			break
		}
	}
	c.ended = true
	leg.Role = role
	leg.State = LegNew
	t.addLeg(leg)
	leg.up(e.now())
	t.syncLeg(leg)
	return leg, true
}
