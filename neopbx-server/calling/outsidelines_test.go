package calling

import (
	"errors"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// wantNumbers wants a refusal with the code that names the numbers.
func wantNumbers(t *testing.T, err error, code, numbers string) {
	t.Helper()
	p, ok := AsProblem(err)
	if !ok || p.Code != code || p.Vars["numbers"] != numbers {
		t.Fatalf("got %v %+v, want %s naming %s", err, p, code, numbers)
	}
}

// No internal number reads as an emergency call behind an outside line
// (P153): with a rule that takes an outside-line 9 off, extension 9110 is
// refused and the free numbers leave 9110 and 9112 out; a rule that would
// make the existing 9112 one is refused and names it; a change to
// Switzerland, where 9117 would call the police, is refused and names it.
// A clash the server already holds is listed and blocks no other change.
func TestNoInternalNumberReadsAsAnEmergencyNumberBehindAnOutsideLine(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE departments SET number_range_start = '9100', number_range_end = '9120' WHERE id = ?`, f.main)
			return err
		})
		f.extension("9112", f.main)
		f.extension("9117", f.main)
		rule := OutboundRule{Name: "Outside line 9", Prefix: "9", StripDigits: 1, MinLength: 6, TrunkIDs: []string{idText(a)}}
		wantNumbers(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateOutboundRule(f.ctx, tx, rule); return err }),
			"rule_numbers_emergency", "9112")
		// The rule saved before the check: the clash is listed, and a
		// second rule that adds none is saved.
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `INSERT INTO outbound_rules (department_id, position, name, prefix, min_length, max_length, extensions,
				strip_digits, prepend, trunk_ids, created_at, updated_at) VALUES (NULL, 0, 'Outside line 9', '9', 6, 0, '', 1, '', ?, '', '')`,
				`["`+idText(a)+`"]`)
			return err
		})
		clashes, err := NumberClashes(f.ctx, db)
		if err != nil || len(clashes) != 1 || clashes[0].Number != "9112" || clashes[0].Emergency != "112" || clashes[0].Kind != "extension" {
			t.Fatalf("clashes %+v %v", clashes, err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Long numbers", MinLength: 10, TrunkIDs: []string{idText(a)}})
			return err
		})
		if err := f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "9110", DepartmentID: f.main, Name: "Police", Enabled: true})
			return err
		}); !errors.Is(err, ErrNumberEmergency) {
			t.Fatalf("extension 9110: %v", err)
		}
		free, err := FreeNumbers(f.ctx, db, f.main, 100)
		if err != nil || slices.Contains(free, "9110") || slices.Contains(free, "9112") || !slices.Contains(free, "9111") {
			t.Fatalf("free %v %v", free, err)
		}
		space, err := FreeSpace(f.ctx, db, f.main)
		if err != nil || space.Reserved != 1 || space.Taken != 2 {
			t.Fatalf("space %+v %v", space, err)
		}
		wantNumbers(t, f.try(func(tx *store.Tx) error { return f.s.SetServerEmergency(f.ctx, tx, "CH", "", "", "") }),
			"country_numbers_taken", "9117")
		// A dial code that reads as one behind a rule's outside line
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Star line", Prefix: "*7", StripDigits: 2, TrunkIDs: []string{idText(a)}})
			return err
		})
		if bad, err := DialCodeIsEmergency(f.ctx, db, "*7112"); err != nil || !bad {
			t.Errorf("*7112 is no emergency number: %v %v", bad, err)
		}
		if bad, err := DialCodeIsEmergency(f.ctx, db, "*7200"); err != nil || bad {
			t.Errorf("*7200 is an emergency number: %v %v", bad, err)
		}
	})
}

// In multi-company mode a company's rule changes how its own numbers read
// and nobody else's: Sales' rule that takes two digits off refuses Sales'
// extension 12112, but neither another company's 12112 nor a rule of
// Sales next to it.
func TestACompanysOutsideLineReadsForItsOwnNumbersOnly(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		var sales, support int64
		f.tx(func(tx *store.Tx) error {
			if err := access.SetMultiCompany(f.ctx, tx, true); err != nil {
				return err
			}
			var err error
			if sales, err = access.CreateDepartment(f.ctx, tx, access.Department{Name: "Sales Co", NumberRangeStart: "10000", NumberRangeEnd: "14999"}); err != nil {
				return err
			}
			support, err = access.CreateDepartment(f.ctx, tx, access.Department{Name: "Support Co", NumberRangeStart: "15000", NumberRangeEnd: "19999"})
			return err
		})
		for _, dept := range []int64{sales, support} {
			if _, err := db.Exec(f.ctx, `INSERT INTO trunk_departments (trunk_id, department_id, created_at) VALUES (?, ?, '2026-12-15T09:00:00.000Z')`, a, dept); err != nil {
				t.Fatal(err)
			}
		}
		f.extension("15112", support)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Carrier code", DepartmentID: &sales, MinLength: 12, StripDigits: 2, TrunkIDs: []string{idText(a)}})
			return err
		})
		if err := f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "12112", DepartmentID: sales, Name: "Sales 12112", Enabled: true})
			return err
		}); !errors.Is(err, ErrNumberEmergency) {
			t.Fatalf("Sales' 12112: %v", err)
		}
		f.extension("16112", support)
		if clashes, err := NumberClashes(f.ctx, db); err != nil || len(clashes) != 0 {
			t.Fatalf("clashes %+v %v", clashes, err)
		}
	})
}
