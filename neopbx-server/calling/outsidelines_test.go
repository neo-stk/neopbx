package calling

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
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
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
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
				strip_digits, prepend, trunk_ids, created_at, updated_at) VALUES (NULL, 0, 'Outside line 9', '9', 6, 0, '', 1, '', ?, ?, ?)`,
				`["`+idText(a)+`"]`, store.TimeValue(time.Now()), store.TimeValue(time.Now()))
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
		space, err := FreeSpace(f.ctx, db, f.main, 100, 0)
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

// In multi-company mode every company's outside lines count for every
// number, because the failsafe reads them all (P153a), but a refusal
// names only the saver's own numbers: Sales' rule that takes two digits
// off is refused for Support's 15112 without naming it, and for Sales'
// own 12112 naming that one only. An extension of Support that would read
// as one through Sales' saved rule is refused too.
func TestACompanysOutsideLineCountsForEveryNumberAndNamesOnlyItsOwn(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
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
			if _, err := db.Exec(f.ctx, `INSERT INTO trunk_departments (trunk_id, department_id, created_at) VALUES (?, ?, ?)`, a, dept, store.TimeValue(time.Now())); err != nil {
				t.Fatal(err)
			}
		}
		rule := OutboundRule{Name: "Carrier code", DepartmentID: &sales, MinLength: 12, StripDigits: 2, TrunkIDs: []string{idText(a)}}
		support15112 := f.extension("15112", support)
		err := f.try(func(tx *store.Tx) error { _, err := f.s.CreateOutboundRule(f.ctx, tx, rule); return err })
		if p, ok := AsProblem(err); !ok || p.Code != "rule_server_numbers_emergency" || len(p.Vars) != 0 {
			t.Fatalf("Sales' rule beside Support's 15112: %v %+v", err, p)
		}
		f.extension("12112", sales)
		wantNumbers(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateOutboundRule(f.ctx, tx, rule); return err }),
			"rule_numbers_emergency", "12112")
		// Without the clashes the rule is saved, and Support's next
		// extension that would read as one through it is refused.
		f.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(f.ctx, `DELETE FROM numbers WHERE number IN ('15112', '12112')`); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, `DELETE FROM extensions WHERE id = ? OR number = '12112'`, support15112)
			return err
		})
		f.tx(func(tx *store.Tx) error { _, err := f.s.CreateOutboundRule(f.ctx, tx, rule); return err })
		if err := f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "16112", DepartmentID: support, Name: "Support 16112", Enabled: true})
			return err
		}); !errors.Is(err, ErrNumberEmergency) {
			t.Fatalf("Support's 16112: %v", err)
		}
	})
}

// A rule save looks at dial codes too: with the Away code at #9112, a rule
// that takes #9 off is refused and names it. The different outside
// lines are capped: a rule that would add the 33rd is refused, one that
// repeats a line is saved. A refusal names ten numbers and how many more.
func TestARuleSaveChecksDialCodesAndTheCapOfOutsideLines(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE feature_codes SET code = '#9112' WHERE feature = 'status.away'`)
			return err
		})
		wantNumbers(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Hash nine", Prefix: "#9", StripDigits: 2, TrunkIDs: []string{idText(a)}})
			return err
		}), "rule_numbers_emergency", "#9112")
		if clashes, err := FeatureCodeClashes(f.ctx, db, mustPlan(t, f)); err != nil || len(clashes) != 0 {
			t.Fatalf("clashes before the rule %+v %v", clashes, err)
		}
		for i := 0; i < 32; i++ {
			f.tx(func(tx *store.Tx) error {
				_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: fmt.Sprint("Line ", i), Prefix: fmt.Sprint(60 + i), StripDigits: 2, TrunkIDs: []string{idText(a)}})
				return err
			})
		}
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Line 33", Prefix: "59", StripDigits: 2, TrunkIDs: []string{idText(a)}})
			return err
		}), ErrTooManyOutsideLines)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Line 1 again", Prefix: "60", StripDigits: 2, TrunkIDs: []string{idText(a)}})
			return err
		})
		// What a rule puts in front makes another line the failsafe writes.
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Line 1 with a 0", Prefix: "60", StripDigits: 2, Prepend: "0", TrunkIDs: []string{idText(a)}})
			return err
		}), ErrTooManyOutsideLines)
	})
	numbers := []string{"9101", "9102", "9103", "9104", "9105", "9106", "9107", "9108", "9109", "9110", "9111", "9112"}
	p, _ := AsProblem(numbersProblem("rule_numbers_emergency", numbers))
	if p.Vars["numbers"] != "9101, 9102, 9103, 9104, 9105, 9106, 9107, 9108, 9109, 9110, +2" {
		t.Errorf("numbers %q", p.Vars["numbers"])
	}
}

// A rule save and an extension save at the same moment cannot both pass:
// the extension waits for the rule's transaction and is then refused.
func TestARuleAndAnExtensionSavedAtOnceMakeNoClash(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE departments SET number_range_start = '9100', number_range_end = '9120' WHERE id = ?`, f.main)
			return err
		})
		saved, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		go func() {
			done <- db.InTx(f.ctx, func(tx *store.Tx) error {
				if _, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "Outside line 9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{idText(a)}}); err != nil {
					return err
				}
				close(saved)
				<-release
				return nil
			})
		}()
		<-saved
		ext := make(chan error, 1)
		go func() {
			ext <- db.InTx(f.ctx, func(tx *store.Tx) error {
				_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "9110", DepartmentID: f.main, Name: "Police", Enabled: true})
				return err
			})
		}()
		time.Sleep(200 * time.Millisecond)
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err := <-ext; !errors.Is(err, ErrNumberEmergency) {
			t.Fatalf("the extension saved beside the rule: %v", err)
		}
	})
}

func mustPlan(t *testing.T, f *fixture) *numbering.Plan {
	t.Helper()
	p, err := Plan(f.ctx, f.db)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// An extension whose number clashes since a rule came stays editable: it
// can be renamed, and given a number that clashes no more; it cannot be
// given another number that clashes (P153b).
func TestAnExtensionWithAHeldClashStaysEditable(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE departments SET number_range_start = '9100', number_range_end = '9120' WHERE id = ?`, f.main)
			return err
		})
		id := f.extension("9112", f.main)
		now := store.TimeValue(time.Now())
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `INSERT INTO outbound_rules (department_id, position, name, prefix, min_length, max_length, extensions,
				strip_digits, prepend, trunk_ids, created_at, updated_at) VALUES (NULL, 0, 'Outside line 9', '9', 0, 0, '', 1, '', '[]', ?, ?)`, now, now)
			return err
		})
		update := func(number, name string) error {
			return f.try(func(tx *store.Tx) error {
				x, err := GetExtension(f.ctx, tx, id)
				if err != nil {
					return err
				}
				x.Number, x.Name = number, name
				_, err = f.s.UpdateExtension(f.ctx, tx, x)
				return err
			})
		}
		if err := update("9112", "Renamed"); err != nil {
			t.Fatalf("renaming the held 9112: %v", err)
		}
		if err := update("9110", "Renamed"); !errors.Is(err, ErrNumberEmergency) {
			t.Fatalf("moving to 9110: %v", err)
		}
		if err := update("9101", "Renamed"); err != nil {
			t.Fatalf("moving to 9101: %v", err)
		}
	})
}
