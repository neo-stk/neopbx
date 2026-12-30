package recording

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target/targettest"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// eachTarget runs fn with a folder, an SFTP server and a storage.
func eachTarget(t *testing.T, fn func(t *testing.T, set target.Settings)) {
	for name, make := range map[string]func(t *testing.T) target.Settings{
		"folder": func(t *testing.T) target.Settings { return target.Settings{Kind: target.KindFolder, Path: t.TempDir()} },
		"sftp":   func(t *testing.T) target.Settings { return targettest.SFTP(t, t.TempDir()) },
		"ftp":    func(t *testing.T) target.Settings { return targettest.FTP(t, t.TempDir(), target.TLSExplicit).Settings },
		"s3":     func(t *testing.T) target.Settings { return targettest.NewS3(t, "backups").Settings },
	} {
		t.Run(name, func(t *testing.T) { fn(t, make(t)) })
	}
}

// onTarget is a server whose recordings go to the target set.
func onTarget(t *testing.T, set target.Settings, server string) *harness {
	t.Helper()
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	if err := store.PutConfig(t.Context(), h.db, bridges.KeyServerID, server, start); err != nil {
		t.Fatal(err)
	}
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) { return set, nil }
	if _, err := h.db.Exec(t.Context(), `INSERT INTO backup_targets (id, name, kind, settings, created_at, updated_at) VALUES (4, 'NAS', ?, '{}', ?, ?)`,
		set.Kind, store.TimeValue(start), store.TimeValue(start)); err != nil {
		t.Fatal(err)
	}
	return h
}

// oldCopy makes a recording whose copy is in the folder all servers shared, as
// before each had one of its own.
func oldCopy(t *testing.T, h *harness, set target.Settings, id string) Row {
	t.Helper()
	r := addReady(t, h, id, start.AddDate(0, 0, -60), nil)
	putShared(t, set, id, h.svc.path(r.File))
	if _, err := h.db.Exec(t.Context(), `UPDATE recordings SET location = 'both', archive_target_id = 4, archive_name = ?, archived_at = ? WHERE id = ?`,
		id+".wav", store.TimeValue(start.AddDate(0, 0, -30)), id); err != nil {
		t.Fatal(err)
	}
	return r
}

func putShared(t *testing.T, set target.Settings, id, local string) {
	t.Helper()
	shared, err := target.OpenFiles(t.Context(), set, target.Options{}, Dir, copyNames)
	if err != nil {
		t.Fatal(err)
	}
	defer shared.Close()
	if err := shared.Put(t.Context(), id+".wav", local); err != nil {
		t.Fatal(err)
	}
}

func openOwn(t *testing.T, h *harness, set target.Settings) target.Target {
	t.Helper()
	dir, err := h.svc.ownCopies(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	own, err := target.OpenFiles(t.Context(), set, target.Options{}, Dir+"/"+dir, ownNames)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { own.Close() })
	return own
}

// Two servers with one target each list, take back and delete only the copies
// they made, also those from before each had a folder of its own; a copy
// nobody can tell the owner of is listed by none (#2907).
func TestServersOnOneTargetKeepTheirCopiesApart(t *testing.T) {
	eachTarget(t, func(t *testing.T, set target.Settings) {
		ctx := t.Context()
		a, b := onTarget(t, set, "aaaaaaaaaaaaaaaa"), onTarget(t, set, "bbbbbbbbbbbbbbbb")
		ids := map[*harness][]string{a: {"00000000000000a1", "00000000000000a2"}, b: {"00000000000000b1", "00000000000000b2"}}
		for _, h := range []*harness{a, b} {
			oldCopy(t, h, set, ids[h][0])
			addReady(t, h, ids[h][1], start.AddDate(0, 0, -50), nil)
		}
		putShared(t, set, "00000000000000c1", a.svc.path(filepath.Join(Dir, "2026", "11", "00000000000000a1.wav")))
		for _, h := range []*harness{a, b} {
			if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
				t.Fatalf("archived %d, %v", n, err)
			}
		}
		// Copies made before the update stay readable
		if _, err := a.db.Exec(ctx, `UPDATE recordings SET location = 'archive'`); err != nil {
			t.Fatal(err)
		}
		for _, id := range ids[a] {
			r, err := Get(ctx, a.db, id)
			if err != nil {
				t.Fatal(err)
			}
			if f, _, err := a.svc.Open(ctx, r); err != nil {
				t.Errorf("%s does not play from the target: %v", id, err)
			} else {
				f.Close()
			}
		}

		// Both databases are put back to before all of it
		gap := found.Gap{From: start.AddDate(0, 0, -90), SeenAt: start, Until: start.Add(found.KeepFor)}
		find := func(h *harness) map[string]found.Item {
			t.Helper()
			items, not, err := h.svc.Found().Find(ctx, gap, []found.TargetRef{{ID: 4, Name: "NAS"}})
			if err != nil || len(not) != 0 {
				t.Fatalf("not looked at %v, %v", not, err)
			}
			out := map[string]found.Item{}
			for _, it := range items {
				if it.Copy != "" {
					out[idOf(it.Copy)] = it
				}
			}
			return out
		}
		for _, h := range []*harness{a, b} {
			if _, err := h.db.Exec(ctx, `DELETE FROM recordings`); err != nil {
				t.Fatal(err)
			}
		}
		lists := func(h *harness, want ...string) map[string]found.Item {
			t.Helper()
			items := find(h)
			if got := slices.Sorted(maps.Keys(items)); !slices.Equal(got, want) {
				t.Errorf("listed are %v, want %v", got, want)
			}
			return items
		}
		mine := lists(a, ids[a]...)
		lists(b, ids[b]...)
		// Another run of the archive, which knows of no copy by now, takes
		// nothing off the list
		a.svc.sharedNoted = nil
		if _, err := a.svc.RunArchive(ctx, nil); err != nil {
			t.Fatal(err)
		}
		lists(a, ids[a]...)

		// Somebody who can write to the target adds a copy of the other server
		dir := openOwn(t, a, set)
		var list bytes.Buffer
		if err := dir.Get(ctx, SharedCopiesFile, &list); err != nil {
			t.Fatal(err)
		}
		other := ids[b][0]
		put := func(text string) {
			t.Helper()
			path := filepath.Join(t.TempDir(), "list")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := dir.Put(ctx, SharedCopiesFile, path); err != nil {
				t.Fatal(err)
			}
		}
		put(list.String() + other + ".wav 50 " + strings.Repeat("0", 64) + "\n")
		lists(a, ids[a][1])
		put(list.String())
		lists(a, ids[a]...)

		if err := a.svc.Found().Remove(ctx, mine[ids[a][0]]); err != nil {
			t.Fatal(err)
		}
		if err := a.svc.Found().Adopt(ctx, gap, mine[ids[a][1]]); err != nil {
			t.Fatal(err)
		}
		r, err := Get(ctx, a.db, ids[a][1])
		if err != nil {
			t.Fatal(err)
		}
		if f, _, err := a.svc.Open(ctx, r); err != nil {
			t.Errorf("one taken back does not play: %v", err)
		} else {
			f.Close()
		}
		lists(a)
		if err := a.svc.Remove(ctx, r); err != nil {
			t.Fatal(err)
		}
		lists(b, ids[b]...)
	})
}

// The first copy in the server's own folder does not go to the empty mount
// point of a drive that is away and has the older copies.
func TestTheOwnFolderWaitsForTheDriveWithTheOlderCopies(t *testing.T) {
	set := target.Settings{Kind: target.KindFolder, Path: filepath.Join(t.TempDir(), "drive")}
	h := onTarget(t, set, testServer)
	oldCopy(t, h, set, "00000000000000a1")
	addReady(t, h, "00000000000000a2", start.AddDate(0, 0, -50), nil)
	move := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	move(set.Path, set.Path+"-off")
	if n, err := h.svc.RunArchive(t.Context(), nil); n != 0 || err == nil {
		t.Errorf("archived %d while the drive is away, %v", n, err)
	}
	move(set.Path+"-off", set.Path)
	h.clk.Advance(time.Hour)
	if n, err := h.svc.RunArchive(t.Context(), nil); n != 1 || err != nil {
		t.Errorf("archived %d once it is back, %v", n, err)
	}
}
