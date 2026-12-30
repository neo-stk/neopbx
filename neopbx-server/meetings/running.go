package meetings

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The drive with the recordings can go or come back while one runs (#2925).
// Egress then writes on in the folder it began in: below the mount point, which
// the drive covers by now, or on a drive that is not mounted there any more. So
// the server keeps the folder open while a recording runs, and finds the file
// through it whatever is mounted there at the end. One that starts while the
// drive is away begins in AwayDir, which no drive covers, so a server that was
// restarted meanwhile finds it too.
//
// A recording on the server's own disk ends before that is full by the limits
// of Storage, and its row says so.

// The errors of a recording's row besides those Egress names.
const (
	// ErrorNoFile: it ended, and its file is nowhere.
	ErrorNoFile = "no_file"
	// ErrorDiskFull: the server ended it, as its own disk was nearly full. It
	// plays up to there.
	// With the state failed it is Egress that found the disk full (#2962).
	ErrorDiskFull = "disk_full"
	// ErrorUntold: the server ended it, as somebody by phone could be heard who
	// did not know of it and could not be told (notice.go).
	ErrorUntold = "callers_untold"
	// ErrorNotWritable and ErrorDriveAway: Egress could not write the file, as
	// it may not write into the folder, or as the drive with it is away.
	ErrorNotWritable = "not_writable"
	ErrorDriveAway   = "drive_away"
	errorTimeout     = "timeout"
	// errorStart: Egress did not take the recording, which the person who
	// asked for it was told at once. errorStopped: someone ended it before it
	// began. Neither is counted as a failure.
	errorStart   = "start"
	errorStopped = "stopped"
)

const (
	// lookFor is how far back the server looks whether a recording has its
	// file.
	lookFor = 30 * 24 * time.Hour
	// diskReserve is what a recording may write until the next look at the
	// disk, with room to spare: Egress writes about 25 MB a minute.
	diskReserve = 100 << 20
)

// openFolder keeps the folder dir open, in which Egress writes the recording id.
func (s *Service) openFolder(id int64, dir string) {
	if s.settings.RecordingsDir == "" {
		return
	}
	f, err := os.Open(dir)
	if err != nil {
		s.log.Warn("the folder of a meeting recording does not open", "recording", id, "err", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.folders[id] != nil {
		f.Close()
		return
	}
	if s.folders == nil {
		s.folders = map[int64]*os.File{}
	}
	s.folders[id] = f
}

func (s *Service) closeFolder(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.folders[id]; f != nil {
		f.Close()
		delete(s.folders, id)
	}
}

// folder is the path of the folder in which the recording id began, as long as
// the server has it open.
func (s *Service) folder(id int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.folders[id]; f != nil {
		return fmt.Sprintf("/proc/self/fd/%d", f.Fd())
	}
	return ""
}

func (s *Service) recordings(ctx context.Context, where string, args ...any) ([]*Recording, error) {
	return queryRecordings(ctx, s.db, where, args...)
}

// WatchRunning looks after the recordings that run: it keeps their folder open
// and ends one on the server's own disk before that is full.
func (s *Service) WatchRunning(ctx context.Context) error {
	// The callers of meetings, for a notice whose end Asterisk did not report
	// and a recording that ended without a word of the egress (notice.go)
	s.recordingChanged(0)
	list, err := s.recordings(ctx, `state IN ('starting', 'recording')`)
	if err != nil {
		return err
	}
	for _, r := range list {
		dir := s.settings.RecordingsDir
		if path := s.awayPath(r.file); path != "" && s.recordingPath(r.file) == path {
			dir = filepath.Dir(path)
		}
		s.openFolder(r.id, dir)
		stopping := !r.EndedAt.IsZero()
		why := ErrorDiskFull
		if stopping {
			why = r.Error
		}
		if stopping && why != ErrorDiskFull && why != ErrorUntold || !stopping && !s.fullWith(ctx, s.folder(r.id), diskReserve) {
			continue
		}
		if err := s.stopFor(ctx, r, why, !stopping); err != nil {
			s.log.Warn("a meeting recording could not be ended; it is tried again", "recording", r.ID, "why", why, "err", err)
		}
	}
	return nil
}

// fullWith reports whether dir is on the server's own disk and that would be
// full with more bytes.
func (s *Service) fullWith(ctx context.Context, dir string, more int64) bool {
	return s.diskFull != nil && dir != "" && s.dataDir != "" && sameDisk(dir, s.dataDir) && s.diskFull(ctx, more)
}

// sameDisk is a variable for the tests, whose folders are all on one.
var sameDisk = func(a, b string) bool {
	var x, y syscall.Stat_t
	return syscall.Stat(a, &x) == nil && syscall.Stat(b, &y) == nil && x.Dev == y.Dev
}

// stopFor ends a recording for a reason of the server's own, ErrorDiskFull or
// ErrorUntold. first says that its row does not have it yet.
func (s *Service) stopFor(ctx context.Context, r *Recording, why string, first bool) error {
	m, err := MeetingOfRecording(ctx, s.db, r)
	if err != nil {
		return err
	}
	if first {
		if err := s.db.InTx(ctx, func(tx *store.Tx) error {
			res, err := tx.Exec(ctx, `UPDATE meeting_recordings SET ended_at = ?, error = ? WHERE id = ? AND ended_at IS NULL`, store.TimeValue(s.now()), why, r.id)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				return err
			}
			return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "meeting.recording_stopped", TargetType: "meeting", TargetID: m.ID,
				DepartmentID: m.department, Details: map[string]any{"recording_id": r.ID, "reason": why}})
		}); err != nil {
			return err
		}
		s.log.Error("the server ends a meeting recording", "recording", r.ID, "meeting", m.ID, "why", why)
	}
	if s.sfu != nil && r.egressID != "" {
		if err := s.sfu.StopRecording(ctx, r.egressID); err != nil {
			return err
		}
	}
	if first {
		s.notify(ctx, m, Update{Kind: UpdateRecording})
	}
	return nil
}

// settle looks for the file of each recording that ended, and brings one that
// is only in the folder where it began to where the others are, or into
// WaitingDir while the drive is away. One that has no file although the drive is
// there says so in its row, and is as before once the file turns up.
func (s *Service) settle(ctx context.Context, away bool) error {
	list, err := s.recordings(ctx, `file <> '' AND ended_at >= ? AND (state = 'done' OR state = 'failed' AND error = ?)`,
		store.TimeValue(s.now().Add(-lookFor)), ErrorNoFile)
	if err != nil {
		return err
	}
	for _, r := range list {
		s.mu.Lock()
		found := s.settled[r.id]
		s.mu.Unlock()
		if found && r.State == RecordingDone {
			continue
		}
		where, err := s.find(ctx, r, away)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			s.log.Warn("the file of a meeting recording could not be brought to the others; it is tried again", "recording", r.ID, "err", err)
			continue
		}
		switch {
		case where && r.State == RecordingFailed:
			_, err = s.db.Exec(ctx, `UPDATE meeting_recordings SET state = 'done', error = '' WHERE id = ? AND state = 'failed' AND error = ?`, r.id, ErrorNoFile)
		case !where && !away && r.State == RecordingDone:
			s.log.Error("a meeting recording has no file", "recording", r.ID, "file", r.file)
			_, err = s.db.Exec(ctx, `UPDATE meeting_recordings SET state = 'failed', error = ? WHERE id = ? AND state = 'done'`, ErrorNoFile, r.id)
		}
		if err != nil {
			return err
		}
		if where {
			s.mu.Lock()
			if s.settled == nil {
				s.settled = map[int64]bool{}
			}
			s.settled[r.id] = true
			s.mu.Unlock()
		}
		if where || !away {
			s.closeFolder(r.id)
		}
	}
	return nil
}

// find reports whether the file of a recording is where the server looks for
// it, after it took it from the folder where the recording began.
func (s *Service) find(ctx context.Context, r *Recording, away bool) (bool, error) {
	from := s.recordingPath(r.file)
	if _, err := os.Stat(from); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	} else if err == nil && from != s.awayPath(r.file) {
		return true, nil
	} else if err != nil {
		began := s.folder(r.id)
		if began == "" {
			return false, nil
		}
		from = filepath.Join(began, r.file)
	}
	info, err := os.Stat(from)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	to := filepath.Join(s.settings.RecordingsDir, r.file)
	if away {
		if to = s.waitingPath(r.file); to == "" {
			return false, nil
		}
		if s.diskFull != nil && !sameDisk(from, s.dataDir) && s.diskFull(ctx, info.Size()) {
			return false, ErrNoRoom
		}
	}
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(to), 0o770); err != nil {
		return false, err
	}
	if err := relocate(ctx, from, to, -1); err != nil {
		return false, err
	}
	if is, err := s.FilesAway(ctx); err != nil || is != away {
		return false, err // the drive went or came meanwhile: the next run looks again
	}
	return true, nil
}

// relocate moves a file. On one disk it only changes its name, which takes no
// room there; else the first goes only when the other is whole.
func relocate(ctx context.Context, from, to string, size int64) error {
	if info, err := os.Stat(from); err != nil {
		return err
	} else if size >= 0 && info.Size() != size {
		return fmt.Errorf("%s has %d bytes, want %d", filepath.Base(from), info.Size(), size)
	}
	if os.Rename(from, to) == nil {
		return nil
	}
	if err := copies.CopyChecked(ctx, from, to, size); err != nil {
		return err
	}
	return os.Remove(from)
}

// wholeMP4 reports whether the file is an MP4 file that was finished: its boxes
// fill it, and the one that lists the sound and the pictures, which Egress
// writes last, is there.
func wholeMP4(path string) (int64, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, false
	}
	size, at, listed := info.Size(), int64(0), false
	for at < size {
		var head [16]byte
		if _, err := f.ReadAt(head[:8], at); err != nil {
			return size, false
		}
		n, kind := int64(binary.BigEndian.Uint32(head[:4])), string(head[4:8])
		switch n {
		case 0:
			n = size - at // to the end
		case 1:
			if _, err := f.ReadAt(head[8:], at+8); err != nil && !errors.Is(err, io.EOF) {
				return size, false
			}
			n = int64(binary.BigEndian.Uint64(head[8:]))
		}
		if at == 0 && kind != "ftyp" || n < 8 || n > size-at {
			return size, false
		}
		listed = listed || kind == "moov"
		at += n
	}
	return size, listed
}

// Troubles are the recordings of the last week that something happened to.
type Troubles struct {
	Lost   int // the file is nowhere
	Cut    int // the server ended it for want of room
	Failed int // Egress did not write it
	// Why the last of the failed did: a reason as in RecordingProblem
	Why string
}

// Trouble counts the recordings of the last week with a trouble.
func (s *Service) Trouble(ctx context.Context) (Troubles, error) {
	list, err := s.recordings(ctx, `ended_at >= ? AND (state = 'failed' OR state = 'done' AND error = ?)`,
		store.TimeValue(s.now().Add(-7*24*time.Hour)), ErrorDiskFull)
	var out Troubles
	for _, r := range list {
		switch {
		case r.State == RecordingDone:
			out.Cut++
		case r.Error == ErrorNoFile:
			out.Lost++
		case r.Error != errorStart && r.Error != errorStopped:
			out.Failed++
			out.Why = reason(r.Error)
		}
	}
	return out, err
}

// ReasonUnknown: the server does not know why a recording failed.
const ReasonUnknown = "unknown"

// reason is the error of a recording's row as people are told it.
func reason(text string) string {
	switch text {
	case ErrorDiskFull, ErrorNotWritable, ErrorDriveAway, ErrorUntold:
		return text
	}
	return ReasonUnknown
}

// RecordingProblem says why the last recording of the running meeting ended without
// anybody asking for it: ErrorDiskFull, ErrorNotWritable, ErrorDriveAway, ErrorUntold or
// ReasonUnknown, and "" when it did not.
func RecordingProblem(ctx context.Context, q store.Querier, m *Meeting) (string, error) {
	var state, text string
	err := q.QueryRow(ctx, `SELECT state, error FROM meeting_recordings WHERE meeting_id = ? AND session = ? ORDER BY id DESC LIMIT 1`, m.id, m.session).Scan(&state, &text)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("read the last recording: %w", err)
	case text == ErrorDiskFull, text == ErrorUntold, state == RecordingFailed && text != errorStart && text != errorStopped && text != ErrorNoFile:
		return reason(text), nil
	}
	return "", nil
}

// whyFailed is the error of the row of a recording Egress ended with message:
// a reason the server knows, else the message.
func (s *Service) whyFailed(ctx context.Context, id int64, message string) string {
	says := func(words ...string) bool {
		low := strings.ToLower(message)
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(low, w) })
	}
	if says("no space left", "disk quota exceeded") {
		return ErrorDiskFull
	}
	// GStreamer, which writes the file, names it without the system's reason
	denied := says("permission denied", "read-only file system", "operation not permitted", "for writing")
	if denied || says("no such file or directory", "input/output error", "stale file handle", "not connected", "writing to file") {
		if away, err := s.FilesAway(ctx); err == nil && away {
			return ErrorDriveAway
		}
		if s.fullWith(ctx, s.folder(id), 0) {
			return ErrorDiskFull
		}
		if denied {
			return ErrorNotWritable
		}
	}
	if len(message) > 300 {
		message = strings.ToValidUTF8(message[:300], "")
	}
	return message
}

// tellFailed tells the meeting of a recording that it is not recorded any more.
func (s *Service) tellFailed(ctx context.Context, r *Recording) {
	m, err := MeetingOfRecording(ctx, s.db, r)
	if err != nil {
		s.log.Warn("the meeting of a failed recording was not read", "recording", r.ID, "err", err)
		return
	}
	s.notify(ctx, m, Update{Kind: UpdateRecording})
}
