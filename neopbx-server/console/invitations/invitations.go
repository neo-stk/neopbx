// Package invitations keeps app invitations: a one-time code an admin hands
// to a new person, which the phone app redeems for its first sign-in and a
// browser uses to set the password (docs/app-sign-in.md, Invitation).
//
// An invitation is for one account, and only while that account is local,
// active, has never signed in and has neither a password nor a passkey of
// its own. Every read checks that again, so an invitation ends by itself
// when the person signs in, an admin sets a password link that gets used,
// or the account is disabled, and while the admin who made it may still
// manage the account. It works once, until its end (Lifetimes,
// DefaultLifetime), and a new invitation for the account replaces the open
// one. The store keeps only the SHA-256 of the secret. Every change of an
// invitation's state is in the audit log.
package invitations

import (
	"context"
	"database/sql"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Lifetimes are the hours an admin can choose; DefaultLifetime is the
// choice when none is given.
var Lifetimes = []int{1, 24, 72, 168}

// DefaultLifetime is how many hours an invitation works by default.
const DefaultLifetime = 24

// The states of an invitation as the API shows them.
const (
	StateOpen      = "open"
	StateUsed      = "used"
	StateWithdrawn = "withdrawn"
	StateReplaced  = "replaced"
	StateExpired   = "expired"
	// StateUnusable is an open invitation that its use would refuse now:
	// its maker no longer manages the account, or the account cannot take
	// an invitation any more (#836). It works again if that changes back,
	// until it is withdrawn, replaced or expires.
	StateUnusable = "unusable"
)

// The ways an invitation is used.
const (
	ViaApp     = "app"
	ViaBrowser = "browser"
)

// ErrInvalid is the answer for a secret that is unknown, used, withdrawn,
// replaced, expired, or whose account cannot take an invitation any more.
// Callers tell the person nothing about which.
var ErrInvalid = errors.New("invitations: the invitation does not work")

// The reasons an account cannot get an invitation.
var (
	ErrNotLocal    = errors.New("invitations: the account signs in through a directory or an identity provider")
	ErrDisabled    = errors.New("invitations: the account is disabled")
	ErrSignedIn    = errors.New("invitations: the account has signed in before")
	ErrHasPassword = errors.New("invitations: the account has a password")
	ErrHasPasskey  = errors.New("invitations: the account has a passkey")
	ErrLifetime    = errors.New("invitations: the lifetime is not one of Lifetimes")
)

// Invitation is one invitation as the API lists it.
type Invitation struct {
	ID          string      `json:"id"`
	State       string      `json:"state"`
	CreatedAt   httpx.Time  `json:"created_at"`
	ExpiresAt   httpx.Time  `json:"expires_at"`
	CreatedBy   string      `json:"created_by"`
	Mailed      bool        `json:"mailed"`
	EndedAt     *httpx.Time `json:"ended_at"`
	UsedVia     string      `json:"used_via"`
	UsedIP      string      `json:"used_ip"`
	UsedInstall string      `json:"used_install"`

	accountID     int64
	createdBy     sql.NullInt64
	expiredLogged bool
}

// AccountID is the invitation's account.
func (i Invitation) AccountID() int64 { return i.accountID }

// Eligible says why the account cannot get an invitation, nil when it can.
func Eligible(ctx context.Context, q store.Querier, a authn.Account) error {
	switch {
	case a.IdentitySource != authn.SourceLocal:
		return ErrNotLocal
	case a.Status != access.StatusActive:
		return ErrDisabled
	case !a.LastSignInAt.IsZero():
		return ErrSignedIn
	case a.PasswordHash != "":
		return ErrHasPassword
	}
	n, err := passkeys.Count(ctx, q, a.ID)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrHasPasskey
	}
	return nil
}

// ValidLifetime reports whether hours is one of Lifetimes.
func ValidLifetime(hours int) bool { return slices.Contains(Lifetimes, hours) }

const columns = `id, account_id, state, created_by, created_by_name, created_at, expires_at, mailed, ended_at, expired_logged,
	used_via, used_ip, used_install`

func scan(row interface{ Scan(...any) error }, now time.Time) (Invitation, error) {
	var inv Invitation
	var id int64
	var mailed, logged int
	var ended httpx.Time
	err := row.Scan(&id, &inv.accountID, &inv.State, &inv.createdBy, &inv.CreatedBy, &inv.CreatedAt, &inv.ExpiresAt, &mailed, &ended,
		&logged, &inv.UsedVia, &inv.UsedIP, &inv.UsedInstall)
	inv.ID, inv.Mailed, inv.expiredLogged = strconv.FormatInt(id, 10), mailed != 0, logged != 0
	if !ended.IsZero() {
		inv.EndedAt = &ended
	}
	if inv.State == StateOpen && !now.Before(inv.ExpiresAt.Time) {
		inv.State = StateExpired
		end := inv.ExpiresAt
		inv.EndedAt = &end
	}
	return inv, err
}

// New is what Create needs to know.
type New struct {
	Account authn.Account
	// By is the admin who makes it.
	By auditlog.Actor
	// Hours is one of Lifetimes.
	Hours int
	// Mail queues the invitation's mail in the same transaction and
	// reports whether it did; nil sends none.
	Mail func(secret string, inv Invitation) (bool, error)
}

// Create makes an invitation and ends the account's open one and any app
// session an earlier invitation made that still waits for its setup. It
// returns the secret, which is never stored, and the invitation.
//
// An invitation signs the app in as the account: for an account with a
// system role it needs proof (decision P151d).
func Create(ctx context.Context, tx *store.Tx, proof signinproof.Proof, n New, now time.Time) (string, Invitation, error) {
	if !ValidLifetime(n.Hours) {
		return "", Invitation{}, ErrLifetime
	}
	if err := access.ProvedFor(ctx, tx, proof, n.Account.ID); err != nil {
		return "", Invitation{}, err
	}
	// Lock the account against sign-ins and password changes.
	a, found, err := lockAccount(ctx, tx, n.Account.ID)
	if err != nil {
		return "", Invitation{}, err
	}
	if !found {
		return "", Invitation{}, ErrDisabled
	}
	if err := Eligible(ctx, tx, a); err != nil {
		return "", Invitation{}, err
	}
	if err := logExpired(ctx, tx, a.ID, now); err != nil {
		return "", Invitation{}, err
	}
	replaced, err := endOpen(ctx, tx, a.ID, StateReplaced, now)
	if err != nil {
		return "", Invitation{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM app_sessions WHERE account_id = ? AND setup_required = 1`, a.ID); err != nil {
		return "", Invitation{}, err
	}
	secret, err := auth.NewToken()
	if err != nil {
		return "", Invitation{}, err
	}
	var by any
	if n.By.ID != 0 {
		by = n.By.ID
	}
	end := now.Add(time.Duration(n.Hours) * time.Hour)
	id, err := tx.Insert(ctx, `INSERT INTO app_invitations (account_id, secret_hash, created_by, created_by_name, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)`, a.ID, auth.HashToken(secret), by, n.By.Name, store.TimeValue(now), store.TimeValue(end))
	if err != nil {
		return "", Invitation{}, err
	}
	inv, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM app_invitations WHERE id = ?`, id), now)
	if err != nil {
		return "", Invitation{}, err
	}
	if n.Mail != nil {
		if inv.Mailed, err = n.Mail(secret, inv); err != nil {
			return "", Invitation{}, err
		}
		if inv.Mailed {
			if err := setMailed(ctx, tx, id); err != nil {
				return "", Invitation{}, err
			}
		}
	}
	details := map[string]any{"invitation_id": strconv.FormatInt(id, 10), "expires_at": httpx.TimeOf(end), "hours": n.Hours,
		"mailed": inv.Mailed}
	if len(replaced) > 0 {
		details["replaced"] = replaced
	}
	if err := auditlog.Write(ctx, tx, n.By, auditlog.Entry{Action: "app_invitation.created", TargetType: "account",
		TargetID: strconv.FormatInt(a.ID, 10), Details: details}); err != nil {
		return "", Invitation{}, err
	}
	return secret, inv, nil
}

// setMailed records that the invitation's mail was queued.
func setMailed(ctx context.Context, tx *store.Tx, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE app_invitations SET mailed = 1 WHERE id = ?`, id)
	return err
}

func lockAccount(ctx context.Context, tx *store.Tx, id int64) (authn.Account, bool, error) {
	var got int64
	err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE id = ?`+tx.Pick("", " FOR UPDATE"), id).Scan(&got)
	if errors.Is(err, sql.ErrNoRows) {
		return authn.Account{}, false, nil
	}
	if err != nil {
		return authn.Account{}, false, err
	}
	return authn.GetAccount(ctx, tx, id)
}

// endOpen ends the account's open invitations that have not expired with
// state and returns their ids.
func endOpen(ctx context.Context, tx *store.Tx, account int64, state string, now time.Time) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM app_invitations WHERE account_id = ? AND state = 'open' AND expires_at > ?`,
		account, store.TimeValue(now))
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE app_invitations SET state = ?, ended_at = ? WHERE id = ?`, state, store.TimeValue(now), id); err != nil {
			return nil, err
		}
	}
	return ids, rows.Err()
}

// logExpired writes the audit entry of every invitation of the account
// that expired unused and has none yet.
func logExpired(ctx context.Context, q store.Querier, account int64, now time.Time) error {
	rows, err := q.Query(ctx, `SELECT id, expires_at FROM app_invitations WHERE account_id = ? AND state = 'open'
		AND expires_at <= ? AND expired_logged = 0`, account, store.TimeValue(now))
	if err != nil {
		return err
	}
	type expired struct {
		id  int64
		end httpx.Time
	}
	var list []expired
	for rows.Next() {
		var e expired
		if err := rows.Scan(&e.id, &e.end); err != nil {
			rows.Close()
			return err
		}
		list = append(list, e)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, e := range list {
		if _, err := q.Exec(ctx, `UPDATE app_invitations SET expired_logged = 1 WHERE id = ?`, e.id); err != nil {
			return err
		}
		if err := auditlog.Write(ctx, q, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "app_invitation.expired",
			TargetType: "account", TargetID: strconv.FormatInt(account, 10),
			Details: map[string]any{"invitation_id": strconv.FormatInt(e.id, 10), "expires_at": e.end}}); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ListLimit is how many invitations List answers, newest first.
const ListLimit = 20

// List answers the account's newest invitations, open ones first, and
// writes the audit entries of the ones that expired since the last look.
// An open invitation its use would refuse is StateUnusable: the list says
// what the code does now, so nobody hands out a dead one.
func List(ctx context.Context, db *store.DB, account int64, now time.Time) ([]Invitation, error) {
	if err := db.InTx(ctx, func(tx *store.Tx) error { return logExpired(ctx, tx, account, now) }); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM app_invitations WHERE account_id = ?
		ORDER BY CASE WHEN state = 'open' AND expires_at > ? THEN 0 ELSE 1 END, created_at DESC, id DESC LIMIT ?`,
		account, store.TimeValue(now), ListLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invitation{}
	for rows.Next() {
		inv, err := scan(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if out[i].State != StateOpen {
			continue
		}
		a, found, err := authn.GetAccount(ctx, db, account)
		if err != nil {
			return nil, err
		}
		ok := found
		if ok {
			if ok, err = works(ctx, db, out[i], a); err != nil {
				return nil, err
			}
		}
		if !ok {
			out[i].State = StateUnusable
		}
	}
	return out, nil
}

// works reports whether an open invitation's use would take it now: the
// account can still take an invitation and its maker still manages it.
func works(ctx context.Context, q store.Querier, inv Invitation, a authn.Account) (bool, error) {
	if err := Eligible(ctx, q, a); err != nil {
		if errors.Is(err, ErrNotLocal) || errors.Is(err, ErrDisabled) || errors.Is(err, ErrSignedIn) ||
			errors.Is(err, ErrHasPassword) || errors.Is(err, ErrHasPasskey) {
			return false, nil
		}
		return false, err
	}
	return makerReaches(ctx, q, inv, a.ID)
}

// Withdraw ends an open invitation of the account. It answers false when
// the account has no open invitation with that id.
func Withdraw(ctx context.Context, tx *store.Tx, account int64, id string, by auditlog.Actor, now time.Time) (bool, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		return false, nil
	}
	res, err := tx.Exec(ctx, `UPDATE app_invitations SET state = 'withdrawn', ended_at = ? WHERE id = ? AND account_id = ?
		AND state = 'open' AND expires_at > ?`, store.TimeValue(now), n, account, store.TimeValue(now))
	if err != nil {
		return false, err
	}
	if k, err := res.RowsAffected(); err != nil || k != 1 {
		return false, err
	}
	// The session the invitation may have made is not this one's: it was
	// used then. Sessions of older invitations ended when this one was made.
	return true, auditlog.Write(ctx, tx, by, auditlog.Entry{Action: "app_invitation.withdrawn", TargetType: "account",
		TargetID: strconv.FormatInt(account, 10), Details: map[string]any{"invitation_id": id}})
}

// Peek reads the open invitation of a secret and its account without
// using it. Any reason it does not work is ErrInvalid.
func Peek(ctx context.Context, q store.Querier, secret string, now time.Time) (Invitation, authn.Account, error) {
	if len(secret) != 64 {
		return Invitation{}, authn.Account{}, ErrInvalid
	}
	inv, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM app_invitations WHERE secret_hash = ?`, auth.HashToken(secret)), now)
	if errors.Is(err, sql.ErrNoRows) {
		return Invitation{}, authn.Account{}, ErrInvalid
	}
	if err != nil {
		return Invitation{}, authn.Account{}, err
	}
	if inv.State != StateOpen {
		return Invitation{}, authn.Account{}, ErrInvalid
	}
	a, found, err := authn.GetAccount(ctx, q, inv.accountID)
	if err != nil {
		return Invitation{}, authn.Account{}, err
	}
	if !found {
		return Invitation{}, authn.Account{}, ErrInvalid
	}
	ok, err := works(ctx, q, inv, a)
	if err != nil {
		return Invitation{}, authn.Account{}, err
	}
	if !ok {
		return Invitation{}, authn.Account{}, ErrInvalid
	}
	return inv, a, nil
}

// makerReaches reports whether the admin who made the invitation may still
// manage its account. Whoever holds the code becomes the account, so a code
// must not outlive the maker's reach: when the account got a role above the
// maker's after the invitation was made, or a place on a door's list the maker
// may not change, or the maker lost theirs, was disabled or deleted, the
// invitation does not work.
func makerReaches(ctx context.Context, q store.Querier, inv Invitation, account int64) (bool, error) {
	if !inv.createdBy.Valid {
		return false, nil
	}
	maker, err := access.Load(ctx, q, inv.createdBy.Int64)
	if errors.Is(err, access.ErrNoAccount) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	target, err := access.Load(ctx, q, account)
	if err != nil {
		return false, err
	}
	if !maker.CanManage(target, "account.edit") {
		return false, nil
	}
	beyond, err := access.DoorBeyond(ctx, q, maker, target)
	return !beyond, err
}

// Use is what Take records about the use.
type Use struct {
	Via     string
	IP      string
	Install string
}

// Take uses the invitation of a secret in tx: of two requests with the same
// secret only one gets it. It locks the account first, so a sign-in or a
// password change cannot slip in between. It writes app_invitation.used
// with the account as the actor.
func Take(ctx context.Context, tx *store.Tx, secret string, use Use, now time.Time) (Invitation, authn.Account, error) {
	inv, _, err := Peek(ctx, tx, secret, now)
	if err != nil {
		return Invitation{}, authn.Account{}, err
	}
	if _, _, err := lockAccount(ctx, tx, inv.accountID); err != nil {
		return Invitation{}, authn.Account{}, err
	}
	// Read again under the lock.
	inv, a, err := Peek(ctx, tx, secret, now)
	if err != nil {
		return Invitation{}, authn.Account{}, err
	}
	res, err := tx.Exec(ctx, `UPDATE app_invitations SET state = 'used', ended_at = ?, used_via = ?, used_ip = ?, used_install = ?
		WHERE id = ? AND state = 'open'`, store.TimeValue(now), use.Via, use.IP, use.Install, inv.ID)
	if err != nil {
		return Invitation{}, authn.Account{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		if err != nil {
			return Invitation{}, authn.Account{}, err
		}
		return Invitation{}, authn.Account{}, ErrInvalid
	}
	inv.State, inv.UsedVia, inv.UsedIP, inv.UsedInstall = StateUsed, use.Via, use.IP, use.Install
	end := httpx.TimeOf(now)
	inv.EndedAt = &end
	details := map[string]any{"invitation_id": inv.ID, "via": use.Via}
	if use.Install != "" {
		details["install"] = use.Install
	}
	err = auditlog.Write(ctx, tx, auditlog.Actor{ID: a.ID, Name: a.Username, Via: actorVia(use.Via), IP: use.IP},
		auditlog.Entry{Action: "app_invitation.used", TargetType: "account", TargetID: strconv.FormatInt(a.ID, 10), Details: details})
	return inv, a, err
}

func actorVia(via string) string {
	if via == ViaApp {
		return auditlog.ViaApp
	}
	return auditlog.ViaSession
}
