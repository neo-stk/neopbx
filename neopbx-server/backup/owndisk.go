package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/diskspace"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A folder target is mostly the mount point of a drive. Without its drive it is
// a folder on the server's own disk. Once backups were copied there the marker
// tells (held.go); before that only the disk does (#3469). An admin may want the
// backups on this disk, and says so with target.Settings.OwnDisk.

// ErrOwnDisk: the folder of a target is on the server's own disk, and nobody
// said that it should be.
var ErrOwnDisk = errors.New("is on this server's own disk. Is its drive mounted? If the backups belong on this disk, confirm that at the target")

// ownDiskTime is how long a look at a folder may take: a network drive whose
// server is gone does not answer.
const ownDiskTime = 5 * time.Second

// OwnDiskError refuses a new folder that is on the server's own disk while
// nobody said that it should be.
type OwnDiskError struct{ Path string }

func (e *OwnDiskError) Error() string { return "the folder " + e.Path + " " + ErrOwnDisk.Error() }

func (e *OwnDiskError) Is(t error) bool { return t == ErrOwnDisk }

// ownDiskFree is an *OwnDiskError for a folder that is new to a target, on the
// server's own disk and not confirmed.
func (s *Service) ownDiskFree(ctx context.Context, name string, st target.Settings) error {
	if st.Kind != target.KindFolder || st.OwnDisk {
		return nil
	}
	is, err := s.isOwnDisk(ctx, name, st.Path)
	if err == nil && is {
		err = &OwnDiskError{Path: st.Path}
	}
	return err
}

func ownDiskKey(id int64) string {
	return "backup_target." + strconv.FormatInt(id, 10) + "." + copies.Backups + ".own_disk"
}

// onOwnDisk reports whether a folder, or where it would be made, is on the disk
// of the system or of the server's data. One that cannot be read is not: the
// copy says why.
func onOwnDisk(dir string, own ...string) bool {
	device := func(path string) (uint64, error) { _, _, d, err := diskspace.Measure(path); return d, err }
	at, err := device(dir)
	for missing(err) && dir != filepath.Dir(dir) {
		dir = filepath.Dir(dir)
		at, err = device(dir)
	}
	if err != nil {
		return false
	}
	raw, _ := os.ReadFile("/proc/self/mountinfo")
	disk := mountedDisk(string(raw), dir)
	for _, p := range own {
		if d, err := device(p); err == nil && (d == at || disk != "" && disk == mountedDisk(string(raw), p)) {
			return true
		}
	}
	return false
}

// mountedDisk names the disk a folder is on by the table of mounts, "" when that does
// not tell: the partition, or the pool of ZFS. Subvolumes of btrfs and file
// systems of ZFS have a device number each and share their room.
func mountedDisk(mounts, dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	at, disk := "", ""
	for line := range strings.Lines(mounts) {
		mount, fs, ok := strings.Cut(line, " - ")
		m, f := strings.Fields(mount), strings.Fields(fs)
		if !ok || len(m) < 5 || len(f) < 2 {
			continue
		}
		point := unescape(m[4])
		if point != "/" && point != dir && !strings.HasPrefix(dir, point+"/") || len(point) < len(at) {
			continue
		}
		// The last one at a point covers those before
		at, disk = point, ""
		if f[0] == "zfs" {
			disk, _, _ = strings.Cut(f[1], "/")
		} else if strings.HasPrefix(f[1], "/dev/") {
			disk = f[1]
		}
	}
	return disk
}

// unescape reads a path of the table of mounts, which writes blanks in octal.
func unescape(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// lookAtDisk looks on which disk a target's folder is and keeps the answer for
// the list of targets and Admin home. True is one on the server's own disk that
// nobody confirmed.
func (s *Service) lookAtDisk(ctx context.Context, t TargetRow) (bool, error) {
	if t.Settings.Kind != target.KindFolder {
		return false, nil
	}
	is, err := s.isOwnDisk(ctx, t.Name, t.Settings.Path)
	if err != nil {
		return false, err
	}
	was, _, err := s.env.Store.GetConfig(ctx, ownDiskKey(t.ID))
	if err != nil {
		return false, err
	}
	place := ""
	if is {
		place = t.Settings.Place()
	}
	if place != was {
		if err := s.env.Store.SetConfig(ctx, ownDiskKey(t.ID), place); err != nil {
			return false, err
		}
	}
	return is && !t.Settings.OwnDisk, nil
}

// looking are the folders somebody looks at now. One on a network drive whose
// server is gone keeps its look for as long as the system waits.
var looking = struct {
	sync.Mutex
	at map[string]bool
}{at: map[string]bool{}}

// isOwnDisk reports whether a folder is on the server's own disk. One that does
// not answer in time, or has not since an earlier look, is not known to be.
func (s *Service) isOwnDisk(ctx context.Context, name, dir string) (bool, error) {
	own := s.ownDisk
	if own == nil {
		// In a container the root is a disk of its own. Docker puts /etc/hosts
		// there from the machine's, where an empty mount point mostly is too
		own = func(dir string) bool { return onOwnDisk(dir, "/", s.env.Config.DataDir, "/etc/hosts") }
	}
	dir = filepath.Clean(dir)
	looking.Lock()
	hangs := looking.at[dir]
	looking.at[dir] = true
	looking.Unlock()
	if hangs {
		return false, nil
	}
	found := make(chan bool, 1)
	go func() {
		is := own(dir)
		looking.Lock()
		delete(looking.at, dir)
		looking.Unlock()
		found <- is
	}()
	select {
	case is := <-found:
		return is, nil
	case <-time.After(ownDiskTime):
		logging.Logf("backup", "WARN: the folder of the target %s does not answer", name)
		return false, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// OnOwnDisk are the targets of list whose folder was on the server's own disk
// when somebody last looked, whether an admin confirmed that or not.
func OnOwnDisk(ctx context.Context, db *store.DB, list []TargetRow) (map[int64]bool, error) {
	out := map[int64]bool{}
	for _, t := range list {
		if t.Settings.Kind != target.KindFolder {
			continue
		}
		at, _, err := db.GetConfig(ctx, ownDiskKey(t.ID))
		if err != nil {
			return nil, err
		}
		out[t.ID] = at != "" && at == t.Settings.Place()
	}
	return out, nil
}

// unconfirmed are the targets that are on and wait for a drive or a word.
func (s *Service) unconfirmed(ctx context.Context) ([]int64, error) {
	list, err := s.Targets(ctx)
	if err != nil {
		return nil, err
	}
	on, err := OnOwnDisk(ctx, s.env.Store, list)
	var ids []int64
	for _, t := range list {
		if t.Enabled && on[t.ID] && !t.Settings.OwnDisk {
			ids = append(ids, t.ID)
		}
	}
	return ids, err
}

// tookBackups reports whether the server copied backups to where the target
// points. Those of before this check go on, with a warning.
func (s *Service) tookBackups(ctx context.Context, t TargetRow) (bool, error) {
	h, known, err := s.held(ctx, t.ID)
	if err != nil || known {
		return len(h.Names) > 0 && h.Place == t.Settings.Place(), err
	}
	return !t.LastUploadAt.IsZero(), nil
}

func ownDiskError(t TargetRow) error { return &OwnDiskError{Path: t.Settings.Path} }
