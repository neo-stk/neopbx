package console

import (
	"context"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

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
