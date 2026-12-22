// Package copies keeps copies of the files of a feature (voicemail
// messages, faxes) on a backup target, next to the backups: in
// <dir>/<server id>/ of the target. The file stays on the server: a copy
// that fails is tried again at the next run and costs nothing. A row
// somebody deletes takes its copy with it (Drop, Remove); whether one that
// goes for its age does too is the feature's setting.
//
// The feature brings a Kind. Its table has the columns archived_at,
// archive_target_id and archive_name, and a table of its own holds the
// copies that still have to go from their target.
package copies

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Batch is the most files one run copies or removes; the next run goes on.
const Batch = 500

// Kind is a feature whose files are copied.
type Kind struct {
	// Dir is the folder on the target. Each server writes into a folder of
	// its id below it, so servers that share a target keep apart.
	Dir string
	// Names is what a copy's name looks like. The feature builds names
	// from its own values only, never from what a sender or a file says.
	Names *regexp.Regexp
	// Table holds the rows, Removals the copies still to remove.
	Table, Removals string
	// Config starts the keys of the state in server_config, such as
	// "voicemail".
	Config string
}

func (k Kind) keyRunAt() string { return k.Config + ".archive_last_run_at" }
func (k Kind) keyError() string { return k.Config + ".archive_last_error" }

// Targets is what the copies need of the backup part.
type Targets struct {
	// Target reads the settings of a backup target; an error for one that
	// is gone, off or whose secrets do not open.
	Target  func(ctx context.Context, id int64) (target.Settings, error)
	Options target.Options
	// ServerID names the server's folder on the target.
	ServerID func(ctx context.Context) (string, error)
}

// Open opens the feature's folder on the target id. Close it.
func (k Kind) Open(ctx context.Context, a *Targets, id int64) (target.Target, error) {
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
	return target.OpenFiles(ctx, set, a.Options, k.Dir+"/"+server, k.Names)
}

// Status says how the last run went.
type Status struct {
	LastRunAt *httpx.Time `json:"last_run_at"`
	// Failed: the last run stopped with an error, LastError.
	Failed    bool   `json:"failed"`
	LastError string `json:"last_error"`
	// Waiting are the rows that are due and have no copy yet.
	Waiting int `json:"waiting"`
}

// ReadStatus reads the state of the last run and counts the rows due picks:
// a condition on the feature's table, which it names x.
func (k Kind) ReadStatus(ctx context.Context, q store.Querier, due string, args ...any) (Status, error) {
	var st Status
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key IN (?, ?)`, k.keyRunAt(), k.keyError())
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, v string
		if err := rows.Scan(&key, &v); err != nil {
			return st, err
		}
		if key == k.keyError() {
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
	err = q.QueryRow(ctx, `SELECT COUNT(*) FROM `+k.Table+` x WHERE `+due, args...).Scan(&st.Waiting)
	return st, err
}

// Note keeps how a run went for the settings page and Admin home and
// returns the run's error, else the one of noting it.
func (k Kind) Note(ctx context.Context, db *store.DB, now time.Time, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	text := ""
	if err != nil {
		text = err.Error()
		if r := []rune(text); len(r) > 500 {
			text = string(r[:500])
		}
	}
	if nerr := db.InTx(ctx, func(tx *store.Tx) error {
		if err := store.PutConfig(ctx, tx, k.keyRunAt(), now.UTC().Format(time.RFC3339Nano), now); err != nil {
			return err
		}
		return store.PutConfig(ctx, tx, k.keyError(), text, now)
	}); nerr != nil && err == nil {
		err = nerr
	}
	return err
}

// Put copies the file local of row id to the target under name and notes
// where the copy is. The row names the copy before it is written, so one
// whose end nobody saw (the server stopped, the target answered too late)
// still goes with its row; archived_at says that it is complete. A row
// deleted while it was copied takes the copy with it: then Put returns
// false.
func (k Kind) Put(ctx context.Context, db *store.DB, t target.Target, targetID, id int64, name, local string, now time.Time) (bool, error) {
	there := false
	err := db.InTx(ctx, func(tx *store.Tx) error {
		// What an earlier try may have left somewhere else
		if err := k.Drop(ctx, tx, now, `x.id = ? AND (x.archive_target_id <> ? OR x.archive_name <> ?)`, id, targetID, name); err != nil {
			return err
		}
		res, err := tx.Exec(ctx, `UPDATE `+k.Table+` SET archive_target_id = ?, archive_name = ? WHERE id = ?`, targetID, name, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		there = n > 0
		return err
	})
	if err != nil || !there {
		return false, err
	}
	err = t.Put(ctx, name, local)
	if err != nil {
		var n int
		if qerr := db.QueryRow(ctx, `SELECT COUNT(*) FROM `+k.Table+` WHERE id = ?`, id).Scan(&n); qerr == nil && n == 0 {
			return false, nil // deleted with its file a moment ago
		}
		if _, serr := os.Stat(local); errors.Is(serr, os.ErrNotExist) {
			return false, fmt.Errorf("the file of %d is missing on the server", id)
		}
		return false, err
	}
	res, err := db.Exec(ctx, `UPDATE `+k.Table+` SET archived_at = ? WHERE id = ?`, store.TimeValue(now), id)
	if err != nil {
		return false, err
	}
	if c, err := res.RowsAffected(); err != nil || c > 0 {
		return err == nil, err
	}
	// Noted again: the removal its row left may have run before the copy
	// was there
	_, err = db.Exec(ctx, `INSERT INTO `+k.Removals+` (target_id, name, created_at) VALUES (?, ?, ?)`, targetID, name, store.TimeValue(now))
	return false, err
}

// Drop notes the copies of the rows cond picks for removal, in the
// transaction that deletes the rows, so a target that does not answer now
// loses its copies later all the same. cond names the table x. The rows are
// locked first, so a copy being noted (Put) is either seen here or finds
// its row gone.
func (k Kind) Drop(ctx context.Context, q store.Querier, now time.Time, cond string, args ...any) error {
	if _, err := ids(ctx, q, `SELECT x.id FROM `+k.Table+` x WHERE `+cond+` ORDER BY x.id`+q.Pick("", " FOR UPDATE"), args...); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO `+k.Removals+` (target_id, name, created_at)
		SELECT x.archive_target_id, x.archive_name, ? FROM `+k.Table+` x
		WHERE x.archive_target_id IS NOT NULL AND x.archive_name <> '' AND `+cond, append([]any{store.TimeValue(now)}, args...)...)
	return err
}

// Remove removes the copies Drop noted from their targets. What fails stays
// noted for the next run, and a target that fails does not keep the others
// back.
func (k Kind) Remove(ctx context.Context, db *store.DB, a *Targets) error {
	targets, err := ids(ctx, db, `SELECT DISTINCT target_id FROM `+k.Removals+` ORDER BY target_id`)
	if err != nil {
		return err
	}
	var failed error
	for _, id := range targets {
		if err := k.removeFrom(ctx, db, a, id); err != nil {
			failed = err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return failed
}

func ids(ctx context.Context, q store.Querier, query string, args ...any) ([]int64, error) {
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (k Kind) removeFrom(ctx context.Context, db *store.DB, a *Targets, targetID int64) error {
	rows, err := db.Query(ctx, `SELECT id, name FROM `+k.Removals+` WHERE target_id = ? ORDER BY id LIMIT ?`, targetID, Batch)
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
	t, err := k.Open(ctx, a, targetID)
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
		if _, err := db.Exec(ctx, `DELETE FROM `+k.Removals+` WHERE id = ?`, r.id); err != nil {
			return err
		}
	}
	return failed
}
