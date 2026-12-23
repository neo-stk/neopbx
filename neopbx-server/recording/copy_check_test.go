package recording

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
)

// Whoever can write to the archive's target cannot change what a recording
// says (#2926): a copy that is not the file the server archived does not play,
// and after a restore it goes to no call, neither under its own name nor under
// that of another recording. The copies the server made do, also those from
// before their name had the code.
func TestACopyCountsOnlyAsTheFileThatWasArchived(t *testing.T) {
	eachTarget(t, func(t *testing.T, set target.Settings) {
		ctx := t.Context()
		h := onTarget(t, set, testServer)
		const first, second, early = "00000000000000a1", "00000000000000a2", "00000000000000a3"
		old := oldCopy(t, h, set, early)
		rows := map[string]Row{early: old}
		samples := map[string][]int16{first: {1, 2, 3}, second: {4, 5, 6}}
		for id, say := range samples {
			r := addReady(t, h, id, start.AddDate(0, 0, -50), nil)
			// Two recordings of one length that say something else
			path := writeMono(t, h.media, "say.wav", say)
			if err := os.Rename(path, h.svc.path(r.File)); err != nil {
				t.Fatal(err)
			}
			_, sum, size, err := h.svc.readFile(h.svc.path(r.File), false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.db.Exec(ctx, `UPDATE recordings SET size_bytes = ?, sha256 = ? WHERE id = ?`, size, sum, id); err != nil {
				t.Fatal(err)
			}
		}
		if n, err := h.svc.RunArchive(ctx, nil); n != 2 || err != nil {
			t.Fatalf("archived %d, %v", n, err)
		}
		if _, err := h.svc.RunRetention(ctx, nil); err != nil { // marks the folder
			t.Fatal(err)
		}
		if _, err := h.db.Exec(ctx, `UPDATE recordings SET location = 'archive'`); err != nil {
			t.Fatal(err)
		}
		own := openOwn(t, h, set)
		put := func(name, local string) {
			t.Helper()
			if err := own.Put(ctx, name, local); err != nil {
				t.Fatal(err)
			}
		}
		for _, id := range []string{first, second} {
			r, err := Get(ctx, h.db, id)
			if err != nil {
				t.Fatal(err)
			}
			rows[id] = r
		}
		plays := func(when, id string, want error) {
			t.Helper()
			r, err := Get(ctx, h.db, id)
			if err != nil {
				t.Fatalf("%s: %v", when, err)
			}
			f, _, err := h.svc.Open(ctx, r)
			if err == nil {
				f.Close()
			}
			if !errors.Is(err, want) || want == nil && err != nil {
				t.Errorf("%s: %s plays with %v, want %v", when, id, err, want)
			}
		}
		for _, id := range []string{first, second, early} {
			plays("as archived", id, nil)
		}

		// The other one's sound under this one's name, of the same length
		genuine := h.svc.path(rows[first].File)
		other := h.svc.path(rows[second].File)
		put(h.copied(rows[first]), other)
		plays("changed on the target", first, ErrCopyChanged)
		longer := writeMono(t, t.TempDir(), "long.wav", []int16{1, 2, 3, 4})
		put(h.copied(rows[first]), longer)
		plays("longer on the target", first, ErrCopyChanged)

		// The database is put back to before all of it, and the files are gone
		if _, err := h.db.Exec(ctx, `DELETE FROM recordings`); err != nil {
			t.Fatal(err)
		}
		keep := filepath.Join(t.TempDir(), "genuine.wav")
		if err := os.Rename(genuine, keep); err != nil {
			t.Fatal(err)
		}
		moved := filepath.Join(t.TempDir(), "other.wav")
		if err := errors.Join(os.Rename(other, moved), os.Remove(h.svc.path(old.File))); err != nil {
			t.Fatal(err)
		}
		const invented, renamed = "00000000000000f1", "00000000000000f2"
		put(invented+".wav", moved)
		code := h.copied(rows[second])[len(second):]
		put(renamed+code, moved)
		gap := found.Gap{From: start.AddDate(0, 0, -90), SeenAt: start, Until: start.Add(found.KeepFor)}
		find := func() map[string]found.Item {
			t.Helper()
			items, not, err := h.svc.Found().Find(ctx, gap, []found.TargetRef{{ID: 4, Name: "NAS"}})
			if err != nil || len(not) != 0 {
				t.Fatalf("not looked at %v, %v", not, err)
			}
			out := map[string]found.Item{}
			for _, it := range items {
				out[idOf(it.File)] = it
			}
			return out
		}
		items := find()
		for id, adopt := range map[string]bool{first: true, second: true, early: true, renamed: true, invented: false} {
			if it, there := items[id]; !there || it.CanAdopt != adopt {
				t.Errorf("%s is listed %v and can be taken back %v, want %v", id, there, it.CanAdopt, adopt)
			}
		}
		for _, id := range []string{first, renamed, invented} {
			if err := h.svc.Found().Adopt(ctx, gap, items[id]); !errors.Is(err, found.ErrChanged) {
				t.Errorf("%s is taken back: %v", id, err)
			}
			if _, err := Get(ctx, h.db, id); !errors.Is(err, ErrRecordingNotFound) {
				t.Errorf("%s has an entry: %v", id, err)
			}
		}
		put(h.copied(rows[first]), keep)
		for _, id := range []string{first, second, early} {
			if err := h.svc.Found().Adopt(ctx, gap, find()[id]); err != nil {
				t.Errorf("%s, as the server archived it, is not taken back: %v", id, err)
				continue
			}
			plays("taken back", id, nil)
		}

		// The database knows one whose file went to the archive since
		if _, err := h.db.Exec(ctx, `UPDATE recordings SET location = 'local', archive_target_id = NULL, archive_name = '', archived_at = NULL WHERE id = ?`, first); err != nil {
			t.Fatal(err)
		}
		it := find()[first]
		put(h.copied(rows[first]), moved)
		if err := h.svc.Found().Adopt(ctx, gap, it); !errors.Is(err, found.ErrChanged) {
			t.Errorf("another file goes to a recording that has an entry: %v", err)
		}
		put(h.copied(rows[first]), keep)
		if err := h.svc.Found().Adopt(ctx, gap, it); err != nil {
			t.Error(err)
		} else {
			plays("with its entry", first, nil)
		}
	})
}

// A file on the server that is not the one the server made is not archived:
// its copy would not play, and a move removes the file.
func TestAFileThatChangedOnTheServerIsNotArchived(t *testing.T) {
	folder := t.TempDir()
	h := onTarget(t, target.Settings{Kind: target.KindFolder, Path: folder}, testServer)
	set := h.svc.settings()
	set.ArchiveMode = ArchiveMove
	h.svc.settingsV.Store(&set)
	r := addReady(t, h, "00000000000000a1", start.AddDate(0, 0, -50), nil)
	if err := os.WriteFile(h.svc.path(r.File), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := h.svc.RunArchive(t.Context(), nil); n != 0 || err != nil {
		t.Errorf("archived %d, %v", n, err)
	}
	if _, err := os.Stat(h.svc.path(r.File)); err != nil {
		t.Errorf("the file went: %v", err)
	}
}
