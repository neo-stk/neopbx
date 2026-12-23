package recording

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Audit writes one audit entry of the system for a job's work: the
// action and its details. The routes give the service the audit log.
type Audit func(ctx context.Context, action string, details map[string]any)

// batch is how many recordings one run of a job handles; a variable for
// the tests.
var batch = 200

// retentionTime is how long one run deletes, and how long one run archives
// what does not work: a target that does not answer may take a timeout for
// each recording.
const retentionTime = 10 * time.Minute

// RunRetention deletes the recordings whose keep_until has passed, and
// tries again with the ones whose deletion failed: their files on the server
// and in the archive, and their rows. It returns how many went. One whose
// copy in the archive cannot be removed stays for the next run, says so in
// its row and does not keep the others back. While the drive with the
// recordings is away none goes.
func (s *Service) RunRetention(ctx context.Context, audit Audit) (int, error) {
	work, cancel := context.WithTimeout(ctx, retentionTime)
	defer cancel()
	now := s.o.Now()
	if here, err := s.filesHere(work, true); err != nil {
		return 0, err
	} else if !here {
		s.log.Warn("the folder does not hold the recordings the server expects, is its drive away? No recording is deleted", "folder", s.Dir())
		return 0, nil
	}
	var ids, expired []string
	run := s.NewRemoval()
	for stay := 0; len(ids) < batch && work.Err() == nil; {
		list, err := s.due(ctx, now, stay)
		if err != nil {
			return len(ids), err
		}
		if len(list) == 0 {
			break
		}
		for _, r := range list {
			if work.Err() != nil {
				break
			}
			if err := run.Remove(work, r); err != nil {
				stay++
				s.log.Warn("could not delete a recording", "recording", r.ID, "err", err)
				continue
			}
			ids = append(ids, r.ID)
			if r.KeepUntil != nil && r.KeepUntil.Time.Before(now) {
				expired = append(expired, r.ID)
			} else if audit != nil {
				// Somebody deleted it before; that entry names them
				audit(ctx, "recording.deleted", map[string]any{"recording_id": r.ID, "call_id": r.CallID, "started_at": r.StartedAt})
			}
		}
	}
	if len(expired) > 0 && audit != nil {
		shown := expired
		if len(shown) > 50 {
			shown = shown[:50]
		}
		audit(ctx, "recording.expired", map[string]any{"count": len(expired), "recording_ids": shown})
	}
	return len(ids), nil
}

// due reads the next recordings whose keep_until has passed or whose deletion
// failed, behind the first skip.
func (s *Service) due(ctx context.Context, now time.Time, skip int) ([]Row, error) {
	return s.rows(ctx, `(r.keep_until < ? OR r.delete_failed_at IS NOT NULL) AND r.state IN (?, ?) ORDER BY r.keep_until, r.id LIMIT ? OFFSET ?`,
		store.TimeValue(now), StateReady, StateFailed, batch, skip)
}

func (s *Service) rows(ctx context.Context, where string, args ...any) ([]Row, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT `+rowColumns+` FROM recordings r WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Row
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// RunArchive copies or moves the recordings older than the setting's days
// to the archive target. It returns how many it archived. One that cannot
// be archived stays for the next run and does not keep the others back.
// Why a run stopped is kept for Admin home (ReadArchiveFailure).
func (s *Service) RunArchive(ctx context.Context, audit Audit) (int, error) {
	n, err := s.runArchive(ctx, audit)
	if ctx.Err() != nil {
		return n, err
	}
	why := ""
	if err != nil {
		r := []rune(err.Error())
		why = string(r[:min(len(r), 500)])
	}
	have, _, gerr := s.o.Store.GetConfig(ctx, keyArchiveError)
	if gerr == nil && have != why {
		gerr = store.PutConfig(ctx, s.o.Store, keyArchiveError, why, s.o.Now())
	}
	return n, errors.Join(err, gerr)
}

// keyArchiveError is why the last run of the archive stopped, "" for one that
// went through.
const keyArchiveError = "recording.archive_last_error"

// ReadArchiveFailure answers why the last run of the archive stopped, and how
// many recordings wait for their copy; "" while the archive works or is off.
func ReadArchiveFailure(ctx context.Context, q store.Querier, now time.Time) (why string, waiting int, err error) {
	why, _, err = readConfig(ctx, q, keyArchiveError)
	if err != nil || why == "" {
		return "", 0, err
	}
	set, err := LoadSettings(ctx, q)
	if err != nil || set.ArchiveTargetID == "" || set.ArchiveAfterDays <= 0 {
		return "", 0, err
	}
	err = q.QueryRow(ctx, `SELECT COUNT(*) FROM recordings r WHERE `+archiveDueSQL,
		StateReady, LocationLocal, store.TimeValue(now.AddDate(0, 0, -set.ArchiveAfterDays))).Scan(&waiting)
	return why, waiting, err
}

// archiveDueSQL picks the recordings r the archive takes.
const archiveDueSQL = `r.state = ? AND r.location = ? AND r.started_at < ? AND r.delete_failed_at IS NULL`

func (s *Service) runArchive(ctx context.Context, audit Audit) (int, error) {
	set := s.settings()
	if err := s.lookAgain(ctx); err != nil {
		return 0, err
	}
	if set.ArchiveTargetID == "" || set.ArchiveAfterDays <= 0 {
		return 0, nil
	}
	cutoff := s.o.Now().AddDate(0, 0, -set.ArchiveAfterDays)
	targetID, _ := strconv.ParseInt(set.ArchiveTargetID, 10, 64)
	// Opened without a recording to copy too, so a target that is gone shows
	// before the first one needs it
	t, err := s.openArchive(ctx, set.ArchiveTargetID)
	if err != nil {
		return 0, err
	}
	defer t.Close()
	var ids []string
	var lost time.Duration // what the ones that failed took
	for stay := 0; len(ids) < batch && lost < retentionTime; {
		list, err := s.rows(ctx, archiveDueSQL+` ORDER BY r.started_at, r.id LIMIT ? OFFSET ?`,
			StateReady, LocationLocal, store.TimeValue(cutoff), batch-len(ids), stay)
		if err != nil {
			return len(ids), err
		}
		if len(list) == 0 {
			break
		}
		for _, r := range list {
			if lost >= retentionTime {
				break
			}
			began := time.Now()
			done, err := s.archive(ctx, t, r, targetID, set.ArchiveMode, audit)
			if err != nil {
				return len(ids), err
			}
			if !done {
				stay++
				lost += time.Since(began)
				continue
			}
			ids = append(ids, r.ID)
		}
	}
	if len(ids) > 0 && audit != nil {
		shown := ids
		if len(shown) > 50 {
			shown = shown[:50]
		}
		audit(ctx, "recording.archived", map[string]any{"count": len(ids), "mode": set.ArchiveMode, "target_id": set.ArchiveTargetID, "recording_ids": shown})
	}
	if len(ids) > 0 {
		s.CheckStorage(ctx)
	}
	return len(ids), nil
}

// lookAgain opens the folders of targets whose drive was away, also one the
// archive no longer writes to, so Admin home names it no longer than that.
func (s *Service) lookAgain(ctx context.Context) error {
	places, err := copies.AwayPlaces(ctx, s.o.Store)
	if err != nil {
		return err
	}
	for _, p := range places {
		if p.Feature != Dir {
			continue
		}
		if t, err := s.openArchive(ctx, idText(p.TargetID)); err == nil {
			t.Close()
		}
	}
	return nil
}

// archive copies or moves one recording to the target. The row names the
// copy before it is written, so a copy whose end nobody saw (the server
// stopped, the target answered too late) goes with its recording; location
// says that it is complete. A deletion of the recording stops the copy and
// waits for it (hold), so the row outlives the copy whenever the server
// stops. False without an error is a copy that did not work, or a recording
// that is being deleted.
func (s *Service) archive(ctx context.Context, t target.Target, r Row, targetID int64, mode string, audit Audit) (bool, error) {
	copying, stop := context.WithCancel(ctx)
	defer stop()
	release, ok := s.hold(r.ID, stop)
	defer release()
	if !ok {
		return false, nil
	}
	local := filepath.Join(s.o.MediaDir, filepath.Clean("/"+r.File))
	name := filepath.Base(r.File)
	if r.ArchiveName != "" && r.ArchiveTargetID != idText(targetID) {
		// What an earlier try may have left on another target
		if err := s.removeCopy(ctx, r); err != nil {
			s.log.Warn("could not archive a recording", "recording", r.ID, "err", err)
			return false, nil
		}
	}
	if there, err := s.update(ctx, `archive_target_id = ?, archive_name = ? WHERE id = ?`, targetID, name, r.ID); err != nil || !there {
		return false, err
	}
	if err := t.Put(copying, name, local); err != nil {
		s.log.Warn("could not archive a recording", "recording", r.ID, "err", err)
		if _, err := Get(ctx, s.o.Store, r.ID); errors.Is(err, ErrRecordingNotFound) {
			// The copy may be there all the same
			s.dropCopy(ctx, t, r.ID, name, targetID, audit)
		}
		return false, nil
	}
	loc := LocationBoth
	if mode == ArchiveMove {
		loc = LocationArchive
	}
	there, err := s.update(ctx, `location = ?, archived_at = ? WHERE id = ?`, loc, store.TimeValue(s.o.Now()), r.ID)
	if err != nil {
		return false, err
	}
	if !there {
		s.dropCopy(ctx, t, r.ID, name, targetID, audit)
		return false, nil
	}
	if loc == LocationArchive {
		if err := os.Remove(local); err != nil && !os.IsNotExist(err) {
			s.log.Warn("could not remove an archived recording from the server", "recording", r.ID, "err", err)
		}
	}
	return true, nil
}

// dropCopy removes the copy of a recording that was deleted while it was
// archived. No entry names a copy that stays, so the audit log does.
func (s *Service) dropCopy(ctx context.Context, t target.Target, id, name string, targetID int64, audit Audit) {
	err := t.Delete(ctx, name)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return
	}
	s.log.Error("a recording was deleted while it was archived, and its copy could not be removed from the target", "file", name, "err", err)
	if audit != nil {
		ctx := context.WithoutCancel(ctx)
		c, err := s.copyOf(ctx, Row{ArchiveTargetID: idText(targetID), ArchiveName: name})
		if err != nil {
			s.log.Error("could not read where the copy is", "file", name, "err", err)
		}
		audit(ctx, "recording.archive_copy_left", map[string]any{"recording_id": id, "target_id": c.TargetID, "target": c.Target, "place": c.Place, "file": c.File})
	}
}

// update changes a recording's row; false when it is gone.
func (s *Service) update(ctx context.Context, set string, args ...any) (bool, error) {
	res, err := s.o.Store.Exec(ctx, `UPDATE recordings SET `+set, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RunJobs runs retention and archive every hour until ctx ends.
func (s *Service) RunJobs(ctx context.Context, audit Audit) {
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if _, err := s.RunRetention(ctx, audit); err != nil && ctx.Err() == nil {
			s.log.Warn("recording retention", "err", err)
		}
		if _, err := s.RunArchive(ctx, audit); err != nil && ctx.Err() == nil {
			s.log.Warn("recording archive", "err", err)
		}
		t.Reset(time.Hour)
	}
}
