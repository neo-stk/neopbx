package console

import (
	"maps"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Who may send the mood scores of calls to a webhook or a lookup provider
// (#2844): only who may see the recordings in every department it covers,
// where it sent them before and where it sends them then. Ines has the
// integrations and the calls everywhere, and the recordings of Support.
func TestOnlyWhoSeesTheRecordingsSendsTheirScores(t *testing.T) {
	for _, companies := range []bool{false, true} {
		t.Run(map[bool]string{false: "departments", true: "companies"}[companies], func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { onlyWhoSeesTheRecordings(t, db, companies) })
		})
	}
}

func onlyWhoSeesTheRecordings(t *testing.T, db *store.DB, companies bool) {
	s := newServer(t, db, nil)
	owner := s.setup()
	sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
	owner.stepUp(ownerPassword)
	if companies {
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
	}
	owner.do("POST", "/api/roles", map[string]any{"key": "integrations", "name": "Integrations", "base_role": "system_admin",
		"permissions": []string{"integration.view", "integration.edit", "call.view"}}).want(t, 201, "system role")
	owner.do("POST", "/api/roles", map[string]any{"key": "listener", "name": "Listener", "base_role": "user",
		"permissions": []string{"recording.view"}}).want(t, 201, "department role")
	account := s.addUser(owner, "ines", support, "listener")
	if _, err := db.Exec(t.Context(), `UPDATE accounts SET system_role = 'integrations' WHERE id = ?`, account); err != nil {
		t.Fatal(err)
	}
	ines := s.login("ines", "ines-password", "192.0.2.163")
	ines.stepUp("ines-password")
	mapping := map[string]any{"number_formats": []string{"e164"},
		"lookup":  map[string]any{"method": "GET", "path": "/contacts?phone={number}", "headers": []any{}, "content_type": "", "body": "", "answer": "json", "items": "contacts"},
		"contact": map[string]any{"id": "id", "name": "name", "numbers": []any{}, "fields": []any{}},
		"journal": map[string]any{"method": "POST", "path": "/calls", "headers": []any{}, "content_type": "application/json", "body": `{"mood":"{call.sentiment}"}`, "answer": "json", "items": ""}}
	for _, kind := range []struct {
		path string
		body func(department string) map[string]any
		id   func(a answer) string
		at   func(department string) map[string]any
	}{
		{"/api/webhooks", func(d string) map[string]any {
			return map[string]any{"name": "Hook" + d, "url": "https://hook.example/a", "events": []string{"call.record"}, "department_id": d, "send_sentiment": true}
		}, func(a answer) string { return a.data()["webhook"].(map[string]any)["id"].(string) },
			func(d string) map[string]any { return map[string]any{"department_id": d} }},
		{"/api/lookup/providers", func(d string) map[string]any {
			b := map[string]any{"name": "CRM" + d, "template": "custom", "base_url": "https://crm.example/a", "auth_kind": "none", "log_calls": true,
				"mapping": mapping, "send_sentiment": true, "department_ids": []string{}}
			if d != "" {
				b["department_ids"] = []string{d}
			}
			return b
		}, func(a answer) string { return a.data()["id"].(string) },
			func(d string) map[string]any { return map[string]any{"department_ids": []string{d}} }},
	} {
		t.Run(kind.path, func(t *testing.T) {
			refused := func(what string, a answer) {
				t.Helper()
				if a.status != 403 || a.code() != "sentiment_send_denied" {
					t.Errorf("%s: %d %s", what, a.status, a.raw)
				}
			}
			refused("a new one of every department", ines.do("POST", kind.path, kind.body("")))
			refused("a new one of Sales", ines.do("POST", kind.path, kind.body(sales)))
			hers := kind.path + "/" + kind.id(ines.do("POST", kind.path, kind.body(support)).want(t, 201, "a new one of Support"))
			refused("hers into Sales", ines.do("PATCH", hers, kind.at(sales)))
			b := kind.body(sales)
			b["send_sentiment"] = false
			off := kind.path + "/" + kind.id(ines.do("POST", kind.path, b).want(t, 201, "one of Sales without scores"))
			refused("turning them on", ines.do("PATCH", off, map[string]any{"send_sentiment": true}))
			theirs := kind.path + "/" + kind.id(owner.do("POST", kind.path, func() map[string]any { b := kind.body(sales); b["name"] = "Owner's"; return b }()).want(t, 201, "the owner's"))
			address := map[string]string{"/api/webhooks": "url", "/api/lookup/providers": "base_url"}[kind.path]
			refused("another address", ines.do("PATCH", theirs, map[string]any{address: "https://ines.example"}))
			refused("the owner's into Support", ines.do("PATCH", theirs, kind.at(support)))
			if kind.path == "/api/webhooks" {
				refused("a new secret", ines.do("POST", theirs+"/secret", nil))
			}
			if kind.path == "/api/lookup/providers" {
				// The same host, but another request or another account there
				elsewhere := maps.Clone(mapping)
				elsewhere["journal"] = map[string]any{"method": "POST", "path": "/ines", "content_type": "application/json", "body": `{"mood":"{call.sentiment}"}`, "answer": "json"}
				refused("another mapping", ines.do("PATCH", theirs, map[string]any{"mapping": elsewhere}))
				refused("another sign-in", ines.do("PATCH", theirs, map[string]any{"auth_kind": "bearer", "secret": "ines's own"}))
				ines.do("PATCH", theirs, map[string]any{"mapping": mapping, "timeout_ms": 1500, "cache_seconds": 10, "search_limit": 20}).want(t, 200, "the same mapping and other limits")
			}
			got := ines.do("PATCH", theirs, map[string]any{"name": "Renamed"}).want(t, 200, "another field").data()
			if got["send_sentiment"] != true {
				t.Errorf("after another field: %v", got["send_sentiment"])
			}
			if got := ines.do("PATCH", theirs, map[string]any{"send_sentiment": false}).want(t, 200, "turning them off").data(); got["send_sentiment"] != false {
				t.Errorf("after turning them off: %v", got["send_sentiment"])
			}
			refused("and on again", ines.do("PATCH", theirs, map[string]any{"send_sentiment": true}))
		})
	}
	var n int
	if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action IN ('webhook.updated', 'lookup_provider.updated') AND details LIKE '%send_sentiment%'`).Scan(&n); err != nil || n < 2 {
		t.Errorf("%d audit entries name the switch (%v)", n, err)
	}
	oauth := map[string]any{"name": "Signed in", "template": "custom", "base_url": "https://crm.example/o", "auth_kind": "oauth2", "secret": "x", "log_calls": true,
		"mapping": mapping, "send_sentiment": true, "department_ids": []string{sales}, "oauth": map[string]any{"grant": "authorization_code", "client_id": "neopbx",
			"authorize_url": "https://crm.example/authorize", "token_url": "https://crm.example/token"}}
	theirs := "/api/lookup/providers/" + owner.do("POST", "/api/lookup/providers", oauth).want(t, 201, "one with a sign-in").data()["id"].(string)
	for what, a := range map[string]answer{"signing in there": ines.do("POST", theirs+"/sign-in", nil),
		"another client": ines.do("PATCH", theirs, map[string]any{"oauth": map[string]any{"client_id": "ines"}})} {
		if a.status != 403 || a.code() != "sentiment_send_denied" {
			t.Errorf("%s: %d %s", what, a.status, a.raw)
		}
	}
	if a := owner.do("POST", "/api/lookup/providers", map[string]any{"name": "NeoDesk", "template": "neodesk", "base_url": "https://desk.example", "secret": "x",
		"send_sentiment": true}); a.status != 400 || a.code() != "lookup_sentiment_unmapped" {
		t.Errorf("a mapping without the value: %d %s", a.status, a.raw)
	}
}
