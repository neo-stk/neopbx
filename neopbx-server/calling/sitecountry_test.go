package calling

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A site's own country (P156) on a German server: refused for a country
// without a number plan, for a site without a department, and for a
// department without an emergency line of its own; refused while an
// internal number would read as one of its emergency numbers (named); the
// server's own country is stored as none. Once a site is in Austria, no internal number or dial
// code may be one of Austria's emergency numbers anywhere on the server,
// and the site is listed with its department's line, or without one when
// the line went away.
func TestASiteGetsItsOwnCountryOnlyWithItsDepartmentsOwnEmergencyLine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		at := f.genericTrunk("Carrier AT")
		site := func(name string, dept *int64) int64 {
			var id int64
			f.tx(func(tx *store.Tx) error {
				now := store.TimeValue(time.Now())
				var err error
				id, err = tx.Insert(f.ctx, `INSERT INTO sites (name, department_id, created_at, updated_at) VALUES (?, ?, ?, ?)`,
					name, dept, now, now)
				return err
			})
			return id
		}
		vienna, graz, open := site("Vienna", &f.main), site("Graz", &f.main), site("Open", nil)
		check := func(id int64, dept *int64, country string) (string, error) {
			var got string
			err := f.try(func(tx *store.Tx) error {
				var err error
				_ = id
				got, err = CheckSiteCountry(f.ctx, tx, dept, country)
				return err
			})
			return got, err
		}
		for _, c := range []struct {
			id      int64
			dept    *int64
			country string
			want    error
		}{
			{vienna, &f.main, "XX", ErrSiteCountryUnknown},
			{open, nil, "AT", ErrSiteCountryDepartment},
			{vienna, &f.main, "AT", ErrSiteCountryDepartment},
		} {
			if _, err := check(c.id, c.dept, c.country); !errors.Is(err, c.want) {
				t.Fatalf("site %d, %s: %v, want %v", c.id, c.country, err, c.want)
			}
		}
		if got, err := check(vienna, &f.main, "DE"); err != nil || got != "" {
			t.Fatalf("the server's own country: %q %v", got, err)
		}
		f.tx(func(tx *store.Tx) error {
			return f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.main, TrunkID: idText(at)})
		})
		x := f.extension("144", f.sales)
		_, err := check(vienna, &f.main, "AT")
		wantNumbers(t, err, "site_country_numbers_taken", "144")
		f.tx(func(tx *store.Tx) error { _, err := f.s.DeleteExtension(f.ctx, tx, x); return err })
		got, err := check(vienna, &f.main, "at")
		if err != nil || got != "AT" {
			t.Fatalf("Austria with the department's own line: %q %v", got, err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE sites SET country = 'AT' WHERE id = ?`, vienna)
			return err
		})
		if got, err := check(graz, &f.main, "AT"); err != nil || got != "AT" {
			t.Fatalf("Graz in Austria too: %q %v", got, err)
		}
		for _, n := range []string{"133", "144", "122"} {
			err := f.try(func(tx *store.Tx) error {
				_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: n, DepartmentID: f.sales, Name: "Ext " + n, Enabled: true})
				return err
			})
			if !errors.Is(err, ErrNumberInvalid) {
				t.Fatalf("extension %s with a site in Austria: %v", n, err)
			}
		}
		if bad, err := DialCodeIsEmergency(f.ctx, db, "133"); err != nil || !bad {
			t.Fatalf("dial code 133 with a site in Austria: %v %v", bad, err)
		}
		list, err := SiteEmergencies(f.ctx, db)
		if err != nil || len(list) != 1 || list[0].Name != "Vienna" || list[0].Country != "AT" || list[0].TrunkID != idText(at) ||
			len(list[0].Numbers) == 0 {
			t.Fatalf("sites %+v %v", list, err)
		}
		f.tx(func(tx *store.Tx) error {
			return f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.main})
		})
		if list, err := SiteEmergencies(f.ctx, db); err != nil || len(list) != 1 || list[0].TrunkID != "" {
			t.Fatalf("sites without the department's line %+v %v", list, err)
		}
	})
}

// A site's country and an extension saved at the same moment make no
// clash: the country save holds the numbering lock, so the extension 144
// saved beside it sees Austria and is refused (P156a).
func TestASiteCountryAndAnExtensionSavedAtOnceMakeNoClash(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		at := f.genericTrunk("Carrier AT")
		var site int64
		f.tx(func(tx *store.Tx) error {
			if err := f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.main, TrunkID: idText(at)}); err != nil {
				return err
			}
			now := store.TimeValue(time.Now())
			var err error
			site, err = tx.Insert(f.ctx, `INSERT INTO sites (name, department_id, created_at, updated_at) VALUES ('Vienna', ?, ?, ?)`, f.main, now, now)
			return err
		})
		saved, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		go func() {
			done <- db.InTx(f.ctx, func(tx *store.Tx) error {
				c, err := CheckSiteCountry(f.ctx, tx, &f.main, "AT")
				if err != nil {
					return err
				}
				if _, err := tx.Exec(f.ctx, `UPDATE sites SET country = ? WHERE id = ?`, c, site); err != nil {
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
				_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "144", DepartmentID: f.sales, Name: "Ambulance", Enabled: true})
				return err
			})
		}()
		time.Sleep(200 * time.Millisecond)
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err := <-ext; !errors.Is(err, ErrNumberInvalid) && !errors.Is(err, ErrNumberEmergency) {
			t.Fatalf("extension 144 saved beside the country: %v", err)
		}
	})
}

// A dial code that takes digits and starts like an emergency number of a
// site's country clashes: 13 for voicemail beside a site in Austria, where
// 133 is the police (numbering.Plan.CodeClash).
func TestADialCodeClashesWithASitesEmergencyNumbers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			now := store.TimeValue(time.Now())
			if _, err := tx.Exec(f.ctx, `UPDATE feature_codes SET code = '13' WHERE feature = 'voicemail.leave'`); err != nil {
				return err
			}
			_, err := tx.Insert(f.ctx, `INSERT INTO sites (name, department_id, country, created_at, updated_at) VALUES ('Vienna', ?, 'AT', ?, ?)`,
				f.main, now, now)
			return err
		})
		clashes, err := FeatureCodeClashes(f.ctx, db, mustPlan(t, f))
		if err != nil || !slices.Contains(clashes, DialCodeClash{Feature: "voicemail.leave", Code: "13"}) {
			t.Fatalf("clashes %+v %v", clashes, err)
		}
	})
}

// Click to call reads a number as the caller's department does: 133 and
// *9133 behind an outside line *9 are emergency numbers for the department
// whose sites are in Austria, not for Sales (P156a).
func TestClickToCallReadsTheDepartmentsCountry(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			now := store.TimeValue(time.Now())
			if _, err := tx.Exec(f.ctx, `INSERT INTO outbound_rules (department_id, position, name, prefix, min_length, max_length, extensions,
				strip_digits, prepend, trunk_ids, created_at, updated_at) VALUES (NULL, 0, 'Star line', '*9', 0, 0, '', 2, '', '[]', ?, ?)`, now, now); err != nil {
				return err
			}
			_, err := tx.Insert(f.ctx, `INSERT INTO sites (name, department_id, country, created_at, updated_at) VALUES ('Vienna', ?, 'AT', ?, ?)`,
				f.main, now, now)
			return err
		})
		for _, c := range []struct {
			number string
			dept   int64
			want   bool
		}{{"133", f.main, true}, {"*9133", f.main, true}, {"112", f.sales, true}, {"133", f.sales, false}, {"*9133", f.sales, false}} {
			got, err := EmergencyNumberFor(f.ctx, db, c.number, c.dept)
			if err != nil || got != c.want {
				t.Errorf("%s for department %d: %v %v, want %v", c.number, c.dept, got, err, c.want)
			}
		}
	})
}
