package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// The VM image's paths (docs/vm-image.md): the native install's, and root's
// own folder for updates.
const (
	applianceWork    = "/var/lib/neopbx-appliance/update"
	applianceCLI     = "/usr/local/bin/neopbx"
	applianceManager = "/opt/neopbx/neopbx.sh"
	applianceBinary  = "/opt/neopbx/bin/neopbx-server"
	// applianceOSDir is root's own copy of the system's state (#818)
	applianceOSDir = "/var/lib/neopbx-appliance/os"
)

func init() {
	subcommands["appliance"] = subcommand{
		usage: "appliance apply-request|ssh-apply|ssh-off|os-apply|os-status|os-restart   on the VM image, as root: carry out the update, the SSH change or the update window the console asked for, switch SSH off, record the system's updates, or restart for an update in the window once no call is up (docs/vm-image.md)",
		run:   runAppliance,
	}
}

// runAppliance runs "neopbx-server appliance apply-request": the root unit
// neopbx-update.service of the VM image runs it when the console wrote a
// request. The request is taken once, whatever happens.
func runAppliance(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "os-apply" || args[0] == "os-status") {
		return runApplianceOS(args[0] == "os-apply", stdout, stderr)
	}
	if len(args) == 1 && args[0] == "os-restart" {
		return runApplianceOSRestart(stdout, stderr)
	}
	if len(args) != 1 || (args[0] != "apply-request" && args[0] != "ssh-apply" && args[0] != "ssh-off") {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["appliance"].usage)
		return exitUsage
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the settings do not read:\n%v\n", err)
		return exitFailed
	}
	if args[0] != "apply-request" {
		return runApplianceSSH(cfg.DataDir, args[0] == "ssh-off", stdout, stderr)
	}
	req, err := updater.ReadRequest(cfg.DataDir)
	if errors.Is(err, fsNotExist) {
		fmt.Fprintln(stdout, "No update was requested.")
		return exitOK
	}
	_ = updater.CancelRequest(cfg.DataDir)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the request: %v\n", err)
		return exitFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), updater.ApplianceRunLimit)
	defer cancel()
	logf := func(format string, v ...any) { fmt.Fprintf(stdout, format+"\n", v...) }
	run := func(ctx context.Context, name string, args ...string) error {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdout, cmd.Stderr = stdout, stderr
		return cmd.Run()
	}
	a := updater.ApplianceRun{
		Source: updateSource(cfg), DataDir: cfg.DataDir, WorkDir: applianceWork,
		Version: version(), Arch: runtime.GOARCH, Logf: logf,
		Backup: func(ctx context.Context, from string) error {
			if err := run(ctx, applianceCLI, "local", "backup", "--name", beforeUpdate+from); err != nil {
				return err
			}
			// Each update adds one; the retention rules keep only
			// scheduled backups in check
			gone, err := backup.KeepNamed(cfg.BackupDir, beforeUpdate, keepBeforeUpdate)
			for _, id := range gone {
				logf("removed the older backup %s", id)
			}
			if err != nil {
				logf("WARN: the older backups before an update: %v", err)
			}
			return nil
		},
		DatabaseBytes: func() int64 { return sqliteBytes(cfg) },
		Install: func(ctx context.Context, dir string) error {
			cmd := exec.CommandContext(ctx, "bash", dir+"/appliance/apply.sh", dir)
			cmd.Stdout, cmd.Stderr = stdout, stderr
			cmd.Env = append(os.Environ(), "APPLIANCE_UPDATE_NOTES="+updater.NotesPath(applianceWork))
			return cmd.Run()
		},
		GoBack: func(ctx context.Context) error {
			return run(ctx, "bash", applianceManager, "rollback", "--with-database", "--yes")
		},
		Installed: func(ctx context.Context) string { return binaryVersion(ctx, applianceBinary) },
	}
	res, err := a.Run(ctx, req)
	logf("%s: %s to %s", res.Outcome, res.From, res.To)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// beforeUpdate names the backup the VM image makes before an update, and
// keepBeforeUpdate is how many of them stay.
const (
	beforeUpdate     = "before-update-from-"
	keepBeforeUpdate = 3
)

// sqliteBytes is the size of the SQLite database and its log, 0 for
// PostgreSQL.
func sqliteBytes(cfg *config.Config) int64 {
	if cfg.Database.Postgres {
		return 0
	}
	path := cfg.Database.DSN
	if path == "" {
		path = cfg.DatabasePath
	}
	var n int64
	for _, f := range []string{path, path + "-wal", path + "-shm"} {
		if info, err := os.Stat(f); err == nil {
			n += info.Size()
		}
	}
	return n
}

// binaryVersion is the version a server binary says it is, "" when it does
// not answer.
func binaryVersion(ctx context.Context, bin string) string {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	f := strings.Fields(string(out))
	if len(f) < 2 || f[0] != "neopbx-server" {
		return ""
	}
	return f[1]
}
