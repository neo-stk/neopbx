package backup

import (
	"context"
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

// The table of mounts tells more than the device numbers: subvolumes share a
// partition, file systems of ZFS a pool. A folder of a drive is on that drive.
func TestTheDiskByTheTableOfMounts(t *testing.T) {
	const mounts = `22 1 0:35 /@ / rw,relatime shared:1 - btrfs /dev/nvme0n1p2 rw,subvol=/@
23 22 0:36 /@srv /srv rw - btrfs /dev/nvme0n1p2 rw,subvol=/@srv
24 22 0:40 / /tank rw shared:4 master:2 - zfs tank/data rw
25 22 0:41 / /tank/backup rw - zfs tank/backup rw
26 22 0:50 / /mnt/usb\040drive rw - ext4 /dev/sdb1 rw
27 22 0:51 / /mnt/nas rw - nfs4 nas:/export rw
28 22 0:52 / /mnt/twice rw - ext4 /dev/sdc1 rw
29 28 0:53 / /mnt/twice rw - ext4 /dev/sdd1 rw
broken
`
	for dir, want := range map[string]string{"/": "/dev/nvme0n1p2", "/home/x": "/dev/nvme0n1p2", "/srv/backup": "/dev/nvme0n1p2", "/mnt/nasty": "/dev/nvme0n1p2",
		"/tank/backup/a": "tank", "/tank": "tank", "/mnt/usb drive/b": "/dev/sdb1", "/mnt/nas/b": "", "/mnt/twice": "/dev/sdd1"} {
		if got := mountedDisk(mounts, dir); got != want {
			t.Errorf("%s is on %q, want %q", dir, got, want)
		}
	}
	if got := mountedDisk("", "/"); got != "" {
		t.Errorf("without a table: %q", got)
	}
}

// A folder that does not answer is looked at once, however often somebody asks.
func TestAFolderThatHangsIsLookedAtOnce(t *testing.T) {
	s := newService(t, newInstall(t, "sqlite"), clock.Real(), &notes{})
	looks, answer := make(chan string, 10), make(chan struct{})
	s.ownDisk = func(dir string) bool { looks <- dir; <-answer; return true }
	ctx, cancel := context.WithCancel(t.Context())
	first := make(chan struct{})
	go func() { _, _ = s.isOwnDisk(ctx, "NAS", "/mnt/hangs"); close(first) }()
	<-looks
	cancel()
	<-first
	for range 3 {
		if is, err := s.isOwnDisk(t.Context(), "NAS", "/mnt/hangs/"); is || err != nil {
			t.Errorf("while it hangs: %v, %v", is, err)
		}
	}
	if len(looks) != 0 {
		t.Errorf("%d more looks while the first one hangs", len(looks))
	}
	close(answer)
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if is, _ := s.isOwnDisk(t.Context(), "NAS", "/mnt/hangs"); is {
			break
		}
		if time.Now().After(end) {
			t.Fatal("it is not looked at again once it answers")
		}
	}
}

// ownDiskWorld is a server with a folder target whose drive was there when it was
// saved and is not now. own says on which disk the folder is.
func ownDiskWorld(t *testing.T) (s *Service, mc *clock.Manual, own *bool, row TargetRow, copied func() int) {
	t.Helper()
	in, on := newInstall(t, "sqlite"), false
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
	on = true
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
		mc.Advance(2 * awayDay)
		if !s.asks(t) {
			t.Error("nothing is asked after the first copy")
		}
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
	var refused *OwnDiskError
	if _, err := s.UpdateTarget(t.Context(), signinproof.ForTest(), row.ID, "NAS", true, set); !errors.As(err, &refused) || refused.Path != set.Path {
		t.Errorf("another path on this disk: %v", err)
	}
	if now, err := s.Target(t.Context(), row.ID); err != nil || now.Settings.Path != row.Settings.Path {
		t.Errorf("the refused path is saved: %+v, %v", now.Settings, err)
	}
	// Any other change goes through
	if _, err := s.UpdateTarget(t.Context(), signinproof.ForTest(), row.ID, "Office", true, row.Settings); err != nil {
		t.Errorf("a new name: %v", err)
	}
}
