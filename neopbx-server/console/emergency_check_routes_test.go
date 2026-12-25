package console

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// POST /api/emergency/check reads a dialled string as the engine reads it
// for the person at their device (P84a): the outside lines of their
// department, and the country of the device's department or site. It
// answers only for the person's own devices.
func TestTheServerSaysWhichDialledStringsAreEmergencyCallsForThePerson(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		berlin := defaultDepartment(t, owner)
		vienna := s.department(owner, "Vienna office")
		trunk := newTrunk(t, owner)
		// Berlin dials out with a 9 in front; Vienna has its own country
		// (P156a) and an emergency line of its own for it.
		owner.do("POST", "/api/outbound-rules", map[string]any{
			"name": "Outside line", "department_id": berlin, "prefix": "9", "strip_digits": 1, "trunk_ids": []string{trunk},
		}).want(t, 201, "outside line")
		owner.do("PUT", "/api/emergency/departments/"+vienna, map[string]any{"trunk_id": trunk, "caller_id": "+431034567"}).want(t, 200, "Vienna's line")
		owner.do("POST", "/api/extensions", map[string]any{"number": "143", "name": "Workshop", "department_id": berlin}).want(t, 201, "extension 143")
		site := owner.do("POST", "/api/sites", map[string]any{"name": "Vienna", "department_id": vienna}).want(t, 201, "site").data()["id"].(string)
		owner.do("PATCH", "/api/sites/"+site, map[string]any{"country": "AT"}).want(t, 200, "Austria")

		webDevice := func(username, department, number string) (*client, string) {
			t.Helper()
			id := s.addUser(owner, username, department, "user")
			owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": username, "department_id": department, "account_id": id}).
				want(t, 201, "extension "+number)
			var account int64
			if err := json.Unmarshal([]byte(id), &account); err != nil {
				t.Fatal(err)
			}
			cred, err := s.srv.Deps().Calling.IssueWebCredential(context.Background(), account, calling.Client{}, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			return s.login(username, username+"-password", "192.0.2.10"+number[2:]), cred.DeviceID
		}
		udo, udoDev := webDevice("udo", berlin, "201")
		ulla, ullaDev := webDevice("ulla", vienna, "202")

		check := func(c *client, device, number, want string) {
			t.Helper()
			got := c.do("POST", "/api/emergency/check", map[string]any{"number": number, "device_id": device}).want(t, 200, number).data()
			if want == "extension" || got["extension"] != false {
				if want != "extension" || got["extension"] != true || got["emergency"] != false || got["number"] != nil {
					t.Fatalf("%q from %s: %v, want %q", number, device, got, want)
				}
				return
			}
			if want == "" {
				if got["emergency"] != false || got["number"] != nil {
					t.Fatalf("%q from %s: %v, want no emergency call", number, device, got)
				}
				return
			}
			if got["emergency"] != true || got["number"] != want {
				t.Fatalf("%q from %s: %v, want %s", number, device, got, want)
			}
		}
		// Berlin: the outside line's 9 comes off, Germany's numbers count
		check(udo, udoDev, "112", "112")
		check(udo, udoDev, "9112", "112")
		check(udo, udoDev, "9#31#*31#112##", "112")
		check(udo, udoDev, "112 ext 5", "112")
		check(udo, udoDev, "3651112", "")
		check(udo, udoDev, "144", "")
		check(udo, udoDev, "202", "extension")
		check(udo, udoDev, "299", "")
		// Switzerland's help line 143 is Berlin's extension 143; one of a country
		// the server has a site in is no extension, but the emergency call
		check(udo, udoDev, "143", "extension")
		check(ulla, ullaDev, "142", "142")
		check(udo, udoDev, "0143", "")
		check(udo, "", "9112", "112")
		check(udo, udoDev, strings.Repeat("#31#", 20)+"112", "")
		// Vienna: Austria's numbers before the server's, and Berlin's line
		// is not Vienna's
		check(ulla, ullaDev, "144", "144")
		check(ulla, ullaDev, "133", "133")
		check(ulla, ullaDev, "110", "110")
		check(ulla, ullaDev, "9112", "")

		// In multi-company mode another company's extension is none
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company on")
		check(ulla, ullaDev, "201", "")
		check(udo, udoDev, "143", "extension")
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": false}).want(t, 200, "multi-company off")

		// Another person's device is none of theirs
		if got := udo.do("POST", "/api/emergency/check", map[string]any{"number": "112", "device_id": ullaDev}).want(t, 404, "Ulla's device").code(); got != "device_not_found" {
			t.Fatalf("refusal %s", got)
		}
		s.client("192.0.2.199").do("POST", "/api/emergency/check", map[string]any{"number": "112"}).want(t, 401, "signed out")

		// A person reads at most emergencyChecks strings a minute
		for i := 0; ; i++ {
			a := ulla.do("POST", "/api/emergency/check", map[string]any{"number": "144", "device_id": ullaDev})
			if a.status == 429 {
				if a.code() != "emergency_check_rate_limited" || i < 40 {
					t.Fatalf("refused after %d with %s", i, a.code())
				}
				break
			}
			if i > 100 {
				t.Fatal("no limit")
			}
		}
		check(udo, udoDev, "112", "112")
	})
}
