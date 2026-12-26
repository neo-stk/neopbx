package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/pbxcli"
)

// The command line (package pbxcli) lives in the server binary. It runs
// when the binary is called neopbx (the installers add that name as a
// link or a copy), or as `neopbx-server cli ...` with any name.
// `neopbx local <command>` runs the commands of subcommands.go.

// cliName reports whether the program was started as neopbx.
func cliName(arg0 string) bool {
	// Either separator: a Windows path reads the same on every system
	name := strings.ToLower(arg0[strings.LastIndexAny(arg0, `/\`)+1:])
	name = strings.TrimSuffix(name, ".exe")
	return name == "neopbx"
}

// runCLI runs the command line. `neopbx local ...` reads the server's env
// file first and, as the server's own commands do, stops with status 1
// when the file is named but cannot be read; the other commands talk to a
// server over HTTP and leave it alone.
func runCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "local" {
		if err := loadEnvFile(); err != nil {
			fmt.Fprintf(stderr, "neopbx: %v\n", err)
			return exitFailed
		}
	}
	env := pbxcli.OSEnv(version(), localCommands())
	env.Stdout, env.Stderr = stdout, stderr
	return pbxcli.Main(args, env)
}

// localCommands are the server binary's own commands for `neopbx local`:
// every command of subcommands.go but cli itself.
func localCommands() map[string]pbxcli.LocalCommand {
	out := map[string]pbxcli.LocalCommand{}
	for name, cmd := range subcommands {
		if name == "cli" {
			continue
		}
		out[name] = pbxcli.LocalCommand{Usage: cmd.usage, Run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
			return cmd.start(args, stdout, stderr)
		}}
	}
	return out
}

// cliSubcommand is `neopbx-server cli ...`, the command line under any
// name.
func cliSubcommand() subcommand {
	return subcommand{
		usage: "cli <group> <action> ...     the command line (also installed as neopbx); cli --help lists everything",
		run: func(args []string, stdout, stderr io.Writer) int {
			env := pbxcli.OSEnv(version(), localCommands())
			env.Stdout, env.Stderr = stdout, stderr
			return pbxcli.Main(args, env)
		},
	}
}
