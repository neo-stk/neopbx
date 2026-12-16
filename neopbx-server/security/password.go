package security

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// PasswordPolicy are the rules a new password of a local account must
// meet, on top of auth's length rule (8 to 128 characters). Passwords
// set before a rule existed still work; a sign-in with one that breaks
// the rules flags the account (WeakPassword), so admins can ask for a new
// one.
type PasswordPolicy struct {
	// MinLength is the fewest characters, from auth.MinPasswordLength to
	// auth.MaxPasswordLength.
	MinLength int `json:"min_length"`
	// RequireMixedCase asks for upper and lower case letters.
	RequireMixedCase bool `json:"require_mixed_case"`
	// RequireDigit asks for a digit.
	RequireDigit bool `json:"require_digit"`
	// RequireSymbol asks for a character that is no letter or digit.
	RequireSymbol bool `json:"require_symbol"`
	// RefuseCommon refuses passwords of the list of the most common ones.
	RefuseCommon bool `json:"refuse_common"`
	// RefuseUsername refuses a password that holds the username.
	RefuseUsername bool `json:"refuse_username"`
}

// DefaultPasswordPolicy is the policy of a server that never saved one:
// auth's length rule and nothing more, so passwords and scripts that
// worked before keep working. 3CX's rule (at least 10 characters with
// upper and lower case) is one save away; the console suggests it.
func DefaultPasswordPolicy() PasswordPolicy {
	return PasswordPolicy{MinLength: auth.MinPasswordLength}
}

// The reasons a password breaks the policy.
const (
	PasswordTooShort  = "too_short"
	PasswordMixedCase = "mixed_case"
	PasswordDigit     = "digit"
	PasswordSymbol    = "symbol"
	PasswordCommon    = "common"
	PasswordUsername  = "username"
)

// PasswordReasons lists every reason in the order Check gives them.
var PasswordReasons = []string{PasswordTooShort, PasswordMixedCase, PasswordDigit, PasswordSymbol, PasswordCommon, PasswordUsername}

// ErrPolicy is a policy out of range.
var ErrPolicy = errors.New("security: the minimum length is out of range")

// Check refuses a policy out of range.
func (p PasswordPolicy) Check() error {
	if p.MinLength < auth.MinPasswordLength || p.MinLength > auth.MaxPasswordLength {
		return ErrPolicy
	}
	return nil
}

//go:embed common_passwords.txt
var commonText string

var common = func() map[string]bool {
	m := map[string]bool{}
	for _, l := range strings.Split(commonText, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			m[strings.ToLower(l)] = true
		}
	}
	return m
}()

// Problems lists the reasons password breaks the policy for an account
// called username; nil when it meets every rule.
func (p PasswordPolicy) Problems(password, username string) []string {
	var out []string
	if auth.PasswordLength(password) < p.MinLength {
		out = append(out, PasswordTooShort)
	}
	var upper, lower, digit, symbol bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		case !unicode.IsLetter(r) && !unicode.IsSpace(r):
			symbol = true
		}
	}
	if p.RequireMixedCase && !(upper && lower) {
		out = append(out, PasswordMixedCase)
	}
	if p.RequireDigit && !digit {
		out = append(out, PasswordDigit)
	}
	if p.RequireSymbol && !symbol {
		out = append(out, PasswordSymbol)
	}
	if p.RefuseCommon && isCommon(password) {
		out = append(out, PasswordCommon)
	}
	if u := strings.ToLower(strings.TrimSpace(username)); p.RefuseUsername && len(u) >= 3 && strings.Contains(strings.ToLower(password), u) {
		out = append(out, PasswordUsername)
	}
	return out
}

// isCommon reports a password of the common list, also with digits or a
// symbol added at the end ("password1!").
func isCommon(password string) bool {
	l := strings.ToLower(password)
	if common[l] {
		return true
	}
	trimmed := strings.TrimRightFunc(l, func(r rune) bool { return unicode.IsDigit(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) })
	return len(trimmed) >= 4 && common[trimmed]
}

// The server_config key of the policy (one JSON object).
const keyPasswordPolicy = "security.password_policy"

// LoadPasswordPolicy reads the policy; a server that never saved one has
// DefaultPasswordPolicy.
func LoadPasswordPolicy(ctx context.Context, q store.Querier) (PasswordPolicy, error) {
	p := DefaultPasswordPolicy()
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, keyPasswordPolicy).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	var saved PasswordPolicy
	if json.Unmarshal([]byte(raw), &saved) != nil || saved.Check() != nil {
		return p, nil
	}
	return saved, nil
}

// SavePasswordPolicy stores the policy in a transaction.
func SavePasswordPolicy(ctx context.Context, tx *store.Tx, now time.Time, p PasswordPolicy) error {
	if err := p.Check(); err != nil {
		return err
	}
	b, _ := json.Marshal(p)
	err := store.PutConfig(ctx, tx, keyPasswordPolicy, string(b), now)
	return err
}

// WeakPassword is an account whose password broke the policy when it
// last signed in with it.
type WeakPassword struct {
	AccountID string     `json:"account_id"`
	Username  string     `json:"username"`
	Name      string     `json:"name"`
	Reasons   []string   `json:"reasons"`
	FlaggedAt httpx.Time `json:"flagged_at"`
}

func hashDigest(hash string) string {
	sum := sha256.Sum256([]byte(hash))
	return hex.EncodeToString(sum[:])
}

// FlagPassword records whether the account's current password breaks the
// policy: it adds or renews the account's row when it does and removes it
// when it does not. hash is the stored password hash.
func FlagPassword(ctx context.Context, db *store.DB, now time.Time, accountID int64, hash string, reasons []string) error {
	if len(reasons) == 0 {
		_, err := db.Exec(ctx, `DELETE FROM weak_passwords WHERE account_id = ?`, accountID)
		return err
	}
	_, err := db.Exec(ctx, `INSERT INTO weak_passwords (account_id, hash_digest, reasons, flagged_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (account_id) DO UPDATE SET hash_digest = excluded.hash_digest, reasons = excluded.reasons, flagged_at = excluded.flagged_at`,
		accountID, hashDigest(hash), strings.Join(reasons, ","), store.TimeValue(now))
	return err
}

// ListWeakPasswords lists the flagged accounts whose password has not
// changed since, newest first.
func ListWeakPasswords(ctx context.Context, q store.Querier, limit, offset int) ([]WeakPassword, int, error) {
	rows, err := q.Query(ctx, `SELECT w.account_id, w.hash_digest, w.reasons, w.flagged_at, a.username, a.first_name, a.last_name, a.password_hash
		FROM weak_passwords w JOIN accounts a ON a.id = w.account_id ORDER BY w.flagged_at DESC, w.account_id`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var all []WeakPassword
	for rows.Next() {
		var id int64
		var digest, reasons, first, last, hash string
		var w WeakPassword
		if err := rows.Scan(&id, &digest, &reasons, &w.FlaggedAt, &w.Username, &first, &last, &hash); err != nil {
			return nil, 0, err
		}
		if digest != hashDigest(hash) {
			continue // the password changed since
		}
		w.AccountID = strconv.FormatInt(id, 10)
		w.Name = strings.TrimSpace(first + " " + last)
		w.Reasons = strings.Split(reasons, ",")
		all = append(all, w)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	total := len(all)
	offset = min(offset, total)
	out := all[offset:min(offset+limit, total)]
	if out == nil {
		out = []WeakPassword{}
	}
	return out, total, nil
}
