package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// What Asterisk has left of call flow recordings goes after a day when the
// recording part keeps the message (#546); files from before that are the
// only copy and stay their 30 days.
func TestLeftoverFlowRecordingsGoInTime(t *testing.T) {
	dir, now := t.TempDir(), time.Date(2027, 1, 31, 12, 0, 0, 0, time.UTC)
	for name, age := range map[string]time.Duration{
		"1-00112233445566aa.wav":         25 * time.Hour,
		"1-00112233445566ab.wav":         23 * time.Hour,
		"1-heard-3f2a9c1e0b7d4a55-1.wav": 25 * time.Hour,
		"1-heard-3f2a9c1e0b7d4a55-2.wav": 23 * time.Hour,
		"1-3f2a9c1e0b7d4a55-1.wav":       29 * 24 * time.Hour,
		"1-3f2a9c1e0b7d4a55-2.wav":       31 * 24 * time.Hour,
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	if n := removeOldRecordings(dir, now); n != 3 {
		t.Errorf("%d files went, want 3", n)
	}
	var left []string
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		left = append(left, f.Name())
	}
	if !slices.Equal(left, []string{"1-00112233445566ab.wav", "1-3f2a9c1e0b7d4a55-1.wav", "1-heard-3f2a9c1e0b7d4a55-2.wav"}) {
		t.Errorf("left %v", left)
	}
}
