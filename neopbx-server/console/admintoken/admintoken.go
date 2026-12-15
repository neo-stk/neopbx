// Package admintoken keeps the API tokens: named tokens a signed-in person
// makes for scripts, the command line and the MCP server.
//
// A token is "npt_", a public id of 12 characters, "_" and a secret of 40
// letters and digits:
//
//	npt_<id>_<secret>
//
// .github/gitleaks.toml finds tokens of this form in code and logs. The
// store keeps the SHA-256 of the whole token; the token is shown once.
// It is read only from "Authorization: Bearer <token>", never from an
// address, a form or a cookie, and it never gets a session.
//
// A token acts as its creator, with less:
//
//   - a full token follows its creator: at each use it may do what the
//     creator may do then;
//   - a scoped token holds a set of permissions chosen at creation, each
//     one the creator held then; at each use a permission counts only
//     while the creator still holds it;
//   - a read-only token makes GET and HEAD requests only;
//   - a token made for one purpose (PurposeClickToCall) holds no
//     permissions and reaches only the few routes of that purpose
//     (authn.Access says which);
//   - a token of a disabled or deleted account, a revoked one and an
//     expired one are refused;
//   - routes that change the signed-in account's own sign-in (password,
//     second factor, sessions, making tokens, sign in as) do not take
//     tokens; a token may revoke itself, and the other tokens of its
//     account when it carries token.create.
package admintoken

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/linktext"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Prefix starts every token.
const Prefix = "npt_"

const (
	idLength     = 12
	secretLength = 40
	idAlphabet   = "abcdefghijkmnpqrstuvwxyz23456789"
	// The secret's characters: letters of both cases and digits.
	upperLetters   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	lowerLetters   = "abcdefghijklmnopqrstuvwxyz"
	digits         = "0123456789"
	secretAlphabet = upperLetters + lowerLetters + digits
)

// PurposeClickToCall is the purpose of a token the browser extension gets
// through its pairing (console/routes/clicktocall): it places calls from
// its account's own extension and does nothing else.
const PurposeClickToCall = "click_to_call"

// Limits of a token.
const (
	MaxNameLength = 80
	MaxLifetime   = 366 * 24 * time.Hour
	MaxPerAccount = 50
)

// shape is the form of a token, the same as the gitleaks rule's.
var shape = regexp.MustCompile(`^npt_[a-km-z2-9]{12}_[A-Za-z0-9]{40}$`)

// Token is a stored token without its secret.
type Token struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	UserID      int64    `json:"user_id,string"`
	Username    string   `json:"username"`
	Full        bool     `json:"full"`
	Permissions []string `json:"permissions"`
	ReadOnly    bool     `json:"read_only"`
	// Purpose is "" for a token people make, or the one thing it is for
	// (PurposeClickToCall).
	Purpose    string      `json:"purpose"`
	CreatedAt  httpx.Time  `json:"created_at"`
	ExpiresAt  *httpx.Time `json:"expires_at"`
	LastUsedAt *httpx.Time `json:"last_used_at"`
	LastUsedIP string      `json:"last_used_ip"`
	RevokedAt  *httpx.Time `json:"revoked_at"`
	// rowID is the table's id.
	rowID int64
}

// The refusals.
var (
	ErrName = errors.New("admintoken: a token needs a name of 1 to 80 characters")
	// ErrNameLink refuses a name that holds a link: the name goes into the
	// owners' security mails (decision P151a).
	ErrNameLink   = errors.New("admintoken: a token's name may not hold a web or mail address")
	ErrExpiry     = errors.New("admintoken: the end must lie in the future and within a year")
	ErrTooMany    = errors.New("admintoken: the account holds the most tokens it may")
	ErrPermission = errors.New("admintoken: a scoped token can hold only permissions its creator holds")
	ErrNoPerms    = errors.New("admintoken: a scoped token needs at least one permission")
	ErrPurpose    = errors.New("admintoken: a token of a purpose holds no permissions and is neither full nor read-only")
	ErrNotFound   = errors.New("admintoken: no such token")
	ErrInvalid    = errors.New("admintoken: the token is unknown, revoked or expired")
	ErrBadAccount = errors.New("admintoken: the token's account is disabled")
)

// Store keeps tokens.
type Store struct {
	db  *store.DB
	now func() time.Time
}

// NewStore returns a store on db; now nil is time.Now.
func NewStore(db *store.DB, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{db: db, now: now}
}

// Now is the store's clock, so a part that makes tokens with an end
// reckons it on the same clock Create checks it with.
func (s *Store) Now() time.Time { return s.now() }

// New is what Create needs.
type New struct {
	AccountID int64
	Name      string
	// Full follows the creator; otherwise Permissions is the set.
	Full        bool
	Permissions []string
	ReadOnly    bool
	// Purpose makes a token for one purpose (PurposeClickToCall), with
	// no permissions; "" is a token people make.
	Purpose string
	// ExpiresAt is the end; zero for none.
	ExpiresAt time.Time
	// Holds are the permissions the creator holds now.
	Holds []string
}

// Create makes a token and returns it in full, the only time it is shown.
func (s *Store) Create(ctx context.Context, n New) (string, Token, error) {
	name := strings.TrimSpace(n.Name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength {
		return "", Token{}, ErrName
	}
	if linktext.InName(name) {
		return "", Token{}, ErrNameLink
	}
	now := s.now()
	if !n.ExpiresAt.IsZero() && (!n.ExpiresAt.After(now) || n.ExpiresAt.Sub(now) > MaxLifetime) {
		return "", Token{}, ErrExpiry
	}
	perms := []string{}
	switch {
	case n.Purpose != "":
		if n.Purpose != PurposeClickToCall || n.Full || n.ReadOnly || len(n.Permissions) > 0 {
			return "", Token{}, ErrPurpose
		}
	case !n.Full:
		holds := auth.NewSet(n.Holds...)
		seen := auth.Set{}
		for _, p := range n.Permissions {
			if _, ok := auth.Lookup(p); !ok || !holds.Has(p) {
				return "", Token{}, fmt.Errorf("%w: %s", ErrPermission, p)
			}
			seen[p] = true
		}
		if len(seen) == 0 {
			return "", Token{}, ErrNoPerms
		}
		perms = seen.Names()
	}
	id, err := auth.RandomText(idLength, idAlphabet)
	if err != nil {
		return "", Token{}, err
	}
	secret, err := auth.RandomText(secretLength, secretAlphabet)
	if err != nil {
		return "", Token{}, err
	}
	full := Prefix + id + "_" + secret
	permJSON, _ := json.Marshal(perms)
	var expires any
	if !n.ExpiresAt.IsZero() {
		expires = store.TimeValue(n.ExpiresAt)
	}
	var tok Token
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM api_tokens WHERE account_id = ? AND revoked_at IS NULL`, n.AccountID).Scan(&count); err != nil {
			return err
		}
		if count >= MaxPerAccount {
			return ErrTooMany
		}
		if _, err := tx.Exec(ctx, `INSERT INTO api_tokens (public_id, token_hash, account_id, name, full_access, permissions, read_only, purpose, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, auth.HashToken(full), n.AccountID, name, boolInt(n.Full), string(permJSON),
			boolInt(n.ReadOnly), n.Purpose, store.TimeValue(now), expires); err != nil {
			return err
		}
		var found bool
		tok, found, err = get(ctx, tx, id)
		if err == nil && !found {
			err = ErrNotFound
		}
		return err
	})
	if err != nil {
		return "", Token{}, err
	}
	return full, tok, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

const columns = `t.id, t.public_id, t.name, t.account_id, a.username, t.full_access, t.permissions, t.read_only, t.purpose,
	t.created_at, t.expires_at, t.last_used_at, t.last_used_ip, t.revoked_at`

func scan(s interface{ Scan(...any) error }) (Token, error) {
	var t Token
	var full, ro int
	var perms string
	var expires, used, revoked httpx.Time
	err := s.Scan(&t.rowID, &t.ID, &t.Name, &t.UserID, &t.Username, &full, &perms, &ro, &t.Purpose, &t.CreatedAt, &expires, &used, &t.LastUsedIP, &revoked)
	if err != nil {
		return t, err
	}
	t.Full, t.ReadOnly = full == 1, ro == 1
	t.ExpiresAt, t.LastUsedAt, t.RevokedAt = timePtr(expires), timePtr(used), timePtr(revoked)
	t.Permissions = []string{}
	_ = json.Unmarshal([]byte(perms), &t.Permissions)
	return t, nil
}

func timePtr(t httpx.Time) *httpx.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func get(ctx context.Context, q store.Querier, publicID string) (Token, bool, error) {
	t, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM api_tokens t JOIN accounts a ON a.id = t.account_id WHERE t.public_id = ?`, publicID))
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, false, nil
	}
	return t, err == nil, err
}

// Get reads a token by its public id.
func (s *Store) Get(ctx context.Context, publicID string) (Token, bool, error) {
	return get(ctx, s.db, publicID)
}

// List lists tokens, newest first: the account's (account > 0) or
// everyone's, with the total.
func (s *Store) List(ctx context.Context, account int64, limit, offset int) ([]Token, int, error) {
	cond, args := "1=1", []any{}
	if account > 0 {
		cond, args = "t.account_id = ?", []any{account}
	}
	var total int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM api_tokens t WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+columns+` FROM api_tokens t JOIN accounts a ON a.id = t.account_id WHERE `+cond+
		` ORDER BY t.created_at DESC, t.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		t, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

// Revoke ends a token for good.
func (s *Store) Revoke(ctx context.Context, publicID string) error {
	res, err := s.db.Exec(ctx, `UPDATE api_tokens SET revoked_at = ? WHERE public_id = ? AND revoked_at IS NULL`, store.TimeValue(s.now()), publicID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Verify checks a token from a request and returns its row. It fails
// with ErrInvalid for anything but a live token of an active account
// (ErrBadAccount for a disabled one). The secret is compared in constant
// time against the stored hash. A good use is recorded as last used.
func (s *Store) Verify(ctx context.Context, token, ip string) (Token, error) {
	if !shape.MatchString(token) {
		return Token{}, ErrInvalid
	}
	publicID := token[len(Prefix) : len(Prefix)+idLength]
	var hash, status string
	var t Token
	var err error
	row := s.db.QueryRow(ctx, `SELECT `+columns+`, t.token_hash, a.status FROM api_tokens t JOIN accounts a ON a.id = t.account_id WHERE t.public_id = ?`, publicID)
	{
		var full, ro int
		var perms string
		var expires, used, revoked httpx.Time
		err = row.Scan(&t.rowID, &t.ID, &t.Name, &t.UserID, &t.Username, &full, &perms, &ro, &t.Purpose, &t.CreatedAt, &expires, &used, &t.LastUsedIP, &revoked, &hash, &status)
		if errors.Is(err, sql.ErrNoRows) {
			// Spend the time of a comparison all the same
			subtle.ConstantTimeCompare([]byte(auth.HashToken(token)), []byte(auth.HashToken(token+"x")))
			return Token{}, ErrInvalid
		}
		if err != nil {
			return Token{}, err
		}
		t.Full, t.ReadOnly = full == 1, ro == 1
		t.ExpiresAt, t.LastUsedAt, t.RevokedAt = timePtr(expires), timePtr(used), timePtr(revoked)
		t.Permissions = []string{}
		_ = json.Unmarshal([]byte(perms), &t.Permissions)
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(auth.HashToken(token))) != 1 {
		return Token{}, ErrInvalid
	}
	now := s.now()
	if t.RevokedAt != nil || (t.ExpiresAt != nil && !now.Before(t.ExpiresAt.Time)) {
		return Token{}, ErrInvalid
	}
	if status != "active" {
		return Token{}, ErrBadAccount
	}
	if t.LastUsedAt == nil || now.Sub(t.LastUsedAt.Time) > 10*time.Second || t.LastUsedIP != ip {
		_, _ = s.db.Exec(ctx, `UPDATE api_tokens SET last_used_at = ?, last_used_ip = ? WHERE id = ?`, store.TimeValue(now), ip, t.rowID)
	}
	return t, nil
}

// LooksLikeToken reports whether a bearer value has the token's prefix.
func LooksLikeToken(v string) bool { return strings.HasPrefix(v, Prefix) }
