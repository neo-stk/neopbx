package console

import (
	"net/http"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
)

// Accounts without a password here add their first passkey after a
// step-up at their source: a directory account with its directory
// password, a provider account by signing in at the provider again.

func TestADirectoryAccountAddsAPasskeyAfterAStepUpWithItsDirectoryPassword(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		d := fakeDirectory(t)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, nil)).want(t, 200, "save")
		lea := secureClient(s, "192.0.2.150")
		lea.do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}).want(t, 200, "lea")
		if me := lea.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["has_password"] != false || me["identity_source"] != "ldap" {
			t.Fatalf("account: %v", me)
		}
		s.clock.Add(10 * 60e9)
		if a := lea.do("POST", "/api/me/passkeys/options", map[string]any{}); a.code() != "step_up_required" {
			t.Fatalf("options without a step-up: %d %s", a.status, a.raw)
		}
		if a := lea.do("POST", "/api/auth/step-up", map[string]any{"password": "tom-directory-pass"}); a.status != 403 {
			t.Errorf("a step-up with another person's directory password: %d %s", a.status, a.raw)
		}
		lea.stepUp("lea-directory-pass")
		key := passkeytest.New(pbxOrigin)
		addPasskey(t, lea, key, "Laptop").want(t, 201, "add")
		passkeySignIn(t, secureClient(s, "192.0.2.151"), key, "").want(t, 200, "sign-in with the passkey")
	})
}

func TestAProviderAccountAddsAPasskeyAfterAStepUpAtTheProvider(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		c := secureClient(s, "192.0.2.155")
		providerSignIn(t, c, p, id, mira)
		if me := c.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["has_password"] != false {
			t.Fatalf("account: %v", me)
		}
		s.clock.Add(10 * 60e9)
		if a := c.do("POST", "/api/me/passkeys/options", map[string]any{}); a.code() != "step_up_required" {
			t.Fatalf("options without a step-up: %d %s", a.status, a.raw)
		}
		a := c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		if a.status != http.StatusFound {
			t.Fatalf("step-up start: %d %s", a.status, a.raw)
		}
		p.Next(mira)
		back := browse(t, a.header.Get("Location"))
		if a := c.do("GET", back.Path+"?"+back.RawQuery, nil); a.header.Get("Location") != "/account?step_up=done" {
			t.Fatalf("step-up: %s", a.header.Get("Location"))
		}
		addPasskey(t, c, passkeytest.New(pbxOrigin), "Phone").want(t, 201, "add")
	})
}

// A directory finds the entry of a step-up by the session account's name.
// When that name now belongs to the entry of another account (the
// directory renamed entries), that person's password does not step up the
// session.
func TestADirectoryStepUpProvesTheSessionsOwnAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		lea := fakeldap.Entry{DN: "uid=lea,ou=people,dc=fernhill,dc=test", Password: "lea-directory-pass", Attrs: map[string][]string{
			"uid": {"lea"}, "objectClass": {"person"}}}
		yan := fakeldap.Entry{DN: "uid=yan,ou=people,dc=fernhill,dc=test", Password: "yan-directory-pass", Attrs: map[string][]string{
			"uid": {"yan"}, "objectClass": {"person"}}}
		d, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword}, lea, yan)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{"group_map": []any{}})).want(t, 200, "save")
		leaSession := s.client("192.0.2.160")
		leaSession.do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}).want(t, 200, "lea")
		s.client("192.0.2.161").do("POST", "/api/auth/login", map[string]any{"username": "yan", "password": "yan-directory-pass"}).want(t, 200, "yan")

		// The directory renames: Lea's entry is lea-old, Yan's entry is now named lea
		lea.Attrs = map[string][]string{"uid": {"lea-old"}, "objectClass": {"person"}}
		yan.Attrs = map[string][]string{"uid": {"lea"}, "objectClass": {"person"}}
		renamed, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword}, lea, yan)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(renamed.Close)
		owner.do("PATCH", "/api/settings/ldap", map[string]any{"port": renamed.Port, "ca_certificate": renamed.CertificatePEM,
			"bind_password": dirPassword}).want(t, 200, "switch")
		s.clock.Add(10 * 60e9)
		if a := leaSession.do("POST", "/api/auth/step-up", map[string]any{"password": "yan-directory-pass"}); a.status != 403 || a.code() != "step_up_failed" {
			t.Errorf("Yan's password stepped up Lea's session: %d %s", a.status, a.raw)
		}
	})
}
