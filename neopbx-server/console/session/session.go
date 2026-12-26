// Package session keeps the browser sessions of the console.
//
// A session is a row of the sessions table and a cookie:
//
//	neopbx.sid=<64 hex characters>     Path=/, HttpOnly, SameSite=Lax
//
// Secure when the request came over HTTPS. The table holds the SHA-256 of
// the cookie's value, never the value. A session ends:
//
//   - after Policy.Idle without activity (not for "remember me");
//   - at its absolute end, Policy.MaxAge after sign-in, or
//     Policy.RememberMaxAge with "remember me";
//   - when the account signs out, signs out everywhere, changes its
//     password, is disabled or deleted, or has more than
//     Policy.MaxPerAccount sessions (the oldest ends);
//   - when an admin ends it.
//
// A session can carry "sign in as": then it speaks for another account
// until the impersonation ends (impersonating_id and the fields after it).
package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
)

// CookieName is the session cookie.
const CookieName = "neopbx.sid"

// Policy says when sessions end.
type Policy struct {
	// Idle ends a session without activity; 0 never does.
	Idle time.Duration
	// MaxAge is the absolute end after sign-in; 0 is none.
	MaxAge time.Duration
	// RememberMaxAge is the absolute end of a "remember me" session.
	RememberMaxAge time.Duration
	// MaxPerAccount is how many sessions an account may hold at once.
	MaxPerAccount int
}

// WarnBefore is how long before an idle or absolute end the console warns.
const WarnBefore = time.Minute

// Session is a row of the sessions table.
type Session struct {
	ID        int64
	AccountID int64
	CreatedAt time.Time
	// LastSeenAt is the last activity.
	LastSeenAt time.Time
	// ExpiresAt is the absolute end; zero for none.
	ExpiresAt time.Time
	Remember  bool
	IP        string
	UserAgent string
	// MustEnrol is set while the account must turn on a second factor
	// before it may do anything else.
	MustEnrol bool
	// StepUpAt is when the person last proved the password again.
	StepUpAt time.Time
	// The impersonation the session carries, if any.
	Impersonating     int64
	ImpersonateReason string
	ImpersonateStart  time.Time
	ImpersonateEnd    time.Time
	ImpersonateExtend bool
	// Binding is a value only this session has, for the CSRF token.
	Binding string
	// EndingAt is when the person signed out during an emergency call, zero
	// otherwise; EndingDevice is the device on that call (SetEnding).
	EndingAt     time.Time
	EndingDevice string
}

// State is the answer of Lookup.
type State int

// The states of a looked-up cookie.
const (
	// None: no session has this cookie (signed out, or ended and gone).
	None State = iota
	// Active: the session is good.
	Active
	// Idle: the session ended for inactivity (and is gone now).
	Idle
	// Expired: the session reached its absolute end (and is gone now).
	Expired
	// Ending: the person signed out during an emergency call. The session
	// carries that call's phone socket and nothing else (#2598).
	Ending
)

// Store reads and writes sessions.
type Store struct {
	db  *store.DB
	now func() time.Time
}

// NewStore returns a store on db. now is the clock; nil is time.Now.
func NewStore(db *store.DB, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{db: db, now: now}
}

const columns = `id, account_id, created_at, last_seen_at, expires_at, remember, ip, user_agent, must_enrol,
	step_up_at, impersonating_id, impersonation_reason, impersonation_started_at, impersonation_expires_at,
	impersonation_extended, token_hash, ending_at, ending_device`

func scan(s interface{ Scan(...any) error }) (Session, error) {
	var x Session
	var created, seen, expires, stepUp, impStart, impEnd, ending httpx.Time
	var remember, enrol, extended int
	var imp sql.NullInt64
	err := s.Scan(&x.ID, &x.AccountID, &created, &seen, &expires, &remember, &x.IP, &x.UserAgent, &enrol,
		&stepUp, &imp, &x.ImpersonateReason, &impStart, &impEnd, &extended, &x.Binding, &ending, &x.EndingDevice)
	x.CreatedAt, x.LastSeenAt, x.ExpiresAt, x.StepUpAt = created.Time, seen.Time, expires.Time, stepUp.Time
	x.ImpersonateStart, x.ImpersonateEnd, x.EndingAt = impStart.Time, impEnd.Time, ending.Time
	x.Remember, x.MustEnrol, x.ImpersonateExtend = remember == 1, enrol == 1, extended == 1
	x.Impersonating = imp.Int64
	return x, err
}

func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Create starts a session for the account and returns the cookie value.
// The account's oldest sessions end so it holds at most
// policy.MaxPerAccount.
func (s *Store) Create(ctx context.Context, accountID int64, remember, mustEnrol bool, ip, userAgent string, p Policy) (string, Session, error) {
	token, err := auth.NewToken()
	if err != nil {
		return "", Session{}, err
	}
	now := s.now().UTC()
	age := p.MaxAge
	if remember {
		age = p.RememberMaxAge
	}
	var expires any
	if age > 0 {
		expires = store.TimeValue(now.Add(age))
	} else {
		expires = store.TimeValue(now.Add(100 * 365 * 24 * time.Hour))
	}
	userAgent = cleantext.Cut(userAgent, 400)
	var sess Session
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		id, err := tx.Insert(ctx, `INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at, remember, ip, user_agent, must_enrol)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			auth.HashToken(token), accountID, store.TimeValue(now), store.TimeValue(now), expires, flag(remember), ip, userAgent, flag(mustEnrol))
		if err != nil {
			return err
		}
		if p.MaxPerAccount > 0 {
			// The newest MaxPerAccount stay
			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE account_id = ? AND ending_at IS NULL AND id NOT IN
				(SELECT id FROM sessions WHERE account_id = ? AND ending_at IS NULL ORDER BY created_at DESC, id DESC LIMIT ?)`,
				accountID, accountID, p.MaxPerAccount); err != nil {
				return err
			}
		}
		sess, err = scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM sessions WHERE id = ?`, id))
		return err
	})
	if err != nil {
		return "", Session{}, fmt.Errorf("start a session: %w", err)
	}
	return token, sess, nil
}

// Lookup finds the session of a cookie value. A session that ended is
// deleted and reported as Idle or Expired; one that is Ending comes along.
func (s *Store) Lookup(ctx context.Context, token string, p Policy) (Session, State, error) {
	sess, state, err := s.read(ctx, token, p)
	if err != nil {
		return Session{}, None, err
	}
	if state != Active && state != Ending {
		if sess.ID != 0 {
			_ = s.dropEnded(ctx, sess.ID)
		}
		return Session{}, state, nil
	}
	return sess, state, nil
}

// Peek finds the session of a cookie value without deleting one that
// ended, so a socket refusal leaves the reason for the browser's next
// HTTP request.
func (s *Store) Peek(ctx context.Context, token string, p Policy) (Session, State, error) {
	sess, state, err := s.read(ctx, token, p)
	if err != nil || state != Active && state != Ending {
		return Session{}, state, err
	}
	return sess, state, nil
}

func (s *Store) read(ctx context.Context, token string, p Policy) (Session, State, error) {
	if len(token) != 64 {
		return Session{}, None, nil
	}
	sess, err := scan(s.db.QueryRow(ctx, `SELECT `+columns+` FROM sessions WHERE token_hash = ?`, auth.HashToken(token)))
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, None, nil
	}
	if err != nil {
		return Session{}, None, fmt.Errorf("read a session: %w", err)
	}
	return sess, sess.State(s.now(), p), nil
}

func (sess Session) State(now time.Time, p Policy) State {
	switch {
	case !sess.ExpiresAt.IsZero() && !now.Before(sess.ExpiresAt):
		return Expired
	case p.MaxAge > 0 && !sess.Remember && now.Sub(sess.CreatedAt) >= p.MaxAge:
		// The policy was shortened after the session began
		return Expired
	case p.Idle > 0 && !sess.Remember && now.Sub(sess.LastSeenAt) >= p.Idle:
		return Idle
	case !sess.EndingAt.IsZero():
		return Ending
	}
	return Active
}

// SetEnding marks a session whose person signed out during an emergency
// call of device: until EndEnding it carries that call's phone socket alone.
func (s *Store) SetEnding(ctx context.Context, id int64, device string) error {
	_, err := s.db.Exec(ctx, `UPDATE sessions SET ending_at = ?, ending_device = ? WHERE id = ? AND ending_at IS NULL`, store.TimeValue(s.now()), device, id)
	return err
}

// ListEnding lists the sessions that are Ending.
func (s *Store) ListEnding(ctx context.Context) ([]Session, error) {
	rows, err := s.db.Query(ctx, `SELECT `+columns+` FROM sessions WHERE ending_at IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		sess, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

// EndEnding ends a session that is Ending: the sign-out it waited for. It
// leaves any other alone.
func (s *Store) EndEnding(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE id = ? AND ending_at IS NOT NULL`, id)
	return err
}

// touchEvery is how often activity is written: more often changes
// nothing a person could notice.
const touchEvery = 10 * time.Second

// Touch records activity on the session.
func (s *Store) Touch(ctx context.Context, sess Session) error {
	now := s.now()
	if now.Sub(sess.LastSeenAt) < touchEvery {
		return nil
	}
	_, err := s.db.Exec(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ?`, store.TimeValue(now), sess.ID)
	return err
}

// Get reads a session by id.
func (s *Store) Get(ctx context.Context, id int64) (Session, bool, error) {
	sess, err := scan(s.db.QueryRow(ctx, `SELECT `+columns+` FROM sessions WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, nil
	}
	return sess, err == nil, err
}

// dropEnded removes a session that has ended already: expired or idle
// too long.
func (s *Store) dropEnded(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE id = ?`, id)
	return err
}

// Delete ends one session. Ending one of an account with a system role
// needs proof (decision P151d).
func (s *Store) Delete(ctx context.Context, proof signinproof.Proof, id int64) error {
	// The check and the write in one transaction, so the account's
	// system role cannot change between them (decision P151e)
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		var account int64
		err := tx.QueryRow(ctx, `SELECT account_id FROM sessions WHERE id = ?`, id).Scan(&account)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := access.ProvedForOwnSignIn(ctx, tx, proof, account); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM sessions WHERE id = ?`, id)
		return err
	})
}

// DeleteAccount ends every session of the account except keep (0 for
// none) and returns how many ended. For an account with a system role it
// needs proof (decision P151d).
func (s *Store) DeleteAccount(ctx context.Context, q store.Querier, proof signinproof.Proof, accountID, keep int64) (int64, error) {
	if err := access.ProvedForOwnSignIn(ctx, q, proof, accountID); err != nil {
		return 0, err
	}
	res, err := q.Exec(ctx, `DELETE FROM sessions WHERE account_id = ? AND id <> ?`, accountID, keep)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// List lists the account's sessions, newest first, without one that only
// waits for the end of an emergency call: its person signed out.
func (s *Store) List(ctx context.Context, accountID int64) ([]Session, error) {
	rows, err := s.db.Query(ctx, `SELECT `+columns+` FROM sessions WHERE account_id = ? AND ending_at IS NULL ORDER BY created_at DESC, id DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		sess, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

// ListActive lists a page of the unexpired sessions of the accounts the
// condition picks, most recently seen first, and how many there are; like
// List without those that are Ending. The
// condition is on the accounts table named a, with its arguments, so the
// database filters, counts and pages.
func (s *Store) ListActive(ctx context.Context, accounts string, args []any, limit, offset int) ([]Session, int, error) {
	where := `expires_at > ? AND ending_at IS NULL AND account_id IN (SELECT a.id FROM accounts a WHERE ` + accounts + `)`
	all := append([]any{store.TimeValue(s.now().UTC())}, args...)
	var total int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM sessions WHERE `+where, all...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+columns+` FROM sessions WHERE `+where+` ORDER BY last_seen_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(all, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		sess, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sess)
	}
	return out, total, rows.Err()
}

// SetStepUp records that the person proved the password again now.
func (s *Store) SetStepUp(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `UPDATE sessions SET step_up_at = ? WHERE id = ?`, store.TimeValue(s.now()), id)
	return err
}

// ClearMustEnrol lifts the enrolment requirement of the account's
// sessions.
func (s *Store) ClearMustEnrol(ctx context.Context, accountID int64) error {
	_, err := s.db.Exec(ctx, `UPDATE sessions SET must_enrol = 0 WHERE account_id = ?`, accountID)
	return err
}

// StartImpersonation makes the session speak for target until end.
func (s *Store) StartImpersonation(ctx context.Context, id, target int64, reason string, end time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE sessions SET impersonating_id = ?, impersonation_reason = ?, impersonation_started_at = ?,
		impersonation_expires_at = ?, impersonation_extended = 0, step_up_at = NULL WHERE id = ?`,
		target, reason, store.TimeValue(s.now()), store.TimeValue(end), id)
	return err
}

// ExtendImpersonation moves the end of the impersonation once; ok is
// false when it was extended before or there is none.
func (s *Store) ExtendImpersonation(ctx context.Context, id int64, end time.Time) (bool, error) {
	res, err := s.db.Exec(ctx, `UPDATE sessions SET impersonation_expires_at = ?, impersonation_extended = 1
		WHERE id = ? AND impersonating_id IS NOT NULL AND impersonation_extended = 0`, store.TimeValue(end), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// StopImpersonation gives the session back to its own account.
func (s *Store) StopImpersonation(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `UPDATE sessions SET impersonating_id = NULL, impersonation_reason = '', impersonation_started_at = NULL,
		impersonation_expires_at = NULL, impersonation_extended = 0, step_up_at = NULL WHERE id = ?`, id)
	return err
}

// SetCookie sets the session cookie. A "remember me" session's cookie
// lasts until its end; any other lives as long as the browser.
func SetCookie(w http.ResponseWriter, token string, sess Session, secure bool) {
	c := &http.Cookie{Name: CookieName, Value: token, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode}
	if sess.Remember && !sess.ExpiresAt.IsZero() {
		c.Expires = sess.ExpiresAt.UTC()
		c.MaxAge = int(sess.ExpiresAt.Sub(sess.CreatedAt).Seconds())
	}
	http.SetCookie(w, c)
}

// ClearCookie removes the session cookie from the browser.
func ClearCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true, Secure: secure,
		SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(0, 0)})
}

// FromRequest is the cookie's value, "" for none.
func FromRequest(r *http.Request) string {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(c.Value)
}
