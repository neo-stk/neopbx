package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

// A discovery document whose endpoints are not web addresses is refused:
// the console sends the browser to the sign-out endpoint, and a
// javascript: address there would run in the console's page.
func TestDiscoveryRefusesEndpointsThatAreNoWebAddresses(t *testing.T) {
	var doc map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(doc)
	}))
	defer srv.Close()
	good := func() map[string]string {
		return map[string]string{
			"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize", "token_endpoint": srv.URL + "/token",
			"jwks_uri": srv.URL + "/jwks", "userinfo_endpoint": srv.URL + "/userinfo", "end_session_endpoint": srv.URL + "/logout",
		}
	}
	doc = good()
	if _, err := Discover(context.Background(), srv.Client(), srv.URL); err != nil {
		t.Fatalf("a good document: %v", err)
	}
	for _, field := range []string{"end_session_endpoint", "authorization_endpoint", "userinfo_endpoint"} {
		for _, bad := range []string{"javascript:alert(document.domain)//", "data:text/html,x", "/relative/logout"} {
			doc = good()
			doc[field] = bad
			if _, err := Discover(context.Background(), srv.Client(), srv.URL); !errors.Is(err, ErrProvider) {
				t.Errorf("%s = %q: %v", field, bad, err)
			}
		}
	}
}

// max_age goes out in whole seconds, rounded up: no wish for a fresh
// sign-in ever reaches the provider as max_age=0, which authentik reads as
// "no limit".
func TestAuthURLSendsMaxAgeInWholeSecondsRoundedUp(t *testing.T) {
	c, err := New(context.Background(), Config{Issuer: "https://idp.example", ClientID: "neopbx",
		AuthorizationURL: "https://idp.example/authorize", TokenURL: "https://idp.example/token", JWKSURL: "https://idp.example/jwks"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		age  time.Duration
		want string
	}{{0, ""}, {time.Nanosecond, "1"}, {1500 * time.Millisecond, "2"}, {5 * time.Minute, "300"}} {
		u, _ := url.Parse(c.AuthURL(AuthRequest{RedirectURL: "https://pbx.example/cb", State: "s", Nonce: "n", MaxAge: tc.age, Prompt: "login"}))
		got, set := u.Query()["max_age"]
		if (tc.want == "") == set || (set && got[0] != tc.want) {
			t.Errorf("MaxAge %v: max_age %v", tc.age, got)
		}
	}
}

// With a MaxAge the token must name an auth_time inside it (and the
// leeway): without one the check fails with ErrNoAuthTime, with an older
// one with ErrNotSignedInAgain; both are an ErrToken.
func TestAStepUpTokenNeedsAFreshAuthTime(t *testing.T) {
	now := time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC)
	c := &Client{cfg: Config{ClientID: "neopbx"}, meta: Metadata{Issuer: "https://idp.example"}, now: func() time.Time { return now }}
	num := func(t time.Time) json.Number { return json.Number(strconv.FormatInt(t.Unix(), 10)) }
	claims := func(authTime any) map[string]any {
		m := map[string]any{"iss": "https://idp.example", "aud": "neopbx", "sub": "p1", "nonce": "n",
			"iat": num(now), "exp": num(now.Add(time.Minute))}
		if authTime != nil {
			m["auth_time"] = authTime
		}
		return m
	}
	maxAge := 5 * time.Minute
	if err := c.checkClaims(claims(num(now.Add(-4*time.Minute))), "n", maxAge); err != nil {
		t.Errorf("four minutes old: %v", err)
	}
	for name, tc := range map[string]struct {
		at   any
		want error
	}{
		"none":            {nil, ErrNoAuthTime},
		"a text":          {"recent", ErrNoAuthTime},
		"ten minutes old": {num(now.Add(-10 * time.Minute)), ErrNotSignedInAgain},
	} {
		err := c.checkClaims(claims(tc.at), "n", maxAge)
		if !errors.Is(err, tc.want) || !errors.Is(err, ErrToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if errors.Is(ErrNoAuthTime, ErrNotSignedInAgain) || errors.Is(ErrNotSignedInAgain, ErrNoAuthTime) {
		t.Error("the two refusals must be told apart")
	}
	if err := c.checkClaims(claims(nil), "n", 0); err != nil {
		t.Errorf("a sign-in without MaxAge needs no auth_time: %v", err)
	}
}

// A provider whose discovery says it takes the claims parameter is asked
// for auth_time as an essential claim on every sign-in; one that does not
// say so (Microsoft Entra ID) gets no claims parameter.
func TestAuthURLAsksForAuthTimeWhereTheClaimsParameterIsTaken(t *testing.T) {
	for _, supported := range []bool{false, true} {
		c := &Client{cfg: Config{ClientID: "neopbx"}, meta: Metadata{AuthorizationEndpoint: "https://idp.example/authorize",
			ClaimsParameterSupported: supported}}
		u, _ := url.Parse(c.AuthURL(AuthRequest{RedirectURL: "https://pbx.example/cb", State: "s", Nonce: "n"}))
		got := u.Query().Get("claims")
		switch {
		case supported && got != `{"id_token":{"auth_time":{"essential":true}}}`:
			t.Errorf("supported: claims %q", got)
		case !supported && u.Query().Has("claims"):
			t.Errorf("not supported: claims %q", got)
		}
	}
	var m Metadata
	if err := json.Unmarshal([]byte(`{"claims_parameter_supported":true}`), &m); err != nil || !m.ClaimsParameterSupported {
		t.Errorf("discovery: %v %v", m, err)
	}
}

func TestProviderKindByIssuer(t *testing.T) {
	for issuer, want := range map[string]string{
		"https://login.microsoftonline.com/0f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4a5b/v2.0": KindEntraID,
		"https://login.microsoftonline.us/0f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4a5b/v2.0":  KindEntraID,
		"https://sts.windows.net/0f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4a5b/":               KindEntraID,
		"https://login.chinacloudapi.cn/0f1e2d3c-4b5a-6978-8a9b-0c1d2e3f4a5b/v2.0":    KindEntraID,
		"https://id.fernhill.example/realms/fernhill":                                 KindKeycloak,
		"https://id.fernhill.example/application/o/neopbx/":                           KindAuthentik,
		"https://login.microsoftonline.com.fernhill.example/v2.0":                     "",
		"https://accounts.google.com":                                                 "",
		"not an address":                                                              "",
	} {
		if got := ProviderKind(issuer); got != want {
			t.Errorf("%s: %q, want %q", issuer, got, want)
		}
	}
}

// A number in the userinfo answer reads as in the ID token.
func TestANumberInTheUserinfoAnswerIsText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"sub":"p1","employee_number":4711}`))
	}))
	defer srv.Close()
	var info map[string]any
	if err := getJSON(context.Background(), srv.Client(), srv.URL, "at", &info); err != nil {
		t.Fatal(err)
	}
	if got := Text(info, "employee_number"); got != "4711" {
		t.Errorf("employee_number %q", got)
	}
}
