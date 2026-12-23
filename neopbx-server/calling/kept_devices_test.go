package calling

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The devices kept for an emergency call back come back from the database as
// they were, their SIP passwords are sealed there, and an empty list leaves
// nothing (#2854).
func TestDevicesKeptForACallBackAreSealedAndLeaveNothing(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		at := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
		in := pbx.KeptDevice{Memory: engine.EmergencyMemory{Device: engine.Device{ID: "7", ExtensionID: "3"}, Began: at, At: at.Add(time.Minute)},
			Asterisk: &astconf.Device{ID: "7", Password: "kept-for-the-call-back"}, EmergencyDetails: pbx.EmergencyDetails{Owner: "1:web:7"}}
		if err := f.s.SaveKeptDevices(f.ctx, []pbx.KeptDevice{in}); err != nil {
			t.Fatal(err)
		}
		if v, ok, err := db.GetConfig(f.ctx, KeyKeptDevices); err != nil || !ok || strings.Contains(v, in.Asterisk.Password) {
			t.Fatalf("saved %q, %v, %v", v, ok, err)
		}
		got, err := f.s.LoadKeptDevices(f.ctx)
		if err != nil || len(got) != 1 || got[0].Asterisk.Password != in.Asterisk.Password || got[0].Owner != in.Owner || !got[0].Memory.At.Equal(in.Memory.At) || got[0].Memory.Device != in.Memory.Device {
			t.Fatalf("got %+v, %v", got, err)
		}
		// Another server, whose secret is another, reads nothing of a backup
		if other, err := New(db, "another-server-secret-0123456789"); err != nil {
			t.Fatal(err)
		} else if got, err := other.LoadKeptDevices(f.ctx); err == nil || len(got) != 0 {
			t.Errorf("another server's secret opens %d devices, %v", len(got), err)
		}
		if err := f.s.SaveKeptDevices(f.ctx, nil); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := db.GetConfig(f.ctx, KeyKeptDevices); ok || err != nil {
			t.Errorf("the list is still there: %v", err)
		}
	})
}
