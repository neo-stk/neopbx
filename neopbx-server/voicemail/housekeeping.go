package voicemail

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// HousekeepingEvery is how often the housekeeping of voicemail runs.
const HousekeepingEvery = time.Hour

// quotaWarnedKey remembers in server_config that the admins were told the
// quota is nearly reached, so they are told once until it drops again.
const quotaWarnedKey = "voicemail.quota_warned"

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
	// Before the retention, so what goes for its age has its copy
	if res.Archived, err = s.RunArchive(ctx); err != nil {
		logging.Logf("voicemail", "WARN: the archive: %v", err)
	}
	var files []string
	if set.RetentionDays > 0 {
		// With the copies kept, a message waits for its copy: a target
		// that does not answer costs no message
		keep := set.ArchiveTargetID != "" && set.ArchiveKeep
		waits := ""
		if keep {
			waits = " AND m.archived_at IS NOT NULL"
		}
		cutoff := s.o.Now().Add(-time.Duration(set.RetentionDays) * 24 * time.Hour)
		for {
			var batch []Message
			rows, err := s.o.DB.Query(ctx, `SELECT `+messageColumns+` FROM voicemail_messages m WHERE m.received_at < ?`+waits+` ORDER BY m.id LIMIT 200`, store.TimeValue(cutoff))
			if err != nil {
				return res, err
			}
			for rows.Next() {
				m, err := scanMessage(rows)
				if err != nil {
					rows.Close()
					return res, err
				}
				batch = append(batch, m)
			}
			rows.Close()
			if len(batch) == 0 {
				break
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
						remove = deleteRow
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
			files = append(files, batchFiles...)
			if err != nil {
				return res, err
			}
			for _, m := range batch {
				s.PublishMessageDeleted(ctx, m.BoxID, m.ID)
			}
			res.Expired += len(batch)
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
	if err := archive.Remove(ctx, s.o.DB, s.archiveTargets()); err != nil && ctx.Err() == nil {
		logging.Logf("voicemail", "WARN: removing copies of deleted messages from the archive: %v", err)
	}
	if res.Strays, err = s.removeStrays(ctx); err != nil {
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

// removeStrays removes message files and greeting folders no row names
// and that are older than an hour, so a save that runs now is left alone.
func (s *Service) removeStrays(ctx context.Context) (int, error) {
	keep := map[string]bool{}
	for _, q := range []string{`SELECT file FROM voicemail_messages`, `SELECT folder FROM voicemail_greetings`} {
		rows, err := s.o.DB.Query(ctx, q)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var f string
			if err := rows.Scan(&f); err != nil {
				rows.Close()
				return 0, err
			}
			keep[f] = true
		}
		rows.Close()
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
	err := check(filepath.Join(root, "greetings"), true)
	return n, err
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
