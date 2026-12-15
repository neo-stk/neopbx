// Package clicktocall pairs the browser extension with the server and
// gives it an API token made for one purpose: placing calls from its
// account's own extension (admintoken.PurposeClickToCall).
//
// The pairing follows the device flow of RFC 8628:
//
//  1. The extension makes a random poll secret and starts a pairing with
//     it (Start). It gets the pairing's id and a code of eight letters,
//     shows the code and opens the server's approval page.
//  2. The person signs in there, types the code and approves or denies
//     (Find, Decide). Only a code typed by someone who sees the
//     extension's screen approves it, so a link alone cannot pair.
//  3. The extension polls with the id and its secret (Poll). After an
//     approval the next poll makes the token and answers it, once; the
//     store keeps only the token's hash, as for every token.
//
// The store keeps the SHA-256 of the poll secret and of the code, never
// the values. A pairing lives PairingTTL; housekeeping deletes old rows.
package clicktocall

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/linktext"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Limits and times of a pairing.
const (
	// PairingTTL is how long a pairing waits for its approval.
	PairingTTL = 10 * time.Minute
	// PollInterval is how often the extension may ask, in seconds.
	PollInterval = 3
	// TokenLifetime is how long the extension's token works; then the
	// person pairs again.
	TokenLifetime = 365 * 24 * time.Hour
	// MaxClientName is the longest name of the browser or extension.
	MaxClientName = 80
	// CodeLength is the code's letters, without the dash.
	CodeLength = 8
	// VerificationPath is the console page where the person types the
	// code.
	VerificationPath = "/phone/click-to-call"
)

// Statuses of a pairing.
const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusDenied    = "denied"
	StatusDelivered = "delivered"
	// StatusExpired is what Poll answers for a pairing that ran out or
	// whose token was already given out; it is never stored.
	StatusExpired = "expired"
)

const (
	idLength = 16
	// idAlphabet leaves out letters people mix up, like the token ids.
	idAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"
	// codeAlphabet is RFC 8628's suggestion: consonants only, so a code
	// spells no word, and none that look alike.
	codeAlphabet = "BCDFGHJKLMNPQRSTVWXZ"
)

// secretShape is a poll secret: 32 to 128 characters of base64url.
var secretShape = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)

// The refusals.
var (
	ErrSecret     = errors.New("clicktocall: the poll secret must be 32 to 128 characters of base64url")
	ErrClientName = errors.New("clicktocall: the client needs a name of 1 to 80 characters")
	ErrCode       = errors.New("clicktocall: the code has the wrong form")
	ErrNotFound   = errors.New("clicktocall: no pending pairing with this code")
	ErrUnknown    = errors.New("clicktocall: no such pairing")
)

// Pairing is a pairing as the approval page shows it.
type Pairing struct {
	ID         string     `json:"id"`
	ClientName string     `json:"client_name"`
	ClientIP   string     `json:"client_ip"`
	Status     string     `json:"status"`
	CreatedAt  httpx.Time `json:"created_at"`
	ExpiresAt  httpx.Time `json:"expires_at"`
	// AccountID is who decided, 0 while pending.
	AccountID int64 `json:"-"`
}

// Store keeps pairings and makes the tokens.
type Store struct {
	db     *store.DB
	tokens *admintoken.Store
	now    func() time.Time
}

// NewStore returns a store on db; now nil is time.Now.
func NewStore(db *store.DB, tokens *admintoken.Store, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{db: db, tokens: tokens, now: now}
}

// NormalizeCode reads a code as people type it: any case, with spaces or
// a dash. It returns the eight letters, or ErrCode.
func NormalizeCode(s string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch {
		case r == ' ' || r == '-':
		case strings.ContainsRune(codeAlphabet, r):
			b.WriteRune(r)
		default:
			return "", ErrCode
		}
	}
	if b.Len() != CodeLength {
		return "", ErrCode
	}
	return b.String(), nil
}

// FormatCode writes a code as the extension shows it: "WDJB-MJHT".
func FormatCode(code string) string {
	if len(code) != CodeLength {
		return code
	}
	return code[:4] + "-" + code[4:]
}

// cleanName checks the client's name: trimmed, 1 to MaxClientName
// characters, no control characters.
func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxClientName || !utf8.ValidString(name) {
		return "", ErrClientName
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", ErrClientName
		}
	}
	return name, nil
}

// tokenPrefix starts the name of a pairing's token.
const tokenPrefix = "Click to call: "

// tokenName is the name of a pairing's token: the prefix and the client's
// name, cut in letters so it fits a token's name, without a part that
// holds a link. A name the server builds is cleaned, never refused, so the
// pairing never fails on it (decisions P151b, P151c).
func tokenName(client string) string {
	runes := []rune(client)
	if room := admintoken.MaxNameLength - utf8.RuneCountInString(tokenPrefix); len(runes) > room {
		runes = runes[:room]
	}
	return linktext.FreeName(tokenPrefix+strings.TrimSpace(string(runes)), "Click to call")
}

// Started is what Start answers: the pairing and its code, formatted.
type Started struct {
	Pairing Pairing
	Code    string
}

// Start begins a pairing for the poll secret the extension made.
func (s *Store) Start(ctx context.Context, secret, clientName, ip string) (Started, error) {
	if !secretShape.MatchString(secret) {
		return Started{}, ErrSecret
	}
	name, err := cleanName(clientName)
	if err != nil {
		return Started{}, err
	}
	now := s.now()
	expires := now.Add(PairingTTL)
	// A code that some other pairing holds is taken again; with 20^8
	// codes and pairings that live minutes this is rare.
	for range 5 {
		id, err := auth.RandomText(idLength, idAlphabet)
		if err != nil {
			return Started{}, err
		}
		code, err := auth.RandomText(CodeLength, codeAlphabet)
		if err != nil {
			return Started{}, err
		}
		// An old row with this code would block the unique index: make
		// room for codes of pairings that ran out, and take another code
		// when a live pairing holds this one
		if _, err := s.db.Exec(ctx, `DELETE FROM click_to_call_pairings WHERE code_hash = ? AND expires_at < ?`,
			auth.HashToken(code), store.TimeValue(now)); err != nil {
			return Started{}, err
		}
		var taken int
		if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM click_to_call_pairings WHERE code_hash = ? OR public_id = ?`,
			auth.HashToken(code), id).Scan(&taken); err != nil {
			return Started{}, err
		}
		if taken > 0 {
			continue
		}
		if _, err = s.db.Exec(ctx, `INSERT INTO click_to_call_pairings (public_id, secret_hash, code_hash, client_name, client_ip, status, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, auth.HashToken(secret), auth.HashToken(code), name, ip, StatusPending,
			store.TimeValue(now), store.TimeValue(expires)); err != nil {
			return Started{}, err
		}
		return Started{
			Pairing: Pairing{ID: id, ClientName: name, ClientIP: ip, Status: StatusPending,
				CreatedAt: httpx.TimeOf(now), ExpiresAt: httpx.TimeOf(expires)},
			Code: FormatCode(code),
		}, nil
	}
	return Started{}, errors.New("clicktocall: no free code after five tries")
}

const columns = `public_id, client_name, client_ip, status, created_at, expires_at, COALESCE(account_id, 0)`

func scan(row interface{ Scan(...any) error }) (Pairing, error) {
	var p Pairing
	err := row.Scan(&p.ID, &p.ClientName, &p.ClientIP, &p.Status, &p.CreatedAt, &p.ExpiresAt, &p.AccountID)
	return p, err
}

// Find returns the pending pairing of a code, ErrNotFound when there is
// none or it ran out.
func (s *Store) Find(ctx context.Context, code string) (Pairing, error) {
	c, err := NormalizeCode(code)
	if err != nil {
		return Pairing{}, err
	}
	p, err := scan(s.db.QueryRow(ctx, `SELECT `+columns+` FROM click_to_call_pairings WHERE code_hash = ? AND status = ? AND expires_at > ?`,
		auth.HashToken(c), StatusPending, store.TimeValue(s.now())))
	if errors.Is(err, sql.ErrNoRows) {
		return Pairing{}, ErrNotFound
	}
	return p, err
}

// Decide approves or denies the pending pairing of a code for the
// account, in the caller's transaction so the audit entry goes with it.
func (s *Store) Decide(ctx context.Context, tx *store.Tx, code string, accountID int64, approve bool) (Pairing, error) {
	c, err := NormalizeCode(code)
	if err != nil {
		return Pairing{}, err
	}
	now := s.now()
	status := StatusDenied
	if approve {
		status = StatusApproved
	}
	res, err := tx.Exec(ctx, `UPDATE click_to_call_pairings SET status = ?, account_id = ?, decided_at = ?
		WHERE code_hash = ? AND status = ? AND expires_at > ?`, status, accountID, store.TimeValue(now),
		auth.HashToken(c), StatusPending, store.TimeValue(now))
	if err != nil {
		return Pairing{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Pairing{}, ErrNotFound
	}
	p, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM click_to_call_pairings WHERE code_hash = ?`, auth.HashToken(c)))
	if err != nil {
		return Pairing{}, err
	}
	return p, nil
}

// Polled is what Poll answers.
type Polled struct {
	Status string
	// Token is the full token, only in the answer that delivers it.
	Token     string
	TokenInfo admintoken.Token
	Pairing   Pairing
}

// Poll answers the state of a pairing to the extension that holds its
// secret. The first poll after an approval makes the token and answers
// it; every later one answers StatusExpired. An unknown id and a wrong
// secret are both ErrUnknown.
func (s *Store) Poll(ctx context.Context, id, secret string) (Polled, error) {
	if !secretShape.MatchString(secret) {
		return Polled{}, ErrUnknown
	}
	var hash string
	var p Pairing
	row := s.db.QueryRow(ctx, `SELECT `+columns+`, secret_hash FROM click_to_call_pairings WHERE public_id = ?`, id)
	err := row.Scan(&p.ID, &p.ClientName, &p.ClientIP, &p.Status, &p.CreatedAt, &p.ExpiresAt, &p.AccountID, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		subtle.ConstantTimeCompare([]byte(auth.HashToken(secret)), []byte(auth.HashToken(secret+"x")))
		return Polled{}, ErrUnknown
	}
	if err != nil {
		return Polled{}, err
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(auth.HashToken(secret))) != 1 {
		return Polled{}, ErrUnknown
	}
	now := s.now()
	switch {
	case p.Status == StatusDelivered:
		return Polled{Status: StatusExpired, Pairing: p}, nil
	case p.Status == StatusDenied:
		return Polled{Status: StatusDenied, Pairing: p}, nil
	case !now.Before(p.ExpiresAt.Time):
		// Pending or approved, a pairing that ran out gives no token
		return Polled{Status: StatusExpired, Pairing: p}, nil
	case p.Status == StatusPending:
		return Polled{Status: StatusPending, Pairing: p}, nil
	}
	// Approved: claim it, so two polls at once make one token
	res, err := s.db.Exec(ctx, `UPDATE click_to_call_pairings SET status = ? WHERE public_id = ? AND status = ? AND expires_at > ?`,
		StatusDelivered, id, StatusApproved, store.TimeValue(now))
	if err != nil {
		return Polled{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Polled{Status: StatusExpired, Pairing: p}, nil
	}
	full, tok, err := s.tokens.Create(ctx, admintoken.New{
		AccountID: p.AccountID, Name: tokenName(p.ClientName),
		Purpose: admintoken.PurposeClickToCall, ExpiresAt: now.Add(TokenLifetime),
	})
	if err != nil {
		_, _ = s.db.Exec(ctx, `UPDATE click_to_call_pairings SET status = ? WHERE public_id = ?`, StatusApproved, id)
		return Polled{}, fmt.Errorf("clicktocall: make the token: %w", err)
	}
	if _, err := s.db.Exec(ctx, `UPDATE click_to_call_pairings SET token_id = ? WHERE public_id = ?`, tok.ID, id); err != nil {
		return Polled{}, err
	}
	p.Status = StatusDelivered
	return Polled{Status: StatusDelivered, Token: full, TokenInfo: tok, Pairing: p}, nil
}
