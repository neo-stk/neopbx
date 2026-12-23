package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	data := t.TempDir()
	cfg, err := config.Load(func(k string) string {
		if k == "NEOPBX_DATA_DIR" {
			return data
		}
		return ""
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func eachDB(t *testing.T, fn func(t *testing.T, db *store.DB)) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		fn(t, db)
	})
}

// fakeDisk makes every folder one disk of 1000 bytes with free bytes free.
func fakeDisk(t *testing.T, free *int64) {
	t.Helper()
	old := statDisk
	statDisk = func(string) (int64, int64, uint64, error) { return 1000, *free, 1, nil }
	t.Cleanup(func() { statDisk = old })
}

func TestMeasureCountsFoldersRowsAndReadsEachRetention(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		cfg := testConfig(t)
		ctx := context.Background()
		dir := filepath.Join(cfg.MediaDir, recording.Dir, "2026")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.wav"), make([]byte, 1500), 0o640); err != nil {
			t.Fatal(err)
		}
		// The configuration's SQLite file, which the test's store is not
		if err := os.WriteFile(cfg.DatabasePath, make([]byte, 2048), 0o640); err != nil {
			t.Fatal(err)
		}
		if err := db.SetConfig(ctx, "recording.retention_days", "30"); err != nil {
			t.Fatal(err)
		}
		// A file someone sent in the chat, and the chat's retention (#608)
		chatDir := filepath.Join(cfg.MediaDir, chat.FilesFolder, "ab")
		if err := os.MkdirAll(chatDir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(chatDir, "ab12"), make([]byte, 700), 0o640); err != nil {
			t.Fatal(err)
		}
		if err := db.SetConfig(ctx, "chat.retention_days", "90"); err != nil {
			t.Fatal(err)
		}
		if err := eventlog.Write(ctx, db, eventlog.CodeServerStarted, nil, time.Now()); err != nil {
			t.Fatal(err)
		}
		r, err := Measure(ctx, cfg, db, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		by := map[string]Usage{}
		for _, u := range r.Areas {
			by[u.Key] = u
		}
		if len(by) != len(Areas) {
			t.Fatalf("areas %v", r.Areas)
		}
		if u := by["recordings"]; u.SizeBytes != 1500 || u.Rows != 0 || u.Retention == nil || u.Retention.Days != 30 {
			t.Errorf("recordings %+v %+v", u, u.Retention)
		}
		if u := by["chat_files"]; u.SizeBytes != 700 || u.Rows != 0 || u.Retention == nil || u.Retention.Days != 90 {
			t.Errorf("chat files %+v %+v", u, u.Retention)
		}
		if u := by["event_log"]; u.Rows != 1 || u.Retention.Days != eventlog.DefaultRetentionDays {
			t.Errorf("event log %+v", u)
		}
		if u := by["backups"]; u.Retention == nil || u.Retention.Count != 7 || u.Retention.Days != 30 {
			t.Errorf("backups %+v", u.Retention)
		}
		if u := by["database"]; u.SizeBytes != 2048 || u.Rows != -1 || u.Retention != nil {
			t.Errorf("database %+v", u)
		}
		if u := by["prompts"]; u.Retention != nil {
			t.Errorf("prompts have no retention: %+v", u)
		}
	})
}

func TestTheDiskStatesFollowTheThresholds(t *testing.T) {
	th := Thresholds{LowFreePercent: 15, FullFreePercent: 5}
	for pct, want := range map[int]string{50: StateOK, 15: StateOK, 14: StateLow, 5: StateLow, 4: StateFull, 0: StateFull} {
		if got := StateOf(pct, th); got != want {
			t.Errorf("%d%% free: %s, want %s", pct, got, want)
		}
	}
	for _, bad := range []Thresholds{{15, 15}, {10, 20}, {60, 5}, {15, 0}} {
		if bad.Check() == nil {
			t.Errorf("%+v checked", bad)
		}
	}
}

func TestTheWatcherWritesEachChangeOfTheDiskOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		cfg := testConfig(t)
		ctx := context.Background()
		free := int64(500)
		fakeDisk(t, &free)
		w := &Watcher{Config: cfg, DB: db}
		codes := func() []string {
			list, _, err := eventlog.List(ctx, db, eventlog.Filter{Source: eventlog.SourceStorage}, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for i := len(list) - 1; i >= 0; i-- {
				out = append(out, list[i].Code+":"+list[i].Details["free_percent"])
			}
			return out
		}
		w.CheckDisks(ctx) // 50 % free: nothing on the first look
		free = 100        // 10 %: low
		w.CheckDisks(ctx)
		w.CheckDisks(ctx)
		free = 30 // 3 %: full
		w.CheckDisks(ctx)
		free = 400 // ok again
		w.CheckDisks(ctx)
		got := codes()
		want := []string{"storage.low:10", "storage.full:3", "storage.ok:40"}
		if len(got) != len(want) {
			t.Fatalf("events %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("events %v, want %v", got, want)
			}
		}
		// Saved thresholds count
		if err := db.SetConfig(ctx, KeyLowFreePercent, "45"); err != nil {
			t.Fatal(err)
		}
		if d := w.CheckDisks(ctx); len(d) != 1 || d[0].State != StateLow {
			t.Fatalf("disks under a threshold of 45: %+v", d)
		}
	})
}

func TestTheWatcherWritesNothingWithDiskEventsOff(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		cfg := testConfig(t)
		cfg.DiskEvents = false
		ctx := context.Background()
		free := int64(500)
		fakeDisk(t, &free)
		w := &Watcher{Config: cfg, DB: db}
		w.CheckDisks(ctx)
		free = 30 // 3 %: full
		if d := w.CheckDisks(ctx); len(d) != 1 || d[0].State != StateFull {
			t.Fatalf("the state is still measured: %+v", d)
		}
		list, total, err := eventlog.List(ctx, db, eventlog.Filter{Source: eventlog.SourceStorage}, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		if total != 0 {
			t.Fatalf("events with NEOPBX_DISK_EVENTS off: %+v", list)
		}
	})
}

func TestADiskIsFullWithWhatIsAdded(t *testing.T) {
	free := int64(200)
	fakeDisk(t, &free)
	for more, want := range map[int64]bool{0: false, 150: false, 151: true, 500: true} {
		if got := FullWith(t.TempDir(), more, Thresholds{LowFreePercent: 15, FullFreePercent: 5}); got != want {
			t.Errorf("200 of 1000 bytes free and %d more: full %v, want %v", more, got, want)
		}
	}
}
