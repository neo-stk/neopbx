package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// TestFaxDetectionOnALineInTwoDepartments (#1308): fax detection for the
// calls of a line that match no entered number is seen and changed only by
// accounts whose number.edit reaches every department that uses the line,
// so a department admin of a shared line cannot send the other
// department's faxes into a box of their own. The same in two companies,
// where the box must also be of a department of the line.
func TestFaxDetectionOnALineInTwoDepartments(t *testing.T) {
	for _, companies := range []bool{false, true} {
		name := "departments"
		if companies {
			name = "companies"
		}
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
				owner := s.setup()
				sales := s.department(owner, "Sales")
				support := s.department(owner, "Support")
				if companies {
					owner.do("PATCH", "/api/departments/"+sales, map[string]any{"number_range_start": "200", "number_range_end": "299"}).want(t, 200, "sales range")
					owner.do("PATCH", "/api/departments/"+support, map[string]any{"number_range_start": "300", "number_range_end": "399"}).want(t, 200, "support range")
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company on")
				}
				s.addUser(owner, "gina", sales, "group_admin")
				s.addUser(owner, "sven", support, "group_admin")
				salesBox := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Sales fax", "kind": "department", "department_id": sales}).
					want(t, 201, "sales box").data()["id"].(string)
				supportBox := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Support fax", "kind": "department", "department_id": support}).
					want(t, 201, "support box").data()["id"].(string)
				line := func(name string, depts ...string) string {
					id := owner.do("POST", "/api/trunks", map[string]any{"name": name, "template_id": "generic", "transport": "udp",
						"settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}).want(t, 201, "line "+name).data()["id"].(string)
					var list []map[string]any
					for _, d := range depts {
						list = append(list, map[string]any{"department_id": d})
					}
					if len(list) > 0 {
						owner.do("PUT", "/api/trunks/"+id+"/departments", map[string]any{"departments": list}).want(t, 200, "departments of "+name)
					}
					return id
				}
				shared := line("Shared", sales, support)
				salesOnly := line("Sales line", sales)
				nobody := line("Unassigned")

				gina := s.login("gina", "gina-password", "192.0.2.71")
				sven := s.login("sven", "sven-password", "192.0.2.72")
				put := func(c *client, trunk, box string) answer {
					return c.do("PUT", "/api/fax/detection/lines/"+trunk, map[string]any{"box_id": box})
				}

				// A shared line takes Support's calls too: Sales may not
				// listen on it.
				if a := put(gina, shared, salesBox); a.status != 403 {
					t.Errorf("gina sets detection on the shared line: %d %s", a.status, a.raw)
				}
				// A line of Support alone is not Sales' to see.
				if a := put(sven, salesOnly, supportBox); a.status != 404 {
					t.Errorf("sven sets detection on the Sales line: %d %s", a.status, a.raw)
				}
				// A line of no department is every department's in one
				// company and nobody's in several: only a scope of all.
				want := 403
				if companies {
					want = 404
				}
				if a := put(gina, nobody, salesBox); a.status != want {
					t.Errorf("gina sets detection on the unassigned line: %d %s", a.status, a.raw)
				}
				// A box Sales does not read is not found.
				if a := put(gina, salesOnly, supportBox); a.status != 404 {
					t.Errorf("gina picks the Support box: %d %s", a.status, a.raw)
				}
				got := put(gina, salesOnly, salesBox).want(t, 200, "gina's line detection").data()
				if got["trunk_id"] != salesOnly || got["trunk_name"] != "Sales line" || got["box_id"] != salesBox || got["box_name"] != "Sales fax" || got["department_id"] != sales {
					t.Errorf("detection %v", got)
				}

				owner.do("PUT", "/api/fax/detection/lines/"+shared, map[string]any{"box_id": salesBox}).want(t, 200, "owner on the shared line")
				// In several companies a line's faxes stay with a
				// department of the line.
				if a := put(owner, salesOnly, supportBox); companies && (a.status != 400 || a.code() != "destination_invalid") {
					t.Errorf("owner puts the Sales line's faxes into Support's box: %d %s", a.status, a.raw)
				} else if !companies && a.status != 200 {
					t.Errorf("owner moves the Sales line's faxes to Support's box: %d %s", a.status, a.raw)
				}
				if !companies {
					put(owner, salesOnly, salesBox).want(t, 200, "back to Sales")
				}

				names := func(c *client) []string {
					var out []string
					for _, it := range c.do("GET", "/api/fax/detection/lines", nil).want(t, 200, "line detection list").items() {
						out = append(out, it.(map[string]any)["trunk_name"].(string))
					}
					return out
				}
				if got := names(owner); len(got) != 2 || got[0] != "Sales line" || got[1] != "Shared" {
					t.Errorf("owner sees %v", got)
				}
				if got := names(gina); len(got) != 1 || got[0] != "Sales line" {
					t.Errorf("gina sees %v", got)
				}
				if got := names(sven); len(got) != 0 {
					t.Errorf("sven sees %v", got)
				}
				// The number detections are a list of their own.
				if items := owner.do("GET", "/api/fax/detection", nil).want(t, 200, "number list").items(); len(items) != 0 {
					t.Errorf("number detections %v", items)
				}

				if a := sven.do("DELETE", "/api/fax/detection/lines/"+salesOnly, nil); a.status != 404 {
					t.Errorf("sven removes Sales' detection: %d", a.status)
				}
				gina.do("DELETE", "/api/fax/detection/lines/"+salesOnly, nil).want(t, 200, "gina removes it")
				if a := gina.do("DELETE", "/api/fax/detection/lines/"+salesOnly, nil); a.status != 404 {
					t.Errorf("removed twice: %d", a.status)
				}

				var set, removed int
				_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'fax_detection.set' AND target_type = 'trunk'`).Scan(&set)
				_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'fax_detection.removed' AND target_type = 'trunk' AND target_id = ?`, salesOnly).Scan(&removed)
				if wantSet := map[bool]int{false: 4, true: 2}[companies]; set != wantSet || removed != 1 {
					t.Errorf("audit: %d set, %d removed", set, removed)
				}

				// Deleting the line ends its detection.
				owner.stepUp(ownerPassword)
				owner.do("DELETE", "/api/trunks/"+shared, nil).want(t, 200, "delete the shared line")
				if got := names(owner); len(got) != 0 {
					t.Errorf("after deleting the line: %v", got)
				}
			})
		})
	}
}

// TestWhatALinesCallsCarriedIsForTrunkEditOfAll: To may hold the provider
// account's name, so only an account whose trunk.edit reaches every
// department reads it; the server without a running engine has none.
func TestWhatALinesCallsCarriedIsForTrunkEditOfAll(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		id := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}).want(t, 201, "line").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+id+"/departments", map[string]any{"departments": []map[string]any{{"department_id": sales}}}).want(t, 200, "departments")
		got := owner.do("GET", "/api/trunks/"+id+"/called-places", nil).want(t, 200, "owner")
		if items := got.items(); len(items) != 0 {
			t.Errorf("items without an engine: %v", items)
		}
		gina := s.login("gina", "gina-password", "192.0.2.73")
		if a := gina.do("GET", "/api/trunks/"+id+"/called-places", nil); a.status != 403 {
			t.Errorf("a department admin reads the line's called places: %d %s", a.status, a.raw)
		}
		if a := owner.do("GET", "/api/trunks/999/called-places", nil); a.status != 404 {
			t.Errorf("an unknown line: %d", a.status)
		}
	})
}
