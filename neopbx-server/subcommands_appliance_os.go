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
	access := updater.OSAccess{Run: func(ctx context.Context, name string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		out, err := cmd.Output()
		if err != nil {
			return string(out), fmt.Errorf("%s: %w", name, err)
		}
		return string(out), nil
	}}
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
	st := access.Status(ctx, updater.ReadOSStatus(cfg.DataDir))
	if err := updater.WriteOSStatus(cfg.DataDir, st); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: record the system's state: %v\n", err)
		return exitFailed
	}
	security := 0
	for _, p := range st.Waiting {
		if p.Security {
			security++
		}
	}
	fmt.Fprintf(stdout, "%d update(s) wait, %d of them security updates; restart needed: %t; clock synced: %t.\n",
		len(st.Waiting), security, st.RestartNeeded, st.ClockSynced)
	if st.Error != "" {
		fmt.Fprintf(stderr, "neopbx-server: %s\n", strings.TrimSpace(st.Error))
	}
	return code
}
