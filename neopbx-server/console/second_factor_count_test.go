package console

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// codeFrom signs in to ben's account with the right password and a code,
// from an address of its own.
func codeFrom(t *testing.T, s *server, ip, code string) answer {
	t.Helper()
	c := secureClient(s, ip)
	step := c.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "the password from "+ip)
	return c.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": step.data()["challenge"], "code": code})
}

// tooManyCodes enters as many wrong codes as an account takes, each from
// another address and with the right password.
func tooManyCodes(t *testing.T, s *server, network string) {
	t.Helper()
	for i := range authn.CodeFailures {
		if a := codeFrom(t, s, fmt.Sprintf("%s.%d", network, i+1), "000000"); a.status != 401 || a.code() != "code_invalid" {
			t.Fatalf("wrong code %d: %d %s", i+1, a.status, a.raw)
		}
	}
}

func refusedForCodes(t *testing.T, a answer, what string) {
	t.Helper()
	if a.status != 429 || a.code() != "second_factor_locked" || a.header.Get("Retry-After") == "" || !strings.Contains(a.errText(), "recovery code") {
		t.Errorf("%s: %d %s", what, a.status, a.raw)
	}
}

// Wrong codes count per account over all addresses: past the limit its
// authenticator codes are refused for an hour everywhere, passkeys and
// recovery codes are not, and the person and the admins hear of it. Only a
// right code starts the count again.
func TestWrongCodesCountForTheAccountOverAllAddresses(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		owner.https = true
		configureMail(t, owner, fake)
		if _, err := db.Exec(context.Background(), `UPDATE accounts SET email = 'olivia@fernhill-it.example' WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		owner.do("POST", "/api/users", map[string]any{"username": "ben", "password": "ben-password", "email": "ben@fernhill-it.example", "send_mail": false}).
			want(t, 201, "add ben")
		ben := secureClient(s, "192.0.2.80")
		ben.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "ben signs in")
		ben.stepUp("ben-password")
		key := passkeytest.New(pbxOrigin)
		addPasskey(t, ben, key, "Phone").want(t, 201, "add a passkey")
		secret, codes := enrol(t, s, ben)
		next := func() string {
			s.clock.Add(31 * time.Second)
			return totp(t, s, secret, 0)
		}

		// Wrong passwords of strangers do not touch the codes
		for i := range 2 * authn.CodeFailures {
			secureClient(s, fmt.Sprintf("203.0.113.%d", i+1)).do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "guess"}).want(t, 401, "a guess")
		}
		codeFrom(t, s, "198.51.100.200", next()).want(t, 200, "a right code after strangers' wrong passwords")

		// A right code starts the count again, the right password does not
		for i := range authn.CodeFailures - 1 {
			codeFrom(t, s, fmt.Sprintf("198.18.0.%d", i+1), "000000").want(t, 401, "a wrong code")
		}
		codeFrom(t, s, "198.51.100.201", next()).want(t, 200, "a right code before the limit")
		tooManyCodes(t, s, "198.18.1")
		refusedForCodes(t, codeFrom(t, s, "198.51.100.202", next()), "a right code past the limit")

		// The app and a step-up ask the same count
		app := newPhoneApp(s)
		ch := app.password("ben", "ben-password").want(t, 200, "app password").data()["challenge"]
		refusedForCodes(t, app.request("POST", "/api/app/sign-in/second-factor", "", "", map[string]any{"challenge": ch, "code": next(), "install": appInstall}), "the app")
		refusedForCodes(t, ben.do("POST", "/api/auth/step-up", map[string]any{"password": "ben-password", "code": next()}), "a step-up")

		// A passkey gets in, alone and as the second step, and says nothing
		// about the codes; a password from a link does not either
		passkeySignIn(t, secureClient(s, "198.51.100.203"), key, "").want(t, 200, "a passkey")
		pw := secureClient(s, "198.51.100.204")
		step := pw.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "password").data()
		passkeySignIn(t, pw, key, step["challenge"].(string)).want(t, 200, "a passkey as the second step")
		refusedForCodes(t, codeFrom(t, s, "198.51.100.205", next()), "a right code after a passkey")
		id := ben.do("GET", "/api/me", nil).data()["id"].(string)
		owner.stepUp(ownerPassword)
		link := owner.do("POST", "/api/users/"+id+"/password-link", map[string]any{"send_mail": false}).want(t, 201, "link").data()
		_, token, _ := strings.Cut(link["url"].(string), "#")
		secureClient(s, "192.0.2.81").do("POST", "/api/auth/password-links/"+token, map[string]any{"password": "ben-password"}).want(t, 200, "use the link")
		refusedForCodes(t, codeFrom(t, s, "198.51.100.206", next()), "a right code after a password link")

		// A wrong recovery code is a wrong code, a right one gets in and
		// starts the count again
		if a := codeFrom(t, s, "198.51.100.207", "AAAAA-AAAAA"); a.status != 401 || a.code() != "code_invalid" {
			t.Errorf("a wrong recovery code: %d %s", a.status, a.raw)
		}
		codeFrom(t, s, "198.51.100.208", codes[0]).want(t, 200, "a recovery code")
		codeFrom(t, s, "198.51.100.209", next()).want(t, 200, "a right code after a recovery code")

		// The lock ends by itself
		tooManyCodes(t, s, "198.18.2")
		refusedForCodes(t, codeFrom(t, s, "198.51.100.210", next()), "locked again")
		s.clock.Add(authn.CodeLockout)
		codeFrom(t, s, "198.51.100.211", next()).want(t, 200, "a right code an hour later")

		s.deliver()
		told := map[string]int{}
		for _, message := range fake.Mails() {
			if m := readMail(t, message); m.subject == "Too many wrong codes for ben" {
				told[m.to]++
				if forBen := m.to == "ben@fernhill-it.example"; forBen != strings.Contains(m.text, "change your password now") {
					t.Errorf("the mail to %s:\n%s", m.to, m.text)
				}
			}
		}
		if len(told) != 2 || told["ben@fernhill-it.example"] != 2 || told["olivia@fernhill-it.example"] != 2 {
			t.Errorf("two locks were told of %v", told)
		}
		var audit int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'auth.sign_in_failed' AND target_id = ? AND details LIKE '%second_factor_locked%'`, id).Scan(&audit)
		if audit != 2 {
			t.Errorf("%d audit entries for two locks", audit)
		}
	})
}

// The right password does not start the count of failures of an address again
// while its code is still to come.
func TestTheRightPasswordAloneIsNoSuccessfulSignIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_LOGIN_MAX_FAILURES": "3"})
		owner := s.setup()
		s.addUser(owner, "ben", "", "user")
		ben := secureClient(s, "192.0.2.80")
		ben.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "ben signs in")
		secret, _ := enrol(t, s, ben)
		for range 3 {
			codeFrom(t, s, "198.51.100.1", "000000").want(t, 401, "a wrong code")
		}
		if a := secureClient(s, "198.51.100.1").do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}); a.status != 429 || a.code() != "account_locked" {
			t.Errorf("the password after three wrong codes: %d %s", a.status, a.raw)
		}
		s.clock.Add(31 * time.Second)
		codeFrom(t, s, "198.51.100.2", totp(t, s, secret, 0)).want(t, 200, "from another address")
	})
}

// A wrong code at a step-up counts as one at the sign-in does.
func TestAWrongCodeAtAStepUpCounts(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		s.addUser(owner, "ben", "", "user")
		ben := secureClient(s, "192.0.2.80")
		ben.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "ben signs in")
		secret, codes := enrol(t, s, ben)
		failures := func() (n int) {
			_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM sign_in_attempts WHERE username = 'ben' AND success = 0`).Scan(&n)
			return n
		}
		stepUp := func(ip, code string) answer {
			ben.ip = ip
			return ben.do("POST", "/api/auth/step-up", map[string]any{"password": "ben-password", "code": code})
		}
		if a := stepUp("198.18.3.1", ""); a.status != 403 || failures() != 0 {
			t.Errorf("no code at all: %d, %d failures", a.status, failures())
		}
		for i := range authn.CodeFailures {
			if a := stepUp(fmt.Sprintf("198.18.3.%d", i+1), "000000"); a.status != 403 || a.code() != "step_up_failed" || failures() != i+1 {
				t.Fatalf("wrong code %d: %d %s, %d failures", i+1, a.status, a.raw, failures())
			}
		}
		s.clock.Add(31 * time.Second)
		refusedForCodes(t, stepUp("198.18.3.100", totp(t, s, secret, 0)), "a right code past the limit")
		refusedForCodes(t, codeFrom(t, s, "198.18.3.101", totp(t, s, secret, 0)), "the sign-in")
		stepUp("198.18.3.102", codes[0]).want(t, 200, "a recovery code")
		s.clock.Add(31 * time.Second)
		stepUp("198.18.3.103", totp(t, s, secret, 0)).want(t, 200, "a right code after it")
	})
}

// Wrong codes end the setup of an authenticator app over all addresses, and
// lock nobody out: the next setup has a new secret.
func TestTheSetupOfAnAppEndsAfterTooManyWrongCodes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		start := func() string {
			return owner.do("POST", "/api/me/second-factor/totp", nil).want(t, 200, "start").data()["secret"].(string)
		}
		confirm := func(ip, code string) answer {
			owner.ip = ip
			return owner.do("POST", "/api/me/second-factor/totp/confirm", map[string]any{"code": code})
		}
		first := start()
		for i := range authn.CodeFailures - 1 {
			if a := confirm(fmt.Sprintf("198.18.4.%d", i+1), "000000"); a.status != 400 || a.code() != "code_invalid" {
				t.Fatalf("wrong code %d: %d %s", i+1, a.status, a.raw)
			}
		}
		if a := confirm("198.18.4.100", "000000"); a.status != 409 || a.code() != "totp_not_started" {
			t.Errorf("the last wrong code: %d %s", a.status, a.raw)
		}
		if a := confirm("198.18.4.101", totp(t, s, first, 0)); a.status != 409 || a.code() != "totp_not_started" {
			t.Errorf("a right code of the setup that ended: %d %s", a.status, a.raw)
		}
		second := start()
		confirm("198.18.4.102", "000000").want(t, 400, "a wrong code of the next setup")
		confirm("198.18.4.103", totp(t, s, second, 0)).want(t, 200, "a right code of the next setup")
	})
}
