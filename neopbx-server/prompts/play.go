package prompts

import (
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Player is how the call engine's applications speak: it resolves prompts
// in the call's languages and prompt set and plays them as one playback.
//
//	p := prompts.Player{Library: lib, Languages: prompts.Languages(...), Set: set}
//	id, err := p.Play(c, c.Caller(), prompts.Say("queue.position",
//		map[string]prompts.Value{"position": prompts.Number(3)}))
//
// The application then waits for asterisk.PlaybackFinished with that id,
// as for any playback.
type Player struct {
	Library *Library
	// Languages in order of preference (Languages).
	Languages []string
	// Set is the prompt set whose recordings win; 0 for the one of
	// Extension, Department or the server (Sets).
	Set int64
	// Department and Extension are whose prompts play (Request).
	Department string
	Extension  string
	// Company is the department whose announcements may play
	// (Request.Company).
	Company string
	// Location is the caller's time zone for dates and times; nil is
	// UTC.
	Location *time.Location
	// Now is the clock dates are seen from; nil is time.Now.
	Now func() time.Time
}

// Media resolves items to media references without playing them.
func (p Player) Media(items ...Item) ([]string, error) {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	loc := p.Location
	if loc == nil {
		loc = time.UTC
	}
	media, _, err := p.Library.Media(Request{Items: items, Languages: p.Languages, Set: p.Set,
		Department: p.Department, Extension: p.Extension, Company: p.Company, Now: now().In(loc)})
	return media, err
}

// Play plays items to a leg of the call, or to the call's bridge when leg
// is nil, as one playback.
func (p Player) Play(c *engine.Call, leg *engine.Leg, items ...Item) (asterisk.PlaybackID, error) {
	media, err := p.Media(items...)
	if err != nil {
		return "", err
	}
	return c.Play(leg, media...)
}

// Announce is an application that answers the call, plays items to the
// caller and ends the call when the playback is over: an announcement
// such as "Kein Anschluss unter dieser Nummer". A prompt that does not
// resolve ends the call at once.
func (p Player) Announce(items ...Item) engine.Application {
	return &announce{player: p, items: items}
}

type announce struct {
	player   Player
	items    []Item
	playback asterisk.PlaybackID
}

func (a *announce) Name() string { return "announce" }

func (a *announce) Enter(c *engine.Call) {
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	id, err := a.player.Play(c, c.Caller(), a.items...)
	if err != nil {
		c.Logger().Warn("announcement did not play", "err", err)
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.playback = id
}

func (a *announce) Event(c *engine.Call, _ *engine.Leg, ev asterisk.Event) {
	if f, ok := ev.(asterisk.PlaybackFinished); ok && f.Playback.ID == a.playback {
		c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
	}
}

func (a *announce) Timer(*engine.Call, string) {}
func (a *announce) Leave(*engine.Call)         {}
