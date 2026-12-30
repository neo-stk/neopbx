package meetings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Recordings are made by the SFU's egress as one MP4 file per recording
// (the meeting's grid with its audio) in Settings.RecordingsDir, which
// the egress and the server see under the same path. The rows keep who
// started a recording, its state and the file's size and length; the
// recording follows the meeting's department for who may play and delete
// it (recording.view, recording.delete) and the retention setting.

// A recording whose egress never reports back ends as failed (#581):
// one still starting after recordingStartTimeout, one asked to stop that
// is not done after recordingStopTimeout, and one of a session that is
// over after recordingStopTimeout. So a dead egress never blocks the next
// recording of its meeting, and the retention deletes the row and its
// file like any other failed one.
const (
	recordingStartTimeout = 2 * time.Minute
	recordingStopTimeout  = 5 * time.Minute
)

// FailStuckRecordings marks the recordings the egress left behind as
// failed, those of one meeting or, with meetingID 0, all of them. One whose
// file is whole all the same, as when the server was off when it ended, is
// done. It returns how many failed.
func (s *Service) FailStuckRecordings(ctx context.Context, meetingID int64) (int, error) {
	now := s.now()
	started, stopped := store.TimeValue(now.Add(-recordingStartTimeout)), store.TimeValue(now.Add(-recordingStopTimeout))
	stuck := `state IN ('starting', 'recording') AND (
			(state = 'starting' AND started_at < ?)
			OR (ended_at IS NOT NULL AND ended_at < ?)
			OR (ended_at IS NULL AND started_at < ? AND NOT EXISTS (SELECT 1 FROM meetings m WHERE m.id = meeting_recordings.meeting_id
				AND m.session = meeting_recordings.session AND m.live_since IS NOT NULL)))`
	args := []any{started, stopped, stopped}
	if meetingID != 0 {
		stuck += ` AND meeting_id = ?`
		args = append(args, meetingID)
	}
	list, err := s.recordings(ctx, stuck, args...)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range list {
		path := s.recordingPath(r.file)
		if began := s.folder(r.id); began != "" {
			if _, err := os.Stat(path); err != nil {
				path = filepath.Join(began, r.file)
			}
		}
		q, args := `UPDATE meeting_recordings SET state = 'failed', error = ?, ended_at = ? WHERE id = ? AND state IN ('starting', 'recording')`, []any{errorTimeout, store.TimeValue(now), r.id}
		size, whole := wholeMP4(path)
		if whole {
			q, args = `UPDATE meeting_recordings SET state = 'done', size_bytes = ?, ended_at = COALESCE(ended_at, ?) WHERE id = ? AND state IN ('starting', 'recording')`, []any{size, store.TimeValue(now), r.id}
		}
		if _, err := s.db.Exec(ctx, q, args...); err != nil {
			return n, err
		}
		if whole {
			s.kickWaiting()
			continue
		}
		s.closeFolder(r.id)
		s.tellFailed(ctx, r)
		n++
	}
	if n > 0 {
		s.log.Warn("recordings the egress did not finish are marked as failed", "count", n)
	}
	return n, nil
}

// recordingFile is the file name of a recording.
func recordingFile(meetingID, recordingID int64, now time.Time) string {
	return fmt.Sprintf("meeting-%d-%d-%s.mp4", meetingID, recordingID, now.UTC().Format("20060102T150405Z"))
}

// StartRecording starts recording a live meeting.
func (s *Service) StartRecording(ctx context.Context, m *Meeting, actor auditlog.Actor, startedBy string) (*Recording, error) {
	if s.sfu == nil {
		return nil, ErrSFUOff
	}
	if !s.settings.Recording {
		return nil, ErrRecordingOff
	}
	if !m.Live() {
		return nil, ErrNotLive
	}
	if _, err := s.FailStuckRecordings(ctx, m.id); err != nil {
		return nil, err
	}
	if err := s.roomToRecord(ctx); err != nil {
		return nil, err
	}
	away, err := s.FilesAway(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	r := &Recording{State: RecordingStarting, StartedBy: startedBy, meetingID: m.id, department: m.department}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		// Under the meeting's lock (SQLite has one writer), so of two starts at
		// once the second sees the first
		var locked int64
		if err := tx.QueryRow(ctx, `SELECT id FROM meetings WHERE id = ?`+tx.Pick("", " FOR UPDATE"), m.id).Scan(&locked); err != nil {
			return fmt.Errorf("lock the meeting: %w", err)
		}
		running, err := runningRecordings(ctx, tx, m.id)
		if err != nil {
			return err
		}
		if len(running) > 0 {
			return ErrRecordingRunning
		}
		id, err := tx.Insert(ctx, `INSERT INTO meeting_recordings (meeting_id, department_id, session, state, started_by, started_at) VALUES (?, ?, ?, ?, ?, ?)`,
			m.id, m.department, m.session, RecordingStarting, startedBy, store.TimeValue(now))
		if err != nil {
			return fmt.Errorf("insert recording: %w", err)
		}
		r.id, r.ID = id, idText(id)
		r.file = recordingFile(m.id, id, now)
		if _, err := tx.Exec(ctx, `UPDATE meeting_recordings SET file = ? WHERE id = ?`, r.file, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.recording_started", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: m.department, Details: map[string]any{"recording_id": r.ID}})
	})
	if err != nil {
		return nil, err
	}
	if err := s.callersOut(ctx, m, r.ID); err != nil {
		_, _ = s.db.Exec(context.WithoutCancel(ctx), `UPDATE meeting_recordings SET state = 'failed', error = ?, ended_at = ? WHERE id = ?`, errorStart, store.TimeValue(s.now()), r.id)
		s.recordingChanged(m.id)
		return nil, err
	}
	path := filepath.Join(s.settings.RecordingsDir, r.file)
	if toAway := s.awayPath(r.file); away && toAway != "" {
		if err := os.MkdirAll(filepath.Dir(toAway), 0o770); err != nil {
			s.log.Warn("the folder for recordings while their drive is away could not be made", "err", err)
		} else {
			path = toAway
		}
	}
	s.openFolder(r.id, filepath.Dir(path))
	// The row has to name what the egress began, also when the one who asked is
	// gone by then
	ctx = context.WithoutCancel(ctx)
	egress, err := s.sfu.StartRecording(ctx, RoomName(m.id, m.session), path, false)
	if err != nil {
		s.log.Warn("the egress did not start a recording", "meeting", m.ID, "err", err)
		_, _ = s.db.Exec(ctx, `UPDATE meeting_recordings SET state = 'failed', error = ?, ended_at = ? WHERE id = ?`, errorStart, store.TimeValue(s.now()), r.id)
		s.closeFolder(r.id)
		s.recordingChanged(m.id)
		return nil, ErrSFUUnavailable
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		return tx.QueryRow(ctx, `UPDATE meeting_recordings SET egress_id = ? WHERE id = ? RETURNING ended_at`, egress, r.id).Scan(&r.EndedAt)
	})
	if err != nil || !r.EndedAt.IsZero() {
		// Stopped before the row had the id, or no Stop can find it
		if err := s.sfu.StopRecording(ctx, egress); err != nil {
			s.log.Warn("the egress did not take the stop of a recording", "recording", r.ID, "err", err)
		}
	}
	if err != nil {
		return nil, err
	}
	r.egressID = egress
	s.notify(ctx, m, Update{Kind: UpdateRecording})
	return r, nil
}

// StopRecording stops what records a meeting.
func (s *Service) StopRecording(ctx context.Context, m *Meeting, actor auditlog.Actor) error {
	stopped, err := s.stopRunning(ctx, m)
	if len(stopped) > 0 {
		if err := s.db.InTx(ctx, func(tx *store.Tx) error {
			for _, r := range stopped {
				if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.recording_stopped", TargetType: "meeting", TargetID: m.ID,
					DepartmentID: m.department, Details: map[string]any{"recording_id": r.ID}}); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		s.notify(ctx, m, Update{Kind: UpdateRecording})
	}
	if errors.Is(err, errNotStopped) {
		return ErrSFUUnavailable
	}
	if err == nil && len(stopped) == 0 {
		return ErrRecordingNotRunning
	}
	return err
}

func (s *Service) stopRunningRecording(ctx context.Context, m *Meeting) error {
	_, err := s.stopRunning(ctx, m)
	return err
}

// errNotStopped is a recording the egress was not told to stop.
var errNotStopped = errors.New("the egress did not take the stop")

// stopRunning stops every recording of a meeting that runs and returns those
// the egress was told about. One it could not be told about does not keep the
// others running.
func (s *Service) stopRunning(ctx context.Context, m *Meeting) (stopped []*Recording, err error) {
	running, err := runningRecordings(ctx, s.db, m.id)
	if err != nil {
		return nil, err
	}
	var failed error
	for _, r := range running {
		// ended_at marks the stop until the egress says the file is done; a
		// recording that never gets there fails after recordingStopTimeout.
		// The id is read with the mark: one the egress has not answered for yet
		// is stopped by StartRecording, which sees the mark.
		if err := s.db.InTx(ctx, func(tx *store.Tx) error {
			return tx.QueryRow(ctx, `UPDATE meeting_recordings SET ended_at = COALESCE(ended_at, ?) WHERE id = ? RETURNING egress_id`,
				store.TimeValue(s.now()), r.id).Scan(&r.egressID)
		}); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if s.sfu != nil && r.egressID != "" {
			if err := s.sfu.StopRecording(ctx, r.egressID); err != nil {
				failed = errors.Join(failed, fmt.Errorf("%w: %w", errNotStopped, err))
				continue
			}
		}
		stopped = append(stopped, r)
	}
	return stopped, failed
}

// egressEvent follows a recording through the egress's events.
func (s *Service) egressEvent(ctx context.Context, e *EgressInfo) error {
	var id int64
	err := s.db.QueryRow(ctx, `SELECT id FROM meeting_recordings WHERE egress_id = ?`, e.EgressID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// A recording that ended lets the callers speak who had not heard of it
	defer func() { go s.recordingChanged(0) }()
	now := store.TimeValue(s.now())
	switch e.Status {
	case "EGRESS_ACTIVE":
		_, err = s.db.Exec(ctx, `UPDATE meeting_recordings SET state = 'recording' WHERE id = ? AND state = 'starting'`, id)
	case "EGRESS_COMPLETE":
		var size, durNs int64
		if e.File != nil {
			size, _ = e.File.Size.Int64()
			durNs, _ = e.File.Duration.Int64()
		}
		for _, f := range e.FileResults {
			size, _ = f.Size.Int64()
			durNs, _ = f.Duration.Int64()
		}
		_, err = s.db.Exec(ctx, `UPDATE meeting_recordings SET state = 'done', size_bytes = ?, duration_ms = ?, ended_at = ? WHERE id = ?`,
			size, durNs/int64(time.Millisecond), now, id)
		if err == nil {
			s.kickWaiting()
		}
	case "EGRESS_FAILED", "EGRESS_ABORTED", "EGRESS_LIMIT_REACHED":
		return s.egressFailed(ctx, id, e)
	}
	return err
}

// egressFailed ends the row of a recording Egress gave up, with the reason as
// far as the server knows it, and tells the meeting. Egress says it more than
// once; the first counts.
func (s *Service) egressFailed(ctx context.Context, id int64, e *EgressInfo) error {
	r, err := GetRecording(ctx, s.db, id)
	if err != nil {
		return err
	}
	why := s.whyFailed(ctx, id, e.Error)
	switch {
	case r.Error == ErrorDiskFull || r.Error == ErrorUntold:
		why = r.Error // the server had ended it for that
	case e.Status == "EGRESS_ABORTED" && !r.EndedAt.IsZero():
		why = errorStopped
	}
	res, err := s.db.Exec(ctx, `UPDATE meeting_recordings SET state = 'failed', error = ?, ended_at = ? WHERE id = ? AND state IN ('starting', 'recording')`,
		why, store.TimeValue(s.now()), id)
	if err != nil {
		return err
	}
	s.closeFolder(id)
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	s.log.Error("the egress did not write a meeting recording", "recording", r.ID, "meeting", r.MeetingID, "status", e.Status, "reason", why, "err", e.Error)
	s.tellFailed(ctx, r)
	return nil
}

// RecordingPath is the file of a finished recording, after a check that
// its name stays inside the recordings folder.
func (s *Service) RecordingPath(r *Recording) (string, error) {
	if r.file == "" || r.State != RecordingDone || strings.ContainsAny(r.file, `/\`) || strings.HasPrefix(r.file, ".") {
		return "", ErrRecordingNotFound
	}
	return s.recordingPath(r.file), nil
}

// removeRecordingFile removes a recording's file from the recordings
// folder; a name that would leave the folder is left alone.
func (s *Service) removeRecordingFile(file string) error {
	if file == "" || strings.ContainsAny(file, `/\`) || strings.HasPrefix(file, ".") {
		return nil
	}
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	for _, path := range []string{filepath.Join(s.settings.RecordingsDir, file), s.waitingPath(file), s.awayPath(file)} {
		if err := os.Remove(path); path != "" && err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// filesMarkedKey remembers in server_config that the folder of the meeting
// recordings has its marker (copies.Here).
const filesMarkedKey = "meeting.files_marked"

// FilesAway reports whether the recordings are not where the server keeps them,
// as on a drive that is not mounted (#2862).
func (s *Service) FilesAway(ctx context.Context) (bool, error) {
	here, err := s.filesHere(ctx, false)
	return !here && err == nil, err
}

func (s *Service) filesHere(ctx context.Context, mark bool) (bool, error) {
	if s.settings.RecordingsDir == "" {
		return true, nil
	}
	return copies.Here(ctx, s.db, filesMarkedKey, s.settings.RecordingsDir, mark, s.now(), func() ([]string, error) {
		rows, err := s.db.Query(ctx, `SELECT file FROM meeting_recordings WHERE state = 'done' AND file <> '' ORDER BY started_at, id LIMIT ?`, copies.HereSample)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var files []string
		for rows.Next() {
			var f string
			if err := rows.Scan(&f); err != nil {
				return nil, err
			}
			if path := filepath.Join(s.settings.RecordingsDir, f); s.recordingPath(f) == path {
				files = append(files, path)
			}
		}
		return files, rows.Err()
	})
}

// RecordingsDir is the folder of the recordings.
func (s *Service) RecordingsDir() string { return s.settings.RecordingsDir }

// mayDelete is ErrFilesAway for recordings of which one has no file there only
// because the drive is away or does not answer.
func (s *Service) mayDelete(ctx context.Context, files ...string) error {
	for _, f := range files {
		if _, err := os.Stat(s.recordingPath(f)); f == "" || err == nil {
			continue
		}
		if away, err := s.FilesAway(ctx); err != nil {
			return err
		} else if away {
			return ErrFilesAway
		}
		return nil
	}
	return nil
}

// DeleteRecording removes a recording and its file, unless the drive with the
// recordings is away: ErrFilesAway.
func (s *Service) DeleteRecording(ctx context.Context, r *Recording, actor auditlog.Actor) error {
	if r.State == RecordingStarting || r.State == RecordingRecording {
		return ErrRecordingRunning
	}
	if err := s.mayDelete(ctx, r.file); err != nil {
		return err
	}
	if err := s.removeRecordingFile(r.file); err != nil {
		return err
	}
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM meeting_recordings WHERE id = ?`, r.id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.recording_deleted", TargetType: "meeting", TargetID: idText(r.meetingID),
			DepartmentID: r.department, Details: map[string]any{"recording_id": r.ID}})
	})
}

// ExpireRecordings deletes recordings older than the retention setting
// with their files; it returns how many went. While their drive is away none
// does.
func (s *Service) ExpireRecordings(ctx context.Context) (int, error) {
	here, err := s.filesHere(ctx, true)
	if err != nil {
		return 0, err
	}
	if !here {
		s.log.Warn("the folder does not hold the meeting recordings the server expects, is its drive away? No recording is deleted", "folder", s.settings.RecordingsDir)
		return 0, nil
	}
	days, err := s.RetentionDays(ctx)
	if err != nil || days == 0 {
		return 0, err
	}
	cutoff := s.now().Add(-time.Duration(days) * 24 * time.Hour)
	// What an admin took back in after a restore stays as long as the other
	// files without an entry
	gap, held, err := found.Held(ctx, s.db, s.now())
	if err != nil {
		return 0, err
	}
	where, args := `state IN ('done', 'failed') AND started_at < ?`, []any{store.TimeValue(cutoff)}
	if held {
		where, args = where+` AND NOT (started_at > ? AND started_at <= ?)`, append(args, store.TimeValue(gap.From), store.TimeValue(gap.SeenAt))
	}
	rows, err := s.db.Query(ctx, `SELECT id, file FROM meeting_recordings WHERE `+where+` ORDER BY id LIMIT 500`, args...)
	if err != nil {
		return 0, err
	}
	type old struct {
		id   int64
		file string
	}
	var list []old
	for rows.Next() {
		var o old
		if err := rows.Scan(&o.id, &o.file); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, o)
	}
	rows.Close()
	n := 0
	for _, o := range list {
		if err := s.mayDelete(ctx, o.file); errors.Is(err, ErrFilesAway) {
			return n, nil // the drive went meanwhile: at the next run
		} else if err != nil {
			return n, err
		}
		if err := s.removeRecordingFile(o.file); err != nil {
			s.log.Warn("an expired recording's file could not be removed", "recording", o.id, "err", err)
			continue
		}
		if _, err := s.db.Exec(ctx, `DELETE FROM meeting_recordings WHERE id = ?`, o.id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// MeetingOfRecording reads the meeting a recording belongs to.
func MeetingOfRecording(ctx context.Context, q store.Querier, r *Recording) (*Meeting, error) {
	return Get(ctx, q, r.meetingID)
}

// ParseID reads an id from a path.
func ParseID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}
