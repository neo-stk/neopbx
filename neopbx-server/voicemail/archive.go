package voicemail

// The archive (docs/voicemail.md, Archive): the housekeeping copies each
// message to a backup target once it is old enough, into
// voicemail/<server id>/ next to the backups. The message stays on the
// server: a copy that fails is tried again an hour later and costs nothing.
// A message somebody deletes takes its copy with it; one that goes for its
// age does too, unless the settings keep the copies.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// ArchiveDir is the archive's folder on the target; each server writes into
// a folder of its id below it, so servers that share a target keep apart.
const ArchiveDir = "voicemail"

// archiveBatch is the most messages one run copies; the next run goes on.
const archiveBatch = 500

var archiveNames = regexp.MustCompile(`^voicemail-[0-9]{8}-[0-9]{6}-[0-9]{0,16}-[0-9a-f]{8,64}\.wav$`)

// TargetUseCode refuses deleting the backup target the archive writes to.
const TargetUseCode = "backup_target_used_by_voicemail_archive"

func init() {
	backup.RegisterTargetUser(backup.TargetUser{Code: TargetUseCode, Uses: func(ctx context.Context, q store.Querier, id int64) (bool, error) {
		set, err := LoadSettings(ctx, q)
		return err == nil && set.ArchiveTargetID == idText(id), err
	}})
}

// Archive is what the archive needs of the backup part.
type Archive struct {
	// Target reads the settings of a backup target; an error for one that
	// is gone, off or whose secrets do not open.
	Target        func(ctx context.Context, id int64) (target.Settings, error)
	TargetOptions target.Options
	// ServerID names the server's folder on the target.
	ServerID func(ctx context.Context) (string, error)
}

// SetArchive gives the service the backup part's targets.
func (s *Service) SetArchive(a Archive) {
	s.mu.Lock()
	s.archive = &a
	s.mu.Unlock()
}

// The archive's state in server_config.
const (
	keyArchiveRunAt = "voicemail.archive_last_run_at"
	keyArchiveError = "voicemail.archive_last_error"
)

// ArchiveStatus says how the last run of the archive went.
type ArchiveStatus struct {
	LastRunAt *httpx.Time `json:"last_run_at"`
	// Failed: the last run stopped with an error, LastError.
	Failed    bool   `json:"failed"`
	LastError string `json:"last_error"`
	// Waiting are the messages that are due and have no copy yet.
	Waiting int `json:"waiting"`
}

// dueSQL picks the messages the archive takes that have no copy.
const dueSQL = ` FROM voicemail_messages m WHERE m.archived_at IS NULL AND m.received_at <= ?`

func (set Settings) archiveDue(now time.Time) any {
	return store.TimeValue(now.Add(-time.Duration(set.ArchiveAfterDays) * 24 * time.Hour))
}

// ReadArchiveStatus reads the archive's state; the zero one while it is off.
func ReadArchiveStatus(ctx context.Context, q store.Querier, now time.Time) (ArchiveStatus, error) {
	var st ArchiveStatus
	set, err := LoadSettings(ctx, q)
	if err != nil || set.ArchiveTargetID == "" {
		return st, err
	}
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key IN (?, ?)`, keyArchiveRunAt, keyArchiveError)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		if k == keyArchiveError {
			st.LastError, st.Failed = v, v != ""
		} else if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
			at := httpx.TimeOf(t)
			st.LastRunAt = &at
		}
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	rows.Close()
	err = q.QueryRow(ctx, `SELECT COUNT(*)`+dueSQL, set.archiveDue(now)).Scan(&st.Waiting)
	return st, err
}

func (s *Service) openArchive(ctx context.Context, id int64) (target.Target, error) {
	s.mu.Lock()
	a := s.archive
	s.mu.Unlock()
	if a == nil || a.Target == nil || a.ServerID == nil {
		return nil, errors.New("the server has no backup targets")
	}
	set, err := a.Target(ctx, id)
	if err != nil {
		return nil, err
	}
	server, err := a.ServerID(ctx)
	if err != nil {
		return nil, err
	}
	if server == "" || strings.ContainsAny(server, "/\\.") {
		return nil, fmt.Errorf("the server's id %q does not name a folder", server)
	}
	return target.OpenFiles(ctx, set, a.TargetOptions, ArchiveDir+"/"+server, archiveNames)
}

// archiveName is the name of a message's copy: when it came, the mailbox's
// number and the name of its file, which is random, so a server restored
// from a backup never writes over a copy it does not know. It names no
// caller.
func archiveName(m Message, number string) string {
	return "voicemail-" + m.ReceivedAt.UTC().Format("20060102-150405") + "-" + number + "-" + path.Base(m.file)
}

// RunArchive copies the messages that are due to the target. One that
// cannot be copied does not keep the others back. The error it returns is
// noted for the settings page and Admin home.
func (s *Service) RunArchive(ctx context.Context) (int, error) {
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil || set.ArchiveTargetID == "" {
		return 0, err
	}
	n, err := s.archiveMessages(ctx, set)
	if ctx.Err() != nil {
		return n, ctx.Err()
	}
	text := ""
	if err != nil {
		text = err.Error()
		if r := []rune(text); len(r) > 500 {
			text = string(r[:500])
		}
	}
	now := s.o.Now()
	if nerr := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if err := store.PutConfig(ctx, tx, keyArchiveRunAt, now.UTC().Format(time.RFC3339Nano), now); err != nil {
			return err
		}
		return store.PutConfig(ctx, tx, keyArchiveError, text, now)
	}); nerr != nil && err == nil {
		err = nerr
	}
	return n, err
}

func (s *Service) archiveMessages(ctx context.Context, set Settings) (int, error) {
	id, ok := parseID(set.ArchiveTargetID)
	if !ok {
		return 0, ErrArchiveTarget
	}
	list, err := s.dueMessages(ctx, set)
	if err != nil {
		return 0, err
	}
	// Opened without a message to copy too, so a target that is gone shows
	// before the first message needs it
	t, err := s.openArchive(ctx, id)
	if err != nil {
		return 0, err
	}
	defer t.Close()
	copied, boxes, numbers := map[int64]int{}, []int64{}, map[int64]Box{}
	n := 0
	var failed error
	for _, m := range list {
		b, known := numbers[m.BoxID]
		if !known {
			if b, err = GetBox(ctx, s.o.DB, m.BoxID); err != nil {
				continue // deleted a moment ago
			}
			numbers[m.BoxID] = b
			boxes = append(boxes, m.BoxID)
		}
		did, err := s.archiveMessage(ctx, t, id, m, b.Number)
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

func (s *Service) dueMessages(ctx context.Context, set Settings) ([]Message, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT `+messageColumns+dueSQL+` ORDER BY m.id LIMIT ?`, set.archiveDue(s.o.Now()), archiveBatch)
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

// archiveMessage copies one message and notes where. A message deleted
// while it was copied takes the copy with it.
func (s *Service) archiveMessage(ctx context.Context, t target.Target, targetID int64, m Message, number string) (bool, error) {
	local, err := s.mediaPath(m.file)
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(local); errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("the recording of message %d is missing on the server", m.ID)
	}
	name := archiveName(m, number)
	if err := t.Put(ctx, name, local); err != nil {
		return false, err
	}
	res, err := s.o.DB.Exec(ctx, `UPDATE voicemail_messages SET archived_at = ?, archive_target_id = ?, archive_name = ? WHERE id = ?`,
		store.TimeValue(s.o.Now()), targetID, name, m.ID)
	if err != nil {
		return false, err
	}
	if c, err := res.RowsAffected(); err != nil || c > 0 {
		return err == nil, err
	}
	// Noted like the copy of any deleted message, so a target that fails
	// now loses it later
	_, err = s.o.DB.Exec(ctx, `INSERT INTO voicemail_archive_removals (target_id, name, created_at) VALUES (?, ?, ?)`,
		targetID, name, store.TimeValue(s.o.Now()))
	return false, err
}

// dropCopies notes the copies of the messages cond picks for removal, in
// the transaction that deletes the messages, so a target that does not
// answer now loses its copies later all the same.
func dropCopies(ctx context.Context, q store.Querier, cond string, args ...any) error {
	_, err := q.Exec(ctx, `INSERT INTO voicemail_archive_removals (target_id, name, created_at)
		SELECT m.archive_target_id, m.archive_name, ? FROM voicemail_messages m
		WHERE m.archive_target_id IS NOT NULL AND m.archive_name <> '' AND `+cond, append([]any{store.TimeValue(time.Now())}, args...)...)
	return err
}

// removeCopies removes the copies of deleted messages from their targets.
// What fails stays noted for the next run, and a target that fails does not
// keep the others back.
func (s *Service) removeCopies(ctx context.Context) error {
	var targets []int64
	rows, err := s.o.DB.Query(ctx, `SELECT DISTINCT target_id FROM voicemail_archive_removals ORDER BY target_id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		targets = append(targets, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var failed error
	for _, id := range targets {
		if err := s.removeCopiesFrom(ctx, id); err != nil {
			failed = err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return failed
}

func (s *Service) removeCopiesFrom(ctx context.Context, targetID int64) error {
	rows, err := s.o.DB.Query(ctx, `SELECT id, name FROM voicemail_archive_removals WHERE target_id = ? ORDER BY id LIMIT ?`, targetID, archiveBatch)
	if err != nil {
		return err
	}
	type removal struct {
		id   int64
		name string
	}
	var list []removal
	for rows.Next() {
		var r removal
		if err := rows.Scan(&r.id, &r.name); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	t, err := s.openArchive(ctx, targetID)
	if err != nil {
		return err
	}
	defer t.Close()
	var failed error
	for _, r := range list {
		// A copy somebody removed on the target is gone, as it should be
		if err := t.Delete(ctx, r.name); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = err
			continue
		}
		if _, err := s.o.DB.Exec(ctx, `DELETE FROM voicemail_archive_removals WHERE id = ?`, r.id); err != nil {
			return err
		}
	}
	return failed
}
