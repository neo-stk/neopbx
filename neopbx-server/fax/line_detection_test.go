package fax

import (
	"testing"

	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// TestLineDetectionReachesTheEngine (#1308): a line's detection, stored and
// reloaded, gives the engine's trunk its fax destination; in multi-company
// mode only while the box is of a department the line is assigned to.
func TestLineDetectionReachesTheEngine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		b := f.box(Box{DepartmentID: f.sales, Name: "Sales fax", Kind: KindDepartment})
		var trunk calling.Trunk
		f.tx(func(tx *store.Tx) error {
			id, err := f.calls.CreateTrunk(f.ctx, tx, calling.Trunk{Name: "Carrier", TemplateID: calling.GenericTemplate, Transport: "udp", Enabled: true, Inbound: true,
				Settings: calling.GenericSettings{Mode: "address", Host: "198.51.100.7"}}, "")
			if err != nil {
				return err
			}
			if trunk, err = calling.GetTrunk(f.ctx, tx, id); err != nil {
				return err
			}
			return SetLineDetection(f.ctx, tx, trunk, b, f.now)
		})
		if err := f.s.Reload(f.ctx); err != nil {
			t.Fatal(err)
		}
		tid := idText(trunk.ID)
		inner := &engine.Routing{Trunks: map[string]engine.Trunk{
			tid: {ID: tid, Departments: map[string]int{idText(f.sales): 0}}, "99": {ID: "99"},
		}}
		route := func() *engine.Routing {
			t.Helper()
			r, err := f.s.Routing(engine.StaticRouting{R: inner}).Routing(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		want := engine.Ref{Kind: engine.DestinationFax, ID: idText(b.ID)}
		r := route()
		if r.Trunks[tid].FaxDetect != want || r.Trunks[tid].FaxDetectSeconds != 5 || !r.Trunks["99"].FaxDetect.IsZero() {
			t.Fatalf("trunks %+v", r.Trunks)
		}
		if !inner.Trunks[tid].FaxDetect.IsZero() {
			t.Fatal("the inner routing data was changed")
		}

		// Several companies: Sales leaves the line, its box no longer
		// takes the line's calls.
		inner = &engine.Routing{MultiCompany: true, Trunks: map[string]engine.Trunk{
			tid: {ID: tid, Departments: map[string]int{idText(f.main): 0}},
		}}
		if got := route().Trunks[tid].FaxDetect; !got.IsZero() {
			t.Fatalf("a box of a department off the line listens: %+v", got)
		}
		inner = &engine.Routing{MultiCompany: true, Trunks: map[string]engine.Trunk{
			tid: {ID: tid, Departments: map[string]int{idText(f.sales): 0}},
		}}
		if got := route().Trunks[tid].FaxDetect; got != want {
			t.Fatalf("the line's own department's box: %+v", got)
		}

		f.tx(func(tx *store.Tx) error {
			removed, err := DeleteLineDetection(f.ctx, tx, trunk.ID)
			if err != nil || !removed {
				t.Fatalf("removed %v %v", removed, err)
			}
			return nil
		})
		if err := f.s.Reload(f.ctx); err != nil {
			t.Fatal(err)
		}
		if got := route().Trunks[tid].FaxDetect; !got.IsZero() {
			t.Fatalf("after removing: %+v", got)
		}
	})
}

// TestDetectionSaysWhatTheLinesLastCallsWereFor (#1308): a number with
// detection that none of its line's last calls reached, while they went to
// no entered number, and a line whose calls all matched entered numbers,
// so its own detection never listened.
func TestDetectionSaysWhatTheLinesLastCallsWereFor(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		b := f.box(Box{DepartmentID: f.main, Name: "Office", Kind: KindDepartment})
		var trunk calling.Trunk
		var did calling.DID
		f.tx(func(tx *store.Tx) error {
			id, err := f.calls.CreateTrunk(f.ctx, tx, calling.Trunk{Name: "Carrier", TemplateID: calling.GenericTemplate, Transport: "udp", Enabled: true, Inbound: true,
				Settings: calling.GenericSettings{Mode: "address", Host: "198.51.100.7"}}, "")
			if err != nil {
				return err
			}
			if trunk, err = calling.GetTrunk(f.ctx, tx, id); err != nil {
				return err
			}
			did = calling.DID{Number: "+493023125417", TrunkID: id, DepartmentID: f.main}
			if did.ID, err = f.calls.CreateDID(f.ctx, tx, did); err != nil {
				return err
			}
			if _, err := f.calls.CreateDID(f.ctx, tx, calling.DID{Number: "+493023125418", TrunkID: id, DepartmentID: f.main}); err != nil {
				return err
			}
			if err := SetDetection(f.ctx, tx, did, b, f.now); err != nil {
				return err
			}
			return SetLineDetection(f.ctx, tx, trunk, b, f.now)
		})
		calls := func(dids ...string) {
			t.Helper()
			f.tx(func(tx *store.Tx) error {
				if _, err := tx.Exec(f.ctx, `DELETE FROM calls`); err != nil {
					return err
				}
				for i, d := range dids {
					at := store.TimeValue(f.now.Add(time.Duration(i) * time.Minute))
					if _, err := tx.Exec(f.ctx, `INSERT INTO calls (id, department_id, direction, trunk_id, did, started_at) VALUES (?, ?, 'inbound', ?, ?, ?)`,
						"c"+idText(int64(i)), f.main, idText(trunk.ID), d, at); err != nil {
						return err
					}
				}
				// A call of another line counts for neither.
				_, err := tx.Exec(f.ctx, `INSERT INTO calls (id, department_id, direction, trunk_id, did, started_at) VALUES ('other', ?, 'inbound', '999', '', ?)`,
					f.main, store.TimeValue(f.now))
				return err
			})
		}
		number := func() LastCalls {
			t.Helper()
			x, _, err := GetDetection(f.ctx, db, did.ID)
			if err != nil {
				t.Fatal(err)
			}
			list, _, err := ListDetection(f.ctx, db, access.Scope{All: true}, 50, 0)
			if err != nil || len(list) != 1 || list[0].LastCalls != x.LastCalls {
				t.Fatalf("list %+v %v", list, err)
			}
			return x.LastCalls
		}
		line := func() LastCalls {
			t.Helper()
			x, _, err := GetLineDetection(f.ctx, db, trunk.ID)
			if err != nil {
				t.Fatal(err)
			}
			return x.LastCalls
		}

		// The account name read from To leaves the called number empty;
		// short digits stay as they came.
		calls("", "150", "", "+493023125418")
		if got := number(); got != (LastCalls{Count: 4, Matched: 0, Unmatched: 3}) {
			t.Errorf("the number: %+v", got)
		}
		if got := line(); got != (LastCalls{Count: 4, Matched: 1, Unmatched: 3}) {
			t.Errorf("the line: %+v", got)
		}

		calls("+493023125417", "+493023125418")
		if got := number(); got != (LastCalls{Count: 2, Matched: 1}) {
			t.Errorf("the number after calls for it: %+v", got)
		}
		if got := line(); got != (LastCalls{Count: 2, Matched: 2}) {
			t.Errorf("the line after calls for entered numbers: %+v", got)
		}

		many := make([]string, LastCallsLimit+5)
		calls(many...)
		if got := line(); got.Count != LastCallsLimit {
			t.Errorf("the line looked at %d calls", got.Count)
		}
	})
}
