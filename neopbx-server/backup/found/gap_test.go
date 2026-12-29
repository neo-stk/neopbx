package found

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

var day = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

// A server notices at its start that its database is older than its data
// folder: put back by hand, by its own restore, or brought to a new data
// folder. A plain start, a first one and a crash between the two marks are
// none of it.
func TestAStartNoticesADatabaseThatWasPutBack(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		dir, server := t.TempDir(), "0011223344556677"
		look := func(restored, now time.Time) *Gap {
			t.Helper()
			g, err := Look(ctx, db, dir, server, restored, false, now)
			if err != nil {
				t.Fatal(err)
			}
			return g
		}
		held := func(now time.Time) bool {
			t.Helper()
			_, is, err := Held(ctx, db, now)
			if err != nil {
				t.Fatal(err)
			}
			return is
		}
		if look(time.Time{}, day) != nil || look(time.Time{}, day.Add(time.Hour)) != nil {
			t.Fatal("a server that was only started takes its database for an older one")
		}
		// The nightly dump, then two days of work
		dump, _, err := db.GetConfig(ctx, markKey)
		if err != nil {
			t.Fatal(err)
		}
		if err := Tick(ctx, db, dir, server, day.AddDate(0, 0, 2)); err != nil {
			t.Fatal(err)
		}
		if held(day.AddDate(0, 0, 2)) {
			t.Fatal("files are held back without a restore")
		}
		// The database's mark went out, the folder's did not
		ahead, _ := os.ReadFile(filepath.Join(dir, markFile))
		if err := Tick(ctx, db, dir, server, day.AddDate(0, 0, 2)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, markFile), ahead, 0o600); err != nil {
			t.Fatal(err)
		}
		if look(time.Time{}, day.AddDate(0, 0, 2)) != nil {
			t.Error("a server that stopped between the two marks takes its database for an older one")
		}
		putBack := func(value string) {
			t.Helper()
			if err := store.PutConfig(ctx, db, markKey, value, day); err != nil {
				t.Fatal(err)
			}
			if err := db.DeleteConfig(ctx, gapKey); err != nil {
				t.Fatal(err)
			}
		}
		putBack(dump)
		now := day.AddDate(0, 0, 3)
		g := look(time.Time{}, now)
		if g == nil || !g.From.Equal(day.Add(time.Hour)) || !g.SeenAt.Equal(now) || !g.Until.Equal(now.Add(KeepFor)) {
			t.Fatalf("the database of %s was put back: %+v", day.Add(time.Hour), g)
		}
		if !g.Lost(day.AddDate(0, 0, 1)) || g.Lost(day) || g.Lost(now.Add(time.Second)) {
			t.Error("the time the database lost is not the one between the dump and the start")
		}
		if !held(now.Add(KeepFor-time.Minute)) || held(now.Add(KeepFor)) {
			t.Error("files are not kept for the time the server says")
		}
		// The next start is a plain one, and the files stay
		if look(time.Time{}, now.Add(time.Hour)) != nil || !held(now.Add(time.Hour)) {
			t.Error("the start after it forgets the restore")
		}
		// Its own restore names the backup's time, also of one minutes ago
		if g := look(now.Add(-time.Minute), now.Add(2*time.Hour)); g == nil || !g.From.Equal(day.Add(time.Hour)) {
			t.Errorf("a second restore before anybody looked: %+v", g)
		}
		// A clock that is not set yet does not end the time before it began
		if g := look(now.Add(-time.Minute), time.Date(1970, 1, 1, 0, 1, 0, 0, time.UTC)); g == nil || g.Until.Before(now.Add(KeepFor)) {
			t.Errorf("a start before the clock was set keeps the files until %v", g)
		}
		// Another server's database: nothing on this one's disk is its own
		if g, _, _ := Held(ctx, db, now.Add(2*time.Hour)); g.Foreign || !g.Ours(Item{OnServer: true}) {
			t.Error("the server's own database counts as another one's")
		}
		server = "8899aabbccddeeff"
		if g := look(now, now.Add(3*time.Hour)); g == nil || g.Ours(Item{OnServer: true}) || !g.Ours(Item{Copy: "fax.pdf"}) {
			t.Errorf("another server's database: %+v", g)
		}
		// A new data folder for a database that had one
		dir = t.TempDir()
		if err := db.DeleteConfig(ctx, gapKey); err != nil {
			t.Fatal(err)
		}
		if look(time.Time{}, now.AddDate(0, 0, 1)) == nil {
			t.Error("a database on a new data folder counts as up to date")
		}
		// A database from before the server kept the mark
		putBack("")
		if look(time.Time{}, now.AddDate(0, 0, 2)) == nil {
			t.Error("a database without a mark counts as up to date")
		}
	})
}

// The two servers of a takeover have one server id. The files on the disk of
// the one that takes over again are not the restored database's: nobody gets
// them. On a server that never had data of its own they may be on a drive that
// moved here with it.
func TestTheFilesOfAServerThatTakesOverAgainAreNobodys(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx, server := t.Context(), "0011223344556677"
		for _, c := range []struct {
			what           string
			ran, elsewhere bool
			foreign        bool
		}{
			{"a takeover back", true, true, true},
			{"its own backup", true, false, false},
			{"a new machine", false, true, false},
		} {
			dir := t.TempDir()
			if c.ran {
				if err := Tick(ctx, db, dir, server, day); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.DropConfig(ctx, db, gapKey); err != nil {
				t.Fatal(err)
			}
			g, err := Look(ctx, db, dir, server, day, c.elsewhere, day.Add(time.Hour))
			if err != nil || g == nil || g.Foreign != c.foreign {
				t.Errorf("%s: %+v, %v, want foreign %v", c.what, g, err, c.foreign)
			}
		}
	})
}
