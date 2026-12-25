package fax

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp/ipptest"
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
			return work.Jobs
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
		x := f.arrives()
		f.step()
		f.want(x.ID, PrintWaiting, "", 0)

		first, second := report(), report()
		if len(first) != 1 || len(second) != 1 || first[0] != second[0] || first[0].Printer != "HP_Office" {
			t.Fatalf("the work: %v, then %v", first, second)
		}
		job := first[0].ID
		if _, err := f.s.ComputerDocument(f.ctx, Computer{ID: frontDesk, AccountID: f.jana}, job); !errors.Is(err, ErrComputerNotFound) {
			t.Errorf("another account got the document: %v", err)
		}
		if pdf, err := f.s.ComputerDocument(f.ctx, Computer{ID: frontDesk, AccountID: clara}, job); err != nil || len(pdf) == 0 {
			t.Errorf("the document: %d bytes, %v", len(pdf), err)
		}
		if work := report(ComputerJob{ID: first[0].ID, State: PrintPrinting, Reason: PrintNoPaper}); len(work) != 0 {
			t.Errorf("a job the computer has came again: %v", work)
		}
		f.want(x.ID, PrintPrinting, PrintNoPaper, 0)
		report(ComputerJob{ID: first[0].ID, State: PrintPrinted})
		f.want(x.ID, PrintPrinted, "", 0)
		if _, err := f.s.ComputerDocument(f.ctx, Computer{ID: frontDesk, AccountID: clara}, job); !errors.Is(err, ErrComputerNotFound) {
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
	return work.Jobs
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
	id, random, ok := parseJob(work[0].ID)
	if !ok || random == "ba9876543210" {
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
	pdf, err := f.s.ComputerDocument(f.ctx, Computer{ID: frontDesk, AccountID: clara}, f.offer(clara, nil)[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if pages, err := document.OpenPDF(bytes.NewReader(pdf), int64(len(pdf)), document.ReceiveLimits); err != nil || pages.Len() != 1 {
		t.Errorf("the computer reads %v, %v", pages, err)
	}
}

// report is a report of the computer with what its list holds.
func (f *printing) report(account int64, held []string, jobs ...ComputerJob) ComputerAnswer {
	f.t.Helper()
	got, err := f.s.ReportComputer(f.ctx, Computer{ID: frontDesk, Name: "Front desk", AccountID: account, Held: held,
		Printers: []ComputerPrinter{{Name: "HP_Office", Label: "HP Office"}}, Jobs: jobs}, func(*store.Tx, []string) error { return nil })
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func (f *printing) computerPrinter() int64 {
	f.t.Helper()
	var id int64
	if err := f.db.QueryRow(f.ctx, `SELECT id FROM fax_printers WHERE computer_id = ?`, frontDesk).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// A fax deleted while the computer has it is taken back there, also when the
// app started anew and only its list knows the job.
func TestAComputerDropsADeletedFax(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		clara := f.throughComputer(nil)
		x := f.arrives()
		id := f.report(clara, nil).Jobs[0].ID
		if got := f.report(clara, []string{id}, ComputerJob{ID: id, State: PrintPrinting}); len(got.Drop) != 0 || len(got.Jobs) != 0 {
			t.Errorf("while it prints: %+v", got)
		}
		if got := f.report(clara, []string{id}); len(got.Drop) != 0 || len(got.Jobs) != 1 {
			t.Errorf("an app started anew follows it: %+v", got)
		}
		f.tx(func(tx *store.Tx) error { _, err := tx.Exec(f.ctx, `DELETE FROM faxes WHERE id = ?`, x.ID); return err })
		if got := f.report(clara, []string{id}, ComputerJob{ID: id, State: PrintPrinting}); len(got.Drop) != 1 || got.Drop[0] != id || len(got.Jobs) != 0 {
			t.Errorf("deleted: %+v", got)
		}
		f.step()
		if got := f.report(clara, []string{id}); len(got.Drop) != 1 || got.Drop[0] != id {
			t.Errorf("deleted, by its list alone: %+v", got)
		}
	})
}

// deleteAccount deletes an account with what its computers offered.
func (f *printing) deleteAccount(id int64) {
	f.t.Helper()
	f.tx(func(tx *store.Tx) error {
		if err := leaveComputers(f.ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.Exec(f.ctx, `DELETE FROM accounts WHERE id = ?`, id)
		return err
	})
}

// The printer of a deleted account stays with its box as one whose computer is
// off. Nobody takes it over: who signs in there next, of the same company or
// another, offers a printer of their own and gets a fax only once somebody
// chose that one.
func TestADeletedAccountsPrinterIsNobodysNext(t *testing.T) {
	for name, tc := range map[string]struct {
		multi, other, administrator bool
	}{
		"one company":                      {false, false, false},
		"several, the same one":            {true, false, false},
		"several, another one":             {true, true, false},
		"several, an administrator":        {true, false, true},
		"one company, another department":  {false, true, false},
		"one company, a new administrator": {false, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				f := newPrinting(t, db)
				f.setMulti(tc.multi)
				departments := func(id int64) []int64 {
					if !tc.multi || tc.administrator {
						return nil
					}
					return []int64{id}
				}
				clara := f.throughComputer(departments(f.main))
				left := f.computerPrinter()
				x := f.arrives()
				f.deleteAccount(clara)
				f.want(x.ID, PrintWaiting, PrintComputerOff, 0)
				next := f.main
				if tc.other {
					next = f.sales
				}
				tom := f.account("tom", "tom@fernhill.example", next)
				if got := f.offer(tom, departments(next)); len(got) != 0 {
					t.Fatalf("the next person gets %v", got)
				}
				b, err := GetBox(f.ctx, db, f.box.ID)
				if err != nil || b.PrinterID == nil || *b.PrinterID != left {
					t.Fatalf("the box prints on %v, %v", b.PrinterID, err)
				}
				if n := f.audits("fax_printer.computer_left"); n != 1 {
					t.Errorf("%d audit entries", n)
				}
				if all, err := PrintersLeft(f.ctx, db); err != nil || len(all) != 1 || all[0].ID != left {
					t.Errorf("Home names %+v, %v", all, err)
				}
				if got, err := BoxOn(f.ctx, db, left); err != nil || got != b.ID {
					t.Errorf("Home leads to box %d, %v", got, err)
				}
				var own int64
				if err := db.QueryRow(f.ctx, `SELECT id FROM fax_printers WHERE computer_id = ? AND account_id = ?`, frontDesk, tom).Scan(&own); err != nil || own == left {
					t.Fatalf("the next person's printer is %d, %v", own, err)
				}
				// Chosen for the box: only where it may serve it
				b.PrinterID = &own
				err = db.InTx(f.ctx, func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, b, f.now) })
				if tc.multi && tc.other {
					if !errors.Is(err, ErrPrinterOther) {
						t.Errorf("another company's printer: %v", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if got := f.offer(tom, departments(next)); len(got) != 1 {
					t.Errorf("chosen for the box: %v", got)
				}
				f.step()
				if n := f.count(`SELECT COUNT(*) FROM fax_printers WHERE id = ?`, left); n != 0 {
					t.Error("the old printer stays without a box")
				}
			})
		})
	}
}

// Two accounts at one computer see nothing of each other's printers and jobs.
func TestTwoAccountsAtOneComputer(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		clara := f.throughComputer(nil)
		x := f.arrives()
		id := f.report(clara, nil).Jobs[0].ID
		tom := f.account("tom", "tom@fernhill.example", f.main)
		if got := f.report(tom, nil, ComputerJob{ID: id, State: PrintPrinted}); len(got.Jobs) != 0 {
			t.Errorf("the other account gets %+v", got)
		}
		f.want(x.ID, PrintSending, "", 0)
		if _, err := f.s.ComputerDocument(f.ctx, Computer{ID: frontDesk, AccountID: tom}, id); !errors.Is(err, ErrComputerNotFound) {
			t.Errorf("the other account's document: %v", err)
		}
		f.tx(func(tx *store.Tx) error { _, err := RemoveComputer(f.ctx, tx, frontDesk, tom, f.now); return err })
		if got := f.report(clara, nil); len(got.Jobs) != 1 {
			t.Errorf("switched off by the other account: %+v", got)
		}
	})
}

// A printer an administrator deleted comes back only by hand, whoever is signed
// in there, and also when its account was deleted before.
func TestADeletedPrinterStaysAway(t *testing.T) {
	for name, left := range map[string]bool{"in use": false, "of a deleted account": true} {
		t.Run(name, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				f := newPrinting(t, db)
				clara := f.throughComputer(nil)
				p, err := GetPrinter(f.ctx, db, f.computerPrinter())
				if err != nil {
					t.Fatal(err)
				}
				remove := func() {
					f.tx(func(tx *store.Tx) error {
						p, err := GetPrinter(f.ctx, tx, p.ID)
						return errors.Join(err, RefusePrinter(f.ctx, tx, p, f.now), DeletePrinter(f.ctx, tx, p.ID, f.now))
					})
				}
				if !left {
					remove()
				}
				f.deleteAccount(clara)
				if left {
					remove()
				}
				tom := f.account("tom", "tom@fernhill.example", f.main)
				for range 2 {
					if got := f.report(tom, nil); len(got.Refused) != 1 || got.Refused[0] != "HP Office" {
						t.Errorf("the next report: %+v", got)
					}
				}
				if n := f.count(`SELECT COUNT(*) FROM fax_printers WHERE computer_id = ?`, frontDesk); n != 0 {
					t.Error("the printer is back")
				}
				// Off and on
				f.tx(func(tx *store.Tx) error { _, err := RemoveComputer(f.ctx, tx, frontDesk, tom, f.now); return err })
				if got := f.report(tom, nil); len(got.Refused) != 0 {
					t.Errorf("offered by hand: %+v", got)
				}
				f.computerPrinter()
			})
		})
	}
}

// A print somebody sent to a computer by hand is held to its department when it
// is handed out, and when its document is fetched: the box prints elsewhere, so
// no change of the box would catch it.
func TestAPrintSentToAComputerKeepsToItsDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		f.setMulti(true)
		clara := f.account("clara", "clara@fernhill.example", f.main)
		f.offer(clara, nil) // an administrator's computer: for every department
		printer := f.computerPrinter()
		byHand := func() Fax {
			t.Helper()
			f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"media-empty-error"} })
			x := f.arrives()
			if _, err := f.s.PrintFax(f.ctx, x, f.jana, printer, func(*store.Tx, string, string) error { return nil }); err != nil {
				t.Fatal(err)
			}
			return x
		}
		waits := byHand()
		if got := f.offer(clara, []int64{f.sales}); len(got) != 0 {
			t.Errorf("handed out: %v", got)
		}
		f.want(waits.ID, PrintFailed, PrintOther, 0)

		// Handed out before, fetched after
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE fax_printers SET department_id = NULL WHERE id = ?`, printer)
			return err
		})
		got := byHand()
		work := f.offer(clara, nil)
		if len(work) != 1 {
			t.Fatalf("an administrator gets %v", work)
		}
		if _, err := f.s.ComputerDocument(f.ctx, Computer{ID: frontDesk, AccountID: clara, Departments: []int64{f.sales}}, work[0].ID); !errors.Is(err, ErrComputerNotFound) {
			t.Errorf("the document: %v", err)
		}
		if _, err := f.s.ComputerDocument(f.ctx, Computer{ID: frontDesk, AccountID: clara}, work[0].ID); err != nil {
			t.Errorf("an administrator's document: %v", err)
		}
		if answer := f.offer(clara, []int64{f.sales}, ComputerJob{ID: work[0].ID, State: PrintPrinting}); len(answer) != 0 {
			t.Errorf("then %v", answer)
		}
		f.want(got.ID, PrintUnsure, "", 0)
		if n := f.audits("fax.print_failed"); n != 2 {
			t.Errorf("%d audit entries", n)
		}
	})
}

// Printing on another printer is refused while one has the fax.
func TestAnotherPrinterWhileOneHasTheFax(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		clara := f.throughComputer(nil)
		x := f.arrives()
		f.report(clara, nil)
		_, err := f.s.PrintFax(f.ctx, x, f.jana, f.printer.ID, func(*store.Tx, string, string) error { return nil })
		if !errors.Is(err, ErrStillPrinting) {
			t.Errorf("while the computer has it: %v", err)
		}
		f.want(x.ID, PrintSending, "", 0)
		f.later(25 * time.Hour)
		if _, err := f.s.PrintFax(f.ctx, x, f.jana, f.printer.ID, func(*store.Tx, string, string) error { return nil }); err != nil {
			t.Fatal(err)
		}
		var details string
		if err := db.QueryRow(f.ctx, `SELECT details FROM audit_log WHERE action = 'fax.print_failed'`).Scan(&details); err != nil || !strings.Contains(details, PrintComputerGone) || !strings.Contains(details, "Front desk") {
			t.Errorf("the audit entry of the old one: %s, %v", details, err)
		}
	})
}

// A fax without its document ends, so the ones behind it get their turn.
func TestAComputerGetsPastAFaxWithoutItsDocument(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		clara := f.throughComputer(nil)
		x := f.arrives()
		if err := os.Remove(f.s.document(x.file)); err != nil {
			t.Fatal(err)
		}
		next := f.arrives()
		id := f.report(clara, nil).Jobs[0].ID
		if _, err := f.s.ComputerDocument(f.ctx, Computer{ID: frontDesk, AccountID: clara}, id); !errors.Is(err, ErrComputerNotFound) {
			t.Errorf("the document: %v", err)
		}
		f.want(x.ID, PrintFailed, PrintNoDocument, 0)
		if got := f.report(clara, nil); len(got.Jobs) != 1 || got.Jobs[0].ID == id {
			t.Errorf("then %+v", got)
		}
		f.want(next.ID, PrintSending, "", 0)
	})
}

func (f *printing) setMulti(on bool) {
	f.t.Helper()
	v := "0"
	if on {
		v = "1"
	}
	if err := f.db.SetConfig(f.ctx, access.MultiCompanyKey, v); err != nil {
		f.t.Fatal(err)
	}
}

// A computer that never comes back: after a day the fax can go to another
// printer, and the computer is told to drop it if it does come back.
func TestAFaxOfAComputerThatIsGone(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		clara := f.throughComputer(nil)
		x := f.arrives()
		id := f.report(clara, nil).Jobs[0].ID
		again := func(printer int64) {
			t.Helper()
			if _, err := f.s.PrintFax(f.ctx, x, f.jana, printer, func(*store.Tx, string, string) error { return nil }); err != nil {
				t.Fatal(err)
			}
		}
		f.later(time.Hour)
		f.want(x.ID, PrintSending, PrintComputerOff, 0)
		f.later(24 * time.Hour)
		f.want(x.ID, PrintSending, PrintComputerGone, 0)
		if late, err := PrintersInTrouble(f.ctx, db, f.now); err != nil || len(late) != 1 || late[0].Problem != PrintComputerGone {
			t.Errorf("Home names %+v, %v", late, err)
		}
		if got, err := OldestPrint(f.ctx, db, f.computerPrinter()); err != nil || got != x.ID {
			t.Errorf("its fax is %d, %v", got, err)
		}
		again(0) // on the box's printer: nothing changes
		f.want(x.ID, PrintSending, PrintComputerGone, 0)
		again(f.printer.ID)
		f.step()
		f.later(5 * time.Second)
		f.want(x.ID, PrintPrinted, "", 1)
		if got := f.report(clara, []string{id}); len(got.Drop) != 1 || got.Drop[0] != id || len(got.Jobs) != 0 {
			t.Errorf("back again: %+v", got)
		}
	})
}

// The audit log says whose computer had the pages.
func TestTheAuditLogNamesTheComputer(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		clara := f.throughComputer(nil)
		f.arrives()
		id := f.report(clara, nil).Jobs[0].ID
		f.report(clara, nil, ComputerJob{ID: id, State: PrintPrinted})
		var details string
		if err := db.QueryRow(f.ctx, `SELECT details FROM audit_log WHERE action = 'fax.printed'`).Scan(&details); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"computer":"Front desk"`, `"account":"clara"`} {
			if !strings.Contains(strings.ReplaceAll(details, `": "`, `":"`), want) {
				t.Errorf("%s lacks %s", details, want)
			}
		}
	})
}
