package console

import (
	"context"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// An always allowed number inside a refused range is one whole number, set
// and removed by a system role alone, and both are in the audit log (#2695).
func TestAnAlwaysAllowedNumberIsWholeAuditedAndASystemRolesToSet(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.176")
		owner.do("PATCH", "/api/calling/settings", map[string]any{"country": "NL"}).want(t, 200, "the Netherlands")
		nl, err := numbering.Get("NL")
		if err != nil {
			t.Fatal(err)
		}
		police := nl.AllowedByDefault[0].Prefix
		list := func() map[string]any {
			t.Helper()
			for _, raw := range owner.do("GET", "/api/refused-ranges?limit=500", nil).want(t, 200, "list").items() {
				if it := raw.(map[string]any); it["prefix"] == police {
					return it
				}
			}
			return nil
		}
		shipped := list()
		if shipped == nil || shipped["allowed"] != true {
			t.Fatalf("the police's number on a Dutch server: %v", shipped)
		}
		number := func(n string) map[string]any { return map[string]any{"prefix": n, "allowed": true} }
		if a := gina.do("POST", "/api/refused-ranges", number(police[:len(police)-1]+"5")); a.status != 403 {
			t.Errorf("a group admin allows a number: %d %s", a.status, a.raw)
		}
		if a := gina.do("DELETE", "/api/refused-ranges/"+shipped["id"].(string), nil); a.status != 403 {
			t.Errorf("a group admin removes one: %d %s", a.status, a.raw)
		}
		for _, bad := range []string{"+31900", "+31900xxxx", "+31900*", "+31xxx8844", "09008844", ""} {
			if a := owner.do("POST", "/api/refused-ranges", number(bad)); a.code() != "phone_number_invalid" {
				t.Errorf("%q as an allowed number: %d %s", bad, a.status, a.raw)
			}
		}
		owner.do("DELETE", "/api/refused-ranges/"+shipped["id"].(string), nil).want(t, 200, "remove it")
		if list() != nil {
			t.Error("the removed number is still allowed")
		}
		if d := owner.do("POST", "/api/refused-ranges", number(police)).want(t, 201, "allow it again").data(); d["allowed"] != true {
			t.Errorf("made %v", d)
		}
		rows, _, err := auditlog.List(context.Background(), db, auditlog.Filter{}, 3, 0)
		if err != nil {
			t.Fatal(err)
		}
		for i, action := range []string{"refused_range.created", "refused_range.deleted"} {
			if d := rows[i].Details; rows[i].Action != action || d["prefix"] != police || d["allowed"] != true {
				t.Errorf("audited %+v, want %s of the number", rows[i], action)
			}
		}
		if v, _ := rows[2].Details["always_allowed_added"].([]any); !slices.Contains(v, any(police)) {
			t.Errorf("the country's change names %v", rows[2].Details)
		}
	})
}

// A new country's premium ranges are named in the audit log: in the entry
// of the change, and in one of its own at a start that adds them (#2693).
func TestTheAuditLogNamesTheRangesACountryAdds(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		ctx := context.Background()
		calls, err := calling.New(db, "a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		entries := func(action string) []auditlog.Row {
			t.Helper()
			rows, _, err := auditlog.List(ctx, db, auditlog.Filter{}, 100, 0)
			if err != nil {
				t.Fatal(err)
			}
			return slices.DeleteFunc(rows, func(r auditlog.Row) bool { return r.Action != action })
		}
		has := func(v any, prefix string) bool {
			list, _ := v.([]any)
			return slices.Contains(list, any(prefix))
		}
		for range 2 {
			if err := calls.SeedRefusedRanges(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if got := entries("refused_range.created"); len(got) != 1 || got[0].Details["country"] != "DE" || !has(got[0].Details["prefixes"], "+49900") {
			t.Errorf("two starts: %+v, want one entry with Germany's ranges", got)
		}
		for i, tc := range []struct {
			country string
			added   bool
		}{{"GB", true}, {"DE", false}} {
			owner.do("PATCH", "/api/calling/settings", map[string]any{"country": tc.country}).want(t, 200, tc.country)
			got := entries("calling.settings_updated")
			if len(got) != i+1 {
				t.Fatalf("%s: %d entries", tc.country, len(got))
			}
			if v := got[0].Details["refused_ranges_added"]; tc.added != has(v, "+449") || !tc.added && v != nil {
				t.Errorf("%s: the entry names %v", tc.country, v)
			}
		}
	})
}
