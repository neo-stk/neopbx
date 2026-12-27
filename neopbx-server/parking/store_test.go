package parking

import (
	"context"
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

const testSecret = "test-only-server-secret-of-some-length"

type fixture struct {
	t     *testing.T
	db    *store.DB
	calls *calling.Store
	s     *Store
	ctx   context.Context
	main  int64
	sales int64
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	calls, err := calling.New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, db: db, calls: calls, s: For(calls), ctx: ctx}
	if f.main, err = access.DefaultDepartment(ctx, db); err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *store.Tx) error {
		f.sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales"})
		return err
	})
	return f
}

func (f *fixture) tx(fn func(tx *store.Tx) error) {
	f.t.Helper()
	if err := f.db.InTx(f.ctx, fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) try(fn func(tx *store.Tx) error) error { return f.db.InTx(f.ctx, fn) }

func (f *fixture) slot(x Slot) (int64, error) {
	var id int64
	err := f.try(func(tx *store.Tx) error {
		var err error
		id, err = f.s.Create(f.ctx, tx, x)
		return err
	})
	f.s.Changed()
	return id, err
}

func newSlot(number string, dept int64) Slot {
	return Slot{DepartmentID: idText(dept), Number: number, Name: "Slot " + number, TimeoutSeconds: 120, Capacity: 1}
}

func TestASlotTakesItsNumberMovesItAndGivesItBack(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		id, err := f.slot(newSlot("701", f.main))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.slot(newSlot("701", f.main)); !errors.Is(err, calling.ErrNumberTaken) {
			t.Fatalf("a second slot 701: %v", err)
		}
		err = f.try(func(tx *store.Tx) error {
			_, err := f.calls.CreateExtension(f.ctx, tx, calling.Extension{Number: "701", DepartmentID: f.main, Name: "Clash", Enabled: true})
			return err
		})
		if !errors.Is(err, calling.ErrNumberTaken) {
			t.Fatalf("an extension on a slot's number: %v", err)
		}
		entry, taken, err := calling.Lookup(f.ctx, db, "701")
		if err != nil || !taken || entry.Kind != calling.KindParkSlot {
			t.Fatalf("lookup %+v %v %v", entry, taken, err)
		}
		x, err := Get(f.ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		x.Number = "702"
		f.tx(func(tx *store.Tx) error { return f.s.Update(f.ctx, tx, x) })
		if _, taken, _ := calling.Lookup(f.ctx, db, "701"); taken {
			t.Error("701 is still taken after the move")
		}
		f.tx(func(tx *store.Tx) error { return f.s.Delete(f.ctx, tx, id) })
		if _, taken, _ := calling.Lookup(f.ctx, db, "702"); taken {
			t.Error("702 is still taken after the delete")
		}
		if _, err := Get(f.ctx, db, id); !errors.Is(err, ErrSlotNotFound) {
			t.Errorf("a deleted slot: %v", err)
		}
	})
}

func TestASlotIsChecked(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	cases := map[string]struct {
		change func(*Slot)
		want   error
	}{
		"short timeout":    {func(x *Slot) { x.TimeoutSeconds = 5 }, ErrTimeoutInvalid},
		"long timeout":     {func(x *Slot) { x.TimeoutSeconds = 4000 }, ErrTimeoutInvalid},
		"no capacity":      {func(x *Slot) { x.Capacity = 0 }, ErrCapacityInvalid},
		"music class":      {func(x *Slot) { x.MusicClass = "Has Space" }, ErrMusicInvalid},
		"name":             {func(x *Slot) { x.Name = " " }, calling.ErrNameInvalid},
		"number":           {func(x *Slot) { x.Number = "0701" }, calling.ErrNumberInvalid},
		"return somewhere": {func(x *Slot) { x.ReturnDestination = &calling.Destination{Kind: "extension", ID: "999"} }, calling.ErrDestinationInvalid},
		"department":       {func(x *Slot) { x.DepartmentID = "999" }, calling.ErrDepartmentInvalid},
	}
	for name, c := range cases {
		x := newSlot("710", f.main)
		c.change(&x)
		if _, err := f.slot(x); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestTheSettingsKeepTheCodesApart(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	got, err := GetSettings(f.ctx, f.db)
	if err != nil || got.ParkCode != "*00*" || got.RetrieveCode != "*10*" || got.MaxParkedCalls != 0 {
		t.Fatalf("defaults %+v %v", got, err)
	}
	for _, bad := range []Settings{
		{ParkCode: "*1", RetrieveCode: "*10*"},
		{ParkCode: "00", RetrieveCode: "*10*"},
		{ParkCode: "*00*", RetrieveCode: "*10*", MaxParkedCalls: -1},
		// The feature code table's rules: *3 would hide the status codes
		// *30 to *35, and *20* is call pickup's
		{ParkCode: "*3", RetrieveCode: "*10*"},
		{ParkCode: "*00*", RetrieveCode: "*20*"},
	} {
		if err := f.try(func(tx *store.Tx) error { return f.s.SaveSettings(f.ctx, tx, bad) }); err == nil {
			t.Errorf("%+v was saved", bad)
		}
	}
	// A code may take the place of the other one's old code, or swap with it
	for _, s := range []Settings{
		{ParkCode: "*10*", RetrieveCode: "*64"}, {ParkCode: "*64", RetrieveCode: "*10*"},
		{ParkCode: "*65", RetrieveCode: "*64"}, {ParkCode: "*00*", RetrieveCode: "*10*"},
	} {
		if err := f.try(func(tx *store.Tx) error { return f.s.SaveSettings(f.ctx, tx, s) }); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
		if got, _ := GetSettings(f.ctx, f.db); got != s {
			t.Errorf("saved %+v, want %+v", got, s)
		}
	}
	f.tx(func(tx *store.Tx) error {
		return f.s.SaveSettings(f.ctx, tx, Settings{ParkCode: "*55", RetrieveCode: "", MaxParkedCalls: 5})
	})
	if got, _ := GetSettings(f.ctx, f.db); got.ParkCode != "*55" || got.RetrieveCode != "" || got.MaxParkedCalls != 5 {
		t.Errorf("saved %+v", got)
	}
	// The codes are rows of the feature code table: a retrieve code that is
	// off keeps its code there, and a change there shows here.
	rows, _ := forwarding.ListFeatureCodes(f.ctx, f.db)
	for _, r := range rows {
		switch r.Feature {
		case FeaturePark:
			if r.Code != "*55" || !r.Enabled {
				t.Errorf("park row %+v", r)
			}
		case FeatureRetrieve:
			if r.Code != "*10*" || r.Enabled {
				t.Errorf("retrieve row %+v", r)
			}
			r.Enabled = true
			r.Code = "*64"
			f.tx(func(tx *store.Tx) error { return forwarding.New(f.db, nil).UpdateFeatureCode(f.ctx, tx, r) })
		}
	}
	if got, _ := GetSettings(f.ctx, f.db); got.RetrieveCode != "*64" {
		t.Errorf("after a change in the table %+v", got)
	}
}

func TestTheEngineSeesSlotsAndCodesAfterEachWrite(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	dir := f.s.Directory(engine.NewMemoryDirectory())
	if _, err := dir.ResolveNumber(f.ctx, "701"); !errors.Is(err, engine.ErrUnknown) {
		t.Fatalf("701 before the slot: %v", err)
	}
	id, err := f.slot(newSlot("701", f.sales))
	if err != nil {
		t.Fatal(err)
	}
	d, err := dir.ResolveNumber(f.ctx, "701")
	if err != nil || d.Kind != engine.DestinationParkSlot || d.ID != idText(id) {
		t.Fatalf("701 resolves to %+v %v", d, err)
	}
	if d, _ := dir.ResolveNumber(f.ctx, "*00*701"); d.Kind != engine.DestinationParkCode || d.ID != idText(id) {
		t.Errorf("the park code resolves to %+v", d)
	}
	f.tx(func(tx *store.Tx) error {
		return f.s.SaveSettings(f.ctx, tx, Settings{ParkCode: "*5*", RetrieveCode: "*6*"})
	})
	f.s.Changed()
	if d, _ := dir.ResolveNumber(f.ctx, "*6*701"); d.Kind != engine.DestinationRetrieveCode {
		t.Errorf("the new retrieve code resolves to %+v", d)
	}
	slots, err := f.s.ParkSlots(f.ctx)
	if err != nil || len(slots) != 1 || slots[0].Timeout.Seconds() != 120 || slots[0].DepartmentID != idText(f.sales) {
		t.Fatalf("slots %+v %v", slots, err)
	}
	p := f.s.Engine(nil, nil)
	if !p.MayUse(engine.Extension{DepartmentID: idText(f.main)}, slots[0]) {
		t.Error("another department may not use the slot outside multi-company mode")
	}
	f.tx(func(tx *store.Tx) error { return f.calls.SetConfig(f.ctx, tx, access.MultiCompanyKey, "1") })
	f.s.Changed()
	if p.MayUse(engine.Extension{DepartmentID: idText(f.main)}, slots[0]) {
		t.Error("another company may use the slot")
	}
	var m pbx.Model
	if err := f.s.Part().Fill(f.ctx, &m); err != nil {
		t.Fatal(err)
	}
	want := astconf.Hint{Extension: "701", CustomState: true, Department: idText(f.sales)}
	if len(m.Asterisk.Hints) != 1 || m.Asterisk.Hints[0].Extension != want.Extension || !m.Asterisk.Hints[0].CustomState ||
		m.Asterisk.Hints[0].Department != want.Department {
		t.Errorf("hints %+v", m.Asterisk.Hints)
	}
}

// A slot without a class of its own plays its department's music (#455).
func TestASlotWithoutAClassPlaysItsDepartmentsMusic(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	f.tx(func(tx *store.Tx) error {
		_, err := tx.Exec(f.ctx, `INSERT INTO department_music (department_id, class, updated_at) VALUES (?, ?, ?)`,
			f.sales, "fernhill-sales", store.TimeValue(f.s.now()))
		return err
	})
	if _, err := f.slot(newSlot("701", f.sales)); err != nil {
		t.Fatal(err)
	}
	own := newSlot("702", f.sales)
	own.MusicClass = "jazz"
	if _, err := f.slot(own); err != nil {
		t.Fatal(err)
	}
	if _, err := f.slot(newSlot("703", f.main)); err != nil {
		t.Fatal(err)
	}
	slots, err := f.s.ParkSlots(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"701": "fernhill-sales", "702": "jazz", "703": ""}
	for _, s := range slots {
		if s.MusicClass != want[s.Number] {
			t.Errorf("slot %s plays %q, want %q", s.Number, s.MusicClass, want[s.Number])
		}
	}
}
