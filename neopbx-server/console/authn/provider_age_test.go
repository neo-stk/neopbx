package authn

import (
	"context"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An app's socket that is open when its provider account turns stale
// closes at the next check, as one of a session does (#1010).
func TestAnOpenAppSocketClosesWhenItsProviderAccountTurnsStale(t *testing.T) {
	s := service(t)
	ctx := context.Background()
	now := time.Now().UTC()
	var account int64
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		var provider int64
		if err := tx.QueryRow(ctx, `INSERT INTO oidc_providers (name, issuer_url, client_id, fresh_sign_in_days, created_at, updated_at)
			VALUES ('Fernhill Login', 'https://login.fernhill.test', 'neopbx', 30, ?, ?) RETURNING id`,
			store.TimeValue(now), store.TimeValue(now)).Scan(&provider); err != nil {
			return err
		}
		var err error
		if account, err = CreateAccount(ctx, tx, signinproof.ForTest(), NewAccount{Username: "mira", IdentitySource: SourceOIDC, IdentityProviderID: provider,
			ExternalID: "mira-sub"}, now); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE accounts SET provider_signed_in_at = ? WHERE id = ?`, store.TimeValue(now), account)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	pair, err := s.apps.Create(ctx, appsession.SignIn{AccountID: account, Install: appsession.Install{Name: "Desk", Kind: "desktop"},
		Thumbprint: "thumb", Method: "oidc", IP: "192.0.2.10"})
	if err != nil {
		t.Fatal(err)
	}
	var sess appsession.Session
	if err := s.db.QueryRow(ctx, `SELECT id, created_at FROM app_sessions WHERE id = ?`, pair.SessionID).Scan(&sess.ID, &sess.CreatedAt); err != nil {
		t.Fatal(err)
	}
	sess.AccountID, sess.AccessExpiresAt = account, pair.AccessExpiresAt
	ss := SocketSession{AccountID: account, App: &sess, ip: "192.0.2.10"}
	cs := ConsoleSocket{AccountID: account, App: &sess, ip: "192.0.2.10"}
	if !s.SocketSessionActive(ctx, ss) {
		t.Fatal("the app's SIP socket closed while the account is fresh")
	}
	if _, ok := s.checkConsoleSocket(ctx, &cs, false); !ok {
		t.Fatal("the app's console socket closed while the account is fresh")
	}
	if _, err := s.db.Exec(ctx, `UPDATE accounts SET provider_signed_in_at = ? WHERE id = ?`,
		store.TimeValue(now.Add(-31*24*time.Hour)), account); err != nil {
		t.Fatal(err)
	}
	if s.SocketSessionActive(ctx, ss) {
		t.Error("the app's SIP socket stays open after the account turned stale")
	}
	if _, ok := s.checkConsoleSocket(ctx, &cs, false); ok {
		t.Error("the app's console socket stays open after the account turned stale")
	}
}

// A database that does not answer for a moment refuses the request and
// leaves the session and its cookie, so nobody is signed out by it.
func TestAStoreErrorKeepsTheSession(t *testing.T) {
	s := service(t)
	ctx := context.Background()
	now := time.Now().UTC()
	provider, err := s.db.Insert(ctx, `INSERT INTO oidc_providers (name, issuer_url, client_id, created_at, updated_at)
		VALUES ('Fernhill Login', 'https://login.fernhill.test', 'neopbx', ?, ?)`, store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		t.Fatal(err)
	}
	var account int64
	if err := s.db.InTx(ctx, func(tx *store.Tx) error {
		account, err = CreateAccount(ctx, tx, signinproof.ForTest(), NewAccount{Username: "mira", IdentitySource: SourceOIDC,
			IdentityProviderID: provider, ExternalID: "mira-sub"}, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	set, err := s.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cookie, _, err := s.sessions.Create(ctx, account, false, false, "192.0.2.10", "test", set.Session)
	if err != nil {
		t.Fatal(err)
	}
	ask := func() (signedIn bool, cookies int) {
		r := httptest.NewRequest("GET", "/api/me", nil)
		r.AddCookie(&http.Cookie{Name: session.CookieName, Value: cookie})
		w := httptest.NewRecorder()
		s.Identify(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { signedIn = From(r) != nil })).ServeHTTP(w, r)
		return signedIn, len(w.Result().Cookies())
	}
	for _, table := range []string{"oidc_providers", "accounts"} {
		if _, err := s.db.Exec(ctx, `ALTER TABLE `+table+` RENAME TO away`); err != nil {
			t.Fatal(err)
		}
		if in, cookies := ask(); in || cookies != 0 {
			t.Errorf("%s cannot be read: signed in %v, %d cookies set", table, in, cookies)
		}
		if _, err := s.db.Exec(ctx, `ALTER TABLE away RENAME TO `+table); err != nil {
			t.Fatal(err)
		}
		if in, _ := ask(); !in {
			t.Fatalf("%s answers again and the session is gone", table)
		}
	}
}
