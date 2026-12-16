package calling

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"strings"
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
		// Three desk phones of Sales, whose emergency route starts with
		// the line
		x := f.extension("301", f.sales)
		f.tx(func(tx *store.Tx) error {
			for _, name := range []string{"Desk", "Desk 2", "Desk 3"} {
				if _, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: name, Kind: DeviceDeskPhone, Enabled: true}); err != nil {
					return err
				}
			}
			return nil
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
		var logged bytes.Buffer
		log.SetOutput(&logged)
		err := f.s.Part().Fill(context.Background(), &m)
		log.SetOutput(os.Stderr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := astconf.Render(m.Asterisk); err != nil {
			t.Fatalf("the configuration fails: %v", err)
		}
		// It stays first, for the failsafe and the engine: where the call
		// lands comes before the caller ID (P42a (1))
		sales := 0
		for _, d := range m.Asterisk.Devices {
			if len(d.EmergencyRoute) == 0 || d.EmergencyRoute[0].TrunkID != idText(from) {
				continue
			}
			sales++
			if d.EmergencyRoute[0].Chosen {
				t.Errorf("device %s: the line without PAI is still chosen", d.ID)
			}
		}
		if sales != 3 {
			t.Errorf("%d of Sales' 3 phones try the line first", sales)
		}
		r, err := f.s.Directory().Routing(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if order := r.EmergencyOrder(idText(f.sales)); len(order) == 0 || order[0] != idText(from) {
			t.Errorf("the engine tries %q first, want the line %s", order, idText(from))
		}
		// Said once per line and read, with its name, not once per phone
		if n := strings.Count(logged.String(), "cannot carry the emergency caller ID"); n != 1 || !strings.Contains(logged.String(), `"From only"`) {
			t.Errorf("%d warnings:\n%s", n, logged.String())
		}
		// Other saves go on: the department's caller ID, the line's name
		// (P42a (2))
		if err := f.try(func(tx *store.Tx) error {
			return f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.sales, TrunkID: idText(from), CallerID: "+493023125300"})
		}); err != nil {
			t.Errorf("a new caller ID for the department with its old line: %v", err)
		}
		if err := f.try(func(tx *store.Tx) error {
			tr, err := GetTrunk(f.ctx, tx, from)
			if err != nil {
				return err
			}
			tr.Name, tr.Enabled = "From only, renamed", false
			return f.s.UpdateTrunk(f.ctx, tx, tr, nil)
		}); err != nil {
			t.Errorf("renaming and switching off the old line: %v", err)
		}
	})
}

// The server's old choice of such a line does not hold up the calling
// settings either (P42a (2)).
func TestAnOldEmergencyLineDoesNotHoldUpTheCallingSettings(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		seedCalling(f)
		from := lineWithFromUser(f, "From only", "from")
		f.tx(func(tx *store.Tx) error { return setConfig(f.ctx, tx, KeyEmergencyTrunk, idText(from), f.s.now()) })
		if err := f.try(func(tx *store.Tx) error {
			return f.s.SetServerEmergency(f.ctx, tx, "DE", "40", idText(from), "+493023125099")
		}); err != nil {
			t.Errorf("a new area code and caller ID with the old line: %v", err)
		}
	})
}

// A line whose provider reads the caller ID from P-Preferred-Identity can
// be an emergency line: the failsafe sends that header too (P42a (4)).
func TestALineWithPPICanBeAnEmergencyLine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		seedCalling(f)
		ppi := lineWithFromUser(f, "PPI", "ppi")
		if err := f.try(func(tx *store.Tx) error {
			return f.s.SetServerEmergency(f.ctx, tx, "DE", "30", idText(ppi), "+493023125000")
		}); err != nil {
			t.Errorf("a PPI line as the emergency line: %v", err)
		}
	})
}

// Settings the check cannot read do not count against a line: the trunk
// checks speak for them.
func TestUnreadableLineSettingsAreNotRefusedAsHiding(t *testing.T) {
	if !carriesCallerID(Trunk{TemplateID: "no-such-template"}) {
		t.Error("a line whose settings do not read counts as hiding the caller ID")
	}
}
