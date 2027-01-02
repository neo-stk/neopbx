package copies

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A target that stops answering ends the removals from it after
// removalTime: the run goes on to the next target, what is left waits for
// the next run, and the settings page says why.
func TestATargetThatHangsEndsTheRemovalsAfterTheirTime(t *testing.T) {
	ctx, stop := removalLimit(t.Context())
	if at, ok := ctx.Deadline(); !ok || time.Until(at) > removalTime || time.Until(at) < removalTime-time.Minute {
		t.Fatalf("the removals have until %v, want %s", at, removalTime)
	}
	stop()
	// The time is over once the target hangs, however long the deletes before
	// it took
	var over context.CancelCauseFunc
	defer func(f func(context.Context) (context.Context, context.CancelFunc)) { removalLimit = f }(removalLimit)
	removalLimit = func(ctx context.Context) (context.Context, context.CancelFunc) {
		ctx, over = context.WithCancelCause(ctx)
		return ctx, func() { over(nil) }
	}
	kind := Kind{Dir: "fax", Names: regexp.MustCompile(`^[abcd]\.pdf$`), Table: "faxes", Removals: "fax_archive_removals", Config: "fax"}
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		hang := true
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hang && strings.HasSuffix(r.URL.Path, "/b.pdf") {
				over(errRemovalTime)
				<-r.Context().Done()
				return
			}
			if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Query().Get("prefix"), marksDir+"/") {
				_, _ = io.WriteString(w, "<ListBucketResult></ListBucketResult>") // no server's mark
				return
			}
			if r.Method == http.MethodGet {
				// The list: whatever the server looks for is there
				_, _ = io.WriteString(w, "<ListBucketResult><Contents><Key>"+r.URL.Query().Get("prefix")+"</Key><Size>1</Size></Contents></ListBucketResult>")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()
		a := &Targets{DataDir: t.TempDir(), Target: func(context.Context, int64) (target.Settings, error) {
			return target.Settings{Kind: target.KindS3, Endpoint: srv.URL, Region: "eu-central-1", Bucket: "copies", PathStyle: true,
				AccessKeyID: "AKIDTEST", SecretAccessKey: "s3cret"}, nil
		}, Options: target.Options{AllowLoopback: true}, ServerID: func(context.Context) (string, error) { return "server1", nil }}
		now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
		var first, second int64
		if err := db.InTx(t.Context(), func(tx *store.Tx) error {
			for i, id := range []*int64{&first, &second} {
				var err error
				if *id, err = tx.Insert(t.Context(), `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES (?, 's3', '{}', ?, ?)`,
					[]string{"first", "second"}[i], store.TimeValue(now), store.TimeValue(now)); err != nil {
					return err
				}
			}
			for _, x := range []struct {
				id   int64
				name string
			}{{first, "a.pdf"}, {first, "b.pdf"}, {first, "c.pdf"}, {second, "d.pdf"}} {
				if _, err := tx.Exec(t.Context(), `INSERT INTO fax_archive_removals (target_id, name, created_at) VALUES (?, ?, ?)`, x.id, x.name, store.TimeValue(now)); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		left := func() (n int) {
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM fax_archive_removals`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		if err := kind.Remove(t.Context(), db, a, now); err == nil {
			t.Fatal("a target that hangs is no error")
		}
		st, err := kind.ReadRemovals(t.Context(), db)
		if err != nil || left() != 2 || st.CopiesNotRemoved != 2 || !strings.Contains(st.RemovalError, "next run") {
			t.Fatalf("%d left, %+v, %v", left(), st, err)
		}
		hang = false
		if err := kind.Remove(t.Context(), db, a, now); err != nil || left() != 0 {
			t.Fatalf("once it answers: %d left, %v", left(), err)
		}
	})
}

// While the drive of a folder target is away no copy counts as gone and none
// is made beside it, also when something made the folder again on the empty
// mount point (#2790). Each copy goes once the drive is back.
func TestNoCopyCountsAsGoneWhileTheDriveOfItsTargetIsAway(t *testing.T) {
	kind := Kind{Dir: "fax", Names: regexp.MustCompile(`^[a-f]\.pdf$`), Table: "faxes", Removals: "fax_archive_removals", Config: "fax"}
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), "drive")
		a := &Targets{DataDir: t.TempDir(), Target: func(context.Context, int64) (target.Settings, error) {
			return target.Settings{Kind: target.KindFolder, Path: path}, nil
		}, ServerID: func(context.Context) (string, error) { return "server1", nil }}
		now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
		id, err := db.Insert(ctx, `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES ('NAS', 'folder', '{}', ?, ?)`, store.TimeValue(now), store.TimeValue(now))
		if err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(path, "fax", "server1")
		note := func(names ...string) {
			t.Helper()
			for _, n := range names {
				if err := os.WriteFile(filepath.Join(folder, n), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(ctx, `INSERT INTO fax_archive_removals (target_id, name, created_at) VALUES (?, ?, ?)`, id, n, store.TimeValue(now)); err != nil {
					t.Fatal(err)
				}
			}
		}
		move := func(from, to string) {
			t.Helper()
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
		}
		away := func(what string, left int) {
			t.Helper()
			if err := kind.Remove(ctx, db, a, now); !errors.Is(err, ErrAway) {
				t.Errorf("%s: %v", what, err)
			}
			if _, err := kind.Open(ctx, db, a, id, now); !errors.Is(err, ErrAway) {
				t.Errorf("%s: a copy would go to the empty folder: %v", what, err)
			}
			var n int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM fax_archive_removals`).Scan(&n); err != nil || n != left {
				t.Errorf("%s: %d copies wait for their removal, %v, want %d", what, n, err, left)
			}
			if p, err := AwayPlaces(ctx, db); err != nil || !slices.Equal(p, []AwayPlace{{TargetID: id, Target: "NAS", Feature: "fax", Place: path, Folder: "fax/server1"}}) {
				t.Errorf("%s: away are %v, %v", what, p, err)
			}
		}
		back := func(what string) {
			t.Helper()
			if err := kind.Remove(ctx, db, a, now); err != nil {
				t.Errorf("%s: %v", what, err)
			}
			if left, _ := filepath.Glob(filepath.Join(folder, "*.pdf")); len(left) != 0 {
				t.Errorf("%s: %v stay", what, left)
			}
			if p, err := AwayPlaces(ctx, db); err != nil || len(p) != 0 {
				t.Errorf("%s: away are %v, %v", what, p, err)
			}
		}
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		// Copies from before the marker
		note("a.pdf", "b.pdf")
		move(path, path+"-off")
		away("before the first marker", 2)
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		away("on the empty mount point", 2)
		move(path, path+"-point")
		move(path+"-off", path)
		back("the drive is back")
		// With the marker; a copy somebody removed on the target is gone
		note("c.pdf", "d.pdf")
		if err := os.Remove(filepath.Join(folder, "d.pdf")); err != nil {
			t.Fatal(err)
		}
		move(path, path+"-off")
		move(path+"-point", path)
		away("with the marker", 2)
		move(path, path+"-point")
		move(path+"-off", path)
		back("back with the marker")
	})
}

// A run may take long. When the drive goes away in the middle of one, the next
// copy does not land beside it and none counts as gone; once it is back,
// Admin home names it no longer, also when nothing waits there.
func TestADriveThatGoesAwayDuringARunLosesNoCopy(t *testing.T) {
	kind := Kind{Dir: "fax", Names: regexp.MustCompile(`^[a-f]\.pdf$`), Table: "faxes", Removals: "fax_archive_removals", Config: "fax"}
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), "drive")
		a := &Targets{DataDir: t.TempDir(), Target: func(context.Context, int64) (target.Settings, error) {
			return target.Settings{Kind: target.KindFolder, Path: path}, nil
		}, ServerID: func(context.Context) (string, error) { return "server1", nil }}
		now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
		id, err := db.Insert(ctx, `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES ('NAS', 'folder', '{}', ?, ?)`, store.TimeValue(now), store.TimeValue(now))
		if err != nil {
			t.Fatal(err)
		}
		local := filepath.Join(t.TempDir(), "x.pdf")
		if err := os.WriteFile(local, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		run, err := kind.Open(ctx, db, a, id, now)
		if err != nil {
			t.Fatal(err)
		}
		// The first copy brings the marker, in the same run
		if err := run.Put(ctx, "a.pdf", local); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path, path+"-off"); err != nil {
			t.Fatal(err)
		}
		if err := run.Put(ctx, "b.pdf", local); !errors.Is(err, ErrAway) {
			t.Errorf("a copy while it is away: %v", err)
		}
		if err := run.Delete(ctx, "a.pdf"); !errors.Is(err, ErrAway) {
			t.Errorf("a removal while it is away: %v", err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("something made the folder again: %v", err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO fax_archive_removals (target_id, name, created_at) VALUES (?, 'a.pdf', ?)`, id, store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
		if err := kind.Remove(ctx, db, a, now); !errors.Is(err, ErrAway) {
			t.Errorf("the next run: %v", err)
		}
		if _, err := db.Exec(ctx, `DELETE FROM fax_archive_removals`); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+"-off", path); err != nil {
			t.Fatal(err)
		}
		if err := kind.Remove(ctx, db, a, now); err != nil {
			t.Errorf("once it is back: %v", err)
		}
		if p, err := AwayPlaces(ctx, db); err != nil || len(p) != 0 {
			t.Errorf("once it is back away are %v, %v", p, err)
		}
	})
}
