package ivr

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Dial by name (ActionDialByName, IVR-07): the caller spells a first or a
// last name on the keypad, each letter by the key it is on (E.164.1 puts
// ABC on 2). From MinNameKeys keys on, one person who fits is called;
// several are read out, each by the name they recorded for their voicemail
// or, without one, by their extension number. The caller reaches the people
// the menu's direct dialling reaches, without the ones hidden in the
// phonebook, and always an extension by its id: what they spell is never
// dialled as a number.

// MinNameKeys is how many keys a caller presses before anybody is looked
// for.
const MinNameKeys = 3

// MaxNameSearches is how many names a caller looks for in one call, over
// every menu of it. A caller who goes on is one who made too many wrong
// choices: nobody walks through the staff in a single call.
const MaxNameSearches = 10

// valueNameSearches counts them on the call.
const valueNameSearches = "ivr.name_searches"

// nameDay is how long a caller's searches count against
// Resolver.NameSearchesPerDay, from the first of them on.
const nameDay = 24 * time.Hour

// nameCounts are the searches of each outside caller across their calls. A
// restarted server counts anew.
type nameCounts struct {
	mu      sync.Mutex
	callers map[string]nameCount
}

type nameCount struct {
	since time.Time
	n     int
}

// take counts a search of a caller and reports whether it is within limit.
func (l *nameCounts) take(caller string, limit int, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	c, ok := l.callers[caller]
	if !ok || now.Sub(c.since) >= nameDay {
		maps.DeleteFunc(l.callers, func(_ string, c nameCount) bool { return now.Sub(c.since) >= nameDay })
		c = nameCount{since: now}
	}
	if c.n >= limit {
		return false
	}
	c.n++
	if l.callers == nil {
		l.callers = map[string]nameCount{}
	}
	l.callers[caller] = c
	return true
}

// maySearch counts a search against the caller's number and reports whether
// they may look for one more name today. Callers who hide their number are
// one caller per line; callers of the phone system itself have no limit.
func (r *Resolver) maySearch(c *engine.Call) bool {
	line := c.Caller().Trunk
	if line == "" || r.NameSearchesPerDay == nil {
		return true
	}
	limit := r.NameSearchesPerDay()
	if limit <= 0 {
		return true
	}
	caller := "line " + line
	if rec := c.Record(); !rec.Anonymous && rec.From.Number != "" {
		caller = rec.From.Number
	}
	return r.names.take(caller, limit, c.Now())
}

// The keys while people are read out, and the key that leads back to the
// menu.
const (
	keyConnect = "1"
	keyNext    = "2"
	keyMenu    = "*"
)

// ResultByName is the result of a menu whose caller found a person by name.
const ResultByName = "dial_by_name"

// The states of dial by name within a menu.
type nameState int

const (
	nameOff      nameState = iota // the menu itself
	nameSpelling                  // the caller spells
	nameChoosing                  // people are read out
)

// letterKeys are the keys of the letters A to Z.
const letterKeys = "22233344455566677778889999"

// letters that do not come apart into a letter of the keypad and a mark.
var spelled = map[rune]string{'ß': "ss", 'ø': "o", 'æ': "ae", 'œ': "oe", 'ł': "l", 'đ': "d", 'ð': "d", 'þ': "th", 'ı': "i"}

// umlauts as people also spell them.
var umlauts = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "å", "aa")

// keysOf is a word as the keys of its letters; a character the keypad has
// no letter for is left out.
func keysOf(word string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(word) {
		s, ok := spelled[r]
		if !ok {
			s = string(r)
		}
		for _, l := range s {
			if l >= 'a' && l <= 'z' {
				b.WriteByte(letterKeys[l-'a'])
			}
		}
	}
	return b.String()
}

// nameKeys are the key sequences a person's name can be spelled by: from
// each of its words on to the end ("Anna Berg" by ANNABERG and BERG), with
// umlauts as the plain letter and as two ("Müller" by MULLER and MUELLER).
func nameKeys(name string) []string {
	var out []string
	lower := norm.NFC.String(strings.ToLower(name))
	for _, form := range []string{lower, umlauts.Replace(lower)} {
		words := strings.FieldsFunc(form, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) && r != '\'' })
		rest := ""
		for i := len(words) - 1; i >= 0; i-- {
			rest = keysOf(words[i]) + rest
			if rest != "" && !slices.Contains(out, rest) {
				out = append(out, rest)
			}
		}
	}
	return out
}

// people are the extensions the menu's callers find by name.
type people []person

type person struct {
	ext  engine.Extension
	keys []string
}

// match lists who fits what the caller spelled, by name.
func (p people) match(digits string) []engine.Extension {
	var out []engine.Extension
	for _, x := range p {
		if slices.ContainsFunc(x.keys, func(k string) bool { return strings.HasPrefix(k, digits) }) {
			out = append(out, x.ext)
		}
	}
	slices.SortStableFunc(out, func(a, b engine.Extension) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Number, b.Number)
	})
	return out
}

// spell asks for a name and collects its keys.
func (a *menuApp) spell(c *engine.Call) {
	a.byName, a.digits, a.found, a.again = nameSpelling, "", nil, false
	if a.say(c, []Item{{Prompt: "directory.instructions"}}) {
		a.state = stateGreeting
		return
	}
	a.wait(c)
}

// nameKey takes a key of a caller who spells or chooses.
func (a *menuApp) nameKey(c *engine.Call, k string) {
	c.Cancel("input")
	c.Cancel("digit")
	if k == keyMenu {
		a.byName = nameOff
		a.greet(c)
		return
	}
	if a.byName == nameChoosing {
		switch k {
		case keyConnect:
			a.connect(c, a.found[a.at])
		case keyNext:
			a.at = (a.at + 1) % len(a.found)
			a.offer(c)
		default:
			a.offer(c)
		}
		return
	}
	if k == "#" {
		a.lookUp(c, true)
		return
	}
	a.digits += k
	a.lookUp(c, false)
}

// lookUp looks for who fits the keys so far: one is called, none is told
// so, and several are read out once the caller stops spelling (done).
func (a *menuApp) lookUp(c *engine.Call, done bool) {
	if len(a.digits) < MinNameKeys && !done {
		c.After("digit", time.Duration(a.m.TimeoutSeconds)*time.Second)
		return
	}
	var found []engine.Extension
	if len(a.digits) >= MinNameKeys {
		found = a.people.match(a.digits)
	}
	if len(found) > 1 && !done {
		c.After("digit", a.digitTimeout())
		return
	}
	searches, _ := strconv.Atoi(c.StringValue(valueNameSearches))
	searches++
	c.SetValue(valueNameSearches, strconv.Itoa(searches))
	switch {
	case searches > MaxNameSearches || !a.r.maySearch(c):
		a.tooMany(c)
	case len(found) == 1:
		a.connect(c, found[0])
	case len(found) == 0:
		a.entries = append(a.entries, a.digits)
		a.digits = ""
		a.invalid++
		if a.invalid >= a.m.MaxInvalid {
			a.tooMany(c)
			return
		}
		a.again = true
		a.notice(c, "directory.no_match", a.spell)
	default:
		a.byName, a.found, a.at = nameChoosing, found, 0
		a.noInput = 0
		a.offer(c)
	}
}

// tooMany ends dial by name as the menu ends too many wrong keys.
func (a *menuApp) tooMany(c *engine.Call) {
	a.byName = nameOff
	a.leave(c, ResultInvalid, a.m.InvalidDestination, "general.too_many_attempts")
}

// offer reads out the person at a.at and what to press.
func (a *menuApp) offer(c *engine.Call) {
	x := a.found[a.at]
	who := Item{Prompt: "directory.extension_is", Extension: x.Number}
	if a.r.RecordedName != nil {
		if media := a.r.RecordedName(x.ID); media != "" {
			who = Item{Media: media}
		}
	}
	if a.say(c, []Item{who, {Prompt: "directory.choose", KeyYes: keyConnect, KeyNext: keyNext}}) {
		a.state = stateGreeting
		return
	}
	a.wait(c)
}

// nameTimeout goes on when a caller who spells or chooses presses nothing:
// they hear it again as often as the menu repeats itself.
func (a *menuApp) nameTimeout(c *engine.Call) {
	a.noInput++
	if a.noInput > a.m.Repeats {
		a.byName = nameOff
		a.entries = append(a.entries, "")
		a.leave(c, ResultTimeout, a.m.TimeoutDestination, "general.no_choice")
		return
	}
	if a.byName == nameChoosing {
		a.offer(c)
		return
	}
	a.spell(c)
}

// connect calls the person the caller found. The journal names their
// extension, not what was spelled.
func (a *menuApp) connect(c *engine.Call, x engine.Extension) {
	a.byName = nameOff
	a.entries = append(a.entries, x.Number)
	c.CloseSegmentWith(ResultByName, strings.Join(a.entries, ","))
	c.SendToFrom(a.dept(), engine.Ref{Kind: engine.DestinationExtension, ID: x.ID})
}

// hasByName reports whether a key of the menu dials by name.
func (m Menu) hasByName() bool {
	return slices.ContainsFunc(m.Options, func(o Option) bool { return o.Action == ActionDialByName })
}
