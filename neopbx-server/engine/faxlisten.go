package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// Listening for fax machines next to the call (docs/fax.md, Fax
// detection).
//
// A call for a number or line that listens is answered when it arrives,
// gets res_fax's detection (FAXOPT(faxdetect)) and goes to its destination
// at once, through the same routing as a call without detection. The
// listening is no application: it runs beside whatever the call does,
// until a person answers, the listening time is over or the call ends.
//
// When Asterisk hears a fax machine's calling tone it sets FAXEXTEN on the
// channel and jumps it out of Stasis to the extension "fax" of its
// context, which brings it back with the argument fax-detected. The
// engine takes the call from its application at the first of these
// events, whatever state the call is in: the other legs stop as answered
// elsewhere, the application leaves (a queue place is given up, a menu
// stops), and the fax is received into the box once the channel is back.
// When phones rang for the call and no page arrives (the detection was
// wrong, the fax failed, the caller hung up), the call is a missed call
// for them after all (FaxMissed, docs/fax.md).

// SegmentFaxDetect is the journal segment of a call listened to for a fax
// machine. It runs next to the call's other segments: its target is the
// fax box, it starts when the call is answered for listening and its
// result is FaxHeard, FaxNotHeard, FaxAnswered or FaxHungUp.
const SegmentFaxDetect = "fax_detect"

// The results of a SegmentFaxDetect.
const (
	// FaxHeard: the calling tone was heard and the call went to the box.
	FaxHeard = "fax"
	// FaxNotHeard: the listening time ran out, or the call went on to
	// something that ends the listening (a fax box, its end), without the
	// tone.
	FaxNotHeard = "none"
	// FaxAnswered: a person answered before a fax machine was heard.
	FaxAnswered = "answered"
	// FaxHungUp: the caller hung up while the call listened.
	FaxHungUp = "hung_up"
)

// FaxMissed is the detail of a SegmentFaxDetect whose call the detection
// took from ringing phones and that ended without a received page: for
// the people whose phones rang it is a missed call that sounded like a
// fax machine. The call journal counts it as missed
// (calling.MissedAsFaxCond), and the live call says MissedAsFax when it
// ends.
const FaxMissed = "missed"

// The prompts an answered caller of a listening number hears when nobody
// takes the call: the first for a person, the second for every other
// destination, and the third after either.
const (
	PromptPersonUnavailable = "unavailable.person"
	PromptNobodyAvailable   = "queue.no_agents"
	PromptTryLater          = "unavailable.try_later"
)

// SegmentTakenAsFax is the result of the talk segment a person ended with
// TakeAsFax.
const SegmentTakenAsFax = "taken_as_fax"

// DefaultFaxDetectSeconds is how long a call listens when its number or
// line names no time.
const DefaultFaxDetectSeconds = 5

// faxExtenVar is the variable res_fax sets right before it jumps a channel
// to the "fax" extension: the first sign of a detected fax.
const faxExtenVar = "FAXEXTEN"

// faxArrivalWait is how long the engine waits for a channel that left for
// the "fax" extension to come back.
const faxArrivalWait = 5 * time.Second

// refusalToneFor is how long a caller who was answered only for the
// listening hears the busy or the congestion tone before a refused call
// ends.
const refusalToneFor = 4 * time.Second

// ErrFaxCall refuses hold, transfer, recording and listening in on a call
// that is a fax. Ending it stays possible.
var ErrFaxCall = errors.New("engine: the call is a fax")

// ErrNotFaxable refuses TakeAsFax on a call whose other party cannot be
// a fax machine that calls: another extension's device, or a call of
// three.
var ErrNotFaxable = errors.New("engine: the call cannot be taken as a fax")

// faxListen is the listening of one call.
type faxListen struct {
	box  Ref
	leg  *Leg
	span int
	// on is set while detection runs; heard once the tone was heard;
	// back once the channel returned with FaxDetectedArg.
	on, heard, back bool
	timer           *timer
	// diverted is set when the detection stopped phones that rang for
	// the call; missed once such a call ended without a received page.
	diverted, missed bool
	// forExtension is the extension of the person an application held
	// the call for (ForAPerson), whose missed call it is when the call
	// had no person as its target.
	forExtension string
}

// FaxDiverted reports whether fax detection took the call from phones
// that rang for it.
func (c *Call) FaxDiverted() bool { return c.listen != nil && c.listen.diverted }

// MissedAsFax reports whether the call is a missed call for the phones
// that rang: diverted as a fax, and ended without a received page.
func (c *Call) MissedAsFax() bool { return c.listen != nil && c.listen.missed }

// FaxCall reports whether the call became a fax: detected, taken as a fax
// or sent to a fax box.
func (c *Call) FaxCall() bool { return c.fax }

// Listening reports whether the call listens for a fax machine now.
func (c *Call) Listening() bool { return c.listen != nil && c.listen.on }

// ListenForFax answers the caller and turns fax detection on for seconds
// (DefaultFaxDetectSeconds when 0), next to whatever the call does from
// now on. It fails only when the caller could not be answered; without
// detection (Asterisk refused it) the call goes on and the journal says
// "none".
func (c *Call) ListenForFax(box Ref, seconds int) error {
	if seconds <= 0 {
		seconds = DefaultFaxDetectSeconds
	}
	if err := c.Answer(); err != nil {
		return err
	}
	l := &faxListen{box: box, leg: c.caller}
	c.listen = l
	l.span = c.AddSpan(Segment{Kind: SegmentFaxDetect, Target: box})
	ch := c.caller.Channel
	value := fmt.Sprintf("cng,%d", seconds)
	if err := c.Do("fax detect", func(ctx context.Context, p asterisk.Port) error {
		return p.SetVariable(ctx, ch, "FAXOPT(faxdetect)", value)
	}); err != nil {
		c.UpdateSpan(l.span, func(s *Segment) { s.EndedAt, s.Result = c.e.now(), FaxNotHeard })
		return nil
	}
	l.on = true
	// The jump leaves Stasis: its StasisEnd does not make the caller gone.
	l.leg.expectLeave = true
	l.timer = c.e.after(time.Duration(seconds)*time.Second, func() {
		l.timer = nil
		if !c.ended {
			c.stopListening(FaxNotHeard)
			switch a := c.app.(type) {
			case *listenOnly:
				a.over(c)
			case *refusalTone:
				a.over(c)
			}
			c.saveIfDirty()
		}
	})
	return nil
}

// stopListening ends the listening with result. Asterisk's detection is
// turned off outside the loop: the command waits while a prompt plays to
// the caller (an IVR menu), and the loop must not wait with it. A tone
// heard in between still takes the call (faxEvent).
func (c *Call) stopListening(result string) {
	l := c.listen
	if l == nil || !l.on {
		return
	}
	l.on = false
	c.e.cancel(l.timer)
	l.timer = nil
	now := c.e.now()
	c.UpdateSpan(l.span, func(s *Segment) { s.EndedAt, s.Result = now, result })
	if l.heard || l.leg.Gone {
		return
	}
	if !l.leg.left {
		l.leg.expectLeave = false
	}
	if c.ended {
		return
	}
	port, ch, log := c.e.cfg.Asterisk, l.leg.Channel, c.Logger()
	c.Background(c.e.cfg.CommandTimeout, func(ctx context.Context) error {
		return port.SetVariable(ctx, ch, "FAXOPT(faxdetect)", "no")
	}, func(c *Call, err error) {
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			log.Debug("fax detection did not turn off; it ends with its own time", "err", err)
		}
	})
}

// listenAnswered ends the listening once a person answered the call:
// from then on speech and tones in the call never take it.
func (c *Call) listenAnswered() {
	if c.Listening() && !c.ended && !c.rec.AnsweredAt.IsZero() {
		c.stopListening(FaxAnswered)
		c.saveIfDirty()
	}
}

// faxEvent takes the events of a listening call's caller that belong to
// the jump to the "fax" extension, before the application sees them. It
// reports whether it took the event.
func (c *Call) faxEvent(leg *Leg, ev asterisk.Event) bool {
	l := c.listen
	if l == nil || leg != l.leg {
		return false
	}
	switch ev := ev.(type) {
	case asterisk.ChannelVarset:
		if ev.Variable != faxExtenVar || l.heard || leg.Gone {
			return false
		}
		c.faxHeard()
		return true
	case asterisk.StasisStart:
		if len(ev.Args) == 0 || ev.Args[0] != astconf.FaxDetectedArg {
			return false
		}
		if !l.heard {
			c.faxHeard()
		}
		l.back = true
		leg.expectLeave = false
		if _, waiting := c.app.(*faxArrival); waiting && !c.ended {
			c.sendTo(l.box)
		}
		return true
	case asterisk.StasisEnd, asterisk.ChannelLeftBridge, asterisk.PlaybackFinished:
		// The jump on its way: nothing for the application.
		return l.heard && !l.back && !leg.Gone
	}
	return false
}

// faxHeard takes the call for the fax: Asterisk heard the calling tone.
func (c *Call) faxHeard() {
	l := c.listen
	l.heard = true
	l.leg.expectLeave = true
	if !l.on {
		// Heard right after the listening ended (the command that turns
		// it off was on its way): the call is a fax all the same.
		c.UpdateSpan(l.span, func(s *Segment) { s.Result = FaxHeard })
	}
	c.stopListening(FaxHeard)
	c.Logger().Info("fax machine detected")
	forPerson := false
	if p, ok := c.app.(ForAPerson); ok {
		forPerson, l.forExtension = p.ForAPerson()
	}
	l.diverted = c.turnIntoFax(l.leg, l.box) > 0 || forPerson
	c.Enter(&faxArrival{})
}

// ForAPerson is an application that holds a call for a person, who would
// miss it if fax detection took it wrongly: voicemail taking a message. A
// call the detection takes from it counts as taken from ringing phones:
// missed when no page arrives (FaxMissed). The extension names whose
// missed call it is: a call that had no person as its target (a number
// that leads straight to a voicemail box) gets it as its target, so it
// shows in that person's missed calls (#1522). "" names nobody (a shared
// box).
type ForAPerson interface {
	ForAPerson() (forPerson bool, extensionID string)
}

// discardAgain is how long after DiscardRecording the engine removes the
// recording's stored file once more: when the channel leaves the
// application in the same moment (fax detection's jump), Asterisk may end
// and store the recording just after the cancel.
const discardAgain = 2 * time.Second

// DiscardRecording drops a recording of the call that is not kept (a
// message the caller was leaving when the call turned into a fax): a live
// one is cancelled, which removes its file, and a stored one is removed at
// once, and for a fax call once more after discardAgain.
func (c *Call) DiscardRecording(name string) {
	e := c.e
	ctx, cancel := e.command()
	err := e.cfg.Asterisk.CancelRecording(ctx, name)
	cancel()
	if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		// Not found means it ended and was stored: the file goes below. Any
		// other error may leave it running, and its file comes later.
		c.Logger().Warn("a discarded recording was not cancelled", "recording", name, "err", err)
		if unconfirmed(err) && c.caller != nil {
			e.giveUp(name, recordingTarget{Channel: c.caller.Channel})
			return
		}
	}
	remove := func() {
		rec := e.recordings()
		if rec == nil {
			return
		}
		ctx, cancel := e.command()
		defer cancel()
		if err := rec.DeleteStoredRecording(ctx, name); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("a discarded recording was not removed", "recording", name, "err", err)
		}
	}
	remove()
	if c.fax {
		// The jump to the fax helper may store it after the cancel.
		e.after(discardAgain, remove)
	}
}

// turnIntoFax makes c a fax call with keep as the fax machine's leg: the
// other legs stop (ringing ones as answered elsewhere, so the phones show
// no missed call while the fax may still come), a recording stops and
// listening in ends, and nothing of the call is recorded from now on. It
// returns how many devices that rang it stopped.
func (c *Call) turnIntoFax(keep *Leg, box Ref) int {
	c.markFax(box.ID, FaxIn)
	c.abortMove()
	rang := 0
	for _, l := range c.legs {
		if l == keep || l.Gone {
			continue
		}
		if l.State == LegUp {
			c.Hangup(l, asterisk.CauseNormal, LegHungUp)
		} else {
			if l.Device.ID != "" {
				rang++
			}
			c.Hangup(l, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
		}
	}
	c.pickedUp = false
	return rang
}

// noteFaxMissed runs when a call ends, with the application it ended in:
// a call the detection took from ringing phones is a missed call for them
// when no page arrived.
func (c *Call) noteFaxMissed(last Application) {
	l := c.listen
	if l == nil || !l.diverted || l.missed {
		return
	}
	// A fax whose first page began is a fax, failed or not, also with no
	// page whole: the box shows it, so it is no missed call
	// (FaxResult.PageStarted).
	if fr, ok := last.(*FaxReceive); ok && fr.s != nil && (fr.s.result.Pages > 0 || fr.s.result.PageStarted) {
		return
	}
	l.missed = true
	c.UpdateSpan(l.span, func(s *Segment) { s.Detail = FaxMissed })
	c.Logger().Info("a call taken from ringing phones as a fax brought no page: a missed call")
	c.missedFor(l.forExtension)
}

// missedFor makes a missed call that had no person as its target the
// missed call of the extension's person: the journal counts a missed call
// for its target (to_extension_id). The person becomes the whole target,
// name too, also when a ring group or another destination named the call
// before (#1555). A call with a person as its target keeps it; that
// person missed it already.
func (c *Call) missedFor(extensionID string) {
	if extensionID == "" || c.rec.To.ExtensionID != "" {
		return
	}
	ctx, cancel := c.e.command()
	defer cancel()
	u, err := c.Directory().Extension(ctx, extensionID)
	if err != nil {
		c.Logger().Warn("the person of a missed fax call", "extension", extensionID, "err", err)
		return
	}
	c.rec.To.ExtensionID, c.rec.To.Extension, c.rec.To.Name = u.ID, u.Number, u.Name
}

// faxArrival waits for the caller's channel to come back from the "fax"
// extension; faxEvent then sends the call to the box.
type faxArrival struct{}

func (a *faxArrival) Name() string { return "fax_arrival" }

func (a *faxArrival) Enter(c *Call) {
	if c.listen != nil && c.listen.back {
		c.sendTo(c.listen.box)
		return
	}
	c.After("arrival", faxArrivalWait)
}

func (a *faxArrival) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg == c.caller && leg.Gone {
		c.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
	}
}

func (a *faxArrival) Timer(c *Call, name string) {
	if name == "arrival" {
		c.Logger().Warn("the fax machine's call did not come back from fax detection")
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
	}
}

func (a *faxArrival) Leave(c *Call) {}

// refusalTone ends a call that was answered only for the listening and
// that its destination refuses or nobody takes: the caller hears why, as a
// caller of an unanswered call would hear it from the network, and the
// call ends with its outcome and cause. A busy destination plays the busy
// tone, one that nobody answers or reaches (no answer, unavailable) the
// announcement that nobody is available (the congestion tone when it does
// not resolve), every other refusal the congestion tone; a tone plays for
// refusalToneFor, an announcement to its end. Legs the application left
// up hang up first. The listening goes on meanwhile, and the call ends no
// earlier than the listening: a fax machine that calls a number whose
// voice destination is busy or offline still reaches the box.
type refusalTone struct {
	outcome  Outcome
	cause    asterisk.Cause
	playback asterisk.PlaybackID
	// announcement is set when the caller hears an announcement, which
	// ends the refusal when it finished; a tone plays for refusalToneFor.
	// played is set once either played.
	announcement, played bool
}

// refusalSounds reports whether an answered caller hears something for a
// call that ends with outcome.
func refusalSounds(outcome Outcome) bool {
	switch outcome {
	case OutcomeBusy, OutcomeSelfCall, OutcomeNoAnswer, OutcomeUnavailable,
		OutcomeNoRoute, OutcomeUnknownNumber, OutcomeFailed, OutcomeTrunksFailed:
		return true
	}
	return false
}

// refusalSound is what the caller of c hears for outcome, and whether it
// is an announcement that plays to its end rather than a tone.
func (c *Call) refusalSound(outcome Outcome) (media []string, announcement bool) {
	switch outcome {
	case OutcomeBusy, OutcomeSelfCall:
		return []string{"tone:busy"}, false
	case OutcomeNoAnswer, OutcomeUnavailable:
		if a := c.e.cfg.Announcements; a != nil {
			first := PromptNobodyAvailable
			if c.dest.Kind == DestinationExtension {
				first = PromptPersonUnavailable
			}
			if m := a.Media(c, first); len(m) > 0 {
				return append(m, a.Media(c, PromptTryLater)...), true
			}
		}
	}
	return []string{"tone:congestion"}, false
}

// endWithTone reports whether End should hand the call to refusalTone: a
// caller answered only for the listening, never answered by anyone, whom
// the system refuses.
func (c *Call) endWithTone(outcome Outcome, by EndedBy) bool {
	if c.listen == nil || c.refusalTone || c.saidWhy || c.fax || by != EndedBySystem || !c.rec.AnsweredAt.IsZero() {
		return false
	}
	if c.caller != c.listen.leg || c.caller.Gone || c.caller.left || !refusalSounds(outcome) {
		return false
	}
	_, refusing := c.app.(*refusalTone)
	return !refusing
}

// SaidWhy marks that the application told the caller why the call ends,
// such as with a goodbye prompt: a caller answered only for the fax
// listening then hears no refusal after it when the call ends.
func (c *Call) SaidWhy() { c.saidWhy = true }

func (a *refusalTone) Name() string { return "refusal_tone" }

func (a *refusalTone) Enter(c *Call) {
	// Nobody else stays in the call while the caller hears why: a phone
	// that answered as the bridge failed, a leg that still rings.
	for _, l := range c.legs {
		if l == c.caller || l.Gone {
			continue
		}
		result := LegCancelled
		if l.State == LegUp {
			result = LegHungUp
		}
		c.Hangup(l, asterisk.CauseNormal, result)
	}
	if c.bridgeAlive {
		_ = c.LeaveBridge(c.caller)
	}
	media, announcement := c.refusalSound(a.outcome)
	id, err := c.Play(c.caller, media...)
	if err != nil {
		c.End(a.outcome, EndedBySystem, a.cause)
		return
	}
	a.playback, a.announcement = id, announcement
	if announcement {
		// The announcement ends the refusal when it finished; refusalLimit
		// ends one that never does.
		c.After("tone", refusalLimit)
		return
	}
	c.After("tone", refusalToneFor)
}

func (a *refusalTone) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if f, ok := ev.(asterisk.PlaybackFinished); ok && a.announcement && f.Playback.ID == a.playback {
		a.playback = ""
		a.played = true
		a.over(c)
		return
	}
	if leg == c.caller && leg.Gone {
		c.End(a.outcome, EndedByCaller, a.cause)
	}
}

func (a *refusalTone) Timer(c *Call, name string) {
	if name == "tone" {
		a.played = true
		a.over(c)
	}
}

// over ends the call once the tone played and the listening is over.
func (a *refusalTone) over(c *Call) {
	if a.played && !c.Listening() {
		c.End(a.outcome, EndedBySystem, a.cause)
	}
}

func (a *refusalTone) Leave(c *Call) {
	if a.playback != "" {
		id := a.playback
		a.playback = ""
		c.Do("stop refusal tone", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
	}
}

// listenOnly is the application of a call for a line that listens but has
// no default destination: the caller hears ringing while the call listens,
// and a call without the tone is refused when the listening ends.
type listenOnly struct {
	refuse asterisk.Cause
}

func (a *listenOnly) Name() string { return "fax_listen" }

func (a *listenOnly) Enter(c *Call) {
	ch := c.caller.Channel
	c.Do("ring caller", func(ctx context.Context, p asterisk.Port) error { return p.Ring(ctx, ch) })
	if !c.Listening() {
		a.over(c)
	}
}

// over refuses the call once the listening ended without the tone.
func (a *listenOnly) over(c *Call) {
	c.End(OutcomeUnknownNumber, EndedBySystem, a.refuse)
}

func (a *listenOnly) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg == c.caller && leg.Gone {
		c.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
	}
}

func (a *listenOnly) Timer(c *Call, name string) {}

func (a *listenOnly) Leave(c *Call) {
	if !c.caller.Gone && !c.caller.left {
		ch := c.caller.Channel
		c.Do("stop ringing caller", func(ctx context.Context, p asterisk.Port) error { return p.StopRing(ctx, ch) })
	}
}

// TakeAsFax ends an extension's part of an answered call of two and
// receives a fax from the other party into box: a person answered a call
// and hears a fax machine. Only a party of the call may do it, for its own
// call; the API picks the person's own box.
func (e *Engine) TakeAsFax(ctx context.Context, callID, extensionID string, box Ref, opts ...ControlOption) error {
	out := make(chan error, 1)
	if !e.post(func() {
		err := e.takeAsFax(callID, extensionID, box, controlRuleOf(opts))
		e.saveDirty()
		out <- err
	}) {
		return ErrStopped
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-e.done:
		return ErrStopped
	}
}

func (e *Engine) takeAsFax(callID, extensionID string, box Ref, rule controlRule) error {
	c, ok := e.calls[callID]
	if !ok || c.ended {
		return ErrCallNotFound
	}
	if c.fax {
		return ErrFaxCall
	}
	if c.rec.Emergency {
		// It would put a fax machine on the line with the emergency service
		return ErrEmergencyCall
	}
	mine, err := e.partyLeg(callID, extensionID, rule)
	if err != nil {
		return err
	}
	if c.state != CallTalking || mine.State != LegUp {
		return ErrNotAnswered
	}
	var other *Leg
	n := 0
	for _, l := range c.parties {
		if l.Gone {
			continue
		}
		n++
		if l != mine {
			other = l
		}
	}
	if n != 2 || other == nil {
		return ErrNotTwoParties
	}
	if other.Device.ExtensionID != "" {
		// Another person's device: no fax machine.
		return ErrNotFaxable
	}
	app, err := e.dests.Application(c, box)
	if err != nil || app == nil {
		if err == nil {
			err = errors.New("engine: the fax box does not resolve")
		}
		return err
	}
	c.Logger().Info("taken as a fax", "extension", extensionID)
	if c.segment >= 0 {
		c.closeSegment(SegmentTakenAsFax)
	}
	c.turnIntoFax(other, box)
	if c.caller != other {
		c.caller = other
	}
	c.holder = nil
	_ = c.LeaveBridge(other)
	c.dest = Destination{Kind: box.Kind, ID: box.ID}
	c.Enter(app)
	return nil
}
