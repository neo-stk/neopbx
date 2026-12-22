package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/oidc"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A provider tells the server that a person signed out there with a logout
// token (OpenID Connect Back-Channel Logout 1.0), sent from server to
// server. Only a token that passes every check of oidc.VerifyLogout ends
// anything, and only at accounts of that provider:
//
//   - with a sid, the browser sessions and app sign-ins that came from that
//     session of the provider; with a sub next to it also the person's from
//     before the server kept the sid (fromBeforeSIDs), any of which may be
//     from it;
//   - with a sub alone, every browser session and app sign-in of the
//     person's account, and its last sign-in at the provider counts as
//     never: while the provider asks for a fresh sign-in
//     (Provider.FreshSignInDays), passkeys and API tokens stop too.
//
// Each token works once (oidc_logouts).

// The refusals of ProviderLogout.
var (
	// ErrLogoutRefused: the token proves nothing, or was used already.
	ErrLogoutRefused = errors.New("invalid_request")
	// ErrLogoutUnproved: the provider's keys could not be read, so nothing
	// can be said of the token.
	ErrLogoutUnproved = errors.New("provider_unavailable")
)

// providerLogoutProof is the proof of ending a person's sign-ins on their
// provider's word.
func providerLogoutProof() signinproof.Proof { return signinproof.Server(signinproof.ProviderLogout) }

// SIDHash is what the server keeps of a provider session's sid, "" for
// none.
func SIDHash(sid string) string {
	if sid == "" {
		return ""
	}
	return auth.HashToken(sid)
}

// lockProvider orders a logout and a sign-in that name one provider: with
// exclusive (a logout, a refused refresh token) it waits for the others,
// sign-ins only for those. Every transaction that names a provider and
// writes one of its accounts takes it first, before the account's row and
// the account's refresh token: in another order two of them wait for each
// other, and PostgreSQL ends one. SQLite writes one transaction at a time
// already.
func lockProvider(ctx context.Context, tx store.Querier, id int64, exclusive bool) error {
	if t, ok := tx.(*store.Tx); !ok || t.Dialect() != store.Postgres {
		return nil
	}
	mode := " FOR SHARE"
	if exclusive {
		mode = " FOR UPDATE"
	}
	var got int64
	err := tx.QueryRow(ctx, `SELECT id FROM oidc_providers WHERE id = ?`+mode, id).Scan(&got)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

// SessionEnded reports whether the provider's session of a sign-in ended
// at the provider while the sign-in was on its way here. In a transaction
// it holds logouts of the provider back until the sign-in is stored.
func SessionEnded(ctx context.Context, tx store.Querier, provider int64, sidHash string) (bool, error) {
	if sidHash == "" {
		return false, nil
	}
	if err := lockProvider(ctx, tx, provider, false); err != nil {
		return false, err
	}
	var n int
	err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM oidc_logouts WHERE provider_id = ? AND provider_sid_hash = ?`, provider, sidHash).Scan(&n)
	return n > 0, err
}

// BindSession notes on a browser session the provider and the provider's
// session it came from. It reports false when that session ended at the
// provider meanwhile; the new session is then gone too.
func BindSession(ctx context.Context, tx *store.Tx, account, session, provider int64, sidHash string) (bool, error) {
	ended, err := SessionEnded(ctx, tx, provider, sidHash)
	if err != nil {
		return false, err
	}
	if ended {
		if err := authn.ProvedFor(ctx, tx, providerLogoutProof(), account); err != nil {
			return false, err
		}
		_, err := tx.Exec(ctx, `DELETE FROM sessions WHERE id = ?`, session)
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE sessions SET identity_provider_id = ?, provider_sid_hash = ? WHERE id = ?`, provider, sidHash, session)
	return true, err
}

// followSession notes the provider's session of a step-up on the sign-in
// it was for: a provider may start a new one when the person signs in
// again. A sign-in that came another way stays as it is.
func followSession(ctx context.Context, q store.Querier, table string, id any, provider int64, sidHash string) error {
	if sidHash == "" {
		return nil
	}
	_, err := q.Exec(ctx, `UPDATE `+table+` SET provider_sid_hash = ? WHERE id = ? AND identity_provider_id = ?`, sidHash, id, provider)
	return err
}

// FollowAppSession is followSession for an app sign-in.
func FollowAppSession(ctx context.Context, q store.Querier, id string, provider int64, sidHash string) error {
	return followSession(ctx, q, "app_sessions", id, provider, sidHash)
}

// SignedOut counts what a provider's word ended.
type SignedOut struct {
	Accounts, Sessions, AppSessions int64
}

// ProviderLogout takes a logout token the provider sent. A token that does
// not pass ends nothing: the reason goes to the server's log, never the
// token or what it says. A token about a person without an account here, or
// whose sessions ended already, is a success that ends nothing.
func (s *Service) ProviderLogout(ctx context.Context, providerID int64, token, ip string) (SignedOut, error) {
	var out SignedOut
	p, found, err := GetProvider(ctx, s.db, providerID)
	if err != nil {
		return out, err
	}
	if !found || !p.Enabled {
		return out, ErrLogoutRefused
	}
	client, err := s.Client(ctx, p)
	if err != nil {
		s.log("provider %d: a logout token could not be checked: %v", p.ID, err)
		return out, ErrLogoutUnproved
	}
	l, err := client.VerifyLogout(ctx, token)
	if errors.Is(err, oidc.ErrToken) {
		s.log("provider %d: refused a logout token: %v", p.ID, err)
		return out, ErrLogoutRefused
	}
	if err != nil {
		s.log("provider %d: a logout token could not be checked: %v", p.ID, err)
		return out, ErrLogoutUnproved
	}
	now := s.now()
	sid := SIDHash(l.SessionID)
	keep := l.Ends
	if atLeast := now.Add(SignInLifetime + time.Minute); sid != "" && keep.Before(atLeast) {
		// As long as a sign-in from that session may still be on its way
		keep = atLeast
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		out = SignedOut{}
		if err := lockProvider(ctx, tx, p.ID, true); err != nil {
			return err
		}
		res, err := tx.Exec(ctx, `INSERT INTO oidc_logouts (token_hash, provider_id, provider_sid_hash, expires_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (token_hash) DO NOTHING`, auth.HashToken(fmt.Sprintf("%d:%s", p.ID, l.ID)), p.ID, sid, store.TimeValue(keep))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrLogoutRefused
		}
		accounts, err := signedInThrough(ctx, tx, p.ID, l.Subject, sid)
		if err != nil {
			return err
		}
		for _, id := range accounts {
			ended, err := endProviderSignIns(ctx, tx, p, id, sid, l.Subject != "", "logout_token", ip, now)
			if err != nil {
				return err
			}
			out.Accounts, out.Sessions, out.AppSessions = out.Accounts+1, out.Sessions+ended.Sessions, out.AppSessions+ended.AppSessions
		}
		return nil
	})
	if errors.Is(err, ErrLogoutRefused) {
		s.log("provider %d: refused a logout token that was used before", p.ID)
	}
	if err == nil && out.AppSessions > 0 && s.endedApps != nil {
		s.endedApps()
	}
	return out, err
}

// fromBeforeSIDs is the condition of a sign-in from before migration 0107,
// which began to keep the provider's session of each: nothing says which
// one it came from. An app sign-in from then does not even name a provider.
const fromBeforeSIDs = `provider_sid_hash = '' AND created_at < (SELECT applied_at FROM schema_migrations WHERE version = 107)`

// signedInThrough lists the accounts of the provider a logout is about:
// with a sid the ones that hold a sign-in from that session, which a sub
// next to it must name too; with a sub alone that person's.
func signedInThrough(ctx context.Context, tx *store.Tx, provider int64, subject, sidHash string) ([]int64, error) {
	query := `SELECT id FROM accounts WHERE identity_source = 'oidc' AND identity_provider_id = ?`
	args := []any{provider}
	if subject != "" {
		query += ` AND external_id = ?`
		args = append(args, subject)
	}
	if sidHash != "" {
		query += ` AND (id IN (SELECT account_id FROM sessions WHERE identity_provider_id = ? AND provider_sid_hash = ?)
			OR id IN (SELECT account_id FROM app_sessions WHERE identity_provider_id = ? AND provider_sid_hash = ?)`
		args = append(args, provider, sidHash, provider, sidHash)
		if subject != "" {
			query += ` OR id IN (SELECT account_id FROM sessions WHERE identity_provider_id = ? AND ` + fromBeforeSIDs + `)
				OR id IN (SELECT account_id FROM app_sessions WHERE identity_provider_id IS NULL AND ` + fromBeforeSIDs + `)`
			args = append(args, provider)
		}
		query += `)`
	}
	rows, err := tx.Query(ctx, query+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// endProviderSignIns ends the sign-ins of an account on its provider's
// word: the ones from the provider's session sidHash (with older also those
// fromBeforeSIDs), or with "" all of them and the account's last sign-in at
// the provider. reason is what the
// word was: logout_token or refresh_refused.
func endProviderSignIns(ctx context.Context, tx *store.Tx, p Provider, account int64, sidHash string, older bool, reason, ip string, now time.Time) (SignedOut, error) {
	var out SignedOut
	proof := providerLogoutProof()
	if err := authn.ProvedFor(ctx, tx, proof, account); err != nil {
		return out, err
	}
	if sidHash != "" {
		type deletion struct {
			sql  string
			args []any
			n    *int64
		}
		list := []deletion{
			{`DELETE FROM sessions WHERE account_id = ? AND identity_provider_id = ? AND provider_sid_hash = ?`, []any{account, p.ID, sidHash}, &out.Sessions},
			{`DELETE FROM app_sessions WHERE account_id = ? AND identity_provider_id = ? AND provider_sid_hash = ?`, []any{account, p.ID, sidHash}, &out.AppSessions},
		}
		if older {
			list = append(list,
				deletion{`DELETE FROM sessions WHERE account_id = ? AND identity_provider_id = ? AND ` + fromBeforeSIDs, []any{account, p.ID}, &out.Sessions},
				deletion{`DELETE FROM app_sessions WHERE account_id = ? AND identity_provider_id IS NULL AND ` + fromBeforeSIDs, []any{account}, &out.AppSessions})
		}
		for _, q := range list {
			res, err := tx.Exec(ctx, q.sql, q.args...)
			if err != nil {
				return out, err
			}
			n, _ := res.RowsAffected()
			*q.n += n
		}
	} else {
		if err := tx.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM sessions WHERE account_id = ?), (SELECT COUNT(*) FROM app_sessions WHERE account_id = ?)`,
			account, account).Scan(&out.Sessions, &out.AppSessions); err != nil {
			return out, err
		}
		if err := lifecycle.EndAccess(ctx, tx, proof, account); err != nil {
			return out, err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET provider_signed_in_at = NULL WHERE id = ?`, account); err != nil {
			return out, err
		}
	}
	var username string
	if err := tx.QueryRow(ctx, `SELECT username FROM accounts WHERE id = ?`, account).Scan(&username); err != nil {
		return out, err
	}
	scope := "account"
	if sidHash != "" {
		scope = "provider_session"
	}
	return out, auditlog.WriteForAccount(ctx, tx, auditlog.Actor{Name: p.Name, Via: auditlog.ViaSystem, IP: ip}, account,
		auditlog.Entry{Action: "auth.provider_logout", TargetType: "account", TargetID: itoa(account), Details: map[string]any{
			"username": username, "provider_id": itoa(p.ID), "reason": reason, "scope": scope,
			"sessions_ended": out.Sessions, "app_sessions_ended": out.AppSessions}})
}
