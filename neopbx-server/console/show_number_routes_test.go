package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Show my number on outside calls (#1873): the extension's own choice or
// its department's default, as the engine reads it.
func TestAnExtensionShowsOrHidesItsNumberAsItOrItsDepartmentSays(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Reception"}).want(t, 201, "extension").data()
		if ext["show_number"] != "department" {
			t.Fatalf("a new extension: %v", ext)
		}
		id := ext["id"].(string)
		if a := owner.do("PATCH", "/api/extensions/"+id, map[string]any{"show_number": "sometimes"}); a.status != 400 || a.code() != "show_number_invalid" {
			t.Fatalf("an unknown choice: %d %s", a.status, a.raw)
		}
		dir := s.srv.Deps().Calling.Directory()
		hides := func(what string) bool {
			t.Helper()
			x, err := dir.Extension(t.Context(), id)
			if err != nil {
				t.Fatal(what, err)
			}
			return x.HideNumber
		}
		if hides("the default") {
			t.Fatal("a new department hides the number")
		}
		d := owner.do("PATCH", "/api/departments/"+dept, map[string]any{"hide_number": true}).want(t, 200, "department hides").data()
		if d["hide_number"] != true {
			t.Fatalf("department %v", d)
		}
		if !hides("the department's default") {
			t.Fatal("the department's default does not hide the number")
		}
		owner.do("PATCH", "/api/extensions/"+id, map[string]any{"show_number": "always"}).want(t, 200, "always")
		if hides("always") {
			t.Fatal("always hides the number")
		}
		owner.do("PATCH", "/api/departments/"+dept, map[string]any{"hide_number": false}).want(t, 200, "department shows")
		got := owner.do("PATCH", "/api/extensions/"+id, map[string]any{"show_number": "never"}).want(t, 200, "never").data()
		if got["show_number"] != "never" || !hides("never") {
			t.Fatalf("never: %v", got)
		}
	})
}
