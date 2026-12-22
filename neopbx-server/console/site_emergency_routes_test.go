package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A site keeps an emergency caller ID of its own (#1859): it saves in
// E.164, a number in another form is refused, an empty one clears it, and
// the Emergency calls answer names for each site the number its phones
// show and where it comes from.
func TestASiteKeepsItsEmergencyCallerID(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		trunk := newTrunk(t, owner)
		owner.do("PUT", "/api/emergency", map[string]any{"trunk_id": trunk, "caller_id": "+493023125000"}).want(t, 200, "server")
		site := owner.do("POST", "/api/sites", map[string]any{"name": "Hamburg", "department_id": main, "emergency_caller_id": "+494066969900"}).
			want(t, 201, "site").data()
		id := site["id"].(string)
		if site["emergency_caller_id"] != "+494066969900" {
			t.Fatalf("site %v", site)
		}
		if a := owner.do("PATCH", "/api/sites/"+id, map[string]any{"emergency_caller_id": "040 66969900"}); a.status != 400 || a.code() != "phone_number_invalid" {
			t.Fatalf("a number that is not E.164: %d %s", a.status, a.raw)
		}
		bySite := func() map[string]any {
			t.Helper()
			for _, x := range owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency").data()["site_caller_ids"].([]any) {
				if e := x.(map[string]any); e["site_id"] == id {
					return e
				}
			}
			t.Fatal("the site is not in site_caller_ids")
			return nil
		}
		if e := bySite(); e["caller_id"] != "+494066969900" || e["source"] != "site" {
			t.Errorf("with the site's number: %v", e)
		}
		owner.do("PATCH", "/api/sites/"+id, map[string]any{"emergency_caller_id": ""}).want(t, 200, "cleared")
		if e := bySite(); e["caller_id"] != "+493023125000" || e["source"] != "server" {
			t.Errorf("without the site's number: %v", e)
		}

		// Try a number names where the emergency caller ID comes from
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
		if em := owner.do("POST", "/api/emergency/dry-run", map[string]any{"extension_id": ext, "number": "112"}).want(t, 200, "dry run").data(); em["caller_id_source"] != "server" {
			t.Errorf("dry run source %v", em["caller_id_source"])
		}
		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"emergency_caller_id": "+493023125201"}).want(t, 200, "own number")
		if em := owner.do("POST", "/api/emergency/dry-run", map[string]any{"extension_id": ext, "number": "112"}).want(t, 200, "dry run").data(); em["caller_id_source"] != "extension" {
			t.Errorf("dry run source with the extension's own number %v", em["caller_id_source"])
		}
		// A role with route.view and no trunk.view sees no site, as on
		// the Sites page (review 89)
		owner.do("POST", "/api/sites", map[string]any{"name": "Potsdam", "emergency_caller_id": "+493310312500"}).want(t, 201, "a site of no department")
		owner.do("POST", "/api/roles", map[string]any{"key": "routes", "name": "Routes", "base_role": "group_admin",
			"permissions": []string{"route.view"}}).want(t, 201, "route.view role")
		s.addUser(owner, "rita", main, "routes")
		rita := s.login("rita", "rita-password", "192.0.2.175")
		if got := rita.do("GET", "/api/emergency", nil).want(t, 200, "emergency as rita").data()["site_caller_ids"].([]any); len(got) != 0 {
			t.Errorf("a role without trunk.view sees the sites %v", got)
		}
	})
}

// A site's line with outgoing calls off still carries its emergency calls
// first (#1997), so the Emergency calls page does not call it off; a line
// that is off is (review 86, finding 7).
func TestASitesLineWithOutgoingCallsOffIsNotOff(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		vienna := s.department(owner, "Vienna office")
		trunk := newTrunk(t, owner)
		owner.do("PUT", "/api/emergency/departments/"+vienna, map[string]any{"trunk_id": trunk, "caller_id": "+431034567"}).want(t, 200, "Vienna's line")
		site := owner.do("POST", "/api/sites", map[string]any{"name": "Vienna", "department_id": vienna}).want(t, 201, "site").data()["id"].(string)
		owner.do("PATCH", "/api/sites/"+site, map[string]any{"country": "AT"}).want(t, 200, "Austria")
		line := func() string {
			t.Helper()
			for _, x := range owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency").data()["sites"].([]any) {
				if e := x.(map[string]any); e["site_id"] == site {
					return e["line"].(string)
				}
			}
			t.Fatal("the site is not listed")
			return ""
		}
		owner.do("PATCH", "/api/trunks/"+trunk, map[string]any{"outbound": false}).want(t, 200, "outgoing off")
		if got := line(); got == "off" {
			t.Errorf("a line with outgoing calls off is called %q", got)
		}
		owner.do("PATCH", "/api/trunks/"+trunk, map[string]any{"enabled": false}).want(t, 200, "line off")
		if got := line(); got != "off" {
			t.Errorf("a line that is off is called %q", got)
		}
	})
}
