package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/config"
	"github.com/neo-stk/neopbx/neopbx-server/realnet"
)

// The real-network smoke test (package realnet, docs/real-network-test.md).
// It runs on the test server, as the server's user, from a systemd timer
// or by hand.

func init() {
	subcommands["realnet"] = subcommand{
		usage: "realnet run|probe|status [--settings FILE]   the real-network smoke test through a real trunk (docs/real-network-test.md)",
		run:   runRealnet,
	}
}

// The exit statuses of realnet besides exitOK and exitUsage.
const (
	exitRealnetFailed  = 1
	exitRealnetRefused = 3
)

func realnetUsage(w io.Writer) {
	fmt.Fprint(w, `usage:
  neopbx-server realnet run    [--settings FILE] [--call NUMBER] [--dry-run] [--no-github] [--wait 60s]
  neopbx-server realnet probe  [--settings FILE] [--all] [--apply] [--no-github] [--wait 60s]
  neopbx-server realnet status [--settings FILE]

run places one test call through the trunk and checks it; probe tries the
caller ID modes of a generic trunk; status prints the last result. The
settings file defaults to realnet/settings.json in the data folder.
`)
}

func runRealnet(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "run" && args[0] != "probe" && args[0] != "status") {
		realnetUsage(stderr)
		return exitUsage
	}
	mode := args[0]
	fs := flag.NewFlagSet("realnet "+mode, flag.ContinueOnError)
	fs.SetOutput(stderr)
	settingsPath := fs.String("settings", "", "the settings file (default: realnet/settings.json in the data folder)")
	call := fs.String("call", "", "call this listed number instead of call_number")
	dryRun := fs.Bool("dry-run", false, "check everything but dial nothing")
	noGitHub := fs.Bool("no-github", false, "write the result file only, even when the settings name a repository")
	all := fs.Bool("all", false, "probe: try every caller ID mode, not only up to the first that works")
	apply := fs.Bool("apply", false, "probe: keep the settings that worked on the trunk")
	wait := fs.Duration("wait", time.Minute, "how long one step may take")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		realnetUsage(stderr)
		return exitUsage
	}
	if mode != "run" && (*call != "" || *dryRun) || mode != "probe" && (*all || *apply) || mode == "status" && *noGitHub {
		realnetUsage(stderr)
		return exitUsage
	}
	if *settingsPath == "" {
		cfg, err := config.Load(os.Getenv, nil)
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		*settingsPath = filepath.Join(cfg.DataDir, "realnet", "settings.json")
	}
	s, err := realnet.LoadSettings(*settingsPath)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitUsage
	}
	if mode == "status" {
		return realnetStatus(s, stdout, stderr)
	}
	limit := 15 * time.Minute
	if mode == "probe" {
		limit = 60 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	// A run stopped by a signal (systemctl stop, Ctrl-C) still removes
	// what it made and gives the DID and the trunk their settings back
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	res := realnet.Run(ctx, realnet.Options{Settings: s, Probe: mode == "probe", ProbeAll: *all, Apply: *apply,
		Call: *call, DryRun: *dryRun, Wait: *wait})
	fmt.Fprint(stdout, res.Summary())
	fmt.Fprintf(stdout, "The result is in %s.\n", s.ResultPath())
	if s.GitHub != nil && !*noGitHub && !*dryRun {
		if err := reportToGitHub(ctx, s, res, stdout); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: GitHub: %v\n", err)
		}
	}
	switch res.Outcome {
	case realnet.Passed:
		return exitOK
	case realnet.Refused:
		return exitRealnetRefused
	}
	return exitRealnetFailed
}

func reportToGitHub(ctx context.Context, s *realnet.Settings, res *realnet.Result, stdout io.Writer) error {
	token, err := realnet.ReadToken(s.GitHub.TokenFile)
	if err != nil {
		return err
	}
	did, err := (&realnet.GitHub{Repo: s.GitHub.Repo, Token: token}).Report(ctx, res)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "GitHub: %s.\n", did)
	return nil
}

// realnetStatus prints the last result and the calls of today.
func realnetStatus(s *realnet.Settings, stdout, stderr io.Writer) int {
	used, err := (&realnet.Counter{Path: s.CounterPath(), Cap: s.DailyCap}).Used()
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	raw, err := os.ReadFile(s.ResultPath())
	if os.IsNotExist(err) {
		fmt.Fprintf(stdout, "No run yet. %d of %d test calls used today.\n", used, s.DailyCap)
		return exitOK
	}
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	var res realnet.Result
	if err := json.Unmarshal(raw, &res); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %s: %v\n", s.ResultPath(), err)
		return exitFailed
	}
	res.CallsToday = used
	fmt.Fprintf(stdout, "Last run %s to %s.\n%s", res.StartedAt, res.EndedAt, strings.TrimLeft(res.Summary(), " "))
	return exitOK
}
