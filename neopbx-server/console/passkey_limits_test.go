package console

import (
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/routes/signin"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// The passkey routes count on the same limiters as the code routes of the
// same step, so an address gets the same number of tries whatever method
// it uses.
func TestPasskeyStepsCountOnTheLimitersOfTheirCodeRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_RATE_LIMIT_SECOND_FACTOR": "2"})
		s.setup()
		answer := map[string]any{"challenge": "a-challenge", "ceremony": "a-ceremony", "credential": map[string]any{}}

		// The second step of a password sign-in: two codes, then a passkey
		c := s.client("192.0.2.140")
		for i := range 2 {
			if a := c.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": "a-challenge", "code": "000000"}); a.status == 429 {
				t.Fatalf("code %d: 429", i+1)
			}
		}
		if a := c.do("POST", "/api/auth/passkey", answer); a.status != 429 {
			t.Errorf("a passkey as the third second step: %d %s", a.status, a.raw)
		}
		// and the other way round
		c = s.client("192.0.2.141")
		for i := range 2 {
			if a := c.do("POST", "/api/auth/passkey", answer); a.status == 429 {
				t.Fatalf("passkey %d: 429", i+1)
			}
		}
		if a := c.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": "a-challenge", "code": "000000"}); a.status != 429 {
			t.Errorf("a code after two passkey answers: %d %s", a.status, a.raw)
		}

		// Spaces before the challenge don't move a passkey answer to another
		// limiter: the limiter reads the whole body, as the route does
		c = s.client("192.0.2.144")
		padded := []byte(`{"ceremony":"a-ceremony","credential":{},` + strings.Repeat(" ", signin.MaxCredentialBytes+8192) + `"challenge":"a-challenge"}`)
		for i := range 2 {
			if a := c.do("POST", "/api/auth/login/second-factor", map[string]any{"challenge": "a-challenge", "code": "000000"}); a.status == 429 {
				t.Fatalf("code %d before the padded answer: 429", i+1)
			}
		}
		if a := c.do("POST", "/api/auth/passkey", padded); a.status != 429 {
			t.Errorf("a padded passkey answer as the third second step: %d %s", a.status, a.raw)
		}

		// A passkey sign-in without a username is a first step: it counts on
		// the sign-in limiter, not the second factor's
		c = s.client("192.0.2.142")
		for i := range 3 {
			if a := c.do("POST", "/api/auth/passkey", map[string]any{"ceremony": "a-ceremony", "credential": map[string]any{}}); a.status == 429 {
				t.Fatalf("passkey sign-in %d: 429", i+1)
			}
		}

		// A step-up: two passwords, then the passkey options
		owner := s.login("olivia", ownerPassword, "192.0.2.143")
		for i := range 2 {
			if a := owner.do("POST", "/api/auth/step-up", map[string]any{"password": "not-the-password"}); a.status == 429 {
				t.Fatalf("step-up %d: 429", i+1)
			}
		}
		if a := owner.do("POST", "/api/auth/step-up/passkey", map[string]any{}); a.status != 429 {
			t.Errorf("step-up passkey options after two step-ups: %d %s", a.status, a.raw)
		}
	})
}
