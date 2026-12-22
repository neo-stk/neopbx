package console

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A provider has no lookup like the directory's. With "Sign in at the
// provider again after" set, a provider account whose last sign-in there
// is older stops: its passkey, its API token, its session and its app
// session, until it signs in at the provider again (#1010). Local accounts
// never stop, and the setting is off by default.
func TestAProviderAccountMustSignInAtItsProviderWithinTheSetDays(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		ctx := context.Background()
		local := passkeytest.New(pbxOrigin)
		addPasskey(t, owner, local, "Laptop").want(t, 201, "the owner's passkey")
		p := idp(t, s)
		pid := addProvider(t, owner, p, map[string]any{"default_role": "manager"})
		provider := func() map[string]any {
			t.Helper()
			return owner.do("GET", "/api/settings/oidc/providers/"+pid, nil).want(t, 200, "provider").data()
		}
		if v := provider(); v["fresh_sign_in_days"] != float64(0) {
			t.Fatalf("the default: %v", v["fresh_sign_in_days"])
		}
		days := func(n int) answer {
			t.Helper()
			return owner.do("PATCH", "/api/settings/oidc/providers/"+pid, map[string]any{"fresh_sign_in_days": n})
		}
		for _, bad := range []int{-1, 3651} {
			if a := days(bad); a.status != 400 || a.code() != "fresh_sign_in_invalid" {
				t.Errorf("%d days: %d %s", bad, a.status, a.raw)
			}
		}

		// Mira signs in at the provider, steps up there, adds a passkey and
		// makes a token
		mc := secureClient(s, "192.0.2.230")
		providerSignIn(t, mc, p, pid, mira)
		a := mc.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		p.Next(mira)
		back := browse(t, a.header.Get("Location"))
		mc.do("GET", back.Path+"?"+back.RawQuery, nil)
		key := passkeytest.New(pbxOrigin)
		addPasskey(t, mc, key, "Phone").want(t, 201, "mira's passkey")
		script := s.client("192.0.2.231")
		script.bearer = mc.do("POST", "/api/tokens", map[string]any{"name": "Wallboard", "full": true}).want(t, 201, "token").data()["token"].(string)
		miraID := mc.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)

		// Her last sign-in at the provider was forty days ago. Off,
		// everything still works
		if _, err := db.Exec(ctx, `UPDATE accounts SET provider_signed_in_at = ? WHERE id = ?`,
			store.TimeValue(s.clock.Now().Add(-40*24*time.Hour)), miraID); err != nil {
			t.Fatal(err)
		}
		script.do("GET", "/api/me", nil).want(t, 200, "the token with the setting off")
		passkeySignIn(t, secureClient(s, "192.0.2.232"), key, "").want(t, 200, "the passkey with the setting off")

		// The sheet can say before the save how many a value stops
		stopping := func(n string) any {
			return owner.do("GET", "/api/settings/oidc/providers/"+pid+"?if_fresh_sign_in_days="+n, nil).want(t, 200, "count").data()["accounts_stopping"]
		}
		if got := []any{stopping("0"), stopping("30"), stopping("41")}; got[0] != 0.0 || got[1] != 1.0 || got[2] != 0.0 {
			t.Errorf("0, 30 and 41 days would stop %v accounts, want 0, 1 and 0", got)
		}
		if v, there := provider()["accounts_stopping"]; there {
			t.Errorf("a plain read counts: %v", v)
		}
		if a := owner.do("GET", "/api/settings/oidc/providers/"+pid+"?if_fresh_sign_in_days=soon", nil); a.status != 400 || a.code() != "fresh_sign_in_invalid" {
			t.Errorf("no number: %d %s", a.status, a.raw)
		}

		// On at thirty days, she must sign in there again
		days(30).want(t, 200, "thirty days")
		if v := provider(); v["fresh_sign_in_days"] != float64(30) {
			t.Fatalf("saved: %v", v["fresh_sign_in_days"])
		}
		if got := stopping("20"); got != 0.0 {
			t.Errorf("20 days would stop %v accounts that are not stopped yet, want 0", got)
		}
		if a := passkeySignIn(t, secureClient(s, "192.0.2.233"), key, ""); a.status != 403 || a.code() != "provider_sign_in_needed" {
			t.Errorf("the passkey of a stale provider account: %d %s", a.status, a.raw)
		}
		if a := script.do("GET", "/api/me", nil); a.status != 401 || a.code() != "provider_sign_in_needed" {
			t.Errorf("the token of a stale provider account: %d %s", a.status, a.raw)
		}
		passkeySignIn(t, secureClient(s, "192.0.2.234"), local, "").want(t, 200, "a local account's passkey")

		// She signs in at the provider again: everything works again
		fresh := secureClient(s, "192.0.2.235")
		providerSignIn(t, fresh, p, pid, mira)
		fresh.do("GET", "/api/me", nil).want(t, 200, "the new session")
		script.do("GET", "/api/me", nil).want(t, 200, "the token after a sign-in at the provider")
		passkeySignIn(t, secureClient(s, "192.0.2.236"), key, "").want(t, 200, "the passkey after a sign-in at the provider")

		// A session that outlives the days ends with its reason
		if _, err := db.Exec(ctx, `UPDATE accounts SET provider_signed_in_at = ? WHERE id = ?`,
			store.TimeValue(s.clock.Now().Add(-31*24*time.Hour)), miraID); err != nil {
			t.Fatal(err)
		}
		if a := fresh.do("GET", "/api/me", nil); a.status != 401 || a.code() != "session_provider_sign_in" {
			t.Errorf("a session of a stale provider account: %d %s", a.status, a.raw)
		}

		// An app session of a provider account stops the same way
		s.addUser(owner, "pia", defaultDepartment(t, owner), "user")
		app := newPhoneApp(s)
		pair := passwordTokens(t, app.password("pia", "pia-password"))
		app.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 200, "the app")
		if _, err := db.Exec(ctx, `UPDATE accounts SET identity_source = 'oidc', identity_provider_id = ?, external_id = 'pia-sub',
			provider_signed_in_at = ? WHERE username = 'pia'`, pid, store.TimeValue(s.clock.Now().Add(-31*24*time.Hour))); err != nil {
			t.Fatal(err)
		}
		if a := app.request("GET", "/api/me", pair.AccessToken, "", nil); a.status != 401 || a.code() != "session_provider_sign_in" {
			t.Errorf("an app session of a stale provider account: %d %s", a.status, a.raw)
		}
		if _, err := db.Exec(ctx, `UPDATE accounts SET provider_signed_in_at = ? WHERE username = 'pia'`, store.TimeValue(s.clock.Now())); err != nil {
			t.Fatal(err)
		}
		app.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 200, "the app after a sign-in at the provider")
	})
}
