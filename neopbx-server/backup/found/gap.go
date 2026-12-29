// Package found looks after the files the server has and its database does
// not know (#2755, #2801). A database restored from a backup, by the server
// or by hand, is older than the server's folders and its backup targets:
// voicemail, faxes and recordings made after the backup are there without
// an entry. The server notices that (Look), deletes nothing of it for a
// while (Held), lists it for an admin and takes it back in or removes it
// when they say so (Service).
//
// docs/backup.md describes the feature.
package found

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// KeepFor is how long after a restore the server deletes no file without an
// entry by itself.
const KeepFor = 30 * 24 * time.Hour

// Gap is the time a restored database knows nothing about.
type Gap struct {
	// From is the moment the database is from, zero when nobody can say.
	From time.Time `json:"from"`
	// SeenAt is the server's first start with the database.
	SeenAt time.Time `json:"seen_at"`
	// Until is how long nothing is deleted.
	Until time.Time `json:"until"`
	// Foreign says the database is another server's: what is on this one's
	// disk belongs to other people, so nobody gets it.
	Foreign bool `json:"foreign,omitempty"`
}

// Holds reports whether files without an entry stay.
func (g Gap) Holds(now time.Time) bool { return now.Before(g.Until) }

// Lost reports whether the database lost what was made at t.
func (g Gap) Lost(t time.Time) bool { return t.After(g.From) && !t.After(g.SeenAt) }

// Ours reports whether an item can get an entry: what lies on the disk of a
// server that got another one's database is not that one's.
func (g Gap) Ours(it Item) bool { return !g.Foreign || it.Copy != "" }

// Before is the latest moment something can be from that the restored
// database holds from before the gap: a mailbox made later may have the id
// of another one that was lost.
func (g Gap) Before() time.Time {
	if g.From.IsZero() {
		return g.SeenAt
	}
	return g.From
}

const (
	gapKey = "backup.restored_gap"
	// The mark is in the database and in the data folder and counts up. A
	// database whose mark is behind the folder's was put back.
	markKey  = "backup.database_mark"
	markFile = "database-mark.json"
	// TickEvery is how often the mark moves; it also does when the server
	// starts and stops.
	TickEvery = 10 * time.Minute
)

type mark struct {
	Seq int64     `json:"seq"`
	At  time.Time `json:"at"`
	// Server is the id of the server the database belongs to.
	Server string `json:"server"`
}

func dbMark(ctx context.Context, q store.Querier) (m mark, there bool, err error) {
	raw, err := config(ctx, q, markKey)
	if err != nil || raw == "" {
		return m, false, err
	}
	return m, json.Unmarshal([]byte(raw), &m) == nil, nil
}

func config(ctx context.Context, q store.Querier, key string) (string, error) {
	rows, err := q.Query(ctx, `SELECT value FROM server_config WHERE key = ?`, key)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	value := ""
	if rows.Next() {
		if err := rows.Scan(&value); err != nil {
			return "", err
		}
	}
	return value, rows.Err()
}

// Look notes at the server's start whether the database is older than the
// server's data folder. restored is the moment of the backup the server put
// in itself, zero for none, and elsewhere says that its data is no earlier state
// of this server's (backup.RestoredBackup). serverID is the database's server,
// which the two servers of a takeover have in common. An error is the
// database's: then the server must not go on, as it would delete what it
// does not know.
func Look(ctx context.Context, db *store.DB, dataDir, serverID string, restored time.Time, elsewhere bool, now time.Time) (*Gap, error) {
	have, known, err := dbMark(ctx, db)
	if err != nil {
		return nil, err
	}
	// A clock that is not set yet would end the time the files are kept
	// before it began
	latest := func(t time.Time) {
		if t.After(now) {
			now = t
		}
	}
	latest(have.At)
	latest(restored)
	older, from, last := false, have.At, mark{}
	raw, ferr := os.ReadFile(filepath.Join(dataDir, markFile))
	if ferr == nil && json.Unmarshal(raw, &last) != nil {
		last = mark{Seq: math.MaxInt64}
	}
	latest(last.At)
	switch {
	case !restored.IsZero():
		older, from = true, restored
	case errors.Is(ferr, fs.ErrNotExist):
		// A database somebody took to a new data folder: its files may be
		// on a drive that went on
		older = known
	default:
		older = ferr != nil || !known || have.Seq < last.Seq
	}
	if older {
		if from.IsZero() {
			// From before the server kept the mark: its last audit entry
			if from, err = lastEntry(ctx, db); err != nil {
				return nil, err
			}
		}
		g := Gap{From: from, SeenAt: now, Until: now.Add(KeepFor), Foreign: last.Server != "" && (last.Server != serverID || elsewhere)}
		if old, open, err := Current(ctx, db); err != nil {
			return nil, err
		} else if open && old.From.Before(g.From) {
			// Restored again before anybody looked
			g.From, g.Foreign = old.From, g.Foreign || old.Foreign
		}
		raw, _ := json.Marshal(g)
		if err := store.PutConfig(ctx, db, gapKey, string(raw), now); err != nil {
			return nil, err
		}
		start(ctx, db, dataDir, serverID, now)
		return &g, nil
	}
	start(ctx, db, dataDir, serverID, now)
	return nil, nil
}

// start moves the mark on at the server's start. One that cannot be saved
// stops no phone system: the next one tries again.
func start(ctx context.Context, db *store.DB, dataDir, serverID string, now time.Time) {
	if err := tick(ctx, db, dataDir, serverID, now); err != nil {
		logging.Logf("backup", "WARN: the database's mark was not saved: %v", err)
	}
}

func lastEntry(ctx context.Context, q store.Querier) (time.Time, error) {
	rows, err := q.Query(ctx, `SELECT at FROM audit_log ORDER BY id DESC LIMIT 1`)
	if err != nil {
		return time.Time{}, err
	}
	defer rows.Close()
	var at httpx.Time
	if rows.Next() {
		if err := rows.Scan(&at); err != nil {
			return time.Time{}, err
		}
	}
	return at.Time, rows.Err()
}

// fileMark is the mark in the data folder, zero for none that reads.
func fileMark(dataDir string) (m mark) {
	if raw, err := os.ReadFile(filepath.Join(dataDir, markFile)); err == nil {
		_ = json.Unmarshal(raw, &m)
	}
	return m
}

// Tick moves the mark on, the database's first: the folder's is never ahead
// of the database it belongs to.
func Tick(ctx context.Context, db *store.DB, dataDir, serverID string, now time.Time) error {
	return tick(ctx, db, dataDir, serverID, now)
}

func tick(ctx context.Context, db *store.DB, dataDir, serverID string, now time.Time) error {
	have, _, err := dbMark(ctx, db)
	if err != nil {
		return err
	}
	next := mark{Seq: max(have.Seq, fileMark(dataDir).Seq) + 1, At: now.UTC(), Server: serverID}
	raw, _ := json.Marshal(next)
	if err := store.PutConfig(ctx, db, markKey, string(raw), now); err != nil {
		return err
	}
	path := filepath.Join(dataDir, markFile)
	if err := writeSynced(path+".tmp", raw); err != nil {
		return nil // the next one tries again; behind is safe
	}
	_ = os.Rename(path+".tmp", path)
	return nil
}

// writeSynced writes a file that a power cut leaves whole: a mark that does
// not read counts as one ahead of the database.
func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Sync(), f.Close())
}

// Run moves the mark on until ctx ends, and once more then.
func Run(ctx context.Context, db *store.DB, dataDir, serverID string) {
	t := time.NewTicker(TickEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			_ = tick(last, db, dataDir, serverID, time.Now())
			return
		case <-t.C:
			_ = tick(ctx, db, dataDir, serverID, time.Now())
		}
	}
}

// Current is the gap of the last restore, while files without an entry are
// kept or some are left.
func Current(ctx context.Context, q store.Querier) (g Gap, there bool, err error) {
	raw, err := config(ctx, q, gapKey)
	if err != nil || raw == "" {
		return g, false, err
	}
	err = json.Unmarshal([]byte(raw), &g)
	return g, err == nil, err
}

// Held answers the gap while the server keeps every file without an entry.
// Whoever deletes such files, or something for its age, asks first and
// deletes nothing on an error.
func Held(ctx context.Context, q store.Querier, now time.Time) (Gap, bool, error) {
	g, there, err := Current(ctx, q)
	return g, there && g.Holds(now), err
}
