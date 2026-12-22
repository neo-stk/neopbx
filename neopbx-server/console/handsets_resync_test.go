package console

import (
	"context"
	"sync"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

type notified struct {
	mu   sync.Mutex
	sent []string
}

func (n *notified) Notify(_ context.Context, typ, endpoint string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, typ+" "+endpoint)
	return nil
}

func (n *notified) take() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := n.sent
	n.sent = nil
	return out
}

// TestAHandsetChangeTellsTheBase (#1120): setting or removing a handset
// sends the base the check-sync NOTIFY, so the old login stops working on
// the base at once. Without Asterisk the change stands and the answer says
// the base takes it at its next fetch.
func TestAHandsetChangeTellsTheBase(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		n := &notified{}
		phones := provisioning.NewMemoryStore()
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneStore = phones; o.PhoneNotifier = n })
		owner := s.setup()
		sales := s.department(owner, "Sales")
		for _, d := range []provisioning.Device{
			{ID: "1", DepartmentID: deptID(t, sales), Username: "dev-1", Password: "p1", Extension: "201", Enabled: true, Kind: "desk_phone"},
			{ID: "2", DepartmentID: deptID(t, sales), Username: "dev-2", Password: "p2", Extension: "202", Enabled: true, Kind: "desk_phone"},
		} {
			phones.AddDevice(d)
		}
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": "1"}).want(t, 201, "base").data()["id"].(string)
		n.take()
		set := owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "handset 2")
		if got := n.take(); len(got) != 1 || got[0] != provisioning.NotifyCheckSync+" dev-1" {
			t.Fatalf("NOTIFYs after setting handset 2: %v", got)
		}
		if _, ok := set.data()["resync_error"]; ok {
			t.Errorf("a told base answers resync_error: %s", set.raw)
		}
		owner.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "remove handset 2")
		if got := n.take(); len(got) != 1 || got[0] != provisioning.NotifyCheckSync+" dev-1" {
			t.Fatalf("NOTIFYs after removing handset 2: %v", got)
		}
	})
}

func TestAHandsetChangeWithoutAsteriskWaitsForTheNextFetch(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, phones := phoneServer(t, db)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		for _, d := range []provisioning.Device{
			{ID: "1", DepartmentID: deptID(t, sales), Username: "dev-1", Password: "p1", Extension: "201", Enabled: true, Kind: "desk_phone"},
			{ID: "2", DepartmentID: deptID(t, sales), Username: "dev-2", Password: "p2", Extension: "202", Enabled: true, Kind: "desk_phone"},
		} {
			phones.AddDevice(d)
		}
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": "1"}).want(t, 201, "base").data()["id"].(string)
		set := owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "handset 2")
		if set.data()["resync_error"] != "asterisk_off" || len(set.data()["handsets"].([]any)) != 1 {
			t.Fatalf("setting a handset without Asterisk: %s", set.raw)
		}
		gone := owner.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "remove handset 2")
		if gone.data()["resync_error"] != "asterisk_off" || len(gone.data()["handsets"].([]any)) != 0 {
			t.Fatalf("removing a handset without Asterisk: %s", gone.raw)
		}
	})
}

// A base that gets another device is told to fetch its file at once, since
// its handsets' devices are on the new transport already (#2628). It is
// told through the device it is still registered as; a base that cannot be
// told says so.
func TestABaseWithAnotherDeviceIsToldToFetch(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		n := &notified{}
		phones := provisioning.NewMemoryStore()
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneStore = phones; o.PhoneNotifier = n })
		owner := s.setup()
		sales := s.department(owner, "Sales")
		for _, id := range []string{"1", "2", "3"} {
			phones.AddDevice(provisioning.Device{ID: id, DepartmentID: deptID(t, sales), Username: "dev-" + id, Password: "p", Extension: "20" + id, Enabled: true, Kind: "desk_phone"})
		}
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": "1"}).want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "handset 2")
		n.take()
		moved := owner.do("PATCH", "/api/phones/"+base, map[string]any{"device_id": "3"}).want(t, 200, "another device")
		if got := n.take(); len(got) != 1 || got[0] != provisioning.NotifyCheckSync+" dev-1" {
			t.Errorf("NOTIFYs after the base got another device: %v", got)
		}
		if _, ok := moved.data()["resync_error"]; ok {
			t.Errorf("a told base answers resync_error: %s", moved.raw)
		}
	})
}
