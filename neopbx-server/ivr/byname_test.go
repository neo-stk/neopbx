package ivr

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// byNameHarness has a menu whose key 1 dials by name, and Anna Berg (201),
// Bernd Berger (202) and Carl Müller (2030) to find.
func byNameHarness(t *testing.T) *harness {
	t.Helper()
	m := mainMenu()
	m.Repeats = 1
	m.Options = []Option{{Key: "1", Action: ActionDialByName}}
	h := newHarness(t, m)
	for prompt, hz := range map[string]float64{"directory.instructions": 500, "directory.no_match": 600,
		"directory.extension_is": 700, "directory.choose": 800} {
		h.speaker.Tones[prompt] = hz
	}
	h.users = []engine.Extension{
		{ID: "alice", Number: "201", Name: "Anna Berg", DepartmentID: "1"},
		{ID: "bob", Number: "202", Name: "Bernd Berger", DepartmentID: "1"},
		{ID: "carol", Number: "2030", Name: "Carl Müller", DepartmentID: "1"},
	}
	h.res.Hidden = func(context.Context) (map[string]bool, error) { return nil, nil }
	return h
}

// spell calls the menu from outside, presses 1 and then the keys.
func (h *harness) spell(keys string) {
	h.t.Helper()
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125400"}, nil)
	h.settle()
	h.trunk.SendDTMF("1")
	h.settle()
	h.trunk.SendDTMF(keys)
	h.settle()
}

func (h *harness) lastPlay() string {
	p := h.plays()
	if len(p) == 0 {
		return ""
	}
	return p[len(p)-1]
}

func TestOneNameThatFitsIsCalled(t *testing.T) {
	// MUELLER and MULLER, by the last name, and CARL
	for _, keys := range []string{"683", "685", "2275"} {
		h := byNameHarness(t)
		h.spell(keys)
		if !h.carol.Ringing() || h.alice.Ringing() || h.bob.Ringing() {
			t.Errorf("%s: carol %v, alice %v, bob %v", keys, h.carol.Ringing(), h.alice.Ringing(), h.bob.Ringing())
			continue
		}
		h.trunk.HangUp()
		h.settle()
		segs := ivrSegments(h.record("c1"))
		if len(segs) != 1 || segs[0].Result != ResultByName || segs[0].Detail != "1,2030" {
			t.Errorf("%s: segments %+v", keys, segs)
		}
		h.clean()
	}
}

func TestSeveralNamesAreReadOut(t *testing.T) {
	h := byNameHarness(t)
	h.res.RecordedName = func(id string) string {
		if id == "bob" {
			return "sound:/t/bernd"
		}
		return ""
	}
	// BER fits Berg, Bernd and Berger; the caller stops spelling
	h.spell("237")
	if h.alice.Ringing() || h.bob.Ringing() {
		t.Fatal("somebody rings although two people fit")
	}
	h.advance(3 * time.Second)
	if got := h.lastPlay(); got != "700+800" {
		t.Fatalf("Anna, who recorded no name, is read out as %s", got)
	}
	h.trunk.SendDTMF("2")
	h.settle()
	if got := h.lastPlay(); got != "bernd+800" {
		t.Fatalf("Bernd is read out as %s", got)
	}
	h.trunk.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() || h.alice.Ringing() {
		t.Fatal("1 does not call the person read out")
	}
	h.trunk.HangUp()
	h.clean()
}

func TestNobodyIsFoundWhoIsHiddenOrInAnotherCompany(t *testing.T) {
	h := byNameHarness(t)
	h.res.Hidden = func(context.Context) (map[string]bool, error) { return map[string]bool{"carol": true}, nil }
	h.spell("683")
	if h.carol.Ringing() || h.lastPlay() != "600" {
		t.Errorf("a hidden person: rings %v, says %s", h.carol.Ringing(), h.lastPlay())
	}
	h.trunk.HangUp()
	h.clean()

	h = byNameHarness(t)
	h.routing.MultiCompany = true
	h.users[2].DepartmentID = "2"
	h.spell("683")
	if h.carol.Ringing() || h.lastPlay() != "600" {
		t.Errorf("another company's person: rings %v, says %s", h.carol.Ringing(), h.lastPlay())
	}
	h.trunk.HangUp()
	h.clean()

	// Who is hidden does not read: nobody is found rather than somebody
	// hidden
	h = byNameHarness(t)
	h.res.Hidden = func(context.Context) (map[string]bool, error) { return nil, errors.New("the database does not answer") }
	h.spell("683")
	if h.carol.Ringing() || h.lastPlay() != "600" {
		t.Errorf("the hidden list does not read: rings %v, says %s", h.carol.Ringing(), h.lastPlay())
	}
	h.trunk.HangUp()
	h.clean()
}

// What a caller spells is never dialled: an emergency number, an outside
// number and an extension's number find nobody.
func TestSpelledDigitsAreNeverDialledAsANumber(t *testing.T) {
	for _, keys := range []string{"112", "110", "2030", "03023125401"} {
		h := byNameHarness(t)
		h.spell(keys)
		h.advance(3 * time.Second)
		if h.carol.Ringing() || h.alice.Ringing() || h.bob.Ringing() || len(h.trunk.Dials()) > 0 {
			t.Errorf("%s calls somebody", keys)
		}
		h.trunk.HangUp()
		h.clean()
	}
}

func TestSpellingGivesUpAfterTheMenusTries(t *testing.T) {
	h := byNameHarness(t)
	h.spell("999")
	for range 2 {
		h.advance(2 * time.Second)
		h.trunk.SendDTMF("999")
		h.settle()
	}
	if got := h.lastPlay(); got != "2200" {
		t.Errorf("after three names nobody has the caller hears %s", got)
	}
	h.advance(3 * time.Second)
	h.clean()

	// * leads back to the menu
	h = byNameHarness(t)
	h.spell("*")
	if got := h.lastPlay(); got != "1550" {
		t.Errorf("* plays %s", got)
	}
	h.trunk.HangUp()
	h.clean()
}

func TestACallerWhoSpellsIsAskedAgainAfterARestart(t *testing.T) {
	h := byNameHarness(t)
	h.spell("23")
	h.restart()
	if got := h.lastPlay(); got != "500" {
		t.Fatalf("after the restart the caller hears %s", got)
	}
	h.trunk.SendDTMF("683")
	h.settle()
	if !h.carol.Ringing() {
		t.Error("nobody rings after the restart")
	}
	h.trunk.HangUp()
	h.clean()
}

func TestNamesAsKeys(t *testing.T) {
	for name, want := range map[string][]string{
		"Anna Berg":         {"2374", "26622374"},
		"Jörg Groß":         {"47677", "567447677", "5637447677"},
		"Søren O'Neil":      {"66345", "7673666345"},
		"Łukasz Żak":        {"925", "585279925"},
		"Meeting room 3":    {"7666", "63384647666"},
		"4711":              {},
		"Ann-Marie van Tol": {"865", "826865", "62743826865", "26662743826865"},
	} {
		got := nameKeys(name)
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Errorf("%s: %v lacks %s", name, got, w)
			}
		}
		if len(want) == 0 && len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAHolidayPlaysItsAnnouncementFirst(t *testing.T) {
	m := mainMenu()
	m.ScheduleID = "1"
	m.HolidayDestination = toExt("bob")
	h := newHarness(t, m)
	h.speaker.Tones["announcement.7"] = 900
	h.hours["1"] = engine.HoursHoliday
	h.res.HolidayPrompt = func(_ context.Context, schedule string, _ time.Time) string {
		if schedule != "1" {
			return ""
		}
		return "announcement.7"
	}
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125400"}, nil)
	h.settle()
	if got := h.plays(); len(got) != 1 || got[0] != "900" || h.bob.Ringing() {
		t.Fatalf("on the holiday: plays %v, bob rings %v", got, h.bob.Ringing())
	}
	// A restart in the middle starts it again
	h.restart()
	if got := h.lastPlay(); got != "900" {
		t.Fatalf("after a restart the caller hears %s", got)
	}
	h.advance(2 * time.Second)
	if !h.bob.Ringing() {
		t.Fatal("the call does not go on to the holiday's destination")
	}
	h.trunk.HangUp()
	h.clean()

	// Without a destination the menu follows
	m.HolidayDestination = nil
	h2 := newHarness(t, m)
	h2.speaker.Tones["announcement.7"] = 900
	h2.hours["1"] = engine.HoursHoliday
	h2.res.HolidayPrompt = func(context.Context, string, time.Time) string { return "announcement.7" }
	h2.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125400"}, nil)
	h2.advance(2 * time.Second)
	if got := h2.plays(); len(got) != 2 || got[1] != "1550+1700" {
		t.Errorf("without a destination: %v", got)
	}
	h2.trunk.HangUp()
	h2.clean()
}

// A colleague and the emergency service calling back go where the hours
// send them at once.
func TestAHolidaysAnnouncementHoldsUpNoColleagueAndNoEmergencyCallBack(t *testing.T) {
	m := mainMenu()
	m.ScheduleID = "1"
	m.HolidayDestination = toExt("bob")
	setup := func() *harness {
		h := newHarness(t, m)
		h.speaker.Tones["announcement.7"] = 900
		h.hours["1"] = engine.HoursHoliday
		h.res.HolidayPrompt = func(context.Context, string, time.Time) string { return "announcement.7" }
		return h
	}
	h := setup()
	h.alice.Dial("500")
	h.settle()
	if !h.bob.Ringing() || len(h.plays()) != 0 {
		t.Errorf("a colleague: bob rings %v, plays %v", h.bob.Ringing(), h.plays())
	}
	h.alice.HangUp()
	h.clean()

	h = setup()
	h.routing.Emergency = engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125100"}
	h.trunk.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.alice.Dial("112")
	h.advance(2 * time.Second)
	h.alice.HangUp()
	h.settle()
	if !h.record("c1").Emergency {
		t.Fatal("112 was no emergency call")
	}
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125400"}, nil)
	h.settle()
	if !h.bob.Ringing() || len(h.plays()) != 0 {
		t.Errorf("an emergency call-back: bob rings %v, plays %v", h.bob.Ringing(), h.plays())
	}
	h.trunk.HangUp()
	h.settle()
}

// Back in the menu a caller starts anew, but not with the names: after
// MaxNameSearches in one call the menu ends it as after too many wrong keys.
func TestACallerLooksForOnlySoManyNamesInOneCall(t *testing.T) {
	h := byNameHarness(t)
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125400"}, nil)
	h.settle()
	for i := range MaxNameSearches {
		h.trunk.SendDTMF("1")
		h.settle()
		h.trunk.SendDTMF("237#") // Berg, Bernd and Berger fit
		h.settle()
		if got := h.lastPlay(); got != "700+800" {
			t.Fatalf("search %d plays %s", i+1, got)
		}
		h.trunk.SendDTMF("*")
		h.settle()
	}
	h.trunk.SendDTMF("1")
	h.settle()
	h.trunk.SendDTMF("683")
	h.settle()
	if h.carol.Ringing() || h.lastPlay() != "2200" {
		t.Errorf("one search more: carol rings %v, plays %s", h.carol.Ringing(), h.lastPlay())
	}
	h.advance(3 * time.Second)
	h.clean()
}

// An outside caller looks for only so many names a day, over every call
// (#2706): counted by number, a caller who hides theirs with the others who
// do on the line. The next day they start anew, and a colleague has no limit.
func TestACallerLooksForOnlySoManyNamesADay(t *testing.T) {
	h := byNameHarness(t)
	limit := 2
	h.res.NameSearchesPerDay = func() int { return limit }
	// search calls from a number ("" hides it), spells Müller and reports
	// whether Carl Müller rings
	search := func(from string) bool {
		t.Helper()
		h.trunk.CallIn("+493023125100", asterisk.Party{Number: from}, nil)
		h.settle()
		h.trunk.SendDTMF("1")
		h.settle()
		h.trunk.SendDTMF("683")
		h.settle()
		rings := h.carol.Ringing()
		if !rings && h.lastPlay() != "2200" {
			t.Errorf("a caller over the limit hears %s", h.lastPlay())
		}
		h.trunk.HangUp()
		h.advance(3 * time.Second)
		return rings
	}
	for _, from := range []string{"+493023125400", "", "+493023125401"} {
		for i, want := range []bool{true, true, false, false} {
			if got := search(from); got != want {
				t.Errorf("call %d from %q: rings %v, want %v", i+1, from, got, want)
			}
		}
	}
	h.advance(24 * time.Hour)
	if !search("+493023125400") {
		t.Error("the next day the caller finds nobody")
	}
	limit = 0
	for range 3 {
		if !search("+493023125401") {
			t.Error("without a limit the caller finds nobody")
		}
	}
	h.clean()
}
