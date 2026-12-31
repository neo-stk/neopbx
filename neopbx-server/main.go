// Command neopbx-server is the NeoPBX server: the call engine, the API,
// the command line and the web console in one binary.
//
// Without a command it runs the server (serve.go) until SIGINT or SIGTERM.
// A first argument that does not start with "-" names a command of the
// table in subcommands.go. The exit status is 0 after a normal stop, 1
// when the start failed, 2 for a usage error and 3 after a restart the
// server asked for, which the service manager answers with a new start.
//
// Started under the name neopbx, or as `neopbx-server cli ...`, the
// binary is the command line (cli.go, package pbxcli) with its own exit
// statuses.
//
// The env file NEOPBX_ENV_FILE names is read before anything else, so the
// flags, the commands and every setting see what it sets. When it is named
// and cannot be read, the start and every command end with status 1.
package main

import (
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/pluginhost"
	"github.com/neodeskapp/neopbx/neopbx-server/speech/whisper"
	"io"
	"os"
	"strings"
	"time"
	// The time zone data, for a system without the tzdata package.
	_ "time/tzdata"

	"github.com/neodeskapp/neopbx/neopbx-server/internal/envfile"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/productversion"
)

// Commit and BuildDate are set by the build with -ldflags "-X main.Commit=... -X main.BuildDate=...".
var (
	Commit    = ""
	BuildDate = ""
)

// Exit statuses.
const (
	exitOK      = 0
	exitFailed  = 1
	exitUsage   = 2
	exitRestart = 3
	// reset-password: an owner signs in elsewhere, and --sign-in-here helps.
	// The VM image's screen asks then (appliance/rootfs).
	exitSignInHere = 4
)

func main() {
	// The fax renderer starts its programs through the server's own
	// binary, which sets their resource limits first (fax/document).
	document.MaybeLimitedExec()
	// The local speech engine runs the same way, at a lower priority
	// (speech/whisper).
	whisper.MaybeLimitedExec()
	// The isolated plugin helper runs from this binary with no server
	// environment, database, or secrets (pluginhost).
	pluginhost.MaybeHelperMain()
	// And the part of a backup by root that works as the server's account
	maybeBackupForRoot(runBackupForRoot)
	if cliName(os.Args[0]) {
		os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is the command line: it takes the arguments after the program's
// name and returns the exit status.
func run(args []string, stdout, stderr io.Writer) int {
	began := time.Now()
	if err := loadEnvFile(); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		if len(args) == 0 {
			// The unit starts it again (serve)
			slowDown(began)
		}
		return exitFailed
	}
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return runSubcommand(args, stdout, stderr)
	}
	for _, a := range args {
		if a == "--version" || a == "-version" || a == "-v" {
			fmt.Fprintln(stdout, versionLine())
			return exitOK
		}
	}
	return serve(args, stdout, stderr, serveHooks{})
}

// loadEnvFile fills the environment from NEOPBX_ENV_FILE; a set variable
// keeps its value. A file that is named but cannot be read is an error:
// starting on the defaults would lose the database address and the secret
// it holds.
func loadEnvFile() error {
	path := os.Getenv("NEOPBX_ENV_FILE")
	if path == "" {
		return nil
	}
	if _, err := envfile.Load(path, os.Getenv, os.Setenv); err != nil {
		return fmt.Errorf("%w (NEOPBX_ENV_FILE)", err)
	}
	return nil
}

// version is the product version this binary was built as.
func version() string { return productversion.Product() }

// versionLine is what "version" prints: the product version, then the
// commit and build date when the build set them.
func versionLine() string {
	line := "neopbx-server " + version()
	if Commit != "" {
		line += " (" + Commit
		if BuildDate != "" {
			line += ", " + BuildDate
		}
		line += ")"
	}
	return line
}
