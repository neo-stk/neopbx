package console

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// hookReceiver records the deliveries it gets.
type hookReceiver struct {
	*httptest.Server
	mu   sync.Mutex
	got  []http.Header
	body []string
}

func newHookReceiver(t *testing.T) *hookReceiver {
	h := &hookReceiver{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.got = append(h.got, r.Header.Clone())
		h.body = append(h.body, string(b))
		h.mu.Unlock()
		w.WriteHeader(204)
	}))
	t.Cleanup(h.Close)
	return h
}

// Webhooks are settings: the owner adds one after a step-up and sees its
// secret once, a token with the permission needs no step-up, people
// without integration.view see nothing, and every change is audited.
func TestWebhookRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		recv := newHookReceiver(t)
		body := map[string]any{"name": "Ticket system", "url": recv.URL + "/hook", "events": []string{"call.record", "signin.failed"},
			"allowed_networks": []string{"127.0.0.1"}}
		if a := owner.do("POST", "/api/webhooks", body); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a session without step-up adds a webhook: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		made := owner.do("POST", "/api/webhooks", body).want(t, 201, "create").data()
		secret, _ := made["secret"].(string)
		hook := made["webhook"].(map[string]any)
		id := hook["id"].(string)
		if !strings.HasPrefix(secret, "whsec_") || hook["enabled"] != true || hook["department_id"] != "" {
			t.Fatalf("created %v", made)
		}
		got := owner.do("GET", "/api/webhooks/"+id, nil).want(t, 200, "get")
		if strings.Contains(string(got.raw), secret) || strings.Contains(string(got.raw), "secret") {
			t.Fatalf("the secret is answered again: %s", got.raw)
		}
		if a := owner.do("POST", "/api/webhooks", map[string]any{"name": "x", "url": "ftp://x", "events": []string{"call.record"}}); a.code() != "webhook_url_invalid" {
			t.Errorf("ftp: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/webhooks", map[string]any{"name": "x", "url": "https://x.example", "events": []string{"webhook.test"}}); a.code() != "webhook_events_invalid" {
			t.Errorf("webhook.test subscribed: %d %s", a.status, a.raw)
		}

		// the test button reaches the receiver and lands in the log
		d := owner.do("POST", "/api/webhooks/"+id+"/test", nil).want(t, 200, "test").data()
		if d["status"] != "succeeded" || d["test"] != true {
			t.Fatalf("test delivery %v", d)
		}
		recv.mu.Lock()
		n := len(recv.got)
		sig := ""
		if n > 0 {
			sig = recv.got[0].Get("X-NeoPBX-Signature")
		}
		recv.mu.Unlock()
		if n != 1 || !strings.HasPrefix(sig, "sha256=") {
			t.Fatalf("receiver got %d requests, signature %q", n, sig)
		}
		log := owner.do("GET", "/api/webhooks/"+id+"/deliveries", nil).want(t, 200, "deliveries")
		if len(log.items()) != 1 {
			t.Fatalf("log %s", log.raw)
		}
		owner.do("GET", "/api/webhooks/"+id+"/deliveries?status=lost", nil).want(t, 400, "bad status")
		one := owner.do("GET", "/api/webhooks/"+id+"/deliveries/"+d["id"].(string), nil).want(t, 200, "delivery").data()
		if one["request"].(map[string]any)["body"] == "" {
			t.Fatalf("delivery without its request: %v", one)
		}
		owner.do("POST", "/api/webhooks/"+id+"/deliveries/"+d["id"].(string)+"/redeliver", nil).want(t, 200, "redeliver")

		// a new secret, shown once
		rot := owner.do("POST", "/api/webhooks/"+id+"/secret", nil).want(t, 200, "rotate").data()
		if s2, _ := rot["secret"].(string); s2 == secret || !strings.HasPrefix(s2, "whsec_") {
			t.Fatalf("rotated %v", rot)
		}

		// a token with integration.edit changes it without a step-up
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "script", "permissions": []string{"integration.edit", "integration.view"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.95")
		script.bearer = tok
		upd := script.do("PATCH", "/api/webhooks/"+id, map[string]any{"enabled": false}).want(t, 200, "token updates").data()
		if upd["enabled"] != false || upd["name"] != "Ticket system" {
			t.Fatalf("update kept the other members? %v", upd)
		}

		// a manager without integration.view sees nothing
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "mira", dept, "manager")
		mira := s.login("mira", "mira-password", "192.0.2.30")
		mira.do("GET", "/api/webhooks", nil).want(t, 403, "manager lists")
		mira.do("GET", "/api/event-types", nil).want(t, 200, "manager reads the catalogue")

		types := owner.do("GET", "/api/event-types", nil).want(t, 200, "types")
		found := false
		for _, it := range types.items() {
			m := it.(map[string]any)
			if d, _ := m["description"].(string); d == "" || strings.HasPrefix(d, "server.events.") || m["example"] == nil {
				t.Errorf("%v has no description or example", m["type"])
			}
			if m["type"] == "call.record" {
				found = true
			}
		}
		if !found {
			t.Errorf("the catalogue lacks call.record with a description and an example: %s", types.raw)
		}

		script.do("DELETE", "/api/webhooks/"+id, nil).want(t, 200, "delete")
		owner.do("GET", "/api/webhooks/"+id, nil).want(t, 404, "gone")

		rows, _, err := auditlog.List(t.Context(), db, auditlog.Filter{Action: "webhook."}, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, r := range rows {
			seen[r.Action] = true
		}
		for _, a := range []string{"webhook.created", "webhook.tested", "webhook.redelivered", "webhook.secret_rotated", "webhook.updated", "webhook.deleted"} {
			if !seen[a] {
				t.Errorf("no audit entry %s (have %v)", a, seen)
			}
		}
	})
}
