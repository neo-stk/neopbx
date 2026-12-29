package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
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

func ownDiskKey(id int64) string {
	return "backup_target." + strconv.FormatInt(id, 10) + "." + copies.Backups + ".own_disk"
}

// onOwnDisk reports whether a folder, or where it would be made, is on the disk
// of the system or of the server's data. One that cannot be read is not: the
// copy says why.
func onOwnDisk(dir string, own ...string) bool {
	device := func(path string) (uint64, error) { _, _, d, err := diskspace.Measure(path); return d, err }
	at, err := device(dir)
	for p := filepath.Dir(dir); missing(err); p = filepath.Dir(p) {
		at, err = device(p)
		if p == filepath.Dir(p) {
			break
		}
	}
	if err != nil {
		return false
	}
	for _, p := range own {
		if d, err := device(p); err == nil && d == at {
			return true
		}
	}
	return false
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
	own := s.ownDisk
	if own == nil {
		// In a container the root is a disk of its own. Docker puts /etc/hosts
		// there from the machine's, where an empty mount point is too
		own = func(dir string) bool { return onOwnDisk(dir, "/", s.env.Config.DataDir, "/etc/hosts") }
	}
	found := make(chan bool, 1)
	go func() { found <- own(filepath.Clean(t.Settings.Path)) }()
	is := false
	select {
	case is = <-found:
	case <-time.After(ownDiskTime):
		logging.Logf("backup", "WARN: the folder of the target %s does not answer", t.Name)
		return false, nil
	case <-ctx.Done():
		return false, ctx.Err()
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

func ownDiskError(t TargetRow) error {
	return fmt.Errorf("the folder %s of the backup target %w", t.Settings.Path, ErrOwnDisk)
}
