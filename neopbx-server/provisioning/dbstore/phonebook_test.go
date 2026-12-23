package dbstore

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/phonebook"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// A phone reads what its person may see in the phonebook, by department and
// company, and no more (#2664).
func TestAPhoneReadsWhatItsPersonMaySee(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		// 201 Ada and 202 Ben in the main department, 203 hidden, 204
		// without an account; 301 Mira in Sales
		devices := map[string]string{}
		accounts := map[string]int64{}
		for _, x := range []struct {
			number string
			dept   int64
			lang   string
		}{{"201", f.main, "de"}, {"202", f.main, "en"}, {"203", f.main, "en"}, {"204", f.main, ""}, {"290", f.main, ""}, {"301", f.sales, "en"}} {
			devices[x.number], _ = f.device(x.number, x.dept, x.lang)
			if x.lang == "" {
				continue
			}
			var account int64
			must(db.QueryRow(f.ctx, `SELECT account_id FROM extensions WHERE number = ?`, x.number).Scan(&account))
			accounts[x.number] = account
			f.tx(func(tx *store.Tx) error {
				_, err := tx.Exec(f.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`,
					account, x.dept, store.TimeValue(time.Now()))
				return err
			})
		}
		exec := func(q string, args ...any) {
			t.Helper()
			f.tx(func(tx *store.Tx) error { _, err := tx.Exec(f.ctx, q, args...); return err })
		}
		exec(`UPDATE extensions SET hide_in_phonebook = 1 WHERE number = '203'`)
		plan, err := calling.Plan(f.ctx, db)
		must(err)
		add := func(o phonebook.Owner, name, kind, number string) {
			t.Helper()
			e, err := phonebook.Check(phonebook.Input{LastName: name, Numbers: []phonebook.Number{{Kind: kind, Number: number}}}, plan, "30")
			must(err)
			f.tx(func(tx *store.Tx) error { _, err := phonebook.Create(f.ctx, tx, o, e, time.Now()); return err })
		}
		add(phonebook.CompanyOwner(f.main), "Main supplier", "work", "+493023125410")
		add(phonebook.CompanyOwner(f.main), "Main fax", "fax", "+493023125411")
		add(phonebook.CompanyOwner(f.sales), "Sales customer", "work", "+493023125412")
		add(phonebook.PersonalOwner(accounts["201"]), "Ada's dentist", "work", "+493023125413")
		add(phonebook.PersonalOwner(accounts["202"]), "Ben's dentist", "work", "+493023125414")

		reads := func(what string, ph prov.Phone, want ...string) {
			t.Helper()
			list, err := f.s.Contacts(f.ctx, ph)
			must(err)
			var got []string
			for _, c := range list {
				got = append(got, strings.TrimPrefix(c.Name, "Mia Lorenz ")+"="+c.Numbers[0].Number)
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("%s reads\n %q, want\n %q", what, got, want)
			}
		}
		of := func(ph prov.Phone) string {
			t.Helper()
			name, err := f.s.PhonebookOf(f.ctx, ph)
			must(err)
			return name
		}
		phone := func(number string) prov.Phone { return prov.Phone{ID: "1", DeviceID: devices[number]} }
		reads("Ada's phone", phone("201"), "202=202", "204=204", "290=290", "Main supplier=03023125410", "Ada's dentist=03023125413")
		reads("Mira's phone", phone("301"), "Sales customer=03023125412")
		// No account: the department's company phonebook and its extensions
		reads("the phone of a room", phone("204"), "201=201", "202=202", "290=290", "Main supplier=03023125410")
		// Hidden is hidden, also from who may see every extension
		exec(`UPDATE memberships SET role = 'manager' WHERE account_id = ?`, accounts["201"])
		reads("a manager's phone", phone("201"), "202=202", "204=204", "290=290", "Main supplier=03023125410", "Ada's dentist=03023125413")
		exec(`UPDATE memberships SET role = 'user' WHERE account_id = ?`, accounts["201"])
		// Every handset of a base shows the same book
		base := phone("201")
		base.Handsets = []prov.Handset{{Slot: 2, DeviceID: devices["202"]}}
		reads("a base with two handsets", base, "202=202", "204=204", "290=290", "Main supplier=03023125410")

		// A published department shows outside multi-company mode only
		exec(`UPDATE departments SET published = 1 WHERE id = ?`, f.sales)
		reads("Ada's phone, Sales published", phone("201"), "202=202", "204=204", "290=290", "301=301",
			"Main supplier=03023125410", "Ada's dentist=03023125413", "Sales customer=03023125412")
		must(db.SetConfig(f.ctx, access.MultiCompanyKey, "1"))
		reads("Ada's phone, Sales another company", phone("201"), "202=202", "204=204", "290=290", "Main supplier=03023125410", "Ada's dentist=03023125413")
		must(db.SetConfig(f.ctx, access.MultiCompanyKey, "0"))
		exec(`UPDATE departments SET published = 0 WHERE id = ?`, f.sales)

		// A shared phone: nothing while nobody is logged in, else the book
		// of whoever is, without their personal contacts
		desks := hotdesk.For(f.calls)
		must(desks.UseSecret(testSecret))
		desk, _ := parseID(devices["290"])
		id := func(number string) (out int64) {
			must(db.QueryRow(f.ctx, `SELECT id FROM extensions WHERE number = ?`, number).Scan(&out))
			return out
		}
		yes, pin := true, "8264"
		f.tx(func(tx *store.Tx) error {
			if _, err := desks.Enable(f.ctx, tx, desk, "", ""); err != nil {
				return err
			}
			if err := desks.SaveUser(f.ctx, tx, id("201"), &yes, &pin); err != nil {
				return err
			}
			return desks.SaveUser(f.ctx, tx, id("301"), &yes, &pin)
		})
		reads("the shared phone, nobody logged in", phone("290"))
		if got := of(phone("290")); got != "" {
			t.Errorf("nobody's phonebook is called %q", got)
		}
		login := func(number string) {
			f.tx(func(tx *store.Tx) error { _, err := desks.Login(f.ctx, tx, desk, id(number)); return err })
		}
		login("201")
		reads("the shared phone with Ada", phone("290"), "202=202", "204=204", "290=290", "Main supplier=03023125410")
		adas := of(phone("290"))
		login("301")
		if miras := of(phone("290")); adas == "" || miras == adas {
			t.Errorf("Ada's phonebook is called %q, Mira's %q", adas, miras)
		}
		reads("the shared phone with Mira", phone("290"), "Sales customer=03023125412")

		// An account that is turned off reads nothing, and neither does the
		// phone of an extension that is
		exec(`UPDATE accounts SET status = 'disabled' WHERE id = ?`, accounts["201"])
		reads("the phone of a disabled account", phone("201"))
		if got := of(phone("201")); got != "" {
			t.Errorf("the phonebook of a disabled account is called %q", got)
		}
		exec(`UPDATE extensions SET enabled = 0 WHERE number = '204'`)
		reads("the phone of an extension that is off", phone("204"))
	})
}
