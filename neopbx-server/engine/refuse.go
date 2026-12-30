package engine

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// The prompts the engine plays to a caller before it refuses a call, keys
// of the prompt catalogue (docs/prompts.md).
const (
	// PromptNoRoute: no outbound rule takes the number, or no trunk of it
	// may be used.
	PromptNoRoute = "error.call_failed"
	// PromptBarred: the extension may not call such numbers, or the
	// number is blocked or lies in a refused range.
	PromptBarred = "error.number_blocked"
	// PromptUnknown: the number is no internal number and no phone
	// number.
	PromptUnknown = "error.not_in_service"
	// PromptEmergencyNoRoute: an emergency call that no trunk took.
	PromptEmergencyNoRoute = "emergency.no_route"
)

// Announcements resolves a prompt of the catalogue to the media a call's
// caller hears, in the call's language. The engine calls it from its
// loop, so it must answer from memory. Nil media plays nothing.
type Announcements interface {
	Media(c *Call, prompt string) []string
}

// AnnouncementsFunc is Announcements as a function.
type AnnouncementsFunc func(c *Call, prompt string) []string

// Media calls f.
func (f AnnouncementsFunc) Media(c *Call, prompt string) []string { return f(c, prompt) }

// refusalLimit is the longest a refusal plays before the call ends anyway.
const refusalLimit = 20 * time.Second

// SegmentRefusal is the journal segment of a refusal's announcement; its
// result is the prompt's key.
const SegmentRefusal = "refusal"

// Refuse ends a call from a device that the engine refuses, after it told
// the caller why: the phone gets early media (183 with audio) and hears
// the prompt, then the call ends with the outcome and the cause, which
// the phone shows as before (#276). Without Config.Announcements, for a
// call from a trunk, or when the prompt does not resolve, it ends at once.
func (c *Call) Refuse(outcome Outcome, cause asterisk.Cause, prompt string) {
	a := c.e.cfg.Announcements
	if a == nil || prompt == "" || c.caller == nil || c.caller.Device.ID == "" || c.caller.Gone || c.caller.State == LegUp {
		c.End(outcome, EndedBySystem, cause)
		return
	}
	media := a.Media(c, prompt)
	if len(media) == 0 {
		c.End(outcome, EndedBySystem, cause)
		return
	}
	c.Enter(&refusal{outcome: outcome, cause: cause, prompt: prompt, media: media})
}

// PromptNotFromThisCall: a call that someone else put where it is (a
// transfer, a forward, a pick-up, a park, a call placed for the
// extension) asked for something only the extension's own call may do
// (P147a).
const PromptNotFromThisCall = "error.no_permission"

// RefuseNotFromThisCall ends a call that asked to change a person's
// settings although it was handed on (Call.DialledBy is ""): nothing
// changes, and the caller hears PromptNotFromThisCall first, also on a
// call that was answered. The outcome is blocked, the cause 21.
func (c *Call) RefuseNotFromThisCall() {
	c.refuseOnTheLine(OutcomeBlocked, asterisk.CauseRejected, PromptNotFromThisCall)
}

// NotFromThisCall is an application that runs RefuseNotFromThisCall, for
// a resolver that refuses a handed-on call.
func NotFromThisCall() Application { return notFromThisCall{} }

type notFromThisCall struct{}

func (notFromThisCall) Name() string                            { return "not_from_this_call" }
func (notFromThisCall) Enter(c *Call)                           { c.RefuseNotFromThisCall() }
func (notFromThisCall) Event(c *Call, l *Leg, e asterisk.Event) {}
func (notFromThisCall) Timer(c *Call, name string)              {}
func (notFromThisCall) Leave(c *Call)                           {}

// refuseOnTheLine is Refuse for a caller who may already talk: an answered
// caller, also one from outside, hears the prompt in the call.
func (c *Call) refuseOnTheLine(outcome Outcome, cause asterisk.Cause, prompt string) {
	a := c.e.cfg.Announcements
	if a == nil || c.caller == nil || c.caller.Gone || c.caller.State != LegUp {
		c.Refuse(outcome, cause, prompt)
		return
	}
	media := a.Media(c, prompt)
	if len(media) == 0 {
		c.End(outcome, EndedBySystem, cause)
		return
	}
	c.Enter(&refusal{outcome: outcome, cause: cause, prompt: prompt, media: media, answered: true})
}

// refusal plays a prompt as early media, or in the call to an answered
// caller, and then ends the call.
type refusal struct {
	outcome  Outcome
	cause    asterisk.Cause
	prompt   string
	media    []string
	answered bool
	playback asterisk.PlaybackID
	// again: a former server had begun it, and it plays from the start once more.
	again bool
}

// adoptRefusal is the announcement at the end of an emergency call in its snapshot: a server that
// takes the call over then plays it once more and ends the call, and does not dial anew.
type adoptRefusal struct {
	Outcome  Outcome        `json:"outcome"`
	Cause    asterisk.Cause `json:"cause"`
	Prompt   string         `json:"prompt"`
	Playback string         `json:"playback,omitempty"`
	Again    bool           `json:"again,omitempty"`
}

// refusesOn goes on with the announcement a former server had begun. It plays from the start
// once, however often servers take over: nobody knows how much of it the caller heard.
func (c *Call) refusesOn(s adoptRefusal) {
	r := &refusal{outcome: s.Outcome, cause: s.Cause, prompt: s.Prompt, again: true}
	if a := c.e.cfg.Announcements; a != nil && !s.Again && c.caller.State != LegUp {
		r.media = a.Media(c, s.Prompt)
	}
	if len(r.media) == 0 {
		c.app = r
		r.end(c)
		return
	}
	if s.Playback != "" {
		c.e.beside(func(ctx context.Context, p asterisk.Port) error {
			return p.StopPlayback(ctx, asterisk.PlaybackID(s.Playback))
		}, func(error) {})
	}
	c.Enter(r)
}

func (r *refusal) Name() string { return "refusal" }

func (r *refusal) Enter(c *Call) {
	caller := c.caller.Channel
	if !r.answered {
		if err := c.Do("send progress", func(ctx context.Context, p asterisk.Port) error { return p.Progress(ctx, caller) }); err != nil {
			r.end(c)
			return
		}
	}
	if !r.again {
		c.openSegment(SegmentRefusal, c.caller.Device.ExtensionID, c.caller.Device.ID)
	}
	c.dirty = true
	id, err := c.Play(c.caller, r.media...)
	if err != nil {
		r.end(c)
		return
	}
	r.playback = id
	c.After("refusal", refusalLimit)
}

func (r *refusal) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if f, ok := ev.(asterisk.PlaybackFinished); ok && f.Playback.ID == r.playback {
		r.end(c)
		return
	}
	// A caller who hangs up during the prompt keeps the call's outcome.
	if leg == c.caller && c.caller.Gone {
		r.end(c)
	}
}

func (r *refusal) Timer(c *Call, name string) {
	if name == "refusal" {
		r.end(c)
	}
}

func (r *refusal) Leave(c *Call) {}

func (r *refusal) end(c *Call) {
	if c.ended {
		return
	}
	c.closeSegment(r.prompt)
	c.End(r.outcome, EndedBySystem, r.cause)
}
