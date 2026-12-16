// Package emailconfirm keeps the changes of an account's own e-mail
// address that wait for the person to confirm them. A person who types a
// new address under Your account does not get it at once: the server
// mails a link to the new address, and only that link makes it the
// account's address, as a confirmed one (authn.Account.EmailConfirmed).
// Until then the old address stays the account's.
//
// A link is the console address /confirm-email#<token>, built from the
// console address an admin set and never from the request, so the asker
// cannot send it to a site of theirs. The store keeps the SHA-256 of the
// token. A link works once and ends after Lifetime; a new change of the
// same account ends the older one.
package emailconfirm

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Lifetime is how long a link works.
const Lifetime = 24 * time.Hour

// Cooldown is the least time between two mails of one account.
const Cooldown = time.Minute

// Path is the console page that takes the token in its fragment.
const Path = "/confirm-email"

// ErrInvalid is a link that is unknown, used or expired.
var ErrInvalid = errors.New("emailconfirm: the link is unknown, used or expired")

// Pending is a change that waits for its link.
type Pending struct {
	AccountID int64
	Email     string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Create makes a link that gives the account the address, and ends the
// account's older ones. It returns the token and the link's end. A link
// sets how one signs in as the account, so it takes the proof of the
// account's own sign-in or the check's.
func Create(ctx context.Context, tx *store.Tx, proof signinproof.Proof, accountID int64, email string, now time.Time) (string, time.Time, error) {
	if err := signinproof.RequireOwnSignIn(proof, accountID); err != nil {
		return "", time.Time{}, err
	}
	token, err := auth.NewToken()
	if err != nil {
		return "", time.Time{}, err
	}
	if err := Cancel(ctx, tx, accountID); err != nil {
		return "", time.Time{}, err
	}
	end := now.Add(Lifetime)
	_, err = tx.Exec(ctx, `INSERT INTO email_confirmations (token_hash, account_id, email, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		auth.HashToken(token), accountID, email, store.TimeValue(now), store.TimeValue(end))
	return token, end, err
}

// ErrNotWaiting is an address that is neither the account's own nor one
// that waits for its link.
var ErrNotWaiting = errors.New("emailconfirm: the address is not the account's and waits for no link")

// Again makes a new link for an address the account has already, or one
// that waits for its link, and ends the older one: the mail again. It
// needs no proof, since the address was set or asked for with one.
func Again(ctx context.Context, tx *store.Tx, accountID int64, email string, now time.Time) (string, time.Time, error) {
	var n int
	if err := tx.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM accounts WHERE id = ? AND email = ? AND email <> '')
		+ (SELECT COUNT(*) FROM email_confirmations WHERE account_id = ? AND email = ? AND expires_at > ?)`,
		accountID, email, accountID, email, store.TimeValue(now)).Scan(&n); err != nil {
		return "", time.Time{}, err
	}
	if n == 0 {
		return "", time.Time{}, ErrNotWaiting
	}
	token, err := auth.NewToken()
	if err != nil {
		return "", time.Time{}, err
	}
	if err := Cancel(ctx, tx, accountID); err != nil {
		return "", time.Time{}, err
	}
	end := now.Add(Lifetime)
	_, err = tx.Exec(ctx, `INSERT INTO email_confirmations (token_hash, account_id, email, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		auth.HashToken(token), accountID, email, store.TimeValue(now), store.TimeValue(end))
	return token, end, err
}

// Cancel ends the account's change that waits.
func Cancel(ctx context.Context, q store.Querier, accountID int64) error {
	_, err := q.Exec(ctx, `DELETE FROM email_confirmations WHERE account_id = ?`, accountID)
	return err
}

// End ends the account's change that waits; the address stays. The row
// stays until housekeeping removes it, so LastSent still sees when its
// mail went out.
func End(ctx context.Context, q store.Querier, accountID int64, now time.Time) error {
	_, err := q.Exec(ctx, `UPDATE email_confirmations SET expires_at = ? WHERE account_id = ? AND expires_at > ?`,
		store.TimeValue(now), accountID, store.TimeValue(now))
	return err
}

// LastSent is when the account's newest link was made, used or not, ended
// or not; false when it has none. Cooldown counts from it.
func LastSent(ctx context.Context, q store.Querier, accountID int64) (time.Time, bool, error) {
	var created httpx.Time
	err := q.QueryRow(ctx, `SELECT created_at FROM email_confirmations WHERE account_id = ? ORDER BY id DESC LIMIT 1`, accountID).Scan(&created)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return created.Time, true, nil
}

// Of is the account's change that waits, false when there is none.
func Of(ctx context.Context, q store.Querier, accountID int64, now time.Time) (Pending, bool, error) {
	p := Pending{AccountID: accountID}
	var end, created httpx.Time
	err := q.QueryRow(ctx, `SELECT email, expires_at, created_at FROM email_confirmations WHERE account_id = ? AND expires_at > ?
		ORDER BY id DESC LIMIT 1`, accountID, store.TimeValue(now)).Scan(&p.Email, &end, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Pending{}, false, nil
	}
	if err != nil {
		return Pending{}, false, err
	}
	p.ExpiresAt, p.CreatedAt = end.Time, created.Time
	return p, true, nil
}

// Peek reads a live link without using it.
func Peek(ctx context.Context, q store.Querier, token string, now time.Time) (Pending, error) {
	if len(token) != 64 {
		return Pending{}, ErrInvalid
	}
	var p Pending
	var end, created httpx.Time
	err := q.QueryRow(ctx, `SELECT account_id, email, expires_at, created_at FROM email_confirmations WHERE token_hash = ? AND expires_at > ?`,
		auth.HashToken(token), store.TimeValue(now)).Scan(&p.AccountID, &p.Email, &end, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Pending{}, ErrInvalid
	}
	if err != nil {
		return Pending{}, err
	}
	p.ExpiresAt, p.CreatedAt = end.Time, created.Time
	return p, nil
}

// Take uses a live link: it is gone after. Of two requests with the same
// link only one gets it.
func Take(ctx context.Context, tx *store.Tx, token string, now time.Time) (Pending, error) {
	p, err := Peek(ctx, tx, token, now)
	if err != nil {
		return Pending{}, err
	}
	res, err := tx.Exec(ctx, `DELETE FROM email_confirmations WHERE token_hash = ?`, auth.HashToken(token))
	if err != nil {
		return Pending{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return Pending{}, ErrInvalid
	}
	return p, nil
}
