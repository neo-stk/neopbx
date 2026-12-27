package securitymail_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
)

func bundle(t *testing.T) *i18n.Bundle {
	t.Helper()
	b := i18n.New(os.DirFS("../static/files/lang"))
	if err := b.Load(); err != nil {
		t.Fatal(err)
	}
	return b
}

// Every kind of mail renders in every language with each text found and
// each placeholder filled: a key built at run time that a file lacks
// would show up as the key itself.
func TestEveryMailRendersInEveryLanguage(t *testing.T) {
	b := bundle(t)
	s := &securitymail.Sender{I18n: b, Zone: time.UTC}
	notices := []securitymail.Notice{
		{Kind: securitymail.KindWelcome, Link: "https://pbx.fernhill-it.example/set-password#t", LinkExpires: time.Now()},
		{Kind: securitymail.KindPasswordLink, Link: "https://pbx.fernhill-it.example/set-password#t", LinkExpires: time.Now()},
		{Kind: securitymail.KindPasswordReset, Link: "https://pbx.fernhill-it.example/set-password#t", LinkExpires: time.Now()},
		{Kind: securitymail.KindNewSignIn, IP: "203.0.113.9", Browser: "Firefox, Windows", At: time.Now()},
		{Kind: securitymail.KindPasswordChanged, Method: securitymail.PasswordBySelf, At: time.Now()},
		{Kind: securitymail.KindPasswordChanged, Method: securitymail.PasswordByLink, At: time.Now()},
		{Kind: securitymail.KindFactorAdded, Method: securitymail.MethodTOTP, At: time.Now()},
		{Kind: securitymail.KindFactorAdded, Method: securitymail.MethodPasskey, Name: "Laptop", At: time.Now()},
		{Kind: securitymail.KindFactorRemoved, Method: securitymail.MethodTOTP, At: time.Now()},
		{Kind: securitymail.KindFactorRemoved, Method: securitymail.MethodPasskey, Name: "Laptop", At: time.Now()},
		{Kind: securitymail.KindFactorRemoved, Method: securitymail.MethodAdmin, At: time.Now()},
		{Kind: securitymail.KindFactorLocked, IP: "203.0.113.9", At: time.Now(), Until: time.Now().Add(time.Hour)},
		{Kind: securitymail.KindFactorLocked, IP: "203.0.113.9", At: time.Now(), Until: time.Now().Add(time.Hour), About: &securitymail.About{Username: "mia"}},
		{Kind: securitymail.KindTokenCreated, Name: "Wallboard", At: time.Now()},
		{Kind: securitymail.KindSettingsBySession, By: "clara", Method: "roles", At: time.Now()},
		{Kind: securitymail.KindTest, By: "clara"},
		{Kind: securitymail.KindEmailConfirm, To: "ben.schulz@fernhill-it.example", Address: "ben.schulz@fernhill-it.example",
			Link: "https://pbx.fernhill-it.example/confirm-email#t", LinkExpires: time.Now()},
		{Kind: securitymail.KindEmailChanged, Address: "ben.schulz@fernhill-it.example", At: time.Now()},
		{Kind: securitymail.KindIdentityLinked, Name: "Fernhill ID", At: time.Now()},
	}
	for _, l := range i18n.Languages {
		for _, n := range notices {
			n.Account = authn.Account{ID: 7, Username: "ben", FirstName: "Ben", LastName: "Schulz", Email: "ben@fernhill-it.example", Language: l.Code}
			n.BaseURL = "https://pbx.fernhill-it.example"
			m, err := s.Render(n)
			if err != nil {
				t.Fatal(err)
			}
			for _, part := range []string{m.Subject, m.Text} {
				if strings.Contains(part, "server.mail.") || strings.Contains(part, "{") {
					t.Errorf("%s %s/%s: a text is missing or not filled: %q", l.Code, n.Kind, n.Method, part)
				}
			}
			if m.Lang != l.Code {
				t.Errorf("%s: written in %s", l.Code, m.Lang)
			}
			if l.RTL != strings.Contains(m.HTML, `dir="rtl"`) {
				t.Errorf("%s: the direction of the HTML part is wrong", l.Code)
			}
		}
	}
}

func TestMailLanguageFallsBackToTheServersDefault(t *testing.T) {
	s := &securitymail.Sender{I18n: bundle(t), DefaultLanguage: func() string { return "de" }}
	if got := s.Language(authn.Account{}); got != "de" {
		t.Fatalf("no language: %s", got)
	}
	if got := s.Language(authn.Account{Language: "fr"}); got != "fr" {
		t.Fatalf("French account: %s", got)
	}
	if got := s.Language(authn.Account{Language: "xx"}); got != "de" {
		t.Fatalf("unknown language: %s", got)
	}
}

func TestBrowserNamesTheBrowserAndTheSystem(t *testing.T) {
	cases := map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36 Edg/142.0.0.0":              "Edge, Windows",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 15_1) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15":                         "Safari, macOS",
		"Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Mobile Safari/537.36":                               "Chrome, Android",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/142.0.0.0 Mobile/15E148 Safari/604.1": "Chrome, iOS",
		"Mozilla/5.0 (iPad; CPU OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) FxiOS/140.0 Mobile/15E148 Safari/605.1.15":           "Firefox, iOS",
		"curl/8.5.0": "",
	}
	for ua, want := range cases {
		if got := securitymail.BrowserName(ua); got != want {
			t.Errorf("%q: %q, want %q", ua, got, want)
		}
	}
}
