package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
// package: a test of the console fails for SQL elsewhere that writes it,
// so it can see from the keys a function names which settings it changes
// (console/signin_settings_routes_test.go).

// PutConfig saves a setting through q, the database or a transaction,
// replacing what was saved.
func PutConfig(ctx context.Context, q Querier, key, value string, now time.Time) error {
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
	if _, err := q.Exec(ctx, `DELETE FROM server_config WHERE key = ?`, key); err != nil {
		return fmt.Errorf("remove setting %s: %w", key, err)
	}
	return nil
}

// DropConfigIf removes a saved setting while it holds value, and reports
// whether it did.
func DropConfigIf(ctx context.Context, q Querier, key, value string) (bool, error) {
	res, err := q.Exec(ctx, `DELETE FROM server_config WHERE key = ? AND value = ?`, key, value)
	if err != nil {
		return false, fmt.Errorf("remove setting %s: %w", key, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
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
