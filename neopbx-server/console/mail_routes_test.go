package console

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	stdmail "net/mail"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/mailtest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

func init() { signin.ResetAnswerTime = 0 }

// mailServer is the console with its mail going to a fake mail server.
func mailServer(t *testing.T, db *store.DB) (*server, *mailtest.Server) {
	t.Helper()
	fake := mailtest.Start(t, mailtest.Options{User: "pbx", Password: "relay password"})
	s := newServerWith(t, db, nil, func(o *Options) { o.MailTransport = &mail.SMTP{RootCAs: fake.Roots, HelloName: "pbx.test"} })
	return s, fake
}

// configureMail saves mail settings that reach the fake server.
func configureMail(t *testing.T, owner *client, fake *mailtest.Server) {
	t.Helper()
	owner.stepUp(ownerPassword)
	owner.do("PUT", "/api/settings/mail", map[string]any{"host": fake.Host, "port": fake.Port, "security": "starttls",
		"username": "pbx", "password": "relay password", "from_address": "pbx@fernhill-it.example", "from_name": "Fernhill IT"}).
		want(t, 200, "save mail settings")
}

// deliver runs the mail queue once.
func (s *server) deliver() {
	s.t.Helper()
	if _, err := s.srv.Deps().Mail.RunOnce(context.Background()); err != nil {
		s.t.Fatal(err)
	}
}

// parsed is a mail the fake server got, read back.
type parsed struct {
	to, subject, lang, text, html string
}

func readMail(t *testing.T, m mailtest.Mail) parsed {
	t.Helper()
	msg, err := stdmail.ReadMessage(strings.NewReader(m.Data))
	if err != nil {
		t.Fatal(err)
	}
	subject, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	out := parsed{to: m.To[0], subject: subject, lang: msg.Header.Get("Content-Language")}
	_, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	var walk func(r *multipart.Reader)
	walk = func(r *multipart.Reader) {
		for {
			p, err := r.NextPart()
			if err != nil {
				return
			}
			ct, sub, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
			switch ct {
			case "multipart/related":
				walk(multipart.NewReader(p, sub["boundary"]))
			case "text/plain", "text/html":
				var body []byte
				if p.Header.Get("Content-Transfer-Encoding") == "" {
					// multipart.Reader decodes quoted-printable itself
					body, _ = io.ReadAll(p)
				} else {
					body, _ = io.ReadAll(quotedprintable.NewReader(p))
				}
				if ct == "text/plain" {
					out.text = string(body)
				} else {
					out.html = string(body)
				}
			}
		}
	}
	walk(multipart.NewReader(msg.Body, params["boundary"]))
	return out
}

var linkInMail = regexp.MustCompile(`https?://[^\s"<]+/set-password#[0-9a-f]{64}`)

func TestMailSettingsKeepThePasswordAndSendATestMail(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		got := owner.do("GET", "/api/settings/mail", nil).want(t, 200, "read").data()
		if got["configured"] != false || got["security"] != "starttls" || got["port"].(float64) != 587 {
			t.Fatalf("empty settings %v", got)
		}
		body := map[string]any{"host": fake.Host, "port": fake.Port, "security": "starttls", "username": "pbx", "password": "relay password",
			"from_address": "pbx@fernhill-it.example", "from_name": "Fernhill IT", "notices": map[string]any{"token_created": false}}
		if a := owner.do("PUT", "/api/settings/mail", body); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("save without step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		saved := owner.do("PUT", "/api/settings/mail", body).want(t, 200, "save")
		if strings.Contains(string(saved.raw), "relay password") {
			t.Fatal("the answer carries the password")
		}
		d := saved.data()
		if d["configured"] != true || d["password_set"] != true || d["notices"].(map[string]any)["token_created"] != false {
			t.Fatalf("saved %v", d)
		}
		// Leaving the password out keeps it
		delete(body, "password")
		owner.do("PUT", "/api/settings/mail", body).want(t, 200, "save again")
		if a := owner.do("PUT", "/api/settings/mail", map[string]any{"host": "smtp.example.com", "security": "none", "username": "pbx",
			"from_address": "pbx@fernhill-it.example"}); a.code() != "mail_login_needs_tls" {
			t.Fatalf("login without TLS: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/settings/mail/test", map[string]any{}); a.code() != "mail_to_invalid" {
			t.Fatalf("test mail without an address: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/settings/mail/test", map[string]any{"to": "it@fernhill-it.example"}).want(t, 200, "test mail")
		mails := fake.Mails()
		if len(mails) != 1 || mails[0].User != "pbx" || !mails[0].TLS {
			t.Fatalf("test mail %+v", mails)
		}
		m := readMail(t, mails[0])
		if m.to != "it@fernhill-it.example" || m.subject != "Test mail from NeoPBX" || !strings.Contains(m.text, "olivia sent this test mail") ||
			!strings.Contains(m.html, "cid:logo@neopbx") {
			t.Fatalf("test mail %+v", m)
		}
		fake.RejectRecipients("550 5.1.1 no such user here")
		a := owner.do("POST", "/api/settings/mail/test", map[string]any{"to": "nobody@fernhill-it.example"})
		if a.status != 502 || a.code() != "mail_test_failed" || !strings.Contains(a.body["error"].(string), "no such user here") {
			t.Fatalf("refused test mail: %d %s", a.status, a.raw)
		}
		// Trying the settings out has a limit of its own, which leaves the
		// password changes alone (#3045)
		for range 20 {
			if a = owner.do("POST", "/api/settings/mail/test", map[string]any{}); a.status == 429 {
				break
			}
		}
		if a.code() != "mail_test_rate_limited" {
			t.Errorf("one test mail too many: %d %s", a.status, a.raw)
		}
		if a := owner.do("PUT", "/api/me/password", map[string]any{}); a.status == 429 {
			t.Errorf("a password change after the test mails: %s", a.raw)
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'settings.mail_changed'`).Scan(&n); err != nil || n != 2 {
			t.Fatalf("audit entries %d %v", n, err)
		}
		user := s.addUser(owner, "ben", "", "user")
		_ = user
		if a := s.login("ben", "ben-password", "192.0.2.20").do("GET", "/api/settings/mail", nil); a.status != 403 {
			t.Fatalf("a user reads the mail settings: %d", a.status)
		}
	})
}

func TestLinkMailNeedsTheConsoleAddressBeforeCreatingAnything(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server, fake := mailServer(t, db)
		owner := server.setup()
		owner.https = true
		configureMail(t, owner, fake)
		refused := func(path string, body map[string]any) {
			t.Helper()
			answer := owner.do("POST", path, body)
			if answer.status != 409 || answer.code() != "public_url_required" {
				t.Errorf("%s: expected a console address refusal, got %d", path, answer.status)
			}
		}
		body := map[string]any{"username": "testperson", "email": "testperson@fernhill-it.example"}
		for _, path := range []string{"/api/users", "/api/people"} {
			refused(path, body)
		}
		body["username"] = "testother"
		body["send_mail"] = false
		created := owner.do("POST", "/api/users", body)
		if created.status != 201 {
			t.Fatal("could not create the same account without sending mail")
		}
		id := created.data()["user"].(map[string]any)["id"].(string)
		for _, action := range []string{"password-link", "app-invitations"} {
			refused("/api/users/"+id+"/"+action, map[string]any{"send_mail": true})
		}
		if len(invitationStates(t, owner, id)) != 0 {
			t.Error("refused mail created an app invitation")
		}
		_, original, _ := strings.Cut(created.data()["password_link"].(map[string]any)["url"].(string), "#")
		if server.client("192.0.2.11").do("GET", "/api/auth/password-links/"+original, nil).status != 200 {
			t.Error("refused mail replaced the previous password link")
		}
		var count int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM accounts WHERE username = ?`, "testperson").Scan(&count); err != nil || count != 0 {
			t.Error("refused welcome mail created an account")
		}
		server.deliver()
		if len(fake.Mails()) != 0 {
			t.Error("refused link mail was queued")
		}
	})
}

func TestWelcomeMailCarriesThePasswordLinkInTheAccountsLanguage(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		// Without mail settings the link is only answered
		a := owner.do("POST", "/api/users", map[string]any{"username": "lea", "email": "lea@fernhill-it.example"}).want(t, 201, "add lea")
		if a.data()["password_link"].(map[string]any)["mail_queued"] != false {
			t.Fatalf("queued without mail settings: %s", a.raw)
		}
		configureMail(t, owner, fake)
		// With mail and without a console address the welcome mail is
		// refused, not sent with a link to the address of the request
		owner.headers["Host"] = "local.example"
		jonas := map[string]any{"username": "jonas", "email": "jonas@fernhill-it.example", "language": "de"}
		if a := owner.do("POST", "/api/users", jonas); a.status != 409 || a.code() != "public_url_required" {
			t.Fatalf("welcome mail without a console address: %d %s", a.status, a.raw)
		}
		s.deliver()
		if n := len(fake.Mails()); n != 0 {
			t.Fatalf("%d mails without a console address", n)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "set console address")
		a = owner.do("POST", "/api/users", jonas).want(t, 201, "add jonas")
		link := a.data()["password_link"].(map[string]any)
		if link["mail_queued"] != true {
			t.Fatalf("not queued: %s", a.raw)
		}
		s.deliver()
		mails := fake.Mails()
		if len(mails) != 1 {
			t.Fatalf("mails %d", len(mails))
		}
		m := readMail(t, mails[0])
		if !strings.Contains(m.text, "https://pbx.fernhill-it.example/set-password#") || strings.Contains(m.text+m.html, "local.example") {
			t.Error("the welcome mail did not use the configured address")
		}
		if m.to != "jonas@fernhill-it.example" || m.subject != "Dein Konto bei NeoPBX" || m.lang != "de" {
			t.Fatalf("welcome mail %+v", m)
		}
		if got := linkInMail.FindString(m.text); got != link["url"] {
			t.Fatalf("link in the mail %q, answered %q", got, link["url"])
		}
		// An admin's new link goes out only when asked
		id := a.data()["user"].(map[string]any)["id"].(string)
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/users/"+id+"/password-link", nil).want(t, 201, "link without mail")
		l := owner.do("POST", "/api/users/"+id+"/password-link", map[string]any{"send_mail": true}).want(t, 201, "link by mail").data()
		s.deliver()
		mails = fake.Mails()
		if l["mail_queued"] != true || len(mails) != 2 {
			t.Fatalf("link by mail: %v, %d mails", l, len(mails))
		}
		if m := readMail(t, mails[1]); m.subject != "Wähle ein neues Passwort" || linkInMail.FindString(m.text) != l["url"] {
			t.Fatalf("link mail %+v", m)
		}
	})
}

func TestForgotPasswordAnswersTheSameForEveryone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		anon := s.client("198.51.100.7")
		if a := anon.do("POST", "/api/auth/password-reset", map[string]any{"login": "ben"}); a.status != 409 || a.code() != "mail_not_configured" {
			t.Fatalf("without mail: %d %s", a.status, a.raw)
		}
		if anon.do("GET", "/api/auth/state", nil).data()["password_reset"] != false {
			t.Fatal("the sign-in page offers a reset without mail")
		}
		configureMail(t, owner, fake)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "public url")
		if anon.do("GET", "/api/auth/state", nil).data()["password_reset"] != true {
			t.Fatal("the sign-in page does not offer a reset")
		}
		ben := s.addUser(owner, "ben", "", "user")
		owner.do("PATCH", "/api/users/"+ben, map[string]any{"email": "ben@fernhill-it.example"}).want(t, 200, "email")
		known := anon.do("POST", "/api/auth/password-reset", map[string]any{"login": "ben"})
		unknown := anon.do("POST", "/api/auth/password-reset", map[string]any{"login": "nobody"})
		byMail := anon.do("POST", "/api/auth/password-reset", map[string]any{"login": "nobody@fernhill-it.example"})
		for _, a := range []answer{known, unknown, byMail} {
			if a.status != known.status || string(a.raw) != string(known.raw) {
				t.Fatalf("answers differ: %d %s and %d %s", known.status, known.raw, a.status, a.raw)
			}
		}
		if known.status != 200 {
			t.Fatalf("reset %d %s", known.status, known.raw)
		}
		// A second request within the cooldown sends nothing more
		anon.do("POST", "/api/auth/password-reset", map[string]any{"login": "ben@fernhill-it.example"}).want(t, 200, "again")
		s.deliver()
		mails := fake.Mails()
		if len(mails) != 1 {
			t.Fatalf("mails %d, want 1", len(mails))
		}
		m := readMail(t, mails[0])
		link := linkInMail.FindString(m.text)
		if m.subject != "Reset your password" || link == "" {
			t.Fatalf("reset mail %+v", m)
		}
		token := link[strings.Index(link, "#")+1:]
		peek := anon.do("GET", "/api/auth/password-links/"+token, nil).want(t, 200, "peek").data()
		end, _ := time.Parse(time.RFC3339, peek["expires_at"].(string))
		if peek["username"] != "ben" || end.Sub(s.clock.Now()) != time.Hour {
			t.Fatalf("link %v", peek)
		}
		anon.do("POST", "/api/auth/password-links/"+token, map[string]any{"password": "a-new-password-1"}).want(t, 200, "use")
		s.login("ben", "a-new-password-1", "198.51.100.8")
		// The password was set by link, and ben had one: a notice goes out
		s.deliver()
		if mails := fake.Mails(); len(mails) != 2 || readMail(t, mails[1]).subject != "Your password was changed" {
			t.Fatalf("notice after the reset: %d mails", len(mails))
		}
		s.clock.Add(signin.ResetCooldown + time.Second)
		anon.do("POST", "/api/auth/password-reset", map[string]any{"login": "ben"}).want(t, 200, "after the cooldown")
		s.deliver()
		if n := len(fake.Mails()); n != 3 {
			t.Fatalf("mails after the cooldown %d, want 3", n)
		}
	})
}

func TestSecurityNoticesGoOutAndCanBeSwitchedOff(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		ben := s.addUser(owner, "ben", "", "manager")
		owner.do("PATCH", "/api/users/"+ben, map[string]any{"email": "ben@fernhill-it.example"}).want(t, 200, "email")
		subjects := func() []string {
			s.deliver()
			var out []string
			for _, m := range fake.Mails() {
				if m.To[0] == "ben@fernhill-it.example" {
					out = append(out, readMail(t, m).subject)
				}
			}
			return out
		}
		// The first sign-in ever is no news
		first := s.login("ben", "ben-password", "192.0.2.30")
		if got := subjects(); len(got) != 0 {
			t.Fatalf("mails after the first sign-in %v", got)
		}
		// The same browser again sends nothing, another browser does
		first.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "again")
		if got := subjects(); len(got) != 0 {
			t.Fatalf("mails after a sign-in from a known browser %v", got)
		}
		other := s.client("203.0.113.9")
		other.headers["Host"] = "local.example"
		other.headers["User-Agent"] = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0"
		other.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "other browser")
		got := subjects()
		if len(got) != 1 || got[0] != "New sign-in to your account" {
			t.Fatalf("after a new browser %v", got)
		}
		if m := readMail(t, fake.Mails()[len(fake.Mails())-1]); !strings.Contains(m.text, "203.0.113.9") || !strings.Contains(m.text, "Firefox, Windows") {
			t.Fatalf("sign-in notice %q", m.text)
		}
		other.do("PUT", "/api/me/password", map[string]any{"current_password": "ben-password", "new_password": "ben-password-2"}).want(t, 200, "password")
		other.do("POST", "/api/tokens", map[string]any{"name": "Wallboard", "full": true}).want(t, 201, "token")
		got = subjects()
		if len(got) != 3 || got[1] != "Your password was changed" || got[2] != "A new API token for your account" {
			t.Fatalf("notices %v", got)
		}
		for _, message := range fake.Mails() {
			notice := readMail(t, message)
			if strings.Contains(notice.text+notice.html, "local.example") || strings.Contains(notice.text, "Open NeoPBX") || strings.Contains(notice.text, "Sent by NeoPBX at") {
				t.Error("a notification had a console link or address without a configured address")
			}
		}
		owner.do("PUT", "/api/settings/mail", map[string]any{"host": fake.Host, "port": fake.Port, "security": "starttls", "username": "pbx",
			"from_address": "pbx@fernhill-it.example", "notices": map[string]any{"token_created": false, "password_changed": false}}).want(t, 200, "switch off")
		other.do("POST", "/api/tokens", map[string]any{"name": "Second", "full": true}).want(t, 201, "token")
		other.do("PUT", "/api/me/password", map[string]any{"current_password": "ben-password-2", "new_password": "ben-password-3"}).want(t, 200, "password")
		if got := subjects(); len(got) != 3 {
			t.Fatalf("switched-off notices went out: %v", got)
		}
	})
}

// A reset link goes only to the console address an admin set. The Host
// of the request is the asker's to choose: a link built from it would
// carry the token to a site of the asker's.
func TestForgotPasswordLinksOnlyToTheConsoleAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		ben := s.addUser(owner, "ben", "", "user")
		owner.do("PATCH", "/api/users/"+ben, map[string]any{"email": "ben@fernhill-it.example"}).want(t, 200, "email")
		anon := s.client("198.51.100.7")
		anon.headers["Host"] = "pbx.attacker.example"
		if anon.do("GET", "/api/auth/state", nil).data()["password_reset"] != false {
			t.Fatal("the sign-in page offers a reset without a console address")
		}
		if a := anon.do("POST", "/api/auth/password-reset", map[string]any{"login": "ben"}); a.status != 409 || a.code() != "password_reset_unavailable" {
			t.Fatalf("without a console address: %d %s", a.status, a.raw)
		}
		s.deliver()
		if n := len(fake.Mails()); n != 0 {
			t.Fatalf("%d mails without a console address", n)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "public url")
		if anon.do("GET", "/api/auth/state", nil).data()["password_reset"] != true {
			t.Fatal("the sign-in page does not offer a reset")
		}
		anon.do("POST", "/api/auth/password-reset", map[string]any{"login": "ben"}).want(t, 200, "reset")
		s.deliver()
		mails := fake.Mails()
		if len(mails) != 1 {
			t.Fatalf("mails %d, want 1", len(mails))
		}
		m := readMail(t, mails[0])
		if link := linkInMail.FindString(m.text); !strings.HasPrefix(link, "https://pbx.fernhill-it.example/set-password#") {
			t.Fatalf("reset link %q", link)
		}
		if strings.Contains(m.text+m.html, "attacker") {
			t.Fatal("the asker's host is in the mail")
		}
	})
}

// The stored password goes only to the server it was typed for: a save
// that moves the host, the port or the user name has to bring it again.
func TestMailSettingsKeepThePasswordOnlyForTheSameServer(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		body := func(host string, port int, user string) map[string]any {
			return map[string]any{"host": host, "port": port, "security": "starttls", "username": user,
				"from_address": "pbx@fernhill-it.example", "from_name": "Fernhill IT"}
		}
		for what, b := range map[string]map[string]any{
			"another host":      body("mail.attacker.example", fake.Port, "pbx"),
			"another port":      body(fake.Host, fake.Port+1, "pbx"),
			"another user name": body(fake.Host, fake.Port, "someone"),
		} {
			if a := owner.do("PUT", "/api/settings/mail", b); a.status != 400 || a.code() != "mail_password_required" {
				t.Fatalf("%s without the password: %d %s", what, a.status, a.raw)
			}
		}
		if got := owner.do("GET", "/api/settings/mail", nil).data(); got["host"] != fake.Host || got["password_set"] != true {
			t.Fatalf("settings after the refusals %v", got)
		}
		owner.do("PUT", "/api/settings/mail", body(fake.Host, fake.Port, "pbx")).want(t, 200, "the same server keeps the password")
		b := body("mail.fernhill-it.example", 0, "pbx")
		b["password"] = "another password"
		owner.do("PUT", "/api/settings/mail", b).want(t, 200, "another server with its password")
		owner.do("PUT", "/api/settings/mail", body("", 0, "")).want(t, 200, "mail off")
	})
}

// Changing the server's default language in Settings > General takes effect
// at once for security mails and attack-protection notices to accounts that
// have no language of their own.
func TestMailsFollowChangedDefaultLanguage(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.example.org"}).want(t, 200, "public url")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@example.org', language = '' WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		owner.do("PATCH", "/api/settings/general", map[string]any{"default_language": "de"}).want(t, 200, "default language")
		owner.do("POST", "/api/users", map[string]any{"username": "jonas", "email": "jonas@example.org", "first_name": "Jonas"}).want(t, 201, "welcome")
		owner.do("PATCH", "/api/security/settings", map[string]any{"notify_mail": true}).want(t, 200, "security notices")
		for range 50 {
			if s.srv.security.Failed(t.Context(), security.Attempt{Kind: security.SourceSIPPassword, Address: "198.51.100.55", Username: "201"}) {
				break
			}
		}
		if err := s.srv.security.SendNotices(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.deliver()
		byTo := map[string]parsed{}
		for _, raw := range fake.Mails() {
			m := readMail(t, raw)
			byTo[m.to] = m
		}
		for _, addr := range []string{"jonas@example.org", "olivia@example.org"} {
			m, ok := byTo[addr]
			if !ok {
				t.Fatalf("no mail to %s (got %v)", addr, byTo)
			}
			if m.lang != "de" {
				t.Errorf("mail to %s went out in %q, want de (subject %q)", addr, m.lang, m.subject)
			}
		}
	})
}

// Setting or changing the console address in Sign-in settings takes effect at
// once, without a restart, for SMS webhook URLs, site pairing commands, live
// chat embed links and server alert mails.
func TestSavedPublicURLAppliesWithoutRestart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@example.org' WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.example.org"}).want(t, 200, "public url")

		sms := owner.do("GET", "/api/chat/sms", nil).want(t, 200, "sms").data()
		if u, _ := sms["webhook_url"].(string); !strings.HasPrefix(u, "https://pbx.example.org/") {
			t.Errorf("sms webhook_url = %q, want prefix https://pbx.example.org/", u)
		}
		siteID := owner.do("POST", "/api/sites", map[string]any{"name": "Branch"}).want(t, 201, "site").data()["id"].(string)
		code := owner.do("POST", "/api/sites/"+siteID+"/code", nil).want(t, 200, "site code").data()
		if srv, _ := code["server"].(string); srv != "https://pbx.example.org" {
			t.Errorf("site code server = %q, want https://pbx.example.org", srv)
		}
		dept := defaultDepartment(t, owner)
		widgetID := owner.do("POST", "/api/live-chat/widgets", map[string]any{
			"name": "Website", "department_id": dept, "allowed_origins": []string{"https://shop.example.org"},
		}).want(t, 201, "widget").data()["id"].(string)
		embed := owner.do("GET", "/api/live-chat/widgets/"+widgetID+"/embed", nil).want(t, 200, "embed").data()
		if u, _ := embed["script_url"].(string); !strings.HasPrefix(u, "https://pbx.example.org/") {
			t.Errorf("widget script_url = %q, want prefix https://pbx.example.org/", u)
		}
		owner.do("PATCH", "/api/security/settings", map[string]any{"notify_mail": true}).want(t, 200, "security notices")
		for range 50 {
			if s.srv.security.Failed(t.Context(), security.Attempt{Kind: security.SourceSIPPassword, Address: "198.51.100.56", Username: "202"}) {
				break
			}
		}
		if err := s.srv.security.SendNotices(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.deliver()
		mails := fake.Mails()
		if len(mails) != 1 {
			t.Fatalf("got %d security mails, want 1", len(mails))
		}
		if m := readMail(t, mails[0]); !strings.Contains(m.text, "https://pbx.example.org/") {
			t.Errorf("security alert mail omitted saved public_url: %s", m.text)
		}
	})
}
