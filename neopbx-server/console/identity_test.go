package console

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeoidc"
)

// Sign-in through an OpenID Connect provider, through the real handler,
// against a fake provider on 127.0.0.1.

var (
	mira = fakeoidc.Person{Subject: "sub-mira", Username: "mira.novak", Email: "mira.novak@fernhill.test", EmailVerified: true,
		Name: "Mira Novak", Groups: []string{"phone-managers"}}
	ben = fakeoidc.Person{Subject: "sub-ben", Username: "ben.schulz", Email: "ben.schulz@fernhill.test", EmailVerified: true,
		Name: "Ben Schulz", Groups: []string{"staff"}}
)

const clientSecret = "fake-client-secret-value"

// idp starts a fake provider on the test's clock.
func idp(t *testing.T, s *server) *fakeoidc.Provider {
	t.Helper()
	p := fakeoidc.Start("neopbx-test", clientSecret, mira, ben)
	p.SetClock(s.clock.Now)
	t.Cleanup(p.Close)
	return p
}

// addProvider adds the fake provider as the owner (after a step-up) and
// returns its id. extra members go into the body.
func addProvider(t *testing.T, owner *client, p *fakeoidc.Provider, extra map[string]any) string {
	t.Helper()
	dept := defaultDepartment(t, owner)
	body := map[string]any{
		"name": "Fernhill Login", "enabled": true, "issuer_url": p.URL, "client_id": p.ClientID, "client_secret": clientSecret,
		"allowed_networks": []string{"127.0.0.1"}, "auto_provision": true, "default_department_id": dept, "default_role": "user",
		"group_map": []map[string]any{{"group": "phone-managers", "role": "manager", "department_id": dept}},
	}
	for k, v := range extra {
		body[k] = v
	}
	return owner.do("POST", "/api/settings/oidc/providers", body).want(t, 201, "add provider").data()["id"].(string)
}

// browse follows the provider's redirect without following the one back.
func browse(t *testing.T, target string) *url.URL {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("provider answered %d", res.StatusCode)
	}
	u, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// providerSignIn runs a whole sign-in for person in c and returns the
// callback's answer.
func providerSignIn(t *testing.T, c *client, p *fakeoidc.Provider, id string, person fakeoidc.Person) answer {
	t.Helper()
	start := c.do("GET", "/api/auth/oidc/"+id+"/start?return_to=/users", nil)
	if start.status != http.StatusFound {
		t.Fatalf("start: %d %s", start.status, start.raw)
	}
	p.Next(person)
	back := browse(t, start.header.Get("Location"))
	if back.Path != "/api/auth/oidc/callback" {
		t.Fatalf("the provider sent the browser to %s", back)
	}
	return c.do("GET", back.Path+"?"+back.RawQuery, nil)
}

func TestProviderSignInMakesTheAccountWithMappedRolesAndUsesPKCE(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)

		opts := s.client("192.0.2.30").do("GET", "/api/auth/sign-in-options", nil).want(t, 200, "options").data()
		list := opts["providers"].([]any)
		if len(list) != 1 || list[0].(map[string]any)["name"] != "Fernhill Login" || opts["directory"] != false {
			t.Fatalf("options: %v", opts)
		}

		c := s.client("192.0.2.31")
		a := providerSignIn(t, c, p, id, mira)
		if a.status != http.StatusFound || a.header.Get("Location") != "/users" {
			t.Fatalf("callback: %d %s %s", a.status, a.header.Get("Location"), a.raw)
		}
		q := p.Requests()[0].Query
		if q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43 || q.Get("nonce") == "" || q.Get("state") == "" ||
			!strings.HasPrefix(q.Get("scope"), "openid") {
			t.Errorf("authorization request: %v", q)
		}
		me := c.do("GET", "/api/me", nil).want(t, 200, "me").data()
		if me["username"] != "mira.novak" || me["identity_source"] != "oidc" || me["identity_provider_name"] != "Fernhill Login" ||
			me["has_password"] != false || me["email"] != "mira.novak@fernhill.test" || me["first_name"] != "Mira" {
			t.Errorf("account: %v", me)
		}
		ms := me["memberships"].([]any)
		if len(ms) != 1 || ms[0].(map[string]any)["role"] != "manager" {
			t.Errorf("memberships: %v", ms)
		}
		var created, signedIn int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'account.created_at_sign_in'`).Scan(&created)
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'auth.signed_in'`).Scan(&signedIn)
		if created != 1 || signedIn < 1 {
			t.Errorf("audit: created %d, signed in %d", created, signedIn)
		}

		// The second sign-in finds the same account; the groups decide the
		// role again
		mira2 := mira
		mira2.Groups = []string{"staff"}
		c2 := s.client("192.0.2.32")
		providerSignIn(t, c2, p, id, mira2)
		me = c2.do("GET", "/api/me", nil).want(t, 200, "me again").data()
		if ms := me["memberships"].([]any); len(ms) != 1 || ms[0].(map[string]any)["role"] != "user" {
			t.Errorf("after leaving the group: %v", ms)
		}
		var n int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM accounts WHERE identity_source = 'oidc'`).Scan(&n)
		if n != 1 {
			t.Errorf("accounts: %d", n)
		}
	})
}

// spoiled signs in with a spoiled ID token and checks that no session
// comes of it.
func spoiled(t *testing.T, spoil fakeoidc.Spoil) {
	t.Helper()
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		c := s.client("192.0.2.40")
		p.SpoilNext(spoil)
		a := providerSignIn(t, c, p, id, mira)
		if a.status != http.StatusFound || a.header.Get("Location") != "/login?error=provider_refused" {
			t.Fatalf("%s: %d %s", spoil, a.status, a.header.Get("Location"))
		}
		if c.cookies["neopbx.sid"] != nil {
			t.Errorf("%s: a session cookie was set", spoil)
		}
		var n int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM accounts WHERE identity_source = 'oidc'`).Scan(&n)
		if n != 0 {
			t.Errorf("%s: an account was made", spoil)
		}
		var failed int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'auth.provider_sign_in_failed'`).Scan(&failed)
		if failed != 1 {
			t.Errorf("%s: audit entries %d", spoil, failed)
		}
	})
}

func TestProviderTokenForAnotherAudienceIsRefused(t *testing.T) { spoiled(t, fakeoidc.WrongAudience) }
func TestProviderTokenThatExpiredIsRefused(t *testing.T)        { spoiled(t, fakeoidc.Expired) }
func TestProviderTokenWithAnotherNonceIsRefused(t *testing.T)   { spoiled(t, fakeoidc.WrongNonce) }
func TestProviderTokenWithAlgNoneIsRefused(t *testing.T)        { spoiled(t, fakeoidc.AlgNone) }
func TestProviderTokenWithoutSignatureIsRefused(t *testing.T)   { spoiled(t, fakeoidc.Unsigned) }
func TestProviderTokenSignedWithAnotherKeyIsRefused(t *testing.T) {
	spoiled(t, fakeoidc.WrongKey)
}
func TestProviderTokenOfAnotherIssuerIsRefused(t *testing.T) { spoiled(t, fakeoidc.WrongIssuer) }
func TestProviderTokenIssuedToAnotherClientIsRefused(t *testing.T) {
	spoiled(t, fakeoidc.OtherAuthorizedParty)
}
func TestProviderTokenForSeveralAudiencesWithoutAzpIsRefused(t *testing.T) {
	spoiled(t, fakeoidc.ExtraAudience)
}
func TestProviderUserinfoAboutAnotherPersonIsRefused(t *testing.T) {
	spoiled(t, fakeoidc.OtherUserinfoSub)
}

// The callback works once, and only in the browser that started the
// sign-in.
func TestProviderCallbackNeedsTheStartingBrowserAndWorksOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		victim := s.client("192.0.2.50")
		start := victim.do("GET", "/api/auth/oidc/"+id+"/start", nil)
		p.Next(mira)
		back := browse(t, start.header.Get("Location"))
		// Another browser with the callback address
		other := s.client("192.0.2.51")
		if a := other.do("GET", back.Path+"?"+back.RawQuery, nil); a.header.Get("Location") != "/login?error=sign_in_ended" || other.cookies["neopbx.sid"] != nil {
			t.Fatalf("callback in another browser: %d %s", a.status, a.header.Get("Location"))
		}
		held := victim.cookies["neopbx_oidc"]
		victim.do("GET", back.Path+"?"+back.RawQuery, nil)
		if victim.cookies["neopbx.sid"] == nil {
			t.Fatal("the starting browser got no session")
		}
		// The same state again, cookie and all
		replay := s.client("192.0.2.52")
		replay.cookies["neopbx_oidc"] = held
		if a := replay.do("GET", back.Path+"?"+back.RawQuery, nil); a.header.Get("Location") != "/login?error=sign_in_ended" || replay.cookies["neopbx.sid"] != nil {
			t.Errorf("replayed callback: %d %s", a.status, a.header.Get("Location"))
		}
		// A return address on another host is not followed
		evil := s.client("192.0.2.53")
		start = evil.do("GET", "/api/auth/oidc/"+id+"/start?return_to=//evil.example/x", nil)
		p.Next(mira)
		back = browse(t, start.header.Get("Location"))
		if a := evil.do("GET", back.Path+"?"+back.RawQuery, nil); a.header.Get("Location") != "/" {
			t.Errorf("return address: %s", a.header.Get("Location"))
		}
	})
}

func TestProviderAccountRulesLinkByEmailRefuseCollisionsAndWithoutProvisioning(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		dept := defaultDepartment(t, owner)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"auto_provision": false, "link_by_email": true})
		// Without an account and without provisioning
		c := s.client("192.0.2.60")
		if a := providerSignIn(t, c, p, id, mira); a.header.Get("Location") != "/login?error=no_account" {
			t.Errorf("no account: %s", a.header.Get("Location"))
		}
		// A local account with Ben's address is linked to the provider, but
		// only once the provider says the address is verified
		benID := s.addUser(owner, "ben", dept, "user")
		owner.do("PATCH", "/api/users/"+benID, map[string]any{"email": "Ben.Schulz@fernhill.test"}).want(t, 200, "email")
		unverified := ben
		unverified.EmailVerified = false
		if a := providerSignIn(t, s.client("192.0.2.65"), p, id, unverified); a.header.Get("Location") != "/login?error=no_account" {
			t.Errorf("unverified address: %s", a.header.Get("Location"))
		}
		c = s.client("192.0.2.61")
		providerSignIn(t, c, p, id, ben)
		me := c.do("GET", "/api/me", nil).want(t, 200, "linked").data()
		if me["id"] != benID || me["identity_source"] != "oidc" || me["has_password"] != false {
			t.Errorf("linked account: %v", me)
		}
		if a := s.client("192.0.2.62").do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}); a.status != 401 {
			t.Errorf("password after linking: %d", a.status)
		}
		// An account with a system role is never linked by its address
		adminID := s.addUser(owner, "sina", dept, "user")
		owner.do("PATCH", "/api/users/"+adminID, map[string]any{"email": "sina.berg@fernhill.test"}).want(t, 200, "admin email")
		owner.do("PUT", "/api/users/"+adminID+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		sina := fakeoidc.Person{Subject: "sub-sina", Username: "sina.berg", Email: "sina.berg@fernhill.test", EmailVerified: true, Name: "Sina Berg"}
		if a := providerSignIn(t, s.client("192.0.2.66"), p, id, sina); a.header.Get("Location") != "/login?error=no_account" {
			t.Errorf("a system admin's address linked: %s", a.header.Get("Location"))
		}
		// Provisioning on, but the name belongs to a local account
		owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"auto_provision": true, "link_by_email": false}).want(t, 200, "provision")
		s.addUser(owner, "mira.novak", dept, "user")
		c = s.client("192.0.2.63")
		if a := providerSignIn(t, c, p, id, mira); a.header.Get("Location") != "/login?error=account_signs_in_otherwise" {
			t.Errorf("collision: %s", a.header.Get("Location"))
		}
		// A disabled provider account is refused
		owner.do("POST", "/api/users/"+benID+"/disable", nil).want(t, 200, "disable")
		c = s.client("192.0.2.64")
		if a := providerSignIn(t, c, p, id, ben); a.header.Get("Location") != "/login?error=account_disabled" || c.cookies["neopbx.sid"] != nil {
			t.Errorf("disabled: %s", a.header.Get("Location"))
		}
	})
}

// The stored client secret stays with the provider it was saved for: another
// issuer or token address brings its own, or nothing changes.
func TestTheClientSecretIsSavedForItsProviderOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"token_url": "https://login.fernhill-it.example/token"})
		save := func(in map[string]any) answer { return owner.do("PATCH", "/api/settings/oidc/providers/"+id, in) }
		for name, in := range map[string]map[string]any{
			"token address":            {"token_url": "https://login.elsewhere.example/token"},
			"token address taken away": {"token_url": ""},
			"issuer":                   {"issuer_url": "https://login.elsewhere.example"},
		} {
			if a := save(in); a.status != 400 || a.code() != "client_secret_required" {
				t.Errorf("another %s: %d %s", name, a.status, a.raw)
			}
		}
		v := owner.do("GET", "/api/settings/oidc/providers/"+id, nil).want(t, 200, "provider").data()
		if v["token_url"] != "https://login.fernhill-it.example/token" || v["issuer_url"] != p.URL {
			t.Errorf("the provider after the refusals: %v", v)
		}
		save(map[string]any{"name": "Fernhill SSO", "issuer_url": p.URL, "token_url": "https://login.fernhill-it.example/token"}).want(t, 200, "the same addresses")
		save(map[string]any{"token_url": "https://login.elsewhere.example/token", "client_secret": "another-one"}).want(t, 200, "with its secret")
		save(map[string]any{"client_secret": ""}).want(t, 200, "no secret")
		save(map[string]any{"token_url": ""}).want(t, 200, "nothing stored")
	})
}

func TestProviderSecretIsSealedWriteOnlyAndNotInTheAuditLog(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		v := owner.do("GET", "/api/settings/oidc/providers/"+id, nil).want(t, 200, "get").data()
		if _, has := v["client_secret"]; has || v["client_secret_set"] != true || v["redirect_url"] != "http://example.com/api/auth/oidc/callback" {
			t.Errorf("view: %v", v)
		}
		// With a console address the address to register is on it, as the
		// links in mails are
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "public url")
		if v := owner.do("GET", "/api/settings/oidc/providers/"+id, nil).data(); v["redirect_url"] != "https://pbx.fernhill-it.example/api/auth/oidc/callback" {
			t.Errorf("redirect_url with a console address: %v", v["redirect_url"])
		}
		// The sheet for a new provider shows the same address (#236)
		if v := owner.do("GET", "/api/settings/oidc/redirect-url", nil).want(t, 200, "redirect url").data(); v["redirect_url"] != "https://pbx.fernhill-it.example/api/auth/oidc/callback" {
			t.Errorf("redirect-url with a console address: %v", v["redirect_url"])
		}
		var stored, details string
		_ = db.QueryRow(context.Background(), `SELECT client_secret FROM oidc_providers`).Scan(&stored)
		if stored == "" || strings.Contains(stored, clientSecret) {
			t.Errorf("stored secret: %q", stored)
		}
		rows, _ := db.Query(context.Background(), `SELECT details FROM audit_log`)
		for rows.Next() {
			_ = rows.Scan(&details)
			if strings.Contains(details, clientSecret) {
				t.Errorf("the audit log holds the secret: %s", details)
			}
		}
		rows.Close()
		// Left out keeps it, "" removes it
		owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"name": "Fernhill SSO"}).want(t, 200, "rename")
		if v := owner.do("GET", "/api/settings/oidc/providers/"+id, nil).data(); v["client_secret_set"] != true || v["name"] != "Fernhill SSO" {
			t.Errorf("after rename: %v", v)
		}
		owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"client_secret": ""}).want(t, 200, "clear")
		if v := owner.do("GET", "/api/settings/oidc/providers/"+id, nil).data(); v["client_secret_set"] != false {
			t.Errorf("after clearing: %v", v)
		}
		// Changes need a step-up
		s.clock.Add(10 * 60 * 1e9)
		if a := owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"name": "Later"}); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without step-up: %d %s", a.status, a.raw)
		}
	})
}

func TestProviderSettingsCheckPermissionsAndSystemRoleRules(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		dept := defaultDepartment(t, owner)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		s.addUser(owner, "ulf", dept, "manager")
		ulf := s.login("ulf", "ulf-password", "192.0.2.70")
		if a := ulf.do("GET", "/api/settings/oidc/providers", nil); a.status != 403 {
			t.Errorf("a manager lists providers: %d", a.status)
		}
		admin := s.addUser(owner, "sina", dept, "user")
		owner.do("PUT", "/api/users/"+admin+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		sina := s.login("sina", "sina-password", "192.0.2.71")
		sina.stepUp("sina-password")
		sina.do("GET", "/api/settings/oidc/providers", nil).want(t, 200, "system admin lists")
		rules := []map[string]any{{"group": "phone-managers", "role": "manager", "department_id": dept}, {"group": "it", "role": "system_admin"}}
		if a := sina.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"group_map": rules}); a.status != 403 || a.code() != "only_owner_assigns" {
			t.Errorf("a system admin maps a system role: %d %s", a.status, a.raw)
		}
		created := map[string]any{"name": "Second Login", "issuer_url": p.URL, "client_id": p.ClientID, "allowed_networks": []string{"127.0.0.1"},
			"group_map": rules}
		if a := sina.do("POST", "/api/settings/oidc/providers", created); a.status != 403 || a.code() != "owner_only_setting" {
			t.Errorf("a system admin adds a provider: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"group_map": rules}).want(t, 200, "the owner maps it")
		// The system admin may still change other things, and keeps the rule
		sina.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"name": "Renamed"}).want(t, 200, "rename")
		for _, bad := range []map[string]any{
			{"group_map": []map[string]any{{"group": "x", "role": "owner"}}},
			{"group_map": []map[string]any{{"group": "x", "role": "user"}}},
			{"default_role": "system_admin"},
			{"issuer_url": "ftp://idp.example"},
			{"claim_username": "has space"},
		} {
			if a := owner.do("PATCH", "/api/settings/oidc/providers/"+id, bad); a.status != 400 {
				t.Errorf("%v: %d %s", bad, a.status, a.raw)
			}
		}
		// A provider accounts sign in through cannot be deleted
		providerSignIn(t, s.client("192.0.2.72"), p, id, mira)
		if a := owner.do("DELETE", "/api/settings/oidc/providers/"+id, nil); a.status != 409 || a.code() != "provider_in_use" {
			t.Errorf("delete in use: %d %s", a.status, a.raw)
		}
	})
}

func TestProviderOnAPrivateAddressNeedsAnAllowedNetwork(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		if a := owner.do("POST", "/api/settings/oidc/discover", map[string]any{"issuer_url": p.URL}); a.status != 400 || a.code() != "issuer_invalid" {
			t.Errorf("http without a private network: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/settings/oidc/discover", map[string]any{"issuer_url": p.URL, "allowed_networks": []string{"10.0.0.0/8"}}); a.status != 502 || a.code() != "target_not_allowed" {
			t.Errorf("loopback outside the allowed networks: %d %s", a.status, a.raw)
		}
		d := owner.do("POST", "/api/settings/oidc/discover", map[string]any{"issuer_url": p.URL, "allowed_networks": []string{"127.0.0.1"}}).
			want(t, 200, "discover").data()
		if d["token_endpoint"] != p.URL+"/token" || d["signing_keys"] != float64(1) {
			t.Errorf("discovered: %v", d)
		}
		id := addProvider(t, owner, p, map[string]any{"allowed_networks": []string{"10.0.0.0/8"}})
		c := s.client("192.0.2.80")
		if a := c.do("GET", "/api/auth/oidc/"+id+"/start", nil); a.header.Get("Location") != "/login?error=provider_unavailable" {
			t.Errorf("start: %d %s", a.status, a.header.Get("Location"))
		}
	})
}

func TestProviderSignOutAndStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"sign_out_at_provider": true})
		c := s.client("192.0.2.90")
		providerSignIn(t, c, p, id, mira)
		// A step-up through the provider: it is asked to sign the person in again
		a := c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		if a.status != http.StatusFound {
			t.Fatalf("step-up start: %d %s", a.status, a.raw)
		}
		p.Next(mira)
		back := browse(t, a.header.Get("Location"))
		reqs := p.Requests()
		if q := reqs[len(reqs)-1].Query; q.Get("prompt") != "login" || q.Get("max_age") != "300" {
			t.Errorf("step-up request: %v", q)
		}
		if a := c.do("GET", back.Path+"?"+back.RawQuery, nil); a.header.Get("Location") != "/account?step_up=done" {
			t.Fatalf("step-up: %s", a.header.Get("Location"))
		}
		var at *string
		_ = db.QueryRow(context.Background(), `SELECT CAST(step_up_at AS TEXT) FROM sessions WHERE account_id = (SELECT id FROM accounts WHERE username = 'mira.novak')`).Scan(&at)
		if at == nil {
			t.Error("no step-up stored")
		}
		// Someone else at the provider does not step this session up, not
		// even one with an account of their own here
		providerSignIn(t, s.client("192.0.2.91"), p, id, ben)
		a = c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		p.Next(ben)
		back = browse(t, a.header.Get("Location"))
		if a := c.do("GET", back.Path+"?"+back.RawQuery, nil); a.header.Get("Location") != "/account?step_up=other_person" {
			t.Errorf("step-up as another person: %s", a.header.Get("Location"))
		}
		out := c.do("POST", "/api/auth/logout", nil).want(t, 200, "logout").data()
		u, _ := url.Parse(out["provider_sign_out_url"].(string))
		if u == nil || u.Path != "/logout" || u.Query().Get("post_logout_redirect_uri") != "http://example.com/login" {
			t.Errorf("sign-out address: %v", out)
		}
		// A local account's sign-out names no provider
		if out := owner.do("POST", "/api/auth/logout", nil).data(); out["provider_sign_out_url"] != "" {
			t.Errorf("local sign-out: %v", out)
		}
	})
}

// providerStepUp runs a step-up of c's session through the provider as
// person and answers where the callback sends the browser.
func providerStepUp(t *testing.T, c *client, p *fakeoidc.Provider, person fakeoidc.Person) string {
	t.Helper()
	a := c.do("GET", "/api/auth/oidc/step-up?return_to=/admin/settings/server", nil)
	if a.status != http.StatusFound {
		t.Fatalf("step-up start: %d %s", a.status, a.raw)
	}
	p.Next(person)
	back := browse(t, a.header.Get("Location"))
	return c.do("GET", back.Path+"?"+back.RawQuery, nil).header.Get("Location")
}

// stepUpAt is when mira's session stepped up last, "" for never.
func stepUpAt(t *testing.T, db *store.DB) string {
	t.Helper()
	var at *string
	if err := db.QueryRow(context.Background(), `SELECT CAST(step_up_at AS TEXT) FROM sessions
		WHERE account_id = (SELECT id FROM accounts WHERE username = 'mira.novak')`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	if at == nil {
		return ""
	}
	return *at
}

// A step-up through the provider asks for a sign-in no older than the
// server's window (max_age=300 with prompt=login) and works every time:
// with a provider that asks every time, and with one that follows
// authentik's rules, which honour prompt=login once per session and
// max_age=0 never. The second step-up, past the window, failed with
// max_age=0. The token's auth_time must lie inside the window all the
// same: a provider that never asks again does not step the session up,
// and the page hears why.
func TestProviderStepUpWorksEveryTimeAndStaysStrict(t *testing.T) {
	for _, b := range []fakeoidc.Behaviour{fakeoidc.AlwaysAgain, fakeoidc.LikeAuthentik} {
		t.Run("behaviour "+string(b), func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				s := newServer(t, db, nil)
				owner := s.setup()
				owner.stepUp(ownerPassword)
				p := idp(t, s)
				p.SetBehaviour(b)
				id := addProvider(t, owner, p, map[string]any{"group_map": []map[string]any{}, "default_role": "user"})
				c := s.client("192.0.2.92")
				providerSignIn(t, c, p, id, mira)
				for i, wait := range []time.Duration{time.Minute, 10 * time.Minute, 2 * time.Minute, 20 * time.Minute} {
					s.clock.Add(wait)
					signIns := p.SignIns()
					if got := providerStepUp(t, c, p, mira); got != "/admin/settings/server?step_up=done" {
						t.Fatalf("step-up %d after %v: %s", i+1, wait, got)
					}
					// Past the window the provider had to ask again
					if wait > identity.StepUpMaxAge && p.SignIns() == signIns {
						t.Errorf("step-up %d: the provider let the person through on the old sign-in", i+1)
					}
					reqs := p.Requests()
					if q := reqs[len(reqs)-1].Query; q.Get("prompt") != "login" || q.Get("max_age") != "300" {
						t.Errorf("step-up %d asked: %v", i+1, q)
					}
				}
			})
		})
	}
	t.Run("a provider that never asks again", func(t *testing.T) {
		eachDB(t, func(t *testing.T, db *store.DB) {
			s := newServer(t, db, nil)
			owner := s.setup()
			owner.stepUp(ownerPassword)
			p := idp(t, s)
			p.SetBehaviour(fakeoidc.NeverAgain)
			id := addProvider(t, owner, p, nil)
			c := s.client("192.0.2.93")
			providerSignIn(t, c, p, id, mira)
			s.clock.Add(4 * time.Minute)
			// Inside the window the earlier sign-in counts
			if got := providerStepUp(t, c, p, mira); got != "/admin/settings/server?step_up=done" {
				t.Fatalf("inside the window: %s", got)
			}
			s.clock.Add(10 * time.Minute)
			before := stepUpAt(t, db)
			if got := providerStepUp(t, c, p, mira); got != "/admin/settings/server?step_up=not_signed_in_again" {
				t.Errorf("past the window: %s", got)
			}
			if before == "" || stepUpAt(t, db) != before {
				t.Error("a step-up on an old sign-in counted")
			}
			var reason string
			_ = db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'auth.step_up_failed' ORDER BY id DESC LIMIT 1`).Scan(&reason)
			if !strings.Contains(reason, "not_signed_in_again") {
				t.Errorf("audit: %q", reason)
			}
		})
	})
}

// A step-up that ends at the provider without a sign-in, or takes too
// long, goes back to the page it started on with why, never to the
// sign-in page: the page still holds the change.
func TestAProviderStepUpThatFailsGoesBackToItsPage(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		c := s.client("192.0.2.94")
		providerSignIn(t, c, p, id, mira)

		// Cancelled at the provider
		a := c.do("GET", "/api/auth/oidc/step-up?return_to=/admin/settings/server", nil)
		state, _ := url.Parse(a.header.Get("Location"))
		back := c.do("GET", "/api/auth/oidc/callback?error=access_denied&state="+url.QueryEscape(state.Query().Get("state")), nil)
		if got := back.header.Get("Location"); got != "/admin/settings/server?step_up=refused" {
			t.Errorf("cancelled: %s", got)
		}
		// Back after the sign-in stopped waiting
		a = c.do("GET", "/api/auth/oidc/step-up?return_to=/admin/settings/server", nil)
		p.Next(mira)
		cb := browse(t, a.header.Get("Location"))
		s.clock.Add(identity.SignInLifetime + time.Second)
		if got := c.do("GET", cb.Path+"?"+cb.RawQuery, nil).header.Get("Location"); got != "/admin/settings/server?step_up=too_late" {
			t.Errorf("too late: %s", got)
		}
		if stepUpAt(t, db) != "" {
			t.Error("a failed step-up counted")
		}
	})
}

// A browser session needs a step-up to change a provider; an API token
// with the permission does not, so the command line can.
func TestProviderSettingsTakeAnAPITokenWithoutStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		p := idp(t, s)
		body := map[string]any{"name": "Fernhill Login", "issuer_url": p.URL, "client_id": p.ClientID, "allowed_networks": []string{"127.0.0.1"}}
		if a := owner.do("POST", "/api/settings/oidc/providers", body); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("session without step-up: %d %s", a.status, a.raw)
		}
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.95")
		script.bearer = tok
		// A token changes providers only while the server lets it (decision P148)
		if a := script.do("POST", "/api/settings/oidc/providers", body); a.status != 403 || a.code() != "token_sign_in_settings_off" {
			t.Fatalf("token while the server does not allow it: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		v := script.do("POST", "/api/settings/oidc/providers", body).want(t, 201, "token adds").data()
		if v["use_pkce"] != true || v["auto_provision"] != false || v["enabled"] != false {
			t.Errorf("defaults: %v", v)
		}
		ro := owner.do("POST", "/api/tokens", map[string]any{"name": "reader", "full": true, "read_only": true}).want(t, 201, "read-only").data()["token"].(string)
		reader := s.client("192.0.2.96")
		reader.bearer = ro
		if a := reader.do("PATCH", "/api/settings/oidc/providers/"+v["id"].(string), map[string]any{"enabled": true}); a.status != 403 {
			t.Errorf("a read-only token changes a provider: %d %s", a.status, a.raw)
		}
	})
}

// Two step-ups at once in one browser (two tabs, or Open again): each
// window's callback finds its own state and gets its own answer. A fifth
// running at once pushes out the oldest, which goes to the sign-in page.
func TestTwoProviderStepUpsAtOnceEachGetTheirAnswer(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		c := s.client("192.0.2.96")
		providerSignIn(t, c, p, id, mira)
		start := func(page string) *url.URL {
			a := c.do("GET", "/api/auth/oidc/step-up?return_to="+url.QueryEscape(page), nil)
			p.Next(mira)
			return browse(t, a.header.Get("Location"))
		}
		first, second := start("/admin/settings/server"), start("/account")
		if got := c.do("GET", second.Path+"?"+second.RawQuery, nil).header.Get("Location"); got != "/account?step_up=done" {
			t.Errorf("second: %s", got)
		}
		if got := c.do("GET", first.Path+"?"+first.RawQuery, nil).header.Get("Location"); got != "/admin/settings/server?step_up=done" {
			t.Errorf("first, after the second: %s", got)
		}
		// Each state answers once
		if got := c.do("GET", first.Path+"?"+first.RawQuery, nil).header.Get("Location"); got != "/login?error=sign_in_ended" {
			t.Errorf("first again: %s", got)
		}
		var backs []*url.URL
		for i := range 5 {
			backs = append(backs, start(fmt.Sprintf("/account?tab=%d", i)))
		}
		if got := c.do("GET", backs[0].Path+"?"+backs[0].RawQuery, nil).header.Get("Location"); got != "/login?error=sign_in_ended" {
			t.Errorf("the oldest of five: %s", got)
		}
		for i := 1; i < 5; i++ {
			if got := c.do("GET", backs[i].Path+"?"+backs[i].RawQuery, nil).header.Get("Location"); got != fmt.Sprintf("/account?tab=%d&step_up=done", i) {
				t.Errorf("step-up %d of five: %s", i, got)
			}
		}
	})
}

// A step-up whose session ended before the provider answered says so,
// not that someone else signed in: signed out, or signed in anew in the
// same browser. The new session is not stepped up by it.
func TestAProviderStepUpAfterSigningOutSaysSo(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		c := s.client("192.0.2.97")
		providerSignIn(t, c, p, id, mira)
		a := c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		p.Next(mira)
		back := browse(t, a.header.Get("Location"))
		c.do("POST", "/api/auth/logout", nil).want(t, 200, "logout")
		if got := c.do("GET", back.Path+"?"+back.RawQuery, nil).header.Get("Location"); got != "/account?step_up=signed_out" {
			t.Errorf("signed out: %s", got)
		}

		providerSignIn(t, c, p, id, mira)
		a = c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		p.Next(mira)
		back = browse(t, a.header.Get("Location"))
		c.do("POST", "/api/auth/logout", nil).want(t, 200, "logout")
		providerSignIn(t, c, p, id, mira)
		if got := c.do("GET", back.Path+"?"+back.RawQuery, nil).header.Get("Location"); got != "/account?step_up=signed_out" {
			t.Errorf("signed in anew: %s", got)
		}
		if stepUpAt(t, db) != "" {
			t.Error("the new session was stepped up by the old one's step-up")
		}
	})
}

// A step-up whose session ended never steps up anything: not when another
// person signs in in the same browser (whoever the provider names), not a
// session that timed out, not a disabled account's. Its stored sign-in
// outlives the session only until the callback or its ten minutes.
func TestAnEndedSessionsProviderStepUpStepsUpNobody(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		ctx := context.Background()
		held := func() (all, orphaned int) {
			t.Helper()
			if err := db.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) - COUNT(session_id) FROM oidc_sign_ins WHERE purpose = 'step_up'`).Scan(&all, &orphaned); err != nil {
				t.Fatal(err)
			}
			return all, orphaned
		}
		steppedUp := func() int {
			t.Helper()
			var n int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM sessions WHERE step_up_at IS NOT NULL
				AND account_id IN (SELECT id FROM accounts WHERE identity_source = 'oidc')`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		c := s.client("192.0.2.98")
		providerSignIn(t, c, p, id, ben)
		c.do("POST", "/api/auth/logout", nil).want(t, 200, "logout")
		for _, answers := range []fakeoidc.Person{mira, ben} {
			providerSignIn(t, c, p, id, mira)
			a := c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
			p.Next(answers)
			back := browse(t, a.header.Get("Location"))
			c.do("POST", "/api/auth/logout", nil).want(t, 200, "logout")
			if all, orphaned := held(); all != 1 || orphaned != 1 {
				t.Fatalf("stored step-ups after the sign-out: %d, without a session %d", all, orphaned)
			}
			providerSignIn(t, c, p, id, ben)
			if got := c.do("GET", back.Path+"?"+back.RawQuery, nil).header.Get("Location"); got != "/account?step_up=signed_out" {
				t.Errorf("provider answers %s, browser signed in as ben: %s", answers.Username, got)
			}
			if n := steppedUp(); n != 0 {
				t.Fatalf("%d sessions stepped up by another session's step-up", n)
			}
			// The audit log does not pin the failure on ben, who did not ask
			var actor *int64
			var reason string
			if err := db.QueryRow(ctx, `SELECT actor_id, details FROM audit_log WHERE action = 'auth.step_up_failed' ORDER BY id DESC LIMIT 1`).Scan(&actor, &reason); err != nil {
				t.Fatal(err)
			}
			if actor != nil || !strings.Contains(reason, "signed_out") {
				t.Errorf("audit of the ended session's step-up: actor %v, %s", actor, reason)
			}
			if all, _ := held(); all != 0 {
				t.Errorf("%d stored step-ups left after the callback", all)
			}
			c.do("POST", "/api/auth/logout", nil).want(t, 200, "logout")
		}

		// Signed in anew without signing out: the old session is still
		// there, its step-up is no use to the browser's new one
		for _, again := range []fakeoidc.Person{mira, ben} {
			providerSignIn(t, c, p, id, mira)
			a := c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
			p.Next(mira)
			back := browse(t, a.header.Get("Location"))
			providerSignIn(t, c, p, id, again)
			if got := c.do("GET", back.Path+"?"+back.RawQuery, nil).header.Get("Location"); got != "/account?step_up=signed_out" {
				t.Errorf("signed in anew as %s without signing out: %s", again.Username, got)
			}
			if n := steppedUp(); n != 0 {
				t.Fatalf("signed in anew as %s: %d sessions stepped up", again.Username, n)
			}
			c.do("POST", "/api/auth/logout", nil).want(t, 200, "logout")
		}

		// Timed out: the session row is still there, the browser's cookie no longer counts
		providerSignIn(t, c, p, id, mira)
		a := c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		p.Next(mira)
		back := browse(t, a.header.Get("Location"))
		if _, err := db.Exec(ctx, `UPDATE sessions SET expires_at = created_at, last_seen_at = created_at`); err != nil {
			t.Fatal(err)
		}
		s.clock.Add(time.Minute)
		if got := c.do("GET", back.Path+"?"+back.RawQuery, nil).header.Get("Location"); got != "/account?step_up=signed_out" {
			t.Errorf("timed out: %s", got)
		}
		if n := steppedUp(); n != 0 {
			t.Fatal("a session that timed out was stepped up")
		}

		// Disabled in between
		c = s.client("192.0.2.99")
		providerSignIn(t, c, p, id, mira)
		a = c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		p.Next(mira)
		back = browse(t, a.header.Get("Location"))
		if _, err := db.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE username = 'mira.novak'`); err != nil {
			t.Fatal(err)
		}
		if got := c.do("GET", back.Path+"?"+back.RawQuery, nil).header.Get("Location"); got != "/account?step_up=signed_out" {
			t.Errorf("disabled: %s", got)
		}
		if n := steppedUp(); n != 0 {
			t.Fatal("a disabled account's session was stepped up")
		}
	})
}

// A callback with a state this browser does not hold (a crafted link, or
// another browser's) is refused and leaves the browser's own sign-ins
// going: its pending step-up still gets its answer.
func TestAForeignCallbackLeavesThePendingStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		victim := s.client("192.0.2.100")
		providerSignIn(t, victim, p, id, mira)
		a := victim.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		p.Next(mira)
		mine := browse(t, a.header.Get("Location"))

		attacker := s.client("192.0.2.101")
		start := attacker.do("GET", "/api/auth/oidc/"+id+"/start", nil)
		p.Next(ben)
		crafted := browse(t, start.header.Get("Location"))
		if got := victim.do("GET", crafted.Path+"?"+crafted.RawQuery, nil).header.Get("Location"); got != "/login?error=sign_in_ended" {
			t.Errorf("crafted callback: %s", got)
		}
		swapped := crafted.Query()
		swapped.Set("code", mine.Query().Get("code"))
		if got := victim.do("GET", crafted.Path+"?"+swapped.Encode(), nil).header.Get("Location"); got != "/login?error=sign_in_ended" {
			t.Errorf("the victim's code with the attacker's state: %s", got)
		}
		if got := victim.do("GET", mine.Path+"?"+mine.RawQuery, nil).header.Get("Location"); got != "/account?step_up=done" {
			t.Errorf("the victim's own step-up after a crafted callback: %s", got)
		}
		// The attacker's own browser still holds its state; the code it
		// carries was never redeemed by the victim
		if got := attacker.do("GET", crafted.Path+"?"+crafted.RawQuery, nil).header.Get("Location"); got != "/users" && got != "/" {
			t.Errorf("the attacker's own sign-in: %s", got)
		}
	})
}

// providerAuthTime is what the provider's settings say of auth_time.
func providerAuthTime(t *testing.T, owner *client, id string) string {
	t.Helper()
	v, _ := owner.do("GET", "/api/settings/oidc/providers/"+id, nil).want(t, 200, "provider").data()["auth_time_claim"].(string)
	return v
}

// A provider that sends no auth_time (Microsoft Entra ID until an
// administrator adds the optional claim): the provider's settings say so
// after the first sign-in, and a step-up is refused with its own answer,
// not as a provider that did not ask. The rule stays: no step-up without
// auth_time.
func TestAProviderWithoutAuthTimeIsNamedForWhatItIs(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		p.WithoutAuthTime()
		id := addProvider(t, owner, p, nil)
		if got := providerAuthTime(t, owner, id); got != "unknown" {
			t.Errorf("before a sign-in: %q", got)
		}
		c := s.client("192.0.2.98")
		if a := providerSignIn(t, c, p, id, mira); a.header.Get("Location") != "/users" {
			t.Fatalf("a sign-in needs no auth_time: %s", a.header.Get("Location"))
		}
		if got := providerAuthTime(t, owner, id); got != "missing" {
			t.Errorf("after a sign-in without auth_time: %q", got)
		}
		if got := providerStepUp(t, c, p, mira); got != "/admin/settings/server?step_up=no_sign_in_time" {
			t.Errorf("step-up: %s", got)
		}
		if stepUpAt(t, db) != "" {
			t.Error("a step-up without auth_time counted")
		}
		var details string
		_ = db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'auth.step_up_failed' ORDER BY id DESC LIMIT 1`).Scan(&details)
		if !strings.Contains(details, "no_sign_in_time") {
			t.Errorf("audit: %q", details)
		}
		// Once the provider sends it, the settings say so at the next sign-in
		p2 := idp(t, s)
		id2 := addProvider(t, owner, p2, map[string]any{"name": "Fernhill Login 2"})
		providerSignIn(t, s.client("192.0.2.99"), p2, id2, ben)
		if got := providerAuthTime(t, owner, id2); got != "sent" {
			t.Errorf("a provider that sends it: %q", got)
		}
	})
}

// A provider that takes the claims parameter (claims_parameter_supported)
// is asked for auth_time as an essential claim, so one that leaves it out
// by default sends it, and its step-ups work with no setting.
func TestTheClaimsParameterGetsAuthTimeWhereTheProviderTakesIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		p.WithoutAuthTime()
		p.TakesClaimsParameter()
		id := addProvider(t, owner, p, nil)
		c := s.client("192.0.2.100")
		providerSignIn(t, c, p, id, mira)
		if got := providerAuthTime(t, owner, id); got != "sent" {
			t.Errorf("after a sign-in: %q", got)
		}
		if got := providerStepUp(t, c, p, mira); got != "/admin/settings/server?step_up=done" {
			t.Errorf("step-up: %s", got)
		}
		reqs := p.Requests()
		if q := reqs[len(reqs)-1].Query; q.Get("claims") != `{"id_token":{"auth_time":{"essential":true}}}` {
			t.Errorf("claims parameter: %q", q.Get("claims"))
		}
	})
}

// With a console built for a base path every redirect the sign-in sends
// stays under it: a refused provider sign-in, the sign-in's way back and
// its default, a step-up's way back, the provider's sign-out address and
// the app sign-in's refusal. A way back outside the base, also one that
// leaves it through dot segments, leads to the console's start (#2563).
func TestProviderSignInRedirectsStayUnderTheConsolesBasePath(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		page := []byte(`<html><body>app<script>__sveltekit_x = { base: "/pbx", assets: "" };</script></body></html>`)
		s := newServerWith(t, db, nil, func(o *Options) {
			o.WebUI = webui.NewFS(fstest.MapFS{"index.html": {Data: page}}, false)
		})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"sign_out_at_provider": true})
		location := func(c *client, path string) string {
			t.Helper()
			a := c.do("GET", path, nil)
			if a.status != http.StatusFound {
				t.Fatalf("%s: %d %s", path, a.status, a.raw)
			}
			return a.header.Get("Location")
		}
		c := s.client("192.0.2.120")
		// The sign-in page under the base asks for no session
		if boot := string(c.do("GET", "/console-boot.js", nil).raw); !strings.Contains(boot, `"/pbx/login"`) {
			t.Errorf("the boot script's public pages are not under the base: %s", boot[strings.LastIndex(boot, "})")+1:])
		}
		if got := location(c, "/api/auth/oidc/999/start"); got != "/pbx/login?error=provider_unavailable" {
			t.Errorf("a provider that is not there sends the browser to %s", got)
		}
		if got := location(c, "/api/auth/oidc/callback?state=x&code=y"); got != "/pbx/login?error=sign_in_ended" {
			t.Errorf("a refused callback sends the browser to %s", got)
		}
		if got := location(c, "/api/app/sign-in/provider/browser?ticket=none"); got != "/pbx/login?error=provider_refused" {
			t.Errorf("a refused app sign-in sends the browser to %s", got)
		}
		signIn := func(returnTo string) string {
			t.Helper()
			c := s.client("192.0.2.121")
			start := location(c, "/api/auth/oidc/"+id+"/start?"+url.Values{"return_to": {returnTo}}.Encode())
			p.Next(mira)
			back := browse(t, start)
			return location(c, back.Path+"?"+back.RawQuery)
		}
		for returnTo, want := range map[string]string{"": "/pbx/", "/pbx/account?tab=1": "/pbx/account?tab=1", "/users": "/pbx/",
			"/pbx/../api/auth/logout": "/pbx/", "/pbx/%2e%2e/users": "/pbx/", "/pbxother": "/pbx/", "//evil.example/pbx/": "/pbx/"} {
			if got := signIn(returnTo); got != want {
				t.Errorf("a sign-in with the way back %q sends the browser to %s, want %s", returnTo, got, want)
			}
		}
		providerSignIn(t, c, p, id, mira)
		step := location(c, "/api/auth/oidc/step-up?return_to=/account")
		p.Next(mira)
		back := browse(t, step)
		if got := location(c, back.Path+"?"+back.RawQuery); got != "/pbx/?step_up=done" {
			t.Errorf("a step-up with a way back outside the base sends the browser to %s", got)
		}
		out := c.do("POST", "/api/auth/logout", nil).want(t, 200, "logout").data()
		u, _ := url.Parse(out["provider_sign_out_url"].(string))
		if u == nil || u.Query().Get("post_logout_redirect_uri") != "http://example.com/pbx/login" {
			t.Errorf("sign-out address: %v", out)
		}
	})
}

// kept fails unless the audit log says once, and for this reason, that somebody's roles stayed.
func kept(t *testing.T, db *store.DB, reason string) {
	t.Helper()
	var n int
	var details string
	if err := db.QueryRow(t.Context(), `SELECT COUNT(*), COALESCE(MAX(CAST(details AS TEXT)), '{}') FROM audit_log WHERE action = 'account.roles_kept'`).Scan(&n, &details); err != nil {
		t.Fatal(err)
	}
	var d struct{ Reason string }
	if err := json.Unmarshal([]byte(details), &d); err != nil || n != 1 || d.Reason != reason {
		t.Errorf("%d entries about roles that stayed, for %q: %v", n, d.Reason, err)
	}
}

// A token without the groups claim means no groups, but where the signed token
// says that there are too many, or a provider that sends them granted less than
// it was asked for, a sign-in changes no roles.
func TestRolesFollowTheGroupsOnlyWhenTheProviderNamesThem(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"scopes": "openid profile email groups"})
		ip := 0
		signIn := func(edit func(*fakeoidc.Person)) (role string, signedIn bool) {
			t.Helper()
			who := ben
			who.Groups = []string{"phone-managers"}
			if edit != nil {
				edit(&who)
			}
			ip++
			c := s.client(fmt.Sprintf("192.0.2.%d", 100+ip))
			providerSignIn(t, c, p, id, who)
			err := db.QueryRow(t.Context(), `SELECT m.role FROM memberships m JOIN accounts a ON a.id = m.account_id WHERE a.username = ?`, ben.Username).Scan(&role)
			if err != nil {
				t.Fatal(err)
			}
			return role, c.do("GET", "/api/me", nil).status == 200
		}
		want := func(what, role string, in bool, edit func(*fakeoidc.Person)) {
			t.Helper()
			if got, signedIn := signIn(edit); got != role || signedIn != in {
				t.Errorf("%s: %s, signed in %v; want %s, %v", what, got, signedIn, role, in)
			}
		}
		none := func(who *fakeoidc.Person) { who.NoGroups = true }

		// Nobody knows yet whether this provider sends groups at all
		p.Granted = "openid profile email"
		want("a provider that never sent groups", "user", true, none)
		p.Granted = ""
		want("the groups", "manager", true, nil)
		for range 2 {
			want("too many groups", "manager", true, func(who *fakeoidc.Person) { who.ManyGroups = true })
		}
		kept(t, db, "too_many_groups")
		p.Granted = "openid profile email"
		want("less granted, no groups", "manager", false, none)
		want("less granted, but the groups", "manager", true, nil)
		p.Granted = ""
		want("nothing said of what was granted, no groups", "manager", false, none)
		p.Granted = "groups email openid profile"
		want("all granted, no groups", "user", true, none)
		p.Granted = "openid profile email"
		want("less granted, and nothing to change", "user", true, none)
		// Nor does somebody new get an account
		for _, granted := range []string{"openid profile email", ""} {
			p.Granted = granted
			lea := fakeoidc.Person{Subject: "sub-lea", Username: "lea", Name: "Lea Brandt", NoGroups: true}
			c := s.client("192.0.2.99")
			providerSignIn(t, c, p, id, lea)
			var n int
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM accounts WHERE username = 'lea'`).Scan(&n); err != nil || n != 0 || c.do("GET", "/api/me", nil).status == 200 {
				t.Errorf("somebody new with %q granted: %d accounts %v", granted, n, err)
			}
		}
		p.Granted = ""
		want("the groups again", "manager", true, nil)
		want("an empty list", "user", true, func(who *fakeoidc.Person) { who.Groups = []string{} })

		// Another set of scopes: what the provider sends has to be seen anew
		want("the groups once more", "manager", true, nil)
		// An owner gets in, keeps the roles and is named
		var benID string
		if err := db.QueryRow(t.Context(), `SELECT id FROM accounts WHERE username = ?`, ben.Username).Scan(&benID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(t.Context(), `DELETE FROM audit_log WHERE action = 'account.roles_kept'`); err != nil {
			t.Fatal(err)
		}
		owner.do("PUT", "/api/users/"+benID+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "owner")
		synced := auditCount(t, db, "account.roles_synced")
		p.Granted = "openid profile email"
		want("an owner, less granted, no groups", "manager", true, none)
		if n := auditCount(t, db, "account.roles_synced") - synced; n != 0 {
			t.Errorf("%d entries about roles that changed", n)
		}
		kept(t, db, "no_groups")
		owner.do("PUT", "/api/users/"+benID+"/system-role", map[string]any{"role": ""}).want(t, 200, "no system role")
		owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"scopes": "openid profile email groups phone"}).want(t, 200, "scopes")
		p.Granted = "openid profile email"
		want("after a change of the scopes", "user", true, none)
	})
}
