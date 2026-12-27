package authn

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// Codes of the second factor are counted per account over all addresses, on
// top of the lockout per account and address. A code is asked for only after
// the right password, so nobody without it can lock the codes of an account.

// CodeFailures wrong codes within CodeLockout end the account's authenticator
// codes until CodeLockout after the last of them. Its passkeys and recovery
// codes still work. Only a right code starts the count again.
const (
	CodeFailures = 20
	CodeLockout  = time.Hour
)

// What a row of sign_in_attempts says besides a failed (0) and a successful
// (1) sign-in. A wrong code has a failed row of its address too.
const (
	attemptWrongCode = 2
	attemptRightCode = 3
	// attemptWrongSetup is a wrong code of an authenticator app being set up
	attemptWrongSetup = 4
)

// codeTimeout ends a check of a code that the database holds up: one runs at
// a time.
const codeTimeout = 15 * time.Second

// CodesLocked is the moment the codes of an account are refused.
type CodesLocked struct {
	Account Account
	// IP is where the last wrong code came from.
	IP    string
	Until time.Time
}

// SetOnCodesLocked plugs in who tells the person and the admins. Set it
// before the server serves.
func (s *Service) SetOnCodesLocked(fn func(ctx context.Context, l CodesLocked)) { s.onCodesLocked = fn }

// CheckCode checks a code of the account's second factor, or one of its
// recovery codes, which is used up then, and counts it. nil is a right code;
// the refusals are ErrCode and, once the account had too many wrong ones, a
// *LockedError with Codes. The caller has checked the password.
func (s *Service) CheckCode(ctx context.Context, a Account, code, ip string) error {
	if strings.TrimSpace(code) == "" {
		return ErrCode
	}
	// Whoever hangs up is counted and told of all the same
	ctx = context.WithoutCancel(ctx)
	until, err := s.countCode(ctx, a, code)
	if errors.Is(err, ErrCode) {
		s.metrics.TwoFactorFailure()
		s.record(ctx, a.Username, attemptAddress(ip), false)
		if !until.IsZero() && s.onCodesLocked != nil {
			s.onCodesLocked(ctx, CodesLocked{Account: a, IP: ip, Until: until})
		}
	}
	return err
}

// countCode checks a code under the count of the account's wrong ones. The
// attempt is written as a wrong one before the check, so a code that cannot be
// counted is not checked. until is set with the wrong code that locks the
// authenticator codes: how long they are refused.
func (s *Service) countCode(ctx context.Context, a Account, code string) (until time.Time, err error) {
	ctx, cancel := context.WithTimeout(ctx, codeTimeout)
	defer cancel()
	s.codes.Lock()
	defer s.codes.Unlock()
	none := time.Time{}
	locked, err := s.codesLockedUntil(ctx, a.Username)
	if err != nil {
		return none, err
	}
	if !locked.IsZero() {
		if authenticatorCode(code) {
			// Not counted for the address either, or trying it a few times
			// would lock out the recovery code too
			s.metrics.Login(metrics.LoginLocked)
			return none, &LockedError{Codes: true, RetryAfter: locked.Sub(s.now())}
		}
		ok, err := s.useRecoveryCode(ctx, a, code)
		if err != nil {
			return none, err
		}
		if !ok {
			return none, ErrCode
		}
		_, _ = s.attempt(ctx, a.Username, attemptRightCode)
		return none, nil
	}
	id, err := s.attempt(ctx, a.Username, attemptWrongCode)
	if err != nil {
		return none, err
	}
	ok, err := s.verifySecondFactor(ctx, a, code)
	if err != nil {
		// Nobody knows whether it was wrong
		_, _ = s.db.Exec(ctx, `DELETE FROM sign_in_attempts WHERE id = ?`, id)
		return none, err
	}
	if ok {
		_, _ = s.db.Exec(ctx, `UPDATE sign_in_attempts SET success = ? WHERE id = ?`, attemptRightCode, id)
		return none, nil
	}
	// The row is there: the next code finds a lock this look cannot read
	until, _ = s.codesLockedUntil(ctx, a.Username)
	return until, ErrCode
}

// authenticatorCode reports whether code has the form of an authenticator
// app's, not of a recovery code.
func authenticatorCode(code string) bool {
	return len(strings.ReplaceAll(strings.TrimSpace(code), " ", "")) == auth.TOTPDigits
}

// attempt writes a row of a code. It has no address: the count has none.
func (s *Service) attempt(ctx context.Context, username string, what int) (int64, error) {
	return s.db.Insert(ctx, `INSERT INTO sign_in_attempts (username, ip, success, at) VALUES (?, '', ?, ?)`,
		username, what, store.TimeValue(s.now()))
}

// codesLockedUntil is how long the account's authenticator codes are
// refused, zero when they are not.
func (s *Service) codesLockedUntil(ctx context.Context, username string) (time.Time, error) {
	now := s.now()
	rows, err := s.db.Query(ctx, `SELECT at FROM sign_in_attempts WHERE username = ? AND success = ? AND at > ? AND at <= ?
		AND id > (SELECT COALESCE(MAX(id), 0) FROM sign_in_attempts WHERE username = ? AND success = ?)
		ORDER BY at DESC, id DESC LIMIT ?`,
		username, attemptWrongCode, store.TimeValue(now.Add(-2*CodeLockout)), store.TimeValue(now), username, attemptRightCode, CodeFailures)
	if err != nil {
		return time.Time{}, err
	}
	defer rows.Close()
	var newest, oldest httpx.Time
	n := 0
	for rows.Next() {
		if err := rows.Scan(&oldest); err != nil {
			return time.Time{}, err
		}
		if n++; n == 1 {
			newest = oldest
		}
	}
	if err := rows.Err(); err != nil {
		return time.Time{}, err
	}
	until := newest.Add(CodeLockout)
	if n < CodeFailures || !oldest.After(newest.Add(-CodeLockout)) || !until.After(now) {
		return time.Time{}, nil
	}
	return until, nil
}

// CheckSetupCode checks the first code of an authenticator app that is being
// set up and counts it. It returns the step to store with the secret, or
// ErrCode; ended says that this setup had too many wrong ones, and the caller
// drops its secret. Nobody is locked out: the next setup has a new secret.
func (s *Service) CheckSetupCode(ctx context.Context, a Account, secret, code string) (step int64, ended bool, err error) {
	if strings.TrimSpace(code) == "" {
		return 0, false, ErrCode
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), codeTimeout)
	defer cancel()
	s.codes.Lock()
	defer s.codes.Unlock()
	if _, err := s.attempt(ctx, a.Username, attemptWrongSetup); err != nil {
		return 0, false, err
	}
	var n int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM sign_in_attempts WHERE username = ? AND success = ?`, a.Username, attemptWrongSetup).Scan(&n); err != nil {
		return 0, false, err
	}
	if n > CodeFailures {
		return 0, true, ErrCode
	}
	step, ok := auth.CheckTOTP(secret, code, s.now(), 0)
	if !ok {
		return 0, n == CodeFailures, ErrCode
	}
	return step, false, nil
}

// ForgetSetupCodes starts the count of CheckSetupCode for a new secret. With
// confirmed the app of the last one is on: its codes are new, so the wrong
// ones of the app before do not count against them.
func (s *Service) ForgetSetupCodes(ctx context.Context, q store.Querier, username string, confirmed bool) error {
	if _, err := q.Exec(ctx, `DELETE FROM sign_in_attempts WHERE username = ? AND success = ?`, username, attemptWrongSetup); err != nil || !confirmed {
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO sign_in_attempts (username, ip, success, at) VALUES (?, '', ?, ?)`, username, attemptRightCode, store.TimeValue(s.now()))
	return err
}
