package ivr

import (
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/prompts"
)

func TestThePromptSpeakerLeavesOutWhatNoPackHasAndKeepsRecordings(t *testing.T) {
	cat, err := prompts.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := PromptSpeaker{Library: prompts.NewLibrary(cat)}
	media, err := p.Media([]string{"de", "en"}, []Item{{Prompt: "ivr.welcome"}, {Media: "sound:/r/ivr-1-default"}, {Prompt: "ivr.option_sales", Key: "1"}})
	if err != nil || len(media) != 1 || media[0] != "sound:/r/ivr-1-default" {
		t.Fatalf("%v %v", media, err)
	}
}
