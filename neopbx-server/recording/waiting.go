package recording

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// While the drive with the recordings is away, new ones are not written below
// its mount point, where the drive would cover them once it is back, but into
// WaitingDir in the server's data folder (#2873). They are recordings like any
// other there: played, archived, encrypted and deleted by hand. bringBack moves
// them to the drive once it is back. MayRecord looks at the disk they are on
// meanwhile.

// WaitingDir is that folder in the data folder.
const WaitingDir = "recordings-waiting"

// keyWaitingError is why the last recording could not be moved to the drive,
// "" while none failed.
const keyWaitingError = "recording.waiting_last_error"

// waitingSQL picks the recordings r that wait for their drive.
const waitingSQL = `r.state = 'ready' AND r.location <> 'archive' AND r.file LIKE '` + WaitingDir + `/%'`

// bothPlaces is the file of a recording and where a move between WaitingDir and
// the drive that a stop of the server cut short may have left a second one.
func bothPlaces(file string) []string {
	if rest, ok := strings.CutPrefix(file, WaitingDir+"/"); ok {
		return []string{file, Dir + "/" + rest}
	}
	if rest, ok := strings.CutPrefix(file, Dir+"/"); ok {
		return []string{file, WaitingDir + "/" + rest}
	}
	return []string{file}
}

// ReadWaiting answers how many recordings wait to be moved to their drive, and
// why the last one could not be.
func ReadWaiting(ctx context.Context, q store.Querier) (n int, why string, err error) {
	if err = q.QueryRow(ctx, `SELECT COUNT(*) FROM recordings r WHERE `+waitingSQL).Scan(&n); err != nil || n == 0 {
		return 0, "", err
	}
	why, _, err = readConfig(ctx, q, keyWaitingError)
	return n, why, err
}

// bringBack moves the recordings that wait to the drive, once it is there. One
// that cannot be moved stays where it is and holds none of the others back.
func (s *Service) bringBack(ctx context.Context) (moved int, err error) {
	n, had, err := ReadWaiting(ctx, s.o.Store)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, s.cleanWaiting(ctx)
	}
	why := ""
	for stay := 0; ; {
		list, err := s.rows(ctx, waitingSQL+` ORDER BY r.started_at, r.id LIMIT ? OFFSET ?`, batch, stay)
		if err != nil {
			return moved, err
		}
		if len(list) == 0 {
			break
		}
		for _, r := range list {
			ok, err := s.moveBack(ctx, r.ID)
			if errors.Is(err, ErrFilesAway) {
				return moved, nil
			}
			if ctx.Err() != nil {
				return moved, ctx.Err()
			}
			if err != nil {
				stay++
				why = errorText(err)
				s.log.Warn("could not move a recording to the drive with the recordings; it stays where it is", "recording", r.ID, "err", err)
				continue
			}
			if !ok {
				stay++
				continue
			}
			moved++
		}
	}
	if moved > 0 {
		s.log.Info("moved recordings made while their drive was away to it", "count", moved)
		s.CheckStorage(ctx)
	}
	if why != had {
		err = store.PutConfig(ctx, s.o.Store, keyWaitingError, why, s.o.Now())
	}
	return moved, err
}

// moveBack moves one recording: its file goes from the server's disk only when
// the drive has it whole, and the drive is still there. False
// without an error is one that is being archived or deleted.
func (s *Service) moveBack(ctx context.Context, id string) (bool, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	release, ok := s.hold(id, stop)
	defer release()
	if !ok {
		return false, nil
	}
	r, err := Get(ctx, s.o.Store, id)
	if errors.Is(err, ErrRecordingNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !strings.HasPrefix(r.File, WaitingDir+"/") || r.Location == LocationArchive {
		return false, nil
	}
	if away, err := s.FilesAway(ctx); err != nil {
		return false, err
	} else if away {
		return false, ErrFilesAway
	}
	from, file := s.path(r.File), Dir+strings.TrimPrefix(r.File, WaitingDir)
	to := s.path(file)
	if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) && isWhole(ctx, to, r.SizeBytes, r.SHA256) {
		// It was moved after the backup this database is from
		return s.update(ctx, `file = ? WHERE id = ? AND file = ?`, file, id, r.File)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o750); err != nil {
		return false, err
	}
	if err := copyWhole(ctx, from, to, r.SizeBytes, r.SHA256); err != nil {
		return false, err
	}
	if away, err := s.FilesAway(ctx); err != nil {
		return false, err
	} else if away {
		// It went meanwhile: what was written may be on the empty mount point
		return false, ErrFilesAway
	}
	if there, err := s.update(ctx, `file = ? WHERE id = ? AND file = ?`, file, id, r.File); err != nil || !there {
		return false, err
	}
	if err := os.Remove(from); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Warn("could not remove a recording from the server's disk after it was moved", "file", from, "err", err)
	}
	return true, nil
}

// isWhole reports whether the file is there with the size and the SHA-256.
func isWhole(ctx context.Context, path string, size int64, sum string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, ctxReader{ctx, f})
	return err == nil && n == size && hex.EncodeToString(h.Sum(nil)) == sum
}

// copyWhole copies a file and reads the copy back: it appears under its name
// only with the size and the SHA-256 given.
func copyWhole(ctx context.Context, from, to string, size int64, sum string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".partial"
	out, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	defer out.Close()
	if _, err := io.Copy(out, ctxReader{ctx, in}); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(h, ctxReader{ctx, out})
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != sum {
		return fmt.Errorf("the copy of %s on the drive is not the recording: %d bytes, want %d", filepath.Base(from), n, size)
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, to); err != nil {
		return err
	}
	// The name has to be on the drive before the other file goes. Not every
	// file system can sync a folder
	if dir, err := os.Open(filepath.Dir(to)); err == nil {
		_ = dir.Sync()
		dir.Close()
	}
	return nil
}

// ctxReader ends a copy when ctx does.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// cleanWaiting removes the folder once nothing waits any more, with files a
// server that stopped in the middle of a move left behind: those whose
// recording is on its drive as it should be, or in the archive.
func (s *Service) cleanWaiting(ctx context.Context) error {
	root := s.path(WaitingDir)
	if _, err := os.Stat(root); err != nil {
		return nil
	}
	var dirs []string
	err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			dirs = append(dirs, path)
			return ctx.Err()
		}
		if !fileName.MatchString(e.Name()) {
			return nil
		}
		r, err := Get(ctx, s.o.Store, e.Name()[:16])
		if err != nil || r.State != StateReady || strings.HasPrefix(r.File, WaitingDir+"/") {
			return nil // it may be about to be named
		}
		if info, err := os.Stat(s.path(r.File)); r.Location != LocationArchive && (err != nil || info.Size() != r.SizeBytes) {
			return nil
		}
		return os.Remove(path)
	})
	for i := len(dirs) - 1; i >= 0 && err == nil; i-- {
		_ = os.Remove(dirs[i]) // only an empty one goes
	}
	return err
}
