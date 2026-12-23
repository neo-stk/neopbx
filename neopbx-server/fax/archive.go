package fax

// The archive (docs/fax.md, Archive): once an hour the PDF of each fax
// received or sent goes to a backup target once it is old enough, as
// voicemail does (package copies). A fax somebody deletes takes its copy
// with it; one that goes for its age does too, unless the settings keep the
// copies. The job is its own, so a slow target never holds up the queue.

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

var archive = copies.Kind{
	Dir:   "fax",
	Names: regexp.MustCompile(`^fax-[0-9]{8}-[0-9]{6}-(in|out)-box[0-9]{1,19}-(sha[0-9a-f]{64}-(code[0-9a-f]{64}-)?)?[0-9a-f]{32}\.pdf$|^` + regexp.QuoteMeta(copies.OlderFile) + `$`),
	Table: "faxes", Removals: "fax_archive_removals", Size: "file_bytes", Config: "fax",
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
	openSQL   = copiedSQL + ` AND x.archived_at IS NULL`
	dueSQL    = openSQL + ` AND x.finished_at <= ?`
)

func (s Settings) archiveDue(now time.Time) any {
	return store.TimeValue(now.Add(-time.Duration(s.ArchiveAfterDays) * 24 * time.Hour))
}

// ReadArchiveStatus reads the archive's state. While the archive is off
// only the copies that are still to be removed count.
func ReadArchiveStatus(ctx context.Context, q store.Querier, now time.Time) (copies.Status, error) {
	set, err := LoadSettings(ctx, q)
	if err != nil {
		return copies.Status{}, err
	}
	if set.ArchiveTargetID == "" {
		return archive.ReadRemovals(ctx, q)
	}
	return archive.ReadStatus(ctx, q, openSQL, dueSQL, set.archiveDue(now))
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
// are due. The errors are noted for the settings page, the one of copying
// for Admin home too.
func (s *Service) RunArchive(ctx context.Context) (int, error) {
	if err := archive.Remove(ctx, s.o.DB, s.archive.Load(), s.now()); err != nil && ctx.Err() == nil {
		logging.Logf("fax", "WARN: removing copies of deleted faxes from the archive: %v", err)
	}
	if err := archive.NoteOlder(ctx, s.o.DB, s.archive.Load(), s.now(), func(file string) (string, error) { return s.document(file), nil }); err != nil && ctx.Err() == nil {
		logging.Logf("fax", "WARN: could not note which older copies of faxes are this server's; the next run tries again: %v", err)
	}
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil || set.ArchiveTargetID == "" {
		return 0, err
	}
	n, err := s.archiveFaxes(ctx, set)
	return n, archive.Note(ctx, s.o.DB, s.now(), err)
}

// archiveName is the name of a fax's copy: when it ended, its direction,
// its box's id, the hash of the document with the server's code
// (copies.Kind.Name) and its token, which is random, so a server restored from
// a backup never writes over a copy it does not know. It names neither the numbers nor the document.
func (s *Service) archiveName(ctx context.Context, f Fax) (string, error) {
	return archive.Name(ctx, s.archive.Load(), s.document(f.file), func(hash string) string { return copyNameOf(f, hash) })
}

func copyNameOf(f Fax, hash string) string {
	return "fax-" + f.FinishedAt.UTC().Format("20060102-150405") + "-" + f.Direction + "-box" + idText(f.BoxID) + "-" + hash + "-" + f.file + ".pdf"
}

func (s *Service) archiveFaxes(ctx context.Context, set Settings) (int, error) {
	id, ok := parseID(set.ArchiveTargetID)
	if !ok {
		return 0, ErrArchiveTarget
	}
	// Opened without a fax to copy too, so a target that is gone shows
	// before the first fax needs it
	t, err := archive.Open(ctx, s.o.DB, s.archive.Load(), id, s.now())
	if err != nil {
		return 0, err
	}
	defer t.Close()
	copied, boxes, n, tried := map[int64]int{}, []Fax{}, 0, 0
	var failed, missing error
	for after := int64(0); tried < copies.Batch; {
		list, err := s.dueFaxes(ctx, set, after)
		if err != nil {
			return n, err
		}
		if len(list) == 0 {
			break
		}
		for _, f := range list {
			after = f.ID
			if tried == copies.Batch {
				break
			}
			// Not a try: however many faxes lost their document, the others
			// get their copy
			if s.documentMissing(f.file) {
				missing = fmt.Errorf("the document of fax %d is missing on the server", f.ID)
				continue
			}
			tried++
			did := false
			name, err := s.archiveName(ctx, f)
			if err == nil {
				did, err = archive.Put(ctx, s.o.DB, t, id, f.ID, name, s.document(f.file), s.now())
			}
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
	}
	if failed == nil {
		failed = missing
	}
	for _, f := range boxes {
		if err := auditlog.Write(ctx, s.o.DB, systemActor, auditlog.Entry{Action: "fax.archived", TargetType: "fax_box", TargetID: idText(f.BoxID),
			DepartmentID: f.DepartmentID, Details: map[string]any{"box": f.BoxName, "count": copied[f.BoxID], "target_id": set.ArchiveTargetID}}); err != nil {
			return n, err
		}
	}
	return n, failed
}

// filesMarkedKey remembers in server_config that the folder of the
// documents has its marker (copies.Here).
const filesMarkedKey = "fax.files_marked"

// FilesAway reports whether the documents are not where the server keeps
// them, as on a drive that is not mounted.
func (s *Service) FilesAway(ctx context.Context) (bool, error) {
	here, err := s.filesHere(ctx, false)
	return !here && err == nil, err
}

func (s *Service) filesHere(ctx context.Context, mark bool) (bool, error) {
	if s.o.MediaDir == "" {
		return true, nil
	}
	return copies.Here(ctx, s.o.DB, filesMarkedKey, filepath.Join(s.o.MediaDir, Dir), mark, s.now(), func() ([]string, error) {
		tokens, err := folders(ctx, s.o.DB, `SELECT file FROM faxes WHERE file <> '' AND file_bytes > 0 AND status NOT IN ('receiving', 'connecting') ORDER BY id LIMIT ?`, copies.HereSample)
		var files []string
		for _, t := range tokens {
			if f := s.folder(t); f != "" && !s.waits(t) {
				files = append(files, filepath.Join(f, pdfName))
			}
		}
		return files, err
	})
}

// documentMissing reports a fax whose PDF is gone from the server.
func (s *Service) documentMissing(token string) bool {
	return s.folder(token) != "" && copies.Missing(s.document(token), filepath.Join(s.o.MediaDir, Dir))
}

func (s *Service) dueFaxes(ctx context.Context, set Settings, after int64) ([]Fax, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT `+faxColumns+` FROM faxes f JOIN fax_boxes b ON b.id = f.box_id WHERE f.id IN
		(SELECT x.id FROM faxes x WHERE `+dueSQL+` AND x.id > ?) ORDER BY f.id LIMIT ?`, set.archiveDue(s.now()), after, copies.Batch)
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
// does not answer costs no fax; else the copies go with their faxes. One
// whose document is missing never gets a copy to wait for.
func (s *Service) expire(ctx context.Context, set Settings, now time.Time, gap found.Gap, held bool) (int, error) {
	old := `x.created_at < ? AND x.status IN ('received', 'sent', 'failed', 'cancelled')`
	cut := store.TimeValue(now.Add(-time.Duration(set.RetentionDays) * 24 * time.Hour))
	if held {
		// What an admin took back in after a restore stays as long as the rest
		old += ` AND NOT (x.created_at > '` + httpx.ISOTime(gap.From) + `' AND x.created_at <= '` + httpx.ISOTime(gap.SeenAt) + `')`
	}
	keep := set.ArchiveTargetID != "" && set.ArchiveKeep
	ready := old
	if keep {
		ready += ` AND (x.archived_at IS NOT NULL OR NOT (` + copiedSQL + `))`
	}
	n := 0
	for {
		files, err := s.expireSome(ctx, keep, now, ready, cut)
		if err != nil {
			return n, err
		}
		s.RemoveFolders(files)
		if n += len(files); len(files) < expireBatch {
			break
		}
	}
	if !keep {
		return n, nil
	}
	old += ` AND x.archived_at IS NULL AND ` + copiedSQL
	for after := int64(0); ; {
		list, err := oldFaxes(ctx, s.o.DB, old+` AND x.id > ?`, "", cut, after)
		if err != nil || len(list) == 0 {
			return n, err
		}
		after = list[len(list)-1].id
		in, args := "", []any{cut}
		for _, f := range list {
			if s.documentMissing(f.file) {
				in, args = in+", ?", append(args, f.id)
			}
		}
		if in == "" {
			continue
		}
		files, err := s.expireSome(ctx, keep, now, old+` AND x.id IN (`+in[2:]+`)`, args...)
		if err != nil {
			return n, err
		}
		s.RemoveFolders(files)
		n += len(files)
	}
}

type oldFax struct {
	id   int64
	file string
}

func oldFaxes(ctx context.Context, q store.Querier, where, lock string, args ...any) ([]oldFax, error) {
	rows, err := q.Query(ctx, `SELECT x.id, x.file FROM faxes x WHERE `+where+` ORDER BY x.id LIMIT ?`+lock, append(args, expireBatch)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []oldFax
	for rows.Next() {
		var f oldFax
		if err := rows.Scan(&f.id, &f.file); err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// expireSome deletes up to expireBatch of the faxes x where picks and
// returns their files.
func (s *Service) expireSome(ctx context.Context, keep bool, now time.Time, where string, args ...any) ([]string, error) {
	var files []string
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		files = nil
		// Locked, so one somebody sends again meanwhile is not deleted
		list, err := oldFaxes(ctx, tx, where, tx.Pick("", " FOR UPDATE"), args...)
		if err != nil {
			return err
		}
		for _, f := range list {
			files = append(files, f.file)
			if keep {
				err = archive.Keep(ctx, tx, `x.id = ?`, f.id)
			} else {
				err = archive.Drop(ctx, tx, now, `x.id = ?`, f.id)
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM faxes WHERE id = ?`, f.id); err != nil {
				return err
			}
		}
		return nil
	})
	return files, err
}
