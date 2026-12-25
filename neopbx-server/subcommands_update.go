package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/dbupdate"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

func init() {
	subcommands["update"] = subcommand{
		usage: "update check|install [VERSION]|status|room   look for a signed release, install it (docs/updates.md)",
		run:   runUpdate,
	}
}

// updateSource is the release source of the commands; tests replace it.
var updateSource = func(cfg *config.Config) updater.Source {
	return updater.Source{Base: cfg.UpdateSource, Keys: updater.ReleaseKeys()}
}

// runUpdate runs "neopbx-server update ...". install takes the newest
// release of the channel or the version named; with --request it installs
// the version the console asked for (the root unit of a native install
// runs it so), and with --systemd-unit it restarts that unit and waits for
// the new version, putting the old binary back when it does not answer.
func runUpdate(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server update check|install [--request] [--systemd-unit NAME] [VERSION]|status|room")
		return exitUsage
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the settings do not read:\n%v\n", err)
		return exitFailed
	}
	src := updateSource(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	switch args[0] {
	case "status":
		fmt.Fprintf(stdout, "Running %s, channel %s, install kind %s\n", version(), cfg.UpdateChannel,
			updater.ResolveKind(cfg.InstallKind, updater.InContainer))
		if len(src.Keys) == 0 {
			fmt.Fprintln(stdout, "This build has no release key: it cannot install releases.")
		}
		if r := updater.LastResult(cfg.DataDir); r != nil {
			fmt.Fprintf(stdout, "Last install: %s to %s, %s at %s\n", r.From, r.To, r.Outcome, r.At.Format(time.RFC3339))
		}
		if req, err := updater.ReadRequest(cfg.DataDir); err == nil && req.Action != updater.ActionManager {
			fmt.Fprintf(stdout, "Requested in the console: %s by %s\n", req.Version, req.By)
		}
		if line := audioPortsLine(ctx); line != "" {
			fmt.Fprintln(stdout, line)
		}
		return exitOK
	case "migrations":
		// Of a kept database, for install/neopbx.sh: nothing is written
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: neopbx-server update migrations FILE")
			return exitUsage
		}
		n, err := dbupdate.MigrationsOf(ctx, args[1])
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		fmt.Fprintln(stdout, n)
		return exitOK
	case "room":
		return updateRoom(cfg, stdout, stderr)
	case "check":
		rel, err := src.Newest(ctx, cfg.UpdateChannel, version())
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		if rel == nil {
			fmt.Fprintf(stdout, "%s is the newest %s release.\n", version(), cfg.UpdateChannel)
			return exitOK
		}
		fmt.Fprintf(stdout, "%s is available (running %s): %s\n", rel.Version, version(), rel.PageURL)
		if line := audioPortsLine(ctx); line != "" {
			fmt.Fprintln(stdout, line)
		}
		return exitOK
	case "install":
		if line := audioPortsLine(ctx); line != "" {
			fmt.Fprintln(stdout, line)
		}
		return runUpdateInstall(ctx, cfg, src, args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "neopbx-server: unknown update command %q\n", args[0])
	return exitUsage
}

func needsUpdateUnit(kind, executable string) bool {
	return updater.ByRootUnit(kind) || kind == "auto" && executable == applianceBinary
}

func runUpdateInstall(ctx context.Context, cfg *config.Config, src updater.Source, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("update install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fromRequest := fs.Bool("request", false, "install the version the console asked for, if it asked")
	unit := fs.String("systemd-unit", "", "restart this unit and wait for the new version")
	keeper := fs.String("sip-keeper-unit", "", "after an install, restart the SIP keeper's unit too once it holds no call")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	if *unit == "" && needsUpdateUnit(cfg.InstallKind, exe) {
		fmt.Fprintln(stderr, "neopbx-server: this installation needs the update service for rollback. Use the console or add --systemd-unit neopbx-server.service.")
		return exitUsage
	}
	want, manager := fs.Arg(0), false
	if *fromRequest {
		req, err := updater.ReadRequest(cfg.DataDir)
		if errors.Is(err, fsNotExist) {
			fmt.Fprintln(stdout, "No update was requested.")
			return exitOK
		}
		// The request is taken once, whatever the install does.
		_ = updater.CancelRequest(cfg.DataDir)
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: the request: %v\n", err)
			return exitFailed
		}
		want, manager = req.Version, req.Action == updater.ActionManager
	}
	if *unit != "" {
		release, err := lockManager()
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			if !manager {
				_ = updater.WriteResult(cfg.DataDir, updater.Result{From: version(), To: want, Outcome: updater.OutcomeFailed, At: time.Now().UTC(), Error: err.Error()})
			}
			return exitFailed
		}
		defer release()
	}
	a := updater.Apply{Source: src, DataDir: cfg.DataDir, Database: copiedDatabase(cfg), Binary: exe, Version: version(),
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Logf: func(format string, v ...any) { fmt.Fprintf(stdout, format+"\n", v...) }}
	if manager {
		// Only a native install has the script (docs/updates.md)
		if cfg.InstallKind != updater.KindNative {
			fmt.Fprintln(stderr, "neopbx-server: only a native install has a neopbx.sh to renew")
			return exitFailed
		}
		if err := a.RenewManager(ctx); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %s of %s: %v\n", updater.ManagerName, version(), err)
			return exitFailed
		}
		return exitOK
	}
	if *unit != "" {
		a.Restart = func(ctx context.Context) error {
			// A new version that failed again and again may have used up the
			// starts systemd allows; the version before must start all the same
			_ = exec.CommandContext(ctx, "systemctl", "reset-failed", *unit).Run()
			return exec.CommandContext(ctx, "systemctl", "restart", *unit).Run()
		}
		a.Running = func(ctx context.Context) string { return runningVersion(ctx, cfg) }
	}
	res, err := a.Run(ctx, cfg.UpdateChannel, want)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	if *keeper != "" && res.Outcome == updater.OutcomeInstalled {
		keeperRenewal{Unit: *keeper, Binary: exe, Logf: a.Logf}.Do(ctx)
	}
	return exitOK
}

var fsNotExist = fs.ErrNotExist

// runningVersion is the version the local server answers its health check
// with, "" while it does not answer.
func runningVersion(ctx context.Context, cfg *config.Config) string {
	host := cfg.Host
	if cfg.PlainHost != "" {
		host = cfg.PlainHost
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return healthVersion(ctx, net.JoinHostPort(host, strconv.Itoa(cfg.Port)), nil)
}

// healthVersion is the version a healthy server at address answers with,
// "" for none.
func healthVersion(ctx context.Context, address string, header http.Header) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+"/api/health", nil)
	if err != nil {
		return ""
	}
	maps.Copy(req.Header, header)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var body struct {
		Data struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&body) != nil {
		return ""
	}
	return body.Data.Version
}

// copiedDatabase is the SQLite database this server copies at an update, ""
// when it copies none.
func copiedDatabase(cfg *config.Config) string {
	if !copiesDatabase(updater.ResolveKind(cfg.InstallKind, updater.InContainer)) {
		return ""
	}
	return sqliteFile(cfg)
}

// updateRoom is "update room": who copies the database at an update to this
// binary and whether the disk has room for it. install/neopbx.sh asks the
// new binary before it stops the server; one that does not know the command
// makes no copy.
func updateRoom(cfg *config.Config, stdout, stderr io.Writer) int {
	db := copiedDatabase(cfg)
	if db == "" {
		who := "manager"
		if cfg.Database.Postgres {
			who = "none"
		}
		fmt.Fprintln(stdout, "copy="+who)
		return exitOK
	}
	room, err := updater.DatabaseRoom(db, cfg.DataDir)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the free disk space: %v\n", err)
		return exitFailed
	}
	fmt.Fprintf(stdout, "copy=server\nneed=%d\nfree=%d\n", room.NeedBytes, room.FreeBytes)
	return exitOK
}
