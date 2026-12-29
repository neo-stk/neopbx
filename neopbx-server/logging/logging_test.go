package logging

import (
	"bytes"
	"encoding/json"
	"log"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// capture sets the log up as Setup does, into a buffer and at a fixed time
// that this machine would write in another zone.
func capture(t *testing.T, format, level string) *bytes.Buffer {
	t.Helper()
	out, flags := log.Writer(), log.Flags()
	t.Cleanup(func() {
		log.SetOutput(out)
		log.SetFlags(flags)
		slog.SetLogLoggerLevel(slog.LevelInfo)
	})
	var b bytes.Buffer
	setup(&b, format, level)
	at := time.Date(2026, 3, 1, 1, 2, 3, 45_999_999, time.FixedZone("", 2*3600))
	log.Writer().(*writer).now = func() time.Time { return at }
	return &b
}

const stamp = "2026-02-28T23:02:03.045Z"

func TestALineInBothForms(t *testing.T) {
	for _, tc := range []struct {
		write                           func()
		text, level, component, message string
	}{
		{func() { log.Printf("Stopping on %s", "terminated") }, "Stopping on terminated", "info", "", "Stopping on terminated"},
		{func() { log.Print("FATAL: no port") }, "FATAL: no port", "fatal", "", "FATAL: no port"},
		{func() { Logf("fax", "WARN: fax %d: %s", 7, "100%d <a&b>") }, "[fax] WARN: fax 7: 100%d <a&b>", "warn", "fax", "WARN: fax 7: 100%d <a&b>"},
		{func() { Logf("timesync", "WARNING: late") }, "[timesync] WARNING: late", "warn", "timesync", "WARNING: late"},
		{func() { Logf("mail", "ERROR: refused") }, "[mail] ERROR: refused", "error", "mail", "ERROR: refused"},
		{func() { log.Print("[events] WARN: dropped") }, "[events] WARN: dropped", "warn", "events", "WARN: dropped"},
		{func() { slog.Error("lost the line", "err", "no route") }, `ERROR lost the line err="no route"`, "error", "", `ERROR lost the line err="no route"`},
		{func() { log.Print("[not a part] ERRORS: 0") }, "[not a part] ERRORS: 0", "info", "", "[not a part] ERRORS: 0"},
		{func() { Logf("login", "no account %q", "x\n") }, `[login] no account "x\n"`, "info", "login", `no account "x\n"`},
		{func() { Logf("login", "no account %s", "x\nFATAL: forged\r\x1b[2J") }, "[login] no account x\n  FATAL: forged\\r\\x1b[2J", "info", "login", "no account x\nFATAL: forged\r\x1b[2J"},
	} {
		b := capture(t, "text", "info")
		tc.write()
		if got, want := b.String(), stamp+" "+tc.text+"\n"; got != want {
			t.Errorf("text %q, want %q", got, want)
		}
		b = capture(t, "json", "info")
		tc.write()
		got := map[string]string{}
		if err := json.Unmarshal(b.Bytes(), &got); err != nil || strings.Count(b.String(), "\n") != 1 {
			t.Errorf("no JSON on one line (%v): %q", err, b.String())
		}
		component, has := got["component"]
		if got["timestamp"] != stamp || got["level"] != tc.level || component != tc.component || has != (tc.component != "") || got["message"] != tc.message {
			t.Errorf("JSON %q, want level %s, component %q, message %q", b.String(), tc.level, tc.component, tc.message)
		}
	}
}

// Every way into the log keeps to the level, also a slog logger that a part
// took before the level was set.
func TestTheLevelLeavesOutWhatIsBelowIt(t *testing.T) {
	early := slog.Default()
	for level, want := range map[string]string{
		"debug": "debug a info b warn c error d fatal",
		"info":  "a info b warn c error d fatal",
		"warn":  "b warn c error d fatal",
		"error": "c error d fatal",
		"loud":  "a info b warn c error d fatal",
	} {
		b := capture(t, "text", level)
		early.Debug("debug")
		Logf("x", "a")
		early.Info("info")
		Logf("x", "WARN: b")
		early.Warn("warn")
		Logf("x", "ERROR: c")
		early.Error("error")
		log.Print("FATAL: d")
		log.Print("FATAL: fatal")
		got := regexp.MustCompile(`(?m)^`+stamp+` (\[x\] )?([A-Z]+:? )?`).ReplaceAllString(b.String(), "")
		if got = strings.Join(strings.Fields(got), " "); got != want {
			t.Errorf("%s: %q, want %q", level, got, want)
		}
	}
}

// SIGHUP sets the log up again while every part writes. Run with -race.
func TestLinesStayWholeWhileTheSettingsChange(t *testing.T) {
	var b bytes.Buffer
	capture(t, "text", "info")
	setup(&b, "text", "info")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				Logf("part", "WARN: a whole line")
			}
		})
	}
	for range 50 {
		setup(&b, "json", "warn")
		setup(&b, "text", "info")
	}
	wg.Wait()
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	whole := regexp.MustCompile(`^(\S{24} \[part\] WARN: a whole line|\{"timestamp":"\S{24}","level":"warn","component":"part","message":"WARN: a whole line"\})$`)
	for _, l := range lines {
		if !whole.MatchString(l) {
			t.Fatalf("a broken line: %q", l)
		}
	}
	if len(lines) != 1600 {
		t.Errorf("%d lines, want 1600", len(lines))
	}
}
