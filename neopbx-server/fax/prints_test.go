package fax

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp/ipptest"
)

// printing is a box that prints on a scripted printer, and a colleague who
// faxes to it.
type printing struct {
	*fixture
	p       *ipptest.Printer
	printer Printer
	box     Box
	jana    int64
	from    Box
}

func newPrinting(t *testing.T, db *store.DB) *printing {
	t.Helper()
	f := &printing{fixture: newFixture(t, db), p: ipptest.New(t, false)}
	sealer, err := auth.NewSealer(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f.s.SetSealer(sealer)
	f.jana, f.from = f.sender()
	f.printer = f.addPrinter(f.p, nil)
	f.box = f.fixture.box(Box{DepartmentID: f.main, Name: "Office fax", Kind: KindDepartment, Number: "988", PrinterID: &f.printer.ID})
	return f
}

func (f *printing) addPrinter(p *ipptest.Printer, dept *int64) Printer {
	f.t.Helper()
	address := p.Address()
	made, err := f.s.PreparePrinter(f.ctx, Printer{}, PrinterInput{Address: &address, DepartmentID: dept})
	if err != nil {
		f.t.Fatal(err)
	}
	f.tx(func(tx *store.Tx) error {
		var err error
		made.ID, err = SavePrinter(f.ctx, tx, made, f.now)
		return err
	})
	return made
}

// arrives puts a fax into the box as a received one.
func (f *printing) arrives() Fax {
	f.t.Helper()
	if _, err := f.submit(f.jana, f.from, "988", pngUpload(f.t), false); err != nil {
		f.t.Fatal(err)
	}
	in, _, err := ListFaxes(f.ctx, f.db, FaxFilter{Scope: access.Scope{All: true}, BoxID: f.box.ID}, 10, 0)
	if err != nil || len(in) == 0 {
		f.t.Fatal(len(in), err)
	}
	return in[0]
}

// step runs what is due now.
func (f *printing) step() {
	f.t.Helper()
	if _, err := f.s.PrintOnce(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	f.s.printing.Wait()
}

// later moves the clock and runs what is due.
func (f *printing) later(d time.Duration) {
	f.now = f.now.Add(d)
	f.step()
}

// restart is the server started anew on the same database.
func (f *printing) restart() {
	o := f.s.o
	f.s = New(o)
	if err := f.s.Reload(f.ctx); err != nil {
		f.t.Fatal(err)
	}
}

func (f *printing) want(id int64, state, reason string, sheets int) {
	f.t.Helper()
	x, err := GetFax(f.ctx, f.db, id)
	if err != nil {
		f.t.Fatal(err)
	}
	if x.Print == nil || x.Print.State != state || x.Print.Reason != reason {
		f.t.Errorf("the print is %+v, want %s %q", x.Print, state, reason)
	}
	if n := f.p.Count(); n != sheets {
		f.t.Errorf("%d came out, want %d", n, sheets)
	}
}

func TestAReceivedFaxIsPrintedOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		x := f.arrives()
		f.want(x.ID, PrintWaiting, "", 0)
		f.step()
		f.want(x.ID, PrintPrinting, "", 1)
		f.later(5 * time.Second)
		f.want(x.ID, PrintPrinted, "", 1)
		if !bytes.HasPrefix(f.p.Printed[0], []byte("%PDF-")) {
			t.Error("no PDF")
		}
		// The box's own print is stored once, whatever happens around it
		f.tx(func(tx *store.Tx) error { return f.s.queueReceived(f.ctx, tx, x.ID, f.box.ID, f.now) })
		f.later(time.Minute)
		f.want(x.ID, PrintPrinted, "", 1)
		// A person prints it again
		by := []string{}
		if _, err := f.s.PrintFax(f.ctx, x, f.jana, 0, func(_ *store.Tx, printer, _ string) error { by = append(by, printer); return nil }); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.PrintFax(f.ctx, x, f.jana, 0, func(_ *store.Tx, printer, _ string) error { by = append(by, printer); return nil }); err != nil {
			t.Fatal(err)
		}
		f.step()
		f.later(5 * time.Second)
		f.want(x.ID, PrintPrinted, "", 2)
		if !slices.Equal(by, []string{"Fernhill LaserPage 20"}) {
			t.Errorf("the audit got %v", by)
		}
	})
}

// Every way an answer gets lost, with the server restarted right after it.
func TestALostAnswerPrintsNothingTwice(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after func(p *ipptest.Printer)
		state         string
		sheets        int
	}{
		"the document's answer": {
			func(p *ipptest.Printer) { p.Lose[ipp.OpSendDocument] = true },
			func(p *ipptest.Printer) { p.Lose = map[uint16]bool{} }, PrintPrinted, 1},
		"the job's answer, before the document": {
			func(p *ipptest.Printer) { p.Lose[ipp.OpCreateJob] = true },
			func(p *ipptest.Printer) { p.Lose = map[uint16]bool{} }, PrintPrinted, 1},
		"in one step, the job is there": {
			func(p *ipptest.Printer) { p.NoCreate = true; p.Lose[ipp.OpPrintJob] = true },
			func(p *ipptest.Printer) { p.Lose = map[uint16]bool{} }, PrintPrinted, 1},
		"in one step, the printer forgot": {
			func(p *ipptest.Printer) { p.NoCreate = true; p.Lose[ipp.OpPrintJob] = true },
			func(p *ipptest.Printer) { p.Lose, p.Jobs = map[uint16]bool{}, nil }, PrintUnsure, 1},
		"the printer was switched off and forgot": {
			func(p *ipptest.Printer) { p.Lose[ipp.OpSendDocument] = true },
			func(p *ipptest.Printer) { p.Lose, p.Jobs, p.UpTime = map[uint16]bool{}, nil, 5 }, PrintUnsure, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPrinting(t, storetest.Migrated(t))
			f.p.Set(tc.before)
			f.p.Set(func(p *ipptest.Printer) {
				// Nothing is answered after the loss until the server is back
				p.Lose[ipp.OpGetJobAttributes], p.Lose[ipp.OpGetJobs] = true, true
			})
			x := f.arrives()
			f.step()
			f.restart()
			f.p.Set(tc.after)
			for range 4 {
				f.later(2 * time.Minute)
			}
			f.want(x.ID, tc.state, "", tc.sheets)
		})
	}
}

func TestAStoppedPrinterKeepsTheFaxWaiting(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"media-empty-error"} })
	x := f.arrives()
	second := f.arrives()
	f.step()
	f.want(x.ID, PrintWaiting, PrintNoPaper, 0)
	f.want(second.ID, PrintWaiting, PrintNoPaper, 0)
	f.later(3 * time.Minute)
	if in, err := PrintersInTrouble(f.ctx, f.db, f.now.Add(-2*time.Minute)); err != nil || len(in) != 1 || in[0].Waiting != 2 || in[0].Problem != PrintNoPaper {
		t.Errorf("in trouble: %+v %v", in, err)
	}
	// Over a week later there is paper again
	f.later(8 * 24 * time.Hour)
	f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 3, nil })
	for range 6 {
		f.later(20 * time.Minute)
	}
	f.want(x.ID, PrintPrinted, "", 2)
	f.want(second.ID, PrintPrinted, "", 2)
	if in, _ := PrintersInTrouble(f.ctx, f.db, f.now); len(in) != 0 {
		t.Errorf("still in trouble: %+v", in)
	}
}

func TestPaperRunsOutDuringTheFax(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) { p.Finish = false })
	x := f.arrives()
	f.step()
	f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"media-jam"} })
	f.later(5 * time.Second)
	f.want(x.ID, PrintPrinting, PrintJam, 0)
	f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 3, nil; p.Print(p.Jobs[0]) })
	f.later(time.Minute)
	f.want(x.ID, PrintPrinted, "", 1)
}

func TestAPrinterThatRefusesPDFGetsPictures(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	// It says it takes PDF and refuses it when it comes
	f.p.Set(func(p *ipptest.Printer) {
		p.Formats, p.Claims = []string{ipp.FormatPWG}, []string{ipp.FormatPDF, ipp.FormatPWG}
	})
	x := f.arrives()
	f.step()
	f.later(time.Minute)
	f.later(time.Minute)
	f.want(x.ID, PrintPrinted, "", 1)
	if !bytes.HasPrefix(f.p.Printed[0], []byte("RaS2")) {
		t.Errorf("it got %q", f.p.Printed[0][:8])
	}
}

func TestABrokenOffJob(t *testing.T) {
	for name, tc := range map[string]struct {
		state, sheets int32
		want, reason  string
		sent          int
	}{
		"before a sheet, three times": {8, 0, PrintFailed, PrintGaveUp, 3},
		"after a sheet":               {8, 1, PrintUnsure, "", 1},
		"cancelled at the printer":    {7, 0, PrintFailed, PrintCancelledThere, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPrinting(t, storetest.Migrated(t))
			f.p.Set(func(p *ipptest.Printer) { p.Finish = false })
			x := f.arrives()
			for range 8 {
				f.later(time.Minute)
				f.p.Set(func(p *ipptest.Printer) {
					for _, j := range p.Jobs {
						j.State, j.Sheets = tc.state, tc.sheets
					}
				})
			}
			f.want(x.ID, tc.want, tc.reason, 0)
			if n := len(f.p.Jobs); n != tc.sent {
				t.Errorf("sent %d times, want %d", n, tc.sent)
			}
		})
	}
}

func TestADeletedFaxIsNotPrinted(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) { p.Finish = false })
	x := f.arrives()
	waits := f.arrives()
	f.step()
	f.tx(func(tx *store.Tx) error {
		for _, id := range []int64{x.ID, waits.ID} {
			if _, err := DeleteFax(f.ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	f.later(time.Minute)
	f.later(time.Minute)
	if len(f.p.Jobs) != 1 || f.p.Jobs[0].State != 7 {
		t.Errorf("the printer has %d jobs, the first in state %d", len(f.p.Jobs), f.p.Jobs[0].State)
	}
	var left int
	if err := f.db.QueryRow(f.ctx, `SELECT COUNT(*) FROM fax_prints`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d prints left, %v", left, err)
	}
}

func TestAnotherCertificateStopsPrintingUntilItIsTrusted(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	secure := ipptest.New(t, true)
	printer := f.addPrinter(secure, nil)
	f.p = secure
	b := f.box
	b.PrinterID = &printer.ID
	f.tx(func(tx *store.Tx) error {
		if err := UpdateBox(f.ctx, tx, b, f.now); err != nil {
			return err
		}
		_, err := tx.Exec(f.ctx, `UPDATE fax_printers SET pin = 'another' WHERE id = ?`, printer.ID)
		return err
	})
	x := f.arrives()
	f.step()
	f.want(x.ID, PrintWaiting, PrintCertificate, 0)
	got, err := GetPrinter(f.ctx, f.db, printer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, err = f.s.TrustPrinter(f.ctx, got); err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *store.Tx) error { _, err := SavePrinter(f.ctx, tx, got, f.now); return err })
	f.s.PrinterBack(f.ctx, printer.ID)
	f.step()
	f.later(time.Minute)
	f.want(x.ID, PrintPrinted, "", 1)
}

func TestThePasswordStaysWithItsPrinter(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	var words []string
	f.p.Set(func(p *ipptest.Printer) {
		p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
			if _, word, ok := r.BasicAuth(); ok {
				words = append(words, word)
				return false
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="p"`)
			w.WriteHeader(http.StatusUnauthorized)
			return true
		}
	})
	user, word := "fax", "open sesame"
	// Unencrypted only where the address says so
	if _, err := f.s.PreparePrinter(f.ctx, f.printer, PrinterInput{Username: &user, Password: &word}); !errors.Is(err, ErrPrinterPlainLogin) || len(words) != 0 {
		t.Fatal(err, words)
	}
	if strings.Contains(f.printer.Address, "://") {
		t.Errorf("the address looks as if somebody entered %q", f.printer.Address)
	}
	plain := "ipp://" + f.printer.Address
	p, err := f.s.PreparePrinter(f.ctx, f.printer, PrinterInput{Username: &user, Password: &word, Address: &plain})
	if err != nil || !p.PasswordSet || len(words) == 0 || p.Address != plain {
		t.Fatal(err, words)
	}
	elsewhere := ipptest.New(t, false).Address()
	if _, err := f.s.PreparePrinter(f.ctx, p, PrinterInput{Address: &elsewhere}); !errors.Is(err, ErrPrinterPassword) {
		t.Errorf("another address with the old password: %v", err)
	}
	for _, bad := range []string{"169.254.169.254", "http://169.254.169.254/latest/meta-data", "x y"} {
		if _, err := f.s.PreparePrinter(f.ctx, Printer{}, PrinterInput{Address: &bad}); !errors.Is(err, ErrPrinterAddress) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestPrintersOfADepartment(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.tx(func(tx *store.Tx) error {
		for id, r := range map[int64][2]string{f.main: {"200", "899"}, f.sales: {"900", "999"}} {
			d, _, err := access.GetDepartment(f.ctx, tx, id)
			if err != nil {
				return err
			}
			d.NumberRangeStart, d.NumberRangeEnd = r[0], r[1]
			if err := access.UpdateDepartment(f.ctx, tx, d); err != nil {
				return err
			}
		}
		return nil
	})
	f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
	theirs := f.addPrinter(ipptest.New(t, false), &f.sales)
	b := f.box
	b.PrinterID, b.Number = &theirs.ID, ""
	if err := f.db.InTx(f.ctx, func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, b, f.now) }); !errors.Is(err, ErrPrinterOther) {
		t.Errorf("a box of another department: %v", err)
	}
	list, _, err := ListPrinters(f.ctx, f.db, PrinterFilter{Scope: access.Scope{IDs: []int64{f.main}}}, 10, 0)
	if err != nil || len(list) != 1 || list[0].ID != f.printer.ID {
		t.Errorf("the main department sees %+v, %v", list, err)
	}
	mine := f.printer
	mine.DepartmentID = &f.sales
	if err := f.db.InTx(f.ctx, func(tx *store.Tx) error { _, err := SavePrinter(f.ctx, tx, mine, f.now); return err }); !errors.Is(err, ErrPrinterInUse) {
		t.Errorf("a printer other boxes print on: %v", err)
	}
}

func TestTheTestPage(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	got, err := f.s.TestPrinter(f.ctx, f.printer, []string{"NeoPBX", "Test page"})
	if err != nil || !got.Printed || got.Paper != "A4" || f.p.Count() != 1 {
		t.Errorf("%+v %v", got, err)
	}
	f.p.Set(func(p *ipptest.Printer) {
		p.State, p.Reasons, p.Extra = 5, []string{"door-open"}, []ipp.Attr{ipp.AText("printer-state-message", "Close <b>door A</b>\n")}
	})
	if got, err = f.s.TestPrinter(f.ctx, f.printer, []string{"NeoPBX"}); err != nil || got.Printed || got.Reason != PrintOpen || got.Message != "Close <b>door A</b>" {
		t.Errorf("%+v %v", got, err)
	}
}

func TestARestoredBackupPrintsNothingByItself(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	x := f.arrives()
	if _, err := f.db.Exec(f.ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('backup.restored_gap', ?, ?)`,
		`{"from":"`+f.now.Add(time.Minute).Format(time.RFC3339)+`","seen_at":"`+f.now.Add(time.Hour).Format(time.RFC3339)+`","until":"`+f.now.Add(30*24*time.Hour).Format(time.RFC3339)+`"}`,
		store.TimeValue(f.now)); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(2 * time.Hour)
	if err := f.s.doubtRestored(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.step()
	f.want(x.ID, PrintUnsure, "", 0)
	f.arrives()
	f.step()
	if f.p.Count() != 1 {
		t.Error("a fax that came after the restore was not printed")
	}
}

// The database refuses one write right after the document went out.
func TestADatabaseErrorAfterSendingPrintsNothingTwice(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	x := f.arrives()
	if _, err := f.db.Exec(f.ctx, `CREATE TRIGGER broken BEFORE UPDATE ON fax_prints WHEN NEW.state = 'printing' BEGIN SELECT RAISE(ABORT, 'disk'); END`); err != nil {
		t.Fatal(err)
	}
	f.step()
	if _, err := f.db.Exec(f.ctx, `DROP TRIGGER broken`); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		f.later(2 * time.Minute)
	}
	f.want(x.ID, PrintPrinted, "", 1)
}

// A printer that prints while it receives: the connection breaks after two sheets.
func TestAFaxThatBeganToComeOutIsNotSentAgain(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) {
		p.Finish = false
		p.Lose[ipp.OpSendDocument] = true
		p.Lose[ipp.OpGetJobAttributes] = true
	})
	x := f.arrives()
	f.step()
	f.restart()
	f.p.Set(func(p *ipptest.Printer) {
		p.Lose = map[uint16]bool{}
		p.Jobs[0].State, p.Jobs[0].Reasons, p.Jobs[0].Sheets = 5, []string{"job-incoming", "job-printing"}, 2
	})
	for range 4 {
		f.later(2 * time.Minute)
	}
	if n := len(f.p.Jobs); n != 1 {
		t.Errorf("sent %d times after two sheets were out", n)
	}
	f.want(x.ID, PrintUnsure, "", 0)
}

// Somebody presses Cancel at the printer while the document is still going there.
func TestAFaxCancelledAtThePrinterWhileItIsSentStaysCancelled(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) { p.Refuse[ipp.OpSendDocument] = 0x0508 })
	x := f.arrives()
	f.step()
	f.p.Set(func(p *ipptest.Printer) { p.Refuse = map[uint16]uint16{} })
	for range 4 {
		f.later(time.Minute)
	}
	f.want(x.ID, PrintFailed, PrintCancelledThere, 0)
}

// Retention deletes a fax whose job sits in a printer that is off.
func TestADeletedFaxIsTakenBackOnceThePrinterIsOnAgain(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) { p.Finish = false })
	x := f.arrives()
	f.step()
	f.later(48 * time.Hour)
	f.p.Set(func(p *ipptest.Printer) {
		p.Lose[ipp.OpCancelJob] = true
		p.Lose[ipp.OpGetJobAttributes] = true
		p.Handler = func(http.ResponseWriter, *http.Request) bool { panic(http.ErrAbortHandler) }
	})
	f.tx(func(tx *store.Tx) error { _, err := DeleteFax(f.ctx, tx, x.ID); return err })
	f.later(20 * time.Minute)
	f.later(20 * time.Minute)
	f.p.Set(func(p *ipptest.Printer) { p.Lose = map[uint16]bool{}; p.Handler = nil })
	f.later(20 * time.Minute)
	f.later(20 * time.Minute)
	if s := f.p.Jobs[0].State; s != 7 {
		t.Errorf("the deleted fax's job is still at the printer, state %d", s)
	}
}

// A printer takes a job and never prints it.
func TestAJobThatNeverFinishesIsReported(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) { p.Finish = false })
	f.arrives()
	f.arrives()
	for range 60 {
		f.later(time.Hour)
	}
	in, err := PrintersInTrouble(f.ctx, f.db, f.now.Add(-2*time.Minute))
	if len(in) == 0 {
		t.Errorf("after 60 hours Admin home says nothing, %v", err)
	}
}

// The printer refuses the document as too large.
func TestADocumentThePrinterNeverTakesEnds(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	n := 0
	f.p.Set(func(p *ipptest.Printer) {
		p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
			if r.ContentLength < 0 { // a document
				n++
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return true
			}
			return false
		}
	})
	x := f.arrives()
	for range 60 {
		f.later(time.Minute)
	}
	f.want(x.ID, PrintFailed, PrintGaveUp, 0)
	if n != maxGivenUp {
		t.Errorf("the document went out %d times in an hour", n)
	}
}

// The box gets another printer while its fax waits for the dead one.
func TestPrintTakesTheBoxsNewPrinter(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) { p.State = 5 })
	x := f.arrives()
	f.step()
	other := ipptest.New(t, false)
	np := f.addPrinter(other, nil)
	b := f.box
	b.PrinterID = &np.ID
	f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, b, f.now) })
	if _, err := f.s.PrintFax(f.ctx, x, f.jana, 0, func(*store.Tx, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		f.later(time.Minute)
	}
	if other.Count() != 1 {
		t.Errorf("Print does nothing: the fax still waits for the old printer")
	}
}

// PrintOnce read the row before another run finished it.
func TestAPrintThatMovedOnIsNotSetBack(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.arrives()
	f.p.Set(func(p *ipptest.Printer) { p.Finish = false })
	old, err := scanPrint(f.db.QueryRow(f.ctx, `SELECT `+printColumns+` FROM fax_prints`))
	if err != nil {
		t.Fatal(err)
	}
	f.step()
	f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"media-empty"} })
	if err := f.s.print(f.ctx, old); err != nil {
		t.Fatal(err)
	}
	f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 3, nil; p.Print(p.Jobs[0]) })
	for range 5 {
		f.later(time.Minute)
	}
	if n := len(f.p.Jobs); n != 1 {
		t.Errorf("sent %d times", n)
	}
}

// A new password for a printer whose certificate is another one now.
func TestANewPasswordWaitsForATrustedCertificate(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	secure := ipptest.New(t, true)
	got := ""
	secure.Set(func(p *ipptest.Printer) {
		p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
			if _, word, ok := r.BasicAuth(); ok {
				got = word
				return false
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="p"`)
			w.WriteHeader(http.StatusUnauthorized)
			return true
		}
	})
	user, word, next := "fax", "first", "second"
	address := secure.Address()
	p, err := f.s.PreparePrinter(f.ctx, Printer{}, PrinterInput{Address: &address, Username: &user, Password: &word})
	if err != nil {
		t.Fatal(err)
	}
	p.ID, p.at.Pin, got = 7, "another", ""
	if _, err = f.s.PreparePrinter(f.ctx, p, PrinterInput{Password: &next}); err != nil {
		t.Error(err)
	}
	if got != "" {
		t.Errorf("the certificate is not the trusted one, and it got the password %q", got)
	}
}

func TestABusyPrintersCertificateIsTrusted(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	secure := ipptest.New(t, true)
	p := f.addPrinter(secure, nil)
	secure.Set(func(p *ipptest.Printer) { p.Refuse[ipp.OpGetPrinterAttributes] = 0x0507 })
	p.at.Pin = "another"
	if _, err := f.s.TrustPrinter(f.ctx, p); err != nil {
		t.Error(err)
	}
}

// A fax whose document ends the server is not tried for ever.
func TestAFaxThatEndsTheServerIsGivenUp(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		x := f.arrives()
		// The server ended each time before the document left
		for range maxGivenUp - 1 {
			f.tx(func(tx *store.Tx) error {
				_, err := tx.Exec(f.ctx, `UPDATE fax_prints SET attempts = attempts + 1`)
				return err
			})
			f.restart()
		}
		var seen int
		f.p.Set(func(p *ipptest.Printer) {
			p.Handler = func(_ http.ResponseWriter, r *http.Request) bool {
				if r.ContentLength < 0 {
					// As the server would find it if it ended here
					seen = f.count(`SELECT attempts FROM fax_prints`)
				}
				return false
			}
			p.Refuse[ipp.OpSendDocument] = 0x0507
		})
		f.step()
		if seen != maxGivenUp {
			t.Errorf("%d tries were stored when the document went out, want %d", seen, maxGivenUp)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE fax_prints SET attempts = ?, state = 'waiting'`, maxGivenUp)
			return err
		})
		f.p.Set(func(p *ipptest.Printer) { p.Refuse = map[uint16]uint16{} })
		f.later(time.Hour)
		f.want(x.ID, PrintFailed, PrintGaveUp, 0)
	})
}

// A printer that is off, busy or out of paper costs a fax none of its tries.
func TestAPrinterInTroubleCostsNoTry(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	x := f.arrives()
	f.p.Set(func(p *ipptest.Printer) { p.Refuse[ipp.OpCreateJob] = 0x0507 })
	for range 6 {
		f.later(20 * time.Minute)
	}
	f.p.Set(func(p *ipptest.Printer) { p.Refuse = map[uint16]uint16{ipp.OpSendDocument: 0x0507} })
	for range 6 {
		f.later(20 * time.Minute)
	}
	if n := f.count(`SELECT attempts FROM fax_prints`); n != 0 {
		t.Errorf("%d tries are used", n)
	}
	f.p.Set(func(p *ipptest.Printer) { p.Refuse = map[uint16]uint16{} })
	f.later(20 * time.Minute)
	f.later(time.Minute)
	f.want(x.ID, PrintPrinted, "", 1)
}

// A document with a page that does not read is reported, not sent for ever.
func TestADocumentThatDoesNotRead(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	x := f.arrives()
	raw, err := os.ReadFile(f.s.document(x.file))
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(raw, []byte("/FlateDecode"))
	at += bytes.Index(raw[at:], []byte("stream\n")) + 7
	copy(raw[at:], make([]byte, 20))
	if err := os.WriteFile(f.s.document(x.file), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f.step()
	f.want(x.ID, PrintFailed, PrintNoDocument, 0)
}

// A printer of several companies tells each only of its own faxes and boxes.
func TestASharedPrinterCountsPerDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"media-empty-error"} })
		theirs := f.fixture.box(Box{DepartmentID: f.sales, Name: "Sales fax", Kind: KindDepartment, PrinterID: &f.printer.ID})
		f.arrives()
		for range 2 {
			id := f.receivedFax(theirs)
			f.tx(func(tx *store.Tx) error { return insertPrint(f.ctx, tx, id, f.printer.ID, true, nil, f.now) })
		}
		for name, tc := range map[string]struct {
			scope          access.Scope
			waiting, boxes int
		}{
			"Main":  {access.Scope{IDs: []int64{f.main}}, 1, 1},
			"Sales": {access.Scope{IDs: []int64{f.sales}}, 2, 1},
			"both":  {access.Scope{IDs: []int64{f.main, f.sales}}, 3, 2},
			"all":   {access.Scope{All: true}, 3, 2},
		} {
			list, _, err := ListPrinters(f.ctx, db, PrinterFilter{Scope: tc.scope}, 10, 0)
			if err != nil || len(list) != 1 || list[0].Waiting != tc.waiting || list[0].Boxes != tc.boxes {
				t.Errorf("%s: %+v %v", name, list, err)
			}
		}
	})
}

// A person who changes company leaves the printer of the old one behind, and
// what waits for it. One for everybody they keep.
func TestABoxThatChangesCompanyLosesItsPrinter(t *testing.T) {
	for name, tc := range map[string]struct {
		multi     string
		own, gone bool
	}{"the company's": {"1", true, true}, "everybody's": {"1", false, false}, "in one company": {"0", true, false}} {
		t.Run(name, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				f := newPrinting(t, db)
				printer := f.printer
				if tc.own {
					printer = f.addPrinter(ipptest.New(t, false), &f.main)
				}
				kim := f.account("kim", "kim@fernhill.example", f.main)
				ext := f.extension("202", f.main, kim)
				f.ensure()
				b := f.personBox(kim)
				waits := f.receivedFax(b)
				if err := db.SetConfig(f.ctx, access.MultiCompanyKey, tc.multi); err != nil {
					t.Fatal(err)
				}
				f.tx(func(tx *store.Tx) error {
					if _, err := tx.Exec(f.ctx, `UPDATE fax_boxes SET printer_id = ? WHERE id = ?`, printer.ID, b.ID); err != nil {
						return err
					}
					if err := insertPrint(f.ctx, tx, waits, printer.ID, true, nil, f.now); err != nil {
						return err
					}
					_, err := tx.Exec(f.ctx, `UPDATE extensions SET department_id = ? WHERE id = ?`, f.sales, ext)
					return err
				})
				f.ensure()
				b = f.personBox(kim)
				state, reason, entries := PrintWaiting, "", 0
				if tc.gone {
					state, reason, entries = PrintFailed, PrintBoxChanged, 1
				}
				f.want(waits, state, reason, 0)
				if b.DepartmentID != f.sales || (b.PrinterID == nil) != tc.gone || f.audits("fax_box.printer_cleared") != entries {
					t.Errorf("department %d, printer %v, %d audit entries", b.DepartmentID, b.PrinterID, f.audits("fax_box.printer_cleared"))
				}
			})
		})
	}
}

// What waits goes along when its box gets another printer, and ends when it
// gets none.
func TestWaitingFaxesFollowTheirBox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"media-empty-error"} })
		x := f.arrives()
		f.step()
		f.want(x.ID, PrintWaiting, PrintNoPaper, 0)
		second := ipptest.New(t, false)
		other := f.addPrinter(second, nil)
		change := func(printer *int64) {
			b, err := GetBox(f.ctx, db, f.box.ID)
			if err != nil {
				t.Fatal(err)
			}
			b.PrinterID = printer
			f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, b, f.now) })
		}
		change(&other.ID)
		f.step()
		f.later(5 * time.Second)
		f.want(x.ID, PrintPrinted, "", 0)
		if second.Count() != 1 {
			t.Errorf("%d came out of the new printer", second.Count())
		}
		change(&f.printer.ID)
		y := f.arrives()
		f.step()
		change(nil)
		f.want(y.ID, PrintFailed, PrintBoxChanged, 0)
		f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 3, nil })
		f.later(time.Hour)
		f.want(y.ID, PrintFailed, PrintBoxChanged, 0)
	})
}

// A box whose printer went to another company says so on the fax.
func TestAFaxForAPrinterOfAnotherCompanySaysSo(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		theirs := f.addPrinter(ipptest.New(t, false), &f.sales)
		if err := db.SetConfig(f.ctx, access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE fax_boxes SET printer_id = ? WHERE id = ?`, theirs.ID, f.box.ID)
			return err
		})
		x := f.arrives()
		f.later(time.Minute)
		f.want(x.ID, PrintFailed, PrintOther, 0)
	})
}

// A fax the printer refuses each time makes room for the next one.
func TestAFaxThePrinterRefusesMakesRoom(t *testing.T) {
	for name, op := range map[string]uint16{"the job": ipp.OpCreateJob, "the document": ipp.OpSendDocument} {
		t.Run(name, func(t *testing.T) {
			f := newPrinting(t, storetest.Migrated(t))
			f.p.Set(func(p *ipptest.Printer) { p.Refuse[op] = 0x0408 }) // too large
			x := f.arrives()
			for range maxGivenUp {
				f.later(time.Minute)
			}
			f.want(x.ID, PrintFailed, PrintGaveUp, 0)
			f.p.Set(func(p *ipptest.Printer) { p.Refuse = map[uint16]uint16{} })
			next := f.arrives()
			f.step()
			f.later(5 * time.Second)
			f.want(next.ID, PrintPrinted, "", 1)
		})
	}
}

// The faxes of a weekend without paper come out one after the other.
func TestAWeekendOfFaxesComesOutQuickly(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons, p.Finish = 5, []string{"media-empty-error"}, false })
	x := f.arrives()
	for range 39 {
		id := f.receivedFax(f.box)
		f.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(f.ctx, `UPDATE faxes SET file = ?, pages = 1, file_bytes = 1 WHERE id = ?`, x.file, id); err != nil {
				return err
			}
			return insertPrint(f.ctx, tx, id, f.printer.ID, true, nil, f.now)
		})
	}
	f.step()
	f.later(60 * time.Hour)
	f.p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 3, nil })
	f.s.PrinterBack(f.ctx, f.printer.ID)
	start, age := f.now, map[int32]int{}
	for f.p.Count() < 40 && f.now.Sub(start) < time.Hour {
		f.later(time.Second)
		f.p.Set(func(p *ipptest.Printer) {
			for _, j := range p.Jobs {
				// Each takes the printer five seconds
				if age[j.ID]++; j.State == 5 && age[j.ID] == 5 {
					p.Print(j)
				}
			}
		})
		if n := f.count(`SELECT COUNT(*) FROM fax_prints WHERE reason = ?`, PrintBusy) + f.count(`SELECT COUNT(*) FROM fax_printers WHERE problem = ?`, PrintBusy); n != 0 {
			t.Fatal("the printer counts as busy")
		}
	}
	if took := f.now.Sub(start); f.p.Count() != 40 || took > 40*10*time.Second {
		t.Errorf("%d came out in %s", f.p.Count(), took)
	}
}

// A stop of the server in the middle costs no try.
func TestAServerThatStopsCostsNoTry(t *testing.T) {
	for _, op := range []uint16{ipp.OpCreateJob, ipp.OpSendDocument} {
		f := newPrinting(t, storetest.Migrated(t))
		x := f.arrives()
		ctx, stop := context.WithCancel(f.ctx)
		f.p.Set(func(p *ipptest.Printer) {
			p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
				document := r.ContentLength < 0
				raw, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(raw))
				if m, err := ipp.Decode(raw); err == nil && m.Code == op || document && op == ipp.OpSendDocument {
					stop()
					<-r.Context().Done()
					return true
				}
				return false
			}
		})
		if _, err := f.s.PrintOnce(ctx); err != nil {
			t.Fatal(err)
		}
		f.s.printing.Wait()
		if n := f.count(`SELECT attempts FROM fax_prints WHERE fax_id = ?`, x.ID); n != 0 {
			t.Errorf("operation %#x: %d tries are used", op, n)
		}
		f.p.Set(func(p *ipptest.Printer) { p.Handler = nil })
		f.restart()
		for range 6 {
			f.later(time.Minute)
		}
		f.want(x.ID, PrintPrinted, "", 1)
	}
}

// A printer that goes off before anything of the document left gets it once it
// is on again, also one that takes the job in one request.
func TestADocumentThatNeverLeftWaits(t *testing.T) {
	f := newPrinting(t, storetest.Migrated(t))
	f.p.Set(func(p *ipptest.Printer) {
		p.NoCreate = true
		p.Handler = func(http.ResponseWriter, *http.Request) bool {
			p.Server.Listener.Close() // off right after it says it is ready
			return false
		}
	})
	x := f.arrives()
	f.step()
	f.want(x.ID, PrintWaiting, PrintUnreachable, 0)
	if n := f.count(`SELECT attempts FROM fax_prints`); n != 0 {
		t.Errorf("%d tries are used", n)
	}
	on, err := net.Listen("tcp", f.p.Address())
	if err != nil {
		t.Fatal(err)
	}
	defer on.Close()
	f.p.Set(func(p *ipptest.Printer) { p.Handler = nil })
	go func() { _ = http.Serve(on, f.p) }()
	f.later(time.Minute)
	f.later(time.Minute)
	f.want(x.ID, PrintPrinted, "", 1)
}

// The box gets another printer while the old one is still asked: what the old
// one's turn writes then is not about the fax any more.
func TestAnOldPrintersAnswerLeavesAMovedFaxAlone(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newPrinting(t, db)
		x := f.arrives()
		read := func() printJob {
			j, err := scanPrint(db.QueryRow(f.ctx, `SELECT `+printColumns+` FROM fax_prints WHERE fax_id = ?`, x.ID))
			if err != nil {
				t.Fatal(err)
			}
			return j
		}
		old := read()
		other := f.addPrinter(ipptest.New(t, false), nil)
		b := f.box
		b.PrinterID = &other.ID
		f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, b, f.now) })
		want := read()
		kept, ended := old, old
		kept.attempts = 2
		if err := f.s.keep(f.ctx, &kept, PrintNoPaper, time.Hour); err != nil {
			t.Fatal(err)
		}
		if err := f.s.end(f.ctx, &ended, PrintFailed, PrintGaveUp); err != nil {
			t.Fatal(err)
		}
		if got := read(); got != want {
			t.Errorf("the print is %+v, want %+v", got, want)
		}
	})
}
