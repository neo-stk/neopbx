package console

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeoidc"
)

// logoutAtProvider posts a logout token as the provider's server does: a form,
// no cookie, no CSRF token.
func logoutAtProvider(t *testing.T, s *server, providerID, token, ip string) answer {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/auth/oidc/"+providerID+"/backchannel-logout",
		strings.NewReader(url.Values{"logout_token": {token}}.Encode()))
	r.RemoteAddr = ip + ":40000"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.srv.ServeHTTP(rec, r)
	out := answer{status: rec.Code, header: rec.Header(), raw: rec.Body.Bytes()}
	_ = json.Unmarshal(out.raw, &out.body)
	return out
}

// identityService is a second identity service on the test's database, to run
// what the server's jobs run.
func identityService(t *testing.T, s *server) *identity.Service {
	t.Helper()
	signIn, err := authn.New(authn.Options{Store: s.db, Secret: "a-test-secret-of-length", Now: s.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	return identity.New(signIn)
}

func works(t *testing.T, c *client) bool {
	t.Helper()
	return c.do("GET", "/api/me", nil).status == http.StatusOK
}

// appThroughProvider signs a new phone app in through the provider; between
// runs after the provider sent the person back and before the app has its
// tokens. It answers the exchange.
func appThroughProvider(t *testing.T, s *server, p *fakeoidc.Provider, id string, person fakeoidc.Person, between func()) (*phoneApp, answer) {
	t.Helper()
	a := newPhoneApp(s)
	verifier := strings.Repeat("x", 43)
	digest := sha256.Sum256([]byte(verifier))
	const back, state = "org.neopbx.app:/sign-in", "test-state-for-provider-sign-in"
	start := a.request("POST", "/api/app/sign-in/provider/start", "", "", map[string]any{"provider_id": id, "return_url": back, "state": state,
		"code_challenge": base64.RawURLEncoding.EncodeToString(digest[:]), "install": appInstall}).want(t, 200, "app start")
	u, err := url.Parse(start.data()["browser_url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	browser := secureClient(s, "192.0.2.133")
	next := browser.do("GET", u.RequestURI(), nil).want(t, 302, "to the provider")
	p.Next(person)
	page := browser.do("GET", browse(t, next.header.Get("Location")).RequestURI(), nil).want(t, 200, "confirmation page")
	params, _ := url.ParseQuery(strings.TrimPrefix(confirmProviderSignIn(t, browser, page, true), back+"#"))
	if between != nil {
		between()
	}
	return a, a.request("POST", "/api/app/sign-in/provider/exchange", "", "", map[string]any{"return_url": back, "state": state,
		"code": params.Get("code"), "code_verifier": verifier})
}

// A logout token with a sid ends the browser sessions and app sign-ins of
// that session of the provider alone; one with the person alone ends every
// sign-in of their account, and with a sign-in age set their passkeys and
// tokens too. Nobody else's sign-ins end, the audit log says what ended,
// and an allow list for the console does not keep the provider out (#186,
// #1071).
func TestAProviderSignsAPersonOut(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		if v := owner.do("GET", "/api/settings/oidc/providers/"+id, nil).want(t, 200, "provider").data(); v["backchannel_logout_url"] !=
			"https://pbx.example/api/auth/oidc/"+id+"/backchannel-logout" {
			t.Errorf("the address to register: %v", v["backchannel_logout_url"])
		}
		sign := func(ip string, person fakeoidc.Person) (*client, string) {
			c := secureClient(s, ip)
			if a := providerSignIn(t, c, p, id, person); a.header.Get("Location") != "/users" {
				t.Fatalf("sign-in: %s", a.header.Get("Location"))
			}
			return c, p.SessionID(person.Subject)
		}
		first, firstSID := sign("192.0.2.60", mira)
		second, _ := sign("192.0.2.61", mira)
		other, _ := sign("192.0.2.62", ben)
		app, exchanged := appThroughProvider(t, s, p, id, mira, nil)
		tokens := phoneTokens(t, exchanged.want(t, 200, "app sign-in").data())
		appSID := p.SessionID(mira.Subject)

		// A sid next to another person's sub ends nothing
		logoutAtProvider(t, s, id, p.LogoutToken(ben.Subject, firstSID, nil, ""), "192.0.2.90").want(t, 200, "a sid that is not the person's")
		if !works(t, first) || !works(t, other) {
			t.Fatal("a logout token that names two people ended a session")
		}
		if a := logoutAtProvider(t, s, id, p.LogoutToken(mira.Subject, firstSID, nil, ""), "192.0.2.90"); a.status != 200 || a.header.Get("Cache-Control") != "no-store" {
			t.Fatalf("logout: %d %v %s", a.status, a.header, a.raw)
		}
		if works(t, first) || !works(t, second) || !works(t, other) {
			t.Error("a logout token with a sid ends that session alone")
		}
		if name, d := lastAudit(t, db, "auth.provider_logout"); name != "Fernhill Login" || d["scope"] != "provider_session" ||
			d["sessions_ended"] != float64(1) || d["username"] != "mira.novak" || d["sid"] != nil {
			t.Errorf("audit: %s %v", name, d)
		}
		app.request("GET", "/api/me", tokens.AccessToken, "", nil).want(t, 200, "the app before its logout")
		logoutAtProvider(t, s, id, p.LogoutToken("", appSID, nil, ""), "192.0.2.90").want(t, 200, "the app's session")
		app.request("GET", "/api/me", tokens.AccessToken, "", nil).want(t, 401, "the app after its logout")

		// The person alone: every sign-in, and what the sign-in age guards
		second.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		id2 := owner.do("GET", "/api/users?q=mira", nil).items()[0].(map[string]any)["id"].(string)
		if _, err := db.Exec(t.Context(), `UPDATE sessions SET step_up_at = created_at WHERE account_id = `+id2); err != nil {
			t.Fatal(err)
		}
		key := passkeytest.New(pbxOrigin)
		addPasskey(t, second, key, "Phone").want(t, 201, "passkey")
		script := s.client("192.0.2.63")
		script.bearer = second.do("POST", "/api/tokens", map[string]any{"name": "Wallboard", "full": true}).want(t, 201, "token").data()["token"].(string)
		owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"fresh_sign_in_days": 30}).want(t, 200, "sign-in age")
		if err := s.db.SetConfig(t.Context(), "console.allow_from", "198.51.100.0/24"); err != nil {
			t.Fatal(err)
		}
		logoutAtProvider(t, s, id, p.LogoutToken(mira.Subject, "", nil, ""), "192.0.2.90").want(t, 200, "the person, from outside the allow list")
		if err := s.db.SetConfig(t.Context(), "console.allow_from", ""); err != nil {
			t.Fatal(err)
		}
		if works(t, second) || !works(t, other) {
			t.Error("a logout token with the person alone ends all their sessions and nobody else's")
		}
		if a := script.do("GET", "/api/me", nil); a.status != 401 || a.code() != "provider_sign_in_needed" {
			t.Errorf("the token after the logout: %d %s", a.status, a.raw)
		}
		if a := passkeySignIn(t, secureClient(s, "192.0.2.64"), key, ""); a.status != 403 || a.code() != "provider_sign_in_needed" {
			t.Errorf("the passkey after the logout: %d %s", a.status, a.raw)
		}
		// Signing in at the provider again is all it takes
		again, _ := sign("192.0.2.65", mira)
		if !works(t, again) || script.do("GET", "/api/me", nil).status != 200 {
			t.Error("after a new sign-in at the provider the person is still out")
		}
		// Somebody without an account here is no error
		logoutAtProvider(t, s, id, p.LogoutToken("sub-nobody", "", nil, ""), "192.0.2.90").want(t, 200, "nobody's logout")
	})
}

// Sign-ins from before the server kept the provider's session (#1071) end
// with a logout token of any session of the person: which one they came from
// is not known. One that names no person ends none of them, and newer ones
// from another session stay (#2645).
func TestAProviderLogoutEndsSignInsFromBeforeTheUpdate(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		old, other, newer := s.client("192.0.2.80"), s.client("192.0.2.81"), s.client("192.0.2.82")
		providerSignIn(t, old, p, id, mira)
		providerSignIn(t, other, p, id, ben)
		app, exchanged := appThroughProvider(t, s, p, id, mira, nil)
		tokens := phoneTokens(t, exchanged.want(t, 200, "app sign-in").data())
		for _, q := range []string{`UPDATE sessions SET provider_sid_hash = ''`, `UPDATE app_sessions SET provider_sid_hash = '', identity_provider_id = NULL`} {
			if _, err := db.Exec(t.Context(), q); err != nil {
				t.Fatal(err)
			}
		}
		providerSignIn(t, newer, p, id, mira)
		logoutAtProvider(t, s, id, p.LogoutToken("", "an-older-session", nil, ""), "192.0.2.90").want(t, 200, "nobody named")
		if !works(t, old) {
			t.Fatal("a logout token without the person ended a session it says nothing of")
		}
		logoutAtProvider(t, s, id, p.LogoutToken(mira.Subject, "an-older-session", nil, ""), "192.0.2.90").want(t, 200, "logout")
		if works(t, old) || !works(t, other) || !works(t, newer) {
			t.Errorf("after the logout: old %v, another person's %v, newer %v", works(t, old), works(t, other), works(t, newer))
		}
		app.request("GET", "/api/me", tokens.AccessToken, "", nil).want(t, 401, "the app from before the update")

		// One from after the update stays also when the provider named no
		// session with it
		for _, q := range []string{`UPDATE schema_migrations SET applied_at = '2020-01-01T00:00:00.000Z' WHERE version = 107`, `UPDATE sessions SET provider_sid_hash = ''`} {
			if _, err := db.Exec(t.Context(), q); err != nil {
				t.Fatal(err)
			}
		}
		logoutAtProvider(t, s, id, p.LogoutToken(mira.Subject, "one-more-session", nil, ""), "192.0.2.90").want(t, 200, "logout after the update")
		if !works(t, newer) {
			t.Error("a sign-in from after the update ended with a session it does not name")
		}
	})
}

// Nothing but a fresh logout token of the configured provider ends a
// session, and each works once.
func TestALogoutTokenThatProvesNothingEndsNothing(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		second := fakeoidc.Start("neopbx-test", clientSecret, mira)
		second.SetClock(s.clock.Now)
		t.Cleanup(second.Close)
		otherID := addProvider(t, owner, second, map[string]any{"name": "Other Login"})
		c := s.client("192.0.2.66")
		providerSignIn(t, c, p, id, mira)
		sid := p.SessionID(mira.Subject)
		set := func(name string, v any) func(map[string]any) {
			return func(m map[string]any) {
				if v == nil {
					delete(m, name)
					return
				}
				m[name] = v
			}
		}
		now := s.clock.Now()
		for _, bad := range []struct {
			what, provider, token string
		}{
			{"no token", id, ""},
			{"no JWT", id, "not-a-token"},
			{"alg none", id, p.LogoutToken(mira.Subject, sid, nil, fakeoidc.AlgNone)},
			{"no signature", id, p.LogoutToken(mira.Subject, sid, nil, fakeoidc.Unsigned)},
			{"a key the provider does not have", id, p.LogoutToken(mira.Subject, sid, nil, fakeoidc.WrongKey)},
			{"another issuer", id, p.LogoutToken(mira.Subject, sid, set("iss", "https://idp.example"), "")},
			{"another audience", id, p.LogoutToken(mira.Subject, sid, set("aud", "another-client"), "")},
			{"expired", id, p.LogoutToken(mira.Subject, sid, set("exp", now.Add(-time.Hour).Unix()), "")},
			{"old without exp", id, p.LogoutToken(mira.Subject, sid, func(m map[string]any) {
				delete(m, "exp")
				m["iat"] = now.Add(-time.Hour).Unix()
			}, "")},
			{"issued in the future", id, p.LogoutToken(mira.Subject, sid, set("iat", now.Add(time.Hour).Unix()), "")},
			{"no iat", id, p.LogoutToken(mira.Subject, sid, set("iat", nil), "")},
			{"no events", id, p.LogoutToken(mira.Subject, sid, set("events", nil), "")},
			{"another event", id, p.LogoutToken(mira.Subject, sid, set("events", map[string]any{"https://example.org/other": map[string]any{}}), "")},
			{"a nonce, as an ID token has", id, p.LogoutToken(mira.Subject, sid, set("nonce", "n"), "")},
			{"no jti", id, p.LogoutToken(mira.Subject, sid, set("jti", nil), "")},
			{"neither sub nor sid", id, p.LogoutToken("", "", nil, "")},
			{"another provider's token", id, second.LogoutToken(mira.Subject, sid, nil, "")},
			{"the token at another provider", otherID, p.LogoutToken(mira.Subject, sid, nil, "")},
			{"no such provider", "999", p.LogoutToken(mira.Subject, sid, nil, "")},
		} {
			if a := logoutAtProvider(t, s, bad.provider, bad.token, "192.0.2.90"); a.status != 400 || a.code() != "invalid_request" {
				t.Errorf("%s: %d %s", bad.what, a.status, a.raw)
			}
			if !works(t, c) {
				t.Fatalf("%s ended the session", bad.what)
			}
		}
		// The other provider's own token about the same sub is good there and
		// ends nothing of this provider's
		logoutAtProvider(t, s, otherID, second.LogoutToken(mira.Subject, "", nil, ""), "192.0.2.90").want(t, 200, "the other provider's own")
		if !works(t, c) {
			t.Fatal("another provider ended the session")
		}

		// One token, twice: the second sign-in stays
		token := p.LogoutToken(mira.Subject, "", nil, "")
		logoutAtProvider(t, s, id, token, "192.0.2.90").want(t, 200, "logout")
		if works(t, c) {
			t.Fatal("the session is still there after the logout")
		}
		again := s.client("192.0.2.67")
		providerSignIn(t, again, p, id, mira)
		if a := logoutAtProvider(t, s, id, token, "192.0.2.90"); a.status != 400 || !works(t, again) {
			t.Errorf("a token used before: %d, the new session works: %v", a.status, works(t, again))
		}
		// A provider that is switched off here ends nothing
		owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"enabled": false}).want(t, 200, "switch off")
		if a := logoutAtProvider(t, s, id, p.LogoutToken(mira.Subject, "", nil, ""), "192.0.2.90"); a.status != 400 || !works(t, again) {
			t.Errorf("a provider that is switched off: %d", a.status)
		}
	})
}

// An app sign-in still on its way when the person signs out at the
// provider gets no tokens.
func TestASignOutAtTheProviderStopsASignInOnItsWay(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		_, a := appThroughProvider(t, s, p, id, mira, func() {
			logoutAtProvider(t, s, id, p.LogoutToken(mira.Subject, p.SessionID(mira.Subject), nil, ""), "192.0.2.90").want(t, 200, "logout")
		})
		a.want(t, 401, "the exchange after the logout")
	})
}

// With an interval set, sign-ins ask for a refresh token, which is kept
// sealed, and the server asks the provider with it. A provider that no
// longer takes it signs the person out; one that is down changes nothing;
// nobody is disabled; and switched off, no token stays (#1071).
func TestTheServerAsksTheProviderWhetherAPersonMaySignIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		path := "/api/settings/oidc/providers/" + id
		for _, bad := range []int{-1, 169} {
			if a := owner.do("PATCH", path, map[string]any{"refresh_check_hours": bad}); a.status != 400 || a.code() != "refresh_check_invalid" {
				t.Errorf("%d hours: %d %s", bad, a.status, a.raw)
			}
		}
		providerSignIn(t, s.client("192.0.2.70"), p, id, mira)
		if q := p.Requests()[0].Query; strings.Contains(q.Get("scope"), "offline_access") {
			t.Error("a sign-in asks for a refresh token nobody uses")
		}
		owner.do("PATCH", path, map[string]any{"refresh_check_hours": 4}).want(t, 200, "every four hours")
		providerSignIn(t, s.client("192.0.2.71"), p, id, mira)
		providerSignIn(t, s.client("192.0.2.72"), p, id, ben)
		sessions := func(username string) (n int) {
			t.Helper()
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM sessions s JOIN accounts a ON a.id = s.account_id WHERE a.username = ?`,
				username).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		if v := owner.do("GET", path, nil).data(); v["refresh_token_sent"] != "sent" {
			t.Errorf("refresh_token_sent %v", v["refresh_token_sent"])
		}
		rows := func() (n int) {
			t.Helper()
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM oidc_refresh_tokens`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		if rows() != 2 {
			t.Fatalf("%d refresh tokens kept", rows())
		}
		svc := identityService(t, s)
		check := func(what string, asked int, out ...string) {
			t.Helper()
			got, err := svc.CheckPeople(t.Context())
			if (err != nil) != (asked < 0) {
				t.Fatalf("%s: %v", what, err)
			}
			if got.Asked != max(asked, 0) || strings.Join(got.SignedOut, ",") != strings.Join(out, ",") {
				t.Errorf("%s: %+v", what, got)
			}
		}
		check("before the hours are over", 0)
		s.clock.Add(4*time.Hour + time.Minute)
		check("both may still sign in", 2)
		p.EndRefresh(mira.Subject)
		s.clock.Add(4*time.Hour + time.Minute)
		p.RefreshDown(true)
		check("the provider is down", -1)
		if n := sessions("mira.novak") + sessions("ben.schulz"); n != 3 {
			t.Fatalf("a provider that is down: %d of 3 sessions left", n)
		}
		p.RefreshDown(false)
		check("mira may not", 2, "mira.novak")
		if sessions("mira.novak") != 0 || sessions("ben.schulz") != 1 {
			t.Error("the refused token signs mira out and nobody else")
		}
		if _, d := lastAudit(t, db, "auth.provider_logout"); d["reason"] != "refresh_refused" || d["scope"] != "account" {
			t.Errorf("audit: %v", d)
		}
		if a := providerSignIn(t, s.client("192.0.2.73"), p, id, mira); a.header.Get("Location") != "/users" {
			t.Errorf("mira signs in again: %s", a.header.Get("Location"))
		}
		var raw string
		if err := db.QueryRow(t.Context(), `SELECT sealed_token FROM oidc_refresh_tokens ORDER BY account_id LIMIT 1`).Scan(&raw); err != nil || p.Takes(raw) {
			t.Errorf("a refresh token lies in the clear (%v)", err)
		}
		owner = s.login("olivia", ownerPassword, "192.0.2.74")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", path, map[string]any{"refresh_check_hours": 0}).want(t, 200, "off")
		if rows() != 0 {
			t.Errorf("%d refresh tokens after it was switched off", rows())
		}
	})
}

// While a provider's discovery cannot be read, logout tokens answer 503
// and make the server ask it again every few seconds at most.
func TestLogoutTokensAskAProviderThatIsDownOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		var asked atomic.Int64
		var down atomic.Bool
		to, err := url.Parse(p.URL)
		if err != nil {
			t.Fatal(err)
		}
		pass := httputil.NewSingleHostReverseProxy(to)
		front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			if down.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			pass.ServeHTTP(w, r)
		}))
		t.Cleanup(front.Close)
		p.URL = front.URL
		id := addProvider(t, owner, p, nil)
		down.Store(true)
		s.clock.Add(2 * time.Hour)
		asked.Store(0)
		var wg sync.WaitGroup
		for range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if a := logoutAtProvider(t, s, id, p.LogoutToken(mira.Subject, "", nil, ""), "192.0.2.90"); a.status != 503 {
					t.Errorf("a logout while the provider is down: %d %s", a.status, a.raw)
				}
			}()
		}
		wg.Wait()
		if n := asked.Load(); n > 1 {
			t.Errorf("20 logout tokens made %d requests to the provider", n)
		}
		down.Store(false)
		s.clock.Add(10 * time.Second)
		logoutAtProvider(t, s, id, p.LogoutToken(mira.Subject, "", nil, ""), "192.0.2.90").want(t, 200, "the provider is up again")
	})
}

// A refresh token the provider replaced is stored also when the server
// stops at that moment, so the next check signs nobody out; and one that
// arrives after the check was switched off is not kept.
func TestARefreshTokenIsKeptOnlyAndAlwaysWhileItIsUsed(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"refresh_check_hours": 4})
		c := s.client("192.0.2.75")
		providerSignIn(t, c, p, id, mira)
		svc := identityService(t, s)
		s.clock.Add(4*time.Hour + time.Minute)
		stopping, stop := context.WithCancel(t.Context())
		p.OnToken(stop)
		_, _ = svc.CheckPeople(stopping)
		p.OnToken(nil)
		if n := p.Refreshes(); n != 1 {
			t.Fatalf("the provider was asked %d times", n)
		}
		s.clock.Add(4*time.Hour + time.Minute)
		if got, err := svc.CheckPeople(t.Context()); err != nil || got.Asked != 1 || len(got.SignedOut) != 0 {
			t.Errorf("the check after the stop: %+v %v", got, err)
		}
		if n := p.Refreshes(); n != 2 {
			t.Errorf("the provider was asked %d times", n)
		}

		owner = s.login("olivia", ownerPassword, "192.0.2.76")
		owner.stepUp(ownerPassword)
		p.OnToken(func() {
			owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"refresh_check_hours": 0}).want(t, 200, "off")
		})
		providerSignIn(t, s.client("192.0.2.77"), p, id, mira)
		var rows int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM oidc_refresh_tokens`).Scan(&rows); err != nil || rows != 0 {
			t.Errorf("%d refresh tokens although the check is off (%v)", rows, err)
		}
	})
}

// An answer lost on the way may have replaced the refresh token. The
// provider's refusal of the old one signs nobody out then; after a new
// sign-in a refusal counts again (#2645).
func TestALostRefreshAnswerSignsNobodyOut(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"refresh_check_hours": 4})
		c := s.client("192.0.2.83")
		providerSignIn(t, c, p, id, mira)
		svc := identityService(t, s)
		s.clock.Add(4*time.Hour + time.Minute)
		p.LoseRefreshAnswer()
		if _, err := svc.CheckPeople(t.Context()); err == nil {
			t.Fatal("the lost answer is no error")
		}
		if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 0 {
			t.Errorf("the check after the lost answer: %+v %v", got, err)
		}
		var sessions int
		count := func() int {
			t.Helper()
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM sessions s JOIN accounts a ON a.id = s.account_id WHERE a.username = 'mira.novak'`).Scan(&sessions); err != nil {
				t.Fatal(err)
			}
			return sessions
		}
		if count() != 1 {
			t.Errorf("%d sessions after the lost answer, want 1", sessions)
		}
		providerSignIn(t, s.client("192.0.2.84"), p, id, mira)
		p.EndRefresh(mira.Subject)
		s.clock.Add(4*time.Hour + time.Minute)
		if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 1 || count() != 0 {
			t.Errorf("a refusal after a new sign-in: %+v %v, %d sessions", got, err, sessions)
		}

		// The mark goes with the next sign-in, and with the next answer
		for i, clears := range []func(){
			func() { providerSignIn(t, s.client("192.0.2.86"), p, id, mira) },
			func() {
				s.clock.Add(4*time.Hour + time.Minute)
				if got, err := svc.CheckPeople(t.Context()); err != nil || got.Asked != 1 || len(got.SignedOut) != 0 {
					t.Fatalf("a refresh after a lost answer: %+v %v", got, err)
				}
			},
		} {
			providerSignIn(t, s.client("192.0.2.85"), p, id, mira)
			if _, err := db.Exec(t.Context(), `UPDATE oidc_refresh_tokens SET answer_lost = 1`); err != nil {
				t.Fatal(err)
			}
			clears()
			p.EndRefresh(mira.Subject)
			s.clock.Add(4*time.Hour + time.Minute)
			if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 1 {
				t.Errorf("a refusal after the mark went, %d: %+v %v", i, got, err)
			}
		}
	})
}

// Sign-ins and sign-outs of one person at the same moment all end: no
// sign-out is lost because the two waited for each other.
func TestSignInsAndLogoutsOfOnePersonAtOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"refresh_check_hours": 4})
		providerSignIn(t, s.client("192.0.2.78"), p, id, mira)
		for range 12 {
			if _, err := db.Exec(t.Context(), `DELETE FROM oidc_refresh_tokens`); err != nil {
				t.Fatal(err)
			}
			c := s.client("192.0.2.79")
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				if a := providerSignIn(t, c, p, id, mira); a.status != http.StatusFound {
					t.Errorf("sign-in: %d %s", a.status, a.raw)
				}
			}()
			for range 3 {
				token := p.LogoutToken(mira.Subject, "", nil, "")
				wg.Add(1)
				go func() {
					defer wg.Done()
					if a := logoutAtProvider(t, s, id, token, "192.0.2.90"); a.status != 200 {
						t.Errorf("logout: %d %s", a.status, a.raw)
					}
				}()
			}
			wg.Wait()
		}
	})
}
