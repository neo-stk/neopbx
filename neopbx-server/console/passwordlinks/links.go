// Package passwordlinks keeps the one-time links that set an account's
// password: an admin makes one for a new account or a forgotten password,
// and the person opens it and chooses a password. Until mail
// is set up the admin gets the link and passes it on; with mail the link
// can also go to the account's address (console/securitymail). A person
// can ask for a link on the sign-in page (CreateReset): it lives
// ResetLifetime, and it is mailed only, never shown.
//
// A link is the console address /set-password#<token>; the token is in
// the fragment, so it reaches no server log and no Referer. The store
// keeps the SHA-256 of the token. A link works once and ends after
// Lifetime; a new link for the same account ends the older ones.
//
// Whoever holds a link an admin made becomes the account, so the link
// works only while its maker may still manage the account: every read
// checks that the maker exists, is active and still holds the permission
// the link was made with over the account, at its rank and departments of
// now. A link the person asked for has no maker and no such check.
package passwordlinks

import (
	"context"
	"database/sql"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Lifetime is how long a link an admin makes works, ResetLifetime one the
// person asked for on the sign-in page.
const (
	Lifetime      = 72 * time.Hour
	ResetLifetime = time.Hour
)

// Path is the console page that takes the token in its fragment.
const Path = "/set-password"

// ErrInvalid is the error for a link that is unknown, used or expired, or
// whose maker may no longer manage the account. Callers tell the person
// nothing about which.
var ErrInvalid = errors.New("passwordlinks: the link is unknown, used or expired")

// The permissions a link is made with: account.edit for a link of an
// existing account, account.create for the first link of a new one.
const (
	MadeWithEdit   = "account.edit"
	MadeWithCreate = "account.create"
)

// ErrMaker is Create's error for a maker without an account or with
// another permission than MadeWithEdit or MadeWithCreate.
var ErrMaker = errors.New("passwordlinks: a link needs a maker and the permission it is made with")

// Create makes a link for the account and ends its older ones. by is the
// account of the admin who makes it (for an API token, the token's
// account), permission is MadeWithEdit or MadeWithCreate. It returns the
// token and the link's end.
//
// A link signs one in as the account: for an account with a system role
// it needs proof (decision P151d).
func Create(ctx context.Context, tx *store.Tx, proof signinproof.Proof, accountID, by int64, permission string, now time.Time) (string, time.Time, error) {
	if by == 0 || (permission != MadeWithEdit && permission != MadeWithCreate) {
		return "", time.Time{}, ErrMaker
	}
	return create(ctx, tx, proof, accountID, by, permission, now, Lifetime)
}

// CreateReset makes the link a person asked for on the sign-in page.
// It goes only to the account's own address.
func CreateReset(ctx context.Context, tx *store.Tx, accountID int64, now time.Time) (string, time.Time, error) {
	return create(ctx, tx, signinproof.Server(signinproof.PasswordLink), accountID, 0, "", now, ResetLifetime)
}

// RecentReset reports whether the account got a link it asked for since
// the given time, so a flood of requests sends one mail.
func RecentReset(ctx context.Context, q store.Querier, accountID int64, since time.Time) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM password_links WHERE account_id = ? AND maker_permission = '' AND created_at > ?`,
		accountID, store.TimeValue(since)).Scan(&n)
	return n > 0, err
}

func create(ctx context.Context, tx *store.Tx, proof signinproof.Proof, accountID, createdBy int64, permission string, now time.Time,
	lifetime time.Duration) (string, time.Time, error) {
	if err := access.ProvedFor(ctx, tx, proof, accountID); err != nil {
		return "", time.Time{}, err
	}
	token, err := auth.NewToken()
	if err != nil {
		return "", time.Time{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM password_links WHERE account_id = ? AND used_at IS NULL`, accountID); err != nil {
		return "", time.Time{}, err
	}
	var by any
	if createdBy != 0 {
		by = createdBy
	}
	end := now.Add(lifetime)
	_, err = tx.Exec(ctx, `INSERT INTO password_links (token_hash, account_id, created_by, maker_permission, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)`, auth.HashToken(token), accountID, by, permission, store.TimeValue(now), store.TimeValue(end))
	return token, end, err
}

// Peek reads the account of a live link without using it.
func Peek(ctx context.Context, q store.Querier, token string, now time.Time) (int64, error) {
	id, _, err := PeekEnd(ctx, q, token, now)
	return id, err
}

// PeekEnd is Peek with the link's end.
func PeekEnd(ctx context.Context, q store.Querier, token string, now time.Time) (int64, time.Time, error) {
	if len(token) != 64 {
		return 0, time.Time{}, ErrInvalid
	}
	var id int64
	var end httpx.Time
	var by sql.NullInt64
	var permission string
	err := q.QueryRow(ctx, `SELECT account_id, expires_at, created_by, maker_permission FROM password_links
		WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
		auth.HashToken(token), store.TimeValue(now)).Scan(&id, &end, &by, &permission)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, ErrInvalid
	}
	if err != nil {
		return 0, time.Time{}, err
	}
	if permission != "" {
		ok, err := makerReaches(ctx, q, by, permission, id)
		if err != nil {
			return 0, time.Time{}, err
		}
		if !ok {
			return 0, time.Time{}, ErrInvalid
		}
	}
	return id, end.Time, nil
}

// makerReaches reports whether the admin who made a link may still manage
// its account with the permission it was made with: when the account got
// a role at or above the maker's, moved to a department outside the
// maker's reach, or on a door's list the maker may not change, or the
// maker lost the permission, was disabled or deleted, the link does not work.
func makerReaches(ctx context.Context, q store.Querier, by sql.NullInt64, permission string, account int64) (bool, error) {
	if !by.Valid {
		return false, nil
	}
	maker, err := access.Load(ctx, q, by.Int64)
	if errors.Is(err, access.ErrNoAccount) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	target, err := access.Load(ctx, q, account)
	if errors.Is(err, access.ErrNoAccount) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !maker.CanManage(target, permission) {
		return false, nil
	}
	beyond, err := access.OpensDoorBeyond(ctx, q, maker, account)
	return !beyond, err
}

// Use marks a live link used and returns its account. Of two requests
// with the same link only one gets it.
func Use(ctx context.Context, tx *store.Tx, token string, now time.Time) (int64, error) {
	id, err := Peek(ctx, tx, token, now)
	if err != nil {
		return 0, err
	}
	res, err := tx.Exec(ctx, `UPDATE password_links SET used_at = ? WHERE token_hash = ? AND used_at IS NULL`,
		store.TimeValue(now), auth.HashToken(token))
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return 0, ErrInvalid
	}
	return id, nil
}
