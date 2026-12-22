package console

import (
	"io"
	"mime"
	"mime/multipart"
	stdmail "net/mail"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/mailtest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
)

// mailBodies are the text and HTML bodies of a mail, one after the other,
// also of one with a file attached.
func mailBodies(t *testing.T, m mailtest.Mail) string {
	t.Helper()
	msg, err := stdmail.ReadMessage(strings.NewReader(m.Data))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	var walk func(contentType string, body io.Reader)
	walk = func(contentType string, body io.Reader) {
		kind, params, _ := mime.ParseMediaType(contentType)
		if !strings.HasPrefix(kind, "multipart/") {
			if strings.HasPrefix(kind, "text/") {
				_, _ = io.Copy(&out, body)
			}
			return
		}
		for r := multipart.NewReader(body, params["boundary"]); ; {
			p, err := r.NextPart()
			if err != nil {
				return
			}
			walk(p.Header.Get("Content-Type"), p)
		}
	}
	walk(msg.Header.Get("Content-Type"), msg.Body)
	return out.String()
}

// With a console built for a base path (NEOPBX_UI_BASE=/pbx), every link
// the server writes for people to open leads to the page under that base,
// in answers and in mails (#2570).
func TestLinksStayUnderTheConsolesBasePath(t *testing.T) {
	const console = "https://pbx.fernhill-it.example/pbx"
	eachDB(t, func(t *testing.T, db *store.DB) {
		fake := mailtest.Start(t, mailtest.Options{User: "pbx", Password: "relay password"})
		s := newServerWith(t, db, nil, func(o *Options) {
			o.WebUI = webui.NewFS(fstest.MapFS{"index.html": {Data: []byte(`<html><script>__sveltekit = { base: "/pbx" }</script></html>`)}}, false)
			o.MailTransport = &mail.SMTP{RootCAs: fake.Roots, HelloName: "pbx.test"}
			svc, err := meetings.New(meetings.Options{DB: db, Secret: o.Secret, Settings: meetings.Settings{On: true}})
			if err != nil {
				t.Fatal(err)
			}
			o.Meetings = svc
		})
		owner := s.setup()
		owner.https = true
		configureMail(t, owner, fake)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "public url")
		seen := 0
		// mailed is the newest mail to an address; every link of it into the
		// console must stay under the base
		link := regexp.MustCompile(`https://pbx\.fernhill-it\.example[^\s"<)]*`)
		mailed := func(what, page string) {
			t.Helper()
			s.deliver()
			all := fake.Mails()
			if len(all) == seen {
				t.Fatalf("%s: no mail", what)
			}
			text := mailBodies(t, all[len(all)-1])
			seen = len(all)
			if !strings.Contains(text, console+page) {
				t.Errorf("%s: no link to %s in the mail:\n%s", what, page, text)
			}
			for _, u := range link.FindAllString(text, -1) {
				path := strings.TrimPrefix(strings.TrimRight(u, "."), "https://pbx.fernhill-it.example")
				if path != "" && !strings.HasPrefix(path, "/pbx") && !strings.HasPrefix(path, "/api/") {
					t.Errorf("%s: the mail links to %s", what, u)
				}
			}
		}
		answered := func(what, got, page string) {
			t.Helper()
			if !strings.HasPrefix(got, console+page) {
				t.Errorf("%s: the answer links to %q", what, got)
			}
		}

		id := newcomer(t, owner, "nora")
		mailed("welcome", "/set-password#")
		owner.stepUp(ownerPassword)
		pw := owner.do("POST", "/api/users/"+id+"/password-link", map[string]any{"send_mail": true}).want(t, 201, "password link").data()
		answered("password link", pw["url"].(string), "/set-password#")
		mailed("password link", "/set-password#")
		inv := owner.do("POST", "/api/users/"+id+"/app-invitations", map[string]any{"send_mail": true}).want(t, 201, "invitation").data()
		answered("invitation", inv["link"].(string), "/invite#")
		if inv["server"] != "https://pbx.fernhill-it.example" {
			t.Errorf("the invitation names the server %v", inv["server"])
		}
		mailed("invitation", "/invite#")

		ben := s.addUser(owner, "ben", "", "user")
		owner.do("PATCH", "/api/users/"+ben, map[string]any{"email": "ben@fernhill-it.example"}).want(t, 200, "email")
		s.deliver()
		seen = len(fake.Mails())
		s.client("192.0.2.140").do("POST", "/api/auth/password-reset", map[string]any{"login": "ben"}).want(t, 200, "reset")
		mailed("reset", "/set-password#")
		bc := s.login("ben", "ben-password", "192.0.2.141")
		bc.stepUp("ben-password")
		bc.do("PATCH", "/api/me", map[string]any{"email": "ben.kohl@fernhill-it.example"}).want(t, 200, "own address")
		mailed("confirmation", "/confirm-email#")

		start := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Hour)
		m := owner.do("POST", "/api/meetings", map[string]any{"kind": "scheduled", "title": "Supplier review",
			"starts_at": start.Format(time.RFC3339), "ends_at": start.Add(time.Hour).Format(time.RFC3339),
			"invitees": []map[string]any{{"email": "lena.vogt@vogt.example", "name": "Lena Vogt"}}}).want(t, 201, "meeting").data()
		page := "/meet/" + m["link"].(string)
		answered("meeting", m["url"].(string), page)
		owner.do("POST", "/api/meetings/"+m["id"].(string)+"/invitations", nil).want(t, 200, "send invitations")
		mailed("meeting invitation", page)
		// The calendar file comes from the server, not from the console
		got := mailBodies(t, fake.Mails()[seen-1])
		ics := regexp.MustCompile(`/api/meet/[^\s"<]+/invitation\.ics`).FindString(got)
		if ics == "" {
			t.Fatalf("no calendar link in %s", got)
		}
		if a := s.client("192.0.2.142").do("GET", ics, nil); a.status != 200 || !strings.Contains(string(a.raw), console+page) {
			t.Errorf("calendar file: %d %s", a.status, a.raw)
		}

		q, _, _ := supervisedQueue(t, s, owner)
		board := owner.do("POST", "/api/wallboards", map[string]any{"name": "Support", "department_id": defaultDepartment(t, owner), "queue_ids": []string{q}}).want(t, 201, "board").data()
		owner.stepUp(ownerPassword)
		kiosk := owner.do("POST", "/api/wallboards/"+board["id"].(string)+"/kiosk-link", nil).want(t, 200, "kiosk").data()
		if !strings.HasPrefix(kiosk["path"].(string), "/pbx/kiosk#") {
			t.Errorf("kiosk path %v", kiosk["path"])
		}
	})
}
