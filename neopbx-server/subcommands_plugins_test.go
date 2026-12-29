package main

import (
	"bytes"
	"encoding/json"
	"os"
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

	// Start a real server and verify the helper is running, then stop it live via CLI.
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
	if !snap.Live || snap.Disabled || !snap.HelperRunning || snap.HelperPID == 0 {
		t.Fatalf("expected live running helper: %+v", snap)
	}
	// MarkReady must have reset FailedStarts to 0.
	if st, err := pluginhost.ReadState(dir); err != nil || st.FailedStarts != 0 {
		t.Fatalf("expected FailedStarts=0 after ready, got %+v err=%v", st, err)
	}

	// Live disable immediately stops the helper while the server keeps running.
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
		t.Fatalf("expected live disabled helper: %+v", snap)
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
