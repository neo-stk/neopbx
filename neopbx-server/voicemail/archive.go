package voicemail

// The archive (docs/voicemail.md, Archive): the housekeeping copies each
// message to a backup target once it is old enough (package copies). A
// message somebody deletes takes its copy with it; one that goes for its
// age does too, unless the settings keep the copies.

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

var archive = copies.Kind{
	Dir:   "voicemail",
	Names: regexp.MustCompile(`^voicemail-[0-9]{8}-[0-9]{6}-[0-9]{0,16}-(box[0-9]{1,19}-)?(sha[0-9a-f]{64}-(code[0-9a-f]{64}-)?)?[0-9a-f]{8,64}\.wav$|^` + regexp.QuoteMeta(copies.OlderFile) + `$`),
	Table: "voicemail_messages", Removals: "voicemail_archive_removals", Size: "size_bytes", Config: "voicemail",
}

// TargetUseCode refuses deleting the backup target the archive writes to.
const TargetUseCode = "backup_target_used_by_voicemail_archive"

func init() {
	backup.RegisterTargetUser(backup.TargetUser{Code: TargetUseCode, Uses: func(ctx context.Context, q store.Querier, id int64) (bool, error) {
		set, err := LoadSettings(ctx, q)
		return err == nil && set.ArchiveTargetID == idText(id), err
	}})
}

// SetArchive gives the service the backup part's targets.
func (s *Service) SetArchive(a copies.Targets) {
	s.mu.Lock()
	s.archive = &a
	s.mu.Unlock()
}

func (s *Service) archiveTargets() *copies.Targets {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.archive
}

// openSQL picks the messages x that have no copy, dueSQL those of them whose
// time it is.
const (
	openSQL = `x.archived_at IS NULL`
	dueSQL  = openSQL + ` AND x.received_at <= ?`
)

func (set Settings) archiveDue(now time.Time) any {
	return store.TimeValue(now.Add(-time.Duration(set.ArchiveAfterDays) * 24 * time.Hour))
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

// archiveName is the name of a message's copy: when it came, the mailbox's
// number for people and its id, which says whose it is after a restore
// (Found), the hash of its file with the server's code (copies.Kind.Name) and
// the file's name, which is random, so a server restored from a backup never
// writes over a copy it does not know. It names no caller.
func (s *Service) archiveName(ctx context.Context, m Message, number, local string) (string, error) {
	return archive.Name(ctx, s.archiveTargets(), local, func(hash string) string {
		return "voicemail-" + m.ReceivedAt.UTC().Format("20060102-150405") + "-" + number + "-box" + idText(m.BoxID) + "-" + hash + "-" + path.Base(m.file)
	})
}

// RunArchive copies the messages that are due to the target. One that
// cannot be copied does not keep the others back. The error it returns is
// noted for the settings page and Admin home.
func (s *Service) RunArchive(ctx context.Context) (int, error) {
	if err := archive.NoteOlder(ctx, s.o.DB, s.archiveTargets(), s.o.Now(), s.mediaPath); err != nil && ctx.Err() == nil {
		logging.Logf("voicemail", "WARN: could not note which older copies of messages are this server's; the next run tries again: %v", err)
	}
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil || set.ArchiveTargetID == "" {
		return 0, err
	}
	n, err := s.archiveMessages(ctx, set)
	return n, archive.Note(ctx, s.o.DB, s.o.Now(), err)
}

func (s *Service) archiveMessages(ctx context.Context, set Settings) (int, error) {
	id, ok := parseID(set.ArchiveTargetID)
	if !ok {
		return 0, ErrArchiveTarget
	}
	// Opened without a message to copy too, so a target that is gone shows
	// before the first message needs it
	t, err := archive.Open(ctx, s.o.DB, s.archiveTargets(), id, s.o.Now())
	if err != nil {
		return 0, err
	}
	defer t.Close()
	copied, boxes, numbers := map[int64]int{}, []int64{}, map[int64]Box{}
	n, tried := 0, 0
	var failed, missing error
	for after := int64(0); tried < copies.Batch; {
		list, err := s.dueMessages(ctx, set, after)
		if err != nil {
			return n, err
		}
		if len(list) == 0 {
			break
		}
		for _, m := range list {
			after = m.ID
			if tried == copies.Batch {
				break
			}
			// Not a try: however many messages lost their recording, the
			// others get their copy
			if s.audioMissing(m) {
				missing = fmt.Errorf("the recording of message %d is missing on the server", m.ID)
				continue
			}
			b, known := numbers[m.BoxID]
			if !known {
				if b, err = GetBox(ctx, s.o.DB, m.BoxID); err != nil {
					continue // deleted a moment ago
				}
				numbers[m.BoxID] = b
				boxes = append(boxes, m.BoxID)
			}
			tried++
			local, err := s.mediaPath(m.file)
			did, name := false, ""
			if err == nil {
				name, err = s.archiveName(ctx, m, b.Number, local)
			}
			if err == nil {
				did, err = archive.Put(ctx, s.o.DB, t, id, m.ID, name, local, s.o.Now())
			}
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			if err != nil {
				failed = err
				continue
			}
			if did {
				copied[m.BoxID]++
				n++
			}
		}
	}
	if failed == nil {
		failed = missing
	}
	for _, box := range boxes {
		if copied[box] == 0 {
			continue
		}
		if err := s.writeAudit(ctx, s.o.DB, "voicemail.messages_archived", numbers[box],
			map[string]any{"count": copied[box], "target_id": set.ArchiveTargetID}); err != nil {
			return n, err
		}
	}
	return n, failed
}

func (s *Service) dueMessages(ctx context.Context, set Settings, after int64) ([]Message, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT `+messageColumns+` FROM voicemail_messages m WHERE m.id IN
		(SELECT x.id FROM voicemail_messages x WHERE `+dueSQL+` AND x.id > ?) ORDER BY m.id LIMIT ?`, set.archiveDue(s.o.Now()), after, copies.Batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// audioMissing reports a message whose recording is gone. It is not while
// the whole folder is, such as a drive that is not mounted: its messages
// come back.
func (s *Service) audioMissing(m Message) bool {
	local, err := s.mediaPath(m.file)
	return err == nil && copies.Missing(local, filepath.Join(s.o.MediaDir, Folder, "messages"))
}

// dropCopies notes the copies of the messages x that cond picks for
// removal, in the transaction that deletes the messages.
func dropCopies(ctx context.Context, q store.Querier, cond string, args ...any) error {
	return archive.Drop(ctx, q, time.Now(), cond, args...)
}
