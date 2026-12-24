package fax

import (
	"bytes"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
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
		job := first[0].ID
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
		"a number alone": func(c *Computer) { c.Jobs = []ComputerJob{{ID: "1", State: PrintPrinted}} },
		"its own words": func(c *Computer) {
			c.Jobs = []ComputerJob{{ID: "1-0123456789ab", State: PrintPrinting, Reason: "<b>hi</b>"}}
		},
		"a state of the server": func(c *Computer) { c.Jobs = []ComputerJob{{ID: "1-0123456789ab", State: PrintWaiting}} },
	} {
		c := good
		if change(&c); c.check() {
			t.Errorf("%s is taken", name)
		}
	}
}

const frontDesk = "0123456789abcdef0123456789abcdef"

// offer is a report of a computer with one printer.
func (f *printing) offer(account int64, departments []int64, jobs ...ComputerJob) []ComputerWork {
	f.t.Helper()
	work, err := f.s.ReportComputer(f.ctx, Computer{ID: frontDesk, Name: "Front desk", AccountID: account, Departments: departments,
		Printers: []ComputerPrinter{{Name: "HP_Office", Label: "HP Office"}}, Jobs: jobs}, func(*store.Tx, []string) error { return nil })
	if err != nil {
		f.t.Fatal(err)
	}
	return work
}

// throughComputer makes the box print on a computer of clara.
func (f *printing) throughComputer(departments []int64) (clara int64) {
	f.t.Helper()
	clara = f.account("clara", "clara@fernhill.example", f.main)
	f.offer(clara, departments)
	b := f.box
	b.PrinterID = new(int64)
	if err := f.db.QueryRow(f.ctx, `SELECT id FROM fax_printers WHERE computer_id = ?`, frontDesk).Scan(b.PrinterID); err != nil {
		f.t.Fatal(err)
	}
	f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, b, f.now) })
	return clara
}

// Whoever goes to another company, or administers the server no more, gets no
// further fax of the boxes that printed on their computer.
func TestAComputerWhosePersonMayServeTheBoxNoMore(t *testing.T) {
	for name, administrator := range map[string]bool{"another company": false, "no administrator any more": true} {
		t.Run(name, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				f := newPrinting(t, db)
				before := []int64{f.main}
				if administrator {
					before = nil
				}
				other := []int64{0}
				f.tx(func(tx *store.Tx) error {
					var err error
					other[0], err = tx.Insert(f.ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('Birch & Co', ?, ?)`, store.TimeValue(f.now), store.TimeValue(f.now))
					return errors.Join(err, access.SetMultiCompany(f.ctx, tx, true))
				})
				clara := f.throughComputer(before)
				f.arrives()
				if work := f.offer(clara, before); len(work) != 1 {
					t.Fatalf("the box's fax: %v", work)
				}
				waits := f.arrives()
				if work := f.offer(clara, other); len(work) != 0 {
					t.Errorf("still got %v", work)
				}
				f.want(waits.ID, PrintFailed, PrintBoxChanged, 0)
				if b, err := GetBox(f.ctx, db, f.box.ID); err != nil || b.PrinterID != nil {
					t.Errorf("the box still prints there: %v %v", b.PrinterID, err)
				}
			})
		})
	}
}

// The number of a print comes again after a restored backup; what the computer
// printed under it before is not this fax.
func TestAReportAboutAnotherPrintWithTheSameNumber(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	clara := f.throughComputer(nil)
	x := f.arrives()
	work := f.offer(clara, nil)
	id, token, ok := parseJob(work[0].ID)
	if !ok || token == "ba9876543210" {
		t.Fatal(work[0].ID)
	}
	if again := f.offer(clara, nil, ComputerJob{ID: idText(id) + "-ba9876543210", State: PrintPrinted}); len(again) != 1 {
		t.Errorf("the fax is not handed out: %v", again)
	}
	f.want(x.ID, PrintSending, "", 0)
}

// A document of another writer, as of a fax taken back from a copy, reaches the
// computer as one it reads.
func TestAComputerReadsEveryDocument(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.s.o.Rasterizer = fakePDF{}
	clara := f.throughComputer(nil)
	x := f.arrives()
	if err := os.WriteFile(f.s.document(x.file), []byte("%PDF-1.4 %pages=1"), 0o640); err != nil {
		t.Fatal(err)
	}
	pdf, err := f.s.ComputerDocument(f.ctx, frontDesk, clara, f.offer(clara, nil)[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if pages, err := document.OpenPDF(bytes.NewReader(pdf), int64(len(pdf)), document.ReceiveLimits); err != nil || pages.Len() != 1 {
		t.Errorf("the computer reads %v, %v", pages, err)
	}
}
