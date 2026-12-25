package console

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// The metrics count every sign-in once, in the browser and in an app, and
// every refused one by its reason.
func TestSignInsAreCounted(t *testing.T) {
	mc := metrics.New(metrics.Settings{Auth: true, DB: true})
	s := newServerWith(t, storetest.Migrated(t), map[string]string{"NEOPBX_LOGIN_MAX_FAILURES": "2"}, func(o *Options) { o.Metrics = mc })
	counts := func() string {
		t.Helper()
		var out bytes.Buffer
		if err := mc.WritePrometheus(&out); err != nil {
			t.Fatal(err)
		}
		var got [4]string
		for line := range strings.Lines(out.String()) {
			name, value, _ := strings.Cut(strings.TrimSpace(line), " ")
			for i, want := range []string{`neopbx_auth_logins_total{result="success"}`, `neopbx_auth_logins_total{result="failure"}`,
				`neopbx_auth_logins_total{result="locked"}`, `neopbx_auth_2fa_failures_total`} {
				if name == want {
					got[i] = value
				}
			}
		}
		return fmt.Sprintf("%s signed in, %s failed, %s locked, %s codes", got[0], got[1], got[2], got[3])
	}
	want := func(what, want string) {
		t.Helper()
		if got := counts(); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	owner := s.setup()
	owner.https = true
	want("the setup", "1 signed in, 0 failed, 0 locked, 0 codes")
	secret, _ := enrol(t, s, owner)
	s.clock.Add(31 * time.Second)

	c := s.client("192.0.2.40")
	password := func(password string) answer {
		return c.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": password})
	}
	password("wrong").want(t, 401, "a wrong password")
	want("a wrong password", "1 signed in, 1 failed, 0 locked, 0 codes")
	step := password(ownerPassword).want(t, 200, "the password").data()["challenge"]
	want("the password alone", "1 signed in, 1 failed, 0 locked, 0 codes")
	c.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": step, "code": "000000"}).want(t, 401, "a wrong code")
	want("a wrong code", "1 signed in, 2 failed, 0 locked, 1 codes")
	c.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": step, "code": totp(t, s, secret, 0)}).want(t, 200, "the code")
	want("the code", "2 signed in, 2 failed, 0 locked, 1 codes")
	s.clock.Add(time.Second)
	password("wrong").want(t, 401, "a wrong password")
	password("wrong").want(t, 401, "a wrong password")
	password(ownerPassword).want(t, 429, "past the limit")
	want("past the limit", "2 signed in, 4 failed, 1 locked, 1 codes")

	s.clock.Add(31 * time.Second)
	app := newPhoneApp(s)
	step = app.password("olivia", ownerPassword).want(t, 200, "the password in the app").data()["challenge"]
	app.request("POST", "/api/app/sign-in/second-factor", "", "",
		map[string]any{"challenge": step, "code": totp(t, s, secret, 0), "install": appInstall}).want(t, 200, "the code in the app")
	want("the app", "3 signed in, 4 failed, 1 locked, 1 codes")
}
