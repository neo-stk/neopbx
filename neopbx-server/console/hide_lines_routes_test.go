package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/providers"
)

// noHidingTemplate is a made-up copy of M-net's template whose provider
// has no way to hide a number: no anonymous From, no Privacy: id. No
// template of the catalogue is like that yet.
func noHidingTemplate(t *testing.T) string {
	t.Helper()
	tmpl, err := providers.Get("mnet-sip-trunk-basic")
	if err != nil {
		t.Fatal(err)
	}
	tmpl.ID = "made-up-no-hiding"
	no := false
	for i := range tmpl.Variants {
		tmpl.Variants[i].CLIR = &providers.CLIR{AnonymousFrom: &no}
	}
	providers.AddForTest(t, tmpl)
	return tmpl.ID
}

// The extension and department sheets name the lines a hidden call never
// uses (P161a (5)), and a hiding extension's dry run refuses a call that
// only such a line would take, as cannot_hide (P161a (3)).
func TestTheSheetsNameTheLinesThatCannotHide(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		template := noHidingTemplate(t)
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Reception"}).want(t, 201, "extension").data()["id"].(string)
		line := owner.do("POST", "/api/trunks", map[string]any{"name": "No hiding line", "template_id": template, "transport": "udp",
			"enabled": true, "outbound": true, "inputs": map[string]any{"login": "3023125"}, "password": "test-only-trunk-password"}).
			want(t, 201, "line").data()["id"].(string)
		owner.do("POST", "/api/trunks", map[string]any{"name": "Hiding line", "template_id": "generic", "transport": "udp", "enabled": true,
			"outbound": true, "settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"}}).want(t, 201, "hiding line")
		owner.do("POST", "/api/outbound-rules", map[string]any{"name": "All", "trunk_ids": []string{line}}).want(t, 201, "rule")
		named := func(what string, data map[string]any) {
			t.Helper()
			lines, _ := data["lines_that_cannot_hide"].([]any)
			if len(lines) != 1 || lines[0].(map[string]any)["id"] != line || lines[0].(map[string]any)["name"] != "No hiding line" {
				t.Errorf("%s names %v, want the line that cannot hide alone", what, data["lines_that_cannot_hide"])
			}
		}
		named("the extension", owner.do("GET", "/api/extensions/"+ext, nil).want(t, 200, "extension").data())
		named("the department", owner.do("GET", "/api/departments/"+dept, nil).want(t, 200, "department").data())
		// Someone who may read the extension and the department but not
		// the lines learns that there is such a line, not which one
		owner.do("POST", "/api/roles", map[string]any{"key": "sheet_reader", "name": "Sheet reader", "base_role": "group_admin",
			"permissions": []string{"extension.view", "department.view"}}).want(t, 201, "role")
		s.addUser(owner, "rea", dept, "sheet_reader")
		reader := s.login("rea", "rea-password", "192.0.2.188")
		unnamed := func(what string, data map[string]any) {
			t.Helper()
			lines, _ := data["lines_that_cannot_hide"].([]any)
			if len(lines) != 1 || lines[0].(map[string]any)["id"] != "" || lines[0].(map[string]any)["name"] != "" {
				t.Errorf("%s shows a reader without trunk.view %v, want one entry with no id or name", what, data["lines_that_cannot_hide"])
			}
		}
		unnamed("the extension", reader.do("GET", "/api/extensions/"+ext, nil).want(t, 200, "reader's extension").data())
		unnamed("the department", reader.do("GET", "/api/departments/"+dept, nil).want(t, 200, "reader's department").data())
		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"show_number": "never"}).want(t, 200, "never")
		d := owner.do("POST", "/api/outbound-rules/dry-run", map[string]any{"extension_id": ext, "number": "030 23125999"}).want(t, 200, "dry run").data()
		if d["kind"] != "cannot_hide" || d["anonymous"] != true {
			t.Errorf("the dry run of a hiding extension: %v, want cannot_hide and anonymous", d)
		}
	})
}
