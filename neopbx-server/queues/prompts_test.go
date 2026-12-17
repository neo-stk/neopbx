package queues

import (
	"slices"
	"sort"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// Every prompt the queue plays is in the catalogue in English and German,
// with exactly the values the queue gives it, so the prompt resolver can
// say it once the sound packs are installed.
func TestTheQueuesPromptsAreInTheCatalogue(t *testing.T) {
	cat, err := prompts.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []Prompt{
		{ID: PromptPosition, Vars: map[string]int64{"position": 3}},
		{ID: PromptPositionNext},
		{ID: PromptWaitMinutes, Vars: map[string]int64{"minutes": 4}},
		{ID: PromptWaitUnderMinute},
		{ID: PromptCallbackOffer, Key: "2"},
		{ID: PromptCallbackBooked},
		{ID: PromptFull},
		{ID: PromptNoAgents},
		{ID: PromptAgentLoggedIn},
		{ID: PromptAgentLoggedOut},
		{ID: PromptMobileOffer, Vars: map[string]int64{"queue": 801}, Key: "1"},
		{ID: PromptHoursClosed},
		{ID: "queue.still_busy"},
		{ID: "queue.thanks_for_waiting"},
		{ID: "queue.welcome"},
	} {
		entry := cat.Prompt(p.ID)
		if entry == nil {
			t.Errorf("%s is not in the catalogue", p.ID)
			continue
		}
		for _, lang := range []string{"en", "de"} {
			if !cat.Has(p.ID, lang) {
				t.Errorf("%s has no %s text", p.ID, lang)
			}
		}
		item := Items(p)[0]
		var sent, want []string
		for k := range item.Vars {
			sent = append(sent, k)
		}
		for k := range entry.Vars {
			want = append(want, k)
		}
		sort.Strings(sent)
		sort.Strings(want)
		if !slices.Equal(sent, want) {
			t.Errorf("%s gets the values %v, the catalogue wants %v", p.ID, sent, want)
		}
	}
}
