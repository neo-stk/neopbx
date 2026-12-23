package ivr

import (
	"hash/fnv"
	"sort"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// Item is one thing a menu says: a prompt of the catalogue, with the key
// it names ("For sales, press {key}."), or a recording (Media, a media
// URI Asterisk plays as it is).
type Item struct {
	Prompt string
	Key    string
	Media  string
	// Extension, KeyYes and KeyNext are the values of the directory's
	// prompts (dial by name).
	Extension       string
	KeyYes, KeyNext string
	// Set is the menu's prompt set, whose recordings win; 0 for its
	// department's.
	Set int64
	// Department is the menu's department.
	Department string
	// Company is the department whose announcements may play
	// (engine.Call.CompanyOf).
	Company string
}

// Speaker turns what a menu says into media URIs Asterisk plays, in the
// first of the languages that has each prompt. The prompts part
// (package prompts) is the real one; it resolves prompt keys to the
// sound packs and the recordings of the prompt sets. A prompt the
// speaker does not know is left out, so a menu still takes keys when a
// language has no sound pack.
type Speaker interface {
	Media(languages []string, items []Item) ([]string, error)
}

// SpeakerFunc is a Speaker as a function.
type SpeakerFunc func(languages []string, items []Item) ([]string, error)

// Media calls f.
func (f SpeakerFunc) Media(languages []string, items []Item) ([]string, error) {
	return f(languages, items)
}

// RecordingsOnly plays recordings and leaves every prompt out. It is the
// server's speaker until the prompts part is wired in: a menu then plays
// its uploaded greeting, or nothing and waits for a key.
var RecordingsOnly Speaker = SpeakerFunc(func(_ []string, items []Item) ([]string, error) {
	var out []string
	for _, it := range items {
		if it.Media != "" {
			out = append(out, it.Media)
		}
	}
	return out, nil
})

// ToneSpeaker is the speaker of tests: each prompt plays as a sound file
// of one tone, so a call test hears by frequency which prompt played.
// Tones maps a prompt to its frequency; a prompt without one takes one of
// Fallback by its name's hash. Dir is the folder of the tone files,
// named by frequency ("2800" for 2800 Hz), which the test puts there.
type ToneSpeaker struct {
	Dir      string
	Tones    map[string]float64
	Fallback []float64
	// Language, when set, plays only prompts of the first language: a
	// test hears which language the menu chose. A prompt then takes the
	// tone of "<language>:<prompt>" when Tones has one.
	Language bool
}

// Tone is the frequency a prompt plays at.
func (t ToneSpeaker) Tone(languages []string, prompt string) float64 {
	if t.Language && len(languages) > 0 {
		if hz, ok := t.Tones[languages[0]+":"+prompt]; ok {
			return hz
		}
	}
	if hz, ok := t.Tones[prompt]; ok {
		return hz
	}
	if len(t.Fallback) == 0 {
		return 0
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(prompt))
	return t.Fallback[int(h.Sum32())%len(t.Fallback)]
}

// Media plays each prompt as its tone file and each recording as it is.
func (t ToneSpeaker) Media(languages []string, items []Item) ([]string, error) {
	var out []string
	for _, it := range items {
		if it.Media != "" {
			out = append(out, it.Media)
			continue
		}
		if hz := t.Tone(languages, it.Prompt); hz > 0 {
			out = append(out, "sound:"+t.Dir+"/"+formatHz(hz))
		}
	}
	return out, nil
}

// Frequencies lists every frequency the speaker can play, for the test
// to make the files.
func (t ToneSpeaker) Frequencies() []float64 {
	seen := map[float64]bool{}
	var out []float64
	for _, hz := range t.Tones {
		if !seen[hz] {
			seen[hz] = true
			out = append(out, hz)
		}
	}
	for _, hz := range t.Fallback {
		if !seen[hz] {
			seen[hz] = true
			out = append(out, hz)
		}
	}
	sort.Float64s(out)
	return out
}

func formatHz(hz float64) string {
	n := int(hz)
	digits := []byte{}
	if n == 0 {
		return "0"
	}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// PromptSpeaker speaks the prompts of the catalogue from the server's
// sound packs and prompt sets (package prompts). Each prompt is resolved
// on its own, so one a language lacks is left out and the rest still
// play.
type PromptSpeaker struct {
	Library *prompts.Library
	// Set is the prompt set whose recordings win; 0 for none.
	Set int64
}

// Media resolves the items in the first language that has each.
func (p PromptSpeaker) Media(languages []string, items []Item) ([]string, error) {
	var out []string
	for _, it := range items {
		if it.Media != "" {
			out = append(out, it.Media)
			continue
		}
		vars := map[string]prompts.Value{}
		for name, key := range map[string]string{"key": it.Key, "key_yes": it.KeyYes, "key_next": it.KeyNext} {
			if key != "" {
				vars[name] = prompts.Key(key)
			}
		}
		if it.Extension != "" {
			vars["extension"] = prompts.Digits(it.Extension)
		}
		set := p.Set
		if it.Set != 0 {
			set = it.Set
		}
		media, _, err := p.Library.Media(prompts.Request{Items: []prompts.Item{prompts.Say(it.Prompt, vars)},
			Languages: languages, Set: set, Department: it.Department, Company: it.Company, Now: time.Now()})
		if err != nil {
			continue
		}
		out = append(out, media...)
	}
	return out, nil
}
