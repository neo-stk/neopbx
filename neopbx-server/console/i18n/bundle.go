// Package i18n holds the console's texts: the language files
// console/static/files/lang/<code>.json, the language a request gets, and
// the texts the server writes itself (kit.T).
//
// A language file is one JSON object. Its members are objects or texts;
// a text is found by its dot path ("common.save"). The object "meta"
// names the language ("lang", "name", "native_name", "direction"). A text
// may hold placeholders, {name}, which T fills. A count text has its
// "other" form under its key and the language's other forms next to it
// as key#zero, key#one, key#two, key#few and key#many (CLDR plural
// categories, package humanize).
//
// English is the fallback: a key a language lacks is the English text,
// and a key English lacks too is the key itself.
package i18n

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/neo-stk/neopbx/neopbx-server/humanize"
)

// Language is one language the console can be in.
type Language struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	NativeName string `json:"native_name"`
	RTL        bool   `json:"rtl"`
}

// Languages are the 26 languages of the console, in this order in lists.
// A file whose code is not here is not loaded.
var Languages = []Language{
	{"en", "English", "English", false},
	{"de", "German", "Deutsch", false},
	{"ar", "Arabic", "العربية", true},
	{"cs", "Czech", "Čeština", false},
	{"da", "Danish", "Dansk", false},
	{"es", "Spanish", "Español", false},
	{"fi", "Finnish", "Suomi", false},
	{"fr", "French", "Français", false},
	{"hi", "Hindi", "हिन्दी", false},
	{"hu", "Hungarian", "Magyar", false},
	{"id", "Indonesian", "Bahasa Indonesia", false},
	{"it", "Italian", "Italiano", false},
	{"ja", "Japanese", "日本語", false},
	{"ko", "Korean", "한국어", false},
	{"nb", "Norwegian", "Norsk", false},
	{"nl", "Dutch", "Nederlands", false},
	{"pl", "Polish", "Polski", false},
	{"pt", "Portuguese", "Português", false},
	{"ro", "Romanian", "Română", false},
	{"sv", "Swedish", "Svenska", false},
	{"th", "Thai", "ไทย", false},
	{"tr", "Turkish", "Türkçe", false},
	{"uk", "Ukrainian", "Українська", false},
	{"vi", "Vietnamese", "Tiếng Việt", false},
	{"zh", "Chinese", "中文", false},
	{"zh-TW", "Chinese (Traditional)", "繁體中文", false},
}

// Fallback is the language every other one falls back to.
const Fallback = "en"

// Known reports whether code is one of Languages.
func Known(code string) bool {
	_, ok := languageOf(code)
	return ok
}

func languageOf(code string) (Language, bool) {
	for _, l := range Languages {
		if l.Code == code {
			return l, true
		}
	}
	return Language{}, false
}

// pluralCategories are the forms a count text may add after "#".
var pluralCategories = map[string]bool{"zero": true, "one": true, "two": true, "few": true, "many": true}

// PluralForm reports whether key is a plural form (key#few), which is no
// key of its own: checks of the files compare keys without them.
func PluralForm(key string) bool {
	_, form, ok := strings.Cut(key, "#")
	return ok && pluralCategories[form]
}

// language is one loaded file.
type language struct {
	// texts are the file's texts by dot path.
	texts map[string]string
	// tree is the file as read, for the strings endpoint.
	tree map[string]any
	// strings is the tree merged over English, as JSON, and its revision.
	strings  []byte
	revision string
}

// Bundle is the loaded languages. It is safe for concurrent use; Load
// replaces what it holds.
type Bundle struct {
	fsys fs.FS

	mu    sync.RWMutex
	langs map[string]*language
	// def is the language of a request that names none (SetDefault)
	def string
	// overrides are texts an admin changed, by language and key (package
	// mailtemplates); they win over the file of their language.
	overrides map[string]map[string]string
}

// SetOverrides replaces the changed texts of one language. A key without
// a changed text keeps the file's.
func (b *Bundle) SetOverrides(code string, texts map[string]string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.overrides == nil {
		b.overrides = map[string]map[string]string{}
	}
	if len(texts) == 0 {
		delete(b.overrides, code)
		return
	}
	copied := make(map[string]string, len(texts))
	for k, v := range texts {
		copied[k] = v
	}
	b.overrides[code] = copied
}

// FileText is a key's text in a language file, without the changes of
// SetOverrides; ok is false when that file lacks it.
func (b *Bundle) FileText(code, key string) (string, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if lang := b.langs[code]; lang != nil {
		text, ok := lang.texts[key]
		return text, ok
	}
	return "", false
}

// SetDefault sets the language of a request that names none: the server's
// default language, which Settings › General can change while the server
// runs.
func (b *Bundle) SetDefault(code string) {
	b.mu.Lock()
	b.def = code
	b.mu.Unlock()
}

// Default is the language SetDefault set, "" before.
func (b *Bundle) Default() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.def
}

// New returns a bundle that reads <code>.json files from fsys. Call Load.
func New(fsys fs.FS) *Bundle {
	return &Bundle{fsys: fsys, langs: map[string]*language{}}
}

// Copy returns a bundle with the languages b loaded and a default of its
// own. The loaded languages are shared, which is safe because Load
// replaces them instead of changing them; a server that sets its default
// language then does not change b's.
func (b *Bundle) Copy() *Bundle {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return &Bundle{fsys: b.fsys, langs: b.langs, def: b.def}
}

// Load reads every known language's file that exists. A file that does
// not parse, is no object or holds a value that is neither text nor object
// is left out and named in the error; the others load. No files at all is
// no error: the server then answers with keys.
func (b *Bundle) Load() error {
	langs := map[string]*language{}
	var errs []error
	for _, l := range Languages {
		raw, err := fs.ReadFile(b.fsys, l.Code+".json")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("language %s: %w", l.Code, err))
			continue
		}
		lang, err := parse(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("language %s: %w", l.Code, err))
			continue
		}
		langs[l.Code] = lang
	}
	en := langs[Fallback]
	for _, lang := range langs {
		merged := lang.tree
		if en != nil && lang != en {
			merged = merge(en.tree, lang.tree)
		}
		body, err := json.Marshal(merged)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		sum := sha256.Sum256(body)
		lang.strings, lang.revision = body, hex.EncodeToString(sum[:])[:16]
	}
	b.mu.Lock()
	b.langs = langs
	b.mu.Unlock()
	return errors.Join(errs...)
}

func parse(raw []byte) (*language, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var tree map[string]any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, fmt.Errorf("not a JSON object: %w", err)
	}
	if tree == nil {
		return nil, errors.New("not a JSON object")
	}
	lang := &language{texts: map[string]string{}, tree: tree}
	if err := flatten(tree, "", lang.texts); err != nil {
		return nil, err
	}
	return lang, nil
}

func flatten(tree map[string]any, prefix string, out map[string]string) error {
	for k, v := range tree {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch x := v.(type) {
		case string:
			out[key] = x
		case map[string]any:
			if err := flatten(x, key, out); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s is neither a text nor an object", key)
		}
	}
	return nil
}

// merge is over laid on base: objects merge member by member, anything
// else in over replaces base.
func merge(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		if ov, ok := v.(map[string]any); ok {
			if bv, ok := out[k].(map[string]any); ok {
				out[k] = merge(bv, ov)
				continue
			}
		}
		out[k] = v
	}
	return out
}

// Has reports whether a language is loaded.
func (b *Bundle) Has(code string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	_, ok := b.langs[code]
	return ok
}

// Loaded lists the loaded languages in the order of Languages.
func (b *Bundle) Loaded() []Language {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var out []Language
	for _, l := range Languages {
		if _, ok := b.langs[l.Code]; ok {
			out = append(out, l)
		}
	}
	return out
}

// Keys lists the keys of a language, without plural forms, sorted.
func (b *Bundle) Keys(code string) []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	lang := b.langs[code]
	if lang == nil {
		return nil
	}
	var out []string
	for k := range lang.texts {
		if !PluralForm(k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// Strings is a language's texts merged over English, as JSON, and its
// revision (the first 16 hex digits of its SHA-256). ok is false for a
// language that is not loaded.
func (b *Bundle) Strings(code string) (body []byte, revision string, ok bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	lang := b.langs[code]
	if lang == nil {
		return nil, "", false
	}
	return lang.strings, lang.revision, true
}

// Vars are the values of a text's placeholders by name.
type Vars map[string]any

// T is the text of key in lang with its placeholders filled: lang's text,
// else the English one, else the key itself. A placeholder without a value
// in vars stays as written.
func (b *Bundle) T(lang, key string, vars Vars) string {
	text, _ := b.find(lang, key)
	return fill(text, vars)
}

// Plural is T for a count text: the form of key the CLDR plural category
// of count in lang picks (key#one, key#few), or key itself for "other" and
// for a form the file lacks. English is the fallback, with its own
// category of count. vars gets "count" set to count.
func (b *Bundle) Plural(lang, key string, count int64, vars Vars) string {
	filled := Vars{"count": count}
	for k, v := range vars {
		filled[k] = v
	}
	for _, code := range []string{lang, Fallback} {
		if !b.Has(code) {
			continue
		}
		if cat := humanize.PluralCategory(code, count); cat != "other" {
			if text, ok := b.text(code, key+"#"+cat); ok {
				return fill(text, filled)
			}
		}
		if text, ok := b.text(code, key); ok {
			return fill(text, filled)
		}
	}
	return fill(key, filled)
}

func (b *Bundle) text(code, key string) (string, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if text, ok := b.overrides[code][key]; ok {
		return text, true
	}
	if lang := b.langs[code]; lang != nil {
		text, ok := lang.texts[key]
		return text, ok
	}
	return "", false
}

func (b *Bundle) find(lang, key string) (string, bool) {
	if text, ok := b.text(lang, key); ok {
		return text, true
	}
	if text, ok := b.text(Fallback, key); ok {
		return text, true
	}
	return key, false
}

// fill replaces each {name} of text that vars has a value for, in one
// pass: a value that holds a placeholder is not filled again.
func fill(text string, vars Vars) string {
	if len(vars) == 0 || !strings.Contains(text, "{") {
		return text
	}
	var b strings.Builder
	for {
		open := strings.IndexByte(text, '{')
		if open < 0 {
			b.WriteString(text)
			return b.String()
		}
		end := strings.IndexByte(text[open:], '}')
		if end < 0 {
			b.WriteString(text)
			return b.String()
		}
		name := text[open+1 : open+end]
		b.WriteString(text[:open])
		if v, ok := vars[name]; ok {
			b.WriteString(valueText(v))
		} else {
			b.WriteString(text[open : open+end+1])
		}
		text = text[open+end+1:]
	}
}

func valueText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}
