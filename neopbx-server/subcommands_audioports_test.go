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

// "audio-ports" says how many calls the saved audio port range carries and
// what the call limits add up to, which the install scripts read at
// install, update and status; "update status" and "update check" print
// the line while the range is too small (#1815).
func TestAudioPortsSaysWhatTheRangeCarriesAgainstTheCallLimits(t *testing.T) {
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
	for k, v := range map[string]string{"rtp.port_start": "10082", "rtp.port_end": "10101"} {
		if err := db.SetConfig(t.Context(), k, v); err != nil {
			t.Fatal(err)
		}
	}
	ports := func() string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := runAudioPorts(nil, &out, &errs); code != exitOK {
			t.Fatalf("exit %d: %s", code, errs.String())
		}
		return out.String()
	}
	if got := ports(); got != "carried=5\nlimits=0\n" {
		t.Errorf("no call limits: %q", got)
	}
	if line := audioPortsLine(t.Context()); line != "" {
		t.Errorf("a line without call limits: %q", line)
	}
	now := store.TimeValue(time.Now())
	if _, err := db.Exec(t.Context(), `INSERT INTO trunks (name, enabled, call_limit, created_at, updated_at) VALUES ('Carrier', 1, 30, ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `INSERT INTO trunks (name, enabled, call_limit, created_at, updated_at) VALUES ('Off', 0, 50, ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if got := ports(); got != "carried=5\nlimits=30\n" {
		t.Errorf("one enabled trunk with 30: %q", got)
	}
	if line := audioPortsLine(t.Context()); !strings.Contains(line, "carry 5 calls at once") || !strings.Contains(line, "(30)") {
		t.Errorf("the line for 5 against 30: %q", line)
	}
	var errs bytes.Buffer
	if code := runAudioPorts([]string{"extra"}, &bytes.Buffer{}, &errs); code != exitUsage {
		t.Errorf("an extra word: %d", code)
	}
}
