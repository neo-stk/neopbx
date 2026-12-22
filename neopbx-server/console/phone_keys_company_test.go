package console

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// A phone never keeps a key of its own to an extension of another company,
// whatever order the phone, its device and its keys were set in: such a
// key goes empty in its place, the audit entry names its position, and the
// phone is told (#2576). Between two departments of one company the keys
// stay.
func TestAPhonesOwnKeysFollowItsCompany(t *testing.T) {
	for _, multi := range []bool{false, true} {
		t.Run(fmt.Sprintf("companies=%v", multi), func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				n := &notified{}
				s := newServerWith(t, db, nil, func(o *Options) { o.PhoneNotifier = n })
				owner := s.setup()
				sales := s.department(owner, "Sales")
				main := defaultDepartment(t, owner)
				if multi {
					if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
						t.Fatal(err)
					}
				}
				desk := func(number, dept string) (string, string) {
					t.Helper()
					ext := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": "Desk " + number, "department_id": dept}).want(t, 201, number).data()["id"].(string)
					owner.stepUp(ownerPassword)
					dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Phone " + number, "kind": "desk_phone"}).want(t, 201, "device").data()["id"].(string)
					return ext, dev
				}
				ext201, dev201 := desk("201", main)
				desk("202", main)
				_, dev301 := desk("301", sales)
				allKeys := []any{
					map[string]any{"index": 1, "kind": "blf", "value": "202"},
					map[string]any{"index": 2, "kind": "intercom", "value": "301"},
					map[string]any{"index": 3, "kind": "speed_dial", "value": "301"},
				}
				phone := func(mac string, body map[string]any) string {
					t.Helper()
					body["mac"], body["model"] = mac, "yealink-t54w"
					return owner.do("POST", "/api/phones", body).want(t, 201, "phone").data()["id"].(string)
				}
				keysOf := func(id string) string {
					t.Helper()
					var raw string
					if err := db.QueryRow(context.Background(), `SELECT keys FROM phones WHERE id = ?`, id).Scan(&raw); err != nil {
						t.Fatal(err)
					}
					var keys []provisioning.Key
					if err := json.Unmarshal([]byte(raw), &keys); err != nil {
						t.Fatal(err)
					}
					out := ""
					for _, k := range keys {
						out += fmt.Sprintf("%d %s %s;", k.Index, k.Kind, k.Value)
					}
					return out
				}
				emptied := func(id string) any {
					t.Helper()
					for _, raw := range owner.do("GET", "/api/audit-log?action=phone.updated", nil).want(t, 200, "audit").items() {
						if e := raw.(map[string]any); e["target_id"] == id {
							return e["details"].(map[string]any)["positions_emptied"]
						}
					}
					return nil
				}
				check := func(stage, id, want, whole string, position float64, device string) {
					t.Helper()
					if !multi {
						want = whole
					}
					if got := keysOf(id); got != want {
						t.Errorf("%s: keys %q, want %q", stage, got, want)
					}
					got, _ := emptied(id).([]any)
					if multi && (len(got) != 1 || got[0] != position) || !multi && len(got) != 0 {
						t.Errorf("%s: the audit entry names %v", stage, got)
					}
					told := false
					for _, sent := range n.take() {
						told = told || sent == provisioning.NotifyCheckSync+" dev-"+device
					}
					if multi && !told {
						t.Errorf("%s: the phone was not told", stage)
					}
				}
				whole := "1 blf 202;2 intercom 301;3 speed_dial 301;"

				// Keys first, on a phone in no department, then its device
				a := phone("001565aabb01", map[string]any{"keys": allKeys})
				n.take()
				owner.do("PATCH", "/api/phones/"+a, map[string]any{"device_id": dev201}).want(t, 200, "a device of main")
				check("a device after the keys", a, "1 blf 202;2 none ;3 speed_dial 301;", whole, 2, dev201)

				// The keys come back unchanged with the new device
				b := phone("001565aabb02", map[string]any{"keys": allKeys})
				n.take()
				owner.do("PATCH", "/api/phones/"+b, map[string]any{"device_id": dev301, "keys": allKeys}).want(t, 200, "a device of Sales")
				check("a device with the same keys", b, "1 none ;2 intercom 301;3 speed_dial 301;", whole, 1, dev301)

				// The phone's extension moves to Sales
				n.take()
				owner.do("PATCH", "/api/extensions/"+ext201, map[string]any{"department_id": sales}).want(t, 200, "201 moves to Sales")
				check("the extension moved", a, "1 none ;2 none ;3 speed_dial 301;", whole, 1, dev201)

				// Another extension moves away from the phone's keys
				owner.do("PATCH", "/api/phones/"+b, map[string]any{"keys": []any{map[string]any{"index": 4, "kind": "blf", "value": "201"}}}).want(t, 200, "a key in Sales")
				n.take()
				owner.do("PATCH", "/api/extensions/"+ext201, map[string]any{"department_id": main}).want(t, 200, "201 moves back")
				check("the key's extension moved", b, "4 none ;", "4 blf 201;", 4, dev301)
			})
		})
	}
}
