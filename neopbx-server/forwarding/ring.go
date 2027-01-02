package forwarding

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The tones the engine plays, until it stops them: AckTone confirms a
// status dial code, AnnounceTone tells the person on their mobile to press
// 1 to take the call. Spoken prompts replace them once the prompt sets
// exist.
const (
	AckTone      = 1400.0
	AnnounceTone = 2400.0
)

// ringer is the application that rings an extension by its status: its
// devices, its mobile, or both, and applies the status rules when nobody
// answers, the extension is busy or no device is registered. With
// mobileOnly it is the destination my_mobile: it rings the mobile and
// gives up when nobody takes the call there.
type ringer struct {
	o    *options
	ext  engine.Extension
	self engine.Ref
	st   State
	prof Profile

	mobileOnly bool
	devices    bool
	mobile     *engine.Decision
	timeout    time.Duration
	// ringFor is the ring time a caller set (SetRingTimeout), such as a
	// blind transfer's; zero takes the status's.
	ringFor time.Duration
	caller  Caller
	// rebounded: nobody took the call where an exception sent it, and it
	// rings here now, past the exceptions.
	rebounded bool
	// unregistered is set when the devices should ring but none is
	// online.
	unregistered bool
	wake         bool

	legs       []*engine.Leg
	mobiles    []*engine.Leg
	mobileLeg  *engine.Leg
	nextTrunk  int
	confirming bool
	announce   asterisk.PlaybackID
	winner     *engine.Leg
	leave      engine.LegResult
	// declined is set when one device declined the call: the others and
	// the mobile stop as declined elsewhere.
	declined bool
	// forced is set when the status rings no device and they ring all the
	// same, because the emergency service may be calling back: what then
	// follows is the no-answer rule the status would have taken at once.
	forced bool
	// others is set when whoever has the extension is on an emergency call
	// and only somebody else rings: a person who made an emergency call from
	// it before, for the emergency service calling back (#2882). Nobody of
	// them there is this extension's busy rule.
	others bool
	// ends is when the ring time runs out, for the adoption snapshot.
	ends time.Time
}

// RingingLegs reports the devices that ring, for a server restart
// (engine.RingTakeover): only while devices alone ring, with no mobile, no
// confirmation or announcement, no winner and no decline.
func (r *ringer) RingingLegs() ([]*engine.Leg, time.Time, bool) {
	if r.mobileOnly || !r.devices || r.mobileLeg != nil || len(r.mobiles) > 0 || r.confirming || r.announce != "" ||
		r.winner != nil || r.declined {
		return nil, time.Time{}, false
	}
	return r.legs, r.ends, true
}

// TakeOver goes on with devices that ring already after a server restart
// (engine.RingTakeover): the status's profile decides what follows no
// answer, as if this ringer had dialled them.
func (r *ringer) TakeOver(c *engine.Call, legs []*engine.Leg, ends time.Time) {
	r.caller = callerClass(c)
	status := r.st.Current(c.Now())
	r.prof = r.st.Profile(status)
	r.devices, r.forced = true, c.MayBeCallBack() && (!r.prof.RingDevices || status == DND)
	r.others = c.MayBeCallBack() && r.onEmergencyCall(c)
	r.legs, r.ends = append([]*engine.Leg(nil), legs...), ends
	for _, l := range legs {
		if l.State == engine.LegUp && !l.Gone {
			r.winner = l
			c.Connect(l)
			return
		}
	}
	r.timeout = max(ends.Sub(c.Now()), 0)
	c.After("ring", r.timeout)
}

// Name returns "ring_extension", or "ring_mobile" for my_mobile.
func (r *ringer) Name() string {
	if r.mobileOnly {
		return "ring_mobile"
	}
	return "ring_extension"
}

// KeepsBridgeMusic: the caller waits here with the music (engine.BridgeMusicKeeper).
func (r *ringer) KeepsBridgeMusic() bool { return true }

// callerClass says whether a call came from the outside world.
func callerClass(c *engine.Call) Caller {
	if c.Caller().Trunk != "" {
		return External
	}
	return Internal
}

// Enter applies the exceptions, the busy check and the status, then rings.
func (r *ringer) Enter(c *engine.Call) {
	r.caller = callerClass(c)
	r.leave = engine.LegCancelled
	now := c.Now()
	if r.mobileOnly {
		r.ring(c)
		return
	}
	rec := c.Record()
	number := rec.From.Number
	if r.caller == Internal && rec.From.Extension != "" {
		number = rec.From.Extension
	}
	// The emergency service may be calling back: nothing the person set
	// takes the call away before their devices rang
	onEmergency := r.onEmergencyCall(c)
	r.others = onEmergency && r.callsBackSomebodyElse(c)
	callBack := c.MayBeCallBack() && (!onEmergency || r.others)
	local := r.st.local(now)
	state, known := c.ScheduleState(r.st.Schedule)
	var plan *numbering.Plan
	if routing, err := c.Routing(); err == nil && routing != nil {
		plan = routing.Plan
	}
	if t, on := r.st.forward(CaseAll); on && !r.rebounded && !callBack && !r.isCaller(c, t) {
		if r.callForward(c, t, CaseAll, "") {
			return
		}
	}
	for _, x := range r.st.Exceptions {
		if !r.rebounded && !callBack && x.matches(plan, number, rec.DID) && x.Hours.Holds(state, known, local) {
			if x.Rebound {
				c.AddRebound(r.self, &ringer{o: r.o, ext: r.ext, self: r.self, st: r.st}, r.ringFor)
			}
			r.forward(c, x.Destination, "exception", "", engine.OutcomeNoRoute)
			return
		}
	}
	status := r.st.Current(now)
	r.prof = r.st.Profile(status)
	if r.others {
		r.devices, r.timeout = true, r.o.ringTime(r.prof, r.ext)
		c.Logger().Info("the emergency service may be calling back: it rings the person who called and not who has the extension, who is on an emergency call", "extension", r.ext.ID)
		r.ring(c)
		return
	}
	if onEmergency || !callBack && !r.prof.AcceptMultipleCalls && c.ExtensionOnCall(r.ext.ID) {
		r.apply(c, Busy, "")
		return
	}
	r.devices = r.prof.RingDevices && status != DND
	if callBack && !r.devices {
		r.devices, r.forced = true, true
		c.Logger().Info("the emergency service may be calling back: the devices ring whatever the status says", "extension", r.ext.ID)
	}
	if r.prof.RingMobile && status != DND && r.st.MobileNumber != "" {
		if d, why := decideOutside(c, r.ext, r.st.MobileNumber); why == "" {
			r.mobile = &d
		} else {
			c.Logger().Info("the mobile does not ring", "extension", r.ext.ID, "reason", why)
		}
	}
	r.timeout = r.o.ringTime(r.prof, r.ext)
	if r.ringFor > 0 {
		r.timeout = r.ringFor
	}
	r.ring(c)
}

// isCaller reports whether a call comes from the one it would be forwarded to,
// or was transferred by them: the person who takes the calls still reaches the
// one who forwards them.
func (r *ringer) isCaller(c *engine.Call, t Target) bool {
	from := c.Record().From
	if t.Kind == KindExternal {
		return r.caller == External && from.Number == t.ID
	}
	return r.caller == Internal && from.ExtensionID == t.ID || c.TransferredBy() == t.ID
}

// callsBackSomebodyElse reports whether the call may be the emergency service
// calling back a person who does not have the extension any more.
func (r *ringer) callsBackSomebodyElse(c *engine.Call) bool {
	if !c.MayBeCallBack() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	devs, err := c.CallBackDevices(ctx, r.ext.ID)
	if err != nil {
		c.Logger().Error("could not list the devices for the call back", "extension", r.ext.ID, "err", err)
	}
	return len(devs) > 0
}

// onEmergencyCall reports whether a call is for a person who is on an
// emergency call themselves. It takes their busy rule, whoever calls and
// whatever their status says about a second call: answered, it would put
// the emergency call on hold. It rings everyone else.
func (r *ringer) onEmergencyCall(c *engine.Call) bool {
	return c.ExtensionInEmergencyCall(r.ext.ID)
}

// DirectRing says how the devices ring for a call that joins the person to
// others (engine.DirectRing): by their status, without the mobile, the
// exceptions and the rules that follow no answer. Added to a call that may
// be the emergency service calling back, the devices ring whatever the
// status says, as for a call straight to the person.
func (r *ringer) DirectRing(c *engine.Call) (ring, wake bool, timeout time.Duration) {
	status := r.st.Current(c.Now())
	p := r.st.Profile(status)
	onEmergency := r.onEmergencyCall(c)
	callBack := c.MayBeCallBack() && !onEmergency
	ring = !r.mobileOnly && !onEmergency && (callBack || p.RingDevices && status != DND && (p.AcceptMultipleCalls || !c.ExtensionOnCall(r.ext.ID)))
	return ring, p.Push || callBack, r.o.ringTime(p, r.ext)
}

var _ engine.DirectRing = (*ringer)(nil)

// ring dials the devices that are online and the mobile.
func (r *ringer) ring(c *engine.Call) {
	if r.devices {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		list := c.DevicesToRing
		if r.others {
			list = c.CallBackDevices
		}
		devs, err := list(ctx, r.ext.ID)
		cancel()
		if err != nil {
			c.Logger().Error("could not list the extension's devices", "extension", r.ext.ID, "err", err)
		}
		for _, dev := range devs {
			known, on := c.EndpointState(dev)
			if !known {
				continue
			}
			leg, err := c.Dial(dev, r.timeout)
			if err != nil && !on {
				// Not registered: Asterisk has no contact to dial, and
				// the device never rang.
				c.DropLeg(leg)
				r.wake = c.OfferWake(dev) || r.wake
				continue
			}
			r.legs = append(r.legs, leg)
			// A registered phone app that has been silent may be frozen (#868).
			r.wake = c.OfferSilentWake(dev) || r.wake
		}
		r.unregistered = len(r.legs) == 0 && !r.wake
	}
	if r.mobile != nil {
		r.dialMobile(c)
	}
	if r.alive() == 0 && !r.wake {
		switch {
		case r.mobileOnly:
			c.GiveUp(engine.OutcomeUnavailable, asterisk.CauseSubscriberAbsent)
		case r.devices:
			r.apply(c, Unregistered, "")
		default:
			// The status rings nothing: the call takes the no-answer
			// rule at once.
			r.apply(c, NoAnswer, "")
		}
		return
	}
	c.RingCaller()
	c.StartRinging(r.ext.ID)
	r.ends = c.Now().Add(r.timeout)
	c.AfterDials("ring", r.timeout)
}

// dialMobile tries the next usable trunk of the mobile's decision.
func (r *ringer) dialMobile(c *engine.Call) {
	r.mobile.Trunks = c.Servers(r.mobile.Trunks)
	for r.nextTrunk < len(r.mobile.Trunks) {
		choice := r.mobile.Trunks[r.nextTrunk]
		r.nextTrunk++
		if choice.Skipped != "" {
			continue
		}
		if why := c.LineUnusable(choice); why != "" {
			c.Logger().Info("trunk skipped for the mobile", "trunk", choice.TrunkID, "second_server", choice.Second, "reason", why)
			continue
		}
		choice.MobileOf = r.ext
		leg, err := c.DialTrunk(choice, false)
		if errors.Is(err, engine.ErrLimited) {
			// A call limit against toll fraud holds for the mobile too
			// (#461): the devices ring without it.
			c.Logger().Warn("the mobile does not ring", "extension", r.ext.ID, "err", err)
			break
		}
		if err != nil {
			continue
		}
		r.mobileLeg = leg
		r.mobiles = append(r.mobiles, leg)
		c.LeaveSilent(leg, r.mobile.Trunks[r.nextTrunk:])
		return
	}
	r.mobileLeg = nil
}

func (r *ringer) alive() int {
	n := 0
	for _, l := range r.legs {
		if !l.Gone {
			n++
		}
	}
	if r.mobileLeg != nil && !r.mobileLeg.Gone {
		n++
	}
	return n
}

func (r *ringer) owns(l *engine.Leg) bool {
	for _, m := range r.legs {
		if m == l {
			return true
		}
	}
	return false
}

// Event follows the caller, the devices and the mobile.
func (r *ringer) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg == c.Caller() {
		if leg.Gone {
			c.End(engine.OutcomeCancelled, engine.EndedByCaller, asterisk.CauseNormal)
		}
		return
	}
	if leg != nil && leg == r.mobileLeg {
		r.mobileEvent(c, leg, ev)
		return
	}
	if !r.owns(leg) {
		return
	}
	if r.winner == nil && !r.declined && c.TakeRedirect(leg, r.ext) {
		// The device's forward key sent the call on (#282)
		return
	}
	if leg.State == engine.LegUp && !leg.Gone && r.winner == nil {
		r.winner = leg
		c.Connect(leg)
		return
	}
	if !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, "")
	}
	if leg.Gone {
		if leg.Result == engine.LegRejected && r.winner == nil && !r.declined {
			// Declined on one device: declined on all of them, the mobile
			// too (docs/own-devices.md).
			if leg.Device.ExtensionID == r.ext.ID && r.mobileLeg != nil {
				engine.DeclineElsewhere(c, []*engine.Leg{r.mobileLeg})
				r.mobileLeg = nil
			}
			if !c.DeclinedOn(leg, r.legs) && r.mobileLeg == nil {
				r.declined = true
				r.wake = false
			}
		}
		r.check(c)
		return
	}
	if _, ok := ev.(asterisk.ChannelStateChange); ok && leg.State == engine.LegRinging {
		c.SetRinging(r.ext.ID)
	}
}

// mobileEvent follows the mobile's leg: it is connected when it answers,
// or once the person pressed 1 when the mobile must confirm.
func (r *ringer) mobileEvent(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg.Gone {
		r.mobileLeg = nil
		if again, ok := c.DialOwnNumber(leg); ok {
			// The refused leg was no answer of the mobile's: it does not
			// count when nothing rings any more (check)
			r.mobileLeg = again
			r.mobiles = append(slices.DeleteFunc(r.mobiles, func(l *engine.Leg) bool { return l == leg }), again)
			return
		}
		if leg.State != engine.LegUp && leg.Failover() {
			r.dialMobile(c)
			if r.mobileLeg != nil {
				return
			}
		}
		r.check(c)
		return
	}
	if leg.State == engine.LegUp && r.winner == nil {
		if !r.st.MobileConfirm {
			r.winner = leg
			c.Connect(leg)
			return
		}
		if !r.confirming {
			r.confirming = true
			r.announce, _ = c.Play(leg, toneMedia(AnnounceTone))
			c.After("confirm", r.o.confirmTime)
			return
		}
		if d, ok := ev.(asterisk.ChannelDTMF); ok {
			c.Cancel("confirm")
			if d.Digit == "1" {
				r.stopAnnounce(c)
				r.winner = leg
				c.Connect(leg)
				return
			}
			c.Hangup(leg, asterisk.CauseNormal, engine.LegRejected)
		}
		return
	}
	if leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, "")
	}
}

func (r *ringer) stopAnnounce(c *engine.Call) {
	if r.announce == "" {
		return
	}
	id := r.announce
	r.announce = ""
	c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
}

// check applies the rules once nothing rings any more.
func (r *ringer) check(c *engine.Call) {
	if r.alive() > 0 || r.winner != nil || c.Ended() || r.wake {
		return
	}
	busy, noAnswer := false, false
	for _, l := range append(append([]*engine.Leg(nil), r.legs...), r.mobiles...) {
		switch l.Result {
		case engine.LegBusy, engine.LegRejected:
			busy = true
		case engine.LegNoAnswer:
			noAnswer = true
		}
	}
	switch {
	case busy:
		r.apply(c, Busy, "busy")
	case noAnswer:
		r.apply(c, NoAnswer, "no_answer")
	default:
		r.apply(c, Unregistered, "unavailable")
	}
}

// Timer ends the ringing, the mobile's confirmation and the mobile's own
// ring time.
func (r *ringer) Timer(c *engine.Call, name string) {
	switch name {
	case "ring":
		r.leave = engine.LegNoAnswer
		r.apply(c, NoAnswer, "no_answer")
	case "confirm":
		if r.mobileLeg != nil {
			c.Hangup(r.mobileLeg, asterisk.CauseNormal, engine.LegNoAnswer)
		}
	case "outbound":
		if r.mobileLeg != nil && r.mobileLeg.State != engine.LegUp {
			c.Hangup(r.mobileLeg, asterisk.CauseNormal, engine.LegNoAnswer)
		}
	}
}

// Leave stops what still rings.
func (r *ringer) Leave(c *engine.Call) {
	c.StopRingingCaller()
	r.stopAnnounce(c)
	legs := append([]*engine.Leg(nil), r.legs...)
	if r.mobileLeg != nil {
		legs = append(legs, r.mobileLeg)
	}
	for _, l := range legs {
		if l == r.winner || l.Gone {
			continue
		}
		if r.winner != nil || c.PickedUp() {
			c.Hangup(l, asterisk.CauseAnsweredElsewhere, engine.LegAnsweredElsewhere)
		} else {
			c.Hangup(l, asterisk.CauseNormal, r.leave)
		}
	}
}

// outcomeOf is how a call ends when a condition forwards it nowhere.
func outcomeOf(cond Condition) (engine.Outcome, asterisk.Cause) {
	switch cond {
	case Busy:
		return engine.OutcomeBusy, asterisk.CauseBusy
	case Unregistered:
		return engine.OutcomeUnavailable, asterisk.CauseSubscriberAbsent
	}
	return engine.OutcomeNoAnswer, asterisk.CauseNoAnswer
}

// apply takes the status rule of a condition for the caller's class.
// closing is the result of the segment that ends (the ringing); "" when
// nothing rang.
func (r *ringer) apply(c *engine.Call, cond Condition, closing string) {
	if cond == NoAnswer && c.AwaitPendingAnswer("", func() { r.apply(c, cond, closing) }) {
		// A woken phone whose person pressed Answer still connects.
		return
	}
	if r.forced && cond == Unregistered {
		cond = NoAnswer
	}
	if r.others {
		cond = Busy
	}
	outcome, cause := outcomeOf(cond)
	if r.mobileOnly {
		c.GiveUp(outcome, cause)
		return
	}
	if over, on := r.st.over(r.prof, cond, r.caller); on {
		if r.callForward(c, over, string(cond), closing) {
			return
		}
		closing = "" // the refused forward ended the ringing's segment
	}
	t := r.prof.Forward.For(cond).For(r.caller)
	if t == nil {
		c.GiveUp(outcome, cause)
		return
	}
	if t.Kind == KindBusy {
		c.AddSegment(engine.SegmentForward, r.ext.ID, closing, string(cond))
		if c.Rebound(engine.OutcomeBusy) {
			return
		}
		c.End(engine.OutcomeBusy, engine.EndedBySystem, asterisk.CauseBusy)
		return
	}
	r.forward(c, *t, string(cond), closing, outcome)
}

// callForward sends the call where one of the person's call forwards says and
// reports whether it went. Where it cannot go (the call was there before or was
// forwarded too often, the target is gone or in another company, the caller or
// the person may not call it, a call limit, no line) it goes on here as
// without the forward, so nobody hears silence for a forward they know nothing
// of.
func (r *ringer) callForward(c *engine.Call, t Target, reason, closing string) bool {
	if t.Kind == KindExternal {
		d, why := decideOutside(c, r.ext, t.ID)
		if why == "" {
			why = c.OutsideRefusal(r.ext, d)
		}
		if why != "" {
			c.AddSegment(engine.SegmentForward, r.ext.ID, closing, "failed")
			c.Logger().Warn("a call forward is refused, the call goes on without it", "extension", r.ext.ID, "case", reason, "reason", why)
			return false
		}
	}
	if !r.send(c, t, reason, closing) {
		c.Logger().Warn("a call forward is refused, the call goes on without it", "extension", r.ext.ID, "case", reason)
		return false
	}
	return true
}

// forward sends the call to a target, unless the call was there before or
// was forwarded too often; then it ends with outcome.
func (r *ringer) forward(c *engine.Call, t Target, reason, closing string, outcome engine.Outcome) {
	if !r.send(c, t, reason, closing) {
		_, cause := outcomeOf(Condition(reason))
		c.GiveUp(outcome, cause)
	}
}

// send is forward without an end: it reports false when the call cannot go to
// the target, and leaves it here.
func (r *ringer) send(c *engine.Call, t Target, reason, closing string) bool {
	ref := engine.Ref{Kind: engine.DestinationKind(t.Kind), ID: t.ID}
	if t.Kind == KindMyMobile {
		ref.ID = r.ext.ID
	}
	if t.Kind == KindBusy {
		c.AddSegment(engine.SegmentForward, r.ext.ID, closing, reason)
		c.End(engine.OutcomeBusy, engine.EndedBySystem, asterisk.CauseBusy)
		return true
	}
	if why := c.Forward(r.self, ref); why != "" {
		c.AddSegment(engine.SegmentForward, r.ext.ID, closing, why)
		c.Logger().Info("forward refused", "extension", r.ext.ID, "to", ref, "reason", why)
		return false
	}
	prev := c.Value(keyForwardedBy)
	c.SetValue(keyForwardedBy, r.ext)
	// A mailbox picks its greeting as it resolves
	c.SetValue(engine.ValueForwardReason, reason)
	app, err := c.Destinations().Application(c, ref)
	c.SetValue(engine.ValueForwardReason, nil)
	if err != nil || app == nil {
		c.SetValue(keyForwardedBy, prev)
		c.Logger().Warn("forward target does not resolve", "extension", r.ext.ID, "to", ref, "err", err)
		c.AddSegment(engine.SegmentForward, r.ext.ID, closing, "failed")
		return false
	}
	c.AddSegment(engine.SegmentForward, r.ext.ID, closing, reason)
	c.PassedTo(ref)
	c.Enter(app)
	return true
}

// matches reports whether an exception takes a call from a caller (an
// E.164 number, an extension number or "" for anonymous) to a DID. The
// caller pattern reads in any form, as a block's does (plan.MatchAnyForm).
func (x Exception) matches(plan *numbering.Plan, caller, did string) bool {
	if x.CallerPattern != "" && !plan.MatchAnyForm(x.CallerPattern, caller) {
		return false
	}
	return x.forNumber(did)
}

// forNumber reports whether an exception takes calls to a DID.
func (x Exception) forNumber(did string) bool { return x.DID == "" || x.DID == did }

var _ engine.TimedRing = (*ringer)(nil)

// SetRingTimeout implements engine.TimedRing: the devices ring for d
// instead of the status's ring time.
func (r *ringer) SetRingTimeout(d time.Duration) { r.ringFor = d }

// Rebounded implements engine.Rebounder: the extension rings by its status
// of now, past the exceptions.
func (r *ringer) Rebounded() { r.rebounded = true }

// RingsFor implements engine.RingsFor: the extension that rings, which is
// not the one the call was for when a rule sent it on.
func (r *ringer) RingsFor() engine.Ref { return r.self }

var (
	_ engine.RingTakeover = (*ringer)(nil)
	_ engine.RingsFor     = (*ringer)(nil)
	_ engine.Rebounder    = (*ringer)(nil)
)
