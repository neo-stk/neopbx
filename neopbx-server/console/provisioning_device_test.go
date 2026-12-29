package console

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

func TestCertificateResetFollowsEachPhonesEditScope(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServerWith(t, db, nil, nil)
		owner := server.setup()
		sales := server.department(owner, "Sales")
		support := server.department(owner, "Support")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/roles", map[string]any{"key": "phone_settings", "name": "Phone settings", "base_role": "system_admin",
			"permissions": []string{"server.config", "device.view"}}).want(t, 201, "system role")
		account := server.addUser(owner, "mia", sales, "manager")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET system_role = 'phone_settings' WHERE id = ?`, account); err != nil {
			t.Fatal(err)
		}
		makePhone := func(department, number, mac string) string {
			device, _ := storeDevice(t, owner, department, number)
			return owner.do("POST", "/api/phones", map[string]any{"mac": mac, "model": "snom-d385", "device_id": device}).want(t, 201, "phone").data()["id"].(string)
		}
		editable := makePhone(sales, "201", "000413aabb01")
		visible := makePhone(support, "202", "000413aabb02")
		if _, err := db.Exec(t.Context(), `UPDATE phones SET certified_mac = mac`); err != nil {
			t.Fatal(err)
		}
		manager := server.login("mia", "mia-password", "192.0.2.61")
		manager.stepUp("mia-password")
		for _, id := range []string{editable, visible} {
			phone := manager.do("GET", "/api/phones/"+id, nil).want(t, 200, "visible phone").data()
			if phone["can_edit"] != (id == editable) {
				t.Error("the phone actions do not match the phone's edit scope")
			}
			if phone["certificate_bound"] != true || phone["can_reset_certificate"] != (id == editable) {
				t.Error("the reset action does not match the phone's edit scope")
			}
		}
		manager.do("POST", "/api/phones/"+visible+"/provisioning/reset-certificate", nil).want(t, 404, "outside Sales")
		result := manager.do("POST", "/api/phones/"+editable+"/provisioning/reset-certificate", nil).want(t, 200, "in Sales").data()
		if result["can_edit"] != true || result["can_reset_certificate"] != false {
			t.Error("an unbound phone must still allow edits but not another reset")
		}
	})
}

type concurrentCertificateReads struct {
	provisioning.Store
	read, resume chan struct{}
}

func (gate *concurrentCertificateReads) Phone(ctx context.Context, id string) (provisioning.Phone, error) {
	phone, err := gate.Store.Phone(ctx, id)
	gate.read <- struct{}{}
	select {
	case <-gate.resume:
	case <-ctx.Done():
	}
	return phone, err
}

func TestOnlyOneCertificateResetCanCommitTheSameVersion(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServerWith(t, db, nil, nil)
		owner := server.setup()
		device, _ := storeDevice(t, owner, defaultDepartment(t, owner), "201")
		phone := owner.do("POST", "/api/phones", map[string]any{"mac": "000413aabb01", "model": "snom-d385", "device_id": device}).want(t, 201, "phone").data()
		if _, err := db.Exec(t.Context(), `UPDATE phones SET certified_mac = mac`); err != nil {
			t.Fatal(err)
		}
		second := server.login("olivia", ownerPassword, "192.0.2.62")
		second.stepUp(ownerPassword)
		gate := &concurrentCertificateReads{Store: server.srv.Phones().Store, read: make(chan struct{}, 2), resume: make(chan struct{})}
		server.srv.Phones().Store = gate
		path := "/api/phones/" + phone["id"].(string) + "/provisioning/reset-certificate"
		answers := make(chan answer, 2)
		for _, editor := range []*client{owner, second} {
			editor.headers = map[string]string{"If-Match": `"` + phone["updated_at"].(string) + `"`}
			go func() { answers <- editor.do("POST", path, nil) }()
		}
		for range 2 {
			select {
			case <-gate.read:
			case <-time.After(5 * time.Second):
				close(gate.resume)
				t.Fatal("both requests must read the phone before either writes")
			}
		}
		close(gate.resume)
		first, next := <-answers, <-answers
		if first.status != 200 {
			first, next = next, first
		}
		if first.status != 200 || next.status != 412 || next.code() != "changed_meanwhile" {
			t.Fatalf("concurrent resets returned %d and %d, want 200 and 412", first.status, next.status)
		}
		var count int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'phone.certificate_reset'`).Scan(&count); err != nil || count != 1 {
			t.Fatal("expected exactly one committed reset")
		}
	})
}

func TestOnlyAnAdminCanResetOnePhonesCertificate(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		server := newServerWith(t, db, nil, nil)
		owner := server.setup()
		sales := server.department(owner, "Sales")
		server.addUser(owner, "mia", sales, "manager")
		owner.stepUp(ownerPassword)
		makePhone := func(mac, number string) string {
			device, _ := storeDevice(t, owner, sales, number)
			created := owner.do("POST", "/api/phones", map[string]any{"mac": mac, "model": "snom-d385", "device_id": device})
			return created.want(t, 201, "phone").data()["id"].(string)
		}
		first := makePhone("000413aabb01", "201")
		second := makePhone("000413aabb02", "202")
		if _, err := db.Exec(ctx, `UPDATE phones SET certified_mac = mac, window_until = NULL`); err != nil {
			t.Fatal(err)
		}
		path := "/api/phones/" + first + "/provisioning/reset-certificate"
		manager := server.login("mia", "mia-password", "192.0.2.61")
		manager.stepUp("mia-password")
		manager.do("POST", path, nil).want(t, 403, "a device editor without server settings")
		fresh := server.login("olivia", ownerPassword, "192.0.2.62")
		if result := fresh.do("POST", path, nil); result.status != 403 || result.code() != "step_up_required" {
			t.Fatalf("before step-up: %d %s", result.status, result.code())
		}
		bound := func(id string) bool {
			return owner.do("GET", "/api/phones/"+id, nil).want(t, 200, "phone").data()["certificate_bound"] == true
		}
		if !bound(first) {
			t.Fatal("phone lost its certificate requirement before approval")
		}
		fresh.stepUp(ownerPassword)
		fresh.headers = map[string]string{"If-Match": `"2000-01-01T00:00:00.000Z"`}
		if stale := fresh.do("POST", path, nil); stale.status != 412 || stale.code() != "changed_meanwhile" || !bound(first) {
			t.Fatal("the reset must refuse a stale phone without clearing the binding")
		}
		version := fresh.do("GET", "/api/phones/"+first, nil).want(t, 200, "current phone").data()["updated_at"].(string)
		fresh.headers = map[string]string{"If-Match": `"` + version + `"`}
		if db.Dialect() == store.SQLite {
			if _, err := db.Exec(ctx, `CREATE TRIGGER refuse_reset_audit BEFORE INSERT ON audit_log
				WHEN NEW.action = 'phone.certificate_reset' BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END`); err != nil {
				t.Fatal(err)
			}
			if fresh.do("POST", path, nil).status != 500 || !bound(first) {
				t.Fatal("an unaudited reset went through")
			}
			if _, err := db.Exec(ctx, `DROP TRIGGER refuse_reset_audit`); err != nil {
				t.Fatal(err)
			}
		}
		result := fresh.do("POST", path, nil).want(t, 200, "reset").data()
		if result["certificate_bound"] == true || result["window_until"] != nil || bound(first) || !bound(second) {
			t.Fatal("the reset must clear only the selected binding and leave the window closed")
		}
		if result["updated_at"] == version || fresh.do("POST", path, nil).status != 412 {
			t.Fatal("an earlier confirmation can be reused after a reset")
		}
		var count int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'phone.certificate_reset' AND target_type = 'phone' AND target_id = ? AND department_id = ?
			AND actor_id = (SELECT id FROM accounts WHERE username = 'olivia') AND via = 'session' AND details = ?`, first, sales, `{"mac":"00:04:13:aa:bb:01"}`).Scan(&count); err != nil || count != 1 {
			t.Fatalf("phone certificate resets in the audit log: %d, %v", count, err)
		}
	})
}

// A phone never uses a web caller or app device (#468).
func TestAPhoneRefusesAWebOrAppDevice(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		desk, _ := storeDevice(t, owner, head, "201")
		ext := owner.do("GET", "/api/devices/"+desk, nil).want(t, 200, "device").data()["extension_id"]
		for _, kind := range []string{"web", "app"} {
			dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Browser " + kind, "kind": kind}).want(t, 201, kind).data()
			if a := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb10", "model": "yealink-t54w", "device_id": dev["id"]}); a.status != 400 || a.code() != "device_kind" {
				t.Errorf("a phone on a %s device: %d %s", kind, a.status, a.raw)
			}
		}
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb10", "model": "yealink-t54w", "device_id": desk}).
			want(t, 201, "a phone on the desk phone device").data()["id"].(string)
		web := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Laptop", "kind": "web"}).want(t, 201, "web").data()["id"]
		if a := owner.do("PATCH", "/api/phones/"+id, map[string]any{"device_id": web}); a.status != 400 || a.code() != "device_kind" {
			t.Errorf("moving a phone to a web device: %d %s", a.status, a.raw)
		}
	})
}

// A phone can bring its own new desk phone device in one request, and a
// refused phone leaves no device behind (#469). Its SIP password goes to
// the phone only, but the phone's open window hands out its files, so a
// browser session steps up first (#579).
func TestANewPhoneMakesItsDeviceAndLeavesNoneWhenRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "mia", sales, "manager")
		own := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Lena Hartmann", "department_id": sales}).want(t, 201, "own").data()["id"]
		other := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Jonas Weber", "department_id": support}).want(t, 201, "other").data()["id"]
		mia := s.login("mia", "mia-password", "192.0.2.61")
		mia.stepUp("mia-password")
		devices := func(ext any) int {
			return len(owner.do("GET", "/api/devices?extension_id="+ext.(string), nil).want(t, 200, "devices").items())
		}

		made := mia.do("POST", "/api/phones", map[string]any{"mac": "001565aabb20", "model": "yealink-t54w",
			"new_device": map[string]any{"extension_id": own, "name": "Front desk"}}).want(t, 201, "a phone with a new device").data()
		dev := owner.do("GET", "/api/devices/"+made["device_id"].(string), nil).want(t, 200, "the new device").data()
		if dev["kind"] != "desk_phone" || dev["name"] != "Front desk" || dev["extension_id"] != own || made["department_id"] != sales {
			t.Fatalf("device %v, phone %v", dev, made)
		}
		if _, ok := made["sip_password"]; ok {
			t.Error("the answer holds a SIP password")
		}
		// The same MAC again: refused, and the device made for it is gone.
		if a := mia.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:AA:BB:20", "model": "yealink-t54w",
			"new_device": map[string]any{"extension_id": own}}); a.status != 409 || a.code() != "mac_taken" {
			t.Fatalf("the same MAC twice: %d %s", a.status, a.raw)
		}
		if n := devices(own); n != 1 {
			t.Fatalf("%d devices after the refused phone, want 1", n)
		}
		if a := mia.do("POST", "/api/phones", map[string]any{"mac": "001565aabb21", "model": "yealink-t54w",
			"new_device": map[string]any{"extension_id": own, "name": strings.Repeat("x", 81)}}); a.status != 400 || a.code() != "name_invalid" {
			t.Errorf("a new device with a name too long: %d %s", a.status, a.raw)
		}
		// Another department's extension, and both kinds of device at once.
		if a := mia.do("POST", "/api/phones", map[string]any{"mac": "001565aabb21", "model": "yealink-t54w",
			"new_device": map[string]any{"extension_id": other}}); a.status != 400 || a.code() != "device_not_found" {
			t.Errorf("a device on another department's extension: %d %s", a.status, a.raw)
		}
		if a := mia.do("POST", "/api/phones", map[string]any{"mac": "001565aabb21", "model": "yealink-t54w", "device_id": made["device_id"],
			"new_device": map[string]any{"extension_id": own}}); a.status != 400 || a.code() != "device_choice" {
			t.Errorf("a device and a new device: %d %s", a.status, a.raw)
		}
		for _, bad := range []string{"", "x", "99999999999999999999"} {
			if a := mia.do("POST", "/api/phones", map[string]any{"mac": "001565aabb21", "model": "yealink-t54w",
				"new_device": map[string]any{"extension_id": bad}}); a.status != 400 || a.code() != "device_not_found" {
				t.Errorf("the extension id %q: %d %s", bad, a.status, a.raw)
			}
		}
		if devices(other) != 0 || devices(own) != 1 {
			t.Error("a refused phone made a device")
		}
		log := string(owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit").raw)
		for _, action := range []string{`"device.created"`, `"device.deleted"`, `"phone.created"`} {
			if !strings.Contains(log, action) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

// A phone with a device opens its window, and the MAC path then hands out
// the files with the SIP password: a browser session needs a step-up to
// add one, to move one to another device and to open the window again,
// like for a new device; an API token with device.edit does not (#579,
// decision P26).
func TestAPhoneThatGetsASIPLoginNeedsAStepUpFromSessions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		desk, _ := storeDevice(t, owner, head, "201")
		other, _ := storeDevice(t, owner, head, "202")
		ext := owner.do("GET", "/api/devices/"+desk, nil).want(t, 200, "device").data()["extension_id"]
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "phone script", "permissions": []string{"device.edit", "device.view"}}).
			want(t, 201, "token").data()["token"].(string)
		// storeDevice may have stepped up: start from a fresh session
		owner = s.login("olivia", ownerPassword, "192.0.2.187")

		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 403 || a.code() != "step_up_required" {
				t.Errorf("%s without a step-up: %d %s", what, a.status, a.raw)
			}
		}
		refused("a phone on a device", owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb30", "model": "yealink-t54w", "device_id": desk}))
		refused("a phone with a new device", owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb30", "model": "yealink-t54w",
			"new_device": map[string]any{"extension_id": ext}}))
		if n := len(owner.do("GET", "/api/phones", nil).want(t, 200, "phones").items()); n != 0 {
			t.Fatalf("%d phones after the refusals", n)
		}

		script := s.client("192.0.2.188")
		script.bearer = tok
		id := script.do("POST", "/api/phones", map[string]any{"mac": "001565aabb30", "model": "yealink-t54w", "device_id": desk}).
			want(t, 201, "a token adds a phone").data()["id"].(string)

		refused("another device", owner.do("PATCH", "/api/phones/"+id, map[string]any{"device_id": other}))
		refused("the window", owner.do("POST", "/api/phones/"+id+"/provisioning/window", nil))
		refused("the redirect service", owner.do("POST", "/api/phones/"+id+"/redirect", nil))
		owner.do("PATCH", "/api/phones/"+id, map[string]any{"device_id": desk, "keys": []map[string]any{}}).
			want(t, 200, "the same device and other keys need no step-up")
		script.do("PATCH", "/api/phones/"+id, map[string]any{"device_id": other}).want(t, 200, "a token moves the phone")
		script.do("POST", "/api/phones/"+id+"/provisioning/window", nil).want(t, 200, "a token opens the window")

		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/phones/"+id, map[string]any{"device_id": desk}).want(t, 200, "another device after a step-up")
		owner.do("POST", "/api/phones/"+id+"/provisioning/window", nil).want(t, 200, "the window after a step-up")
		owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb31", "model": "yealink-t54w",
			"new_device": map[string]any{"extension_id": ext}}).want(t, 201, "a phone with a new device after a step-up")
	})
}
