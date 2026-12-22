package calling

import (
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The engine reads the call handling settings through Features, which
// keeps them until a write calls Changed.
func TestCallHandlingReachesTheEngine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		feat := f.s.Features()
		got, err := feat.Features(f.ctx)
		if err != nil || got != engine.DefaultFeatures() {
			t.Fatalf("defaults %+v %v", got, err)
		}
		if err := f.try(func(tx *store.Tx) error {
			return f.s.SetCallHandling(f.ctx, tx, CallHandling{MusicClass: "Bad", TransferRingSeconds: 10})
		}); !errors.Is(err, ErrMusicClassInvalid) {
			t.Errorf("a bad class: %v", err)
		}
		f.tx(func(tx *store.Tx) error {
			return f.s.SetCallHandling(f.ctx, tx, CallHandling{MusicClass: "office", TransferRingSeconds: 45, TransferRingBack: false, DialByNamePerDay: 7})
		})
		if got, _ := feat.Features(f.ctx); got != engine.DefaultFeatures() {
			t.Errorf("the settings arrived before Changed: %+v", got)
		}
		f.s.Changed()
		want := engine.Features{MusicClass: "office", TransferRingTimeout: 45 * time.Second, TransferRingBack: false}
		if got, _ := feat.Features(f.ctx); got != want {
			t.Errorf("after Changed %+v, want %+v", got, want)
		}
		if n := feat.DialByNamePerDay(); n != 7 {
			t.Errorf("%d names a day, want 7", n)
		}
	})
}

// Devices suggest the class of the settings when Asterisk has it, so a
// phone that holds plays it to the other side.
func TestMusicPartSetsTheDevicesClass(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		model := func() pbx.Model {
			return pbx.Model{Asterisk: astconf.Config{
				MusicOnHold: []astconf.MusicOnHoldClass{{Name: "default"}, {Name: "office"}},
				Devices:     []astconf.Device{{ID: "a1"}, {ID: "b1", MusicOnHold: "default"}},
			}}
		}
		m := model()
		if err := f.s.MusicPart().Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		if m.Asterisk.Devices[0].MusicOnHold != "" {
			t.Errorf("default settings changed a device: %+v", m.Asterisk.Devices)
		}
		for _, tc := range []struct{ class, want string }{{"office", "office"}, {"jazz", ""}} {
			f.tx(func(tx *store.Tx) error {
				return f.s.SetCallHandling(f.ctx, tx, CallHandling{MusicClass: tc.class, TransferRingSeconds: 20, TransferRingBack: true})
			})
			m := model()
			if err := f.s.MusicPart().Fill(f.ctx, &m); err != nil {
				t.Fatal(err)
			}
			if got := m.Asterisk.Devices[0].MusicOnHold; got != tc.want {
				t.Errorf("class %s: device suggests %q, want %q", tc.class, got, tc.want)
			}
			if got := m.Asterisk.Devices[1].MusicOnHold; got != "default" {
				t.Errorf("class %s: a device's own class became %q", tc.class, got)
			}
		}
	})
}
