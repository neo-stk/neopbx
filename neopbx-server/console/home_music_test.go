package console

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// The home page names the default music on hold when Asterisk cannot
// read it through the media folder's group, and stops once it can
// (#1885).
func TestTheHomePageSaysWhenAsteriskCannotReadTheMusicOnHold(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		m := s.srv.Deps().Media
		// The default music, as a start leaves it
		music := m.MusicOnHoldDir()
		for _, d := range []string{m.Dir(), filepath.Dir(music), music} {
			if err := os.MkdirAll(d, 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(d, 0o750|os.ModeSetgid); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(music, "chime.ulaw"), []byte("chime"), 0o640); err != nil {
			t.Fatal(err)
		}
		if item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["music_unreadable"]; item != nil {
			t.Fatalf("a readable music folder is named: %v", item)
		}
		if err := os.Chmod(music, 0o700); err != nil {
			t.Fatal(err)
		}
		item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["music_unreadable"]
		rel, _ := filepath.Rel(m.Dir(), music)
		if item == nil || item["href"] != "/admin/incoming-calls/announcements" || item["details"].(map[string]any)["path"] != rel {
			t.Fatalf("the unreadable music folder: %v", item)
		}
		if err := os.Chmod(music, 0o750|os.ModeSetgid); err != nil {
			t.Fatal(err)
		}
		if item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["music_unreadable"]; item != nil {
			t.Errorf("the item stays after the folder is readable again: %v", item)
		}
	})
}

// The home page names a sound pack the start could not install (#3065).
func TestTheHomePageNamesSoundPacksThatDidNotInstall(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, map[string]string{"NEOPBX_DATA_DIR": t.TempDir()}, func(o *Options) {
			o.Config.SoundPacksDir = t.TempDir()
			if err := os.WriteFile(filepath.Join(o.Config.SoundPacksDir, "en-broken-000000000001.tar.gz"), []byte("no archive"), 0o640); err != nil {
				t.Fatal(err)
			}
			m, err := media.Open(context.Background(), o.Config, db, prompts.MustLoad())
			if err != nil {
				t.Fatal(err)
			}
			o.Media = m
		})
		item := homeAttentionMap(t, s.setup().do("GET", "/api/console/home", nil).want(t, 200, "home").data())["sound_packs_missing"]
		if item == nil || item["details"].(map[string]any)["packs"] != "en-broken-000000000001" {
			t.Fatalf("the pack that did not install: %v", item)
		}
	})
}
