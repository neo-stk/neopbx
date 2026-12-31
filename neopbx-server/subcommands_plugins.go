package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/pluginhost"
)

func init() {
	subcommands["plugins"] = subcommand{
		usage:   "plugins disable|enable|status [--json]   stop all plugins at once, re-enable them, or inspect the helper process",
		run:     runPlugins,
		asOwner: true,
	}
}

func runPlugins(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["plugins"].usage)
		return exitUsage
	}
	action := args[0]
	fs := flag.NewFlagSet("plugins "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print status as JSON")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["plugins"].usage)
		return exitUsage
	}

	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server plugins: %v\n", err)
		return exitFailed
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var (
		snap pluginhost.StatusSnapshot
		live bool
	)
	switch action {
	case "disable":
		snap, live, err = pluginhost.ControlDisable(ctx, cfg.DataDir, cfg.Plugins)
	case "enable":
		snap, live, err = pluginhost.ControlEnable(ctx, cfg.DataDir, cfg.Plugins)
	case "status":
		snap, live, err = pluginhost.ControlStatus(ctx, cfg.DataDir, cfg.Plugins)
	default:
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["plugins"].usage)
		return exitUsage
	}
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server plugins %s: %v\n", action, err)
		return exitFailed
	}

	if *asJSON {
		out := struct {
			Live bool `json:"live"`
			pluginhost.StatusSnapshot
		}{Live: live, StatusSnapshot: snap}
		_ = json.NewEncoder(stdout).Encode(out)
		return exitOK
	}

	switch action {
	case "disable":
		if live && snap.StoppedHelper {
			fmt.Fprintln(stdout, "Plugins disabled; stopped the running plugin helper immediately.")
		} else if live {
			fmt.Fprintln(stdout, "Plugins disabled; no plugin helper was running.")
		} else {
			fmt.Fprintln(stdout, "Plugins disabled; the server will start without the plugin helper.")
		}
	case "enable":
		if !snap.ConfigEnabled {
			fmt.Fprintln(stdout, "Cleared the plugin disable switch, but NEOPBX_PLUGINS=off still keeps plugins off.")
		} else if live && snap.HelperRunning {
			fmt.Fprintf(stdout, "Plugins enabled; helper running (pid %d, engine %s).\n", snap.HelperPID, snap.EngineMode)
		} else if live {
			fmt.Fprintln(stdout, "Plugins enabled; helper stays stopped until plugins are active.")
		} else {
			fmt.Fprintln(stdout, "Plugins enabled; the helper will start on demand when plugins are active.")
		}
	case "status":
		state := "enabled"
		if snap.Disabled {
			state = "disabled"
			if snap.Reason != "" {
				state += " (" + snap.Reason + ")"
			}
		}
		fmt.Fprintf(stdout, "State: %s\n", state)
		if snap.FailedStarts > 0 {
			fmt.Fprintf(stdout, "Consecutive failed starts: %d/%d\n", snap.FailedStarts, pluginhost.MaxFailedStarts)
		}
		if live && snap.HelperRunning {
			fmt.Fprintf(stdout, "Helper: running (pid %d, engine %s, sandbox seccomp=%s landlock=%s, nice %d, rss %d MiB, active %d, restarts %d)\n",
				snap.HelperPID, snap.EngineMode, snap.Sandbox.Seccomp, snap.Sandbox.Landlock, snap.HelperNice, snap.HelperRSS>>20, snap.ActiveCalls, snap.Restarts)
			if snap.EngineNote != "" {
				fmt.Fprintf(stdout, "Note: %s\n", snap.EngineNote)
			}
		} else if live {
			fmt.Fprintln(stdout, "Helper: stopped (server running)")
			if snap.SandboxError != "" {
				fmt.Fprintf(stdout, "Sandbox error: %s\n", snap.SandboxError)
			}
		} else {
			fmt.Fprintln(stdout, "Helper: stopped (server not running)")
		}
		fmt.Fprintf(stdout, "Limits: concurrency %d, helper ceiling %d MiB, wasm pool %d MiB, instance memory %d MiB, module max %d MiB\n",
			snap.Limits.Concurrency,
			snap.Limits.HelperMemoryBytes>>20,
			snap.Limits.WasmPoolBytes>>20,
			(uint64(snap.Limits.MaxMemoryPages)*pluginhost.WasmPageBytes)>>20,
			snap.Limits.MaxModuleBytes>>20,
		)
	}
	return exitOK
}
