package console

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An upload while its drive is away is refused with a sentence of its own and
// writes nothing below the mount point; Admin home names the folder. Once the
// drive is back it is taken again, also after a restart (#2917).
func TestUploadsAreRefusedWhileTheirDriveIsAway(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": dir})
		owner := s.setup()
		_, box := vmExtension(t, s, owner, "201", "Ben", defaultDepartment(t, owner), "")
		set := owner.do("GET", "/api/prompts/sets", nil).want(t, 200, "sets").items()[0].(map[string]any)["id"].(string)
		owner.do("POST", "/api/music/classes", map[string]any{"name": "lobby", "sort": "alpha"}).want(t, 201, "class")
		wav := speechWAV(16000)
		kinds := []struct {
			folder, code string
			upload       func() answer
		}{
			{"voicemail/greetings", "voicemail_greeting_drive_away", func() answer {
				return owner.upload("/api/voicemail/boxes/"+box+"/greetings/unavailable", "file", "greeting.wav", wav)
			}},
			{"custom", "prompt_drive_away", func() answer {
				return owner.upload("/api/prompts/sets/"+set+"/sounds/queue.full?language=en", "file", "full.wav", wav)
			}},
			{"moh", "music_drive_away", func() answer {
				return owner.uploadWith("POST", "/api/music/classes/lobby/files", "file", "song.wav", wav)
			}},
			{"chat", "chat_drive_away", func() answer {
				return owner.uploadWith("POST", "/api/chat/files", "file", "notes.txt", []byte("Order 4711 is packed."))
			}},
		}
		away := func() (out []any) {
			for _, it := range owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()["attention"].([]any) {
				if m := it.(map[string]any); m["kind"] == "files_away" {
					out = append(out, m["details"].(map[string]any)["folder"])
				}
			}
			return out
		}
		for _, k := range kinds {
			for range 2 { // the second one marks the folder
				if a := k.upload(); a.status/100 != 2 {
					t.Fatalf("%s: %d %s", k.folder, a.status, a.raw)
				}
			}
			drive := filepath.Join(dir, k.folder)
			if err := errors.Join(os.Rename(drive, drive+"-off"), os.Mkdir(drive, 0o750)); err != nil {
				t.Fatal(err)
			}
			if a := k.upload(); a.status != 409 || a.code() != k.code {
				t.Errorf("%s while its drive is away: %d %s", k.folder, a.status, a.raw)
			}
			if below, _ := os.ReadDir(drive); len(below) != 0 {
				t.Errorf("%s: below the mount point are %v", k.folder, below)
			}
			if got := away(); len(got) != 1 || got[0] != k.folder {
				t.Errorf("%s: Admin home names %v", k.folder, got)
			}
			if err := errors.Join(os.Remove(drive), os.Rename(drive+"-off", drive)); err != nil {
				t.Fatal(err)
			}
			if k.folder == "custom" {
				// The start sweeps what no prompt names, but not the marker
				if _, err := media.Open(t.Context(), s.srv.deps.Config, db, s.srv.deps.Media.Library().Catalogue); err != nil {
					t.Fatal(err)
				}
			}
			if a := k.upload(); a.status/100 != 2 || len(away()) != 0 {
				t.Errorf("%s once it is back: %d %s, away are %v", k.folder, a.status, a.raw, away())
			}
		}
	})
}
