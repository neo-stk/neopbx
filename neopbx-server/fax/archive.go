package fax

// The archive (docs/fax.md, Archive): once an hour the PDF of each fax
// received or sent goes to a backup target once it is old enough, as
// voicemail does (package copies). A fax somebody deletes takes its copy
// with it; one that goes for its age does too, unless the settings keep the
// copies. The job is its own, so a slow target never holds up the queue.

import (
	"context"
	"path/filepath"
	"regexp"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

var archive = copies.Kind{
	Dir:   "fax",
	Names: regexp.MustCompile(`^fax-[0-9]{8}-[0-9]{6}-(in|out)-box[0-9]{1,19}-[0-9a-f]{32}\.pdf$`),
	Table: "faxes", Removals: "fax_archive_removals", Config: "fax",
}

// ArchiveEvery is how often the archive runs.
const ArchiveEvery = time.Hour

// TargetUseCode refuses deleting the backup target the archive writes to.
const TargetUseCode = "backup_target_used_by_fax_archive"

func init() {
	backup.RegisterTargetUser(backup.TargetUser{Code: TargetUseCode, Uses: func(ctx context.Context, q store.Querier, id int64) (bool, error) {
		set, err := LoadSettings(ctx, q)
		return err == nil && set.ArchiveTargetID == idText(id), err
	}})
}

// SetArchive gives the service the backup part's targets.
func (s *Service) SetArchive(a copies.Targets) { s.archive.Store(&a) }

// Of the faxes x, copiedSQL are those the archive copies: with a document
// and an end nobody changes any more. A fax that failed was never
// delivered, and its sender may still send it again.
const (
	copiedSQL = `x.status IN ('received', 'sent') AND x.file_bytes > 0`
	dueSQL    = copiedSQL + ` AND x.archived_at IS NULL AND x.finished_at <= ?`
)

func (s Settings) archiveDue(now time.Time) any {
	return store.TimeValue(now.Add(-time.Duration(s.ArchiveAfterDays) * 24 * time.Hour))
}

// ReadArchiveStatus reads the archive's state; the zero one while it is off.
func ReadArchiveStatus(ctx context.Context, q store.Querier, now time.Time) (copies.Status, error) {
	set, err := LoadSettings(ctx, q)
	if err != nil || set.ArchiveTargetID == "" {
		return copies.Status{}, err
	}
	return archive.ReadStatus(ctx, q, dueSQL, set.archiveDue(now))
}

// RunArchiveJob runs the archive once an hour until ctx ends.
func (s *Service) RunArchiveJob(ctx context.Context) {
	t := time.NewTicker(ArchiveEvery)
	defer t.Stop()
	for {
		if _, err := s.RunArchive(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("fax", "WARN: the archive: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunArchive removes the copies of deleted faxes and copies the faxes that
// are due. The error of copying is noted for the settings page and Admin
// home.
func (s *Service) RunArchive(ctx context.Context) (int, error) {
	if err := archive.Remove(ctx, s.o.DB, s.archive.Load()); err != nil && ctx.Err() == nil {
		logging.Logf("fax", "WARN: removing copies of deleted faxes from the archive: %v", err)
	}
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil || set.ArchiveTargetID == "" {
		return 0, err
	}
	n, err := s.archiveFaxes(ctx, set)
	return n, archive.Note(ctx, s.o.DB, s.now(), err)
}

// archiveName is the name of a fax's copy: when it ended, its direction,
// its box's id and its token, which is random, so a server restored from a
// backup never writes over a copy it does not know. It names neither the
// numbers nor the document.
func archiveName(f Fax) string {
	return "fax-" + f.FinishedAt.UTC().Format("20060102-150405") + "-" + f.Direction + "-box" + idText(f.BoxID) + "-" + f.file + ".pdf"
}

func (s *Service) archiveFaxes(ctx context.Context, set Settings) (int, error) {
	id, ok := parseID(set.ArchiveTargetID)
	if !ok {
		return 0, ErrArchiveTarget
	}
	list, err := s.dueFaxes(ctx, set)
	if err != nil {
		return 0, err
	}
	// Opened without a fax to copy too, so a target that is gone shows
	// before the first fax needs it
	t, err := archive.Open(ctx, s.archive.Load(), id)
	if err != nil {
		return 0, err
	}
	defer t.Close()
	copied, boxes, n := map[int64]int{}, []Fax{}, 0
	var failed error
	for _, f := range list {
		did, err := archive.Put(ctx, s.o.DB, t, id, f.ID, archiveName(f), filepath.Join(s.folder(f.file), pdfName), s.now())
		if ctx.Err() != nil {
			return n, ctx.Err()
		}
		if err != nil {
			failed = err
			continue
		}
		if did {
			if copied[f.BoxID] == 0 {
				boxes = append(boxes, f)
			}
			copied[f.BoxID]++
			n++
		}
	}
	for _, f := range boxes {
		if err := auditlog.Write(ctx, s.o.DB, systemActor, auditlog.Entry{Action: "fax.archived", TargetType: "fax_box", TargetID: idText(f.BoxID),
			DepartmentID: f.DepartmentID, Details: map[string]any{"box": f.BoxName, "count": copied[f.BoxID], "target_id": set.ArchiveTargetID}}); err != nil {
			return n, err
		}
	}
	return n, failed
}

func (s *Service) dueFaxes(ctx context.Context, set Settings) ([]Fax, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT `+faxColumns+` FROM faxes f JOIN fax_boxes b ON b.id = f.box_id WHERE f.id IN
		(SELECT x.id FROM faxes x WHERE `+dueSQL+`) ORDER BY f.id LIMIT ?`, set.archiveDue(s.now()), copies.Batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Fax
	for rows.Next() {
		f, err := scanFax(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// expireBatch is the most faxes one transaction of expire deletes, so
// SQLite's single writer is free again soon.
const expireBatch = 200

// expire deletes the faxes older than the retention with their files. With
// the copies kept, a fax that gets a copy waits for it, so a target that
// does not answer costs no fax; else the copies go with their faxes.
func (s *Service) expire(ctx context.Context, set Settings, now time.Time) (int, error) {
	n := 0
	for {
		files, err := s.expireSome(ctx, set, now)
		if err != nil {
			return n, err
		}
		s.RemoveFolders(files)
		if n += len(files); len(files) < expireBatch {
			return n, nil
		}
	}
}

func (s *Service) expireSome(ctx context.Context, set Settings, now time.Time) ([]string, error) {
	old := `x.created_at < ? AND x.status IN ('received', 'sent', 'failed', 'cancelled')`
	cut := store.TimeValue(now.Add(-time.Duration(set.RetentionDays) * 24 * time.Hour))
	keep := set.ArchiveTargetID != "" && set.ArchiveKeep
	if keep {
		old += ` AND (x.archived_at IS NOT NULL OR NOT (` + copiedSQL + `))`
	}
	var files []string
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		// Locked, so one somebody sends again meanwhile is not deleted
		rows, err := tx.Query(ctx, `SELECT x.id, x.file FROM faxes x WHERE `+old+` ORDER BY x.id LIMIT ?`+tx.Pick("", " FOR UPDATE"), cut, expireBatch)
		if err != nil {
			return err
		}
		defer rows.Close()
		var ids []int64
		files = nil
		for rows.Next() {
			var id int64
			var file string
			if err := rows.Scan(&id, &file); err != nil {
				return err
			}
			ids, files = append(ids, id), append(files, file)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for _, id := range ids {
			if !keep {
				if err := archive.Drop(ctx, tx, now, `x.id = ?`, id); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM faxes WHERE id = ?`, id); err != nil {
				return err
			}
		}
		return nil
	})
	return files, err
}
