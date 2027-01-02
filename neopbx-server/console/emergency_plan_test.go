package console

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// emergencyHop is one line an emergency call tries, the number it shows
// there, and whether it is another company's line tried as a last resort.
type emergencyHop struct {
	Trunk, CallerID string
	LastResort      bool
}

// emergencyDryRun is what the emergency dry run (the engine's decision)
// says a call to 112 of an extension, from one of its devices when dev is
// set, does.
func emergencyDryRun(t *testing.T, c *client, ext, dev string) []emergencyHop {
	t.Helper()
	body := map[string]any{"extension_id": ext, "number": "112"}
	if dev != "" {
		body["device_id"] = dev
	}
	got := c.do("POST", "/api/emergency/dry-run", body).want(t, 200, "emergency dry run").data()
	out := []emergencyHop{}
	for _, it := range got["trunks"].([]any) {
		h := it.(map[string]any)
		out = append(out, emergencyHop{h["trunk_id"].(string), h["caller_id_e164"].(string), h["last_resort"].(bool)})
	}
	return out
}

// emergencyPagePlan is what GET /api/emergency says such a call does, read
// the way the Emergency calls page reads it: the route of the caller's
// department when the answer has one, else the route of calls without
// their own, and the caller's own number when the answer names it (the
// device's before the extension's).
func emergencyPagePlan(t *testing.T, ans map[string]any, dept, ext, dev string) []emergencyHop {
	t.Helper()
	var route map[string]any
	for _, it := range ans["routes"].([]any) {
		r := it.(map[string]any)
		if r["department_id"] == "" && route == nil {
			route = r
		}
		if r["department_id"] == dept {
			route = r
		}
	}
	own := ""
	for _, it := range ans["callers"].([]any) {
		c := it.(map[string]any)
		if c["extension_id"] != ext {
			continue
		}
		if c["device_id"] == "" && own == "" {
			own = c["caller_id"].(string)
		}
		if dev != "" && c["device_id"] == dev {
			own = c["caller_id"].(string)
		}
	}
	out := []emergencyHop{}
	for _, it := range route["lines"].([]any) {
		h := it.(map[string]any)
		cid := h["caller_id"].(string)
		if own != "" {
			cid = own
		}
		out = append(out, emergencyHop{h["trunk_id"].(string), cid, h["last_resort"].(bool)})
	}
	return out
}

// What the Emergency calls page says an emergency call does is what the
// engine does: for set-ups with only the server's route, no chosen line,
// a chosen line that is off, a department with its own number, one with
// its own line, an extension and a device with their own number, in
// multi-company mode and with no line on, the answer of GET
// /api/emergency read for an extension of each kind names the lines and
// numbers of the emergency dry run, in order. Sites have no emergency
// route of their own, so they have no set-up here. A department role
// learns only of its own departments and the lines it sees.
func TestEmergencyAnswerSaysWhatTheEngineDoes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.181")
		s.addUser(owner, "sam", support, "group_admin")
		sam := s.login("sam", "sam-password", "192.0.2.182")

		line := func(name, mainNumber, mode string) string {
			return owner.do("POST", "/api/trunks", map[string]any{"name": name, "template_id": "generic", "transport": "udp",
				"main_number": mainNumber, "numbers": []string{mainNumber},
				"settings": map[string]any{"mode": "address", "host": "192.0.2.20", "caller_id_mode": mode}}).
				want(t, 201, name).data()["id"].(string)
		}
		mainLine := line("Main line", "+493023125000", "pai")
		backup := line("Backup line", "+493023125200", "pai")
		// Cannot carry the caller ID: the engine tries it last.
		salesLine := line("Sales line", "+493023125100", "from")
		owner.do("PUT", "/api/trunks/"+salesLine+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": sales}}}).
			want(t, 200, "assign the sales line")

		ext := func(number, name, dept, emergency string) string {
			body := map[string]any{"number": number, "name": name, "department_id": dept}
			if emergency != "" {
				body["emergency_caller_id"] = emergency
			}
			return owner.do("POST", "/api/extensions", body).want(t, 201, "extension "+number).data()["id"].(string)
		}
		anna := ext("201", "Anna", main, "")
		own := ext("202", "Ole", main, "+493023125005")
		sven := ext("301", "Sven", sales, "")
		pia := ext("401", "Pia", support, "")
		desk := owner.do("POST", "/api/devices", map[string]any{"extension_id": anna, "name": "Door phone", "kind": "desk_phone",
			"emergency_caller_id": "+493023125006"}).want(t, 201, "device").data()["id"].(string)

		type caller struct{ name, dept, ext, dev string }
		callers := []caller{
			{"an extension of the default department", main, anna, ""},
			{"a device with its own number", main, anna, desk},
			{"an extension with its own number", main, own, ""},
			{"an extension of Sales", sales, sven, ""},
			{"an extension of Support", support, pia, ""},
		}
		check := func(setup string) {
			t.Helper()
			ans := owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency "+setup).data()
			for _, c := range callers {
				want := emergencyDryRun(t, owner, c.ext, c.dev)
				got := emergencyPagePlan(t, ans, c.dept, c.ext, c.dev)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s, %s: the page says %v, the dry run %v\nanswer: routes %v callers %v", setup, c.name, got, want,
						ans["routes"], ans["callers"])
				}
			}
		}

		check("no line chosen")
		owner.do("PUT", "/api/emergency", map[string]any{"trunk_id": mainLine, "caller_id": "+493023125000"}).want(t, 200, "server route")
		check("the server's route only")
		owner.do("PUT", "/api/emergency/departments/"+sales, map[string]any{"caller_id": "+493023125100"}).want(t, 200, "sales number")
		check("a department with its own number")
		owner.do("PUT", "/api/emergency/departments/"+sales, map[string]any{"trunk_id": salesLine, "caller_id": "+493023125100"}).
			want(t, 200, "sales line")
		check("a department with its own line")
		owner.do("PUT", "/api/emergency/departments/"+support, map[string]any{"trunk_id": backup}).want(t, 200, "support line")
		check("two departments with their own lines")
		owner.do("PATCH", "/api/trunks/"+mainLine, map[string]any{"enabled": false}).want(t, 200, "main line off")
		check("the chosen line off")
		owner.do("PATCH", "/api/trunks/"+mainLine, map[string]any{"enabled": true}).want(t, 200, "main line on")
		if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		check("multi-company mode")
		// A company with a line of its own and no emergency setting tries
		// it as its own, and the Sales line last, while for the calls
		// without a route of their own both are other companies' lines:
		// the answer gives it a route of its own (decision P71).
		owner.do("PUT", "/api/trunks/"+backup+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": main}}}).
			want(t, 200, "assign the backup line")
		check("multi-company mode, a company with a line of its own")
		ans := owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency").data()
		var mainRoute map[string]any
		for _, it := range ans["routes"].([]any) {
			if r := it.(map[string]any); r["department_id"] == main {
				mainRoute = r
			}
		}
		if mainRoute == nil {
			t.Fatalf("no route of the main company in %v", ans["routes"])
		}
		var marks []string
		for _, it := range mainRoute["lines"].([]any) {
			h := it.(map[string]any)
			marks = append(marks, fmt.Sprintf("%s:%v", h["trunk_id"], h["last_resort"]))
		}
		if want := []string{mainLine + ":false", backup + ":false", salesLine + ":true"}; !reflect.DeepEqual(marks, want) {
			t.Errorf("the main company's route %v, want %v", marks, want)
		}

		// What a department role learns: its own department's route and
		// callers, the lines it sees by id, the others counted in place.
		ans = gina.do("GET", "/api/emergency", nil).want(t, 200, "sales' emergency").data()
		routes := ans["routes"].([]any)
		if len(routes) != 2 || routes[1].(map[string]any)["department_id"] != sales {
			t.Fatalf("sales sees the routes %v", routes)
		}
		for _, it := range routes {
			r := it.(map[string]any)
			named, hidden := 0, 0
			for _, h := range r["lines"].([]any) {
				switch id := h.(map[string]any)["trunk_id"]; id {
				case "":
					hidden++
				case salesLine:
					named++
				default:
					t.Errorf("sales learns of line %v in %v", id, r)
				}
			}
			if named != 1 || hidden != 2 || r["hidden_lines"] != 2.0 {
				t.Errorf("sales' route %v: %d named, %d hidden", r, named, hidden)
			}
		}
		if c := ans["callers"].([]any); len(c) != 0 {
			t.Errorf("sales learns of callers of other departments: %v", c)
		}
		ans = sam.do("GET", "/api/emergency", nil).want(t, 200, "support's emergency").data()
		for _, it := range ans["routes"].([]any) {
			if d := it.(map[string]any)["department_id"]; d != "" && d != support {
				t.Errorf("support learns of the route of department %v", d)
			}
		}

		for _, id := range []string{mainLine, backup, salesLine} {
			owner.do("PATCH", "/api/trunks/"+id, map[string]any{"enabled": false}).want(t, 200, fmt.Sprintf("line %s off", id))
		}
		check("no line on")
	})
}

// The callers with a number of their own name extensions and devices: a
// role that reads the call rules of a department but not its extensions
// or phones learns none of them, one that reads extensions but not
// phones learns the extensions only, as GET /api/extensions and GET
// /api/devices would show them.
func TestEmergencyCallersNeedTheRightToSeeExtensionsAndPhones(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		sales := s.department(owner, "Sales")
		x := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sven", "department_id": sales,
			"emergency_caller_id": "+493023125007"}).want(t, 201, "extension").data()["id"].(string)
		owner.do("POST", "/api/devices", map[string]any{"extension_id": x, "name": "Lobby phone", "kind": "desk_phone",
			"emergency_caller_id": "+493023125008"}).want(t, 201, "device")
		role := func(key string, perms ...string) {
			owner.do("POST", "/api/roles", map[string]any{"key": key, "name": key, "base_role": "user", "permissions": perms}).
				want(t, 201, "role "+key)
		}
		role("rules_only", "route.view")
		role("rules_and_extensions", "route.view", "extension.view")
		role("rules_extensions_phones", "route.view", "extension.view", "device.view")
		want := map[string][2]int{"rules_only": {0, 0}, "rules_and_extensions": {1, 0}, "rules_extensions_phones": {1, 1}}
		for i, key := range []string{"rules_only", "rules_and_extensions", "rules_extensions_phones"} {
			s.addUser(owner, key, sales, key)
			c := s.login(key, key+"-password", fmt.Sprintf("192.0.2.%d", 191+i))
			ans := c.do("GET", "/api/emergency", nil).want(t, 200, "emergency "+key).data()
			exts, devs := 0, 0
			for _, it := range ans["callers"].([]any) {
				if it.(map[string]any)["device_id"] == "" {
					exts++
				} else {
					devs++
				}
			}
			if got := [2]int{exts, devs}; got != want[key] || ans["callers_total"] != float64(exts+devs) {
				t.Errorf("%s learns of %d extensions and %d devices (total %v), want %v: %v", key, exts, devs,
					ans["callers_total"], want[key], ans["callers"])
			}
		}
	})
}

// Switching multi-company mode in the settings reaches the calling
// directory at once, so the emergency order follows it: another company's
// line becomes a last resort, without any other change on the server.
func TestMultiCompanyModeChangesTheEmergencyOrderAtOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(o *Options) {
			// The directory's job runs as on a server: it reads again only
			// after a change.
			c, err := calling.New(o.Store, o.Secret)
			if err != nil {
				t.Fatal(err)
			}
			o.Calling = c
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			go c.Directory().Run(ctx)
		})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		sales := s.department(owner, "Sales")
		line := owner.do("POST", "/api/trunks", map[string]any{"name": "Sales line", "template_id": "generic", "transport": "udp",
			"main_number": "+493023125100", "numbers": []string{"+493023125100"},
			"settings": map[string]any{"mode": "address", "host": "192.0.2.20", "caller_id_mode": "pai"}}).want(t, 201, "line").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+line+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": sales}}}).
			want(t, 200, "assign the line")
		lastResort := func() bool {
			ans := owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency").data()
			hop := ans["routes"].([]any)[0].(map[string]any)["lines"].([]any)[0].(map[string]any)
			return hop["last_resort"].(bool)
		}
		if lastResort() {
			t.Fatal("a last resort in single-company mode")
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company on")
		if !lastResort() {
			t.Error("after multi-company mode was switched on, the Sales line is no last resort for the other calls")
		}
	})
}
