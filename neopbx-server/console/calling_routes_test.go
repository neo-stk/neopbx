package console

import (
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The routes of core calling, through the whole pipeline. Numbers come
// from the Bundesnetzagentur's range for made-up numbers in Berlin.

func TestDevicePasswordIsShownOnceAndRevealNeedsAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Reception"}).want(t, 201, "extension").data()
		if ext["number"] != "201" || ext["account_id"] != nil || ext["outbound_calls"] != "all" {
			t.Fatalf("extension %v", ext)
		}
		// Adding a device and making a new password hand out a SIP login: a
		// browser session needs the step-up Show password needs (#372), an API
		// token with device.edit does not.
		body := map[string]any{"extension_id": ext["id"], "name": "Desk", "kind": "desk_phone"}
		if a := owner.do("POST", "/api/devices", body); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("add a device without a step-up: %d %s", a.status, a.raw)
		}
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "provisioning", "permissions": []string{"device.edit", "device.view"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.62")
		script.bearer = tok
		byToken := script.do("POST", "/api/devices", map[string]any{"extension_id": ext["id"], "name": "Script phone"}).want(t, 201, "token adds a device").data()
		script.do("POST", "/api/devices/"+byToken["id"].(string)+"/password", nil).want(t, 200, "token makes a new password")
		if a := owner.do("POST", "/api/devices/"+byToken["id"].(string)+"/password", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("new password without a step-up: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/devices/"+byToken["id"].(string)+"/password/reveal", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("reveal without a step-up: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/devices/"+byToken["id"].(string), nil).want(t, 200, "delete the token's device")
		owner.stepUp(ownerPassword)
		dev := owner.do("POST", "/api/devices", body).want(t, 201, "device").data()
		password, _ := dev["sip_password"].(string)
		if len(password) != 40 || dev["sip_username"] != "dev-"+dev["id"].(string) {
			t.Fatalf("device %v", dev)
		}
		id := dev["id"].(string)
		for _, path := range []string{"/api/devices/" + id, "/api/devices", "/api/devices?extension_id=" + ext["id"].(string)} {
			if a := owner.do("GET", path, nil).want(t, 200, path); strings.Contains(string(a.raw), password) || strings.Contains(string(a.raw), "sip_password") {
				t.Errorf("%s shows the password: %s", path, a.raw)
			}
		}
		if got := owner.do("POST", "/api/devices/"+id+"/password/reveal", nil).want(t, 200, "reveal").data()["sip_password"]; got != password {
			t.Fatalf("reveal gave %v", got)
		}
		next := owner.do("POST", "/api/devices/"+id+"/password", nil).want(t, 200, "regenerate").data()["sip_password"]
		if next == password || len(next.(string)) != 40 {
			t.Fatalf("a new password %v", next)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"extension.created", "device.created", "device.password_revealed", "device.password_regenerated"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		if strings.Contains(string(log.raw), password) || strings.Contains(string(log.raw), next.(string)) {
			t.Error("the audit log holds a SIP password")
		}
	})
}

func TestCallingRoutesKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.170")

		mine := gina.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sales desk", "department_id": sales}).
			want(t, 201, "own department").data()["id"].(string)
		if a := gina.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Elsewhere", "department_id": main}); a.status != 403 {
			t.Errorf("an extension in another department: %d %s", a.status, a.raw)
		}
		other := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Head office"}).want(t, 201, "owner").data()["id"].(string)
		for _, req := range []struct{ method, path string }{
			{"GET", "/api/extensions/" + other}, {"PATCH", "/api/extensions/" + other}, {"DELETE", "/api/extensions/" + other},
		} {
			var body any
			if req.method == "PATCH" {
				body = map[string]any{"name": "Taken over"}
			}
			if a := gina.do(req.method, req.path, body); a.status != 404 {
				t.Errorf("%s %s of another department: %d %s", req.method, req.path, a.status, a.raw)
			}
		}
		list := gina.do("GET", "/api/extensions", nil).want(t, 200, "list").items()
		if len(list) != 1 || list[0].(map[string]any)["id"] != mine {
			t.Errorf("the group admin lists %v", list)
		}
		nums := gina.do("GET", "/api/numbers", nil).want(t, 200, "numbers").items()
		if len(nums) != 1 {
			t.Errorf("the group admin sees numbers %v", nums)
		}
		// 201 is taken by a department she cannot see: not free, no owner.
		if got := gina.do("GET", "/api/numbers/201", nil).want(t, 200, "lookup").data(); got["free"] != false || got["owner"] != nil {
			t.Errorf("lookup of another department's number: %v", got)
		}
		// Trunks belong to the server: only a system role changes them,
		// and a department sees the trunks it may use.
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"}}).want(t, 201, "trunk").data()["id"].(string)
		if a := gina.do("POST", "/api/trunks", map[string]any{"name": "Own", "settings": map[string]any{"mode": "address", "host": "192.0.2.11"}}); a.status != 403 {
			t.Errorf("a department role made a trunk: %d", a.status)
		}
		// In single-company mode a trunk assigned to no department is open
		// to every department, so Sales sees the trunk its calls go out on
		// (#241), but not the provider account (#244).
		login := owner.do("POST", "/api/trunks", map[string]any{"name": "Registered", "template_id": "generic", "transport": "udp",
			"password": "test-only-trunk-password", "settings": map[string]any{"mode": "register", "host": "192.0.2.13",
				"username": "acct-30231250", "from_user": "acct-30231250", "caller_id_mode": "pai"}}).want(t, 201, "registered trunk").data()
		if got := login["settings"].(map[string]any); got["username"] != "acct-30231250" {
			t.Errorf("the owner does not see the login: %v", got)
		}
		seen := gina.do("GET", "/api/trunks/"+login["id"].(string), nil).want(t, 200, "unassigned trunk").data()
		if got := seen["settings"].(map[string]any); got["username"] != "" || got["from_user"] != "" || got["host"] != "192.0.2.13" {
			t.Errorf("the group admin sees the trunk's settings as %v", got)
		}
		for _, item := range gina.do("GET", "/api/trunks", nil).want(t, 200, "trunks").items() {
			if got := item.(map[string]any)["settings"].(map[string]any); got["username"] != "" {
				t.Errorf("the list shows the group admin a login: %v", got)
			}
		}
		if got := owner.do("GET", "/api/trunks/"+login["id"].(string), nil).want(t, 200, "owner reads").data()["settings"].(map[string]any); got["username"] != "acct-30231250" {
			t.Errorf("the owner reads the trunk without its login: %v", got)
		}
		owner.do("DELETE", "/api/trunks/"+login["id"].(string), nil).want(t, 200, "delete the registered trunk")
		if a := gina.do("POST", "/api/outbound-rules", map[string]any{"name": "Everyone", "trunk_ids": []string{trunk}}); a.status != 403 {
			t.Errorf("a department role made a rule for the server: %d %s", a.status, a.raw)
		}
		owner.do("PUT", "/api/trunks/"+trunk+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": sales, "call_limit": 2}}}).
			want(t, 200, "assign")
		gina.do("GET", "/api/trunks/"+trunk, nil).want(t, 200, "assigned trunk")
		gina.do("POST", "/api/outbound-rules", map[string]any{"name": "Sales out", "department_id": sales, "trunk_ids": []string{trunk}}).
			want(t, 201, "department rule")

		// A trunk assigned to the head office only: Sales may put neither
		// numbers nor its emergency calls on it.
		office := owner.do("POST", "/api/trunks", map[string]any{"name": "Head office line", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.12"}}).want(t, 201, "second trunk").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+office+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": main}}}).
			want(t, 200, "assign to the head office")
		if a := gina.do("GET", "/api/trunks/"+office, nil); a.status != 404 {
			t.Errorf("a trunk the department may not use: %d", a.status)
		}
		if a := gina.do("POST", "/api/dids", map[string]any{"number": "+493023125300", "trunk_id": office, "department_id": sales}); a.code() != "trunk_not_assigned" {
			t.Errorf("a DID on another department's trunk: %d %s", a.status, a.raw)
		}
		did := gina.do("POST", "/api/dids", map[string]any{"number": "+493023125301", "trunk_id": trunk, "department_id": sales}).
			want(t, 201, "a DID on the department's trunk").data()["id"].(string)
		if a := gina.do("PATCH", "/api/dids/"+did, map[string]any{"trunk_id": office}); a.code() != "trunk_not_assigned" {
			t.Errorf("a DID moved to another department's trunk: %d %s", a.status, a.raw)
		}
		if a := gina.do("PUT", "/api/emergency/departments/"+sales, map[string]any{"trunk_id": office, "caller_id": "+493023125301"}); a.code() != "trunk_not_assigned" {
			t.Errorf("emergency calls on another department's trunk: %d %s", a.status, a.raw)
		}
		gina.do("PUT", "/api/emergency/departments/"+sales, map[string]any{"trunk_id": trunk, "caller_id": "+493023125301"}).
			want(t, 200, "emergency calls on the department's trunk")
	})
}

func TestDryRunShowsTheRuleTrunkAndCallerID(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"main_number": "+493023125000", "numbers": []string{"+493023125000", "+493023125001"},
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai", "number_format": "national"}}).
			want(t, 201, "trunk").data()["id"].(string)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna", "outbound_caller_id": "+493023125001"}).
			want(t, 201, "extension").data()["id"].(string)
		owner.do("POST", "/api/outbound-rules", map[string]any{"name": "All", "trunk_ids": []string{trunk}}).want(t, 201, "rule")
		got := owner.do("POST", "/api/outbound-rules/dry-run", map[string]any{"extension_id": ext, "number": "040 66969123"}).want(t, 200, "dry run").data()
		trunks := got["trunks"].([]any)
		first := trunks[0].(map[string]any)
		if got["kind"] != "outbound" || got["number"] != "+494066969123" || first["number"] != "04066969123" ||
			first["caller_id"] != "03023125001" || first["caller_id_e164"] != "+493023125001" || first["skipped"] != "" {
			t.Fatalf("dry run %v", got)
		}
		// The rule sets the number its calls show, one of its lines' (#346)
		rule := owner.do("GET", "/api/outbound-rules", nil).want(t, 200, "rules").data()["items"].([]any)[0].(map[string]any)["id"].(string)
		shows := func(body map[string]any) string {
			t.Helper()
			owner.do("PATCH", "/api/outbound-rules/"+rule, body).want(t, 200, "rule shows")
			d := owner.do("POST", "/api/outbound-rules/dry-run", map[string]any{"extension_id": ext, "number": "040 66969123"}).want(t, 200, "dry run").data()
			return d["trunks"].([]any)[0].(map[string]any)["caller_id_e164"].(string)
		}
		if got := shows(map[string]any{"shows": "main"}); got != "+493023125000" {
			t.Errorf("a rule with the main number shows %s", got)
		}
		if a := owner.do("PATCH", "/api/outbound-rules/"+rule, map[string]any{"shows": "number", "caller_id": "+493023125777"}); a.code() != "rule_caller_id_invalid" {
			t.Errorf("a number of no line: %s", a.raw)
		}
		if got := shows(map[string]any{"shows": "number", "caller_id": "+493023125000"}); got != "+493023125000" {
			t.Errorf("a rule with a number shows %s", got)
		}
		if got := shows(map[string]any{"shows": "extension"}); got != "+493023125001" {
			t.Errorf("a rule back to the extension's number shows %s", got)
		}
		owner.do("POST", "/api/blocked-numbers", map[string]any{"pattern": "+494066969*", "direction": "outbound"}).want(t, 201, "block")
		if got := owner.do("POST", "/api/outbound-rules/dry-run", map[string]any{"extension_id": ext, "number": "040 66969123"}).want(t, 200, "blocked").data(); got["kind"] != "blocked" {
			t.Fatalf("a blocked number: %v", got)
		}
		owner.do("PUT", "/api/emergency", map[string]any{"trunk_id": trunk, "caller_id": "+493023125000"}).want(t, 200, "emergency")
		em := owner.do("POST", "/api/emergency/dry-run", map[string]any{"extension_id": ext, "number": "0112"}).want(t, 200, "emergency dry run").data()
		emTrunk := em["trunks"].([]any)[0].(map[string]any)
		if em["kind"] != "emergency" || em["number"] != "112" || emTrunk["trunk_id"] != trunk || emTrunk["caller_id"] != "03023125000" {
			t.Fatalf("emergency dry run %v", em)
		}
		if a := owner.do("POST", "/api/emergency/dry-run", map[string]any{"extension_id": ext, "number": "202"}); a.code() != "not_emergency_number" {
			t.Fatalf("a non-emergency number: %s", a.raw)
		}
		if emTrunk["carries_caller_id"] != true || em["caller_id_warning"] != false {
			t.Fatalf("emergency dry run through a PAI trunk warns: %v", em)
		}

		// A trunk that sets the From user and sends the caller ID nowhere
		// else cannot carry the emergency caller ID: without a chosen trunk
		// it comes after the PAI trunk, and alone it is tried with a
		// warning (decision P42). A PPI trunk carries it (P42a).
		ppi := owner.do("POST", "/api/trunks", map[string]any{"name": "From line", "template_id": "generic", "transport": "udp",
			"main_number": "+493023125100", "numbers": []string{"+493023125100"},
			"settings": map[string]any{"mode": "address", "host": "192.0.2.20", "from_user": "3023125", "caller_id_mode": "from"}}).
			want(t, 201, "From trunk").data()["id"].(string)
		owner.do("PUT", "/api/emergency", map[string]any{"trunk_id": "", "caller_id": "+493023125000"}).want(t, 200, "no emergency trunk")
		em = owner.do("POST", "/api/emergency/dry-run", map[string]any{"extension_id": ext, "number": "112"}).want(t, 200, "automatic route").data()
		hops := em["trunks"].([]any)
		if len(hops) != 2 || hops[0].(map[string]any)["trunk_id"] != trunk || hops[1].(map[string]any)["trunk_id"] != ppi ||
			hops[1].(map[string]any)["carries_caller_id"] != false || em["caller_id_warning"] != false {
			t.Fatalf("automatic emergency route %v", em)
		}
		owner.do("PATCH", "/api/trunks/"+trunk, map[string]any{"enabled": false}).want(t, 200, "PAI trunk off")
		em = owner.do("POST", "/api/emergency/dry-run", map[string]any{"extension_id": ext, "number": "112"}).want(t, 200, "PPI trunk alone").data()
		if hops := em["trunks"].([]any); len(hops) != 1 || hops[0].(map[string]any)["trunk_id"] != ppi || em["caller_id_warning"] != true {
			t.Fatalf("emergency route through the PPI trunk alone %v", em)
		}
		if _, ok := em["trunks"].([]any)[0].(map[string]any)["outgoing_off"]; ok {
			t.Errorf("a line with outgoing calls on is marked outgoing_off: %v", em)
		}
		// With its outgoing calls off the line is still the route, marked
		// as tried after every line with them on (#1997)
		owner.do("PATCH", "/api/trunks/"+ppi, map[string]any{"outbound": false}).want(t, 200, "PPI trunk outgoing off")
		em = owner.do("POST", "/api/emergency/dry-run", map[string]any{"extension_id": ext, "number": "112"}).want(t, 200, "outgoing off").data()
		if hops := em["trunks"].([]any); len(hops) != 1 || hops[0].(map[string]any)["trunk_id"] != ppi || hops[0].(map[string]any)["outgoing_off"] != true {
			t.Fatalf("emergency route through a line with outgoing calls off %v", em)
		}
	})
}

func TestBulkExtensionsAreAllOrNothing(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		a := owner.do("POST", "/api/extensions/bulk", map[string]any{"items": []any{
			map[string]any{"number": "301", "name": "One"}, map[string]any{"number": "301", "name": "Twin"},
		}})
		if a.status != 409 || a.code() != "number_taken" || !strings.Contains(string(a.raw), "Item 2") {
			t.Fatalf("bulk with a duplicate: %d %s", a.status, a.raw)
		}
		if n := len(owner.do("GET", "/api/extensions", nil).want(t, 200, "list").items()); n != 0 {
			t.Fatalf("%d extensions made by a refused bulk request", n)
		}
		got := owner.do("POST", "/api/extensions/bulk", map[string]any{"items": []any{
			map[string]any{"number": "301", "name": "One"}, map[string]any{"number": "302", "name": "Two"},
		}}).want(t, 201, "bulk").data()["items"].([]any)
		if len(got) != 2 {
			t.Fatalf("bulk made %v", got)
		}
	})
}

// Deleting a department takes what went with it (its outbound rules, its
// bridges) out of the engine's routing at once, not at the next change of
// something else (#473).
func TestDeletingADepartmentReloadsCalling(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		branch := s.department(owner, "Branch")
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"}}).want(t, 201, "trunk").data()["id"].(string)
		rule := owner.do("POST", "/api/outbound-rules", map[string]any{"name": "Branch out", "department_id": branch, "trunk_ids": []string{trunk}}).
			want(t, 201, "rule").data()["id"].(string)
		dir := s.srv.Deps().Calling.Directory()
		has := func() bool {
			r, err := dir.Routing(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range r.Outbound {
				if o.ID == rule {
					return true
				}
			}
			return false
		}
		if !has() {
			t.Fatal("the engine does not have the department's rule")
		}
		owner.do("DELETE", "/api/departments/"+branch, nil).want(t, 200, "delete the department")
		if has() {
			t.Error("the engine still routes with the deleted department's rule")
		}
	})
}

// PATCH with null clears a DID's destination and a trunk's default
// destination; a PATCH that leaves the member out keeps it (#390).
func TestPatchWithNullClearsADestination(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
		to := map[string]any{"kind": "extension", "id": ext}
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}, "default_destination": to}).
			want(t, 201, "trunk").data()["id"].(string)
		did := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125300", "trunk_id": trunk, "destination": to}).
			want(t, 201, "DID").data()["id"].(string)

		owner.do("PATCH", "/api/dids/"+did, map[string]any{"name": "Front desk"}).want(t, 200, "DID name")
		owner.do("PATCH", "/api/trunks/"+trunk, map[string]any{"name": "Carrier 2"}).want(t, 200, "trunk name")
		if got := owner.do("GET", "/api/dids/"+did, nil).want(t, 200, "DID").data()["destination"]; got == nil {
			t.Fatal("a PATCH without destination cleared the DID's")
		}
		if got := owner.do("GET", "/api/trunks/"+trunk, nil).want(t, 200, "trunk").data()["default_destination"]; got == nil {
			t.Fatal("a PATCH without default_destination cleared the trunk's")
		}

		owner.do("PATCH", "/api/dids/"+did, map[string]any{"destination": nil}).want(t, 200, "DID cleared")
		owner.do("PATCH", "/api/trunks/"+trunk, map[string]any{"default_destination": nil}).want(t, 200, "trunk cleared")
		if got := owner.do("GET", "/api/dids/"+did, nil).want(t, 200, "DID").data()["destination"]; got != nil {
			t.Fatalf("the DID still goes to %v", got)
		}
		if got := owner.do("GET", "/api/trunks/"+trunk, nil).want(t, 200, "trunk").data()["default_destination"]; got != nil {
			t.Fatalf("the trunk still goes to %v", got)
		}
	})
}

// A template's hints come in the reader's language with the provider's own
// values in them.
func TestAProvidersHintsAreInTheReadersLanguage(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		de := s.client("192.0.2.90")
		de.cookies, de.headers = owner.cookies, map[string]string{"Accept-Language": "de"}
		for c, want := range map[*client]string{
			owner: "The router must keep UDP connections open for at least 70 seconds.",
			de:    "Der Router muss UDP-Verbindungen mindestens 70 Sekunden offen halten.",
		} {
			variants := c.do("GET", "/api/providers/fonira-sip-trunk", nil).want(t, 200, "template").data()["variants"].([]any)
			notes := variants[0].(map[string]any)["profile"].(map[string]any)["notes"].([]any)
			if !slices.Contains(notes, any(want)) {
				t.Errorf("no %q in %v", want, notes)
			}
		}
	})
}
