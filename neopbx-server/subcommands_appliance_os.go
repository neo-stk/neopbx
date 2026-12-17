package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// applianceOSAccess runs the system's commands, in the C locale.
func applianceOSAccess() updater.OSAccess {
	return updater.OSAccess{Run: func(ctx context.Context, name string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		out, err := cmd.Output()
		if err != nil {
			return string(out), fmt.Errorf("%s: %w", name, err)
		}
		return string(out), nil
	}}
}

// runApplianceOSRestart restarts the VM for an update in the window once no
// call is up (neopbx-appliance-os-restart.timer runs it every five minutes).
func runApplianceOSRestart(stdout, stderr io.Writer) int {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the settings do not read:\n%v\n", err)
		return exitFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	did, err := applianceOSAccess().RestartIfDue(ctx, applianceOSDir, cfg.DataDir)
	fmt.Fprintf(stdout, "%s.\n", did)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// runApplianceOS records the system's updates for the console
// (neopbx-appliance-os.timer runs it), and with apply first carries out
// the update window the console asked for (neopbx-appliance-os.service,
// when the request appears).
func runApplianceOS(apply bool, stdout, stderr io.Writer) int {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the settings do not read:\n%v\n", err)
		return exitFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	access := applianceOSAccess()
	code := exitOK
	if apply {
		req, err := updater.TakeOSRequest(cfg.DataDir)
		switch {
		case errors.Is(err, fsNotExist):
			fmt.Fprintln(stdout, "No change of the update window was requested.")
		case err != nil:
			fmt.Fprintf(stderr, "neopbx-server: the request: %v\n", err)
			code = exitFailed
		default:
			if err := access.Apply(ctx, req.OSSettings); err != nil {
				fmt.Fprintf(stderr, "neopbx-server: the update window: %v\n", err)
				code = exitFailed
			} else {
				fmt.Fprintf(stdout, "The update window starts at %02d:00; a restart in it is %s.\n", req.WindowStart,
					map[bool]string{true: "allowed", false: "not allowed"}[req.Restart])
			}
		}
	}
	st, err := access.Record(ctx, applianceOSDir, cfg.DataDir)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	fmt.Fprintf(stdout, "%d update(s) wait, %d of them security updates; restart needed: %t; clock synced: %t.\n",
		st.Updates, st.SecurityUpdates, st.RestartNeeded, st.ClockSynced)
	if st.Error != "" {
		fmt.Fprintf(stderr, "neopbx-server: %s\n", strings.TrimSpace(st.Error))
	}
	return code
}
