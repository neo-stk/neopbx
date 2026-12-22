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
		}
	})
}
