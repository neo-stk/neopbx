// Package humanize writes dates, times, numbers, percentages, durations,
// sizes, rates, money and lists for people, the way the web console does
// for the same reader.
//
// A Reader carries the four settings that decide the format: the text
// language, the Formats locale (date order, month names, digits,
// separators, currency style), the clock (12 or 24 hours) and the time
// zone. The words of a duration and the "and" of a list are in the text
// language, whatever the Formats locale: they stand in its sentences. Its output equals what a browser's Intl gives for the same locale
// and options; testdata/intl-vectors.json holds the proof, written by
// Node.
//
// Text for people that leaves the server (mails, PDF, CLI tables) goes
// through this package.
package humanize

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// Prefs are a reader's settings as the account profile stores them.
type Prefs struct {
	// Language is the console language ("de", "pt", "zh-TW"). The words of
	// durations and lists are in it; it decides the Formats locale only when
	// Formats is Automatic. Empty is the language of the Formats locale.
	Language string
	// Formats is "auto" (or empty) or a BCP 47 tag from locales.json.
	Formats string
	// Clock is "auto" (or empty), "12h" or "24h".
	Clock string
	// Zone is where times are shown. Nil means UTC.
	Zone *time.Location
	// AcceptLanguage is the Accept-Language header of the browser request
	// the text answers (a PDF download), empty for mails.
	AcceptLanguage string
}

// Reader formats values for one reader. The zero value is not usable; use
// New or System.
type Reader struct {
	loc   *localeData
	words *localeData // of durations and lists
	cycle string      // "auto", "h12", "h23"
	zone  *time.Location
}

// New resolves a reader's settings: an explicit
// Formats locale wins; Automatic takes the first Accept-Language entry
// with a region, else the default region of the language (en is en-GB).
func New(p Prefs) Reader {
	r := Reader{loc: locales[ResolveFormats(p.Language, p.Formats, p.AcceptLanguage)], cycle: "auto", zone: p.Zone}
	r.words = locales[wordsLocale(p.Language, r.loc)]
	switch p.Clock {
	case "12h":
		r.cycle = "h12"
	case "24h":
		r.cycle = "h23"
	}
	if r.zone == nil {
		r.zone = time.UTC
	}
	return r
}

// System is the reader of text that has no reader profile (CLI output,
// log lines for people): en-GB style on a 24-hour clock in zone. Name the
// zone next to times it prints (ZoneLabel).
func System(zone *time.Location) Reader {
	return New(Prefs{Language: "en", Clock: "24h", Zone: zone})
}

// Locale is the Formats locale the reader resolved to ("en-GB").
func (r Reader) Locale() string { return r.loc.tag }

// Zone is where the reader's times are shown.
func (r Reader) Zone() *time.Location { return r.zone }

// wordsLocale is the locale of a language's words for a reader with the
// Formats locale: that one when it is of the language ("de-AT" for German),
// else the language's default ("en-GB" for English with German formats). The
// console does the same (textLocale in the kit's format.ts).
func wordsLocale(language string, formats *localeData) string {
	lang, region := splitTag(normalizeTag(language))
	if own, ok := languageDefault(lang, region); ok && lang != formats.lang {
		return own
	}
	return formats.tag
}

// ResolveFormats is the Formats locale for a language, a stored Formats
// setting and an Accept-Language header, as New resolves it. The result
// is always one of the tags in locales.json.
func ResolveFormats(language, formats, acceptLanguage string) string {
	if formats != "" && formats != "auto" {
		if tag, ok := offered(normalizeTag(formats)); ok {
			return tag
		}
	}
	for _, tag := range acceptedTags(acceptLanguage) {
		lang, region := splitTag(tag)
		if region == "" {
			continue
		}
		if t, ok := offered(lang + "-" + region); ok {
			return t
		}
		if t, ok := languageDefault(lang, region); ok {
			return t
		}
		break
	}
	if t, ok := languageDefault(splitTag(normalizeTag(language))); ok {
		return t
	}
	return list.Languages["en"]
}

// offered maps a lang-REGION tag to an offered locale, directly or
// through an alias.
func offered(tag string) (string, bool) {
	if _, ok := locales[tag]; ok {
		return tag, true
	}
	if t, ok := list.Aliases[tag]; ok {
		return t, true
	}
	return "", false
}

// languageDefault is the default Formats locale of a console language;
// Chinese with a Traditional region takes zh-TW's.
func languageDefault(lang, region string) (string, bool) {
	if lang == "zh" && (region == "TW" || region == "HK" || region == "MO") {
		lang = "zh-TW"
	}
	t, ok := list.Languages[lang]
	return t, ok
}

// normalizeTag writes a tag the way locales.json does: "en_gb" and
// "en-gb" become "en-GB", a script ("zh-Hant-TW") is dropped and
// Traditional Chinese outside Hong Kong and Macao becomes zh-TW.
func normalizeTag(tag string) string {
	parts := strings.Split(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"), "-")
	lang := strings.ToLower(parts[0])
	region := ""
	script := ""
	for _, p := range parts[1:] {
		switch {
		case len(p) == 4 && script == "" && region == "":
			script = strings.ToLower(p)
		case (len(p) == 2 || len(p) == 3 && isDigits(p)) && region == "":
			region = strings.ToUpper(p)
		}
	}
	if lang == "zh" && script == "hant" && region != "HK" && region != "MO" {
		// Traditional Chinese outside Hong Kong and Macao: zh-TW's formats.
		region = "TW"
	}
	if region == "" {
		return lang
	}
	return lang + "-" + region
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

func splitTag(tag string) (lang, region string) {
	lang, region, _ = strings.Cut(tag, "-")
	return lang, region
}

// acceptedTags is an Accept-Language header's tags, highest weight
// first, in header order among equal weights, without q=0 entries.
func acceptedTags(header string) []string {
	type entry struct {
		tag string
		q   float64
	}
	var entries []entry
	for _, part := range strings.Split(header, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		tag = strings.TrimSpace(tag)
		if tag == "" || tag == "*" {
			continue
		}
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.TrimSpace(k) == "q" {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = f
				}
			}
		}
		if q <= 0 {
			continue
		}
		entries = append(entries, entry{normalizeTag(tag), q})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].q > entries[j].q })
	tags := make([]string, len(entries))
	for i, e := range entries {
		tags[i] = e.tag
	}
	return tags
}

// Paper sizes for printed documents.
const (
	PaperA4     = "A4"
	PaperLetter = "Letter"
)

// PaperSize is the paper a document for the reader is laid out on: US
// Letter when the Formats region is the US or Canada, else A4.
func (r Reader) PaperSize() string {
	if r.loc.region == "US" || r.loc.region == "CA" {
		return PaperLetter
	}
	return PaperA4
}
