// Package appsession keeps the credentials and install keys of native apps.
package appsession

import (
	"context"
	"database/sql"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const (
	AccessLifetime  = 10 * time.Minute
	RefreshLifetime = 90 * 24 * time.Hour
	SessionLifetime = 365 * 24 * time.Hour
	EnrolLifetime   = 5 * time.Minute
	MaxSessions     = 10
	// MaxReissues is how often one refresh token gets a fresh pair again
	// while none of the pairs it got was used (#1832).
	MaxReissues = 10
	// SetupLifetime is how long a session an invitation made may wait for
	// the person's own password or passkey (SignIn.Setup).
	SetupLifetime = time.Hour
)

var (
	// ErrReused: a replaced or older refresh token came with the install's
	// own proof. The session has ended.
	ErrReused = errors.New("app session: refresh token reused")
	// ErrNotKept: a refresh token came again more than MaxReissues times
	// and none of the pairs it got was used. The session has ended.
	ErrNotKept = errors.New("app session: renewed pairs not kept")
)

type Store struct {
	db        *store.DB
	now       func() time.Time
	onRevoked func()
	onSignIn  func()
}

func New(db *store.DB, now func() time.Time) *Store {
	return &Store{db: db, now: now}
}

// SetOnRevoked registers a callback called after a committed transaction
// ends an app session (eviction, refresh reuse, removal or housekeeping
// of an expired one), so Asterisk drops its linked calling device.
func (s *Store) SetOnRevoked(fn func()) { s.onRevoked = fn }

// SetOnSignIn registers a callback called after a committed transaction
// made a session, for the count of sign-ins.
func (s *Store) SetOnSignIn(fn func()) { s.onSignIn = fn }

// created runs the callbacks of a session that was made.
func (s *Store) created(evicted bool) {
	if s.onSignIn != nil {
		s.onSignIn()
	}
	if evicted {
		s.notifyRevoked()
	}
}

func (s *Store) notifyRevoked() {
	if s.onRevoked != nil {
		s.onRevoked()
	}
}

// Install is the account's label for an install and its calling device kind.
type Install struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func CleanName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	return name, utf8.ValidString(name) && utf8.RuneCountInString(name) <= 64 &&
		!strings.ContainsAny(name, "\"<>\\;") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (in Install) Clean() (Install, bool) {
	var ok bool
	in.Name, ok = CleanName(in.Name)
	if in.Kind != "mobile" && in.Kind != "desktop" {
		return in, false
	}
	if in.Name == "" {
		in.Name = "NeoPBX"
	}
	return in, ok
}

type Session struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Kind            string     `json:"kind"`
	CreatedAt       httpx.Time `json:"created_at"`
	LastUsed        httpx.Time `json:"last_used_at"`
	ExpiresAt       httpx.Time `json:"expires_at"`
	DeviceID        string     `json:"device_id,omitempty"`
	AccountID       int64      `json:"-"`
	StepUpAt        httpx.Time `json:"-"`
	AccessExpiresAt httpx.Time `json:"-"`
	// SetupRequired says the session came from an invitation and may only
	// set the person's own password or passkey (FinishSetup).
	SetupRequired bool `json:"-"`
	key           string
	accessUsed    bool
}

// SocketSession names a phone app's session for its sockets
// (ws.AcceptOptions.Session), "" for any other client.
func (s *Session) SocketSession() string {
	if s == nil || s.Kind != "mobile" {
		return ""
	}
	return s.ID
}

type Pair struct {
	SessionID        string     `json:"session_id"`
	TokenType        string     `json:"token_type"`
	AccessToken      string     `json:"access_token"`
	RefreshToken     string     `json:"refresh_token"`
	AccessExpiresAt  httpx.Time `json:"access_expires_at"`
	RefreshExpiresAt httpx.Time `json:"refresh_expires_at"`
}

func newPair(id string, now, end time.Time) (Pair, error) {
	access, err := auth.NewToken()
	if err != nil {
		return Pair{}, err
	}
	refresh, err := auth.NewToken()
	if err != nil {
		return Pair{}, err
	}
	accessEnd := now.Add(AccessLifetime)
	if accessEnd.After(end) {
		accessEnd = end
	}
	return Pair{SessionID: id, TokenType: "DPoP", AccessToken: "npa_" + access, RefreshToken: "npr_" + refresh,
		AccessExpiresAt: httpx.TimeOf(accessEnd), RefreshExpiresAt: httpx.TimeOf(end)}, nil
}

func saveRefresh(ctx context.Context, tx *store.Tx, pair Pair) error {
	_, err := tx.Exec(ctx, `INSERT INTO app_refresh_tokens (hash, session_id) VALUES (?, ?)`,
		digest(pair.RefreshToken), pair.SessionID)
	return err
}

type SignIn struct {
	EnrolmentRequiresSecondFactor bool
	AccountID                     int64
	AuthVersion                   int64
	Install                       Install
	Thumbprint                    string
	Method                        string
	IP                            string
	// ProviderID and ProviderSIDHash are the identity provider the sign-in
	// came through and that provider's session (identity.SIDHash), 0 and ""
	// for the other ways: a provider's logout ends the sign-ins of its
	// session.
	ProviderID      int64
	ProviderSIDHash string
	// Setup makes a session that may only set the person's own sign-in:
	// it lasts SetupLifetime and does not count as the account's sign-in
	// until FinishSetup.
	Setup bool
}

func (s *Store) Create(ctx context.Context, in SignIn) (Pair, error) {
	var pair Pair
	var evicted bool
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		pair, _, _, evicted, err = s.create(ctx, tx, in)
		return err
	})
	if err == nil {
		s.created(evicted)
	}
	return pair, err
}

// CreateAfter is Create with a check that runs first in the same
// transaction and may change the sign-in, such as using an invitation and
// naming its account. An error from check makes no session.
func (s *Store) CreateAfter(ctx context.Context, in SignIn, check func(*store.Tx, *SignIn) error) (Pair, error) {
	var pair Pair
	var evicted bool
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := check(tx, &in); err != nil {
			return err
		}
		var err error
		pair, _, _, evicted, err = s.create(ctx, tx, in)
		return err
	})
	if err == nil {
		s.created(evicted)
	}
	return pair, err
}

func (s *Store) create(ctx context.Context, tx *store.Tx, in SignIn) (Pair, string, string, bool, error) {
	// Serialize sign-ins, password changes and disable for this account.
	lock := s.db.Pick("", " FOR UPDATE")
	var username, status string
	var version int64
	err := tx.QueryRow(ctx, `SELECT username, status, app_auth_version FROM accounts WHERE id = ?`+lock, in.AccountID).
		Scan(&username, &status, &version)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (status != "active" || version != in.AuthVersion) {
		return Pair{}, "", "", false, ErrInvalid
	}
	if err != nil {
		return Pair{}, "", "", false, err
	}
	now := s.now()
	var id string
	if err := tx.QueryRow(ctx, `SELECT id FROM app_sessions WHERE account_id = ? AND thumbprint = ?`,
		in.AccountID, in.Thumbprint).Scan(&id); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Pair{}, "", "", false, err
	}
	actor := auditlog.Actor{ID: in.AccountID, Name: username, Via: auditlog.ViaApp, IP: in.IP}
	reusedInstall := id != ""
	// Signing in again on an install replaces all its credentials and
	// keeps the same session and calling device when still active.
	if id == "" {
		if id, err = auth.NewToken(); err != nil {
			return Pair{}, "", "", false, err
		}
	}
	var provider any
	if in.ProviderID > 0 {
		provider = in.ProviderID
	}
	lifetime, setup := RefreshLifetime, 0
	if in.Setup {
		lifetime, setup = SetupLifetime, 1
	}
	pair, err := newPair(id, now, now.Add(lifetime))
	if err != nil {
		return Pair{}, "", "", false, err
	}
	name := in.Install.Name
	if reusedInstall {
		var devName string
		if err := tx.QueryRow(ctx, `SELECT name FROM devices WHERE app_session_id = ?`, id).Scan(&devName); err == nil && devName != "" {
			name = devName
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Pair{}, "", "", false, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO app_sessions
		(id, account_id, name, kind, thumbprint, access_hash, access_used, created_at, last_used_at, access_expires_at, expires_at, setup_required,
		identity_provider_id, provider_sid_hash)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET
		name = excluded.name, kind = excluded.kind, access_hash = excluded.access_hash, access_used = 0, created_at = excluded.created_at,
		last_used_at = excluded.last_used_at, access_expires_at = excluded.access_expires_at, expires_at = excluded.expires_at, step_up_at = NULL,
		setup_required = excluded.setup_required, identity_provider_id = excluded.identity_provider_id,
		provider_sid_hash = excluded.provider_sid_hash`,
		id, in.AccountID, name, in.Install.Kind, in.Thumbprint, digest(pair.AccessToken),
		store.TimeValue(now), store.TimeValue(now), store.TimeValue(pair.AccessExpiresAt.Time), store.TimeValue(pair.RefreshExpiresAt.Time), setup,
		provider, in.ProviderSIDHash); err != nil {
		return Pair{}, "", "", false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM app_refresh_tokens WHERE session_id = ?`, id); err != nil {
		return Pair{}, "", "", false, err
	}
	if reusedInstall {
		// A new sign-in on an existing install must not inherit stale push
		// registrations or pending wake items from the previous sign-in.
		if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_devices WHERE app_session_id = ?`, id); err != nil {
			return Pair{}, "", "", false, err
		}
		// and the account registration of a sign-in without a calling
		// device, with its items (#1614)
		if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_installs WHERE app_session_id = ?`, id); err != nil {
			return Pair{}, "", "", false, err
		}
	}
	if err := saveRefresh(ctx, tx, pair); err != nil {
		return Pair{}, "", "", false, err
	}
	// Evict the least recently used installs, and all their credentials.
	rows, err := tx.Query(ctx, `SELECT id FROM app_sessions WHERE account_id = ? AND id <> ?
		ORDER BY last_used_at DESC, id LIMIT 100 OFFSET ?`, in.AccountID, id, MaxSessions-1)
	if err != nil {
		return Pair{}, "", "", false, err
	}
	var old []string
	for rows.Next() {
		var stale string
		if err := rows.Scan(&stale); err != nil {
			rows.Close()
			return Pair{}, "", "", false, err
		}
		old = append(old, stale)
	}
	if err := rows.Close(); err != nil {
		return Pair{}, "", "", false, err
	}
	if err := rows.Err(); err != nil {
		return Pair{}, "", "", false, err
	}
	for _, stale := range old {
		if _, err := tx.Exec(ctx, `DELETE FROM app_sessions WHERE id = ?`, stale); err != nil {
			return Pair{}, "", "", false, err
		}
		if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "app_session.removed", TargetType: "app_session",
			TargetID: stale, Details: map[string]any{"reason": "limit"}}); err != nil {
			return Pair{}, "", "", false, err
		}
	}
	if !in.Setup {
		if _, err := tx.Exec(ctx, `UPDATE accounts SET last_sign_in_at = ?, last_sign_in_ip = ? WHERE id = ?`,
			store.TimeValue(now), in.IP, in.AccountID); err != nil {
			return Pair{}, "", "", false, err
		}
	}
	err = auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "app_session.signed_in", TargetType: "app_session",
		TargetID: id, Details: map[string]any{"method": in.Method, "kind": in.Install.Kind}})
	return pair, username, name, len(old) > 0 || reusedInstall, err
}

const columns = `s.id, s.account_id, s.name, s.kind, s.thumbprint, s.access_used, s.created_at, s.last_used_at,
	s.expires_at, s.access_expires_at, s.step_up_at, s.setup_required`

func scan(row interface{ Scan(...any) error }) (Session, error) {
	var sess Session
	var used, setup int
	err := row.Scan(&sess.ID, &sess.AccountID, &sess.Name, &sess.Kind, &sess.key, &used, &sess.CreatedAt,
		&sess.LastUsed, &sess.ExpiresAt, &sess.AccessExpiresAt, &sess.StepUpAt, &setup)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrInvalid
	}
	sess.accessUsed, sess.SetupRequired = used != 0, setup != 0
	return sess, err
}

func (s *Store) Verify(ctx context.Context, token, proof, method, target string) (Session, error) {
	if len(token) != 68 || !strings.HasPrefix(token, "npa_") {
		return Session{}, ErrInvalid
	}
	now := s.now()
	accessHash := digest(token)
	sess, err := scan(s.db.QueryRow(ctx, `SELECT `+columns+` FROM app_sessions s JOIN accounts a ON a.id = s.account_id
		WHERE s.access_hash = ? AND a.status = 'active' AND s.access_expires_at > ? AND s.expires_at > ?`,
		accessHash, store.TimeValue(now), store.TimeValue(now)))
	if err != nil {
		return Session{}, err
	}
	key, err := s.Prove(ctx, proof, method, target, token)
	if err != nil {
		return Session{}, err
	}
	if !equal(key, sess.key) {
		return Session{}, ErrInvalid
	}
	if !sess.accessUsed {
		var res sql.Result
		if now.Sub(sess.LastUsed.Time) >= time.Minute {
			res, err = s.db.Exec(ctx, `UPDATE app_sessions SET access_used = 1, last_used_at = ? WHERE id = ? AND access_hash = ?`,
				store.TimeValue(now), sess.ID, accessHash)
		} else {
			res, err = s.db.Exec(ctx, `UPDATE app_sessions SET access_used = 1 WHERE id = ? AND access_hash = ?`,
				sess.ID, accessHash)
		}
		if err != nil {
			return Session{}, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			if err != nil {
				return Session{}, err
			}
			return Session{}, ErrInvalid
		}
		sess.accessUsed = true
	} else if now.Sub(sess.LastUsed.Time) >= time.Minute {
		if _, err := s.db.Exec(ctx, `UPDATE app_sessions SET last_used_at = ? WHERE id = ? AND last_used_at < ?`,
			store.TimeValue(now), sess.ID, store.TimeValue(now)); err != nil {
			return Session{}, err
		}
	}
	return sess, nil
}

// Refresh consumes one refresh token (#1832). The current token rotates.
// The token before it, whose answer was lost, gets a fresh pair again while
// the pair it got was never used (its access token unused, its refresh
// token unspent): that pair stays known as superseded. After MaxReissues
// such answers the session ends with ErrNotKept. Any other known token with
// the install's proof ends the session with ErrReused. A proof from another
// key, an unknown token or an ended session is ErrInvalid and changes
// nothing.
func (s *Store) Refresh(ctx context.Context, token, proof, method, target, ip string) (Pair, error) {
	if len(token) != 68 || !strings.HasPrefix(token, "npr_") {
		return Pair{}, ErrInvalid
	}
	// The proof first: without the key, an unknown token and a known one
	// take the same path.
	key, err := s.Prove(ctx, proof, method, target, token)
	if err != nil {
		return Pair{}, err
	}
	hash := digest(token)
	var id string
	err = s.db.QueryRow(ctx, `SELECT session_id FROM app_refresh_tokens WHERE hash = ?`, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Pair{}, ErrInvalid
	}
	if err != nil {
		return Pair{}, err
	}
	var pair Pair
	var ended error
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		now := s.now()
		// Serialize concurrent refreshes for this session: BEGIN IMMEDIATE on
		// SQLite's single write connection, row-level FOR UPDATE on PostgreSQL.
		sess, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM app_sessions s
			WHERE s.id = ? AND s.expires_at > ?`+s.db.Pick("", " FOR UPDATE"), id, store.TimeValue(now)))
		if err != nil {
			return err
		}
		if !equal(key, sess.key) {
			return ErrInvalid
		}
		var spent, superseded, reissues int
		var replacedBy sql.NullString
		err = tx.QueryRow(ctx, `SELECT spent, superseded, reissues, replaced_by FROM app_refresh_tokens WHERE hash = ? AND session_id = ?`,
			hash, id).Scan(&spent, &superseded, &reissues, &replacedBy)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		var username string
		err = tx.QueryRow(ctx, `SELECT username FROM accounts WHERE id = ? AND status = 'active'`, sess.AccountID).Scan(&username)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		actor := auditlog.Actor{ID: sess.AccountID, Name: username, Via: auditlog.ViaApp, IP: ip}
		current := spent == 0 && superseded == 0
		if !current {
			// Answered again only while the pair it got is the current one
			// and unused.
			again := false
			if superseded == 0 && !sess.accessUsed && replacedBy.Valid {
				var childSpent, childSuperseded int
				err = tx.QueryRow(ctx, `SELECT spent, superseded FROM app_refresh_tokens WHERE hash = ? AND session_id = ?`,
					replacedBy.String, id).Scan(&childSpent, &childSuperseded)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				again = err == nil && childSpent == 0 && childSuperseded == 0
			}
			if !again || reissues >= MaxReissues {
				if _, err := tx.Exec(ctx, `DELETE FROM app_sessions WHERE id = ?`, id); err != nil {
					return err
				}
				if !again {
					ended = ErrReused
					return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "app_session.refresh_reused", TargetType: "app_session", TargetID: id})
				}
				ended = ErrNotKept
				return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "app_session.not_kept", TargetType: "app_session", TargetID: id})
			}
		}
		end := now.Add(RefreshLifetime)
		if absolute := sess.CreatedAt.Add(SessionLifetime); end.After(absolute) {
			end = absolute
		}
		if sess.SetupRequired && end.After(sess.ExpiresAt.Time) {
			// A refresh never stretches the time to finish the setup.
			end = sess.ExpiresAt.Time
		}
		if pair, err = newPair(id, now, end); err != nil {
			return err
		}
		newHash := digest(pair.RefreshToken)
		if current {
			if _, err := tx.Exec(ctx, `UPDATE app_refresh_tokens SET spent = 1, replaced_by = ? WHERE hash = ?`,
				newHash, hash); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE app_refresh_tokens SET superseded = 1 WHERE hash = ?`, replacedBy.String); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE app_refresh_tokens SET replaced_by = ?, reissues = reissues + 1 WHERE hash = ?`,
				newHash, hash); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE app_sessions SET access_hash = ?, access_used = 0, last_used_at = ?, access_expires_at = ?, expires_at = ? WHERE id = ?`,
			digest(pair.AccessToken), store.TimeValue(now), store.TimeValue(pair.AccessExpiresAt.Time), store.TimeValue(end), id); err != nil {
			return err
		}
		if err := saveRefresh(ctx, tx, pair); err != nil {
			return err
		}
		if current {
			return nil
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "app_session.refresh_reissued", TargetType: "app_session", TargetID: id})
	})
	if err == nil && ended != nil {
		s.notifyRevoked()
		return Pair{}, ended
	}
	return pair, err
}

// FinishSetup ends the setup of a session an invitation made, in the
// transaction that stored the person's own password or passkey: the
// session lasts like any other from now on, and the account counts as
// signed in. ErrInvalid when the session is gone or was not waiting.
func (s *Store) FinishSetup(ctx context.Context, tx *store.Tx, sess Session, ip string) error {
	now := s.now()
	end := now.Add(RefreshLifetime)
	res, err := tx.Exec(ctx, `UPDATE app_sessions SET setup_required = 0, expires_at = ? WHERE id = ? AND account_id = ?
		AND setup_required = 1 AND expires_at > ?`, store.TimeValue(end), sess.ID, sess.AccountID, store.TimeValue(now))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		if err != nil {
			return err
		}
		return ErrInvalid
	}
	_, err = tx.Exec(ctx, `UPDATE accounts SET last_sign_in_at = ?, last_sign_in_ip = ? WHERE id = ?`,
		store.TimeValue(now), ip, sess.AccountID)
	return err
}

func (s *Store) Active(ctx context.Context, sess Session) (bool, error) {
	var active int
	err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM app_sessions s JOIN accounts a ON a.id = s.account_id
		WHERE s.id = ? AND s.account_id = ? AND s.created_at = ? AND a.status = 'active' AND s.expires_at > ?`,
		sess.ID, sess.AccountID, store.TimeValue(sess.CreatedAt.Time), store.TimeValue(s.now())).Scan(&active)
	return active == 1, err
}

// AccessActive is Active, and the session's newest access token has not ended: an
// app that renews it keeps the sockets it opened with an older one.
func (s *Store) AccessActive(ctx context.Context, sess Session) (bool, error) {
	var current int
	err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM app_sessions WHERE id = ? AND created_at = ? AND access_expires_at > ?`,
		sess.ID, store.TimeValue(sess.CreatedAt.Time), store.TimeValue(s.now())).Scan(&current)
	if err != nil || current != 1 {
		return false, err
	}
	return s.Active(ctx, sess)
}

func (s *Store) SetStepUp(ctx context.Context, sess Session, actor auditlog.Actor, method string) error {
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(ctx, `UPDATE app_sessions SET step_up_at = ? WHERE id = ? AND created_at = ? AND expires_at > ?`,
			store.TimeValue(s.now()), sess.ID, store.TimeValue(sess.CreatedAt.Time), store.TimeValue(s.now()))
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			if err != nil {
				return err
			}
			return ErrInvalid
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "app_session.stepped_up",
			TargetType: "app_session", TargetID: sess.ID, Details: map[string]any{"method": method}})
	})
}

func (s *Store) List(ctx context.Context, account int64, limit, offset int) ([]Session, int, error) {
	now := store.TimeValue(s.now())
	var total int
	err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM app_sessions WHERE account_id = ? AND expires_at > ?`, account, now).Scan(&total)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, `SELECT s.id, s.name, s.kind, s.created_at, s.last_used_at, s.expires_at, d.id
		FROM app_sessions s LEFT JOIN devices d ON d.app_session_id = s.id
		WHERE s.account_id = ? AND s.expires_at > ? ORDER BY s.last_used_at DESC, s.id LIMIT ? OFFSET ?`, account, now, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []Session{}
	for rows.Next() {
		var sess Session
		var device sql.NullString
		if err := rows.Scan(&sess.ID, &sess.Name, &sess.Kind, &sess.CreatedAt, &sess.LastUsed, &sess.ExpiresAt, &device); err != nil {
			return nil, 0, err
		}
		sess.DeviceID = device.String
		items = append(items, sess)
	}
	return items, total, rows.Err()
}

// Ending an app sign-in of an account with a system role needs proof
// (decision P151d).
func (s *Store) Remove(ctx context.Context, proof signinproof.Proof, account int64, id string, actor auditlog.Actor) error {
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := access.ProvedForOwnSignIn(ctx, tx, proof, account); err != nil {
			return err
		}
		res, err := tx.Exec(ctx, `DELETE FROM app_sessions WHERE id = ? AND account_id = ?`, id, account)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrInvalid
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "app_session.removed", TargetType: "app_session", TargetID: id})
	})
	if err == nil {
		s.notifyRevoked()
	}
	return err
}

// EndAccount must run in the transaction that changes the account's
// sign-in state. The version also invalidates a proof already being checked.
// It returns how many app sessions were ended.
//
// Ending the app sign-ins of an account with a system role needs proof
// (decision P151d).
func EndAccount(ctx context.Context, tx store.Querier, proof signinproof.Proof, account int64) (int64, error) {
	if err := access.ProvedForOwnSignIn(ctx, tx, proof, account); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET app_auth_version = app_auth_version + 1 WHERE id = ?`, account); err != nil {
		return 0, err
	}
	res, err := tx.Exec(ctx, `DELETE FROM app_sessions WHERE account_id = ?`, account)
	if err != nil {
		return 0, err
	}
	ended, _ := res.RowsAffected()
	for _, query := range []string{
		`DELETE FROM app_grants WHERE account_id = ?`,
		`DELETE FROM sign_in_challenges WHERE account_id = ? AND app_binding <> ''`,
	} {
		if _, err := tx.Exec(ctx, query, account); err != nil {
			return 0, err
		}
	}
	return ended, nil
}

func (s *Store) Housekeeping(h *housekeeping.Service) {
	h.Add(housekeeping.Rule{Name: "app proofs", Table: "app_proofs", Column: "seen_at",
		Keep: func(context.Context) time.Duration { return 2*proofWindow + time.Second }})
	// An expired session's calling device goes with it (ON DELETE
	// CASCADE), so Asterisk must drop the endpoint (#746).
	h.Add(housekeeping.Rule{Name: "app sessions", Table: "app_sessions", Column: "expires_at",
		Keep: func(context.Context) time.Duration { return time.Second }, Removed: s.notifyRevoked})
	h.Add(housekeeping.Rule{Name: "app grants", Table: "app_grants", Key: "hash", Column: "expires_at",
		Keep: func(context.Context) time.Duration { return time.Second }})
}
