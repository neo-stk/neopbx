package ringgroups

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// devicesOf lists a user's devices that Asterisk knows and which of them are
// registered, also those whose registration Asterisk has not checked yet. An
// endpoint Asterisk does not know is omitted; any other error counts as
// online, so the dial decides (as the engine's RingExtension does).
// list is Directory().Devices, or Call.DevicesToRing for a call that rings:
// a page never reaches a device kept for the emergency service's call back.
func devicesOf(c *engine.Call, userID string, list func(context.Context, string) ([]engine.Device, error)) (known, online []engine.Device, err error) {
	ctx, cancel := quick()
	all, err := list(ctx, userID)
	cancel()
	if err != nil {
		return nil, nil, err
	}
	for _, dev := range all {
		there, on := c.EndpointState(dev)
		if !there {
			continue
		}
		known = append(known, dev)
		if on || c.Dialable(dev) {
			online = append(online, dev)
		}
	}
	return known, online, nil
}

// of are the devices of the extension itself, without the ones a possible call
// back of the emergency service rings as well.
func of(devices []engine.Device, extensionID string) []engine.Device {
	return slices.DeleteFunc(slices.Clone(devices), func(d engine.Device) bool { return d.ExtensionID != extensionID })
}

// inCall reports whether any of the devices is in another call.
func inCall(c *engine.Call, devices []engine.Device) bool {
	for _, d := range devices {
		if c.DeviceInCall(d.ID) {
			return true
		}
	}
	return false
}

func ringCaller(c *engine.Call) { c.RingCaller() }

// The results of a member's journal segment.
const (
	resultAnswered          = "answered"
	resultAnsweredElsewhere = "answered_elsewhere"
	resultNoAnswer          = "no_answer"
	resultBusy              = "busy"
	resultUnavailable       = "unavailable"
	resultCancelled         = "cancelled"
	// valueVisits counts the ring groups a call entered (#364)
	valueVisits = "ring_group.visits"
	// resultInCall: the member was in another call and was not rung.
	resultInCall = "in_call"
	// resultStatus: the member's status refuses ring group calls.
	resultStatus = "status"
)

// memberRing is one member whose devices ring.
type memberRing struct {
	id       string
	legs     []*engine.Leg
	wake     []string
	start    time.Time
	closed   bool
	declined bool
}

func (m *memberRing) alive() bool {
	if len(m.wake) != 0 {
		return true
	}
	for _, l := range m.legs {
		if !l.Gone {
			return true
		}
	}
	return false
}

// result says how the member's ringing ended once every leg is gone.
func (m *memberRing) result() string {
	busy, noAnswer := false, false
	for _, l := range m.legs {
		switch l.Result {
		case engine.LegBusy, engine.LegRejected:
			busy = true
		case engine.LegNoAnswer:
			noAnswer = true
		}
	}
	switch {
	case busy:
		return resultBusy
	case noAnswer:
		return resultNoAnswer
	}
	return resultUnavailable
}

// ringGroupApp rings the members of a ring group by its strategy. Each
// member rings all of its registered devices at once, as a call to the
// extension does. A member who is in a call, whose status refuses ring
// group calls (Availability), who has no registered device, or who is the
// caller is left out. Members do not follow their own forwarding: when
// nobody answers, the call goes to the group's no-answer destination,
// else it ends with no_answer. Each member rung leaves a journal segment
// ring_group_member with its result.
type ringGroupApp struct {
	rt *Runtime
	g  RingGroup

	order   []string // members to ring, user ids, in the order they ring
	next    int
	rings   []*memberRing
	winner  *engine.Leg
	busy    int // members left out or rung that were busy
	tried   int
	leaving string // the segment result of members that still ring when the app leaves
	step    int    // counts the members a hunt rang, so a held timer of an earlier one does nothing
}

func (a *ringGroupApp) Name() string { return "ring_group" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (a *ringGroupApp) KeepsBridgeMusic() bool { return true }

// ref is the group as the target of its members' journal segments, which
// the reports read.
func (a *ringGroupApp) ref() engine.Ref {
	return engine.Ref{Kind: engine.DestinationKind(KindRingGroup), ID: idText(a.g.ID)}
}

func (a *ringGroupApp) ringTime() time.Duration { return time.Duration(a.g.RingSeconds) * time.Second }

func (a *ringGroupApp) Enter(c *engine.Call) {
	// A call enters at most maxDestinationHops ring groups, however it
	// comes back to one: straight from another group, through a queue, a
	// menu or a forward (#364)
	visits, _ := strconv.Atoi(c.StringValue(valueVisits))
	visits++
	c.SetValue(valueVisits, strconv.Itoa(visits))
	if visits > maxDestinationHops {
		c.Logger().Warn("the call went through too many ring groups", "ring_group", a.g.ID, "visits", visits)
		c.GiveUp(engine.OutcomeNoAnswer, asterisk.CauseNoAnswer)
		return
	}
	// The group's office hours come first: outside them the call goes
	// where they say without ringing a member (#316)
	if _, other := c.Hours(a.g.OfficeHours.Engine()); !other.IsZero() {
		c.SendToFrom(idText(a.g.DepartmentID), other)
		return
	}
	c.NameCallee(a.g.Name)
	a.leaving = resultCancelled
	caller := c.From().ExtensionID
	ctx, cancel := quick()
	defer cancel()
	for _, m := range a.g.Members {
		id := idText(m.ExtensionID)
		if id == caller {
			continue
		}
		if _, err := c.Directory().Extension(ctx, id); err != nil {
			continue // a disabled extension is no user of the engine
		}
		if !c.MayReach(engine.Ref{Kind: engine.DestinationExtension, ID: id}) {
			// A member that moved to another company is not rung.
			a.skip(c, id, engine.ForwardRefused)
			continue
		}
		a.tried++
		if !c.MayBeCallBack() && !a.rt.takes(id) {
			a.skip(c, id, resultStatus)
			continue
		}
		a.order = append(a.order, id)
	}
	if a.g.Strategy == StrategyHunt && len(a.order) > 1 {
		start := a.rt.intn(len(a.order))
		a.order = append(a.order[start:], a.order[:start]...)
	}
	if a.g.Strategy == StrategyRingAll {
		rang := false
		for _, id := range a.order {
			if a.ring(c, id, a.ringTime()) {
				rang = true
			}
		}
		if c.Ended() {
			return
		}
		if !rang {
			a.noAnswer(c)
			return
		}
		ringCaller(c)
		c.SetRinging("")
		c.AfterDials("ring", a.ringTime())
		a.live(c, "ringing")
		return
	}
	a.advance(c)
}

// skip writes the segment of a member that was not rung.
func (a *ringGroupApp) skip(c *engine.Call, id, result string) {
	now := c.Now()
	if result == resultInCall {
		a.busy++
	}
	c.AppendSegment(engine.Segment{Kind: segmentMember, ExtensionID: id, StartedAt: now, EndedAt: now, Result: result, Target: a.ref()})
}

// ring dials the registered devices of a member. It reports false, after
// writing the member's segment, when none could be dialled.
func (a *ringGroupApp) ring(c *engine.Call, id string, timeout time.Duration) bool {
	all, online, err := devicesOf(c, id, c.DevicesToRing)
	if err != nil {
		c.Logger().Error("could not list a member's devices", "extension", id, "err", err)
		a.skip(c, id, resultUnavailable)
		return false
	}
	if own := of(all, id); inCall(c, own) {
		// The member's own calls hold off the group's, not a possible call
		// back to somebody who made an emergency call here
		others := func(d engine.Device) bool { return d.ExtensionID == id }
		if len(own) == len(all) {
			a.skip(c, id, resultInCall)
			return false
		}
		all, online = slices.DeleteFunc(slices.Clone(all), others), slices.DeleteFunc(slices.Clone(online), others)
	}
	m := &memberRing{id: id, start: c.Now()}
	for _, dev := range all {
		if !slices.Contains(online, dev) && c.OfferWake(dev) {
			m.wake = append(m.wake, dev.ID)
		}
	}
	for _, dev := range online {
		leg, err := c.Dial(dev, timeout)
		if err != nil {
			if _, on := c.EndpointState(dev); !on {
				// It had no registration after all and never rang
				c.DropLeg(leg)
				if c.OfferWake(dev) {
					m.wake = append(m.wake, dev.ID)
				}
				continue
			}
		}
		m.legs = append(m.legs, leg)
		// A registered phone app that has been silent may be frozen (#868).
		if c.OfferSilentWake(dev) {
			m.wake = append(m.wake, dev.ID)
		}
	}
	if !m.alive() {
		m.closed = true
		c.AppendSegment(engine.Segment{Kind: segmentMember, ExtensionID: id, StartedAt: m.start, EndedAt: c.Now(), Result: resultUnavailable, Target: a.ref()})
		return false
	}
	a.rings = append(a.rings, m)
	return true
}

// advance rings the next member of a hunt, or gives up after the last.
func (a *ringGroupApp) advance(c *engine.Call) {
	for a.next < len(a.order) {
		id := a.order[a.next]
		a.next++
		if a.ring(c, id, a.ringTime()) {
			a.step++
			ringCaller(c)
			c.SetRinging("")
			c.AfterDials("member", a.ringTime())
			a.live(c, "ringing")
			return
		}
	}
	a.noAnswer(c)
}

func (a *ringGroupApp) owner(l *engine.Leg) *memberRing {
	for _, m := range a.rings {
		for _, ml := range m.legs {
			if ml == l {
				return m
			}
		}
	}
	return nil
}

// finish writes a member's segment once.
func (a *ringGroupApp) finish(c *engine.Call, m *memberRing, result string) {
	if m.closed {
		return
	}
	m.closed = true
	if result == resultBusy {
		a.busy++
	}
	c.AppendSegment(engine.Segment{Kind: segmentMember, ExtensionID: m.id, StartedAt: m.start, EndedAt: c.Now(), Result: result, Target: a.ref()})
}

func (a *ringGroupApp) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg == c.Caller() {
		if leg.Gone {
			a.live(c, "cancelled")
			c.End(engine.OutcomeCancelled, engine.EndedByCaller, asterisk.CauseNormal)
		}
		return
	}
	m := a.owner(leg)
	if m == nil {
		return
	}
	if leg.State == engine.LegUp && !leg.Gone && a.winner == nil {
		a.winner = leg
		a.finish(c, m, resultAnswered)
		a.leaving = resultAnsweredElsewhere
		a.rt.publish(EventRingGroupCall, map[string]string{"ring_group_id": idText(a.g.ID), "department_id": idText(a.g.DepartmentID),
			"call_id": c.ID, "state": "answered", "answered_by": m.id})
		c.Connect(leg)
		return
	}
	if !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, "")
	}
	if leg.Gone {
		if leg.Result == engine.LegRejected && a.winner == nil && !m.declined {
			if !c.DeclinedOn(leg, m.legs) {
				m.declined = true
				m.wake = nil
			}
		}
		if m.alive() || m.closed {
			return
		}
		a.memberDone(c, m)
		return
	}
	if _, ok := ev.(asterisk.ChannelStateChange); ok && leg.State == engine.LegRinging {
		c.SetRinging("")
	}
}

// memberDone goes on once no device of a member rings any more: the next
// member of a hunt, or the group's no answer after the last one of ring
// all. A woken phone of the member whose person pressed Answer holds it.
func (a *ringGroupApp) memberDone(c *engine.Call, m *memberRing) {
	if c.AwaitPendingAnswer(m.id, func() { a.memberDone(c, m) }) {
		return
	}
	if m.closed {
		return
	}
	a.finish(c, m, m.result())
	if a.g.Strategy == StrategyRingAll {
		for _, other := range a.rings {
			if other.alive() {
				a.live(c, "ringing")
				return
			}
		}
		a.noAnswer(c)
		return
	}
	c.Cancel("member")
	a.advance(c)
}

// stop hangs up every leg that still rings, the other devices of the
// member who answered too, and writes the segments still open.
func (a *ringGroupApp) stop(c *engine.Call, result string, legResult engine.LegResult, cause asterisk.Cause) {
	for _, m := range a.rings {
		for _, l := range m.legs {
			if l != a.winner && !l.Gone {
				c.Hangup(l, cause, legResult)
			}
		}
		a.finish(c, m, result)
	}
}

func (a *ringGroupApp) Timer(c *engine.Call, name string) {
	step := a.step
	if c.AwaitPendingAnswer("", func() {
		if a.step == step {
			a.Timer(c, name)
		}
	}) {
		// The ring time is over, but a woken phone whose person pressed
		// Answer still connects: the members' records stay open.
		return
	}
	switch name {
	case "ring":
		a.stop(c, resultNoAnswer, engine.LegNoAnswer, asterisk.CauseNormal)
		a.noAnswer(c)
	case "member":
		a.stop(c, resultNoAnswer, engine.LegNoAnswer, asterisk.CauseNormal)
		for _, m := range a.rings {
			c.EndWake(m.wake)
		}
		a.advance(c)
	}
}

// noAnswer sends the call to the group's no-answer destination, or gives
// up.
func (a *ringGroupApp) noAnswer(c *engine.Call) {
	if c.Ended() || c.AwaitPendingAnswer("", func() { a.noAnswer(c) }) {
		return
	}
	a.stop(c, resultNoAnswer, engine.LegNoAnswer, asterisk.CauseNormal)
	a.live(c, "no_answer")
	outcome, cause := engine.OutcomeNoAnswer, asterisk.CauseNoAnswer
	if a.tried > 0 && a.busy == a.tried {
		outcome, cause = engine.OutcomeBusy, asterisk.CauseBusy
	}
	if d := a.g.NoAnswer; d != nil {
		ref := engine.Ref{Kind: engine.DestinationKind(d.Kind), ID: d.ID}
		dept := ""
		if a.g.DepartmentID != 0 {
			dept = idText(a.g.DepartmentID)
		}
		if !c.MayReachFrom(dept, ref) {
			// Its no-answer destination lies in another company than the
			// ring group (#1783)
			c.Logger().Warn("the ring group's no-answer destination lies in another company", "ring_group", a.g.ID, "kind", d.Kind, "id", d.ID)
			c.GiveUp(outcome, cause)
			return
		}
		app, err := a.rt.next(c, ref)
		if err == nil && app != nil {
			c.EndRinging(string(outcome))
			c.PassedTo(ref)
			c.Enter(app)
			return
		}
		c.Logger().Warn("the ring group's no-answer destination does not resolve", "ring_group", a.g.ID, "kind", d.Kind, "id", d.ID, "err", err)
	}
	c.GiveUp(outcome, cause)
}

func (a *ringGroupApp) Leave(c *engine.Call) {
	c.StopRingingCaller()
	cause, legResult := asterisk.CauseNormal, engine.LegCancelled
	if a.winner != nil || c.PickedUp() {
		cause, legResult = asterisk.CauseAnsweredElsewhere, engine.LegAnsweredElsewhere
	}
	a.stop(c, a.leaving, legResult, cause)
}

func (a *ringGroupApp) PickedUp(c *engine.Call, leg *engine.Leg) {
	a.winner = leg
	a.leaving = resultAnsweredElsewhere
	for _, m := range a.rings {
		if m.id == leg.Device.ExtensionID {
			a.finish(c, m, resultAnswered)
			break
		}
	}
	a.rt.publish(EventRingGroupCall, map[string]string{"ring_group_id": idText(a.g.ID), "department_id": idText(a.g.DepartmentID),
		"call_id": c.ID, "state": "answered", "answered_by": leg.Device.ExtensionID})
	c.Connect(leg)
}

// live publishes the group's state: which members ring now.
func (a *ringGroupApp) live(c *engine.Call, state string) {
	var ringing []string
	for _, m := range a.rings {
		if !m.closed && m.alive() {
			ringing = append(ringing, m.id)
		}
	}
	a.rt.publish(EventRingGroupCall, map[string]string{"ring_group_id": idText(a.g.ID), "department_id": idText(a.g.DepartmentID),
		"call_id": c.ID, "state": state, "ringing": strings.Join(ringing, ",")})
}
