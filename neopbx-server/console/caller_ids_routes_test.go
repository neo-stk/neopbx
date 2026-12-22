package console

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A person may choose the number their outside call shows from the
// numbers of the lines they may use (#402). The list comes from the
// server, and the server refuses any other number when the call is placed:
// here one sent by hand.
func TestACallShowsOnlyANumberFromThePersonsList(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		department := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", department, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "extension")
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}).want(t, 201, "trunk").data()["id"].(string)
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125030", "trunk_id": trunk}).want(t, 201, "did")
		b := s.login("ben", "ben-password", "192.0.2.72")

		got := b.do("GET", "/api/me/caller-ids", nil).want(t, 200, "caller ids").data()
		items, _ := got["items"].([]any)
		found := false
		for _, it := range items {
			if it.(map[string]any)["number"] == "+493023125030" {
				found = true
			}
		}
		if !found {
			t.Fatalf("caller ids %v lack the line's number", got)
		}
		// A number sent by hand that is not in the list
		if a := b.do("POST", "/api/calls", map[string]any{"number": "04066969123", "caller_id": "+491713920067"}); a.status != 400 ||
			a.code() != "caller_id_not_allowed" {
			t.Fatalf("a number not in the list: %d %s", a.status, a.code())
		}
		// One from the list passes the check (this server has no link to
		// Asterisk, so the call itself is refused for that)
		if a := b.do("POST", "/api/calls", map[string]any{"number": "04066969123", "caller_id": "+493023125030"}); a.code() == "caller_id_not_allowed" {
			t.Fatalf("a number from the list was refused: %d %s", a.status, a.code())
		}
	})
}

// Another department's number on a shared line is not in the list and is
// refused when sent by hand; with two companies on one line neither
// company gets the other's numbers (review 78 of #2189). Numbers of no
// department on a shared line are left out too (engine test).
func TestACallMayNotShowAnotherDepartmentsOrCompanysNumber(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		ben := s.addUser(owner, "ben", main, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "extension")
		sara := s.addUser(owner, "sara", sales, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sara", "account_id": sara, "department_id": sales}).
			want(t, 201, "extension")
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"main_number": "+493023125000", "numbers": []string{"+493023125000"},
			"settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}).want(t, 201, "trunk").data()["id"].(string)
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125030", "trunk_id": trunk}).want(t, 201, "head office did")
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125040", "trunk_id": trunk, "department_id": sales}).
			want(t, 201, "sales did")
		b := s.login("ben", "ben-password", "192.0.2.73")
		sa := s.login("sara", "sara-password", "192.0.2.74")
		list := func(c *client) []string {
			var out []string
			for _, it := range c.do("GET", "/api/me/caller-ids", nil).want(t, 200, "caller ids").data()["items"].([]any) {
				out = append(out, it.(map[string]any)["number"].(string))
			}
			return out
		}
		refused := func(c *client, n string) bool {
			a := c.do("POST", "/api/calls", map[string]any{"number": "04066969123", "caller_id": n})
			return a.status == 400 && a.code() == "caller_id_not_allowed"
		}
		check := func(mode string) {
			t.Helper()
			if got := list(b); slices.Contains(got, "+493023125040") || !slices.Contains(got, "+493023125030") {
				t.Errorf("%s: Ben's list is %v, want the head office's numbers and not Sales'", mode, got)
			}
			if got := list(sa); !slices.Equal(got, []string{"+493023125040"}) {
				t.Errorf("%s: Sara's list is %v, want Sales' number only", mode, got)
			}
			if !refused(b, "+493023125040") || !refused(sa, "+493023125030") || !refused(sa, "+493023125000") {
				t.Errorf("%s: a number of the other department was not refused", mode)
			}
		}
		check("one company")
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company on")
		owner.do("PUT", "/api/trunks/"+trunk+"/departments", map[string]any{"departments": []any{
			map[string]any{"department_id": main}, map[string]any{"department_id": sales}}}).want(t, 200, "share the line")
		check("two companies")
	})
}

// The dial pad learns before a call which number it will show: the rule's
// number wins over the person's choice (#346, #402). An emergency number
// and an internal one say nothing, and a number the person may not show is
// never answered.
func TestTheDialPadLearnsWhichNumberACallWillShow(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "extension").data()["id"].(string)
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"main_number": "+493023125000", "settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}).want(t, 201, "trunk").data()["id"].(string)
		for _, n := range []string{"+493023125030", "+493023125040"} {
			owner.do("POST", "/api/dids", map[string]any{"number": n, "trunk_id": trunk}).want(t, 201, "did")
		}
		rule := func(name, prefix, shows, number string) {
			owner.do("POST", "/api/outbound-rules", map[string]any{"name": name, "prefix": prefix, "trunk_ids": []string{trunk}, "shows": shows, "caller_id": number}).
				want(t, 201, name)
		}
		rule("Hamburg", "040", "number", "+493023125040")
		rule("Everything", "", "extension", "")
		b := s.login("ben", "ben-password", "192.0.2.75")
		for _, c := range []struct {
			name, number, chosen, shown string
			byRule                      bool
		}{
			{"no choice", "030 23125123", "", "+493023125000", false},
			{"the choice", "030 23125123", "+493023125030", "+493023125030", false},
			{"a number not on the list", "030 23125123", "+491713920067", "+493023125000", false},
			{"the rule's number over the choice", "040 66969123", "+493023125030", "+493023125040", true},
			{"an emergency number", "112", "+493023125030", "", false},
			{"an internal number", "201", "", "", false},
			{"a hidden call", "#31#04066969123", "", "", false},
			{"a help line", "116 123", "+493023125030", "", false},
		} {
			got := b.do("POST", "/api/me/caller-ids/shown", map[string]any{"number": c.number, "caller_id": c.chosen}).want(t, 200, c.name).data()
			if got["number"] != c.shown || got["set_by_rule"] != c.byRule {
				t.Errorf("%s: %v, want %q by the rule %v", c.name, got, c.shown, c.byRule)
			}
		}
		// An extension that hides its number shows none, whatever is chosen
		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"show_number": "never"}).want(t, 200, "hide the number")
		if got := b.do("POST", "/api/me/caller-ids/shown", map[string]any{"number": "030 23125123", "caller_id": "+493023125030"}).want(t, 200, "hidden").data(); got["number"] != "" {
			t.Errorf("an extension that hides its number: %v", got)
		}
		if a := b.do("POST", "/api/me/caller-ids/shown", map[string]any{"number": ""}); a.status != 400 || a.code() != "number_invalid" {
			t.Errorf("no number: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/me/caller-ids/shown", map[string]any{"number": "040 66969123"}); a.status != 404 {
			t.Errorf("without an extension: %d %s", a.status, a.raw)
		}
	})
}
