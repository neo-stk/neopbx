package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestAChangedMailTextGoesOutInItsLanguageOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		body := map[string]any{"lang": "de", "texts": map[string]any{"server.mail.welcome.subject": "Willkommen bei Fernhill"}}
		if a := owner.do("PUT", "/api/mail-templates/welcome", body); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("save without a step-up: %d %s", a.status, a.raw)
		}
		configureMail(t, owner, fake)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		list := owner.do("GET", "/api/mail-templates?lang=de", nil).want(t, 200, "list").data()
		items := list["items"].([]any)
		if items[0].(map[string]any)["name"] != "common" || list["total"].(float64) < 10 {
			t.Fatalf("templates %v", list)
		}
		// The list names a mail by a subject with sample values, never a {placeholder}
		for _, x := range items {
			if subject := x.(map[string]any)["subject"].(string); strings.ContainsAny(subject, "{}") {
				t.Errorf("subject with a placeholder: %q", subject)
			}
		}
		tpl := owner.do("GET", "/api/mail-templates/welcome?lang=de", nil).want(t, 200, "welcome").data()
		var lead map[string]any
		for _, x := range tpl["texts"].([]any) {
			if m := x.(map[string]any); m["key"] == "server.mail.welcome.lead" {
				lead = m
			}
		}
		if lead == nil || lead["text"] != "" || !strings.Contains(lead["default"].(string), "{username}") ||
			strings.Join(anyStrings(lead["variables"]), ",") != "username" {
			t.Fatalf("lead %v", lead)
		}
		// A variable the default does not have is refused
		bad := map[string]any{"lang": "de", "texts": map[string]any{"server.mail.welcome.lead": "Hallo {first_name}, dein Name ist {username}."}}
		if a := owner.do("PUT", "/api/mail-templates/welcome", bad); a.status != 400 || a.code() != "mail_template_variables" ||
			!strings.Contains(a.body["error"].(string), "{username}") {
			t.Fatalf("unknown variable: %d %s", a.status, a.raw)
		}
		if a := owner.do("PUT", "/api/mail-templates/welcome", map[string]any{"lang": "de", "texts": map[string]any{"server.mail.voicemail.subject": "x"}}); a.status != 400 || a.code() != "mail_template_key_invalid" {
			t.Fatalf("another template's key: %d %s", a.status, a.raw)
		}
		owner.do("GET", "/api/mail-templates/no_such_mail?lang=de", nil).want(t, 404, "unknown template")
		// The preview fills the variables with sample values
		prev := owner.do("POST", "/api/mail-templates/welcome/preview", map[string]any{"lang": "de",
			"texts": map[string]any{"server.mail.welcome.lead": "Dein Benutzername ist {username}."}}).want(t, 200, "preview").data()
		if !strings.Contains(prev["html"].(string), "Dein Benutzername ist mia.weber.") || prev["subject"] != "Dein Konto bei NeoPBX" {
			t.Fatalf("preview %v", prev["subject"])
		}
		body["texts"] = map[string]any{"server.mail.welcome.subject": "Willkommen bei Fernhill", "server.mail.welcome.lead": "Hallo, dein Benutzername ist {username}."}
		saved := owner.do("PUT", "/api/mail-templates/welcome", body).want(t, 200, "save").data()
		if saved["lang"] != "de" {
			t.Fatalf("saved %v", saved)
		}
		owner.do("POST", "/api/users", map[string]any{"username": "jonas", "email": "jonas@fernhill-it.example", "language": "de"}).want(t, 201, "add jonas")
		owner.do("POST", "/api/users", map[string]any{"username": "emma", "email": "emma@fernhill-it.example", "language": "en"}).want(t, 201, "add emma")
		s.deliver()
		mails := fake.Wait(t, 2, 5*time.Second)
		got := map[string]parsed{}
		for _, m := range mails {
			p := readMail(t, m)
			got[p.to] = p
		}
		if de := got["jonas@fernhill-it.example"]; de.subject != "Willkommen bei Fernhill" || !strings.Contains(de.text, "Hallo, dein Benutzername ist jonas.") {
			t.Fatalf("German welcome: %q\n%s", de.subject, de.text)
		}
		if en := got["emma@fernhill-it.example"]; en.subject != "Your NeoPBX account" {
			t.Fatalf("English welcome changed too: %q", en.subject)
		}
		// Back to the defaults
		owner.do("DELETE", "/api/mail-templates/welcome?lang=de", nil).want(t, 200, "reset")
		owner.do("POST", "/api/users", map[string]any{"username": "lena", "email": "lena@fernhill-it.example", "language": "de"}).want(t, 201, "add lena")
		s.deliver()
		for _, m := range fake.Wait(t, 3, 5*time.Second) {
			if p := readMail(t, m); p.to == "lena@fernhill-it.example" && p.subject != "Dein Konto bei NeoPBX" {
				t.Fatalf("after the reset: %q", p.subject)
			}
		}
		if auditCount(t, db, "mail_template.changed") != 1 || auditCount(t, db, "mail_template.reset") != 1 {
			t.Fatal("audit entries")
		}
	})
}

func anyStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}
