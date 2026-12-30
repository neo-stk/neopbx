package pictures

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Where a picture came from.
const (
	SourceUpload    = "upload"    // the person's own
	SourceAdmin     = "admin"     // an admin set it on the person's page
	SourceProvider  = "provider"  // the sign-in provider's picture claim
	SourceDirectory = "directory" // the photo of the directory entry
)

// Row is an account's picture row. Version is "" when the person has no
// picture.
type Row struct {
	AccountID   int64
	Source      string
	Version     string
	ContentType string
	SourceRef   string
}

// Own reports a picture a person or an admin set, which wins over the
// provider's and the directory's.
func (r Row) Own() bool {
	return r.Version != "" && (r.Source == SourceUpload || r.Source == SourceAdmin)
}

// Get reads an account's row; false when it has none.
func Get(ctx context.Context, q store.Querier, accountID int64) (Row, bool, error) {
	r := Row{AccountID: accountID}
	err := q.QueryRow(ctx, `SELECT source, version, content_type, source_ref FROM account_pictures WHERE account_id = ?`, accountID).
		Scan(&r.Source, &r.Version, &r.ContentType, &r.SourceRef)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// Data reads one size of an account's picture; large unless small is set.
// false when the account has no picture.
func Data(ctx context.Context, q store.Querier, accountID int64, small bool) ([]byte, Row, bool, error) {
	r := Row{AccountID: accountID}
	var data []byte
	col := "large"
	if small {
		col = "small"
	}
	err := q.QueryRow(ctx, `SELECT source, version, content_type, `+col+` FROM account_pictures WHERE account_id = ? AND version <> ''`, accountID).
		Scan(&r.Source, &r.Version, &r.ContentType, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, r, false, nil
	}
	return data, r, err == nil, err
}

// Versions are the accounts with a picture and its version.
func Versions(ctx context.Context, q store.Querier) (map[int64]string, error) {
	rows, err := q.Query(ctx, `SELECT account_id, version FROM account_pictures WHERE version <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var v string
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}

// Put stores a picture of a source, keeping the row's source_ref unless
// ref is set.
func Put(ctx context.Context, q store.Querier, accountID int64, source string, p Picture, ref string, now time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO account_pictures (account_id, source, version, content_type, small, large, source_ref, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (account_id) DO UPDATE SET source = excluded.source, version = excluded.version, content_type = excluded.content_type,
		small = excluded.small, large = excluded.large,
		source_ref = CASE WHEN excluded.source_ref <> '' THEN excluded.source_ref ELSE account_pictures.source_ref END,
		updated_at = excluded.updated_at`,
		accountID, source, p.Version, p.ContentType, p.Small, p.Large, ref, store.TimeValue(now))
	return err
}

// Remove takes an account's picture away. The row and its source_ref
// stay, so the provider's picture the person removed is not taken again
// until it changes. It reports whether there was a picture.
func Remove(ctx context.Context, q store.Querier, accountID int64, now time.Time) (bool, error) {
	res, err := q.Exec(ctx, `UPDATE account_pictures SET source = '', version = '', content_type = '', small = NULL, large = NULL,
		updated_at = ? WHERE account_id = ? AND version <> ''`, store.TimeValue(now), accountID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// drop takes an account's picture away when it is from source, and
// forgets what was seen of it. It reports whether there was one.
func drop(ctx context.Context, q store.Querier, accountID int64, source string, now time.Time) (bool, error) {
	res, err := q.Exec(ctx, `UPDATE account_pictures SET source = '', version = '', content_type = '', small = NULL, large = NULL,
		source_ref = '', updated_at = ? WHERE account_id = ? AND source = ? AND version <> ''`, store.TimeValue(now), accountID, source)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RemoveTaken takes away every picture that came from the provider or the
// directory and forgets what was seen, for when the system stops taking
// them. It answers how many went.
func RemoveTaken(ctx context.Context, q store.Querier, now time.Time) (int64, error) {
	res, err := q.Exec(ctx, `UPDATE account_pictures SET source = '', version = '', content_type = '', small = NULL, large = NULL,
		source_ref = '', updated_at = ? WHERE source IN (?, ?)`, store.TimeValue(now), SourceProvider, SourceDirectory)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// remember records the ref of a provider or directory picture without
// taking it (the person's own picture wins, or it was refused).
func remember(ctx context.Context, q store.Querier, accountID int64, ref string, now time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO account_pictures (account_id, source_ref, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (account_id) DO UPDATE SET source_ref = excluded.source_ref`, accountID, ref, store.TimeValue(now))
	return err
}

// Ref names a provider's or a directory's picture: the source and a hash
// of the claim or the bytes.
func Ref(source string, value []byte) string {
	sum := sha256.Sum256(value)
	return source + ":" + hex.EncodeToString(sum[:16])
}

// OnWebsites reports whether a person agreed that visitors of the
// company's websites see their picture (docs/live-chat.md).
func OnWebsites(ctx context.Context, q store.Querier, accountID int64) (bool, error) {
	var on int
	err := q.QueryRow(ctx, `SELECT picture_on_websites FROM accounts WHERE id = ?`, accountID).Scan(&on)
	return on != 0, err
}

// SetOnWebsites keeps what the person said.
func SetOnWebsites(ctx context.Context, q store.Querier, accountID int64, on bool) error {
	v := 0
	if on {
		v = 1
	}
	_, err := q.Exec(ctx, `UPDATE accounts SET picture_on_websites = ? WHERE id = ?`, v, accountID)
	return err
}
