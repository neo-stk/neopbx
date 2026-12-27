package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// OutboundDial places a call to the outside world: it tries the trunks
// of a Decision in order. A trunk that is full, not registered, or that
// fails in a way that means "try elsewhere" (a 5xx answer, 408, no
// answer from the provider at all) gives way to the next one; a busy or
// refused call does not, because another provider would reach the same
// person. The first trunk whose call is answered wins and the call enters
// Talk.
//
// An emergency call skips the call limits and the registration check,
// and tries the next trunk after any failure, busy and refused included:
// it tries every trunk the decision lists, and it is never anonymous.
type OutboundDial struct {
	d         Decision
	emergency bool
	next      int
	leg       *Leg
	choice    TrunkChoice
	// second is the current line's other server, to try before the next
	// line (#213): its second, or its first for an emergency call on a
	// line that runs on its second; nil when there is none to try.
	second *TrunkChoice
	// reached are the lines whose hops the dial started, in order, and
	// ends when the ringing hop's time runs out: an emergency call keeps
	// them in its snapshot, so a fresh engine goes on from there (#2358).
	reached []string
	ends    time.Time
	// forExtension and forDevice are whom an emergency call's route was
	// built for (the caller, or who transferred the call to the number),
	// so a fresh engine builds the same route (#2358).
	forExtension, forDevice string
	// others are more live line legs of an emergency call a takeover found
	// besides leg; any of them may answer. doubtful are channels whose
	// emergency mark could not be read at the takeover: the next hop waits
	// for them until holdUntil. winner is the leg that answered (#2358).
	others    []*Leg
	doubtful  []asterisk.ChannelID
	holdUntil time.Time
	winner    *Leg
	// learnedAt is when a takeover gave the dial its last line leg: one that
	// cannot be read is given the pair wait from then, also when its ring
	// time was over already (staysAtRingTime).
	learnedAt time.Time
	// asks counts the questions at a ring time: only the last one's answer
	// counts. silence says that Asterisk answered nothing at the last one
	// (ringTimeOver).
	asks    int
	silence bool
	// leaving are the line legs whose hang-up at the ring time is out.
	leaving *leaving
	// left are the hops an emergency call left at the ring time without
	// an answer, in order. Once the route is through, the dial goes back
	// to them (again), the last one without the emergency ring time; a hop
	// left again then goes into left for one more round only if the last
	// one failed, so each round is shorter than the one before. pass
	// counts the rounds after the first, and limited says the ringing hop
	// rings for the emergency ring time only (#2264).
	left  []TrunkChoice
	again []TrunkChoice
	// plain is the hop just tried with the caller's location, for one more
	// attempt without it in the rest of its time (refusesLocation).
	plain   *TrunkChoice
	pass    int
	limited bool
	// asked is the leg with the location whose provider is asked for a sign of
	// life (hearLine), and dropped the one whose hang-up is out because none came
	// (dropSilent).
	asked, dropped *Leg
	// silent are the hops whose dial Asterisk did not answer. Once no other hop
	// is left they are dialled once more when it answers, until silentUntil (#3015).
	silent      []TrunkChoice
	silentUntil time.Time
	// checking is set while the last hop is checked again (checkLast), for the
	// checks-th time and until checkUntil at most.
	checking   bool
	checks     int
	checkUntil time.Time
}

// lineLegs are the dial's live line legs: its hop and the others.
func (o *OutboundDial) lineLegs() []*Leg {
	var out []*Leg
	if o.leg != nil && !o.leg.Gone {
		out = append(out, o.leg)
	}
	for _, l := range o.others {
		if !l.Gone {
			out = append(out, l)
		}
	}
	return out
}

// answer connects the caller to the leg that answered, and only then ends
// the dial's other line legs as answered elsewhere.
func (o *OutboundDial) answer(c *Call, leg *Leg) {
	o.winner = leg
	others := o.lineLegs()
	c.Connect(leg)
	c.whenConnected(func() {
		for _, l := range others {
			if l != leg && !l.Gone {
				c.hangupBeside(l, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
			}
		}
	})
}

// newEmergencyDial is the dial of an emergency call, with whom its route
// was built for.
func newEmergencyDial(d Decision, u Extension, dev Device) *OutboundDial {
	o := newOutboundDial(d, true)
	o.forExtension, o.forDevice = u.ID, dev.ID
	return o
}

func newOutboundDial(d Decision, emergency bool) *OutboundDial {
	return &OutboundDial{d: d, emergency: emergency}
}

// Name returns "outbound_dial".
func (o *OutboundDial) Name() string { return "outbound_dial" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (o *OutboundDial) KeepsBridgeMusic() bool { return true }

// Enter tries the first trunk.
func (o *OutboundDial) Enter(c *Call) {
	c.helpLineFor(o.d)
	c.traceDecision(o.d)
	c.RingCaller()
	o.tryNext(c)
	if told := c.e.cfg.EmergencyDialled; told != nil && o.emergency && !c.helpLine {
		dial := EmergencyDial{CallID: c.ID, Number: o.d.Number, ExtensionID: o.forExtension, DeviceID: o.forDevice, At: c.e.now()}
		if len(o.d.Trunks) > 0 {
			dial.CallerID = o.d.Trunks[0].CallerIDE164
		}
		told(dial)
	}
}

// EmergencyDial is a call to an emergency number as it went out: who
// dialled it, on which device, and the number it shows (E.164), which the
// emergency service calls back.
type EmergencyDial struct {
	CallID, Number, ExtensionID, DeviceID, CallerID string
	At                                              time.Time
}

// failover reports whether a failed call may try the next trunk: the
// provider could not take it (5xx, 408, no response, gone), as opposed to
// the person being busy or refusing.
func failover(cause asterisk.Cause, status asterisk.DialStatus) bool {
	switch status {
	case asterisk.DialCongestion, asterisk.DialUnavailable:
		return true
	case asterisk.DialBusy:
		return false
	}
	switch cause {
	case asterisk.CauseNoUserResponse, // 408
		asterisk.CauseDestinationOutOrder, // 502
		asterisk.CauseCongestion,          // 503
		asterisk.CauseFailure,             // 500
		41, 42, 47, 102,                   // temporary failure, switch congestion, resource unavailable, 504
		asterisk.CauseInterworking, 0:
		return true
	}
	return false
}

// Failover reports whether the leg failed in a way that lets its call try
// the next trunk (failover). For an outside call over a bridge, the other
// server saying that it has no route or does not take the number is one
// too: its lines are not ours (#443).
func (l *Leg) Failover() bool {
	return failover(l.Cause, l.DialStatus) ||
		l.outsideOverBridge && (l.Cause == asterisk.CauseUnallocated || l.Cause == asterisk.CauseNoRoute || l.Cause == causeRoutingError)
}

// refusesLocation reports whether a leg that carried the caller's location
// failed in a way the location may be the reason for. No provider says so in
// one way, and a refusal of the whole call (403, 404, 603) may mean only the
// location, so every failure counts but two: busy (486, 600), and a line that
// rang and got no answer. Asterisk says "no answer" for 480 and 483 as well;
// before anything rang those are refusals.
func refusesLocation(l *Leg) bool {
	switch {
	case l.Result == LegBusy, l.DialStatus == asterisk.DialBusy, l.Cause == asterisk.CauseBusy:
		return false
	case l.Result == LegNoAnswer:
		return l.RingingAt.IsZero() && !l.progress
	}
	return true
}

// locationSilence is how long a provider may stay silent on a call with the
// location: whoever takes a call says so at once (100 Trying). A silent one, or
// something between that drops the longer call, gets it again without the
// location. A provider that said anything has the line's whole time.
const locationSilence = 4 * time.Second

const locationTimer = "location"

// readsOn is how long Asterisk gets to read what the provider sent while it stood
// still, before it counts that nothing came. A standstill can end just as the
// question arrives, so Asterisk is always asked once more after that time, and
// its answer counts only when it comes as fast.
const readsOn = 250 * time.Millisecond

// hearLine asks Asterisk beside the loop whether the provider answered
// anything at all to the ringing leg with the location, and has the call go
// out without it if not. While Asterisk cannot say, or not whether the line is
// up, it asks again: a line that may have answered is not hung up.
func (o *OutboundDial) hearLine(c *Call) {
	leg := o.leg
	silent := func() bool {
		return !c.ended && c.app == Application(o) && o.leg == leg && leg != nil && !leg.Gone && o.dropped != leg &&
			leg.State != LegUp && leg.State != LegRinging
	}
	if !silent() || o.choice.Location == "" || o.asked == leg {
		return
	}
	o.asked = leg
	said := false
	ask := func(ctx context.Context, p asterisk.Port) error {
		heard, err := p.Variable(ctx, leg.Channel, "HANGUPCAUSE_KEYS()")
		if said = heard != ""; err != nil || said {
			return err
		}
		ch, err := p.Channel(ctx, leg.Channel)
		said = ch.State == asterisk.StateUp
		return err
	}
	c.e.beside(func(ctx context.Context, p asterisk.Port) error {
		if err := ask(ctx, p); err != nil || said {
			return err
		}
		select {
		case <-time.After(readsOn):
		case <-ctx.Done():
			return ctx.Err()
		}
		began := time.Now()
		err := ask(ctx, p)
		if err == nil && !said && time.Since(began) > readsOn {
			err = context.DeadlineExceeded // it stood still again
		}
		return err
	}, func(err error) {
		// An answer whose event is here connects, whatever was told
		c.e.handleWaiting()
		if o.asked == leg {
			o.asked = nil
		}
		switch {
		case !silent():
		case err != nil:
			c.After(locationTimer, time.Second)
		case !said:
			o.dropSilent(c, leg)
		}
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// dropSilent hangs up a line that said nothing to the call with the location,
// beside the loop, and has the call go out without it once the line is gone.
// What the line does meanwhile counts after Asterisk's answer: one that could
// not be hung up is connected when it answered, else it is asked about again.
func (o *OutboundDial) dropSilent(c *Call, leg *Leg) {
	c.Logger().Warn("an emergency call goes out again without its location: nothing came back from the line", "trunk", leg.Trunk)
	o.dropped = leg
	c.e.beside(func(ctx context.Context, p asterisk.Port) error {
		return p.Hangup(ctx, leg.Channel, asterisk.CauseNormal)
	}, func(err error) {
		if err == nil && leg.Result == "" {
			leg.Result = LegNoAnswer
		}
		c.hungUp(leg, asterisk.CauseNormal, err)
		if !c.ended && c.app == Application(o) && o.leg == leg && o.dropped == leg {
			if !leg.Gone {
				o.dropped = nil
				if leg.State != LegUp {
					c.After(locationTimer, time.Second)
				}
			}
			o.Event(c, leg, nil)
		}
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// locationOn is the location an emergency call of a device carries over a
// line, "" when the line takes none, nobody knows it, or the call goes to a
// help line.
func (c *Call) locationOn(trunkID, deviceID string) string {
	if c.e.cfg.EmergencyLocation == nil || c.helpLine {
		return ""
	}
	ctx, cancel := c.e.command()
	routing, _ := c.e.routing(ctx)
	cancel()
	if routing == nil || !routing.Trunks[trunkID].SendsLocation {
		return ""
	}
	return c.e.cfg.EmergencyLocation(deviceID)
}

// heldRefusal reports a trunk's leg the provider refused while a
// connection test held the trunk: the test sends the trunk's sign-in
// again, and for a few seconds the provider may refuse calls as it does
// for a line that is not signed in (401, 403 or 407, which Asterisk gives
// as call rejected). The person being busy or not answering, or a number
// that does not exist or is incomplete, is no such refusal.
func (e *Engine) heldRefusal(leg *Leg) bool {
	if e.cfg.TrunkHeld == nil || !e.cfg.TrunkHeld(leg.Trunk) {
		return false
	}
	if leg.DialStatus == asterisk.DialBusy || leg.DialStatus == asterisk.DialNoAnswer {
		return false
	}
	return leg.Cause == asterisk.CauseRejected
}

// tryNext dials the next usable trunk, or gives up when none is left.
func (o *OutboundDial) tryNext(c *Call) {
	if len(o.lineLegs()) > 0 {
		// A line leg still lives: never a second hop beside it (#2358)
		return
	}
	if len(o.doubtful) > 0 && c.e.now().Before(o.holdUntil) {
		// Channels that may be this call's line legs: wait for them
		c.After(recheckTimer, recheckEvery)
		return
	}
	if o.checking {
		return // goes on once the check is over (checkLast)
	}
	o.leaving, o.silence = nil, false
	for o.plain != nil || o.next < len(o.d.Trunks) || o.second != nil || len(o.again) > 0 || len(o.left) > 0 {
		var choice TrunkChoice
		var rest time.Duration
		if o.plain != nil {
			// The same line at once, without the location its provider did
			// not take, for what is left of its time
			choice, o.plain = *o.plain, nil
			choice.Location, choice.noLocation = "", true
			if rest = o.ends.Sub(c.e.now()); rest > 0 && !o.hasNextHop() {
				// No other line waits for it: it gets a line's time at least
				rest = max(rest, o.emergencyRing(c))
				o.ends = c.e.now().Add(rest)
			}
			if rest <= 0 {
				// Told only after its time: the call comes back to it
				o.comesBack(choice)
				continue
			}
		} else if o.second != nil {
			// The line's second server, after its first could not take
			// the call
			choice, o.second = *o.second, nil
		} else if o.next >= len(o.d.Trunks) {
			// The route is through: back to the hops left at the ring
			// time, in their order (#2264). A hop that failed is not in
			// them.
			if len(o.again) == 0 {
				o.again, o.left, o.silent = append(o.silent, o.left...), nil, nil
				o.pass++
			}
			choice, o.again = o.again[0], o.again[1:]
			c.Logger().Warn("a call goes back to a line that did not take or answer it", "trunk", choice.TrunkID,
				"second_server", choice.Second, "round", o.pass+1)
		} else {
			choice = o.d.Trunks[o.next]
			o.next++
			if choice.Skipped != "" {
				continue
			}
			o.reached = append(o.reached, choice.TrunkID)
			if c.e.hasSecond(choice.TrunkID) {
				second := choice
				second.Second = true
				o.second = &second
				if o.emergency && c.e.cfg.OnSecondServer != nil && c.e.cfg.OnSecondServer(choice.TrunkID) {
					// The line runs on its second server: an emergency
					// call tries it first, then the first server
					first := choice
					choice, o.second = second, &first
				}
			}
		}
		if reason := c.e.trunkUnusableAt(c, choice.TrunkID, o.emergency, nil, choice.Second); reason != "" {
			c.Logger().Info("trunk skipped", "trunk", choice.TrunkID, "second_server", choice.Second, "reason", reason)
			c.e.noteTrunkFailure(choice.TrunkID, reason)
			c.Trace(TraceLine, trunkRef(choice.TrunkID), reason)
			if reason != "not_registered" {
				// A limit is the line's: its second server is full too
				o.second = nil
			}
			continue
		}
		if o.emergency && !choice.noLocation {
			choice.Location = c.locationOn(choice.TrunkID, o.forDevice)
		}
		// Not even a hop left again in this round is there to go back to
		last := o.emergency && !o.hasNextHop() && len(o.left)+len(o.silent) == 0
		// An emergency call with another hop to go rings here only for the
		// emergency ring time, then moves on (#2264)
		ring := o.lineRing(c)
		choice.last = o.emergency && ring == 0
		o.choice = choice
		// What the check of the last line dials again, with the location when it
		// comes back: a line Asterisk refuses with and without it is away
		hop := choice
		hop.Location = ""
		leg, err := c.DialTrunk(choice, !o.emergency && o.d.Anonymous)
		if errors.Is(err, ErrLimited) {
			c.Logger().Warn("outside call refused by a call limit", "number", c.e.loggable(o.d.Number), "err", err)
			c.Trace(TraceCallLimit, Ref{}, "")
			c.Refuse(OutcomeLimited, asterisk.CauseRejected, PromptCallLimit)
			return
		}
		if errors.Is(err, errOverBridges) {
			c.Trace(TraceLine, trunkRef(choice.TrunkID), SkipOutboundOff)
			continue
		}
		if err != nil && choice.Location != "" && !unanswered(err) {
			// Asterisk has no endpoint that sends locations now
			c.Logger().Warn("an emergency call goes out without its location: Asterisk could not dial with it", "trunk", choice.TrunkID, "err", err)
			choice.Location, choice.noLocation = "", true
			o.choice = choice
			leg, err = c.DialTrunk(choice, false)
		}
		if err != nil {
			c.e.noteTrunkFailure(choice.TrunkID, "dial_failed")
			c.Trace(TraceLine, trunkRef(choice.TrunkID), TraceDialFailed)
			if unanswered(err) {
				if o.silentUntil.IsZero() {
					o.silentUntil = c.e.now().Add(dialAgainFor)
				}
				o.silent = append(o.silent, choice)
			} else if last && o.checkLast(c, hop) {
				return
			}
			continue
		}
		tried := TraceTried
		if choice.Second {
			tried = TraceSecondServer
		}
		c.Trace(TraceLine, trunkRef(choice.TrunkID), tried)
		if choice.Second {
			c.Logger().Info("outside call goes to the line's second server", "trunk", choice.TrunkID)
		}
		o.leg = leg
		if choice.Location != "" {
			c.After(locationTimer, locationSilence)
		}
		if rest > 0 {
			// Both attempts share the line's time (o.ends)
			o.limited = o.limited && o.hasNextHop()
			c.After("outbound", rest)
		} else {
			o.ends, o.limited = c.e.now().Add(c.e.cfg.OutboundRingTimeout), false
			if ring > 0 {
				o.ends, o.limited = c.e.now().Add(ring), true
				c.After("outbound", ring)
			}
		}
		if c.caller == nil || c.caller.Trunk == "" {
			// A call that came in on a line keeps that line in its
			// record when it goes out on another; the legs name both
			// (#280).
			c.rec.TrunkID = choice.TrunkID
		}
		if o.d.Anonymous && !o.emergency {
			c.rec.CallerIDPresented = "anonymous"
		} else {
			c.rec.CallerIDPresented = leg.presentedOn()
		}
		if o.emergency {
			// The emergency service may call back (#2581)
			c.e.noteEmergency(c.rec.DepartmentID, choice.TrunkID, choice.CallerIDE164, c.e.now())
			x := c.e.emergencies[len(c.e.emergencies)-1]
			c.callBack = &x
			c.noteEmergencyDevices()
		}
		c.dirty = true
		return
	}
	if len(o.silent) > 0 && c.e.now().Before(o.silentUntil) {
		o.awaitAsterisk(c)
		return
	}
	outcome := OutcomeTrunksFailed
	if len(o.d.Trunks) == 0 {
		outcome = OutcomeNoRoute
	}
	if o.emergency {
		// The caller hears why nothing happens, then the phone shows the
		// failure (#276).
		c.Logger().Error("an emergency call found no trunk that took it", "number", c.e.loggable(o.d.Number))
		c.Refuse(outcome, asterisk.CauseCongestion, PromptEmergencyNoRoute)
		return
	}
	c.GiveUp(outcome, asterisk.CauseCongestion)
}

// lineCheckFor is how long a provider has to answer the check of the last line of
// an emergency call: the caller waits that much longer at most to hear that no
// line took the call. lineChecks is how often it is checked in that time: once
// more when Asterisk refused the line again although its provider had answered.
const (
	lineCheckFor = 4 * time.Second
	lineChecks   = 2
)

// checkLast has the last hop of an emergency call checked again after Asterisk
// refused to dial it. Asterisk refuses a line from the check that got no answer
// until the next one, up to a minute, though the provider may only have been slow
// or away for a moment (#3224). When the provider answers now, the hop is dialled
// again as any other; if not, the call ends as without the check. It reports
// whether the check began.
func (o *OutboundDial) checkLast(c *Call, choice TrunkChoice) bool {
	answers, now := c.e.cfg.LineAnswers, c.e.now()
	if o.checks == 0 {
		o.checkUntil = now.Add(lineCheckFor)
	}
	if answers == nil || o.checks == lineChecks || !now.Before(o.checkUntil) {
		return false
	}
	o.checks++
	c.Logger().Warn("Asterisk refused the last line of an emergency call; it is checked again", "trunk", choice.TrunkID, "second_server", choice.Second)
	// A hop to go back to: a server that starts meanwhile dials it too
	o.checking, o.again = true, []TrunkChoice{choice}
	c.Cancel("outbound")
	c.dirty = true
	up := false
	c.e.besideFor(o.checkUntil.Sub(now), func(ctx context.Context, _ asterisk.Port) error {
		up = answers(ctx, choice.endpoint())
		return nil
	}, func(error) {
		o.checking = false
		if c.ended || c.app != Application(o) {
			return
		}
		if !up {
			o.again = nil
		}
		o.tryNext(c)
		if !c.ended && c.dirty {
			c.save()
		}
	})
	return true
}

// awaitAsterisk dials the silent hops again as soon as Asterisk answers a
// question, asked beside the loop.
func (o *OutboundDial) awaitAsterisk(c *Call) {
	c.e.beside(askApplication, func(err error) {
		switch {
		case c.ended || c.app != Application(o):
		case err != nil && c.e.now().Before(o.silentUntil):
			c.e.after(dialAgainWait, func() {
				if !c.ended && c.app == Application(o) {
					o.awaitAsterisk(c)
				}
			})
			return
		case err != nil:
			o.silent = nil
			o.tryNext(c)
		default:
			// Once: a dial holds up the loop while it waits
			o.again, o.silent, o.silentUntil = append(o.again, o.silent...), nil, c.e.now()
			o.tryNext(c)
		}
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// hasNextHop reports whether the dial has another hop after the ringing
// one: the line's other server, a line of the route not yet tried, a hop
// of this round over the hops left at the ring time, or, in the first
// round, a hop left already, which the dial goes back to (#2264).
func (o *OutboundDial) hasNextHop() bool {
	if o.second != nil || len(o.again) > 0 {
		return true
	}
	for _, ch := range o.d.Trunks[min(o.next, len(o.d.Trunks)):] {
		if ch.Skipped == "" {
			return true
		}
	}
	return o.pass == 0 && len(o.left)+len(o.silent) > 0
}

// lineRing is how long the hop just dialled may ring: the emergency ring
// time for an emergency call with another hop to go, shorter than the
// outbound ring time; 0 leaves the outbound ring time, as for any outside
// call and for the last hop of an emergency call. Which hop is last is
// hasNextHop's: the dial goes back to the hops it left at the ring time,
// and the last of those rings as long as the last line did before #2264.
func (o *OutboundDial) lineRing(c *Call) time.Duration {
	if !o.emergency || !o.hasNextHop() {
		return 0
	}
	ring := o.emergencyRing(c)
	if ring >= c.e.cfg.OutboundRingTimeout {
		return 0
	}
	return ring
}

// emergencyRing is the emergency ring time per line, at most the outbound ring
// time.
func (o *OutboundDial) emergencyRing(c *Call) time.Duration {
	ctx, cancel := c.e.command()
	routing, _ := c.e.routing(ctx)
	cancel()
	return min(routing.emergencyRing(), c.e.cfg.OutboundRingTimeout)
}

// ringTimeOver goes on with an emergency call as a ring time runs out. Asterisk
// is asked first, beside the loop, whether a line is up: one that is stays, also
// when the engine has not yet handled its answer, whose event connects it. All
// legs are asked at once, so the call waits for one question at most. Whatever
// happens to the call meanwhile counts before the answer.
//
// With no leg left the time was that of a leg that is gone, and the recheck
// goes on with the doubtful channels (rule 2 in emergency_takeover.go).
func (o *OutboundDial) ringTimeOver(c *Call) {
	legs := o.lineLegs()
	if len(legs) == 0 {
		if len(o.doubtful) == 0 {
			o.endRing(c)
		}
		return
	}
	o.asks++
	ask, ids, told := o.asks, make([]asterisk.ChannelID, len(legs)), make([]legTold, len(legs))
	for i, l := range legs {
		ids[i] = l.Channel
	}
	silent, late, stood := false, false, o.silence
	c.e.beside(func(ctx context.Context, p asterisk.Port) error {
		began := time.Now()
		var quick bool
		silent, quick = askLegs(ctx, p, ids, told)
		if !stood && time.Since(began) <= catchUp {
			return nil
		}
		// Asterisk stood still, and may have told what was before it reads an
		// answer that came meanwhile: its event is here in a moment, unless the
		// connection went, so the legs are asked about once more
		select {
		case <-time.After(catchUp):
			now := make([]legTold, len(ids))
			silent, _ = askLegs(ctx, p, ids, now)
			for i, n := range now {
				if n.told {
					told[i] = n
				}
			}
		case <-ctx.Done():
			late = !quick
		}
		return nil
	}, func(error) {
		// An answer whose event is here connects, whatever was told
		c.e.handleWaiting()
		if c.ended || c.app != Application(o) || o.asks != ask || c.timers["outbound"] != nil || len(o.lineLegs()) == 0 {
			// The call or the dial went on, or has a new ring time
			return
		}
		o.silence = silent || late
		about := map[asterisk.ChannelID]legTold{}
		for i, id := range ids {
			about[id] = told[i]
		}
		if !o.staysAtRingTime(c, about, silent, late) {
			o.endRing(c)
		}
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// comesBack keeps a hop to go back to, once.
func (o *OutboundDial) comesBack(ch TrunkChoice) { o.left = withHop(o.left, ch) }

// withHop adds a hop to a list that does not have it. One that is there loses
// the location when ch has none.
func withHop(hops []TrunkChoice, ch TrunkChoice) []TrunkChoice {
	i := slices.IndexFunc(hops, func(l TrunkChoice) bool { return l.TrunkID == ch.TrunkID && l.Second == ch.Second })
	if i < 0 {
		return append(hops, ch)
	}
	if ch.noLocation {
		hops[i].Location, hops[i].noLocation = "", true
	}
	return hops
}

// swallowed reports whether the line took the call with the location and nothing
// rang. Its time over, the call comes back to it without the location, also when
// it is the only line.
func (o *OutboundDial) swallowed() bool {
	legs := o.lineLegs()
	return o.choice.Location != "" && len(legs) > 0 && !slices.ContainsFunc(legs, func(l *Leg) bool { return !l.RingingAt.IsZero() || l.progress })
}

// legTold is what Asterisk said about a line leg at its ring time: whether it is
// up, and whether Asterisk said anything.
type legTold struct{ up, told bool }

// askLegs asks Asterisk about every channel at once. silent says that it answered
// nothing at all, not only nothing about these channels, and quick that it
// answered something at once.
func askLegs(ctx context.Context, p asterisk.Port, ids []asterisk.ChannelID, told []legTold) (silent, quick bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var said, soon atomic.Bool
	began := time.Now()
	answer := func(err error) bool {
		if unanswered(err) {
			return false
		}
		if time.Since(began) <= catchUp {
			soon.Store(true)
		}
		return true
	}
	answers := make(chan bool, 1)
	go func() {
		answers <- answer(askApplication(ctx, p))
	}()
	var asked sync.WaitGroup
	for i, id := range ids {
		asked.Go(func() {
			ch, err := p.Channel(ctx, id)
			told[i] = legTold{up: err == nil && ch.State == asterisk.StateUp, told: err == nil || errors.Is(err, asterisk.ErrNotFound)}
			if answer(err) {
				said.Store(true)
			}
		})
	}
	asked.Wait()
	silent = !said.Load() && !<-answers
	return silent, soon.Load()
}

// staysAtRingTime reports whether an emergency call stays with its lines as a
// ring time runs out, after what Asterisk told about them.
//
// A line Asterisk cannot tell about may have answered, with the event still to
// come, or none when it did so while no engine ran: it is asked about again for
// the pair wait at most. While Asterisk answers nothing at all, no next line can
// be dialled either: it is asked until it does, at the last line's end for
// silentFor at most. So it is when it answered too late to tell what it had not
// read yet.
func (o *OutboundDial) staysAtRingTime(c *Call, told map[asterisk.ChannelID]legTold, silent, late bool) bool {
	until := o.ends
	if o.learnedAt.After(until) {
		until = o.learnedAt
	}
	within := func(d time.Duration) bool { return c.e.now().Before(until.Add(d)) }
	unknown := false
	for _, l := range o.lineLegs() {
		if l.State == LegUp || told[l.Channel].up {
			// An answer is never cut by the ring time
			c.Logger().Info("an emergency call keeps a line that answered at its ring time", "trunk", l.Trunk)
			return true
		}
		unknown = unknown || !told[l.Channel].told
	}
	switch {
	case silent && o.limited, (silent || late) && within(silentFor):
		c.After("outbound", catchUp)
	case unknown && within(emergencyPairWait):
		c.After("outbound", dialAgainWait)
	default:
		return false
	}
	return true
}

// catchUp is how long an Asterisk that stood still at a ring time has to tell
// what happened meanwhile, and the pause before one that is silent is asked again.
const catchUp = 250 * time.Millisecond

// silentFor is how long after the last line's ring time the call waits for an
// Asterisk that answers nothing, as long as for a connection (connectFor).
const silentFor = 30 * time.Second

// endRing ends the ringing of an emergency call at its ring time: with another
// hop to go it moves on to it (#2264).
func (o *OutboundDial) endRing(c *Call) {
	if o.limited || o.swallowed() {
		o.leaveRinging(c)
		return
	}
	c.GiveUp(OutcomeNoAnswer, asterisk.CauseNoAnswer)
}

// leaving is a hop an emergency call leaves at its ring time: Asterisk was asked
// to hang its line legs up, beside the loop, and has not answered yet.
type leaving struct {
	legs []*Leg
	// trunk is the line, "" when no leg was left; again says that an earlier
	// hang-up of these legs failed.
	trunk string
	again bool
}

// leaveRinging leaves the hop of an emergency call whose ring time ran out
// without an answer (a line that only rang, or sent early media), keeps it
// to go back to, and tries the next hop (#2264) once Asterisk hung the line up.
// No other call waits for that. What the line does meanwhile counts after
// Asterisk's answer: one that answered and could not be hung up is connected
// (hopLeft).
func (o *OutboundDial) leaveRinging(c *Call) {
	a := &leaving{legs: o.lineLegs()}
	a.again = len(a.legs) > 0
	rang := false
	for _, l := range a.legs {
		rang = rang || !l.RingingAt.IsZero() || l.progress
		a.trunk = l.Trunk
		a.again = a.again && l.Result != ""
	}
	if !a.again {
		c.Logger().Warn("an emergency call left a line that only rang", "trunk", a.trunk, "second_server", o.choice.Second)
	}
	if o.choice.TrunkID != "" {
		left := o.choice
		if left.Location != "" && !rang {
			// The line may have swallowed the location: the call comes back
			// without it
			left.Location, left.noLocation = "", true
		}
		o.comesBack(left)
	}
	o.leaving = a
	if len(a.legs) == 0 {
		o.hopLeft(c, a)
		return
	}
	ids, errs := make([]asterisk.ChannelID, len(a.legs)), make([]error, len(a.legs))
	for i, l := range a.legs {
		ids[i] = l.Channel
	}
	c.e.beside(func(ctx context.Context, p asterisk.Port) error {
		var asked sync.WaitGroup
		for i, id := range ids {
			asked.Go(func() { errs[i] = p.Hangup(ctx, id, asterisk.CauseNoAnswer) })
		}
		asked.Wait()
		return nil
	}, func(error) {
		for i, l := range a.legs {
			if l.Result == "" {
				l.Result = LegNoAnswer
				c.syncLeg(l)
			}
			c.hungUp(l, asterisk.CauseNoAnswer, errs[i])
		}
		if !c.ended && c.app == Application(o) && o.leaving == a {
			o.hopLeft(c, a)
		}
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// hopLeft goes on after the hang-up of a hop: with the next one once its legs are
// gone. A leg Asterisk could not hang up is connected when it answered, else it is
// asked about and hung up again; nothing is dialled beside it.
func (o *OutboundDial) hopLeft(c *Call, a *leaving) {
	o.leaving = nil
	if a.trunk != "" && !a.again {
		c.e.noteTrunkFailure(a.trunk, "no_answer")
		c.Trace(TraceLine, trunkRef(a.trunk), string(LegNoAnswer))
	}
	c.dirty = true
	for _, l := range a.legs {
		if !l.Gone && l.State == LegUp {
			o.Event(c, l, nil)
			return
		}
	}
	live := o.lineLegs()
	if len(live) == 0 {
		o.leg, o.others = nil, nil
		o.tryNext(c)
		return
	}
	if o.leg == nil || o.leg.Gone {
		o.leg = live[len(live)-1]
	}
	o.others = slices.DeleteFunc(live, func(l *Leg) bool { return l == o.leg })
	if c.timers["outbound"] == nil {
		c.After("outbound", dialAgainWait)
	}
}

// place is where an emergency call's dial is, for its snapshot. Only an
// emergency dial writes one, and says so; a help line's number stays out
// of Asterisk, as everywhere (the caller's channel gives it back).
func (o *OutboundDial) place(c *Call) *adoptDial {
	p := &adoptDial{EmergencyDial: true, Reached: slices.Clone(o.reached), Second: o.choice.Second, Ends: o.ends,
		Location: o.leg != nil && o.choice.Location != "", Extension: o.forExtension, Device: o.forDevice}
	if !c.helpLine {
		p.Number = o.d.Number
	}
	if o.second != nil {
		p.Other = "first"
		if o.second.Second {
			p.Other = "second"
		}
	}
	left := slices.Concat(o.silent, o.left)
	if o.plain != nil {
		// Still to come, as while another line leg rings
		plain := *o.plain
		plain.noLocation = true
		left = withHop(left, plain)
	}
	p.Left, p.Again, p.Pass = hopsOf(left), hopsOf(o.again), o.pass
	return p
}

// hopsOf is the snapshot's form of hops left at the ring time.
func hopsOf(chs []TrunkChoice) []adoptHop {
	var out []adoptHop
	for _, ch := range chs {
		out = append(out, adoptHop{Line: ch.TrunkID, Second: ch.Second, NoLocation: ch.noLocation})
	}
	return out
}

// Event follows the trunk's leg.
func (o *OutboundDial) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg == c.Caller() {
		if leg.Gone {
			c.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
		}
		return
	}
	if leg == nil {
		return
	}
	if a := o.leaving; a != nil && slices.Contains(a.legs, leg) {
		// Asterisk was asked to hang it up: its answer decides, unless
		// nothing is left to hang up
		if len(o.lineLegs()) == 0 {
			o.hopLeft(c, a)
		}
		return
	}
	if leg == o.dropped && leg == o.leg {
		// Asterisk was asked to hang it up: its answer decides, unless nothing
		// is left to hang up
		if !leg.Gone {
			return
		}
		plain := o.choice
		o.plain, o.dropped = &plain, nil
	}
	if leg != o.leg {
		// Another live line leg a takeover found (#2358): its answer
		// connects; when it is gone, the dial goes on only once no line
		// leg is left
		if !slices.Contains(o.others, leg) {
			return
		}
		switch {
		case leg.State == LegUp && !leg.Gone:
			o.answer(c, leg)
		case leg.Gone:
			o.others = slices.DeleteFunc(o.others, func(l *Leg) bool { return l == leg })
			if o.leg == nil && len(o.lineLegs()) == 0 {
				o.tryNext(c)
			}
		}
		return
	}
	if leg.State == LegUp && !leg.Gone {
		if len(o.others) > 0 {
			o.answer(c, leg)
			return
		}
		c.Connect(leg)
		if !o.emergency {
			c.whenConnected(func() { c.sendTones(leg, o.d.Tones) })
		}
		return
	}
	if !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, resultFor(leg))
	}
	if !leg.Gone {
		if leg.State == LegRinging && c.state != CallRinging {
			c.SetRinging("")
			c.rec.Segments[c.segment].TrunkID = leg.Trunk
		}
		return
	}
	// The trunk's leg is gone without an answer.
	c.traceLineEnd(leg)
	o.leg = nil
	refused := o.choice.Location != "" && refusesLocation(leg)
	if refused {
		plain := o.choice
		o.plain = &plain
	}
	if live := o.lineLegs(); len(live) > 0 {
		// Another line leg still rings: it is the hop now, and nothing is
		// dialled while it lives (#2358)
		o.leg = live[len(live)-1]
		o.others = slices.DeleteFunc(o.others, func(l *Leg) bool { return l == o.leg })
		return
	}
	if !o.emergency {
		if again, ok := c.DialOwnNumber(leg); ok {
			o.leg, o.ends = again, leg.StartedAt.Add(c.e.cfg.OutboundRingTimeout)
			c.rec.CallerIDPresented = again.presentedOn()
			return
		}
	}
	// An emergency call tries every trunk it has, whatever the last one
	// answered; an outside call tries the next after a refusal on a trunk
	// a connection test holds.
	if refused {
		c.Logger().Warn("an emergency call goes out again without its location, which the line did not take", "trunk", leg.Trunk, "cause", leg.Cause)
		o.tryNext(c)
		return
	}
	if o.emergency || leg.Failover() || c.e.heldRefusal(leg) {
		if o.emergency && o.silence && !o.limited && !c.e.now().Before(o.ends) && len(o.doubtful) == 0 {
			// The last line's ring time was over, and Asterisk, which did not
			// say so in time, ended it
			o.endRing(c)
			return
		}
		c.e.noteTrunkFailure(leg.Trunk, fmt.Sprintf("cause_%d", leg.Cause))
		o.tryNext(c)
		return
	}
	switch leg.Result {
	case LegBusy, LegRejected:
		c.GiveUp(OutcomeBusy, leg.Cause)
	case LegNoAnswer:
		c.GiveUp(OutcomeNoAnswer, asterisk.CauseNoAnswer)
	default:
		cause := leg.Cause
		if cause == 0 {
			cause = asterisk.CauseNormal
		}
		c.GiveUp(OutcomeUnavailable, cause)
	}
}

// TonePause is how long a comma in the tones after a number waits, as
// phones pause for one.
const TonePause = 2 * time.Second

// sendTones sends the tones dialled after the number to an answered
// outside leg: each comma waits TonePause, then the digits up to the next
// comma go out. The engine's timers do the waiting, so both sides keep
// hearing each other meanwhile. Nothing is sent once the leg has left the
// call or the call has ended.
func (c *Call) sendTones(leg *Leg, tones string) {
	rest := strings.TrimLeft(tones, ",")
	if rest == "" {
		return
	}
	wait := time.Duration(len(tones)-len(rest)) * TonePause
	digits := rest
	rest = ""
	if i := strings.IndexByte(digits, ','); i >= 0 {
		digits, rest = digits[:i], digits[i:]
	}
	c.e.after(wait, func() {
		// A call that became an emergency call sends no more tones.
		if c.ended || c.rec.Emergency || leg.Gone || !slices.Contains(c.parties, leg) {
			return
		}
		ch := leg.Channel
		if err := c.Do("send tones", func(ctx context.Context, p asterisk.Port) error {
			return p.SendDTMF(ctx, ch, asterisk.DTMF{Digits: digits})
		}); err != nil {
			return
		}
		c.sendTones(leg, rest)
	})
}

// Timer ends the ringing when the outbound ring time is up; an emergency
// call with another hop to go moves on to it instead (#2264).
func (o *OutboundDial) Timer(c *Call, name string) {
	switch name {
	case "outbound":
		if o.emergency {
			o.ringTimeOver(c)
			return
		}
		c.GiveUp(OutcomeNoAnswer, asterisk.CauseNoAnswer)
	case recheckTimer:
		o.recheck(c)
	case locationTimer:
		o.hearLine(c)
	}
}

// Leave stops the ringing tone, and hangs up the trunk's leg unless it was
// answered; that of an emergency call beside the loop, so none waits for it.
func (o *OutboundDial) Leave(c *Call) {
	c.StopRingingCaller()
	if o.winner != nil {
		// The answer: the others end once the caller is connected (answer)
		return
	}
	for _, l := range o.lineLegs() {
		switch {
		case l.State == LegUp:
		case o.emergency:
			c.hangupBeside(l, asterisk.CauseNormal, LegCancelled)
		default:
			c.Hangup(l, asterisk.CauseNormal, LegCancelled)
		}
	}
}

// DialTrunk makes a leg that calls an outside number through a trunk. The
// caller ID goes in the trunk's format and, for a provider that reads
// P-Preferred-Identity, in that header too; an anonymous call restricts
// the presentation, and Asterisk then sends Privacy: id and an anonymous
// From.
//
// Every leg that leaves through a trunk is made here, so the call guard
// holds for all of them: a dialled call, a click to call, a transfer, a
// forward to an outside number or a mobile, a DID or rule that points
// outside (#461). A leg the guard refuses is not made and the error is
// ErrLimited; an emergency call never meets the guard.
func (c *Call) DialTrunk(choice TrunkChoice, anonymous bool) (*Leg, error) {
	leg, err := c.dialTrunk(choice, anonymous, nil, nil)
	if err != nil && leg != nil && leg.shown.ShownE164 != "" && !unanswered(err) {
		// Asterisk may not have the line's endpoint for other numbers yet. It
		// gives every dial it cannot make the same answer, so this says
		// nothing about the provider: the line keeps its switch, and nobody is
		// told that it is wrong.
		c.Logger().Info("Asterisk did not place a forwarded call with its caller's number, dialled with the line's own", "trunk", choice.TrunkID, "err", err)
		choice.ShownE164 = ""
		return c.dialTrunk(choice, anonymous, nil, nil)
	}
	return leg, err
}

// dialTrunk is DialTrunk; with into set the leg does not enter the
// application but runs that dialplan once answered, with the extra
// variables set (a fax sent, asterisk.OriginateRequest.Dialplan).
func (c *Call) dialTrunk(choice TrunkChoice, anonymous bool, into *asterisk.DialplanTarget, extra map[string]string) (*Leg, error) {
	var beside *legOutside
	if !choice.Emergency && choice.E164 != "" {
		if r, _ := c.Routing(); c.chainsBridges(r, choice) {
			return nil, errOverBridges
		}
		var why string
		if choice.added || choice.transferred {
			beside, why = c.admitLeg(choice.For, choice.E164, choice.added)
		} else {
			why = c.AdmitOutside(choice.For, choice.E164)
		}
		if why != "" {
			return nil, fmt.Errorf("%w: %s", ErrLimited, why)
		}
	}
	c.seq++
	now := c.e.now()
	l := &Leg{
		Channel:   asterisk.ChannelID(fmt.Sprintf("%s-%d", c.ID, c.seq)),
		Role:      RoleCallee,
		Trunk:     choice.TrunkID,
		Number:    choice.Number,
		State:     LegNew,
		StartedAt: now,
		emergency: choice.Emergency,
		e164:      choice.E164,
		mobileOf:  choice.MobileOf,
		outside:   beside,
	}
	if c.helpLine || choice.helpLine {
		l.Number, l.e164 = "", ""
		if beside != nil {
			beside.Number = ""
		}
	}
	c.addLeg(l)
	// chan_pjsip writes From and P-Asserted-Identity from the outgoing
	// channel's connected line. The dial names no caller channel, which
	// would copy the caller's own number there, so the connected line
	// keeps what is set here.
	ctx, cancel := c.e.command()
	routing, _ := c.e.routing(ctx)
	cancel()
	var trunk Trunk
	if routing != nil {
		trunk = routing.Trunks[choice.TrunkID]
	}
	l.outsideOverBridge = trunk.Bridge != nil && strings.HasPrefix(choice.E164, "+")
	// A forwarded call shows its caller, and the line's own number goes with
	// it for the provider (#3188)
	from, endpoint := choice.CallerID, choice.endpoint()
	foreign := choice.ShownE164 != "" && choice.CallerID != "" && !choice.Emergency && !c.rec.Emergency && !anonymous &&
		trunk.ForeignNumbers && !c.ownNumber[choice.TrunkID]
	if foreign {
		from = routing.Plan.Format(choice.ShownE164, trunk.CallerIDFormat)
	} else {
		choice.ShownE164 = ""
	}
	l.shown = choice
	shown := asterisk.Party{Number: from}
	vars := map[string]string{"CONNECTEDLINE(num)": from, "CONNECTEDLINE(name)": ""}
	if choice.Emergency || c.rec.Emergency {
		// No orphan clean-up ends a channel of an emergency call (#2016).
		vars[EmergencyVar] = emergencyMark(c.ID, RoleCallee)
	}
	if choice.Emergency || c.rec.Emergency || c.MayBeCallBack() {
		// Silence never ends it either (#2959), nor a call back that goes
		// on to a number outside (#2976)
		vars[astconf.LineStaysVar] = "1"
	}
	pres := "allowed"
	// A hidden call goes out as the line's provider takes it (P161 (2)):
	// most take an anonymous From, which Asterisk writes when the
	// presentation is restricted; some need the real number in From and
	// only "Privacy: id". A P-Preferred-Identity line keeps the real number
	// in that header, marked private, only where its template says the
	// provider hides on Privacy: id (P161a (1)).
	hidesInPPI := trunk.NetworkHeader == "ppi" && trunk.HidesOnPrivacy
	if anonymous && trunk.HideMode != HidePrivacy {
		pres = "prohib"
		if shown.Number == "" {
			shown.Number = "anonymous"
		}
	}
	if anonymous && (trunk.HideMode == HidePrivacy || hidesInPPI) {
		// Asterisk writes Privacy: id only with the identity header it
		// sends itself (send_pai) and only for a restricted presentation.
		vars["PJSIP_HEADER(add,Privacy)"] = "id"
	}
	if anonymous {
		// All of this is the first INVITE. Once the leg is in a bridge its
		// connected line is whoever is on this side, so Asterisk names
		// nobody after it (#2936). Where From holds the real number, what
		// it writes later is marked private like the first.
		vars[astconf.NumberHiddenVar] = "1"
		if trunk.HideMode == HidePrivacy {
			vars[astconf.NumberHiddenVar] = astconf.NumberHiddenPrivacy
		}
	}
	vars["CALLERID(pres)"], vars["CONNECTEDLINE(pres)"] = pres, pres
	vars[asterisk.TransferHandlingVar] = asterisk.TransferHandlingARI
	if from == "" {
		delete(vars, "CONNECTEDLINE(num)")
	}
	for k, v := range extra {
		vars[k] = v
	}
	ppi := choice.CallerID
	if foreign {
		own := fmt.Sprintf("<sip:%s@%s>", choice.CallerID, trunk.Domain)
		if trunk.ForeignFrom != "" {
			// The customer chose at the provider which of the three it reads
			ppi, shown = from, asterisk.Party{Number: trunk.ForeignFrom, Name: from}
			vars["CONNECTEDLINE(num)"], vars["CONNECTEDLINE(name)"] = shown.Number, shown.Name
		}
		if trunk.NetworkHeader == "pai" || trunk.ForeignFrom != "" {
			vars["PJSIP_HEADER(add,P-Asserted-Identity)"] = fmt.Sprintf("<sip:%s@%s>", ppi, trunk.Domain)
			endpoint = ForeignEndpointPrefix + strings.TrimPrefix(endpoint, TrunkEndpointPrefix)
		}
		if trunk.ForeignDiversion {
			vars["PJSIP_HEADER(add,Diversion)"] = own
		}
	}
	if routing != nil {
		if (trunk.NetworkHeader == "ppi" || foreign && trunk.ForeignFrom != "") && choice.CallerID != "" && (!anonymous || hidesInPPI) {
			// On a hidden call the provider still has a number to bill.
			vars["PJSIP_HEADER(add,P-Preferred-Identity)"] = fmt.Sprintf("<sip:%s@%s>", ppi, trunk.Domain)
		}
		if t, ok := routing.Trunks[choice.TrunkID]; ok && t.Bridge != nil {
			// The other side shows the caller's name too, and learns the
			// servers the call passed, to refuse it if it comes back.
			if !anonymous {
				vars["CONNECTEDLINE(name)"] = c.rec.From.Name
				shown.Name = c.rec.From.Name
			}
			vars["PJSIP_HEADER(add,"+BridgePathHeader+")"] = c.bridgePathOut(t.Bridge.LocalID)
		}
	}
	if choice.Location != "" {
		// RFC 6442: the location as a part of the INVITE. LIS says where it
		// comes from, a location server: ours; providers take no other word
		vars["GEOLOC_PROFILE(format)"] = "civicAddress"
		vars["GEOLOC_PROFILE(location_info)"] = choice.Location
		vars["GEOLOC_PROFILE(pidf_element)"] = "tuple"
		vars["GEOLOC_PROFILE(method)"] = "LIS"
		vars["GEOLOC_PROFILE(allow_routing_use)"] = "yes"
	}
	l.countOnTrunk(c.rec.DepartmentID)
	timeout := c.e.cfg.OutboundRingTimeout
	limit := timeout + 5*time.Second
	if choice.last {
		// An Asterisk that stood still ends no line by its own limit that the
		// call still waits for (staysAtRingTime)
		limit += silentFor
	}
	err := c.Do("originate", func(ctx context.Context, p asterisk.Port) error {
		_, err := p.Originate(ctx, asterisk.OriginateRequest{
			ID:        l.Channel,
			Endpoint:  "PJSIP/" + choice.Number + "@" + endpoint,
			CallerID:  shown,
			Timeout:   limit,
			AppArgs:   []string{"leg", c.ID},
			Variables: vars,
			Dialplan:  into,
		})
		return err
	})
	if err != nil {
		l.Result = LegUnavailable
		l.gone(now)
		l.Destroyed = true
		c.syncLeg(l)
		return l, err
	}
	c.After("outbound", timeout)
	return l, nil
}

// endpoint is the PJSIP endpoint the choice dials: the line's, or its
// second server's.
func (ch TrunkChoice) endpoint() string {
	name := TrunkEndpointPrefix + ch.TrunkID
	if ch.Second {
		name += SecondServerSuffix
	}
	if ch.Location != "" {
		name += LocationSuffix
	}
	return name
}

// trunkUnusable says why a call cannot use a trunk now: its call limit or
// its department's is reached, or it is not registered. An emergency call
// ignores both.
func (e *Engine) trunkUnusable(c *Call, trunkID string, emergency bool) string {
	return e.trunkUnusableExcept(c, trunkID, emergency, nil)
}

// trunkUnusableExcept is trunkUnusable without counting the legs of
// except: the ringing consultation call a transfer ends before it dials
// (#1237).
func (e *Engine) trunkUnusableExcept(c *Call, trunkID string, emergency bool, except *Call) string {
	return e.trunkUnusableAt(c, trunkID, emergency, except, false)
}

// trunkUnusableAt is trunkUnusableExcept for the line's first server, or
// with second for its second: the line's limits count for both, the
// registration is each server's own (#213).
func (e *Engine) trunkUnusableAt(c *Call, trunkID string, emergency bool, except *Call, second bool) string {
	if emergency {
		return ""
	}
	ctx, cancel := e.command()
	routing, err := e.routing(ctx)
	cancel()
	if err != nil || routing == nil {
		return ""
	}
	t, ok := routing.Trunks[trunkID]
	if !ok {
		return SkipUnknown
	}
	if t.CallLimit > 0 && e.trunkCallsExcept(trunkID, "", except) >= t.CallLimit {
		return "call_limit"
	}
	if limit := t.Departments[c.rec.DepartmentID]; limit > 0 && e.trunkCallsExcept(trunkID, c.rec.DepartmentID, except) >= limit {
		return "department_call_limit"
	}
	down := trunkID
	if second {
		down += SecondServerSuffix
	}
	if e.cfg.TrunkDown != nil && e.cfg.TrunkDown(down) {
		return "not_registered"
	}
	return ""
}

// hasSecond reports whether a call that cannot use a line's first server
// may try its second: the line has one. An emergency call tries it right
// after the first, after any failure, as the failsafe's route does.
func (e *Engine) hasSecond(trunkID string) bool {
	ctx, cancel := e.command()
	routing, err := e.routing(ctx)
	cancel()
	if err != nil || routing == nil {
		return false
	}
	t, ok := routing.Trunks[trunkID]
	return ok && t.Second
}

// trunkCalls counts the legs that use a trunk now, of one department
// when department is not "". Each leg counts: a call that came in on a
// trunk and was sent on to an outside number holds two, on one trunk or
// on two (#1236). A leg counts from when the engine took it in or dialled
// it until it is gone.
func (e *Engine) trunkCalls(trunkID, department string) int {
	return e.trunkCallsExcept(trunkID, department, nil)
}

// trunkCallsExcept is trunkCalls without the legs of the call except.
func (e *Engine) trunkCallsExcept(trunkID, department string, except *Call) int {
	n := 0
	for _, l := range e.legs {
		if l.counts(trunkID) && (except == nil || l.call != except) && (department == "" || l.trunkDept == department) {
			n++
		}
	}
	return n
}

// counts reports whether the leg counts against the trunk now.
func (l *Leg) counts(trunkID string) bool {
	return l.onTrunk && l.Trunk == trunkID && !l.Gone && l.call != nil && !l.call.ended
}

// TrunkState is what the engine knows of a trunk now.
type TrunkState struct {
	// Calls counts the live legs on the trunk: a call that came in on it
	// and was sent on to an outside number through it counts twice.
	Calls int
	// LastFailure is why the trunk last could not take a call, with
	// when; empty when it never failed.
	LastFailure   string
	LastFailureAt time.Time
}

type trunkFailure struct {
	reason string
	at     time.Time
}

func (e *Engine) noteTrunkFailure(trunkID, reason string) {
	e.trunkFailures[trunkID] = trunkFailure{reason: reason, at: e.now()}
}

// TrunkStates returns the state of every trunk the engine has seen.
func (e *Engine) TrunkStates(ctx context.Context) (map[string]TrunkState, error) {
	out := make(chan map[string]TrunkState, 1)
	if !e.post(func() {
		m := map[string]TrunkState{}
		for _, l := range e.legs {
			if l.counts(l.Trunk) {
				s := m[l.Trunk]
				s.Calls++
				m[l.Trunk] = s
			}
		}
		for id, f := range e.trunkFailures {
			s := m[id]
			s.LastFailure, s.LastFailureAt = f.reason, f.at
			m[id] = s
		}
		out <- m
	}) {
		return nil, ErrStopped
	}
	select {
	case m := <-out:
		return m, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-e.done:
		return nil, ErrStopped
	}
}
