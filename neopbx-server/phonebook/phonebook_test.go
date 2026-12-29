package phonebook

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

func plan(t *testing.T) *numbering.Plan {
	t.Helper()
	p, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckTurnsNumbersIntoE164AndRefusesWhatIsNoEntry(t *testing.T) {
	p := plan(t)
	e, err := Check(Input{FirstName: " Ada ", LastName: "Lang", Numbers: []Number{
		{Kind: "mobile", Number: "030 23125501"}, {Kind: "work", Number: "23125000"}, {Kind: "fax", Number: ""},
	}}, p, "30")
	if err != nil {
		t.Fatal(err)
	}
	if e.FirstName != "Ada" || e.DisplayName != "Ada Lang" {
		t.Errorf("names %q %q", e.FirstName, e.DisplayName)
	}
	// Numbers come in the order of Kinds; the local one got the area code.
	if len(e.Numbers) != 2 || e.Numbers[0] != (Number{"work", "+493023125000"}) || e.Numbers[1] != (Number{"mobile", "+493023125501"}) {
		t.Errorf("numbers %v", e.Numbers)
	}
	for name, c := range map[string]struct {
		in   Input
		want error
	}{
		"no name":         {Input{Numbers: []Number{{"work", "+493023125000"}}}, ErrNameMissing},
		"no number":       {Input{Company: "Fernhill IT"}, ErrNumbersMissing},
		"not a number":    {Input{Company: "Fernhill IT", Numbers: []Number{{"work", "hello"}}}, ErrNumberInvalid},
		"kind twice":      {Input{Company: "Fernhill IT", Numbers: []Number{{"work", "+493023125000"}, {"work", "+493023125001"}}}, ErrNumberKind},
		"unknown kind":    {Input{Company: "Fernhill IT", Numbers: []Number{{"car", "+493023125000"}}}, ErrNumberKind},
		"bad mail":        {Input{Company: "Fernhill IT", Email: "Ada <ada@fernhill.example>", Numbers: []Number{{"work", "+493023125000"}}}, ErrEmailInvalid},
		"name too long":   {Input{FirstName: strings.Repeat("a", 81), Numbers: []Number{{"work", "+493023125000"}}}, ErrTextTooLong},
		"control in name": {Input{FirstName: "Ada\nLang", Numbers: []Number{{"work", "+493023125000"}}}, ErrTextTooLong},
	} {
		if _, err := Check(c.in, p, "30"); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestCSVReadsOwnAnd3CXHeadersWithEitherSeparator(t *testing.T) {
	own := "first_name,last_name,company,email,work,mobile,home,fax,other\nAda,Lang,,ada@fernhill.example,+493023125010,,,,\n,,Fernhill IT,,030 23125000,,,030 23125099,\n"
	rows, err := ParseCSV([]byte(own))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Line != 2 || rows[1].Line != 3 || rows[0].Input.Email != "ada@fernhill.example" || rows[1].Input.Company != "Fernhill IT" {
		t.Fatalf("rows %+v", rows)
	}
	if len(rows[1].Input.Numbers) != 2 || rows[1].Input.Numbers[1].Kind != "fax" {
		t.Errorf("numbers of the company %v", rows[1].Input.Numbers)
	}
	tcx := "FirstName;LastName;Company;Mobile;Mobile2;Home;Business;Email;Pager\nBen;Kohl;;030 23125502;030 23125503;;;;\n"
	rows, err = ParseCSV([]byte(tcx))
	if err != nil {
		t.Fatal(err)
	}
	// The second mobile becomes other.
	if len(rows) != 1 || len(rows[0].Input.Numbers) != 2 || rows[0].Input.Numbers[1] != (Number{"other", "030 23125503"}) {
		t.Fatalf("3CX rows %+v", rows)
	}
	if _, err := ParseCSV([]byte("colour,size\nred,big\n")); !errors.Is(err, ErrImportInvalid) {
		t.Errorf("a file without a known column: %v", err)
	}
	many := "first_name,work\n" + strings.Repeat("A,+493023125000\n", MaxImportEntries+1)
	if _, err := ParseCSV([]byte(many)); !errors.Is(err, ErrImportTooMany) {
		t.Errorf("more than %d rows: %v", MaxImportEntries, err)
	}
}

func TestVCardReadsFoldedCardsOfEveryVersion(t *testing.T) {
	cards := strings.Join([]string{
		"BEGIN:VCARD", "VERSION:3.0", "N:Lang;Ada;;;", "FN:Ada Lang", "ORG:Fernhill IT;Support",
		"EMAIL;TYPE=INTERNET:ada@fernhill.example", "TEL;TYPE=CELL,VOICE:+49 30 2312", " 5501",
		"TEL;TYPE=WORK,FAX:030 23125099", "END:VCARD",
		"BEGIN:VCARD", "VERSION:2.1", "FN:Ben Kohl", "TEL;HOME:030 23125002", "END:VCARD",
		"BEGIN:VCARD", "VERSION:4.0", "FN:Cleo Brandt", `item1.TEL;VALUE=uri;TYPE="work,voice":tel:+49-30-23125003;ext=12`, "END:VCARD",
	}, "\r\n")
	rows, err := ParseVCard([]byte(cards))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("%d cards", len(rows))
	}
	a := rows[0].Input
	if a.FirstName != "Ada" || a.LastName != "Lang" || a.Company != "Fernhill IT" || a.Email != "ada@fernhill.example" {
		t.Errorf("Ada %+v", a)
	}
	if len(a.Numbers) != 2 || a.Numbers[0] != (Number{"mobile", "+49 30 23125501"}) || a.Numbers[1].Kind != "fax" {
		t.Errorf("Ada's numbers %v", a.Numbers)
	}
	if b := rows[1].Input; b.FirstName != "Ben" || b.LastName != "Kohl" || b.Numbers[0].Kind != "home" || rows[1].Line != 11 {
		t.Errorf("Ben %+v at line %d", b, rows[1].Line)
	}
	if c := rows[2].Input; c.Numbers[0] != (Number{"work", "+49-30-23125003"}) {
		t.Errorf("Cleo %+v", c)
	}
	if _, err := ParseVCard([]byte("hello")); !errors.Is(err, ErrImportInvalid) {
		t.Errorf("no card: %v", err)
	}
}

// A file of the largest size an import takes, folded into one long line,
// is read in linear time: joining the folds one string at a time took
// minutes of CPU for one upload.
func TestVCardUnfoldsAFileOfTinyFoldsQuickly(t *testing.T) {
	var b strings.Builder
	b.WriteString("BEGIN:VCARD\r\nFN:Ada Lang\r\nTEL:030 23125001\r\nNOTE:x")
	for b.Len() < MaxImportBytes-64 {
		b.WriteString("\r\n x")
	}
	b.WriteString("\r\nEND:VCARD\r\n")
	start := time.Now()
	rows, err := ParseVCard([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Input.LastName != "Lang" {
		t.Fatalf("rows %+v", rows)
	}
	// Linear takes a few seconds under -race on a busy runner; joining one fold at a time takes minutes
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("reading a folded file of %d bytes took %v", b.Len(), d)
	}
}

func TestExportsReadBackAsTheSameEntries(t *testing.T) {
	p := plan(t)
	in := []Entry{
		{FirstName: "Ada", LastName: "Lang, Jr.", Company: "=Fernhill; IT", Email: "ada@fernhill.example", Numbers: []Number{{"work", "+493023125010"}, {"mobile", "+493023125501"}}},
		{Company: "Fernhill IT", Numbers: []Number{{"fax", "+493023125099"}}},
	}
	csvData, err := WriteCSV(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(csvData), ",=Fernhill") {
		t.Errorf("a formula cell went out as it is: %s", csvData)
	}
	for format, data := range map[string][]byte{FormatCSV: csvData, FormatVCard: WriteVCard(in)} {
		if DetectFormat(data) != format {
			t.Errorf("%s detected as %s", format, DetectFormat(data))
		}
		var rows []Row
		if format == FormatCSV {
			rows, err = ParseCSV(data)
		} else {
			rows, err = ParseVCard(data)
		}
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if len(rows) != 2 {
			t.Fatalf("%s: %d rows", format, len(rows))
		}
		for i, row := range rows {
			got, err := Check(row.Input, p, "")
			if err != nil {
				t.Fatalf("%s row %d: %v", format, i, err)
			}
			want := in[i]
			if got.FirstName != want.FirstName || got.LastName != want.LastName || got.Company != want.Company || got.Email != want.Email ||
				len(got.Numbers) != len(want.Numbers) || got.Numbers[0] != want.Numbers[0] {
				t.Errorf("%s row %d: %+v, want %+v", format, i, got, want)
			}
		}
	}
}

// book is a phone system with two departments and three people: Ada and
// Ben in the default department, Mira in Support.
type book struct {
	t                 *testing.T
	ctx               context.Context
	db                *store.DB
	main, support     int64
	ada, ben, mira    int64
	adaV, benV, miraV Viewer
}

func newBook(t *testing.T, db *store.DB) *book {
	t.Helper()
	b := &book{t: t, ctx: context.Background(), db: db}
	var err error
	if b.main, err = access.DefaultDepartment(b.ctx, db); err != nil {
		t.Fatal(err)
	}
	b.tx(func(tx *store.Tx) error {
		b.support, err = access.CreateDepartment(b.ctx, tx, access.Department{Name: "Support"})
		return err
	})
	b.ada = b.account("ada", b.main, "manager")
	b.ben = b.account("ben", b.main, "user")
	b.mira = b.account("mira", b.support, "user")
	b.adaV, b.benV, b.miraV = b.viewer(b.ada), b.viewer(b.ben), b.viewer(b.mira)
	return b
}

func (b *book) tx(fn func(tx *store.Tx) error) {
	b.t.Helper()
	if err := b.db.InTx(b.ctx, fn); err != nil {
		b.t.Fatal(err)
	}
}

func (b *book) account(name string, dept int64, role string) int64 {
	b.t.Helper()
	var id int64
	b.tx(func(tx *store.Tx) error {
		now := store.TimeValue(time.Now())
		var err error
		if id, err = tx.Insert(b.ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES (?, ?, ?)`, name, now, now); err != nil {
			return err
		}
		_, err = tx.Exec(b.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, ?, ?)`, id, dept, role, now)
		return err
	})
	return id
}

func (b *book) viewer(account int64) Viewer {
	b.t.Helper()
	g, err := access.Load(b.ctx, b.db, account)
	if err != nil {
		b.t.Fatal(err)
	}
	v, err := ViewerOf(b.ctx, b.db, account, g)
	if err != nil {
		b.t.Fatal(err)
	}
	return v
}

func (b *book) add(v Viewer, scope string, dept int64, in Input) (int64, error) {
	b.t.Helper()
	e, err := Check(in, plan(b.t), "30")
	if err != nil {
		b.t.Fatal(err)
	}
	var id int64
	err = b.db.InTx(b.ctx, func(tx *store.Tx) error {
		o, err := Place(b.ctx, tx, v, scope, dept)
		if err != nil {
			return err
		}
		id, err = Create(b.ctx, tx, o, e, time.Now())
		return err
	})
	return id, err
}

func names(es []Entry) string {
	var out []string
	for _, e := range es {
		out = append(out, e.DisplayName)
	}
	return strings.Join(out, ",")
}

func TestBooksShowPersonalEntriesOnlyToTheirOwnerAndCompanyEntriesByDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		b := newBook(t, db)
		if _, err := b.add(b.benV, ScopePersonal, 0, Input{FirstName: "Bens", LastName: "Dentist", Numbers: []Number{{"work", "030 23125100"}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := b.add(b.adaV, ScopeCompany, 0, Input{Company: "Fernhill Supplies", Numbers: []Number{{"work", "030 23125200"}}}); err != nil {
			t.Fatal(err)
		}
		// Ben is a user: he may not write the company book.
		if _, err := b.add(b.benV, ScopeCompany, 0, Input{Company: "X", Numbers: []Number{{"work", "030 23125300"}}}); !IsForbidden(err) {
			t.Errorf("Ben writes the company book: %v", err)
		}
		list := func(v Viewer, scope, search string) string {
			es, total, err := List(b.ctx, db, v, Filter{Scope: scope, Search: search}, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			if total != len(es) {
				t.Errorf("total %d for %d entries", total, len(es))
			}
			return names(es)
		}
		if got := list(b.benV, "", ""); got != "Bens Dentist,Fernhill Supplies" {
			t.Errorf("Ben sees %q", got)
		}
		if got := list(b.adaV, "", ""); got != "Fernhill Supplies" {
			t.Errorf("Ada sees %q (Ben's own entry must stay his)", got)
		}
		// Mira's department is another one, and the default department is
		// not published.
		if got := list(b.miraV, ScopeCompany, ""); got != "" {
			t.Errorf("Mira sees %q", got)
		}
		b.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(b.ctx, `UPDATE departments SET published = 1 WHERE id = ?`, b.main)
			return err
		})
		if got := list(b.viewer(b.mira), ScopeCompany, ""); got != "Fernhill Supplies" {
			t.Errorf("Mira sees %q once the department is published", got)
		}
		// Search by name, by digits as people type them, and by nothing.
		if got := list(b.benV, "", "dent"); got != "Bens Dentist" {
			t.Errorf("search by name: %q", got)
		}
		if _, err := b.add(b.adaV, ScopeCompany, 0, Input{LastName: "Özil", Numbers: []Number{{"work", "030 23125400"}}}); err != nil {
			t.Fatal(err)
		}
		for _, search := range []string{"Özil", "özil", "ÖZIL"} {
			if got := list(b.benV, "", search); got != "Özil" {
				t.Errorf("search for %s: %q", search, got)
			}
		}
		if got := list(b.benV, "", "030 231252"); got != "Fernhill Supplies" {
			t.Errorf("search by digits: %q", got)
		}
		// The digits of a name are no number: 23 is in both numbers.
		if got := list(b.benV, "", "a2b3c"); got != "" {
			t.Errorf("search by a name with digits: %q", got)
		}
		if got := list(b.benV, "", "nobody"); got != "" {
			t.Errorf("search for nothing: %q", got)
		}
		if _, _, err := List(b.ctx, db, b.benV, Filter{Scope: "secret"}, 50, 0); !errors.Is(err, ErrScopeInvalid) {
			t.Errorf("a made-up scope: %v", err)
		}
	})
}

func TestLookupPrefersThePersonalBookAndRefusesDuplicates(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		b := newBook(t, db)
		company, err := b.add(b.adaV, ScopeCompany, 0, Input{Company: "Fernhill Supplies", Numbers: []Number{{"work", "030 23125200"}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.add(b.adaV, ScopeCompany, 0, Input{Company: "Copy", Numbers: []Number{{"mobile", "+493023125200"}}}); !errors.Is(err, ErrDuplicate) {
			t.Errorf("a second entry with the same number in the same book: %v", err)
		}
		m, ok, err := Lookup(b.ctx, db, b.benV, "+493023125200")
		if err != nil || !ok || m.Entry.ID != company || m.Kind != "work" {
			t.Fatalf("Ben's lookup: %+v %v %v", m, ok, err)
		}
		// The same number in Ben's own book wins for Ben, and only for him.
		own, err := b.add(b.benV, ScopePersonal, 0, Input{FirstName: "Lena", LastName: "Supplies", Numbers: []Number{{"mobile", "+493023125200"}}})
		if err != nil {
			t.Fatal(err)
		}
		if m, _, _ := Lookup(b.ctx, db, b.benV, "+493023125200"); m.Entry.ID != own || m.Kind != "mobile" {
			t.Errorf("Ben's own entry should win: %+v", m)
		}
		if m, _, _ := Lookup(b.ctx, db, b.adaV, "+493023125200"); m.Entry.ID != company {
			t.Errorf("Ada should get the company entry: %+v", m)
		}
		if _, ok, _ := Lookup(b.ctx, db, b.miraV, "+493023125200"); ok {
			t.Error("Mira looked up an entry of a department she does not see")
		}
		if _, err := Get(b.ctx, db, b.adaV, own); !errors.Is(err, ErrNotFound) {
			t.Errorf("Ada reads Ben's own entry: %v", err)
		}
	})
}

// The last digits name a caller only when the setting is on, after every
// whole number, and never when two different numbers end in them (#401).
func TestLookupByTheLastDigits(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		b := newBook(t, db)
		company := func(name, number string) int64 {
			id, err := b.add(b.adaV, ScopeCompany, 0, Input{Company: name, Numbers: []Number{{"work", number}}})
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		supplies := company("Fernhill Supplies", "+12025550123")
		look := func(v Viewer, number string) int64 {
			t.Helper()
			m, ok, err := Lookup(b.ctx, db, v, number)
			if err != nil {
				t.Fatal(err)
			}
			d, dok, err := CompanyLookup(b.ctx, db, b.main, number)
			if err != nil {
				t.Fatal(err)
			}
			if v.AccountID == b.ada && (dok != ok || d.Entry.ID != m.Entry.ID) {
				t.Errorf("%s: a call's name is entry %d, the lookup's %d", number, d.Entry.ID, m.Entry.ID)
			}
			return m.Entry.ID
		}
		const abroad = "+13035550123"
		if got := look(b.adaV, abroad); got != 0 {
			t.Errorf("the whole number only, yet %s names entry %d", abroad, got)
		}
		b.tx(func(tx *store.Tx) error {
			return WriteSettings(b.ctx, tx, Settings{MatchDigits: 7, Sort: SortLastName}, time.Now())
		})
		if got := look(b.adaV, abroad); got != supplies {
			t.Errorf("the last 7 digits name entry %d, want %d", got, supplies)
		}
		if got := look(b.miraV, abroad); got != 0 {
			t.Errorf("Mira sees entry %d of a department that is not hers", got)
		}
		if got := look(b.adaV, "+13035550124"); got != 0 {
			t.Errorf("another number names entry %d", got)
		}
		exact := company("Fernhill Denver", abroad)
		if got := look(b.adaV, abroad); got != exact {
			t.Errorf("the whole number names entry %d, want %d", got, exact)
		}
		if got := look(b.adaV, "+14155550123"); got != 0 {
			t.Errorf("two numbers end in the same digits, yet entry %d is named", got)
		}
	})
}

func TestTheListFollowsTheChosenOrder(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		b := newBook(t, db)
		for _, in := range []Input{
			{FirstName: "Ada", LastName: "Zorn", Company: "Mill", Numbers: []Number{{"work", "030 23125201"}}},
			{FirstName: "Zoe", LastName: "Adler", Company: "Tannery", Numbers: []Number{{"work", "030 23125202"}}},
			{Company: "Kiosk", Numbers: []Number{{"work", "030 23125203"}}},
		} {
			if _, err := b.add(b.adaV, ScopeCompany, 0, in); err != nil {
				t.Fatal(err)
			}
		}
		for sort, want := range map[string]string{
			SortLastName:  "Zoe Adler,Kiosk,Ada Zorn",
			SortFirstName: "Ada Zorn,Kiosk,Zoe Adler",
			SortCompany:   "Kiosk,Ada Zorn,Zoe Adler",
		} {
			b.tx(func(tx *store.Tx) error { return WriteSettings(b.ctx, tx, Settings{Sort: sort}, time.Now()) })
			es, _, err := List(b.ctx, db, b.adaV, Filter{}, 50, 0)
			if err != nil || names(es) != want {
				t.Errorf("%s: %q %v, want %q", sort, names(es), err, want)
			}
		}
		if es, n, err := List(b.ctx, db, b.adaV, Filter{DepartmentID: b.support}, 50, 0); err != nil || n != 0 || len(es) != 0 {
			t.Errorf("the entries of another department: %v %d %v", names(es), n, err)
		}
	})
}

// Phones write names with umlauts quoted-printable in vCard 2.1, over
// several lines when they are long.
func TestVCardReadsQuotedPrintable(t *testing.T) {
	cards := strings.Join([]string{
		"BEGIN:VCARD", "VERSION:2.1", "N;CHARSET=UTF-8;ENCODING=QUOTED-PRINTABLE:=C3=96zt=", "=C3=BCrk;Ali;;;", "FN:x",
		"ORG;QUOTED-PRINTABLE;CHARSET=ISO-8859-1:B=E4ckerei=", " Nord;Ofen", "TEL;CELL:030 23125002", "END:VCARD",
		"BEGIN:VCARD", "VERSION:3.0", "FN:Ben =C3=96zt", "TEL:030 23125003", "END:VCARD",
	}, "\r\n")
	rows, err := ParseVCard([]byte(cards))
	if err != nil || len(rows) != 2 {
		t.Fatalf("%d cards, %v", len(rows), err)
	}
	if a := rows[0].Input; a.LastName != "Öztürk" || a.FirstName != "Ali" || a.Company != "Bäckerei Nord" || len(a.Numbers) != 1 {
		t.Errorf("Ali %+v", a)
	}
	if b := rows[1]; b.Input.LastName != "=C3=96zt" || b.Line != 10 {
		t.Errorf("a card that is not quoted-printable: %+v", b)
	}
}

// A book may hold more entries than a statement takes values (32766 on
// SQLite, 65535 on PostgreSQL).
func TestTheNumbersOfALargeBookAreRead(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		b := newBook(t, db)
		id, err := b.add(b.adaV, ScopePersonal, 0, Input{FirstName: "Kai", Numbers: []Number{{"work", "030 23125004"}}})
		if err != nil {
			t.Fatal(err)
		}
		entries := make([]Entry, 70000)
		for i := range entries {
			entries[i].ID = id + int64(len(entries)-1-i)
		}
		if err := loadNumbers(b.ctx, db, entries); err != nil {
			t.Fatal(err)
		}
		if n := entries[len(entries)-1].Numbers; len(n) != 1 || n[0].Number != "+493023125004" {
			t.Errorf("the last entry's numbers: %v", n)
		}
	})
}
