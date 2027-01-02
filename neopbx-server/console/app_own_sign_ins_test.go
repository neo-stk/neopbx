package console

import (
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// The person's own phone app lists and ends their browser sessions and
// signs them out everywhere, after its step-up (#1026); it reaches no one
// else's sessions, and API tokens still may not (#763).
func TestThePhoneAppManagesTheOwnBrowserSessions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "mia", dept, "user")
		second := s.login("olivia", ownerPassword, "192.0.2.21")
		mia := s.login("mia", "mia-password", "192.0.2.22")
		miaApp := newPhoneApp(s)
		miaPair := passwordTokens(t, miaApp.password("mia", "mia-password"))

		app := newPhoneApp(s)
		p := passwordTokens(t, app.password("olivia", ownerPassword))
		other := newPhoneApp(s)
		otherPair := passwordTokens(t, other.password("olivia", ownerPassword))

		list := app.request("GET", "/api/me/sessions", p.AccessToken, "", nil).want(t, 200, "app lists browser sessions").items()
		if len(list) != 2 {
			t.Fatalf("the app sees %d browser sessions, want Olivia's 2: %v", len(list), list)
		}
		var secondID string
		for _, raw := range list {
			v := raw.(map[string]any)
			if v["current"] == true {
				t.Fatalf("a browser session is the app's current one: %v", v)
			}
			if v["ip"] == "192.0.2.21" {
				secondID = v["id"].(string)
			}
		}
		if secondID == "" {
			t.Fatalf("Olivia's second browser missing: %v", list)
		}

		app.request("POST", "/api/app/step-up", p.AccessToken, "", map[string]string{"password": ownerPassword}).want(t, 200, "app step-up")
		// Mia's browser session is not Olivia's to end, from her app or any other.
		miaSession := mia.do("GET", "/api/me/sessions", nil).want(t, 200, "mia's sessions").items()[0].(map[string]any)["id"].(string)
		if a := app.request("DELETE", "/api/me/sessions/"+miaSession, p.AccessToken, "", nil); a.status != 404 {
			t.Fatalf("Olivia's app ended Mia's browser session: %d %s", a.status, a.raw)
		}
		mia.do("GET", "/api/me", nil).want(t, 200, "mia still signed in")

		app.request("DELETE", "/api/me/sessions/"+secondID, p.AccessToken, "", nil).want(t, 200, "app ends a browser session")
		if a := second.do("GET", "/api/me", nil); a.status != 401 {
			t.Fatalf("the ended browser session still works: %d", a.status)
		}
		owner.do("GET", "/api/me", nil).want(t, 200, "the other browser stays")

		// API tokens stay outside the person's own sign-ins.
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.23")
		script.bearer = tok
		for _, r := range []struct{ method, path string }{
			{"GET", "/api/me/sessions"},
			{"DELETE", "/api/me/sessions/" + secondID},
			{"POST", "/api/auth/logout-everywhere"},
		} {
			if a := script.do(r.method, r.path, nil); a.status != 403 || a.code() != "token_not_allowed" {
				t.Fatalf("%s %s with an API token: %d %s", r.method, r.path, a.status, a.raw)
			}
		}

		// Signing out everywhere from the app ends Olivia's browsers, her
		// other app and the app itself; Mia keeps hers.
		ended := app.request("POST", "/api/auth/logout-everywhere", p.AccessToken, "", nil).want(t, 200, "app signs out everywhere").data()
		if ended["ended"] != float64(1) {
			t.Fatalf("ended %v, want Olivia's one browser left", ended)
		}
		if a := owner.do("GET", "/api/me", nil); a.status != 401 {
			t.Fatalf("Olivia's browser after signing out everywhere: %d", a.status)
		}
		if a := app.request("GET", "/api/me", p.AccessToken, "", nil); a.status != 401 {
			t.Fatalf("the app itself after signing out everywhere: %d", a.status)
		}
		if a := other.request("GET", "/api/me", otherPair.AccessToken, "", nil); a.status != 401 {
			t.Fatalf("Olivia's other app after signing out everywhere: %d", a.status)
		}
		mia.do("GET", "/api/me", nil).want(t, 200, "mia's browser")
		miaApp.request("GET", "/api/me", miaPair.AccessToken, "", nil).want(t, 200, "mia's app")
	})
}

// The own sign-in routes refuse an admin who signs in as the person, and an
// app access token sent without the install key that holds it (#763).
func TestOwnSignInRoutesRefuseSignInAsAndAStolenAppToken(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		dept := defaultDepartment(t, owner)
		miaID := s.addUser(owner, "mia", dept, "user")
		mia := s.login("mia", "mia-password", "192.0.2.22")
		app := newPhoneApp(s)
		p := passwordTokens(t, app.password("mia", "mia-password"))
		miaSession := mia.do("GET", "/api/me/sessions", nil).want(t, 200, "mia's sessions").items()[0].(map[string]any)["id"].(string)
		routes := []struct{ method, path string }{
			{"GET", "/api/me/sessions"},
			{"DELETE", "/api/me/sessions/" + miaSession},
			{"POST", "/api/auth/logout-everywhere"},
		}

		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": miaID, "reason": "Ticket 42"}).want(t, 200, "sign in as mia")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"
		for _, r := range routes {
			if a := owner.do(r.method, r.path, nil); a.status != 403 || a.code() != "not_while_impersonating" {
				t.Fatalf("%s %s while signed in as mia: %d %s", r.method, r.path, a.status, a.raw)
			}
		}

		thief := newPhoneApp(s)
		for _, r := range routes {
			if a := thief.request(r.method, r.path, p.AccessToken, "", nil); a.status != 401 || a.code() != "token_invalid" {
				t.Fatalf("%s %s with mia's app token and another key: %d %s", r.method, r.path, a.status, a.raw)
			}
		}
		mia.do("GET", "/api/me", nil).want(t, 200, "mia's browser stays signed in")
		app.request("GET", "/api/me/sessions", p.AccessToken, "", nil).want(t, 200, "mia's own app still lists")
	})
}

// From the phone app, ending a browser session, another install of the
// person or every sign-in needs the app's own step-up, so someone holding
// the unlocked phone cannot cut the person off before the person ends the
// install (#1026). The list stays readable, the app ends itself freely,
// and a browser session ends the others as before.
func TestThePhoneAppStepsUpBeforeItEndsOtherSignIns(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		sales := s.department(owner, "Sales")
		mia := s.addUser(owner, "mia", sales, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Mia Example", "account_id": mia, "department_id": sales}).
			want(t, 201, "mia's extension")
		browser := s.login("mia", "mia-password", "192.0.2.31")
		spare := s.login("mia", "mia-password", "192.0.2.32")
		app := newPhoneApp(s)
		p := passwordTokens(t, app.password("mia", "mia-password"))
		tablet := newPhoneApp(s)
		tp := passwordTokens(t, tablet.password("mia", "mia-password"))
		// The tablet's SIP login makes its device in Your devices: removing
		// that device ends the tablet's session too
		tablet.request("POST", "/api/app/sip-credentials", tp.AccessToken, "", map[string]any{}).want(t, 200, "the tablet's SIP login")
		tabletDevice := appDeviceOf(t, app.request("GET", "/api/me/devices", p.AccessToken, "", nil).want(t, 200, "own devices").items())
		throwaway := newPhoneApp(s)
		xp := passwordTokens(t, throwaway.password("mia", "mia-password"))
		appSessions := app.request("GET", "/api/me/app-sessions", p.AccessToken, "", nil).want(t, 200, "app sessions").items()
		var tabletID string
		for _, raw := range appSessions {
			v := raw.(map[string]any)
			if v["id"] != p.SessionID && v["id"] != xp.SessionID {
				tabletID = v["id"].(string)
			}
		}
		if tabletID == "" {
			t.Fatalf("the tablet's app session is missing: %v", appSessions)
		}

		list := app.request("GET", "/api/me/sessions", p.AccessToken, "", nil).want(t, 200, "the list needs no step-up").items()
		if len(list) != 2 {
			t.Fatalf("the app lists %d browser sessions, want 2", len(list))
		}
		var browserID string
		for _, raw := range list {
			if v := raw.(map[string]any); v["ip"] == "192.0.2.31" {
				browserID = v["id"].(string)
			}
		}
		refused := func(stage string) {
			t.Helper()
			for _, r := range []struct{ method, path string }{
				{"DELETE", "/api/me/sessions/" + browserID},
				{"DELETE", "/api/me/app-sessions/" + tabletID},
				{"POST", "/api/auth/logout-everywhere"},
				{"DELETE", "/api/me/devices/" + tabletDevice},
			} {
				if a := app.request(r.method, r.path, p.AccessToken, "", nil); a.status != 403 || a.code() != "step_up_required" {
					t.Errorf("%s: %s %s from the app: %d %s", stage, r.method, r.path, a.status, a.raw)
				}
			}
			browser.do("GET", "/api/me", nil).want(t, 200, stage+": the browser stays signed in")
			tablet.request("GET", "/api/me", tp.AccessToken, "", nil).want(t, 200, stage+": the tablet stays signed in")
		}
		refused("without a step-up")
		app.request("POST", "/api/app/step-up", p.AccessToken, "", map[string]string{"password": "wrong"}).want(t, 403, "wrong password")
		refused("after a wrong password")

		// An install ends itself without a step-up.
		throwaway.request("DELETE", "/api/me/app-sessions/"+xp.SessionID, xp.AccessToken, "", nil).want(t, 200, "the app ends itself")

		app.request("POST", "/api/app/step-up", p.AccessToken, "", map[string]string{"password": "mia-password"}).want(t, 200, "step-up")
		s.clock.Add(5*time.Minute + time.Second)
		refused("after the step-up ran out")

		app.request("POST", "/api/app/step-up", p.AccessToken, "", map[string]string{"password": "mia-password"}).want(t, 200, "step-up again")
		app.request("DELETE", "/api/me/sessions/"+browserID, p.AccessToken, "", nil).want(t, 200, "end the browser")
		if a := browser.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the ended browser: %d", a.status)
		}
		app.request("DELETE", "/api/me/app-sessions/"+tabletID, p.AccessToken, "", nil).want(t, 200, "end the tablet")
		if a := tablet.request("GET", "/api/me", tp.AccessToken, "", nil); a.status != 401 {
			t.Errorf("the ended tablet: %d", a.status)
		}

		// A browser session ends the others without a step-up, as before.
		app2 := newPhoneApp(s)
		p2 := passwordTokens(t, app2.password("mia", "mia-password"))
		own := spare.do("GET", "/api/me/app-sessions", nil).want(t, 200, "browser lists the apps").items()
		var app2ID string
		for _, raw := range own {
			if v := raw.(map[string]any); v["id"] != p.SessionID {
				app2ID = v["id"].(string)
			}
		}
		spare.do("DELETE", "/api/me/app-sessions/"+app2ID, nil).want(t, 200, "the browser ends an app")
		if a := app2.request("GET", "/api/me", p2.AccessToken, "", nil); a.status != 401 {
			t.Errorf("the app the browser ended: %d", a.status)
		}
		spare.do("POST", "/api/auth/logout-everywhere", nil).want(t, 200, "the browser signs out everywhere")
		if a := app.request("GET", "/api/me", p.AccessToken, "", nil); a.status != 401 {
			t.Errorf("the app after the browser signed out everywhere: %d", a.status)
		}
	})
}

// appDeviceOf is the id of the one app device in a list of devices.
func appDeviceOf(t *testing.T, items []any) string {
	t.Helper()
	for _, raw := range items {
		if v := raw.(map[string]any); v["kind"] == "app" {
			return v["id"].(string)
		}
	}
	t.Fatalf("no app device in %v", items)
	return ""
}

// Removing the device of another install ends that install, so from the
// phone app it needs the app's step-up through the admin's device route
// too; the app removes its own device without one (#1026).
func TestThePhoneAppStepsUpBeforeItRemovesAnotherInstallsDevice(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Olivia Example", "account_id": owner.do("GET", "/api/me", nil).data()["id"],
			"department_id": defaultDepartment(t, owner)}).want(t, 201, "the owner's extension")
		phone := newPhoneApp(s)
		pp := passwordTokens(t, phone.password("olivia", ownerPassword))
		tablet := newPhoneApp(s)
		tp := passwordTokens(t, tablet.password("olivia", ownerPassword))
		tablet.request("POST", "/api/app/sip-credentials", tp.AccessToken, "", map[string]any{}).want(t, 200, "the tablet's SIP login")
		tabletDevice := appDeviceOf(t, phone.request("GET", "/api/me/devices", pp.AccessToken, "", nil).want(t, 200, "own devices").items())

		if a := phone.request("DELETE", "/api/devices/"+tabletDevice, pp.AccessToken, "", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("the phone removes the tablet's device without a step-up: %d %s", a.status, a.raw)
		}
		tablet.request("GET", "/api/me", tp.AccessToken, "", nil).want(t, 200, "the tablet stays signed in")

		// Its own device needs none.
		phone.request("POST", "/api/app/sip-credentials", pp.AccessToken, "", map[string]any{}).want(t, 200, "the phone's SIP login")
		var phoneDevice string
		for _, raw := range phone.request("GET", "/api/me/devices", pp.AccessToken, "", nil).want(t, 200, "own devices").items() {
			if v := raw.(map[string]any); v["kind"] == "app" && v["id"] != tabletDevice {
				phoneDevice = v["id"].(string)
			}
		}
		phone.request("POST", "/api/app/step-up", pp.AccessToken, "", map[string]string{"password": ownerPassword}).want(t, 200, "step-up")
		phone.request("DELETE", "/api/devices/"+tabletDevice, pp.AccessToken, "", nil).want(t, 200, "the tablet's device after the step-up")
		if a := tablet.request("GET", "/api/me", tp.AccessToken, "", nil); a.status != 401 {
			t.Errorf("the tablet after its device was removed: %d", a.status)
		}
		s.clock.Add(5*time.Minute + time.Second)
		phone.request("DELETE", "/api/devices/"+phoneDevice, pp.AccessToken, "", nil).want(t, 200, "the phone removes its own device")
	})
}
