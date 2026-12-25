package console

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeneodesk"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The lookup provider routes, through the whole pipeline, against a fake
// NeoDesk. The numbers come from the range for made-up numbers (P24).

func neoDeskProvider(url string) map[string]any {
	return map[string]any{"name": "NeoDesk", "template": "neodesk", "base_url": url, "secret": "nd-token",
		"allowed_networks": []string{"127.0.0.0/8"}}
}

func TestLookupProvidersNeedTheIntegrationPermissionAndAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		s.addUser(owner, "mia", main, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.181")
		nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
		defer nd.Close()

		if a := mia.do("GET", "/api/lookup/providers", nil); a.status != 403 {
			t.Errorf("a manager lists providers: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/lookup/providers", neoDeskProvider(nd.URL)); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("create without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		p := owner.do("POST", "/api/lookup/providers", neoDeskProvider(nd.URL)).want(t, 201, "create").data()
		if p["secret_set"] != true || p["auth_kind"] != "bearer" || p["template"] != "neodesk" || strings.Contains(string(owner.do("GET", "/api/lookup/providers/"+p["id"].(string), nil).raw), "nd-token") {
			t.Errorf("provider %v", p)
		}
		id := p["id"].(string)
		// The secret never comes back, in no answer and no audit entry.
		if raw := string(owner.do("GET", "/api/lookup/providers", nil).want(t, 200, "list").raw); strings.Contains(raw, "nd-token") {
			t.Error("the list shows the secret")
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'lookup_provider.created' AND details LIKE '%nd-token%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Error("the audit entry holds the secret")
		}
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'lookup_provider.created'`).Scan(&n); err != nil || n != 1 {
			t.Errorf("audit entries %d %v", n, err)
		}
		// A new host without the secret again is refused.
		if a := owner.do("PATCH", "/api/lookup/providers/"+id, map[string]any{"base_url": "http://127.0.0.2:9"}); a.status != 400 || a.code() != "lookup_secret_host" {
			t.Errorf("new host: %d %s", a.status, a.raw)
		}
		// The test finds Nora with her devices.
		res := owner.do("POST", "/api/lookup/providers/"+id+"/test", map[string]any{"number": "030 23125700"}).want(t, 200, "test").data()
		c, _ := res["contact"].(map[string]any)
		if res["found"] != true || res["number"] != "+493023125700" || c == nil || c["name"] != "Nora Vogel" || len(c["devices"].([]any)) != 2 {
			t.Fatalf("test %v", res)
		}
		if a := owner.do("POST", "/api/lookup/providers/"+id+"/test", map[string]any{"number": "hello"}); a.status != 400 || a.code() != "lookup_number_invalid" {
			t.Errorf("a bad number: %d %s", a.status, a.raw)
		}
		// The web caller gets the name and devices for a call of Mia's.
		seedLookupCall(t, db, owner, main, "mia", "211", "+493023125700", time.Now())
		look := mia.do("GET", "/api/phonebook/lookup?number=%2B493023125700", nil).want(t, 200, "lookup").data()
		contact, _ := look["contact"].(map[string]any)
		if look["source"] != "provider" || look["name"] != "Nora Vogel" || contact == nil || contact["provider_name"] != "NeoDesk" {
			t.Fatalf("lookup %v", look)
		}
		dev := contact["devices"].([]any)[0].(map[string]any)
		if dev["open_url"] != nd.URL+"/remote/481516234" || dev["online"] != true {
			t.Errorf("device %v", dev)
		}
		if look := mia.do("GET", "/api/phonebook/lookup?number=%2B493023125700&providers=off", nil).want(t, 200, "lookup").data(); look["source"] != "" {
			t.Errorf("without providers %v", look)
		}
		// Search, by name.
		found := mia.do("GET", "/api/lookup/search?q=hart", nil).want(t, 200, "search").items()
		if len(found) != 1 || found[0].(map[string]any)["name"] != "Emil Hartmann" {
			t.Errorf("search %v", found)
		}
		if a := mia.do("GET", "/api/lookup/search?q=h", nil); a.status != 400 {
			t.Errorf("a short search: %d", a.status)
		}
		// NeoDesk's template makes no contacts.
		if a := mia.do("POST", "/api/lookup/providers/"+id+"/contacts", map[string]any{"number": "+493023125799", "first_name": "Pia"}); a.status != 409 || a.code() != "lookup_no_create" {
			t.Errorf("create a contact: %d %s", a.status, a.raw)
		}
		// Order and delete.
		second := owner.do("POST", "/api/lookup/providers", map[string]any{"name": "CRM", "template": "rest_json", "base_url": "https://crm.example",
			"secret": "k"}).want(t, 201, "second").data()["id"].(string)
		// Nor may the secret given for https go over plain http.
		if a := owner.do("PATCH", "/api/lookup/providers/"+second, map[string]any{"base_url": "http://crm.example",
			"allowed_networks": []string{"10.20.0.0/16"}}); a.status != 400 || a.code() != "lookup_secret_host" {
			t.Errorf("https to http: %d %s", a.status, a.raw)
		}
		list := owner.do("PUT", "/api/lookup/providers/order", map[string]any{"ids": []string{second, id}}).want(t, 200, "order").items()
		if list[0].(map[string]any)["id"] != second {
			t.Errorf("order %v", list)
		}
		if a := owner.do("PUT", "/api/lookup/providers/order", map[string]any{"ids": []string{second}}); a.status != 400 || a.code() != "lookup_order_invalid" {
			t.Errorf("incomplete order: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/lookup/providers/"+second, nil).want(t, 200, "delete")
		if a := owner.do("GET", "/api/lookup/providers/"+second, nil); a.status != 404 || a.code() != "lookup_provider_not_found" {
			t.Errorf("deleted: %d %s", a.status, a.raw)
		}
	})
}

func TestLookupProvidersRefuseWhatDoesNotCheckOut(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		cases := map[string]map[string]any{
			"lookup_url_invalid":         {"name": "x", "template": "neodesk", "base_url": "http://192.0.2.1"},
			"lookup_name_invalid":        {"name": "", "template": "neodesk", "base_url": "https://desk.example"},
			"lookup_template_unknown":    {"name": "x", "template": "salesforce", "base_url": "https://desk.example"},
			"lookup_auth_invalid":        {"name": "x", "template": "custom", "base_url": "https://desk.example", "auth_kind": "basic"},
			"lookup_limits_invalid":      {"name": "x", "template": "neodesk", "base_url": "https://desk.example", "timeout_ms": 60000},
			"lookup_networks_invalid":    {"name": "x", "template": "neodesk", "base_url": "https://desk.example", "allowed_networks": []string{"not a net"}},
			"lookup_departments_invalid": {"name": "x", "template": "neodesk", "base_url": "https://desk.example", "department_ids": []string{"999"}},
			"lookup_number_formats_invalid": {"name": "x", "template": "custom", "base_url": "https://desk.example",
				"mapping": map[string]any{"number_formats": []string{}, "lookup": map[string]any{"method": "GET", "path": "/x", "answer": "json"}, "contact": map[string]any{"id": "id", "name": "n"}}},
			"lookup_placeholder_unknown": {"name": "x", "template": "custom", "base_url": "https://desk.example",
				"mapping": map[string]any{"number_formats": []string{"e164"}, "lookup": map[string]any{"method": "GET", "path": "/x?k={secret}", "answer": "json"}, "contact": map[string]any{"id": "id", "name": "n"}}},
		}
		for code, body := range cases {
			if a := owner.do("POST", "/api/lookup/providers", body); a.code() != code {
				t.Errorf("%s: %d %s", code, a.status, a.raw)
			}
		}
		owner.do("POST", "/api/lookup/providers", map[string]any{"name": "Same", "template": "neodesk", "base_url": "https://desk.example"}).want(t, 201, "first")
		if a := owner.do("POST", "/api/lookup/providers", map[string]any{"name": "same", "template": "neodesk", "base_url": "https://desk.example"}); a.status != 409 || a.code() != "lookup_name_taken" {
			t.Errorf("a taken name: %d %s", a.status, a.raw)
		}
	})
}

func TestLookupProvidersStayInTheirDepartments(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mia", main, "manager")
		s.addUser(owner, "sam", sales, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.181")
		sam := s.login("sam", "sam-password", "192.0.2.182")
		nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
		defer nd.Close()
		body := neoDeskProvider(nd.URL)
		body["department_ids"] = []string{sales}
		id := owner.do("POST", "/api/lookup/providers", body).want(t, 201, "create").data()["id"].(string)

		// Both accounts have calls from Nora. Only the Sales provider knows her.
		seedLookupCall(t, db, owner, sales, "sam", "213", "+493023125700", time.Now())
		seedLookupCall(t, db, owner, main, "mia", "214", "+493023125700", time.Now())
		if look := sam.do("GET", "/api/phonebook/lookup?number=%2B493023125700", nil).want(t, 200, "sales lookup").data(); look["source"] != "provider" {
			t.Errorf("sales lookup %v", look)
		}
		if look := mia.do("GET", "/api/phonebook/lookup?number=%2B493023125700", nil).want(t, 200, "lookup").data(); look["source"] != "" || look["contact"] != nil {
			t.Errorf("another department's lookup %v", look)
		}
		if found := sam.do("GET", "/api/lookup/search?q=hart", nil).want(t, 200, "sales search").items(); len(found) != 1 {
			t.Errorf("sales search %v", found)
		}
		if found := mia.do("GET", "/api/lookup/search?q=hart", nil).want(t, 200, "search").items(); len(found) != 0 {
			t.Errorf("another department's search %v", found)
		}
		// The provider of Sales is not there for others to make contacts at.
		if a := mia.do("POST", "/api/lookup/providers/"+id+"/contacts", map[string]any{"number": "+493023125799", "first_name": "Pia"}); a.status != 404 || a.code() != "lookup_provider_not_found" {
			t.Errorf("another department makes a contact: %d %s", a.status, a.raw)
		}
		if a := sam.do("POST", "/api/lookup/providers/"+id+"/contacts", map[string]any{"number": "+493023125799", "first_name": "Pia"}); a.status != 409 {
			t.Errorf("sales makes a contact: %d %s", a.status, a.raw)
		}
		if err := db.InTx(t.Context(), func(tx *store.Tx) error { return access.SetMultiCompany(t.Context(), tx, true) }); err != nil {
			t.Fatal(err)
		}
		global := neoDeskProvider(nd.URL)
		global["name"] = "Unassigned"
		owner.do("POST", "/api/lookup/providers", global).want(t, 201, "unassigned provider")
		if found := sam.do("GET", "/api/lookup/search?q=hart", nil).want(t, 200, "sales company search").items(); len(found) != 1 {
			t.Errorf("sales company search: %v", found)
		}
		if found := mia.do("GET", "/api/lookup/search?q=hart", nil).want(t, 200, "other company search").items(); len(found) != 0 {
			t.Errorf("other company search: %v", found)
		}
	})
}

func seedLookupCall(t *testing.T, db *store.DB, owner *client, dept, username, extension, number string, at time.Time) {
	t.Helper()
	ctx := t.Context()
	var account int64
	if err := db.QueryRow(ctx, `SELECT id FROM accounts WHERE username = ?`, username).Scan(&account); err != nil {
		t.Fatal(err)
	}
	x, found, err := calling.ExtensionOfAccount(ctx, db, account)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	if found {
		id = routeutil.IDText(x.ID)
	} else {
		id = owner.do("POST", "/api/extensions", map[string]any{"number": extension, "name": username,
			"department_id": dept, "account_id": routeutil.IDText(account)}).want(t, 201, "extension").data()["id"].(string)
	}
	err = db.InTx(ctx, func(tx *store.Tx) error {
		return calling.WriteCalls(ctx, tx, []engine.CallRecord{{
			ID: "lookup-" + extension + "-" + number, Direction: engine.DirectionInbound, DepartmentID: dept,
			From: engine.Party{Number: number}, To: engine.Party{ExtensionID: id, Number: extension},
			StartedAt: at.Add(-time.Minute), EndedAt: at, Outcome: engine.OutcomeNoAnswer,
		}})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLookupSearchAndContactCreationNeedTheDepartmentPermission(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		s.addUser(owner, "ben", main, "user")
		s.addUser(owner, "lea", main, "receptionist")
		ben := s.login("ben", "ben-password", "192.0.2.181")
		lea := s.login("lea", "lea-password", "192.0.2.182")
		nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
		defer nd.Close()
		p := owner.do("POST", "/api/lookup/providers", neoDeskProvider(nd.URL)).want(t, 201, "provider").data()
		contacts := "/api/lookup/providers/" + p["id"].(string) + "/contacts"
		body := map[string]any{"number": "+493023125799", "first_name": "Pia"}
		if a := ben.do("GET", "/api/lookup/search?q=vogel", nil); a.status != 403 || a.code() != "permission_denied" {
			t.Errorf("user search: %d %s", a.status, a.raw)
		}
		if a := ben.do("POST", contacts, body); a.status != 403 || a.code() != "permission_denied" {
			t.Errorf("user create: %d %s", a.status, a.raw)
		}
		if found := lea.do("GET", "/api/lookup/search?q=vogel", nil).want(t, 200, "receptionist search").items(); len(found) != 1 {
			t.Errorf("receptionist search: %v", found)
		}
		if a := lea.do("POST", contacts, body); a.status != 409 || a.code() != "lookup_no_create" {
			t.Errorf("receptionist create: %d %s", a.status, a.raw)
		}
	})
}

func TestCallerLookupRequiresAnOwnRecentCall(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		s.addUser(owner, "ben", main, "user")
		s.addUser(owner, "lea", main, "receptionist")
		ben := s.login("ben", "ben-password", "192.0.2.181")
		nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
		defer nd.Close()
		owner.do("POST", "/api/lookup/providers", neoDeskProvider(nd.URL)).want(t, 201, "provider")
		seedLookupCall(t, db, owner, main, "lea", "211", "+493023125700", time.Now())
		seedLookupCall(t, db, owner, main, "ben", "212", "+493023125700", time.Now().Add(-25*time.Hour))
		const path = "/api/phonebook/lookup?number=030%2023125700"
		if a := ben.do("GET", path, nil); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("another account's recent call: %d %s", a.status, a.raw)
		}
		seedLookupCall(t, db, owner, main, "ben", "213", "+493023125700", time.Now())
		if look := ben.do("GET", path, nil).want(t, 200, "own call").data(); look["source"] != "provider" || look["name"] != "Nora Vogel" {
			t.Errorf("own call: %v", look)
		}
		// Reverse-direction internal call (empty from_number) and transferred outbound call.
		var benAcc, leaAcc int64
		if err := db.QueryRow(t.Context(), `SELECT id FROM accounts WHERE username = 'ben'`).Scan(&benAcc); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(t.Context(), `SELECT id FROM accounts WHERE username = 'lea'`).Scan(&leaAcc); err != nil {
			t.Fatal(err)
		}
		benExt, _, _ := calling.ExtensionOfAccount(t.Context(), db, benAcc)
		leaExt, _, _ := calling.ExtensionOfAccount(t.Context(), db, leaAcc)
		now := time.Now()
		err := db.InTx(t.Context(), func(tx *store.Tx) error {
			return calling.WriteCalls(t.Context(), tx, []engine.CallRecord{
				{
					ID: "lookup-internal-empty-from", Direction: engine.DirectionInternal, DepartmentID: main,
					From:      engine.Party{ExtensionID: routeutil.IDText(leaExt.ID), Extension: leaExt.Number},
					To:        engine.Party{ExtensionID: routeutil.IDText(benExt.ID), Extension: benExt.Number, Number: benExt.Number},
					StartedAt: now.Add(-2 * time.Minute), EndedAt: now.Add(-time.Minute), Outcome: engine.OutcomeNoAnswer,
				},
				{
					ID: "lookup-transferred-outbound", Direction: engine.DirectionOutbound, DepartmentID: main,
					From: engine.Party{ExtensionID: routeutil.IDText(leaExt.ID), Number: leaExt.Number},
					To:   engine.Party{Number: "+493023125701"},
					Legs: []engine.LegRecord{
						{Channel: "ch-1", Role: engine.RoleCallee, ExtensionID: routeutil.IDText(benExt.ID), Number: benExt.Number, StartedAt: now.Add(-2 * time.Minute)},
					},
					StartedAt: now.Add(-2 * time.Minute), EndedAt: now.Add(-time.Minute), Outcome: engine.OutcomeAnswered,
				},
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		if look := ben.do("GET", "/api/phonebook/lookup?number="+leaExt.Number, nil).want(t, 200, "reverse internal").data(); look["source"] != "extension" {
			t.Errorf("reverse internal lookup: %v", look)
		}
		if look := ben.do("GET", "/api/phonebook/lookup?number=%2B493023125701", nil).want(t, 200, "transferred outbound").data(); look["source"] != "provider" || look["name"] != "Emil Hartmann" {
			t.Errorf("transferred outbound lookup: %v", look)
		}
	})
}

func TestLookupSearchDefaultRolesCustomRolesAndScope(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")

		// Check default holders on the roles catalogue and each built-in role.
		cat := owner.do("GET", "/api/permissions", nil).want(t, 200, "permissions").data()
		var inCatalog bool
		for _, p := range cat["permissions"].([]any) {
			if p.(map[string]any)["name"] == "lookup.search" {
				inCatalog = true
			}
		}
		if !inCatalog {
			t.Fatal("lookup.search missing from /api/permissions")
		}
		wantDefault := map[string]bool{
			"owner": true, "system_admin": true, "manager": true,
			"group_admin": true, "receptionist": true, "user": false,
		}
		for role, want := range wantDefault {
			permsAny := owner.do("GET", "/api/roles/"+role, nil).want(t, 200, "role "+role).data()["permissions"].([]any)
			var perms []string
			for _, p := range permsAny {
				perms = append(perms, p.(string))
			}
			if got := slices.Contains(perms, "lookup.search"); got != want {
				t.Errorf("role %s has lookup.search=%v, want %v", role, got, want)
			}
		}

		// Custom role based on receptionist without lookup.search does not hold it by itself.
		owner.do("POST", "/api/roles", map[string]any{
			"key": "desk_limited", "name": "Desk limited", "base_role": "receptionist",
			"permissions": []string{"phonebook.view"},
		}).want(t, 201, "custom role")
		s.addUser(owner, "custom", main, "desk_limited")
		custom := s.login("custom", "custom-password", "192.0.2.183")

		// System admin with no membership in Sales, and a user who is receptionist in Sales and plain user in Main.
		sysID := s.addUser(owner, "sys", main, "user")
		owner.do("PUT", "/api/users/"+sysID+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "sysadmin")
		sys := s.login("sys", "sys-password", "192.0.2.184")

		multiID := s.addUser(owner, "multi", main, "user")
		owner.do("PUT", "/api/departments/"+sales+"/members/"+multiID, map[string]any{
			"role": "receptionist",
		}).want(t, 200, "add multi to sales")
		multi := s.login("multi", "multi-password", "192.0.2.185")

		nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
		defer nd.Close()
		salesBody := neoDeskProvider(nd.URL)
		salesBody["name"] = "Sales NeoDesk"
		salesBody["department_ids"] = []string{sales}
		salesID := owner.do("POST", "/api/lookup/providers", salesBody).want(t, 201, "sales provider").data()["id"].(string)
		mainBody := neoDeskProvider(nd.URL)
		mainBody["name"] = "Main NeoDesk"
		mainBody["department_ids"] = []string{main}
		mainID := owner.do("POST", "/api/lookup/providers", mainBody).want(t, 201, "main provider").data()["id"].(string)

		contactBody := map[string]any{"number": "+493023125799", "first_name": "Pia"}
		if a := custom.do("GET", "/api/lookup/search?q=vogel", nil); a.status != 403 || a.code() != "permission_denied" {
			t.Errorf("custom role without lookup.search: %d %s", a.status, a.raw)
		}
		if a := custom.do("POST", "/api/lookup/providers/"+mainID+"/contacts", contactBody); a.status != 403 || a.code() != "permission_denied" {
			t.Errorf("custom role create contact without lookup.search: %d %s", a.status, a.raw)
		}
		// Granting lookup.search to the custom role lets it search Main's provider.
		owner.do("PUT", "/api/roles/desk_limited/permissions", map[string]any{
			"permissions": []string{"phonebook.view", "lookup.search"},
		}).want(t, 200, "grant lookup.search")
		if found := custom.do("GET", "/api/lookup/search?q=vogel", nil).want(t, 200, "custom search after grant").items(); len(found) != 1 {
			t.Errorf("custom search after grant: %v", found)
		}

		// Multi-department account holds lookup.search in Sales only, not Main.
		if found := multi.do("GET", "/api/lookup/search?q=vogel", nil).want(t, 200, "multi search").items(); len(found) != 1 || found[0].(map[string]any)["provider_name"] != "Sales NeoDesk" {
			t.Errorf("multi search should reach only Sales provider: %v", found)
		}
		if a := multi.do("POST", "/api/lookup/providers/"+mainID+"/contacts", contactBody); a.status != 404 || a.code() != "lookup_provider_not_found" {
			t.Errorf("multi create contact on Main provider: %d %s", a.status, a.raw)
		}
		if a := multi.do("POST", "/api/lookup/providers/"+salesID+"/contacts", contactBody); a.status != 409 || a.code() != "lookup_no_create" {
			t.Errorf("multi create contact on Sales provider: %d %s", a.status, a.raw)
		}

		// System admin without any department memberships reaches served providers across departments.
		if found := sys.do("GET", "/api/lookup/search?q=vogel", nil).want(t, 200, "sysadmin search").items(); len(found) != 2 {
			t.Errorf("sysadmin search across departments: got %d, want 2: %v", len(found), found)
		}
		if a := sys.do("POST", "/api/lookup/providers/"+salesID+"/contacts", contactBody); a.status != 409 || a.code() != "lookup_no_create" {
			t.Errorf("sysadmin create contact on Sales provider: %d %s", a.status, a.raw)
		}
	})
}

func TestCallerLookupMatchesLiveOwnCallOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast}})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		umaID := s.addUser(owner, "uma", main, "user")
		bobID := s.addUser(owner, "bob", main, "user")
		vicID := s.addUser(owner, "vic", main, "user")

		ext := func(number, name, account string) string {
			return owner.do("POST", "/api/extensions", map[string]any{
				"number": number, "name": name, "department_id": main, "account_id": account,
			}).want(t, 201, "extension "+number).data()["id"].(string)
		}
		x201, x202, x203 := ext("201", "Uma Example", umaID), ext("202", "Bob Example", bobID), ext("203", "Vic Example", vicID)
		src.mu.Lock()
		for _, u := range []engine.Extension{
			{ID: x201, Number: "201", Name: "Uma Example", DepartmentID: main},
			{ID: x202, Number: "202", Name: "Bob Example", DepartmentID: main},
			{ID: x203, Number: "203", Name: "Vic Example", DepartmentID: main},
		} {
			src.users = append(src.users, u)
		}
		src.devices = []engine.Device{{ID: "a1", ExtensionID: x201}, {ID: "b1", ExtensionID: x202}, {ID: "c1", ExtensionID: x203}}
		src.mu.Unlock()
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		a1 := ast.AddPhone("dev-a1", asterisk.Party{Name: "Uma Example", Number: "201"}, fake.Behaviour{})
		ast.AddPhone("dev-b1", asterisk.Party{Name: "Bob Example", Number: "202"}, fake.Behaviour{AnswerAfter: time.Millisecond})
		ast.AddPhone("dev-c1", asterisk.Party{Name: "Vic Example", Number: "203"}, fake.Behaviour{})

		uma := s.login("uma", "uma-password", "192.0.2.191")
		bob := s.login("bob", "bob-password", "192.0.2.192")
		vic := s.login("vic", "vic-password", "192.0.2.193")

		if a := uma.do("GET", "/api/phonebook/lookup?number=202", nil); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("before live call: %d %s", a.status, a.raw)
		}
		a1.Dial("202")
		waitLive(t, uma, func(m map[string]any) bool { return m["state"] == "talking" })

		if look := uma.do("GET", "/api/phonebook/lookup?number=202", nil).want(t, 200, "uma live lookup").data(); look["source"] != "extension" || look["name"] != "Bob Example" {
			t.Errorf("uma live lookup: %v", look)
		}
		if look := bob.do("GET", "/api/phonebook/lookup?number=201", nil).want(t, 200, "bob live lookup").data(); look["source"] != "extension" || look["name"] != "Uma Example" {
			t.Errorf("bob live lookup: %v", look)
		}
		if a := vic.do("GET", "/api/phonebook/lookup?number=201", nil); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("bystander live lookup: %d %s", a.status, a.raw)
		}
	})
}

// A caller who may be the emergency service calling back gets no name from a lookup
// provider, only from the phonebooks on the server: a call that came in within the
// hour after an emergency call. A call from before or later does, and so does one
// that went out (#2852).
func TestACallerWhoMayBeACallBackIsLookedUpOnTheServerOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		s.addUser(owner, "ben", main, "user")
		ben := s.login("ben", "ben-password", "192.0.2.181")
		nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
		defer nd.Close()
		owner.do("POST", "/api/lookup/providers", neoDeskProvider(nd.URL)).want(t, 201, "provider")
		const path = "/api/phonebook/lookup?number=030%2023125700"
		source := func(when string, want any) {
			t.Helper()
			if look := ben.do("GET", path, nil).want(t, 200, when).data(); look["source"] != want {
				t.Errorf("%s: %v, want source %v", when, look, want)
			}
		}
		help := time.Now().Add(-3 * time.Hour)
		if err := db.InTx(t.Context(), func(tx *store.Tx) error {
			return calling.WriteCalls(t.Context(), tx, []engine.CallRecord{{ID: "help", Direction: engine.DirectionEmergency, Emergency: true, DepartmentID: main,
				To: engine.Party{Number: "112"}, StartedAt: help.Add(-time.Minute), EndedAt: help, Outcome: engine.OutcomeAnswered}})
		}); err != nil {
			t.Fatal(err)
		}
		at := func(extension string, at time.Time) {
			if _, err := db.Exec(t.Context(), `DELETE FROM calls WHERE id LIKE 'lookup-%'`); err != nil {
				t.Fatal(err)
			}
			seedLookupCall(t, db, owner, main, "ben", extension, "+493023125700", at)
		}
		at("212", help.Add(-time.Hour))
		source("before the emergency call", "provider")
		at("212", help.Add(2*time.Hour))
		source("two hours after it", "provider")
		// An emergency call that was never closed counts for a day, not for good
		if err := db.InTx(t.Context(), func(tx *store.Tx) error {
			return calling.WriteCalls(t.Context(), tx, []engine.CallRecord{{ID: "never-closed", Direction: engine.DirectionEmergency, Emergency: true,
				DepartmentID: main, To: engine.Party{Number: "112"}, StartedAt: help.Add(-72 * time.Hour)}})
		}); err != nil {
			t.Fatal(err)
		}
		source("with an old one that was never closed", "provider")
		// A caller handed on into a call of Ben's: the call log has it as internal
		if _, err := db.Exec(t.Context(), `DELETE FROM calls WHERE id LIKE 'lookup-%'`); err != nil {
			t.Fatal(err)
		}
		merged := func(role engine.LegRole, at time.Time) {
			t.Helper()
			var account int64
			if err := db.QueryRow(t.Context(), `SELECT id FROM accounts WHERE username = 'ben'`).Scan(&account); err != nil {
				t.Fatal(err)
			}
			x, _, err := calling.ExtensionOfAccount(t.Context(), db, account)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.InTx(t.Context(), func(tx *store.Tx) error {
				if _, err := tx.Exec(t.Context(), `DELETE FROM calls WHERE id = 'merged'`); err != nil {
					return err
				}
				return calling.WriteCalls(t.Context(), tx, []engine.CallRecord{{ID: "merged", Direction: engine.DirectionInternal, DepartmentID: main,
					From: engine.Party{ExtensionID: routeutil.IDText(x.ID), Extension: x.Number}, To: engine.Party{Number: "299"},
					StartedAt: at.Add(-time.Hour), EndedAt: at.Add(time.Minute), Outcome: engine.OutcomeAnswered,
					Legs: []engine.LegRecord{{Channel: "m-1", Role: engine.RoleCaller, ExtensionID: routeutil.IDText(x.ID), StartedAt: at.Add(-time.Hour)},
						{Channel: "m-2", Role: role, TrunkID: "1", Number: "+493023125700", StartedAt: at}}}})
			}); err != nil {
				t.Fatal(err)
			}
		}
		merged(engine.RoleTransfer, help.Add(30*time.Minute))
		source("merged into an internal call", "")
		merged(engine.RoleCallee, help.Add(30*time.Minute))
		source("a number the call went out to", "provider")
		if _, err := db.Exec(t.Context(), `DELETE FROM calls WHERE id = 'merged'`); err != nil {
			t.Fatal(err)
		}
		at("212", help.Add(30*time.Minute))
		source("half an hour after it", "")
		ben.do("POST", "/api/phonebook", map[string]any{"scope": "personal", "first_name": "Kim", "last_name": "Sommer",
			"numbers": []map[string]any{{"kind": "work", "number": "+493023125700"}}}).want(t, 201, "entry")
		source("with an entry of his own", "personal")
	})
}

// The emergency service calls back while Bob talks to Uma, and she merges the two
// calls: the call is an internal one then, and still no lookup provider is asked who
// the caller is (#2852). Whom she calls out to is looked up.
func TestACallBackMergedIntoAnotherCallIsLookedUpOnTheServerOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		plan, err := numbering.Get("DE")
		if err != nil {
			t.Fatal(err)
		}
		routing := &engine.Routing{Plan: plan, Trunks: map[string]engine.Trunk{"1": {ID: "1", Enabled: true, Inbound: true, Outbound: true,
			MainNumber: "+493023125000", InboundFormat: numbering.FormatE164, InboundSource: "request_uri", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164}},
			DIDs: map[string]engine.DID{}, Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
			Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"}}
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast}, Routing: engine.StaticRouting{R: routing}})
		if err != nil {
			t.Fatal(err)
		}
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
		defer nd.Close()
		owner.do("POST", "/api/lookup/providers", neoDeskProvider(nd.URL)).want(t, 201, "provider")
		phones := map[string]*fake.Phone{}
		ids := map[string]string{}
		for _, u := range []struct{ name, number, device string }{{"uma", "201", "a1"}, {"bob", "202", "b1"}} {
			account := s.addUser(owner, u.name, main, "user")
			ids[u.name] = owner.do("POST", "/api/extensions", map[string]any{"number": u.number, "name": u.name, "department_id": main,
				"account_id": account}).want(t, 201, "extension").data()["id"].(string)
			src.users = append(src.users, engine.Extension{ID: ids[u.name], Number: u.number, Name: u.name, DepartmentID: main})
			src.devices = append(src.devices, engine.Device{ID: u.device, ExtensionID: ids[u.name]})
			phones[u.name] = ast.AddPhone("dev-"+u.device, asterisk.Party{Name: u.name, Number: u.number}, fake.Behaviour{AnswerAfter: time.Millisecond})
		}
		routing.DIDs["+493023125001"] = engine.DID{Number: "+493023125001", TrunkID: "1", DepartmentID: main,
			Destination: engine.Ref{Kind: engine.DestinationExtension, ID: ids["uma"]}}
		line := ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Millisecond})
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		uma, bob := s.login("uma", "uma-password", "192.0.2.191"), s.login("bob", "bob-password", "192.0.2.192")
		up := func(n int) []engine.CallSnapshot {
			t.Helper()
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				list, err := svc.Calls(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if len(list) == n && !slices.ContainsFunc(list, func(c engine.CallSnapshot) bool { return c.State != engine.CallTalking }) {
					return list
				}
				if time.Now().After(deadline) {
					t.Fatalf("%d calls that talk did not come: %+v", n, list)
				}
			}
		}
		source := func(who *client, when, number string, want any) {
			t.Helper()
			if look := who.do("GET", "/api/phonebook/lookup?number="+number, nil).want(t, 200, when).data(); look["source"] != want {
				t.Errorf("%s: %v, want source %v", when, look, want)
			}
		}
		phones["uma"].Dial("112")
		up(1)
		phones["uma"].HangUp()
		up(0)
		phones["uma"].Dial("03023125701")
		up(1)
		source(uma, "a call out in the hour", "%2B493023125701", "provider")
		phones["uma"].HangUp()
		up(0)

		phones["bob"].Dial("201")
		internal := up(1)[0].ID
		line.CallIn("+493023125001", asterisk.Party{Number: "+493023125700"}, nil)
		list := up(2)
		in := list[0].ID
		if in == internal {
			in = list[1].ID
		}
		if err := svc.Merge(t.Context(), internal, in, ids["uma"]); err != nil {
			t.Fatal(err)
		}
		if c := up(1)[0]; c.Direction != engine.DirectionInternal || !c.CallBack {
			t.Fatalf("the merged call: %+v", c)
		}
		source(bob, "merged with the caller", "03023125700", "")
	})
}
