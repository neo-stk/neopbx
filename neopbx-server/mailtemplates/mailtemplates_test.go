package mailtemplates

import (
	"errors"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
)

func bundle(t *testing.T) *i18n.Bundle {
	t.Helper()
	files := fstest.MapFS{
		"en.json": {Data: []byte(`{"server":{"mail":{"greeting":"Hello {name},","footer_auto":"Sent automatically.",
			"welcome":{"subject":"Your account","lead":"Your username is {username}.","action":"Choose a password"}},"other":"x"}}`)},
		"de.json": {Data: []byte(`{"server":{"mail":{"greeting":"Hallo {name},","footer_auto":"Automatisch gesendet.",
			"welcome":{"subject":"Dein Konto","lead":"Dein Benutzername ist {username}.","action":"Passwort wählen"}},"other":"x"}}`)},
	}
	b := i18n.New(files)
	if err := b.Load(); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTemplatesGroupTheMailKeysWithCommonFirst(t *testing.T) {
	ts := Templates(bundle(t))
	if len(ts) != 2 || ts[0].Name != Common || ts[1].Name != "welcome" || len(ts[1].Keys) != 3 {
		t.Fatalf("templates %+v", ts)
	}
	if strings.Join(ts[0].Keys, ",") != "server.mail.footer_auto,server.mail.greeting" {
		t.Errorf("common %v", ts[0].Keys)
	}
}

func TestATextMayUseOnlyTheVariablesOfItsDefault(t *testing.T) {
	b := bundle(t)
	w, _ := Find(b, "welcome")
	if err := Check(b, w, "de", map[string]string{"server.mail.welcome.lead": "Hallo, {username}!"}); err != nil {
		t.Fatal(err)
	}
	var bad *ErrText
	if err := Check(b, w, "de", map[string]string{"server.mail.welcome.subject": "Konto von {username}"}); !errors.As(err, &bad) || bad.Reason != "variables" || len(bad.Allowed) != 0 {
		t.Fatalf("a variable the subject lacks: %v", err)
	}
	if err := Check(b, w, "de", map[string]string{"server.mail.greeting": "Hi"}); !errors.As(err, &bad) || bad.Reason != "unknown" {
		t.Fatalf("a key of another template: %v", err)
	}
	if err := Check(b, w, "de", map[string]string{"server.mail.welcome.lead": strings.Repeat("x", MaxText+1)}); !errors.As(err, &bad) || bad.Reason != "too_long" {
		t.Fatalf("too long: %v", err)
	}
	if err := Check(b, w, "xx", nil); !errors.Is(err, ErrLanguage) {
		t.Fatalf("unknown language: %v", err)
	}
}

func TestAnOverrideWinsOnlyInItsLanguage(t *testing.T) {
	b := bundle(t)
	b.SetOverrides("de", map[string]string{"server.mail.welcome.subject": "Willkommen"})
	if got := b.T("de", "server.mail.welcome.subject", nil); got != "Willkommen" {
		t.Errorf("de: %q", got)
	}
	if got := b.T("en", "server.mail.welcome.subject", nil); got != "Your account" {
		t.Errorf("en: %q", got)
	}
	if got := Default(b, "de", "server.mail.welcome.subject"); got != "Dein Konto" {
		t.Errorf("the default under an override: %q", got)
	}
	w, _ := Find(b, "welcome")
	p, err := Render(b, w, "de", map[string]string{"server.mail.welcome.lead": "Name: {username}"})
	if err != nil || p.Subject != "Willkommen" || !strings.Contains(p.Text, "Name: mia.weber") || !strings.Contains(p.Text, "Hallo Mia,") {
		t.Fatalf("preview %q %q %v", p.Subject, p.Text, err)
	}
}

// Every variable of every mail in the console's English file has a value
// in the preview, so an admin never sees a bare {name} there.
func TestEveryVariableOfTheMailsHasASample(t *testing.T) {
	b := i18n.New(os.DirFS("../console/static/files/lang"))
	if err := b.Load(); err != nil {
		t.Fatal(err)
	}
	for _, tmpl := range Templates(b) {
		for _, key := range tmpl.Keys {
			for _, v := range Variables(Default(b, "en", key)) {
				if _, ok := sample[v]; !ok {
					t.Errorf("%s: {%s} has no sample", key, v)
				}
			}
		}
	}
}

func TestASignInMailCarriesNoLinkOfItsOwn(t *testing.T) {
	links := []string{
		"Reset it at https://pbx.example.org/reset.", "Open HTTP://203.0.113.7/", "Go to www.example.org now.",
		"Write to help@example.org.", "Call tel:+493023125456.", "Open pbx-reset.example.org/start", "Open münchen.beispiel",
		"Open javascript:alert(1)", "Open //example.org", "Go to 203.0.113.7", "Open [2001:db8::1]", "Open data:text/html,x",
		"Open ftp://example.org", "Open mailto:help",
		"Open elsewhere\u200b.example", "Open elsewhere\u00ad.example", "Open elsewhere\uFF0Eexample", "Open elsewhere\u3002example",
		"Open elsewhere\uFF61example", "Open https\u200b://elsewhere",
	}
	for _, text := range links {
		if !HasLink(text) {
			t.Errorf("no link found in %q", text)
		}
	}
	plain := []string{
		"Choose a password: {url}", "Hello {name}, z.B. this, e.g. that, version 1.6.0.", "Sent at {time} from {address}.",
		"Dein Benutzername ist {username}.", "パスワードを選んでください。", "The link works once, until {time}.", "",
		"パスワードを選んでください。リンクは一度だけ使えます。", "请选择密码。链接只能使用一次。",
	}
	for _, text := range plain {
		if HasLink(text) {
			t.Errorf("link found in %q", text)
		}
	}
	b := bundle(t)
	welcome, _ := Find(b, "welcome")
	var bad *ErrText
	for _, key := range welcome.Keys {
		if err := Check(b, welcome, "en", map[string]string{key: "Choose a password at https://example.org."}); !errors.As(err, &bad) || bad.Reason != "link" {
			t.Errorf("%s with a link: %v", key, err)
		}
	}
	common, _ := Find(b, Common)
	if err := Check(b, common, "de", map[string]string{"server.mail.greeting": "Hallo {name}, siehe www.example.org"}); !errors.As(err, &bad) || bad.Reason != "link" {
		t.Errorf("shared text with a link: %v", err)
	}
	if err := Check(b, welcome, "en", map[string]string{"server.mail.welcome.lead": "Your username is {username}."}); err != nil {
		t.Errorf("plain text: %v", err)
	}
	if !SignIn(Common) || !SignIn("password_reset") || !SignIn("a_mail_added_later") || SignIn("voicemail") {
		t.Error("the sign-in mails are not those of P148a")
	}
}

func TestAMailOutsideSigningInMayCarryALink(t *testing.T) {
	b := i18n.New(fstest.MapFS{"en.json": {Data: []byte(`{"server":{"mail":{"voicemail":{"subject":"New voicemail","lead":"From {caller}."}}}}`)}})
	if err := b.Load(); err != nil {
		t.Fatal(err)
	}
	voicemail, _ := Find(b, "voicemail")
	if err := Check(b, voicemail, "en", map[string]string{"server.mail.voicemail.lead": "From {caller}. Our hours: https://example.org/hours"}); err != nil {
		t.Errorf("voicemail text with a link: %v", err)
	}
}

// The default texts of every language pass the rule, so no mail breaks
// it by itself.
func TestNoDefaultSignInTextHasALink(t *testing.T) {
	b := i18n.New(os.DirFS("../console/static/files/lang"))
	if err := b.Load(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range b.Loaded() {
		for _, tpl := range Templates(b) {
			if !SignIn(tpl.Name) {
				continue
			}
			for _, key := range tpl.Keys {
				n++
				if text := Default(b, l.Code, key); HasLink(text) {
					t.Errorf("%s %s: %q", l.Code, key, text)
				}
			}
		}
	}
	if n < 26*50 {
		t.Errorf("checked %d texts", n)
	}
}
