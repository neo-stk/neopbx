package ivr

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A caller in a menu stays in it across a server restart (#2016): the new
// engine gives the call back to the same menu (engine.AppTakeover) with
// what the caller did there so far. A caller who heard the greeting hears
// it again from its start, and so does one who heard that their key was
// wrong; one who waited for a key waits on. A caller who hears the menu's
// goodbye or that the tries are used up is not handed over: the call ends
// or goes on elsewhere then. The snapshot keeps what the resume needs (the
// digits of the current entry, the counts, the languages), not what the
// caller entered before.

// takeoverState is what a caller in a menu needs to go on.
type takeoverState struct {
	Greeting bool `json:"greeting,omitempty"`
	// Holiday: the holiday's announcement played. ByName: the caller was
	// dialling by name, and is asked for the name again.
	Holiday   bool     `json:"holiday,omitempty"`
	ByName    bool     `json:"by_name,omitempty"`
	Playback  string   `json:"playback,omitempty"`
	Digits    string   `json:"digits,omitempty"`
	NoInput   int      `json:"no_input,omitempty"`
	Invalid   int      `json:"invalid,omitempty"`
	Languages []string `json:"languages,omitempty"`
	// Visits, Searches, Path and Language are the call's values of the
	// menus.
	Visits   string `json:"visits,omitempty"`
	Searches string `json:"searches,omitempty"`
	Path     string `json:"path,omitempty"`
	Language string `json:"language,omitempty"`
}

// TakeoverSnapshot hands a caller who hears the greeting or waits for a
// key over a restart.
func (a *menuApp) TakeoverSnapshot() (engine.Ref, []byte, []*engine.Leg, bool) {
	c := a.call
	if c == nil || (a.state == stateNotice && !a.again && !a.holiday) {
		return engine.Ref{}, nil, nil, false
	}
	st := takeoverState{Holiday: a.holiday, ByName: a.byName != nameOff, Greeting: a.state == stateGreeting || a.state == stateNotice, Playback: string(a.playback), Digits: a.digits,
		NoInput: a.noInput, Invalid: a.invalid, Languages: a.languages,
		Visits: c.StringValue(valueVisits), Searches: c.StringValue(valueNameSearches), Path: c.StringValue(valuePath), Language: c.StringValue(engine.ValueLanguage)}
	b, err := json.Marshal(st)
	if err != nil {
		return engine.Ref{}, nil, nil, false
	}
	return a.ref, b, nil, true
}

// Resume goes on with a caller who was in this menu when the server
// restarted.
func (a *menuApp) Resume(c *engine.Call, state []byte, _ []*engine.Leg) {
	var st takeoverState
	if json.Unmarshal(state, &st) != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.call = c
	for key, v := range map[string]string{valueVisits: st.Visits, valueNameSearches: st.Searches, valuePath: st.Path, engine.ValueLanguage: st.Language} {
		if v != "" {
			c.SetValue(key, v)
		}
	}
	a.noInput, a.invalid = st.NoInput, st.Invalid
	a.languages = st.Languages
	if len(a.languages) == 0 {
		a.languages = a.chooseLanguages(c)
	}
	if c.SegmentKind() != SegmentIVR {
		c.OpenSegment(SegmentIVR, a.ref)
	}
	if st.Holiday || st.ByName {
		// What was said plays on in Asterisk, but its end would come to
		// nobody: it starts again
		a.stopOld(c, st.Playback)
		if st.Holiday {
			a.resumeHoliday(c)
			return
		}
		a.spell(c)
		return
	}
	if st.Greeting {
		// The greeting plays on in Asterisk, but its end would come to
		// nobody: it starts again
		a.stopOld(c, st.Playback)
		a.greet(c)
		return
	}
	a.digits = st.Digits
	if a.digits != "" {
		a.state = stateWaiting
		c.After("digit", a.digitTimeout())
		return
	}
	a.wait(c)
}

// stopOld stops a playback the call started before the restart.
func (a *menuApp) stopOld(c *engine.Call, playback string) {
	if id := asterisk.PlaybackID(playback); strings.HasPrefix(string(id), c.ID+"-") {
		_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
	}
}

// resumeHoliday starts the holiday's announcement again and then sends the
// call where the hours say now.
func (a *menuApp) resumeHoliday(c *engine.Call) {
	c.CloseSegmentWith(ResultHours, "")
	state, other := c.Hours(a.m.OfficeHours.Engine())
	if state == engine.HoursHoliday && a.playHoliday(c, other) {
		return
	}
	a.afterHours(c, other)
}

var _ engine.AppTakeover = (*menuApp)(nil)
