package console

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The routes of the call flow designer, through the whole pipeline.

func flowDoc(t *testing.T, owner *client, id string) map[string]any {
	t.Helper()
	return owner.do("GET", "/api/call-flows/"+id, nil).want(t, 200, "flow").data()["draft"].(map[string]any)
}

func TestCallFlowRoutesKeepDraftsVersionsAndSecrets(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		created := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Front desk", "template": "menu"}).
			want(t, 201, "create").data()
		id := created["id"].(string)
		if created["published_version"] != float64(0) || created["draft_changed"] != true || len(created["findings"].([]any)) != 0 {
			t.Fatalf("created %v", created)
		}
		if a := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Twice"}); a.status != 409 || a.code() != "number_taken" {
			t.Errorf("a taken number: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/call-flows", map[string]any{"number": "702", "name": "X", "template": "none"}); a.code() != "call_flow_template_not_found" {
			t.Errorf("a template that does not exist: %d %s", a.status, a.raw)
		}
		// A draft with an unreachable node is saved, with its finding in
		// the request's language.
		draft := flowDoc(t, owner, id)
		nodes := draft["nodes"].([]any)
		draft["nodes"] = append(nodes, map[string]any{"id": "lost", "type": "disconnect", "label": "", "x": 0, "y": 0, "config": map[string]any{}})
		saved := owner.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": draft}).want(t, 200, "save").data()
		fs := saved["findings"].([]any)
		if len(fs) != 1 {
			t.Fatalf("findings %v", fs)
		}
		f := fs[0].(map[string]any)
		if f["code"] != "unreachable" || f["node_id"] != "lost" || f["severity"] != "error" || f["message"] == "" ||
			strings.HasPrefix(f["message"].(string), "server.") {
			t.Fatalf("finding %v", f)
		}
		if a := owner.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{}); a.status != 422 || a.code() != "call_flow_has_problems" {
			t.Fatalf("a draft with errors was published: %d %s", a.status, a.raw)
		}
		// Open outputs are named as the designer labels them, not by
		// their ids.
		open := map[string]any{}
		for k, v := range draft {
			open[k] = v
		}
		open["nodes"] = nodes
		var kept []any
		for _, e := range draft["edges"].([]any) {
			if p := e.(map[string]any)["port"]; p != "invalid" && p != "1" {
				kept = append(kept, e)
			}
		}
		open["edges"] = kept
		var said []string
		for _, f := range owner.do("POST", "/api/call-flows/check", map[string]any{"document": open, "flow_id": id}).want(t, 200, "open ports").data()["findings"].([]any) {
			if f := f.(map[string]any); f["code"] == "port_unconnected" {
				said = append(said, f["message"].(string))
			}
		}
		if len(said) != 2 || !strings.Contains(strings.Join(said, " "), "output Key 1 leads") ||
			!strings.Contains(strings.Join(said, " "), "output Invalid leads") {
			t.Errorf("open ports said %q", said)
		}
		// A document that is no call flow at all is refused.
		if a := owner.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": map[string]any{"nodes": "x"}}); a.code() != "call_flow_document_invalid" {
			t.Errorf("a broken document: %d %s", a.status, a.raw)
		}
		draft["nodes"] = nodes
		owner.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": draft}).want(t, 200, "fix")
		pub := owner.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{"note": "First"}).want(t, 200, "publish").data()
		if pub["version"] != float64(1) {
			t.Fatalf("published %v", pub)
		}
		if g := owner.do("GET", "/api/call-flows/"+id, nil).want(t, 200, "after publish").data(); g["draft_changed"] != false || g["published_version"] != float64(1) {
			t.Fatalf("after the publish %v", g)
		}
		// A second version, then back to the first.
		draft["time_zone"] = "Europe/Berlin"
		owner.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": draft}).want(t, 200, "change")
		owner.do("POST", "/api/call-flows/"+id+"/publish", nil).want(t, 200, "second")
		back := owner.do("POST", "/api/call-flows/"+id+"/versions/1/publish", map[string]any{"note": "Back"}).want(t, 200, "rollback").data()
		if back["version"] != float64(3) {
			t.Fatalf("rollback %v", back)
		}
		versions := owner.do("GET", "/api/call-flows/"+id+"/versions", nil).want(t, 200, "versions").items()
		if len(versions) != 3 || versions[0].(map[string]any)["note"] != "Back" || versions[0].(map[string]any)["published_by"] != "olivia" {
			t.Fatalf("versions %v", versions)
		}
		v2 := owner.do("GET", "/api/call-flows/"+id+"/versions/2", nil).want(t, 200, "version").data()
		if v2["document"].(map[string]any)["time_zone"] != "Europe/Berlin" {
			t.Fatalf("version 2 %v", v2)
		}
		restored := owner.do("POST", "/api/call-flows/"+id+"/versions/1/restore", nil).want(t, 200, "restore").data()
		if restored["draft"].(map[string]any)["time_zone"] != "" {
			t.Fatalf("restored %v", restored["draft"])
		}
		if a := owner.do("GET", "/api/call-flows/"+id+"/versions/9", nil); a.status != 404 || a.code() != "call_flow_version_not_found" {
			t.Errorf("a version that does not exist: %d %s", a.status, a.raw)
		}
		// Secrets: the value goes in and never comes out.
		// No request names it, so it needs a host (#587).
		if a := owner.do("PUT", "/api/call-flows/"+id+"/secrets/api_key", map[string]any{"value": "very-secret-1f"}); a.status != 400 || a.code() != "call_flow_secret_host" {
			t.Errorf("a secret without a host: %d %s", a.status, a.raw)
		}
		owner.do("PUT", "/api/call-flows/"+id+"/secrets/api_key", map[string]any{"value": "very-secret-1f", "host": "CRM.example:443"}).want(t, 200, "secret")
		list := owner.do("GET", "/api/call-flows/"+id+"/secrets", nil).want(t, 200, "secrets")
		if strings.Contains(string(list.raw), "very-secret") || len(list.items()) != 1 || list.items()[0].(map[string]any)["host"] != "crm.example" {
			t.Fatalf("secrets %s", list.raw)
		}
		if a := owner.do("PUT", "/api/call-flows/"+id+"/secrets/Bad-Name", map[string]any{"value": "x"}); a.code() != "call_flow_secret_invalid" {
			t.Errorf("a bad secret name: %d %s", a.status, a.raw)
		}
		// A test run of the draft: the caller presses 1 and goes to 200.
		run := owner.do("POST", "/api/call-flows/"+id+"/test", map[string]any{"script": map[string]any{"inputs": []string{"1"}}}).
			want(t, 200, "test").data()
		if run["result"] != "transfer" || !strings.Contains(string(mustJSON(t, run["path"])), `"sales"`) {
			t.Fatalf("run %v", run)
		}
		if a := owner.do("POST", "/api/call-flows/"+id+"/test", map[string]any{"script": map[string]any{"inputs": []string{"x"}}}); a.code() != "call_flow_test_script_invalid" {
			t.Errorf("a bad script: %d %s", a.status, a.raw)
		}
		// The check, the catalogue, the schema and the templates.
		chk := owner.do("POST", "/api/call-flows/check", map[string]any{"document": map[string]any{"format": callflows.Format,
			"version": 1, "nodes": []any{}, "edges": []any{}}}).want(t, 200, "check").data()
		if !strings.Contains(string(mustJSON(t, chk)), `"no_start"`) {
			t.Fatalf("check %v", chk)
		}
		cat := owner.do("GET", "/api/call-flows/components", nil).want(t, 200, "components").data()
		if len(cat["components"].([]any)) != len(callflows.Components) || len(cat["functions"].([]any)) == 0 {
			t.Fatalf("catalogue %v", cat)
		}
		if sch := owner.do("GET", "/api/call-flows/schema", nil).want(t, 200, "schema").data(); sch["$id"] != callflows.SchemaID {
			t.Fatalf("schema %v", sch["$id"])
		}
		if tpl := owner.do("GET", "/api/call-flows/templates", nil).want(t, 200, "templates").items(); len(tpl) != len(callflows.Templates()) {
			t.Fatalf("templates %v", tpl)
		}
		// The settings need a step-up from a browser session.
		if a := owner.do("PATCH", "/api/call-flows/settings", map[string]any{"allow_http": true}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("settings without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		set := owner.do("PATCH", "/api/call-flows/settings", map[string]any{"allow_http": true, "allowed_networks": []string{"10.20.0.0/16"}}).
			want(t, 200, "settings").data()
		if set["allow_http"] != true || set["allowed_networks"].([]any)[0] != "10.20.0.0/16" {
			t.Fatalf("settings %v", set)
		}
		if a := owner.do("PATCH", "/api/call-flows/settings", map[string]any{"allowed_networks": []string{"nonsense"}}); a.code() != "call_flow_settings_invalid" {
			t.Errorf("a bad network: %d %s", a.status, a.raw)
		}
		// The number space names the flow, and it is a destination.
		if got := owner.do("GET", "/api/numbers/700", nil).want(t, 200, "number"); !strings.Contains(string(got.raw), "Front desk") {
			t.Errorf("the number space does not name the flow: %s", got.raw)
		}
		owner.do("PATCH", "/api/call-flows/"+id, map[string]any{"name": "Reception", "number": "701"}).want(t, 200, "update")
		owner.do("DELETE", "/api/call-flows/"+id+"/secrets/api_key", nil).want(t, 200, "delete secret")
		owner.do("DELETE", "/api/call-flows/"+id, nil).want(t, 200, "delete")
		if a := owner.do("GET", "/api/call-flows/"+id, nil); a.status != 404 || a.code() != "call_flow_not_found" {
			t.Errorf("after the delete: %d %s", a.status, a.raw)
		}
		log := owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit")
		for _, action := range []string{"call_flow.created", "call_flow.draft_saved", "call_flow.published", "call_flow.rolled_back",
			"call_flow.version_restored", "call_flow.secret_set", "call_flow.secret_deleted", "call_flow.tested",
			"call_flow.settings_updated", "call_flow.updated", "call_flow.deleted"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		if strings.Contains(string(log.raw), "very-secret") {
			t.Error("the secret's value is in the audit log")
		}
	})
}

// The check of a draft warns about a transfer to a destination whose own
// way on sends the call back to the flow: a ring group when nobody
// answers, a menu's key, a queue's timeout, a route point's fallback, a
// voicemail box's operator, an extension's forwarding, and chains of
// them (#1267). A destination that ends elsewhere gets no warning.
func TestCallFlowCheckWarnsAboutRoundsThroughOtherDestinations(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		id := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Front desk"}).want(t, 201, "flow").data()["id"].(string)
		flow := map[string]any{"kind": "call_flow", "id": id}
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Uma"}).want(t, 201, "extension").data()["id"].(string)
		quiet := owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Desk"}).want(t, 201, "extension").data()["id"].(string)
		owner.do("POST", "/api/extensions/"+ext+"/forwarding/exceptions", map[string]any{"caller_pattern": "anonymous",
			"destination": flow}).want(t, 201, "exception")
		group := owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Sales",
			"no_answer_destination": flow}).want(t, 201, "ring group").data()["id"].(string)
		menu := owner.do("POST", "/api/ivr-menus", map[string]any{"number": "500", "name": "Main menu",
			"options": []any{map[string]any{"key": "1", "action": "destination", "destination": flow}}}).want(t, 201, "menu").data()["id"].(string)
		chain := owner.do("POST", "/api/ring-groups", map[string]any{"number": "601", "name": "Support",
			"no_answer_destination": map[string]any{"kind": "ivr_menu", "id": menu}}).want(t, 201, "ring group").data()["id"].(string)
		queue := owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "Support",
			"timeout_destination": flow}).want(t, 201, "queue").data()["id"].(string)
		point := owner.do("POST", "/api/route-points", map[string]any{"number": "250", "name": "Hotline",
			"fallback": flow}).want(t, 201, "route point").data()["id"].(string)
		box := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "610", "name": "Shared messages",
			"members": []string{quiet}}).want(t, 201, "voicemail box").data()["id"].(string)
		owner.do("PATCH", "/api/voicemail/boxes/"+box, map[string]any{"operator": flow}).want(t, 200, "operator")
		ends := owner.do("POST", "/api/ring-groups", map[string]any{"number": "602", "name": "Back office",
			"no_answer_destination": map[string]any{"kind": "extension", "id": quiet}}).want(t, 201, "ring group").data()["id"].(string)
		for _, tc := range []struct {
			kind, id string
			want     bool
		}{
			{"ring_group", group, true}, {"ivr_menu", menu, true}, {"ring_group", chain, true}, {"queue", queue, true},
			{"route_point", point, true}, {"voicemail", box, true}, {"extension", ext, true},
			{"ring_group", ends, false}, {"extension", quiet, false},
		} {
			doc := map[string]any{"format": callflows.Format, "version": 1,
				"nodes": []any{
					map[string]any{"id": "start", "type": "start", "label": "", "x": 0, "y": 0, "config": map[string]any{}},
					map[string]any{"id": "on", "type": "transfer", "label": "", "x": 0, "y": 0, "config": map[string]any{"target": "destination",
						"destination": map[string]any{"kind": tc.kind, "id": tc.id}}},
				},
				"edges": []any{map[string]any{"from": "start", "port": "next", "to": "on"}}}
			chk := owner.do("POST", "/api/call-flows/check", map[string]any{"document": doc, "flow_id": id}).want(t, 200, "check").data()
			got := false
			for _, f := range chk["findings"].([]any) {
				f := f.(map[string]any)
				if f["code"] == "transfer_round" && f["node_id"] == "on" {
					got = true
				}
			}
			if got != tc.want {
				t.Errorf("a transfer to %s %s: findings %v", tc.kind, tc.id, chk["findings"])
			}
		}
	})
}

// Every owner of onward destination columns is a destination kind, so a
// misspelt kind does not leave its record's way on unchecked.
func TestEveryOnwardOwnerIsADestinationKind(t *testing.T) {
	kinds := calling.DestinationKinds()
	n := 0
	for _, c := range calling.RegisteredDestinationColumns() {
		if c.Owner == "" {
			continue
		}
		n++
		if !slices.Contains(kinds, c.Owner) {
			t.Errorf("%s.%s names the owner %q, which is no destination kind", c.Table, c.KindColumn, c.Owner)
		}
	}
	if n == 0 {
		t.Error("no column names an owner")
	}
}

func TestCallFlowRoutesKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.172")
		other := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Head office"}).want(t, 201, "owner").data()["id"].(string)
		for _, req := range []struct{ method, path string }{
			{"GET", "/api/call-flows/" + other}, {"PATCH", "/api/call-flows/" + other}, {"DELETE", "/api/call-flows/" + other},
			{"GET", "/api/call-flows/" + other + "/versions"}, {"POST", "/api/call-flows/" + other + "/publish"},
			{"GET", "/api/call-flows/" + other + "/secrets"}, {"POST", "/api/call-flows/" + other + "/test"},
			{"PUT", "/api/call-flows/" + other + "/draft"}, {"GET", "/api/call-flows/" + other + "/versions/1"},
			{"POST", "/api/call-flows/" + other + "/versions/1/publish"}, {"POST", "/api/call-flows/" + other + "/versions/1/restore"},
			{"POST", "/api/call-flows/" + other + "/call-me"}, {"GET", "/api/call-flows/" + other + "/figures"},
		} {
			var body any
			if req.method == "PATCH" {
				body = map[string]any{"name": "Taken over"}
			}
			if a := gina.do(req.method, req.path, body); a.status != 404 {
				t.Errorf("%s %s of another department: %d %s", req.method, req.path, a.status, a.raw)
			}
		}
		if a := gina.do("POST", "/api/call-flows", map[string]any{"number": "702", "name": "Elsewhere"}); a.status != 403 {
			t.Errorf("a flow in the default department: %d %s", a.status, a.raw)
		}
		// The check answers for a department the person reaches only: its
		// findings tell which extensions and destinations exist there.
		doc := map[string]any{"format": callflows.Format, "version": 1, "nodes": []any{}, "edges": []any{}}
		if a := gina.do("POST", "/api/call-flows/check", map[string]any{"document": doc}); a.status != 400 || a.code() != "department_invalid" {
			t.Errorf("a check in the default department: %d %s", a.status, a.raw)
		}
		gina.do("POST", "/api/call-flows/check", map[string]any{"document": doc, "department_id": sales}).want(t, 200, "check in own department")
		own := gina.do("POST", "/api/call-flows", map[string]any{"number": "310", "name": "Sales line", "department_id": sales}).
			want(t, 201, "own").data()["id"].(string)
		child := map[string]any{"format": callflows.Format, "version": 1, "nodes": []any{
			map[string]any{"id": "start", "type": "start", "config": map[string]any{}},
			map[string]any{"id": "child", "type": "sub_flow", "config": map[string]any{"flow_id": other}},
			map[string]any{"id": "end", "type": "disconnect", "config": map[string]any{}},
		}, "edges": []any{
			map[string]any{"from": "start", "port": "next", "to": "child"},
			map[string]any{"from": "child", "port": "done", "to": "end"},
			map[string]any{"from": "child", "port": "error", "to": "end"},
		}}
		checked := gina.do("POST", "/api/call-flows/check", map[string]any{"document": child, "flow_id": own}).want(t, 200, "check child")
		if !strings.Contains(string(checked.raw), "flow_invalid") {
			t.Errorf("foreign child accepted: %s", checked.raw)
		}
		gina.do("PUT", "/api/call-flows/"+own+"/draft", map[string]any{"document": child}).want(t, 422, "save foreign child")
		if list := gina.do("GET", "/api/call-flows", nil).want(t, 200, "list").items(); len(list) != 1 {
			t.Errorf("the group admin lists %v", list)
		}
		// The settings of every flow's requests belong to the server.
		if a := gina.do("GET", "/api/call-flows/settings", nil); a.status != 403 {
			t.Errorf("a department role read the request settings: %d %s", a.status, a.raw)
		}
		gina.do("DELETE", "/api/call-flows/"+own, nil).want(t, 200, "delete own")
	})
}

// A try asks the office hours the flow names for their state, so it must
// not run with office hours of another company: their state would tell
// when that company is open. The check refuses them first.
func TestCallFlowTryReadsOnlyItsOwnCompanysOfficeHours(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		alpha, beta := s.department(owner, "Alpha"), s.department(owner, "Beta")
		hours := func(dept string) string {
			return owner.do("POST", "/api/schedules", map[string]any{"name": "Hours " + dept, "department_id": dept,
				"time_zone": "Europe/Berlin"}).want(t, 201, "schedule").data()["id"].(string)
		}
		own, foreign := hours(alpha), hours(beta)
		if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		id := owner.do("POST", "/api/call-flows", map[string]any{"number": "720", "name": "Alpha line", "department_id": alpha}).
			want(t, 201, "create").data()["id"].(string)
		try := func(schedule string) answer {
			doc := map[string]any{"format": callflows.Format, "version": 1, "variables": []any{},
				"nodes": []any{
					map[string]any{"id": "start", "type": "start", "label": "", "x": 0, "y": 0, "config": map[string]any{}},
					map[string]any{"id": "hours", "type": "office_hours", "label": "", "x": 0, "y": 0,
						"config": map[string]any{"schedule_id": schedule}},
					map[string]any{"id": "bye", "type": "disconnect", "label": "", "x": 0, "y": 0, "config": map[string]any{"prompts": []any{}}},
				},
				"edges": []any{
					map[string]any{"from": "start", "port": "next", "to": "hours"},
					map[string]any{"from": "hours", "port": "open", "to": "bye"}, map[string]any{"from": "hours", "port": "closed", "to": "bye"},
					map[string]any{"from": "hours", "port": "break", "to": "bye"}, map[string]any{"from": "hours", "port": "holiday", "to": "bye"},
				}}
			owner.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": doc}).want(t, 200, "save")
			return owner.do("POST", "/api/call-flows/"+id+"/test", map[string]any{"script": map[string]any{}})
		}
		try(own).want(t, 200, "a try with the company's own office hours")
		flows, err := callflows.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		flowID, _ := strconv.ParseInt(id, 10, 64)
		if _, err := flows.DraftRunning(t.Context(), flowID); err != nil {
			t.Fatal(err)
		}
		if a := try(foreign); a.status != 422 || a.code() != "call_flow_has_problems" {
			t.Errorf("a try with another company's office hours: %d %s", a.status, a.raw)
		}
		if _, err := flows.DraftRunning(t.Context(), flowID); err != callflows.ErrDraftHasProblems {
			t.Errorf("phone draft accepted foreign schedule: %v", err)
		}
		foreignExt := owner.do("POST", "/api/extensions", map[string]any{"department_id": beta, "number": "307", "name": "Reception"}).want(t, 201, "extension").data()["id"]
		document := flowDoc(t, owner, id)
		document["variables"] = []any{map[string]any{"name": "state", "type": "string"}}
		step := document["nodes"].([]any)[1].(map[string]any)
		step["type"], step["config"] = "extension_status", map[string]any{"extension_id": foreignExt, "variable": "state"}
		document["edges"] = []any{map[string]any{"from": "start", "port": "next", "to": "hours"}, map[string]any{"from": "hours", "port": "next", "to": "bye"}}
		owner.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": document}).want(t, 200, "save extension draft")
		if _, err := flows.DraftRunning(t.Context(), flowID); err != callflows.ErrDraftHasProblems {
			t.Errorf("phone draft accepted foreign extension: %v", err)
		}
	})
}

// Every refusal and every finding has a text in English, the source of
// every other language file.
func TestEveryCallFlowRefusalAndFindingHasAText(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("static", "files", "lang", "en.json"))
	if err != nil {
		t.Fatal(err)
	}
	var en struct {
		APIErrors map[string]string `json:"api_errors"`
		Server    struct {
			CallFlows struct {
				Problem map[string]string `json:"problem"`
			} `json:"callflows"`
		} `json:"server"`
	}
	if err := json.Unmarshal(raw, &en); err != nil {
		t.Fatal(err)
	}
	for _, p := range callflows.Refusals {
		if en.APIErrors[p.Code] == "" {
			t.Errorf("api_errors.%s has no English text", p.Code)
		}
	}
	for _, code := range append(append([]string{}, callflows.FindingCodes...), expr.Codes...) {
		if en.Server.CallFlows.Problem[code] == "" {
			t.Errorf("server.callflows.problem.%s has no English text", code)
		}
	}
}

// A voice menu becomes a call flow on a number of its own (#956): it is
// published when it checks clean, says what it leaves out, and takes over
// the numbers that sent calls to the menu when asked. A dry run says what
// the flow would leave out and makes nothing; the numbers move only when
// the request names exactly that (P100, #1387). Someone who cannot see
// the menu gets 404.
func TestACallFlowIsMadeFromAVoiceMenu(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.173")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Reception"}).want(t, 201, "extension").data()["id"].(string)
		menu := owner.do("POST", "/api/ivr-menus", map[string]any{"number": "500", "name": "Main menu", "direct_dial": true,
			"options": []any{map[string]any{"key": "1", "action": "destination", "destination": map[string]any{"kind": "extension", "id": ext}}}}).
			want(t, 201, "menu").data()["id"].(string)
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
		did := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125300", "trunk_id": trunk,
			"destination": map[string]any{"kind": "ivr_menu", "id": menu}}).want(t, 201, "number").data()["id"].(string)
		if a := gina.do("POST", "/api/call-flows/from-menu", map[string]any{"menu_id": menu, "number": "310", "department_id": sales}); a.status != 404 {
			t.Errorf("a menu of another department: %d %s", a.status, a.raw)
		}
		kept := owner.do("POST", "/api/call-flows/from-menu", map[string]any{"menu_id": menu, "number": "701"}).want(t, 201, "without moving").data()
		if kept["moved"] != float64(0) || kept["published"] != true {
			t.Errorf("without moving %v", kept)
		}
		dry := owner.do("POST", "/api/call-flows/from-menu", map[string]any{"menu_id": menu, "dry_run": true}).want(t, 200, "dry run").data()
		if dry["id"] != "" || dry["published"] != true || len(dry["left"].([]any)) != 1 || dry["left"].([]any)[0] != "direct_dial" {
			t.Errorf("dry run %v", dry)
		}
		if list := owner.do("GET", "/api/call-flows", nil).want(t, 200, "list").items(); len(list) != 1 {
			t.Errorf("a dry run made a flow: %v", list)
		}
		for _, accept := range [][]string{nil, {}, {"back"}, {"direct_dial", "back"}} {
			if a := owner.do("POST", "/api/call-flows/from-menu", map[string]any{"menu_id": menu, "number": "702", "move_numbers": true,
				"accept_left": accept}); a.status != 409 || a.code() != "call_flow_menu_left_out" {
				t.Errorf("moving with %v accepted: %d %s", accept, a.status, a.raw)
			}
		}
		if dest := owner.do("GET", "/api/dids/"+did, nil).want(t, 200, "number").data()["destination"].(map[string]any); dest["kind"] != "ivr_menu" {
			t.Errorf("a refused move moved the number: %v", dest)
		}
		made := owner.do("POST", "/api/call-flows/from-menu", map[string]any{"menu_id": menu, "number": "702", "move_numbers": true,
			"accept_left": []string{"direct_dial"}}).want(t, 201, "from menu").data()
		id := made["id"].(string)
		if made["published"] != true || made["moved"] != float64(1) || len(made["left"].([]any)) != 1 || made["left"].([]any)[0] != "direct_dial" {
			t.Fatalf("made %v", made)
		}
		flow := owner.do("GET", "/api/call-flows/"+id, nil).want(t, 200, "flow").data()
		if flow["name"] != "Main menu" || flow["published_version"] != float64(1) {
			t.Errorf("the flow %v", flow)
		}
		dest := owner.do("GET", "/api/dids/"+did, nil).want(t, 200, "number").data()["destination"].(map[string]any)
		if dest["kind"] != "call_flow" || dest["id"] != id {
			t.Errorf("the number now sends calls to %v", dest)
		}
		// The menu stays
		owner.do("GET", "/api/ivr-menus/"+menu, nil).want(t, 200, "menu stays")
		local := owner.do("POST", "/api/ivr-menus", map[string]any{"number": "501", "name": "Local", "options": []any{map[string]any{"key": "1", "action": "end_call"}}}).want(t, 201, "local menu").data()["id"].(string)
		line := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125301", "trunk_id": trunk, "destination": map[string]any{"kind": "ivr_menu", "id": local}}).want(t, 201, "local line").data()["id"].(string)
		if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		copy := owner.do("POST", "/api/call-flows/from-menu", map[string]any{"menu_id": local, "department_id": sales, "number": "311", "move_numbers": true}).want(t, 201, "copy to another company").data()
		if copy["published"] != true || copy["moved"] != float64(0) || copy["skipped"] != float64(1) {
			t.Errorf("cross-company move: %v", copy)
		}
		keptLine := owner.do("GET", "/api/dids/"+line, nil).want(t, 200, "kept line").data()["destination"].(map[string]any)
		if keptLine["kind"] != "ivr_menu" || keptLine["id"] != local {
			t.Errorf("number lost its route: %v", keptLine)
		}
	})
}

// Call me rings one's own extension and runs the draft; it needs an
// extension and the phone system. The figures count the flow's calls of
// the last 7 or 30 days (#954).
func TestACallFlowsDraftIsCalledAndItsCallsCounted(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		id := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Head office"}).want(t, 201, "flow").data()["id"].(string)
		if a := owner.do("POST", "/api/call-flows/"+id+"/call-me", nil); a.status != 409 || a.code() != "no_extension" {
			t.Errorf("call me without an extension: %d %s", a.status, a.raw)
		}
		me := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Olivia Example", "account_id": me}).want(t, 201, "extension")
		if a := owner.do("POST", "/api/call-flows/"+id+"/call-me", nil); a.status != 409 || a.code() != "asterisk_off" {
			t.Errorf("call me without the phone system: %d %s", a.status, a.raw)
		}
		for q, days := range map[string]float64{"": 7, "?days=30": 30} {
			f := owner.do("GET", "/api/call-flows/"+id+"/figures"+q, nil).want(t, 200, "figures"+q).data()
			if f["days"] != days || f["calls"] != float64(0) {
				t.Errorf("figures%s: %v", q, f)
			}
		}
		if a := owner.do("GET", "/api/call-flows/"+id+"/figures?days=5", nil); a.status != 400 || a.code() != "filter_invalid" {
			t.Errorf("figures of 5 days: %d %s", a.status, a.raw)
		}
	})
}

// Two people editing one flow: a save or a publish that started from an
// older draft is refused, so nobody overwrites a colleague's draft without
// a word (#1019).
func TestASaveFromAnOlderDraftIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		created := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Front desk", "template": "menu"}).
			want(t, 201, "create").data()
		id, loaded := created["id"].(string), created["draft_updated_at"].(string)
		draft := flowDoc(t, owner, id)
		s.clock.Add(time.Second)
		// A colleague saves first
		first := owner.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": draft, "draft_updated_at": loaded}).
			want(t, 200, "the colleague's save").data()
		if a := owner.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": draft, "draft_updated_at": loaded}); a.status != 409 || a.code() != "call_flow_draft_changed" {
			t.Errorf("a save from the older draft: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{"draft_updated_at": loaded}); a.status != 409 || a.code() != "call_flow_draft_changed" {
			t.Errorf("a publish of a draft the person did not see: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{"draft_updated_at": first["draft_updated_at"]}).want(t, 200, "publish of the draft seen")
	})
}
