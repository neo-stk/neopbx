package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An older release left a disabled person logged in at a desk phone people
// take turns at. Enabled again, they do not stand there; who is logged in at
// another one, and an active account that is enabled once more, stay.
func TestAnEnabledAccountIsLoggedInAtNoSharedPhoneFromBefore(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		dept := defaultDepartment(t, owner)
		at := map[string]string{}
		people := map[string]string{}
		for number, name := range map[string]string{"301": "mira", "302": "ben"} {
			people[name] = s.addUser(owner, name, dept, "user")
			ext := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "account_id": people[name]}).want(t, 201, "extension").data()["id"].(string)
			home := owner.do("POST", "/api/extensions", map[string]any{"number": "9" + number, "name": "Shared"}).want(t, 201, "home").data()["id"].(string)
			at[name] = owner.do("POST", "/api/devices", map[string]any{"extension_id": home, "name": "Kitchen", "kind": "desk_phone"}).want(t, 201, "device").data()["id"].(string)
			owner.do("PUT", "/api/hotdesk/devices/"+at[name], nil).want(t, 200, "share")
			if _, err := db.Exec(ctx, `UPDATE hotdesk_devices SET extension_id = ?, logged_in_at = ? WHERE device_id = ?`,
				ext, store.TimeValue(s.clock.Now()), at[name]); err != nil {
				t.Fatal(err)
			}
		}
		there := func(name string) bool {
			t.Helper()
			var n int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM hotdesk_devices WHERE device_id = ? AND extension_id IS NOT NULL AND logged_in_at IS NOT NULL`, at[name]).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n == 1
		}
		if _, err := db.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE id = ?`, people["mira"]); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"mira", "ben"} {
			owner.do("POST", "/api/users/"+people[name]+"/enable", nil).want(t, 200, "enable")
		}
		if there("mira") {
			t.Error("mira stands at the phone she left as her account was disabled")
		}
		if !there("ben") {
			t.Error("ben, whose account was active, was logged out")
		}
	})
}
