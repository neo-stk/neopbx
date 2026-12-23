package callflows

import (
	"sort"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// PromptSpeaker speaks the prompts of the catalogue from the server's
// sound packs and prompt sets (package prompts). Each prompt is resolved
// on its own, so one a language lacks is left out and the rest still play.
type PromptSpeaker struct {
	Library *prompts.Library
	// Set is the prompt set whose recordings win; 0 for none.
	Set int64
}

// Media resolves the items.
func (p PromptSpeaker) Media(languages []string, items []SayItem, now time.Time) ([]string, error) {
	var out []string
	for _, it := range items {
		if it.Media != "" {
			out = append(out, it.Media)
			continue
		}
		var kinds map[string]string
		if _, own := prompts.AnnouncementID(it.Prompt); !own {
			pr := p.Library.Catalogue.Prompt(it.Prompt)
			if pr == nil {
				continue
			}
			kinds = pr.Vars
		}
		vars := map[string]prompts.Value{}
		ok := true
		for name, kind := range kinds {
			v, given := it.Values[name]
			if !given {
				ok = false
				break
			}
			pv, good := promptValue(kind, v)
			if !good {
				ok = false
				break
			}
			vars[name] = pv
		}
		if !ok {
			continue
		}
		media, _, err := p.Library.Media(prompts.Request{Items: []prompts.Item{prompts.Say(it.Prompt, vars)},
			Languages: languages, Set: p.Set, Department: it.Department, Company: it.Company, Now: now})
		if err != nil {
			continue
		}
		out = append(out, media...)
	}
	return out, nil
}

// promptValue turns a value of the flow into a placeholder's value of the
// catalogue's type. A date is "2027-03-07", a time "14:30", a duration a
// number of seconds.
func promptValue(kind string, v expr.Value) (prompts.Value, bool) {
	text := v.Text()
	switch kind {
	case prompts.VarNumber:
		n, err := expr.Convert(v, expr.Number)
		if err != nil {
			return prompts.Value{}, false
		}
		return prompts.Number(int64(n.Number())), true
	case prompts.VarDigits:
		return prompts.Digits(text), true
	case prompts.VarPhone:
		return prompts.Phone(text), true
	case prompts.VarKey:
		return prompts.Key(text), true
	case prompts.VarDate:
		t, err := time.Parse("2006-01-02", text)
		return prompts.Date(t), err == nil
	case prompts.VarTime:
		t, err := time.Parse("15:04", text)
		return prompts.Time(t), err == nil
	case prompts.VarDuration:
		n, err := expr.Convert(v, expr.Number)
		if err != nil {
			return prompts.Value{}, false
		}
		return prompts.Duration(time.Duration(n.Number()) * time.Second), true
	case prompts.VarPrompt:
		return prompts.PromptValue(text), true
	case prompts.VarMedia:
		return prompts.Media(text), true
	}
	return prompts.Value{}, false
}

// ToneSpeaker is the speaker of tests: each prompt plays as a sound file
// of one tone, so a call test hears by frequency which prompt played.
// Tones maps a prompt to its frequency, or "language:prompt" for one
// language, so a test also hears which language spoke; a prompt without
// one plays nothing. Dir is the folder of the tone files, named by
// frequency.
type ToneSpeaker struct {
	Dir   string
	Tones map[string]float64
}

// Media plays each prompt as its tone file in the first language that has
// one, else its tone for every language, and media as it is.
func (t ToneSpeaker) Media(languages []string, items []SayItem, _ time.Time) ([]string, error) {
	var out []string
	for _, it := range items {
		if it.Media != "" {
			out = append(out, it.Media)
			continue
		}
		hz, ok := 0.0, false
		for _, l := range languages {
			if hz, ok = t.Tones[l+":"+it.Prompt]; ok {
				break
			}
		}
		if !ok {
			hz, ok = t.Tones[it.Prompt]
		}
		if ok {
			out = append(out, "sound:"+t.Dir+"/"+strconv.Itoa(int(hz)))
		}
	}
	return out, nil
}

// Frequencies lists every frequency the speaker plays.
func (t ToneSpeaker) Frequencies() []float64 {
	var out []float64
	seen := map[float64]bool{}
	for _, hz := range t.Tones {
		if !seen[hz] {
			seen[hz] = true
			out = append(out, hz)
		}
	}
	sort.Float64s(out)
	return out
}

// PromptsOf is the check's question about prompts, answered from a
// catalogue: a prompt's placeholders and their types.
func PromptsOf(c *prompts.Catalogue) func(key string) (map[string]string, bool) {
	return func(key string) (map[string]string, bool) {
		p := c.Prompt(key)
		if p == nil {
			return nil, false
		}
		out := map[string]string{}
		for k, v := range p.Vars {
			out[k] = v
		}
		return out, true
	}
}
