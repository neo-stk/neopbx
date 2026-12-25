package console

import (
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeoidc"
)

// providerPerson is somebody of a provider with every way into their account.
type providerPerson struct {
	t       *testing.T
	s       *server
	id      string
	session *client
	key     *passkeytest.Authenticator
	script  *client
	app     *phoneApp
	tokens  appsession.Pair
}

func newProviderPerson(t *testing.T, s *server, p *fakeoidc.Provider, pid string, who fakeoidc.Person) *providerPerson {
	t.Helper()
	x := &providerPerson{t: t, s: s, session: secureClient(s, "192.0.2.230"), key: passkeytest.New(pbxOrigin)}
	providerSignIn(t, x.session, p, pid, who)
	a := x.session.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
	p.Next(who)
	back := browse(t, a.header.Get("Location"))
	x.session.do("GET", back.Path+"?"+back.RawQuery, nil)
	addPasskey(t, x.session, x.key, "Phone").want(t, 201, "passkey")
	x.script = s.client("192.0.2.231")
	x.script.bearer = x.session.do("POST", "/api/tokens", map[string]any{"name": "Wallboard", "full": true}).want(t, 201, "token").data()["token"].(string)
	x.id = x.session.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
	app, tokens := appThroughProvider(t, s, p, pid, who, nil)
	x.app, x.tokens = app, phoneTokens(t, tokens.want(t, 200, "app sign-in").data())
	return x
}

// wants checks each way in.
func (x *providerPerson) wants(when string, in bool) {
	x.t.Helper()
	// An app renews its token by itself
	if a := x.app.refresh(x.tokens.RefreshToken); a.status == 200 {
		x.tokens = phoneTokens(x.t, a.data())
	}
	// Hours have passed, so the browser signs in with the passkey again
	browser := secureClient(x.s, "192.0.2.232")
	passkey := passkeySignIn(x.t, browser, x.key, "").status == 200
	for name, ok := range map[string]bool{
		"a session":   works(x.t, browser),
		"the token":   x.script.do("GET", "/api/me", nil).status == 200,
		"the app":     x.app.request("GET", "/api/me", x.tokens.AccessToken, "", nil).status == 200,
		"the passkey": passkey,
	} {
		if ok != in {
			x.t.Errorf("%s, %s works: %v", when, name, ok)
		}
	}
}

// signIns counts the browser sessions and app sign-ins the server keeps.
func (x *providerPerson) signIns() (n int) {
	x.t.Helper()
	if err := x.s.db.QueryRow(x.t.Context(), `SELECT (SELECT COUNT(*) FROM sessions WHERE account_id = ?) + (SELECT COUNT(*) FROM app_sessions WHERE account_id = ?)`,
		x.id, x.id).Scan(&n); err != nil {
		x.t.Fatal(err)
	}
	return n
}

// When the provider no longer takes a person, every way into the account stops
// until they sign in there again, without a sign-in age too (#2643). A provider
// that is down or answers with an error, and a plain logout, are no such word.
func TestAPersonTheProviderNoLongerHasIsStoppedEverywhere(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		pid := addProvider(t, owner, p, map[string]any{"default_role": "manager", "refresh_check_hours": 4})
		m := newProviderPerson(t, s, p, pid, mira)
		svc := identityService(t, s)
		next := func() { s.clock.Add(4*time.Hour + time.Minute) }

		next()
		p.RefreshDown(true)
		if _, err := svc.CheckPeople(t.Context()); err == nil {
			t.Fatal("a provider that is down is no error")
		}
		p.RefreshDown(false)
		m.wants("after a provider that was down", true)

		logoutAtProvider(t, s, pid, p.LogoutToken(mira.Subject, "", nil, ""), "192.0.2.90").want(t, 200, "logout")
		m.script.do("GET", "/api/me", nil).want(t, 200, "the token after a logout at the provider")
		passkeySignIn(t, secureClient(s, "192.0.2.233"), m.key, "").want(t, 200, "the passkey after a logout at the provider")

		m = newProviderPerson(t, s, p, pid, mira)
		p.EndRefresh(mira.Subject)
		next()
		if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 1 {
			t.Fatalf("%+v %v", got, err)
		}
		if n := m.signIns(); n != 0 {
			t.Errorf("%d sign-ins left after the refusal", n)
		}
		m.wants("after the refusal", false)
		if a := m.script.do("GET", "/api/me", nil); a.status != 401 || a.code() != "provider_sign_in_needed" {
			t.Errorf("the token: %d %s", a.status, a.raw)
		}
		s.clock.Add(24 * time.Hour)
		m.wants("a day later", false)
		var status string
		if err := db.QueryRow(t.Context(), `SELECT status FROM accounts WHERE id = ?`, m.id).Scan(&status); err != nil || status != "active" {
			t.Errorf("the account is %s, %v", status, err)
		}
		owner = s.login("olivia", ownerPassword, "192.0.2.91")
		owner.do("GET", "/api/me", nil).want(t, 200, "somebody else")

		providerSignIn(t, m.session, p, pid, mira)
		m.script.do("GET", "/api/me", nil).want(t, 200, "the token after a sign-in at the provider")
		passkeySignIn(t, secureClient(s, "192.0.2.234"), m.key, "").want(t, 200, "the passkey after a sign-in at the provider")
	})
}

// After an answer that was lost the server cannot ask about the person any
// more: they go on for 7 days, whatever they signed in with meanwhile, and a
// sign-in at the provider before that starts anew (#2659).
func TestASignInWithoutTheProvidersAnswerEndsAfterSevenDays(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		pid := addProvider(t, owner, p, map[string]any{"default_role": "manager", "refresh_check_hours": 4})
		m := newProviderPerson(t, s, p, pid, mira)
		svc := identityService(t, s)
		lose := func() {
			t.Helper()
			s.clock.Add(4*time.Hour + time.Minute)
			p.LoseRefreshAnswer()
			if _, err := svc.CheckPeople(t.Context()); err == nil {
				t.Fatal("the lost answer is no error")
			}
			if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 0 {
				t.Fatalf("the check after the lost answer: %+v %v", got, err)
			}
		}
		script := func(when string, want int) {
			t.Helper()
			if a := m.script.do("GET", "/api/me", nil); a.status != want {
				t.Errorf("the token %s: %d %s", when, a.status, a.raw)
			}
		}
		lose()
		s.clock.Add(7*24*time.Hour - time.Minute)
		script("a minute before the 7 days end", 200)
		late := secureClient(s, "192.0.2.235")
		passkeySignIn(t, late, m.key, "").want(t, 200, "the passkey a minute before")
		s.clock.Add(time.Minute)
		script("after 7 days", 401)
		if a := late.do("GET", "/api/me", nil); a.status != 401 || a.code() != "session_provider_sign_in" {
			t.Errorf("a session of a passkey after 7 days: %d %s", a.status, a.raw)
		}
		if a := passkeySignIn(t, secureClient(s, "192.0.2.236"), m.key, ""); a.code() != "provider_sign_in_needed" {
			t.Errorf("the passkey after 7 days: %d %s", a.status, a.raw)
		}
		// The job closes what is left, once
		if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 1 {
			t.Errorf("the job after 7 days: %+v %v", got, err)
		}
		if _, d := lastAudit(t, db, "auth.provider_logout"); d["reason"] != "provider_sign_in_due" {
			t.Errorf("audit: %v", d)
		}
		if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 0 {
			t.Errorf("the job again: %+v %v", got, err)
		}

		providerSignIn(t, m.session, p, pid, mira)
		script("after a sign-in at the provider", 200)
		lose()
		s.clock.Add(3 * 24 * time.Hour)
		providerSignIn(t, m.session, p, pid, mira)
		s.clock.Add(5 * 24 * time.Hour)
		script("8 days after the lost answer, 5 after a sign-in at the provider", 200)
	})
}

// A provider's word never locks the last owner out; once another owner can sign
// in, it counts for them too (#2643). Two owners the provider refuses both go on.
func TestTheProvidersWordNeverLocksTheLastOwnerOut(t *testing.T) {
	for _, days := range []int{0, 30} { // the sign-in age
		t.Run(fmt.Sprintf("%d days", days), func(t *testing.T) { theLastOwnerGoesOn(t, days) })
	}
}

func theLastOwnerGoesOn(t *testing.T, days int) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		pid := addProvider(t, owner, p, map[string]any{"default_role": "manager", "refresh_check_hours": 4, "fresh_sign_in_days": days})
		m := newProviderPerson(t, s, p, pid, mira)
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := db.Exec(t.Context(), q, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(`UPDATE accounts SET system_role = 'owner' WHERE id = ?`, m.id)
		exec(`UPDATE accounts SET status = 'disabled' WHERE username = 'olivia'`)
		svc := identityService(t, s)
		p.EndRefresh(mira.Subject)
		s.clock.Add(4*time.Hour + time.Minute)
		if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 0 || got.LastOwner != "mira.novak" {
			t.Fatalf("%+v %v", got, err)
		}
		if m.signIns() == 0 {
			t.Error("the last owner was signed out")
		}
		m.wants("the last owner after the refusal", true)
		if _, d := lastAudit(t, db, "auth.provider_logout"); d["reason"] != "refresh_refused" || d["last_owner"] != true {
			t.Errorf("audit: %v", d)
		}
		if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 0 {
			t.Errorf("the job again: %+v %v", got, err)
		}
		m.wants("the last owner after the job ran again", true)

		// Another owner whose provider refused them too is no way in
		exec(`INSERT INTO accounts (username, identity_source, identity_provider_id, external_id, system_role, provider_sign_in_due, created_at, updated_at)
			VALUES ('ben', 'oidc', ?, 'ben-sub', 'owner', ?, ?, ?)`, pid, store.TimeValue(s.clock.Now()), store.TimeValue(s.clock.Now()), store.TimeValue(s.clock.Now()))
		m.wants("with another owner who is refused as well", true)

		// One whose new sign-in is due only later can still sign in
		later := s.clock.Now().Add(24 * time.Hour)
		exec(`UPDATE accounts SET provider_sign_in_due = ? WHERE username = 'ben'`, store.TimeValue(later))
		m.script.do("GET", "/api/me", nil).want(t, 401, "with another owner who has a day left")
		exec(`UPDATE accounts SET provider_sign_in_due = ? WHERE username = 'ben'`, store.TimeValue(s.clock.Now()))
		m.script.do("GET", "/api/me", nil).want(t, 200, "after that day")

		exec(`UPDATE accounts SET status = 'active' WHERE username = 'olivia'`)
		m.wants("once another owner can sign in", false)
		if got, err := svc.CheckPeople(t.Context()); err != nil || len(got.SignedOut) != 1 {
			t.Errorf("the job with another owner: %+v %v", got, err)
		}
		// She is the last one who can sign in now, so she stays
		owner = s.login("olivia", ownerPassword, "192.0.2.92")
		owner.stepUp(ownerPassword)
		if a := owner.do("POST", "/api/users/"+owner.do("GET", "/api/me", nil).data()["id"].(string)+"/disable", nil); a.status == 200 {
			t.Errorf("the last owner who can sign in was disabled: %s", a.raw)
		}
	})
}
