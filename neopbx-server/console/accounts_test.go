package console

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The first-run setup makes the owner once: of two requests at the same
// moment one wins, and once an account exists the route refuses.
func TestSetupRunsOnceEvenForTwoRequestsAtOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		if a := s.client("192.0.2.1").do("GET", "/api/auth/state", nil); a.data()["setup_needed"] != true {
			t.Fatalf("state before setup: %s", a.raw)
		}
		var wg sync.WaitGroup
		statuses := make([]int, 2)
		for i := range statuses {
			c := s.client(fmt.Sprintf("192.0.2.%d", 20+i))
			tok := c.token()
			wg.Add(1)
			go func() {
				defer wg.Done()
				statuses[i] = c.send("POST", "/api/setup", map[string]any{"username": fmt.Sprintf("owner%d", i), "password": "long-enough-1"}, tok).status
			}()
		}
		wg.Wait()
		created, refused := 0, 0
		for _, st := range statuses {
			switch st {
			case 201:
				created++
			case 409:
				refused++
			}
		}
		if created != 1 || refused != 1 {
			t.Fatalf("two setups at once: %v", statuses)
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM accounts`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("accounts after the race: %d %v", n, err)
		}
		late := s.client("192.0.2.30")
		if a := late.do("POST", "/api/setup", map[string]any{"username": "late", "password": "long-enough-1"}); a.status != 409 || a.code() != "setup_done" {
			t.Errorf("setup after the owner exists: %d %s", a.status, a.raw)
		}
		if a := late.do("GET", "/api/auth/state", nil); a.data()["setup_needed"] != false {
			t.Errorf("state after setup: %s", a.raw)
		}
	})
}

func TestSetupOffersOnlyAMissingConsoleAddress(t *testing.T) {
	for _, variant := range []struct {
		name    string
		env     map[string]string
		address string
		want    string
	}{
		{"first run", nil, "https://PBX.example/", "https://pbx.example"},
		{"cleared", nil, "", ""},
		{"configured", map[string]string{"NEOPBX_PUBLIC_URL": "https://console.example"}, "https://pbx.example", "https://console.example"},
		{"https host", map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_PUBLIC_HOST": "console.example"}, "https://pbx.example", "https://console.example"},
	} {
		t.Run(variant.name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServer(t, db, variant.env)
				owner := server.client("192.0.2.10")
				owner.https = true
				owner.headers["Host"] = "local.example"
				state := func() bool {
					return owner.do("GET", "/api/auth/state", nil).data()["setup_public_url"] == true
				}
				if state() != (variant.env == nil) {
					t.Error("wrong console address prompt on first run")
				}
				setup := func(address string) answer {
					return owner.do("POST", "/api/setup", map[string]string{"username": "owner", "password": ownerPassword, "public_url": address})
				}
				if variant.name == "first run" {
					for _, invalid := range []string{"ftp://pbx.example", "https://@pbx.example", "https://pbx.example/path", "https:///"} {
						if response := setup(invalid); response.status != 400 || response.code() != "public_url_invalid" {
							t.Error("setup did not explain an invalid console address")
						}
					}
				}
				if setup(variant.address).status != 201 {
					t.Fatal("setup refused the owner")
				}
				if state() || owner.do("GET", "/api/settings/accounts", nil).data()["public_url"] != variant.want {
					t.Error("wrong console address or prompt after setup")
				}
			})
		})
	}
}

func TestSetupChecksThePasswordOnTheServer(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		c := s.client("192.0.2.1")
		if a := c.do("POST", "/api/setup", map[string]any{"username": "olivia", "password": "short"}); a.status != 400 || a.code() != "password_too_short" {
			t.Errorf("short password: %d %s", a.status, a.raw)
		}
		owner := s.setup()
		me := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()
		if me["system_role"] != "owner" || me["username"] != "olivia" {
			t.Errorf("owner: %v", me)
		}
		if d := owner.do("GET", "/api/departments", nil).items(); len(d) != 1 || d[0].(map[string]any)["name"] != "Head office" {
			t.Errorf("default department: %v", d)
		}
	})
}

func TestSessionCookieAndSignOut(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		s.setup()
		c := s.client("192.0.2.2")
		c.https = true
		if a := c.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": "wrong-password"}); a.status != 401 || a.code() != "invalid_credentials" {
			t.Fatalf("wrong password: %d %s", a.status, a.raw)
		}
		c.do("POST", "/api/auth/login", map[string]any{"username": "OLIVIA", "password": ownerPassword}).want(t, 200, "login")
		ck := c.cookies["neopbx.sid"]
		if ck == nil || !ck.HttpOnly || !ck.Secure || ck.SameSite != 2 || ck.Path != "/" || len(ck.Value) != 64 {
			t.Fatalf("cookie over https: %+v", ck)
		}
		plain := s.login("olivia", ownerPassword, "192.0.2.3")
		if plain.cookies["neopbx.sid"].Secure {
			t.Error("the cookie over plain HTTP is Secure")
		}
		var stored int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM sessions WHERE token_hash = ?`, ck.Value).Scan(&stored)
		if stored != 0 {
			t.Error("the table holds the cookie's value")
		}
		c.do("GET", "/api/auth/verify", nil).want(t, 200, "verify")
		c.do("POST", "/api/auth/logout", nil).want(t, 200, "logout")
		if c.cookies["neopbx.sid"] != nil {
			t.Error("sign-out kept the cookie")
		}
		c.cookies["neopbx.sid"] = ck
		if a := c.do("GET", "/api/auth/verify", nil); a.status != 401 || a.code() != "session_signed_out" {
			t.Errorf("the old cookie after sign-out: %d %s", a.status, a.raw)
		}
	})
}

func TestIdleAbsoluteAndRememberedSessions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_SESSION_IDLE_SECONDS": "600", "NEOPBX_SESSION_MAX_SECONDS": "3600"})
		s.setup()
		short := s.login("olivia", ownerPassword, "192.0.2.4")
		long := s.client("192.0.2.5")
		long.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword, "remember": true}).want(t, 200, "remember")
		v := short.do("GET", "/api/auth/verify", nil).want(t, 200, "verify").data()
		if v["idle_timeout_ms"] != float64(600_000) || v["max_age_ms"] != float64(3_600_000) || v["absolute_expires_at"] == nil {
			t.Errorf("verify: %v", v)
		}
		// A background read does not count as activity
		short.headers["X-NeoPBX-Background"] = "1"
		s.clock.Add(5 * time.Minute)
		short.do("GET", "/api/auth/verify", nil).want(t, 200, "background read")
		s.clock.Add(6 * time.Minute)
		if a := short.do("GET", "/api/auth/verify", nil); a.status != 401 || a.code() != "session_idle" {
			t.Errorf("after 11 idle minutes: %d %s", a.status, a.raw)
		}
		long.do("GET", "/api/auth/verify", nil).want(t, 200, "a remembered session is not idle")

		// Socket upgrades and a write with the session's CSRF token after
		// the idle time refuse without losing why the session ended
		caller := s.login("olivia", ownerPassword, "192.0.2.7")
		callerToken := caller.token()
		s.clock.Add(11 * time.Minute)
		wsReq, _ := http.NewRequest("GET", "http://console.test/ws/sip", nil)
		wsReq.RemoteAddr = "192.0.2.7:12345"
		wsReq.AddCookie(caller.cookies["neopbx.sid"])
		if _, reason, ok := s.srv.Auth().SessionOfSocket(wsReq); ok || reason != "signed_out" {
			t.Errorf("idle SIP socket upgrade: ok=%v reason=%q", ok, reason)
		}
		if _, reason, ok := s.srv.Auth().OpenConsoleSocket(wsReq); ok || reason != "signed_out" {
			t.Errorf("idle event socket upgrade: ok=%v reason=%q", ok, reason)
		}
		if a := caller.send("POST", "/api/webcaller/credentials", map[string]any{}, callerToken); a.status != 401 || a.code() != "session_idle" {
			t.Errorf("write after idle socket refusal: %d %s", a.status, a.raw)
		}

		fresh := s.login("olivia", ownerPassword, "192.0.2.6")
		for range 7 {
			s.clock.Add(9 * time.Minute)
			if a := fresh.do("GET", "/api/me", nil); a.status != 200 {
				if a.code() != "session_expired" {
					t.Errorf("the end of an active session: %d %s", a.status, a.raw)
				}
				return
			}
		}
		t.Error("an active session outlived its absolute end")
	})
}

func TestActiveSessionSurvivesShortIdleSetting(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, map[string]string{"NEOPBX_SESSION_IDLE_SECONDS": "10"})
		owner := server.setup()
		for range 28 {
			server.clock.Add(5 * time.Second)
			owner.do("GET", "/api/auth/verify", nil).want(t, 200, "continuous activity")
		}
		server.clock.Add(time.Minute)
		if answer := owner.do("GET", "/api/auth/verify", nil); answer.status != 401 || answer.code() != "session_idle" {
			t.Error("an inactive session must end at one minute")
		}
	})
}

func TestSessionSettingsEnforcePositiveMinimums(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		owner.stepUp(ownerPassword)
		for field, minimum := range map[string]int{"session_idle_seconds": 60, "session_max_age_seconds": 3600} {
			for _, value := range []int{1, minimum - 1, 366*86400 + 1} {
				answer := owner.do("PATCH", "/api/settings/accounts", map[string]any{field: value})
				if answer.status != 400 || answer.code() != "setting_out_of_range" {
					t.Errorf("%s=%d returned %d, want setting_out_of_range", field, value, answer.status)
				}
			}
			for _, value := range []int{0, minimum, 366 * 86400} {
				owner.do("PATCH", "/api/settings/accounts", map[string]any{field: value}).want(t, 200, "valid session limit")
				if got := owner.do("GET", "/api/settings/accounts", nil).data()[field]; got != float64(value) {
					t.Errorf("%s does not show %d", field, value)
				}
			}
		}
		for key, value := range map[string]string{"session.idle_seconds": "59", "session.max_age_seconds": "3599"} {
			if err := db.SetConfig(t.Context(), key, value); err != nil {
				t.Fatal(err)
			}
		}
		server.srv.Auth().SettingsChanged()
		settings := owner.do("GET", "/api/settings/accounts", nil).want(t, 200, "older settings").data()
		if settings["session_idle_seconds"] != float64(60) || settings["session_max_age_seconds"] != float64(3600) {
			t.Error("older settings must show the effective minimums")
		}
	})
}

func TestTheOldestSessionEndsOverTheLimit(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_SESSIONS_PER_ACCOUNT": "2"})
		s.setup()
		first := s.login("olivia", ownerPassword, "192.0.2.7")
		s.clock.Add(time.Second)
		second := s.login("olivia", ownerPassword, "192.0.2.8")
		s.clock.Add(time.Second)
		third := s.login("olivia", ownerPassword, "192.0.2.9")
		if a := first.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the oldest session over the limit: %d", a.status)
		}
		second.do("GET", "/api/me", nil).want(t, 200, "second")
		list := third.do("GET", "/api/me/sessions", nil).want(t, 200, "sessions").items()
		if len(list) != 2 {
			t.Errorf("sessions: %d", len(list))
		}
		third.do("POST", "/api/auth/logout-everywhere", nil).want(t, 200, "everywhere")
		if a := second.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("sign-out everywhere left a session: %d", a.status)
		}
	})
}

// Issue #22: a CSRF token made for one session fails in another.
func TestTheCSRFTokenIsBoundToTheSession(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		other := s.login("olivia", ownerPassword, "192.0.2.11")
		ownToken := owner.token()
		otherToken := other.token()
		if ownToken == otherToken {
			t.Fatal("two sessions share a token")
		}
		body := map[string]any{"first_name": "Olivia"}
		if a := owner.send("PATCH", "/api/me", body, otherToken); a.status != 403 || a.code() != "csrf_invalid" {
			t.Errorf("another session's token: %d %s", a.status, a.raw)
		}
		// Planting the other session's whole cookie pair does not help either
		owner.cookies["neopbx_csrf"] = other.cookies["neopbx_csrf"]
		if a := owner.send("PATCH", "/api/me", body, otherToken); a.status != 403 {
			t.Errorf("another session's cookie and token: %d", a.status)
		}
		owner.do("PATCH", "/api/me", body).want(t, 200, "own token")
		// A pair from before the sign-in does not work after it
		anon := s.client("192.0.2.12")
		before := anon.token()
		anon.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}).want(t, 200, "login")
		if a := anon.send("PATCH", "/api/me", body, before); a.status != 403 {
			t.Errorf("the token from before sign-in: %d", a.status)
		}
	})
}

func TestLockoutPerAccountAndAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_LOGIN_MAX_FAILURES": "3", "NEOPBX_ADDRESS_MAX_FAILURES": "5", "NEOPBX_LOGIN_LOCKOUT_SECONDS": "900"})
		s.setup()
		bad := s.client("198.51.100.1")
		for i := range 3 {
			if a := bad.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": "guess"}); a.status != 401 {
				t.Fatalf("failure %d: %d", i, a.status)
			}
		}
		a := bad.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword})
		if a.status != 429 || a.code() != "account_locked" || a.header.Get("Retry-After") == "" {
			t.Fatalf("the right password while locked: %d %s", a.status, a.raw)
		}
		// The owner from another address is not locked out
		s.login("olivia", ownerPassword, "198.51.100.2")
		// The address limit blocks every account from that address
		scan := s.client("198.51.100.3")
		for i := range 5 {
			scan.do("POST", "/api/auth/login", map[string]any{"username": fmt.Sprintf("nobody%d", i), "password": "guess"})
		}
		if a := scan.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}); a.status != 429 || a.code() != "address_blocked" {
			t.Errorf("a blocked address: %d %s", a.status, a.raw)
		}
		// The lockout ends
		s.clock.Add(16 * time.Minute)
		s.login("olivia", ownerPassword, "198.51.100.1")
	})
}

// totp is a code of the secret for the server's clock.
func totp(t *testing.T, s *server, secret string, offset time.Duration) string {
	t.Helper()
	code, err := auth.TOTPCode(secret, s.clock.Now().Add(offset))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// enrol turns TOTP on for the client's account and returns the secret and
// the recovery codes.
func enrol(t *testing.T, s *server, c *client) (string, []string) {
	t.Helper()
	start := c.do("POST", "/api/me/second-factor/totp", nil).want(t, 200, "start TOTP").data()
	secret := start["secret"].(string)
	if !strings.HasPrefix(start["otpauth_uri"].(string), "otpauth://totp/NeoPBX:") {
		t.Errorf("uri %v", start["otpauth_uri"])
	}
	if a := c.do("POST", "/api/me/second-factor/totp/confirm", map[string]any{"code": "000000"}); a.status != 400 {
		t.Errorf("a wrong confirmation: %d", a.status)
	}
	done := c.do("POST", "/api/me/second-factor/totp/confirm", map[string]any{"code": totp(t, s, secret, 0)}).want(t, 200, "confirm").data()
	var codes []string
	for _, c := range done["recovery_codes"].([]any) {
		codes = append(codes, c.(string))
	}
	if len(codes) != 8 {
		t.Fatalf("recovery codes: %v", codes)
	}
	return secret, codes
}

func TestSecondFactorSignIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		secret, codes := enrol(t, s, owner)
		var stored string
		_ = db.QueryRow(context.Background(), `SELECT totp_secret || recovery_codes FROM accounts WHERE username = 'olivia'`).Scan(&stored)
		if strings.Contains(stored, secret) || strings.Contains(stored, codes[0]) {
			t.Fatal("the store holds the secret or a recovery code in the clear")
		}

		c := s.client("192.0.2.40")
		a := c.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}).want(t, 200, "password step")
		if a.data()["second_factor_required"] != true || c.cookies["neopbx.sid"] != nil {
			t.Fatalf("the password alone signed in: %s", a.raw)
		}
		challenge := a.data()["challenge"].(string)
		if a := c.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": challenge, "code": "123456"}); a.status != 401 || a.code() != "code_invalid" {
			t.Errorf("a wrong code: %d %s", a.status, a.raw)
		}
		s.clock.Add(31 * time.Second)
		code := totp(t, s, secret, 0)
		c.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": challenge, "code": code}).want(t, 200, "code")
		c.do("GET", "/api/me", nil).want(t, 200, "signed in")

		// The same code does not work twice
		again := s.client("192.0.2.41")
		ch := again.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}).data()["challenge"].(string)
		if a := again.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": ch, "code": code}); a.status != 401 {
			t.Errorf("a used code: %d", a.status)
		}
		// A recovery code works once
		again.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": ch, "code": strings.ToLower(codes[2])}).want(t, 200, "recovery code")
		third := s.client("192.0.2.42")
		ch = third.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}).data()["challenge"].(string)
		if a := third.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": ch, "code": codes[2]}); a.status != 401 {
			t.Errorf("a used recovery code: %d", a.status)
		}
		// A challenge takes five codes, then ends
		for range 4 {
			third.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": ch, "code": "000000"})
		}
		if a := third.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": ch, "code": totp(t, s, secret, 30*time.Second)}); a.status != 401 || a.code() != "challenge_ended" {
			t.Errorf("a challenge after five codes: %d %s", a.status, a.raw)
		}
	})
}

func TestMandatorySecondFactorAndStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		if a := owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a setting without step-up: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/auth/step-up", map[string]any{"password": "wrong"}); a.status != 403 || a.code() != "step_up_failed" {
			t.Errorf("a wrong step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require")
		s.clock.Add(6 * time.Minute)
		if a := owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}); a.status != 403 {
			t.Errorf("a step-up after six minutes: %d", a.status)
		}

		c := s.client("192.0.2.50")
		a := c.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}).want(t, 200, "login")
		if a.data()["must_enrol"] != true {
			t.Fatalf("no enrolment asked: %s", a.raw)
		}
		if a := c.do("GET", "/api/users", nil); a.status != 403 || a.code() != "second_factor_enrolment_required" {
			t.Errorf("a page before enrolment: %d %s", a.status, a.raw)
		}
		c.do("GET", "/api/console/bootstrap", nil).want(t, 200, "bootstrap before enrolment")
		// The sign-in page learns it, also after a reload in the middle of the set-up
		if a := c.do("GET", "/api/auth/state", nil); a.data()["must_enrol"] != true || a.data()["signed_in"] != true {
			t.Errorf("the state before enrolment: %s", a.raw)
		}
		if a := owner.do("GET", "/api/auth/state", nil); a.data()["must_enrol"] != false {
			t.Errorf("a session from before the switch must enrol: %s", a.raw)
		}
		secret, _ := enrol(t, s, c)
		c.do("GET", "/api/users", nil).want(t, 200, "after enrolment")
		if a := c.do("GET", "/api/auth/state", nil); a.data()["must_enrol"] != false {
			t.Errorf("the state after enrolment: %s", a.raw)
		}
		if a := c.do("POST", "/api/auth/step-up", map[string]any{"password": ownerPassword}); a.status != 403 {
			t.Errorf("step-up without the code: %d", a.status)
		}
		s.clock.Add(31 * time.Second)
		c.do("POST", "/api/auth/step-up", map[string]any{"password": ownerPassword, "code": totp(t, s, secret, 0)}).want(t, 200, "step-up with the code")
		if a := c.do("DELETE", "/api/me/second-factor", nil); a.status != 409 || a.code() != "second_factor_required" {
			t.Errorf("removing a required factor: %d %s", a.status, a.raw)
		}
	})
}

func TestDisablingEndsSessionsAndTokens(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		id := s.addUser(owner, "mia", dept, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.60")
		tok := mia.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.61")
		script.bearer = tok
		script.do("GET", "/api/users", nil).want(t, 200, "token works")

		owner.do("POST", "/api/users/"+id+"/disable", nil).want(t, 200, "disable")
		if a := mia.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the disabled account's session: %d", a.status)
		}
		if a := script.do("GET", "/api/users", nil); a.status != 401 || a.code() != "token_invalid" {
			t.Errorf("the disabled account's token: %d %s", a.status, a.raw)
		}
		if a := s.client("192.0.2.62").do("POST", "/api/auth/login", map[string]any{"username": "mia", "password": "mia-password"}); a.status != 403 || a.code() != "account_disabled" {
			t.Errorf("signing in disabled: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/users/"+id+"/enable", nil).want(t, 200, "enable")
		s.login("mia", "mia-password", "192.0.2.63")
		script.do("GET", "/api/users", nil).want(t, 200, "the token after enabling")
	})
}

func TestTheLastOwnerStays(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		// a system role changes after a step-up (P151c)
		owner.stepUp(ownerPassword)
		me := owner.do("GET", "/api/me", nil).data()["id"].(string)
		if a := owner.do("PUT", "/api/users/"+me+"/system-role", map[string]any{"role": ""}); a.status != 409 || a.code() != "last_owner" {
			t.Fatalf("the last owner drops the role: %d %s", a.status, a.raw)
		}
		second := s.addUser(owner, "otto", "", "user")
		owner.do("PUT", "/api/users/"+second+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "second owner")
		owner.do("PUT", "/api/users/"+me+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "now it may")
		otto := s.login("otto", "otto-password", "192.0.2.70")
		if a := otto.do("POST", "/api/users/"+second+"/disable", nil); a.status != 403 {
			t.Errorf("disabling oneself: %d", a.status)
		}
		admin := s.login("olivia", ownerPassword, "192.0.2.71")
		if a := admin.do("PUT", "/api/users/"+me+"/system-role", map[string]any{"role": "owner"}); a.status != 403 {
			t.Errorf("a system admin makes itself owner: %d %s", a.status, a.raw)
		}
		if a := admin.do("POST", "/api/users/"+second+"/disable", nil); a.status != 403 {
			t.Errorf("a system admin disables the owner: %d", a.status)
		}
	})
}

// A disabled account keeps its roles for the checks of who may manage it:
// a system admin cannot reach a disabled owner, a manager still reaches
// the disabled people of its own department and no one else's, and an
// account with a system role is not pulled into a department by a
// manager.
func TestDisabledAccountsKeepTheirRank(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		// a system role changes after a step-up (P151c)
		owner.stepUp(ownerPassword)
		dept := defaultDepartment(t, owner)
		d2 := s.department(owner, "Sales")
		d3 := s.department(owner, "Support")
		otto := s.addUser(owner, "otto", dept, "user")
		owner.do("PUT", "/api/users/"+otto+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "second owner")
		sam := s.addUser(owner, "sam", dept, "user")
		owner.do("PUT", "/api/users/"+sam+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		s.addUser(owner, "mia", d2, "manager")
		anna := s.addUser(owner, "anna", d2, "user")
		bert := s.addUser(owner, "bert", d3, "user")
		sven := s.addUser(owner, "sven", dept, "user")
		owner.do("DELETE", "/api/departments/"+dept+"/members/"+sven, nil).want(t, 200, "no department")
		owner.do("PUT", "/api/users/"+sven+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "second system admin")
		for _, id := range []string{otto, anna, bert} {
			owner.do("POST", "/api/users/"+id+"/disable", nil).want(t, 200, "disable")
		}

		admin := s.login("sam", "sam-password", "192.0.2.72")
		admin.stepUp("sam-password")
		for _, req := range []struct{ method, path string }{
			{"POST", "/api/users/" + otto + "/password-link"},
			{"POST", "/api/users/" + otto + "/enable"},
			{"DELETE", "/api/users/" + otto},
		} {
			if a := admin.do(req.method, req.path, nil); a.status != 403 {
				t.Errorf("a system admin, %s %s of a disabled owner: %d %s", req.method, req.path, a.status, a.raw)
			}
		}

		mia := s.login("mia", "mia-password", "192.0.2.73")
		mia.do("POST", "/api/users/"+anna+"/enable", nil).want(t, 200, "a manager enables its own person")
		if a := mia.do("PUT", "/api/departments/"+d2+"/members/"+bert, map[string]any{"role": "user"}); a.status != 404 {
			t.Errorf("a manager takes a disabled person of another department: %d %s", a.status, a.raw)
		}
		if a := mia.do("PUT", "/api/departments/"+d2+"/members/"+sven, map[string]any{"role": "user"}); a.status != 404 {
			t.Errorf("a manager takes a system admin into its department: %d %s", a.status, a.raw)
		}
	})
}

var tokenShape = regexp.MustCompile(`\bnpt_[a-km-z2-9]{12}_[A-Za-z0-9]{40}\b`)

func TestAPITokensFollowTheirCreator(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		mid := s.addUser(owner, "mia", dept, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.80")
		scoped := mia.do("POST", "/api/tokens", map[string]any{"name": "reader", "permissions": []string{"account.view"}}).want(t, 201, "scoped").data()
		tok := scoped["token"].(string)
		if !tokenShape.MatchString(tok) {
			t.Fatalf("token %q does not match the gitleaks rule", tok)
		}
		if a := mia.do("POST", "/api/tokens", map[string]any{"name": "x", "permissions": []string{"server.config"}}); a.status != 403 {
			t.Errorf("a token above the creator: %d", a.status)
		}
		c := s.client("192.0.2.81")
		c.bearer = tok
		a := c.do("GET", "/api/users", nil).want(t, 200, "scoped read")
		if a.header.Get("Set-Cookie") != "" {
			t.Errorf("a token got cookies: %q", a.header.Get("Set-Cookie"))
		}
		if a := c.do("POST", "/api/users", map[string]any{"username": "x", "role": "user"}); a.status != 403 {
			t.Errorf("a scoped token writes: %d", a.status)
		}
		if a := c.do("POST", "/api/tokens", map[string]any{"name": "more", "full": true}); a.status != 403 {
			t.Errorf("a token makes a token: %d", a.status)
		}
		if a := c.do("GET", "/api/auth/verify", nil); a.status != 403 || a.code() != "token_not_allowed" {
			t.Errorf("a token asks for its session: %d %s", a.status, a.raw)
		}
		ro := mia.do("POST", "/api/tokens", map[string]any{"name": "ro", "full": true, "read_only": true}).want(t, 201, "read-only").data()["token"].(string)
		roc := s.client("192.0.2.82")
		roc.bearer = ro
		if a := roc.do("PATCH", "/api/users/"+mid, map[string]any{"first_name": "x"}); a.status != 403 || a.code() != "token_read_only" {
			t.Errorf("a read-only token writes: %d %s", a.status, a.raw)
		}
		full := mia.do("POST", "/api/tokens", map[string]any{"name": "full", "full": true}).want(t, 201, "full").data()["token"].(string)
		fc := s.client("192.0.2.83")
		fc.bearer = full
		uid := s.addUser(owner, "ulf", dept, "user")
		fc.do("PATCH", "/api/users/"+uid, map[string]any{"first_name": "Ulf"}).want(t, 200, "a full token writes without CSRF")
		// The creator loses the role: every token loses it too
		owner.do("PUT", "/api/departments/"+dept+"/members/"+mid, map[string]any{"role": "user"}).want(t, 200, "demote")
		if a := fc.do("PATCH", "/api/users/"+uid, map[string]any{"first_name": "Ulf"}); a.status != 403 {
			t.Errorf("a full token after its creator lost the role: %d", a.status)
		}
		if a := c.do("GET", "/api/users", nil); a.status != 403 {
			t.Errorf("a scoped token after its creator lost the permission: %d", a.status)
		}
		// Revoked and expired tokens are refused
		id := scoped["item"].(map[string]any)["id"].(string)
		owner.do("DELETE", "/api/tokens/"+id, nil).want(t, 200, "revoke with token.manage")
		if a := c.do("GET", "/api/me", nil); a.status != 401 || a.code() != "token_invalid" {
			t.Errorf("a revoked token: %d", a.status)
		}
		end := s.clock.Now().Add(time.Hour).Format(time.RFC3339)
		short := owner.do("POST", "/api/tokens", map[string]any{"name": "short", "full": true, "expires_at": end}).want(t, 201, "expiring").data()["token"].(string)
		sc := s.client("192.0.2.84")
		sc.bearer = short
		sc.do("GET", "/api/me", nil).want(t, 200, "before the end")
		s.clock.Add(61 * time.Minute)
		if a := sc.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("an expired token: %d", a.status)
		}
		bogus := s.client("192.0.2.85")
		bogus.bearer = "npt_" + strings.Repeat("a", 12) + "_" + strings.Repeat("A", 40)
		if a := bogus.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("a made-up token: %d", a.status)
		}
	})
}

func TestSignInAsShowsTheBannerAndEnds(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		uid := s.addUser(owner, "ulf", dept, "user")
		body := map[string]any{"user_id": uid, "reason": "Ticket 42"}
		if a := owner.do("POST", "/api/impersonation/start", body); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("without step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", body).want(t, 200, "start")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"
		b := owner.do("GET", "/api/console/bootstrap", nil).want(t, 200, "bootstrap").data()
		if b["user"].(map[string]any)["username"] != "ulf" {
			t.Errorf("bootstrap user: %v", b["user"])
		}
		banner, _ := b["impersonation"].(map[string]any)
		if banner == nil || banner["admin_username"] != "olivia" || banner["reason"] != "Ticket 42" || banner["can_extend"] != true {
			t.Fatalf("banner: %v", b["impersonation"])
		}
		if a := owner.do("GET", "/api/users", nil); a.status != 403 {
			t.Errorf("signed in as a user, the admin keeps its rights: %d", a.status)
		}
		if a := owner.do("PUT", "/api/me/password", map[string]any{"current_password": "x", "new_password": "yyyyyyyyy"}); a.status != 403 || a.code() != "not_while_impersonating" {
			t.Errorf("a password change while signed in as: %d %s", a.status, a.raw)
		}
		if a := owner.do("GET", "/api/auth/verify", nil).want(t, 200, "the session guard while signed in as"); a.data()["idle_timeout_ms"] == nil {
			t.Errorf("verify while signed in as: %s", a.raw)
		}
		owner.do("POST", "/api/impersonation/extend", nil).want(t, 200, "extend")
		if a := owner.do("POST", "/api/impersonation/extend", nil); a.status != 409 {
			t.Errorf("a second extension: %d", a.status)
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		if a := owner.do("GET", "/api/console/bootstrap", nil); a.status != 409 || a.code() != "impersonation_ended" {
			t.Errorf("a request as the viewed account after the end: %d %s", a.status, a.raw)
		}
		delete(owner.headers, "X-NeoPBX-Viewing-As")
		owner.do("GET", "/api/users", nil).want(t, 200, "back as the owner")
		entries := owner.do("GET", "/api/audit-log?action=impersonation.", nil).want(t, 200, "audit").items()
		if len(entries) != 3 {
			t.Errorf("impersonation entries: %d", len(entries))
		}
	})
}

func TestTheAllowListLocksTheConsole(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		if a := owner.do("PATCH", "/api/settings/accounts", map[string]any{"console_allow_from": []string{"203.0.113.0/24"}}); a.status != 409 || a.code() != "allow_from_locks_you_out" {
			t.Fatalf("a list without the own address: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/settings/accounts", map[string]any{"console_allow_from": []string{"no address"}}); a.status != 400 {
			t.Errorf("a list that does not read: %d", a.status)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"console_allow_from": []string{"192.0.2.0/24"}}).want(t, 200, "list")
		outside := s.client("203.0.113.5")
		if a := outside.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}); a.status != 403 || a.code() != "address_not_allowed" {
			t.Errorf("sign-in from outside: %d %s", a.status, a.raw)
		}
		outside.do("GET", "/api/health", nil).want(t, 200, "health stays open")
		owner.do("GET", "/api/me", nil).want(t, 200, "inside")
	})
}

func TestPasswordLinksWorkOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		a := owner.do("POST", "/api/users", map[string]any{"username": "nora", "role": "user"}).want(t, 201, "create")
		link := a.data()["password_link"].(map[string]any)["url"].(string)
		_, token, ok := strings.Cut(link, "/set-password#")
		if !ok || len(token) != 64 {
			t.Fatalf("link %q", link)
		}
		anon := s.client("192.0.2.90")
		if p := anon.do("GET", "/api/auth/password-links/"+token, nil).want(t, 200, "peek").data(); p["username"] != "nora" {
			t.Errorf("peek %v", p)
		}
		if a := anon.do("POST", "/api/auth/password-links/"+token, map[string]any{"password": "short"}); a.status != 400 {
			t.Errorf("short: %d", a.status)
		}
		anon.do("POST", "/api/auth/password-links/"+token, map[string]any{"password": "nora-chose-this"}).want(t, 200, "use")
		if a := anon.do("POST", "/api/auth/password-links/"+token, map[string]any{"password": "again-and-again"}); a.status != 404 || a.code() != "link_invalid" {
			t.Errorf("a used link: %d", a.status)
		}
		s.login("nora", "nora-chose-this", "192.0.2.91")
		owner.stepUp(ownerPassword)
		second := owner.do("POST", "/api/users/"+a.data()["user"].(map[string]any)["id"].(string)+"/password-link", nil).want(t, 201, "new link").data()
		_, t2, _ := strings.Cut(second["url"].(string), "#")
		s.clock.Add(73 * time.Hour)
		if a := anon.do("GET", "/api/auth/password-links/"+t2, nil); a.status != 404 {
			t.Errorf("an expired link: %d", a.status)
		}
	})
}

func TestPasswordChangeEndsOtherSessions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		other := s.login("olivia", ownerPassword, "192.0.2.95")
		if a := owner.do("PUT", "/api/me/password", map[string]any{"current_password": "wrong", "new_password": "a-new-password"}); a.status != 403 || a.code() != "current_password_wrong" {
			t.Errorf("wrong current: %d %s", a.status, a.raw)
		}
		owner.do("PUT", "/api/me/password", map[string]any{"current_password": ownerPassword, "new_password": "a-new-password"}).want(t, 200, "change")
		owner.do("GET", "/api/me", nil).want(t, 200, "this session stays")
		if a := other.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the other session: %d", a.status)
		}
		s.login("olivia", "a-new-password", "192.0.2.96")
	})
}

// With NEOPBX_SETUP_CODE_FILE (the VM image) the setup asks for the code
// in the file: no code, a wrong one and a missing file keep it closed, the
// code as people type it (lower case, without the dash) opens it.
func TestSetupAsksForTheCodeOfTheFile(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		file := t.TempDir() + "/setup-code"
		s := newServer(t, db, map[string]string{"NEOPBX_SETUP_CODE_FILE": file})
		c := s.client("192.0.2.1")
		if a := c.do("GET", "/api/auth/state", nil); a.data()["setup_code_required"] != true {
			t.Fatalf("state: %s", a.raw)
		}
		owner := map[string]any{"username": "olivia", "password": "long-enough-1"}
		with := func(code string) map[string]any {
			m := map[string]any{"setup_code": code}
			for k, v := range owner {
				m[k] = v
			}
			return m
		}
		if a := c.do("POST", "/api/setup", with("K7QM-4XPD")); a.status != 403 || a.code() != "setup_code_wrong" {
			t.Errorf("setup while the file is missing: %d %s", a.status, a.raw)
		}
		if err := os.WriteFile(file, []byte("K7QM-4XPD\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if a := c.do("POST", "/api/setup", owner); a.status != 403 || a.code() != "setup_code_wrong" {
			t.Errorf("setup without a code: %d %s", a.status, a.raw)
		}
		if a := c.do("POST", "/api/setup", with("K7QM-4XPE")); a.status != 403 || a.code() != "setup_code_wrong" {
			t.Errorf("setup with a wrong code: %d %s", a.status, a.raw)
		}
		if a := c.do("POST", "/api/setup", with(" k7qm4xpd ")); a.status != 201 {
			t.Errorf("setup with the code: %d %s", a.status, a.raw)
		}
	})
}

// Without the setting the setup asks for no code.
func TestSetupAsksForNoCodeWithoutTheSetting(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		if a := s.client("192.0.2.1").do("GET", "/api/auth/state", nil); a.data()["setup_code_required"] != false {
			t.Fatalf("state: %s", a.raw)
		}
	})
}

// While the database cannot say whose session a request has, the answers are
// 503: a 401 makes the page leave for the sign-in page. The page's session,
// its CSRF token and "sign in as" go on afterwards.
func TestAPageOutlastsASessionThatCannotBeChecked(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		token := owner.token()
		body := map[string]any{"first_name": "Olivia"}
		for _, table := range []string{"sessions", "accounts"} {
			if _, err := db.Exec(t.Context(), `ALTER TABLE `+table+` RENAME TO away`); err != nil {
				t.Fatal(err)
			}
			asked := map[string]answer{
				"signed-in route":  owner.send("GET", "/api/me", nil, ""),
				"permission route": owner.send("GET", "/api/users", nil, ""),
				"write":            owner.send("PATCH", "/api/me", body, token),
			}
			owner.headers["X-NeoPBX-Viewing-As"] = "1"
			asked["signed in as"] = owner.send("GET", "/api/me", nil, "")
			delete(owner.headers, "X-NeoPBX-Viewing-As")
			if _, err := db.Exec(t.Context(), `ALTER TABLE away RENAME TO `+table); err != nil {
				t.Fatal(err)
			}
			for what, a := range asked {
				if a.status != 503 || a.code() != "internal" {
					t.Errorf("%s, %s cannot be read: %d %s", what, table, a.status, a.raw)
				}
			}
			owner.send("PATCH", "/api/me", body, token).want(t, 200, "the page's next write")
		}
	})
}
