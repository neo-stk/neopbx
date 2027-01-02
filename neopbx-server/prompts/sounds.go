package prompts

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/neo-stk/neopbx/neopbx-server/prompts/say"
)

// Sound is one sound file of a language: a whole prompt, or the piece of a
// text between placeholders.
type Sound struct {
	// ID names the file: the key; with the plural form after a hyphen
	// ("voicemail.new_messages-one"); with the piece's number after
	// another one when the text is cut ("voicemail.new_messages-one-2").
	ID  string `json:"id"`
	Key string `json:"key"`
	// Form is the plural form, "" for none.
	Form string `json:"form"`
	// Piece is the piece's number from 1, 0 for a whole text.
	Piece int `json:"piece"`
	// Text is what the voice says; empty for a tone.
	Text string `json:"text"`
}

// segment is a piece of a text: literal words, or a placeholder.
type segment struct {
	text string // the words, when var is empty
	name string // the placeholder's name
	form string // its form ("f")
}

// split cuts a text at its placeholders. Words around a placeholder keep
// their punctuation, except a comma or full stop that starts a piece:
// "Empfangen {date}, um {time}." gives "Empfangen", {date}, "um", {time}.
// The full stop at the very end is kept with the last piece of words, so
// the voice ends the sentence there.
func split(text string) []segment {
	var out []segment
	rest := text
	for {
		loc := rePlaceholder.FindStringSubmatchIndex(rest)
		if loc == nil {
			break
		}
		if words := cleanPiece(rest[:loc[0]]); words != "" {
			out = append(out, segment{text: words})
		}
		name, form, _ := strings.Cut(rest[loc[2]:loc[3]], ":")
		out = append(out, segment{name: name, form: form})
		rest = rest[loc[1]:]
	}
	if words := cleanPiece(rest); words != "" {
		out = append(out, segment{text: words})
	}
	return out
}

// cleanPiece trims spaces and the punctuation a piece starts with; a piece
// of punctuation alone is empty.
func cleanPiece(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimLeftFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ':' || r == '.' || unicode.IsSpace(r) })
}

// Sounds lists the sound files of lang, in catalogue order. Tones are
// sounds of every language.
func (c *Catalogue) Sounds(lang string) []Sound {
	var out []Sound
	for _, p := range c.PromptsIn(lang) {
		out = append(out, c.promptSounds(p, lang)...)
	}
	return out
}

// PromptSounds lists the sound files of one prompt in lang.
func (c *Catalogue) PromptSounds(key, lang string) []Sound {
	p := c.byKey[key]
	if p == nil || !c.inLanguage(p, lang) {
		return nil
	}
	return c.promptSounds(p, lang)
}

func (c *Catalogue) promptSounds(p *Prompt, lang string) []Sound {
	if p.Tone != nil {
		return []Sound{{ID: p.Key, Key: p.Key}}
	}
	t := c.texts[lang][p.Key]
	var out []Sound
	for _, form := range t.FormNames() {
		base := p.Key
		if form != "" {
			base += "-" + form
		}
		segs := split(t.Forms[form])
		if len(segs) == 1 && segs[0].name == "" {
			out = append(out, Sound{ID: base, Key: p.Key, Form: form, Text: segs[0].text})
			continue
		}
		n := 0
		for _, s := range segs {
			if s.name != "" {
				continue
			}
			n++
			out = append(out, Sound{ID: base + "-" + strconv.Itoa(n), Key: p.Key, Form: form, Piece: n, Text: s.text})
		}
	}
	return out
}

// Value is the value of a placeholder. Use the constructors.
type Value struct {
	kind     string
	number   int64
	text     string
	at       time.Time
	duration time.Duration
}

// Number is a whole number.
func Number(n int64) Value { return Value{kind: VarNumber, number: n} }

// Digits is a string said digit by digit.
func Digits(s string) Value { return Value{kind: VarDigits, text: s} }

// Phone is a phone number said digit by digit.
func Phone(s string) Value { return Value{kind: VarPhone, text: s} }

// Key is one key of the keypad: "0" to "9", "*" or "#".
func Key(k string) Value { return Value{kind: VarKey, text: k} }

// Date is the day t falls on, in t's time zone.
func Date(t time.Time) Value { return Value{kind: VarDate, at: t} }

// Time is the time of day of t, in t's time zone.
func Time(t time.Time) Value { return Value{kind: VarTime, at: t} }

// Duration is a duration.
func Duration(d time.Duration) Value { return Value{kind: VarDuration, duration: d} }

// PromptValue is another prompt of the catalogue, such as a status name.
func PromptValue(key string) Value { return Value{kind: VarPrompt, text: key} }

// Media is a recording by its Asterisk media reference, such as a
// person's recorded name ("sound:/var/lib/neopbx/media/names/17").
func Media(ref string) Value { return Value{kind: VarMedia, text: ref} }

// Part is one thing to play: a sound of the catalogue (by its id) or an
// outside media reference.
type Part struct {
	Sound string
	Media string
}

// Expand turns a prompt with its values into the sounds to play, in
// lang. now is the time dates are seen from, in the caller's time zone.
func (c *Catalogue) Expand(lang, key string, vars map[string]Value, now time.Time) ([]Part, error) {
	p := c.byKey[key]
	if p == nil || !c.inLanguage(p, lang) {
		return nil, &Error{Key: key, Language: lang, Reason: "no such prompt in this language"}
	}
	if p.Tone != nil {
		return []Part{{Sound: p.Key}}, nil
	}
	for name, v := range vars {
		typ, ok := p.Vars[name]
		if !ok {
			return nil, &Error{Key: key, Language: lang, Reason: "the prompt has no placeholder " + name}
		}
		if v.kind != typ {
			return nil, &Error{Key: key, Language: lang, Reason: "placeholder " + name + " needs a " + typ + ", got a " + v.kind}
		}
	}
	for name := range p.Vars {
		if _, ok := vars[name]; !ok {
			return nil, &Error{Key: key, Language: lang, Reason: "no value for placeholder " + name}
		}
	}
	form := ""
	if p.Plural != "" {
		form = PluralOther
		if vars[p.Plural].number == 1 {
			form = PluralOne
		}
	}
	text := c.texts[lang][key].Forms[form]
	sp := say.For(lang)
	base := key
	if form != "" {
		base += "-" + form
	}
	segs := split(text)
	var out []Part
	n := 0
	single := len(segs) == 1 && segs[0].name == ""
	for _, s := range segs {
		if s.name == "" {
			n++
			id := base + "-" + strconv.Itoa(n)
			if single {
				id = base
			}
			out = append(out, Part{Sound: id})
			continue
		}
		keys, media, err := c.speak(sp, lang, vars[s.name], s.form, now)
		if err != nil {
			return nil, &Error{Key: key, Language: lang, Reason: "placeholder " + s.name + ": " + err.Error()}
		}
		if media != "" {
			out = append(out, Part{Media: media})
		}
		for _, k := range keys {
			out = append(out, Part{Sound: k})
		}
	}
	return out, nil
}

func (c *Catalogue) speak(sp say.Speaker, lang string, v Value, form string, now time.Time) ([]string, string, error) {
	switch v.kind {
	case VarNumber:
		g, err := say.GenderOf(form)
		if err != nil {
			return nil, "", err
		}
		keys, err := sp.Number(v.number, g)
		return keys, "", err
	case VarDigits, VarPhone:
		keys, err := sp.Digits(v.text)
		return keys, "", err
	case VarKey:
		keys, err := sp.Key(v.text)
		return keys, "", err
	case VarDate:
		return sp.Date(v.at, now.In(v.at.Location())), "", nil
	case VarTime:
		return sp.Time(v.at), "", nil
	case VarDuration:
		return sp.Duration(v.duration), "", nil
	case VarPrompt:
		p := c.byKey[v.text]
		if p == nil || !c.inLanguage(p, lang) || len(p.Vars) > 0 || p.Plural != "" {
			return nil, "", &Error{Key: v.text, Language: lang, Reason: "not a prompt without placeholders"}
		}
		return []string{v.text}, "", nil
	case VarMedia:
		if v.text == "" || strings.Contains(v.text, ",") {
			return nil, "", &Error{Key: v.text, Language: lang, Reason: "an empty media reference or one with a comma"}
		}
		return nil, v.text, nil
	}
	return nil, "", &Error{Language: lang, Reason: "a value without a type"}
}

// Error says why a prompt could not be expanded or resolved.
type Error struct {
	Key, Language, Reason string
}

func (e *Error) Error() string {
	return "prompts: " + e.Key + " (" + e.Language + "): " + e.Reason
}

// speakerKeys runs a speaker over every kind of value it has rules for and
// lists the keys it answers, so Check can find a key the catalogue lacks.
func speakerKeys(sp say.Speaker) []string {
	seen := map[string]bool{}
	var out []string
	add := func(keys []string) {
		for _, k := range keys {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	numbers := []int64{1_000_000, 2_000_000, 21_000_000, 101_000_000, 999_999_999, 1001, 101_001}
	for n := int64(0); n < 2100; n++ {
		numbers = append(numbers, n)
	}
	for _, n := range numbers {
		for _, g := range []say.Gender{say.None, say.Masculine, say.Feminine} {
			k, _ := sp.Number(n, g)
			add(k)
		}
	}
	k, _ := sp.Digits("0123456789*#+")
	add(k)
	for _, key := range []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "*", "#"} {
		k, _ := sp.Key(key)
		add(k)
	}
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	for d := range 800 {
		add(sp.Date(now.AddDate(0, 0, -d), now))
	}
	for m := range 24 * 60 {
		add(sp.Time(time.Date(2026, 1, 1, 0, m, 0, 0, time.UTC)))
	}
	for s := range 7300 {
		add(sp.Duration(time.Duration(s) * time.Second))
	}
	return out
}
