package main

import (
	"bytes"
	"io"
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
