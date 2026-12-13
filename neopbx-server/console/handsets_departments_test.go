package console

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// TestAHandsetThatLeavesItsBaseGetsANewPassword (#1120): the base holds
// the SIP password of every handset until it fetches again, so the device
// that leaves a handset (removed, or replaced by another device) gets a
// new password at the moment of the change, and only the base is told.
func TestAHandsetThatLeavesItsBaseGetsANewPassword(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		n := &notified{}
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneNotifier = n })
		owner := s.setup()
		head := defaultDepartment(t, owner)
		baseDev, _ := storeDevice(t, owner, head, "201")
		h2, pass2 := storeDevice(t, owner, head, "202")
		h3, pass3 := storeDevice(t, owner, head, "203")
		desk, pass4 := storeDevice(t, owner, head, "204")
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": baseDev}).want(t, 201, "base").data()["id"].(string)
		owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005304", "model": "grandstream-grp2602", "device_id": desk}).want(t, 201, "desk phone")
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": h2}).want(t, 200, "handset 2")
		owner.do("PUT", "/api/phones/"+base+"/handsets/3", map[string]any{"device_id": h3}).want(t, 200, "handset 3")
		password := func(dev string) string {
			t.Helper()
			return owner.do("POST", "/api/devices/"+dev+"/password/reveal", nil).want(t, 200, "reveal "+dev).data()["sip_password"].(string)
		}
		user := func(dev string) string {
			t.Helper()
			return owner.do("GET", "/api/devices/"+dev+"/sip", nil).want(t, 200, "sip "+dev).data()["sip_username"].(string)
		}
		if password(h2) != pass2 || password(h3) != pass3 {
			t.Fatal("a handset's password changed when it was set")
		}
		n.take()

		owner.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "remove handset 2")
		if password(h2) == pass2 {
			t.Error("the removed handset's device keeps the password the base holds")
		}
		if got := n.take(); len(got) != 1 || got[0] != provisioning.NotifyCheckSync+" "+user(baseDev) {
			t.Error("expected only the base to be told of the removal")
		}

		// Another device on handset 3: the old one gets a new password, the
		// new one keeps its own
		h5, pass5 := storeDevice(t, owner, head, "205")
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/phones/"+base+"/handsets/3", map[string]any{"device_id": h5}).want(t, 200, "handset 3 replaced")
		if password(h3) == pass3 {
			t.Error("the replaced handset's device keeps the password the base holds")
		}
		if password(h5) != pass5 || password(desk) != pass4 {
			t.Error("a device that stays on a phone got a new password")
		}
		if got := n.take(); len(got) != 1 || got[0] != provisioning.NotifyCheckSync+" "+user(baseDev) {
			t.Error("expected only the base to be told of the replacement")
		}
		var audits int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'device.password_regenerated' AND details LIKE '%handset_left%'`).Scan(&audits); err != nil {
			t.Fatal(err)
		}
		if audits != 2 {
			t.Errorf("%d audit lines for the new passwords, want 2", audits)
		}
	})
}

// TestAPhoneThatLetsGoOfALoginEndsIt (#1246): a desk phone moved to
// another device and a deleted DECT base still hold the SIP passwords
// they had, so the devices they let go of get new ones at the change.
func TestAPhoneThatLetsGoOfALoginEndsIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		// Asterisk learns a new password only when calling says it changed
		var changed atomic.Int32
		s.srv.Deps().Calling.OnChange(func() { changed.Add(1) })
		owner := s.setup()
		head := defaultDepartment(t, owner)
		password := func(dev string) string {
			t.Helper()
			return owner.do("POST", "/api/devices/"+dev+"/password/reveal", nil).want(t, 200, "reveal "+dev).data()["sip_password"].(string)
		}
		audits := func(reason string) int {
			t.Helper()
			var n int
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'device.password_regenerated' AND details LIKE ?`,
				"%"+reason+"%").Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}

		// A desk phone moves to another device: the old one gets a new
		// password, the new one keeps its own
		d1, pass1 := storeDevice(t, owner, head, "201")
		d2, pass2 := storeDevice(t, owner, head, "202")
		owner.stepUp(ownerPassword)
		desk := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005304", "model": "grandstream-grp2602", "device_id": d1}).want(t, 201, "desk phone").data()["id"].(string)
		changed.Store(0)
		owner.do("PATCH", "/api/phones/"+desk, map[string]any{"device_id": d2}).want(t, 200, "desk phone to another device")
		if changed.Load() == 0 {
			t.Error("Asterisk is not told of the old device's new password")
		}
		if password(d1) == pass1 || password(d2) != pass2 {
			t.Errorf("after the move: the old device's password changed %v, the new one's %v", password(d1) != pass1, password(d2) != pass2)
		}
		if n := audits("phone_device_changed"); n != 1 {
			t.Errorf("%d audit lines for the old device, want 1", n)
		}
		// A change that keeps the device keeps its password
		pass2 = password(d2)
		owner.do("PATCH", "/api/phones/"+desk, map[string]any{"mac": "00005e005305"}).want(t, 200, "new MAC")
		if password(d2) != pass2 {
			t.Error("a change of the MAC gave the phone's device a new password")
		}

		// A DECT base is deleted: its own device and each handset's get
		// new passwords, a device on another phone keeps its own
		baseDev, passBase := storeDevice(t, owner, head, "203")
		h2, passH2 := storeDevice(t, owner, head, "204")
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": baseDev}).want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": h2}).want(t, 200, "handset 2")
		changed.Store(0)
		owner.do("DELETE", "/api/phones/"+base, nil).want(t, 200, "delete the base")
		if changed.Load() == 0 {
			t.Error("Asterisk is not told of the deleted base's new passwords")
		}
		if password(baseDev) == passBase || password(h2) == passH2 {
			t.Errorf("after the deletion: the base's password changed %v, handset 2's %v", password(baseDev) != passBase, password(h2) != passH2)
		}
		if password(d2) != pass2 {
			t.Error("the desk phone's device got a new password when the base was deleted")
		}
		if n := audits("phone_deleted"); n != 2 {
			t.Errorf("%d audit lines for the deleted base, want 2", n)
		}
	})
}

// TestAnExtensionMoveTellsTheBase (#1382): an extension that moves to
// another department takes its handset off the base, and the base is told
// to fetch its file again, which no longer carries the account.
func TestAnExtensionMoveTellsTheBase(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		n := &notified{}
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneNotifier = n })
		owner := s.setup()
		head := defaultDepartment(t, owner)
		support := s.department(owner, "Support")
		baseDev, _ := storeDevice(t, owner, head, "201")
		h2, _ := storeDevice(t, owner, head, "202")
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": baseDev}).want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": h2}).want(t, 200, "handset 2")
		user := owner.do("GET", "/api/devices/"+baseDev+"/sip", nil).want(t, 200, "sip").data()["sip_username"].(string)
		n.take()

		// A change that keeps the department tells nobody
		ext := owner.do("GET", "/api/devices/"+h2, nil).want(t, 200, "device 2").data()["extension_id"].(string)
		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"name": "Renamed"}).want(t, 200, "rename")
		if got := n.take(); len(got) != 0 {
			t.Error("rename sent an unexpected notification")
		}
		owner.do("POST", "/api/roles", map[string]any{"key": "numbering", "name": "Numbering", "base_role": "group_admin", "permissions": []string{"extension.view", "extension.edit"}}).want(t, 201, "numbering role")
		editorID := s.addUser(owner, "editor", head, "numbering")
		owner.do("PUT", "/api/departments/"+support+"/members/"+editorID, map[string]any{"role": "numbering"}).want(t, 200, "add editor to support")
		editor := s.login("editor", "editor-password", "192.0.2.174")
		editor.do("POST", "/api/phones/"+base+"/resync", nil).want(t, 403, "cannot request resync")
		tell := s.srv.Deps().TellPhones
		var moved []calling.MovedPhone
		s.srv.Deps().TellPhones = func(request *http.Request, phones []calling.MovedPhone) {
			moved = phones
			tell(request, phones)
		}
		editor.do("PATCH", "/api/extensions/"+ext, map[string]any{"department_id": support, "number": "302"}).want(t, 200, "move 202 to Support")
		if got := n.take(); len(got) != 1 || got[0] != provisioning.NotifyCheckSync+" "+user {
			t.Error("expected one check-sync to the affected base")
		}
		var audits int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'phone.handset_removed' AND target_id = ? AND details LIKE '%extension_moved%' AND details LIKE '%sent%'`, base).Scan(&audits); err != nil || audits != 1 {
			t.Error("the move did not audit the resync result")
		}
		owner.do("PATCH", "/api/phones/"+base, map[string]any{"mac": "00005e005303"}).want(t, 200, "change base")
		n.take()
		tell(httptest.NewRequestWithContext(t.Context(), "PATCH", "/api/extensions/"+ext, nil), moved)
		if len(n.take()) != 0 {
			t.Error("sent a delayed notification to a changed base")
		}
	})
}

// TestAPhoneChangeFromAnOlderFormIsRefused (#1383): a change sent with
// the updated_at of a copy loaded before another change gets 412
// changed_meanwhile on the phone and on its handsets; the current one goes
// through, and so does a change without If-Match.
func TestAPhoneChangeFromAnOlderFormIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		baseDev, _ := storeDevice(t, owner, head, "201")
		h2, _ := storeDevice(t, owner, head, "202")
		owner.stepUp(ownerPassword)
		created := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": baseDev}).want(t, 201, "base").data()
		base := created["id"].(string)
		loaded := owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": h2}).want(t, 200, "assign handset").data()["updated_at"].(string)
		// Someone else changes the phone after the form loaded it
		current := owner.do("PATCH", "/api/phones/"+base, map[string]any{"settings": map[string]any{"voicemail_number": "*97"}}).want(t, 200, "another change").data()["updated_at"].(string)
		if current == loaded {
			t.Fatal("the change kept updated_at")
		}

		owner.headers = map[string]string{"If-Match": `"` + loaded + `"`}
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{"PATCH", "/api/phones/" + base, map[string]any{"settings": map[string]any{"voicemail_number": "*98"}}},
			{"PUT", "/api/phones/" + base + "/handsets/2", map[string]any{"device_id": h2}},
			{"DELETE", "/api/phones/" + base + "/handsets/2", nil},
		} {
			if a := owner.do(c.method, c.path, c.body); a.status != 412 || a.code() != "changed_meanwhile" {
				t.Errorf("%s %s from the older form: %d %s", c.method, c.path, a.status, a.code())
			}
		}
		if got := owner.do("GET", "/api/phones/"+base, nil).want(t, 200, "the phone").data(); got["updated_at"] != current {
			t.Errorf("a refused change was written: %v", got["updated_at"])
		}
		owner.headers = map[string]string{"If-Match": `"` + current + `"`}
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": h2}).want(t, 200, "handset 2 on the current copy")
		owner.headers = nil
		owner.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "without If-Match")
	})
}

// TestAHandsetsExtensionMovesToAnotherDepartment (#1118, #1121): two
// departments, and the same as two companies. The extension of handset 2
// moves from Sales to Support: the base's manager no longer sees it or
// its login, the other side never sees the base, and its device is free
// for a Support phone at once.
func TestAHandsetsExtensionMovesToAnotherDepartment(t *testing.T) {
	for _, companies := range []bool{false, true} {
		name := "departments"
		if companies {
			name = "companies"
		}
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				s := newServerWith(t, db, nil, nil)
				owner := s.setup()
				sales := s.department(owner, "Sales")
				support := s.department(owner, "Support")
				if companies {
					owner.do("PATCH", "/api/departments/"+sales, map[string]any{"number_range_start": "200", "number_range_end": "299"}).want(t, 200, "sales range")
					owner.do("PATCH", "/api/departments/"+support, map[string]any{"number_range_start": "300", "number_range_end": "399"}).want(t, 200, "support range")
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company on")
				}
				s.addUser(owner, "mia", sales, "manager")
				s.addUser(owner, "sam", support, "manager")
				baseDev, _ := storeDevice(t, owner, sales, "201")
				h2, pass2 := storeDevice(t, owner, sales, "202")
				h3, pass3 := storeDevice(t, owner, sales, "203")
				owner.stepUp(ownerPassword)
				owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
				mia := s.login("mia", "mia-password", "192.0.2.61")
				mia.stepUp("mia-password")
				base := mia.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": baseDev}).want(t, 201, "base").data()["id"].(string)
				mia.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": h2}).want(t, 200, "handset 2")
				mia.do("PUT", "/api/phones/"+base+"/handsets/3", map[string]any{"device_id": h3}).want(t, 200, "handset 3")
				// The by-hand logins name the handsets' devices, without a
				// password (decision P91)
				has := func(raw []byte, dev string) bool { return strings.Contains(string(raw), `"device_id":"`+dev+`"`) }
				if a := mia.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "logins"); !has(a.raw, h2) || !has(a.raw, h3) ||
					strings.Contains(string(a.raw), pass2) || strings.Contains(string(a.raw), pass3) {
					t.Fatalf("the by-hand logins: %s", a.raw)
				}

				ext := owner.do("GET", "/api/devices/"+h2, nil).want(t, 200, "device 2").data()["extension_id"].(string)
				owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"department_id": support, "number": "302"}).want(t, 200, "move 202 to Support")
				// The base still holds the moved device's password: it gets a
				// new one at the move (#1246)
				if p := owner.do("POST", "/api/devices/"+h2+"/password/reveal", nil).want(t, 200, "reveal 202").data()["sip_password"]; p == pass2 {
					t.Error("the moved device keeps the password the Sales base holds")
				}
				var audits int
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'device.password_regenerated' AND target_id = ? AND details LIKE '%extension_moved%'`, h2).Scan(&audits); err != nil {
					t.Fatal(err)
				}
				if audits != 1 {
					t.Errorf("%d audit lines for the moved device, want 1", audits)
				}

				got := mia.do("GET", "/api/phones/"+base, nil).want(t, 200, "the base after the move")
				hs := got.data()["handsets"].([]any)
				if len(hs) != 1 || hs[0].(map[string]any)["slot"] != float64(3) {
					t.Errorf("handsets after the move: %s", got.raw)
				}
				mia.stepUp("mia-password")
				prov := mia.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "logins after the move")
				if has(prov.raw, h2) || strings.Contains(string(prov.raw), `"302"`) || !has(prov.raw, h3) {
					t.Errorf("the by-hand logins after the move: %s", prov.raw)
				}
				if a := mia.do("GET", "/api/devices/"+h2, nil); a.status != 404 {
					t.Errorf("Sales sees the moved device: %d", a.status)
				}

				sam := s.login("sam", "sam-password", "192.0.2.62")
				sam.stepUp("sam-password")
				for _, path := range []string{"/api/phones/" + base, "/api/phones/" + base + "/provisioning", "/api/phones/" + base + "/config"} {
					if a := sam.do("GET", path, nil); a.status != 404 || strings.Contains(string(a.raw), pass3) {
						t.Errorf("Support reads %s: %d %s", path, a.status, a.raw)
					}
				}
				if a := sam.do("DELETE", "/api/phones/"+base+"/handsets/3", nil); a.status != 404 {
					t.Errorf("Support removes a Sales handset: %d %s", a.status, a.raw)
				}
				if items := sam.do("GET", "/api/phones", nil).want(t, 200, "Support's phones").items(); len(items) != 0 {
					t.Errorf("Support lists phones: %v", items)
				}
				sam.do("POST", "/api/phones", map[string]any{"mac": "00005e005306", "model": "grandstream-grp2602", "device_id": h2}).want(t, 201, "the moved device on a Support phone")
			})
		})
	}
}
