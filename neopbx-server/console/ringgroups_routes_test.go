package console

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// The routes of ring groups, paging groups and intercom, through the
// whole pipeline.

func TestRingGroupRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		a := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
		b := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ben"}).want(t, 201, "extension").data()["id"].(string)

		g := owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Support line", "member_ids": []string{b, a},
			"no_answer_destination": map[string]any{"kind": "extension", "id": a}}).want(t, 201, "ring group").data()
		id := g["id"].(string)
		if g["strategy"] != "ring_all" || g["ring_seconds"] != float64(20) {
			t.Errorf("defaults %v", g)
		}
		members := g["members"].([]any)
		if len(members) != 2 || members[0].(map[string]any)["extension_id"] != b || members[0].(map[string]any)["number"] != "202" {
			t.Fatalf("members %v", members)
		}
		// A PATCH without the destination keeps it; null takes it away.
		g = owner.do("PATCH", "/api/ring-groups/"+id, map[string]any{"strategy": "prioritised_hunt", "member_ids": []string{a, b}}).want(t, 200, "update").data()
		if g["no_answer_destination"] == nil || g["strategy"] != "prioritised_hunt" || g["members"].([]any)[0].(map[string]any)["extension_id"] != a {
			t.Fatalf("after the update %v", g)
		}
		g = owner.do("PATCH", "/api/ring-groups/"+id, map[string]any{"no_answer_destination": nil}).want(t, 200, "clear").data()
		if g["no_answer_destination"] != nil {
			t.Fatalf("the destination stayed: %v", g["no_answer_destination"])
		}
		if a := owner.do("POST", "/api/ring-groups", map[string]any{"number": "201", "name": "Clash"}); a.status != 409 || a.code() != "number_taken" {
			t.Errorf("a taken number: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/ring-groups", map[string]any{"number": "601", "name": "X", "strategy": "random"}); a.code() != "strategy_invalid" {
			t.Errorf("a strategy that does not exist: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/ring-groups/"+id, map[string]any{"no_answer_destination": map[string]any{"kind": "ring_group", "id": id}}); a.code() != "destination_loop" {
			t.Errorf("a group that sends its calls to itself: %d %s", a.status, a.raw)
		}
		// Numbers and DIDs see the group as a destination.
		if got := owner.do("GET", "/api/numbers/600", nil).want(t, 200, "lookup"); !strings.Contains(string(got.raw), `"ring_group"`) ||
			!strings.Contains(string(got.raw), "Support line") {
			t.Errorf("the number space does not name the ring group: %s", got.raw)
		}
		list := owner.do("GET", "/api/ring-groups?q=support", nil).want(t, 200, "list").items()
		if len(list) != 1 {
			t.Fatalf("list %v", list)
		}
		owner.do("DELETE", "/api/ring-groups/"+id, nil).want(t, 200, "delete")
		if a := owner.do("GET", "/api/ring-groups/"+id, nil); a.status != 404 || a.code() != "ring_group_not_found" {
			t.Errorf("after the delete: %d %s", a.status, a.raw)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"ring_group.created", "ring_group.updated", "ring_group.deleted"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

func TestRingGroupRoutesKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.171")
		head := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Head office"}).want(t, 201, "extension").data()["id"].(string)
		desk := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sales desk", "department_id": sales}).want(t, 201, "extension").data()["id"].(string)

		other := owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Head office group"}).want(t, 201, "owner").data()["id"].(string)
		for _, req := range []struct{ method, path string }{
			{"GET", "/api/ring-groups/" + other}, {"PATCH", "/api/ring-groups/" + other}, {"DELETE", "/api/ring-groups/" + other},
		} {
			var body any
			if req.method == "PATCH" {
				body = map[string]any{"name": "Taken over"}
			}
			if a := gina.do(req.method, req.path, body); a.status != 404 {
				t.Errorf("%s %s of another department: %d %s", req.method, req.path, a.status, a.raw)
			}
		}
		if a := gina.do("POST", "/api/ring-groups", map[string]any{"number": "602", "name": "Elsewhere"}); a.status != 403 {
			t.Errorf("a ring group in the default department: %d %s", a.status, a.raw)
		}
		// Members she cannot see are refused.
		if a := gina.do("POST", "/api/ring-groups", map[string]any{"number": "310", "name": "Sales", "department_id": sales,
			"member_ids": []string{head}}); a.code() != "members_invalid" {
			t.Errorf("a member of another department: %d %s", a.status, a.raw)
		}
		// So is a no-answer destination she cannot see.
		if a := gina.do("POST", "/api/ring-groups", map[string]any{"number": "310", "name": "Sales", "department_id": sales,
			"no_answer_destination": map[string]any{"kind": "extension", "id": head}}); a.code() != "destination_invalid" {
			t.Errorf("a no-answer destination of another department: %d %s", a.status, a.raw)
		}
		gina.do("POST", "/api/ring-groups", map[string]any{"number": "310", "name": "Sales", "department_id": sales,
			"member_ids": []string{desk}}).want(t, 201, "own group")
		// Paging groups of another department are out of reach the same way.
		page := owner.do("POST", "/api/paging-groups", map[string]any{"number": "650", "name": "Head office floor"}).want(t, 201, "owner page").data()["id"].(string)
		for _, method := range []string{"GET", "PATCH", "DELETE"} {
			var body any
			if method == "PATCH" {
				body = map[string]any{"senders": "everyone"}
			}
			if a := gina.do(method, "/api/paging-groups/"+page, body); a.status != 404 {
				t.Errorf("%s of a paging group of another department: %d %s", method, a.status, a.raw)
			}
		}
		if a := gina.do("POST", "/api/paging-groups", map[string]any{"number": "350", "name": "Sales floor", "department_id": sales,
			"member_ids": []string{head}}); a.code() != "members_invalid" {
			t.Errorf("a paging group member of another department: %d %s", a.status, a.raw)
		}
		if list := gina.do("GET", "/api/ring-groups", nil).want(t, 200, "list").items(); len(list) != 1 {
			t.Errorf("the group admin lists %v", list)
		}
		// The intercom settings belong to the server.
		gina.do("GET", "/api/intercom/settings", nil).want(t, 200, "read intercom")
		if a := gina.do("PATCH", "/api/intercom/settings", map[string]any{"scope": "everyone"}); a.status != 403 {
			t.Errorf("a department role changed the intercom settings: %d %s", a.status, a.raw)
		}
	})
}

func TestPagingGroupAndIntercomRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		a := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
		b := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ben"}).want(t, 201, "extension").data()["id"].(string)
		g := owner.do("POST", "/api/paging-groups", map[string]any{"number": "650", "name": "Warehouse", "member_ids": []string{a, b},
			"senders": "listed", "sender_ids": []string{a}}).want(t, 201, "paging group").data()
		if g["max_seconds"] != float64(300) || len(g["sender_extensions"].([]any)) != 1 || g["include_busy"] != false {
			t.Fatalf("created %v", g)
		}
		id := g["id"].(string)
		g = owner.do("PATCH", "/api/paging-groups/"+id, map[string]any{"senders": "everyone", "include_busy": true}).want(t, 200, "update").data()
		if len(g["sender_extensions"].([]any)) != 0 || g["include_busy"] != true {
			t.Fatalf("updated %v", g)
		}
		if a := owner.do("PATCH", "/api/paging-groups/"+id, map[string]any{"senders": "nobody"}); a.code() != "senders_invalid" {
			t.Errorf("senders nobody: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/paging-groups/"+id, nil).want(t, 200, "delete")

		set := owner.do("GET", "/api/intercom/settings", nil).want(t, 200, "intercom").data()
		if set["code"] != "*90" || set["scope"] != "department" {
			t.Fatalf("defaults %v", set)
		}
		set = owner.do("PATCH", "/api/intercom/settings", map[string]any{"code": "#7"}).want(t, 200, "save").data()
		if set["code"] != "#7" || set["scope"] != "department" {
			t.Fatalf("saved %v", set)
		}
		if a := owner.do("PATCH", "/api/intercom/settings", map[string]any{"code": "7"}); a.code() != "intercom_code_invalid" {
			t.Errorf("a code without * or #: %d %s", a.status, a.raw)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"paging_group.created", "paging_group.updated", "paging_group.deleted", "intercom.settings_updated"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

// Every refusal of ring groups, paging groups and intercom has a text in
// English, the source of every other language file.
func TestEveryRingGroupRefusalHasAText(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("static", "files", "lang", "en.json"))
	if err != nil {
		t.Fatal(err)
	}
	var en struct {
		APIErrors map[string]string `json:"api_errors"`
	}
	if err := json.Unmarshal(raw, &en); err != nil {
		t.Fatal(err)
	}
	for _, err := range ringgroups.Refusals {
		p, _ := calling.AsProblem(err)
		if en.APIErrors[p.Code] == "" {
			t.Errorf("api_errors.%s has no English text", p.Code)
		}
	}
}
