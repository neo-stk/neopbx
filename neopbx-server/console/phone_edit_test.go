package console

import (
	"context"
	"maps"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning/dbstore"
)

func TestPhoneEditsRollBackWithTheirLoginChanges(t *testing.T) {
	for _, edit := range []struct{ name, method, suffix, action string }{
		{"phone", "PATCH", "", "phone.updated"},
		{"replace handset", "PUT", "/handsets/2", "phone.handset_set"},
		{"new handset device", "PUT", "/handsets/2", "phone.handset_set"},
		{"remove handset", "DELETE", "/handsets/2", "phone.handset_removed"},
		{"delete base", "DELETE", "", "phone.deleted"},
	} {
		t.Run(edit.name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServerWith(t, db, nil, nil)
				owner := server.setup()
				department := defaultDepartment(t, owner)
				base, basePassword := storeDevice(t, owner, department, "201")
				handset, handsetPassword := storeDevice(t, owner, department, "202")
				replacement, _ := storeDevice(t, owner, department, "203")
				phone := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": base}).want(t, 201, "base").data()["id"].(string)
				path := "/api/phones/" + phone
				owner.do("PUT", path+"/handsets/2", map[string]any{"device_id": handset}).want(t, 200, "handset")
				before, err := server.srv.Phones().Store.Phone(t.Context(), phone)
				if err != nil {
					t.Fatal("could not read base")
				}
				var body any
				newDevice := edit.name == "new handset device"
				if newDevice {
					ext := owner.do("POST", "/api/extensions", map[string]any{"number": "204", "name": "Reception", "department_id": department}).want(t, 201, "extension").data()
					body = map[string]any{"new_device": map[string]any{"extension_id": ext["id"]}}
				} else if edit.method != "DELETE" {
					body = map[string]any{"device_id": replacement}
				}
				change := func() answer { return owner.do(edit.method, path+edit.suffix, body) }
				var changed atomic.Int32
				server.srv.Deps().Calling.OnChange(func() { changed.Add(1) })
				count := func(query string, args ...any) int {
					t.Helper()
					var total int
					if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM `+query, args...).Scan(&total); err != nil {
						t.Fatal(err)
					}
					return total
				}
				audits := func(action string) int { return count("audit_log WHERE action = ?", action) }
				initial, created, devices := audits(edit.action), audits("device.created"), count("devices")
				resyncs := audits("phone.handset_resync")
				blocked := handset
				if edit.name == "phone" {
					blocked = base
				}
				exec := func(statement string) {
					t.Helper()
					if _, err := db.Exec(t.Context(), statement); err != nil {
						t.Fatal(err)
					}
				}
				if db.Dialect() == store.Postgres {
					exec(`CREATE FUNCTION refuse_change() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'write refused'; END; $$`)
				}
				for _, refused := range []string{"password", "device.password_regenerated", edit.action} {
					table, operation, condition := "audit_log", "INSERT", "NEW.action = '"+refused+"'"
					if refused == "password" {
						table, operation, condition = "devices", "UPDATE OF sip_password", "OLD.id = "+blocked
					}
					exec(`CREATE TRIGGER refuse_change BEFORE ` + operation + ` ON ` + table + ` FOR EACH ROW WHEN (` + condition + `) ` + db.Pick(`BEGIN SELECT RAISE(ABORT, 'write refused'); END`, `EXECUTE FUNCTION refuse_change()`))
					result := change()
					exec(`DROP TRIGGER refuse_change` + db.Pick("", " ON "+table))
					if result.status != 500 {
						t.Fatalf("refused %s returned %d, want 500", refused, result.status)
					}
					after, err := server.srv.Phones().Store.Phone(t.Context(), phone)
					if err != nil || after.DeviceID != base || len(after.Handsets) != 1 || after.Handsets[0].DeviceID != handset || !after.Version.Equal(before.Version) || after.TokenGeneration != before.TokenGeneration {
						t.Error("the failed change altered the phone")
					}
					for id, password := range map[string]string{base: basePassword, handset: handsetPassword} {
						device, err := server.srv.Phones().Store.Device(t.Context(), id)
						if err != nil || device.Password != password {
							t.Error("a failed change altered a password")
						}
					}
					if count("devices") != devices || audits("device.created") != created || audits("device.deleted") != 0 {
						t.Error("a refused replacement created a device or recorded a compensating delete")
					}
					if count(`devices WHERE login_generation <> 0 OR login_change <> '' OR login_changed_at IS NOT NULL`) != 0 || changed.Load() != 0 || audits(edit.action) != initial || audits("device.password_regenerated") != 0 || audits("phone.handset_resync") != resyncs {
						t.Fatal("a failed change left login work, an audit or a notification")
					}
				}
				if result := change(); result.status != 200 {
					t.Fatalf("retry after the write recovered: %d", result.status)
				}
				released := []string{blocked}
				if edit.name == "delete base" {
					released = append(released, base)
				}
				for _, id := range released {
					if count(`devices WHERE id = ? AND login_generation = 1 AND login_change = 'retire' AND login_changed_at IS NOT NULL`, id) != 1 || count(`audit_log WHERE action = 'device.password_regenerated' AND target_id = ?`, id) != 1 {
						t.Error("retry did not queue and audit each released login once")
					}
				}
				if edit.suffix != "" {
					resyncs++
				}
				if newDevice {
					devices++
					created++
					current, err := server.srv.Phones().Store.Phone(t.Context(), phone)
					if err != nil || len(current.Handsets) != 1 || current.Handsets[0].ExtensionNumber != "204" {
						t.Error("the new device was not assigned to the handset")
					}
				}
				if count("devices") != devices || audits("device.created") != created || changed.Load() != 1 || audits(edit.action) != initial+1 || audits("phone.handset_resync") != resyncs || audits("device.password_regenerated") != len(released) || count(`devices WHERE login_generation <> 0`) != len(released) {
					t.Error("retry changed the wrong devices, audit entries or engine notifications")
				}
			})
		})
	}
}

func TestAnOldDeleteLeavesTheRedirectAlone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		fake := provisioning.NewFakeRedirector()
		server := newServerWith(t, db, nil, func(options *Options) {
			options.PhoneRedirector = func(context.Context, string) (provisioning.Redirector, error) { return fake, nil }
		})
		owner := server.setup()
		device, _ := storeDevice(t, owner, defaultDepartment(t, owner), "201")
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		const mac = "001565aabb01"
		phone := owner.do("POST", "/api/phones", map[string]any{"mac": mac, "model": "yealink-t54w", "device_id": device}).want(t, 201, "phone").data()
		path := "/api/phones/" + phone["id"].(string)
		updated := owner.do("POST", path+"/redirect", nil).want(t, 200, "redirect").data()
		owner.headers = map[string]string{"If-Match": `"` + phone["updated_at"].(string) + `"`}
		if reply := owner.do("DELETE", path, nil); reply.status != 412 || reply.code() != "changed_meanwhile" || fake.URL(mac) == "" {
			t.Fatalf("stale delete returned %d or removed the redirect", reply.status)
		}
		owner.headers["If-Match"] = `"` + updated["updated_at"].(string) + `"`
		if reply := owner.do("DELETE", path, nil); reply.status != 200 || fake.URL(mac) != "" {
			t.Error("the current version should remove the phone and redirect")
		}
	})
}

func TestPhoneChangesOvertakenByDeletionReportAStaleCopy(t *testing.T) {
	for _, method := range []string{"PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServerWith(t, db, nil, nil)
				owner := server.setup()
				base, _ := storeDevice(t, owner, defaultDepartment(t, owner), "201")
				phone := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": base}).want(t, 201, "base").data()
				path := "/api/phones/" + phone["id"].(string)
				gate := &heldPhoneDelete{Store: server.srv.Phones().Store.(*dbstore.Store), read: make(chan struct{}), resume: make(chan struct{})}
				server.srv.Phones().Store = gate
				loser := *owner
				loser.cookies = maps.Clone(owner.cookies)
				loser.headers = map[string]string{"If-Match": `"` + phone["updated_at"].(string) + `"`}
				result := make(chan answer, 1)
				go func() { result <- loser.do(method, path, map[string]any{}) }()
				select {
				case <-gate.read:
				case <-time.After(5 * time.Second):
					close(gate.resume)
					t.Fatal("the first request did not read the phone")
				}
				winner := owner.do("DELETE", path, nil)
				close(gate.resume)
				if reply := <-result; winner.status != 200 || reply.status != 412 || reply.code() != "changed_meanwhile" {
					t.Errorf("winner returned %d and stale request %d, want 200 and 412", winner.status, reply.status)
				}
				if reply := owner.do(method, path, map[string]any{}); reply.status != 404 {
					t.Errorf("initial miss returned %d, want 404", reply.status)
				}
			})
		})
	}
}

type heldPhoneDelete struct {
	*dbstore.Store
	claimed      atomic.Bool
	read, resume chan struct{}
}

func (gate *heldPhoneDelete) Phone(ctx context.Context, id string) (provisioning.Phone, error) {
	phone, err := gate.Store.Phone(ctx, id)
	if gate.claimed.CompareAndSwap(false, true) {
		close(gate.read)
		select {
		case <-gate.resume:
		case <-ctx.Done():
		}
	}
	return phone, err
}

func TestDeletingAPhoneCannotOvertakeANewHandset(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServerWith(t, db, nil, nil)
		owner := server.setup()
		department := defaultDepartment(t, owner)
		base, _ := storeDevice(t, owner, department, "201")
		handset, _ := storeDevice(t, owner, department, "202")
		phone := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": base}).want(t, 201, "base").data()["id"].(string)
		gate := &heldPhoneDelete{Store: server.srv.Phones().Store.(*dbstore.Store), read: make(chan struct{}), resume: make(chan struct{})}
		server.srv.Phones().Store = gate
		deleted := make(chan answer, 1)
		go func() { deleted <- owner.do("DELETE", "/api/phones/"+phone, nil) }()
		select {
		case <-gate.read:
		case <-time.After(5 * time.Second):
			close(gate.resume)
			t.Fatal("the delete did not read the phone")
		}
		updated, err := gate.Store.Phone(t.Context(), phone)
		if err == nil {
			updated.Handsets = []provisioning.Handset{{Slot: 2, DeviceID: handset}}
			err = gate.Store.UpdatePhone(t.Context(), updated)
		}
		close(gate.resume)
		result := <-deleted
		if err != nil || result.status != 412 || result.code() != "changed_meanwhile" {
			t.Fatalf("delete after another edit: got %d, want 412", result.status)
		}
		current, err := gate.Store.Phone(t.Context(), phone)
		if err != nil || current.DeviceID != base || len(current.Handsets) != 1 || current.Handsets[0].DeviceID != handset {
			t.Fatal("the newer assignment was lost")
		}
	})
}
