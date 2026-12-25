package console

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Two servers pair a bridge through their APIs: the first makes an accept
// bridge and shows its code, the second pastes it.
func TestBridgePairsTwoServersThroughTheAPI(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		a := newServer(t, db, nil)
		ownerA := a.setup()
		made := ownerA.do("POST", "/api/bridges", map[string]any{"name": "Hamburg office", "prefix": "8", "exposed": "200-299"}).
			want(t, 201, "create").data()
		// Without a public address the bridge exists and the code waits.
		if made["mode"] != "accept" || made["pairing_code"] != "" || made["has_password"] != true || made["username"] != "trk-b"+made["id"].(string) {
			t.Fatalf("bridge %v", made)
		}
		id := made["id"].(string)
		if err := db.SetConfig(context.Background(), "nat.external_address", "203.0.113.10"); err != nil {
			t.Fatal(err)
		}
		if r := ownerA.do("POST", "/api/bridges/"+id+"/code", nil); r.status != 403 || r.code() != "step_up_required" {
			t.Fatalf("code without a step-up: %d %s", r.status, r.raw)
		}
		ownerA.stepUp(ownerPassword)
		code := ownerA.do("POST", "/api/bridges/"+id+"/code", nil).want(t, 200, "code").data()["pairing_code"].(string)
		c, err := bridges.DecodeCode(code)
		if err != nil || c.Host != "203.0.113.10" || c.Port != 5060 || c.Username != "trk-b"+id || len(c.Password) != 40 {
			t.Fatalf("code %+v %v", c, err)
		}
		// A server does not pair with itself.
		if r := ownerA.do("POST", "/api/bridges/pair", map[string]any{"code": code, "prefix": "9"}); r.status != 400 || r.code() != "bridge_code_own" {
			t.Fatalf("own code: %d %s", r.status, r.raw)
		}

		other := storetest.Migrated(t)
		b := newServer(t, other, nil)
		ownerB := b.setup()
		if r := ownerB.do("POST", "/api/bridges/pair", map[string]any{"code": "npbx1-nonsense", "prefix": "9"}); r.status != 400 || r.code() != "bridge_code_invalid" {
			t.Fatalf("bad code: %d %s", r.status, r.raw)
		}
		paired := ownerB.do("POST", "/api/bridges/pair", map[string]any{"code": code, "prefix": "9", "exposed": "100-199"}).
			want(t, 201, "pair").data()
		if paired["mode"] != "register" || paired["host"] != "203.0.113.10" || paired["username"] != "trk-b"+id ||
			paired["name"] != "Hamburg office" || paired["prefix"] != "9" || paired["has_password"] != true || paired["peer_server_id"] != c.ServerID {
			t.Fatalf("paired %v", paired)
		}
		// Neither the list, the bridge nor the audit log shows a password.
		for _, path := range []string{"/api/bridges", "/api/bridges/" + paired["id"].(string), "/api/audit-log?limit=50"} {
			if raw := string(ownerB.do("GET", path, nil).want(t, 200, path).raw); strings.Contains(raw, c.Password) {
				t.Errorf("%s shows the password", path)
			}
		}
		if raw := string(ownerA.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw); strings.Contains(raw, c.Password) ||
			!strings.Contains(raw, `"bridge.created"`) || !strings.Contains(raw, `"bridge.code_shown"`) {
			t.Errorf("audit of the first server: %s", raw)
		}
		if raw := string(ownerB.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw); !strings.Contains(raw, `"bridge.paired"`) {
			t.Error("no audit entry bridge.paired")
		}

		// A new password changes the code; the old one no longer fits.
		next := ownerA.do("POST", "/api/bridges/"+id+"/password", nil).want(t, 200, "password").data()["pairing_code"].(string)
		if nc, err := bridges.DecodeCode(next); err != nil || nc.Password == c.Password {
			t.Fatalf("new code %+v %v", nc, err)
		}
		// A register bridge has no password of its own.
		ownerB.stepUp(ownerPassword)
		if r := ownerB.do("POST", "/api/bridges/"+paired["id"].(string)+"/password", nil); r.status != 409 || r.code() != "bridge_no_password" {
			t.Fatalf("password of a register bridge: %d %s", r.status, r.raw)
		}
		upd := ownerA.do("PATCH", "/api/bridges/"+id, map[string]any{"call_limit": 4, "exposed": "201,202", "host": "198.51.100.1"}).
			want(t, 200, "update").data()
		if upd["call_limit"] != float64(4) || upd["exposed"] != "201,202" || upd["host"] != "" {
			t.Fatalf("updated %v", upd)
		}
		main := defaultDepartment(t, ownerA)
		ownerA.do("PATCH", "/api/bridges/"+id, map[string]any{"department_id": main, "codecs": []string{"alaw"}}).want(t, 200, "department and codecs")
		if _, d := lastAudit(t, db, "bridge.updated"); fmt.Sprint(d) != "map[codecs:[alaw] department_id:"+main+"]" {
			t.Errorf("the entry of a new department and codecs: %v", d)
		}
		if r := ownerA.do("PATCH", "/api/bridges/"+id, map[string]any{"mode": "address"}); r.status != 400 || r.code() != "bridge_mode_invalid" {
			t.Fatalf("mode change: %d %s", r.status, r.raw)
		}
		ownerA.do("DELETE", "/api/bridges/"+id, nil).want(t, 200, "delete")
		if r := ownerA.do("GET", "/api/bridges/"+id, nil); r.status != 404 || r.code() != "bridge_not_found" {
			t.Fatalf("after delete: %d %s", r.status, r.raw)
		}
	})
}

func TestBridgesBelongToTheWholeServer(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.171")
		if r := gina.do("POST", "/api/bridges", map[string]any{"name": "Own", "prefix": "8"}); r.status != 403 {
			t.Fatalf("a department role made a bridge: %d %s", r.status, r.raw)
		}
		// A bridge limited to another department is not there for her.
		main := defaultDepartment(t, owner)
		other := owner.do("POST", "/api/bridges", map[string]any{"name": "Head office", "prefix": "8", "department_id": main}).
			want(t, 201, "create").data()["id"].(string)
		if r := gina.do("GET", "/api/bridges/"+other, nil); r.status != 404 && r.status != 403 {
			t.Fatalf("another department's bridge: %d %s", r.status, r.raw)
		}
		// A prefix that an extension starts with is refused, and an
		// extension under a bridge's prefix too.
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Desk"}).want(t, 201, "extension")
		if r := owner.do("POST", "/api/bridges", map[string]any{"name": "Clash", "prefix": "3"}); r.status != 409 || r.code() != "bridge_prefix_number" {
			t.Fatalf("prefix of an extension: %d %s", r.status, r.raw)
		}
		if r := owner.do("POST", "/api/extensions", map[string]any{"number": "801", "name": "Under"}); r.status != 409 || r.code() != "number_bridge_prefix" {
			t.Fatalf("extension under a prefix: %d %s", r.status, r.raw)
		}
	})
}

// The dry run of call routing sends a number with a bridge's prefix across
// the bridge, as the engine does (#444).
func TestDryRunShowsABridgeCall(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.do("POST", "/api/bridges", map[string]any{"name": "Hamburg office", "prefix": "8", "exposed": "200-299"}).want(t, 201, "bridge")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
		got := owner.do("POST", "/api/outbound-rules/dry-run", map[string]any{"extension_id": ext, "number": "8250"}).want(t, 200, "dry run").data()
		trunks := got["trunks"].([]any)
		if got["kind"] != "outbound" || got["bridge"] != true || len(trunks) != 1 {
			t.Fatalf("dry run %v", got)
		}
		if first := trunks[0].(map[string]any); first["trunk_name"] != "Hamburg office" || first["number"] != "250" || first["caller_id"] != "201" {
			t.Errorf("bridge row %v", first)
		}
		if got := owner.do("POST", "/api/outbound-rules/dry-run", map[string]any{"extension_id": ext, "number": "202"}).want(t, 200, "dry run").data(); got["bridge"] != false {
			t.Errorf("an internal number: %v", got)
		}
	})
}

// An outbound rule names a bridge (#443): the dry run shows it as the way
// out, a deleted bridge leaves the rules, and a department role names only
// one its people may call across. Whether the other side may call out over
// this server's lines is off until a system role turns it on, and the audit
// log says so.
func TestAnOutboundRuleNamesABridge(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		main := defaultDepartment(t, owner)
		bridge := func(name, dept string) string {
			return owner.do("POST", "/api/bridges", map[string]any{"name": name, "department_id": dept}).want(t, 201, name).data()["id"].(string)
		}
		all, theirs, ours := bridge("Hamburg office", ""), bridge("Head office", main), bridge("Sales link", sales)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
		rule := owner.do("POST", "/api/outbound-rules", map[string]any{"name": "Out", "trunk_ids": []string{"b" + all, "b" + theirs}}).want(t, 201, "rule").data()["id"].(string)
		got := owner.do("POST", "/api/outbound-rules/dry-run", map[string]any{"extension_id": ext, "number": "040 66969123"}).want(t, 200, "dry run").data()
		first := got["trunks"].([]any)[0].(map[string]any)
		if got["kind"] != "outbound" || got["bridge"] != false || first["trunk_id"] != "b"+all || first["bridge"] != true ||
			first["number"] != "+494066969123" {
			t.Fatalf("dry run %v", got)
		}
		if got := owner.do("POST", "/api/outbound-rules/dry-run", map[string]any{"extension_id": ext, "number": "116117"}).want(t, 200, "help line").data(); got["kind"] != "no_route" ||
			got["trunks"].([]any)[0].(map[string]any)["skipped"] != "help_line" {
			t.Errorf("a help line: %v", got)
		}
		owner.do("DELETE", "/api/bridges/"+all, nil).want(t, 200, "delete")
		if r := owner.do("GET", "/api/outbound-rules/"+rule, nil).want(t, 200, "rule").data()["trunk_ids"].([]any); len(r) != 1 || r[0] != "b"+theirs {
			t.Errorf("after the delete the rule names %v", r)
		}
		if r := owner.do("POST", "/api/outbound-rules", map[string]any{"name": "Gone", "trunk_ids": []string{"b" + all}}); r.status != 404 || r.code() != "trunk_not_found" {
			t.Errorf("a bridge that is gone: %d %s", r.status, r.raw)
		}

		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.171")
		own := map[string]any{"name": "Sales out", "department_id": sales, "trunk_ids": []string{"b" + ours}}
		gina.do("POST", "/api/outbound-rules", own).want(t, 201, "a rule of Sales over its bridge")
		own["trunk_ids"] = []string{"b" + theirs}
		if r := gina.do("POST", "/api/outbound-rules", own); r.status != 400 || r.code() != "trunk_not_assigned" {
			t.Errorf("a rule of Sales over another department's bridge: %d %s", r.status, r.raw)
		}

		if b := owner.do("GET", "/api/bridges/"+ours, nil).want(t, 200, "bridge").data(); b["outside_calls"] != false {
			t.Errorf("a new bridge lets the other side call out: %v", b)
		}
		if r := gina.do("PATCH", "/api/bridges/"+ours, map[string]any{"outside_calls": true}); r.status != 403 {
			t.Errorf("a department role let the other side call out: %d %s", r.status, r.raw)
		}
		// Turning it on takes the password again and a daily limit (#2641)
		on := map[string]any{"outside_calls": true, "outside_daily_minutes": 60}
		if r := owner.do("PATCH", "/api/bridges/"+ours, on); r.status != 403 || r.code() != "step_up_required" {
			t.Errorf("turned on without a step-up: %d %s", r.status, r.raw)
		}
		owner.stepUp(ownerPassword)
		if r := owner.do("PATCH", "/api/bridges/"+ours, map[string]any{"outside_calls": true}); r.status != 400 || r.code() != "bridge_outside_minutes" {
			t.Errorf("turned on without daily minutes: %d %s", r.status, r.raw)
		}
		if b := owner.do("PATCH", "/api/bridges/"+ours, on).want(t, 200, "on").data(); b["outside_calls"] != true ||
			b["outside_daily_minutes"] != 60.0 || b["outside_call_limit"] != 3.0 {
			t.Errorf("turned on: %v", b)
		}
		// Letting in more takes the password again, less does not
		s.clock.Add(authn.StepUpWindow + time.Minute)
		for _, in := range []map[string]any{{"outside_daily_minutes": 61}, {"outside_call_limit": 4}} {
			if r := owner.do("PATCH", "/api/bridges/"+ours, in); r.status != 403 || r.code() != "step_up_required" {
				t.Errorf("%v without a step-up: %d %s", in, r.status, r.raw)
			}
		}
		owner.do("PATCH", "/api/bridges/"+ours, map[string]any{"outside_daily_minutes": 59, "outside_call_limit": 2}).want(t, 200, "less")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/bridges/"+ours, map[string]any{"outside_daily_minutes": 60, "outside_call_limit": 3}).want(t, 200, "more with it")
		for name, in := range map[string]map[string]any{"bridge_outside_minutes": {"outside_daily_minutes": 0}, "bridge_outside_limit": {"outside_call_limit": 0}} {
			if r := owner.do("PATCH", "/api/bridges/"+ours, in); r.status != 400 || r.code() != name {
				t.Errorf("a limit taken away: %d %s", r.status, r.raw)
			}
		}
		asks := func() bool {
			return strings.Contains(string(owner.do("GET", "/api/console/home", nil).want(t, 200, "home").raw), `"bridge_without_limit"`)
		}
		if asks() {
			t.Error("Admin Home asks for a limit that is set")
		}
		// One from before the limits goes on, can be renamed, and Admin Home
		// asks for the limit
		if _, err := db.Exec(t.Context(), `UPDATE bridges SET outside_daily_minutes = 0, outside_call_limit = 0 WHERE id = ?`, ours); err != nil {
			t.Fatal(err)
		}
		owner.do("PATCH", "/api/bridges/"+ours, map[string]any{"name": "Renamed"}).want(t, 200, "rename")
		if !asks() {
			t.Error("Admin Home does not ask for the limit of a bridge without one")
		}
		if raw := string(owner.do("GET", "/api/audit-log?limit=5", nil).want(t, 200, "audit").raw); !strings.Contains(raw, "outside_calls") {
			t.Errorf("no audit entry names the change: %s", raw)
		}

		// Sharing the states of extensions is the system roles' too (#445).
		if b := owner.do("GET", "/api/bridges/"+ours, nil).want(t, 200, "bridge").data(); b["share_presence"] != false {
			t.Errorf("a new bridge shares the states of extensions: %v", b)
		}
		if r := gina.do("PATCH", "/api/bridges/"+ours, map[string]any{"share_presence": true}); r.status != 403 {
			t.Errorf("a department role shared the states: %d %s", r.status, r.raw)
		}
		if b := owner.do("PATCH", "/api/bridges/"+ours, map[string]any{"share_presence": true}).want(t, 200, "share").data(); b["share_presence"] != true {
			t.Errorf("shared: %v", b)
		}
		if raw := string(owner.do("GET", "/api/audit-log?limit=5", nil).want(t, 200, "audit").raw); !strings.Contains(raw, "share_presence") {
			t.Errorf("no audit entry names the shared states: %s", raw)
		}
	})
}
