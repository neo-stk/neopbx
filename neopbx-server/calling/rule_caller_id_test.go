package calling

import (
	"context"
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A rule's caller ID is a number of one of its lines, and of its own
// department (#346).
func TestARulesCallerIDIsANumberOfItsLines(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a, b := f.trunkWith("A", "+493023125000"), f.trunkWith("B", "+493023125100")
		f.did("+493023125001", a, f.main)
		f.did("+493023125002", a, f.sales)
		rule := func(dept *int64, shows, number string, trunk int64) error {
			return f.try(func(tx *store.Tx) error {
				_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "R", DepartmentID: dept, Shows: shows, CallerID: number,
					TrunkIDs: []string{idText(trunk)}})
				return err
			})
		}
		for _, c := range []struct {
			name, shows, number string
			dept                *int64
			trunk               int64
			want                error
		}{
			{"the extension's", ShowsExtension, "", nil, a, nil},
			{"nothing said", "", "", nil, a, nil},
			{"the main number", ShowsMain, "", nil, a, nil},
			{"a number of the line", ShowsNumber, "+493023125001", nil, a, nil},
			{"the line's main number by name", ShowsNumber, "+493023125000", nil, a, nil},
			{"a department's own", ShowsNumber, "+493023125002", &f.sales, a, nil},
			{"another department's", ShowsNumber, "+493023125001", &f.sales, a, ErrRuleCallerID},
			{"a number of another line", ShowsNumber, "+493023125001", nil, b, ErrRuleCallerID},
			{"a number nobody has", ShowsNumber, "+493023125777", nil, a, ErrRuleCallerID},
			{"no number", ShowsNumber, "", nil, a, ErrRuleCallerID},
			{"a number without its kind", ShowsMain, "+493023125001", nil, a, ErrRuleCallerID},
			{"an unknown kind", "other", "", nil, a, ErrRuleInvalid},
		} {
			if err := rule(c.dept, c.shows, c.number, c.trunk); !errors.Is(err, c.want) {
				t.Errorf("%s: %v, want %v", c.name, err, c.want)
			}
		}
		list, _, err := ListOutboundRules(f.ctx, db, access.Scope{All: true}, 100, 0)
		if err != nil || len(list) != 6 {
			t.Fatalf("%d rules, %v", len(list), err)
		}
		if list[1].Shows != ShowsExtension || list[3].Shows != ShowsNumber || list[3].CallerID != "+493023125001" {
			t.Errorf("rules read back as %+v", list)
		}
		dir, err := f.s.Directory().Fresh(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		r, err := dir.Routing(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Outbound[3]; got.Shown != engine.ShownNumber || got.CallerID != "+493023125001" || r.Outbound[0].Shown != engine.ShownExtension {
			t.Errorf("the engine gets %+v", r.Outbound)
		}
	})
}

// trunkWith is a trunk with the main number.
func (f *fixture) trunkWith(name, main string) int64 {
	f.t.Helper()
	id := f.genericTrunk(name)
	f.tx(func(tx *store.Tx) error {
		_, err := tx.Exec(f.ctx, `UPDATE trunks SET main_number = ? WHERE id = ?`, main, id)
		return err
	})
	return id
}

func (f *fixture) did(number string, trunk, dept int64) {
	f.t.Helper()
	f.tx(func(tx *store.Tx) error {
		_, err := f.s.CreateDID(f.ctx, tx, DID{Number: number, TrunkID: trunk, DepartmentID: dept})
		return err
	})
}

// A department's rule names only a bridge its people may call across: its
// own or, unless each department is a company, one of every department
// (#443).
func TestADepartmentsRuleNamesOnlyABridgeItMayUse(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		bridge := func(name string, dept *int64) string {
			var id int64
			f.tx(func(tx *store.Tx) (err error) {
				now := store.TimeValue(f.s.now())
				id, err = tx.Insert(f.ctx, `INSERT INTO bridges (name, mode, department_id, created_at, updated_at) VALUES (?, 'accept', ?, ?, ?)`,
					name, dept, now, now)
				return err
			})
			return "b" + idText(id)
		}
		open, own, other := bridge("Hamburg office", nil), bridge("Sales link", &f.sales), bridge("Head office", &f.main)
		rule := func(dept *int64, id string) error {
			return f.try(func(tx *store.Tx) error {
				_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "R", DepartmentID: dept, TrunkIDs: []string{id}})
				return err
			})
		}
		for _, c := range []struct {
			name, mode, bridge string
			dept               *int64
			want               error
		}{
			{"one company, a bridge of every department", "0", open, &f.sales, nil},
			{"one company, its own", "0", own, &f.sales, nil},
			{"one company, another department's", "0", other, &f.sales, ErrTrunkNotAssigned},
			{"companies, a bridge of no company", "1", open, &f.sales, ErrTrunkNotAssigned},
			{"companies, its own", "1", own, &f.sales, nil},
			{"companies, another company's", "1", other, &f.sales, ErrTrunkNotAssigned},
			{"companies, a rule of the server", "1", open, nil, nil},
			{"no such bridge", "0", "b999", nil, ErrTrunkNotFound},
			{"no id", "0", "b", nil, ErrRuleInvalid},
		} {
			if err := db.SetConfig(f.ctx, access.MultiCompanyKey, c.mode); err != nil {
				t.Fatal(err)
			}
			if err := rule(c.dept, c.bridge); !errors.Is(err, c.want) {
				t.Errorf("%s: %v, want %v", c.name, err, c.want)
			}
		}
	})
}
