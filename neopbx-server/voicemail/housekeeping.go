package voicemail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// HousekeepingEvery is how often the housekeeping of voicemail runs.
const HousekeepingEvery = time.Hour

// quotaWarnedKey remembers in server_config that the admins were told the
// quota is nearly reached, so they are told once until it drops again.
const quotaWarnedKey = "voicemail.quota_warned"

// filesMarkedKey remembers in server_config that the folder of the
// recordings has its marker (copies.Here).
const filesMarkedKey = "voicemail.files_marked"

// QuotaWarner tells the admins that voicemail uses percent of its quota.
type QuotaWarner func(ctx context.Context, q store.Querier, usedBytes, quotaBytes int64) error

// HousekeepingResult says what one run did.
type HousekeepingResult struct {
	// Expired is the number of messages deleted for their age, Orphans
	// the abandoned extension boxes removed, Strays the files no
	// row names.
	Expired, Orphans, Strays int
	// Archived is the number of messages copied to the archive.
	Archived int
	// Warned is set when the quota warning went out.
	Warned bool
}

// Housekeeping deletes messages older than the retention, abandoned
// extension boxes with their files, and files no row names (left by a
// crash between writing a file and its row); and warns the admins once
// when voicemail reaches the warning share of its quota.
func (s *Service) Housekeeping(ctx context.Context, warn QuotaWarner) (HousekeepingResult, error) {
	var res HousekeepingResult
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil {
		return res, err
	}
	if err := s.renameMoved(ctx); err != nil && ctx.Err() == nil {
		logging.Logf("voicemail", "WARN: the copies of messages that were moved: %v", err)
	}
	// Before the retention, so what goes for its age has its copy
	if res.Archived, err = s.RunArchive(ctx); err != nil {
		logging.Logf("voicemail", "WARN: the archive: %v", err)
	}
	// Nothing goes for its age while the drive with the recordings is away
	here, err := s.filesHere(ctx, true)
	if err != nil {
		logging.Logf("voicemail", "WARN: looking for the recordings: %v", err)
	} else if !here {
		logging.Logf("voicemail", "WARN: the folder %s does not hold the recordings the server expects, is its drive away? No message is deleted for its age", filepath.Join(s.o.MediaDir, MessagesFolder))
	}
	// After a restore files without an entry stay for a while, and what is
	// from the time the database lost does not go for its age (#2801)
	gap, held, err := found.Held(ctx, s.o.DB, s.o.Now())
	if err != nil {
		return res, err
	}
	var files []string
	if here && set.RetentionDays > 0 {
		// With the copies kept, a message waits for its copy: a target
		// that does not answer costs no message
		keep := set.ArchiveTargetID != "" && set.ArchiveKeep
		waits := ""
		if keep {
			waits = " AND m.archived_at IS NOT NULL"
		}
		pick := func(m Message) bool { return !held || !gap.Lost(m.ReceivedAt.Time) }
		cutoff := store.TimeValue(s.o.Now().Add(-time.Duration(set.RetentionDays) * 24 * time.Hour))
		if err := s.expire(ctx, set, keep, waits, cutoff, pick, &files, &res); err != nil {
			return res, err
		}
		if keep {
			// One whose recording is missing never gets a copy to wait for
			if err := s.expire(ctx, set, keep, " AND m.archived_at IS NULL", cutoff, func(m Message) bool { return pick(m) && s.audioMissing(m) }, &files, &res); err != nil {
				return res, err
			}
		}
	}
	orphans, err := orphanBoxes(ctx, s.o.DB)
	if err != nil {
		return res, err
	}
	for _, id := range orphans {
		var deleted Box
		err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			b, err := GetBox(ctx, tx, id)
			if err != nil {
				return err
			}
			f, _, err := deleteBox(ctx, tx, id)
			if err != nil {
				return err
			}
			deleted = b
			files = append(files, f...)
			return s.writeAudit(ctx, tx, "voicemail.box_deleted", b, map[string]any{"reason": "orphaned"})
		})
		if err != nil && !errors.Is(err, ErrBoxNotFound) {
			return res, err
		}
		if deleted.ID != 0 {
			s.PublishBoxDeleted(deleted)
		}
		res.Orphans++
	}
	for _, f := range files {
		s.removeFile(f)
	}
	if err := archive.Remove(ctx, s.o.DB, s.archiveTargets(), s.o.Now()); err != nil && ctx.Err() == nil {
		logging.Logf("voicemail", "WARN: removing copies of deleted messages from the archive: %v", err)
	}
	if !held {
		if err := errors.Join(s.cleanWaiting(ctx), s.cleanGreetings(ctx)); err != nil {
			logging.Logf("voicemail", "WARN: looking through the messages that wait for their drive: %v", err)
		}
	}
	if !here || held {
		// A file without a row may be one of the drive's, or from after the
		// backup that was restored
	} else if res.Strays, err = s.removeStrays(ctx); err != nil {
		logging.Logf("voicemail", "WARN: looking for stray files: %v", err)
	}
	if res.Warned, err = s.checkQuota(ctx, set, warn); err != nil {
		logging.Logf("voicemail", "WARN: the quota warning: %v", err)
	}
	if res.Expired+res.Orphans > 0 {
		s.Changed()
	}
	return res, nil
}

// FilesAway reports whether the recordings are not where the server keeps
// them, as on a drive that is not mounted.
func (s *Service) FilesAway(ctx context.Context) (bool, error) {
	here, err := s.filesHere(ctx, false)
	return !here && err == nil, err
}

func (s *Service) filesHere(ctx context.Context, mark bool) (bool, error) {
	return copies.Here(ctx, s.o.DB, filesMarkedKey, filepath.Join(s.o.MediaDir, MessagesFolder), mark, s.o.Now(), func() ([]string, error) {
		rows, err := s.o.DB.Query(ctx, `SELECT file FROM voicemail_messages WHERE file <> '' AND file NOT LIKE ? ORDER BY id LIMIT ?`, WaitingDir+"/%", copies.HereSample)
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
			if p, err := s.mediaPath(f); err == nil {
				files = append(files, p)
			}
		}
		return files, rows.Err()
	})
}

// expire deletes the messages cond picks that came before cutoff, and of
// those only the ones pick takes, when it is set. Their files are added to
// files.
func (s *Service) expire(ctx context.Context, set Settings, keep bool, cond string, cutoff any, pick func(Message) bool, files *[]string, res *HousekeepingResult) error {
	for after := int64(0); ; {
		batch, err := s.expired(ctx, cond, cutoff, after)
		if err != nil || len(batch) == 0 {
			return err
		}
		after = batch[len(batch)-1].ID
		if pick != nil {
			batch = slices.DeleteFunc(batch, func(m Message) bool { return !pick(m) })
		}
		if len(batch) == 0 {
			continue
		}
		var batchFiles []string
		err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			batchFiles = nil
			// One audit entry per box and batch says how many of its
			// messages went for their age (#486).
			expired := map[int64]int{}
			var boxes []int64
			for _, m := range batch {
				remove := deleteMessage
				if keep {
					remove = deleteKeeping
				}
				f, err := remove(ctx, tx, m.ID)
				if errors.Is(err, ErrMessageNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				batchFiles = append(batchFiles, f)
				if expired[m.BoxID] == 0 {
					boxes = append(boxes, m.BoxID)
				}
				expired[m.BoxID]++
			}
			for _, id := range boxes {
				b, err := GetBox(ctx, tx, id)
				if err != nil {
					return err
				}
				if err := s.writeAudit(ctx, tx, "voicemail.messages_expired", b,
					map[string]any{"count": expired[id], "retention_days": set.RetentionDays}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		*files = append(*files, batchFiles...)
		for _, m := range batch {
			s.PublishMessageDeleted(ctx, m.BoxID, m.ID)
		}
		res.Expired += len(batch)
	}
}

func (s *Service) expired(ctx context.Context, cond string, cutoff any, after int64) ([]Message, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT `+messageColumns+` FROM voicemail_messages m WHERE m.received_at < ? AND m.id > ?`+cond+` ORDER BY m.id LIMIT 200`, cutoff, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var batch []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		batch = append(batch, m)
	}
	return batch, rows.Err()
}

// namedFiles are the message files and greeting folders the rows name.
func (s *Service) namedFiles(ctx context.Context) (map[string]bool, error) {
	names := map[string]bool{}
	for _, q := range []string{`SELECT file FROM voicemail_messages`, `SELECT folder FROM voicemail_greetings`} {
		rows, err := s.o.DB.Query(ctx, q)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var f string
			if err := rows.Scan(&f); err != nil {
				rows.Close()
				return nil, err
			}
			names[f] = true
		}
		rows.Close()
		// A list that was cut off would name too few
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// removeStrays removes message files and greeting folders no row names
// and that are older than an hour, so a save that runs now is left alone.
func (s *Service) removeStrays(ctx context.Context) (int, error) {
	keep, err := s.namedFiles(ctx)
	if err != nil {
		return 0, err
	}
	root := filepath.Join(s.o.MediaDir, Folder)
	old := s.o.Now().Add(-time.Hour)
	n := 0
	check := func(dir string, folders bool) error {
		return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if path == dir {
				return nil
			}
			rel, err := filepath.Rel(s.o.MediaDir, path)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if folders != d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil || info.ModTime().After(old) || keep[rel] {
				if folders {
					return filepath.SkipDir
				}
				return nil
			}
			if !folders && !strings.HasSuffix(rel, ".wav") {
				return nil
			}
			if err := os.RemoveAll(path); err == nil {
				n++
			}
			if folders {
				return filepath.SkipDir
			}
			return nil
		})
	}
	if err := check(filepath.Join(root, "messages"), false); err != nil {
		return n, err
	}
	return n, check(filepath.Join(root, "greetings"), true)
}

// checkQuota warns once when voicemail crosses the warning share of its
// quota, and forgets the warning when it drops below it again.
func (s *Service) checkQuota(ctx context.Context, set Settings, warn QuotaWarner) (bool, error) {
	if set.QuotaBytes <= 0 {
		return false, nil
	}
	used, _, err := usage(ctx, s.o.DB)
	if err != nil {
		return false, err
	}
	_, warned, err := s.o.DB.GetConfig(ctx, quotaWarnedKey)
	if err != nil {
		return false, err
	}
	over := used*100 >= set.QuotaBytes*int64(set.WarnPercent)
	switch {
	case over && !warned && warn != nil:
		err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			if err := warn(ctx, tx, used, set.QuotaBytes); err != nil {
				return err
			}
			return store.PutConfig(ctx, tx, quotaWarnedKey, "1", s.o.Now())
		})
		if err != nil {
			return false, err
		}
		s.wakeMail()
		return true, nil
	case !over && warned:
		return false, s.o.DB.DeleteConfig(ctx, quotaWarnedKey)
	}
	return false, nil
}

// Usage is how much voicemail the server holds.
type Usage struct {
	SizeBytes   int64 `json:"size_bytes"`
	Messages    int   `json:"messages"`
	QuotaBytes  int64 `json:"quota_bytes"`
	UsedPercent int   `json:"used_percent"`
}

// ReadUsage reads the usage and the quota.
func ReadUsage(ctx context.Context, q store.Querier) (Usage, error) {
	set, err := LoadSettings(ctx, q)
	if err != nil {
		return Usage{}, err
	}
	bytes, n, err := usage(ctx, q)
	if err != nil {
		return Usage{}, err
	}
	u := Usage{SizeBytes: bytes, Messages: n, QuotaBytes: set.QuotaBytes}
	if set.QuotaBytes > 0 {
		u.UsedPercent = int(bytes * 100 / set.QuotaBytes)
	}
	return u, nil
}

// MessagesRevision names the messages a box has, and counts them. It changes
// when one comes in or goes, also when their number stays the same.
func MessagesRevision(ctx context.Context, q store.Querier, box int64) (string, int, error) {
	rows, err := q.Query(ctx, `SELECT id FROM voicemail_messages WHERE box_id = ? ORDER BY id`, box)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	sum, n := sha256.New(), 0
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return "", 0, err
		}
		fmt.Fprintln(sum, id)
		n++
	}
	return hex.EncodeToString(sum.Sum(nil)[:16]), n, rows.Err()
}

// DeleteBox removes a shared box in the transaction and returns its files
// for RemoveFiles after the commit.
func DeleteBox(ctx context.Context, tx *store.Tx, b Box) ([]string, error) {
	if b.Kind != BoxShared {
		return nil, ErrPersonalBoxDelete
	}
	files, _, err := deleteBox(ctx, tx, b.ID)
	return files, err
}

// SetPIN checks a new PIN against the rules and stores its hash in the
// transaction. The PIN goes nowhere else.
func (s *Service) SetPIN(ctx context.Context, tx *store.Tx, b Box, pin string) error {
	set, err := LoadSettings(ctx, tx)
	if err != nil {
		return err
	}
	if err := CheckPIN(pin, set.PINMinLength, b.Number); err != nil {
		return err
	}
	hash, err := s.pins.Hash(pin)
	if err != nil {
		return err
	}
	return setPIN(ctx, tx, b.ID, hash, s.o.Now())
}
