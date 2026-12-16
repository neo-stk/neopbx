package calling

import (
	"context"
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

func lineWithFromUser(f *fixture, name, mode string) int64 {
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		id, err = f.s.CreateTrunk(f.ctx, tx, Trunk{Name: name, TemplateID: GenericTemplate, Transport: "udp", Enabled: true,
			Settings: GenericSettings{Mode: "address", Host: "192.0.2.30", Port: 5060, FromUser: "3023125", CallerIDMode: mode}}, "")
		return err
	})
	return id
}

// A line that sets the user in From without P-Asserted-Identity cannot be
// chosen as an emergency line, of the server or of a department, and a
// chosen line cannot be changed into one (#921).
func TestAnEmergencyLineMustCarryTheCallerID(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		seedCalling(f)
		from := lineWithFromUser(f, "From only", "from")
		pai := lineWithFromUser(f, "With PAI", "pai")
		try := f.try
		if err := try(func(tx *store.Tx) error {
			return f.s.SetServerEmergency(f.ctx, tx, "DE", "30", idText(from), "+493023125000")
		}); !errors.Is(err, ErrEmergencyLineHidesCallerID) {
			t.Errorf("the server's emergency line without PAI: %v", err)
		}
		if err := try(func(tx *store.Tx) error {
			return f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.sales, TrunkID: idText(from)})
		}); !errors.Is(err, ErrEmergencyLineHidesCallerID) {
			t.Errorf("a department's emergency line without PAI: %v", err)
		}
		// A line not chosen changes freely; a chosen one keeps PAI
		update := func(id int64, mode string) error {
			return try(func(tx *store.Tx) error {
				tr, err := GetTrunk(f.ctx, tx, id)
				if err != nil {
					return err
				}
				tr.Settings.CallerIDMode = mode
				return f.s.UpdateTrunk(f.ctx, tx, tr, nil)
			})
		}
		if err := update(from, "ppi"); err != nil {
			t.Errorf("a line that is no emergency line: %v", err)
		}
		if err := try(func(tx *store.Tx) error {
			return f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.sales, TrunkID: idText(pai)})
		}); err != nil {
			t.Fatalf("a department's emergency line with PAI: %v", err)
		}
		if err := update(pai, "from"); !errors.Is(err, ErrEmergencyLineHidesCallerID) {
			t.Errorf("an emergency line changed to From: %v", err)
		}
		if err := update(pai, "pai"); err != nil {
			t.Errorf("an emergency line saved with PAI: %v", err)
		}
		if err := try(func(tx *store.Tx) error {
			return f.s.SetServerEmergency(f.ctx, tx, "DE", "30", idText(pai), "+493023125000")
		}); err != nil {
			t.Errorf("the server's emergency line with PAI: %v", err)
		}
	})
}

// A chosen emergency line that cannot carry the caller ID (written before
// the check, or changed outside it) no longer stops the configuration: it
// is tried as a line the route adds by itself (#921).
func TestAnEmergencyLineWithoutPAIDoesNotStopTheConfiguration(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		seedCalling(f)
		from := lineWithFromUser(f, "From only", "from")
		// A desk phone of Sales, whose emergency route starts with the line
		x := f.extension("301", f.sales)
		f.tx(func(tx *store.Tx) error {
			_, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true})
			return err
		})
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `INSERT INTO department_emergency (department_id, trunk_id, caller_id, updated_at) VALUES (?, ?, '', ?)`,
				f.sales, from, store.TimeValue(f.s.now()))
			return err
		})
		cfg := astconf.Defaults()
		cfg.System.ARIPassword = "test-only-ari-password"
		cfg.Modules = pbx.Modules()
		m := pbx.Model{Asterisk: cfg}
		if err := f.s.Part().Fill(context.Background(), &m); err != nil {
			t.Fatal(err)
		}
		if _, err := astconf.Render(m.Asterisk); err != nil {
			t.Fatalf("the configuration fails: %v", err)
		}
		found := false
		for _, d := range m.Asterisk.Devices {
			for _, h := range d.EmergencyRoute {
				if h.TrunkID == idText(from) {
					found = true
					if h.Chosen {
						t.Errorf("device %s: the line without PAI is still chosen", d.ID)
					}
				}
			}
		}
		if !found {
			t.Error("the line without PAI left the emergency routes")
		}
	})
}
