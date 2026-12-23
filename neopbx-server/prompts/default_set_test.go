package prompts

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

// What names no set (a queue, voicemail, the failsafe) plays the default
// set's recordings; a set that is named plays its own only (#2679).
func TestTheDefaultSetSpeaksWhereNoSetIsNamed(t *testing.T) {
	c := MustLoad()
	lib := NewLibrary(c)
	lib.SetPacks([]*pack.Installed{installPack(t, c, t.TempDir(), "en")})
	const recording = "/media/custom/1/sound"
	lib.SetRecordings(map[CustomKey]string{{Set: 1, Language: "en", Sound: "queue.full"}: recording}, Sets{Standard: 1})
	for set, want := range map[int64]bool{0: true, 1: true, 2: false} {
		media, err := Player{Library: lib, Languages: []string{"en"}, Set: set}.Media(Say("queue.full", nil))
		if err != nil || len(media) != 1 {
			t.Fatalf("set %d: %v, %v", set, media, err)
		}
		if got := media[0] == "sound:"+recording; got != want {
			t.Errorf("set %d plays %v, want the default set's recording: %v", set, media, want)
		}
	}
}
