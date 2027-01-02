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
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Batch is the most files one run copies or removes; the next run goes on.
const Batch = 500

// removalTime is how long one run removes copies from a target. The ones
// that stay do not count in the batch, and each may take a timeout at a
// target that does not answer. A variable for the tests.
const removalTime = 10 * time.Minute

// errRemovalTime is why a run's removals from a target end after removalTime.
var errRemovalTime = errors.New("the time to remove copies is over")

// removalLimit gives the removals from a target their time (tests end it).
var removalLimit = func(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, removalTime, errRemovalTime)
}

// Kind is a feature whose files are copied.
type Kind struct {
	// Dir is the folder on the target. Each server writes into a folder of
	// its id below it, so servers that share a target keep apart.
	Dir string
	// Names is what a copy's name looks like. The feature builds names
	// from its own values only, never from what a sender or a file says.
	Names *regexp.Regexp
	// Table holds the rows, Removals the copies still to remove. Size is the
	// table's column with the size of the file.
	Table, Removals, Size string
	// Config starts the keys of the state in server_config, such as
	// "voicemail".
	Config string
}

func (k Kind) keyRunAt() string { return k.Config + ".archive_last_run_at" }
func (k Kind) keyError() string { return k.Config + ".archive_last_error" }

// keyRemovalError is why the last run could not remove every copy.
func (k Kind) keyRemovalError() string { return k.Config + ".archive_removal_error" }

// Targets is what the copies need of the backup part.
type Targets struct {
	// Target reads the settings of a backup target; an error for one that
	// is gone, off or whose secrets do not open.
	Target  func(ctx context.Context, id int64) (target.Settings, error)
	Options target.Options
	// ServerID names the server's folder on the target.
	ServerID func(ctx context.Context) (string, error)
	// DataDir is the server's data folder (Place.DataDir).
	DataDir string
	// Secret is the server's secret, for the code in a copy's name.
	Secret string
	// noted is where NoteOlder wrote its list, by target (notedMu).
	noted map[int64]string
}

// server is the server's id, which names its folder on a target.
func (a *Targets) server(ctx context.Context) (string, error) {
	id, err := a.ServerID(ctx)
	if err == nil && (id == "" || strings.ContainsAny(id, "/\\.")) {
		err = fmt.Errorf("the server's id %q does not name a folder", id)
	}
	return id, err
}

// Open opens the feature's folder on the target id. Close it. One that does
// not hold the copies the database names is ErrAway.
func (k Kind) Open(ctx context.Context, db *store.DB, a *Targets, id int64, now time.Time) (target.Target, error) {
	set, sub, err := k.place(ctx, a, id)
	if err != nil {
		return nil, err
	}
	p := Place{TargetID: id, Sub: sub, Names: k.Names, DataDir: a.DataDir, Expected: func() ([]string, error) { return k.expected(ctx, db, id) }}
	return p.Open(ctx, db, set, a.Options, now)
}

// place reads the settings of the target id and the feature's folder on it.
func (k Kind) place(ctx context.Context, a *Targets, id int64) (set target.Settings, sub string, err error) {
	if a == nil || a.Target == nil || a.ServerID == nil {
		return set, "", errors.New("the server has no backup targets")
	}
	if set, err = a.Target(ctx, id); err != nil {
		return set, "", err
	}
	server, err := a.server(ctx)
	return set, k.Dir + "/" + server, err
}

// expected names the oldest copies on the target id: of rows, and of deleted
// rows that wait for their removal.
func (k Kind) expected(ctx context.Context, db *store.DB, id int64) ([]string, error) {
	var out []string
	for _, query := range []string{
		`SELECT archive_name FROM ` + k.Table + ` WHERE archive_target_id = ? AND archived_at IS NOT NULL ORDER BY archived_at, id LIMIT ?`,
		`SELECT r.name FROM ` + k.Removals + ` r WHERE r.target_id = ? AND ` + k.free() + ` ORDER BY r.id LIMIT ?`,
	} {
		rows, err := db.Query(ctx, query, id, HereSample/2)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Status says how the last run went.
type Status struct {
	LastRunAt *httpx.Time `json:"last_run_at"`
	// Failed: the last run stopped with an error, LastError.
	Failed    bool   `json:"failed"`
	LastError string `json:"last_error"`
	// Waiting are the rows that are due and have no copy yet.
	Waiting int `json:"waiting"`
	// WithoutCopy are all rows without a copy, also those that are not due
	// yet: the ones that never get one when the archive is switched off.
	WithoutCopy int `json:"without_copy"`
	// CopiesNotRemoved are the copies of deleted rows that the last run
	// could not remove from their target, RemovalError why; 0 while all is
	// well or the next run has yet to try.
	CopiesNotRemoved int    `json:"copies_not_removed"`
	RemovalError     string `json:"removal_error"`
}

// ReadRemovals reads only the copies that could not be removed, for a
// feature whose archive is off.
func (k Kind) ReadRemovals(ctx context.Context, q store.Querier) (Status, error) {
	var st Status
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, k.keyRemovalError()).Scan(&st.RemovalError)
	if errors.Is(err, sql.ErrNoRows) || err == nil && st.RemovalError == "" {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	err = q.QueryRow(ctx, `SELECT COUNT(*) FROM `+k.Removals+` r WHERE `+k.free()).Scan(&st.CopiesNotRemoved)
	if st.CopiesNotRemoved == 0 {
		// Its target was deleted, which keeps the files
		st.RemovalError = ""
	}
	return st, err
}

// ReadStatus reads the state of the last run and counts the rows the
// archive takes that have no copy: those open picks, and of them those due
// picks, which has the args. Both are conditions on the feature's table,
// which they name x.
func (k Kind) ReadStatus(ctx context.Context, q store.Querier, open, due string, args ...any) (Status, error) {
	st, err := k.ReadRemovals(ctx, q)
	if err != nil {
		return st, err
	}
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
	err = q.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN `+due+` THEN 1 ELSE 0 END), 0) FROM `+k.Table+` x WHERE `+open, args...).
		Scan(&st.WithoutCopy, &st.Waiting)
	return st, err
}

// Note keeps how a run went for the settings page and Admin home and
// returns the run's error, else the one of noting it.
func (k Kind) Note(ctx context.Context, db *store.DB, now time.Time, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if nerr := db.InTx(ctx, func(tx *store.Tx) error {
		if err := store.PutConfig(ctx, tx, k.keyRunAt(), now.UTC().Format(time.RFC3339Nano), now); err != nil {
			return err
		}
		return store.PutConfig(ctx, tx, k.keyError(), errorText(err), now)
	}); nerr != nil && err == nil {
		err = nerr
	}
	return err
}

// errorText is an error as server_config keeps it.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	r := []rune(err.Error())
	return string(r[:min(len(r), 500)])
}

// Missing reports a file that is gone from the server. It is not while its
// whole folder root is, such as a drive that is not mounted: its files come
// back.
func Missing(local, root string) bool {
	if _, err := os.Stat(local); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	_, err := os.Stat(root)
	return err == nil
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

// Replace copies the file local of row id to the target t under name, where the
// row has its good copy as old, and notes that one for removal once the new one
// is there. Until then the new one is noted for removal, so that a stop of the
// server leaves none nobody knows of. False is a row that is gone or changed
// meanwhile. Nothing calls it while Remove runs.
func (k Kind) Replace(ctx context.Context, db *store.DB, t target.Target, targetID, id int64, old, name, local string, now time.Time) (bool, error) {
	if _, err := db.Exec(ctx, `DELETE FROM `+k.Removals+` WHERE target_id = ? AND name = ?`, targetID, name); err != nil {
		return false, err
	}
	note := func(q store.Querier, name string) error {
		_, err := q.Exec(ctx, `INSERT INTO `+k.Removals+` (target_id, name, created_at) VALUES (?, ?, ?)`, targetID, name, store.TimeValue(now))
		return err
	}
	if err := note(db, name); err != nil {
		return false, err
	}
	if err := t.Put(ctx, name, local); err != nil {
		return false, err
	}
	there := false
	err := db.InTx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(ctx, `UPDATE `+k.Table+` SET archive_name = ? WHERE id = ? AND archive_name = ? AND archive_target_id = ? AND archived_at IS NOT NULL`, name, id, old, targetID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if there = n > 0; err != nil || !there {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+k.Removals+` WHERE target_id = ? AND name = ?`, targetID, name); err != nil {
			return err
		}
		return note(tx, old)
	})
	return there && err == nil, err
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

// free picks the removals r whose file no row names, on whatever target. What
// a failed try left on a target may be the row's good copy: two targets can be
// the same place, such as one share as a mounted folder and over SFTP, and the
// archive can go back to a target (#2833). Its removal waits until the row is
// deleted, which notes the good copy too.
func (k Kind) free() string {
	return `r.name NOT IN (SELECT x.archive_name FROM ` + k.Table + ` x WHERE x.archive_name <> '')`
}

// Keep forgets the removals of files the rows x that cond picks name, in the
// transaction that deletes the rows and leaves their copies on the target.
func (k Kind) Keep(ctx context.Context, q store.Querier, cond string, args ...any) error {
	_, err := q.Exec(ctx, `DELETE FROM `+k.Removals+` WHERE name IN (SELECT x.archive_name FROM `+k.Table+` x WHERE x.archive_name <> '' AND `+cond+`)`, args...)
	return err
}

// Remove removes the copies Drop noted from their targets and notes for
// the settings page why one stayed. What fails stays noted for the next
// run, and a target that fails does not keep the others back.
func (k Kind) Remove(ctx context.Context, db *store.DB, a *Targets, now time.Time) error {
	err := k.remove(ctx, db, a, now)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.Join(err, store.PutConfig(ctx, db, k.keyRemovalError(), errorText(err), now))
}

func (k Kind) remove(ctx context.Context, db *store.DB, a *Targets, now time.Time) error {
	targets, err := ids(ctx, db, `SELECT DISTINCT r.target_id FROM `+k.Removals+` r WHERE `+k.free()+` ORDER BY r.target_id`)
	if err != nil {
		return err
	}
	// One whose drive was away is looked at again, also when nothing is copied
	// there any more, or Admin home would name it for ever
	away, err := AwayPlaces(ctx, db)
	if err != nil {
		return err
	}
	for _, p := range away {
		if p.Feature == k.Dir && !slices.Contains(targets, p.TargetID) {
			targets = append(targets, p.TargetID)
		}
	}
	var failed error
	for _, id := range targets {
		if err := k.removeFrom(ctx, db, a, id, now); err != nil {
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

type removal struct {
	id   int64
	name string
}

func (k Kind) removals(ctx context.Context, db *store.DB, targetID, after int64) ([]removal, error) {
	rows, err := db.Query(ctx, `SELECT r.id, r.name FROM `+k.Removals+` r WHERE r.target_id = ? AND r.id > ? AND `+k.free()+` ORDER BY r.id LIMIT ?`, targetID, after, Batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []removal
	for rows.Next() {
		var r removal
		if err := rows.Scan(&r.id, &r.name); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (k Kind) removeFrom(ctx context.Context, db *store.DB, a *Targets, targetID int64, now time.Time) (err error) {
	ctx, cancel := removalLimit(ctx)
	defer cancel()
	defer func() {
		if err != nil && errors.Is(context.Cause(ctx), errRemovalTime) {
			err = fmt.Errorf("the target took longer than %s to remove copies; the rest waits for the next run", removalTime)
		}
	}()
	t, err := k.Open(ctx, db, a, targetID, now)
	if err != nil {
		return err
	}
	defer t.Close()
	var failed error
	// Up to Batch copies a run; the ones that stay do not count, so they
	// never keep the others back
	for after, n := int64(0), 0; n < Batch; {
		list, err := k.removals(ctx, db, targetID, after)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			break
		}
		for _, r := range list {
			after = r.id
			// A copy somebody removed on the target is gone, as it should be
			if err := t.Delete(ctx, r.name); err != nil && !errors.Is(err, os.ErrNotExist) {
				failed = err
				if ctx.Err() != nil {
					return ctx.Err()
				}
				continue
			}
			if _, err := db.Exec(ctx, `DELETE FROM `+k.Removals+` WHERE id = ?`, r.id); err != nil {
				return err
			}
			n++
		}
	}
	return failed
}

// Copy is a copy on a target. Made says that this server gave it its name and
// its size; whether it still is that file says Fetch.
type Copy struct {
	target.Object
	Made bool
}

// List lists the copies on the target id, also those no row names.
func (k Kind) List(ctx context.Context, db *store.DB, a *Targets, id int64, now time.Time) ([]Copy, error) {
	t, o, err := k.openOwn(ctx, db, a, id, now)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	list, err := t.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []Copy
	for _, c := range list {
		if c.Name != OlderFile {
			out = append(out, Copy{c, o.made(c.Name, c.SizeBytes)})
		}
	}
	return out, nil
}

// openOwn opens the target id with what tells this server's copies there.
func (k Kind) openOwn(ctx context.Context, db *store.DB, a *Targets, id int64, now time.Time) (target.Target, own, error) {
	t, err := k.Open(ctx, db, a, id, now)
	if err != nil {
		return nil, own{}, err
	}
	o, err := k.ownOf(ctx, a)
	if err == nil {
		o.noted, err = o.list().Read(ctx, t)
	}
	if err != nil {
		t.Close()
		return nil, own{}, err
	}
	return t, o, nil
}

// ErrChanged: a copy is not a file this server archived under that name.
var ErrChanged = errors.New("the copy is not the file this server archived")

// Fetch reads the copy name, which no row names, from the target id. It has to
// be one this server made and still the file it was made of, else the error is
// ErrChanged.
func (k Kind) Fetch(ctx context.Context, db *store.DB, a *Targets, id int64, name string, now time.Time) ([]byte, error) {
	t, o, err := k.openOwn(ctx, db, a, id, now)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	size, there, err := t.(*placed).Has(ctx, name)
	if err != nil {
		return nil, err
	}
	if !there {
		return nil, os.ErrNotExist
	}
	if size > maxReadBack || !o.made(name, size) {
		return nil, ErrChanged
	}
	b := capped{max: size}
	if err := t.Get(ctx, name, &b); err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(b.Bytes()); !o.is(name, int64(b.Len()), hex.EncodeToString(sum[:])) {
		return nil, ErrChanged
	}
	return b.Bytes(), nil
}

// CopyOf reports whether the copy name on the target id is one this server made
// of a file with this content.
func (k Kind) CopyOf(ctx context.Context, db *store.DB, a *Targets, id int64, name string, data []byte, now time.Time) (bool, error) {
	t, o, err := k.openOwn(ctx, db, a, id, now)
	if err != nil {
		return false, err
	}
	defer t.Close()
	sum := sha256.Sum256(data)
	return o.is(name, int64(len(data)), hex.EncodeToString(sum[:])), nil
}

// RemoveOne removes the copy name, which no row names, from the target id.
func (k Kind) RemoveOne(ctx context.Context, db *store.DB, a *Targets, id int64, name string, now time.Time) error {
	t, err := k.Open(ctx, db, a, id, now)
	if err != nil {
		return err
	}
	defer t.Close()
	if err := t.Delete(ctx, name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Adopted notes in the row id that the target has its copy name. One that is not
// whole is another file: it goes when the row's file is archived again.
func (k Kind) Adopted(ctx context.Context, q store.Querier, id, targetID int64, name string, whole bool, now time.Time) error {
	var at any
	if whole {
		at = store.TimeValue(now)
	}
	_, err := q.Exec(ctx, `UPDATE `+k.Table+` SET archive_target_id = ?, archive_name = ?, archived_at = ? WHERE id = ?`, targetID, name, at, id)
	return err
}
