package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Adding a party to a call (Engine.AddParty, docs/transfers.md, CALL-16).
//
// A party of an answered call of two asks for a third: a person of the
// phone system or an outside number. The number is resolved like one the
// party dials, with its rights and call limits. The engine rings the
// person's devices, or dials out through a trunk, as new legs of the same
// call, while the two go on talking. The first leg that answers joins the
// call's bridge and the call is a call of three, as after Engine.Merge.
// When nobody answers in time, the target is busy, declines or cannot be
// reached, the call stays as it was.
//
// Nothing the target set for missed calls follows: a forward, a mailbox or
// a menu would join the call and talk to the two. An emergency number is
// not added either: such a call is placed on its own, with everything the
// engine does for one, and merged afterwards.

// The errors of adding a party.
var (
	ErrAddInProgress = errors.New("engine: someone is being added to the call already")
	ErrNotAdding     = errors.New("engine: nobody is being added to the call")
	ErrNotAddable    = errors.New("engine: this number cannot be added to a call")
	ErrAddEmergency  = errors.New("engine: an emergency number is called on its own")
	ErrPartyAway     = errors.New("engine: no device of the person can ring now")
)

// The states of adding a party.
const (
	AddRinging = "ringing"
	AddFailed  = "failed"
)

// The reasons nobody joined.
const (
	AddNoAnswer    = "no_answer"
	AddBusy        = "busy"
	AddDeclined    = "declined"
	AddUnavailable = "unavailable"
	AddError       = "failed"
)

// addFailedShown is how long the live call says that nobody joined.
const addFailedShown = 10 * time.Second

// AddState is who is being added to a call now, or why nobody joined.
type AddState struct {
	Party  Party
	State  string
	Reason string
}

// DirectRing is an application of an extension that says how the
// extension's devices ring for a call now, by the person's status and
// without what follows no answer: whether they ring, whether sleeping
// phone apps are woken, and for how long.
type DirectRing interface {
	DirectRing(c *Call) (ring, wake bool, timeout time.Duration)
}

// DirectRing implements DirectRing: an extension without a status rings.
func (r *RingExtension) DirectRing(*Call) (ring, wake bool, timeout time.Duration) {
	return true, true, r.Timeout
}

// adding is a party that rings to join the call.
type adding struct {
	by    *Leg
	party Party
	d     Decision
	legs  []*Leg
	ring  *timer
	// extension is the person being added, "" for an outside number; next
	// is the trunk to try after a failure.
	extension string
	next      int
	// winner answered and joins once the call's recording stopped.
	winner *Leg
	// wasLimit is the call's longest duration before, for when nobody joins.
	wasLimit time.Duration
}

// AddParty rings number and joins it to an extension's call of two once it
// answers. It returns once the number rings; Call.adding and the live call
// say how it goes on.
func (e *Engine) AddParty(ctx context.Context, callID, extensionID, number string, opts ...ControlOption) error {
	rule := controlRuleOf(opts)
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		return c.steer(opts, func() error { return c.addParty(l, number, rule) })
	}, opts...)
}

// CancelAdd stops ringing the party AddParty rings.
func (e *Engine) CancelAdd(ctx context.Context, callID, extensionID string, opts ...ControlOption) error {
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		if err := c.mayControl(l); err != nil {
			return err
		}
		if c.adding == nil {
			return ErrNotAdding
		}
		c.endAdd("")
		return nil
	}, opts...)
}

func (c *Call) addParty(x *Leg, number string, rule controlRule) error {
	if err := c.mayControl(x); err != nil {
		return err
	}
	if _, talking := c.app.(*Talk); !talking || c.MonitorOf() != nil {
		return ErrNotPossibleForThisCall
	}
	other := c.other(x)
	switch {
	case c.rec.Emergency:
		return ErrEmergencyCall
	case other == nil:
		return ErrNotTwoParties
	case c.adding != nil:
		return ErrAddInProgress
	case c.move != nil:
		return ErrMoveInProgress
	case c.holder != nil && c.holder != x:
		return ErrHeldByOther
	case x.Device.ExtensionID == "":
		return ErrNotParty
	}
	ctx, cancel := c.e.command()
	defer cancel()
	u, err := c.Directory().Extension(ctx, x.Device.ExtensionID)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	routing, err := c.e.routing(ctx)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	// A person who adds someone themselves places the call: it follows
	// their setting for the number on outside calls (P161 (1))
	decideFn := DecideOwn
	if rule.another {
		decideFn = Decide
	}
	d, err := decideFn(ctx, c.Directory(), routing, u, x.Device, number, false)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	if rule.isAsker(routing, d) {
		return ErrMayNotListen
	}
	a := &adding{by: x, d: d, wasLimit: c.limitFor}
	timeout := c.e.cfg.OutboundRingTimeout
	switch d.Kind {
	case DecideEmergency:
		return ErrAddEmergency
	case DecideInternal:
		if timeout, err = c.addExtension(a); err != nil {
			return err
		}
	case DecideOutbound:
		if reason := c.addRefusal(u, d.Number); reason != "" {
			return fmt.Errorf("%w: %s", ErrTransferRefused, reason)
		}
		a.party = Party{Number: d.Number}
		if d.HelpLine || c.helpLine {
			// Nobody learns the number; the call itself becomes one to a
			// help line once it joins (completeAddNow, #2670)
			a.party = Party{}
		}
		c.adding = a
		if !c.dialAddTrunk(a) {
			c.adding = nil
			c.takeBackAdd(a)
			return fmt.Errorf("%w: no_trunk", ErrTransferRefused)
		}
	default:
		return ErrTransferRefused
	}
	c.clearAddFailed()
	c.adding = a
	a.ring = c.e.after(timeout, func() {
		a.ring = nil
		if c.adding != a || c.ended || a.winner != nil {
			return
		}
		for _, l := range a.legs {
			c.Hangup(l, asterisk.CauseNormal, LegNoAnswer)
		}
		c.endAdd(AddNoAnswer)
		c.saveIfDirty()
	})
	c.Logger().Info("adding a party to the call", "by", x.Channel, "number", c.e.loggable(number), "kind", d.Kind)
	c.dirty = true
	c.publish(LiveCallChanged)
	return nil
}

// addExtension rings the devices of the person a.d leads to and returns
// how long they ring.
func (c *Call) addExtension(a *adding) (time.Duration, error) {
	dest := a.d.Destination
	if dest.Kind != DestinationExtension {
		return 0, ErrNotAddable
	}
	target := dest.Extension
	for _, p := range c.parties {
		if p.Device.ExtensionID == target.ID {
			return 0, ErrNotAddable
		}
	}
	app := c.e.cfg.Route(c, dest)
	if app == nil {
		return 0, ErrTransferRefused
	}
	direct, ok := app.(DirectRing)
	if !ok {
		return 0, ErrNotAddable
	}
	ring, wake, timeout := direct.DirectRing(c)
	if !ring {
		return 0, ErrPartyAway
	}
	if t := c.e.features().TransferRingTimeout; t > 0 {
		timeout = t
	}
	if timeout <= 0 {
		timeout = c.e.cfg.RingTimeout
	}
	a.extension = target.ID
	a.party = Party{ExtensionID: target.ID, Extension: target.Number, Name: target.Name, Number: target.Number}
	ctx, cancel := c.e.command()
	devices, err := c.Directory().Devices(ctx, target.ID)
	cancel()
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	shown := c.shownParty(a.by)
	woken := false
	for _, dev := range devices {
		known, on := endpointState(c, dev)
		if !known {
			continue
		}
		leg, err := c.dialAs(dev, timeout, nil, &shown)
		if err != nil {
			if !on {
				c.dropLeg(leg)
			}
			woken = wake && c.OfferWake(dev) || woken
			continue
		}
		a.legs = append(a.legs, leg)
		woken = wake && c.OfferSilentWake(dev) || woken
	}
	if len(a.legs) == 0 && !woken {
		return 0, ErrPartyAway
	}
	return timeout, nil
}

// addRefusal says why the call guard would refuse the outside leg of an
// added party. The call's own outside leg counts: the extension then has
// two outside calls at once in this one.
func (c *Call) addRefusal(u Extension, e164 string) string {
	return c.outsideRefusalWith(u, e164, nil, true)
}

// dialAddTrunk dials the added party through the next usable trunk and
// reports whether one rings.
func (c *Call) dialAddTrunk(a *adding) bool {
	for a.next < len(a.d.Trunks) {
		choice := a.d.Trunks[a.next]
		a.next++
		if choice.Skipped != "" || c.e.trunkUnusable(c, choice.TrunkID, false) != "" {
			continue
		}
		choice.added, choice.helpLine = true, a.d.HelpLine
		leg, err := c.dialTrunk(choice, a.d.Anonymous, nil, nil)
		c.Cancel("outbound")
		if errors.Is(err, ErrLimited) {
			return false
		}
		if err != nil {
			continue
		}
		a.legs = append(a.legs, leg)
		c.LeaveSilent(leg, a.d.Trunks[a.next:])
		return true
	}
	return false
}

// addEvent follows a leg that rings for the party being added.
func (c *Call) addEvent(leg *Leg) {
	a := c.adding
	if leg.State == LegUp && !leg.Gone {
		if a.winner == nil {
			a.winner = leg
			c.stopAddRinging(a, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
			c.completeAdd(a)
		}
		return
	}
	if !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, resultFor(leg))
	}
	if !leg.Gone {
		return
	}
	switch {
	case leg == a.winner:
		// They hung up while the call still waited for a recording to stop
		c.endAdd(AddNoAnswer)
		return
	case a.winner != nil:
		return
	case a.extension == "" && leg != a.legs[len(a.legs)-1]:
		// A line that was left: the next one has the call already
		return
	case a.extension == "":
		if leg.State != LegUp && leg.Failover() && c.dialAddTrunk(a) {
			return
		}
	case leg.Result == LegRejected:
		// Declined on one device: declined on all of them
		DeclineElsewhere(c, a.legs)
		c.endAdd(AddDeclined)
		return
	}
	reason := AddUnavailable
	for _, l := range a.legs {
		if !l.Gone {
			return
		}
		switch l.Result {
		case LegRejected:
			reason = AddDeclined
		case LegBusy:
			reason = AddBusy
		case LegNoAnswer:
			if reason == AddUnavailable {
				reason = AddNoAnswer
			}
		}
	}
	if len(c.addWakes(a)) > 0 {
		return
	}
	c.endAdd(reason)
}

// answerAdd rings a phone app that was woken for the party being added and
// whose person pressed Answer (AnswerPending). Its leg is one more of the
// party's; it rings for as long as they do.
func (c *Call) answerAdd(a *adding, dev Device, req AnswerPendingRequest) (AnswerPendingState, error) {
	if a.winner != nil {
		return AnswerPendingState{}, ErrCallNotRinging
	}
	ringing := slices.ContainsFunc(a.legs, func(l *Leg) bool { return !l.Gone && l.Device.ID == dev.ID })
	if ringing {
		return AnswerPendingState{}, ErrAnswerInProgress
	}
	if c.declinedWake[dev.ID] {
		return AnswerPendingState{}, ErrNotParty
	}
	if known, _ := endpointState(c, dev); !known {
		return AnswerPendingState{}, ErrDeviceOffline
	}
	shown := c.shownParty(a.by)
	leg, err := c.dialAs(dev, c.e.cfg.RingTimeout, map[string]string{"PJSIP_HEADER(add," + TakeHeader + ")": c.ID}, &shown)
	if err != nil {
		c.dropLeg(leg)
		return AnswerPendingState{}, ErrDeviceOffline
	}
	a.legs = append(a.legs, leg)
	return AnswerPendingState{CallID: c.ID, ExtensionID: req.ExtensionID, DepartmentID: c.rec.DepartmentID, DeviceID: dev.ID,
		State: MoveRinging, StartedAt: c.e.now()}, nil
}

// declineAddOn takes one woken phone app off the party being added, whose
// person declined on it; when no other device of theirs rings, they
// declined.
func (c *Call) declineAddOn(a *adding, deviceID string) {
	delete(c.wakeDevices, deviceID)
	if c.declinedWake == nil {
		c.declinedWake = make(map[string]bool)
	}
	c.declinedWake[deviceID] = true
	if len(c.addWakes(a)) == 0 && !slices.ContainsFunc(a.legs, func(l *Leg) bool { return !l.Gone }) {
		c.endAdd(AddDeclined)
		return
	}
	c.publish(LiveCallChanged)
}

func (a *adding) owns(l *Leg) bool { return slices.Contains(a.legs, l) }

// addWakes are the sleeping devices woken for the party being added.
func (c *Call) addWakes(a *adding) []string {
	var out []string
	for id, dev := range c.wakeDevices {
		if a.extension != "" && dev.ExtensionID == a.extension {
			out = append(out, id)
		}
	}
	return out
}

// completeAdd joins the party that answered. It may wait for a recording
// to stop and then runs again (guarded); a recording that does not stop
// refuses it, and the call stays a call of two.
func (c *Call) completeAdd(a *adding) {
	c.cancelTimer(&a.ring)
	c.e.guarded(context.Background(), func() error {
		if c.adding != a || c.ended {
			return nil
		}
		return c.completeAddNow(a)
	}, func(err error) {
		if err == nil || c.adding != a || c.ended {
			return
		}
		c.Logger().Info("nobody joined the call", "err", err)
		nl := a.winner
		// The leg hears why before it is hung up
		a.legs = slices.DeleteFunc(a.legs, func(l *Leg) bool { return l == nl })
		c.turnAway(nl)
		c.endAdd(AddError)
		c.saveIfDirty()
	})
}

func (c *Call) completeAddNow(a *adding) error {
	x, nl := a.by, a.winner
	if k := c.consult; k != nil && !nl.Gone && !x.Gone {
		return c.consultAnswered(k, a)
	}
	other := c.other(x)
	if nl.Gone || x.Gone || other == nil || !c.isParty(x) {
		c.endAdd(AddNoAnswer)
		return nil
	}
	if err := c.beforePartyChange(false); err != nil {
		refusedChange(err, c)
		return err
	}
	// Before anyone hears the help line: this ends recording and listening
	c.helpLineFor(a.d)
	c.presentAs(nl)
	if err := c.addToBridge(nl); err != nil {
		c.endAdd(AddError)
		c.partiesChanged()
		return nil
	}
	nl.Result = LegAnswered
	c.startOutside(nl, nl.outside)
	c.syncLeg(nl)
	c.adding = nil
	c.dropAddWakes(a)
	if h := c.holder; h != nil {
		// Whoever held the call through the API talks with both now
		c.stopBridgeMOH()
		c.holder = nil
		_ = c.addToBridge(h)
	}
	if x.held {
		// Their phone still holds the call: it hears both once it takes
		// the call off hold, and the other party no more music
		c.unholdFor(other)
	}
	c.handedOn = true
	c.builder = x
	c.closeSegment(string(LegMerged))
	c.parties = append(c.parties, nl)
	c.openTalk()
	if nl.Trunk != "" && c.limitFor > 0 && (c.limit == nil || c.e.now().Add(c.limitFor).Before(c.limitEnds)) {
		// An outside party brings its longest duration
		c.stopDurationLimit()
		c.startDurationLimit()
	}
	c.Logger().Info("a party joined the call", "by", x.Channel, "leg", nl.Channel)
	c.publish(LiveCallChanged)
	c.save()
	if nl.Trunk != "" {
		c.sendTones(nl, a.d.Tones)
	}
	return nil
}

// stopAddRinging hangs up the legs that still ring for the added party.
func (c *Call) stopAddRinging(a *adding, cause asterisk.Cause, result LegResult) {
	for _, l := range a.legs {
		if l != a.winner {
			c.Hangup(l, cause, result)
		}
	}
}

// endAdd ends the adding without a new party; the call stays as it was.
// reason is why nobody joined, for the live call, or "" when nobody has to
// hear about it (a party cancelled it, the call moved on or ended).
func (c *Call) endAdd(reason string) {
	a := c.adding
	if a == nil {
		return
	}
	c.adding = nil
	c.cancelTimer(&a.ring)
	for _, l := range a.legs {
		c.Hangup(l, asterisk.CauseNormal, LegCancelled)
	}
	c.dropAddWakes(a)
	c.takeBackAdd(a)
	c.dirty = true
	if c.ended {
		return
	}
	if k := c.consult; k != nil && reason != "" {
		c.consultFailed(k, reason)
		return
	}
	if reason != "" {
		failed := &AddState{Party: a.party, State: AddFailed, Reason: reason}
		c.addFailed = failed
		c.addFailedTimer = c.e.after(addFailedShown, func() {
			c.addFailedTimer = nil
			if c.addFailed == failed && !c.ended {
				c.addFailed = nil
				c.publish(LiveCallChanged)
			}
		})
	}
	c.publish(LiveCallChanged)
}

// takeBackAdd puts the call's longest duration back to what it was before
// an outside number was added.
func (c *Call) takeBackAdd(a *adding) {
	if a.extension == "" {
		c.limitFor = a.wasLimit
	}
}

func (c *Call) dropAddWakes(a *adding) {
	ids := c.addWakes(a)
	for _, id := range ids {
		delete(c.wakeDevices, id)
	}
}

func (c *Call) clearAddFailed() {
	c.addFailed = nil
	c.cancelTimer(&c.addFailedTimer)
}

// addState is who is being added, for the live call; nil when nobody is.
func (c *Call) addState() *AddState {
	switch {
	case c.adding != nil:
		return &AddState{Party: c.adding.party, State: AddRinging}
	case c.addFailed != nil:
		s := *c.addFailed
		return &s
	}
	return nil
}
