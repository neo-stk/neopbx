package ivr

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Menus gives the engine a menu by id, from memory. *Store is one.
type Menus interface {
	Menu(ctx context.Context, id int64) (Menu, error)
}

// Resolver is the engine's resolver of the kind "ivr_menu". Register it
// with engine.Destinations.Register(ivr.Kind, resolver).
type Resolver struct {
	Menus   Menus
	Speaker Speaker
	// Recordings are the uploaded greetings; nil plays none.
	Recordings *Recordings
	// Extensions lists the extensions callers may dial during a menu
	// (DirectDial); nil lets them dial none.
	Extensions func(ctx context.Context) ([]engine.Extension, error)
	// Hidden lists the ids of the extensions an admin hid in the
	// phonebook: nobody finds them by name. A menu that cannot read them
	// finds nobody.
	Hidden func(ctx context.Context) (map[string]bool, error)
	// RecordedName is the media of the name a person recorded for their
	// voicemail, "" for none; nil says extension numbers.
	RecordedName func(extensionID string) string
	// HolidayPrompt is what a schedule's holiday plays at a moment, ""
	// for nothing (schedules.Store.HolidayPrompt).
	HolidayPrompt func(ctx context.Context, schedule string, at time.Time) string
	// DefaultLanguage is the language of a menu that names none and of
	// its department; "" is English.
	DefaultLanguage func(departmentID int64) string
	// DigitTimeout is how long the menu waits for the next digit of an
	// extension number; zero means three seconds.
	DigitTimeout time.Duration
	// NameSearchesPerDay is how many names an outside caller looks for in 24
	// hours, over every call and menu; nil and 0 set no limit.
	NameSearchesPerDay func() int

	names nameCounts
}

// The journal segment of a menu and its results.
const (
	SegmentIVR = "ivr"

	ResultKey        = "key"
	ResultDirectDial = "direct_dial"
	ResultTimeout    = "timeout"
	ResultInvalid    = "invalid"
	ResultLanguage   = "language"
	ResultBack       = "back"
	ResultEndCall    = "end_call"
	ResultLoopLimit  = "loop_limit"
	ResultHours      = "office_hours"
)

// The values the menus keep with a call.
const (
	valueVisits = "ivr.visits"
	valuePath   = "ivr.path"
)

// Resolve makes the application of a menu.
func (r *Resolver) Resolve(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	id, err := strconv.ParseInt(ref.ID, 10, 64)
	if err != nil {
		return nil, ErrNotFound
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, err := r.Menus.Menu(ctx, id)
	if err != nil && !errors.Is(err, ErrNotFound) && c != nil && c.TakingOver() {
		// The menus cannot be read now: the takeover waits (#2016)
		return nil, engine.ErrNotReady
	}
	if err != nil {
		return nil, err
	}
	app := &menuApp{r: r, m: m, ref: engine.Ref{Kind: Kind, ID: ref.ID}}
	if byName := m.hasByName(); (m.DirectDial || byName) && r.Extensions != nil {
		users, err := r.Extensions(ctx)
		if err == nil {
			hidden, known := map[string]bool{}, false
			if byName && r.Hidden != nil {
				var herr error
				hidden, herr = r.Hidden(ctx)
				if known = herr == nil; !known && c != nil {
					c.Logger().Warn("who is hidden in the phonebook does not read; nobody is found by name", "menu", m.ID, "err", herr)
				}
			}
			// In multi-company mode callers reach the menu's own company
			// only, and a caller who came over a bridge only what the
			// bridge reaches (#2529)
			multi := false
			var routing *engine.Routing
			if c != nil {
				if rt, err := c.Routing(); err == nil && rt != nil {
					routing, multi = rt, rt.MultiCompany
				}
			}
			dept := strconv.FormatInt(m.DepartmentID, 10)
			app.extensions = map[string]engine.Extension{}
			for _, u := range users {
				if (!multi || u.DepartmentID == dept) && (c == nil || c.BridgeReaches(routing, u.Number, u.DepartmentID)) {
					if m.DirectDial {
						app.extensions[u.Number] = u
					}
					if known && !hidden[u.ID] {
						if keys := nameKeys(u.Name); len(keys) > 0 {
							app.people = append(app.people, person{ext: u, keys: keys})
						}
					}
				}
			}
		}
	}
	return app, nil
}

// The states of a menu.
type menuState int

const (
	stateGreeting menuState = iota // the greeting plays; a key stops it
	stateWaiting                   // waiting for a key
	stateNotice                    // a short notice plays, then next runs
)

// menuApp is one call in one menu.
type menuApp struct {
	r          *Resolver
	m          Menu
	ref        engine.Ref
	extensions map[string]engine.Extension

	languages []string
	state     menuState
	playback  asterisk.PlaybackID
	digits    string
	entries   []string // what the caller entered in this menu, for the journal
	noInput   int
	invalid   int
	next      func(c *engine.Call)
	// again: the notice that plays leads back to the greeting (a wrong
	// key), so a restart during it hands the caller over (#2016).
	again bool
	// holiday: the announcement of a holiday plays, and the call then goes
	// where the office hours send it; a restart starts it again.
	holiday bool
	// Dial by name (byname.go): who can be found, and who fits what the
	// caller spelled, with the one read out now.
	people people
	byName nameState
	found  []engine.Extension
	at     int
	// call is the call in the menu, for its takeover snapshot.
	call *engine.Call
}

func (a *menuApp) Name() string { return "ivr_menu" }

func (a *menuApp) Enter(c *engine.Call) {
	a.call = c
	visits, _ := strconv.Atoi(c.StringValue(valueVisits))
	visits++
	c.SetValue(valueVisits, strconv.Itoa(visits))
	if visits > MaxVisits {
		c.OpenSegment(SegmentIVR, a.ref)
		c.CloseSegmentWith(ResultLoopLimit, "")
		c.End(engine.OutcomeNoRoute, engine.EndedBySystem, asterisk.CauseNormal)
		return
	}
	// The menu's office hours come first: outside them the call goes
	// where they say without a greeting.
	state, other := c.Hours(a.m.OfficeHours.Engine())
	if state == engine.HoursHoliday && a.playHoliday(c, other) {
		return
	}
	a.afterHours(c, other)
}

// hearsHoliday reports whether a holiday's announcement is for the caller:
// not for a colleague, and not for a call that may be the emergency service
// calling back, which nothing holds up.
func hearsHoliday(c *engine.Call) bool { return c.CallerExtensionID() == "" && !c.MayBeCallBack() }

// playHoliday plays the holiday's announcement, if it has one, before the
// call goes on to other; false when nothing plays.
func (a *menuApp) playHoliday(c *engine.Call, other engine.Ref) bool {
	if a.r.HolidayPrompt == nil || !hearsHoliday(c) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	prompt := a.r.HolidayPrompt(ctx, a.m.ScheduleID, c.Now())
	if prompt == "" {
		return false
	}
	if err := c.AnswerAsService(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return true
	}
	a.languages = a.chooseLanguages(c)
	a.holiday = true
	a.notice(c, prompt, func(c *engine.Call) {
		a.holiday = false
		a.afterHours(c, other)
	})
	return true
}

// afterHours goes on after the office hours: to the destination they name,
// or into the menu.
func (a *menuApp) afterHours(c *engine.Call, other engine.Ref) {
	if !other.IsZero() {
		c.SendToFrom(a.dept(), other)
		return
	}
	if err := c.AnswerAsService(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.push(c)
	a.languages = a.chooseLanguages(c)
	c.OpenSegment(SegmentIVR, a.ref)
	a.greet(c)
}

// push puts the menu on the call's path, for "back".
func (a *menuApp) push(c *engine.Call) {
	path := strings.Split(c.StringValue(valuePath), ",")
	if path[0] == "" {
		path = nil
	}
	if len(path) > 0 && path[len(path)-1] == a.ref.ID {
		return
	}
	if len(path) >= MaxVisits {
		path = path[1:]
	}
	c.SetValue(valuePath, strings.Join(append(path, a.ref.ID), ","))
}

// chooseLanguages orders the languages prompts play in: the call's (a key
// or a rule of an earlier menu chose it), a rule of this menu by the
// caller's number, the menu's, the department's, English.
func (a *menuApp) chooseLanguages(c *engine.Call) []string {
	call := c.StringValue(engine.ValueLanguage)
	if call == "" {
		if caller := c.CallerNumber(); caller != "" {
			// A rule's caller pattern reads in any form, as a block's does
			var plan *numbering.Plan
			if routing, err := c.Routing(); err == nil && routing != nil {
				plan = routing.Plan
			}
			for _, rule := range a.m.LanguageRules {
				if plan.MatchAnyForm(rule.CallerPattern, caller) {
					call = rule.Language
					c.SetValue(engine.ValueLanguage, call)
					break
				}
			}
		}
	}
	dept := ""
	if a.r.DefaultLanguage != nil {
		dept = a.r.DefaultLanguage(a.m.DepartmentID)
	}
	var out []string
	seen := map[string]bool{}
	for _, l := range []string{call, a.m.Language, dept, "en"} {
		if i := strings.IndexAny(l, "-_"); i > 0 {
			l = l[:i]
		}
		if l != "" && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

// greeting is the greeting of the call's first language, else the
// menu's default one.
func (a *menuApp) greeting() (Greeting, bool) {
	for _, l := range a.languages {
		for _, g := range a.m.Greetings {
			if g.Language == l {
				return g, true
			}
		}
	}
	for _, g := range a.m.Greetings {
		if g.Language == "" {
			return g, true
		}
	}
	return Greeting{}, false
}

// greetingItems is what the greeting says.
func (a *menuApp) greetingItems() []Item {
	g, ok := a.greeting()
	if !ok {
		return nil
	}
	if g.HasRecording && a.r.Recordings != nil {
		return []Item{{Media: a.r.Recordings.Media(a.m.ID, g.Language)}}
	}
	var items []Item
	if g.Prompt != "" {
		items = append(items, Item{Prompt: g.Prompt})
	}
	for _, o := range a.m.Options {
		if o.Prompt != "" {
			items = append(items, Item{Prompt: o.Prompt, Key: o.Key})
		}
	}
	if a.m.DirectDial {
		items = append(items, Item{Prompt: "ivr.dial_extension"})
	}
	return items
}

// say plays items to the caller; ok is false when there was nothing to
// play.
func (a *menuApp) say(c *engine.Call, items []Item) bool {
	if len(items) == 0 || a.r.Speaker == nil {
		return false
	}
	set, _ := strconv.ParseInt(a.m.PromptSetID, 10, 64)
	items = slices.Clone(items)
	for i := range items {
		items[i].Set, items[i].Department, items[i].Company = set, a.dept(), c.CompanyOf(a.dept())
	}
	media, err := a.r.Speaker.Media(a.languages, items)
	if err != nil {
		c.Logger().Warn("the menu's prompts do not resolve", "menu", a.m.ID, "err", err)
		return false
	}
	if len(media) == 0 {
		return false
	}
	id, err := c.Play(c.Caller(), media...)
	if err != nil {
		c.Logger().Warn("the menu's greeting did not play", "menu", a.m.ID, "err", err)
		return false
	}
	a.playback = id
	return true
}

// greet plays the greeting, or waits for a key when there is none.
func (a *menuApp) greet(c *engine.Call) {
	a.digits, a.again = "", false
	if a.say(c, a.greetingItems()) {
		a.state = stateGreeting
		return
	}
	a.wait(c)
}

func (a *menuApp) wait(c *engine.Call) {
	a.state, a.playback = stateWaiting, ""
	c.After("input", time.Duration(a.m.TimeoutSeconds)*time.Second)
}

// notice plays a short prompt, then runs next; without media next runs
// at once.
func (a *menuApp) notice(c *engine.Call, prompt string, next func(c *engine.Call)) {
	c.Cancel("input")
	c.Cancel("digit")
	if a.say(c, []Item{{Prompt: prompt}}) {
		a.state, a.next = stateNotice, next
		return
	}
	next(c)
}

func (a *menuApp) stopPlayback(c *engine.Call) {
	if a.playback == "" {
		return
	}
	id := a.playback
	a.playback = ""
	_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
}

func (a *menuApp) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	// Where the caller is in the menu holds across a restart (#2016)
	defer c.SnapshotChanged()
	switch ev := ev.(type) {
	case asterisk.PlaybackFinished:
		if ev.Playback.ID != a.playback {
			return
		}
		a.playback = ""
		switch a.state {
		case stateGreeting:
			a.wait(c)
		case stateNotice:
			next := a.next
			a.next = nil
			if next != nil {
				next(c)
			}
		}
	case asterisk.ChannelDTMF:
		if leg != c.Caller() || a.state == stateNotice {
			return
		}
		if a.state == stateGreeting {
			a.stopPlayback(c)
			a.state = stateWaiting
		}
		if a.byName != nameOff {
			a.nameKey(c, ev.Digit)
			return
		}
		a.key(c, ev.Digit)
	}
}

func (a *menuApp) Timer(c *engine.Call, name string) {
	defer c.SnapshotChanged()
	switch name {
	case "input":
		if a.byName != nameOff {
			a.nameTimeout(c)
			return
		}
		a.noInput++
		if a.noInput > a.m.Repeats {
			a.entries = append(a.entries, "")
			a.leave(c, ResultTimeout, a.m.TimeoutDestination, "general.no_choice")
			return
		}
		a.greet(c)
	case "digit":
		if a.byName != nameOff {
			a.lookUp(c, true)
			return
		}
		a.finish(c)
	}
}

func (a *menuApp) Leave(c *engine.Call) {
	a.stopPlayback(c)
}

// key takes one key the caller pressed.
func (a *menuApp) key(c *engine.Call, k string) {
	c.Cancel("input")
	c.Cancel("digit")
	if k == "#" && a.digits != "" {
		a.finish(c)
		return
	}
	a.digits += k
	option, isOption := a.option(a.digits)
	_, isNumber := a.extensions[a.digits]
	longer := false
	if a.m.DirectDial {
		for n := range a.extensions {
			if len(n) > len(a.digits) && strings.HasPrefix(n, a.digits) {
				longer = true
				break
			}
		}
	}
	switch {
	case longer:
		// More digits may follow: wait for them, then decide.
		c.After("digit", a.digitTimeout())
	case isOption:
		a.choose(c, option)
	case isNumber:
		a.dial(c, a.digits)
	default:
		a.wrong(c)
	}
}

func (a *menuApp) digitTimeout() time.Duration {
	if a.r.DigitTimeout > 0 {
		return a.r.DigitTimeout
	}
	return 3 * time.Second
}

// finish decides on the digits entered so far.
func (a *menuApp) finish(c *engine.Call) {
	if o, ok := a.option(a.digits); ok {
		a.choose(c, o)
		return
	}
	if _, ok := a.extensions[a.digits]; ok {
		a.dial(c, a.digits)
		return
	}
	a.wrong(c)
}

func (a *menuApp) option(digits string) (Option, bool) {
	for _, o := range a.m.Options {
		if o.Key == digits {
			return o, true
		}
	}
	return Option{}, false
}

// wrong counts a wrong entry: the caller hears so and the menu again,
// until the menu takes no more.
func (a *menuApp) wrong(c *engine.Call) {
	a.entries = append(a.entries, a.digits)
	a.digits = ""
	a.invalid++
	if a.invalid >= a.m.MaxInvalid {
		a.leave(c, ResultInvalid, a.m.InvalidDestination, "general.too_many_attempts")
		return
	}
	a.again = true
	a.notice(c, "general.invalid_choice", a.greet)
}

// leave ends the menu after no key or wrong keys: to the destination, or
// a goodbye and the end of the call.
func (a *menuApp) leave(c *engine.Call, result string, dest *calling.Destination, goodbye string) {
	c.CloseSegmentWith(result, strings.Join(a.entries, ","))
	if ref := refOf(dest); !ref.IsZero() {
		c.SendToFrom(a.dept(), ref)
		return
	}
	a.notice(c, goodbye, func(c *engine.Call) {
		c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
	})
}

// dept is the menu's department: every destination the menu sends a call
// to lies in its company, also for a call without one of its own.
func (a *menuApp) dept() string {
	if a.m.DepartmentID == 0 {
		return ""
	}
	return strconv.FormatInt(a.m.DepartmentID, 10)
}

func refOf(d *calling.Destination) engine.Ref {
	if d == nil {
		return engine.Ref{}
	}
	return engine.Ref{Kind: engine.DestinationKind(d.Kind), ID: d.ID}
}

// choose carries out an option.
func (a *menuApp) choose(c *engine.Call, o Option) {
	a.entries = append(a.entries, o.Key)
	a.digits = ""
	detail := strings.Join(a.entries, ",")
	switch o.Action {
	case ActionDestination:
		c.CloseSegmentWith(ResultKey, detail)
		c.SendToFrom(a.dept(), refOf(o.Destination))
	case ActionRepeat:
		a.noInput, a.invalid = 0, 0
		a.greet(c)
	case ActionDialByName:
		a.noInput, a.invalid = 0, 0
		a.spell(c)
	case ActionEndCall:
		c.CloseSegmentWith(ResultEndCall, detail)
		a.notice(c, "general.goodbye", func(c *engine.Call) {
			c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
		})
	case ActionLanguage:
		c.SetValue(engine.ValueLanguage, o.Language)
		c.CloseSegmentWith(ResultLanguage, detail)
		if o.Destination != nil {
			c.SendToFrom(a.dept(), refOf(o.Destination))
			return
		}
		c.SendToFrom(a.dept(), a.ref)
	case ActionBack:
		c.CloseSegmentWith(ResultBack, detail)
		path := strings.Split(c.StringValue(valuePath), ",")
		if len(path) >= 2 {
			prev := path[len(path)-2]
			c.SetValue(valuePath, strings.Join(path[:len(path)-1], ","))
			c.SendToFrom(a.dept(), engine.Ref{Kind: Kind, ID: prev})
			return
		}
		// The first menu of the call has none to go back to: play it
		// again.
		c.OpenSegment(SegmentIVR, a.ref)
		a.entries = nil
		a.greet(c)
	}
}

// dial sends the call to an extension the caller dialled.
func (a *menuApp) dial(c *engine.Call, number string) {
	u := a.extensions[number]
	a.entries = append(a.entries, number)
	a.digits = ""
	c.CloseSegmentWith(ResultDirectDial, strings.Join(a.entries, ","))
	c.SendToFrom(a.dept(), engine.Ref{Kind: engine.DestinationExtension, ID: u.ID})
}
