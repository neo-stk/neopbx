package voicemail

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// The caller's keys while they leave a message.
const (
	// During the greeting.
	keySkipGreeting = "#"
	keyOperator     = "*"
	// After the recording.
	keySend   = "1"
	keyListen = "2"
	keyAgain  = "3"
)

// reviewWait is how long a caller who stopped speaking has to choose,
// before the message is sent as it is.
const reviewWait = 10 * time.Second

// The states of a caller leaving a message.
const (
	leaveLoading = iota
	leaveGreeting
	leaveRecording
	leaveReview
	leaveDone
)

// leave is the application that takes a message: it plays the box's
// greeting for why the caller came (busy, not available, the temporary
// one), a tone, records until the caller presses #, stops speaking, hangs
// up or the time runs out, and then lets the caller send, listen or record
// again. The message is saved in the background, so a caller who hangs up
// after speaking leaves it too.
type leave struct {
	voice
	s      *Service
	boxID  int64
	reason string

	box       Box
	set       Settings
	greetings map[string]string
	state     int
	rec       string
	n         int
	info      recorded
}

func (s *Service) leave(boxID int64, reason string) engine.Application {
	return &leave{s: s, boxID: boxID, reason: reason}
}

func (a *leave) Name() string { return "voicemail" }

func (a *leave) Enter(c *engine.Call) {
	snap := a.s.current()
	if snap == nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	b, ok := snap.boxes[a.boxID]
	if !ok || !b.Enabled {
		c.GiveUp(engine.OutcomeUnavailable, asterisk.CauseSubscriberAbsent)
		return
	}
	a.box, a.set = b, snap.settings
	a.player = a.s.callerPlayer(c, snap, b)
	a.player.Location = snap.zone(b.DepartmentID)
	if err := c.LeaveBridge(c.Caller()); err != nil {
		c.Logger().Warn("voicemail could not take the caller out of the bridge", "err", err)
	}
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	ext := ""
	if b.ExtensionID != nil {
		ext = idText(*b.ExtensionID)
	}
	c.StartSegment(SegmentKind, ext)
	rec := c.Record()
	a.info = recorded{boxID: b.ID, callID: c.ID, callerName: rec.From.Name, at: c.Now(),
		noTranscript: rec.Emergency || c.HelpLine() || c.MayBeCallBack()}
	line := c.LineCaller()
	switch {
	case !line.Original:
		// Someone was transferred in: the message is theirs, not of
		// whoever started the call (P147)
		a.info.callerName, a.info.callerNumber = line.Name, strings.TrimSpace(line.Number)
		if id, ok := parseID(line.ExtensionID); ok {
			a.info.callerExt = &id
		}
	case rec.From.ExtensionID != "":
		a.info.callerNumber = rec.From.Extension
		if id, ok := parseID(rec.From.ExtensionID); ok {
			a.info.callerExt = &id
		}
	default:
		a.info.callerNumber = callerNumberOf(rec.From.Number, rec.Anonymous)
	}
	if rec.Anonymous && line.Original {
		a.info.callerName = ""
	}
	db := a.s.o.DB
	var full bool
	greetings := map[string]string{}
	a.s.background(c, 5*time.Second, func(ctx context.Context) error {
		var err error
		if full, err = a.s.full(ctx, db, b, a.set, 0); err != nil {
			return err
		}
		if !full {
			if full, err = a.s.noRoom(ctx, 0); err != nil {
				return err
			}
		}
		// Those on a drive that is away do not play: the standard one does
		away, err := a.s.GreetingsAway(ctx)
		if err != nil {
			return err
		}
		list, err := Greetings(ctx, db, b.ID)
		for _, g := range list {
			if !away && !isWaitingGreeting(g.folder) {
				greetings[g.Kind] = g.folder
			}
		}
		return err
	}, func(c *engine.Call, err error) {
		if err != nil {
			c.Logger().Warn("voicemail could not read the box", "box", b.ID, "err", err)
		}
		a.greetings = greetings
		if full {
			a.state = leaveDone
			c.EndSegment("box_full")
			a.say(c, func(c *engine.Call) { c.End(OutcomeVoicemail, engine.EndedBySystem, asterisk.CauseNormal) },
				say("voicemail.mailbox_full"), say("general.goodbye"))
			return
		}
		a.greet(c)
	})
}

// greetingMedia is what the caller hears before the tone.
func (a *leave) greetingMedia() []any {
	ref := func(kind string) clip {
		if f, ok := a.greetings[kind]; ok {
			return clip(a.s.soundRef(f + "/sound.wav"))
		}
		return ""
	}
	b := a.box
	switch {
	case b.TemporaryGreeting && a.greetings[GreetingTemporary] != "" && (b.TemporaryUntil == nil || a.s.Now().Before(b.TemporaryUntil.Time)):
		return []any{ref(GreetingTemporary)}
	case a.reason == ReasonBusy && a.greetings[GreetingBusy] != "":
		return []any{ref(GreetingBusy)}
	case a.greetings[GreetingUnavailable] != "":
		return []any{ref(GreetingUnavailable)}
	case a.greetings[GreetingName] != "":
		return []any{sayWith("voicemail.greeting_name", map[string]prompts.Value{"name": prompts.Media(string(ref(GreetingName)))})}
	case a.reason == ReasonBusy:
		return []any{say("voicemail.greeting_busy")}
	case b.Kind == BoxExtension && b.Number != "":
		return []any{sayWith("voicemail.greeting_extension", map[string]prompts.Value{"extension": prompts.Digits(b.Number)})}
	}
	return []any{say("voicemail.greeting_unavailable")}
}

func (a *leave) greet(c *engine.Call) {
	a.state = leaveGreeting
	parts := append(a.greetingMedia(), say("tone.beep"))
	a.say(c, a.record, parts...)
}

// record starts the recording after the tone.
func (a *leave) record(c *engine.Call) {
	if a.rec == "" {
		a.n++
		a.rec = fmt.Sprintf("neopbx-vm-%s-%d", c.ID, a.n)
	}
	a.info.name = a.rec
	err := c.StartRecording(c.Caller(), asterisk.RecordRequest{
		Name: a.rec, Format: RecordFormat, IfExists: "overwrite", TerminateOn: "#",
		MaxDuration: time.Duration(a.set.MaxMessageSeconds) * time.Second,
		MaxSilence:  time.Duration(a.set.SilenceSeconds) * time.Second,
	})
	if err != nil {
		c.Logger().Warn("voicemail could not record", "err", err)
		a.state = leaveDone
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.state = leaveRecording
}

func (a *leave) review(c *engine.Call) {
	a.state = leaveReview
	a.ask(c, 1, false, reviewWait, a.chosen, sayWith("voicemail.after_recording", map[string]prompts.Value{
		"key_send": key(keySend), "key_listen": key(keyListen), "key_again": key(keyAgain)}))
}

func (a *leave) chosen(c *engine.Call, digit string) {
	switch digit {
	case keyListen:
		a.say(c, a.review, clip("recording:"+a.rec))
	case keyAgain:
		a.say(c, a.record, say("tone.beep"))
	default:
		// The send key, or nothing within the time.
		a.send(c)
	}
}

// send saves the message and says goodbye.
func (a *leave) send(c *engine.Call) {
	a.state = leaveDone
	a.s.save(a.info)
	c.EndSegment("message")
	a.say(c, func(c *engine.Call) { c.End(OutcomeVoicemail, engine.EndedBySystem, asterisk.CauseNormal) }, say("voicemail.message_sent"))
}

func (a *leave) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg != nil && leg == c.Caller() && leg.Gone {
		// The caller hung up: voicemail took the call.
		c.End(OutcomeVoicemail, engine.EndedByCaller, asterisk.CauseNormal)
		return
	}
	switch e := ev.(type) {
	case asterisk.RecordingFinished:
		if e.Recording.Name == a.rec && a.state == leaveRecording {
			a.review(c)
		}
		return
	case asterisk.RecordingFailed:
		if e.Recording.Name == a.rec && a.state == leaveRecording {
			c.Logger().Warn("voicemail recording failed", "cause", e.Recording.Cause)
			a.state = leaveDone
			c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		}
		return
	case asterisk.ChannelDTMF:
		if leg == c.Caller() && a.state == leaveGreeting {
			switch e.Digit {
			case keySkipGreeting:
				a.say(c, a.record, say("tone.beep"))
				return
			case keyOperator:
				if a.operator(c) {
					return
				}
			}
		}
	}
	a.event(c, leg, ev)
}

// operator sends the caller to the box's operator, when it has one.
func (a *leave) operator(c *engine.Call) bool {
	op := a.box.Operator
	a.s.mu.Lock()
	dests := a.s.dests
	a.s.mu.Unlock()
	if op.IsZero() || dests == nil {
		return false
	}
	ref := engine.Ref{Kind: engine.DestinationKind(op.Kind), ID: op.ID}
	dept := ""
	if a.box.DepartmentID != 0 {
		dept = strconv.FormatInt(a.box.DepartmentID, 10)
	}
	if !c.MayReachFrom(dept, ref) {
		// The operator lies in another company than the box (#1783)
		c.Logger().Warn("voicemail operator lies in another company", "kind", op.Kind, "id", op.ID)
		return false
	}
	app, err := dests.Application(c, engine.Ref{Kind: engine.DestinationKind(op.Kind), ID: op.ID})
	if err != nil || app == nil {
		c.Logger().Warn("voicemail operator does not resolve", "kind", op.Kind, "id", op.ID, "err", err)
		return false
	}
	a.stop(c)
	a.state = leaveDone
	c.EndSegment("operator")
	c.Trace(engine.TraceDestination, engine.Ref{Kind: engine.DestinationKind(op.Kind), ID: op.ID}, "")
	c.Enter(app)
	return true
}

func (a *leave) Timer(c *engine.Call, name string) { a.timer(c, name) }

// Leave keeps a message the caller spoke: a hang-up while recording or
// while choosing what to do with it sends it. A call that turned into a
// fax keeps nothing: the message holds the fax machine's tones, so it is
// discarded with its file, and no mail, push or count follows
// (docs/fax.md).
func (a *leave) Leave(c *engine.Call) {
	a.stop(c)
	switch a.state {
	case leaveRecording, leaveReview:
		a.state = leaveDone
		if c.FaxCall() {
			c.EndSegment("fax")
			c.DiscardRecording(a.rec)
			return
		}
		c.EndSegment("message")
		a.s.save(a.info)
	}
}

// ForAPerson implements engine.ForAPerson: a caller who hears the
// greeting or leaves a message calls for the box's person, so a call
// fax detection takes from here and that brings no page is a missed call,
// of the box's extension for a box of one (#1522); a shared box names
// nobody.
func (a *leave) ForAPerson() (bool, string) {
	if a.state != leaveGreeting && a.state != leaveRecording && a.state != leaveReview {
		return false, ""
	}
	if a.box.Kind == BoxExtension && a.box.ExtensionID != nil {
		return true, strconv.FormatInt(*a.box.ExtensionID, 10)
	}
	return true, ""
}
