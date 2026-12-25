package main

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

func TestNativeInstallOutsideTheServiceEnvironment(t *testing.T) {
	if !needsUpdateUnit("auto", applianceBinary) || needsUpdateUnit("auto", "/tmp/neopbx-server") {
		t.Error("only the installed native binary should need a unit in auto mode")
	}
}

func TestNativeInstallRequiresTheRollbackService(t *testing.T) {
	ownLock(t)
	cfg := &config.Config{DataDir: t.TempDir(), InstallKind: updater.KindNative}
	var stderr bytes.Buffer
	install := func(args ...string) int {
		stderr.Reset()
		return runUpdateInstall(t.Context(), cfg, updater.Source{}, args, io.Discard, &stderr)
	}
	if code := install(); code != exitUsage || !strings.Contains(stderr.String(), "--systemd-unit") {
		t.Error("a native install must require the service that handles rollback")
	}
	if code := install("--request", "--systemd-unit", "neopbx-server.service"); code != exitOK {
		t.Error("the service must be able to check for a request")
	}
	if err := updater.WriteRequest(cfg.DataDir, updater.Request{Version: "1.2.0"}); err != nil {
		t.Fatal(err)
	}
	if code := install("--request"); code != exitUsage {
		t.Error("the native installer accepted a request without the service")
	}
	if _, err := updater.ReadRequest(cfg.DataDir); err != nil {
		t.Error("a refused install must leave the request for the service")
	}
	cfg.InstallKind = updater.KindBinary
	if code := install(); code != exitFailed || !strings.Contains(stderr.String(), updater.ErrNoKey.Error()) {
		t.Error("a standalone install must reach the release check without a unit")
	}
}

// The server's own request for its release's neopbx.sh (#2596) installs no
// release and is taken once, and only a native install takes it.
func TestARequestForTheManagerScriptInstallsNoRelease(t *testing.T) {
	ownLock(t)
	for kind, want := range map[string]int{updater.KindNative: exitOK, updater.KindBinary: exitFailed} {
		cfg := &config.Config{DataDir: t.TempDir(), InstallKind: kind}
		if err := updater.WriteRequest(cfg.DataDir, updater.Request{Version: "9.9.9", Action: updater.ActionManager}); err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		// The source has no key: an install would fail with ErrNoKey
		code := runUpdateInstall(t.Context(), cfg, updater.Source{}, []string{"--request", "--systemd-unit", "neopbx-server.service"}, &out, &stderr)
		if code != want || strings.Contains(stderr.String(), updater.ErrNoKey.Error()) {
			t.Errorf("%s: exit %d, %s", kind, code, stderr.String())
		}
		if _, err := updater.ReadRequest(cfg.DataDir); err == nil {
			t.Errorf("%s: the request stayed", kind)
		}
	}
}

func ownLock(t *testing.T) {
	t.Helper()
	old := managerLock
	managerLock = filepath.Join(t.TempDir(), "lock")
	t.Cleanup(func() { managerLock = old })
}

// An update from the console does not run beside neopbx.sh (#3109).
func TestAnUpdateDoesNotRunBesideTheManager(t *testing.T) {
	ownLock(t)
	release, err := lockManager()
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{DataDir: t.TempDir(), InstallKind: updater.KindNative}
	install := func() string {
		if err := updater.WriteRequest(cfg.DataDir, updater.Request{Version: "9.9.9"}); err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		runUpdateInstall(t.Context(), cfg, updater.Source{}, []string{"--request", "--systemd-unit", "neopbx-server.service"}, io.Discard, &stderr)
		return stderr.String()
	}
	if out := install(); !strings.Contains(out, errManagerBusy.Error()) {
		t.Errorf("beside neopbx.sh: %s", out)
	}
	if r := updater.LastResult(cfg.DataDir); r == nil || r.Outcome != updater.OutcomeFailed {
		t.Errorf("the page shows %+v", r)
	}
	release()
	if out := install(); !strings.Contains(out, updater.ErrNoKey.Error()) {
		t.Errorf("afterwards: %s", out)
	}
}
