package humanize

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestResolveFormats(t *testing.T) {
	cases := []struct {
		name, language, formats, accept, want string
	}{
		{"plain English is en-GB", "en", "auto", "", "en-GB"},
		{"empty means auto", "de", "", "", "de-DE"},
		{"Portuguese is pt-PT", "pt", "auto", "", "pt-PT"},
		{"Chinese is zh-CN", "zh", "auto", "", "zh-CN"},
		{"Traditional Chinese is zh-TW", "zh-TW", "auto", "", "zh-TW"},
		{"Arabic takes CLDR's region", "ar", "auto", "", "ar-EG"},
		{"unknown language", "xx", "auto", "", "en-GB"},
		{"explicit tag", "en", "en-US", "de-DE", "en-US"},
		{"explicit tag in any case", "en", "de_ch", "", "de-CH"},
		{"explicit alias", "en", "en-IE", "", "en-GB"},
		{"unknown explicit tag is auto", "de", "xx-YY", "", "de-DE"},
		{"first entry with a region", "de", "auto", "en, fr-CA;q=0.9, en-US;q=0.8", "fr-CA"},
		{"weights before order", "de", "auto", "en-US;q=0.5, fr-CH", "fr-CH"},
		{"q=0 is refused", "de", "auto", "fr-CA;q=0, en-AU", "en-AU"},
		{"alias region", "de", "auto", "nl-BE,nl", "nl-NL"},
		{"region not offered: its language's default", "de", "auto", "en-KE", "en-GB"},
		{"script dropped", "en", "auto", "zh-Hant-HK", "zh-HK"},
		{"Traditional Chinese region not offered", "en", "auto", "zh-Hant-MY", "zh-TW"},
		{"language not ours: the reader's", "de", "auto", "ru-RU, en-US", "de-DE"},
		{"no region anywhere", "fr", "auto", "en, de", "fr-FR"},
	}
	for _, c := range cases {
		if got := ResolveFormats(c.language, c.formats, c.accept); got != c.want {
			t.Errorf("%s: ResolveFormats(%q, %q, %q) = %q, want %q", c.name, c.language, c.formats, c.accept, got, c.want)
		}
	}
}

func TestEveryLanguageHasADefault(t *testing.T) {
	for _, lang := range []string{"en", "de", "fr", "es", "it", "pt", "nl", "pl", "cs", "da", "nb", "sv", "fi", "hu", "ro", "tr", "uk", "ar", "hi", "id", "th", "vi", "ja", "ko", "zh", "zh-TW"} {
		tag, ok := list.Languages[lang]
		if !ok {
			t.Errorf("no default Formats locale for %s", lang)
			continue
		}
		if !strings.HasPrefix(tag, strings.SplitN(lang, "-", 2)[0]+"-") {
			t.Errorf("default of %s is %s", lang, tag)
		}
	}
}

func TestLocalesJSON(t *testing.T) {
	var l localeList
	if err := json.Unmarshal(LocalesJSON(), &l); err != nil {
		t.Fatal(err)
	}
	if l.CLDR != CLDRVersion() || len(l.Locales) != len(Locales()) {
		t.Fatalf("locales.json: CLDR %s, %d locales", l.CLDR, len(l.Locales))
	}
	if n := len(Locales()); n < 60 || n > 100 {
		t.Errorf("%d Formats locales, want 60 to 100", n)
	}
	seen := map[string]bool{}
	for _, info := range Locales() {
		if seen[info.Tag] || info.Language == "" || info.Region == "" {
			t.Errorf("bad entry %+v", info)
		}
		seen[info.Tag] = true
		if normalizeTag(info.Tag) != info.Tag {
			t.Errorf("%s is not written as normalizeTag writes it", info.Tag)
		}
	}
}

func TestClockSetting(t *testing.T) {
	at := time.Date(2026, 12, 2, 8, 5, 0, 0, time.UTC)
	cases := []struct{ formats, clock, want string }{
		{"en-GB", "auto", "08:05"},
		{"en-GB", "12h", "08:05 am"},
		{"en-US", "auto", "8:05 AM"},
		{"en-US", "24h", "08:05"},
		{"de-DE", "bogus", "08:05"},
	}
	for _, c := range cases {
		if got := New(Prefs{Formats: c.formats, Clock: c.clock}).Time(at); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.formats, c.clock, got, c.want)
		}
	}
}

func TestZone(t *testing.T) {
	at := time.Date(2026, 12, 2, 23, 30, 0, 0, time.UTC)
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	r := New(Prefs{Formats: "en-GB", Zone: tokyo})
	if got := r.DateTime(at); got != "3 Dec 2026, 08:30" {
		t.Errorf("Tokyo: %q", got)
	}
	if got := New(Prefs{Formats: "en-GB"}).DateTime(at); got != "2 Dec 2026, 23:30" {
		t.Errorf("no zone is UTC: %q", got)
	}
}

func TestSystem(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	r := System(ny)
	at := time.Date(2026, 7, 1, 18, 4, 0, 0, time.UTC)
	if r.Locale() != "en-GB" {
		t.Errorf("System locale %s", r.Locale())
	}
	if got := r.DateTime(at) + " " + r.ZoneLabel(at); got != "1 Jul 2026, 14:04 EDT" {
		t.Errorf("System: %q", got)
	}
}

func TestWallClock(t *testing.T) {
	r := New(Prefs{Formats: "en-US"})
	if got, ok := r.WallClock("08:00"); !ok || got != "8:00 AM" {
		t.Errorf("08:00 = %q %v", got, ok)
	}
	if got, ok := New(Prefs{Formats: "de-DE"}).WallClock("23:15"); !ok || got != "23:15" {
		t.Errorf("23:15 = %q %v", got, ok)
	}
	for _, bad := range []string{"", "8:00", "24:00", "08:60", "08:00:00", "ab:cd"} {
		if got, ok := r.WallClock(bad); ok {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}

func TestZoneLabel(t *testing.T) {
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	cases := []struct{ zone, want string }{
		{"UTC", "UTC"},
		{"Europe/Berlin", "CET"},
		{"Asia/Kolkata", "IST"},
		{"Asia/Dubai", "UTC+4"},
		{"America/St_Johns", "NST"},
		{"America/Sao_Paulo", "UTC-3"},
		{"Asia/Kathmandu", "UTC+5:45"},
	}
	for _, c := range cases {
		loc, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		if got := ZoneLabel(at.In(loc)); got != c.want {
			t.Errorf("%s: %q, want %q", c.zone, got, c.want)
		}
	}
	if got := ZoneLabel(at.In(time.FixedZone("", -(3*3600 + 30*60)))); got != "UTC-3:30" {
		t.Errorf("fixed -3:30: %q", got)
	}
}

func TestPaperSize(t *testing.T) {
	for tag, want := range map[string]string{"en-US": PaperLetter, "en-CA": PaperLetter, "fr-CA": PaperLetter, "es-US": PaperLetter, "en-GB": PaperA4, "es-MX": PaperA4, "de-DE": PaperA4} {
		if got := New(Prefs{Formats: tag}).PaperSize(); got != want {
			t.Errorf("%s: %s, want %s", tag, got, want)
		}
	}
}

func TestEdges(t *testing.T) {
	r := New(Prefs{Formats: "en-GB"})
	cases := []struct{ name, got, want string }{
		{"negative size", r.Bytes(-1), ""},
		{"negative duration", r.Duration(-time.Second), ""},
		{"negative clock", r.Clock(-time.Second), ""},
		{"sub-second clock", r.Clock(999 * time.Millisecond), "0:00"},
		{"duration rounds to seconds", r.Duration(1500 * time.Millisecond), "2 secs"},
		{"skips a zero next unit", r.Duration(2*24*time.Hour + 5*time.Minute), "2 days"},
		{"money without minor digits", r.Money(-5, "jpy", 0), "-JP¥5"},
		{"money below one", r.Money(5, "EUR", 2), "€0.05"},
		{"unknown currency is its code", r.Money(100, "XYZ", 2), "XYZ 1.00"},
		{"negative zero", r.Number(-0.4, 0), "-0"},
		{"empty list", r.List(nil), ""},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
}

func TestDateTimeZone(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 2, 13, 3, 0, 0, time.UTC)
	for lang, want := range map[string]string{"en": "2 Dec 2026, 14:03 CET", "de": "02.12.2026, 14:03 CET"} {
		if got := New(Prefs{Language: lang, Zone: berlin}).DateTimeZone(at); got != want {
			t.Errorf("%s: %q, want %q", lang, got, want)
		}
	}
	if got := System(time.UTC).DateTimeZone(at); got != "2 Dec 2026, 13:03 UTC" {
		t.Errorf("system: %q", got)
	}
}

func TestPluralCategory(t *testing.T) {
	for _, c := range []struct {
		lang string
		n    int64
		want string
	}{
		{"en", 1, "one"}, {"en", 0, "other"}, {"en", 2, "other"},
		{"de", 1, "one"}, {"de", 5, "other"},
		{"pl", 1, "one"}, {"pl", 3, "few"}, {"pl", 5, "many"}, {"pl", 22, "few"},
		{"ar", 0, "zero"}, {"ar", 2, "two"},
		{"ja", 1, "other"},
		{"en", -1, "one"},
	} {
		if got := PluralCategory(c.lang, c.n); got != c.want {
			t.Errorf("PluralCategory(%s, %d) = %s, want %s", c.lang, c.n, got, c.want)
		}
	}
}

// The words of a duration and a list are in the reader's language, numbers
// in their Formats locale, as in the console (#2593, #430).
func TestWordsAreInTheReadersLanguage(t *testing.T) {
	raw, err := os.ReadFile("testdata/words.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Readers []struct{ Language, Formats, Duration, List, Number string }
	}
	if err := json.Unmarshal(raw, &file); err != nil || len(file.Readers) == 0 {
		t.Fatalf("words.json: %v", err)
	}
	for _, x := range file.Readers {
		r := New(Prefs{Language: x.Language, Formats: x.Formats})
		got := []string{r.Duration(7500 * time.Second), r.List([]string{"A", "B", "C"}), r.Number(1234.5, 1)}
		if want := []string{x.Duration, x.List, x.Number}; !slices.Equal(got, want) {
			t.Errorf("%s with %s formats: %q, want %q", x.Language, x.Formats, got, want)
		}
	}
}
