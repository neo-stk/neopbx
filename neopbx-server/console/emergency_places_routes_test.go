package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The main office, a site and a phone keep where they are and who is told
// (#2696): what a request leaves out stays, a wrong address is refused and
// names its part, only who may change the server's lines sees any of it, and
// the audit log says that there is a location, not which.
func TestThePlacesOfEmergencyCalls(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		site := owner.do("POST", "/api/sites", map[string]any{"name": "Boston"}).want(t, 201, "site").data()["id"].(string)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
		phone := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Desk", "kind": "desk_phone"}).want(t, 201, "phone").data()["id"].(string)
		office := map[string]any{"house_number": "350", "street": "Fifth Avenue", "city": "New York", "state": "ny", "postal_code": "10118", "country": "us", "floor": "3"}

		owner.do("PUT", "/api/emergency/places/main", map[string]any{"location": office, "extension_ids": []string{ext}}).want(t, 200, "the main office")
		places := owner.do("PUT", "/api/emergency/places/main", map[string]any{"addresses": []string{"desk@fernhill.example"}}).want(t, 200, "its addresses").data()["places"].([]any)
		got := places[0].(map[string]any)
		if l := got["location"].(map[string]any); got["id"] != "main" || l["street"] != "Fifth Avenue" || l["state"] != "NY" || l["country"] != "US" {
			t.Errorf("the main office: %v", got)
		}
		if p := got["people"].([]any); len(p) != 1 || p[0].(map[string]any)["number"] != "201" || len(got["addresses"].([]any)) != 1 {
			t.Errorf("who is told there: %v", got)
		}
		if b := places[1].(map[string]any); b["id"] != site || b["name"] != "Boston" || b["location"].(map[string]any)["street"] != "" {
			t.Errorf("a site nobody set up: %v", b)
		}
		owner.do("PUT", "/api/emergency/phones/"+phone, map[string]any{"location": map[string]any{"room": "Suite 7B"}}).want(t, 200, "a phone's room")
		if p := owner.do("GET", "/api/emergency/places", nil).want(t, 200, "places").data()["phones"].([]any); len(p) != 1 || p[0].(map[string]any)["location"].(map[string]any)["room"] != "Suite 7B" {
			t.Errorf("the phones: %v", p)
		}

		for name, c := range map[string]struct {
			path, code string
			status     int
			body       map[string]any
		}{
			"a ZIP code of another country": {"places/main", "emergency_place_invalid", 400, map[string]any{"location": map[string]any{"street": "Fifth Avenue", "city": "New York", "state": "NY", "postal_code": "12", "country": "US"}}},
			"an address that is none":       {"places/" + site, "emergency_place_invalid", 400, map[string]any{"addresses": []string{"desk"}}},
			"an extension that is none":     {"places/" + site, "extension_not_found", 404, map[string]any{"extension_ids": []string{"999999999"}}},
			"a site that is none":           {"places/999999999", "site_not_found", 404, map[string]any{}},
			"a phone that is none":          {"phones/999999999", "device_not_found", 404, map[string]any{"location": map[string]any{}}},
		} {
			if a := owner.do("PUT", "/api/emergency/"+c.path, c.body); a.status != c.status || a.code() != c.code {
				t.Errorf("%s: %d %s", name, a.status, a.raw)
			}
		}
		log := string(owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit").raw)
		if strings.Contains(log, "Fifth") || strings.Contains(log, "Suite 7B") || !strings.Contains(log, "with_location") {
			t.Errorf("the audit log: %s", log)
		}

		s.addUser(owner, "gina", main, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.176")
		if a := gina.do("GET", "/api/emergency/places", nil); a.status != 403 {
			t.Errorf("a group admin reads the places: %d %s", a.status, a.raw)
		}
	})
}

// A line sends locations only over TCP or TLS, and one that goes back to UDP
// loses the setting (#2696).
func TestALineSendsLocationsOnlyOverTCPOrTLS(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		trunk := newTrunk(t, owner)
		set := func(body map[string]any) answer { t.Helper(); return owner.do("PATCH", "/api/trunks/"+trunk, body) }
		if a := set(map[string]any{"transport": "udp", "emergency_location": true}); a.status != 400 || a.code() != "emergency_location_transport" {
			t.Errorf("over UDP: %d %s", a.status, a.raw)
		}
		if a := set(map[string]any{"transport": "tcp", "emergency_location": true}).want(t, 200, "over TCP").data(); a["emergency_location"] != true {
			t.Errorf("over TCP: %v", a)
		}
		if a := set(map[string]any{"name": "Main line"}).want(t, 200, "a new name").data(); a["emergency_location"] != true {
			t.Errorf("a new name turned it off: %v", a)
		}
		if a := set(map[string]any{"transport": "udp"}).want(t, 200, "back to UDP").data(); a["emergency_location"] != false {
			t.Errorf("back to UDP: %v", a)
		}
	})
}
