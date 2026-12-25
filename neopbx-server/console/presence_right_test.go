package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// statusFlow is a flow that asks for the state of each extension.
func statusFlow(extensions ...string) map[string]any {
	node := func(id, typ string, cfg map[string]any) map[string]any {
		return map[string]any{"id": id, "type": typ, "label": "", "x": 0, "y": 0, "config": cfg}
	}
	nodes, edges, from := []any{node("start", "start", map[string]any{})}, []any{}, "start"
	for i, x := range extensions {
		id := "state" + string(rune('a'+i))
		nodes = append(nodes, node(id, "extension_status", map[string]any{"extension_id": x, "variable": "state"}))
		edges = append(edges, map[string]any{"from": from, "port": "next", "to": id})
		from = id
	}
	nodes = append(nodes, node("bye", "disconnect", map[string]any{"prompts": []any{map[string]any{"prompt": "general.goodbye"}}}))
	edges = append(edges, map[string]any{"from": from, "port": "next", "to": "bye"})
	return map[string]any{"format": callflows.Format, "version": 1, "variables": []any{map[string]any{"name": "state", "type": "string"}},
		"nodes": nodes, "edges": edges}
}

// What a person does reaches who may see it (#2629): their status, the steps
// of a call flow that ask for it, and a webhook while its maker may see it.
func TestWhatAPersonDoesReachesWhoMaySeeIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		var hooks *webhooks.Service
		s := newServerWith(t, db, nil, func(o *Options) {
			var err error
			if hooks, err = NewWebhooks(o.Store, o.Secret, o.Config); err != nil {
				t.Fatal(err)
			}
			o.Webhooks = hooks
		})
		go hooks.Run(t.Context())
		owner := s.setup()
		sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
		owner.stepUp(ownerPassword)
		rights := []string{"extension.view", "status.edit", "callflow.view", "callflow.edit", "integration.view", "integration.edit"}
		owner.do("POST", "/api/roles", map[string]any{"key": "desk", "name": "Desk", "base_role": "system_admin", "permissions": rights}).want(t, 201, "role")
		id := s.addUser(owner, "dana", support, "user")
		owner.do("PUT", "/api/users/"+id+"/system-role", map[string]any{"role": "desk"}).want(t, 200, "dana's role")
		ext := func(number, department string) string {
			return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": number, "department_id": department}).
				want(t, 201, number).data()["id"].(string)
		}
		away, near := ext("301", sales), ext("302", support)
		dana := s.login("dana", "dana-password", "192.0.2.41")

		// She sees her own department, and Sales only with presence.view
		if a := dana.do("GET", "/api/extensions/"+away+"/status", nil); a.status != 403 || !strings.Contains(string(a.raw), "presence.view") {
			t.Errorf("the status of a person she does not see: %d %s", a.status, a.raw)
		}
		dana.do("GET", "/api/extensions/"+near+"/status", nil).want(t, 200, "a status of her own department")
		dana.do("PUT", "/api/extensions/"+away+"/status", map[string]any{"status": "away"}).want(t, 200, "status.edit still sets it")

		// A flow may newly ask only for a state its editor sees; what it asks
		// for already stays
		made := owner.do("POST", "/api/call-flows", map[string]any{"number": "310", "name": "Night", "department_id": support, "document": statusFlow(away)}).
			want(t, 201, "the owner's flow").data()["id"].(string)
		flow := "/api/call-flows/" + made + "/draft"
		dana.do("PUT", flow, map[string]any{"document": statusFlow(away, near)}).want(t, 200, "one more she sees")
		other := ext("303", sales)
		for what, a := range map[string]answer{
			"a draft":  dana.do("PUT", flow, map[string]any{"document": statusFlow(away, other)}),
			"a flow":   dana.do("POST", "/api/call-flows", map[string]any{"number": "311", "name": "Day", "department_id": support, "document": statusFlow(other)}),
			"a second": dana.do("POST", "/api/call-flows", map[string]any{"number": "312", "name": "Copy", "department_id": support, "document": statusFlow(away)}),
		} {
			if a.status != 403 || a.code() != "call_flow_extension_status_not_allowed" {
				t.Errorf("%s that newly asks for the state of somebody she does not see: %d %s", what, a.status, a.raw)
			}
		}

		// Bringing back an old version asks for what the live one does not
		owner.do("POST", "/api/call-flows/"+made+"/publish", map[string]any{}).want(t, 200, "version 1 with both")
		owner.do("PUT", flow, map[string]any{"document": statusFlow(near)}).want(t, 200, "without the other")
		owner.do("POST", "/api/call-flows/"+made+"/publish", map[string]any{}).want(t, 200, "version 2")
		for _, what := range []string{"publish", "restore"} {
			path := "/api/call-flows/" + made + "/versions/1/" + what
			if a := dana.do("POST", path, map[string]any{}); a.status != 403 || a.code() != "call_flow_extension_status_not_allowed" {
				t.Errorf("%s of a version with somebody she does not see: %d %s", what, a.status, a.raw)
			}
			owner.do("POST", path, map[string]any{}).want(t, 200, "the owner's "+what)
			owner.do("PUT", flow, map[string]any{"document": statusFlow(near)}).want(t, 200, "back")
			owner.do("POST", "/api/call-flows/"+made+"/publish", map[string]any{}).want(t, 200, "live again")
		}

		// Her webhook gets presence events while she has the right
		give := func(perms ...string) {
			owner.do("PUT", "/api/roles/desk/permissions", map[string]any{"permissions": append(perms, rights...)}).want(t, 200, "rights")
			// The service keeps a maker's rights for a few seconds
			hooks.Changed()
		}
		give("presence.view")
		dana.stepUp("dana-password")
		recv := newHookReceiver(t)
		hook := "/api/webhooks/" + dana.do("POST", "/api/webhooks", map[string]any{"name": "Wallboard", "url": recv.URL + "/p",
			"events": []string{webhooks.TypePresence}, "allowed_networks": []string{"127.0.0.1"}}).
			want(t, 201, "her webhook").data()["webhook"].(map[string]any)["id"].(string)
		stopped := func(c *client) any { return c.do("GET", hook, nil).want(t, 200, "webhook").data()["presence_stopped"] }
		if stopped(owner) != false {
			t.Error("a webhook whose maker sees everybody gets no presence events")
		}
		hooks.Emit(t.Context(), webhooks.TypePresence, sales, map[string]any{"extension": "first"})
		waitUpTo(t, 15*time.Second, "the first event", func() bool { return strings.Contains(received(recv), "first") })
		give()
		if stopped(owner) != true {
			t.Error("the webhook goes on after its maker lost the right")
		}
		hooks.Emit(t.Context(), webhooks.TypePresence, sales, map[string]any{"extension": "second"})
		hooks.Step(t.Context(), nil, nil)
		// The owner saves it as it is and it goes by the owner from now on
		owner.do("PATCH", hook, map[string]any{}).want(t, 200, "the owner saves it")
		if stopped(owner) != false {
			t.Error("the webhook stays stopped after the owner saved it")
		}
		// One nobody is known for goes on until somebody saves it, and stops
		// when that is somebody without the right
		if _, err := db.Exec(t.Context(), `UPDATE webhooks SET presence_by = NULL`); err != nil {
			t.Fatal(err)
		}
		if stopped(owner) != false {
			t.Error("a webhook without a known maker stopped by itself")
		}
		dana.do("PATCH", hook, map[string]any{"name": "Board"}).want(t, 200, "she saves it")
		if stopped(owner) != true {
			t.Error("a webhook without a known maker goes on after somebody without the right saved it")
		}
		owner.do("PATCH", hook, map[string]any{}).want(t, 200, "the owner saves it again")
		hooks.Emit(t.Context(), webhooks.TypePresence, sales, map[string]any{"extension": "third"})
		waitUpTo(t, 15*time.Second, "the third event", func() bool { return strings.Contains(received(recv), "third") })
		if strings.Contains(received(recv), "second") {
			t.Error("an event reached the webhook while its maker lacked the right")
		}
	})
}
