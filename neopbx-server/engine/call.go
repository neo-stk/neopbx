package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// LegRole says what a leg is in its call.
type LegRole string

// The leg roles.
const (
	// RoleCaller is the channel that started the call.
	RoleCaller LegRole = "caller"
	// RoleCallee is a channel the engine dialled.
	RoleCallee LegRole = "callee"
	// RoleTransfer is a channel that joined the call from another call: a
	// party an attended transfer or a merge brought in, or a channel
	// Asterisk put into the call in place of another leg when it carried
	// out a phone's transfer itself (SIP REFER).
	RoleTransfer LegRole = "transfer"
	// RolePickup is a device's channel that picked up the call while it
	// rang somewhere else (a pickup code).
	RolePickup LegRole = "pickup"
)

// LegState is how far a leg got.
type LegState string

// The leg states, in order.
const (
	LegNew     LegState = "new"
	LegRinging LegState = "ringing"
	LegUp      LegState = "up"
)

// Leg is one channel of a call. The engine updates it from Asterisk's
// events before an application sees the event; applications only read
// it.
type Leg struct {
	Channel asterisk.ChannelID
	Role    LegRole
	// Device is the device behind the leg, if it is one.
	Device Device
	// Trunk is the trunk behind the leg, for a leg to or from the outside
	// world; Number is the outside number.
	Trunk  string
	Number string
	State  LegState
	// DialStatus is the last status of the dial, for legs the engine
	// dialled.
	DialStatus asterisk.DialStatus
	// progress is set once the far end answered the dial with SIP 183: a
	// phone may ring without ever saying so with a 180.
	progress bool
	// sipCause is the SIP status the leg ended with, 0 for none.
	sipCause int
	// shown is what the leg to a line was dialled with; its ShownE164 is set
	// only when the leg showed that number (Call.DialOwnNumber).
	shown TrunkChoice
	// SIPCallID is the Call-ID of the INVITE a device sent for its own
	// call (the caller leg of a device's call), "" until Asterisk told it.
	// The phone app finds its call among the person's by it (#761).
	SIPCallID string
	// Gone is set when the channel hung up or left the application.
	Gone bool
	// Destroyed is set when Asterisk no longer has the channel.
	Destroyed bool
	// Cause is the hangup cause once the leg is gone.
	Cause  asterisk.Cause
	Result LegResult

	StartedAt  time.Time
	RingingAt  time.Time
	AnsweredAt time.Time
	EndedAt    time.Time

	// bargeInto is the call a snoop channel speaks into (a barge), ""
	// for every other leg.
	bargeInto string
	// anonymous: the outside caller of this leg hid their number; it
	// stays hidden wherever the leg goes (Call.LineCaller). e164 is the
	// outside number of a trunk leg in E.164, mobileOf the extension whose
	// own mobile the leg rang (TrunkChoice.MobileOf).
	anonymous bool
	// exposed: the caller hides their number and Asterisk still has it on
	// this channel (Call.hide).
	exposed bool
	e164    string
	// joined is set on a leg taken over after a restart that is not the one
	// the call started with (Call.startedBy).
	joined   bool
	mobileOf Extension
	// outside is set for an outside leg that counts by itself in the call
	// limits (legOutside).
	outside *legOutside
	// outsideOverBridge marks a leg that asks another server to place an
	// outside call (Failover).
	outsideOverBridge bool
	call              *Call
	bridge            asterisk.BridgeID
	// placed marks the caller of a call the server placed (clickToCall)
	// until the channel was in a bridge; bridged runs once throughBridge
	// took it through one.
	placed       bool
	bridged      func()
	bridgedTimer *timer
	// absorbed says the leg's tones stay out of the bridge, because a door
	// station is in it (door.go).
	absorbed bool
	// unmade: Asterisk did not answer the leg's dial, and has made no channel for
	// it yet (dialAgain), or the dial waits for its app (kept.go).
	unmade bool
	// mark is what CallerVar says of the caller of an emergency call.
	mark string
	// hangupLost: Asterisk did not answer a hang-up of the leg, and may still carry
	// it out (OutboundDial.connect).
	hangupLost bool
	// hangupAt is when Asterisk was asked to, or last stood still since: how much
	// longer it may do so counts from then (hangupReadFor).
	hangupAt time.Time
	// asking: a try is out, or the hang-up of a silent leg. The events of its channel
	// wait in early until Asterisk's answer says whether it is the leg's (dialled), or
	// whether the leg is gone (leaveLeg).
	asking bool
	early  []asterisk.Event
	// rest are the lines left for the leg when its own says nothing, word the timer of
	// that question, and leftSilent says that it was left (LeaveSilent).
	rest       []TrunkChoice
	word       *timer
	leftSilent bool
	index      int // position in the call record's Legs
	// cameOn is the line whose endpoint the channel is on, when the call
	// is another line's (Trunk): a provider that did not say which (#2708).
	cameOn string
	// onTrunk counts the leg against its trunk's call limit, and against
	// trunkDept's share of the trunk, while it is not gone
	// (Engine.trunkCalls).
	onTrunk   bool
	trunkDept string
	// left is set when the channel left the application, or Asterisk
	// stopped telling the application about it. Asterisk may then send
	// no ChannelDestroyed: it sends one after StasisEnd only for
	// channels it still has a subscription for.
	left bool
	// hangupAsked is set when something other than the engine hung a
	// callee leg up softly (see apply).
	hangupAsked bool
	// emergency: the leg goes to an emergency number (the emergency
	// service); the call is an emergency call while one is on it.
	emergency bool
	// calledBack: the outside caller of this leg may be the emergency
	// service calling back (Call.MayBeCallBack). It stays with the leg
	// past the window and in whatever call it moves to, and the call it
	// leaves is none any more.
	calledBack bool
	// doubted is the department the leg called when calledBack says so only
	// because the engine did not know yet which emergency calls the last window
	// had (takeEmergencies decides); nil otherwise.
	doubted []string
	// unread marks a leg a takeover kept without being able to read its
	// channel (#2358): OutboundDial asks Asterisk again.
	unread bool
	// held is set while the leg's phone holds the call (SIP re-INVITE
	// with sendonly or inactive, ChannelHold).
	held bool
	// unheldAt is when the phone last took the call off hold, by
	// Asterisk's clock.
	unheldAt time.Time
	// heldBack is set on the call a phone's transfer replaced while the
	// engine waits before it hangs it up (hangUpReplacedLater): the
	// call's clean-up leaves it alone meanwhile. heldBackTimer is that
	// wait; the leg's end stops it.
	heldBack      bool
	heldBackTimer *timer
	// leaving: the leg counts as gone, and its channel is hung up once its
	// phone was told that its transfer worked (letGoOf).
	leaving bool
	// expectLeave is set while the engine has sent the leg into the
	// dialplan and expects it back (fax, fax detection): its StasisEnd
	// does not make it gone.
	expectLeave bool
	// who is how the leg shows to the other parties, filled when it is
	// first needed.
	who *Party
	// seat is the seat of the leg this one took the call over from
	// (Seat, move.go).
	seat string
	// forward is where the device asked the call to go instead (its
	// redirect, SIP 302): the leg ends as declined, and a call that rings
	// the extension alone is diverted there (#282). redirectSeen: the
	// ringing application has dealt with it.
	forward      string
	redirectSeen bool
	// lineLost: Asterisk ended the leg because its other side was gone
	// (noAnswerAnyMore).
	lineLost bool
}

// noAnswerAnyMore reports whether an answered call that ended with this SIP
// status ended because its other side was gone: it gave no answer to a request
// of the call (408), or answered that it knows no such call (481).
func noAnswerAnyMore(sip int) bool { return sip == 408 || sip == 481 }

// apply updates the leg from an event.
func (l *Leg) apply(ev asterisk.Event, now time.Time) {
	c := l.call
	switch ev := ev.(type) {
	case asterisk.ChannelStateChange:
		switch ev.Channel.State {
		case asterisk.StateRinging:
			l.ringing(now)
		case asterisk.StateUp:
			l.up(now)
		}
	case asterisk.Dial:
		l.DialStatus = ev.Status
		if ev.Forward != "" && l.Trunk == "" {
			// A device's redirect; a line's goes on as before
			l.forward = ev.Forward
		}
		switch ev.Status {
		case asterisk.DialRinging:
			l.ringing(now)
		case asterisk.DialProgress:
			l.progress = true
		case asterisk.DialAnswer:
			l.up(now)
		}
	case asterisk.ChannelHangupRequest:
		// A soft request comes from an ARI hangup and carries cause 32,
		// not the cause asked for; ChannelDestroyed has that one.
		if !ev.Soft && ev.Cause != 0 && l.Cause == 0 {
			l.Cause = ev.Cause
		}
		l.lineLost = l.lineLost || noAnswerAnyMore(ev.SIPCause)
		if ev.SIPCause != 0 {
			l.sipCause = ev.SIPCause
		}
		if !ev.Soft && ev.Cause == asterisk.CauseRedirected && l.Role == RoleCallee && l.Trunk == "" && !l.Gone {
			// A device's redirect: Asterisk sends the Dial event that
			// names the number before or after this request, so the leg
			// ends with ChannelDestroyed, after it (#282).
			l.hangupAsked = true
			break
		}
		if ev.Soft && l.Role == RoleCallee && !l.Gone {
			// Not the engine's own hang-up (that marks the leg gone at
			// once) but Asterisk's dial limit or the console. A leg the
			// engine dialled always gets ChannelDestroyed with the real
			// cause, and the leg's result depends on it (#30).
			l.hangupAsked = true
			break
		}
		l.gone(now)
	case asterisk.StasisStart:
		l.left = false
	case asterisk.StasisEnd:
		l.left = true
		if l.hangupAsked || l.expectLeave {
			break
		}
		l.gone(now)
	case asterisk.ChannelDestroyed:
		if ev.Cause != 0 && !l.leftSilent {
			l.Cause = ev.Cause
		}
		l.lineLost = l.lineLost || noAnswerAnyMore(ev.SIPCause)
		if ev.SIPCause != 0 {
			l.sipCause = ev.SIPCause
		}
		l.gone(now)
		l.Destroyed = true
	case asterisk.ChannelEnteredBridge:
		l.bridge, l.placed = ev.Bridge.ID, false
	case asterisk.ChannelLeftBridge:
		if l.bridge == ev.Bridge.ID {
			l.bridge = ""
		}
	case asterisk.ChannelHold:
		l.held = true
	case asterisk.ChannelUnhold:
		l.held, l.unheldAt = false, ev.At.At
	}
	c.syncLeg(l)
}

func (l *Leg) ringing(now time.Time) {
	if l.State == LegNew {
		l.State = LegRinging
		l.RingingAt = now
	}
}

func (l *Leg) up(now time.Time) {
	if l.State != LegUp && !l.Gone {
		l.State = LegUp
		l.AnsweredAt = now
		if l.mobileOf.ID != "" {
			// A call on an extension's mobile makes it busy once answered
			l.busyChanged()
		}
	}
}

// busyChanged tells the engine that an extension may have become busy or
// free. Any leg counts: a caller's leg can come before its device is
// known, and the watchers find out who changed.
func (l *Leg) busyChanged() {
	if l.call != nil && l.call.e != nil {
		l.call.e.busyDue = true
	}
}

func (l *Leg) gone(now time.Time) {
	if l.Gone {
		return
	}
	l.Gone = true
	l.EndedAt = now
	if l.call != nil {
		if l.outside == nil {
			l.call.ownOutsideLeft(l)
		} else {
			l.call.stopOutside(l)
		}
	}
	l.busyChanged()
	if l.heldBackTimer != nil && l.call != nil && l.call.e != nil {
		// The phone ended the replaced call first: nothing to wait for
		l.call.e.cancel(l.heldBackTimer)
		l.heldBackTimer = nil
		l.heldBack = false
	}
	if l.bargeInto != "" && l.call != nil && l.call.e != nil {
		// A barge ended: the call it spoke into looks at its parties
		// again (Barging)
		if t := l.call.e.calls[l.bargeInto]; t != nil {
			t.partiesChanged()
		}
	}
	if l.lineLost && l.Trunk != "" && l.State == LegUp && (l.Result == "" || l.Result == LegAnswered) {
		l.Result = LegLineLost
	}
	if l.Result == "" {
		l.Result = resultFor(l)
	}
	if l.emergency && l.call != nil {
		l.call.emergencyLegLeft(l)
	}
}

// resultFor says how a leg ended when nobody said so before.
func resultFor(l *Leg) LegResult {
	if l.State == LegUp {
		return LegHungUp
	}
	if l.Role == RoleCaller {
		return LegCancelled
	}
	if l.forward != "" {
		// A redirect the engine did not follow is the device's decline
		return LegRejected
	}
	switch l.DialStatus {
	case asterisk.DialBusy:
		return LegBusy
	case asterisk.DialNoAnswer:
		return LegNoAnswer
	case asterisk.DialUnavailable, asterisk.DialCongestion:
		return LegUnavailable
	case asterisk.DialCancel:
		return LegCancelled
	}
	switch l.Cause {
	case asterisk.CauseBusy:
		return LegBusy
	case asterisk.CauseRejected:
		return LegRejected
	case asterisk.CauseNoAnswer:
		return LegNoAnswer
	case asterisk.CauseNoUserResponse, asterisk.CauseSubscriberAbsent, asterisk.CauseCongestion:
		return LegUnavailable
	}
	return LegFailed
}

// Call is one call. Applications get it in every method; its methods are
// how they act.
type Call struct {
	// ID is the call's id.
	ID string

	e            *Engine
	state        CallState
	wakeDevices  map[string]Device
	wokenAt      time.Time // when a sleeping device was last offered the call
	declinedWake map[string]bool
	// cameInWindow: the call came in while an emergency call was in the
	// call-back window (callBackToNobody).
	cameInWindow bool
	// calledBackAt are the devices the call rings only because it may be
	// the emergency service calling back, with the extension it is for
	calledBackAt map[string]string
	// calledFor says for an extension that rings only because of its
	// person's emergency call which number the call came in for: the
	// extension they called from (#2881).
	calledFor      map[string]string
	pendingAnswers map[*Leg]*pendingAnswer
	noAnswerWaits  []*noAnswerWait // steps at no answer that wait for a woken phone (pending.go)
	caller         *Leg
	legs           []*Leg
	bridge         asterisk.BridgeID
	bridgeAlive    bool
	// bridgeAsked: Asterisk did not answer the request for the bridge and may
	// still make it.
	bridgeAsked bool
	app         Application
	timers      map[string]*timer
	// held counts the call's dials that wait for a device's move to another
	// SIP keeper; afterHeld are the AfterDials timers that start once
	// they went out (keepermove.go)
	held      int
	afterHeld map[string]time.Duration
	ended     bool
	dirty     bool
	seq       int
	rec       CallRecord
	segment   int // index of the open segment, or -1
	dest      Destination
	endCause  asterisk.Cause
	// shownNumber is the caller's number as devices show it, for calls
	// from the outside world (the national form of the country).
	shownNumber string
	// fromBlocked is set for a call from a blocked address: it stays with
	// its emergency number (blocked.go)
	fromBlocked bool
	// helpLine is set for a call to a help line: its number is kept
	// nowhere (helpline.go).
	helpLine bool
	// precall is set while a call the API made rings the extension's own
	// devices; the caller leg is then the first of them.
	precall bool
	// placed is set for a call the API made: it is published and in the
	// journal before its caller's device answered (joinCall).
	placed bool
	// handedOn is set once someone else put the call where it is: a
	// transfer (also into a park slot), a join, a divert, a pick-up by
	// another extension, or a call the server placed for the extension
	// without its own request (DialledBy). A forward counts by forwards. A
	// woken phone app of the called extension that answers is a plain
	// answer, no hand-over.
	handedOn bool
	// notice marks a call about an emergency call (CallRequest.Notice): the
	// journal has none, and an engine after a restart takes none over.
	notice bool
	// personal says the person placed this call themselves (a device dial,
	// their own click to call): their setting for the number on outside
	// calls applies to it (P161 (1)).
	personal bool
	// callerID is the number the person chose to show on an outside call
	// (#402): from POST /api/calls, or the web caller's X-NeoPBX-Caller-ID.
	callerID string
	// callerFor is the extension the caller calls for (setCaller), also
	// when the caller's leg is no device of it, such as a meeting's
	// dial-out (CallerExtensionID).
	callerFor string
	// forget waits for the ChannelDestroyed events of legs that left the
	// application (see Engine.maybeRemove); forgetDue is set when it
	// fired.
	forget    *timer
	forgetDue bool
	// hold is the holding bridge a caller waits in (WaitWithMusic).
	holdBridge      asterisk.BridgeID
	holdBridgeAlive bool
	// holds counts the holding bridges the call made, so each one gets an
	// id of its own and a late BridgeDestroyed of the last one cannot be
	// taken for the next.
	holds int
	// leavingHold is the holding bridge the caller is still leaving after
	// ReleaseHold destroyed it, "" when they are out; enterAfterHold is
	// the application that starts once they are (Enter).
	leavingHold    asterisk.BridgeID
	enterAfterHold Application
	// onEnd runs once when the call ends (OnEnd).
	onEnd []func(*Call)
	// emergencyFrom is when a call that was no emergency call became one
	// (becomeEmergency); zero for a call that was one from its start.
	emergencyFrom time.Time
	// callBack is how the emergency service can call this emergency call
	// back, from its dial on a line (noteEmergencyEnd); nil for others.
	callBack *recentEmergency
	// judgeLater is the number of a call handed to the failsafe before
	// any routing data was read: its final record waits for them (#329).
	judgeLater string
	// nameShown is set once an application chose the caller's name
	// (ShowCallerAs); a lookup that answers later leaves it.
	nameShown bool
	// lineNames are the names of the queue and the number the call is for,
	// while it rings (ringName).
	lineNames lineNames
	// callerPresentation says whether the caller may be shown, once read
	// (callerHides).
	callerPresentation string
	// values are what features and applications keep on the call (Value,
	// SetValue): the caller's language, the menus it went through;
	// visited and forwards are its forwards so far (Forward).
	values   map[string]any
	visited  map[Ref]bool
	forwards int
	// retry runs the clean-up again when a hang-up or the bridge's removal
	// failed (see Call.retryCleanup); retries counts the runs.
	retry   *timer
	retries int
	// pickedUp is set when a pickup code took the call while it rang: the
	// devices that still ring stop as answered elsewhere.
	pickedUp bool
	// keepOpen is set while an application waits for what a caller who is
	// gone still sends (a fax's result, which the hangup handler sets just
	// before ChannelDestroyed); the call does not end with the caller then.
	keepOpen bool
	// companions run next to the application once the call is answered
	// (Companion); companionsDue asks for their Changed after this step,
	// companionsAsked says Config.Companions was asked.
	companions    []Companion
	companionsDue bool
	// steered: somebody else sent the call on for one of its people
	// (steer), so no phone number on it opens a door.
	steered bool
	// tonesOut counts the door codes on their way (openDoor).
	tonesOut        int
	companionsAsked bool
	// stopsOut counts the recording stops whose answer is not in
	// (StopRecordingLater); stopWaiters run when it is back at zero.
	stopsOut    int
	stopWaiters []func()
	// limitFor is the longest the call may last once answered, from the
	// call guard (CallGuard.MaxDuration); limit is its timer.
	limitFor time.Duration
	limit    *timer
	// limitEnds is when the running maximum duration ends, for the
	// adoption snapshot.
	limitEnds time.Time
	// limitWaits: it has none only because the engine did not know yet which
	// emergency calls the last window had (takeEmergencies).
	limitWaits bool
	// adoptWritten is the adoption snapshot last written on the call's
	// channels, adoptFailed set once a write failed (adopt.go).
	adoptWritten string
	adoptFailed  bool
	// adoptRang is the last one when it says that the call rings: it stands while
	// the call is connected (connecting).
	adoptRang string
	// adoptOn are the channels the last snapshot was written on.
	adoptOn []asterisk.ChannelID
	// takingOver is set while the application of an adopted call is made
	// again (TakingOver).
	takingOver bool
	// adopted is set on a call a former engine began (Adopted).
	adopted bool
	// adoptChannels are the application's channels while companions
	// resume on an adopted call (AdoptSnoopFor).
	adoptChannels []asterisk.ChannelID

	// parties are the legs that talk once the call is answered: the
	// caller's (or whoever took its place) and one other, or three in a
	// conference of three.
	parties []*Leg
	// shown is how the call's anchor (the caller leg) shows to devices the
	// engine dials, once a transfer changed who that is.
	shown *asterisk.Party
	// bridgeMOH is set while music on hold plays into the bridge, to a
	// party that waits for a transfer target.
	bridgeMOH bool
	// ringingTone is set while Asterisk plays the ringing tone into the
	// call of a caller who was up already (RingCaller).
	ringingTone bool
	// bridgeUnread: an emergency call took the former engine's bridge over
	// without being able to read who is in it (takeBridge).
	bridgeUnread bool
	// holder is the leg that put the call on hold through the API: it is
	// out of the bridge and the others hear music.
	holder *Leg
	// builder is the party who made the call of three (Merge): when they
	// leave, the other two stay connected only as a transfer of theirs
	// would leave them (#283).
	builder *Leg
	// afterGiveUp is asked when an application gives up after a blind
	// transfer, before the call ends: it rings the transferrer again.
	afterGiveUp func(outcome Outcome) Application
	// passed are the extensions a queue, a ring group or a forward passed the
	// call on to since it got its destination (PassedTo).
	passed []string
	// rebounds are asked before voicemail and afterGiveUp, the last one
	// first, when nobody takes a call people sent elsewhere (AddRebound).
	rebounds []rebound
	// unsure is an emergency call's line that answered although it had been hung up,
	// until Asterisk says that it stays (OutboundDial.connect).
	unsure *unsureLine
	// offSlot is the parking slot the call left to ring somebody, until they take
	// it: it goes back there when Asterisk makes no channel (parkApp.back).
	offSlot *parkApp
	// ownNumber holds the lines that did not take the caller's number on this
	// call, by id, and the targets that had their second try on a line, by
	// line and number (DialOwnNumber).
	ownNumber map[string]bool
	// transferredBy is the extension that handed the call on last, by a blind
	// transfer (TransferredBy).
	transferredBy string
	// ringBackTo is the extension afterGiveUp rings again, for the
	// adoption snapshot.
	ringBackTo string
	// bridgePath holds the ids of the servers a call that came in over a
	// bridge passed (bridge.go).
	bridgePath []string
	// bridgeTrunk is the bridge a call came in over, "" for none: what
	// the call reaches on its way is held to what the bridge reaches
	// (BridgeReaches).
	bridgeTrunk string
	// move is the move to another device of a party that rings (move.go).
	move *moving
	// adding is the party that rings to join the call, addFailed why the
	// last one did not, for a moment (add.go).
	adding         *adding
	addFailed      *AddState
	addFailedTimer *timer
	// listen is the call's listening for a fax machine, nil when its
	// number does not listen (faxlisten.go); fax is set once the call
	// became a fax; refusalTone once End handed it to refusalTone;
	// saidWhy once the application told the caller why the call ends
	// (SaidWhy).
	listen      *faxListen
	fax         bool
	refusalTone bool
	// byService is set when a voice menu, a call flow or a queue answered
	// the caller (AnswerAsService): only such a caller hears why GiveUp
	// ends the call.
	byService bool
	// faxCall is what the fax call is and how far it got, nil for a call
	// that is no fax (faxprogress.go).
	faxCall *FaxCall
	// faxFollow follows the fax page by page (faxprogress.go), faxPageBits
	// gives the sizes of a sent fax's pages (FaxSendRequest.PageBits).
	faxFollow   FaxFollower
	faxPageBits func() []FaxPageBits
	saidWhy     bool
}

// newCall starts a call for a channel that entered the application.
func (e *Engine) newCall(ev asterisk.StasisStart) {
	now := e.now()
	c := &Call{ID: e.cfg.NewID(), e: e, state: CallRouting, timers: map[string]*timer{}, segment: -1}
	c.rec = CallRecord{ID: c.ID, StartedAt: now}
	caller := &Leg{Channel: ev.Channel.ID, Role: RoleCaller, State: LegNew, StartedAt: now, call: c}
	if ev.Channel.State == asterisk.StateUp {
		caller.State = LegUp
		caller.AnsweredAt = now
	}
	c.caller = caller
	c.addLeg(caller)
	c.rec.From = Party{Number: ev.Channel.Caller.Number, Name: ev.Channel.Caller.Name}
	e.calls[c.ID] = c
	e.order = append(e.order, c)

	kind := ""
	if len(ev.Args) > 0 {
		kind = ev.Args[0]
	}
	if kind == "device" || kind == "trunk" {
		c.takeTransfers(caller)
	}
	switch kind {
	case "device":
		source := ""
		if len(ev.Args) > 1 {
			source = ev.Args[1]
		}
		e.routeDeviceCall(c, ev.Channel, source)
	case "trunk":
		e.routeTrunkCall(c, ev.Channel)
	case "guest":
		e.routeGuestCall(c, ev.Channel)
	default:
		e.log.Warn("no route for this kind of call", "call", c.ID, "kind", kind, "channel", ev.Channel.ID)
		c.End(OutcomeNoRoute, EndedBySystem, asterisk.CauseNoRoute)
	}
}

// routeDeviceCall works out where a call from a device goes. source is the
// address it came from, "" when Asterisk doesn't say.
func (e *Engine) routeDeviceCall(c *Call, ch asterisk.Channel, source string) {
	ctx, cancel := e.command()
	dir := e.cfg.Directory
	resource := strings.TrimPrefix(ch.Endpoint(), "PJSIP/")
	dev, err := dir.DeviceByResource(ctx, resource)
	caller := dev.ExtensionID
	if errors.Is(err, ErrUnknown) {
		if kept, extension, ok := e.emergencyOnly(resource); ok {
			dev, caller, err = kept, extension, nil
		}
	}
	if err != nil {
		cancel()
		if !errors.Is(err, ErrUnknown) {
			// No directory to route with (the store could not be read
			// yet): the failsafe still passes emergency calls.
			c.toFailsafe(ch.Dialplan.Extension, err)
			return
		}
		e.log.Warn("call from an endpoint that is no known device", "call", c.ID, "endpoint", ch.Endpoint(), "err", err)
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseRejected)
		return
	}
	from, ferr := dir.Extension(ctx, caller)
	cancel()
	if ferr != nil {
		from = Extension{ID: caller}
	}
	if dev.ExtensionID == "" {
		// The extension's name is somebody else's now; the endpoint still
		// carries the name of the person who calls
		from.Name = ""
	}
	c.setCaller(dev, from)
	e.readSIPCallID(c.caller)
	if e.cfg.FromBlocked != nil {
		if address, blocked := e.cfg.FromBlocked(dev, source); blocked && !c.mayPlaceFromBlocked(address, dev, from, ch.Dialplan.Extension) {
			return
		}
	}
	if !e.mayPlace(dev, from, ch.Dialplan.Extension) {
		if e.isHelpLine(ch.Dialplan.Extension, dev) {
			c.markHelpLine()
		} else {
			c.rec.To = Party{Number: ch.Dialplan.Extension}
		}
		c.publish(LiveCallStarted)
		c.Refuse(OutcomeBarred, asterisk.CauseRejected, PromptBarred)
		return
	}
	pctx, pcancel := e.command()
	code := e.pickupCode(pctx)
	// An emergency number is never a pickup, also when it starts like the
	// code ("#31#112" and a code "#3").
	pickup := code != "" && strings.HasPrefix(ch.Dialplan.Extension, code) && !e.emergencyNumber(pctx, ch.Dialplan.Extension, from.DepartmentID, dev)
	pcancel()
	if pickup {
		e.pickup(c, from, ch.Dialplan.Extension, strings.TrimPrefix(ch.Dialplan.Extension, code))
		return
	}
	if e.dialsTake(ch.Dialplan.Extension, from, dev) {
		e.takeOwnCall(c, from, ch.Dialplan.Extension)
		return
	}
	c.publish(LiveCallStarted)
	e.routeNumber(c, dev, from, ch.Dialplan.Extension, false)
}

// mayPlace reports whether the device may dial the number at all
// (Device.Only, Extension.EmergencyOnly): an emergency number always, and what cannot be looked up
// goes on, so the failsafe sees it.
func (e *Engine) mayPlace(dev Device, from Extension, number string) bool {
	if dev.Only == "" && !from.EmergencyOnly {
		return true
	}
	ctx, cancel := e.command()
	defer cancel()
	r, err := e.routing(ctx)
	if err != nil {
		return true
	}
	if _, ok := r.EmergencyNumber(number, from.DepartmentID, dev); ok {
		return true
	}
	// As dialled, then without a phone's send key, as routeNumber reads it
	dialled, _, _ := numbering.SplitDialled(number)
	for _, n := range []string{number, dialled} {
		dest, err := e.cfg.Directory.ResolveNumber(ctx, n)
		if err == nil && dest.Kind == dev.Only || err != nil && !errors.Is(err, ErrUnknown) {
			return true
		}
	}
	return false
}

// sipCallIDVar is the channel function that gives the Call-ID of the
// INVITE that made a PJSIP channel.
const sipCallIDVar = "CHANNEL(pjsip,call-id)"

// readSIPCallID asks Asterisk for the Call-ID of the INVITE behind a
// device's own call, outside the loop, so routing never waits for it (an
// emergency call least of all). Sync waits for the answer.
func (e *Engine) readSIPCallID(l *Leg) {
	e.stopsOut.Add(1)
	port, parent, timeout, ch := e.port, e.runCtx, e.cfg.CommandTimeout, l.Channel
	go func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		v, err := port.Variable(ctx, ch, sipCallIDVar)
		cancel()
		if !e.post(func() {
			defer e.stopsOut.Add(-1)
			if err != nil {
				if !errors.Is(err, asterisk.ErrNotFound) {
					e.log.Debug("no SIP Call-ID for a device's call", "channel", ch, "err", err)
				}
				return
			}
			l.SIPCallID = strings.TrimSpace(v)
			e.hangUpIfGone(l)
		}) {
			e.stopsOut.Add(-1)
		}
	}()
}

// setCaller fills the caller's side of the record from its device.
func (c *Call) setCaller(dev Device, from Extension) {
	c.callerFor = from.ID
	c.caller.Device = dev
	c.rec.From.DeviceID = dev.ID
	c.rec.From.ExtensionID = dev.ExtensionID
	c.rec.From.Extension = from.Number
	if from.Name != "" {
		c.rec.From.Name = from.Name
	}
	c.rec.DepartmentID = from.DepartmentID
	c.rec.Direction = DirectionInternal
	c.syncLeg(c.caller)
}

// routeNumber places a call of a device to a dialled number: an internal
// number, an emergency number or an outside number, as Decide says.
func (e *Engine) routeNumber(c *Call, dev Device, from Extension, number string, anonymous bool) {
	// The caller dials on their own now (a voicemail call-back from the
	// menu): no menu, flow or queue answered this call for them.
	c.byService = false
	dialled, tones, _ := numbering.SplitDialled(number)
	if e.isHelpLine(number, dev) {
		c.markHelpLine()
	} else {
		c.rec.To = Party{Number: dialled}
	}
	// A dial code is matched as dialled, then without a phone's send key
	// ("*30#"). Neither is ever an emergency number: featureCall reads the
	// number first, and an emergency number reads the same with or
	// without the send key (numbering.EmergencyKey).
	if !anonymous && (e.featureCall(c, dev, from, number) ||
		dialled != number && tones == "" && e.featureCall(c, dev, from, dialled)) {
		return
	}
	ctx, cancel := e.command()
	routing, err := e.routing(ctx)
	if err != nil {
		cancel()
		e.log.Error("routing data failed", "call", c.ID, "err", err)
		c.toFailsafe(number, err)
		return
	}
	// The person's own call follows their setting for the number; one the
	// system placed for them (a flow's call, a queue callback, a call made
	// for someone else) shows it (P161 (1)).
	decideFn := Decide
	if c.personal || !c.HandedOn() {
		decideFn = DecideOwn
	}
	d, err := decideFn(ctx, e.cfg.Directory, routing, from, dev, number, anonymous)
	// An outside call shows the number the person chose, when it is one
	// they may show (#402); an emergency call never does
	if err == nil && d.Kind == DecideOutbound {
		if own, ok := routing.ShowingChosen(from, c.chosenCallerID(dev)); ok {
			d, err = decideFn(ctx, e.cfg.Directory, routing, own, dev, number, anonymous)
		}
	}
	cancel()
	if err != nil {
		e.log.Error("directory failed", "call", c.ID, "number", e.loggable(number), "err", err)
		c.toFailsafe(number, err)
		return
	}
	c.rec.Anonymous = d.Anonymous
	// A help line keeps its number nowhere, also on a call that is
	// refused (P86)
	if d.Kind != DecideInternal {
		c.helpLineFor(d)
	}
	to := Party{Number: d.Number}
	if c.helpLine {
		to = Party{}
	}
	if d.Kind != DecideOutbound && d.Kind != DecideEmergency {
		// OutboundDial writes down the decision of a call that goes out
		c.traceDecision(d)
	}
	switch d.Kind {
	case DecideInternal:
	case DecideEmergency:
		c.rec.Direction, c.rec.Anonymous = DirectionEmergency, false
		c.becomeEmergency()
		c.rec.To = to
		e.log.Warn("emergency call", "call", c.ID, "number", e.loggable(d.Number), "extension", from.Number, "device", dev.ID)
		c.save()
		c.Enter(newEmergencyDial(d, from, dev))
		return
	case DecideOutbound:
		c.rec.Direction, c.rec.OutboundRuleID, c.rec.To = DirectionOutbound, d.RuleID, to
		if reason := c.AdmitOutside(from, d.Number); reason != "" {
			e.log.Warn("outside call refused by a call limit", "call", c.ID, "extension", from.Number, "reason", reason)
			c.traceDecision(d)
			c.Trace(TraceCallLimit, Ref{}, "")
			c.Refuse(OutcomeLimited, asterisk.CauseRejected, PromptCallLimit)
			return
		}
		c.lookUpName(d.Number, false)
		c.save()
		c.Enter(newOutboundDial(d, false))
		return
	case DecideCountry:
		c.rec.Direction, c.rec.To = DirectionOutbound, to
		c.Refuse(OutcomeBlocked, asterisk.CauseRejected, PromptCountry)
		return
	case DecideBlocked, DecideRefused:
		c.rec.Direction, c.rec.To = DirectionOutbound, to
		c.Refuse(OutcomeBlocked, asterisk.CauseRejected, PromptBarred)
		return
	case DecideBarred:
		c.rec.Direction, c.rec.To = DirectionOutbound, to
		c.Refuse(OutcomeBarred, asterisk.CauseRejected, PromptBarred)
		return
	case DecideNoRoute:
		c.rec.Direction, c.rec.To, c.rec.OutboundRuleID = DirectionOutbound, to, d.RuleID
		c.Refuse(OutcomeNoRoute, asterisk.CauseNoRoute, PromptNoRoute)
		return
	case DecideCannotHide:
		// The call log names why; the phone hears that the number cannot
		// be reached this way.
		c.rec.Direction, c.rec.To, c.rec.OutboundRuleID = DirectionOutbound, to, d.RuleID
		c.Refuse(OutcomeCannotHide, asterisk.CauseNoRoute, PromptNoRoute)
		return
	default:
		c.Refuse(OutcomeUnknownNumber, asterisk.CauseUnallocated, PromptUnknown)
		return
	}
	dest := d.Destination
	c.goesTo(dest)
	c.Trace(TraceDestination, reachRef(dest), "")
	if dest.Kind == DestinationExtension {
		c.rec.To = Party{ExtensionID: dest.Extension.ID, Extension: dest.Extension.Number, Name: dest.Extension.Name, Number: d.Dialled}
		if dest.Extension.ID == dev.ExtensionID {
			c.End(OutcomeSelfCall, EndedBySystem, asterisk.CauseBusy)
			return
		}
	}
	app := e.cfg.Route(c, dest)
	if app == nil {
		c.End(OutcomeNoRoute, EndedBySystem, asterisk.CauseNoRoute)
		return
	}
	c.save()
	c.Enter(app)
}

// toFailsafe hands the caller's channel to Asterisk's failsafe dialplan
// for the dialled number, because the engine has no data to route it
// with. The failsafe sends emergency numbers out through the emergency
// route and refuses every other number, so no emergency call is lost to a
// database that cannot be read. The call ends here for the engine.
func (c *Call) toFailsafe(number string, why error) {
	c.Logger().Warn("no data to route with, the failsafe takes the call", "number", c.e.loggable(number), "err", why)
	ch := c.caller.Channel
	err := c.Do("continue in the failsafe", func(ctx context.Context, p asterisk.Port) error {
		return p.Continue(ctx, ch, asterisk.DialplanTarget{Context: astconf.FailsafeDeviceContext, Extension: number, Priority: 1})
	})
	if err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.caller.Result = LegFailsafe
	c.caller.gone(c.e.now())
	c.caller.left = true
	c.syncLeg(c.caller)
	r := c.e.lastRouting()
	if r == nil {
		// No routing data was ever read (right after a start): the
		// journal keeps the call open without a number until there is
		// some to judge it by (#329)
		c.judgeLater = number
		c.End(OutcomeFailsafe, EndedBySystem, 0)
		return
	}
	rec := c.rec
	if judgeFailsafe(&rec, number, r) {
		c.markHelpLine()
	} else {
		c.rec.To = rec.To
	}
	c.rec.Emergency, c.rec.Direction, c.rec.Anonymous = rec.Emergency, rec.Direction, rec.Anonymous
	if c.rec.Emergency {
		c.Logger().Warn("emergency call taken by the failsafe", "number", c.e.loggable(rec.To.Number))
	}
	c.End(OutcomeFailsafe, EndedBySystem, 0)
}

// countOnTrunk counts the leg against its trunk for department dept.
func (l *Leg) countOnTrunk(dept string) { l.onTrunk, l.trunkDept = true, dept }

// routing returns the current routing data; nil without a RoutingSource.
func (e *Engine) routing(ctx context.Context) (*Routing, error) {
	if e.cfg.Routing == nil {
		return nil, nil
	}
	return e.cfg.Routing.Routing(ctx)
}

func (c *Call) addLeg(l *Leg) {
	l.call = c
	l.index = len(c.rec.Legs)
	c.legs = append(c.legs, l)
	c.e.legs[l.Channel] = l
	c.rec.Legs = append(c.rec.Legs, LegRecord{})
	c.syncLeg(l)
	l.busyChanged()
}

// syncLeg copies a leg into the call record.
func (c *Call) syncLeg(l *Leg) {
	r := &c.rec.Legs[l.index]
	n := LegRecord{
		Channel: l.Channel, Role: l.Role, ExtensionID: l.Device.ExtensionID, DeviceID: l.Device.ID, TrunkID: l.Trunk, Number: l.Number,
		StartedAt: l.StartedAt, RingingAt: l.RingingAt, AnsweredAt: l.AnsweredAt, EndedAt: l.EndedAt,
		Result: l.Result, Cause: l.Cause,
	}
	if o := l.outside; o != nil && !o.Since.IsZero() {
		n.OutsideFor, n.OutsideNumber, n.OutsideTime = o.For, o.Number, o.Talk
	}
	if c.helpLine && l != c.caller && n.ExtensionID == "" {
		n.Number, n.OutsideNumber = "", ""
	}
	if *r != n {
		*r = n
		c.dirty = true
	}
}

// Engine-facing helpers for applications.

// CallerExtensionID is the extension the caller calls for: the caller
// device's extension, or for a caller from an endpoint that is no device
// (a meeting's dial-out, CallFromEndpoint) the extension it was started
// for. It is "" for a caller from outside.
func (c *Call) CallerExtensionID() string {
	if c.caller == nil || c.caller.Trunk != "" {
		return ""
	}
	if ext := c.caller.Device.ExtensionID; ext != "" {
		return ext
	}
	if c.caller.Device.ID == "" {
		return c.callerFor
	}
	return ""
}

// Caller returns the caller's leg.
func (c *Call) Caller() *Leg { return c.caller }

// LineExtensionID is the extension of the person on the line now: the
// caller's leg when it is a device of the phone system, "" for a caller
// from outside (a provider) or none. After a transfer it is the party who
// stayed, never whoever started the call (P147): a feature or a flow step
// that acts for "the caller" acts for this extension.
func (c *Call) LineExtensionID() string {
	l := c.caller
	if l == nil || l.Gone || l.Trunk != "" {
		return ""
	}
	return l.Device.ExtensionID
}

// DialledBy is the extension whose own phone dialled the number this call
// runs now, on a call that reached it directly (P147a): the caller's leg
// is a device of that extension and the one that started the call, and
// nobody transferred, forwarded, picked up or parked the call on the way.
// It is "" for every other call, and for a caller from outside. Anything a
// call can do to a person's settings (queue log-in and log-out, office
// hours, forwarding, hot desk, the own voicemail box without a PIN) acts
// only for this extension.
func (c *Call) DialledBy() string {
	l := c.caller
	if l == nil || l.Gone || l.Trunk != "" || c.handedOn || c.forwards > 0 || c.precall {
		return ""
	}
	if ext := l.Device.ExtensionID; ext != "" && ext == c.rec.From.ExtensionID {
		return ext
	}
	return ""
}

// TransferredBy is the extension that transferred the call to where it goes
// now without asking there first, "" for none.
func (c *Call) TransferredBy() string { return c.transferredBy }

// HandedOn reports whether someone else put the call where it is (a
// transfer, a forward, a pick-up, a park, or a call the server placed for
// the extension without its own request): DialledBy is "" then.
func (c *Call) HandedOn() bool { return c.handedOn || c.forwards > 0 }

// Legs returns every leg of the call, the caller's first.
func (c *Call) Legs() []*Leg { return append([]*Leg(nil), c.legs...) }

// State returns where the call is.
func (c *Call) State() CallState { return c.state }

// Ended reports whether the call is over.
func (c *Call) Ended() bool { return c.ended }

// goesTo gives the call the destination it is for from now on.
func (c *Call) goesTo(dest Destination) { c.dest, c.passed = dest, nil }

// PassedTo says that a queue, a ring group or a forward passes the call on to
// ref. An extension takes it as one it was called at: its voicemail is where
// the call goes when nobody answers.
func (c *Call) PassedTo(ref Ref) {
	if ref.Kind == DestinationExtension {
		c.passed = append(c.passed, ref.ID)
	}
}

// CalledExtensions are the extensions the call is for, the one it was passed
// on to last first and the one it was called at last.
func (c *Call) CalledExtensions() []string {
	out := slices.Clone(c.passed)
	slices.Reverse(out)
	if c.dest.Kind == DestinationExtension {
		id := c.dest.ID
		if id == "" {
			id = c.dest.Extension.ID
		}
		out = append(out, id)
	}
	return out
}

// Destination returns what the dialled number led to.
func (c *Call) Destination() Destination { return c.dest }

// Record returns a copy of the call's journal record.
func (c *Call) Record() CallRecord {
	r := c.rec.clone()
	c.scrubHelpLine(&r)
	return r
}

// Now returns the engine clock's time.
func (c *Call) Now() time.Time { return c.e.now() }

// Directory returns the engine's directory.
func (c *Call) Directory() Directory { return c.e.cfg.Directory }

// Logger returns a logger that names the call.
func (c *Call) Logger() *slog.Logger { return c.e.log.With("call", c.ID) }

// Do runs one Asterisk command with the engine's command timeout. A
// failure other than asterisk.ErrNotFound is logged. The error is
// returned for the application to decide.
func (c *Call) Do(op string, fn func(ctx context.Context, p asterisk.Port) error) error {
	ctx, cancel := c.e.command()
	defer cancel()
	err := fn(ctx, c.e.port)
	if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		c.Logger().Warn("Asterisk command failed", "op", op, "err", err)
	}
	return err
}

// Dial makes a new leg that rings a device. The leg's channel enters the
// application with the arguments "leg" and the call id. Asterisk's own
// ring limit is set to timeout plus five seconds, as a backstop behind the
// application's timer. On error the leg is kept, gone, with the result
// unavailable, so the journal shows the attempt.
func (c *Call) Dial(dev Device, timeout time.Duration) (*Leg, error) {
	return c.DialWith(dev, timeout, nil)
}

// shownCaller is the caller identity the device receives on a SIP leg.
func (c *Call) shownCaller(dev Device) asterisk.Party {
	from := c.rec.From
	shown := asterisk.Party{Name: from.Name, Number: from.Extension}
	if shown.Number == "" || (c.precall && from.ExtensionID == dev.ExtensionID) {
		// A call from outside shows the caller's number; a call the API
		// makes for an extension shows its own devices the number it is
		// for.
		shown.Number = c.shownNumber
	}
	if shown.Number == "" {
		shown.Number = from.Number
	}
	if c.shown != nil {
		shown = *c.shown
	}
	return shown
}

// DialWith is Dial with channel variables set before the dial, such as
// the SIP headers that ask a phone to answer by itself
// (PJSIP_HEADER(add,Call-Info)).
func (c *Call) DialWith(dev Device, timeout time.Duration, vars map[string]string) (*Leg, error) {
	return c.dialAs(dev, timeout, vars, nil)
}

// dialAs is DialWith; with as set, the device shows that party as the
// caller.
func (c *Call) dialAs(dev Device, timeout time.Duration, vars map[string]string, as *asterisk.Party) (*Leg, error) {
	c.seq++
	now := c.e.now()
	// The engine carries out the phone's transfers (REFER); the caller's
	// variables come on top.
	dialVars := map[string]string{
		asterisk.TransferHandlingVar:           asterisk.TransferHandlingARI,
		"PJSIP_HEADER(add," + CallHeader + ")": c.ID,
	}
	if c.rec.Emergency {
		// No orphan clean-up ends a channel of an emergency call (#2016).
		dialVars[EmergencyVar] = emergencyMark(c.ID, RoleCallee)
	}
	if mark := c.callBackMark(dev); mark != "" {
		dialVars["PJSIP_HEADER(add,"+CallBackHeader+")"] = mark
	}
	for k, v := range vars {
		dialVars[k] = v
	}
	l := &Leg{
		Channel:   asterisk.ChannelID(fmt.Sprintf("%s-%d", c.ID, c.seq)),
		Role:      RoleCallee,
		Device:    dev,
		State:     LegNew,
		StartedAt: now,
	}
	c.addLeg(l)
	shown, named := c.ringName(dev, c.shownCaller(dev))
	if as != nil {
		shown, named = *as, false
	} else if c.precall && shown.Number != "" {
		// The server rings the person first (click to call, a notice): there
		// is no caller's channel yet, and Asterisk would write "anonymous"
		named = true
	}
	// Asterisk shows the party of the channel the dial names, whatever
	// CallerID says: a dial that shows someone else names their channel, or
	// none
	var caller *Leg
	if as != nil {
		caller = c.legShownAs(*as)
	} else if c.caller != nil && c.caller != l && !named {
		caller = c.caller
	}
	if caller != nil && caller.exposed {
		if c.hide(caller); caller.exposed {
			caller, named = nil, true
		}
	}
	if named {
		// Without the caller's channel to take it from, Asterisk writes
		// From out of the connected line
		dialVars["CONNECTEDLINE(num)"], dialVars["CONNECTEDLINE(name)"] = shown.Number, shown.Name
		dialVars["CONNECTEDLINE(pres)"] = "allowed"
	}
	backstop := time.Duration(0)
	if timeout > 0 {
		backstop = timeout + 5*time.Second
	}
	var originator asterisk.ChannelID
	if caller != nil {
		originator = caller.Channel
	}
	req := asterisk.OriginateRequest{
		ID:        l.Channel,
		Endpoint:  dev.Endpoint(),
		Caller:    originator,
		CallerID:  shown,
		Timeout:   backstop,
		AppArgs:   []string{"leg", c.ID},
		Variables: dialVars,
	}
	if c.notice {
		c.dialBeside(l, req)
		return l, nil
	}
	if !c.rec.Emergency && c.e.deferIfMoving(c, l, dev, req) {
		// The device moves to another SIP keeper (#2319): the dial waits
		// for its new contact, at most MoveWait. An emergency call's dial
		// never waits: on the old contact, the keeper hands it to the
		// client, which goes back there since the device has a call
		return l, nil
	}
	if !c.rec.Emergency && c.e.deferIfKept(c, l, dev, req) {
		return l, nil
	}
	if res := dev.Resource(); c.e.offlineChecked == res && !c.e.waitsForQualify(res) {
		// Offline with no contact to dial: Asterisk would refuse it with
		// two errors in its log (#255).
		c.e.offlineChecked = ""
		l.Result = LegUnavailable
		l.gone(now)
		l.Destroyed = true
		c.syncLeg(l)
		return l, ErrNotRegistered
	}
	err := c.Do("originate", func(ctx context.Context, p asterisk.Port) error {
		_, err := p.Originate(ctx, req)
		return err
	})
	if unanswered(err) && !c.rec.Emergency {
		c.dialAgain(l, req)
		return l, nil
	}
	if err != nil {
		l.Result = LegUnavailable
		l.gone(now)
		l.Destroyed = true
		c.syncLeg(l)
		return l, err
	}
	return l, nil
}

// legShownAs is the call's leg that shows as who, nil when none does.
func (c *Call) legShownAs(who asterisk.Party) *Leg {
	for _, l := range append(c.Parties(), c.caller) {
		if l != nil && !l.Gone && c.shownParty(l) == who {
			return l
		}
	}
	return nil
}

// dropLeg removes a leg that Dial made and that never got a channel. It
// must be the call's newest leg.
func (c *Call) dropLeg(l *Leg) {
	n := len(c.legs)
	if n == 0 || c.legs[n-1] != l || !l.Destroyed {
		return
	}
	c.legs = c.legs[:n-1]
	// By the leg's own place: after a restart the record also has the legs that
	// left before it
	c.rec.Legs = c.rec.Legs[:l.index]
	delete(c.e.legs, l.Channel)
	c.dirty = true
}

// Hangup hangs a leg up with a cause and records result as the leg's
// result unless it has one. Once Asterisk took the request the leg counts
// as gone. A leg that is gone is left alone.
func (c *Call) Hangup(l *Leg, cause asterisk.Cause, result LegResult) {
	if l.Gone {
		return
	}
	if l.Result == "" && result != "" {
		l.Result = result
		c.syncLeg(l)
	}
	if l.unmade {
		// There is no channel to hang up; a try that is out ends by itself
		l.apply(asterisk.ChannelDestroyed{At: asterisk.At{At: c.e.now()}, Channel: asterisk.Channel{ID: l.Channel}, Cause: cause}, c.e.now())
		c.syncLeg(l)
		return
	}
	err := c.Do("hang up", func(ctx context.Context, p asterisk.Port) error {
		return p.Hangup(ctx, l.Channel, cause)
	})
	c.hungUp(l, cause, err)
}

// hungUp takes Asterisk's answer to the hang-up of a leg.
func (c *Call) hungUp(l *Leg, cause asterisk.Cause, err error) {
	switch {
	case l.Gone:
	case err == nil:
		if l.Cause == 0 {
			l.Cause = cause
		}
		l.gone(c.e.now())
		c.syncLeg(l)
	case errors.Is(err, asterisk.ErrNotFound):
		l.apply(asterisk.ChannelDestroyed{At: asterisk.At{At: c.e.now()}, Channel: asterisk.Channel{ID: l.Channel}, Cause: cause}, c.e.now())
	case unanswered(err):
		l.hangupLost, l.hangupAt = true, c.e.now()
	}
}

// hangupBeside is Hangup for a leg an emergency call is done with, whatever
// comes: the leg counts as gone at once, and Asterisk is asked beside the loop
// until it answered, so no other call waits for it.
func (c *Call) hangupBeside(l *Leg, cause asterisk.Cause, result LegResult) {
	if l.Gone || l.unmade {
		c.Hangup(l, cause, result)
		return
	}
	if l.Result == "" {
		l.Result = result
	}
	c.hungUp(l, cause, nil)
	c.askHangup(l, cause)
}

// askHangup asks Asterisk, beside the loop, to hang up a leg that counts as
// gone, until it answered.
func (c *Call) askHangup(l *Leg, cause asterisk.Cause) {
	id, pause := l.Channel, dialAgainWait
	var ask func()
	ask = func() {
		if l.Destroyed {
			return
		}
		c.e.beside(func(ctx context.Context, p asterisk.Port) error { return p.Hangup(ctx, id, cause) }, func(err error) {
			switch {
			case err == nil, l.Destroyed, c.e.calls[c.ID] != c && errors.Is(err, asterisk.ErrNotFound):
			case errors.Is(err, asterisk.ErrNotFound):
				l.apply(asterisk.ChannelDestroyed{At: asterisk.At{At: c.e.now()}, Channel: asterisk.Channel{ID: id}, Cause: cause}, c.e.now())
				if c.dirty {
					c.save()
				}
				c.e.maybeRemove(c)
			default:
				c.Logger().Warn("Asterisk did not hang up a channel; it is asked again", "channel", id, "err", err)
				c.e.after(pause, ask)
				pause = min(2*pause, giveUpLast)
			}
		})
	}
	ask()
}

// Play plays media to a leg, or into the call's bridge when leg is nil,
// and returns the playback's id. PlaybackStarted and PlaybackFinished go
// to the application's Event.
func (c *Call) Play(leg *Leg, media ...string) (asterisk.PlaybackID, error) {
	c.seq++
	id := asterisk.PlaybackID(fmt.Sprintf("%s-p%d", c.ID, c.seq))
	req := asterisk.PlayRequest{ID: id, Media: media}
	if leg != nil {
		req.Channel = leg.Channel
	} else {
		req.Bridge = c.bridge
	}
	key := playbackKey(id)
	c.e.media[key] = &mediaRef{call: c, leg: leg}
	err := c.Do("play", func(ctx context.Context, p asterisk.Port) error { return p.Play(ctx, req) })
	if err != nil {
		delete(c.e.media, key)
		return "", err
	}
	return id, nil
}

// StartRecording records a leg, or the call's bridge when leg is nil,
// into the file the request names. RecordingStarted and then
// RecordingFinished or RecordingFailed go to the application's Event. After an
// error nothing is recorded (Engine.record).
func (c *Call) StartRecording(leg *Leg, req asterisk.RecordRequest) error {
	if err := c.refuseOnHelpLine(); err != nil {
		return err
	}
	if leg != nil {
		req.Channel = leg.Channel
	} else {
		req.Bridge = c.bridge
	}
	key := recordingKey(req.Name)
	c.e.media[key] = &mediaRef{call: c, leg: leg}
	start := func() error {
		err := c.e.record(req, false)
		if err != nil {
			c.Logger().Warn("Asterisk command failed", "op", "record", "err", err)
		}
		return err
	}
	if leg != nil && leg.placed && c.throughBridge(leg, func() {
		if c.ended {
			delete(c.e.media, key)
		} else if err := start(); err != nil {
			c.e.mediaEvent(key, true, asterisk.RecordingFailed{At: asterisk.At{At: c.e.now()},
				Recording: asterisk.Recording{Name: req.Name, State: asterisk.RecordingStateFailed, Cause: err.Error()}})
		}
	}) {
		return nil
	}
	err := start()
	if err != nil {
		delete(c.e.media, key)
	}
	return err
}

// AnswerAsService answers the caller for a voice menu, a call flow or a
// queue. A caller it answered, whom nobody then takes, hears why GiveUp
// ends the call (#1484). A caller who was up already (a person's own
// click to call, a queue callback, a dial-out) is not marked.
func (c *Call) AnswerAsService() error {
	up := c.caller.State == LegUp
	if err := c.Answer(); err != nil {
		return err
	}
	if !up {
		c.byService = true
	}
	return nil
}

// Answer answers the caller's channel if it is not up yet.
func (c *Call) Answer() error {
	if c.caller.State == LegUp {
		return nil
	}
	err := c.Do("answer caller", func(ctx context.Context, p asterisk.Port) error {
		return p.Answer(ctx, c.caller.Channel)
	})
	if err == nil {
		c.caller.up(c.e.now())
		c.syncLeg(c.caller)
	}
	return err
}

// After makes the application's Timer method run with name once d has
// passed. A timer with the same name is replaced. Timers end when the
// call changes application or ends.
func (c *Call) After(name string, d time.Duration) {
	c.Cancel(name)
	app := c.app
	c.timers[name] = c.e.after(d, func() {
		delete(c.timers, name)
		if c.ended || c.app != app || app == nil {
			return
		}
		app.Timer(c, name)
		if !c.ended && c.dirty {
			c.save()
		}
	})
}

// AfterDials is After for a ring time: while a dial of the call waits for
// its device's move to another SIP keeper (#2319), the timer starts once
// the call's waiting dials went out, so the wait takes nothing from the
// ring time.
func (c *Call) AfterDials(name string, d time.Duration) {
	if c.held == 0 {
		c.After(name, d)
		return
	}
	c.Cancel(name)
	if c.afterHeld == nil {
		c.afterHeld = map[string]time.Duration{}
	}
	c.afterHeld[name] = d
}

// dialWent: one of the call's waiting dials went out, or was dropped. Once
// none waits, the AfterDials timers start.
func (c *Call) dialWent() {
	if c.held > 0 {
		c.held--
	}
	if c.held > 0 || c.ended {
		return
	}
	timers := c.afterHeld
	c.afterHeld = nil
	for name, d := range timers {
		c.After(name, d)
	}
}

// Cancel stops a timer set with After or AfterDials.
func (c *Call) Cancel(name string) {
	delete(c.afterHeld, name)
	if t, ok := c.timers[name]; ok {
		c.e.cancel(t)
		delete(c.timers, name)
	}
}

func (c *Call) cancelTimers() {
	c.afterHeld = nil
	for name := range c.timers {
		c.Cancel(name)
	}
	for _, l := range c.legs {
		if l.word != nil {
			c.e.cancel(l.word)
			l.word = nil
		}
	}
}

// Enter moves the call into an application. The current one leaves
// first.
func (c *Call) Enter(app Application) {
	if c.ended {
		return
	}
	c.endAdd("")
	c.freeSlot(app)
	if c.app != nil {
		old := c.app
		c.app = nil
		old.Leave(c)
	}
	c.dropThroughBridge()
	c.abortPendingAnswers(nil, false)
	c.dropWaits()
	c.cancelTimers()
	c.clearWake()
	if c.leavingHold != "" {
		// Asterisk lets the caller out of a destroyed holding bridge a
		// moment after it answered: a prompt played before that is lost
		// (#1643). The next application starts once the caller is out.
		c.enterAfterHold = app
		c.e.after(holdLeaveWait, func() {
			if c.enterAfterHold == app {
				c.leftHold()
			}
		})
		return
	}
	c.startApp(app)
}

// startApp makes app the call's application. Music on hold the engine
// plays into the bridge while it routes the call on (a blind transfer, a
// parked call that comes back) stops first, unless app keeps it: the
// caller hears a menu, a greeting or a conference without it, and keeps
// hearing it while a phone rings (#1759).
func (c *Call) startApp(app Application) {
	if c.bridgeMOH {
		if k, ok := app.(BridgeMusicKeeper); !ok || !k.KeepsBridgeMusic() {
			c.stopBridgeMOH()
		}
	}
	c.app = app
	app.Enter(c)
	if !c.ended && c.dirty {
		c.save()
	}
}

// holdLeaveWait is how long Enter waits for the caller to leave a
// destroyed holding bridge before it starts the next application anyway.
const holdLeaveWait = 2 * time.Second

// leftHold starts the application Enter held back once the caller left
// the holding bridge, or once holdLeaveWait is over.
func (c *Call) leftHold() {
	c.leavingHold = ""
	app := c.enterAfterHold
	c.enterAfterHold = nil
	if app == nil || c.ended {
		return
	}
	c.startApp(app)
}

// GiveUp says the application could not place the call. Config.Next may
// send it on; otherwise the call ends with the outcome and the caller's
// channel gets cause.
func (c *Call) GiveUp(outcome Outcome, cause asterisk.Cause) {
	if c.ended {
		return
	}
	if outcome == OutcomeNoAnswer && c.AwaitPendingAnswer("", func() { c.GiveUp(outcome, cause) }) {
		return
	}
	c.dropWaits()
	c.closeSegment(string(outcome))
	if c.offSlot != nil {
		c.e.parkStep(func() { c.giveUp(outcome, cause) })
		return
	}
	c.giveUp(outcome, cause)
}

// nextFor asks Config.Next for the application that takes a call nobody took.
func (c *Call) nextFor(outcome Outcome) Application {
	if c.e.cfg.Next == nil {
		return nil
	}
	return c.e.cfg.Next(c, outcome)
}

func (c *Call) giveUp(outcome Outcome, cause asterisk.Cause) {
	slot := c.offSlot
	if slot != nil && slot.back(c, outcome) {
		return
	}
	c.leaveSlot()
	if c.Rebound(outcome) {
		return
	}
	next, after := c.nextFor(outcome), func() Application {
		f := c.afterGiveUp
		c.afterGiveUp = nil
		if f == nil {
			return nil
		}
		return f(outcome)
	}
	if next != nil && c.afterGiveUp != nil && len(c.passed) > 0 {
		// Only whom the call was passed on to takes it: who transferred it
		// comes first, and the mailbox when they do not take it either
		passed := c.passed
		c.passed = nil
		own := c.nextFor(outcome)
		c.passed = passed
		if own == nil {
			if back := after(); back != nil {
				next = back
			}
		}
	}
	if next == nil {
		next = after()
	}
	if next != nil {
		c.Enter(next)
		return
	}
	if slot != nil && slot.stays(c, outcome) {
		return
	}
	if c.giveUpWithTone(outcome) {
		c.refusalTone = true
		c.Enter(&refusalTone{outcome: outcome, cause: cause})
		return
	}
	c.End(outcome, EndedBySystem, cause)
}

// rebound is the destination that sent the call on and takes it back.
type rebound struct {
	Ref Ref `json:"ref"`
	// RingFor is the ring time the destination was given (TimedRing).
	RingFor time.Duration `json:"ring_for,omitempty"`
	// app takes the call when the registry cannot make the destination
	// anew; a call taken over at a restart has none.
	app Application
}

// Rebounder is an application a call can come back to (AddRebound).
type Rebounder interface {
	Application
	// Rebounded makes the application ring where it would have sent the
	// call on.
	Rebounded()
}

// AddRebound sends the call back to the destination from, a Rebounder, when
// nobody takes it where it is sent now. When the one it was sent to sent it
// on with a rebound of their own, theirs comes first. A person who answers,
// a transfer and a parked call end them all. They hold across a server
// restart. The destination is made anew when the call comes back, because
// it may have waited long; app takes the call when that fails.
func (c *Call) AddRebound(from Ref, app Application, ringFor time.Duration) {
	c.rebounds = append(c.rebounds, rebound{Ref: from, RingFor: ringFor, app: app})
}

// Rebound sends the call back where the last AddRebound says and reports
// whether it did.
func (c *Call) Rebound(outcome Outcome) bool {
	for len(c.rebounds) > 0 && !c.ended {
		b := c.rebounds[len(c.rebounds)-1]
		c.rebounds = c.rebounds[:len(c.rebounds)-1]
		next := b.app
		if c.e.dests != nil {
			if app, err := c.e.dests.Application(c, b.Ref); err == nil && app != nil {
				next = app
			} else {
				c.Logger().Warn("who sent the call on does not resolve", "to", b.Ref, "outcome", outcome, "err", err)
			}
		}
		r, ok := next.(Rebounder)
		if !ok {
			continue
		}
		r.Rebounded()
		if t, ok := next.(TimedRing); ok && b.RingFor > 0 {
			t.SetRingTimeout(b.RingFor)
		}
		// Whoever takes it back stands where they stood before
		c.passed = nil
		c.PassedTo(b.Ref)
		c.Enter(next)
		return true
	}
	return false
}

// giveUpWithTone reports whether a call that GiveUp ends hears why first:
// a caller whose channel a voice menu, a call flow or a queue answered
// (AnswerAsService), whom nobody took and nobody told why. Nobody else
// does: a person's own click to call, a queue callback, a voicemail
// call-back or a meeting's dial-out ends as before. An answered call that ends in
// silence tells the caller nothing, because their network plays no tone
// for it (#1484). They hear the same as a caller of a listening line:
// that the person or nobody is available, or the busy or congestion tone.
func (c *Call) giveUpWithTone(outcome Outcome) bool {
	if !c.byService || c.refusalTone || c.saidWhy || c.fax || !c.rec.AnsweredAt.IsZero() || !refusalSounds(outcome) {
		return false
	}
	if c.caller == nil || c.caller.Gone || c.caller.left || c.caller.State != LegUp {
		return false
	}
	_, refusing := c.app.(*refusalTone)
	return !refusing
}

// PickedUp reports whether a call pickup took this call while it rang.
func (c *Call) PickedUp() bool { return c.pickedUp }

// channelGone reports whether Asterisk no longer has the channel.
func (c *Call) channelGone(ch asterisk.ChannelID) bool {
	err := c.Do("look up channel", func(ctx context.Context, p asterisk.Port) error {
		_, err := p.Channel(ctx, ch)
		return err
	})
	return errors.Is(err, asterisk.ErrNotFound)
}

// markAnswered records the first answer of the call: when and by whom. A
// call answered before keeps it.
func (c *Call) markAnswered(leg *Leg, now time.Time) {
	if !c.rec.AnsweredAt.IsZero() {
		return
	}
	c.rec.AnsweredAt = now
	c.rec.AnsweredBy = &Party{ExtensionID: leg.Device.ExtensionID, DeviceID: leg.Device.ID, TrunkID: leg.Trunk, Number: leg.Number}
	if leg.Device.ExtensionID != "" {
		ctx, cancel := c.e.command()
		u, err := c.Directory().Extension(ctx, leg.Device.ExtensionID)
		cancel()
		if err == nil {
			c.rec.AnsweredBy.Extension = u.Number
			c.rec.AnsweredBy.Name = u.Name
		}
	} else if x := leg.mobileOf; x.ID != "" {
		// Somebody took it on their own mobile: the call is theirs, over that
		// line and number
		c.rec.AnsweredBy.ExtensionID, c.rec.AnsweredBy.Extension, c.rec.AnsweredBy.Name = x.ID, x.Number, x.Name
	}
}

// Connect answers the caller and bridges them with leg: the call is
// answered. The current application leaves first (the ring application
// hangs up its other legs then), and the call enters Talk.
//
// The bridge is made and leg added before the caller is answered, so a
// caller is never answered (and a trunk call never billed) while nobody
// is connected to it, and a failure on the way ends a call that was never
// answered.
func (c *Call) Connect(leg *Leg) {
	if c.ended {
		return
	}
	c.leaveSlot()
	// An emergency call is connected first: an Asterisk that is slow to end
	// the ringing tone does not keep the caller from the line.
	stopTone := c.rec.Emergency && c.ringingTone
	if stopTone {
		c.ringingTone = false
	}
	c.markCaller(callerConnected)
	if c.app != nil {
		old := c.app
		c.app = nil
		old.Leave(c)
	}
	c.abortPendingAnswers(leg, true)
	c.dropWaits()
	pickedUp := c.pickedUp
	c.pickedUp = false
	c.passed = nil
	c.cancelTimers()
	c.lineNames = lineNames{}
	leg.Result = LegAnswered
	c.syncLeg(leg)
	if pickedUp {
		c.closeSegment("picked_up")
	} else {
		c.closeSegment("answered")
	}
	switch err := c.bridgeTwo(leg); {
	case err == nil:
		c.connected(leg, stopTone)
	case unanswered(err):
		c.connectAgain(leg, stopTone)
	default:
		c.notConnected(leg, err)
	}
}

// bridgeTwo makes the call's bridge, adds leg, answers the caller and adds them.
func (c *Call) bridgeTwo(leg *Leg) error {
	if err := c.ensureBridge(); err != nil {
		return err
	}
	c.stopBridgeMOH()
	c.presentAs(leg)
	if err := c.addToBridge(leg); err != nil {
		return err
	}
	if err := c.Answer(); err != nil {
		return err
	}
	return c.addToBridge(c.caller)
}

// notConnected ends a call whose answer Asterisk refused to connect. A party who
// hung up in the instant the other side answered (its hang-up not read yet) is
// gone from Asterisk: the call was answered and that party ended it, also an
// emergency call. Asterisk is asked which channel is gone. One that has only left
// the application is gone in a moment, and its events say whose it is. Anything
// else ends the call as failed.
func (c *Call) notConnected(leg *Leg, err error) {
	if u := c.unsure; u != nil && u.leg == leg && errors.Is(err, asterisk.ErrNotInApplication) && leg.bridge != c.bridge {
		// The channel left the application and is gone in a moment, for the old
		// hang-up or as the other side hung up
		c.hangupBeside(leg, asterisk.CauseNormal, "")
		c.app = &connecting{leg: leg}
		u.gone(c)
		return
	}
	if errors.Is(err, asterisk.ErrNotFound) && c.bridgeAlive {
		for _, l := range []*Leg{c.caller, leg} {
			if c.channelGone(l.Channel) {
				if u := c.unsure; l == leg && u != nil && u.leg == leg {
					c.app = &connecting{leg: leg}
					u.gone(c)
					return
				}
				c.endAnswered(leg, l)
				return
			}
		}
	}
	if errors.Is(err, asterisk.ErrNotInApplication) {
		c.app = &connecting{leg: leg}
		c.After(leftTimer, whyWaits)
		return
	}
	c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
}

// connected enters Talk with the two in the call's bridge.
func (c *Call) connected(leg *Leg, stopTone bool) {
	now := c.e.now()
	if stopTone {
		c.ringingTone = true
		c.StopRingingCaller()
	}
	// A caller who waited with music has left the holding bridge.
	c.ReleaseHold()
	// A call answered before keeps its first answer: a transfer target
	// that answers is a new talk segment, not a new answer.
	again := !c.rec.AnsweredAt.IsZero()
	c.markAnswered(leg, now)
	if o := leg.outside; o != nil && o.Since.IsZero() {
		c.startOutside(leg, o)
		c.syncLeg(leg)
	}
	c.state = CallTalking
	clear(c.wakeDevices)
	clear(c.declinedWake)
	c.afterGiveUp, c.rebounds = nil, nil
	c.parties = []*Leg{c.caller, leg}
	c.openTalk()
	c.dirty = true
	if again {
		// Both sides learn who they talk to now.
		c.showEachOther()
	}
	c.publish(LiveCallAnswered)
	if leg.Trunk == "" {
		c.dropOutside()
	}
	c.startDurationLimit()
	c.app = &Talk{Callee: leg}
	c.app.Enter(c)
	if !c.ended {
		c.save()
	}
}

// ensureBridge makes the call's mixing bridge if it has none.
func (c *Call) ensureBridge() error { return c.ensureBridgeWith(false) }

// ensureBridgeWith makes the call's bridge; proxy sends its audio through
// Asterisk's core, so a listen-only leg stays muted also with two in it
// (#142).
func (c *Call) ensureBridgeWith(proxy bool) error {
	if c.bridgeAlive {
		return nil
	}
	id := asterisk.BridgeID(c.ID)
	err := c.Do("create bridge", func(ctx context.Context, p asterisk.Port) error {
		_, err := p.CreateBridge(ctx, c.bridgeRequest(id, proxy))
		return err
	})
	if errors.Is(err, asterisk.ErrConflict) && c.bridgeAsked {
		err = nil // Asterisk made it after all
	}
	if errors.Is(err, asterisk.ErrConflict) && c.rec.Emergency {
		// Only this call makes a bridge of its id: a former engine did
		// (#2625)
		c.takeBridge(id)
		return nil
	}
	if err != nil {
		c.bridgeAsked = c.bridgeAsked || unanswered(err)
		return err
	}
	c.bridgeMade(id)
	return nil
}

// bridgeRequest asks for the call's bridge.
func (c *Call) bridgeRequest(id asterisk.BridgeID, proxy bool) asterisk.BridgeRequest {
	return asterisk.BridgeRequest{ID: id, Type: asterisk.BridgeMixing, Name: "call " + c.ID,
		DTMFEvents: c.e.cfg.BridgeDTMF || c.e.cfg.Doors != nil, ProxyMedia: proxy}
}

func (c *Call) bridgeMade(id asterisk.BridgeID) {
	c.bridge, c.bridgeAlive, c.bridgeAsked = id, true, false
	c.e.bridges[id] = c
}

// addToBridge puts a leg into the call's bridge unless it is there.
func (c *Call) addToBridge(l *Leg) error {
	if l.bridge == c.bridge && c.bridge != "" {
		return nil
	}
	id := l.Channel
	err := c.seatForDoor(l)
	if err == nil {
		err = c.seatIn(l, c.bridge, c.deafDoor(l))
	}
	if err != nil && c.bridgeUnread && !errors.Is(err, asterisk.ErrNotFound) {
		c.Logger().Error("could not see whether an emergency call taken over at the start is connected; it is left as it is", "channel", id, "err", err)
		err = nil
	}
	if err == nil {
		l.bridge = c.bridge
	}
	return err
}

func (c *Call) bridgeGone(id asterisk.BridgeID) {
	switch id {
	case c.bridge:
		c.bridgeAlive = false
	case c.holdBridge:
		c.holdBridgeAlive = false
	default:
		// A holding bridge the call let go of before it made the next.
		delete(c.e.bridges, id)
	}
	c.e.maybeRemove(c)
}

// SetRinging marks the call as ringing and tells the sink which devices
// ring.
func (c *Call) SetRinging(extensionID string) {
	if c.state != CallRinging {
		c.state = CallRinging
		c.openSegment("ring", extensionID, "")
	}
	c.publish(LiveCallRinging)
}

// End ends the call: the application leaves, every leg that is still
// there hangs up (the caller with cause, the others with normal
// clearing), the bridge goes, and the journal gets the final record.
func (c *Call) End(outcome Outcome, by EndedBy, cause asterisk.Cause) {
	if c.ended {
		return
	}
	if c.endWithTone(outcome, by) {
		// Answered only for the fax listening: the caller hears why
		// before the call ends.
		c.refusalTone = true
		c.Enter(&refusalTone{outcome: outcome, cause: cause})
		return
	}
	if c.lineLost(by) {
		by = EndedBySystem
	}
	var last Application
	if c.app != nil {
		last = c.app
		c.app = nil
		last.Leave(c)
	}
	c.noteFaxMissed(last)
	c.abortMove()
	c.abortPendingAnswers(nil, false)
	c.dropWaits()
	c.endCompanions()
	c.ended = true
	c.endAdd("")
	c.clearAddFailed()
	if c.caller != nil && c.caller.Gone {
		c.stopListening(FaxHungUp)
	} else {
		c.stopListening(FaxNotHeard)
	}
	c.cancelTimers()
	c.lineSure()
	c.stopDurationLimit()
	now := c.e.now()
	c.closeSegment(string(outcome))
	if !c.rec.AnsweredAt.IsZero() {
		// A call that was answered stays answered, also when a transfer
		// target did not answer afterwards; the segment says that.
		outcome = OutcomeAnswered
	}
	c.leaveSlot()
	c.state = CallEnded
	c.rec.Outcome = outcome
	c.rec.EndedBy = by
	c.rec.Cause = cause
	c.rec.EndedAt = now
	c.closeEmergencyTime(now)
	c.noteEmergencyEnd()
	if c.caller.Result == "" && !c.caller.Gone {
		c.caller.Result = callerResult(outcome)
		c.syncLeg(c.caller)
	}
	c.endCause = cause
	c.cleanup()
	c.outsideEnded()
	c.save()
	c.publish(LiveCallEnded)
	c.runOnEnd()
	c.e.maybeRemove(c)
	c.retryCleanup()
}

// lineLost reports whether the side that ended the call did not: its line was
// gone, and Asterisk ended the call (#2959).
func (c *Call) lineLost(by EndedBy) bool {
	if by == EndedBySystem {
		return false
	}
	return slices.ContainsFunc(c.legs, func(l *Leg) bool {
		return l.Gone && l.Result == LegLineLost && (l == c.caller) == (by == EndedByCaller)
	})
}

func callerResult(o Outcome) LegResult {
	switch o {
	case OutcomeAnswered:
		return LegHungUp
	case OutcomeBusy:
		return LegBusy
	case OutcomeNoAnswer:
		return LegNoAnswer
	case OutcomeUnavailable:
		return LegUnavailable
	}
	return LegFailed
}

// cleanup hangs up what is left of an ended call and destroys its bridge.
// After a lost connection it runs again on reconnect.
func (c *Call) cleanup() {
	c.cleanupSnoops()
	for _, l := range c.legs {
		if l.Gone || l.heldBack {
			continue
		}
		cause := asterisk.CauseNormal
		result := LegCancelled
		if l == c.caller {
			cause = c.endCause
			result = callerResult(c.rec.Outcome)
		}
		if l.State == LegUp {
			result = LegHungUp
		}
		if c.rec.Emergency && !c.bridgeAlive && !c.holdBridgeAlive {
			c.hangupBeside(l, cause, result)
			continue
		}
		c.Hangup(l, cause, result)
	}
	if c.bridgeAlive {
		err := c.Do("destroy bridge", func(ctx context.Context, p asterisk.Port) error {
			return p.DestroyBridge(ctx, c.bridge)
		})
		if err == nil || errors.Is(err, asterisk.ErrNotFound) {
			c.bridgeAlive = false
		}
	}
	if c.bridgeAsked && !c.bridgeAlive {
		c.bridgeAsked = false
		c.e.lateBridge(asterisk.BridgeID(c.ID))
	}
	c.ReleaseHold()
}

// cleanupTries is how often the engine tries the clean-up of an ended
// call again before it leaves what is left to the orphan check.
const cleanupTries = 5

// unclean reports whether a leg the engine had to hang up is still there,
// or the bridge it had to destroy.
func (c *Call) unclean() bool {
	if c.bridgeAlive {
		return true
	}
	for _, l := range c.legs {
		if !l.Gone && !l.heldBack {
			return true
		}
	}
	return false
}

// retryCleanup runs the clean-up of an ended call again when a hang-up or
// the bridge's removal failed, for example because the request hit the
// command timeout. The pause doubles from one second. After cleanupTries
// runs the engine forgets the call and leaves its channels and bridge to
// the orphan check.
func (c *Call) retryCleanup() {
	if !c.ended || c.retry != nil || !c.unclean() {
		return
	}
	if _, ok := c.e.calls[c.ID]; !ok {
		return
	}
	c.retry = c.e.after(time.Second<<c.retries, func() {
		c.retry = nil
		if _, ok := c.e.calls[c.ID]; !ok {
			return
		}
		c.retries++
		c.cleanup()
		c.e.maybeRemove(c)
		if !c.unclean() {
			return
		}
		if c.retries >= cleanupTries {
			c.Logger().Warn("could not clean up an ended call; leaving it to the orphan check")
			c.e.forgetCall(c)
			c.e.findOrphans()
			return
		}
		c.retryCleanup()
	})
}

// openTalk opens the segment of the answered call: "talk" with the party
// that is not the caller (its extension, device or trunk), or
// "conference" for three parties.
func (c *Call) openTalk() {
	c.partiesChanged()
	if len(c.parties) > 2 {
		c.openSegment("conference", "", "")
		return
	}
	var other *Leg
	for _, l := range c.parties {
		if l != c.caller {
			other = l
		}
	}
	if other == nil {
		c.openSegment("talk", "", "")
		return
	}
	c.openSegment("talk", other.Device.ExtensionID, other.Device.ID)
	c.rec.Segments[c.segment].TrunkID = other.Trunk
}

func (c *Call) openSegment(kind, extensionID, deviceID string) {
	c.closeSegment("")
	c.rec.Segments = append(c.rec.Segments, Segment{Kind: kind, ExtensionID: extensionID, DeviceID: deviceID, StartedAt: c.e.now()})
	c.segment = len(c.rec.Segments) - 1
	c.dirty = true
}

func (c *Call) closeSegment(result string) {
	if c.segment < 0 {
		return
	}
	s := &c.rec.Segments[c.segment]
	s.EndedAt = c.e.now()
	if s.Result == "" {
		s.Result = result
	}
	c.segment = -1
	c.dirty = true
}

func (c *Call) save() {
	c.dirty = false
	if c.notice {
		return
	}
	ctx, cancel := context.WithTimeout(c.e.runCtx, c.e.cfg.CommandTimeout)
	defer cancel()
	rec := c.rec.clone()
	c.scrubHelpLine(&rec)
	if c.ended && c.judgeLater != "" {
		// Handed to the failsafe before any routing data: saved once
		// judged (#329)
		c.e.holdUnjudged(c)
		return
	}
	if err := c.e.cfg.Journal.Save(ctx, rec); err != nil {
		c.Logger().Error("could not save the call record", "err", err)
	}
	c.keepForAdoption()
}

func (c *Call) publish(t LiveEventType) {
	s := c.snapshot()
	c.e.sink.Publish(LiveEvent{Type: t, At: c.e.now(), Call: &s})
}

func (c *Call) snapshot() CallSnapshot {
	s := CallSnapshot{
		ID: c.ID, State: c.state, From: c.rec.From, To: c.rec.To, Direction: c.rec.Direction,
		DepartmentID: c.rec.DepartmentID, TrunkID: c.rec.TrunkID, Emergency: c.rec.Emergency, HelpLine: c.helpLine,
		StartedAt: c.rec.StartedAt, AnsweredAt: c.rec.AnsweredAt, EndedAt: c.rec.EndedAt, Outcome: c.rec.Outcome,
		EndedBy: c.rec.EndedBy, Monitor: c.MonitorOf(), WakeDevices: c.wakeSnapshot(), CallsBackDevices: c.callsBackSnapshot(), DeclinedWake: c.declinedWakeSnapshot(),
		Fax: c.FaxState(), FaxDiverted: c.FaxDiverted(), MissedAsFax: c.MissedAsFax(), CallerIDPresented: c.rec.CallerIDPresented,
		Adding: c.addState(), joined: c.joinedParts(),
	}
	switch {
	case c.adding != nil:
		s.WakeCaller = c.shownParty(c.adding.by)
	case len(s.WakeDevices) > 0:
		s.WakeCaller = c.shownCaller(Device{})
	}
	if c.rec.AnsweredBy != nil {
		p := *c.rec.AnsweredBy
		s.AnsweredBy = &p
	}
	s.CallBack = !c.ended && c.MayBeCallBack()
	s.ringsOthers = c.ringsSomebodyElse(c.rec.To.ExtensionID)
	if c.state == CallRinging {
		for _, l := range c.legs {
			if l.Role == RoleCallee && !l.Gone {
				s.Ringing = append(s.Ringing, l.Device.ID)
			}
		}
	} else if c.adding != nil {
		for _, l := range c.adding.legs {
			if !l.Gone && l.Device.ID != "" {
				s.Ringing = append(s.Ringing, l.Device.ID)
			}
		}
	}
	for _, l := range c.legs {
		if l.Gone || l.Device.ExtensionID == "" {
			continue
		}
		switch {
		case l.State == LegUp && c.state != CallTalking:
			s.OnCallIDs = append(s.OnCallIDs, l.Device.ExtensionID)
		case l.Role == RoleCallee && (l.State == LegNew || l.State == LegRinging):
			s.RingingForIDs = append(s.RingingForIDs, l.Device.ExtensionID)
		}
	}
	if c.state == CallTalking {
		for _, l := range c.parties {
			s.Parties = append(s.Parties, c.partyOf(l))
		}
		if h := c.holdingLeg(); h != nil {
			p := c.partyOf(h)
			s.Held, s.HeldBy = true, &p
		}
		s.Video = c.mayCarryVideo() && !s.Held
	}
	for _, seg := range c.rec.Segments {
		if seg.Target.Kind == "queue" && seg.Target.ID != "" && (len(s.Queues) == 0 || s.Queues[len(s.Queues)-1] != seg.Target.ID) {
			s.Queues = append(s.Queues, seg.Target.ID)
		}
	}
	return s
}

// mayCarryVideo says whether the call's parties may see each other: two
// parties, both on devices that may carry video, and no emergency call,
// fax or monitor (#396).
func (c *Call) mayCarryVideo() bool {
	if len(c.parties) != 2 || c.rec.Emergency || c.MonitorOf() != nil || c.FaxState() != nil {
		return false
	}
	for _, l := range c.parties {
		if l.Gone || !l.Device.Video {
			return false
		}
	}
	return true
}

// CallerIDHeader is the SIP header in which the web caller names the
// number to show on an outside call (#402).
const CallerIDHeader = "X-NeoPBX-Caller-ID"

// chosenCallerID is the number the person chose to show: the call's own
// choice, else the header of the device's INVITE.
func (c *Call) chosenCallerID(dev Device) string {
	if c.callerID != "" || c.caller == nil || dev.ID == "" {
		return c.callerID
	}
	var v string
	ch := c.caller.Channel
	c.Do("read caller id header", func(ctx context.Context, p asterisk.Port) error {
		var err error
		v, err = p.Variable(ctx, ch, "PJSIP_HEADER(read,"+CallerIDHeader+")")
		return err
	})
	c.callerID = strings.TrimSpace(v)
	return c.callerID
}
