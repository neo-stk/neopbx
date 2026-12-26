package console

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeoidc"
)

// The step-up of an app session through the identity provider
// (docs/app-sign-in.md, "Step-up through the identity provider"), against
// the fake provider in each of its behaviours.

const appReturn = "org.neopbx.app:/sign-in"

// appProviderSession signs a phone app in through the provider as person.
func appProviderSession(t *testing.T, s *server, a *phoneApp, p *fakeoidc.Provider, id string, person fakeoidc.Person) appsession.Pair {
	t.Helper()
	verifier := strings.Repeat("v", 43)
	digest := sha256.Sum256([]byte(verifier))
	const state = "test-state-for-the-sign-in"
	start := a.request("POST", "/api/app/sign-in/provider/start", "", "", map[string]any{"provider_id": id, "return_url": appReturn,
		"state": state, "code_challenge": base64.RawURLEncoding.EncodeToString(digest[:]), "install": appInstall}).want(t, 200, "app sign-in start")
	u, _ := url.Parse(start.data()["browser_url"].(string))
	browser := secureClient(s, "192.0.2.140")
	next := browser.do("GET", u.RequestURI(), nil).want(t, 302, "to the provider")
	p.Next(person)
	callback := browse(t, next.header.Get("Location"))
	page := browser.do("GET", callback.RequestURI(), nil).want(t, 200, "confirmation page")
	params, _ := url.ParseQuery(strings.TrimPrefix(confirmProviderSignIn(t, browser, page, true), appReturn+"#"))
	return phoneTokens(t, a.request("POST", "/api/app/sign-in/provider/exchange", "", "", map[string]any{"return_url": appReturn,
		"state": state, "code": params.Get("code"), "code_verifier": verifier}).want(t, 200, "app sign-in exchange").data())
}

// appStepUpRun is one step-up through the provider as the app does it.
type appStepUpRun struct {
	verifier, state string
	authorize       url.Values
	// fragment is the app's return address's fragment
	fragment url.Values
}

// appProviderStepUp starts the app's step-up and runs the browser to the
// return address, as person at the provider.
func appProviderStepUp(t *testing.T, s *server, a *phoneApp, pair appsession.Pair, p *fakeoidc.Provider, person fakeoidc.Person) appStepUpRun {
	t.Helper()
	run := appStepUpRun{verifier: strings.Repeat("w", 43) + strings.ToLower(person.Username[:2]), state: "state-of-an-app-step-up-" + person.Username[:2]}
	digest := sha256.Sum256([]byte(run.verifier))
	start := a.request("POST", "/api/app/step-up/provider/start", pair.AccessToken, "", map[string]any{"return_url": appReturn,
		"state": run.state, "code_challenge": base64.RawURLEncoding.EncodeToString(digest[:])}).want(t, 200, "app step-up start")
	u, _ := url.Parse(start.data()["browser_url"].(string))
	if u.Path != "/api/app/step-up/provider/browser" {
		t.Fatalf("browser address %s", u)
	}
	browser := secureClient(s, "192.0.2.141")
	// A link preview's HEAD leaves the ticket for the browser
	browser.do("HEAD", u.RequestURI(), nil).want(t, 405, "HEAD on the browser address")
	next := browser.do("GET", u.RequestURI(), nil).want(t, 302, "to the provider")
	authorize, _ := url.Parse(next.header.Get("Location"))
	run.authorize = authorize.Query()
	p.Next(person)
	callback := browse(t, next.header.Get("Location"))
	back := browser.do("GET", callback.RequestURI(), nil)
	loc := back.header.Get("Location")
	if back.status != http.StatusFound || !strings.HasPrefix(loc, appReturn+"#") {
		t.Fatalf("the browser did not go back to the app: %d %s", back.status, loc)
	}
	run.fragment, _ = url.ParseQuery(strings.TrimPrefix(loc, appReturn+"#"))
	if run.fragment.Get("state") != run.state {
		t.Fatalf("state %q", run.fragment.Get("state"))
	}
	return run
}

func (run appStepUpRun) proof() map[string]any {
	return map[string]any{"provider": map[string]any{"code": run.fragment.Get("code"), "code_verifier": run.verifier,
		"state": run.state, "return_url": appReturn}}
}

func appStepUpAt(t *testing.T, db *store.DB, id string) string {
	t.Helper()
	var at *string
	if err := db.QueryRow(context.Background(), `SELECT CAST(step_up_at AS TEXT) FROM app_sessions WHERE id = ?`, id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	if at == nil {
		return ""
	}
	return *at
}

// A single sign-on account steps its app session up through the provider,
// again and again, with a provider that asks every time and with one that
// follows authentik's rules: the request asks for a sign-in no older than
// five minutes, and the code works once, for this app session only.
func TestAppStepUpThroughTheProvider(t *testing.T) {
	for _, b := range []fakeoidc.Behaviour{fakeoidc.AlwaysAgain, fakeoidc.LikeAuthentik} {
		t.Run("behaviour "+string(b), func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				s := newServer(t, db, nil)
				owner := s.setup()
				owner.https = true
				owner.stepUp(ownerPassword)
				p := idp(t, s)
				p.SetBehaviour(b)
				id := addProvider(t, owner, p, nil)
				a := newPhoneApp(s)
				pair := appProviderSession(t, s, a, p, id, mira)
				for i, wait := range []time.Duration{time.Minute, 10 * time.Minute, 20 * time.Minute} {
					s.clock.Add(wait)
					// The app refreshes its access token, as it does after a while
					pair = phoneTokens(t, a.refresh(pair.RefreshToken).want(t, 200, "refresh").data())
					before := p.SignIns()
					run := appProviderStepUp(t, s, a, pair, p, mira)
					if run.authorize.Get("prompt") != "login" || run.authorize.Get("max_age") != "300" {
						t.Errorf("step-up %d asked: %v", i+1, run.authorize)
					}
					if run.fragment.Get("error") != "" || run.fragment.Get("code") == "" {
						t.Fatalf("step-up %d: %v", i+1, run.fragment)
					}
					if wait > identity.StepUpMaxAge && p.SignIns() == before {
						t.Errorf("step-up %d: the provider let the person through on the old sign-in", i+1)
					}
					a.request("POST", "/api/app/step-up", pair.AccessToken, "", run.proof()).want(t, 200, "step-up")
					if appStepUpAt(t, db, pair.SessionID) == "" {
						t.Fatalf("step-up %d did not count", i+1)
					}
				}
			})
		})
	}
}

// The code works once, within a minute, with the verifier, state and
// return address of its start; then the session counts as stepped up.
func TestAppStepUpCodeIsBoundToItsStart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		a := newPhoneApp(s)
		pair := appProviderSession(t, s, a, p, id, mira)
		run := appProviderStepUp(t, s, a, pair, p, mira)
		bad := run.proof()
		bad["provider"].(map[string]any)["state"] = "state-of-another-step-up"
		a.request("POST", "/api/app/step-up", pair.AccessToken, "", bad).want(t, 403, "another state")
		// A failed hand-in spends the code
		a.request("POST", "/api/app/step-up", pair.AccessToken, "", run.proof()).want(t, 403, "spent code")

		run = appProviderStepUp(t, s, a, pair, p, mira)
		s.clock.Add(2 * time.Minute)
		a.request("POST", "/api/app/step-up", pair.AccessToken, "", run.proof()).want(t, 403, "expired code")
		if appStepUpAt(t, db, pair.SessionID) != "" {
			t.Fatal("stepped up without a good proof")
		}

		run = appProviderStepUp(t, s, a, pair, p, mira)
		until := a.request("POST", "/api/app/step-up", pair.AccessToken, "", run.proof()).want(t, 200, "step-up").data()["step_up_until"]
		if until == nil || appStepUpAt(t, db, pair.SessionID) == "" {
			t.Fatalf("not stepped up: %v", until)
		}
		a.request("POST", "/api/app/step-up", pair.AccessToken, "", run.proof()).want(t, 403, "the code works once")
	})
}

// The browser goes back to the app with why, in the console's words.
func TestAppStepUpThroughTheProviderSaysWhyItFailed(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		a := newPhoneApp(s)
		pair := appProviderSession(t, s, a, p, id, mira)

		// Someone else at the provider, even with an account here
		appProviderSession(t, s, newPhoneApp(s), p, id, ben)
		if run := appProviderStepUp(t, s, a, pair, p, ben); run.fragment.Get("error") != "other_person" || run.fragment.Get("code") != "" {
			t.Errorf("other person: %v", run.fragment)
		}
		// A provider that never asks again, past the window
		p.SetBehaviour(fakeoidc.NeverAgain)
		s.clock.Add(10 * time.Minute)
		pair = phoneTokens(t, a.refresh(pair.RefreshToken).want(t, 200, "refresh").data())
		if run := appProviderStepUp(t, s, a, pair, p, mira); run.fragment.Get("error") != "not_signed_in_again" {
			t.Errorf("never again: %v", run.fragment)
		}
		p.SetBehaviour(fakeoidc.AlwaysAgain)
		// The app session ended in between (signed out on the phone)
		ended := newPhoneApp(s)
		endedPair := appProviderSession(t, s, ended, p, id, mira)
		run := appStepUpRun{verifier: strings.Repeat("e", 43), state: "state-of-an-ended-session"}
		digest := sha256.Sum256([]byte(run.verifier))
		start := ended.request("POST", "/api/app/step-up/provider/start", endedPair.AccessToken, "", map[string]any{"return_url": appReturn,
			"state": run.state, "code_challenge": base64.RawURLEncoding.EncodeToString(digest[:])}).want(t, 200, "start")
		ended.request("DELETE", "/api/me/app-sessions/"+endedPair.SessionID, endedPair.AccessToken, "", nil).want(t, 200, "sign out")
		u, _ := url.Parse(start.data()["browser_url"].(string))
		browser := secureClient(s, "192.0.2.142")
		next := browser.do("GET", u.RequestURI(), nil).want(t, 302, "to the provider")
		p.Next(mira)
		callback := browse(t, next.header.Get("Location"))
		loc := browser.do("GET", callback.RequestURI(), nil).header.Get("Location")
		if !strings.HasPrefix(loc, appReturn+"#") || !strings.Contains(loc, "error=signed_out") {
			t.Errorf("signed out: %s", loc)
		}
		// A local account has no provider to confirm at
		local := newPhoneApp(s)
		lp := passwordTokens(t, local.password("olivia", ownerPassword))
		local.request("POST", "/api/app/step-up/provider/start", lp.AccessToken, "", map[string]any{"return_url": appReturn,
			"state": "state-of-a-local-account", "code_challenge": base64.RawURLEncoding.EncodeToString(digest[:])}).want(t, 409, "local account")
	})
}

// Neither another verifier nor another app session of the same account
// gets anything for a code.
func TestAppStepUpCodeIsThisAppSessions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, nil)
		a := newPhoneApp(s)
		pair := appProviderSession(t, s, a, p, id, mira)
		var run appStepUpRun

		run = appProviderStepUp(t, s, a, pair, p, mira)
		wrong := run.proof()
		wrong["provider"].(map[string]any)["code_verifier"] = strings.Repeat("z", 43)
		a.request("POST", "/api/app/step-up", pair.AccessToken, "", wrong).want(t, 403, "another verifier")

		// Another app session of the same account gets nothing for it
		run = appProviderStepUp(t, s, a, pair, p, mira)
		other := newPhoneApp(s)
		otherPair := appProviderSession(t, s, other, p, id, mira)
		other.request("POST", "/api/app/step-up", otherPair.AccessToken, "", run.proof()).want(t, 403, "another app session")
		if appStepUpAt(t, db, otherPair.SessionID) != "" {
			t.Fatal("another app session was stepped up")
		}
		if appStepUpAt(t, db, pair.SessionID) != "" {
			t.Fatal("stepped up without a good proof")
		}
	})
}
