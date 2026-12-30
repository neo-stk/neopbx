package console

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// The live chat widget's routes through the whole pipeline: the console's
// side, and the public side as a hostile client without a browser would
// use it.

const sitePage = "https://www.fernhill.example"

// liveChat is a server with a widget service whose inbox is in memory,
// a light proof of work and short polls.
type liveChat struct {
	*server
	inbox *widget.MemoryInbox
	svc   *widget.Service
	owner *client
	ready bool
	desk  string
}

func newLiveChat(t *testing.T, db *store.DB) *liveChat {
	t.Helper()
	lc := &liveChat{inbox: &widget.MemoryInbox{}}
	lc.server = newServerWith(t, db, nil, func(o *Options) {
		lc.svc = widget.NewService(widget.Options{DB: db, Inbox: lc.inbox, Challenge: widget.NewProofOfWork(6),
			PollWait: 300 * time.Millisecond, CallsReady: func() bool { return lc.ready }})
		o.Widgets = lc.svc
	})
	lc.owner = lc.setup()
	return lc
}

// widget makes a widget with the queue-less destination of an extension
// and returns its id and public key.
func (lc *liveChat) widget(t *testing.T, extra map[string]any) (string, string) {
	t.Helper()
	if lc.desk == "" {
		lc.desk = lc.owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Desk"}).want(t, 201, "extension").data()["id"].(string)
	}
	extID := lc.desk
	body := map[string]any{"name": "Website", "allowed_origins": []string{sitePage},
		"destination": map[string]any{"kind": "extension", "id": extID}}
	for k, v := range extra {
		body[k] = v
	}
	w := lc.owner.do("POST", "/api/live-chat/widgets", body).want(t, 201, "widget").data()
	return w["id"].(string), w["public_key"].(string)
}

// visitor is a client of a website: it sends the page's Origin and no
// cookies.
func (lc *liveChat) visitor(ip string) *client {
	c := lc.client(ip)
	c.noCSRF = true
	c.headers["Origin"] = sitePage
	return c
}

// plain sends a public request as the widget does: text/plain JSON.
func (c *client) plain(method, path string, body any) answer {
	c.t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, strings.NewReader(string(b)))
	r.RemoteAddr = net.JoinHostPort(c.ip, "40000")
	r.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	for k, v := range c.headers {
		r.Header.Set(k, v)
	}
	for _, ck := range c.cookies {
		r.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	c.s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	out := answer{status: res.StatusCode, header: res.Header, raw: rec.Body.Bytes()}
	_ = json.Unmarshal(out.raw, &out.body)
	return out
}

// session opens a session through the challenge.
func (lc *liveChat) session(t *testing.T, v *client, key string, in map[string]any) string {
	t.Helper()
	ch := v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).want(t, 200, "challenge").data()
	if in == nil {
		in = map[string]any{}
	}
	in["challenge"] = ch["token"]
	in["answer"] = widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))
	return v.plain("POST", "/widget/v1/w/"+key+"/sessions", in).want(t, 201, "session").data()["token"].(string)
}

func TestLiveChatWidgetRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		id, key := lc.widget(t, map[string]any{"allowed_origins": []string{"https://www.fernhill.example/", "HTTPS://Shop.Fernhill.Example:443"}})
		w := lc.owner.do("GET", "/api/live-chat/widgets/"+id, nil).want(t, 200, "read").data()
		if got := fmt.Sprint(w["allowed_origins"]); got != "[https://shop.fernhill.example https://www.fernhill.example]" {
			t.Errorf("origins are not normalised: %s", got)
		}
		if len(key) != 24 || w["challenge"] != "proof_of_work" || w["enabled"] != true {
			t.Errorf("a new widget: %v", w)
		}
		for _, bad := range []any{
			[]string{"http://www.fernhill.example"},
			[]string{"https://*.fernhill.example"},
			[]string{"https://www.fernhill.example/path"},
			[]string{"javascript:alert(1)"},
			[]string{"https://user@www.fernhill.example"},
		} {
			if a := lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"allowed_origins": bad}); a.code() != "widget_origin_invalid" {
				t.Errorf("origins %v: %d %s", bad, a.status, a.raw)
			}
		}
		lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"allowed_origins": []string{"http://localhost:8080"}}).want(t, 200, "localhost")
		if a := lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"destination": map[string]any{"kind": "trunk", "id": "1"}}); a.code() != "widget_destination_invalid" {
			t.Errorf("a trunk as destination: %d %s", a.status, a.raw)
		}
		if a := lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"look": map[string]any{"color": "red", "position": "end",
			"style": "bubble", "theme": "auto", "show_on_mobile": true, "agent_display": "real", "agent_name": ""}}); a.code() != "widget_look_invalid" {
			t.Errorf("a colour by name: %d %s", a.status, a.raw)
		}
		if a := lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"texts": map[string]any{"xx": map[string]any{"title": "Hi",
			"greeting_online": "", "greeting_offline": "", "privacy_notice": ""}}}); a.code() != "widget_texts_invalid" {
			t.Errorf("texts of an unknown language: %d %s", a.status, a.raw)
		}
		embed := lc.owner.do("GET", "/api/live-chat/widgets/"+id+"/embed", nil).want(t, 200, "embed").data()
		if !strings.Contains(embed["snippet"].(string), `data-neopbx-widget="`+key+`"`) || !strings.HasSuffix(embed["script_url"].(string), "/widget/v1/widget.js") {
			t.Errorf("embed %v", embed)
		}
		renewed := lc.owner.do("POST", "/api/live-chat/widgets/"+id+"/key", nil).want(t, 200, "new key").data()["public_key"].(string)
		if renewed == key {
			t.Error("the key did not change")
		}
		lc.visitor("198.51.100.20").do("GET", "/widget/v1/w/"+key+"/config", nil)
		if a := lc.visitor("198.51.100.20").plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}); a.status != 404 {
			t.Errorf("the old key still works: %d %s", a.status, a.raw)
		}
		lc.owner.do("DELETE", "/api/live-chat/widgets/"+id, nil).want(t, 200, "delete")
		if a := lc.owner.do("GET", "/api/live-chat/widgets/"+id, nil); a.status != 404 || a.code() != "widget_not_found" {
			t.Errorf("after the delete: %d %s", a.status, a.raw)
		}
		log := lc.owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"live_chat.widget_created", "live_chat.widget_updated", "live_chat.widget_key_changed", "live_chat.widget_deleted"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

func TestLiveChatRoutesKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		sales := lc.department(lc.owner, "Sales")
		lc.addUser(lc.owner, "gina", sales, "group_admin")
		gina := lc.login("gina", "gina-password", "192.0.2.171")
		lc.addUser(lc.owner, "ulf", sales, "user")
		ulf := lc.login("ulf", "ulf-password", "192.0.2.172")
		id, _ := lc.widget(t, nil)
		for _, m := range []string{"GET", "PATCH", "DELETE"} {
			var body any
			if m == "PATCH" {
				body = map[string]any{"name": "Taken over"}
			}
			if a := gina.do(m, "/api/live-chat/widgets/"+id, body); a.status != 404 {
				t.Errorf("%s a widget of another department: %d %s", m, a.status, a.raw)
			}
		}
		if a := gina.do("POST", "/api/live-chat/widgets", map[string]any{"name": "Elsewhere"}); a.status != 403 {
			t.Errorf("a widget in the default department: %d %s", a.status, a.raw)
		}
		own := gina.do("POST", "/api/live-chat/widgets", map[string]any{"name": "Sales site", "department_id": sales}).want(t, 201, "own").data()
		if list := gina.do("GET", "/api/live-chat/widgets", nil).want(t, 200, "list").items(); len(list) != 1 {
			t.Errorf("gina lists %v", list)
		}
		// A user takes chats (chat.view): the visitors of the department,
		// not the widgets' settings.
		for _, m := range []string{"GET", "PATCH"} {
			var body any
			if m == "PATCH" {
				body = map[string]any{"name": "x"}
			}
			if a := ulf.do(m, "/api/live-chat/widgets/"+own["id"].(string), body); a.status != 403 {
				t.Errorf("%s a widget as a user: %d %s", m, a.status, a.raw)
			}
		}
		ulf.do("GET", "/api/live-chat/visitors", nil).want(t, 200, "a user lists the visitors of the department")
		// A visitor of the head office's widget is out of the Sales user's reach.
		_, key := lc.widget(t, nil)
		v := lc.visitor("198.51.100.15")
		lc.session(t, v, key, map[string]any{"text": "Hello"})
		head := lc.owner.do("GET", "/api/live-chat/visitors", nil).want(t, 200, "owner lists").items()
		vid := head[0].(map[string]any)["id"].(string)
		if items := ulf.do("GET", "/api/live-chat/visitors", nil).items(); len(items) != 0 {
			t.Errorf("the Sales user lists %v", items)
		}
		for _, req := range []struct{ m, p string }{{"GET", "/api/live-chat/visitors/" + vid}, {"POST", "/api/live-chat/visitors/" + vid + "/end"}} {
			if a := ulf.do(req.m, req.p, nil); a.status != 404 {
				t.Errorf("%s %s of another department: %d %s", req.m, req.p, a.status, a.raw)
			}
		}
		if a := gina.do("POST", "/api/live-chat/visitors/"+vid+"/block", map[string]any{}); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("block without step-up: %d %s", a.status, a.raw)
		}
		gina.stepUp("gina-password")
		if a := gina.do("POST", "/api/live-chat/visitors/"+vid+"/block", map[string]any{}); a.status != 404 {
			t.Errorf("a block of another department's visitor: %d %s", a.status, a.raw)
		}
	})
}

func TestLiveChatPublicRoutesRefuseOtherOrigins(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		_, key := lc.widget(t, nil)
		v := lc.visitor("198.51.100.21")
		cfg := v.do("GET", "/widget/v1/w/"+key+"/config?lang=de", nil).want(t, 200, "config")
		if cfg.header.Get("Access-Control-Allow-Origin") != sitePage || cfg.header.Get("Cross-Origin-Resource-Policy") != "cross-origin" {
			t.Errorf("headers of the config: %v", cfg.header)
		}
		if cfg.data()["language"] != "de" || cfg.data()["online"] != true {
			t.Errorf("config %v", cfg.data())
		}
		for _, origin := range []string{"", "null", "https://evil.example", "https://www.fernhill.example.evil.example", "http://www.fernhill.example",
			"https://www.fernhill.example:8443"} {
			spoof := lc.client("198.51.100.22")
			spoof.noCSRF = true
			if origin != "" {
				spoof.headers["Origin"] = origin
			}
			a := spoof.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{})
			if a.status != 403 || a.code() != "widget_origin_refused" || a.header.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("origin %q: %d %s %v", origin, a.status, a.raw, a.header)
			}
		}
		if a := v.plain("POST", "/widget/v1/w/not-a-key/challenge", map[string]any{}); a.status != 404 || a.code() != "widget_not_found" {
			t.Errorf("an unknown key: %d %s", a.status, a.raw)
		}
		// The scripts load from any page, with no cookie.
		for _, path := range []string{"/widget/v1/widget.js", "/widget/v1/call.js", "/widget/v1/lang/ar.json"} {
			a := lc.client("198.51.100.23").send("GET", path, nil, "")
			if a.status != 200 || a.header.Get("Cross-Origin-Resource-Policy") != "cross-origin" || len(a.header.Values("Set-Cookie")) != 0 ||
				a.header.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("%s: %d %v", path, a.status, a.header)
			}
			// The widget fetches its texts from the company's page.
			if strings.HasSuffix(path, ".json") && a.header.Get("Access-Control-Allow-Origin") != "*" {
				t.Errorf("%s cannot be read by another site: %v", path, a.header)
			}
		}
		if a := lc.client("198.51.100.23").send("GET", "/widget/v1/lang/../../etc.json", nil, ""); a.status == 200 {
			t.Errorf("a path out of the texts: %d", a.status)
		}
		if a := lc.client("198.51.100.23").send("GET", "/widget/v1/lang/xx.json", nil, ""); a.status != 404 {
			t.Errorf("an unknown language: %d", a.status)
		}
	})
}

func TestLiveChatSessionsNeedTheChallengeAndKeepTheirLimits(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		_, key := lc.widget(t, map[string]any{"limits": map[string]any{"sessions_per_hour": 3, "messages_per_minute": 2,
			"calls_per_hour": 1, "calls_at_once": 1, "max_call_seconds": 600}, "prechat": map[string]any{"name": "required", "email": "optional", "phone": "off"}})
		v := lc.visitor("198.51.100.30")
		ch := v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).want(t, 200, "challenge").data()
		tok := ch["token"].(string)
		bits := int(ch["bits"].(float64))
		answer := widget.SolveProofOfWork(tok, bits)
		wrong := "0"
		for widget.LeadingZeroBits(sha(tok+":"+wrong), bits) {
			wrong += "1"
		}
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": tok, "answer": wrong, "name": "Pia"}); a.code() != "widget_challenge_failed" {
			t.Errorf("a wrong answer: %d %s", a.status, a.raw)
		}
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": tok, "answer": answer}); a.code() != "widget_field_invalid" {
			t.Errorf("without the required name: %d %s", a.status, a.raw)
		}
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": tok, "answer": answer, "name": "Pia", "phone": "+49 30 23125000"}); a.code() != "widget_field_invalid" {
			t.Errorf("a phone the widget does not ask for: %d %s", a.status, a.raw)
		}
		v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": tok, "answer": answer, "name": "Pia"}).want(t, 201, "session")
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": tok, "answer": answer, "name": "Pia"}); a.code() != "widget_challenge_failed" {
			t.Errorf("the same answer twice: %d %s", a.status, a.raw)
		}
		// Bodies the widget never sends.
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": tok, "answer": answer, "name": "Pia", "admin": true}); a.code() != "widget_body_invalid" {
			t.Errorf("an unknown member: %d %s", a.status, a.raw)
		}
		if a := v.plain("POST", "/widget/v1/w/"+key+"/messages", map[string]any{"token": "npv_x", "text": strings.Repeat("a", 20000)}); a.status != 413 {
			t.Errorf("a body over 16 KiB: %d %s", a.status, a.raw)
		}
		v.headers["Content-Type"] = "application/x-www-form-urlencoded"
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": tok, "answer": answer, "name": "Pia"}); a.status != 415 {
			t.Errorf("a form body: %d %s", a.status, a.raw)
		}
		delete(v.headers, "Content-Type")
		// Two more sessions from this address, then the limit.
		lc.session(t, v, key, map[string]any{"name": "Pia"})
		lc.session(t, v, key, map[string]any{"name": "Pia"})
		ch = v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).want(t, 200, "challenge").data()
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": ch["token"], "name": "Pia",
			"answer": widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))}); a.status != 429 || a.code() != "widget_rate_limited" {
			t.Errorf("a fourth session in an hour: %d %s", a.status, a.raw)
		}
		// Another address still gets one.
		w2 := lc.visitor("198.51.100.31")
		token := lc.session(t, w2, key, map[string]any{"name": "Max"})
		w2.plain("POST", "/widget/v1/w/"+key+"/messages", map[string]any{"token": token, "text": "One"}).want(t, 201, "first")
		w2.plain("POST", "/widget/v1/w/"+key+"/messages", map[string]any{"token": token, "text": "Two"}).want(t, 201, "second")
		if a := w2.plain("POST", "/widget/v1/w/"+key+"/messages", map[string]any{"token": token, "text": "Three"}); a.status != 429 {
			t.Errorf("a third message in a minute: %d %s", a.status, a.raw)
		}
	})
}

func sha(s string) [32]byte { return sha256.Sum256([]byte(s)) }

func TestLiveChatSessionTokensCannotBeGuessed(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		_, key := lc.widget(t, nil)
		_, other := lc.widget(t, nil)
		v := lc.visitor("198.51.100.40")
		token := lc.session(t, v, key, nil)
		if !strings.HasPrefix(token, widget.TokenPrefix) || len(token) != 47 {
			t.Fatalf("token %q", token)
		}
		for i := 0; i < 50; i++ {
			b := make([]byte, 32)
			_, _ = rand.Read(b)
			guess := widget.TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
			if a := v.plain("POST", "/widget/v1/w/"+key+"/poll", map[string]any{"token": guess}); a.status != 404 || a.code() != "widget_session_not_found" {
				t.Fatalf("a guessed token: %d %s", a.status, a.raw)
			}
		}
		for _, bad := range []string{"", "npv_", token[:46], token + "A", strings.ToUpper(token), "1 OR 1=1"} {
			if a := v.plain("POST", "/widget/v1/w/"+key+"/poll", map[string]any{"token": bad}); a.status != 404 {
				t.Errorf("token %q: %d %s", bad, a.status, a.raw)
			}
		}
		// The token of one widget is nothing to another.
		if a := v.plain("POST", "/widget/v1/w/"+other+"/poll", map[string]any{"token": token}); a.status != 404 {
			t.Errorf("a token on another widget: %d %s", a.status, a.raw)
		}
		v.plain("POST", "/widget/v1/w/"+key+"/poll", map[string]any{"token": token}).want(t, 200, "own token")
		var stored int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM chat_widget_sessions WHERE token_hash = ?`, token).Scan(&stored); err != nil || stored != 0 {
			t.Errorf("the store keeps the token itself: %d %v", stored, err)
		}
	})
}

func TestLiveChatMessagesStayText(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		_, key := lc.widget(t, nil)
		v := lc.visitor("198.51.100.50")
		token := lc.session(t, v, key, map[string]any{"name": `<img src=x onerror=alert(1)>`})
		hostile := "<script>alert(document.cookie)</script>‮evil\u0000\u0007 <b>bold</b>"
		m := v.plain("POST", "/widget/v1/w/"+key+"/messages", map[string]any{"token": token, "text": hostile}).want(t, 201, "send")
		// The answer is JSON that no browser may read as a page.
		if ct := m.header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") || m.header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("content type %q, %v", ct, m.header)
		}
		want := "<script>alert(document.cookie)</script>evil <b>bold</b>"
		if got := m.data()["text"]; got != want {
			t.Errorf("stored %q, want %q", got, want)
		}
		got := lc.inbox.All()
		if len(got) != 1 || got[0].Text != want || got[0].VisitorName != `<img src=x onerror=alert(1)>` {
			t.Errorf("delivered %+v", got)
		}
		// The agent's answer reaches the visitor's poll. A poll waits only
		// 300 ms here, so on a busy machine it can end before the answer
		// is stored: the visitor polls again, as the widget does, until the
		// answer is there.
		sid := sessionID(t, db, token)
		done := make(chan answer, 1)
		go func() {
			var p answer
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
				p = v.plain("POST", "/widget/v1/w/"+key+"/poll", map[string]any{"token": token, "after_id": m.data()["id"]})
				if msgs, _ := p.data()["messages"].([]any); p.status != 200 || len(msgs) > 0 {
					break
				}
			}
			done <- p
		}()
		time.Sleep(50 * time.Millisecond)
		if err := lc.svc.Reply(context.Background(), sid, "Mira Novak", "Mira", "Hello <i>there</i>", 0); err != nil {
			t.Fatal(err)
		}
		p := <-done
		msgs, _ := p.data()["messages"].([]any)
		if len(msgs) != 1 || msgs[0].(map[string]any)["text"] != "Hello <i>there</i>" || msgs[0].(map[string]any)["author"] != "Mira" {
			t.Errorf("poll %s", p.raw)
		}
	})
}

func sessionID(t *testing.T, db *store.DB, token string) int64 {
	t.Helper()
	var id int64
	if err := db.QueryRow(context.Background(), `SELECT id FROM chat_widget_sessions WHERE token_hash = ?`, widget.HashToken(token)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestLiveChatWritesWithoutCookiesPassAndWithACookieNeedTheToken(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		_, key := lc.widget(t, nil)
		// An agent's browser with its console session on the same page.
		agent := lc.owner
		agent.headers["Origin"] = sitePage
		if a := agent.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}); a.status != 403 {
			t.Errorf("a write with the session cookie and no CSRF token: %d %s", a.status, a.raw)
		}
		delete(agent.headers, "Origin")
		a := lc.visitor("198.51.100.60").plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{})
		if a.status != 200 || len(a.header.Values("Set-Cookie")) != 0 {
			t.Errorf("a visitor's write: %d %v", a.status, a.header)
		}
	})
}

func TestLiveChatOfflineFormAndHours(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		_, key := lc.widget(t, map[string]any{"destination": nil, "offline_mail_to": "office@fernhill.example"})
		v := lc.visitor("198.51.100.70")
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["online"] != false {
			t.Errorf("a widget without destination is online: %v", cfg)
		}
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"text": "Hi"}); a.code() != "widget_challenge_failed" {
			t.Errorf("without the challenge: %d %s", a.status, a.raw)
		}
		ch := v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).data()
		ans := widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": ch["token"], "answer": ans, "text": "Hi"}); a.code() != "widget_offline" {
			t.Errorf("a chat while offline: %d %s", a.status, a.raw)
		}
		ch = v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).data()
		ans = widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))
		if a := v.plain("POST", "/widget/v1/w/"+key+"/offline", map[string]any{"challenge": ch["token"], "answer": ans, "name": "Pia", "email": "not-an-address", "text": "Call me"}); a.code() != "widget_field_invalid" {
			t.Errorf("an offline message without a mail address: %d %s", a.status, a.raw)
		}
		v.plain("POST", "/widget/v1/w/"+key+"/offline", map[string]any{"challenge": ch["token"], "answer": ans, "name": "Pia Krause",
			"email": "pia@fernhill.example", "text": "Please call me back."}).want(t, 201, "offline")
		got := lc.inbox.All()
		if len(got) != 1 || !got[0].Offline || got[0].Text != "Please call me back." {
			t.Errorf("delivered %+v", got)
		}
	})
}

// A server without the chat that carries visitors' conversations shows
// the offline form, refuses a chat before it keeps a session, and still
// takes the message of the form.
func TestLiveChatWithoutTheChatOffersTheOfflineForm(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := &liveChat{}
		lc.server = newServerWith(t, db, nil, func(o *Options) {
			lc.svc = widget.NewService(widget.Options{DB: db, Challenge: widget.NewProofOfWork(6), PollWait: 300 * time.Millisecond})
			o.Widgets = lc.svc
		})
		lc.owner = lc.setup()
		_, key := lc.widget(t, nil)
		v := lc.visitor("198.51.100.75")
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["online"] != false {
			t.Errorf("a server without the chat offers a chat: %v", cfg)
		}
		ch := v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).data()
		ans := widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": ch["token"], "answer": ans, "text": "Hi"}); a.code() != "widget_offline" {
			t.Errorf("a chat without the chat: %d %s", a.status, a.raw)
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM chat_widget_sessions`).Scan(&n); err != nil || n != 0 {
			t.Errorf("a refused chat left %d sessions (%v)", n, err)
		}
		ch = v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).data()
		ans = widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))
		v.plain("POST", "/widget/v1/w/"+key+"/offline", map[string]any{"challenge": ch["token"], "answer": ans, "name": "Pia Krause",
			"email": "pia@fernhill.example", "text": "Please call me back."}).want(t, 201, "offline")
	})
}

func TestLiveChatBlocksAreScopedPerDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		now := time.Now().UTC().Add(-4 * time.Hour)
		lc := &liveChat{inbox: &widget.MemoryInbox{}}
		lc.server = newServerWith(t, db, nil, func(o *Options) {
			lc.svc = widget.NewService(widget.Options{
				DB: db, Inbox: lc.inbox, Challenge: widget.NewProofOfWork(6),
				PollWait: 300 * time.Millisecond, CallsReady: func() bool { return lc.ready },
				Now: func() time.Time { return now },
			})
			o.Widgets = lc.svc
		})
		lc.owner = lc.setup()
		lc.ready = true

		// Department A (Sales) and Department B (Support), each with its own
		// group_admin (holds chat.edit) and its own widget.
		deptA := lc.department(lc.owner, "Sales")
		deptB := lc.department(lc.owner, "Support")
		lc.addUser(lc.owner, "alice", deptA, "group_admin")
		lc.addUser(lc.owner, "bob", deptB, "group_admin")
		lc.addUser(lc.owner, "ulf", deptA, "user")
		alice := lc.login("alice", "alice-password", "192.0.2.181")
		bob := lc.login("bob", "bob-password", "192.0.2.182")
		ulf := lc.login("ulf", "ulf-password", "192.0.2.183")

		extA := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "211", "name": "Sales Desk", "department_id": deptA}).want(t, 201, "ext A").data()["id"].(string)
		extB := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "212", "name": "Support Desk", "department_id": deptB}).want(t, 201, "ext B").data()["id"].(string)
		_, keyA1 := lc.widget(t, map[string]any{
			"name": "Sales Site", "department_id": deptA,
			"destination":      map[string]any{"kind": "extension", "id": extA},
			"call_enabled":     true,
			"call_destination": map[string]any{"kind": "extension", "id": extA},
		})
		_, keyA2 := lc.widget(t, map[string]any{
			"name": "Sales Shop", "department_id": deptA,
			"destination": map[string]any{"kind": "extension", "id": extA},
		})
		_, keyB := lc.widget(t, map[string]any{
			"name": "Support Site", "department_id": deptB,
			"destination":      map[string]any{"kind": "extension", "id": extB},
			"call_enabled":     true,
			"call_destination": map[string]any{"kind": "extension", "id": extB},
		})

		// Same visitor opens sessions and call grants on both A and B.
		v := lc.visitor("198.51.100.80")
		tokA := lc.session(t, v, keyA1, map[string]any{"text": "spam on A"})
		grantA := v.plain("POST", "/widget/v1/w/"+keyA1+"/call", map[string]any{"token": tokA}).want(t, 201, "grant A").data()
		tokB := lc.session(t, v, keyB, map[string]any{"text": "hello on B"})
		grantB := v.plain("POST", "/widget/v1/w/"+keyB+"/call", map[string]any{"token": tokB}).want(t, 201, "grant B").data()

		visA := alice.do("GET", "/api/live-chat/visitors", nil).want(t, 200, "alice visitors").items()
		if len(visA) != 1 {
			t.Fatalf("alice visitors: %v", visA)
		}
		vidA := visA[0].(map[string]any)["id"].(string)

		// A plain user cannot list or create blocks.
		if a := ulf.do("GET", "/api/live-chat/blocks", nil); a.status != 403 {
			t.Errorf("user lists blocks: %d %s", a.status, a.raw)
		}
		if a := ulf.do("POST", "/api/live-chat/visitors/"+vidA+"/block", map[string]any{"hours": 1}); a.status != 403 {
			t.Errorf("user blocks visitor: %d %s", a.status, a.raw)
		}

		// Browser session without step-up is refused.
		if a := alice.do("POST", "/api/live-chat/visitors/"+vidA+"/block", map[string]any{"hours": 2, "reason": "spam"}); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("block without step-up: %d %s", a.status, a.raw)
		}
		alice.stepUp("alice-password")

		// Invalid hours (explicit 0) are refused.
		if a := alice.do("POST", "/api/live-chat/visitors/"+vidA+"/block", map[string]any{"hours": 0, "reason": "spam"}); a.status != 400 || a.code() != "widget_block_invalid" {
			t.Errorf("block with 0 hours: %d %s", a.status, a.raw)
		}

		// Department A admin blocks the visitor for 2 hours.
		blocked := alice.do("POST", "/api/live-chat/visitors/"+vidA+"/block", map[string]any{"hours": 2, "reason": "spam"}).want(t, 200, "block A").data()
		blockID := blocked["id"].(string)
		if blocked["address"] != "198.51.100.80" || blocked["department_id"] != deptA || blocked["reason"] != "spam" {
			t.Errorf("unexpected block payload: %v", blocked)
		}
		// Duplicate active block in same department is 409.
		if a := alice.do("POST", "/api/live-chat/visitors/"+vidA+"/block", map[string]any{"hours": 2}); a.status != 409 || a.code() != "widget_block_exists" {
			t.Errorf("duplicate block: %d %s", a.status, a.raw)
		}

		// 1. Visitor is shut out of ALL of Department A's widgets (config, challenge, poll, offline, call, guest grant), with no CORS header.
		for _, path := range []string{"/widget/v1/w/" + keyA1 + "/config", "/widget/v1/w/" + keyA2 + "/config"} {
			a := v.do("GET", path, nil)
			if a.status != 403 || a.code() != "address_blocked" || a.header.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("GET %s for blocked visitor: %d %s headers=%v", path, a.status, a.raw, a.header)
			}
		}
		if a := v.plain("POST", "/widget/v1/w/"+keyA1+"/challenge", map[string]any{}); a.status != 403 || a.code() != "address_blocked" || a.header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("challenge on A for blocked visitor: %d %s", a.status, a.raw)
		}
		if a := v.plain("POST", "/widget/v1/w/"+keyA1+"/offline", map[string]any{}); a.status != 403 || a.code() != "address_blocked" || a.header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("offline on A for blocked visitor: %d %s", a.status, a.raw)
		}
		if a := v.plain("POST", "/widget/v1/w/"+keyA1+"/poll", map[string]any{"token": tokA}); a.status != 403 || a.code() != "address_blocked" {
			t.Errorf("poll on A for blocked visitor: %d %s", a.status, a.raw)
		}
		if a := v.plain("POST", "/widget/v1/w/"+keyA1+"/call", map[string]any{"token": tokA}); a.status != 403 || a.code() != "address_blocked" {
			t.Errorf("call on A for blocked visitor: %d %s", a.status, a.raw)
		}
		// Active session on A ended at once; pre-existing grant on A was ended and cannot open.
		visAAfter := alice.do("GET", "/api/live-chat/visitors/"+vidA, nil).want(t, 200, "visitor A after block").data()
		if visAAfter["ended_at"] == nil {
			t.Errorf("visitor A session did not end after block: %v", visAAfter)
		}
		if _, err := lc.svc.OpenGrant(context.Background(), grantA["token"].(string), sitePage, "198.51.100.80"); err == nil {
			t.Error("pre-existing grant on A still opened after block")
		}

		// 2. Department B's widgets, guest calls, the console and attack protection address list are UNTOUCHED.
		v.do("GET", "/widget/v1/w/"+keyB+"/config", nil).want(t, 200, "config on B still allowed")
		v.plain("POST", "/widget/v1/w/"+keyB+"/poll", map[string]any{"token": tokB}).want(t, 200, "poll on B still allowed")
		callB, err := lc.svc.OpenGrant(context.Background(), grantB["token"].(string), sitePage, "198.51.100.80")
		if err != nil {
			t.Fatalf("grant on B should still open: %v", err)
		}
		callB.Release()
		lc.client("198.51.100.80").send("GET", "/api/auth/state", nil, "").want(t, 200, "console untouched")
		if entries := lc.owner.do("GET", "/api/security/addresses", nil).want(t, 200, "security addresses").items(); len(entries) != 0 {
			t.Errorf("department block leaked to server-wide security_addresses: %v", entries)
		}

		// 3. Listing blocks is scoped to the admin's department; lifting another department's block returns 404.
		aliceBlocks := alice.do("GET", "/api/live-chat/blocks", nil).want(t, 200, "alice blocks").items()
		if len(aliceBlocks) != 1 || aliceBlocks[0].(map[string]any)["id"] != blockID {
			t.Errorf("alice blocks: %v", aliceBlocks)
		}
		if bobBlocks := bob.do("GET", "/api/live-chat/blocks", nil).want(t, 200, "bob blocks").items(); len(bobBlocks) != 0 {
			t.Errorf("bob sees dept A's blocks: %v", bobBlocks)
		}
		bob.stepUp("bob-password")
		if a := bob.do("DELETE", "/api/live-chat/blocks/"+blockID, nil); a.status != 404 {
			t.Errorf("bob lifted dept A's block: %d %s", a.status, a.raw)
		}

		// 4. Lifting requires step-up for browser sessions, and restores access to Department A's widgets.
		aliceFresh := lc.login("alice", "alice-password", "192.0.2.184")
		if a := aliceFresh.do("DELETE", "/api/live-chat/blocks/"+blockID, nil); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("lift without step-up: %d %s", a.status, a.raw)
		}
		alice.do("DELETE", "/api/live-chat/blocks/"+blockID, nil).want(t, 200, "lift block")
		if after := alice.do("GET", "/api/live-chat/blocks", nil).want(t, 200, "after lift").items(); len(after) != 0 {
			t.Errorf("blocks after lift: %v", after)
		}
		v.do("GET", "/widget/v1/w/"+keyA1+"/config", nil).want(t, 200, "config on A restored after lift")

		// 5. Audit entries recorded for both block and lift.
		log := lc.owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"live_chat.visitor_blocked", "live_chat.block_removed"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("missing audit entry %s in %s", action, log.raw)
			}
		}

		// 6. API tokens with chat.edit block and lift without step-up (P26/P43),
		// and expired blocks drop out automatically and are cleaned by housekeeping.
		tokRes := alice.do("POST", "/api/tokens", map[string]any{"name": "Blocks script", "permissions": []string{"chat.view", "chat.edit"}}).want(t, 201, "token").data()
		apiTok := lc.client("192.0.2.185")
		apiTok.bearer = tokRes["token"].(string)
		apiTok.noCSRF = true
		v2 := lc.visitor("2001:db8:1:2::5")
		lc.session(t, v2, keyA1, map[string]any{"text": "ipv6 visitor"})
		vis2 := apiTok.do("GET", "/api/live-chat/visitors?limit=1", nil).want(t, 200, "vis2").items()
		vid2 := vis2[0].(map[string]any)["id"].(string)
		b2 := apiTok.do("POST", "/api/live-chat/visitors/"+vid2+"/block", map[string]any{"hours": 1, "reason": "bot"}).want(t, 200, "token block").data()
		if b2["address"] != "2001:db8:1:2::/64" {
			t.Errorf("IPv6 block not stored as /64: %v", b2)
		}
		// Another address in the same IPv6 /64 is blocked on A, not on B.
		if a := lc.visitor("2001:db8:1:2::99").do("GET", "/widget/v1/w/"+keyA1+"/config", nil); a.status != 403 {
			t.Errorf("same /64 on A not blocked: %d %s", a.status, a.raw)
		}
		lc.visitor("2001:db8:1:2::99").do("GET", "/widget/v1/w/"+keyB+"/config", nil).want(t, 200, "same /64 on B untouched")
		// After expiry, access is restored and ListBlocks omits it; housekeeping deletes the row.
		now = now.Add(2 * time.Hour)
		if items := apiTok.do("GET", "/api/live-chat/blocks", nil).want(t, 200, "expired list").items(); len(items) != 0 {
			t.Errorf("expired block still listed: %v", items)
		}
		lc.visitor("2001:db8:1:2::99").do("GET", "/widget/v1/w/"+keyA1+"/config", nil).want(t, 200, "config restored after expiry")
		hk := housekeeping.New(db)
		hk.Add(housekeeping.Rule{Name: "live chat blocks", Table: "chat_widget_blocks", Column: "expires_at",
			Keep: func(context.Context) time.Duration { return time.Millisecond }})
		res, err := hk.RunOnce(context.Background())
		if err != nil {
			t.Fatalf("housekeeping: %v", err)
		}
		if len(res) != 1 || res[0].Deleted != 1 {
			t.Errorf("housekeeping deleted %v, want 1 expired block", res)
		}
		// Token can also lift an active block without step-up, and housekeeping leaves active blocks alone.
		now = time.Now().UTC()
		b3 := apiTok.do("POST", "/api/live-chat/visitors/"+vid2+"/block", map[string]any{"hours": 1}).want(t, 200, "re-block after expiry").data()
		if res2, err := hk.RunOnce(context.Background()); err != nil || len(res2) != 1 || res2[0].Deleted != 0 {
			t.Errorf("housekeeping removed active block: res=%v err=%v", res2, err)
		}
		apiTok.do("DELETE", "/api/live-chat/blocks/"+b3["id"].(string), nil).want(t, 200, "token lift without step-up")
	})
}

func TestLiveChatBlocksMultiCompanyIsolation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		if err := db.InTx(context.Background(), func(tx *store.Tx) error { return access.SetMultiCompany(context.Background(), tx, true) }); err != nil {
			t.Fatal(err)
		}
		compA := lc.department(lc.owner, "Company A")
		compB := lc.department(lc.owner, "Company B")
		lc.addUser(lc.owner, "admin_a", compA, "group_admin")
		lc.addUser(lc.owner, "admin_b", compB, "group_admin")
		adminA := lc.login("admin_a", "admin_a-password", "192.0.2.191")
		adminB := lc.login("admin_b", "admin_b-password", "192.0.2.192")
		adminA.stepUp("admin_a-password")
		adminB.stepUp("admin_b-password")

		extA := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "221", "name": "Desk A", "department_id": compA}).want(t, 201, "ext A").data()["id"].(string)
		extB := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "222", "name": "Desk B", "department_id": compB}).want(t, 201, "ext B").data()["id"].(string)
		_, keyA := lc.widget(t, map[string]any{"name": "Company A Site", "department_id": compA, "destination": map[string]any{"kind": "extension", "id": extA}})
		_, keyB := lc.widget(t, map[string]any{"name": "Company B Site", "department_id": compB, "destination": map[string]any{"kind": "extension", "id": extB}})

		// Company B's office IP visits Company A's widget and gets blocked by Company A's admin.
		officeB := lc.visitor("192.0.2.192")
		lc.session(t, officeB, keyA, map[string]any{"text": "hi from B"})
		visA := adminA.do("GET", "/api/live-chat/visitors", nil).want(t, 200, "visA").items()
		vidA := visA[0].(map[string]any)["id"].(string)
		blockA := adminA.do("POST", "/api/live-chat/visitors/"+vidA+"/block", map[string]any{"hours": 24, "reason": "off topic"}).want(t, 200, "block in A").data()

		// Company A's widget blocks Company B's IP, while Company B's console and widget keep working.
		if a := officeB.do("GET", "/widget/v1/w/"+keyA+"/config", nil); a.status != 403 {
			t.Errorf("Company A widget did not block: %d %s", a.status, a.raw)
		}
		officeB.do("GET", "/widget/v1/w/"+keyB+"/config", nil).want(t, 200, "Company B widget unaffected")
		adminB.do("GET", "/api/live-chat/widgets", nil).want(t, 200, "Company B admin console unaffected")
		if items := adminB.do("GET", "/api/live-chat/blocks", nil).want(t, 200, "Company B blocks").items(); len(items) != 0 {
			t.Errorf("Company B sees Company A's block: %v", items)
		}
		if items := adminB.do("GET", "/api/live-chat/blocks?department_id="+compA, nil).want(t, 200, "Company B filtered").items(); len(items) != 0 {
			t.Errorf("Company B filtered by Company A saw: %v", items)
		}
		if a := adminB.do("DELETE", "/api/live-chat/blocks/"+blockA["id"].(string), nil); a.status != 404 {
			t.Errorf("Company B deleted Company A's block: %d %s", a.status, a.raw)
		}
	})
}

func TestLiveChatBlocksBehindTrustedProxyAndCrossDepartmentDelete(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		now := time.Now().UTC()
		lc := &liveChat{inbox: &widget.MemoryInbox{}, ready: true}
		lc.server = newServerWith(t, db, map[string]string{
			"NEOPBX_ASTERISK":    "off",
			"NEOPBX_TRUST_PROXY": "127.0.0.1",
		}, func(o *Options) {
			lc.svc = widget.NewService(widget.Options{
				DB: db, Inbox: lc.inbox, Challenge: widget.NewProofOfWork(6),
				PollWait: 300 * time.Millisecond, CallsReady: func() bool { return lc.ready },
				Now: func() time.Time { return now },
			})
			o.Widgets = lc.svc
		})
		lc.owner = lc.setup()

		deptA := lc.department(lc.owner, "Sales")
		deptB := lc.department(lc.owner, "Support")
		aliceID := lc.addUser(lc.owner, "alice", deptA, "group_admin")
		// Alice also holds plain user (chat.view only, no chat.edit) in deptB.
		lc.owner.do("PUT", "/api/departments/"+deptB+"/members/"+aliceID, map[string]any{"role": "user"}).want(t, 200, "alice in deptB")
		lc.addUser(lc.owner, "bob", deptB, "group_admin")
		alice := lc.login("alice", "alice-password", "192.0.2.181")
		bob := lc.login("bob", "bob-password", "192.0.2.182")
		alice.stepUp("alice-password")
		bob.stepUp("bob-password")

		extA := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "231", "name": "Sales Desk", "department_id": deptA}).want(t, 201, "ext A").data()["id"].(string)
		extB := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "232", "name": "Support Desk", "department_id": deptB}).want(t, 201, "ext B").data()["id"].(string)
		_, keyA := lc.widget(t, map[string]any{
			"name": "Sales Site", "department_id": deptA,
			"destination":      map[string]any{"kind": "extension", "id": extA},
			"call_enabled":     true,
			"call_destination": map[string]any{"kind": "extension", "id": extA},
		})
		_, keyB := lc.widget(t, map[string]any{
			"name": "Support Site", "department_id": deptB,
			"destination": map[string]any{"kind": "extension", "id": extB},
		})

		// 1. Visitor comes through trusted proxy 127.0.0.1 while spoofing a leftmost X-Forwarded-For hop.
		proxied := lc.visitor("127.0.0.1")
		proxied.headers["X-Forwarded-For"] = "203.0.113.9, 198.51.100.88"
		lc.session(t, proxied, keyA, map[string]any{"text": "hi behind proxy"})
		visA := alice.do("GET", "/api/live-chat/visitors", nil).want(t, 200, "visA").items()
		if got := visA[0].(map[string]any)["address"]; got != "198.51.100.88" {
			t.Fatalf("proxied visitor address = %v, want 198.51.100.88", got)
		}
		vidA := visA[0].(map[string]any)["id"].(string)
		bA := alice.do("POST", "/api/live-chat/visitors/"+vidA+"/block", map[string]any{"hours": 1, "reason": "proxy test"}).want(t, 200, "block A").data()

		// A direct (untrusted) client cannot spoof X-Forwarded-For to slip past the block.
		direct := lc.visitor("198.51.100.88")
		direct.headers["X-Forwarded-For"] = "203.0.113.55"
		if a := direct.do("GET", "/widget/v1/w/"+keyA+"/config", nil); a.status != 403 || a.code() != "address_blocked" {
			t.Errorf("untrusted X-Forwarded-For bypassed block: %d %s", a.status, a.raw)
		}

		// Another unblocked visitor behind the same trusted proxy gets a valid call grant on A,
		// and if the blocked visitor 198.51.100.88 tries to open /ws/widget-sip with that grant
		// behind the trusted proxy, the upgrade is refused with 403 without consuming the grant.
		otherProxied := lc.visitor("127.0.0.1")
		otherProxied.headers["X-Forwarded-For"] = "198.51.100.89"
		tokOther := lc.session(t, otherProxied, keyA, nil)
		grantOther := otherProxied.plain("POST", "/widget/v1/w/"+keyA+"/call", map[string]any{"token": tokOther}).want(t, 201, "grant other").data()
		wsUpgrade := func(xff string) int {
			req := httptest.NewRequest("GET", "/ws/widget-sip?grant="+grantOther["token"].(string), nil)
			req.RemoteAddr = "127.0.0.1:40000"
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Connection", "upgrade")
			req.Header.Set("Origin", sitePage)
			req.Header.Set("Sec-WebSocket-Version", "13")
			req.Header.Set("Sec-WebSocket-Key", base64.StdEncoding.EncodeToString(make([]byte, 16)))
			req.Header.Set("Sec-WebSocket-Protocol", "sip")
			req.Header.Set("X-Forwarded-For", xff)
			rec := httptest.NewRecorder()
			lc.srv.ServeHTTP(rec, req)
			return rec.Code
		}
		if code := wsUpgrade("203.0.113.9, 198.51.100.88"); code != http.StatusForbidden {
			t.Errorf("/ws/widget-sip for blocked visitor behind trusted proxy = %d, want 403", code)
		}
		// Unblocked visitor's grant was not consumed and passes the origin/block check (reaching 503 because test server has no Asterisk WS upstream).
		if code := wsUpgrade("198.51.100.89"); code != http.StatusServiceUnavailable {
			t.Errorf("/ws/widget-sip for unblocked visitor behind trusted proxy = %d, want 503", code)
		}

		// 2. Cross-department block ID probing when Alice holds chat.view (but not chat.edit) in deptB:
		// answer for deptB's block must equal 404 widget_block_not_found, not 403.
		vB := lc.visitor("198.51.100.92")
		lc.session(t, vB, keyB, map[string]any{"text": "hi on B"})
		visB := bob.do("GET", "/api/live-chat/visitors", nil).want(t, 200, "visB").items()
		vidB := visB[0].(map[string]any)["id"].(string)
		bB := bob.do("POST", "/api/live-chat/visitors/"+vidB+"/block", map[string]any{"hours": 1}).want(t, 200, "block B").data()
		if a := alice.do("DELETE", "/api/live-chat/blocks/"+bB["id"].(string), nil); a.status != 404 || a.code() != "widget_block_not_found" {
			t.Errorf("probing deptB block where caller only has chat.view = %d %s, want 404 widget_block_not_found", a.status, a.raw)
		}

		// 3. Deleting an already-expired block before housekeeping runs answers 404 widget_block_not_found.
		now = now.Add(2 * time.Hour)
		if a := alice.do("DELETE", "/api/live-chat/blocks/"+bA["id"].(string), nil); a.status != 404 || a.code() != "widget_block_not_found" {
			t.Errorf("deleting expired block before housekeeping = %d %s, want 404 widget_block_not_found", a.status, a.raw)
		}
	})
}

func TestLiveChatCallGrantsReachOnlyTheDestination(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Support desk"}).want(t, 201, "extension").data()["id"].(string)
		_, key := lc.widget(t, map[string]any{"call_enabled": true, "call_destination": map[string]any{"kind": "extension", "id": ext},
			"limits": map[string]any{"sessions_per_hour": 10, "messages_per_minute": 10, "calls_per_hour": 5, "calls_at_once": 1, "max_call_seconds": 600}})
		v := lc.visitor("198.51.100.90")
		token := lc.session(t, v, key, map[string]any{"name": "Pia \"<sip:evil>\""})
		if a := v.plain("POST", "/widget/v1/w/"+key+"/call", map[string]any{"token": token}); a.code() != "widget_calls_off" {
			t.Errorf("a call without Asterisk: %d %s", a.status, a.raw)
		}
		lc.ready = true
		g := v.plain("POST", "/widget/v1/w/"+key+"/call", map[string]any{"token": token}).want(t, 201, "grant").data()
		if g["target"] != "call" || g["socket_path"] != "/ws/widget-sip" || !strings.HasPrefix(g["user"].(string), engine.GuestEndpointPrefix) {
			t.Errorf("grant %v", g)
		}
		other := lc.visitor("198.51.100.91")
		second := lc.session(t, other, key, nil)
		if a := other.plain("POST", "/widget/v1/w/"+key+"/call", map[string]any{"token": second}); a.code() != "widget_busy" {
			t.Errorf("a second call with one slot: %d %s", a.status, a.raw)
		}
		// Hung up before its socket opened, the visitor calls again at once
		unused := g["token"].(string)
		g = v.plain("POST", "/widget/v1/w/"+key+"/call", map[string]any{"token": token}).want(t, 201, "call again").data()
		if _, err := lc.svc.OpenGrant(context.Background(), unused, sitePage, "198.51.100.90"); err == nil {
			t.Error("a grant opens after a newer one took its place")
		}
		if n := lc.svc.ActiveCalls(); n != 1 {
			t.Errorf("%d calls hold a slot, want 1", n)
		}
		back := func(cl *client, token string) answer {
			return cl.plain("POST", "/widget/v1/w/"+key+"/call", map[string]any{"token": token, "back": true})
		}
		if a := back(v, token); a.status != 409 || a.code() != "widget_call_over" {
			t.Errorf("a way back into a call that never opened: %d %s", a.status, a.raw)
		}
		user := g["user"].(string)
		if _, ok := lc.svc.ClaimGuest(context.Background(), user); ok {
			t.Error("the engine admits a guest whose socket is not open")
		}
		if _, err := lc.svc.OpenGrant(context.Background(), g["token"].(string), "https://evil.example", "198.51.100.90"); err == nil {
			t.Error("a grant opens from another origin")
		}
		call, err := lc.svc.OpenGrant(context.Background(), g["token"].(string), sitePage, "198.51.100.90")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lc.svc.OpenGrant(context.Background(), g["token"].(string), sitePage, "198.51.100.90"); err == nil {
			t.Error("a grant opens twice")
		}
		if a := v.plain("POST", "/widget/v1/w/"+key+"/call", map[string]any{"token": token}); a.code() != "widget_busy" {
			t.Errorf("a second call while the first runs: %d %s", a.status, a.raw)
		}
		guest, ok := lc.svc.ClaimGuest(context.Background(), user)
		if !ok || guest.Back || guest.Destination != (engine.Ref{Kind: "extension", ID: ext}) || guest.MaxDuration != 10*time.Minute {
			t.Errorf("claim %+v %v", guest, ok)
		}
		if strings.ContainsAny(guest.Name, `"<>`) {
			t.Errorf("the caller name carries SIP syntax: %q", guest.Name)
		}
		if _, ok := lc.svc.ClaimGuest(context.Background(), user); ok {
			t.Error("one grant makes two calls")
		}
		// The page is loaded again: a new token for the same call, once, only
		// for the visitor of the call and only from the widget's pages
		if a := back(other, second); a.status != 409 || a.code() != "widget_call_over" {
			t.Errorf("a visitor without a call comes back into one: %d %s", a.status, a.raw)
		}
		call.Away(true)
		again := back(v, token).want(t, 201, "back").data()
		if again["user"] != user || again["token"] == g["token"] {
			t.Errorf("back %v", again)
		}
		if _, err := lc.svc.OpenGrant(context.Background(), again["token"].(string), "https://evil.example", "198.51.100.90"); err == nil {
			t.Error("the way back opens from another origin")
		}
		same, err := lc.svc.OpenGrant(context.Background(), again["token"].(string), sitePage, "198.51.100.90")
		if err != nil || same.ID() != call.ID() {
			t.Fatalf("back in the call: %v", err)
		}
		if _, err := lc.svc.OpenGrant(context.Background(), again["token"].(string), sitePage, "198.51.100.90"); err == nil {
			t.Error("the way back opens twice")
		}
		// A page that was loaded again calls anew, once, and into its own call
		if own, ok := lc.svc.ClaimGuest(context.Background(), user); !ok || !own.Back || own.ID != guest.ID {
			t.Errorf("the way back leads to %+v %v", own, ok)
		}
		if _, ok := lc.svc.ClaimGuest(context.Background(), user); ok {
			t.Error("coming back makes a second call")
		}
		// Gone and calling anew, the visitor gives the old call up, and its
		// end does not touch the new one
		call.Away(true)
		g = v.plain("POST", "/widget/v1/w/"+key+"/call", map[string]any{"token": token}).want(t, 201, "a new call").data()
		if !closed(call.Ended()) {
			t.Error("the old call goes on beside the new one")
		}
		if call, err = lc.svc.OpenGrant(context.Background(), g["token"].(string), sitePage, "198.51.100.90"); err != nil {
			t.Fatal(err)
		}
		lc.svc.GuestEnded(guest.ID)
		time.Sleep(50 * time.Millisecond)
		if closed(call.Ended()) {
			t.Error("the end of the old call ended the new one")
		}
		guest, _ = lc.svc.ClaimGuest(context.Background(), user)
		lc.svc.GuestEnded(guest.ID)
		select {
		case <-call.Ended():
		case <-time.After(5 * time.Second):
			t.Fatal("the grant did not end with the call")
		}
		waitFor(t, func() bool { return lc.svc.ActiveCalls() == 0 })
		other.plain("POST", "/widget/v1/w/"+key+"/call", map[string]any{"token": second}).want(t, 201, "the slot is free again")
	})
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// closed reports whether a channel is closed.
func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}
