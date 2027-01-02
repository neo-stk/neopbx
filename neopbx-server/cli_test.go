package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/internal/productversion"
)

// The binary is the command line under the name neopbx, whatever the
// folder and with .exe on Windows; any other name is the server.
func TestTheNameNeopbxIsTheCommandLine(t *testing.T) {
	for arg0, want := range map[string]bool{
		"neopbx": true, "/usr/local/bin/neopbx": true, `C:\Program Files\NeoPBX\neopbx.exe`: true, "./NEOPBX": true,
		"neopbx-server": false, "/usr/bin/neopbx-server": false, "neopbx.sh": false, "": false,
	} {
		if got := cliName(arg0); got != want {
			t.Errorf("cliName(%q) = %v, want %v", arg0, got, want)
		}
	}
}

// `neopbx-server cli ...` runs the command line, and `neopbx local` runs
// the server's own commands with their arguments.
func TestCliAndLocalRunTheirCommands(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"cli", "version"}, &out, &errOut); code != 0 || out.String() != "neopbx "+productversion.Product()+"\n" {
		t.Errorf("cli version: %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := run([]string{"cli", "server", "--help"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "health") {
		t.Errorf("cli server --help: %d %q", code, out.String())
	}
	out.Reset()
	if code := runCLI([]string{"local", "version"}, &out, &errOut); code != 0 || out.String() != versionLine()+"\n" {
		t.Errorf("local version: %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := runCLI([]string{"local", "env", "nope"}, &out, &errOut); code != exitUsage || !strings.Contains(errOut.String(), "env template") {
		t.Errorf("local env nope: %d %q", code, errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := runCLI([]string{"local"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "migrate [--status]") || strings.Contains(errOut.String(), "cli <group>") {
		t.Errorf("local alone: %d %q", code, errOut.String())
	}
	errOut.Reset()
	if code := runCLI([]string{"nope"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), `no command group "nope"`) {
		t.Errorf("an unknown group: %d %q", code, errOut.String())
	}
}

// `neopbx local` stops on an env file it cannot read, as the server's
// commands do; a command for a server over HTTP does not read the file.
func TestLocalStopsOnAnUnreadableEnvFile(t *testing.T) {
	isolate(t)
	missing := filepath.Join(t.TempDir(), "missing.env")
	t.Setenv("NEOPBX_ENV_FILE", missing)
	var out, errOut bytes.Buffer
	if code := runCLI([]string{"local", "version"}, &out, &errOut); code != exitFailed || out.Len() != 0 || !strings.Contains(errOut.String(), "NEOPBX_ENV_FILE") {
		t.Errorf("local version: %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := runCLI([]string{"version"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), productversion.Product()) {
		t.Errorf("version: %d %q %q", code, out.String(), errOut.String())
	}
}
