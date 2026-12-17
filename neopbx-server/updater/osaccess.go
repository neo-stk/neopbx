package updater

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The files the window's settings go into. They are the root unit's own,
// next to the image's (apt-daily-upgrade.timer.d/neopbx-window.conf), which
// an update writes again: this one comes later and wins, and an update
// leaves them alone. unattended-upgrades never restarts the VM itself
// (52neopbx-unattended-upgrades): the restart unit does, in the window, once
// no call is up (RestartIfDue).
const (
	// The image's own drop-in is neopbx-window.conf; systemd reads drop-ins
	// in the order of their names and the last one wins, so this one's
	// name must sort after it
	OSWindowFile  = "/etc/systemd/system/apt-daily-upgrade.timer.d/zz-neopbx-window-set.conf"
	OSRestartFile = "/etc/neopbx-appliance/os-restart.conf"
	osUpgradeLog  = "/var/log/unattended-upgrades/unattended-upgrades.log"
	osRebootFlag  = "/run/reboot-required"
	osJournal     = "/var/log/journal"
)

var (
	reOSWindow = regexp.MustCompile(`(?m)^OnCalendar=\*-\*-\* (\d{2}):00$`)
	// systemctl show -p TimersCalendar: "{ OnCalendar=*-*-* 05:00:00 ; next_elapse=... }"
	reOSTimer   = regexp.MustCompile(`OnCalendar=\*-\*-\* (\d{2}):00:00`)
	reOSRestart = regexp.MustCompile(`(?m)^restart=(true|false)$`)
	reOSHours   = regexp.MustCompile(`(?m)^hours=(\d)$`)
	// An "Inst" line of apt-get -s: name, [installed version], (new
	// version and the archives it comes from [arch])
	reOSInst = regexp.MustCompile(`^Inst (\S+) (?:\[[^\]]*\] )?\((\S+) ([^\[)]*)`)
)

// OSAccess carries out the window's settings and reads the system's state,
// as root on the VM image.
type OSAccess struct {
	// Run runs a command and returns what it printed.
	Run func(ctx context.Context, name string, args ...string) (string, error)
	// Root is prefixed to the files it reads and writes; "" on the VM.
	Root string
	Now  func() time.Time
	// Loc is the VM's time zone, which the window follows; nil for the
	// process's own
	Loc *time.Location
	// Wait waits between the restart unit's two checks; nil for
	// time.Sleep
	Wait func(time.Duration)
}

func (a OSAccess) now() time.Time {
	if a.Now != nil {
		return a.Now().UTC()
	}
	return time.Now().UTC()
}

// Apply writes the settings and has systemd take the new window.
func (a OSAccess) Apply(ctx context.Context, s OSSettings) error {
	if err := s.Check(); err != nil {
		return err
	}
	window := fmt.Sprintf(`# Written by the NeoPBX appliance from the console's settings
# (docs/vm-image.md): the update window starts at this hour.
[Timer]
OnCalendar=
OnCalendar=*-*-* %02d:00
`, s.WindowStart)
	restart := fmt.Sprintf(`# Written by the NeoPBX appliance from the console's settings
# (docs/vm-image.md): whether the VM restarts in the window when an update
# needs it, and how many hours the window lasts. The restart waits in the
# window until no call is up.
restart=%t
hours=%d
`, s.Restart, s.WindowHours)
	if err := writeRootFile(a.Root+OSWindowFile, window, 0o644); err != nil {
		return fmt.Errorf("write the window: %w", err)
	}
	if err := writeRootFile(a.Root+OSRestartFile, restart, 0o644); err != nil {
		return fmt.Errorf("write the restart setting: %w", err)
	}
	if _, err := a.Run(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if _, err := a.Run(ctx, "systemctl", "restart", "apt-daily-upgrade.timer"); err != nil {
		return fmt.Errorf("take the new window: %w", err)
	}
	return nil
}

// Settings are the settings in effect: the window's start as systemd's
// timer has it; where systemd does not answer, the file says it. The
// restart and the window's length are the restart unit's file, which it
// reads itself. The image's defaults for a file that is not there.
func (a OSAccess) Settings(ctx context.Context) OSSettings {
	s := a.fileSettings()
	if out, err := a.Run(ctx, "systemctl", "show", "-p", "TimersCalendar", "--value", "apt-daily-upgrade.timer"); err == nil {
		if m := reOSTimer.FindAllStringSubmatch(out, -1); len(m) == 1 {
			if h, err := strconv.Atoi(m[0][1]); err == nil && h >= 0 && h <= 23 {
				s.WindowStart = h
			}
		}
	}
	return s
}

func (a OSAccess) fileSettings() OSSettings {
	s := DefaultOSSettings
	if b, err := os.ReadFile(a.Root + OSWindowFile); err == nil {
		if m := reOSWindow.FindSubmatch(b); m != nil {
			if h, err := strconv.Atoi(string(m[1])); err == nil && h >= 0 && h <= 23 {
				s.WindowStart = h
			}
		}
	}
	if b, err := os.ReadFile(a.Root + OSRestartFile); err == nil {
		if m := reOSRestart.FindSubmatch(b); m != nil {
			s.Restart = string(m[1]) == "true"
		}
		if m := reOSHours.FindSubmatch(b); m != nil {
			if h, err := strconv.Atoi(string(m[1])); err == nil && h >= 1 && h <= MaxOSWindowHours {
				s.WindowHours = h
			}
		}
	}
	return s
}

// Status reads what the system says. prev is the status before, for how
// long an update has waited. What it cannot read goes into Error; the rest
// is still there.
func (a OSAccess) Status(ctx context.Context, prev *OSStatus) OSStatus {
	now := a.now()
	st := OSStatus{At: now, Settings: a.Settings(ctx), Waiting: []OSPackage{}, RestartPackages: []string{}}
	var errs []error

	since := map[string]time.Time{}
	if prev != nil {
		for _, p := range prev.Waiting {
			since[p.Name+" "+p.Version] = p.Since
		}
	}
	out, err := a.Run(ctx, "apt-get", "-s", "-q", "-o", "Debug::NoLocking=1", "dist-upgrade")
	if err != nil {
		errs = append(errs, fmt.Errorf("the waiting updates: %w", err))
	}
	for _, line := range strings.Split(out, "\n") {
		m := reOSInst.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		p := OSPackage{Name: m[1], Version: m[2], Security: strings.Contains(m[3], "-security"), Since: now}
		if t, ok := since[p.Name+" "+p.Version]; ok && !t.IsZero() {
			p.Since = t
		}
		st.Waiting = append(st.Waiting, p)
	}
	sort.Slice(st.Waiting, func(i, j int) bool {
		x, y := st.Waiting[i], st.Waiting[j]
		if x.Security != y.Security {
			return x.Security
		}
		if !x.Since.Equal(y.Since) {
			return x.Since.Before(y.Since)
		}
		return x.Name < y.Name
	})
	st.Updates = len(st.Waiting)
	for _, p := range st.Waiting {
		if p.Security {
			st.SecurityUpdates++
			if since := p.Since; st.SecuritySince == nil || since.Before(*st.SecuritySince) {
				st.SecuritySince = &since
			}
		}
	}
	if len(st.Waiting) > MaxOSWaiting {
		st.Waiting = st.Waiting[:MaxOSWaiting]
	}

	if info, err := os.Stat(a.Root + osUpgradeLog); err == nil {
		t := info.ModTime().UTC()
		st.LastRun = &t
	}
	if info, err := os.Stat(a.Root + osRebootFlag); err == nil {
		st.RestartNeeded = true
		since := info.ModTime().UTC()
		st.RestartSince = &since
		if f, err := os.Open(a.Root + osRebootFlag + ".pkgs"); err == nil {
			seen := map[string]bool{}
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				if p := strings.TrimSpace(sc.Text()); p != "" && !seen[p] {
					seen[p] = true
					st.RestartPackages = append(st.RestartPackages, p)
				}
			}
			f.Close()
		}
	}
	synced, err := a.Run(ctx, "timedatectl", "show", "-p", "NTPSynchronized", "--value")
	if err != nil {
		errs = append(errs, fmt.Errorf("the clock: %w", err))
	}
	st.ClockSynced = strings.TrimSpace(synced) == "yes"
	_ = filepath.WalkDir(a.Root+osJournal, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				st.JournalBytes += info.Size()
			}
		}
		return nil
	})
	if err := errors.Join(errs...); err != nil {
		st.Error = err.Error()
	}
	return st
}

// writeRootFile writes a root-owned file through a new file and a rename,
// making its folder when it is missing.
func writeRootFile(path, content string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	if err == nil {
		err = f.Chmod(mode)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}
