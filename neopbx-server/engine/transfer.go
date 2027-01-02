package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Transfers, and the conference of three.
//
// The engine carries out every transfer itself. Each device and trunk leg
// has PJSIP_TRANSFER_HANDLING set to "ari-only", so a phone's SIP REFER
// reaches the engine as ChannelTransfer and Asterisk moves no channel by
// itself. The engine answers the phone with Port.TransferProgress, which
// Asterisk sends on in a NOTIFY: answered when the engine took the
// transfer, declined when it refused it (the phone then keeps its call).
//
// A blind transfer (a phone's REFER to a number, or Engine.Transfer):
//
//  1. The target is resolved like a number the transferring extension
//     dials, with its rights: barring, block lists, outbound rules and
//     caller ID. A number that leads nowhere refuses the transfer.
//  2. The transferring leg is hung up with the result "transferred" and
//     the talk segment closes with the same word. The other party stays
//     in the call's bridge and hears music on hold.
//  3. The target rings (Features.TransferRingTimeout for an extension)
//     and sees the waiting party's name and number. When it answers, the
//     two talk and both phones are told who they talk to now (connected
//     line).
//  4. When the target does not answer, is busy or cannot be reached, the
//     transferring extension rings again (Features.TransferRingBack);
//     when that does not answer either, the call ends.
//
// An attended transfer (a phone's REFER with Replaces, or
// Engine.JoinCalls) joins the far parties of two calls of the same
// extension: the far party of the second call moves into the first call's
// bridge, the extension's two legs are hung up with the result
// "transferred", and the second call ends. When the second call still
// rings, the first call is transferred blind to the number it rings; a
// transfer refused there leaves both calls. A phone's Replaces decides
// which call is joined, whatever number its Refer-To names.
//
// A merge (Engine.Merge) does the same but keeps the extension in the
// call: the three talk in one bridge, and the call goes on while two are
// left.

// The errors of the call control requests.
var (
	ErrNotParty        = errors.New("engine: the extension has no part in this call")
	ErrNotAnswered     = errors.New("engine: the call is not answered")
	ErrNotTwoParties   = errors.New("engine: the call has more than two parties")
	ErrHeldByOther     = errors.New("engine: another party holds the call")
	ErrHeldByPhone     = errors.New("engine: the phone holds the call and has to resume it")
	ErrTransferRefused = errors.New("engine: the number cannot be reached from this extension")
	// ErrRecordingNotStopped refuses a transfer, a park, a join or a
	// merge: the call's recording could not be stopped, and nobody else
	// joins a call that is still being recorded for the parties before.
	ErrRecordingNotStopped = errors.New("engine: the recording could not be stopped, so nobody else can join the call yet")
	ErrNotJoinable         = errors.New("engine: these calls cannot be joined")
	ErrAlreadyConnected    = errors.New("engine: both calls are the same")
)

// The leg results of transfers.
const (
	// LegTransferred: the leg handed its call to someone else and left,
	// or (on the call it came from) it moved into another call.
	LegTransferred LegResult = "transferred"
	// LegMerged: the leg's party moved into a conference of three, or the
	// extension's leg of the second call left because the first call took
	// its party.
	LegMerged LegResult = "merged"
)

// phoneTransfer carries out a transfer a phone asked for with SIP REFER.
func (e *Engine) phoneTransfer(ev asterisk.ChannelTransfer) {
	if ev.State != "" {
		// Asterisk repeats the event with the state the engine reported.
		return
	}
	if x, ok := e.legs[ev.Channel.ID]; !ok || x.call.ended {
		e.declineTransfer(ev.Channel.ID)
		return
	}
	// A change of parties may wait for a recording to stop; it then runs
	// again, from the lookup of the leg on (guarded): a phone that hung up
	// meanwhile has its transfer refused.
	e.guarded(context.Background(), func() error {
		x, ok := e.legs[ev.Channel.ID]
		if !ok || x.call.ended {
			return ErrCallNotFound
		}
		return e.phoneTransferOf(x, ev)
	}, func(err error) {
		if err != nil {
			e.log.Info("a phone's transfer was refused", "channel", ev.Channel.ID, "destination", ev.Destination, "err", err)
			e.declineTransfer(ev.Channel.ID)
		}
		e.saveDirty()
	})
}

// phoneTransferOf carries out the transfer of x's phone.
func (e *Engine) phoneTransferOf(x *Leg, ev asterisk.ChannelTransfer) error {
	c := x.call
	var err error
	switch {
	case ev.Replaced != nil || ev.ReplacesCallID != "":
		// An attended transfer. Replaces names the call to join, whatever
		// the user part of Refer-To says: phones such as baresip, Linphone
		// and most desk phones put the target's number there as well
		// (RFC 3891, RFC 5589), and Asterisk passes it on as Destination.
		// A dialog Asterisk or the engine does not know, or a call of
		// someone else, refuses the transfer; it never turns into a blind
		// transfer to that number.
		err = ErrNotJoinable
		if ev.Replaced == nil {
			break
		}
		if y, ok := e.legs[ev.Replaced.ID]; ok {
			err = e.join(x, y, true, false)
		}
	case ev.Destination != "":
		err = c.blindTransfer(x, ev.Destination, true)
	default:
		err = ErrNotJoinable
	}
	return err
}

// transferTellTime is how long telling a phone how its transfer goes may take.
const transferTellTime = 2 * time.Second

// transferTellPause: a phone that couldn't be told is left alone for a while.
const transferTellPause = 30 * time.Second

// transferAnswer is what a phone is told about its transfer, and what comes
// after it, told or not (nil for nothing).
type transferAnswer struct {
	state asterisk.TransferState
	then  func()
}

func (a transferAnswer) over() {
	if a.then != nil {
		a.then()
	}
}

// tellTransfer tells the phone on a channel how its transfer goes, beside the
// loop, so no other call and no step of this one waits for that phone. One
// answer goes out at a time, in order. A refusal that waits already does for
// the next one too, and after "answered" there is nothing more to say: the
// call leaves the phone. During transferTellPause the phone is told nothing.
func (e *Engine) tellTransfer(id asterisk.ChannelID, a transferAnswer) {
	if e.transferPauses[id] != nil {
		a.over()
		return
	}
	waiting := e.transferAnswers[id]
	if n := len(waiting); a.state == asterisk.TransferDeclined && (n > 1 || n == 1 && waiting[0].state != a.state) {
		return
	}
	if e.transferAnswers == nil {
		e.transferAnswers = map[asterisk.ChannelID][]transferAnswer{}
	}
	e.transferAnswers[id] = append(waiting, a)
	if len(waiting) == 0 {
		e.sendTransferAnswer(id)
	}
}

func (e *Engine) sendTransferAnswer(id asterisk.ChannelID) {
	a := e.transferAnswers[id][0]
	e.besideFor(min(transferTellTime, e.cfg.CommandTimeout), func(ctx context.Context, p asterisk.Port) error {
		return p.TransferProgress(ctx, id, a.state)
	}, func(err error) {
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("could not tell a phone how its transfer went", "channel", id, "state", a.state, "err", err)
		}
		a.over()
		rest := e.transferAnswers[id][1:]
		if errors.Is(err, context.DeadlineExceeded) {
			e.pauseTransferAnswers(id)
			for _, a := range rest {
				a.over()
			}
			rest = nil
		}
		if len(rest) > 0 {
			e.transferAnswers[id] = rest
			e.sendTransferAnswer(id)
			return
		}
		delete(e.transferAnswers, id)
	})
}

// pauseTransferAnswers begins a channel's transferTellPause; the channel's end
// ends it too (resumeTransferAnswers).
func (e *Engine) pauseTransferAnswers(id asterisk.ChannelID) {
	if e.transferPauses == nil {
		e.transferPauses = map[asterisk.ChannelID]*timer{}
	}
	e.transferPauses[id] = e.after(transferTellPause, func() { delete(e.transferPauses, id) })
}

func (e *Engine) resumeTransferAnswers(id asterisk.ChannelID) {
	e.cancel(e.transferPauses[id])
	delete(e.transferPauses, id)
}

// declineTransfer tells a phone its transfer did not happen; it keeps its
// call.
func (e *Engine) declineTransfer(id asterisk.ChannelID) {
	e.tellTransfer(id, transferAnswer{state: asterisk.TransferDeclined})
}

// saveDirty saves every live call whose record changed.
func (e *Engine) saveDirty() {
	for _, c := range e.order {
		if !c.ended && c.dirty {
			c.save()
		}
	}
}

// blindTransfer hands the other party of x's call to number (see the
// package comment above). phone says the transfer came from x's phone,
// which is then told it worked.
func (c *Call) blindTransfer(x *Leg, number string, phone bool) error {
	t, err := c.planTransfer(x, number, nil)
	if err != nil {
		return err
	}
	return t.carryOut(phone)
}

// plannedTransfer is a blind transfer whose target is resolved and which
// the transferring extension may make; carryOut hands the call over.
type plannedTransfer struct {
	c    *Call
	x, r *Leg
	u    Extension
	d    Decision
	// guarded: the PartyGuards were asked before (join, for a
	// consultation that still rings).
	guarded bool
	number  string
}

// planTransfer resolves number for a blind transfer of x's call and checks
// everything that can refuse it, the call limits included. except is a
// call that ends before the transfer dials and so does not count against
// the limits (the ringing consultation call of a join). It changes
// nothing.
func (c *Call) planTransfer(x *Leg, number string, except *Call) (*plannedTransfer, error) {
	if c.fromBlocked {
		return nil, ErrFromBlocked
	}
	if err := c.mayControl(x); err != nil {
		return nil, err
	}
	r := c.other(x)
	if r == nil {
		return nil, ErrNotTwoParties
	}
	if c.holder != nil && c.holder != x {
		// The other party held the call through the API and is out of the
		// bridge: it would wait for the target in silence and still count
		// as holding once the target answers.
		return nil, ErrHeldByOther
	}
	if x.Device.ExtensionID == "" {
		// Only an extension transfers; a provider's REFER is refused.
		return nil, ErrNotParty
	}
	ctx, cancel := c.e.command()
	defer cancel()
	u, err := c.Directory().Extension(ctx, x.Device.ExtensionID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	routing, err := c.e.routing(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	d, err := Decide(ctx, c.Directory(), routing, u, c.e.asItIsNow(x.Device), number, false)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTransferRefused, err)
	}
	switch d.Kind {
	case DecideInternal:
		if d.Destination.Kind == DestinationExtension && d.Destination.Extension.ID == u.ID {
			return nil, ErrTransferRefused
		}
		if d.Destination.Kind == DestinationConferenceRoom && (c.rec.Emergency || c.helpLine) {
			// Neither the emergency service nor a help line goes into a
			// room full of people: a room can be recorded, and nobody
			// listens to such a call (decision P86). The call stays as it is.
			return nil, ErrNotPossibleForThisCall
		}
	case DecideOutbound:
		if reason := c.outsideRefusal(u, d.Number, except); reason != "" {
			return nil, fmt.Errorf("%w: %s", ErrTransferRefused, reason)
		}
		if except != nil {
			// The ringing call ends before the first call dials: one
			// trunk of the decision must take the first call then, or
			// the transfer would lose both (#1237).
			if reason := c.noUsableTrunk(d, except); reason != "" {
				return nil, fmt.Errorf("%w: %s", ErrTransferRefused, reason)
			}
		}
	case DecideEmergency:
	default:
		return nil, ErrTransferRefused
	}
	return &plannedTransfer{c: c, x: x, r: r, u: u, d: d, number: number}, nil
}

// noUsableTrunk says why no trunk of d would take the call now, not
// counting the legs of except, or "" when one would.
func (c *Call) noUsableTrunk(d Decision, except *Call) string {
	why := "no_trunk"
	for _, choice := range c.Servers(d.Trunks) {
		if choice.Skipped != "" {
			continue
		}
		reason := c.e.trunkUnusableAt(c, choice.TrunkID, false, except, choice.Second)
		if reason == "" {
			return ""
		}
		if why == "no_trunk" {
			why = reason
		}
	}
	return why
}

// carryOut makes the planned transfer. phone says the transfer came from
// x's phone, which is then told it worked.
func (t *plannedTransfer) carryOut(phone bool) error {
	c, x, r, u, d, number := t.c, t.x, t.r, t.u, t.d, t.number
	if x.Gone || c.ended || c.other(x) != r {
		return ErrNotParty
	}
	f := c.e.features()
	// The destination resolves for a call someone else hands on (P147a):
	// a resolver that refuses such calls sees it. A refused transfer
	// leaves the call as it was.
	was, taken := c.handedOn, false
	c.handedOn = true
	defer func() {
		if !taken {
			c.handedOn = was
		}
	}()
	var app Application
	switch d.Kind {
	case DecideInternal:
		app = c.e.cfg.Route(c, d.Destination)
		if rg, ok := app.(TimedRing); ok && f.TransferRingTimeout > 0 {
			rg.SetRingTimeout(f.TransferRingTimeout)
		}
	case DecideOutbound:
		// Asked without counting it yet: the record names the outside
		// number only once the transfer is taken
		if reason := c.outsideRefusal(u, d.Number, nil); reason != "" {
			return fmt.Errorf("%w: %s", ErrTransferRefused, reason)
		}
		// The number counts from its answer on, beside the outside number
		// the call may have (#2709)
		d.Trunks = slices.Clone(d.Trunks)
		for i := range d.Trunks {
			d.Trunks[i].transferred = true
		}
		app = newOutboundDial(d, false)
	case DecideEmergency:
		app = newEmergencyDial(d, u, x.Device)
	}
	if app == nil {
		return ErrTransferRefused
	}
	if !t.guarded {
		if err := c.beforePartyChange(d.Kind == DecideEmergency); err != nil {
			// The parties stay as they are: the companions look at them
			// again
			refusedChange(err, c)
			return err
		}
	}
	if d.Kind == DecideOutbound {
		// Asked again: the companions may have taken their time. The leg
		// counts once it is dialled (dialTrunk)
		if reason := c.outsideRefusal(u, d.Number, nil); reason != "" {
			c.partiesChanged()
			return fmt.Errorf("%w: %s", ErrTransferRefused, reason)
		}
	}

	// The transfer is taken.
	taken = true
	if d.Kind == DecideEmergency && !c.rec.Emergency {
		// The call goes to an emergency number: it is an emergency call
		// while the emergency service is on it (P138b)
		c.becomeEmergency()
		c.Logger().Warn("emergency call by transfer", "number", c.e.loggable(d.Number), "extension", u.Number)
	}
	c.closeSegment(string(LegTransferred))
	c.letGoOf(x, phone)
	if x == c.caller {
		c.caller = r
	}
	if x.held {
		// Asterisk plays music to r for x's hold; x is gone.
		c.unholdFor(r)
	}
	c.parties = nil
	c.state = CallRouting
	shown := c.shownParty(r)
	c.shown = &shown
	if d.Kind == DecideInternal {
		c.goesTo(d.Destination)
	}
	c.startBridgeMOH()
	c.rebounds = nil
	c.leaveSlot()
	c.transferredBy = u.ID
	if f.TransferRingBack {
		c.afterGiveUp = func(Outcome) Application { return c.ringBack(u, r) }
		c.ringBackTo = u.ID
	}
	c.Logger().Info("blind transfer", "from", x.Channel, "party", r.Channel, "number", c.e.loggable(number), "kind", d.Kind)
	c.publish(LiveCallChanged)
	c.Enter(app)
	return nil
}

// ringBack rings the transferring extension again after the target of
// its blind transfer did not take the call.
func (c *Call) ringBack(u Extension, r *Leg) Application {
	if r.Gone || c.ended {
		return nil
	}
	t := u.RingTimeout
	if t <= 0 {
		t = c.e.cfg.RingTimeout
	}
	// They rang last then; whom the call was passed on to stays behind them
	passed := c.passed
	c.goesTo(Destination{Kind: DestinationExtension, ID: u.ID, Number: u.Number, Extension: u})
	if len(passed) > 0 {
		c.passed = append(slices.Clone(passed), u.ID)
	}
	c.state = CallRouting
	c.Logger().Info("ringing the transferrer again", "extension", u.Number)
	return NewRingExtension(u, t)
}

// replacedLegGrace is how long the call a phone's transfer replaced (the
// call its REFER's Replaces names) stays up after the engine took the
// transfer. Asterisk tells the phone how the transfer went in NOTIFYs it
// sends on its own schedule after the engine reported the progress, and
// phones end the replaced call themselves after the final one. Hanging
// it up at once, while those were still going out, sometimes left the
// transferring phone's dialog without answers (#1270).
const replacedLegGrace = 2 * time.Second

// hangUpReplacedLater takes y, the call a phone's transfer replaced, out
// of the call's parties with result and hangs it up after
// replacedLegGrace, unless the phone ended it first. The call's clean-up
// leaves it alone until then.
func (c *Call) hangUpReplacedLater(y *Leg, result LegResult) {
	c.dropParty(y)
	if c.holder == y {
		c.holder = nil
	}
	y.Result = result
	c.syncLeg(y)
	y.heldBack = true
	y.heldBackTimer = c.e.after(replacedLegGrace, func() {
		y.heldBackTimer = nil
		y.heldBack = false
		c.Hangup(y, asterisk.CauseNormal, result)
		// As End's clean-up does: a hang-up that failed is tried again,
		// and the leg's end reaches the record
		c.retryCleanup()
		if c.dirty {
			c.save()
		}
		c.e.maybeRemove(c)
	})
}

// letGo takes x out of the call's parties and hangs it up with result.
func (c *Call) letGo(x *Leg, result LegResult) {
	c.takeOut(x, result)
	c.Hangup(x, asterisk.CauseNormal, result)
}

// letGoOf is letGo for the leg whose call was transferred. When its phone
// asked for the transfer, the phone is told first that it worked. The leg
// counts as gone at once, and it is hung up whether the phone could be told
// or not.
func (c *Call) letGoOf(x *Leg, phone bool) {
	if !phone || x.Gone || x.unmade {
		c.letGo(x, LegTransferred)
		return
	}
	c.takeOut(x, LegTransferred)
	x.leaving = true
	c.hungUp(x, asterisk.CauseNormal, nil)
	c.e.tellTransfer(x.Channel, transferAnswer{
		state: asterisk.TransferAnswered, then: func() { c.askHangup(x, asterisk.CauseNormal) },
	})
}

// takeOut takes x out of the call's parties with result.
func (c *Call) takeOut(x *Leg, result LegResult) {
	c.dropParty(x)
	if c.holder == x {
		c.holder = nil
	}
	x.Result = result
	c.syncLeg(x)
}

// unholdFor stops the music Asterisk plays to l because another party's
// phone held the call.
func (c *Call) unholdFor(l *Leg) {
	if l == nil || l.Gone {
		return
	}
	id := l.Channel
	c.Do("unhold", func(ctx context.Context, p asterisk.Port) error { return p.Unhold(ctx, id) })
}

// join connects the far party of y's call with the far party of x's call,
// x and y being legs of the same extension (see the package comment
// above). With merge the extension stays in the call as its third party.
func (e *Engine) join(x, y *Leg, phone, merge bool) error {
	c1, c2 := x.call, y.call
	if c1 == c2 {
		return ErrAlreadyConnected
	}
	if c1.fromBlocked || c2.fromBlocked {
		return ErrFromBlocked
	}
	if x.Device.ExtensionID == "" || x.Device.ExtensionID != y.Device.ExtensionID {
		return ErrNotJoinable
	}
	if err := c1.mayControl(x); err != nil {
		return err
	}
	r1 := c1.other(x)
	if r1 == nil {
		return ErrNotTwoParties
	}
	if c2.ended {
		return ErrCallNotFound
	}
	if c2.state != CallTalking {
		// The second call still rings: send the first one there instead.
		if merge || y != c2.caller || c2.rec.To.Number == "" {
			return ErrNotAnswered
		}
		// Everything that can refuse the transfer, the call limits
		// without the ringing call itself, is checked before the ringing
		// call ends, so a refused transfer leaves both calls.
		t, err := c1.planTransfer(x, c2.rec.To.Number, c2)
		if err != nil {
			return err
		}
		if err := c1.beforePartyChange(t.d.Kind == DecideEmergency); err != nil {
			refusedChange(err, c1)
			return err
		}
		t.guarded = true
		if phone {
			// The phone hears how the transfer went before its other
			// call ends
			c2.hangUpReplacedLater(y, LegTransferred)
		} else {
			y.Result = LegTransferred
			c2.syncLeg(y)
		}
		c2.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
		return t.carryOut(phone)
	}
	if err := c2.mayControl(y); err != nil {
		return err
	}
	r2 := c2.other(y)
	if r2 == nil {
		return ErrNotTwoParties
	}
	// Who the outside party the second call brings counts for (#2669)
	var brings *legOutside
	switch {
	case r2.outside != nil:
		brings = &legOutside{For: r2.outside.For, Number: r2.outside.Number}
	case r2.Trunk != "" && r2.Role != RoleCaller && c2.rec.OutsideFor != "":
		brings = &legOutside{For: c2.rec.OutsideFor, Number: c2.rec.OutsideNumber}
	}

	result := LegTransferred
	if merge {
		result = LegMerged
	}
	// Joining an emergency call, or bringing one in, is an emergency for
	// both calls: never held back or refused.
	emergency := c1.rec.Emergency || c2.rec.Emergency
	err1 := c1.beforePartyChange(emergency)
	if err1 != nil && !errors.Is(err1, errStopPending) {
		refusedChange(err1, c1)
		return err1
	}
	if err := c2.beforePartyChange(emergency); err != nil {
		// The first call's recording ended for nothing: its companions
		// look at its parties again
		refusedChange(err, c1, c2)
		return err
	}
	if err1 != nil {
		return err1
	}
	c1.endAdd("")
	c2.endAdd("")
	// r2 moves from c2 into c1's bridge.
	c2.closeSegment(string(result))
	c2.stopOutside(r2)
	c2.moveOut(r2, result)
	r2.outside = nil
	if brings != nil && (merge || c1.countsOutside()) {
		// The call may hold an outside number of its own: this one counts
		// beside it, from now on
		c1.startOutside(r2, brings)
		brings = nil
	}
	c1.adopt(r2)
	c1.handedOn = true
	if c2.rec.Emergency && !c1.rec.Emergency {
		// The first call now talks with the emergency service: it is an
		// emergency call while the service is on it (P138b)
		c1.becomeEmergency()
		c1.Logger().Warn("emergency call by transfer", "from", c2.ID)
	}
	if r2.calledBack && !c1.countsOutside() {
		// The emergency service may have moved in: the longest internal
		// call does not end the call any more (#2581)
		c1.stopDurationLimit()
		c1.limitFor, c1.limitWaits = 0, r2.doubted != nil
	}
	if c2.helpLine {
		// The help line joins the first call: it keeps no number, ends its
		// recording and the calls that listen to it (decision P86).
		c1.markHelpLine()
	}
	if c2.StringValue(ValueRecording) == "yes" {
		// Whoever said yes in the second call keeps it in the first; it
		// covers them and nobody else
		asked, _ := c2.Value(ValueRecordingAsked).([]string)
		mine, _ := c1.Value(ValueRecordingAsked).([]string)
		c1.SetValue(ValueRecordingAsked, append(slices.Clone(mine), asked...))
	}
	if c2.StringValue(ValueRecording) == "no" {
		// A caller who said no to recording keeps it in the call they
		// move into
		c1.SetValue(ValueRecording, "no")
	}
	if brings != nil || r2.outside != nil {
		// The outside party keeps counting for whom it went out: against
		// the calls at once (not while the emergency service is on the
		// call), its minutes, and its longest duration.
		if brings != nil {
			c1.rec.OutsideFor, c1.rec.OutsideNumber = brings.For, brings.Number
		}
		if c2.limitFor > 0 && (c1.limitFor == 0 || c2.limitFor < c1.limitFor) {
			c1.limitFor = c2.limitFor
			if c1.limit != nil && c1.e.now().Add(c1.limitFor).Before(c1.limitEnds) {
				c1.stopDurationLimit()
			}
		}
		c1.dirty = true
		if c1.state == CallTalking {
			c1.startDurationLimit()
		}
	}
	c1.presentAs(r2)
	if merge {
		c1.builder = x
	}
	if err := c1.addToBridge(r2); err != nil {
		c1.Logger().Error("could not move a party into the call", "leg", r2.Channel, "err", err)
	}
	if y.held {
		c1.unholdFor(r2)
	}
	if h := c1.holder; h != nil {
		// The first call was held through the API: everybody talks now.
		c1.stopBridgeMOH()
		c1.holder = nil
		if h != x || merge {
			_ = c1.addToBridge(h)
		}
	}
	c1.closeSegment(string(result))
	if merge {
		if x.held {
			// The phone still holds the first call: it hears the
			// conference once it takes it off hold.
			c1.unholdFor(r1)
		}
		c1.parties = []*Leg{x, r1, r2}
		c2.letGo(y, LegMerged)
	} else {
		if x.held {
			c1.unholdFor(r1)
		}
		c1.letGoOf(x, phone)
		if x == c1.caller {
			c1.caller = r1
		}
		c1.parties = []*Leg{r1, r2}
		if phone {
			c2.hangUpReplacedLater(y, LegTransferred)
		} else {
			c2.letGo(y, LegTransferred)
		}
	}
	c1.openTalk()
	c1.app = &Talk{Callee: r2}
	if !merge {
		c1.showEachOther()
	}
	c1.publish(LiveCallChanged)
	by := EndedByCallee
	if y == c2.caller {
		by = EndedByCaller
	}
	c2.End(OutcomeAnswered, by, asterisk.CauseNormal)
	c1.save()
	return nil
}

// moveOut takes a leg out of the call because it moves into another one.
// The call's record keeps it with result and the time it left.
func (c *Call) moveOut(l *Leg, result LegResult) {
	for i, m := range c.legs {
		if m == l {
			c.legs = append(c.legs[:i:i], c.legs[i+1:]...)
			break
		}
	}
	c.dropParty(l)
	r := &c.rec.Legs[l.index]
	r.Result = result
	r.EndedAt = c.e.now()
	c.dirty = true
	if c.caller == l {
		c.caller = nil
		for _, m := range c.legs {
			if !m.Gone {
				c.caller = m
				break
			}
		}
	}
}

// adopt takes a leg that comes from another call.
func (c *Call) adopt(l *Leg) {
	l.Role = RoleTransfer
	l.Result = ""
	c.addLeg(l)
}

// transferred handles a channel that entered the application in place of
// one of the call's legs. Asterisk does this when it carried out a
// phone's transfer itself (SIP REFER on a channel without the "ari-only"
// transfer handling, which the engine sets on every leg): for a blind
// transfer a Local channel to the target takes the transferring leg's
// place in the bridge, for an attended transfer one Local channel
// replaces a leg in each of the two calls. The new channel enters with no
// arguments and names the leg it replaces; Asterisk then stops telling
// the application about the replaced leg.
//
// The engine cannot follow such a transfer, so the call ends: the new
// channel and every other leg are hung up, the journal records the
// transferring leg with the result transfer_unsupported and closes the
// open segment with the same word. The call keeps its outcome (answered
// when someone answered) and is ended by the side that transferred.
func (c *Call) transferred(old *Leg, ev asterisk.StasisStart) {
	now := c.e.now()
	l := &Leg{Channel: ev.Channel.ID, Role: RoleTransfer, State: LegNew, StartedAt: now}
	if ev.Channel.State == asterisk.StateUp {
		l.State = LegUp
		l.AnsweredAt = now
	}
	c.addLeg(l)
	// No more events come about the replaced leg, StasisEnd and
	// ChannelDestroyed included.
	old.left = true
	c.Logger().Warn("Asterisk carried out a phone's transfer itself, so the call ends",
		"leg", old.Channel, "role", old.Role, "channel", ev.Channel.ID, "name", ev.Channel.Name)
	if c.ended {
		// The call is over already: hang up what came in.
		c.cleanup()
		c.save()
		c.e.maybeRemove(c)
		return
	}
	// This replaces "answered" on a callee leg: the leg's answer time
	// stays in the record.
	old.Result = LegTransferUnsupported
	c.syncLeg(old)
	c.publish(LiveCallTransferred)
	c.closeSegment(string(LegTransferUnsupported))
	by := EndedByCallee
	if old == c.caller {
		by = EndedByCaller
	}
	outcome := OutcomeFailed
	if !c.rec.AnsweredAt.IsZero() {
		outcome = OutcomeAnswered
	}
	c.End(outcome, by, asterisk.CauseNormal)
}
