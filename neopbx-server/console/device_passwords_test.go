package console

import (
	"fmt"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// New SIP passwords for several extensions at once (EXT-37, #331): a
// department's manager changes the devices of their department, each
// password is answered once and audited without it, web callers keep
// their short-lived credentials, and a request that names an extension of
// another department or company changes nothing and does not say which.
func TestNewPasswordsForSeveralDevicesStayInTheCallersDepartment(t *testing.T) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				srv := newServer(t, db, nil)
				owner := srv.setup()
				owner.stepUp(ownerPassword)
				sales := srv.department(owner, "Sales")
				main := defaultDepartment(t, owner)
				miaID := srv.addUser(owner, "mia", sales, "manager")
				// Support's extensions mia sees but may not change
				support := srv.department(owner, "Support")
				owner.do("POST", "/api/roles", map[string]any{"key": "viewer", "name": "Viewer", "base_role": "group_admin",
					"permissions": []string{"extension.view", "device.view"}}).want(t, 201, "viewer role")
				owner.do("PUT", "/api/departments/"+support+"/members/"+miaID, map[string]any{"role": "viewer"}).want(t, 200, "mia views support")
				ext := func(number, department string) string {
					return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": number, "department_id": department}).
						want(t, 201, "extension").data()["id"].(string)
				}
				device := func(extension, name, kind string) string {
					return owner.do("POST", "/api/devices", map[string]any{"extension_id": extension, "name": name, "kind": kind}).
						want(t, 201, "device").data()["id"].(string)
				}
				ana, ben, uma := ext("301", sales), ext("302", sales), ext("201", main)
				desk, adapter, web := device(ana, "Desk", "desk_phone"), device(ben, "Fax", "adapter"), device(ben, "Browser", "web")
				other := device(uma, "Desk", "desk_phone")
				sup := ext("401", support)
				seen := device(sup, "Desk", "desk_phone")
				if multi {
					if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
						t.Fatal(err)
					}
				}
				sealed := func() map[string]string {
					t.Helper()
					out := map[string]string{}
					rows, err := db.Query(t.Context(), `SELECT id, sip_password FROM devices`)
					if err != nil {
						t.Fatal(err)
					}
					defer rows.Close()
					for rows.Next() {
						var id, pw string
						if err := rows.Scan(&id, &pw); err != nil {
							t.Fatal(err)
						}
						out[id] = pw
					}
					return out
				}
				mia := srv.login("mia", "mia-password", "192.0.2.41")
				mia.stepUp("mia-password")
				before := sealed()

				// Another department's extension next to the own ones:
				// nothing changes, and the refusal is the one for an
				// extension that does not exist
				for _, ids := range [][]string{{ana, uma}, {ana, "999999"}} {
					reply := mia.do("POST", "/api/devices/passwords", map[string]any{"extension_ids": ids})
					if reply.status != 404 || reply.code() != "extension_not_found" || strings.Contains(fmt.Sprint(reply.body), uma) {
						t.Errorf("%v: %d %s %s", ids, reply.status, reply.code(), reply.body)
					}
				}
				// An extension mia sees but may not change: refused as one
				// device is, and nothing changes
				if reply := mia.do("POST", "/api/devices/passwords", map[string]any{"extension_ids": []string{ana, sup}}); reply.status != 403 ||
					reply.code() != "permission_denied" {
					t.Errorf("an extension mia may only see: %d %s %s", reply.status, reply.code(), reply.body)
				}
				if after := sealed(); len(after) != len(before) || after[desk] != before[desk] || after[other] != before[other] || after[seen] != before[seen] {
					t.Fatal("a refused request changed a password")
				}

				items := mia.do("POST", "/api/devices/passwords", map[string]any{"extension_ids": []string{ana, ben}}).
					want(t, 200, "new passwords").data()["items"].([]any)
				got := map[string]string{}
				for _, it := range items {
					m := it.(map[string]any)
					got[m["id"].(string)] = m["sip_password"].(string)
				}
				after := sealed()
				if len(got) != 2 || got[desk] == "" || got[adapter] == "" {
					t.Fatalf("answered devices: %v", got)
				}
				for id, changed := range map[string]bool{desk: true, adapter: true, web: false, other: false} {
					if (after[id] != before[id]) != changed {
						t.Errorf("device %s: password changed %v, want %v", id, after[id] != before[id], changed)
					}
				}
				var audits int
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'device.password_regenerated'`).Scan(&audits); err != nil || audits != 2 {
					t.Errorf("audit entries: %d, %v", audits, err)
				}
				var leaked int
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE details LIKE ? OR details LIKE ?`,
					"%"+got[desk]+"%", "%"+got[adapter]+"%").Scan(&leaked); err != nil || leaked != 0 {
					t.Errorf("audit entries with a password: %d, %v", leaked, err)
				}
			})
		})
	}
}
