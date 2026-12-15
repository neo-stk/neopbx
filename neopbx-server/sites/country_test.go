package sites

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// departmentLine gives the department an emergency line of its own, which
// a site needs for a country of its own.
func (f *fixture) departmentLine(dept int64, name string) {
	f.t.Helper()
	if err := f.tx(func(tx *store.Tx) error {
		trunk, err := f.s.CreateTrunk(f.ctx, tx, calling.Trunk{Name: name, TemplateID: calling.GenericTemplate, Transport: "udp",
			Enabled: true, Inbound: true, Outbound: true,
			Settings: calling.GenericSettings{Mode: "address", Host: "192.0.2.10", Port: 5060, CallerIDMode: "pai"}}, "")
		if err != nil {
			return err
		}
		return f.s.SetDepartmentEmergency(f.ctx, tx, calling.DepartmentEmergency{DepartmentID: dept, TrunkID: strconv.FormatInt(trunk, 10)})
	}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) department(name string) int64 {
	f.t.Helper()
	var id int64
	if err := f.tx(func(tx *store.Tx) error {
		var err error
		id, err = access.CreateDepartment(f.ctx, tx, access.Department{Name: name})
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) update(s Site) ([]CountryChange, error) {
	f.t.Helper()
	var out []CountryChange
	err := f.tx(func(tx *store.Tx) error {
		var err error
		out, err = Update(f.ctx, tx, s)
		return err
	})
	return out, err
}

// countries maps each site's name to its saved country.
func (f *fixture) countries() map[string]string {
	f.t.Helper()
	rows, err := f.db.Query(f.ctx, `SELECT name, country FROM sites`)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var n, c string
		if err := rows.Scan(&n, &c); err != nil {
			f.t.Fatal(err)
		}
		out[n] = c
	}
	return out
}

func (f *fixture) wantCountries(want map[string]string) {
	f.t.Helper()
	if got := f.countries(); !mapsEqual(got, want) {
		f.t.Fatalf("site countries %v, want %v", got, want)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// Vienna is in department V with an Austrian line and the country AT;
// Graz is in Sales with none (German server).
func viennaAndGraz(t *testing.T, db *store.DB) (*fixture, Site, Site, int64) {
	f := newFixture(t, db)
	sales := f.department("Sales")
	f.departmentLine(f.dept, "Carrier AT")
	vienna := f.site("Vienna", &f.dept)
	vienna.Country = "AT"
	if _, err := f.update(vienna); err != nil {
		t.Fatal(err)
	}
	graz := f.site("Graz", &sales)
	f.wantCountries(map[string]string{"Vienna": "AT", "Graz": ""})
	return f, vienna, graz, sales
}

// A department's country never changes because a site is moved into it
// (P156b): the moved site takes the country of the department's sites,
// also when the request sends the site's own country back, as a form or
// the command line does. Vienna keeps AT.
func TestAMovedSiteTakesItsNewDepartmentsCountry(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f, _, graz, _ := viennaAndGraz(t, db)
		graz.DepartmentID = &f.dept
		graz.Country = ""
		changed, err := f.update(graz)
		if err != nil {
			t.Fatal(err)
		}
		if len(changed) != 0 {
			t.Errorf("the move changed other sites: %+v", changed)
		}
		f.wantCountries(map[string]string{"Vienna": "AT", "Graz": "AT"})
	})
}

// A move that names another country than the department's sites have is
// refused; the department's country is changed in a save of its own.
func TestAMoveThatNamesAnotherCountryIsRefused(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f, _, graz, _ := viennaAndGraz(t, db)
		graz.DepartmentID = &f.dept
		for _, c := range []string{"CH", "DE", "de"} {
			graz.Country = c
			if _, err := f.update(graz); !errors.Is(err, calling.ErrSiteCountryMove) {
				t.Errorf("move naming %q: %v, want site_country_move", c, err)
			}
		}
		// Naming the department's own country is no other country.
		graz.Country = "at"
		if _, err := f.update(graz); err != nil {
			t.Fatalf("move naming the department's country: %v", err)
		}
		f.wantCountries(map[string]string{"Vienna": "AT", "Graz": "AT"})
	})
}

// A site moved into a department without sites keeps its country, and a
// site moved to no department takes the server's (a country needs the
// department's line).
func TestASiteMovedIntoAnEmptyDepartmentKeepsItsCountry(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f, vienna, _, _ := viennaAndGraz(t, db)
		east := f.department("East")
		f.departmentLine(east, "Carrier AT 2")
		vienna.DepartmentID = &east
		if _, err := f.update(vienna); err != nil {
			t.Fatal(err)
		}
		f.wantCountries(map[string]string{"Vienna": "AT", "Graz": ""})
		vienna, _ = Get(f.ctx, f.db, vienna.ID)
		vienna.DepartmentID = nil
		if _, err := f.update(vienna); err != nil {
			t.Fatal(err)
		}
		f.wantCountries(map[string]string{"Vienna": "", "Graz": ""})
	})
}

// A country set on a site, without a move, is the department's: every
// site of the department takes it, and the save returns the other sites
// whose country changed, for the audit log.
func TestASitesCountryGoesToEveryExistingSiteOfItsDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f, vienna, graz, _ := viennaAndGraz(t, db)
		linz := f.site("Linz", &f.dept)
		f.wantCountries(map[string]string{"Vienna": "AT", "Graz": "", "Linz": "AT"})
		vienna, _ = Get(f.ctx, f.db, vienna.ID)
		vienna.Country = ""
		changed, err := f.update(vienna)
		if err != nil {
			t.Fatal(err)
		}
		if len(changed) != 1 || changed[0].SiteID != linz.ID || changed[0].From != "AT" || changed[0].To != "" {
			t.Fatalf("changed with it: %+v", changed)
		}
		f.wantCountries(map[string]string{"Vienna": "", "Graz": "", "Linz": ""})
		lost, err := calling.EmergencyNumbersLost(f.ctx, f.db, "AT", "")
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"122", "133", "144"} {
			if !slices.Contains(lost, n) {
				t.Errorf("numbers lost from Austria to Germany %v lack %s", lost, n)
			}
		}
		if slices.Contains(lost, "112") || slices.Contains(lost, "110") {
			t.Errorf("numbers lost from Austria to Germany %v hold one Germany has", lost)
		}
		_ = graz
	})
}

// A new site in a department with sites takes their country; another one
// named is refused.
func TestANewSiteTakesItsDepartmentsCountry(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f, _, _, _ := viennaAndGraz(t, db)
		if err := f.tx(func(tx *store.Tx) error {
			_, err := Create(f.ctx, tx, Site{Name: "Salzburg", DepartmentID: &f.dept, Country: "CH", Enabled: true})
			return err
		}); !errors.Is(err, calling.ErrSiteCountryMove) {
			t.Fatalf("a new site naming CH: %v", err)
		}
		f.site("Salzburg", &f.dept)
		f.wantCountries(map[string]string{"Vienna": "AT", "Graz": "", "Salzburg": "AT"})
	})
}

// Two saves at once (PostgreSQL): A gives the department another country
// and holds its transaction open while B moves Graz into the department.
// B reads the department's country under the numbering lock, after A
// committed, so neither save is lost.
func TestACountrySaveAndAMoveAtOnceLoseNothing(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		if !db.IsPostgres() {
			t.Skip("PostgreSQL holds two transactions at once")
		}
		f := newFixture(t, db)
		sales := f.department("Sales")
		f.departmentLine(f.dept, "Carrier AT")
		vienna := f.site("Vienna", &f.dept)
		graz := f.site("Graz", &sales)
		saved, bDone := make(chan struct{}), make(chan error, 1)
		errA := make(chan error, 1)
		go func() {
			errA <- f.tx(func(tx *store.Tx) error {
				v := vienna
				v.Country = "AT"
				if _, err := Update(f.ctx, tx, v); err != nil {
					return err
				}
				close(saved)
				// B starts now and waits for the lock
				time.Sleep(500 * time.Millisecond)
				return nil
			})
		}()
		<-saved
		go func() {
			g := graz
			g.DepartmentID = &f.dept
			_, err := f.update(g)
			bDone <- err
		}()
		if err := <-errA; err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-bDone:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the move did not finish")
		}
		f.wantCountries(map[string]string{"Vienna": "AT", "Graz": "AT"})
	})
}
