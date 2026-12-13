package console

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning/dbstore"
)

func TestPhoneEditsRollBackWithTheirLoginChanges(t *testing.T) {
	for _, edit := range []string{"phone", "replace handset", "remove handset", "delete base"} {
		t.Run(edit, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServerWith(t, db, nil, nil)
				owner := server.setup()
				department := defaultDepartment(t, owner)
				base, original := storeDevice(t, owner, department, "201")
				handset, _ := storeDevice(t, owner, department, "202")
				replacement, _ := storeDevice(t, owner, department, "203")
				phone := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": base}).want(t, 201, "base").data()["id"].(string)
				path := "/api/phones/" + phone
				owner.do("PUT", path+"/handsets/2", map[string]any{"device_id": handset}).want(t, 200, "handset")
				before, err := server.srv.Phones().Store.Phone(t.Context(), phone)
				if err != nil {
					t.Fatal("could not read base")
				}
				var changed atomic.Int32
				server.srv.Deps().Calling.OnChange(func() { changed.Add(1) })
				blocked := handset
				if edit == "phone" {
					blocked = base
				}
				if db.Dialect() == store.Postgres {
					if _, err := db.Exec(t.Context(), `CREATE FUNCTION refuse_rotation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'rotation refused'; END; $$`); err != nil {
						t.Fatal(err)
					}
				}
				trigger := `CREATE TRIGGER refuse_rotation BEFORE UPDATE OF sip_password ON devices FOR EACH ROW WHEN (OLD.id = ` + blocked + `) ` + db.Pick(`BEGIN SELECT RAISE(ABORT, 'rotation refused'); END`, `EXECUTE FUNCTION refuse_rotation()`)
				if _, err := db.Exec(t.Context(), trigger); err != nil {
					t.Fatal(err)
				}
				var reply answer
				switch edit {
				case "phone":
					reply = owner.do("PATCH", path, map[string]any{"device_id": replacement})
				case "replace handset":
					reply = owner.do("PUT", path+"/handsets/2", map[string]any{"device_id": replacement})
				case "remove handset":
					reply = owner.do("DELETE", path+"/handsets/2", nil)
				case "delete base":
					reply = owner.do("DELETE", path, nil)
				}
				if reply.status != 500 {
					t.Errorf("refused rotation returned %d, want 500", reply.status)
				}
				after, err := server.srv.Phones().Store.Phone(t.Context(), phone)
				if err != nil || after.DeviceID != base || len(after.Handsets) != 1 || after.Handsets[0].DeviceID != handset || !after.Version.Equal(before.Version) || after.TokenGeneration != before.TokenGeneration {
					t.Error("the failed change altered the phone")
				}
				device, err := server.srv.Phones().Store.Device(t.Context(), base)
				if err != nil || device.Password != original {
					t.Error("the base password changed before the handset failed")
				}
				var unchanged int
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM devices WHERE id IN (?, ?, ?) AND login_generation = 0
					AND login_change = '' AND login_changed_at IS NULL`, base, handset, replacement).Scan(&unchanged); err != nil || unchanged != 3 {
					t.Error("the failed change left login work behind")
				}
				var audits int
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action IN ('device.password_regenerated','phone.deleted','phone.updated','phone.handset_removed')`).Scan(&audits); err != nil || audits != 0 || changed.Load() != 0 {
					t.Fatal("a failed change was audited as successful or sent to the phone engine")
				}
				if edit == "delete base" {
					if _, err := db.Exec(t.Context(), `DROP TRIGGER refuse_rotation`+db.Pick("", " ON devices")); err != nil {
						t.Fatal(err)
					}
					if result := owner.do("DELETE", path, nil); result.status != 200 {
						t.Fatalf("retry after the write recovered: %d", result.status)
					}
					var pending int
					if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM devices WHERE id IN (?, ?) AND login_generation = 1
						AND login_change = 'retire' AND login_changed_at IS NOT NULL`, base, handset).Scan(&pending); err != nil || pending != 2 || changed.Load() != 1 {
						t.Error("the retry did not queue both login changes and notify the engine once")
					}
					if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'device.password_regenerated'`).Scan(&audits); err != nil || audits != 2 {
						t.Error("the retry did not record both login changes")
					}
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
