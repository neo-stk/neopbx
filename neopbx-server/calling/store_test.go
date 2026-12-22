package calling

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

const testSecret = "test-only-server-secret-of-some-length"

// fixture is a migrated database with two departments.
type fixture struct {
	t     *testing.T
	db    *store.DB
	s     *Store
	ctx   context.Context
	main  int64
	sales int64
}

// newFixture takes a migrated database: storetest.EachMigrated or
// storetest.Migrated, a copy of the migrated template.
func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	s, err := New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, db: db, s: s, ctx: ctx}
	f.main, err = access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *store.Tx) error {
		f.sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales", NumberRangeStart: "300", NumberRangeEnd: "399"})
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

func (f *fixture) try(fn func(tx *store.Tx) error) error {
	return f.db.InTx(f.ctx, fn)
}

func (f *fixture) extension(number string, dept int64) int64 {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		id, err = f.s.CreateExtension(f.ctx, tx, Extension{Number: number, DepartmentID: dept, Name: "Ext " + number, Enabled: true})
		return err
	})
	return id
}

func (f *fixture) account(username string, dept int64) int64 {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		now := store.TimeValue(time.Now())
		var err error
		id, err = tx.Insert(f.ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES (?, ?, ?)`, username, now, now)
		if err != nil {
			return err
		}
		_, err = tx.Exec(f.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, id, dept, now)
		return err
	})
	return id
}

func wantProblem(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestNumberSpaceKeepsEveryNumberOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.extension("201", f.main)
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "201", DepartmentID: f.main, Name: "Twin", Enabled: true})
			return err
		}), ErrNumberTaken)
		// Another kind of owner cannot take the number either.
		wantProblem(t, f.try(func(tx *store.Tx) error {
			return Reserve(f.ctx, tx, "201", "queue", 1, f.main, time.Now)
		}), ErrNumberTaken)
		e, found, err := Lookup(f.ctx, db, "201")
		if err != nil || !found || e.Kind != KindExtension || e.OwnerID != idText(a) || e.Name != "Ext 201" {
			t.Fatalf("lookup: %+v %v %v", e, found, err)
		}
		// Emergency numbers and numbers that start with 0 are never
		// internal numbers.
		for _, n := range []string{"110", "112", "0201", "1", "123456789", "2a1"} {
			wantProblem(t, f.try(func(tx *store.Tx) error {
				_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: n, DepartmentID: f.main, Name: "X", Enabled: true})
				return err
			}), ErrNumberInvalid)
		}
		// Renumbering moves the reservation; the old number is free.
		x, _ := GetExtension(f.ctx, db, a)
		x.Number = "202"
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.UpdateExtension(f.ctx, tx, x)
			return err
		})
		if _, found, _ := Lookup(f.ctx, db, "201"); found {
			t.Fatal("201 still taken after the renumber")
		}
		free, err := FreeNumbers(f.ctx, db, f.main, 3)
		if err != nil || strings.Join(free, ",") != "100,101,102" {
			t.Fatalf("free %v %v", free, err)
		}
		f.tx(func(tx *store.Tx) error { _, err := f.s.DeleteExtension(f.ctx, tx, a); return err })
		if _, found, _ := Lookup(f.ctx, db, "202"); found {
			t.Fatal("202 still taken after the delete")
		}
		list, total, err := ListNumbers(f.ctx, db, access.Scope{All: true}, NumberFilter{}, 10, 0)
		if err != nil || total != 0 || len(list) != 0 {
			t.Fatalf("numbers left: %v %d %v", list, total, err)
		}
	})
}

func TestMultiCompanyNumbersStayInTheirRange(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			d, _, _ := access.GetDepartment(f.ctx, tx, f.main)
			d.NumberRangeStart, d.NumberRangeEnd = "200", "299"
			if err := access.UpdateDepartment(f.ctx, tx, d); err != nil {
				return err
			}
			return access.SetMultiCompany(f.ctx, tx, true)
		})
		f.extension("301", f.sales)
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "250", DepartmentID: f.sales, Name: "X", Enabled: true})
			return err
		}), ErrNumberOutsideRange)
		free, err := FreeNumbers(f.ctx, db, f.sales, 2)
		if err != nil || strings.Join(free, ",") != "300,302" {
			t.Fatalf("free %v %v", free, err)
		}
	})
}

func TestListsAreScopedByDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.extension("201", f.main)
		s := f.extension("301", f.sales)
		list, total, err := ListExtensions(f.ctx, db, access.Scope{IDs: []int64{f.sales}}, ExtensionFilter{}, 50, 0)
		if err != nil || total != 1 || len(list) != 1 || list[0].ID != s {
			t.Fatalf("sales sees %+v (%d) %v", list, total, err)
		}
		list, total, _ = ListExtensions(f.ctx, db, access.Scope{}, ExtensionFilter{}, 50, 0)
		if total != 0 || len(list) != 0 {
			t.Fatalf("no scope sees %+v", list)
		}
		list, total, _ = ListExtensions(f.ctx, db, access.Scope{All: true}, ExtensionFilter{Search: "30"}, 50, 0)
		if total != 1 || list[0].Number != "301" {
			t.Fatalf("search: %+v", list)
		}
		nums, total, _ := ListNumbers(f.ctx, db, access.Scope{IDs: []int64{f.main}}, NumberFilter{}, 50, 0)
		if total != 1 || nums[0].Number != "201" {
			t.Fatalf("numbers of main: %+v", nums)
		}
	})
}

func TestAnAccountHasAtMostOneExtensionInItsDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ben := f.account("ben", f.main)
		x := Extension{Number: "201", DepartmentID: f.main, AccountID: &ben, Name: "Ben", Enabled: true}
		f.tx(func(tx *store.Tx) error { _, err := f.s.CreateExtension(f.ctx, tx, x); return err })
		x.Number = "202"
		wantProblem(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateExtension(f.ctx, tx, x); return err }), ErrAccountHasExtension)
		x.Number, x.DepartmentID = "301", f.sales
		wantProblem(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateExtension(f.ctx, tx, x); return err }), ErrAccountNotInDept)
		got, found, err := ExtensionOfAccount(f.ctx, db, ben)
		if err != nil || !found || got.Number != "201" || got.AccountID == nil || *got.AccountID != ben {
			t.Fatalf("extension of ben: %+v %v %v", got, found, err)
		}
	})
}

func TestPublicationAcknowledgesOnlyItsOwnGeneration(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		fixture := newFixture(t, db)
		extension := fixture.extension("201", fixture.main)
		var device int64
		fixture.tx(func(tx *store.Tx) error {
			var err error
			device, _, err = fixture.s.CreateDevice(fixture.ctx, tx, Device{ExtensionID: extension, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true})
			if err != nil {
				return err
			}
			_, err = fixture.s.RegeneratePassword(fixture.ctx, tx, device)
			return err
		})
		part := fixture.s.Part()
		changes := []pbx.LoginChange{{DeviceID: idText(device), Generation: 1, Phase: "retire"}}
		if err := part.advanceLogins(fixture.ctx, changes); err != nil {
			t.Fatal("could not finish retirement")
		}
		changes[0].Phase = "publish"
		if !part.publicationsCurrent(fixture.ctx, changes) {
			t.Fatal("current publication refused")
		}
		fixture.tx(func(tx *store.Tx) error {
			_, err := fixture.s.RegeneratePassword(fixture.ctx, tx, device)
			return err
		})
		if err := part.advanceLogins(fixture.ctx, []pbx.LoginChange{{DeviceID: idText(device), Generation: 2, Phase: "retire"}}); err != nil {
			t.Fatal("could not finish the next retirement")
		}
		if part.publicationsCurrent(fixture.ctx, changes) || part.advanceLogins(fixture.ctx, changes) == nil {
			t.Fatal("the first publication could confirm the second")
		}
		changes[0].Generation = 2
		if !part.publicationsCurrent(fixture.ctx, changes) || part.advanceLogins(fixture.ctx, changes) != nil {
			t.Fatal("the second publication did not complete")
		}
	})
}

func TestDevicePasswordsAreSealedAndShownOnRequest(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		x := f.extension("201", f.main)
		var id int64
		var password string
		f.tx(func(tx *store.Tx) error {
			var err error
			id, password, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true})
			return err
		})
		if len(password) != 40 {
			t.Fatalf("password %q is not 40 characters", password)
		}
		var stored string
		if err := db.QueryRow(f.ctx, `SELECT sip_password FROM devices WHERE id = ?`, id).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(stored, password) || !strings.HasPrefix(stored, "v1:") {
			t.Fatalf("the password is stored in plain: %q", stored)
		}
		d, err := GetDevice(f.ctx, db, id)
		if err != nil || d.Username != "dev-"+idText(id) || d.Transport != "udp" || d.DepartmentID != f.main {
			t.Fatalf("device %+v %v", d, err)
		}
		if got, err := f.s.RevealPassword(d); err != nil || got != password {
			t.Fatalf("reveal %q %v", got, err)
		}
		var next string
		f.tx(func(tx *store.Tx) error {
			var err error
			next, err = f.s.RegeneratePassword(f.ctx, tx, id)
			return err
		})
		d, _ = GetDevice(f.ctx, db, id)
		if got, _ := f.s.RevealPassword(d); next == password || got != next {
			t.Fatalf("regenerate kept the old password")
		}
		// Another server secret cannot open it.
		other, _ := New(db, "another-test-only-secret-value")
		if _, err := other.RevealPassword(d); err == nil {
			t.Fatal("another secret opened the password")
		}
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Phone", Kind: DeviceDeskPhone, Transport: "ws"})
			return err
		}), ErrTransportInvalid)
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Phone", Kind: "fax"})
			return err
		}), ErrDeviceKindInvalid)
		// Deleting the extension takes its devices.
		f.tx(func(tx *store.Tx) error { _, err := f.s.DeleteExtension(f.ctx, tx, x); return err })
		if _, err := GetDevice(f.ctx, db, id); !errors.Is(err, ErrDeviceNotFound) {
			t.Fatalf("device after its extension went: %v", err)
		}
	})
}

func (f *fixture) genericTrunk(name string) int64 {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		id, err = f.s.CreateTrunk(f.ctx, tx, Trunk{
			Name: name, TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true, Outbound: true,
			Settings: GenericSettings{Mode: "address", Host: "192.0.2.10", Port: 5060, CallerIDMode: "pai"},
		}, "")
		return err
	})
	return id
}

func TestTrunksDIDsAndRules(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.genericTrunk("Carrier A")
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateTrunk(f.ctx, tx, Trunk{Name: "carrier a", TemplateID: GenericTemplate, Transport: "udp",
				Settings: GenericSettings{Mode: "address", Host: "192.0.2.11"}}, "")
			return err
		}), ErrTrunkNameTaken)
		// A template trunk keeps its password sealed and its inputs.
		var plus int64
		f.tx(func(tx *store.Tx) error {
			var err error
			plus, err = f.s.CreateTrunk(f.ctx, tx, Trunk{Name: "Plusnet", TemplateID: "plusnet-ipfonie-extended", Enabled: true,
				Inbound: true, Outbound: true, MainNumber: "+493023125000",
				Inputs: TrunkInputs{Login: "3023125"}}, "test-only-trunk-password")
			return err
		})
		tr, err := GetTrunk(f.ctx, db, plus)
		if err != nil || !tr.HasPassword || tr.Inputs.Login != "3023125" {
			t.Fatalf("trunk %+v %v", tr, err)
		}
		if pw, err := f.s.TrunkPassword(tr); err != nil || pw != "test-only-trunk-password" {
			t.Fatalf("trunk password %q %v", pw, err)
		}
		// A template trunk without a required input is refused.
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateTrunk(f.ctx, tx, Trunk{Name: "Broken", TemplateID: "plusnet-ipfonie-extended"}, "")
			return err
		}), ErrTrunkInvalid)
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateTrunk(f.ctx, tx, Trunk{Name: "Nope", TemplateID: "no-such-template"}, "")
			return err
		}), ErrTemplateNotFound)

		x := f.extension("201", f.main)
		var did int64
		f.tx(func(tx *store.Tx) error {
			var err error
			did, err = f.s.CreateDID(f.ctx, tx, DID{Number: "+493023125000", TrunkID: a, DepartmentID: f.main,
				Destination: &Destination{Kind: KindExtension, ID: idText(x)}})
			return err
		})
		// By the digits of the number as people type them; the digits of a
		// name are no number
		for search, want := range map[string]int{"231 25": 1, "030 2312": 1, "+49 30": 1, "a2b3c": 0} {
			if _, n, err := ListDIDsBy(f.ctx, db, access.Scope{All: true}, DIDFilter{Search: search}, 50, 0); err != nil || n != want {
				t.Errorf("search for %q finds %d numbers, %v", search, n, err)
			}
		}
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateDID(f.ctx, tx, DID{Number: "+493023125000", TrunkID: plus, DepartmentID: f.main})
			return err
		}), ErrDIDTaken)
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateDID(f.ctx, tx, DID{Number: "030 23125001", TrunkID: plus, DepartmentID: f.main})
			return err
		}), ErrPhoneNumberInvalid)
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.CreateInboundRule(f.ctx, tx, InboundRule{DIDID: did, CallerPattern: "+49+", Destination: Destination{Kind: KindExtension, ID: idText(x)}})
			return err
		}), ErrPatternInvalid)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateInboundRule(f.ctx, tx, InboundRule{DIDID: did, CallerPattern: "+4930*", Destination: Destination{Kind: KindExtension, ID: idText(x)}})
			return err
		})
		rules, _, _ := ListInboundRules(f.ctx, db, access.Scope{IDs: []int64{f.main}}, did, 10, 0)
		if len(rules) != 1 || rules[0].DepartmentID != f.main {
			t.Fatalf("inbound rules %+v", rules)
		}
		// A trunk with DIDs cannot go.
		wantProblem(t, f.try(func(tx *store.Tx) error { return f.s.DeleteTrunk(f.ctx, tx, a) }), ErrTrunkInUse)

		// A department's outbound rule may use only the trunks the
		// department may use: not one assigned to another department.
		f.tx(func(tx *store.Tx) error {
			return f.s.SetTrunkDepartments(f.ctx, tx, a, []TrunkDepartment{{DepartmentID: f.main}})
		})
		rule := OutboundRule{DepartmentID: &f.sales, Name: "Sales out", TrunkIDs: []string{idText(a)}}
		wantProblem(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateOutboundRule(f.ctx, tx, rule); return err }), ErrTrunkNotAssigned)
		f.tx(func(tx *store.Tx) error {
			return f.s.SetTrunkDepartments(f.ctx, tx, a, []TrunkDepartment{{DepartmentID: f.sales, CallLimit: 2}})
		})
		f.tx(func(tx *store.Tx) error { _, err := f.s.CreateOutboundRule(f.ctx, tx, rule); return err })
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateOutboundRule(f.ctx, tx, OutboundRule{Name: "All", Position: 9, TrunkIDs: []string{idText(plus), idText(a)}})
			return err
		})
		mainRules, _, _ := ListOutboundRules(f.ctx, db, access.Scope{IDs: []int64{f.main}}, 10, 0)
		salesRules, _, _ := ListOutboundRules(f.ctx, db, access.Scope{IDs: []int64{f.sales}}, 10, 0)
		if len(mainRules) != 1 || mainRules[0].Name != "All" || len(salesRules) != 2 {
			t.Fatalf("main sees %v, sales sees %v", mainRules, salesRules)
		}
		// Sales sees its own trunk and Plusnet, which is assigned to no
		// department.
		trunks, _, _ := ListTrunks(f.ctx, db, access.Scope{IDs: []int64{f.sales}}, 10, 0)
		if len(trunks) != 2 || trunks[0].ID != a || trunks[0].Departments[0].CallLimit != 2 || trunks[1].ID != plus {
			t.Fatalf("sales trunks %+v", trunks)
		}
		// Deleting a DID and then the trunk takes the trunk out of the
		// rules.
		f.tx(func(tx *store.Tx) error { return f.s.DeleteDID(f.ctx, tx, did) })
		f.tx(func(tx *store.Tx) error { return f.s.DeleteTrunk(f.ctx, tx, a) })
		all, _, _ := ListOutboundRules(f.ctx, db, access.Scope{All: true}, 10, 0)
		for _, r := range all {
			for _, id := range r.TrunkIDs {
				if id == idText(a) {
					t.Fatalf("rule %s still names the deleted trunk", r.Name)
				}
			}
		}
	})
}

func TestRefusedRangesAndEmergencySettings(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if err := f.s.SeedRefusedRanges(f.ctx); err != nil {
			t.Fatal(err)
		}
		list, total, err := ListRefusedRanges(f.ctx, db, 50, 0)
		if err != nil || total < 4 {
			t.Fatalf("ranges %v %v", list, err)
		}
		// Removed ranges stay removed after the next start.
		f.tx(func(tx *store.Tx) error { return f.s.DeleteRefusedRange(f.ctx, tx, list[0].ID) })
		if err := f.s.SeedRefusedRanges(f.ctx); err != nil {
			t.Fatal(err)
		}
		if _, n, _ := ListRefusedRanges(f.ctx, db, 50, 0); n != total-1 {
			t.Fatalf("the seed came back: %d ranges", n)
		}
		// Another country's premium numbers are refused from the change on,
		// once: a range removed there stays removed, and the way back adds
		// nothing (#1858).
		has := func(prefix string) (id int64, found bool) {
			ranges, _, err := ListRefusedRanges(f.ctx, db, 200, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range ranges {
				if r.Prefix == prefix {
					return r.ID, true
				}
			}
			return 0, false
		}
		country := func(c string) {
			f.tx(func(tx *store.Tx) error { return f.s.SetServerEmergency(f.ctx, tx, c, "", "", "") })
		}
		satellite, found := has("+881")
		if !found {
			t.Fatal("a new server does not refuse +881")
		}
		f.tx(func(tx *store.Tx) error { return f.s.DeleteRefusedRange(f.ctx, tx, satellite) })
		country("GB")
		if _, found := has("+881"); found {
			t.Fatal("a range removed in Germany came back with another country that has it too")
		}
		id, found := has("+449")
		if !found {
			t.Fatal("a server moved to the United Kingdom does not refuse its 09 numbers")
		}
		f.tx(func(tx *store.Tx) error { return f.s.DeleteRefusedRange(f.ctx, tx, id) })
		country("DE")
		country("GB")
		if _, found := has("+449"); found {
			t.Fatal("a removed range came back with the country")
		}
		if _, found := has(list[0].Prefix); found {
			t.Fatal("a range removed in Germany came back")
		}
		country("DE")
		trunk := f.genericTrunk("Emergency")
		wantProblem(t, f.try(func(tx *store.Tx) error {
			return f.s.SetServerEmergency(f.ctx, tx, "DE", "30", idText(trunk), "")
		}), ErrPhoneNumberInvalid)
		wantProblem(t, f.try(func(tx *store.Tx) error {
			return f.s.SetServerEmergency(f.ctx, tx, "ZZ", "", "", "")
		}), ErrCountryUnknown)
		f.tx(func(tx *store.Tx) error {
			if err := f.s.SetServerEmergency(f.ctx, tx, "DE", "30", idText(trunk), "+493023125000"); err != nil {
				return err
			}
			return f.s.SetDepartmentEmergency(f.ctx, tx, DepartmentEmergency{DepartmentID: f.sales, CallerID: "+493023125300"})
		})
		e, err := GetEmergency(f.ctx, db)
		if err != nil || e.Country != "DE" || e.AreaCode != "30" || e.TrunkID != idText(trunk) || len(e.Departments) != 1 ||
			e.Departments[0].CallerID != "+493023125300" || strings.Join(e.Numbers, ",") != "110,112" {
			t.Fatalf("emergency %+v %v", e, err)
		}
		// The emergency trunk cannot go.
		wantProblem(t, f.try(func(tx *store.Tx) error { return f.s.DeleteTrunk(f.ctx, tx, trunk) }), ErrTrunkInUse)
	})
}

// One rule decides which department may use a trunk, and the lists, the
// reads, the checks and the engine all follow it (#241): a trunk assigned
// to no department is open to every department in single-company mode and
// to none in multi-company mode.
func TestTrunkAccessFollowsOneRule(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		open := f.genericTrunk("Unassigned")
		mainOnly := f.genericTrunk("Main only")
		f.tx(func(tx *store.Tx) error {
			return f.s.SetTrunkDepartments(f.ctx, tx, mainOnly, []TrunkDepartment{{DepartmentID: f.main}})
		})
		sales := access.Scope{IDs: []int64{f.sales}}
		check := func(multi bool, wantOpen bool) {
			t.Helper()
			f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, multi) })
			list, total, err := ListTrunks(f.ctx, db, sales, 10, 0)
			if err != nil {
				t.Fatal(err)
			}
			sees := total == 1 && len(list) == 1 && list[0].ID == open
			if wantOpen != sees || (!wantOpen && total != 0) {
				t.Errorf("multi %v: sales lists %+v (%d)", multi, list, total)
			}
			tr, _ := GetTrunk(f.ctx, db, open)
			if TrunkVisible(tr, sales, multi) != wantOpen {
				t.Errorf("multi %v: visible %v", multi, !wantOpen)
			}
			if err := TrunkUsableBy(f.ctx, db, open, f.sales); (err == nil) != wantOpen {
				t.Errorf("multi %v: usable %v", multi, err)
			}
			rule := OutboundRule{DepartmentID: &f.sales, Name: "Sales out", TrunkIDs: []string{idText(open)}}
			err = f.try(func(tx *store.Tx) error { _, err := f.s.CreateOutboundRule(f.ctx, tx, rule); return err })
			if (err == nil) != wantOpen {
				t.Errorf("multi %v: sales rule on the unassigned trunk: %v", multi, err)
			}
			// The engine takes the same view from the directory.
			r, err := f.s.Directory().Routing(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			if r.MultiCompany != multi || len(r.Trunks[idText(open)].Departments) != 0 {
				t.Errorf("multi %v: routing %v %+v", multi, r.MultiCompany, r.Trunks[idText(open)])
			}
			// The other department's trunk is never open to Sales.
			if err := TrunkUsableBy(f.ctx, db, mainOnly, f.sales); !errors.Is(err, ErrTrunkNotAssigned) {
				t.Errorf("multi %v: Main's trunk usable by Sales: %v", multi, err)
			}
			f.s.Changed()
		}
		check(false, true)
		// Multi-company mode needs separate number ranges for Main.
		f.tx(func(tx *store.Tx) error {
			d, _, _ := access.GetDepartment(f.ctx, tx, f.main)
			d.NumberRangeStart, d.NumberRangeEnd = "200", "299"
			return access.UpdateDepartment(f.ctx, tx, d)
		})
		check(true, false)
	})
}
