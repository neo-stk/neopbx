package calling

import (
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A site's own country (P156) on a German server: refused for a country
// without a number plan, for a site without a department, and for a
// department without an emergency line of its own; refused while an
// internal number would read as one of its emergency numbers (named); the
// server's own country is stored as none. Once a site is in Austria, no
// other site of its department may be in a third country, no internal number or dial
// code may be one of Austria's emergency numbers anywhere on the server,
// and the site is listed with its department's line, or without one when
// the line went away.
func TestASiteGetsItsOwnCountryOnlyWithItsDepartmentsOwnEmergencyLine(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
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
				got, err = CheckSiteCountry(f.ctx, tx, id, dept, country)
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
		if _, err := check(graz, &f.main, "CH"); !errors.Is(err, ErrSiteCountryMixed) {
			t.Fatalf("Graz in Switzerland beside Vienna in Austria: %v", err)
		}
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
