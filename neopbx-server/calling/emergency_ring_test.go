package calling

import (
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The ring time per line of emergency calls (#2264): the saved value wins
// over NEOPBX_EMERGENCY_RING_SECONDS, which wins over the default; a value
// outside 15 to 120 seconds is refused; the engine's routing and the
// failsafe's configuration both carry it.
func TestTheEmergencyRingTimeReachesTheEngineAndTheFailsafe(t *testing.T) {
	t.Cleanup(func() { SetEmergencyRingDefault(0) })
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		seedCalling(f)
		ring := func() (time.Duration, int) {
			t.Helper()
			f.s.Changed()
			r, err := f.s.Directory().Routing(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			m := pbx.Model{Asterisk: astconf.Defaults()}
			if err := f.s.Part().Fill(f.ctx, &m); err != nil {
				t.Fatal(err)
			}
			return r.EmergencyRing, m.Asterisk.Emergency.RingSeconds
		}
		SetEmergencyRingDefault(0)
		if e, a := ring(); e != 30*time.Second || a != 30 {
			t.Errorf("nothing set: engine %s, failsafe %d s; want 30 s", e, a)
		}
		SetEmergencyRingDefault(45)
		if e, a := ring(); e != 45*time.Second || a != 45 {
			t.Errorf("NEOPBX_EMERGENCY_RING_SECONDS=45: engine %s, failsafe %d s", e, a)
		}
		for _, bad := range []int{0, 14, 121} {
			if err := f.try(func(tx *store.Tx) error { return f.s.SetEmergencyRing(f.ctx, tx, bad) }); !errors.Is(err, ErrEmergencyRingInvalid) {
				t.Errorf("ring time %d: %v, want a refusal", bad, err)
			}
		}
		f.tx(func(tx *store.Tx) error { return f.s.SetEmergencyRing(f.ctx, tx, 20) })
		if e, a := ring(); e != 20*time.Second || a != 20 {
			t.Errorf("saved 20: engine %s, failsafe %d s", e, a)
		}
		if got, err := GetEmergency(f.ctx, db); err != nil || got.RingSeconds != 20 {
			t.Errorf("GetEmergency: %d, %v; want 20", got.RingSeconds, err)
		}
	})
}
