package console

import (
	"context"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// The routes of incoming paths (GET /api/incoming-paths, one number's
// path and its preview), through the whole pipeline.

func steps(t *testing.T, p map[string]any, track string) []map[string]any {
	t.Helper()
	raw, _ := p[track].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, s := range raw {
		out = append(out, s.(map[string]any))
	}
	return out
}

func pathOf(t *testing.T, items []any, number string) map[string]any {
	t.Helper()
	for _, it := range items {
		if m := it.(map[string]any); m["number"] == number {
			return m
		}
	}
	t.Fatalf("no path for %s in %v", number, items)
	return nil
}

type incomingFixture struct {
	owner, gina                *client
	main, sales                string
	trunk, menu, clara, desk   string
	office                     string
	mainDID, salesDID, salesNo string
}

// incomingSetup makes a head office with a menu and office hours on its
// main number, and Sales with a number that rings its desk. gina is the
// group admin of Sales.
func incomingSetup(t *testing.T, s *server) incomingFixture {
	f := incomingFixture{owner: s.setup()}
	owner := f.owner
	f.main = defaultDepartment(t, owner)
	f.sales = s.department(owner, "Sales")
	s.addUser(owner, "gina", f.sales, "group_admin")
	f.gina = s.login("gina", "gina-password", "192.0.2.180")
	f.trunk = owner.do("POST", "/api/trunks", map[string]any{"name": "Main line", "template_id": "generic", "transport": "udp",
		"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"}}).want(t, 201, "trunk").data()["id"].(string)
	f.clara = owner.do("POST", "/api/extensions", map[string]any{"number": "200", "name": "Clara Fernhill"}).want(t, 201, "clara").data()["id"].(string)
	f.desk = owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sales desk", "department_id": f.sales}).
		want(t, 201, "sales desk").data()["id"].(string)
	f.menu = owner.do("POST", "/api/ivr-menus", map[string]any{"number": "500", "name": "Main menu", "timeout_seconds": 7,
		"options": []any{
			map[string]any{"key": "1", "action": "destination", "destination": map[string]any{"kind": "extension", "id": f.clara}},
			map[string]any{"key": "9", "action": "repeat"},
		},
		"timeout_destination": map[string]any{"kind": "extension", "id": f.clara}}).want(t, 201, "menu").data()["id"].(string)
	f.office = owner.do("POST", "/api/schedules", map[string]any{"name": "Berlin office", "time_zone": "Europe/Berlin",
		"hours": []any{map[string]any{"day": "monday", "start": "08:30", "end": "17:30"}}}).want(t, 201, "hours").data()["id"].(string)
	f.mainDID = owner.do("POST", "/api/dids", map[string]any{"number": "+493023125100", "trunk_id": f.trunk, "name": "Main number",
		"destination": map[string]any{"kind": "ivr_menu", "id": f.menu}, "schedule_id": f.office,
		"closed_destination": map[string]any{"kind": "extension", "id": f.clara}}).want(t, 201, "main number").data()["id"].(string)
	f.salesNo = "+493023125301"
	f.salesDID = owner.do("POST", "/api/dids", map[string]any{"number": f.salesNo, "trunk_id": f.trunk, "department_id": f.sales,
		"destination": map[string]any{"kind": "extension", "id": f.desk}}).want(t, 201, "sales number").data()["id"].(string)
	return f
}

func TestIncomingPathsSayWhereACallGoesAndKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		f := incomingSetup(t, s)
		owner, gina := f.owner, f.gina

		items := owner.do("GET", "/api/incoming-paths", nil).want(t, 200, "owner's paths").items()
		if len(items) != 2 {
			t.Fatalf("owner sees %d paths", len(items))
		}
		main := pathOf(t, items, "+493023125100")
		if sched := main["schedule"].(map[string]any); sched["id"] != f.office || sched["name"] != "Berlin office" || sched["hidden"] != false {
			t.Errorf("schedule %v", sched)
		}
		open := steps(t, main, "open")
		if len(open) != 2 || open[0]["kind"] != "ivr_menu" || open[0]["name"] != "Main menu" || open[0]["number"] != "500" {
			t.Fatalf("open %v", open)
		}
		keys := open[0]["keys"].([]any)
		k1 := keys[0].(map[string]any)
		if len(keys) != 2 || k1["key"] != "1" || k1["step"].(map[string]any)["name"] != "Clara Fernhill" ||
			keys[1].(map[string]any)["step"].(map[string]any)["kind"] != "repeat" {
			t.Errorf("keys %v", keys)
		}
		if open[1]["when"] != "no_key" || open[1]["kind"] != "extension" || open[1]["after_seconds"] != float64(7) {
			t.Errorf("no key %v", open[1])
		}
		closed := steps(t, main, "closed")
		if len(closed) < 1 || closed[0]["kind"] != "extension" || closed[0]["name"] != "Clara Fernhill" {
			t.Errorf("closed %v", closed)
		}
		if main["break"] != nil || main["holiday"] != nil {
			t.Errorf("a break and a holiday go where closed goes: %v %v", main["break"], main["holiday"])
		}
		sales := pathOf(t, items, f.salesNo)
		if sales["schedule"] != nil || sales["closed"] != nil {
			t.Errorf("a number without office hours has one path: %v", sales)
		}
		if first := steps(t, sales, "open")[0]; first["kind"] != "extension" || first["name"] != "Sales desk" {
			t.Errorf("sales %v", first)
		}

		// The group admin of Sales sees the Sales number only.
		mine := gina.do("GET", "/api/incoming-paths", nil).want(t, 200, "gina's paths").items()
		if len(mine) != 1 || mine[0].(map[string]any)["number"] != f.salesNo {
			t.Fatalf("gina sees %v", mine)
		}
		for _, req := range []struct{ method, path string }{
			{"GET", "/api/incoming-paths/" + f.mainDID}, {"POST", "/api/incoming-paths/" + f.mainDID + "/preview"},
		} {
			if a := gina.do(req.method, req.path, map[string]any{}); a.status != 404 {
				t.Errorf("%s %s of another department: %d %s", req.method, req.path, a.status, a.raw)
			}
		}
		// The Sales number sent to the head office's menu: gina learns that
		// a menu takes the call, not which one or what it does.
		owner.do("PATCH", "/api/dids/"+f.salesDID, map[string]any{"destination": map[string]any{"kind": "ivr_menu", "id": f.menu}}).
			want(t, 200, "sales to the main menu")
		got := gina.do("GET", "/api/incoming-paths/"+f.salesDID, nil).want(t, 200, "gina's number").data()
		if open := steps(t, got, "open"); len(open) != 1 || open[0]["kind"] != "ivr_menu" || open[0]["hidden"] != true ||
			open[0]["name"] != "" || open[0]["id"] != "" || open[0]["keys"] != nil {
			t.Errorf("gina sees the head office's menu as %v", open)
		}
		if a := gina.do("POST", "/api/incoming-paths/"+f.salesDID+"/preview", map[string]any{"menu": map[string]any{"id": f.menu}}); a.status != 404 {
			t.Errorf("a preview with another department's menu: %d %s", a.status, a.raw)
		}
		// The owner sees the same number's path in full.
		full := owner.do("GET", "/api/incoming-paths/"+f.salesDID, nil).want(t, 200, "owner reads").data()
		if open := steps(t, full, "open"); open[0]["name"] != "Main menu" || open[0]["keys"] == nil {
			t.Errorf("the owner sees %v", open)
		}
	})
}

func TestIncomingPathPreviewShowsUnsavedSettingsWithoutSavingThem(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		f := incomingSetup(t, s)
		owner := f.owner
		p := owner.do("POST", "/api/incoming-paths/"+f.mainDID+"/preview", map[string]any{
			"schedule_id": "",
			"menu": map[string]any{"id": f.menu, "timeout_seconds": 12, "timeout_destination": nil,
				"options": []any{map[string]any{"key": "2", "action": "destination", "destination": map[string]any{"kind": "extension", "id": f.desk}}}},
		}).want(t, 200, "preview").data()
		if p["schedule"] != nil || p["closed"] != nil {
			t.Errorf("the preview still follows office hours: %v", p)
		}
		open := steps(t, p, "open")
		key := open[0]["keys"].([]any)[0].(map[string]any)
		if key["key"] != "2" || key["step"].(map[string]any)["name"] != "Sales desk" || open[1]["kind"] != "hang_up" || open[1]["after_seconds"] != float64(12) {
			t.Errorf("preview %v", open)
		}
		// Nothing was saved.
		saved := owner.do("GET", "/api/incoming-paths/"+f.mainDID, nil).want(t, 200, "saved").data()
		if saved["schedule"] == nil || steps(t, saved, "open")[0]["keys"].([]any)[0].(map[string]any)["key"] != "1" {
			t.Errorf("the preview changed the saved path: %v", saved)
		}
		menu := owner.do("GET", "/api/ivr-menus/"+f.menu, nil).want(t, 200, "menu").data()
		if menu["timeout_seconds"] != float64(7) {
			t.Errorf("the preview changed the menu: %v", menu["timeout_seconds"])
		}
		// A number sent nowhere refuses calls.
		p = owner.do("POST", "/api/incoming-paths/"+f.salesDID+"/preview", map[string]any{"destination": nil}).want(t, 200, "nowhere").data()
		if open := steps(t, p, "open"); len(open) != 1 || open[0]["kind"] != "refuse" || open[0]["reason"] != "not_set" {
			t.Errorf("a number without a destination: %v", open)
		}
	})
}

func TestIncomingPathsKeepCompaniesApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		f := incomingSetup(t, s)
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		mine := f.gina.do("GET", "/api/incoming-paths", nil).want(t, 200, "gina's paths").items()
		if len(mine) != 1 || mine[0].(map[string]any)["number"] != f.salesNo {
			t.Fatalf("gina sees %v", mine)
		}
		if a := f.gina.do("GET", "/api/incoming-paths/"+f.mainDID, nil); a.status != 404 {
			t.Errorf("another company's number: %d", a.status)
		}
		if a := f.gina.do("GET", "/api/incoming-paths?department_id="+f.main, nil).want(t, 200, "filtered"); len(a.items()) != 0 {
			t.Errorf("another company's numbers through the filter: %v", a.items())
		}
		if n := len(f.owner.do("GET", "/api/incoming-paths", nil).want(t, 200, "owner").items()); n != 2 {
			t.Errorf("the owner sees %d", n)
		}
	})
}

func TestIncomingPathsHidePrivateForwardingSettingsAndLineOffWithoutPermission(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		f := incomingSetup(t, s)
		owner, gina := f.owner, f.gina

		// Clara forwards on do not disturb to a private mobile number.
		privateMobile := "+493023125991"
		fwd := owner.do("GET", "/api/extensions/"+f.clara+"/forwarding", nil).want(t, 200, "read forwarding").data()
		profiles := fwd["profiles"].([]any)
		for _, raw := range profiles {
			p := raw.(map[string]any)
			if p["status"] == "dnd" {
				p["forward"].(map[string]any)["no_answer"].(map[string]any)["external"] = map[string]any{
					"kind": "external_number", "id": privateMobile,
				}
			}
		}
		owner.do("PATCH", "/api/extensions/"+f.clara+"/forwarding", map[string]any{"profiles": profiles}).want(t, 200, "set mobile forward")
		owner.do("PUT", "/api/extensions/"+f.clara+"/status", map[string]any{"status": "dnd", "message": ""}).want(t, 200, "set dnd")

		// Head office ring group and queue with their own settings.
		rg := owner.do("POST", "/api/ring-groups", map[string]any{
			"number": "600", "name": "Front desk", "strategy": "ring_all", "ring_seconds": 25,
			"member_ids":            []string{f.clara},
			"no_answer_destination": map[string]any{"kind": "extension", "id": f.clara},
		}).want(t, 201, "ring group").data()["id"].(string)
		queue := owner.do("POST", "/api/queues", map[string]any{
			"number": "700", "name": "Support queue", "strategy": "ring_all", "max_wait_seconds": 90,
			"timeout_destination": map[string]any{"kind": "extension", "id": f.clara},
		}).want(t, 201, "queue").data()["id"].(string)

		// Gina (Sales group admin) never learns Clara's name, DND status or private mobile number,
		// nor the ring group's or queue's settings, and cannot probe their ids through preview.
		for _, dest := range []map[string]any{
			{"kind": "extension", "id": f.clara},
			{"kind": "ring_group", "id": rg},
			{"kind": "queue", "id": queue},
		} {
			owner.do("PATCH", "/api/dids/"+f.salesDID, map[string]any{"destination": dest}).want(t, 200, "point sales did")
			got := gina.do("GET", "/api/incoming-paths/"+f.salesDID, nil).want(t, 200, "gina reads").data()
			open := steps(t, got, "open")
			if len(open) != 1 || open[0]["hidden"] != true || open[0]["name"] != "" || open[0]["id"] != "" {
				t.Fatalf("gina saw out-of-scope %s: %v", dest["kind"], open)
			}
		}
		for _, body := range []map[string]any{
			{"ring_group": map[string]any{"id": rg}},
			{"ring_group": map[string]any{"id": "999999"}},
			{"queue": map[string]any{"id": queue}},
			{"queue": map[string]any{"id": "999999"}},
		} {
			if a := gina.do("POST", "/api/incoming-paths/"+f.salesDID+"/preview", body); a.status != 404 {
				t.Errorf("preview probe %v: %d %s", body, a.status, a.raw)
			}
		}

		// A custom role in the head office with number.view only (no extension.view, ivr.view,
		// ringgroup.view, queue.view, officehours.view or trunk.view) sees destination names
		// within its department, never Clara's private mobile number, menu keys, queue wait,
		// ring group settings, schedule name or "line_off".
		owner.do("POST", "/api/roles", map[string]any{
			"key": "numbers_only", "name": "Numbers only", "base_role": "user",
			"permissions": []string{"number.view"},
		}).want(t, 201, "numbers_only role")
		s.addUser(owner, "nora", f.main, "numbers_only")
		nora := s.login("nora", "nora-password", "192.0.2.185")

		owner.do("PATCH", "/api/dids/"+f.mainDID, map[string]any{
			"destination": map[string]any{"kind": "extension", "id": f.clara},
		}).want(t, 200, "main did to clara")
		// Owner sees Clara's DND forward to the private mobile number; Nora sees Clara named, with no next step.
		ownerPath := owner.do("GET", "/api/incoming-paths/"+f.mainDID, nil).want(t, 200, "owner clara").data()
		if open := steps(t, ownerPath, "open"); len(open) != 2 || open[1]["number"] != privateMobile || open[1]["when"] != "at_once" {
			t.Fatalf("owner expected private mobile step, got %v", open)
		}
		noraPath := nora.do("GET", "/api/incoming-paths/"+f.mainDID, nil).want(t, 200, "nora clara").data()
		if open := steps(t, noraPath, "open"); len(open) != 1 || open[0]["name"] != "Clara Fernhill" {
			t.Fatalf("nora learned Clara's forwarding rule: %v", open)
		}
		if sched := noraPath["schedule"].(map[string]any); sched["hidden"] != true || sched["name"] != "" || sched["state"] != "" {
			t.Errorf("nora learned schedule without officehours.view: %v", sched)
		}

		for _, dest := range []map[string]any{
			{"kind": "ivr_menu", "id": f.menu},
			{"kind": "ring_group", "id": rg},
			{"kind": "queue", "id": queue},
		} {
			owner.do("PATCH", "/api/dids/"+f.mainDID, map[string]any{"destination": dest}).want(t, 200, "main did to "+dest["kind"].(string))
			p := nora.do("GET", "/api/incoming-paths/"+f.mainDID, nil).want(t, 200, "nora "+dest["kind"].(string)).data()
			open := steps(t, p, "open")
			if len(open) != 1 || open[0]["keys"] != nil {
				t.Errorf("nora learned %s settings without view permission: %v", dest["kind"], open)
			}
		}

		// Turn the line off: owner sees "line_off"; Nora (no trunk.view) and Gina in multi-company
		// mode (trunk not assigned to Sales) see reason == "".
		owner.do("PATCH", "/api/trunks/"+f.trunk, map[string]any{"enabled": false}).want(t, 200, "disable trunk")
		if open := steps(t, owner.do("GET", "/api/incoming-paths/"+f.mainDID, nil).want(t, 200, "owner off").data(), "open"); open[0]["reason"] != "line_off" {
			t.Errorf("owner expected line_off, got %v", open)
		}
		if open := steps(t, nora.do("GET", "/api/incoming-paths/"+f.mainDID, nil).want(t, 200, "nora off").data(), "open"); open[0]["reason"] != "" {
			t.Errorf("nora without trunk.view saw line_off: %v", open)
		}
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		if open := steps(t, gina.do("GET", "/api/incoming-paths/"+f.salesDID, nil).want(t, 200, "gina multi-company off").data(), "open"); open[0]["reason"] != "" {
			t.Errorf("gina saw line_off on unassigned trunk in multi-company mode: %v", open)
		}
	})
}
