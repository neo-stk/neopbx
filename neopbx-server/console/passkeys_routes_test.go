package console

import (
	"encoding/json"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const pbxOrigin = "https://pbx.example"

// options returns the options of a ceremony answer as JSON, and its token.
func ceremonyOf(t *testing.T, a answer) (string, []byte) {
	t.Helper()
	d := a.data()
	raw, err := json.Marshal(d["options"])
	if err != nil {
		t.Fatal(err)
	}
	token, _ := d["ceremony"].(string)
	if token == "" {
		t.Fatalf("no ceremony in %s", a.raw)
	}
	return token, raw
}

// addPasskey registers a passkey of the authenticator for the client's
// account; the client has stepped up.
func addPasskey(t *testing.T, c *client, key *passkeytest.Authenticator, name string) answer {
	t.Helper()
	token, opts := ceremonyOf(t, c.do("POST", "/api/me/passkeys/options", map[string]any{}).want(t, 200, "registration options"))
	cred, err := key.Create(opts)
	if err != nil {
		t.Fatal(err)
	}
	return c.do("POST", "/api/me/passkeys", map[string]any{"ceremony": token, "name": name, "credential": json.RawMessage(cred)})
}

// passkeySignIn signs a new client in with the authenticator, without a
// username; challenge is "" or the second step's challenge.
func passkeySignIn(t *testing.T, c *client, key *passkeytest.Authenticator, challenge string) answer {
	t.Helper()
	body := map[string]any{}
	if challenge != "" {
		body["challenge"] = challenge
	}
	token, opts := ceremonyOf(t, c.do("POST", "/api/auth/passkey/options", body).want(t, 200, "sign-in options"))
	assertion, err := key.Get(opts)
	if err != nil {
		t.Fatal(err)
	}
	body["ceremony"] = token
	body["credential"] = json.RawMessage(assertion)
	return c.do("POST", "/api/auth/passkey", body)
}

// passkeyStepUp steps up with the authenticator alone.
func passkeyStepUp(t *testing.T, c *client, key *passkeytest.Authenticator) {
	t.Helper()
	token, opts := ceremonyOf(t, c.do("POST", "/api/auth/step-up/passkey", map[string]any{}).want(t, 200, "step-up options"))
	cred, err := key.Get(opts)
	if err != nil {
		t.Fatal(err)
	}
	c.do("POST", "/api/auth/step-up", map[string]any{"passkey": map[string]any{"ceremony": token, "credential": json.RawMessage(cred)}}).
		want(t, 200, "step-up with a passkey")
}

func secureClient(s *server, ip string) *client {
	c := s.client(ip)
	c.https = true
	return c
}

func TestPasskeySignsInWithAndWithoutAPassword(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		owner.https = true
		configureMail(t, owner, fake)
		// An own address needs the link mailed to it; the notices only need one
		setEmail(t, db, "olivia", "olivia@fernhill-it.example")
		me := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()
		if me["passkeys_available"] != true || me["passkey_rp_id"] != "pbx.example" {
			t.Fatalf("me %v", me)
		}
		key := passkeytest.New(pbxOrigin)
		s.clock.Add(10 * 60e9) // the step-up of configureMail is over
		if a := owner.do("POST", "/api/me/passkeys/options", map[string]any{}); a.code() != "step_up_required" {
			t.Fatalf("options without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		added := addPasskey(t, owner, key, "Laptop").want(t, 201, "add").data()
		pk := added["passkey"].(map[string]any)
		if pk["name"] != "Laptop" || pk["passwordless"] != true || len(added["recovery_codes"].([]any)) != 8 {
			t.Fatalf("added %v", added)
		}
		me = owner.do("GET", "/api/me", nil).data()
		if me["second_factor"] != "passkey" || len(me["second_factor_methods"].([]any)) != 1 || me["recovery_codes_left"].(float64) != 8 {
			t.Fatalf("me after the passkey %v", me)
		}
		// The same authenticator cannot be added twice
		if a := addPasskey(t, owner, key, "Again"); a.status != 400 && a.status != 409 {
			t.Fatalf("second add of one authenticator: %d %s", a.status, a.raw)
		}
		s.deliver()
		if got := readMail(t, fake.Mails()[len(fake.Mails())-1]); got.subject != "A second factor was added to your account" {
			t.Fatalf("notice %q", got.subject)
		}

		// Without a username or password
		anon := secureClient(s, "198.51.100.40")
		if anon.do("GET", "/api/auth/state", nil).data()["passkey_sign_in"] != true {
			t.Fatal("the sign-in page does not offer passkeys")
		}
		in := passkeySignIn(t, anon, key, "").want(t, 200, "passkey sign-in").data()
		if in["user"].(map[string]any)["username"] != "olivia" {
			t.Fatalf("signed in as %v", in)
		}
		anon.do("GET", "/api/me", nil).want(t, 200, "me after the passkey sign-in")

		// A ceremony works once
		token, opts := ceremonyOf(t, secureClient(s, "198.51.100.41").do("POST", "/api/auth/passkey/options", map[string]any{}))
		assertion, _ := key.Get(opts)
		other := secureClient(s, "198.51.100.41")
		other.do("POST", "/api/auth/passkey", map[string]any{"ceremony": token, "credential": json.RawMessage(assertion)}).want(t, 200, "first use")
		assertion, _ = key.Get(opts)
		if a := other.do("POST", "/api/auth/passkey", map[string]any{"ceremony": token, "credential": json.RawMessage(assertion)}); a.code() != "passkey_not_accepted" {
			t.Fatalf("a ceremony used twice: %d %s", a.status, a.raw)
		}
		// An answer made for another site does not pass
		phish := passkeytest.New("https://pbx.example.evil")
		token, opts = ceremonyOf(t, other.do("POST", "/api/auth/passkey/options", map[string]any{}))
		sig, _ := key.Sign(optsChallenge(t, opts), "pbx.example", phish.Origin)
		if a := other.do("POST", "/api/auth/passkey", map[string]any{"ceremony": token, "credential": json.RawMessage(sig)}); a.code() != "passkey_not_accepted" {
			t.Fatalf("an answer for another origin: %d %s", a.status, a.raw)
		}

		// The password now needs a second step, which a passkey answers
		pw := secureClient(s, "198.51.100.42")
		step := pw.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}).want(t, 200, "password").data()
		if step["second_factor_required"] != true || step["methods"].([]any)[0] != "passkey" {
			t.Fatalf("password step %v", step)
		}
		passkeySignIn(t, pw, key, step["challenge"].(string)).want(t, 200, "second step with a passkey")
		pw.do("GET", "/api/me", nil).want(t, 200, "me after the second step")
		// Another authenticator's answer counts as a wrong code
		pw2 := secureClient(s, "198.51.100.43")
		step = pw2.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}).want(t, 200, "password").data()
		stranger := passkeytest.New(pbxOrigin)
		token, opts = ceremonyOf(t, pw2.do("POST", "/api/auth/passkey/options", map[string]any{"challenge": step["challenge"]}))
		if _, err := stranger.Get(opts); err == nil {
			sig, _ := stranger.Sign(optsChallenge(t, opts), "pbx.example", pbxOrigin)
			if a := pw2.do("POST", "/api/auth/passkey", map[string]any{"ceremony": token, "challenge": step["challenge"], "credential": json.RawMessage(sig)}); a.code() != "passkey_not_accepted" {
				t.Fatalf("another authenticator at the second step: %d %s", a.status, a.raw)
			}
		}

		// The admin switches the sign-in without a password off
		passkeyStepUp(t, owner, key)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"passkey_sign_in": false}).want(t, 200, "switch off")
		if a := secureClient(s, "198.51.100.44").do("POST", "/api/auth/passkey/options", map[string]any{}); a.code() != "passkey_sign_in_off" {
			t.Fatalf("options while switched off: %d %s", a.status, a.raw)
		}
	})
}

// optsChallenge reads the challenge out of request options.
func optsChallenge(t *testing.T, opts []byte) string {
	t.Helper()
	var o struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(opts, &o); err != nil {
		t.Fatal(err)
	}
	return o.PublicKey.Challenge
}

func TestStepUpTakesAPasskey(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		key := passkeytest.New(pbxOrigin)
		addPasskey(t, owner, key, "Phone").want(t, 201, "add")
		s.clock.Add(10 * 60e9)
		stepUp := func(k *passkeytest.Authenticator, password string) answer {
			token, opts := ceremonyOf(t, owner.do("POST", "/api/auth/step-up/passkey", map[string]any{}).want(t, 200, "step-up options"))
			cred, err := k.Get(opts)
			if err != nil {
				t.Fatal(err)
			}
			return owner.do("POST", "/api/auth/step-up", map[string]any{"password": password,
				"passkey": map[string]any{"ceremony": token, "credential": json.RawMessage(cred)}})
		}
		other := secureClient(s, "192.0.2.60")
		passkeySignIn(t, other, key, "").want(t, 200, "a second session")
		// A passkey that verified the person proves both
		stepUp(key, "").want(t, 200, "step-up with a passkey alone")
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"session_idle_seconds": 1800}).want(t, 200, "a change after the step-up")
		// One that did not still needs the password
		s.clock.Add(10 * 60e9)
		key.UV = false
		if a := stepUp(key, ""); a.code() != "step_up_failed" {
			t.Fatalf("a passkey without verification and no password: %d %s", a.status, a.raw)
		}
		stepUp(key, ownerPassword).want(t, 200, "password and passkey")
		// A ceremony of another session does not pass
		token, opts := ceremonyOf(t, owner.do("POST", "/api/auth/step-up/passkey", map[string]any{}))
		cred, _ := key.Get(opts)
		if a := other.do("POST", "/api/auth/step-up", map[string]any{"password": ownerPassword,
			"passkey": map[string]any{"ceremony": token, "credential": json.RawMessage(cred)}}); a.code() != "step_up_failed" {
			t.Fatalf("a ceremony of another session: %d %s", a.status, a.raw)
		}
	})
}

func TestTheMandatorySecondFactorCountsAPasskey(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		s.addUser(owner, "ben", "", "user")
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require")
		ben := secureClient(s, "192.0.2.70")
		in := ben.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "login").data()
		if in["must_enrol"] != true {
			t.Fatalf("login %v", in)
		}
		if a := ben.do("GET", "/api/tokens", nil); a.code() != "second_factor_enrolment_required" {
			t.Fatalf("before enrolling: %d %s", a.status, a.raw)
		}
		ben.stepUp("ben-password")
		key := passkeytest.New(pbxOrigin)
		addPasskey(t, ben, key, "Security key").want(t, 201, "enrol a passkey")
		ben.do("GET", "/api/tokens", nil).want(t, 200, "after enrolling")
		if ben.do("GET", "/api/auth/state", nil).data()["must_enrol"] != false {
			t.Fatal("still must enrol")
		}
		// The last factor stays while one is required
		list := ben.do("GET", "/api/me/passkeys", nil).want(t, 200, "list").items()
		id := list[0].(map[string]any)["id"].(string)
		if a := ben.do("DELETE", "/api/me/passkeys/"+id, nil); a.code() != "second_factor_required" {
			t.Fatalf("remove the last factor: %d %s", a.status, a.raw)
		}
		ben.do("PATCH", "/api/me/passkeys/"+id, map[string]any{"name": "Blue key"}).want(t, 200, "rename")
		if got := ben.do("GET", "/api/me/passkeys", nil).items()[0].(map[string]any)["name"]; got != "Blue key" {
			t.Fatalf("name %v", got)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": false}).want(t, 200, "no longer required")
		ben.do("DELETE", "/api/me/passkeys/"+id, nil).want(t, 200, "remove")
		me := ben.do("GET", "/api/me", nil).data()
		if me["second_factor"] != "" || me["recovery_codes_left"].(float64) != 0 {
			t.Fatalf("after the last passkey %v", me)
		}
	})
}

func TestAnAdminRemovesPasskeysWithTheSecondFactor(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		id := s.addUser(owner, "ben", "", "user")
		ben := secureClient(s, "192.0.2.80")
		ben.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "login")
		ben.stepUp("ben-password")
		addPasskey(t, ben, passkeytest.New(pbxOrigin), "Laptop").want(t, 201, "add")
		owner.stepUp(ownerPassword)
		got := owner.do("DELETE", "/api/users/"+id+"/second-factor", nil).want(t, 200, "admin removes").data()
		if got["second_factor"] != "" {
			t.Fatalf("user %v", got)
		}
		if n := len(ben.do("GET", "/api/me/passkeys", nil).items()); n != 0 {
			t.Fatalf("%d passkeys left", n)
		}
	})
}

func TestPasskeysNeedAHostNameAndHTTPS(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		// Plain HTTP on a host name that is not localhost
		if me := owner.do("GET", "/api/me", nil).data(); me["passkeys_available"] != false {
			t.Fatalf("me over http %v", me)
		}
		if a := owner.do("POST", "/api/me/passkeys/options", map[string]any{}); a.code() != "passkey_unavailable" {
			t.Fatalf("options over http: %d %s", a.status, a.raw)
		}
		// A public address binds passkeys to its host
		owner.https = true
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "public url")
		if a := owner.do("POST", "/api/me/passkeys/options", map[string]any{}); a.code() != "passkey_unavailable" {
			t.Fatalf("options at another host than the public address: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "ftp://pbx"}); a.code() != "public_url_invalid" {
			t.Fatalf("a bad public address: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.example/"}).want(t, 200, "public url")
		owner.do("POST", "/api/me/passkeys/options", map[string]any{}).want(t, 200, "options at the public address")
	})
}

// A sign-in without a password takes only a passkey whose authenticator
// verified the person, and only for an active account.
func TestPasskeySignInNeedsAVerifiedPersonAndAnActiveAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		id := s.addUser(owner, "ben", "", "user")
		ben := secureClient(s, "192.0.2.90")
		ben.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "login")
		ben.stepUp("ben-password")
		key := passkeytest.New(pbxOrigin)
		addPasskey(t, ben, key, "Laptop").want(t, 201, "add")
		// Touched, not verified: a security key without its PIN
		key.UV = false
		c := secureClient(s, "192.0.2.91")
		if a := passkeySignIn(t, c, key, ""); a.code() != "passkey_not_accepted" {
			t.Fatalf("a passkey without verification signs in alone: %d %s", a.status, a.raw)
		}
		c.do("GET", "/api/me", nil).want(t, 401, "no session after the refused passkey")
		key.UV = true
		owner.do("POST", "/api/users/"+id+"/disable", map[string]any{}).want(t, 200, "disable")
		c = secureClient(s, "192.0.2.92")
		if a := passkeySignIn(t, c, key, ""); a.status == 200 {
			t.Fatalf("a disabled account signs in with a passkey: %s", a.raw)
		}
		c.do("GET", "/api/me", nil).want(t, 401, "no session for a disabled account")
	})
}

// Setting up an authenticator app takes the step-up of the second factor the
// account has. A setup that began before the first passkey starts again.
func TestAFirstPasskeyEndsTheSetupOfAnAuthenticatorApp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		s.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		c := s.login("ben", "ben-password", "192.0.2.171")
		c.https = true
		waiting := c.do("POST", "/api/me/second-factor/totp", nil).want(t, 200, "begin the setup").data()["secret"].(string)
		other := s.login("ben", "ben-password", "192.0.2.172")
		other.https = true
		other.stepUp("ben-password")
		addPasskey(t, other, passkeytest.New(pbxOrigin), "Phone").want(t, 201, "passkey")
		confirm := func() answer {
			return c.do("POST", "/api/me/second-factor/totp/confirm", map[string]any{"code": totp(t, s, waiting, 0)})
		}
		if a := confirm(); a.status != 409 || a.code() != "totp_not_started" {
			t.Errorf("the setup from before the passkey: %d %s", a.status, a.raw)
		}
		if a := c.do("POST", "/api/me/second-factor/totp", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("a new setup without a step-up: %d %s", a.status, a.raw)
		}
	})
}
