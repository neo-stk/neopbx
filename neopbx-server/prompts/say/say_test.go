package say_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/prompts"
	"github.com/neo-stk/neopbx/neopbx-server/prompts/say"
)

var catalogue = prompts.MustLoad()

// spoken joins the texts of keys in lang with "|" between them, so a test
// shows both the words and where the building blocks meet.
func spoken(t *testing.T, lang string, keys []string) string {
	t.Helper()
	var words []string
	for _, k := range keys {
		text, ok := catalogue.Text(k, lang)
		if !ok {
			t.Fatalf("%s: %s is no prompt in the catalogue", lang, k)
		}
		words = append(words, text.Forms[""])
	}
	return strings.Join(words, "|")
}

func TestGermanNumbers(t *testing.T) {
	de := say.German{}
	for _, tc := range []struct {
		n    int64
		g    say.Gender
		want string
	}{
		{0, say.None, "null"},
		{1, say.None, "eins"},
		{1, say.Masculine, "ein"},
		{1, say.Feminine, "eine"},
		{2, say.Feminine, "zwei"},
		{7, say.None, "sieben"},
		{12, say.None, "zwölf"},
		{16, say.None, "sechzehn"},
		{17, say.None, "siebzehn"},
		{20, say.None, "zwanzig"},
		{21, say.None, "einundzwanzig"},
		{21, say.Feminine, "einundzwanzig"},
		{30, say.None, "dreißig"},
		{31, say.None, "einunddreißig"},
		{67, say.None, "siebenundsechzig"},
		{99, say.None, "neunundneunzig"},
		{100, say.None, "einhundert"},
		{101, say.None, "einhundert|eins"},
		{101, say.Feminine, "einhundert|eine"},
		{110, say.None, "einhundert|zehn"},
		{345, say.None, "dreihundert|fünfundvierzig"},
		{1000, say.None, "ein|tausend"},
		{1001, say.None, "ein|tausend|eins"},
		{1001, say.Masculine, "ein|tausend|ein"},
		{2000, say.None, "zwei|tausend"},
		{2026, say.None, "zwei|tausend|sechsundzwanzig"},
		{2345, say.None, "zwei|tausend|dreihundert|fünfundvierzig"},
		{21000, say.None, "einundzwanzig|tausend"},
		{101000, say.None, "einhundert|ein|tausend"},
		{999999, say.None, "neunhundert|neunundneunzig|tausend|neunhundert|neunundneunzig"},
		{1000000, say.None, "eine|Million"},
		{1000001, say.None, "eine|Million|eins"},
		{2000000, say.None, "zwei|Millionen"},
		{101000000, say.None, "einhundert|eine|Millionen"},
		{3004005, say.Feminine, "drei|Millionen|vier|tausend|fünf"},
		{999999999, say.None, "neunhundert|neunundneunzig|Millionen|neunhundert|neunundneunzig|tausend|neunhundert|neunundneunzig"},
	} {
		keys, err := de.Number(tc.n, tc.g)
		if err != nil {
			t.Fatalf("%d: %v", tc.n, err)
		}
		if got := spoken(t, "de", keys); got != tc.want {
			t.Errorf("Number(%d, %d) = %s, want %s", tc.n, tc.g, got, tc.want)
		}
	}
	for _, n := range []int64{-1, say.Max + 1} {
		if _, err := de.Number(n, say.None); !errors.Is(err, say.ErrRange) {
			t.Errorf("Number(%d): %v", n, err)
		}
	}
}

func TestEnglishNumbers(t *testing.T) {
	en := say.English{}
	for _, tc := range []struct {
		n    int64
		want string
	}{
		{0, "zero"},
		{1, "one"},
		{13, "thirteen"},
		{21, "twenty-one"},
		{40, "forty"},
		{99, "ninety-nine"},
		{100, "one hundred"},
		{101, "one hundred|and|one"},
		{345, "three hundred|and|forty-five"},
		{1000, "one|thousand"},
		{2026, "two|thousand|and|twenty-six"},
		{12345, "twelve|thousand|three hundred|and|forty-five"},
		{1000000, "one|million"},
		{2500000, "two|million|five hundred|thousand"},
		{999999999, "nine hundred|and|ninety-nine|million|nine hundred|and|ninety-nine|thousand|nine hundred|and|ninety-nine"},
		{1000001, "one|million|and|one"},
		{110, "one hundred|and|ten"},
	} {
		// English has no gender: every form says the same
		for _, g := range []say.Gender{say.None, say.Masculine, say.Feminine} {
			keys, err := en.Number(tc.n, g)
			if err != nil {
				t.Fatalf("%d: %v", tc.n, err)
			}
			if got := spoken(t, "en", keys); got != tc.want {
				t.Errorf("Number(%d, %d) = %s, want %s", tc.n, g, got, tc.want)
			}
		}
	}
}

func TestDigitsAndKeys(t *testing.T) {
	for _, tc := range []struct{ lang, in, digits, key string }{
		{"de", "+49 30 23125-012", "plus|vier|neun|drei|null|zwo|drei|eins|zwo|fünf|null|eins|zwo", ""},
		{"en", "*21#", "star|two|one|hash", ""},
		{"de", "2", "zwo", "zwei"},
		{"de", "1", "eins", "eins"},
		{"de", "#", "Raute", "Raute"},
		{"en", "*", "star", "star"},
		{"en", "0", "zero", "zero"},
	} {
		sp := say.For(tc.lang)
		keys, err := sp.Digits(tc.in)
		if err != nil {
			t.Fatal(err)
		}
		if got := spoken(t, tc.lang, keys); got != tc.digits {
			t.Errorf("%s Digits(%q) = %s, want %s", tc.lang, tc.in, got, tc.digits)
		}
		if tc.key == "" {
			continue
		}
		keys, err = sp.Key(tc.in)
		if err != nil {
			t.Fatal(err)
		}
		if got := spoken(t, tc.lang, keys); got != tc.key {
			t.Errorf("%s Key(%q) = %s, want %s", tc.lang, tc.in, got, tc.key)
		}
	}
	for _, bad := range []string{"12a", "1.5"} {
		if _, err := (say.German{}).Digits(bad); !errors.Is(err, say.ErrDigit) {
			t.Errorf("Digits(%q): %v", bad, err)
		}
	}
	for _, bad := range []string{"10", "a", "+", ""} {
		if _, err := (say.English{}).Key(bad); !errors.Is(err, say.ErrDigit) {
			t.Errorf("Key(%q): %v", bad, err)
		}
	}
}

func TestDates(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no time zone data")
	}
	// Saturday, 5 December 2026, in the evening
	now := time.Date(2026, 12, 5, 21, 30, 0, 0, berlin)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 9, 15, 0, 0, berlin) }
	for _, tc := range []struct {
		at     time.Time
		de, en string
	}{
		{day(2026, 12, 5), "heute", "today"},
		{time.Date(2026, 12, 5, 0, 0, 1, 0, berlin), "heute", "today"},
		{day(2026, 12, 4), "gestern", "yesterday"},
		{day(2026, 12, 1), "am|Dienstag", "on|Tuesday"},
		{day(2026, 11, 29), "am|Sonntag", "on|Sunday"},
		{day(2026, 11, 28), "am|Samstag|dem|achtundzwanzigsten|November", "on|Saturday|the|twenty-eighth|of|November"},
		{day(2026, 3, 1), "am|Sonntag|dem|ersten|März", "on|Sunday|the|first|of|March"},
		{day(2026, 7, 3), "am|Freitag|dem|dritten|Juli", "on|Friday|the|third|of|July"},
		{day(2026, 1, 7), "am|Mittwoch|dem|siebten|Januar", "on|Wednesday|the|seventh|of|January"},
		{day(2026, 5, 31), "am|Sonntag|dem|einunddreißigsten|Mai", "on|Sunday|the|thirty-first|of|May"},
		{day(2025, 12, 22), "am|Montag|dem|zweiundzwanzigsten|Dezember|zwei|tausend|fünfundzwanzig", "on|Monday|the|twenty-second|of|December|twenty|twenty-five"},
		{day(2008, 2, 29), "am|Freitag|dem|neunundzwanzigsten|Februar|zwei|tausend|acht", "on|Friday|the|twenty-ninth|of|February|two|thousand|and|eight"},
		{day(1999, 8, 11), "am|Mittwoch|dem|elften|August|ein|tausend|neunhundert|neunundneunzig", "on|Wednesday|the|eleventh|of|August|nineteen|ninety-nine"},
		{day(1905, 8, 11), "am|Freitag|dem|elften|August|ein|tausend|neunhundert|fünf", "on|Friday|the|eleventh|of|August|nineteen|oh|five"},
	} {
		if got := spoken(t, "de", say.German{}.Date(tc.at, now)); got != tc.de {
			t.Errorf("de %s = %s, want %s", tc.at.Format(time.DateOnly), got, tc.de)
		}
		if got := spoken(t, "en", say.English{}.Date(tc.at, now)); got != tc.en {
			t.Errorf("en %s = %s, want %s", tc.at.Format(time.DateOnly), got, tc.en)
		}
	}
	// The day counts in the caller's time zone: 23:30 UTC on the 4th is
	// already the 5th in Berlin
	late := time.Date(2026, 12, 4, 23, 30, 0, 0, time.UTC).In(berlin)
	if got := spoken(t, "de", say.German{}.Date(late, now)); got != "heute" {
		t.Errorf("late UTC evening: %s", got)
	}
}

func TestTimes(t *testing.T) {
	for _, tc := range []struct {
		h, m   int
		de, en string
	}{
		{0, 0, "null|Uhr", "midnight"},
		{0, 5, "null|Uhr|fünf", "twelve|oh|five|a.m."},
		{1, 0, "ein|Uhr", "one|a.m."},
		{1, 1, "ein|Uhr|eins", "one|oh|one|a.m."},
		{9, 45, "neun|Uhr|fünfundvierzig", "nine|forty-five|a.m."},
		{12, 0, "zwölf|Uhr", "noon"},
		{12, 30, "zwölf|Uhr|dreißig", "twelve|thirty|p.m."},
		{14, 30, "vierzehn|Uhr|dreißig", "two|thirty|p.m."},
		{14, 0, "vierzehn|Uhr", "two|p.m."},
		{21, 7, "einundzwanzig|Uhr|sieben", "nine|oh|seven|p.m."},
		{23, 59, "dreiundzwanzig|Uhr|neunundfünfzig", "eleven|fifty-nine|p.m."},
	} {
		at := time.Date(2026, 12, 5, tc.h, tc.m, 0, 0, time.UTC)
		if got := spoken(t, "de", say.German{}.Time(at)); got != tc.de {
			t.Errorf("de %02d:%02d = %s, want %s", tc.h, tc.m, got, tc.de)
		}
		if got := spoken(t, "en", say.English{}.Time(at)); got != tc.en {
			t.Errorf("en %02d:%02d = %s, want %s", tc.h, tc.m, got, tc.en)
		}
	}
}

func TestDurations(t *testing.T) {
	for _, tc := range []struct {
		d      time.Duration
		de, en string
	}{
		{0, "null|Sekunden", "zero|seconds"},
		{400 * time.Millisecond, "null|Sekunden", "zero|seconds"},
		{600 * time.Millisecond, "eine|Sekunde", "one|second"},
		{time.Second, "eine|Sekunde", "one|second"},
		{45 * time.Second, "fünfundvierzig|Sekunden", "forty-five|seconds"},
		{time.Minute, "eine|Minute", "one|minute"},
		{61 * time.Second, "eine|Minute|und|eine|Sekunde", "one|minute|and|one|second"},
		{2*time.Minute + 30*time.Second, "zwei|Minuten|und|dreißig|Sekunden", "two|minutes|and|thirty|seconds"},
		{21 * time.Minute, "einundzwanzig|Minuten", "twenty-one|minutes"},
		{time.Hour, "eine|Stunde", "one|hour"},
		{time.Hour + 5*time.Second, "eine|Stunde|und|fünf|Sekunden", "one|hour|and|five|seconds"},
		{2*time.Hour + 1*time.Minute + 3*time.Second, "zwei|Stunden|eine|Minute|und|drei|Sekunden", "two|hours|one|minute|and|three|seconds"},
		{-time.Second, "null|Sekunden", "zero|seconds"},
	} {
		if got := spoken(t, "de", say.German{}.Duration(tc.d)); got != tc.de {
			t.Errorf("de %v = %s, want %s", tc.d, got, tc.de)
		}
		if got := spoken(t, "en", say.English{}.Duration(tc.d)); got != tc.en {
			t.Errorf("en %v = %s, want %s", tc.d, got, tc.en)
		}
	}
}

func TestGenderOf(t *testing.T) {
	for in, want := range map[string]say.Gender{"": say.None, "m": say.Masculine, "n": say.Masculine, "f": say.Feminine} {
		if got, err := say.GenderOf(in); err != nil || got != want {
			t.Errorf("GenderOf(%q) = %d, %v", in, got, err)
		}
	}
	if _, err := say.GenderOf("x"); err == nil {
		t.Error("GenderOf(x) worked")
	}
	if say.For("fr") != nil {
		t.Error("a speaker for French")
	}
}
