package updater

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A restart an update needs happens in the update window, and only once no
// call is up (#2184): a restart ends every call, emergency calls too. The
// restart unit (neopbx-appliance-os-restart.timer) asks every few minutes;
// when calls stay up the whole window, the restart waits for the next one.
const (
	osRestartHoldFile = "os-restart-hold.json"
	osAsterisk        = "/opt/neopbx/asterisk/sbin/asterisk"
	osAsteriskConf    = "/etc/asterisk/asterisk.conf"
	osAsteriskUnit    = "neopbx-asterisk.service"
)

// Why the restart unit let a check in the window pass.
const (
	// RestartHeldByCalls is calls that were up.
	RestartHeldByCalls = "calls"
	// RestartHeldCallsUnknown is an Asterisk that runs but did not say how
	// many calls are up.
	RestartHeldCallsUnknown = "calls_unknown"
	// RestartHeldByUpdates is unattended-upgrades still at work.
	RestartHeldByUpdates = "updates_running"
)

// OSRestartHold is the restart unit's last check in the window that did not
// restart the VM.
type OSRestartHold struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
	// Calls is how many calls were up, for RestartHeldByCalls
	Calls int `json:"calls"`
}

var reCalls = regexp.MustCompile(`(?m)^(\d+) active calls?`)

// RestartOutcome is what RestartIfDue did, in English for the journal.
type RestartOutcome string

// RestartIfDue restarts the VM when an update needs it, the settings allow
// it, the window is on, no update runs and no call is up. Otherwise it
// returns why not; a hold in the window goes into ownDir, root's own
// folder, for the console.
func (a OSAccess) RestartIfDue(ctx context.Context, ownDir string) (RestartOutcome, error) {
	s := a.Settings(ctx)
	if _, err := os.Stat(a.Root + osRebootFlag); err != nil || !s.Restart {
		_ = os.Remove(filepath.Join(ownDir, osRestartHoldFile))
		if err != nil {
			return "no restart is needed", nil
		}
		return "a restart is needed, but the VM may not restart by itself", nil
	}
	now := a.now()
	loc := a.Loc
	if loc == nil {
		loc = time.Local
	}
	if !s.InWindow(now.In(loc)) {
		return "a restart is needed and waits for the window", nil
	}
	hold := func(h OSRestartHold, why RestartOutcome) (RestartOutcome, error) {
		h.At = now
		if err := os.MkdirAll(ownDir, 0o700); err != nil {
			return why, err
		}
		return why, writeJSON(filepath.Join(ownDir, osRestartHoldFile), h)
	}
	out, _ := a.Run(ctx, "systemctl", "is-active", "apt-daily-upgrade.service", "apt-daily.service")
	for _, state := range strings.Fields(out) {
		if state == "active" || state == "activating" || state == "reloading" {
			return hold(OSRestartHold{Reason: RestartHeldByUpdates}, "the restart waits: the updates still run")
		}
	}
	// An Asterisk that does not run has no call up
	if out, _ := a.Run(ctx, "systemctl", "is-active", osAsteriskUnit); strings.TrimSpace(out) == "active" {
		out, err := a.Run(ctx, osAsterisk, "-C", osAsteriskConf, "-rx", "core show calls")
		m := reCalls.FindStringSubmatch(out)
		if err != nil || m == nil {
			return hold(OSRestartHold{Reason: RestartHeldCallsUnknown}, "the restart waits: Asterisk does not say how many calls are up")
		}
		if n, _ := strconv.Atoi(m[1]); n > 0 {
			return hold(OSRestartHold{Reason: RestartHeldByCalls, Calls: n}, RestartOutcome(m[1]+" call(s) are up, the restart waits for them to end"))
		}
	}
	_ = os.Remove(filepath.Join(ownDir, osRestartHoldFile))
	if _, err := a.Run(ctx, "systemctl", "reboot"); err != nil {
		return "the restart failed", err
	}
	return "no call is up: the VM restarts", nil
}

// readOSRestartHold is the restart unit's last hold, nil for none.
func readOSRestartHold(ownDir string) *OSRestartHold {
	var h OSRestartHold
	if err := readJSONIn(ownDir, osRestartHoldFile, &h); err != nil {
		return nil
	}
	return &h
}
