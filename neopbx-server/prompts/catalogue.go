// Package prompts is the catalogue of everything the phone system says,
// and the resolver that turns a prompt into files Asterisk plays.
//
// The catalogue is data in this folder:
//
//   - catalogue.json lists every prompt: its key, its group, what it is
//     for, the placeholders it takes and the languages it exists in. A
//     prompt is a spoken text or a tone.
//   - lang/<language>.json holds the texts, written for the ear. A text may
//     hold placeholders, {count} or {count:f}, which are spoken at run time
//     from the building blocks of the say.* prompts (package say). A
//     prompt whose text depends on a count has a "one" and an "other" form.
//   - lexicon/<language>.json says how the voice should pronounce words
//     it gets wrong; it changes only what the text-to-speech engine reads.
//
// The sound packs (cmd/soundpack) render every text of a language to
// sound files. A text with placeholders is cut at each placeholder, and
// each piece is its own sound: "Sie haben {count:f} neue Nachricht." is
// "Sie haben" and "neue Nachricht.", with the count between them.
package prompts

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/prompts/say"
)

//go:embed catalogue.json lang/*.json lexicon/*.json
var files embed.FS

// Var types a placeholder can have.
const (
	VarNumber   = "number"   // a whole number; German takes the form m or f
	VarDigits   = "digits"   // digit by digit
	VarPhone    = "phone"    // a phone number, digit by digit
	VarKey      = "key"      // one key of the keypad
	VarDate     = "date"     // a date seen from today
	VarTime     = "time"     // a time of day
	VarDuration = "duration" // hours, minutes and seconds
	VarPrompt   = "prompt"   // another prompt of the catalogue
	VarMedia    = "media"    // a recording, such as a person's recorded name
)

var varTypes = []string{VarNumber, VarDigits, VarPhone, VarKey, VarDate, VarTime, VarDuration, VarPrompt, VarMedia}

// Plural forms of the catalogue languages (English and German both use
// CLDR's one and other).
const (
	PluralOne   = "one"
	PluralOther = "other"
)

// Group is a group of prompts, by feature.
type Group struct {
	Name  string `json:"name"`
	About string `json:"about"`
}

// ToneSpec makes a tone from its parts: each part is a pause or one or
// more frequencies played together.
type ToneSpec struct {
	Parts []TonePart `json:"parts"`
}

// TonePart is one part of a tone.
type TonePart struct {
	Hz []float64 `json:"hz,omitempty"`
	MS int       `json:"ms"`
}

// Prompt is one entry of the catalogue.
type Prompt struct {
	Key   string `json:"id"`
	Group string `json:"group"`
	About string `json:"about"`
	// Vars maps each placeholder to its type.
	Vars map[string]string `json:"vars,omitempty"`
	// Plural names the number placeholder whose value picks the form.
	Plural string `json:"plural,omitempty"`
	// Languages limits the prompt to some languages; empty means every
	// language of the catalogue.
	Languages []string `json:"languages,omitempty"`
	// Tone makes the prompt a tone instead of speech. It sounds the same
	// in every language.
	Tone *ToneSpec `json:"tone,omitempty"`
}

// Text is a prompt's text in one language: one form, or a form per
// plural category.
type Text struct {
	// Forms maps "" (a text without plural forms), or "one" and "other",
	// to the text.
	Forms map[string]string
}

// UnmarshalJSON reads a string or an object of plural forms.
func (t *Text) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		t.Forms = map[string]string{"": s}
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("a text is a string or an object of plural forms")
	}
	t.Forms = m
	return nil
}

// FormNames are the text's forms in a fixed order.
func (t Text) FormNames() []string {
	names := make([]string, 0, len(t.Forms))
	for f := range t.Forms {
		names = append(names, f)
	}
	sort.Strings(names)
	return names
}

// Catalogue is the loaded catalogue.
type Catalogue struct {
	Languages []string
	Groups    []Group
	Prompts   []*Prompt
	byKey     map[string]*Prompt
	texts     map[string]map[string]Text
	lexicons  map[string]map[string]string
}

// Prompt returns the prompt with key, nil for none.
func (c *Catalogue) Prompt(key string) *Prompt { return c.byKey[key] }

// Has reports whether the prompt exists in lang.
func (c *Catalogue) Has(key, lang string) bool {
	p := c.byKey[key]
	return p != nil && c.inLanguage(p, lang)
}

func (c *Catalogue) inLanguage(p *Prompt, lang string) bool {
	if !slices.Contains(c.Languages, lang) {
		return false
	}
	return len(p.Languages) == 0 || slices.Contains(p.Languages, lang)
}

// Text returns a prompt's text in lang.
func (c *Catalogue) Text(key, lang string) (Text, bool) {
	t, ok := c.texts[lang][key]
	return t, ok
}

// Lexicon returns the pronunciation lexicon of lang: a word and how the
// voice should read it.
func (c *Catalogue) Lexicon(lang string) map[string]string { return c.lexicons[lang] }

// PromptsIn lists the prompts of lang in catalogue order.
func (c *Catalogue) PromptsIn(lang string) []*Prompt {
	var out []*Prompt
	for _, p := range c.Prompts {
		if c.inLanguage(p, lang) {
			out = append(out, p)
		}
	}
	return out
}

var (
	reKey         = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)
	reGroup       = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	reLanguage    = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)
	rePlaceholder = regexp.MustCompile(`\{([^{}]*)\}`)
	reVarName     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// Load reads the catalogue built into the binary.
func Load() (*Catalogue, error) { return LoadFS(files) }

// MustLoad is Load for package initialisation and tests.
func MustLoad() *Catalogue {
	c, err := Load()
	if err != nil {
		panic(err)
	}
	return c
}

// LoadFS reads a catalogue from fsys (catalogue.json, lang/, lexicon/)
// and checks it with Check.
func LoadFS(fsys fs.FS) (*Catalogue, error) {
	var raw struct {
		Languages []string  `json:"languages"`
		Groups    []Group   `json:"groups"`
		Prompts   []*Prompt `json:"prompts"`
	}
	if err := readJSON(fsys, "catalogue.json", &raw); err != nil {
		return nil, err
	}
	c := &Catalogue{
		Languages: raw.Languages, Groups: raw.Groups, Prompts: raw.Prompts,
		byKey: map[string]*Prompt{}, texts: map[string]map[string]Text{}, lexicons: map[string]map[string]string{},
	}
	for _, p := range c.Prompts {
		if _, dup := c.byKey[p.Key]; !dup {
			c.byKey[p.Key] = p
		}
	}
	for _, lang := range c.Languages {
		texts := map[string]Text{}
		if err := readJSON(fsys, "lang/"+lang+".json", &texts); err != nil {
			return nil, err
		}
		c.texts[lang] = texts
		lex := map[string]string{}
		if err := readJSON(fsys, "lexicon/"+lang+".json", &lex); err != nil {
			return nil, err
		}
		c.lexicons[lang] = lex
	}
	if problems := c.Check(); len(problems) > 0 {
		return nil, fmt.Errorf("prompts: the catalogue has %d problems:\n%s", len(problems), strings.Join(problems, "\n"))
	}
	return c, nil
}

func readJSON(fsys fs.FS, name string, v any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("prompts: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("prompts: %s: %w", name, err)
	}
	return nil
}

// Check lists everything wrong with the catalogue: a prompt without a
// text in one of its languages, a text no prompt asks for, placeholders
// that differ from the prompt's, digits written as figures (the voice
// would read them its own way), plural forms that are missing, a key a
// speaker uses that the catalogue lacks. Every language must have a
// speaker.
func (c *Catalogue) Check() []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	groups := map[string]bool{}
	for _, g := range c.Groups {
		if !reGroup.MatchString(g.Name) || groups[g.Name] {
			add("group %q: the name is malformed or there twice", g.Name)
		}
		groups[g.Name] = true
		if strings.TrimSpace(g.About) == "" {
			add("group %s: no about", g.Name)
		}
	}
	for _, lang := range c.Languages {
		if !reLanguage.MatchString(lang) {
			add("language %q is malformed", lang)
		}
		if say.For(lang) == nil {
			add("language %s has no speaker in package say", lang)
		}
	}
	seen := map[string]bool{}
	for _, p := range c.Prompts {
		if !reKey.MatchString(p.Key) || len(p.Key) > 80 {
			add("prompt %q: the key is malformed", p.Key)
		}
		if seen[p.Key] {
			add("prompt %s is there twice", p.Key)
		}
		seen[p.Key] = true
		if !groups[p.Group] {
			add("prompt %s: no group %q", p.Key, p.Group)
		}
		if strings.TrimSpace(p.About) == "" {
			add("prompt %s: no about", p.Key)
		}
		for _, l := range p.Languages {
			if !slices.Contains(c.Languages, l) {
				add("prompt %s: language %q is not in the catalogue", p.Key, l)
			}
		}
		for name, typ := range p.Vars {
			if !reVarName.MatchString(name) || !slices.Contains(varTypes, typ) {
				add("prompt %s: placeholder %q of type %q", p.Key, name, typ)
			}
		}
		if p.Plural != "" && p.Vars[p.Plural] != VarNumber {
			add("prompt %s: the plural placeholder %q is not a number", p.Key, p.Plural)
		}
		if p.Tone != nil {
			if len(p.Vars) > 0 || p.Plural != "" || len(p.Languages) > 0 {
				add("prompt %s: a tone takes no placeholders, plural or languages", p.Key)
			}
			total := 0
			for _, part := range p.Tone.Parts {
				total += part.MS
				if part.MS <= 0 || part.MS > 5000 {
					add("prompt %s: a tone part of %d ms", p.Key, part.MS)
				}
				for _, hz := range part.Hz {
					if hz < 50 || hz > 3800 {
						add("prompt %s: %g Hz does not pass a phone line", p.Key, hz)
					}
				}
			}
			if total == 0 {
				add("prompt %s: the tone is empty", p.Key)
			}
			for _, lang := range c.Languages {
				if _, ok := c.texts[lang][p.Key]; ok {
					add("prompt %s: a tone has no text, but lang/%s.json has one", p.Key, lang)
				}
			}
			continue
		}
		for _, lang := range c.Languages {
			t, ok := c.texts[lang][p.Key]
			if !c.inLanguage(p, lang) {
				if ok {
					add("prompt %s is not in %s, but lang/%s.json has a text", p.Key, lang, lang)
				}
				continue
			}
			if !ok {
				add("prompt %s has no text in %s", p.Key, lang)
				continue
			}
			out = append(out, c.checkText(p, lang, t)...)
		}
	}
	for _, lang := range c.Languages {
		if sp := say.For(lang); sp != nil {
			for _, key := range speakerKeys(sp) {
				if _, ok := c.texts[lang][key]; !ok || !c.Has(key, lang) {
					add("the %s speaker says %s, which is no prompt in %s", lang, key, lang)
				}
			}
		}
		for key := range c.texts[lang] {
			if !seen[key] {
				add("lang/%s.json: %s is no prompt of the catalogue", lang, key)
			}
		}
		for word, spoken := range c.lexicons[lang] {
			if strings.TrimSpace(word) == "" || strings.TrimSpace(spoken) == "" || strings.ContainsAny(word, " \t") {
				add("lexicon/%s.json: %q is not one word with a pronunciation", lang, word)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (c *Catalogue) checkText(p *Prompt, lang string, t Text) []string {
	var out []string
	add := func(format string, args ...any) {
		out = append(out, fmt.Sprintf("prompt %s in %s: ", p.Key, lang)+fmt.Sprintf(format, args...))
	}
	want := []string{""}
	if p.Plural != "" {
		want = []string{PluralOne, PluralOther}
	}
	if got := t.FormNames(); !slices.Equal(got, want) {
		add("forms %q, want %q", got, want)
	}
	for form, text := range t.Forms {
		if strings.TrimSpace(text) != text || text == "" || strings.Contains(text, "  ") {
			add("the text %q is empty or has extra spaces", text)
		}
		if strings.ContainsAny(text, "0123456789") {
			add("the text %q holds figures; write the words or use a placeholder", text)
		}
		used := map[string]bool{}
		for _, m := range rePlaceholder.FindAllStringSubmatch(text, -1) {
			name, gform, _ := strings.Cut(m[1], ":")
			typ, ok := p.Vars[name]
			if !ok {
				add("form %q: placeholder {%s} is not one of the prompt's", form, m[1])
				continue
			}
			if used[name] {
				add("form %q: placeholder {%s} is there twice", form, name)
			}
			used[name] = true
			if gform != "" {
				if typ != VarNumber {
					add("form %q: {%s} takes no form", form, m[1])
				} else if _, err := say.GenderOf(gform); err != nil {
					add("form %q: {%s}: %v", form, m[1], err)
				}
			}
		}
		for name := range p.Vars {
			if !used[name] {
				add("form %q: placeholder {%s} is missing", form, name)
			}
		}
		rest := rePlaceholder.ReplaceAllString(text, "")
		if strings.ContainsAny(rest, "{}") {
			add("form %q: a brace without its pair", form)
		}
	}
	return out
}
