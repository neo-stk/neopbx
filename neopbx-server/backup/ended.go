package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A backup brings back data, not access that has ended since. What the
// install's own database knows of ended access is read right before a restore
// replaces it, while no server runs, and kept beside the restore's result. The
// start that finishes the restore applies it (TakeEnded).

// endedFile holds an Ended in the restore's folder, notedFile the one of a
// manager's way back from an update (NoteEnded).
const (
	endedFile = "ended.json"
	notedFile = "way-back.json"
)

// auditMarks is how many entries of the audit log from the time of the backup
// tell whether the backup is an earlier state of this database.
const auditMarks = 2000

// laterMarks is how many of the entries since then count too: another backup,
// made after this one, may be restored before the server has started again, and
// then only this note still knows the database from before.
const laterMarks = 20_000

// The parts of an Ended, each a table of the database.
const (
	PartTokens   = "api_tokens"
	PartAccounts = "accounts"
	PartPasskeys = "passkeys"
	PartAuditLog = "audit_log"
)

// Ended is what a database knows of access.
type Ended struct {
	// RevokedTokens are the hashes of API tokens that were revoked.
	RevokedTokens map[string]time.Time `json:"revoked_tokens"`
	// Accounts are all accounts by id, Passkeys all credential ids.
	Accounts map[int64]EndedAccount `json:"accounts"`
	Passkeys []string               `json:"passkeys"`
	// PasskeysUnread says that Passkeys is not all of them, so nothing tells
	// which ones were removed.
	PasskeysUnread bool `json:"passkeys_unread,omitempty"`
	// Unread are the parts that could not be read to the end.
	Unread []string `json:"unread,omitempty"`
	// Marks are entries of the audit log around the backup and since. When the
	// newest entry of the restored database is among them, that database is an
	// earlier state of this one, and what it has and this one lacks was deleted.
	Marks []AuditMark `json:"marks"`
	// AskedBy is who asked for the way back from an update in the console, ""
	// for nobody within the last hour.
	AskedBy   string `json:"asked_by,omitempty"`
	AskedByID int64  `json:"asked_by_id,omitempty"`
	// Run names the manager's run that wrote it (NoteEnded).
	Run string `json:"run,omitempty"`
	// Attempt is the restore that wrote it (Plan.AttemptID).
	Attempt string `json:"attempt,omitempty"`
}

// EndedAccount is an account as the database before had it. CreatedAt tells it
// from another server's account with the same id.
type EndedAccount struct {
	CreatedAt time.Time `json:"created_at"`
	Disabled  bool      `json:"disabled"`
	// DisabledAt is zero for an account that is not disabled.
	DisabledAt time.Time `json:"disabled_at,omitzero"`
	// DirectoryDisabledAt and DirectoryReason are the mark of an account the
	// directory's check disabled, which enables it again once its entry is back.
	DirectoryDisabledAt time.Time `json:"directory_disabled_at,omitzero"`
	DirectoryReason     string    `json:"directory_reason,omitempty"`
}

// AuditMark is an entry of the audit log.
type AuditMark struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Action string    `json:"action"`
}

// Earlier reports whether the database whose audit log ends with last is an
// earlier state of the one e was read from.
func (e *Ended) Earlier(last AuditMark) bool {
	return slices.ContainsFunc(e.Marks, func(m AuditMark) bool { return m.ID == last.ID && m.At.Equal(last.At) && m.Action == last.Action })
}

// Read reports whether a part was read to the end.
func (e *Ended) Read(part string) bool {
	return !slices.Contains(e.Unread, part) && !(part == PartPasskeys && e.PasskeysUnread)
}

// ReadEnded reads what db knows, with the audit log up to the time until. A
// table that cannot be read is an error with the rest read, and nothing is
// taken for deleted because its table could not be read to the end.
func ReadEnded(ctx context.Context, db *store.DB, until time.Time) (*Ended, error) {
	out := &Ended{RevokedTokens: map[string]time.Time{}, Accounts: map[int64]EndedAccount{}}
	var failed error
	each := func(part, query string, args []any, row func(scan func(...any) error) error) (all bool) {
		rows, err := db.Query(ctx, query, args...)
		if err == nil {
			for err == nil && rows.Next() {
				err = row(rows.Scan)
			}
			rows.Close()
			err = errors.Join(err, rows.Err())
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", part, err))
			if !slices.Contains(out.Unread, part) {
				out.Unread = append(out.Unread, part)
			}
		}
		return err == nil
	}
	each(PartTokens, `SELECT token_hash, revoked_at FROM api_tokens WHERE revoked_at IS NOT NULL`, nil, func(scan func(...any) error) error {
		var hash string
		var at httpx.Time
		if err := scan(&hash, &at); err != nil {
			return err
		}
		out.RevokedTokens[hash] = at.Time
		return nil
	})
	if !each(PartAccounts, `SELECT id, created_at, status, disabled_at, directory_disabled_at, directory_disabled_reason FROM accounts`, nil, func(scan func(...any) error) error {
		var id int64
		var a EndedAccount
		var status string
		var made, off, directory httpx.Time
		if err := scan(&id, &made, &status, &off, &directory, &a.DirectoryReason); err != nil {
			return err
		}
		a.CreatedAt, a.Disabled = made.Time, status == "disabled"
		if a.Disabled {
			a.DisabledAt, a.DirectoryDisabledAt = off.Time, directory.Time
		}
		out.Accounts[id] = a
		return nil
	}) {
		out.Accounts = map[int64]EndedAccount{}
	}
	out.PasskeysUnread = !each(PartPasskeys, `SELECT credential_id FROM passkeys`, nil, func(scan func(...any) error) error {
		var id string
		if err := scan(&id); err != nil {
			return err
		}
		out.Passkeys = append(out.Passkeys, id)
		return nil
	})
	mark := func(scan func(...any) error) error {
		var m AuditMark
		var at httpx.Time
		if err := scan(&m.ID, &at, &m.Action); err != nil {
			return err
		}
		m.At = at.Time
		out.Marks = append(out.Marks, m)
		return nil
	}
	each(PartAuditLog, `SELECT id, at, action FROM audit_log WHERE at <= ? ORDER BY at DESC, id DESC LIMIT ?`, []any{store.TimeValue(until), auditMarks}, mark)
	each(PartAuditLog, `SELECT id, at, action FROM audit_log WHERE at > ? ORDER BY at DESC, id DESC LIMIT ?`, []any{store.TimeValue(until), laterMarks}, mark)
	return out, failed
}

// keepEnded writes what the install's database knows, before p replaces it. A
// database that cannot be read does not hold the restore up: it may be the
// reason for it. When no server has started since the restore before, the
// database in place is that one's, and its note stays: it says what ended here.
func keepEnded(ctx context.Context, env Env, p *Plan) {
	path := filepath.Join(restoreDir(env.Config.DataDir), endedFile)
	if present(path) && present(filepath.Join(restoreDir(env.Config.DataDir), lastFile+".pending")) {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("WARN: remove what an earlier restore left: %v", err)
	}
	// A standby's own database is not the active server's
	if p.TakeOver != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	db, err := OpenInstall(ctx, env)
	if err == nil && db == nil {
		return
	}
	var e *Ended
	if err == nil {
		// The database is dumped a moment after the backup's time
		e, err = ReadEnded(ctx, db, p.Backup.CreatedAt.Add(time.Hour))
		db.Close()
	}
	if err != nil {
		log.Printf("WARN: not everything that was revoked, disabled or deleted on this server could be read, look through the API tokens and accounts after the restore: %v", err)
	}
	if e == nil {
		// The start that finishes the restore says that nothing is known
		e = &Ended{Unread: []string{PartTokens, PartAccounts, PartPasskeys, PartAuditLog}}
	}
	e.Attempt = p.AttemptID
	raw, err := json.Marshal(e)
	if err == nil {
		err = writeFileAtomic(path, raw)
	}
	if err != nil {
		log.Printf("WARN: keep what was revoked, disabled or deleted for after the restore: %v", err)
	}
}

// forgetEnded removes what keepEnded wrote for p, which did not replace the
// database. The note of a restore before it stays for the start that finishes
// that one.
func forgetEnded(dataDir string, p *Plan) {
	path := filepath.Join(restoreDir(dataDir), endedFile)
	raw, err := os.ReadFile(path)
	if err == nil {
		var e Ended
		if json.Unmarshal(raw, &e) == nil && e.Attempt != p.AttemptID {
			return
		}
		err = os.Remove(path)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("WARN: remove what a restore that did not go through left: %v", err)
	}
}

// OpenInstall opens the install's database as it is, nil for none.
func OpenInstall(ctx context.Context, env Env) (*store.DB, error) {
	cfg := env.Config
	if cfg.Database.Postgres {
		return store.OpenPostgres(ctx, cfg.Database.DSN)
	}
	path := cfg.DatabasePath
	if cfg.Database.DSN != "" {
		path = cfg.Database.DSN
	}
	if info, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) || err == nil && info.Size() == 0 {
		return nil, nil
	}
	return store.OpenSQLite(path)
}

// TakeEnded returns what the database before the last restore knew and forgets
// it, nil for nothing.
func TakeEnded(dataDir string) (*Ended, error) { return takeEnded(dataDir, endedFile) }

// NoteEnded notes what the install's database knows, before a manager puts the
// one from before an update back, which was kept at the time until. run names
// the manager's run, for TakeNoted. What an earlier run left goes first.
func NoteEnded(ctx context.Context, env Env, until time.Time, run string) error {
	if err := os.Remove(filepath.Join(restoreDir(env.Config.DataDir), notedFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	db, err := OpenInstall(ctx, env)
	if err != nil || db == nil {
		return err
	}
	defer db.Close()
	e, err := ReadEnded(ctx, db, until.Add(time.Hour))
	var id *int64
	if askErr := db.QueryRow(ctx, `SELECT actor_id, actor_name FROM audit_log WHERE action = 'update.go_back_requested' AND at > ? ORDER BY at DESC, id DESC LIMIT 1`,
		store.TimeValue(env.now().Add(-time.Hour))).Scan(&id, &e.AskedBy); askErr == nil && id != nil {
		e.AskedByID = *id
	}
	e.Run = run
	raw, jsonErr := json.Marshal(e)
	if err = errors.Join(err, jsonErr, os.MkdirAll(restoreDir(env.Config.DataDir), 0o700)); jsonErr != nil {
		return err
	}
	return errors.Join(err, writeFileAtomic(filepath.Join(restoreDir(env.Config.DataDir), notedFile), raw))
}

// TakeNoted returns what NoteEnded noted in the same run and forgets it. What
// another run left is not used.
func TakeNoted(dataDir, run string) (*Ended, error) {
	e, err := takeEnded(dataDir, notedFile)
	if err == nil && (e == nil || e.Run != run) {
		return nil, errors.New("this run noted nothing of what has ended")
	}
	return e, err
}

func takeEnded(dataDir, name string) (*Ended, error) {
	path := filepath.Join(restoreDir(dataDir), name)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var e Ended
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, errors.Join(err, os.Remove(path))
	}
	return &e, os.Remove(path)
}
