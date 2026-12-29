package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/pluginhost"
)

func TestMain(m *testing.M) {
	pluginhost.MaybeHelperMain()
	os.Exit(m.Run())
}

func TestPluginsSubcommandOfflineAndLive(t *testing.T) {
	dir := isolate(t)

	// Offline status starts enabled, server not running.
	var out, errOut bytes.Buffer
	if code := run([]string{"plugins", "status", "--json"}, &out, &errOut); code != exitOK {
		t.Fatalf("offline status: code=%d err=%q", code, errOut.String())
	}
	var snap struct {
		Live bool `json:"live"`
		pluginhost.StatusSnapshot
	}
	if err := json.Unmarshal(out.Bytes(), &snap); err != nil {
		t.Fatalf("decode status: %v (%q)", err, out.String())
	}
	if snap.Live || snap.Disabled || !snap.ConfigEnabled {
		t.Fatalf("unexpected offline status: %+v", snap)
	}

	// Offline disable persists state.json.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"plugins", "disable"}, &out, &errOut); code != exitOK {
		t.Fatalf("offline disable: code=%d err=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Plugins disabled") {
		t.Errorf("disable output = %q", out.String())
	}
	st, err := pluginhost.ReadState(dir)
	if err != nil || !st.Disabled || st.Reason != pluginhost.ReasonOperator {
		t.Fatalf("state after offline disable: %+v err=%v", st, err)
	}

	// Offline enable clears state.json.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"plugins", "enable"}, &out, &errOut); code != exitOK {
		t.Fatalf("offline enable: code=%d err=%q", code, errOut.String())
	}

	// Start a real server with no plugins: no helper process must be spawned.
	startServer(t)

	out.Reset()
	errOut.Reset()
	if code := run([]string{"plugins", "status", "--json"}, &out, &errOut); code != exitOK {
		t.Fatalf("live status: code=%d err=%q", code, errOut.String())
	}
	snap = struct {
		Live bool `json:"live"`
		pluginhost.StatusSnapshot
	}{}
	if err := json.Unmarshal(out.Bytes(), &snap); err != nil {
		t.Fatalf("decode live status: %v", err)
	}
	if !snap.Live || snap.Disabled || snap.HelperRunning || snap.HelperPID != 0 {
		t.Fatalf("server without plugins must not start a helper: %+v", snap)
	}
	// MarkReady must have reset FailedStarts to 0.
	if st, err := pluginhost.ReadState(dir); err != nil || st.FailedStarts != 0 {
		t.Fatalf("expected FailedStarts=0 after ready, got %+v err=%v", st, err)
	}

	// Live disable persists and stays off while the server keeps running.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"plugins", "disable", "--json"}, &out, &errOut); code != exitOK {
		t.Fatalf("live disable: code=%d err=%q", code, errOut.String())
	}
	snap = struct {
		Live bool `json:"live"`
		pluginhost.StatusSnapshot
	}{}
	if err := json.Unmarshal(out.Bytes(), &snap); err != nil {
		t.Fatalf("decode live disable: %v", err)
	}
	if !snap.Live || !snap.Disabled || snap.HelperRunning {
		t.Fatalf("expected live disabled state: %+v", snap)
	}
}

func TestServeLatchesPluginsOffAfterThreeFailedStarts(t *testing.T) {
	dir := isolate(t)
	// Simulate three consecutive failed starts prior to this boot.
	if err := pluginhost.WriteState(dir, pluginhost.State{FailedStarts: pluginhost.MaxFailedStarts}); err != nil {
		t.Fatalf("WriteState: %v", err)
	}

	startServer(t)

	var out, errOut bytes.Buffer
	if code := run([]string{"plugins", "status", "--json"}, &out, &errOut); code != exitOK {
		t.Fatalf("status after latch: code=%d err=%q", code, errOut.String())
	}
	var snap struct {
		Live bool `json:"live"`
		pluginhost.StatusSnapshot
	}
	if err := json.Unmarshal(out.Bytes(), &snap); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !snap.Live || !snap.Disabled || snap.Reason != pluginhost.ReasonFailedStarts || snap.HelperRunning {
		t.Fatalf("expected plugins latched off after 3 failed starts: %+v", snap)
	}
}

func TestThreeQuickAdminRestartsDoNotLatchPluginsOff(t *testing.T) {
	dir := isolate(t)

	for i := 1; i <= 3; i++ {
		_, _, stop, exit := startServer(t)
		close(stop)
		if code := waitExit(t, exit); code != exitOK {
			t.Fatalf("restart %d exited with %d, want %d", i, code, exitOK)
		}
	}

	st, err := pluginhost.ReadState(dir)
	if err != nil || st.Disabled || st.FailedStarts != 0 {
		t.Fatalf("after 3 quick admin restarts: st=%+v err=%v", st, err)
	}
}

func TestServeStartsWithBrokenStateFileAndUnwritablePluginsDir(t *testing.T) {
	t.Run("corrupt state.json", func(t *testing.T) {
		dir := isolate(t)
		pdir := pluginhost.StateDir(dir)
		if err := os.MkdirAll(pdir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pluginhost.StatePath(dir), []byte("{not valid json"), 0o600); err != nil {
			t.Fatal(err)
		}

		// Server must start cleanly and keep plugins off safely.
		startServer(t)

		var out, errOut bytes.Buffer
		if code := run([]string{"plugins", "status", "--json"}, &out, &errOut); code != exitOK {
			t.Fatalf("status with corrupt state: code=%d err=%q", code, errOut.String())
		}
		var snap struct {
			Live bool `json:"live"`
			pluginhost.StatusSnapshot
		}
		if err := json.Unmarshal(out.Bytes(), &snap); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		if !snap.Live || !snap.Disabled || snap.HelperRunning {
			t.Fatalf("expected live server with plugins safely disabled: %+v", snap)
		}
	})

	t.Run("unwritable plugins folder", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores directory mode bits")
		}
		dir := isolate(t)
		pdir := pluginhost.StateDir(dir)
		if err := os.MkdirAll(pdir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(pdir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(pdir, 0o700) })

		// Server must still start even when DATA_DIR/plugins cannot be written.
		startServer(t)

		if _, err := os.Stat(filepath.Join(pdir, "state.json")); err == nil {
			t.Errorf("unexpected state.json created inside read-only dir")
		}
	})
}
