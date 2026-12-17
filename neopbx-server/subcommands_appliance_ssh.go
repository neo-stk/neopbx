package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// runApplianceSSH carries out the SSH change the console asked for
// (neopbx-appliance-ssh.service runs it when the request appears), or,
// with off, switches SSH off for the VM's screen. Either records the
// state the console shows.
func runApplianceSSH(dataDir string, off bool, stdout, stderr io.Writer) int {
	req := updater.SSHRequest{By: "the VM's screen"}
	if !off {
		var err error
		req, err = updater.TakeSSHRequest(dataDir)
		if errors.Is(err, fsNotExist) {
			fmt.Fprintln(stdout, "No SSH change was requested.")
			return exitOK
		}
		if err != nil {
			// A request that does not read switches SSH off
			fmt.Fprintf(stderr, "neopbx-server: the SSH request: %v\n", err)
			req = updater.SSHRequest{By: req.By}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	access := updater.SSHAccess{Run: func(ctx context.Context, name string, args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		if err != nil {
			return string(out), fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
		}
		return string(out), nil
	}}
	st := access.Apply(ctx, req)
	if err := updater.WriteSSHState(dataDir, st); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: record the SSH state: %v\n", err)
	}
	switch {
	case st.Error != "":
		fmt.Fprintf(stderr, "neopbx-server: SSH: %s\n", st.Error)
		return exitFailed
	case st.Enabled:
		fmt.Fprintf(stdout, "SSH is on for %s with %d key(s).\n", st.User, len(st.Keys))
	default:
		fmt.Fprintln(stdout, "SSH is off.")
	}
	return exitOK
}
