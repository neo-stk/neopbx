package forwarding

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The features of the call forwards' dial codes: the ones that switch a
// forward on take the number after them, or alone the number it had.
const (
	FeatureForwardAll         = "forward.all"
	FeatureForwardAllOff      = "forward.all_off"
	FeatureForwardNoAnswer    = "forward.no_answer"
	FeatureForwardNoAnswerOff = "forward.no_answer_off"
	FeatureForwardBusy        = "forward.busy"
	FeatureForwardBusyOff     = "forward.busy_off"
)

var featureForward = map[string]struct {
	name string
	on   bool
}{
	FeatureForwardAll: {CaseAll, true}, FeatureForwardAllOff: {CaseAll, false},
	FeatureForwardNoAnswer: {CaseNoAnswer, true}, FeatureForwardNoAnswerOff: {CaseNoAnswer, false},
	FeatureForwardBusy: {CaseBusy, true}, FeatureForwardBusyOff: {CaseBusy, false},
}

// The tones a phone hears in place of the prompts: one each for on, off and
// refused, a second long.
const (
	ForwardOnTone      = 1400
	ForwardOffTone     = 900
	ForwardRefusedTone = 400
	forwardToneTime    = time.Second
	// forwardPromptTime ends the call when Asterisk never says that the
	// prompt is over.
	forwardPromptTime = 30 * time.Second
)

// forwardSaveTimeout bounds how long a dial code waits for the database.
const forwardSaveTimeout = 10 * time.Second

// SetForwardFunc saves a call forward for a dial code (Store.SetForwardByCode).
type SetForwardFunc func(ctx context.Context, ch ForwardChange) (ForwardInfo, error)

// RegisterForwardCodes adds the call forwards' dial codes to the engine's
// features. They act for the extension whose own phone dialled them (P147a, the
// engine refuses any other call), and the phone hears the number, or a tone
// without prompts. The number stays out of the call log, which cannot tell a
// help line's behind a code.
func RegisterForwardCodes(f *engine.DialCodes, speak engine.Speaker, set SetForwardFunc) {
	for feature, x := range featureForward {
		app := func(_ *engine.Call, fc engine.FeatureCall) engine.Application {
			return &forwardCode{fc: fc, name: x.name, on: x.on, speak: speak, set: set}
		}
		if x.on {
			f.HandlePrivate(feature, app)
		} else {
			f.Handle(feature, false, app)
		}
	}
}

type forwardCode struct {
	fc    engine.FeatureCall
	name  string
	on    bool
	speak engine.Speaker
	set   SetForwardFunc

	left     bool
	outcome  engine.Outcome
	playback asterisk.PlaybackID
}

func (a *forwardCode) Name() string { return "call_forward_code" }

func (a *forwardCode) Enter(c *engine.Call) {
	if a.fc.From.ID == "" {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseRejected)
		return
	}
	ch := ForwardChange{ExtensionID: a.fc.From.ID, Case: a.name, On: a.on, Code: a.fc.Code.Code, Device: a.fc.Device.ID, DeviceName: a.fc.Device.Name}
	number := strings.TrimRight(a.fc.Arg, "#")
	if number == a.fc.From.Number {
		// The own number: the calls stay here. Phones whose # key sends what
		// was dialled cannot dial the codes that start with it.
		ch.On, number = false, ""
	}
	if number != "" {
		routing, err := c.Routing()
		if err == nil {
			ctx, cancel := lookupContext()
			ch.Target, err = ResolveForward(ctx, c.Directory(), routing, a.fc.From, a.fc.Device, number)
			cancel()
		}
		if err != nil {
			a.refuse(c, err)
			return
		}
	}
	var f ForwardInfo
	c.Background(forwardSaveTimeout, func(ctx context.Context) error {
		var err error
		f, err = a.set(ctx, ch)
		return err
	}, func(c *engine.Call, err error) {
		switch {
		case a.left:
		case err != nil:
			a.refuse(c, err)
		case ch.On:
			a.say(c, engine.OutcomeFeature, ForwardOnTone, engine.Say{Key: "forward.on", Phones: map[string]string{"number": f.Number}})
		default:
			a.say(c, engine.OutcomeFeature, ForwardOffTone, engine.Say{Key: "forward.off"})
		}
	})
}

// refuse says why nothing changed.
func (a *forwardCode) refuse(c *engine.Call, err error) {
	c.Logger().Info("a call forward by dial code was refused", "extension", a.fc.From.ID, "case", a.name, "err", err)
	key := "error.technical"
	switch {
	case errors.Is(err, ErrForwardNumber):
		key = "error.incomplete_number"
	case errors.Is(err, ErrTargetInvalid):
		key = "error.not_in_service"
	case errors.Is(err, ErrTargetEmergency), errors.Is(err, ErrTargetHelpLine), errors.Is(err, ErrTargetBarred):
		key = "error.number_blocked"
	case errors.Is(err, ErrNobodysPhone):
		key = "error.no_permission"
	default:
		if _, ok := calling.AsProblem(err); ok {
			key = "error.no_permission"
		}
	}
	a.say(c, engine.OutcomeBlocked, ForwardRefusedTone, engine.Say{Key: key})
}

// say answers the phone, speaks or plays the tone, and ends the call.
func (a *forwardCode) say(c *engine.Call, outcome engine.Outcome, tone int, item engine.Say) {
	a.outcome = outcome
	if err := c.Answer(); err != nil {
		a.end(c)
		return
	}
	if a.speak != nil {
		if media, err := a.speak(c, item); err == nil && len(media) > 0 {
			if a.playback, err = c.Play(c.Caller(), media...); err == nil {
				c.After("done", forwardPromptTime)
				return
			}
		}
	}
	_, _ = c.Play(c.Caller(), toneMedia(float64(tone)))
	c.After("done", forwardToneTime)
}

func (a *forwardCode) end(c *engine.Call) {
	c.End(a.outcome, engine.EndedBySystem, asterisk.CauseNormal)
}

func (a *forwardCode) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg == c.Caller() && leg.Gone {
		if a.outcome == "" {
			// Hung up before the change was saved: it is saved all the same
			a.outcome = engine.OutcomeFeature
		}
		c.End(a.outcome, engine.EndedByCaller, asterisk.CauseNormal)
		return
	}
	if f, ok := ev.(asterisk.PlaybackFinished); ok && a.playback != "" && f.Playback.ID == a.playback {
		a.end(c)
	}
}

func (a *forwardCode) Timer(c *engine.Call, name string) {
	if name == "done" {
		a.end(c)
	}
}

func (a *forwardCode) Leave(*engine.Call) { a.left = true }
