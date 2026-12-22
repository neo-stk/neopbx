package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// A recording in the default set plays in what names no set, and stops the
// moment the server holds several companies: the set is one company's
// (#2679).
func TestTheDefaultSetsRecordingsPlayWhileTheServerIsOneCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lib := prompts.NewLibrary(prompts.MustLoad())
		m := media.New(t.TempDir(), db, lib)
		s := newServerWith(t, db, nil, func(o *Options) { o.Media = m })
		owner := s.setup()
		set, err := media.DefaultSet(t.Context(), db)
		if err != nil || set == 0 {
			t.Fatalf("the default set: %d, %v", set, err)
		}
		if err := db.InTx(t.Context(), func(tx *store.Tx) error {
			_, _, err := media.PutRecording(t.Context(), tx, set, media.Recording{Language: "en", SoundID: "queue.full",
				Folder: "custom/own", OriginalName: "x.wav", OriginalType: "audio/wav"}, 0, time.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := m.Reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		plays := func() bool {
			got, _ := prompts.Player{Library: lib, Languages: []string{"en"}}.Media(prompts.Say("queue.full", nil))
			return len(got) == 1 && strings.HasSuffix(got[0], "custom/own/sound")
		}
		if !plays() {
			t.Error("a queue does not play the default set's recording")
		}
		owner.stepUp(ownerPassword)
		for _, on := range []bool{true, false} {
			owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": on}).want(t, 200, "multi-company mode")
			if plays() == on {
				t.Errorf("multi-company mode %v: the default set's recording plays: %v", on, on)
			}
			list, _, err := media.ListSets(t.Context(), db, "1 = 1", nil, 10, 0)
			if err != nil || len(list) != 1 || list[0].PlaysUnnamed == on {
				t.Errorf("multi-company mode %v: the sets %+v, %v", on, list, err)
			}
		}

		// The set stops also when the recordings cannot be read (#2717);
		// Home says so until they can
		behind := func() bool {
			return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["recordings_behind"] != nil
		}
		rename := func(from, to string) {
			t.Helper()
			if _, err := db.Exec(t.Context(), "ALTER TABLE "+from+" RENAME TO "+to); err != nil {
				t.Fatal(err)
			}
		}
		if behind() {
			t.Error("Home names recordings that were read")
		}
		rename("prompt_recordings", "prompt_recordings_away")
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode")
		if plays() {
			t.Error("the default set speaks for every company after a reload that failed")
		}
		if !behind() {
			t.Error("Home does not say that the recordings were not read")
		}
		rename("prompt_recordings_away", "prompt_recordings")
		if behind() || plays() {
			t.Error("the next look at Home does not read the recordings again")
		}
	})
}
