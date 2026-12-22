package prompts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

// The language order the resolver uses, first match wins:
//
//  1. the call's language: what the caller chose in a menu, or what the
//     number they called or the trunk says;
//  2. the extension's language, for prompts a user hears (voicemail menu,
//     feature codes) or that are about a user (their greeting);
//  3. the department's language;
//  4. the server's default language;
//  5. English, which every server has.
//
// Languages builds that list; empty entries are skipped, regional codes
// count as their language ("de-AT" is "de").
func Languages(call, extension, department, server string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range []string{call, extension, department, server, "en"} {
		l = strings.ToLower(strings.TrimSpace(l))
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

// CustomKey names a custom recording: a prompt set, a language and a sound.
type CustomKey struct {
	Set      int64
	Language string
	Sound    string
}

// Library is what the server plays: the catalogue, the installed sound
// packs and the custom recordings of each prompt set. It is safe for use
// by many goroutines.
type Library struct {
	Catalogue *Catalogue

	mu     sync.RWMutex
	packs  map[string]*pack.Installed // prompt pack by language
	music  []*pack.Installed
	custom map[CustomKey]string // path without extension
	// sets says which prompt set speaks for a request.
	sets Sets
	// announcements are the admins' own, by id.
	announcements map[string]Announcement
	// changed are called after the packs or the recordings changed.
	changed []func()
}

// OnChange calls f after the installed packs or the recordings changed,
// outside the library's lock.
func (l *Library) OnChange(f func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.changed = append(l.changed, f)
}

func (l *Library) notify() {
	l.mu.RLock()
	fs := slices.Clone(l.changed)
	l.mu.RUnlock()
	for _, f := range fs {
		f()
	}
}

// NewLibrary returns a library without packs.
func NewLibrary(c *Catalogue) *Library {
	return &Library{Catalogue: c, packs: map[string]*pack.Installed{}, custom: map[CustomKey]string{}}
}

// SetPacks replaces the installed packs. When two prompt packs have the
// same language, the one with more sounds wins (then the name decides),
// so a choice is stable.
func (l *Library) SetPacks(list []*pack.Installed) {
	packs := map[string]*pack.Installed{}
	var music []*pack.Installed
	for _, p := range list {
		m := p.Manifest
		switch m.Kind {
		case pack.KindMusic:
			music = append(music, p)
		case pack.KindPrompts:
			if have, ok := packs[m.Language]; ok {
				hm := have.Manifest
				if len(hm.Sounds) > len(m.Sounds) || (len(hm.Sounds) == len(m.Sounds) && hm.Name < m.Name) {
					continue
				}
			}
			packs[m.Language] = p
		}
	}
	sort.Slice(music, func(i, j int) bool { return music[i].Manifest.Name < music[j].Manifest.Name })
	l.mu.Lock()
	l.packs, l.music = packs, music
	l.mu.Unlock()
	l.notify()
}

// SetCustom replaces the custom recordings.
func (l *Library) SetCustom(m map[CustomKey]string) { l.SetRecordings(m, Sets{}) }

// Sets says which prompt set speaks for a request that names none, and
// whose the sets are.
type Sets struct {
	// Standard is the default set, 0 for none.
	Standard int64
	// Departments and Extensions are the sets they chose, by their id.
	Departments map[string]int64
	Extensions  map[string]int64
	// MultiCompany plays a set only for the department it belongs to
	// (Owners), however it came to be named; the default set then speaks
	// for nobody who did not choose it.
	MultiCompany bool
	// Owners is the department of every set there is, by the set's id.
	Owners map[int64]string
}

// pick is the set that speaks for a request: the one it names, its
// extension's, its department's, then the default set; 0 for the packs
// alone. A set that was deleted (one Owners does not know) gives way to the
// next one, also while a menu or a queue still names it from memory.
func (s Sets) pick(req Request) int64 {
	for _, set := range []int64{req.Set, s.Extensions[req.Extension], s.Departments[req.Department]} {
		owner, known := s.Owners[set]
		if set == 0 || !known && s.Owners != nil {
			continue
		}
		if !s.MultiCompany || req.Department != "" && owner == req.Department {
			return set
		}
	}
	if s.MultiCompany {
		return 0
	}
	return s.Standard
}

// SeparateCompanies plays from now on no company's set to another's
// callers, before anything is read again.
func (l *Library) SeparateCompanies() {
	l.mu.Lock()
	l.sets.MultiCompany = true
	l.mu.Unlock()
	l.notify()
}

// SetRecordings replaces the custom recordings and says which set speaks
// for whom. The library keeps the maps of sets.
func (l *Library) SetRecordings(m map[CustomKey]string, sets Sets) {
	c := make(map[CustomKey]string, len(m))
	for k, v := range m {
		c[k] = v
	}
	l.mu.Lock()
	l.custom, l.sets = c, sets
	l.mu.Unlock()
	l.notify()
}

// Pack returns the prompt pack of a language, nil for none.
func (l *Library) Pack(lang string) *pack.Installed {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.packs[lang]
}

// Packs lists every installed pack: prompts by language, then music.
func (l *Library) Packs() []*pack.Installed {
	l.mu.RLock()
	defer l.mu.RUnlock()
	langs := make([]string, 0, len(l.packs))
	for lang := range l.packs {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	out := make([]*pack.Installed, 0, len(langs)+len(l.music))
	for _, lang := range langs {
		out = append(out, l.packs[lang])
	}
	return append(out, l.music...)
}

// Music lists the installed music packs.
func (l *Library) Music() []*pack.Installed {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]*pack.Installed(nil), l.music...)
}

// Custom returns the file of a custom recording, without extension.
func (l *Library) Custom(set int64, lang, sound string) (string, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	p, ok := l.custom[CustomKey{set, lang, sound}]
	return p, ok
}

// Source says where a sound comes from.
type Source string

// Sources of a sound.
const (
	SourceCustom  Source = "custom"
	SourcePack    Source = "pack"
	SourceMissing Source = "missing"
)

// File is the file of one sound in a set and a language: a custom
// recording, else the pack's. The path has no extension.
func (l *Library) File(set int64, lang, sound string) (string, Source) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if p, ok := l.custom[CustomKey{set, lang, sound}]; ok {
		return p, SourceCustom
	}
	if p := l.packs[lang]; p != nil && p.Manifest.Sound(sound) != nil {
		return p.Path(sound), SourcePack
	}
	return "", SourceMissing
}

// Length is how long a media reference of Media plays, by its pack's
// manifest; false for one that is no sound of an installed pack (a custom
// recording, a tone).
func (l *Library) Length(media string) (time.Duration, bool) {
	path, ok := strings.CutPrefix(media, "sound:")
	if !ok {
		return 0, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, p := range l.packs {
		if !strings.HasPrefix(path, p.Dir) {
			continue
		}
		for _, s := range p.Manifest.Sounds {
			if p.Path(s.ID) == path {
				return time.Duration(s.DurationMS) * time.Millisecond, true
			}
		}
	}
	return 0, false
}

// Item is one prompt to play, with the values of its placeholders.
type Item struct {
	Key  string
	Vars map[string]Value
}

// Say is an Item for key with its values.
func Say(key string, vars map[string]Value) Item { return Item{Key: key, Vars: vars} }

// Request asks for the media of prompts.
type Request struct {
	Items []Item
	// Languages in order of preference (see Languages).
	Languages []string
	// Set is the prompt set whose custom recordings win; 0 for the one of
	// the extension, the department or the server (Sets).
	Set int64
	// Department is whose prompts play: the menu's, the queue's, the box's
	// or the call's department.
	Department string
	// Extension is the extension that hears the prompts or that they are
	// about, "" for none.
	Extension string
	// Company is the department whose announcements may play, set in
	// multi-company mode; "" plays every department's.
	Company string
	// Now is when dates are seen from, in the caller's time zone.
	Now time.Time
}

// ErrNoSound says no language of the request has every sound the prompts
// need.
var ErrNoSound = errors.New("prompts: no language has every sound")

// Media turns prompts into media references for Asterisk, "sound:" and
// the absolute path of each file without its extension; Asterisk picks
// the format that suits the call. All items play in one language: the
// first of the request's that has every sound they need, so a sentence
// never switches language half way. An announcement plays the recording
// that suits the caller best and never keeps the prompts around it from
// playing.
func (l *Library) Media(req Request) ([]string, string, error) {
	l.mu.RLock()
	req.Set = l.sets.pick(req)
	l.mu.RUnlock()
	var problems []string
	for _, lang := range req.Languages {
		media, missing, err := l.mediaIn(req, lang)
		if err != nil {
			return nil, "", err
		}
		if len(missing) == 0 && len(media) == 0 && len(req.Items) > 0 {
			return nil, "", fmt.Errorf("%w: the announcement has no recording to play here", ErrNoSound)
		}
		if len(missing) == 0 {
			return media, lang, nil
		}
		problems = append(problems, fmt.Sprintf("%s lacks %s", lang, strings.Join(missing, ", ")))
	}
	return nil, "", fmt.Errorf("%w: %s", ErrNoSound, strings.Join(problems, "; "))
}

func (l *Library) mediaIn(req Request, lang string) ([]string, []string, error) {
	var media, missing []string
	for _, it := range req.Items {
		if path, ok, known := l.announcement(it.Key, req.Languages, req.Company); known {
			if ok {
				media = append(media, "sound:"+path)
			}
			continue
		}
		if !l.Catalogue.Has(it.Key, lang) {
			if l.Catalogue.Prompt(it.Key) == nil {
				return nil, nil, &Error{Key: it.Key, Language: lang, Reason: "no such prompt"}
			}
			missing = append(missing, it.Key)
			continue
		}
		parts, err := l.Catalogue.Expand(lang, it.Key, it.Vars, req.Now)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range parts {
			if p.Media != "" {
				media = append(media, p.Media)
				continue
			}
			path, src := l.File(req.Set, lang, p.Sound)
			if src == SourceMissing {
				missing = append(missing, p.Sound)
				continue
			}
			media = append(media, "sound:"+path)
		}
	}
	return media, missing, nil
}

// Check lists, per installed prompt pack, the sounds of its language the
// pack lacks, and checks that a sample of its files exists on disk.
func (l *Library) Check() map[string][]string {
	out := map[string][]string{}
	for _, p := range l.Packs() {
		m := p.Manifest
		if m.Kind != pack.KindPrompts {
			continue
		}
		var missing []string
		for _, s := range l.Catalogue.Sounds(m.Language) {
			if m.Sound(s.ID) == nil {
				missing = append(missing, s.ID)
			}
		}
		if len(m.Sounds) > 0 {
			if _, err := os.Stat(p.Path(m.Sounds[0].ID) + "." + m.Formats[0]); err != nil {
				missing = append(missing, "(files: "+filepath.Base(p.Dir)+")")
			}
		}
		if len(missing) > 0 {
			out[m.Name] = missing
		}
	}
	return out
}
