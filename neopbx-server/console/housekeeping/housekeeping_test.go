package housekeeping

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestRunOnceDeletesWhatIsOlderThanTheRule(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		ddl := db.Pick(`CREATE TABLE notes (id INTEGER PRIMARY KEY, created_at TEXT NOT NULL)`,
			`CREATE TABLE notes (id INTEGER PRIMARY KEY, created_at TIMESTAMPTZ NOT NULL)`)
		if _, err := db.Exec(ctx, ddl); err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
		for id, age := range map[int]time.Duration{1: 31 * 24 * time.Hour, 2: 29 * 24 * time.Hour, 3: time.Minute} {
			if _, err := db.Exec(ctx, `INSERT INTO notes (id, created_at) VALUES (?, ?)`, id, store.TimeValue(now.Add(-age))); err != nil {
				t.Fatal(err)
			}
		}
		s := New(db)
		s.now = func() time.Time { return now }
		days := 30
		s.Add(Rule{Name: "notes", Table: "notes", Column: "created_at", Keep: func(context.Context) time.Duration {
			return time.Duration(days) * 24 * time.Hour
		}})
		res, err := s.RunOnce(ctx)
		if err != nil || len(res) != 1 || res[0].Deleted != 1 {
			t.Fatalf("RunOnce = %+v, %v; want one row deleted", res, err)
		}
		var left int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM notes`).Scan(&left); err != nil || left != 2 {
			t.Errorf("%d rows left (%v), want 2", left, err)
		}
		// Keep is read at every run, and zero keeps everything
		days = 0
		if res, err := s.RunOnce(ctx); err != nil || len(res) != 0 {
			t.Errorf("with zero days: %+v, %v", res, err)
		}
	})
}

func TestAFailingRuleDoesNotStopTheOthers(t *testing.T) {
	db := storetest.SQLite(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE kept (id INTEGER PRIMARY KEY, created_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO kept (created_at) VALUES ('2020-01-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	s := New(db)
	day := func(context.Context) time.Duration { return 24 * time.Hour }
	s.Add(Rule{Name: "missing", Table: "no_such_table", Column: "created_at", Keep: day})
	s.Add(Rule{Name: "kept", Table: "kept", Column: "created_at", Keep: day})
	res, err := s.RunOnce(ctx)
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("error %v, want one naming the failed rule", err)
	}
	if len(res) != 1 || res[0].Name != "kept" || res[0].Deleted != 1 {
		t.Errorf("results %+v", res)
	}
}

// TestRunOnceDeletesInBatches checks #24: a rule with more old rows than
// one batch deletes them all, one batch per statement, and keeps the new
// ones.
func TestRunOnceDeletesInBatches(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		ddl := db.Pick(`CREATE TABLE logs (key TEXT PRIMARY KEY, at TEXT NOT NULL)`,
			`CREATE TABLE logs (key TEXT PRIMARY KEY, at TIMESTAMPTZ NOT NULL)`)
		if _, err := db.Exec(ctx, ddl); err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
		for i := 0; i < 25; i++ {
			at := now.Add(-48 * time.Hour)
			if i >= 23 {
				at = now
			}
			if _, err := db.Exec(ctx, `INSERT INTO logs (key, at) VALUES (?, ?)`, fmt.Sprintf("k%02d", i), store.TimeValue(at)); err != nil {
				t.Fatal(err)
			}
		}
		old := BatchSize
		BatchSize = 4
		t.Cleanup(func() { BatchSize = old })
		s := New(db)
		s.now = func() time.Time { return now }
		s.Add(Rule{Name: "logs", Table: "logs", Column: "at", Key: "key", Keep: func(context.Context) time.Duration { return 24 * time.Hour }})
		res, err := s.RunOnce(ctx)
		if err != nil || len(res) != 1 || res[0].Deleted != 23 {
			t.Fatalf("RunOnce = %+v, %v; want 23 rows deleted", res, err)
		}
		var left int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM logs`).Scan(&left); err != nil || left != 2 {
			t.Errorf("%d rows left (%v), want 2", left, err)
		}
	})
}

func TestAddRefusesNamesThatAreNotPlain(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a table name with SQL in it was taken")
		}
	}()
	New(nil).Add(Rule{Name: "x", Table: "t; DROP TABLE users", Column: "c", Keep: func(context.Context) time.Duration { return time.Hour }})
}

func TestRegisterAddsTheJob(t *testing.T) {
	reg := jobs.New()
	New(nil).Register(reg)
	if names := reg.Names(); len(names) != 1 || names[0] != "housekeeping" {
		t.Errorf("jobs %v", names)
	}
}

// A table keyed by two columns is cleaned by both, and Removed hears of a
// run that deleted rows, never of one that deleted none.
func TestRunOnceTakesAKeyOfTwoColumnsAndTellsRemoved(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		ddl := db.Pick(`CREATE TABLE seen (account_id INTEGER NOT NULL, hash TEXT NOT NULL, at TEXT NOT NULL, PRIMARY KEY (account_id, hash))`,
			`CREATE TABLE seen (account_id BIGINT NOT NULL, hash TEXT NOT NULL, at TIMESTAMPTZ NOT NULL, PRIMARY KEY (account_id, hash))`)
		if _, err := db.Exec(ctx, ddl); err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
		// The same hash for two accounts: only the old row goes.
		for _, row := range []struct {
			account int
			age     time.Duration
		}{{1, 48 * time.Hour}, {2, time.Minute}} {
			if _, err := db.Exec(ctx, `INSERT INTO seen (account_id, hash, at) VALUES (?, 'h', ?)`, row.account, store.TimeValue(now.Add(-row.age))); err != nil {
				t.Fatal(err)
			}
		}
		s := New(db)
		s.now = func() time.Time { return now }
		removed := 0
		s.Add(Rule{Name: "seen", Table: "seen", Column: "at", Key: "account_id, hash", Removed: func() { removed++ },
			Keep: func(context.Context) time.Duration { return 24 * time.Hour }})
		res, err := s.RunOnce(ctx)
		if err != nil || len(res) != 1 || res[0].Deleted != 1 || removed != 1 {
			t.Fatalf("RunOnce = %+v, %v, removed %d; want one row deleted and one call", res, err, removed)
		}
		var account int
		if err := db.QueryRow(ctx, `SELECT account_id FROM seen`).Scan(&account); err != nil || account != 2 {
			t.Fatalf("left account %d, %v; want 2", account, err)
		}
		if _, err := s.RunOnce(ctx); err != nil || removed != 1 {
			t.Fatalf("a run without old rows: %v, removed %d", err, removed)
		}
	})
}

// TestUnlessKeepsRowsPastTheirTime: a rule's Unless keeps the old rows
// that meet it, read at every run, and the others go on time (#519).
func TestUnlessKeepsRowsPastTheirTime(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		ddl := db.Pick(`CREATE TABLE held (id INTEGER PRIMARY KEY, kind TEXT NOT NULL, created_at TEXT NOT NULL)`,
			`CREATE TABLE held (id INTEGER PRIMARY KEY, kind TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL)`)
		if _, err := db.Exec(ctx, ddl); err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
		for id, kind := range map[int]string{1: "kept", 2: "gone", 3: "kept"} {
			if _, err := db.Exec(ctx, `INSERT INTO held (id, kind, created_at) VALUES (?, ?, ?)`, id, kind, store.TimeValue(now.AddDate(0, 0, -40))); err != nil {
				t.Fatal(err)
			}
		}
		s := NewAt(db, func() time.Time { return now })
		hold := "kept"
		s.Add(Rule{Name: "held", Table: "held", Column: "created_at",
			Keep: func(context.Context) time.Duration { return 30 * 24 * time.Hour },
			Unless: func(context.Context) (string, []any, error) {
				if hold == "" {
					return "", nil, nil
				}
				return `kind = ?`, []any{hold}, nil
			}})
		count := func() int {
			var n int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM held`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		if res, err := s.RunOnce(ctx); err != nil || len(res) != 1 || res[0].Deleted != 1 || count() != 2 {
			t.Fatalf("with the rows held: %+v, %v, %d left; want the one not held gone", res, err, count())
		}
		hold = ""
		if res, err := s.RunOnce(ctx); err != nil || len(res) != 1 || res[0].Deleted != 2 || count() != 0 {
			t.Errorf("released: %+v, %v, %d left; want all gone", res, err, count())
		}
	})
}
