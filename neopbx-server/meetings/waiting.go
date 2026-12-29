package meetings

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The egress writes a meeting's recording into the recordings folder by itself,
// also while the drive for it is away: then the file is below the mount point,
// where the drive would cover it once it is back. So the server takes a
// recording that ended meanwhile into WaitingDir in its data folder, where it
// plays and is deleted like any other, and moves it to the drive once that is
// back (#2888). A recording that waits is one with a file there.

// WaitingDir is that folder in the data folder.
const WaitingDir = "meeting-recordings-waiting"

// keyWaitingError is why the last recording could not be moved, "" while none
// failed.
const keyWaitingError = "meeting.waiting_last_error"

// AwayDir is the folder in Settings.ConfigDir in which Egress writes a recording
// that starts while the drive is away. Egress has that folder too, and the drive
// does not cover it once it is back, also for a server that was restarted
// meanwhile (#2949).
const AwayDir = "recordings-away"

// awayPath is where the file is then, "" for a server without that folder.
func (s *Service) awayPath(file string) string {
	if s.settings.ConfigDir == "" {
		return ""
	}
	return filepath.Join(s.settings.ConfigDir, AwayDir, file)
}

// takeInFor is how long after its end a recording is taken from below the mount
// point. A drive that is there but counts as away, as without its marker, does
// not come over whole that way.
const takeInFor = 24 * time.Hour

// waitingPath is where the file waits, "" for a server without a data folder.
func (s *Service) waitingPath(file string) string {
	if s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, WaitingDir, file)
}

// recordingPath is where the file of a recording is.
func (s *Service) recordingPath(file string) string {
	for _, path := range []string{s.waitingPath(file), s.awayPath(file)} {
		if path == "" || file == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return filepath.Join(s.settings.RecordingsDir, file)
}

// roomToRecord is ErrNoRoom while a new recording would be on the server's own
// disk, also while it waits for its drive, and that is full by the limits of
// Storage.
func (s *Service) roomToRecord(ctx context.Context) error {
	if s.diskFull == nil || !s.diskFull(ctx, diskReserve) {
		return nil
	}
	if s.fullWith(ctx, s.settings.RecordingsDir, diskReserve) {
		return ErrNoRoom
	}
	if away, err := s.FilesAway(ctx); err != nil || !away {
		return err
	}
	return ErrNoRoom
}

// kickWaiting makes the job look at once: a recording just ended.
func (s *Service) kickWaiting() {
	select {
	case s.kicked <- struct{}{}:
	default:
	}
}

// WaitingKicked says when KeepWaiting has something to do before its time.
func (s *Service) WaitingKicked() <-chan struct{} { return s.kicked }

type waitingFile struct {
	file string
	size int64
}

func (s *Service) recordingsWhere(ctx context.Context, where string, args ...any) ([]waitingFile, error) {
	rows, err := s.db.Query(ctx, `SELECT file, size_bytes FROM meeting_recordings WHERE state = 'done' AND file <> '' AND `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []waitingFile
	for rows.Next() {
		var w waitingFile
		if err := rows.Scan(&w.file, &w.size); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// waiting are the recordings that wait and have an entry.
func (s *Service) waiting(ctx context.Context) ([]waitingFile, error) {
	if s.dataDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(s.waitingPath(""))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []waitingFile
	for _, e := range entries {
		list, err := s.recordingsWhere(ctx, `file = ?`, e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	return out, nil
}

// Waiting answers how many recordings wait to be moved to their drive, and why
// the last one could not be.
func (s *Service) Waiting(ctx context.Context) (n int, why string, err error) {
	list, err := s.waiting(ctx)
	if err != nil || len(list) == 0 {
		return 0, "", err
	}
	why, _, err = s.db.GetConfig(ctx, keyWaitingError)
	return len(list), why, err
}

// KeepWaiting takes in the recordings that ended while their drive is away, and
// moves them to it once it is back. It returns how many it moved either way.
// One that cannot be moved stays where it is and holds none of the others back.
func (s *Service) KeepWaiting(ctx context.Context) (moved int, err error) {
	if s.dataDir == "" || s.settings.RecordingsDir == "" {
		return 0, nil
	}
	away, err := s.FilesAway(ctx)
	if err != nil {
		return 0, err
	}
	if err := s.settle(ctx, away); err != nil {
		return 0, err
	}
	var list []waitingFile
	if away {
		list, err = s.recordingsWhere(ctx, `ended_at >= ? ORDER BY id`, store.TimeValue(s.now().Add(-takeInFor)))
	} else {
		list, err = s.waiting(ctx)
	}
	if err != nil {
		return 0, err
	}
	if !away && len(list) == 0 {
		_ = os.Remove(s.waitingPath("")) // only an empty one goes
		return 0, s.db.ClearConfig(ctx, keyWaitingError, s.now())
	}
	why := ""
	for _, w := range list {
		from, to := s.waitingPath(w.file), filepath.Join(s.settings.RecordingsDir, w.file)
		if away {
			from, to = to, from
		}
		ok, err := s.move(ctx, w, from, to, away)
		if ctx.Err() != nil {
			return moved, ctx.Err()
		}
		if err != nil {
			why = err.Error()
			s.log.Warn("a recording could not be moved and stays where it is", "file", w.file, "err", err)
		}
		if ok {
			moved++
		}
	}
	had, _, err := s.db.GetConfig(ctx, keyWaitingError)
	if err == nil && had != why {
		err = store.PutConfig(ctx, s.db, keyWaitingError, why, s.now())
	}
	if moved > 0 {
		s.log.Info("moved meeting recordings that ended while their drive was away", "count", moved, "to_drive", !away)
	}
	return moved, err
}

// move moves one file; the first goes only when the other is whole and the
// drive is as it was. One that is not there, as it was moved before or never
// came, is nothing to do.
func (s *Service) move(ctx context.Context, w waitingFile, from, to string, away bool) (bool, error) {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	info, err := os.Stat(from)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Deleted since the list was read: its file goes with it, not here
	if list, err := s.recordingsWhere(ctx, `file = ?`, w.file); err != nil || len(list) == 0 {
		return false, err
	}
	if away && s.diskFull != nil && !sameDisk(from, s.dataDir) && s.diskFull(ctx, info.Size()) {
		return false, ErrNoRoom
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o770); err != nil {
		return false, err
	}
	want := w.size
	if want <= 0 {
		want = -1 // the egress did not say
	}
	if away && sameDisk(from, s.dataDir) {
		// Below the mount point it is on the disk where it waits
		err := relocate(ctx, from, to, want)
		return err == nil, err
	}
	if err := copies.CopyChecked(ctx, from, to, want); err != nil {
		return false, err
	}
	if is, err := s.FilesAway(ctx); err != nil || is != away {
		return false, err // the drive went or came meanwhile: the next run looks again
	}
	return true, os.Remove(from)
}
