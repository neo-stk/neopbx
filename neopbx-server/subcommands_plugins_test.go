package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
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

	// Live disable when no helper is running reports accurately instead of claiming it stopped one.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"plugins", "disable"}, &out, &errOut); code != exitOK {
		t.Fatalf("live disable text: code=%d err=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "no plugin helper was running") {
		t.Errorf("live disable output = %q, want message saying no helper was running", out.String())
	}

	// Live disable --json persists and stays off while the server keeps running.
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
	if !snap.Live || !snap.Disabled || snap.HelperRunning || snap.StoppedHelper {
		t.Fatalf("expected live disabled state with StoppedHelper=false: %+v", snap)
	}
}

func TestUnrelatedServerStartFailuresDoNotLatchPluginsOff(t *testing.T) {
	dir := isolate(t)

	// Occupy a local TCP port so four consecutive server starts fail for an
	// unrelated reason (port already in use), never touching plugin startup.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	t.Setenv("NEOPBX_HOST", "127.0.0.1")
	t.Setenv("NEOPBX_PORT", port)

	for i := 1; i <= pluginhost.MaxFailedStarts+1; i++ {
		if code := serve(nil, io.Discard, io.Discard, serveHooks{}); code == exitOK {
			t.Fatalf("attempt %d unexpectedly succeeded on occupied port %s", i, port)
		}
	}

	st, err := pluginhost.ReadState(dir)
	if err != nil {
		t.Fatalf("ReadState: %v", err)
	}
	if st.Disabled || st.FailedStarts != 0 {
		t.Fatalf("unrelated port-collision failures must not count or latch plugins off: %+v", st)
	}
}

func TestThreeHelperStartupFailuresLatchPluginsOff(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses /bin/false helper binary")
	}
	dir := isolate(t)

	// Fail 3 real helper start attempts using a failing helper binary.
	for i := 1; i <= pluginhost.MaxFailedStarts; i++ {
		sup, err := pluginhost.NewSupervisor(pluginhost.SupervisorOptions{
			Binary:        "/bin/false",
			DataDir:       dir,
			ConfigEnabled: true,
			LazyStart:     true,
		})
		if err != nil {
			t.Fatalf("NewSupervisor %d: %v", i, err)
		}
		if err := sup.Start(context.Background()); err == nil {
			_ = sup.Close()
			t.Fatalf("attempt %d unexpectedly succeeded", i)
		}
		_ = sup.Close()
	}

	// Fourth attempt with the real server binary must latch plugins off and refuse
	// to start the helper.
	sup, err := pluginhost.NewSupervisor(pluginhost.SupervisorOptions{
		DataDir:       dir,
		ConfigEnabled: true,
		LazyStart:     true,
	})
	if err != nil {
		t.Fatalf("NewSupervisor 4: %v", err)
	}
	defer func() { _ = sup.Close() }()

	if err := sup.Start(context.Background()); !errors.Is(err, pluginhost.ErrDisabled) {
		t.Fatalf("4th Start error = %v, want ErrDisabled", err)
	}
	liveSnap := sup.Status()
	if !liveSnap.Disabled || liveSnap.Reason != pluginhost.ReasonFailedStarts || liveSnap.HelperRunning {
		t.Fatalf("expected plugins latched off: %+v", liveSnap)
	}

	// Persisted state.json and CLI status must agree.
	st, err := pluginhost.ReadState(dir)
	if err != nil || !st.Disabled || st.Reason != pluginhost.ReasonFailedStarts || st.FailedStarts != pluginhost.MaxFailedStarts {
		t.Fatalf("state.json disagrees with latch: st=%+v err=%v", st, err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"plugins", "status", "--json"}, &out, &errOut); code != exitOK {
		t.Fatalf("status after latch: code=%d err=%q", code, errOut.String())
	}
	var cliSnap struct {
		Live bool `json:"live"`
		pluginhost.StatusSnapshot
	}
	if err := json.Unmarshal(out.Bytes(), &cliSnap); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !cliSnap.Disabled || cliSnap.Reason != pluginhost.ReasonFailedStarts || cliSnap.FailedStarts != pluginhost.MaxFailedStarts {
		t.Fatalf("CLI status disagrees with state.json: %+v", cliSnap)
	}
}

func TestPluginsDisableExitsNonZeroWhenLiveServerUnreachable(t *testing.T) {
	dir := isolate(t)
	badSock := filepath.Join(dir, "unreachable.sock")
	if err := pluginhost.WriteControlEndpoint(dir, pluginhost.ControlEndpoint{Socket: badSock, PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := run([]string{"plugins", "disable"}, &out, &errOut)
	if code == exitOK {
		t.Fatalf("expected non-zero exit when live server control socket is unreachable (stdout=%q stderr=%q)", out.String(), errOut.String())
	}
	if !strings.Contains(errOut.String(), "could not reach running server") {
		t.Errorf("stderr = %q, want message explaining live server was unreachable", errOut.String())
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
