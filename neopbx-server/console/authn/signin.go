package authn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// The refusals of a sign-in.
var (
	// ErrCredentials: unknown account, wrong password, or an account that
	// does not sign in with a password here. The answer is the same for
	// all three.
	ErrCredentials = errors.New("authn: wrong username or password")
	// ErrDisabled: the password was right, the account is disabled.
	ErrDisabled = errors.New("authn: the account is disabled")
	// ErrChallenge: the second-factor step is unknown, used up or expired.
	ErrChallenge = errors.New("authn: the sign-in step has ended")
	// ErrCode: the second-factor code does not fit.
	ErrCode = errors.New("authn: the code does not fit")
	// ErrNoAccount: the directory or provider knows the person, but they
	// have no account here and none is made at sign-in.
	ErrNoAccount = errors.New("authn: no account for this person")
	// ErrCollision: the directory or provider knows the person, but the
	// account of that name signs in another way.
	ErrCollision = errors.New("authn: the account of this name signs in another way")
	// ErrDirectoryDown: the directory could not be asked.
	ErrDirectoryDown = errors.New("authn: the directory did not answer")
	// ErrEntryGone: a directory account whose entry the directory no
	// longer has, or no longer lets sign in. It is an ErrDisabled.
	ErrEntryGone = fmt.Errorf("%w: the directory no longer has the account's entry", ErrDisabled)
)

// Directory checks the passwords of directory accounts (LDAP). When it is
// on, a name without an account here and a directory account sign in
// there; a local account never does.
type Directory interface {
	// Enabled reports whether directory sign-in is on.
	Enabled(ctx context.Context) bool
	// SignIn checks name and password at the directory and returns the
	// account, made or brought up to date. Its refusals are
	// ErrCredentials, ErrDisabled (only after the right password),
	// ErrNoAccount, ErrCollision and ErrDirectoryDown.
	SignIn(ctx context.Context, username, password, ip string) (Account, error)
	// Holds asks the directory whether the entry of the directory account
	// a can still sign in: nil, ErrEntryGone or ErrDirectoryDown.
	Holds(ctx context.Context, a Account) error
}

// SetDirectory plugs the directory in; nil takes it out.
func (s *Service) SetDirectory(d Directory) { s.directory = d }

// SetProviderSignOut plugs in what names the provider's sign-out address
// of a session signed in through a provider.
func (s *Service) SetProviderSignOut(fn func(r *http.Request, sessionID int64) string) {
	s.providerSignOut = fn
}

// ProviderSignOut is the provider's sign-out address of the session, ""
// for none. Call it before the session ends.
func (s *Service) ProviderSignOut(r *http.Request, sessionID int64) string {
	if s.providerSignOut == nil {
		return ""
	}
	return s.providerSignOut(r, sessionID)
}

// LockedError is a sign-in refused by the lockout.
type LockedError struct {
	// Address is set when the address is blocked for every account.
	Address bool
	// Codes is set when only the account's authenticator codes are refused,
	// from every address (CheckCode).
	Codes      bool
	RetryAfter time.Duration
}

func (e *LockedError) Error() string {
	if e.Address {
		return "authn: too many failed sign-ins from this address"
	}
	if e.Codes {
		return "authn: too many wrong codes for this account"
	}
	return "authn: the account is locked for this address"
}

// attemptAddress is the address an attempt counts under: an IPv6 address
// as its /64, so one host cannot walk through its own network.
func attemptAddress(ip string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return strings.TrimSpace(ip)
	}
	a = a.Unmap().WithZone("")
	if a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}

// checkLockout refuses a sign-in the lockout blocks, and counts the
// refusal.
func (s *Service) checkLockout(ctx context.Context, set Settings, username, ip string) error {
	err := s.lockedOut(ctx, set, username, ip)
	var locked *LockedError
	if errors.As(err, &locked) {
		s.metrics.Login(metrics.LoginLocked)
	}
	return err
}

func (s *Service) lockedOut(ctx context.Context, set Settings, username, ip string) error {
	now := s.now()
	since := now.Add(-set.Lockout)
	var lastOK httpx.Time
	if err := s.db.QueryRow(ctx, `SELECT MAX(at) FROM sign_in_attempts WHERE username = ? AND ip = ? AND success = 1`, username, ip).Scan(&lastOK); err != nil {
		return err
	}
	from := since
	if lastOK.After(from) {
		from = lastOK.Time
	}
	var n int
	var lastFail httpx.Time
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*), MAX(at) FROM sign_in_attempts WHERE username = ? AND ip = ? AND success = 0 AND at > ?`,
		username, ip, store.TimeValue(from)).Scan(&n, &lastFail); err != nil {
		return err
	}
	if set.MaxFailures > 0 && n >= set.MaxFailures {
		return &LockedError{RetryAfter: lastFail.Add(set.Lockout).Sub(now)}
	}
	var addr int
	var first httpx.Time
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*), MIN(at) FROM sign_in_attempts WHERE ip = ? AND success = 0 AND at > ?`,
		ip, store.TimeValue(since)).Scan(&addr, &first); err != nil {
		return err
	}
	if set.AddressMaxFailures > 0 && addr >= set.AddressMaxFailures {
		return &LockedError{Address: true, RetryAfter: first.Add(set.Lockout).Sub(now)}
	}
	return nil
}

// record writes a sign-in attempt.
func (s *Service) record(ctx context.Context, username, ip string, ok bool) {
	success := 0
	if ok {
		success = 1
	} else {
		s.metrics.Login(metrics.LoginFailure)
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO sign_in_attempts (username, ip, success, at) VALUES (?, ?, ?, ?)`,
		username, ip, success, store.TimeValue(s.now()))
	if s.observe != nil {
		s.observe(ctx, username, ip, ok)
	}
}

// ClearLockout forgets the failed attempts of an account, once a link or an
// invitation set its password. Its wrong codes still count: the password says
// nothing about the second factor.
func (s *Service) ClearLockout(ctx context.Context, username string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sign_in_attempts WHERE username = ? AND success = 0`, NormalizeUsername(username))
	return err
}

// CheckPassword checks a sign-in's username and password under the
// lockout and records the attempt. It returns the account when both fit. An
// account with a second factor has shown it by then (a passkey), or
// ConfirmCredentials and SignInBound are the ones to use.
func (s *Service) CheckPassword(ctx context.Context, username, password, ip string) (Account, error) {
	a, name, addr, err := s.verifyPassword(ctx, username, password, ip)
	if err != nil {
		return Account{}, err
	}
	s.record(ctx, name, addr, true)
	return a, nil
}

// ConfirmCredentials checks username, password and any active second factor
// under the lockout, recording a successful attempt only after every factor
// passes so wrong second-factor codes cannot reset per-account lockout.
func (s *Service) ConfirmCredentials(ctx context.Context, username, password, code, ip string) (Account, error) {
	a, name, addr, err := s.verifyPassword(ctx, username, password, ip)
	if err != nil {
		return Account{}, err
	}
	if a.SecondFactor != "" {
		if err := s.CheckCode(ctx, a, code, ip); err != nil {
			return Account{}, err
		}
	}
	s.record(ctx, name, addr, true)
	return a, nil
}

func (s *Service) verifyPassword(ctx context.Context, username, password, ip string) (Account, string, string, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return Account{}, "", "", err
	}
	name := NormalizeUsername(username)
	addr := attemptAddress(ip)
	if err := s.checkLockout(ctx, set, name, addr); err != nil {
		return Account{}, name, addr, err
	}
	a, found, err := FindAccount(ctx, s.db, name)
	if err != nil {
		return Account{}, name, addr, err
	}
	if dir := s.directory; dir != nil && (!found || a.IdentitySource == SourceLDAP) && dir.Enabled(ctx) {
		a, err := dir.SignIn(ctx, name, password, ip)
		switch {
		case err == nil:
			return a, name, addr, nil
		case errors.Is(err, ErrCredentials), errors.Is(err, ErrDisabled), errors.Is(err, ErrNoAccount), errors.Is(err, ErrCollision):
			s.record(ctx, name, addr, false)
		}
		return Account{}, name, addr, err
	}
	if !found || a.PasswordHash == "" || a.IdentitySource != SourceLocal {
		auth.SpendPasswordTime(password)
		s.record(ctx, name, addr, false)
		return Account{}, name, addr, ErrCredentials
	}
	if !auth.VerifyPassword(a.PasswordHash, password) {
		s.record(ctx, name, addr, false)
		return Account{}, name, addr, ErrCredentials
	}
	if a.Status != "active" {
		s.record(ctx, name, addr, false)
		return Account{}, name, addr, ErrDisabled
	}
	if s.observePassword != nil {
		s.observePassword(ctx, a, password)
	}
	// The person's own sign-in brings the hash up to date
	if auth.NeedsRehash(a.PasswordHash) && ProvedFor(ctx, s.db, signinproof.Server(signinproof.SignIn), a.ID) == nil {
		if h, err := auth.HashPassword(password); err == nil {
			_, _ = s.db.Exec(ctx, `UPDATE accounts SET password_hash = ? WHERE id = ? AND password_hash = ?`, h, a.ID, a.PasswordHash)
		}
	}
	return a, name, addr, nil
}

// ChallengeLifetime is how long the second-factor step waits for a code,
// and ChallengeAttempts how many codes it takes.
const (
	ChallengeLifetime = 5 * time.Minute
	ChallengeAttempts = 5
)

// Outcome is the result of a sign-in with the right password.
type Outcome struct {
	Account Account
	// Challenge is set when a second factor must follow: the token the
	// second step sends back.
	Challenge string
	// Methods are the account's second-factor methods, besides recovery
	// codes.
	Methods []string
	// MustEnrol says the account must turn on a second factor first.
	MustEnrol bool
}

// SignIn checks the password and decides what comes next: a challenge
// for an account with a second factor, else a session (the caller starts
// it), which may only enrol a factor while one is required.
func (s *Service) SignIn(ctx context.Context, username, password, ip string, remember bool) (Outcome, error) {
	return s.SignInBound(ctx, username, password, ip, remember, "")
}

// SignInBound checks the password and binds any second-factor challenge
// to one app install. The browser's challenges have an empty binding. With a
// challenge the sign-in counts as successful only once it is answered.
func (s *Service) SignInBound(ctx context.Context, username, password, ip string, remember bool, binding string) (Outcome, error) {
	a, name, addr, err := s.verifyPassword(ctx, username, password, ip)
	if err != nil {
		return Outcome{}, err
	}
	if a.SecondFactor != "" {
		token, err := auth.NewToken()
		if err != nil {
			return Outcome{}, err
		}
		now := s.now()
		res, err := s.db.Exec(ctx, `INSERT INTO sign_in_challenges
			(token_hash, account_id, remember, created_at, expires_at, app_binding, app_auth_version)
			SELECT ?, id, ?, ?, ?, ?, app_auth_version FROM accounts WHERE id = ? AND app_auth_version = ? AND status = 'active'`,
			auth.HashToken(token), boolInt(remember), store.TimeValue(now), store.TimeValue(now.Add(ChallengeLifetime)), binding, a.ID, a.AppAuthVersion)
		if err != nil {
			return Outcome{}, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return Outcome{}, ErrChallenge
		}
		methods, err := s.MethodsOf(ctx, s.db, a)
		if err != nil {
			return Outcome{}, err
		}
		return Outcome{Account: a, Challenge: token, Methods: methods}, nil
	}
	s.record(ctx, name, addr, true)
	set, err := s.Settings(ctx)
	if err != nil {
		return Outcome{}, err
	}
	return Outcome{Account: a, MustEnrol: set.RequireSecondFactor && a.IdentitySource != SourceOIDC}, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// AnswerChallenge takes the second step: a code of the account's factor
// or a recovery code. It returns the account and whether the session is
// to be remembered. A wrong code counts as a failed sign-in for the
// lockout; after ChallengeAttempts codes the step ends.
func (s *Service) AnswerChallenge(ctx context.Context, token, code, ip string) (Account, bool, error) {
	return s.AnswerChallengeCode(ctx, token, code, ip, "")
}

// AnswerChallengeCode is AnswerChallengeBound with a code.
func (s *Service) AnswerChallengeCode(ctx context.Context, token, code, ip, binding string) (Account, bool, error) {
	return s.AnswerChallengeBound(ctx, token, ip, binding, func(a Account) (bool, error) {
		err := s.CheckCode(ctx, a, code, ip)
		return err == nil, err
	})
}

// ChallengeAccount reads the account a live second-factor step waits for,
// without counting an attempt: the passkey options of the step need it.
func (s *Service) ChallengeAccount(ctx context.Context, token string) (Account, error) {
	if len(token) != 64 {
		return Account{}, ErrChallenge
	}
	var accountID int64
	var attempts int
	var expires httpx.Time
	err := s.db.QueryRow(ctx, `SELECT account_id, attempts, expires_at FROM sign_in_challenges WHERE token_hash = ? AND app_binding = ''`,
		auth.HashToken(token)).Scan(&accountID, &attempts, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrChallenge
	}
	if err != nil {
		return Account{}, err
	}
	if !s.now().Before(expires.Time) || attempts >= ChallengeAttempts {
		return Account{}, ErrChallenge
	}
	a, found, err := GetAccount(ctx, s.db, accountID)
	if err != nil {
		return Account{}, err
	}
	if !found || a.Status != "active" {
		return Account{}, ErrChallenge
	}
	return a, nil
}

// AnswerChallengeWith is AnswerChallenge with any proof: check gets the
// account the step waits for and reports whether the proof fits (a
// code, a passkey's answer). A proof that does not fit counts as a failed
// sign-in.
func (s *Service) AnswerChallengeWith(ctx context.Context, token, ip string, check func(Account) (bool, error)) (Account, bool, error) {
	return s.AnswerChallengeBound(ctx, token, ip, "", check)
}

// AnswerChallengeBound accepts a second factor only for the install that
// gave the password, or the browser when the binding is empty.
func (s *Service) AnswerChallengeBound(ctx context.Context, token, ip, binding string, check func(Account) (bool, error)) (Account, bool, error) {
	if len(token) != 64 {
		return Account{}, false, ErrChallenge
	}
	var id, accountID, version int64
	var remember, attempts int
	var expires httpx.Time
	err := s.db.QueryRow(ctx, `SELECT id, account_id, remember, attempts, expires_at, app_auth_version FROM sign_in_challenges WHERE token_hash = ? AND app_binding = ?`,
		auth.HashToken(token), binding).Scan(&id, &accountID, &remember, &attempts, &expires, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, false, ErrChallenge
	}
	if err != nil {
		return Account{}, false, err
	}
	if !s.now().Before(expires.Time) || attempts >= ChallengeAttempts {
		_, _ = s.db.Exec(ctx, `DELETE FROM sign_in_challenges WHERE id = ?`, id)
		return Account{}, false, ErrChallenge
	}
	// Count the attempt first, so parallel guesses cannot pass the limit
	res, err := s.db.Exec(ctx, `UPDATE sign_in_challenges SET attempts = attempts + 1 WHERE id = ? AND attempts < ?`, id, ChallengeAttempts)
	if err != nil {
		return Account{}, false, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return Account{}, false, ErrChallenge
	}
	a, found, err := GetAccount(ctx, s.db, accountID)
	if err != nil {
		return Account{}, false, err
	}
	if !found || a.Status != "active" || binding != "" && a.AppAuthVersion != version {
		return Account{}, false, ErrChallenge
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return Account{}, false, err
	}
	addr := attemptAddress(ip)
	if err := s.checkLockout(ctx, set, a.Username, addr); err != nil {
		return Account{}, false, err
	}
	ok, err := check(a)
	if err != nil {
		return Account{}, false, err
	}
	if !ok {
		s.record(ctx, a.Username, addr, false)
		return Account{}, false, ErrCode
	}
	res, err = s.db.Exec(ctx, `DELETE FROM sign_in_challenges WHERE id = ?`, id)
	if err != nil {
		return Account{}, false, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return Account{}, false, ErrChallenge
	}
	s.record(ctx, a.Username, addr, true)
	return a, remember == 1, nil
}

// Factor is a second-factor method that takes a code. TOTP is one;
// passkeys answer a challenge instead and have their own routes
// (AnswerChallengeWith).
type Factor interface {
	// Method is the word the API uses: "totp".
	Method() string
	// Verify checks a code for the account and stores what makes it
	// single-use. ok is false for a code that does not fit.
	Verify(ctx context.Context, a Account, code string) (ok bool, err error)
}

// verifySecondFactor checks a code of the account's factor, or one of its
// recovery codes, which is used up then. CheckCode counts it.
func (s *Service) verifySecondFactor(ctx context.Context, a Account, code string) (bool, error) {
	if f, ok := s.factors[a.SecondFactor]; ok {
		good, err := f.Verify(ctx, a, code)
		if err != nil || good {
			return good, err
		}
	}
	return s.useRecoveryCode(ctx, a, code)
}

func (s *Service) useRecoveryCode(ctx context.Context, a Account, code string) (bool, error) {
	if a.RecoveryCodes == "" {
		return false, nil
	}
	left, ok, err := auth.UseRecoveryCode(a.RecoveryCodes, code)
	if err != nil || !ok {
		return false, err
	}
	// The person's own sign-in uses up the code
	if err := ProvedFor(ctx, s.db, signinproof.Server(signinproof.SignIn), a.ID); err != nil {
		return false, err
	}
	res, err := s.db.Exec(ctx, `UPDATE accounts SET recovery_codes = ? WHERE id = ? AND recovery_codes = ?`, left, a.ID, a.RecoveryCodes)
	if err != nil {
		return false, err
	}
	// A parallel request used a code of the same list first
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// totpFactor is TOTP: the sealed secret and the last step used.
type totpFactor struct{ s *Service }

func (totpFactor) Method() string { return auth.MethodTOTP }

func (f totpFactor) Verify(ctx context.Context, a Account, code string) (bool, error) {
	secret, err := f.s.sealer.Open(a.TOTPSecret)
	if err != nil {
		return false, fmt.Errorf("account %d: %w", a.ID, err)
	}
	step, ok := auth.CheckTOTP(secret, code, f.s.now(), a.TOTPLastStep)
	if !ok {
		return false, nil
	}
	// Store the step; a parallel request with the same code loses here
	res, err := f.s.db.Exec(ctx, `UPDATE accounts SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, step, a.ID, step)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// Methods lists the second-factor methods the server offers.
func (s *Service) Methods() []string {
	out := make([]string, 0, len(s.factors))
	for m := range s.factors {
		out = append(out, m)
	}
	return out
}

// MethodsOf lists the account's second-factor methods besides recovery
// codes: "totp" while the authenticator app is on, "passkey" while it has
// a passkey.
func (s *Service) MethodsOf(ctx context.Context, q store.Querier, a Account) ([]string, error) {
	out := []string{}
	if a.TOTPSecret != "" {
		out = append(out, auth.MethodTOTP)
	}
	n, err := passkeys.Count(ctx, q, a.ID)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		out = append(out, auth.MethodPasskey)
	}
	return out, nil
}

// SyncSecondFactor sets the account's second_factor from what it has:
// "totp" while the authenticator app is on, else "passkey" while it has a
// passkey, else none, which also drops the recovery codes. It reports
// whether the account has a second factor afterwards.
// An account with a system role needs proof (decision P151d).
func SyncSecondFactor(ctx context.Context, q store.Querier, proof signinproof.Proof, accountID int64, now time.Time) (bool, error) {
	if err := ProvedForOwnSignIn(ctx, q, proof, accountID); err != nil {
		return false, err
	}
	var totp string
	if err := q.QueryRow(ctx, `SELECT totp_secret FROM accounts WHERE id = ?`, accountID).Scan(&totp); err != nil {
		return false, err
	}
	n, err := passkeys.Count(ctx, q, accountID)
	if err != nil {
		return false, err
	}
	method := ""
	switch {
	case totp != "":
		method = auth.MethodTOTP
	case n > 0:
		method = auth.MethodPasskey
	}
	if method == "" {
		_, err = q.Exec(ctx, `UPDATE accounts SET second_factor = '', recovery_codes = '' WHERE id = ?`, accountID)
		return false, err
	}
	if _, err := q.Exec(ctx, `UPDATE accounts SET second_factor = ? WHERE id = ?`, method, accountID); err != nil {
		return false, err
	}
	_, err = q.Exec(ctx, `UPDATE sessions SET must_enrol = 0 WHERE account_id = ?`, accountID)
	return true, err
}

// CheckPasskeySignIn is the password check of a sign-in without a
// password: the passkey's answer passed and named the account. The
// lockout applies as for a password, and the attempt is recorded.
func (s *Service) CheckPasskeySignIn(ctx context.Context, a Account, ip string) error {
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	addr := attemptAddress(ip)
	if err := s.checkLockout(ctx, set, a.Username, addr); err != nil {
		return err
	}
	if a.Status != "active" {
		s.record(ctx, a.Username, addr, false)
		return ErrDisabled
	}
	if err := s.CheckDirectoryEntry(ctx, a); err != nil {
		if errors.Is(err, ErrEntryGone) {
			s.record(ctx, a.Username, addr, false)
		}
		return err
	}
	s.record(ctx, a.Username, addr, true)
	return nil
}

// CheckDirectoryEntry is the outside source's part of a proof without
// the password (a passkey's sign-in or step-up). A passkey proves the
// person to this server only: a directory account passes while the
// directory still has its entry, as with its password; ErrEntryGone or
// ErrDirectoryDown otherwise. A provider account passes while its last
// sign-in at the provider is recent enough (ProviderStale), else
// ErrProviderSignInNeeded. Local accounts, and directory accounts with
// the directory switched off, pass without asking.
func (s *Service) CheckDirectoryEntry(ctx context.Context, a Account) error {
	stale, err := s.ProviderStale(ctx, a)
	if err != nil {
		return err
	}
	if stale {
		return ErrProviderSignInNeeded
	}
	if dir := s.directory; dir != nil && a.IdentitySource == SourceLDAP && dir.Enabled(ctx) {
		return dir.Holds(ctx, a)
	}
	return nil
}

// EntryRefused reports whether an error of CheckDirectoryEntry says the
// account may not pass, rather than that the store could not be read.
func EntryRefused(err error) bool {
	return errors.Is(err, ErrDisabled) || errors.Is(err, ErrDirectoryDown) || errors.Is(err, ErrProviderSignInNeeded)
}

// RecordFailure counts a refused proof of the account from the address
// for the lockout (a passkey answer that did not pass at a step-up).
func (s *Service) RecordFailure(ctx context.Context, username, ip string) {
	s.record(ctx, username, attemptAddress(ip), false)
}
