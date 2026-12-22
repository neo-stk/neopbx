package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// "meetings live" counts the live meetings, which the native install asks
// before it starts LiveKit again (#506).
func TestMeetingsLiveCountsTheLiveMeetings(t *testing.T) {
	t.Setenv("NEOPBX_DATA_DIR", t.TempDir())
	startFromMigrated(t)
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), cfg.Database, cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	live := func() string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := runMeetings([]string{"live"}, &out, &errs); code != exitOK {
			t.Fatalf("exit %d: %s", code, errs.String())
		}
		return strings.TrimSpace(out.String())
	}
	if got := live(); got != "0" {
		t.Errorf("no meeting: %q", got)
	}
	now := store.TimeValue(time.Now())
	for i, since := range []any{now, nil, now} {
		if _, err := db.Exec(t.Context(), `INSERT INTO meetings (department_id, kind, title, link, number, live_since, created_at, updated_at)
			VALUES ((SELECT id FROM departments ORDER BY id LIMIT 1), 'meeting', 'M', ?, ?, ?, ?, ?)`,
			"link"+string(rune('a'+i)), "9000"+string(rune('0'+i)), since, now, now); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	if got := live(); got != "2" {
		t.Errorf("two of three live: %q", got)
	}
	var errs bytes.Buffer
	if code := runMeetings([]string{"rooms"}, &bytes.Buffer{}, &errs); code != exitUsage {
		t.Errorf("an unknown word: %d", code)
	}
}
