package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// Which disk a folder is on, also one that has to be made first.
func TestWhichDiskAFolderIsOn(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, filepath.Join(dir, "a", "b"), filepath.Join(file, "below")} {
		if !onOwnDisk(p, "/nowhere", dir) {
			t.Errorf("%s is not on the disk of %s", p, dir)
		}
	}
	// /proc is a file system of its own on each Linux
	if _, err := os.Stat("/proc/self"); err == nil && (onOwnDisk("/proc", dir) || onOwnDisk("/proc/none", dir)) {
		t.Error("/proc is on the disk of the folder")
	}
}

// ownDiskWorld is a server with a folder target. own says on which disk it is.
func ownDiskWorld(t *testing.T) (s *Service, mc *clock.Manual, own *bool, row TargetRow, copied func() int) {
	t.Helper()
	in, on := newInstall(t, "sqlite"), true
	mc = clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	s = newService(t, in, mc, &notes{})
	s.ownDisk = func(string) bool { return on }
	dir := filepath.Join(t.TempDir(), "drive")
	row, err := s.CreateTarget(t.Context(), "NAS", true, target.Settings{Kind: target.KindFolder, Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSchedule(t.Context(), Schedule{Enabled: true, Frequency: Daily, Time: "02:30", KeepCount: 9, TargetIDs: []int64{row.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	s.Start(t.Context())
	return s, mc, &on, row, func() int {
		list, _ := filepath.Glob(filepath.Join(dir, "neopbx-*.tar"))
		return len(list)
	}
}

func (s *Service) asks(t *testing.T) bool {
	t.Helper()
	ids, err := s.unconfirmed(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(ids) > 0
}

// No backup goes to a new folder on the server's own disk until its drive is
// there or an admin says that it is meant so.
func TestNoBackupFillsTheOwnDiskUnasked(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		s, mc, own, row, copied := ownDiskWorld(t)
		if !s.asks(t) {
			t.Error("nothing is asked after the target was saved")
		}
		mc.Advance(2 * awayDay)
		now, err := s.Target(t.Context(), row.ID)
		if err != nil || copied() != 0 || !strings.Contains(now.LastError, ErrOwnDisk.Error()) {
			t.Errorf("before the word: %d copies, %q, %v", copied(), now.LastError, err)
		}
		if _, _, err := s.TestTarget(t.Context(), row.ID); !errors.Is(err, ErrOwnDisk) {
			t.Errorf("the test says %v", err)
		}
		if confirm {
			set := row.Settings
			set.OwnDisk = true
			if _, err := s.UpdateTarget(t.Context(), signinproof.ForTest(), row.ID, "NAS", true, set); err != nil {
				t.Fatal(err)
			}
		} else {
			// The drive is mounted: the next look notices, before the next backup
			*own = false
			mc.Advance(time.Hour)
		}
		if s.asks(t) {
			t.Errorf("confirmed %v: it still asks", confirm)
		}
		mc.Advance(2 * awayDay)
		if _, limits, err := s.TestTarget(t.Context(), row.ID); copied() != 2 || limits != nil || err != nil {
			t.Errorf("confirmed %v: %d copies, the test says %v, %v", confirm, copied(), limits, err)
		}
	}
}

// A target that took backups on this disk before anybody asked goes on, and it
// asks. Another path is another question.
func TestATargetFromBeforeGoesOnAndAsks(t *testing.T) {
	s, mc, own, row, copied := ownDiskWorld(t)
	*own = false
	mc.Advance(awayDay)
	*own = true
	mc.Advance(awayDay)
	_, limits, err := s.TestTarget(t.Context(), row.ID)
	if copied() != 2 || !s.asks(t) || !errors.Is(limits, ErrOwnDisk) || err != nil {
		t.Errorf("%d copies, it asks: %v, the test says %v, %v", copied(), s.asks(t), limits, err)
	}
	set := row.Settings
	set.Path = filepath.Join(t.TempDir(), "other")
	if _, err := s.UpdateTarget(t.Context(), signinproof.ForTest(), row.ID, "NAS", true, set); err != nil {
		t.Fatal(err)
	}
	mc.Advance(awayDay)
	if list, _ := filepath.Glob(filepath.Join(set.Path, "neopbx-*.tar")); len(list) != 0 || !s.asks(t) {
		t.Errorf("at the new path: %d copies, it asks: %v", len(list), s.asks(t))
	}
}
