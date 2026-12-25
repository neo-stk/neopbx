package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseCommunicationDevice(t *testing.T) {
	dump := `
  Communication route clients:
    pid: 1203 device: AudioDeviceAttributes: role:output type:earpiece addr: name: profiles:[] descriptors:[] cb: android.os.BinderProxy@1
    pid: 4711 device: AudioDeviceAttributes: role:output type:speaker addr: name: profiles:[] descriptors:[] cb: android.os.BinderProxy@2

  Computed Preferred communication device: AudioDeviceAttributes: role:output type:earpiece addr: name:
  Applied Preferred communication device: AudioDeviceAttributes: role:output type:earpiece addr: name:
  Active communication device: AudioDeviceAttributes: role:output type:speaker addr: name:
`
	kind, lines := parseCommunicationDevice(dump)
	if kind != "speaker" {
		t.Fatalf("active device should win: got %q from %s", kind, lines)
	}

	noActive := `
  Computed Preferred communication device: AudioDeviceAttributes: role:output type:earpiece addr: name:
  Active communication device: None
`
	if kind, _ := parseCommunicationDevice(noActive); kind != "earpiece" {
		t.Fatalf("without an active device the preferred one counts: got %q", kind)
	}
	if kind, _ := parseCommunicationDevice("nothing here"); kind != "" {
		t.Fatalf("no device: got %q", kind)
	}
	if got := deviceKind("bt_sco_hs"); got != "bluetooth" {
		t.Fatalf("bt_sco_hs: got %q", got)
	}
}

func TestParseAppWakeLocks(t *testing.T) {
	dump := `Wake Locks: size=3
  PARTIAL_WAKE_LOCK              'org.neopbx.telecom:call' ACQ=-1m2s (uid=10190 pid=1234)
  PARTIAL_WAKE_LOCK              'AudioMix' ACQ=-3s (uid=1041)
  PROXIMITY_SCREEN_OFF_WAKE_LOCK 'org.neopbx.telecom:proximity' ACQ=-5s (uid=10190 pid=1234)

Suspend Blockers: size=4
  PARTIAL_WAKE_LOCK              'org.neopbx.telecom:old' history line that must not count
`
	got := parseAppWakeLocks(dump)
	if len(got) != 2 || got[0] != "PARTIAL_WAKE_LOCK org.neopbx.telecom:call" {
		t.Fatalf("got %v", got)
	}
	if parseWakefulness("  mWakefulness=Asleep\n") != "Asleep" {
		t.Fatal("wakefulness not read")
	}
}

func TestFindUINode(t *testing.T) {
	xml := `<hierarchy><node index="0" text="" content-desc="" bounds="[0,0][1080,2400]">` +
		`<node index="1" text="Decline" content-desc="" bounds="[100,1800][300,1900]"/>` +
		`<node index="2" text="" content-desc="Answer" bounds="[700,1800][900,1900]"/>` +
		`<node index="3" text="Answer later" content-desc="" bounds="[0,0][10,10]"/>` +
		`</node></hierarchy>`
	x, y, ok := findUINode(xml, "answer")
	if !ok || x != 800 || y != 1850 {
		t.Fatalf("answer: %d,%d %v", x, y, ok)
	}
	if _, _, ok := findUINode(xml, "Hang up"); ok {
		t.Fatal("found a label that is not there")
	}
}

// A screen dump that hangs does not keep the call from being answered: the
// button is tapped where it was before, and only on the call screen (#3163).
func TestTapLabelSurvivesAHungDump(t *testing.T) {
	dir := t.TempDir()
	// Stands in for adb: "screen" is what uiautomator reads and missing while
	// it hangs, "focus" the window with the focus.
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("adb", `#!/bin/sh
cd "$(dirname "$0")"
case "$*" in
*uiautomator*) [ -f screen ] || exit 137; cat screen ;;
*mCurrentFocus*) cat focus ;;
*"input tap"*) echo "$*" >>taps ;;
esac
`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	const answer = `<node text="Answer" bounds="[600,2000][800,2200]"/>`
	tap := func(limit time.Duration) (string, error) {
		t.Helper()
		_ = os.Remove(filepath.Join(dir, "taps"))
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		err := tapLabel(ctx, "Answer", false)
		taps, _ := os.ReadFile(filepath.Join(dir, "taps"))
		return strings.TrimSpace(string(taps)), err
	}
	tappedAt.Clear()
	t.Cleanup(tappedAt.Clear)

	write("focus", "mCurrentFocus=Window{1 u0 "+callScreen+"}")
	if taps, err := tap(1500 * time.Millisecond); err == nil || taps != "" {
		t.Fatalf("nothing read, and no place known: tapped %q, %v", taps, err)
	}
	write("screen", answer)
	if taps, err := tap(10 * time.Second); err != nil || taps != "shell input tap 700 2100" {
		t.Fatalf("a screen that is read: tapped %q, %v", taps, err)
	}
	_ = os.Remove(filepath.Join(dir, "screen"))
	if taps, err := tap(10 * time.Second); err != nil || taps != "shell input tap 700 2100" {
		t.Fatalf("a hung dump on the call screen: tapped %q, %v", taps, err)
	}
	write("focus", "mCurrentFocus=Window{1 u0 com.android.launcher3/.Launcher}")
	if taps, err := tap(1500 * time.Millisecond); err == nil || taps != "" {
		t.Fatalf("no call screen: tapped %q, %v", taps, err)
	}
	write("focus", "mCurrentFocus=Window{1 u0 "+callScreen+"}")
	write("screen", `<node text="Decline" bounds="[0,0][10,10]"/>`)
	if taps, err := tap(1500 * time.Millisecond); err == nil || taps != "" {
		t.Fatalf("a screen without the button: tapped %q, %v", taps, err)
	}
}
