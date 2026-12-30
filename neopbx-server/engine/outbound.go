package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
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
	// talked says that the caller was connected before a takeover: when no line has them
	// any more, the emergency service hung up, and nobody is dialled.
	talked bool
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
	// cut is the line that is gone after its answer, as the dial begins again
	// (Call.lineCut).
	cut *Leg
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
	// unseen is the hop the snapshot names when its leg was gone before a
	// takeover could look, and unseenEnds the end of its ring time (wentUnseen).
	unseen     *TrunkChoice
	unseenEnds time.Time
	// asked is the leg whose provider is asked for a sign of life (hearLine), one
	// with the location or of an ordinary call, and dropped the one whose hang-up is
	// out because none came (dropSilent).
	asked, dropped *Leg
	// patient is the very last dial of an emergency call, whose line said nothing yet and has
	// all the time Asterisk repeats the call for (waitLong).
	patient *Leg
	// lastUnheard is how often Asterisk did not answer one of the last dials by address.
	lastUnheard int
	// hadTime are the hops that said nothing for a whole ring time, by their endpoint.
	hadTime map[string]bool
	// noSign says that the ringing hop of an ordinary call is left once its server
	// sent nothing back at all (serverSilence).
	noSign bool
	// resting are the hops of an emergency call whose provider says nothing, not to a
	// check either (rest). Once nothing else is left each is dialled once by its address
	// (addressed). asking are those whose check is out (#3262).
	resting           []TrunkChoice
	addressed, asking map[string]bool
	restSince         time.Time // when the last of them began to rest
	looked            bool      // for the last time, before the call ends
	lookedLast        bool      // the same while the last line rings (endRing)
	looks             bool      // that look is on: the call ends once every check failed
	// sooner is the hop whose provider answers a check while the ringing line says
	// nothing: that line is hung up, and this one dialled at once. soon are those that had
	// that: once in a call each, since a provider may answer checks and no calls.
	sooner *TrunkChoice
	soon   map[string]bool
	// alive is the ringing leg whose own provider answers checks since aliveAt.
	alive   *Leg
	aliveAt time.Time
	// over says that the call had its time. longRing is the hop that rang last: before the call
	// ends it has the outbound ring time (ringsLast), unless one had it already (rangLong).
	// ringNow is that hop once its turn has come.
	// began is when the dial of the emergency call began, for how long its last line stays
	// (staysLast) and when it is over at the latest (endsBy).
	over, rangLong    bool
	began             time.Time
	longRing, ringNow *TrunkChoice
	// heard is the ringing leg that was asked about whether its sound arrives, and plays says that
	// it does (playsOn).
	heard *Leg
	plays bool
	// until is when an emergency call dials nobody any more but as a last resort (overdue).
	until time.Time
	// turns counts the hops of an emergency call's short first round, and queued says
	// that those Asterisk refused have their turn among the silent ones. whole is the
	// timetable the call would have without that round.
	turns  int
	queued bool
	whole  wholeRounds
	// silent are the hops whose dial Asterisk did not answer. Once no other hop
	// is left they are dialled once more when it answers, until silentUntil (#3015).
	silent      []TrunkChoice
	silentUntil time.Time
	// unheard are the channels of those dials, which Asterisk may still make, and redial
	// the hops that are dialled once more now (awaitAsterisk).
	unheard []asterisk.ChannelID
	redial  []TrunkChoice
	// redialled says that this was before the silent lines had their turn: once in a call,
	// on top of what comes at the end of the route.
	redialled bool
	redials   bool // the hop that is dialled now is one of them
	// staysUntil is when a call that is sooner at its end by such a dial ends at the earliest: the
	// time is the caller's (staysFor). It is set once. secondDial says that there was one.
	staysUntil time.Time
	secondDial bool
	lookedAt   time.Time // when the last look of that began
	// refused are the hops Asterisk refused to dial, in the route's order: they
	// are checked again once no other hop is left to try, until checkUntil at
	// most (checkedHop).
	refused    []*refusedHop
	places     int            // of the hops refused so far
	refusals   map[string]int // how often Asterisk refused each hop in the call, by its endpoint
	checkUntil time.Time
	rang       bool // a line took the call since those checks began
	stays      int  // how often the route began again while the server stops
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
	o.connect(c, leg)
	c.whenConnected(func() {
		if o.winner != leg || !c.isParty(leg) {
			return // the line went as it was connected, and another has the caller (lineCut)
		}
		for _, l := range others {
			if l != leg && !l.Gone {
				c.hangupBeside(l, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
			}
		}
	})
}

// unsureLine is a line an emergency call is connected to although its hang-up is out:
// the dial left it, Asterisk stood still and gave no answer, and the provider
// answered. Asterisk may still carry the hang-up out when it goes on.
type unsureLine struct {
	leg *Leg
	// dial is what goes on without the line; place says where it goes on when a
	// former engine had it.
	dial  *OutboundDial
	place *adoptDial
	// untold: Asterisk did not tell the call's state, and stands still until it does.
	untold bool
	// until is when Asterisk will have answered at once for long enough, zero while
	// it stands still.
	until time.Time
	timer *timer // for the next question
	// went: the line is gone, and its events are waited for.
	went bool
}

// hangupReadFor is how long an Asterisk that answers may take to carry out a hang-up
// it was sent before: that can wait for something of the channel's while questions
// are answered. Nobody waits for it: the caller talks.
const hangupReadFor = 30 * time.Second

// hangupWatchFor is how long a line is watched at least once Asterisk answers: after a
// restart that half minute may be over although nobody saw whether Asterisk did.
const hangupWatchFor = 10 * time.Second

// whyWaits is how long the events that say why a line is gone may be behind the answer
// that it is. They decide as soon as they come; only when none does the caller waits
// that long for the next line.
const whyWaits = time.Second

// gone has the call go on without the line, once its events had time to say that the
// other side hung up: that ends the call.
func (u *unsureLine) gone(c *Call) {
	if u.went {
		return
	}
	u.went = true
	if u.timer != nil {
		c.e.cancel(u.timer)
	}
	u.timer = c.e.after(whyWaits, func() {
		u.timer = nil
		c.e.dispatch(u.leg, asterisk.ChannelDestroyed{At: asterisk.At{At: c.e.now()}, Channel: asterisk.Channel{ID: u.leg.Channel}, Cause: asterisk.CauseNormal})
	})
}

// connect connects the caller to the line that answered, at once also when a
// hang-up of it is out: most such lines stay, and nobody at the emergency service
// waits in silence. When the line then goes for that hang-up, the call goes on with
// its next line (lineCut, #3246).
func (o *OutboundDial) connect(c *Call, leg *Leg) {
	o.talked = false // from now on this server sees itself why the line goes
	if !o.emergency || !leg.hangupLost {
		c.Connect(leg)
		return
	}
	c.connectUnsure(&unsureLine{leg: leg, dial: o})
}

func (c *Call) connectUnsure(u *unsureLine) {
	c.lineSure()
	c.unsure = u
	c.Connect(u.leg)
	u.ask(c)
}

// lineUnsure takes over from the snapshot that a hang-up of the line the caller talks
// to is out. Its time goes on.
func (c *Call) lineUnsure(s adoptSnapshot) {
	i := s.unsureLeg()
	if c == nil || i < 0 || c.ended || c.unsure != nil {
		return
	}
	leg := c.e.legs[asterisk.ChannelID(s.Legs[i].Channel)]
	if leg == nil || leg.call != c || leg.Gone {
		return
	}
	leg.hangupLost, leg.hangupAt = true, s.Legs[i].HangupAt
	c.unsure = &unsureLine{leg: leg, place: s.Dial}
	c.unsure.ask(c)
}

// where is where the call goes on without the line, for its snapshot.
func (u *unsureLine) where(c *Call) *adoptDial {
	o := u.dial
	if o == nil {
		return u.place
	}
	p := o.place(c)
	if o.leg != u.leg {
		// The hop rang until this line answered: the call comes back to it
		hops := []TrunkChoice{o.choice}
		if o.second != nil {
			hops = append(hops, *o.second)
		}
		for _, h := range hopsOf(hops) {
			if !slices.ContainsFunc(p.Left, func(l adoptHop) bool { return l.Line == h.Line && l.Second == h.Second }) {
				p.Left = append(p.Left, h)
			}
		}
		p.Second, p.Other, p.Location = u.leg.shown.Second, "", false
	}
	return p
}

// dialAgainAt is the dial of a former engine at a place, whose hop had the call on
// leg.
func (e *Engine) dialAgainAt(c *Call, place *adoptDial, leg *Leg) *OutboundDial {
	number := place.Number
	if number == "" && !c.helpLine {
		number = c.rec.To.Number
	}
	choices, number, built := e.emergencyChoicesAgain(c, place, number)
	at := func(ch TrunkChoice) bool { return ch.at(leg.Trunk, place.Second) }
	o := dialFrom(choices, number, built, place, append(slices.Clone(place.Reached), leg.Trunk), at)
	i := slices.IndexFunc(choices, func(ch TrunkChoice) bool { return ch.TrunkID == leg.Trunk })
	if i < 0 {
		return o // the line is not in the route any more
	}
	o.choice, o.leg, o.ends = choices[i], leg, place.Ends
	o.choice.Second, o.choice.noLocation = place.Second, !place.Location
	if place.Location {
		o.choice.Location = locationSent
	}
	o.otherServer(e, place.Other)
	return o
}

// ask asks beside the loop, every recheckEvery, until Asterisk has answered at once
// for hangupReadFor, and for hangupWatchFor to this server, and the channel is there:
// then the hang-up is lost, and an end of the line ends the call as always.
func (u *unsureLine) ask(c *Call) {
	if c.unsure != u {
		return
	}
	quick, untold := false, u.untold
	c.e.beside(func(ctx context.Context, p asterisk.Port) error {
		began := time.Now()
		_, err := p.Channel(ctx, u.leg.Channel)
		if err == nil && untold {
			_, err = p.GlobalVariable(ctx, SnapshotVar(u.leg.Channel))
		}
		quick = time.Since(began) <= readsOn
		return err
	}, func(err error) {
		if c.unsure != u || u.went {
			return
		}
		switch {
		case errors.Is(err, asterisk.ErrNotFound):
			u.gone(c)
			return
		case err != nil || !quick || u.leg.hangupAt.After(c.e.now()):
			// It stands still, or the clock of the server before was ahead
			u.leg.hangupAt, u.until = c.e.now(), time.Time{}
		case u.until.IsZero():
			u.until = u.leg.hangupAt.Add(hangupReadFor)
			if watched := c.e.now().Add(hangupWatchFor); watched.After(u.until) {
				u.until = watched
			}
		case !c.e.now().Before(u.until):
			c.lineSure()
			u.leg.hangupLost = false
			c.keepForAdoption()
			return
		}
		c.keepForAdoption() // again when Asterisk did not take it
		u.timer = c.e.after(recheckEvery, func() {
			u.timer = nil
			u.ask(c)
		})
	})
}

// lineSure ends the questions about a line the call may lose (unsureLine).
func (c *Call) lineSure() {
	if u := c.unsure; u != nil && u.timer != nil {
		c.e.cancel(u.timer)
	}
	c.unsure = nil
}

// lineCut has an emergency call go on with its next line when the one that answered
// is gone for a hang-up from before its answer. Asterisk calls such a hang-up soft;
// one of the other side is not, and ends the call.
func (c *Call) lineCut(leg *Leg, ev asterisk.Event) bool {
	u := c.unsure
	if u == nil || u.leg != leg || !leg.Gone || c.ended || c.caller == nil || c.caller.Gone {
		return false
	}
	c.lineSure()
	if req, ok := ev.(asterisk.ChannelHangupRequest); ok && !req.Soft {
		return false
	}
	c.Logger().Warn("Asterisk hung up the line of an emergency call after its answer, as it was asked to before; the call goes on", "trunk", leg.Trunk)
	c.closeSegment("left")
	c.stopBridgeMOH()
	c.parties, c.holder = nil, nil
	c.state = CallRouting
	c.notifyCompanions()
	if c.ended {
		return true
	}
	c.publish(LiveCallChanged)
	o := u.dial
	if o == nil {
		o = c.e.dialAgainAt(c, u.place, leg)
	}
	o.cut = leg
	c.Enter(o)
	return true
}

// beginAgain goes on after the end of a line that had answered, as when Asterisk
// had hung it up at once.
func (o *OutboundDial) beginAgain(c *Call, leg *Leg) {
	c.RingCaller()
	// Somebody had answered: the time is new
	o.until, o.began, o.over, o.addressed, o.rangLong, o.longRing = time.Time{}, time.Time{}, false, nil, false, nil
	o.winner = nil
	o.others = slices.DeleteFunc(o.others, func(l *Leg) bool { return l.Gone })
	switch {
	case o.leg == leg:
		if o.choice.Location == "" && !o.hasNextHop() {
			o.comesBack(o.choice) // it did answer
		}
		o.Event(c, leg, nil)
	case o.leg != nil && o.leg.Gone:
		// It rang until the other one answered
		o.comesBack(o.choice)
		o.leg = nil
		o.tryNext(c)
	default:
		o.tryNext(c)
	}
	if c.ended || c.app != Application(o) {
		return
	}
	if l := c.answeredLeg(o.lineLegs()); l != nil {
		o.answer(c, l)
	} else if len(o.lineLegs()) > 0 && c.timers["outbound"] == nil {
		c.After("outbound", max(0, o.ends.Sub(c.e.now())))
	}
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
	if leg := o.cut; leg != nil {
		o.cut = nil
		o.beginAgain(c, leg)
		return
	}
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

// serverSilence is how long an ordinary call waits for the first word of a
// provider's server, and connectSilence that over TCP or TLS, when another server or
// line is left to try (#3222). A server that takes the call says 100 Trying at once,
// however long it then rings.
const (
	serverSilence  = 4 * time.Second
	connectSilence = 8 * time.Second
)

// hearTimer has the dial ask whether anything came back from the line (hearLine).
const hearTimer = "hear"

// readsOn is how long Asterisk gets to read what the provider sent while it stood
// still, before it counts that nothing came. A standstill can end just as the
// question arrives, so Asterisk is always asked once more after that time, and
// its answer counts only when it comes as fast.
const readsOn = 250 * time.Millisecond

// hearLine asks Asterisk beside the loop whether the provider answered
// anything at all to the ringing leg, one with the location or of an ordinary call
// that has another hop to try. If not, the call goes out without the location, or
// to that hop. While Asterisk cannot say, or not whether the line is up, it asks
// again: a line that may have answered is not hung up.
func (o *OutboundDial) hearLine(c *Call) {
	leg := o.leg
	silent := func() bool {
		return !c.ended && c.app == Application(o) && o.leg == leg && leg != nil && !leg.Gone && o.dropped != leg &&
			leg.State != LegUp && leg.State != LegRinging
	}
	if !silent() || o.choice.Location == "" && (!o.noSign || !o.elsewhere(c, leg)) || o.asked == leg {
		return
	}
	o.asked = leg
	said := false
	c.e.beside(func(ctx context.Context, p asterisk.Port) (err error) {
		said, err = lineSaid(ctx, p, leg.Channel)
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
			c.After(hearTimer, time.Second)
		case !said && o.isVeryLast() && !o.lastAgain():
			o.waitLong(c)
		case !said:
			o.dropSilent(c, leg)
		}
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// isVeryLast reports whether nothing is left to try for an emergency call but the line that is
// dialled by its address now.
func (o *OutboundDial) isVeryLast() bool {
	return o.emergency && o.choice.atLast && o.lastResort() < 0 && o.plain == nil && o.sooner == nil && !o.hopUntried() &&
		len(o.left)+len(o.refused)+len(o.silent) == 0
}

// lastAgain reports whether the long time at the end belongs to another line: the one that is
// dialled now had a whole ring time before, and the other never did, as when Asterisk refused it
// each time. That one is dialled by its address once more then.
func (o *OutboundDial) lastAgain() bool {
	if !o.hadTime[hopEndpoint(o.choice)] {
		return false
	}
	i := slices.IndexFunc(o.resting, func(ch TrunkChoice) bool { return !o.hadTime[hopEndpoint(ch)] })
	if i >= 0 {
		delete(o.addressed, hopEndpoint(o.resting[i]))
	}
	return i >= 0
}

// waitLong has an emergency call stay at its very last line, which said nothing for
// connectSilence: a provider may be slow, and the call would end now. Asterisk gives the line up
// after inviteLasts. The lines that rest are checked meanwhile, and one that is back is dialled
// at once as long as this one still says nothing (isSooner).
func (o *OutboundDial) waitLong(c *Call) {
	c.Logger().Warn("an emergency call stays at its last line, from which nothing came back yet", "trunk", o.leg.Trunk, "second_server", o.choice.Second)
	o.patient = o.leg
	if until := c.e.now().Add(inviteLasts); o.until.Before(until) {
		o.until = until // a line that is back has its turn
	}
	o.checkResting(c)
}

// owe has an emergency call come back to a hop after the short first round, in which
// every line of the route is tried and a silent one is left after seconds. Then all goes
// as without that round, only as much later as it took (#3262): each hop that said
// nothing, or that Asterisk refused, has its turn in the route's order with its whole
// ring time. So no provider that comes back is missed that was reached before.
func (o *OutboundDial) owe(ch TrunkChoice) {
	if ch.silent {
		ch.noLocation = true // that try is over
	}
	ch.Location, ch.waited, ch.byAddress = "", true, false
	o.d.Trunks = append(slices.Clone(o.d.Trunks), ch)
}

// queueRefused gives the hops Asterisk refused in the short first round their turn among
// the silent ones: they may be back by then.
func (o *OutboundDial) queueRefused() {
	o.queued = true
	o.refused = slices.DeleteFunc(o.refused, func(h *refusedHop) bool {
		if h.checks > 0 {
			return false
		}
		o.owe(h.TrunkChoice)
		return true
	})
	slices.SortStableFunc(o.d.Trunks[o.next:], func(a, b TrunkChoice) int { return a.turn - b.turn })
}

// wholeRounds is when an emergency call would be where in its route if no hop were left
// before its ring time (#3262). After the short first round the call follows it, so that
// nothing comes earlier than that, and later only by what the short round took. min and
// max are what is known of the time: a silent hop would have had its whole ring time, or
// less when its provider came back meanwhile.
type wholeRounds struct {
	began, turnAt time.Time
	turn          int                   // of the hop that was dialled last
	took          map[int]time.Duration // the hops that are done in the short round
	min, max      time.Duration
	// ring is what the hop whose turn it is would ring at most, 0 for none.
	ring time.Duration
	// over says that the route is through, and late how much later than in min.
	over bool
	late time.Duration
	// until is when each hop would have had its ring time after the first one that was left
	// for another (isSooner). It is set once.
	until time.Time
}

// takesTurn notes the turn of a hop in the short first round.
func (o *OutboundDial) takesTurn(c *Call, ch *TrunkChoice) {
	w, now := &o.whole, c.e.now()
	if w.took == nil {
		w.took, w.began = map[int]time.Duration{}, now
	}
	w.done(now)
	if o.redials {
		// It has its turn now that it did not get when Asterisk stood still
		delete(w.took, ch.turn)
	} else {
		o.turns++
		ch.turn = o.turns
	}
	w.turn, w.turnAt = ch.turn, now
}

// done ends the turn of a hop that did not stay silent.
func (w *wholeRounds) done(now time.Time) {
	if w.turn > 0 {
		w.took[w.turn] = now.Sub(w.turnAt)
	}
	w.turn = 0
}

// reaches brings the timetable to the turn of a hop after the short round, or behind the
// last one.
func (w *wholeRounds) reaches(now time.Time, turn int) {
	w.done(now)
	if w.ring > 0 {
		w.min += min(now.Sub(w.turnAt), w.ring)
		w.max += w.ring
		w.ring = 0
	}
	for t, took := range w.took {
		if t < turn {
			w.min, w.max = w.min+took, w.max+took
			delete(w.took, t)
		}
	}
	w.turnAt = now
}

// ends is until when the route would have taken: a hop that is not back before is not
// given up. What a hop that went before others saves is not lost for them.
func (w *wholeRounds) ends() time.Time {
	if ends := w.began.Add(w.max); ends.After(w.until) {
		return ends
	}
	return w.until
}

// refusedTurn notes that Asterisk refused a hop at its turn after the short first round.
// When it may do so only since the call is later than without that round, the call would
// be out there for the hop's ring time: until then no check of it is the last one.
func (o *OutboundDial) refusedTurn(c *Call, ch TrunkChoice, ring time.Duration) {
	w := &o.whole
	if w.took == nil {
		return
	}
	then := w.began.Add(w.min)
	if w.over {
		then = c.e.now().Add(-max(0, w.late))
	}
	if since, ok := c.e.linesDown[hopEndpoint(ch)]; ok && !since.After(then) {
		return
	}
	if ring <= 0 {
		ring = inviteLasts
	}
	if !w.over {
		w.max += ring
	} else if until := c.e.now().Add(ring).Sub(w.began); until > w.max {
		w.max = until
	}
}

// inviteLasts is how long Asterisk repeats a call to a server that says nothing.
const inviteLasts = 32 * time.Second

// waitsForRoute has a call that is through its route sooner than without the short first
// round use the time until then: a hop that is silent or refused may be back only by that
// time. All of them are checked meanwhile, and one that answers has its turn at once.
func (o *OutboundDial) waitsForRoute(c *Call) {
	w := &o.whole
	if w.took == nil || o.next < len(o.d.Trunks) || len(o.redial)+len(o.again) > 0 {
		return
	}
	if !w.over {
		w.reaches(c.e.now(), o.turns+1)
		w.over, w.late = true, c.e.now().Sub(w.began.Add(w.min))
	}
	if c.e.now().Before(w.ends()) && c.e.cfg.LineAnswers != nil {
		o.left = slices.DeleteFunc(o.left, func(ch TrunkChoice) bool {
			if ch.rang {
				return false
			}
			o.refused = append(o.refused, &refusedHop{TrunkChoice: ch, place: ch.turn, left: true})
			return true
		})
		return
	}
	// The time is over: those the call left go on in their order
	o.refused = slices.DeleteFunc(o.refused, func(h *refusedHop) bool {
		if h.left && !h.out && h.answered.IsZero() {
			o.left = append(o.left, h.TrunkChoice)
			return true
		}
		return false
	})
	slices.SortStableFunc(o.left, func(a, b TrunkChoice) int { return a.turn - b.turn })
}

// elsewhere reports whether the call has another server or line to go on to once leg
// is gone: an ordinary call one it can use now, without the place leg holds on its line.
func (o *OutboundDial) elsewhere(c *Call, leg *Leg) bool {
	if o.emergency {
		return o.choice.atLast || o.hopUntried() || o.unanswered()
	}
	on := leg.onTrunk
	leg.onTrunk = false
	defer func() { leg.onTrunk = on }()
	usable := func(ch TrunkChoice) bool {
		return ch.Skipped == "" && c.e.trunkUnusableAt(c, ch.TrunkID, false, nil, ch.Second) == ""
	}
	if o.second != nil && usable(*o.second) {
		return true
	}
	return slices.ContainsFunc(o.d.Trunks[min(o.next, len(o.d.Trunks)):], func(ch TrunkChoice) bool {
		second := ch
		second.Second = true
		return usable(ch) || c.e.hasSecond(ch.TrunkID) && usable(second)
	})
}

// dropSilent hangs up a line that said nothing, beside the loop, and has the call go
// on once the line is gone: out over it again without the location, or an ordinary
// call to the next server or line.
// What the line does meanwhile counts after Asterisk's answer: one that could
// not be hung up is connected when it answered, else it is asked about again.
func (o *OutboundDial) dropSilent(c *Call, leg *Leg) {
	switch {
	case o.choice.Location != "":
		c.Logger().Warn("an emergency call goes out again without its location: nothing came back from the line", "trunk", leg.Trunk)
	case o.emergency:
		c.Logger().Warn("an emergency call goes on: nothing came back from the provider's server", "trunk", leg.Trunk, "second_server", o.choice.Second)
	default:
		c.Logger().Info("an outside call goes on: nothing came back from the provider's server", "trunk", leg.Trunk, "second_server", o.choice.Second)
	}
	o.dropped, leg.hangupAt = leg, c.e.now()
	c.dirty = true // the next server has to know of the hang-up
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
					c.After(hearTimer, time.Second)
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
	if o.talked {
		c.End(OutcomeAnswered, EndedByCallee, asterisk.CauseNormal)
		return
	}
	o.overdue(c)
	// The ring time was that of a line that is gone
	c.Cancel("outbound")
	o.leaving, o.silence = nil, false
	for o.plain != nil || o.sooner != nil || len(o.redial) > 0 || o.next < len(o.d.Trunks) || o.second != nil || len(o.again) > 0 || len(o.refused) > 0 || len(o.left) > 0 ||
		o.lastResort() >= 0 && !o.silentFirst(c) {
		o.redials = false
		if o.emergency && o.plain == nil && o.second == nil && o.sooner == nil {
			o.waitsForRoute(c)
		}
		var choice TrunkChoice
		var checked *refusedHop
		last := false // it is the hop that rang last, before the call ends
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
		} else if o.sooner != nil {
			checked = o.takeSooner(c)
			choice = checked.TrunkChoice
		} else if o.second != nil {
			// The line's second server, after its first could not take
			// the call
			choice, o.second = *o.second, nil
		} else if len(o.redial) > 0 {
			choice, o.redial = o.redial[0], o.redial[1:]
			o.redials, o.secondDial = true, true
			c.Logger().Warn("a call goes back to a line whose dial Asterisk did not answer", "trunk", choice.TrunkID, "second_server", choice.Second)
		} else if o.next >= len(o.d.Trunks) && len(o.again) == 0 && len(o.refused) > 0 {
			// The route is through: the hops Asterisk refused, as soon as
			// their provider answers a check (#3224)
			if o.silentFirst(c) {
				break
			}
			if checked = o.checkedHop(c); checked == nil {
				c.dirty = true
				return // goes on with the next answer (hopChecked)
			}
			choice = checked.TrunkChoice
			o.refused = slices.DeleteFunc(o.refused, func(h *refusedHop) bool { return h == checked })
		} else if o.next >= len(o.d.Trunks) && len(o.again)+len(o.left) == 0 && o.lastResort() >= 0 {
			// Nothing else is left
			i := o.lastResort()
			choice = o.resting[i]
			if o.wasAddressed(choice); c.e.addressOf(choice) == "" {
				continue
			}
			o.resting = slices.Delete(o.resting, i, i+1)
			choice.byAddress, choice.atLast = true, true
			c.Logger().Warn("Asterisk refuses a line of an emergency call; the call goes to its address", "trunk", choice.TrunkID, "second_server", choice.Second)
		} else if o.next >= len(o.d.Trunks) {
			// Back to the hops left at the ring time, in their order
			// (#2264). A hop that failed is not in them.
			if len(o.again) == 0 {
				o.again, o.left, o.silent = append(o.silent, o.left...), nil, nil
				o.pass++
			}
			choice, o.again = o.again[0], o.again[1:]
			last, o.ringNow = o.ringNow != nil, nil
			c.Logger().Warn("a call goes back to a line that did not take or answer it", "trunk", choice.TrunkID,
				"second_server", choice.Second, "round", o.pass+1)
		} else {
			if o.d.Trunks[o.next].waited && !o.redialled && o.silentFirst(c) {
				break // each other line had its try, and these none (#3465)
			}
			if o.d.Trunks[o.next].waited && !o.queued {
				o.queueRefused()
			}
			choice = o.d.Trunks[o.next]
			o.next++
			if choice.waited {
				o.whole.reaches(c.e.now(), choice.turn)
			}
			if choice.Skipped != "" {
				continue
			}
			if !choice.waited {
				o.reached = append(o.reached, choice.TrunkID)
			}
			if !choice.waited && c.e.hasSecond(choice.TrunkID) {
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
		if o.emergency && o.pass == 0 && !choice.waited && checked == nil {
			o.takesTurn(c, &choice)
		}
		if o.emergency && !choice.noLocation {
			choice.Location = c.locationOn(choice.TrunkID, o.forDevice)
		}
		// An emergency call with another hop to go rings here only for the
		// emergency ring time, then moves on (#2264)
		o.choice = choice
		ring := o.lineRing(c)
		// It may turn out to be the last one while others are checked
		choice.last = o.emergency && (ring == 0 || !o.hopUntried() && !o.goesBack())
		o.choice = choice
		asked := choice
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
		switch {
		case err == nil && choice.waited:
			o.whole.ring = o.emergencyRing(c)
		case err != nil && !unanswered(err) && checked == nil && (choice.waited || o.whole.over && !choice.atLast):
			o.refusedTurn(c, choice, ring)
		}
		if err != nil {
			c.e.noteTrunkFailure(choice.TrunkID, "dial_failed")
			c.Trace(TraceLine, trunkRef(choice.TrunkID), TraceDialFailed)
			if unanswered(err) {
				if o.silentUntil.IsZero() || checked != nil {
					// A line whose provider just answered has that time anew
					o.silentUntil = c.e.now().Add(dialAgainFor)
				} else if choice.atLast && o.lastUnheard < 3 {
					// The line's last try was none: it has it once Asterisk answers
					o.lastUnheard++
					o.silentUntil = c.e.now().Add(dialAgainFor)
				}
				// asked: with the caller's location again, where it had one
				o.silent, o.unheard = append(o.silent, asked), append(o.unheard, leg.Channel)
			} else if last && c.e.addressOf(asked) != "" {
				// It rang, so its provider is there: at its address, also when it had that try
				delete(o.addressed, hopEndpoint(asked))
				o.rest(c, asked)
			} else {
				o.keepRefused(c, asked, checked)
			}
			continue
		}
		o.rang = true
		tried := TraceTried
		if choice.Second {
			tried = TraceSecondServer
		}
		c.Trace(TraceLine, trunkRef(choice.TrunkID), tried)
		if choice.Second {
			c.Logger().Info("outside call goes to the line's second server", "trunk", choice.TrunkID)
		}
		o.leg = leg
		c.Cancel(hearTimer)
		if choice.Location != "" {
			c.After(hearTimer, locationSilence)
		} else if o.noSign = choice.atLast || (o.hopUntried() || o.unanswered()) && (!o.emergency || o.pass == 0 && !choice.waited && checked == nil || choice.sooner); o.noSign {
			wait := c.e.firstWord(choice.TrunkID)
			if choice.atLast {
				wait = connectSilence // its checks took too long
			}
			c.After(hearTimer, wait)
		}
		if rest > 0 {
			// Both attempts share the line's time (o.ends)
			o.limited = o.limited && o.hasNextHop()
			c.After("outbound", rest)
		} else {
			o.ends, o.limited = c.e.now().Add(c.e.cfg.OutboundRingTimeout), false
			if o.emergency && !o.noSign && choice.Location == "" {
				c.After(restTimer, c.e.firstWord(choice.TrunkID))
			} else if o.emergency && ring <= 0 && c.timers[restTimer] == nil {
				c.After(restTimer, restAgain)
			}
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
	if o.silentFirst(c) {
		o.awaitAsterisk(c)
		return
	}
	if o.emergency && len(o.resting) > 0 && c.e.cfg.LineAnswers != nil && o.hasTimeFor(c) && (!o.looked && c.e.now().Sub(o.restSince) >= lineCheckFor || o.staysFor(c)) {
		// Before the call ends: one of them may have come back since its check, as
		// during the dials by address
		if wait := o.lookedAt.Add(quietAgain).Sub(c.e.now()); wait > 0 {
			c.After(checkedTimer, wait) // the check before failed at once
			return
		}
		o.looked, o.lookedAt = true, c.e.now()
		for _, ch := range o.resting {
			o.refused = append(o.refused, &refusedHop{TrunkChoice: ch, place: o.places})
			o.places++
		}
		o.resting = nil
		o.tryNext(c)
		return
	}
	if o.ringsLast() {
		o.tryNext(c)
		return
	}
	if o.staysForNext(c) {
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

// leavingAgain is how soon an emergency call that no line took begins its route
// again while the server stops, for the first, the second and every later time.
var leavingAgain = [...]time.Duration{time.Second, 2 * time.Second, 4 * time.Second}

// staysForNext keeps an emergency call that no line took while the server stops:
// a line may be back by the time the next one is up. The call is saved as one
// whose lines are all still to try, which a server since 1.2.1 goes on with, and
// this server tries them again as long as it runs. A call without any line to
// try does not stay.
func (o *OutboundDial) staysForNext(c *Call) bool {
	if !o.emergency || !c.e.isLeaving() {
		return false
	}
	// The dial of a call taken over has only the lines that were left then
	route, _, _ := c.e.emergencyChoicesAgain(c, &adoptDial{Extension: o.forExtension, Device: o.forDevice}, o.d.Number)
	if len(route) == 0 {
		route = o.d.Trunks
	}
	if !slices.ContainsFunc(route, func(ch TrunkChoice) bool { return ch.Skipped == "" }) {
		return false
	}
	c.Logger().Warn("no line took an emergency call while the server stops; it tries them again, and so does the next server", "number", c.e.loggable(o.d.Number))
	again := newEmergencyDial(o.d, Extension{ID: o.forExtension}, Device{ID: o.forDevice})
	again.d.Trunks = route
	again.asks, again.doubtful, again.holdUntil, again.stays, again.until = o.asks, o.doubtful, o.holdUntil, o.stays+1, o.until
	if o.over {
		again.addressed = o.addressed
	}
	c.After(checkedTimer, leavingAgain[min(o.stays, len(leavingAgain)-1)])
	*o = *again
	c.dirty = true
	return true
}

// refusedHop is a hop of an emergency call Asterisk refused to dial. It refuses a
// line from the check (OPTIONS) that got no answer until the next one, a minute
// later by default, though the provider may only have been slow or away for a
// moment (#3224).
type refusedHop struct {
	TrunkChoice
	// place is where it stands among the refused hops, and checks counts its
	// checks, stood those of them during which Asterisk stood still. out is set
	// while one is out, and answered is when its provider answered the last one.
	place, checks, stood int
	out                  bool
	answered             time.Time
	// again is when the next check may go out after one that was too early to count, and
	// left says that the call left the hop, which goes back to those after the wait
	// (waitsForRoute).
	again time.Time
	left  bool
}

const (
	// lineCheckFor is how long the providers of all refused hops have together to
	// answer their check: the caller waits that much longer at most.
	lineCheckFor = 4 * time.Second
	// lineChecks is how often a hop is checked: once more when Asterisk refused it
	// again although its provider had answered.
	lineChecks = 2
	// lineStands is how many checks more a hop gets when Asterisk stood still during
	// them: as long as the call waits for a silent Asterisk elsewhere (silentFor).
	lineStands = int(silentFor / lineCheckFor)
	// lineOrderFor is how long a hop whose provider answered waits for the ones
	// before it in the route, whose answers may be a moment behind.
	lineOrderFor = 250 * time.Millisecond
)

const checkedTimer = "checked"

// keepRefused keeps a hop of an emergency call Asterisk refused to dial, to have
// it checked once no other hop is left to try. One whose provider had answered is
// checked once more, in the time of the checks, or anew when that ran out while a
// line rang. Else it has failed.
func (o *OutboundDial) keepRefused(c *Call, choice TrunkChoice, checked *refusedHop) {
	if !o.emergency || c.e.cfg.LineAnswers == nil {
		return
	}
	c.dirty = true
	h := checked
	if h == nil {
		h = &refusedHop{place: o.places}
		o.places++
	} else if h.checks-h.stood >= lineChecks || !o.rang && !c.e.now().Before(o.checkUntil) {
		o.rest(c, choice)
		return
	}
	if o.refusals == nil {
		o.refusals = map[string]int{}
	}
	if o.refusals[hopEndpoint(choice)]++; o.refusals[hopEndpoint(choice)] > lineStands+lineChecks {
		// Its provider answers, and Asterisk does not dial it, again and again
		o.rest(c, choice)
		return
	}
	h.answered = time.Time{}
	// Dialled again as any other, with the caller's location where it had one
	choice.Location, choice.last = "", false
	h.TrunkChoice = choice
	o.refused = append(o.refused, h)
	slices.SortFunc(o.refused, func(a, b *refusedHop) int { return a.place - b.place })
}

// hopEndpoint names a hop: its line's endpoint, or that of the second server,
// without the caller's location.
func hopEndpoint(ch TrunkChoice) string {
	ch.Location = ""
	return ch.endpoint()
}

// checkedHop is the first refused hop in the route's order whose provider answers
// now. The first call has all of them checked at once, beside the loop. It is nil
// while none has answered; hopChecked goes on then. A hop does not wait for the
// slower ones, but for a moment for those before it.
func (o *OutboundDial) checkedHop(c *Call) *refusedHop {
	now := c.e.now()
	for _, h := range o.refused {
		if wait := h.again.Sub(now); wait > 0 && h.answered.IsZero() {
			c.After(checkedTimer, wait)
		} else if !h.out && h.answered.IsZero() {
			if !now.Before(o.checkUntil) {
				o.checkUntil, o.rang = now.Add(lineCheckFor), len(o.lineLegs()) > 0
			}
			o.check(c, h)
		}
	}
	for i, h := range o.refused {
		if h.answered.IsZero() {
			continue
		}
		if wait := h.answered.Add(lineOrderFor).Sub(now); i > 0 && wait > 0 {
			c.After(checkedTimer, wait)
			return nil
		}
		return h
	}
	return nil
}

// check asks beside the loop whether the provider of a refused hop answers now.
// A hop whose provider does not has failed. While Asterisk stands still nobody
// knows, and the hop is checked anew (lineStands).
func (o *OutboundDial) check(c *Call, h *refusedHop) {
	c.Logger().Warn("Asterisk refused a line of an emergency call; it is checked again", "trunk", h.TrunkID, "second_server", h.Second)
	h.checks++
	h.out = true
	early := o.whole.over && c.e.now().Before(o.whole.ends())
	answers, endpoint, up, anew := c.e.cfg.LineAnswers, h.endpoint(), true, h.left || o.looked
	c.e.besideFor(o.checkUntil.Sub(c.e.now()), func(ctx context.Context, _ asterisk.Port) (err error) {
		if answers != nil {
			up, err = answers(ctx, endpoint, anew)
		}
		return err
	}, func(err error) {
		if c.ended || c.app != Application(o) || c.e.runCtx.Err() != nil {
			// Also as the server stops: the next one checks the hop
			return
		}
		h.out = false
		switch {
		case up:
			h.answered = c.e.now()
		case err != nil && h.stood < lineStands:
			c.Logger().Warn("Asterisk stood still during the check of a line; it is checked anew", "trunk", h.TrunkID, "second_server", h.Second)
			h.stood++
			o.checkUntil = time.Time{}
		case early:
			// The call would come to this check only later: it is checked again
			h.checks--
			h.again = c.e.now().Add(time.Second)
			o.checkUntil = time.Time{}
		default:
			o.refused = slices.DeleteFunc(o.refused, func(r *refusedHop) bool { return r == h })
			if h.left {
				o.comesBack(h.TrunkChoice) // Asterisk did not refuse it: it has its turns
			} else {
				o.rest(c, h.TrunkChoice)
			}
			c.dirty = true
		}
		o.hopChecked(c)
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// restAgain is how often the hops that rest are checked while another line rings.
const restAgain = 10 * time.Second

const restTimer = "rest"

// rest keeps a hop of an emergency call whose provider says nothing. As long as the call
// goes on it is checked every restAgain, and dialled once its provider answers: only a
// line that refused the call is given up.
func (o *OutboundDial) rest(c *Call, ch TrunkChoice) {
	ch.Location, ch.noLocation, ch.waited, ch.silent, ch.byAddress, ch.atLast, ch.last = "", true, false, false, false, false, false
	if !slices.ContainsFunc(o.resting, func(r TrunkChoice) bool { return r.at(ch.TrunkID, ch.Second) }) {
		o.resting = append(o.resting, ch)
		if !o.addressed[hopEndpoint(ch)] {
			o.restSince = c.e.now()
		}
	}
	c.After(restTimer, restAgain)
}

// lastResort is the first resting hop that was not dialled by its address yet, -1 for
// none.
func (o *OutboundDial) lastResort() int {
	return slices.IndexFunc(o.resting, func(ch TrunkChoice) bool { return !o.addressed[hopEndpoint(ch)] })
}

// quiet reports whether the ringing line of an emergency call said nothing so far.
func (o *OutboundDial) quiet() bool {
	l := o.leg
	return l != nil && !l.Gone && l.State == LegNew && !l.progress && len(o.lineLegs()) == 1 && o.choice.Location == "" &&
		(!o.choice.atLast || o.patient == l) && o.second == nil && o.dropped == nil && o.leaving == nil
}

// checkResting asks beside the loop whether the providers of the hops that rest answer
// now, and those of the silent ones the call left, while a line rings as the last one. One
// that does has its turn when the line that rings had its ring time. While that line says
// nothing, all other silent and refused hops are asked about, and one that answers has its
// turn at once (isSooner).
func (o *OutboundDial) checkResting(c *Call) {
	if o.overdue(c) {
		return
	}
	answers, quiet := c.e.cfg.LineAnswers, o.quiet()
	hops := slices.Clone(o.resting)
	silent := func(chs []TrunkChoice) {
		hops = append(hops, slices.DeleteFunc(slices.Clone(chs), func(ch TrunkChoice) bool { return ch.rang || ch.Skipped != "" })...)
	}
	waits := o.waits(c)
	if !o.limited || quiet || waits {
		silent(o.left)
	}
	if quiet {
		silent(o.again)
		silent(o.d.Trunks[min(o.next, len(o.d.Trunks)):])
		for _, h := range o.refused {
			if !h.out && h.answered.IsZero() {
				hops = append(hops, h.TrunkChoice)
			}
		}
		if len(hops) > 0 {
			// Its own provider too: Asterisk repeats the call after up to 16 seconds only
			hops = append(hops, o.choice)
		}
	}
	if answers == nil || len(hops) == 0 {
		return
	}
	again := restAgain
	if quiet || waits {
		again = quietAgain
	}
	c.After(restTimer, again)
	if len(o.lineLegs()) == 0 && !waits || c.e.replaced {
		return
	}
	for _, ch := range hops {
		name := hopEndpoint(ch)
		if o.asking[name] {
			continue
		}
		if o.asking == nil {
			o.asking = map[string]bool{}
		}
		o.asking[name] = true
		up := false
		c.e.besideFor(lineCheckFor, func(ctx context.Context, _ asterisk.Port) (err error) {
			up, err = answers(ctx, name, true)
			return err
		}, func(error) {
			if c.ended || c.app != Application(o) || c.e.runCtx.Err() != nil {
				return
			}
			turn, sooner := c.e.now(), o.quiet() && !o.soon[name]
			if !sooner && o.ends.After(turn) {
				turn = o.ends // after the line that rings
			}
			if delete(o.asking, name); !up || o.overdue(c) || !o.hasTimeAt(c, turn) {
				if o.looks && len(o.asking) == 0 {
					c.After("outbound", 0)
				}
				return
			}
			if sooner {
				if o.choice.at(ch.TrunkID, ch.Second) && o.alive != o.leg {
					o.alive, o.aliveAt = o.leg, c.e.now()
				}
				leg := o.leg
				c.e.after(ownFirst, func() {
					if !c.ended && c.app == Application(o) && o.leg == leg && o.quiet() && (o.alive != leg || c.e.now().Sub(o.aliveAt) >= aliveFor) {
						o.isSooner(c, ch)
					}
				})
			} else {
				o.isBack(c, ch)
			}
		})
	}
}

// waits reports whether an emergency call is through its route and no line rings, while
// refused hops are checked for the time that is left (waitsForRoute).
func (o *OutboundDial) waits(c *Call) bool {
	return o.whole.over && len(o.refused) > 0 && len(o.lineLegs()) == 0 && o.leaving == nil && len(o.doubtful) == 0 && c.e.now().Before(o.whole.ends())
}

const (
	// quietAgain is how often the hops are checked while the ringing line says nothing.
	quietAgain = 5 * time.Second
	// aliveFor is how much longer a line that says nothing keeps the call once its own
	// provider answers a check: it is there, and may only be slow with the call.
	aliveFor = 5 * time.Second
	// ownFirst is how long the answer of another provider waits for that one.
	ownFirst = 500 * time.Millisecond
)

// isSooner leaves the line that says nothing for a hop whose provider answers, when Asterisk
// says that nothing came back from that line. Its provider may answer itself: then it is
// dialled anew. The line that is left has the next turn, with its whole ring time, and the
// other one only seconds before that when it says nothing either.
func (o *OutboundDial) isSooner(c *Call, ch TrunkChoice) {
	leg, said := o.leg, false
	if o.asked == leg || !o.queues(ch) {
		return
	}
	o.asked = leg
	c.e.beside(func(ctx context.Context, p asterisk.Port) (err error) {
		said, err = lineSaid(ctx, p, leg.Channel)
		return err
	}, func(err error) {
		// An answer whose event is here connects, whatever was told
		c.e.handleWaiting()
		if o.asked == leg {
			o.asked = nil
		}
		if c.ended || c.app != Application(o) || o.leg != leg || !o.quiet() || err != nil || said || !o.queues(ch) || !o.hasTimeFor(c) {
			return
		}
		o.sooner = &ch
		o.dropSilent(c, leg)
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// queues reports whether a hop is still to come, or rings.
func (o *OutboundDial) queues(ch TrunkChoice) bool {
	at := func(h TrunkChoice) bool { return h.at(ch.TrunkID, ch.Second) }
	return at(o.choice) || slices.ContainsFunc(o.d.Trunks[min(o.next, len(o.d.Trunks)):], at) || slices.ContainsFunc(o.redial, at) || slices.ContainsFunc(o.again, at) || slices.ContainsFunc(o.left, at) ||
		slices.ContainsFunc(o.resting, at) || slices.ContainsFunc(o.refused, func(h *refusedHop) bool { return at(h.TrunkChoice) })
}

// takeSooner takes the hop that goes before the others from where it waited.
func (o *OutboundDial) takeSooner(c *Call) *refusedHop {
	ch := *o.sooner
	o.sooner = nil
	at := func(h TrunkChoice) bool { return h.at(ch.TrunkID, ch.Second) }
	o.d.Trunks = append(slices.Clone(o.d.Trunks[:o.next]), slices.DeleteFunc(slices.Clone(o.d.Trunks[o.next:]), at)...)
	o.again, o.left, o.resting = slices.DeleteFunc(o.again, at), slices.DeleteFunc(o.left, at), slices.DeleteFunc(o.resting, at)
	o.refused = slices.DeleteFunc(o.refused, func(h *refusedHop) bool { return at(h.TrunkChoice) })
	if o.soon == nil {
		o.soon = map[string]bool{}
	}
	o.soon[hopEndpoint(ch)] = true
	if ch.waited {
		o.whole.turn, o.whole.turnAt = ch.turn, c.e.now() // it had its turn with this
	}
	ch.Location, ch.noLocation, ch.waited, ch.silent, ch.byAddress, ch.last = "", true, false, false, false, false
	ch.sooner = !o.choice.at(ch.TrunkID, ch.Second)
	h := &refusedHop{TrunkChoice: ch, place: o.places, answered: c.e.now()}
	o.places++
	return h
}

// waitsAgain gives the ringing hop, which is hung up for another one, the next turn after
// that, with its whole ring time.
func (o *OutboundDial) waitsAgain(c *Call) {
	if o.whole.until.IsZero() {
		o.whole.until = o.ends.Add(time.Duration(o.turns) * o.emergencyRing(c))
	}
	ch := o.choice
	ch.silent, ch.noLocation, ch.Location, ch.byAddress, ch.last, ch.sooner = true, true, "", false, false, false
	o.whole.ring = 0 // it counts then
	if o.next < len(o.d.Trunks) || ch.waited {
		ch.waited = true
		o.d.Trunks = slices.Insert(slices.Clone(o.d.Trunks), o.next, ch)
		return
	}
	ch.waited = false
	o.again = slices.Insert(slices.Clone(o.again), 0, ch)
}

// isBack gives a hop whose provider answers again its turn, after the ring time of the
// line that rings.
func (o *OutboundDial) isBack(c *Call, ch TrunkChoice) {
	o.looks = false
	at := func(h TrunkChoice) bool { return h.at(ch.TrunkID, ch.Second) }
	rests := len(o.resting) + len(o.left)
	o.resting, o.left = slices.DeleteFunc(o.resting, at), slices.DeleteFunc(o.left, at)
	if len(o.resting)+len(o.left) == rests {
		return // it had its turn meanwhile
	}
	o.refused = append(o.refused, &refusedHop{TrunkChoice: ch, place: o.places, answered: c.e.now()})
	o.places++
	c.dirty = true
	if legs := o.lineLegs(); len(legs) > 0 && !o.limited && o.leaving == nil {
		// The line rang as the last one until now
		from := legs[len(legs)-1].StartedAt
		if rang := legs[len(legs)-1].RingingAt; rang.After(from) {
			from = rang // it has just come back itself
		}
		o.limited, o.ends = true, from.Add(o.emergencyRing(c))
		c.After("outbound", max(0, o.ends.Sub(c.e.now())))
	} else if len(legs) == 0 {
		o.hopChecked(c)
	}
	if !c.ended {
		c.save()
	}
}

// addressOf is the SIP address of a hop's server, "" when none is known.
func (e *Engine) addressOf(ch TrunkChoice) string {
	ctx, cancel := e.command()
	routing, err := e.routing(ctx)
	cancel()
	if err != nil || routing == nil {
		return ""
	}
	if ch.Second {
		return routing.Trunks[ch.TrunkID].SecondAddress
	}
	return routing.Trunks[ch.TrunkID].Address
}

// hopChecked goes on after a check of a refused hop: with the next hop, or, while
// a line still rings beyond its ring time, with the end of that (endRing). The
// call may be with another server that took the application over: nothing is
// dialled until it comes back.
func (o *OutboundDial) hopChecked(c *Call) {
	if c.e.replaced {
		c.After(checkedTimer, time.Second)
		return
	}
	if len(o.lineLegs()) == 0 {
		o.tryNext(c)
	} else if o.leaving == nil && c.timers["outbound"] == nil {
		c.After("outbound", 0)
	}
}

// silentFirst reports whether hops whose dial Asterisk did not answer are to go
// before the refused ones: nobody knows of a fault of theirs.
func (o *OutboundDial) silentFirst(c *Call) bool {
	return len(o.silent) > 0 && c.e.now().Before(o.silentUntil)
}

// awaitAsterisk dials the silent hops again as soon as Asterisk answers a
// question, asked beside the loop.
func (o *OutboundDial) awaitAsterisk(c *Call) {
	unheard := slices.Clone(o.unheard)
	c.e.beside(func(ctx context.Context, p asterisk.Port) error {
		if err := askApplication(ctx, p); err != nil {
			return err
		}
		for _, id := range unheard {
			// Asterisk made it after all: it is being hung up (ari.Client.Originate)
			if _, err := p.Channel(ctx, id); !errors.Is(err, asterisk.ErrNotFound) {
				return errStillThere
			}
		}
		return nil
	}, func(err error) {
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
			hops := o.silent
			o.silent, o.unheard = nil, nil
			if o.next < len(o.d.Trunks) {
				// They have their turn with the silent ones
				o.redialled, o.silentUntil = true, time.Time{}
				for _, ch := range hops {
					o.owe(ch)
				}
			}
			o.tryNext(c)
		default:
			// Once: a dial holds up the loop while it waits
			o.redial, o.silent, o.unheard, o.silentUntil = append(o.redial, o.silent...), nil, nil, c.e.now()
			if o.next < len(o.d.Trunks) {
				o.redialled, o.silentUntil = true, time.Time{}
			}
			o.tryNext(c)
		}
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// staysFor reports whether an emergency call that has no line left, or only the one that rings,
// goes on for looks at the lines that rest. It is sooner at its end when a line whose dial got no
// answer was dialled again in its own turn, and would have reached a provider that is back in that
// time. Each hop's ring time and one more is what it can have saved at most. It goes on for one
// of them at least, and for more only within the call's time (overdue).
func (o *OutboundDial) staysFor(c *Call) bool {
	if !o.secondDial {
		return false
	}
	if now := c.e.now(); o.staysUntil.IsZero() {
		ring := o.emergencyRing(c)
		o.staysUntil = now.Add(max(ring, min(time.Duration(o.turns+1)*ring, o.until.Sub(now))))
		if o.until.Before(o.staysUntil) {
			o.until = o.staysUntil // a line that is back is dialled
		}
	}
	return c.e.now().Before(o.staysUntil)
}

// errStillThere says that a channel whose dial got no answer is there now.
var errStillThere = errors.New("engine: a channel of a dial that got no answer is not hung up yet")

// unanswered reports whether an emergency call has a line whose dial Asterisk did not answer.
// Nobody knows how that line is, so one that says nothing is left for it as for a line that is
// still to try.
func (o *OutboundDial) unanswered() bool { return o.emergency && o.pass == 0 && len(o.silent) > 0 }

// hasNextHop reports whether the dial has another hop after the ringing
// one: one still to try, one Asterisk refused, whose provider may answer
// now (#3224), or one to go back to.
func (o *OutboundDial) hasNextHop() bool {
	return o.hopUntried() || o.wasNotLast() || len(o.refused) > 0 || o.goesBack()
}

// wasNotLast reports whether the ringing hop has its turn after the short first round and
// was not the last one of the route: it is left at its ring time, and the call comes back
// to it.
func (o *OutboundDial) wasNotLast() bool { return o.choice.waited && o.choice.turn < o.turns }

// goesBack reports whether the dial goes back, after the ringing hop, to one
// it left already: only in the first round (#2264).
func (o *OutboundDial) goesBack() bool { return o.pass == 0 && len(o.left)+len(o.silent) > 0 }

// hopUntried reports whether a hop is still to try in this round: the line's
// other server, a line of the route, or a hop left at the ring time in the
// round before.
func (o *OutboundDial) hopUntried() bool {
	if o.second != nil || len(o.redial) > 0 || len(o.again) > 0 {
		return true
	}
	for _, ch := range o.d.Trunks[min(o.next, len(o.d.Trunks)):] {
		if ch.Skipped == "" {
			return true
		}
	}
	return false
}

// lineRing is how long the hop just dialled may ring: the emergency ring
// time for an emergency call with another hop to go, the outbound ring
// time at most; 0 leaves the outbound ring time, as for any outside
// call and for the last hop of an emergency call. Which hop is last is
// hasNextHop's: the dial goes back to the hops it left at the ring time,
// and the last of those rings as long as the last line did before #2264.
func (o *OutboundDial) lineRing(c *Call) time.Duration {
	if !o.emergency || !o.hasNextHop() && (!o.choice.atLast || !o.overdue(c)) {
		return 0
	}
	return o.emergencyRing(c)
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
	ch.waited, ch.silent, ch.byAddress, ch.atLast, ch.sooner = false, false, false, false, false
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
// hop to go it moves on to it (#2264). When the only ones to try are those
// Asterisk refused, the line rings on while they are checked, and as the last one
// when no provider of theirs answers: a line that lives is not left for a dead one.
func (o *OutboundDial) endRing(c *Call) {
	o.looks = false
	if o.limited && o.playsOn(c) {
		return
	}
	over := o.overdue(c)
	if legs := o.lineLegs(); o.limited && len(legs) > 0 {
		if !o.hopUntried() && !o.silentFirst(c) && len(o.refused) > 0 && o.checkedHop(c) == nil {
			return // hopChecked asks again
		}
		if (!over || rang(legs) && !o.hasAddress(c)) && !o.hasNextHop() && !o.swallowed() {
			o.ringOn(c, legs)
			return
		}
	}
	if o.limited || o.swallowed() {
		o.leaveRinging(c)
		return
	}
	if c.e.isLeaving() {
		// The server stops: the next one goes on with the call
		if len(o.lineLegs()) == 0 {
			o.tryNext(c)
			return
		}
		o.ends = c.e.now().Add(o.emergencyRing(c))
		c.dirty = true
		c.After("outbound", o.ends.Sub(c.e.now()))
		return
	}
	if o.emergency && len(o.lineLegs()) > 0 && o.staysFor(c) {
		// The line rings on for the time the call saved, and the others are checked meanwhile
		c.After("outbound", o.staysUntil.Sub(c.e.now()))
		o.checkResting(c)
		return
	}
	rang := rang(o.lineLegs())
	if rang && !o.hasAddress(c) {
		o.rangLong, o.longRing = true, nil
	}
	if len(o.lineLegs()) > 0 && (o.hasAddress(c) || o.longRing != nil) {
		// Before the call ends, the lines that rest have their try by address, and then the one
		// that rang last stays
		o.until = c.e.now()
		o.leaveRinging(c)
		return
	}
	if o.emergency && !o.lookedLast && len(o.lineLegs()) > 0 && len(o.resting) > 0 && c.e.cfg.LineAnswers != nil {
		// Before the call ends, one more look at the lines that rest: one may be back since its
		// last check. The line rings on meanwhile (isBack)
		o.lookedLast, o.looks = true, true
		c.After("outbound", lineCheckFor)
		o.checkResting(c)
		return
	}
	if rang && o.staysLast(c) {
		return
	}
	if o.emergency && rang {
		// Nobody answered for minutes: the caller hears to take another phone
		c.Refuse(OutcomeNoAnswer, asterisk.CauseNoAnswer, PromptEmergencyNoRoute)
		return
	}
	c.GiveUp(OutcomeNoAnswer, asterisk.CauseNoAnswer)
}

// staysUntilLast is until when a line dialled at then stays as the last one (Config.EmergencyStays):
// the caller may be in the queue of the emergency service, and calling again puts them at its end.
func (o *OutboundDial) staysUntilLast(c *Call, then time.Time) time.Time {
	call, line := o.began.Add(c.e.cfg.EmergencyStays), then.Add(c.e.lineStays())
	if call.After(line) {
		return call
	}
	return line
}

// lineStays is how long the last line of an emergency call has from its own dial at least.
func (e *Engine) lineStays() time.Duration { return e.cfg.EmergencyStays / 2 }

// stayed reports whether the line that rings has been there for as long as the last one stays.
func (o *OutboundDial) stayed(c *Call, legs []*Leg) bool {
	return !c.e.now().Before(o.staysUntilLast(c, legs[len(legs)-1].StartedAt))
}

// staysLast has the line that rings when nothing else is left go on for as long as
// staysUntilLast says. It reports false once that is over.
func (o *OutboundDial) staysLast(c *Call) bool {
	if !o.emergency {
		return false
	}
	legs := o.lineLegs()
	until := o.staysUntilLast(c, legs[len(legs)-1].StartedAt)
	if !c.e.now().Before(until) {
		return false
	}
	o.ends = until
	c.dirty = true
	if c.timers[restTimer] == nil {
		c.After(restTimer, restAgain)
	}
	c.After("outbound", until.Sub(c.e.now()))
	return true
}

// playsOn keeps an emergency call at a line that plays something before it answers, for the
// outbound ring time also with another line to go: the caller is in a queue there. Asterisk is
// asked whether sound arrives, since it reports a session progress without any as well. A line
// it says nothing about counts as ringing.
func (o *OutboundDial) playsOn(c *Call) bool {
	leg := o.leg
	if !o.emergency || leg == nil || leg.Gone || !leg.progress || len(o.lineLegs()) != 1 {
		return false
	}
	stays := leg.StartedAt.Add(c.e.cfg.OutboundRingTimeout)
	if !c.e.now().Before(stays) {
		return false
	}
	goesOn := func() {
		o.ends = stays
		c.dirty = true
		c.After("outbound", max(0, stays.Sub(c.e.now())))
	}
	if o.heard == leg {
		if o.plays {
			goesOn()
		}
		return o.plays
	}
	o.heard, o.plays = leg, false
	packets := ""
	c.e.beside(func(ctx context.Context, p asterisk.Port) (err error) {
		packets, err = p.Variable(ctx, leg.Channel, soundVar)
		return err
	}, func(err error) {
		if c.ended || c.app != Application(o) || o.leg != leg || leg.Gone || o.leaving != nil {
			return
		}
		if n, _ := strconv.Atoi(packets); err == nil && n > 0 {
			o.plays = true
		}
		c.After("outbound", 0) // endRing again, which knows now
	})
	return true
}

// soundVar is how many packets of sound Asterisk got from the far side.
const soundVar = "CHANNEL(rtcp,rxcount)"

// hasAddress reports whether a line that rests still has its one try by address.
func (o *OutboundDial) hasAddress(c *Call) bool {
	return slices.ContainsFunc(o.resting, func(ch TrunkChoice) bool { return !o.addressed[hopEndpoint(ch)] && c.e.addressOf(ch) != "" })
}

// ringsLast gives an emergency call that is to end now the hop that rang last once more, where it
// stays (staysLast), whatever ended the rounds. The emergency service may answer late, and each
// hop with another one behind it rang only for the ring time per line.
func (o *OutboundDial) ringsLast() bool {
	if o.longRing == nil {
		return false
	}
	o.ringNow, o.longRing, o.rangLong = o.longRing, nil, true
	o.again = []TrunkChoice{*o.ringNow}
	return true
}

// rang reports whether one of the line legs rings, or sends sound without an answer.
func rang(legs []*Leg) bool {
	return slices.ContainsFunc(legs, func(l *Leg) bool { return !l.RingingAt.IsZero() || l.progress })
}

// overdue reports whether an emergency call has had its time. Providers that answer checks and
// take no call would else be dialled in turn for as long as the caller waits, who hears the
// ringing tone and not that they need another phone. The time is what the rounds over the
// route can take when every hop is left in each of them: a round is one hop shorter than the
// one before, and the last hop rings for the outbound ring time. The short first round comes
// on top. With many hops it is mostRings. After it the line that rings keeps its ring time, and
// each hop that said nothing and was not dialled by its address yet has that one try, for a
// ring time. The snapshot has how much of the time is left (timeLeft), so a server that takes the
// call over goes on with it.
func (o *OutboundDial) overdue(c *Call) bool {
	if !o.emergency {
		return false
	}
	now := c.e.now()
	if o.began.IsZero() {
		o.began = now
	}
	if o.until.IsZero() {
		o.until = now.Add(o.mostTime(c))
		c.After(timeLeftTimer, timeLeftEvery)
	}
	if now.Add(o.endTakesLonger(c)).Before(o.until) {
		return false
	}
	if !o.over {
		o.over = true
		left := slices.Concat(o.d.Trunks[min(o.next, len(o.d.Trunks)):], o.again, o.left)
		if !o.silentFirst(c) {
			// Asterisk did not answer their dial, and answers by now
			left = append(slices.Concat(left, o.redial), o.silent...)
			o.redial, o.silent = nil, nil
		}
		for _, h := range o.refused {
			left = append(left, h.TrunkChoice)
		}
		c.Logger().Warn("an emergency call had its time: its lines are not dialled in turn any more", "lines", len(left))
		for _, ch := range left {
			// One that said nothing has its try by address, also when it answered a check
			// just now. One that rang had the call already
			if ch.Skipped == "" && !ch.rang {
				o.rest(c, ch)
			}
		}
	}
	o.d.Trunks = o.d.Trunks[:min(o.next, len(o.d.Trunks))]
	o.again, o.left, o.refused, o.sooner, o.looked, o.choice.waited = nil, nil, nil, nil, true, false
	if o.ringNow != nil {
		o.again = []TrunkChoice{*o.ringNow}
	}
	return true
}

// timeLeftEvery is how often the snapshot says anew how much time the call has, also while a
// line rings and nothing else changes: servers that stop soon after their start do not give
// the call the same time again and again.
const timeLeftEvery = 10 * time.Second

const timeLeftTimer = "time left"

// timeLeft is that time in seconds for the snapshot, nil when it has not begun.
func (o *OutboundDial) timeLeft(c *Call) *int {
	if !o.emergency || o.until.IsZero() {
		return nil
	}
	steps := (max(0, o.until.Sub(c.e.now())) + timeLeftEvery - 1) / timeLeftEvery
	left := int(steps * timeLeftEvery / time.Second)
	return &left
}

// wasAddressed notes that a hop had its try by address.
func (o *OutboundDial) wasAddressed(ch TrunkChoice) {
	if o.addressed == nil {
		o.addressed = map[string]bool{}
	}
	o.addressed[hopEndpoint(ch)] = true
}

// mostTime is how long the dial of an emergency call goes on from now on at most (overdue).
func (o *OutboundDial) mostTime(c *Call) time.Duration {
	hops := len(o.again) + len(o.left) + len(o.refused) + len(o.resting) + len(o.silent) + len(o.redial)
	if o.leg != nil || o.unseen != nil {
		hops++
	}
	if o.second != nil {
		hops++
	}
	for _, ch := range o.d.Trunks[min(o.next, len(o.d.Trunks)):] {
		if ch.Skipped != "" {
			continue
		}
		if hops++; !ch.waited && c.e.hasSecond(ch.TrunkID) {
			hops++
		}
	}
	ring := o.emergencyRing(c)
	most := time.Duration(hops)*(ring+connectSilence) + c.e.cfg.OutboundRingTimeout
	for left := 1; left < hops; left++ {
		most += time.Duration(left)*ring + inviteLasts
	}
	// Each hop has its whole turn, however long the route is
	return max(min(most, mostRings*ring), time.Duration(hops)*(ring+connectSilence))
}

// endTakesLonger is by how much the lines are dialled in turn for less than mostRings, so that a
// call nobody takes stays under longestCall. After that time the line that rings has its ring
// time, each line that said nothing or was refused its try by address, the last of them for
// inviteLasts, and the one that rang last stays for lineStays (ringsLast).
func (o *OutboundDial) endTakesLonger(c *Call) time.Duration {
	if o.over {
		return 0
	}
	ring, tries, rang := o.emergencyRing(c), 0, rang(o.lineLegs())
	count := func(ch TrunkChoice) {
		rang = rang || ch.rang
		if ch.Skipped == "" && !ch.rang && !o.addressed[hopEndpoint(ch)] && c.e.addressOf(ch) != "" {
			tries++
		}
	}
	for _, ch := range slices.Concat(o.d.Trunks[min(o.next, len(o.d.Trunks)):], o.again, o.left, o.silent, o.redial, o.resting) {
		count(ch)
	}
	for _, h := range o.refused {
		count(h.TrunkChoice)
	}
	takes := ring + lineCheckFor
	if tries > 0 {
		// A line that answers a check meanwhile is dialled once more (hasTimeFor)
		takes += time.Duration(tries-1)*connectSilence + inviteLasts + ring
	}
	if rang && !o.rangLong {
		takes += c.e.lineStays()
	}
	return max(0, mostRings*ring+takes-longestCall(ring))
}

// longestCall is how long an emergency call nobody takes lasts at most: just under 14 minutes
// with the default ring time per line, and with a longer one as many ring times.
func longestCall(ring time.Duration) time.Duration {
	const most = 835 * time.Second
	return max(most, most/DefaultEmergencyRing*ring)
}

// hasTimeFor reports whether a line that is back can still be dialled once more for its ring
// time. When the call had its time, that is so as long as the line that rang last can stay for
// lineStays after it and the call stays under its longest time.
func (o *OutboundDial) hasTimeFor(c *Call) bool { return o.hasTimeAt(c, c.e.now()) }

// hasTimeAt is hasTimeFor for a dial that goes out at then.
func (o *OutboundDial) hasTimeAt(c *Call, then time.Time) bool {
	if !o.over {
		return true
	}
	then = then.Add(o.emergencyRing(c))
	if o.longRing != nil {
		then = then.Add(c.e.lineStays())
	}
	return !then.After(o.began.Add(longestCall(o.emergencyRing(c))))
}

// mostRings is how many ring times an emergency call goes from line to line at most, six
// and a half minutes by default. The last tries come after it, and all in all it is less than ten.
const mostRings = 13

// ringOn has the ringing line ring as long as the last hop does.
func (o *OutboundDial) ringOn(c *Call, legs []*Leg) {
	var from time.Time
	for _, l := range legs {
		if l.StartedAt.After(from) {
			from = l.StartedAt
		}
	}
	o.ends, o.limited = from.Add(c.e.cfg.OutboundRingTimeout), false
	c.dirty = true
	if c.timers[restTimer] == nil {
		c.After(restTimer, restAgain)
	}
	c.After("outbound", max(0, o.ends.Sub(c.e.now())))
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
	rang := rang(a.legs)
	for _, l := range a.legs {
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
		if left.rang = rang; rang && o.emergency && (!o.rangLong || o.hasAddress(c) && !o.stayed(c, a.legs)) {
			// Also when another line had the time before: a try by address still to come is no
			// reason to leave this one for good. Each hop has one, so this ends
			o.longRing = &left
		}
		o.comesBack(left)
	}
	o.leaving = a
	if len(a.legs) == 0 {
		o.hopLeft(c, a)
		return
	}
	c.dirty = true // the next server has to know of the hang-up
	ids, errs := make([]asterisk.ChannelID, len(a.legs)), make([]error, len(a.legs))
	for i, l := range a.legs {
		ids[i], l.hangupAt = l.Channel, c.e.now()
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
	p := &adoptDial{EmergencyDial: true, Reached: slices.Clone(o.reached), Second: o.choice.Second, Ends: o.ends, TimeLeft: o.timeLeft(c),
		Location: o.leg != nil && o.choice.Location != "", Extension: o.forExtension, Device: o.forDevice}
	for _, name := range slices.Sorted(maps.Keys(o.addressed)) {
		p.Addressed = append(p.Addressed, adoptHop{Line: trunkOfEndpoint(name), Second: endpointOnSecond(name)})
	}
	if !c.helpLine {
		p.Number = o.d.Number
	}
	if o.second != nil {
		p.Other = "first"
		if o.second.Second {
			p.Other = "second"
		}
	}
	left := slices.Concat(o.redial, o.silent, o.left)
	if o.plain != nil {
		// Still to come, as while another line leg rings
		plain := *o.plain
		plain.noLocation = true
		left = withHop(left, plain)
	}
	p.Left, p.Again, p.Pass = hopsOf(left), hopsOf(o.again), o.pass
	for _, h := range o.refused {
		// A server that does not know the mark goes back to them
		p.Left = append(p.Left, adoptHop{Line: h.TrunkID, Second: h.Second, NoLocation: h.noLocation, Refused: true})
	}
	for _, ch := range o.d.Trunks[min(o.next, len(o.d.Trunks)):] {
		if ch.waited {
			p.Left = append(p.Left, adoptHop{Line: ch.TrunkID, Second: ch.Second, NoLocation: ch.noLocation, Waited: true, Refused: !ch.silent})
		}
	}
	for _, ch := range o.resting {
		p.Left = append(p.Left, adoptHop{Line: ch.TrunkID, Second: ch.Second, NoLocation: true, Refused: true})
	}
	if last := cmp.Or(o.longRing, o.ringNow); last != nil {
		p.RangLast = &adoptHop{Line: last.TrunkID, Second: last.Second, NoLocation: last.noLocation}
	}
	p.RangLong = o.rangLong
	if !o.began.IsZero() {
		// Rounded up: servers that stop again and again do not make the call longer
		p.Lasts = int((c.e.now().Sub(o.began) + timeLeftEvery - 1) / timeLeftEvery * timeLeftEvery / time.Second)
	}
	return p
}

// hangsUp reports whether Asterisk was asked to hang a line leg up and has not
// answered yet.
func (o *OutboundDial) hangsUp(l *Leg) bool {
	return o != nil && (l == o.dropped || o.leaving != nil && slices.Contains(o.leaving.legs, l))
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
	owed := false // the hop has its turn again after the short first round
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
		o.dropped = nil
		if o.choice.Location != "" {
			plain := o.choice
			o.plain = &plain
		} else {
			// As when Asterisk gives a silent server up (408)
			leg.Result, leg.Cause, leg.DialStatus = LegUnavailable, asterisk.CauseNoUserResponse, ""
			c.syncLeg(leg)
			if o.emergency && !o.choice.atLast {
				if owed = true; o.sooner != nil {
					o.waitsAgain(c)
				} else {
					silent := o.choice
					silent.silent, silent.sooner = true, false
					o.whole.turn = 0 // its turn is still to come
					o.owe(silent)
				}
			} else if o.emergency {
				o.rest(c, o.choice)
				if o.sooner != nil {
					delete(o.addressed, hopEndpoint(o.choice)) // it was not done yet
				}
			}
		}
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
		o.connect(c, leg)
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
	if o.emergency && leg.RingingAt.IsZero() && !leg.progress && c.e.now().Sub(leg.StartedAt) >= min(o.emergencyRing(c), inviteLasts) {
		if o.hadTime == nil {
			o.hadTime = map[string]bool{}
		}
		o.hadTime[hopEndpoint(o.choice)] = true
	}
	o.leg = nil
	refused := o.choice.Location != "" && refusesLocation(leg)
	if refused {
		if o.plain != nil && !o.plain.at(o.choice.TrunkID, o.choice.Second) {
			// That of a line that went before, while this one rang
			before := *o.plain
			before.Location, before.noLocation = "", true
			o.comesBack(before)
		}
		plain := o.choice
		o.plain = &plain
	}
	if live := o.lineLegs(); len(live) > 0 {
		// Another line leg still rings: it is the hop now, and nothing is
		// dialled while it lives (#2358)
		o.leg = live[len(live)-1]
		o.others = slices.DeleteFunc(o.others, func(l *Leg) bool { return l == o.leg })
		if o.emergency {
			o.hopIs(o.hopOf(c, o.leg))
		}
		return
	}
	if !o.emergency {
		if again, ok := c.DialOwnNumber(leg); ok {
			o.leg, o.ends = again, leg.StartedAt.Add(c.e.cfg.OutboundRingTimeout)
			if o.noSign {
				c.After(hearTimer, c.e.firstWord(again.Trunk))
			}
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
		overdue := o.emergency && o.limited && leg.Trunk == o.choice.TrunkID && !c.e.now().Before(o.ends)
		if last := o.longRing; last != nil && !overdue && leg.Trunk == o.choice.TrunkID && last.at(o.choice.TrunkID, o.choice.Second) &&
			leg.Cause != asterisk.CauseNoUserResponse {
			o.longRing = nil // it refuses the call by now
		}
		if overdue {
			// Its ring time was over: a server that stopped as it left the line
			// may have had it hung up (#3246)
			o.comesBack(o.choice)
		} else if o.emergency && !owed && (!o.choice.atLast || o.patient == leg) && leg.Trunk == o.choice.TrunkID &&
			leg.Cause == asterisk.CauseNoUserResponse && leg.RingingAt.IsZero() && !leg.progress {
			// Nothing came back until Asterisk gave the call up
			o.rest(c, o.choice)
		}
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

// hopIs makes another line leg's hop the ringing one, after the dial's own is gone.
// The other server of that one's line is still to try, after the lines of the route.
func (o *OutboundDial) hopIs(ch TrunkChoice) {
	if o.second != nil && o.second.TrunkID != ch.TrunkID {
		o.comesBack(*o.second)
		o.second = nil
	}
	o.choice = ch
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
	case restTimer:
		o.checkResting(c)
	case timeLeftTimer:
		c.keepForAdoption()
		c.After(timeLeftTimer, timeLeftEvery)
	case hearTimer:
		o.hearLine(c)
	case checkedTimer:
		o.hopChecked(c)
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
	if o, ok := c.app.(*OutboundDial); ok && o.emergency {
		// Any of its lines may be the last one, which stays (staysLast)
		limit = max(limit, o.staysUntilLast(c, c.e.now()).Sub(c.e.now())+5*time.Second)
	}
	if choice.last {
		// An Asterisk that stood still ends no line by its own limit that the
		// call still waits for (staysAtRingTime)
		limit += silentFor
	}
	dial := "PJSIP/" + choice.Number + "@" + endpoint
	if choice.byAddress {
		dial = "PJSIP/" + endpoint + "/sip:" + choice.Number + "@" + strings.TrimPrefix(c.e.addressOf(choice), "sip:")
	}
	err := c.Do("originate", func(ctx context.Context, p asterisk.Port) error {
		_, err := p.Originate(ctx, asterisk.OriginateRequest{
			ID:        l.Channel,
			Endpoint:  dial,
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

// firstWord is how long a server of a line may stay silent on an ordinary call.
func (e *Engine) firstWord(trunkID string) time.Duration {
	ctx, cancel := e.command()
	routing, err := e.routing(ctx)
	cancel()
	if err == nil && routing != nil && routing.Trunks[trunkID].Connects {
		return connectSilence
	}
	return serverSilence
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
