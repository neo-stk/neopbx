package recording

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Audit writes one audit entry of the system for a job's work: the
// action and its details. The routes give the service the audit log.
type Audit func(ctx context.Context, action string, details map[string]any)

// batch is how many recordings one run of a job handles; a variable for
// the tests.
var batch = 200

// retentionTime is how long one run deletes: a target that does not
// answer may take a timeout for each recording.
const retentionTime = 10 * time.Minute

// RunRetention deletes the recordings whose keep_until has passed: their
// files on the server and in the archive, and their rows. It returns how
// many went. One whose copy in the archive cannot be removed stays for the
// next run and does not keep the others back.
func (s *Service) RunRetention(ctx context.Context, audit Audit) (int, error) {
	work, cancel := context.WithTimeout(ctx, retentionTime)
	defer cancel()
	now := s.o.Now()
	var ids []string
	down := map[string]bool{} // targets that did not open in this run
	for stay := 0; len(ids) < batch && work.Err() == nil; {
		list, err := s.expired(ctx, now, stay)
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
			if r.ArchiveName != "" && down[r.ArchiveTargetID] {
				stay++
				continue
			}
			if err := s.Remove(work, r); err != nil {
				stay++
				down[r.ArchiveTargetID] = down[r.ArchiveTargetID] || errors.Is(err, errTargetDown)
				s.log.Warn("could not delete an expired recording", "recording", r.ID, "err", err)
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
		audit(ctx, "recording.expired", map[string]any{"count": len(ids), "recording_ids": shown})
	}
	return len(ids), nil
}

// expired reads the next recordings whose keep_until has passed, behind the
// first skip.
func (s *Service) expired(ctx context.Context, now time.Time, skip int) ([]Row, error) {
	return s.rows(ctx, `r.keep_until IS NOT NULL AND r.keep_until < ? AND r.state IN (?, ?) ORDER BY r.keep_until, r.id LIMIT ? OFFSET ?`,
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
// to the archive target. It returns how many it archived.
func (s *Service) RunArchive(ctx context.Context, audit Audit) (int, error) {
	set := s.settings()
	if set.ArchiveTargetID == "" || set.ArchiveAfterDays <= 0 {
		return 0, nil
	}
	cutoff := s.o.Now().AddDate(0, 0, -set.ArchiveAfterDays)
	list, err := s.rows(ctx, `r.state = ? AND r.location = ? AND r.started_at < ? ORDER BY r.started_at LIMIT ?`,
		StateReady, LocationLocal, store.TimeValue(cutoff), batch)
	if err != nil {
		return 0, err
	}
	if len(list) == 0 {
		return 0, nil
	}
	t, err := s.openArchive(ctx, set.ArchiveTargetID)
	if err != nil {
		return 0, err
	}
	defer t.Close()
	targetID, _ := strconv.ParseInt(set.ArchiveTargetID, 10, 64)
	var ids []string
	for _, r := range list {
		done, err := s.archive(ctx, t, r, targetID, set.ArchiveMode)
		if err != nil {
			return len(ids), err
		}
		if !done {
			continue
		}
		ids = append(ids, r.ID)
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

// archive copies or moves one recording to the target. The row names the
// copy before it is written, so a copy whose end nobody saw (the server
// stopped, the target answered too late) goes with its recording; location
// says that it is complete. False without an error is a copy that did not
// work, or a recording deleted meanwhile, whose copy goes again.
func (s *Service) archive(ctx context.Context, t target.Target, r Row, targetID int64, mode string) (bool, error) {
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
	if err := t.Put(ctx, name, local); err != nil {
		s.log.Warn("could not archive a recording", "recording", r.ID, "err", err)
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
		if err := t.Delete(ctx, name); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Error("a recording was deleted while it was archived, and its copy could not be removed from the target", "file", name, "err", err)
		}
		return false, nil
	}
	if loc == LocationArchive {
		if err := os.Remove(local); err != nil && !os.IsNotExist(err) {
			s.log.Warn("could not remove an archived recording from the server", "recording", r.ID, "err", err)
		}
	}
	return true, nil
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
