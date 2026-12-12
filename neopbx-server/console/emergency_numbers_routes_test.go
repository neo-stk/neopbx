package console

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Every signed-in person reads the server's emergency numbers and the
// forms the server takes them in, whatever their role, department or
// company; the routes behind them stay behind route.view (#1258). The
// answer follows the server's country.
func TestEveryoneReadsTheEmergencyNumbersNotTheRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "ulla", sales, "user")
		s.addUser(owner, "udo", support, "user")
		ulla := s.login("ulla", "ulla-password", "192.0.2.191")
		udo := s.login("udo", "udo-password", "192.0.2.192")

		want := func(country string) map[string]any {
			p, err := numbering.Get(country)
			if err != nil {
				t.Fatal(err)
			}
			forms := map[string]any{}
			for f, n := range p.EmergencyForms() {
				forms[f] = n
			}
			numbers := []any{}
			for _, n := range p.EmergencyPlan.Numbers {
				numbers = append(numbers, n)
			}
			return map[string]any{"country": country, "numbers": numbers, "forms": forms}
		}
		check := func(country, when string) {
			t.Helper()
			for name, c := range map[string]*client{"ulla in Sales": ulla, "udo in Support": udo, "the owner": owner} {
				got := c.do("GET", "/api/emergency/numbers", nil).want(t, 200, name+" "+when).data()
				if !reflect.DeepEqual(got, want(country)) {
					keys := slices.Sorted(maps.Keys(got))
					t.Fatalf("%s %s: GET /api/emergency/numbers = %v (country %v)", name, when, keys, got["country"])
				}
			}
			// The routes, trunks and caller IDs stay theirs who may see them.
			for name, c := range map[string]*client{"ulla": ulla, "udo": udo} {
				c.do("GET", "/api/emergency", nil).want(t, 403, name+" reads the routes "+when)
			}
		}

		check("DE", "on a German server")
		if got := ulla.do("GET", "/api/emergency/numbers", nil).data()["forms"].(map[string]any); got["#31#+49112"] != "112" || got["0110"] != "110" {
			t.Fatalf("German forms: %v", got)
		}

		owner.do("PATCH", "/api/calling/settings", map[string]any{"country": "FR"}).want(t, 200, "a French server")
		check("FR", "on a French server")
		if got := udo.do("GET", "/api/emergency/numbers", nil).data()["forms"].(map[string]any); got["3651+3317"] != "17" || got["15"] != "15" {
			t.Fatalf("French forms: %v", got)
		}

		// Two companies read the same numbers: they share the server's
		// country, and neither learns anything of the other.
		if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		check("FR", "in multi-company mode")

		s.client("192.0.2.193").do("GET", "/api/emergency/numbers", nil).want(t, 401, "signed out")
	})
}

// When the server's country changes, every signed-in person's live socket
// learns it (emergency.changed), so the apps read the new list at once;
// saving the settings with the same country says nothing (#1362).
func TestEveryoneLearnsWhenTheEmergencyNumbersChange(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		owner.stepUp(ownerPassword)
		sales := ls.department(owner, "Sales")
		support := ls.department(owner, "Support")
		ls.addUser(owner, "ulla", sales, "user")
		ls.addUser(owner, "udo", support, "user")
		ullaSock, _ := ls.dial(ls.login("ulla", "ulla-password", "192.0.2.194"))
		udoSock, _ := ls.dial(ls.login("udo", "udo-password", "192.0.2.195"))
		changed := func(ev map[string]any) bool { return ev["type"] == live.TypeEmergencyChanged }

		owner.do("PATCH", "/api/calling/settings", map[string]any{"country": "DE"}).want(t, 200, "the same country")
		assertNoLiveEvent(t, ullaSock, 500*time.Millisecond, changed, "the same country")

		owner.do("PATCH", "/api/calling/settings", map[string]any{"country": "FR"}).want(t, 200, "a French server")
		for name, s := range map[string]*sock{"ulla": ullaSock, "udo": udoSock} {
			if waitLiveEvent(t, s, 3*time.Second, changed) == nil {
				t.Fatalf("%s got no %s", name, live.TypeEmergencyChanged)
			}
		}
	})
}
