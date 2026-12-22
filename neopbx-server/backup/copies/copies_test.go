package copies

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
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
	// Longer than the deletes before the hang take on a busy machine
	defer func(d time.Duration) { removalTime = d }(removalTime)
	removalTime = 2 * time.Second
	kind := Kind{Dir: "fax", Names: regexp.MustCompile(`^[abcd]\.pdf$`), Table: "faxes", Removals: "fax_archive_removals", Config: "fax"}
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		hang := true
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hang && strings.HasSuffix(r.URL.Path, "/b.pdf") {
				<-r.Context().Done()
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()
		a := &Targets{Target: func(context.Context, int64) (target.Settings, error) {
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
