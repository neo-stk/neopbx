// Package passkeys keeps the passkeys and security keys of accounts
// (WebAuthn credentials) and runs the browser ceremonies that add one and
// sign in with one.
//
// A passkey is a second factor next to the authenticator app, and it
// signs in without a password when the authenticator verified the person
// (a PIN, a fingerprint, the device's screen lock) and keeps the
// credential (a discoverable credential). The table passkeys keeps one row
// per credential: the account, the name the person gave it, the relying
// party it was made for, and the credential record of the WebAuthn
// library as JSON. No secret is stored: the private key never leaves the
// authenticator.
//
// passkey_user_handles gives every account a random user handle, which
// the authenticator keeps with a discoverable credential and hands back
// at a sign-in without a username.
//
// A ceremony runs in two requests: the options (a challenge), then the
// authenticator's answer. Between them the challenge waits in
// passkey_ceremonies under a random token the browser sends back, with
// what it is for, the account, the address and what it is bound to (the
// session that adds a passkey or steps up, the sign-in challenge of a
// second step). A ceremony works once, for CeremonyLifetime.
package passkeys

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// MaxPerAccount is how many passkeys one account may have.
const MaxPerAccount = 20

// MaxNameLength is the longest name of a passkey, in characters.
const MaxNameLength = 64

// Errors the routes answer with their own text.
var (
	// ErrNotFound is a passkey that does not exist or is another account's.
	ErrNotFound = errors.New("passkeys: passkey not found")
	// ErrTooMany is an account that has MaxPerAccount passkeys already.
	ErrTooMany = errors.New("passkeys: too many passkeys")
	// ErrBadName is a name that is empty, too long or has control
	// characters.
	ErrBadName = errors.New("passkeys: name not allowed")
	// ErrKnown is a credential that is registered already.
	ErrKnown = errors.New("passkeys: passkey registered already")
)

// Passkey is a stored credential as the API lists it.
type Passkey struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// RPID is the domain the passkey was made for. It signs in only there.
	RPID string `json:"rp_id"`
	// Passwordless says the passkey signs in without a password.
	Passwordless bool `json:"passwordless"`
	// Synced says the passkey is backed up by its provider (a password
	// manager, the phone's account); a security key is not.
	Synced     bool        `json:"synced"`
	CreatedAt  httpx.Time  `json:"created_at"`
	LastUsedAt *httpx.Time `json:"last_used_at"`

	id           int64
	accountID    int64
	credentialID string
	record       webauthn.Credential
}

// Store reads and writes passkeys.
type Store struct {
	db  *store.DB
	now func() time.Time
}

// New returns a Store on db. A nil now is time.Now.
func New(db *store.DB, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{db: db, now: now}
}

// CleanName returns the name trimmed, or ErrBadName.
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength || !utf8.ValidString(name) {
		return "", ErrBadName
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return "", ErrBadName
		}
	}
	return name, nil
}

const columns = `id, account_id, credential_id, rp_id, name, record, passwordless, created_at, last_used_at`

func scan(s interface{ Scan(...any) error }) (*Passkey, error) {
	var (
		p            Passkey
		record       string
		passwordless int64
		lastUsed     httpx.Time
	)
	if err := s.Scan(&p.id, &p.accountID, &p.credentialID, &p.RPID, &p.Name, &record, &passwordless, &p.CreatedAt, &lastUsed); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(record), &p.record); err != nil {
		return nil, fmt.Errorf("passkeys: read the record of passkey %d: %w", p.id, err)
	}
	p.ID = fmt.Sprint(p.id)
	p.Passwordless = passwordless != 0
	p.Synced = p.record.Flags.BackupEligible
	if !lastUsed.IsZero() {
		p.LastUsedAt = &lastUsed
	}
	return &p, nil
}

// List returns the account's passkeys, oldest first.
func List(ctx context.Context, q store.Querier, accountID int64) ([]Passkey, error) {
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM passkeys WHERE account_id = ? ORDER BY id`, accountID)
	if err != nil {
		return nil, fmt.Errorf("passkeys: list: %w", err)
	}
	defer rows.Close()
	out := []Passkey{}
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// Count returns how many passkeys the account has.
func Count(ctx context.Context, q store.Querier, accountID int64) (int, error) {
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM passkeys WHERE account_id = ?`, accountID).Scan(&n); err != nil {
		return 0, fmt.Errorf("passkeys: count: %w", err)
	}
	return n, nil
}

// Get returns one passkey of the account, or ErrNotFound.
func Get(ctx context.Context, q store.Querier, accountID, id int64) (*Passkey, error) {
	p, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM passkeys WHERE id = ? AND account_id = ?`, id, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// Rename gives a passkey of the account a new name.
func Rename(ctx context.Context, q store.Querier, accountID, id int64, name string) (*Passkey, error) {
	name, err := CleanName(name)
	if err != nil {
		return nil, err
	}
	res, err := q.Exec(ctx, `UPDATE passkeys SET name = ? WHERE id = ? AND account_id = ?`, name, id, accountID)
	if err != nil {
		return nil, fmt.Errorf("passkeys: rename: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return Get(ctx, q, accountID, id)
}

// Remove deletes a passkey of the account and returns it as it was.
//
// The passkeys of an account with a system role need proof to change
// (decision P151d).
func Remove(ctx context.Context, q store.Querier, proof signinproof.Proof, accountID, id int64) (*Passkey, error) {
	if err := access.ProvedForOwnSignIn(ctx, q, proof, accountID); err != nil {
		return nil, err
	}
	p, err := Get(ctx, q, accountID, id)
	if err != nil {
		return nil, err
	}
	res, err := q.Exec(ctx, `DELETE FROM passkeys WHERE id = ? AND account_id = ?`, id, accountID)
	if err != nil {
		return nil, fmt.Errorf("passkeys: remove: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return p, nil
}

// RemoveAll deletes every passkey of the account and returns how many
// there were. An admin's removal of the account's second factor calls it.
func RemoveAll(ctx context.Context, q store.Querier, proof signinproof.Proof, accountID int64) (int, error) {
	if err := access.ProvedForOwnSignIn(ctx, q, proof, accountID); err != nil {
		return 0, err
	}
	res, err := q.Exec(ctx, `DELETE FROM passkeys WHERE account_id = ?`, accountID)
	if err != nil {
		return 0, fmt.Errorf("passkeys: remove all: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// handle returns the account's user handle, made on first use.
func (s *Store) handle(ctx context.Context, accountID int64) ([]byte, error) {
	var text string
	err := s.db.QueryRow(ctx, `SELECT handle FROM passkey_user_handles WHERE account_id = ?`, accountID).Scan(&text)
	if err == nil {
		return decode(text)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("passkeys: read the user handle: %w", err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO passkey_user_handles (account_id, handle) VALUES (?, ?) ON CONFLICT (account_id) DO NOTHING`,
		accountID, encode(raw)); err != nil {
		return nil, fmt.Errorf("passkeys: store the user handle: %w", err)
	}
	// Of two requests that made one at once, the stored one counts
	if err := s.db.QueryRow(ctx, `SELECT handle FROM passkey_user_handles WHERE account_id = ?`, accountID).Scan(&text); err != nil {
		return nil, fmt.Errorf("passkeys: read the user handle: %w", err)
	}
	return decode(text)
}

// accountOfHandle returns the account of a user handle, 0 for none.
func (s *Store) accountOfHandle(ctx context.Context, handle []byte) (int64, error) {
	var id int64
	err := s.db.QueryRow(ctx, `SELECT account_id FROM passkey_user_handles WHERE handle = ?`, encode(handle)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("passkeys: look up the user handle: %w", err)
	}
	return id, nil
}

// byCredentialID returns the passkey with this credential id, or
// ErrNotFound.
func (s *Store) byCredentialID(ctx context.Context, credentialID []byte) (*Passkey, error) {
	p, err := scan(s.db.QueryRow(ctx, `SELECT `+columns+` FROM passkeys WHERE credential_id = ?`, encode(credentialID)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// NewPasskey is a credential that passed registration, to be stored with Add.
type NewPasskey struct {
	AccountID    int64
	RPID         string
	Name         string
	Passwordless bool
	credential   *webauthn.Credential
}

// Add stores a new credential on q, usually the transaction that also
// turns the second factor on and writes the audit entry.
func Add(ctx context.Context, q store.Querier, proof signinproof.Proof, n NewPasskey, now time.Time) (*Passkey, error) {
	if err := access.ProvedForOwnSignIn(ctx, q, proof, n.AccountID); err != nil {
		return nil, err
	}
	if n.credential == nil {
		return nil, errors.New("passkeys: no credential")
	}
	record, err := json.Marshal(n.credential)
	if err != nil {
		return nil, err
	}
	count, err := Count(ctx, q, n.AccountID)
	if err != nil {
		return nil, err
	}
	if count >= MaxPerAccount {
		return nil, ErrTooMany
	}
	var known int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM passkeys WHERE credential_id = ?`, encode(n.credential.ID)).Scan(&known); err != nil {
		return nil, err
	}
	if known > 0 {
		return nil, ErrKnown
	}
	flag := 0
	if n.Passwordless {
		flag = 1
	}
	id, err := q.Insert(ctx, `INSERT INTO passkeys (account_id, credential_id, rp_id, name, record, passwordless, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, n.AccountID, encode(n.credential.ID), n.RPID, n.Name, string(record), flag, store.TimeValue(now))
	if err != nil {
		return nil, fmt.Errorf("passkeys: add: %w", err)
	}
	// An authenticator app still being set up was begun with less proof than
	// the account asks for from now on: it starts again
	if _, err := q.Exec(ctx, `UPDATE accounts SET totp_pending_secret = '' WHERE id = ?`, n.AccountID); err != nil {
		return nil, fmt.Errorf("passkeys: add: %w", err)
	}
	return Get(ctx, q, n.AccountID, id)
}

// used notes a sign-in with the passkey: the new record (sign counter,
// flags) and the time.
func (s *Store) used(ctx context.Context, p *Passkey, cred *webauthn.Credential) error {
	record, err := json.Marshal(cred)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, `UPDATE passkeys SET record = ?, last_used_at = ? WHERE id = ?`, string(record), store.TimeValue(s.now()), p.id); err != nil {
		return fmt.Errorf("passkeys: note the sign-in: %w", err)
	}
	return nil
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func decode(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }
