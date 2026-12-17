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
	osRestartLastFile = "os-restart-last.json"
	osAsterisk        = "/opt/neopbx/asterisk/sbin/asterisk"
	osAsteriskConf    = "/etc/asterisk/asterisk.conf"
	osAsteriskUnit    = "neopbx-asterisk.service"
	osUpdateUnit      = "neopbx-update.service"
	// OSRestartRecheck is how long the restart unit waits before it asks a
	// second time: a call that starts between the two checks makes it wait,
	// one that starts after the second ends with the restart.
	OSRestartRecheck = 5 * time.Second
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
	// RestartHeldByServerUpdate is an update of NeoPBX itself that runs or
	// was asked for.
	RestartHeldByServerUpdate = "server_update"
)

// OSRestartHold is the restart unit's last check in the window that did not
// restart the VM.
type OSRestartHold struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
	// Calls is how many calls were up, for RestartHeldByCalls
	Calls int `json:"calls"`
	// Since is the first check that let this restart wait
	Since time.Time `json:"since"`
}

// OSRestart is the last restart the restart unit made, for the console's
// audit log and the System page.
type OSRestart struct {
	At time.Time `json:"at"`
	// Packages are the updates that needed it
	Packages []string `json:"packages"`
	// NeededSince is when the restart became needed
	NeededSince *time.Time `json:"needed_since"`
	// HeldSince is the first check that let it wait, nil when it never
	// waited
	HeldSince *time.Time `json:"held_since"`
}

var reCalls = regexp.MustCompile(`(?m)^(\d+) active calls?`)

// RestartOutcome is what RestartIfDue did, in English for the journal.
type RestartOutcome string

// RestartIfDue restarts the VM when an update needs it, the settings allow
// it, the window is on, no update runs and no call is up, asked twice
// OSRestartRecheck apart. Otherwise it returns why not; a hold in the
// window goes into ownDir, root's own folder, for the console. dataDir is
// the server's, where an update of NeoPBX leaves its request and progress.
func (a OSAccess) RestartIfDue(ctx context.Context, ownDir, dataDir string) (RestartOutcome, error) {
	s := a.Settings(ctx)
	flag, err := os.Stat(a.Root + osRebootFlag)
	if err != nil || !s.Restart {
		_ = os.Remove(filepath.Join(ownDir, osRestartHoldFile))
		if err != nil {
			return "no restart is needed", nil
		}
		return "a restart is needed, but the VM may not restart by itself", nil
	}
	loc := a.Loc
	if loc == nil {
		loc = time.Local
	}
	if !s.InWindow(a.now().In(loc)) {
		return "a restart is needed and waits for the window", nil
	}
	prev := readOSRestartHold(ownDir)
	for check := 0; check < 2; check++ {
		if check == 1 {
			wait := a.Wait
			if wait == nil {
				wait = time.Sleep
			}
			wait(OSRestartRecheck)
		}
		if h, why := a.restartHeld(ctx, dataDir); h != nil {
			h.At = a.now()
			h.Since = h.At
			if prev != nil && !prev.Since.IsZero() {
				h.Since = prev.Since
			}
			if err := os.MkdirAll(ownDir, 0o700); err != nil {
				return why, err
			}
			return why, writeJSON(filepath.Join(ownDir, osRestartHoldFile), h)
		}
	}
	last := OSRestart{At: a.now(), Packages: a.restartPackages()}
	needed := flag.ModTime().UTC()
	last.NeededSince = &needed
	if prev != nil && !prev.Since.IsZero() {
		since := prev.Since
		last.HeldSince = &since
	}
	if err := os.MkdirAll(ownDir, 0o700); err != nil {
		return "the restart waits: root's folder", err
	}
	if err := writeJSON(filepath.Join(ownDir, osRestartLastFile), last); err != nil {
		return "the restart waits: root's folder", err
	}
	_ = os.Remove(filepath.Join(ownDir, osRestartHoldFile))
	if _, err := a.Run(ctx, "systemctl", "reboot"); err != nil {
		return "the restart failed", err
	}
	return "no call is up: the VM restarts", nil
}

// restartHeld is why the restart must wait now, nil when nothing holds it.
func (a OSAccess) restartHeld(ctx context.Context, dataDir string) (*OSRestartHold, RestartOutcome) {
	out, _ := a.Run(ctx, "systemctl", "is-active", "apt-daily-upgrade.service", "apt-daily.service")
	for _, state := range strings.Fields(out) {
		if busy(state) {
			return &OSRestartHold{Reason: RestartHeldByUpdates}, "the restart waits: the updates still run"
		}
	}
	// An update of NeoPBX: its unit runs, or the console asked for one and
	// the path unit is about to start it, or a run's progress is there. A
	// file older than a run may take is left over and holds nothing.
	out, _ = a.Run(ctx, "systemctl", "is-active", osUpdateUnit)
	fresh := func(path string) bool {
		info, err := os.Lstat(path)
		return err == nil && a.now().Sub(info.ModTime()) < ApplianceRunLimit
	}
	if busy(strings.TrimSpace(out)) || fresh(filepath.Join(UpdatesDir(dataDir), requestFile)) || fresh(progressPath(dataDir)) {
		return &OSRestartHold{Reason: RestartHeldByServerUpdate}, "the restart waits: NeoPBX updates itself"
	}
	// An Asterisk that does not run has no call up
	if out, _ := a.Run(ctx, "systemctl", "is-active", osAsteriskUnit); strings.TrimSpace(out) == "active" {
		out, err := a.Run(ctx, osAsterisk, "-C", osAsteriskConf, "-rx", "core show calls")
		m := reCalls.FindStringSubmatch(out)
		if err != nil || m == nil {
			return &OSRestartHold{Reason: RestartHeldCallsUnknown}, "the restart waits: Asterisk does not say how many calls are up"
		}
		if n, _ := strconv.Atoi(m[1]); n > 0 {
			return &OSRestartHold{Reason: RestartHeldByCalls, Calls: n}, RestartOutcome(m[1] + " call(s) are up, the restart waits for them to end")
		}
	}
	return nil, ""
}

func busy(state string) bool {
	return state == "active" || state == "activating" || state == "reloading"
}

// restartPackages are the packages /run/reboot-required.pkgs names.
func (a OSAccess) restartPackages() []string {
	b, _ := os.ReadFile(a.Root + osRebootFlag + ".pkgs")
	seen := map[string]bool{}
	pkgs := []string{}
	for _, p := range strings.Fields(string(b)) {
		if !seen[p] {
			seen[p] = true
			pkgs = append(pkgs, p)
		}
	}
	return pkgs
}

// readOSRestartHold is the restart unit's last hold, nil for none.
func readOSRestartHold(ownDir string) *OSRestartHold {
	var h OSRestartHold
	if err := readJSONIn(ownDir, osRestartHoldFile, &h); err != nil {
		return nil
	}
	return &h
}

// readOSRestartLast is the restart unit's last restart, nil for none.
func readOSRestartLast(ownDir string) *OSRestart {
	var r OSRestart
	if err := readJSONIn(ownDir, osRestartLastFile, &r); err != nil {
		return nil
	}
	return &r
}
