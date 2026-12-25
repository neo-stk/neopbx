package authn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/linktext"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The identity sources of an account. Local accounts sign in with the
// password stored here, directory accounts with their password at the
// directory (LDAP), provider accounts through an OpenID Connect provider
// (console/identity).
const (
	SourceLocal = "local"
	SourceLDAP  = "ldap"
	SourceOIDC  = "oidc"
)

// Account is a row of the accounts table.
type Account struct {
	ID       int64
	Username string
	Email    string
	// EmailConfirmed says the address was proven to be the account's: an
	// admin who may manage the account set it, the person confirmed it
	// through a mail sent to it, or the directory or the provider gave it
	// as verified. Only such an address links a provider's person
	// (console/identity).
	EmailConfirmed bool
	// EmailByHolder says the holder confirmed the address through the
	// link mailed to it, or set it up as the first owner. A password reset
	// of an account with a system role goes only to such an address
	// (decision P151e).
	EmailByHolder  bool
	FirstName      string
	LastName       string
	Language       string
	TimeZone       string
	Formats        string
	Clock          string
	Status         string
	IdentitySource string
	ExternalID     string
	// ProviderSignedInAt is a provider account's last sign-in or step-up
	// at its provider (provider_age.go), zero for none.
	ProviderSignedInAt httpx.Time
	// ProviderSignInDue is from when on a provider account needs a new
	// sign-in at its provider by the provider's own word (ProviderStale),
	// zero for no.
	ProviderSignInDue httpx.Time
	// DirectoryEntryID is a directory account's entry id ("entryuuid:…",
	// "objectguid:…"), "" until it is read (console/identity).
	DirectoryEntryID string
	// IdentityProviderID is the OpenID Connect provider of an oidc
	// account, 0 for none.
	IdentityProviderID int64
	SystemRole         string
	PasswordHash       string
	PasswordChangedAt  httpx.Time
	AppAuthVersion     int64
	SecondFactor       string
	TOTPSecret         string
	TOTPPending        string
	TOTPLastStep       int64
	RecoveryCodes      string
	Accessibility      string
	// Theme is the account's own theme: "" follows the console's default,
	// else light, dark or system.
	Theme        string
	LastSignInAt httpx.Time
	LastSignInIP string
	DisabledAt   httpx.Time
	CreatedAt    httpx.Time
	UpdatedAt    httpx.Time
}

// MailName is the name a mail about signing in uses for the account: its
// display name, or its username when the name holds a link, which an
// account saved before names were checked may still have (P151).
func (a Account) MailName() string {
	return linktext.FreeName(a.DisplayName(), a.Username)
}

// DisplayName is the first and last name, else the username.
func (a Account) DisplayName() string {
	if n := strings.TrimSpace(strings.TrimSpace(a.FirstName) + " " + strings.TrimSpace(a.LastName)); n != "" {
		return n
	}
	return a.Username
}

const accountColumns = `id, username, email, first_name, last_name, language, time_zone, formats, clock, status,
	identity_source, external_id, system_role, password_hash, password_changed_at, second_factor, totp_secret,
	totp_pending_secret, totp_last_step, recovery_codes, accessibility, theme, last_sign_in_at, last_sign_in_ip,
	disabled_at, created_at, updated_at, identity_provider_id, app_auth_version, email_confirmed, directory_entry_id, provider_signed_in_at,
	email_confirmed_by_holder, provider_sign_in_due`

func scanAccount(s interface{ Scan(...any) error }) (Account, error) {
	var a Account
	var provider sql.NullInt64
	err := s.Scan(&a.ID, &a.Username, &a.Email, &a.FirstName, &a.LastName, &a.Language, &a.TimeZone, &a.Formats,
		&a.Clock, &a.Status, &a.IdentitySource, &a.ExternalID, &a.SystemRole, &a.PasswordHash, &a.PasswordChangedAt,
		&a.SecondFactor, &a.TOTPSecret, &a.TOTPPending, &a.TOTPLastStep, &a.RecoveryCodes, &a.Accessibility, &a.Theme,
		&a.LastSignInAt, &a.LastSignInIP, &a.DisabledAt, &a.CreatedAt, &a.UpdatedAt, &provider, &a.AppAuthVersion, &a.EmailConfirmed,
		&a.DirectoryEntryID, &a.ProviderSignedInAt, &a.EmailByHolder, &a.ProviderSignInDue)
	a.IdentityProviderID = provider.Int64
	return a, err
}

// GetAccount reads an account by id.
func GetAccount(ctx context.Context, q store.Querier, id int64) (Account, bool, error) {
	a, err := scanAccount(q.QueryRow(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, false, nil
	}
	if err != nil {
		return Account{}, false, fmt.Errorf("read account %d: %w", id, err)
	}
	return a, true, nil
}

// GetAccounts reads the accounts of the ids with one query, by id; an id
// without an account is left out.
func GetAccounts(ctx context.Context, q store.Querier, ids []int64) (map[int64]Account, error) {
	out := make(map[int64]Account, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	in, args := store.In(ids)
	rows, err := q.Query(ctx, `SELECT `+accountColumns+` FROM accounts WHERE id IN `+in, args...)
	if err != nil {
		return nil, fmt.Errorf("read accounts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("read accounts: %w", err)
		}
		out[a.ID] = a
	}
	return out, rows.Err()
}

// FindAccount reads an account by username (any letter case).
func FindAccount(ctx context.Context, q store.Querier, username string) (Account, bool, error) {
	a, err := scanAccount(q.QueryRow(ctx, `SELECT `+accountColumns+` FROM accounts WHERE username = ?`, NormalizeUsername(username)))
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, false, nil
	}
	if err != nil {
		return Account{}, false, fmt.Errorf("read account %q: %w", username, err)
	}
	return a, true, nil
}

// CountAccounts counts every account.
func CountAccounts(ctx context.Context, q store.Querier) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts`).Scan(&n)
	return n, err
}

// The refusals of the account checks.
var (
	ErrUsername      = errors.New("authn: a username is 1 to 64 lower-case letters, digits, dots, dashes, underscores and @, starting with a letter or digit")
	ErrUsernameTaken = errors.New("authn: another account has this username")
	ErrEmail         = errors.New("authn: not an email address")
	ErrName          = errors.New("authn: a name is at most 100 characters")
	// ErrNameLink refuses a name that holds a link: the name goes into
	// sign-in mails ("Hello {name},"), next to the server's own link (P151).
	ErrNameLink = errors.New("authn: a name may not hold a web address")
	ErrLanguage = errors.New("authn: not a language of the console")
	ErrTimeZone = errors.New("authn: not a time zone")
	ErrFormats  = errors.New("authn: not a formats locale")
	ErrClock    = errors.New("authn: the clock is 12h, 24h or empty")
)

var usernameShape = regexp.MustCompile(`^[a-z0-9][a-z0-9._@-]{0,63}$`)
var formatsShape = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2}|-[0-9]{3})?$`)

// NormalizeUsername is the stored form of a username: trimmed, lower case.
func NormalizeUsername(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// Profile is what a person may change about their own account.
type Profile struct {
	Email     string
	FirstName string
	LastName  string
	Language  string
	TimeZone  string
	Formats   string
	Clock     string
}

// Check refuses fields that do not read.
func (p Profile) Check() error {
	if p.Email != "" {
		addr, err := mail.ParseAddress(p.Email)
		if err != nil || addr.Address != p.Email || len(p.Email) > 254 {
			return ErrEmail
		}
	}
	if utf8.RuneCountInString(p.FirstName) > 100 || utf8.RuneCountInString(p.LastName) > 100 {
		return ErrName
	}
	if linktext.InName(p.FirstName) || linktext.InName(p.LastName) {
		return ErrNameLink
	}
	if p.Language != "" && !i18n.Known(p.Language) {
		return ErrLanguage
	}
	if p.TimeZone != "" {
		if _, err := time.LoadLocation(p.TimeZone); err != nil || p.TimeZone == "Local" {
			return ErrTimeZone
		}
	}
	if p.Formats != "" && !formatsShape.MatchString(p.Formats) {
		return ErrFormats
	}
	if p.Clock != "" && p.Clock != "12h" && p.Clock != "24h" {
		return ErrClock
	}
	return nil
}

// NewAccount is what CreateAccount needs.
type NewAccount struct {
	Username   string
	Profile    Profile
	SystemRole string
	// PasswordHash is the stored form of a password, "" for an account
	// that sets its password through a link.
	PasswordHash string
	// IdentitySource is SourceLocal when empty. A directory or provider
	// account has no password here.
	IdentitySource     string
	IdentityProviderID int64
	ExternalID         string
	// EmailConfirmed is true for an address an admin set or the source
	// gave as verified, false for one the person typed themselves.
	EmailConfirmed bool
}

// CreateAccount adds an account and returns its id. An account made with a
// system role needs proof (decision P151d).
func CreateAccount(ctx context.Context, tx *store.Tx, proof signinproof.Proof, n NewAccount, now time.Time) (int64, error) {
	if n.SystemRole != "" {
		if err := signinproof.Require(proof); err != nil {
			return 0, err
		}
	}
	name := NormalizeUsername(n.Username)
	// A username shows in sign-in mails as it is: none a mail program
	// turns into a link (P151b)
	if !usernameShape.MatchString(name) || linktext.InName(name) {
		return 0, ErrUsername
	}
	if err := n.Profile.Check(); err != nil {
		return 0, err
	}
	if _, found, err := FindAccount(ctx, tx, name); err != nil {
		return 0, err
	} else if found {
		return 0, ErrUsernameTaken
	}
	p := n.Profile
	var changed any
	if n.PasswordHash != "" {
		changed = store.TimeValue(now)
	}
	t := store.TimeValue(now)
	source := n.IdentitySource
	if source == "" {
		source = SourceLocal
	}
	var provider any
	if n.IdentityProviderID > 0 {
		provider = n.IdentityProviderID
	}
	// The first owner sets their own address up; an address anyone else
	// gives an account made with a system role counts as unconfirmed
	// (decision P151e)
	byHolder := p.Email != "" && proof.ByHolder()
	confirmed := n.EmailConfirmed && p.Email != "" && (n.SystemRole == "" || byHolder)
	return tx.Insert(ctx, `INSERT INTO accounts (username, email, email_confirmed, email_confirmed_by_holder, first_name, last_name, language,
		time_zone, formats, clock, system_role, password_hash, password_changed_at, identity_source, identity_provider_id, external_id,
		created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		name, p.Email, flag(confirmed), flag(byHolder), strings.TrimSpace(p.FirstName), strings.TrimSpace(p.LastName), p.Language,
		p.TimeZone, p.Formats, p.Clock, n.SystemRole, n.PasswordHash, changed, source, provider, n.ExternalID, t, t)
}

func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpdateProfile saves the profile fields of an account except the e-mail
// address, which only SetEmail changes. p.Email is checked all the same.
func UpdateProfile(ctx context.Context, tx *store.Tx, id int64, p Profile, now time.Time) error {
	if err := p.Check(); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE accounts SET first_name = ?, last_name = ?, language = ?, time_zone = ?,
		formats = ?, clock = ?, updated_at = ? WHERE id = ?`,
		strings.TrimSpace(p.FirstName), strings.TrimSpace(p.LastName), p.Language, p.TimeZone, p.Formats, p.Clock,
		store.TimeValue(now), id)
	return err
}

// SetEmail gives the account an address and says whether it is
// confirmed (Account.EmailConfirmed); an empty address is never
// confirmed. A change it waited for by mail ends.
//
// A password reset goes to this address, so for an account with a system
// role it needs proof (decision P151d).
func SetEmail(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, email string, confirmed bool, now time.Time) error {
	if err := ProvedForOwnSignIn(ctx, tx, proof, id); err != nil {
		return err
	}
	email = strings.TrimSpace(email)
	if err := (Profile{Email: email}).Check(); err != nil {
		return err
	}
	// Only the holder's own confirmation through the mailed link counts as
	// the holder's, and on an account with a system role no other
	// confirmation counts (decision P151e)
	byHolder := confirmed && email != "" && proof.ByHolder()
	var role string
	if err := tx.QueryRow(ctx, `SELECT system_role FROM accounts WHERE id = ?`, id).Scan(&role); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if role != "" && !byHolder {
		confirmed = false
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET email = ?, email_confirmed = ?, email_confirmed_by_holder = ?, updated_at = ? WHERE id = ?`,
		email, flag(confirmed && email != ""), flag(byHolder), store.TimeValue(now), id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM email_confirmations WHERE account_id = ?`, id)
	return err
}

// ErrEmailConfirmedElsewhere: another local account has the address as a
// confirmed one.
var ErrEmailConfirmedElsewhere = errors.New("authn: another account has this address as a confirmed one")

// ConfirmedElsewhere reports whether a local account other than id has
// email, in any letter case, as a confirmed address. One address confirmed
// on two local accounts links neither to a provider's person
// (console/identity, rule 2), so an admin or a mailed link never confirms
// an address a second time. What a directory or provider vouches for is
// not checked: such an account is found by its entry or sub first.
func ConfirmedElsewhere(ctx context.Context, q store.Querier, id int64, email string) (bool, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return false, nil
	}
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE id <> ? AND identity_source = 'local' AND email_confirmed = 1
		AND lower(email) = lower(?)`, id, email).Scan(&n)
	return n > 0, err
}

// SetPassword stores a new password hash. It does not move updated_at:
// the password is no field of the person page, whose saves updated_at
// guards (#891).
// An account with a system role needs proof (decision P151d).
func SetPassword(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, hash string, now time.Time) error {
	if err := ProvedForOwnSignIn(ctx, tx, proof, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET password_hash = ?, password_changed_at = ? WHERE id = ?`,
		hash, store.TimeValue(now), id); err != nil {
		return err
	}
	_, err := appsession.EndAccount(ctx, tx, proof, id)
	return err
}

// ProfileOf is the account's profile.
func ProfileOf(a Account) Profile {
	return Profile{Email: a.Email, FirstName: a.FirstName, LastName: a.LastName, Language: a.Language,
		TimeZone: a.TimeZone, Formats: a.Formats, Clock: a.Clock}
}

// ProvedFor refuses a write about the account's sign-in, state, role or
// panel access without proof while the account holds a system role; see
// access.ProvedFor.
func ProvedFor(ctx context.Context, q store.Querier, proof signinproof.Proof, id int64) error {
	return access.ProvedFor(ctx, q, proof, id)
}

// ProvedForOwnSignIn is access.ProvedForOwnSignIn: a write of how one
// signs in as the account, which a person's own proof covers for their own
// account.
func ProvedForOwnSignIn(ctx context.Context, q store.Querier, proof signinproof.Proof, id int64) error {
	return access.ProvedForOwnSignIn(ctx, q, proof, id)
}
