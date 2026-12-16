package console

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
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
