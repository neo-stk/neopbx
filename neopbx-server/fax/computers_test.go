package fax

import (
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A computer's printer: the computer gets the fax with its report, an answer
// that is lost brings the same job again and no second one, and while the
// computer is off the fax waits and says so.
func TestAFaxIsPrintedThroughAComputer(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		clara := f.account("clara", "clara@fernhill.example", f.main)
		report := func(jobs ...ComputerJob) []ComputerWork {
			t.Helper()
			work, err := f.s.ReportComputer(f.ctx, Computer{ID: "0123456789abcdef0123456789abcdef", Name: "Front desk", AccountID: clara,
				Printers: []ComputerPrinter{{Name: "HP_Office", Label: "HP Office", Model: "HP LaserJet"}}, Jobs: jobs}, func(*store.Tx, []string) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			return work
		}
		if work := report(); len(work) != 0 {
			t.Errorf("work without a fax: %v", work)
		}
		var id int64
		if err := db.QueryRow(f.ctx, `SELECT id FROM fax_printers WHERE computer_name = 'Front desk'`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		b := f.box
		b.PrinterID = &id
		f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, b, f.now) })
		if _, err := f.s.ReportComputer(f.ctx, Computer{ID: "0123456789abcdef0123456789abcdef", Name: "Other", AccountID: f.jana}, nil); !errors.Is(err, ErrComputerNotFound) {
			t.Errorf("another account reports the computer: %v", err)
		}
		x := f.arrives()
		f.step()
		f.want(x.ID, PrintWaiting, "", 0)

		first, second := report(), report()
		if len(first) != 1 || len(second) != 1 || first[0] != second[0] || first[0].Printer != "HP_Office" {
			t.Fatalf("the work: %v, then %v", first, second)
		}
		job, _ := parseID(first[0].ID)
		if _, err := f.s.ComputerDocument(f.ctx, "0123456789abcdef0123456789abcdef", f.jana, job); !errors.Is(err, ErrComputerNotFound) {
			t.Errorf("another account got the document: %v", err)
		}
		if pdf, err := f.s.ComputerDocument(f.ctx, "0123456789abcdef0123456789abcdef", clara, job); err != nil || len(pdf) == 0 {
			t.Errorf("the document: %d bytes, %v", len(pdf), err)
		}
		if work := report(ComputerJob{ID: first[0].ID, State: PrintPrinting, Reason: PrintNoPaper}); len(work) != 0 {
			t.Errorf("a job the computer has came again: %v", work)
		}
		f.want(x.ID, PrintPrinting, PrintNoPaper, 0)
		report(ComputerJob{ID: first[0].ID, State: PrintPrinted})
		f.want(x.ID, PrintPrinted, "", 0)
		if _, err := f.s.ComputerDocument(f.ctx, "0123456789abcdef0123456789abcdef", clara, job); !errors.Is(err, ErrComputerNotFound) {
			t.Errorf("the document of a printed job: %v", err)
		}

		y := f.arrives()
		f.later(10 * time.Minute)
		f.want(y.ID, PrintWaiting, PrintComputerOff, 0)
		if work := report(); len(work) != 1 {
			t.Errorf("back again: %v", work)
		}
		if p, err := GetPrinter(f.ctx, db, id); err != nil || p.Problem != "" {
			t.Errorf("the printer still says %q, %v", p.Problem, err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := RemoveComputer(f.ctx, tx, "0123456789abcdef0123456789abcdef", clara, f.now)
			return err
		})
		f.want(y.ID, PrintUnsure, "", 0)
	})
}

func TestAComputersReportIsChecked(t *testing.T) {
	good := Computer{ID: "0123456789abcdef0123456789abcdef", Name: "Desk", Printers: []ComputerPrinter{{Name: "a", Label: "A"}}}
	if !good.check() {
		t.Error("a good report is refused")
	}
	for name, change := range map[string]func(c *Computer){
		"another id": func(c *Computer) { c.ID = "../x" }, "two of a name": func(c *Computer) { c.Printers = append(c.Printers, c.Printers[0]) },
		"its own words":         func(c *Computer) { c.Jobs = []ComputerJob{{ID: "1", State: PrintPrinting, Reason: "<b>hi</b>"}} },
		"a state of the server": func(c *Computer) { c.Jobs = []ComputerJob{{ID: "1", State: PrintWaiting}} },
	} {
		c := good
		if change(&c); c.check() {
			t.Errorf("%s is taken", name)
		}
	}
}
