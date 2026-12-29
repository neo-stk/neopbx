package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"time"
)

// The server_config table holds settings as text, one value per key. A
// key is a dotted name in lower case ("timesync.servers"); the part that
// owns a setting documents its key and how it reads the text.

// GetConfig reads a saved setting. ok is false when it was never saved.
func (d *DB) GetConfig(ctx context.Context, key string) (value string, ok bool, err error) {
	err = d.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read setting %s: %w", key, err)
	}
	return value, true, nil
}

// SetConfig saves a setting, replacing what was saved.
func (d *DB) SetConfig(ctx context.Context, key, value string) error {
	return PutConfig(ctx, d, key, value, time.Now())
}

// DeleteConfig removes a saved setting, so the environment or the default
// applies again. Removing one that was never saved is no error.
func (d *DB) DeleteConfig(ctx context.Context, key string) error {
	return DropConfig(ctx, d, key)
}

// Every write of server_config goes through the functions below, in this
// package: a test of the console fails for SQL elsewhere that writes it.
// Each of them passes guard first, so a sign-in setting's key is written
// only with a proof of the sign-in settings check (decision P151d): the
// plain functions refuse those keys, the ones ending in Proved take the
// proof.

// guard refuses a sign-in setting's key without a proof.
func guard(p signinproof.Proof, key string) error {
	if signinproof.GuardedKey(key) {
		if err := signinproof.Require(p); err != nil {
			return fmt.Errorf("save setting %s: %w", key, err)
		}
	}
	return nil
}

// PutConfig saves a setting through q, the database or a transaction,
// replacing what was saved. A sign-in setting's key needs PutConfigProved.
func PutConfig(ctx context.Context, q Querier, key, value string, now time.Time) error {
	return PutConfigProved(ctx, q, signinproof.Proof{}, key, value, now)
}

// ClearConfig empties a setting that is not empty.
func (d *DB) ClearConfig(ctx context.Context, key string, now time.Time) error {
	if v, _, err := d.GetConfig(ctx, key); err != nil || v == "" {
		return err
	}
	return PutConfig(ctx, d, key, "", now)
}

// PutConfigProved is PutConfig with the proof a sign-in setting needs.
func PutConfigProved(ctx context.Context, q Querier, p signinproof.Proof, key, value string, now time.Time) error {
	if err := guard(p, key); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, TimeValue(now))
	if err != nil {
		return fmt.Errorf("save setting %s: %w", key, err)
	}
	return nil
}

// AddConfig saves a setting only when none is saved under its key.
func AddConfig(ctx context.Context, q Querier, key, value string, now time.Time) error {
	return AddConfigProved(ctx, q, signinproof.Proof{}, key, value, now)
}

// AddConfigProved is AddConfig with the proof a sign-in setting needs.
func AddConfigProved(ctx context.Context, q Querier, p signinproof.Proof, key, value string, now time.Time) error {
	if err := guard(p, key); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT (key) DO NOTHING`,
		key, value, TimeValue(now))
	if err != nil {
		return fmt.Errorf("save setting %s: %w", key, err)
	}
	return nil
}

// SwapConfig saves a setting only while it holds old, or while none is
// saved, and reports whether it did.
func SwapConfig(ctx context.Context, q Querier, key, old, value string, now time.Time) (bool, error) {
	return SwapConfigProved(ctx, q, signinproof.Proof{}, key, old, value, now)
}

// SwapConfigProved is SwapConfig with the proof a sign-in setting needs.
func SwapConfigProved(ctx context.Context, q Querier, p signinproof.Proof, key, old, value string, now time.Time) (bool, error) {
	if err := guard(p, key); err != nil {
		return false, err
	}
	res, err := q.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
		WHERE server_config.value = ?`, key, value, TimeValue(now), old)
	if err != nil {
		return false, fmt.Errorf("save setting %s: %w", key, err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// DropConfig removes a saved setting through q. Removing one that was
// never saved is no error.
func DropConfig(ctx context.Context, q Querier, key string) error {
	return DropConfigProved(ctx, q, signinproof.Proof{}, key)
}

// DropConfigProved is DropConfig with the proof a sign-in setting needs.
func DropConfigProved(ctx context.Context, q Querier, p signinproof.Proof, key string) error {
	if err := guard(p, key); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `DELETE FROM server_config WHERE key = ?`, key); err != nil {
		return fmt.Errorf("remove setting %s: %w", key, err)
	}
	return nil
}

// DropConfigIf removes a saved setting while it holds value, and reports
// whether it did.
func DropConfigIf(ctx context.Context, q Querier, key, value string) (bool, error) {
	if err := guard(signinproof.Proof{}, key); err != nil {
		return false, err
	}
	res, err := q.Exec(ctx, `DELETE FROM server_config WHERE key = ? AND value = ?`, key, value)
	if err != nil {
		return false, fmt.Errorf("remove setting %s: %w", key, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// LockConfig holds a saved setting until the transaction ends, so that one
// that reads it, changes it and saves it undoes no other's change. SQLite has
// one writer at a time anyway.
func LockConfig(ctx context.Context, tx *Tx, key string) error {
	if err := guard(signinproof.Proof{}, key); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE server_config SET updated_at = updated_at WHERE key = ?`, key); err != nil {
		return fmt.Errorf("lock setting %s: %w", key, err)
	}
	return nil
}

// AllConfig reads every saved setting.
func (d *DB) AllConfig(ctx context.Context) (map[string]string, error) {
	rows, err := d.Query(ctx, `SELECT key, value FROM server_config`)
	if err != nil {
		return nil, fmt.Errorf("read settings: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("read settings: %w", err)
		}
		out[k] = v
	}
	return out, rows.Err()
}
