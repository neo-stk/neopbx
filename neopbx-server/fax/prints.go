package fax

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/paper"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Printing faxes (docs/fax.md, Printing). A fax comes out once: its row in
// fax_prints is there before anything goes to the printer, the job is made at
// the printer before its document is sent, and after a lost answer or a
// restart the printer is asked about the job before the document goes again.
// Where nobody can know, the fax says so and a person decides.

// The states of a print.
const (
	PrintWaiting   = "waiting"
	PrintSending   = "sending"
	PrintPrinting  = "printing"
	PrintPrinted   = "printed"
	PrintFailed    = "failed"
	PrintUnsure    = "unsure"
	PrintCancelled = "cancelled"
)

// Why a fax is not printed (yet), each with the text fax.print.reason.<code>.
const (
	PrintUnreachable = "unreachable"
	PrintNoPaper     = ipp.NoPaper
	PrintJam         = ipp.Jam
	PrintNoToner     = ipp.NoToner
	PrintOpen        = ipp.Open
	PrintStopped     = "stopped"
	PrintBusy        = "busy"
	PrintLogin       = "login"
	// PrintPlainLogin: the printer takes the password only unencrypted, and
	// nobody entered its address as one without encryption.
	PrintPlainLogin  = "login_plain"
	PrintCertificate = "certificate"
	PrintNoPrinter   = "not_a_printer"
	PrintFormat      = "format"
	// PrintGaveUp: the printer broke the job off before a sheet came out, for
	// the third time.
	PrintGaveUp = "gave_up"
	// PrintCancelledThere: somebody cancelled the job at the printer.
	PrintCancelledThere = "cancelled_there"
	PrintNoDocument     = "no_document"
	// PrintBoxChanged: the box got no printer, or its person another company,
	// while the fax waited.
	PrintBoxChanged = "box_changed"
	// PrintOther: the box's printer belongs to another department.
	PrintOther = "other_department"
	// PrintTooLate: the printer took nothing for printWeeks.
	PrintTooLate = "too_late"
)

// Print is the newest print of a fax.
type Print struct {
	State string `json:"state"`
	// Reason is what holds it up or why it failed, "" for nothing; ReasonText
	// the same as a sentence in the reader's language, set by the routes.
	Reason      string     `json:"reason"`
	ReasonText  string     `json:"reason_text"`
	PrinterName string     `json:"printer_name"`
	CreatedAt   httpx.Time `json:"created_at"`
	FinishedAt  httpx.Time `json:"finished_at"`
	// Elsewhere is whether the request may print it on another printer now: its
	// computer has been off for long, and nobody knows whether it came out.
	Elsewhere bool `json:"elsewhere,omitempty"`
}

// printWait is how long a print waits for its printer: past a week, so a
// company's holidays do not end it.
const printWait = 14 * 24 * time.Hour

// printPause is the pause before the next try with a printer that has been in
// trouble for so long.
func printPause(trouble time.Duration) time.Duration {
	switch {
	case trouble < 2*time.Minute:
		return 20 * time.Second
	case trouble < 15*time.Minute:
		return time.Minute
	case trouble < 2*time.Hour:
		return 5 * time.Minute
	}
	return 15 * time.Minute
}

// printStuck is after how long a fax the printer took and does not finish
// counts as a problem: the faxes behind it wait.
const printStuck = 30 * time.Minute

// maxGivenUp is how often a printer may break a job off without a sheet.
const maxGivenUp = 3

type printJob struct {
	id       int64
	fax      sql.NullInt64
	printer  sql.NullInt64
	state    string
	reason   string
	name     string
	job      int32
	oneStep  bool
	attempts int
	nextAt   httpx.Time
	seenAt   httpx.Time
	// sentAt is when its document last began to go out.
	sentAt    httpx.Time
	createdAt httpx.Time
	// told is what the browsers know: the state and the reason.
	told string
	// was is the state the row had when it was read or written last: a print
	// that moved on meanwhile is never set back, which would print it twice.
	// One that moved to another printer is that printer's.
	was string
}

// since is how long the printer has had the print, or how long it waits.
func (j printJob) since(now time.Time) time.Duration {
	if j.state != PrintWaiting && !j.sentAt.IsZero() {
		return now.Sub(j.sentAt.Time)
	}
	return now.Sub(j.createdAt.Time)
}

const printColumns = `id, fax_id, printer_id, state, reason, job_name, job_id, one_step, attempts, next_at, seen_at, sent_at, created_at`

func scanPrint(s interface{ Scan(...any) error }) (printJob, error) {
	var j printJob
	var one int
	err := s.Scan(&j.id, &j.fax, &j.printer, &j.state, &j.reason, &j.name, &j.job, &one, &j.attempts, &j.nextAt, &j.seenAt, &j.sentAt, &j.createdAt)
	j.oneStep, j.told, j.was = one != 0, j.state+" "+j.reason, j.state
	return j, err
}

// queueReceived stores the print of a fax a box received, in the transaction
// that stores the fax. A box without a printer prints nothing, and one that may
// not use its printer any more says so on the fax.
func (s *Service) queueReceived(ctx context.Context, tx *store.Tx, faxID, boxID int64, now time.Time) error {
	b, err := GetBox(ctx, tx, boxID)
	if err != nil || b.PrinterID == nil {
		return err
	}
	if err := checkBoxPrinter(ctx, tx, b); err != nil {
		if _, refused := AsProblem(err); !refused {
			return err
		}
		// It says on the fax why it does not come out
		at := store.TimeValue(now)
		_, err := tx.Exec(ctx, `INSERT INTO fax_prints (fax_id, printer_id, printer_name, automatic, state, reason, job_name, next_at, created_at, finished_at)
			VALUES (?, ?, ?, 1, 'failed', ?, '', ?, ?, ?) ON CONFLICT DO NOTHING`, faxID, *b.PrinterID, b.PrinterName, PrintOther, at, at, at)
		return err
	}
	return insertPrint(ctx, tx, faxID, *b.PrinterID, true, nil, now)
}

// insertPrint stores a print; by is nil for the box's own. What waits for the
// printer already is tried at once with it.
func insertPrint(ctx context.Context, tx *store.Tx, faxID int64, printerID int64, automatic bool, by *int64, now time.Time) error {
	p, err := GetPrinter(ctx, tx, printerID)
	if err != nil {
		return err
	}
	at := store.TimeValue(now)
	if _, err := tx.Exec(ctx, `INSERT INTO fax_prints (fax_id, printer_id, printer_name, automatic, requested_by, reason, job_name, next_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, faxID, p.ID, p.Name, boolInt(automatic), extensionValue(by), p.Problem,
		"NeoPBX fax "+idText(faxID)+" "+newToken()[:12], at, at); err != nil {
		return err
	}
	return tryNow(ctx, tx, printerID, now)
}

func tryNow(ctx context.Context, q store.Querier, printerID int64, now time.Time) error {
	_, err := q.Exec(ctx, `UPDATE fax_prints SET next_at = ? WHERE printer_id = ? AND state IN ('waiting', 'sending', 'printing')`, store.TimeValue(now), printerID)
	return err
}

// PrintFax prints a fax on its box's printer because a person asked for it,
// and answers the fax. One that is waiting or being printed is not printed
// twice. printer is another one to print it on, 0 for the box's; a computer that
// has been off for long then has the fax no more. audit writes down each print
// that is asked for: a new one, and one that waits and goes to another printer,
// with the printer it leaves (before, "" for a new one).
func (s *Service) PrintFax(ctx context.Context, f Fax, by, printer int64, audit func(tx *store.Tx, printer, before string) error) (Fax, error) {
	if !f.HasDocument || f.Pages == 0 {
		return f, ErrNotPrintable
	}
	now := s.now()
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		// Locks the fax, so two requests at once make one print
		if _, err := tx.Exec(ctx, `UPDATE faxes SET file = file WHERE id = ?`, f.ID); err != nil {
			return err
		}
		b, err := GetBox(ctx, tx, f.BoxID)
		if err != nil {
			return err
		}
		if printer != 0 {
			p, err := GetPrinter(ctx, tx, printer)
			if err != nil {
				return err
			}
			b.PrinterID, b.PrinterName = &p.ID, p.Name
			if err := checkBoxPrinter(ctx, tx, b); err != nil {
				// Who prints may not see that another company has it
				if errors.Is(err, ErrPrinterOther) {
					return ErrPrinterNotFound
				}
				return err
			}
			// What the computer had may be on paper; when it comes back it is
			// told to drop it
			rows, err := tx.Query(ctx, `SELECT x.id FROM fax_prints x JOIN fax_printers p ON p.id = x.printer_id WHERE x.fax_id = ? AND x.state IN ('sending', 'printing')
				AND p.computer_id <> '' AND p.id <> ? AND (p.seen_at IS NULL OR p.seen_at < ?)`, f.ID, printer, store.TimeValue(now.Add(-computerGone)))
			if err != nil {
				return err
			}
			gone, err := idsOf(rows)
			if err != nil {
				return err
			}
			for _, id := range gone {
				if _, err := tx.Exec(ctx, `UPDATE fax_prints SET state = 'unsure', reason = ?, finished_at = ? WHERE id = ?`, PrintComputerGone, store.TimeValue(now), id); err != nil {
					return err
				}
				if err := endEntry(ctx, tx, id, f, PrintUnsure, PrintComputerGone); err != nil {
					return err
				}
			}
			// Another printer has it: two would print it
			var elsewhere int
			if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM fax_prints WHERE fax_id = ? AND state IN ('sending', 'printing') AND printer_id <> ?`, f.ID, printer).Scan(&elsewhere); err != nil {
				return err
			}
			if elsewhere > 0 {
				return ErrStillPrinting
			}
		}
		if b.PrinterID == nil || checkBoxPrinter(ctx, tx, b) != nil {
			return ErrNoPrinter
		}
		var account *int64
		if by != 0 {
			account = &by
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM fax_prints WHERE fax_id = ? AND state IN ('waiting', 'sending', 'printing')`, f.ID).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			// The box may have another printer by now; what is at the old one
			// already stays there
			var before string
			err := tx.QueryRow(ctx, `SELECT printer_name FROM fax_prints WHERE fax_id = ? AND state = 'waiting' AND printer_id <> ? ORDER BY id DESC LIMIT 1`, f.ID, *b.PrinterID).Scan(&before)
			if err != nil && !isNoRows(err) {
				return err
			}
			if err == nil {
				if _, err := tx.Exec(ctx, `UPDATE fax_prints SET printer_id = ?, printer_name = ?, requested_by = ?, reason = '' WHERE fax_id = ? AND state = 'waiting' AND printer_id <> ?`,
					*b.PrinterID, b.PrinterName, extensionValue(account), f.ID, *b.PrinterID); err != nil {
					return err
				}
				if err := audit(tx, b.PrinterName, before); err != nil {
					return err
				}
			}
		}
		if open == 0 {
			if err := insertPrint(ctx, tx, f.ID, *b.PrinterID, false, account, now); err != nil {
				return err
			}
			if err := audit(tx, b.PrinterName, ""); err != nil {
				return err
			}
		}
		// Somebody waits at the printer
		return tryNow(ctx, tx, *b.PrinterID, now)
	})
	if err != nil {
		return f, err
	}
	s.WakePrints()
	got, err := GetFax(ctx, s.o.DB, f.ID)
	if err == nil {
		s.Notify(ctx, "print", got)
	}
	return got, err
}

// PrinterBack tries what waits for a printer now, after an administrator
// changed or tested it.
func (s *Service) PrinterBack(ctx context.Context, id int64) {
	if err := tryNow(ctx, s.o.DB, id, s.now()); err != nil {
		logging.Logf("fax", "WARN: printing: %v", err)
	}
	s.WakePrints()
}

// WakePrints makes the prints that are due go now.
func (s *Service) WakePrints() {
	select {
	case s.printWake <- struct{}{}:
	default:
	}
}

// RunPrints prints the faxes that wait until ctx ends. Each printer gets one
// fax at a time, in the order they arrived.
func (s *Service) RunPrints(ctx context.Context) {
	if err := s.doubtRestored(ctx); err != nil && ctx.Err() == nil {
		logging.Logf("fax", "WARN: printing after a restore: %v", err)
	}
	for {
		wait, err := s.PrintOnce(ctx)
		if err != nil && ctx.Err() == nil {
			logging.Logf("fax", "WARN: printing: %v", err)
			wait = time.Minute
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			s.printing.Wait()
			return
		case <-s.printWake:
		case <-t.C:
		}
		t.Stop()
	}
}

// doubtRestored ends the prints a restored backup brought back: they may have
// come out between the backup and the restore.
func (s *Service) doubtRestored(ctx context.Context) error {
	gap, held, err := found.Held(ctx, s.o.DB, s.now())
	if err != nil || !held {
		return err
	}
	_, err = s.o.DB.Exec(ctx, `UPDATE fax_prints SET state = 'unsure', reason = '', finished_at = ? WHERE state IN ('waiting', 'sending', 'printing') AND created_at <= ?`,
		store.TimeValue(s.now()), store.TimeValue(gap.Before()))
	return err
}

// PrintOnce starts what is due and answers how long until something is again.
func (s *Service) PrintOnce(ctx context.Context) (time.Duration, error) {
	const idle = time.Minute
	// What is left of deleted faxes
	if _, err := s.o.DB.Exec(ctx, `DELETE FROM fax_prints WHERE fax_id IS NULL AND state NOT IN ('waiting', 'sending', 'printing')`); err != nil {
		return idle, err
	}
	// A deleted account's printer goes once no box and no fax needs it
	if _, err := s.o.DB.Exec(ctx, `DELETE FROM fax_printers WHERE computer_id <> '' AND account_id IS NULL AND NOT EXISTS (SELECT 1 FROM fax_boxes b WHERE b.printer_id = fax_printers.id)
		AND NOT EXISTS (SELECT 1 FROM fax_prints x WHERE x.printer_id = fax_printers.id AND x.state IN ('waiting', 'sending', 'printing'))`); err != nil {
		return idle, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT `+printColumns+` FROM fax_prints WHERE state IN ('waiting', 'sending', 'printing') ORDER BY printer_id, id`)
	if err != nil {
		return idle, err
	}
	var heads []printJob
	for rows.Next() {
		j, err := scanPrint(rows)
		if err != nil {
			rows.Close()
			return idle, err
		}
		if n := len(heads); n == 0 || heads[n-1].printer != j.printer {
			heads = append(heads, j)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return idle, err
	}
	now, wait := s.now(), idle
	for _, j := range heads {
		if until := j.nextAt.Time.Sub(now); until > 0 {
			wait = min(wait, until)
			continue
		}
		s.printMu.Lock()
		busy := s.printBusy[j.printer.Int64]
		if !busy {
			s.printBusy[j.printer.Int64] = true
			s.printing.Add(1)
		}
		s.printMu.Unlock()
		if busy {
			continue
		}
		go func() {
			defer s.printing.Done()
			if err := s.print(ctx, j); err != nil && ctx.Err() == nil {
				logging.Logf("fax", "WARN: print %d: %v", j.id, err)
				// Only later: how far it got is what the row says, not j
				_, _ = s.o.DB.Exec(ctx, `UPDATE fax_prints SET next_at = ? WHERE id = ?`, store.TimeValue(s.now().Add(time.Minute)), j.id)
			}
			s.printMu.Lock()
			delete(s.printBusy, j.printer.Int64)
			s.printMu.Unlock()
			s.WakePrints()
		}()
	}
	return max(wait, 50*time.Millisecond), nil
}

// print takes one print a step further.
func (s *Service) print(ctx context.Context, j printJob) error {
	if !j.printer.Valid {
		return s.end(ctx, &j, PrintCancelled, "")
	}
	p, err := GetPrinter(ctx, s.o.DB, j.printer.Int64)
	if err != nil {
		return err
	}
	if p.computerID != "" {
		return s.onComputer(ctx, p, &j)
	}
	c, err := s.client(p)
	if err != nil {
		return s.hold(ctx, &j, PrintLogin)
	}
	if !j.fax.Valid {
		return s.takeBack(ctx, c, j)
	}
	if j.since(s.now()) > printWait {
		if j.state == PrintWaiting {
			return s.end(ctx, &j, PrintFailed, PrintTooLate)
		}
		return s.end(ctx, &j, PrintUnsure, "")
	}
	if j.state != PrintWaiting {
		return s.follow(ctx, c, &j)
	}
	return s.send(ctx, c, p, &j)
}

// takeBack cancels the job of a deleted fax at the printer; the row goes once
// the printer answered. A printer that is off may still hold the job, so it is
// asked for as long as a print waits.
func (s *Service) takeBack(ctx context.Context, c *ipp.Client, j printJob) error {
	if j.state != PrintWaiting && j.since(s.now()) <= printWait {
		id, err := j.job, error(nil)
		if id == 0 && j.oneStep {
			id, _, err = c.FindJob(ctx, j.name)
		}
		if err == nil && id > 0 {
			err = c.Cancel(ctx, id)
		}
		if errors.Is(err, context.Canceled) {
			return err
		}
		if ipp.Later(err) || errors.Is(err, ipp.ErrLogin) || errors.Is(err, ipp.ErrPlainLogin) || errors.Is(err, ipp.ErrCertificateChanged) {
			return s.hold(ctx, &j, reasonOfPrinter(err, ipp.Info{}))
		}
	}
	_, err := s.o.DB.Exec(ctx, `DELETE FROM fax_prints WHERE id = ?`, j.id)
	return err
}

// send gives a waiting fax to the printer.
func (s *Service) send(ctx context.Context, c *ipp.Client, p Printer, j *printJob) error {
	f, err := GetFax(ctx, s.o.DB, j.fax.Int64)
	if errors.Is(err, ErrFaxNotFound) {
		return nil // deleted meanwhile: takeBack is next
	}
	if err != nil {
		return err
	}
	if p.DepartmentID != nil && *p.DepartmentID != f.DepartmentID {
		// The printer went to another company while the fax waited
		if multi, err := access.MultiCompany(ctx, s.o.DB); err != nil {
			return err
		} else if multi {
			return s.end(ctx, j, PrintFailed, PrintOther)
		}
	}
	info, err := c.Info(ctx)
	if err != nil || info.Stopped || !info.Accepting {
		if errors.Is(err, context.Canceled) {
			return err
		}
		return s.hold(ctx, j, reasonOfPrinter(err, info))
	}
	if j.attempts >= maxGivenUp {
		return s.end(ctx, j, PrintFailed, PrintGaveUp)
	}
	// Counted before the document is touched: one that ends the server is not
	// tried for ever
	res, err := s.o.DB.Exec(ctx, `UPDATE fax_prints SET attempts = attempts + 1 WHERE id = ? AND state = 'waiting' AND printer_id = ?`, j.id, j.printer.Int64)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	j.attempts++
	pages, done, err := s.pagesToPrint(ctx, f)
	if errors.Is(err, ErrNoDocument) {
		return s.end(ctx, j, PrintFailed, PrintNoDocument)
	}
	if err != nil {
		// Its drive or copy is away, which says nothing about the fax
		return errors.Join(err, s.untried(ctx, j))
	}
	defer done()
	for {
		job, err := paper.Lay(pages, info, paper.Options{TwoSided: p.TwoSided, Copies: p.Copies})
		if errors.Is(err, paper.ErrFormat) {
			return s.end(ctx, j, PrintFailed, PrintFormat)
		}
		if err != nil {
			return s.end(ctx, j, PrintFailed, PrintNoDocument)
		}
		job.Name = j.name
		err = s.deliver(ctx, c, info, j, job)
		if ipp.WrongFormat(err) {
			// It says it takes the format and does not: the next one
			info.Formats = slices.DeleteFunc(info.Formats, func(x string) bool { return x == job.Format })
			continue
		}
		return err
	}
}

// untried gives back a try that says nothing about the fax, also while the
// server stops.
func (s *Service) untried(ctx context.Context, j *printJob) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := s.o.DB.Exec(ctx, `UPDATE fax_prints SET attempts = attempts - 1 WHERE id = ? AND attempts > 0`, j.id)
	j.attempts = max(0, j.attempts-1)
	return err
}

// takeOff cancels a job at the printer that has no use any more, also while the
// server stops.
func takeOff(ctx context.Context, c *ipp.Client, id int32) {
	if id > 0 {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = c.Cancel(ctx, id)
	}
}

// troubled reports an error that every fax would meet at the printer: it is
// off or busy, or somebody has to look at its login or certificate.
func troubled(err error) bool {
	switch reasonOfPrinter(err, ipp.Info{}) {
	case PrintLogin, PrintPlainLogin, PrintCertificate:
		return true
	}
	return ipp.Later(err)
}

// refused puts a fax back that the printer did not take and of which nothing
// was printed. Trouble with the printer costs no try; a refusal of this fax
// does, so the faxes behind it get their turn.
func (s *Service) refused(ctx context.Context, j *printJob, info ipp.Info, err error) error {
	j.state, j.job, j.oneStep = PrintWaiting, 0, false
	if troubled(err) {
		j.attempts = max(0, j.attempts-1)
		return s.hold(ctx, j, reasonOfPrinter(err, info))
	}
	if j.attempts >= maxGivenUp {
		return s.end(ctx, j, PrintFailed, PrintGaveUp)
	}
	return s.keep(ctx, j, "", 20*time.Second)
}

// deliver makes the job at the printer and sends its document. The state goes
// to sending before the document leaves, so a restart in between asks the
// printer first.
func (s *Service) deliver(ctx context.Context, c *ipp.Client, info ipp.Info, j *printJob, job ipp.Job) error {
	steps := info.Does(ipp.OpCreateJob) && info.Does(ipp.OpSendDocument)
	id := int32(0)
	var err error
	if steps {
		if id, err = c.Create(ctx, job); err != nil {
			// A job without a document prints nothing
			if ipp.WrongFormat(err) {
				return err
			}
			if errors.Is(err, context.Canceled) {
				return errors.Join(err, s.untried(ctx, j))
			}
			return s.refused(ctx, j, info, err)
		}
	}
	res, err := s.o.DB.Exec(ctx, `UPDATE fax_prints SET state = 'sending', reason = '', job_id = ?, one_step = ?, seen_at = ?, sent_at = ? WHERE id = ? AND state = 'waiting' AND fax_id IS NOT NULL AND printer_id = ?`,
		id, boolInt(!steps), store.TimeValue(s.now()), store.TimeValue(s.now()), j.id, j.printer.Int64)
	if err != nil {
		takeOff(ctx, c, id)
		return errors.Join(err, s.untried(ctx, j))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// The fax was deleted, or got another printer, at this moment
		takeOff(ctx, c, id)
		return s.untried(ctx, j)
	}
	j.state, j.job, j.oneStep, j.seenAt = PrintSending, id, !steps, httpx.TimeOf(s.now())
	j.sentAt = j.seenAt
	j.told, j.was = PrintSending+" ", PrintSending
	s.printed(ctx, j)
	if steps {
		err = c.Send(ctx, id, job)
	} else {
		id, err = c.Print(ctx, job)
	}
	if err == nil {
		j.job, j.state = id, PrintPrinting
		s.printerState(ctx, j.printer.Int64, "")
		return s.keep(ctx, j, "", 2*time.Second)
	}
	var refused *ipp.StatusError
	if errors.As(err, &refused) {
		// A printer that prints while it receives may refuse the rest: because
		// somebody cancelled there, or after some sheets
		var st ipp.Status
		if steps {
			st, _ = c.Status(ctx, id)
			_ = c.Cancel(ctx, id)
		}
		switch {
		case st.Printed:
			return s.end(ctx, j, PrintUnsure, "")
		case st.Cancelled, ipp.IsStatus(err, 0x0508):
			return s.end(ctx, j, PrintFailed, PrintCancelledThere)
		}
		if ipp.WrongFormat(err) {
			j.state, j.job = PrintWaiting, 0
			_, dberr := s.o.DB.Exec(ctx, `UPDATE fax_prints SET state = 'waiting', job_id = 0 WHERE id = ? AND state = 'sending'`, j.id)
			j.was = PrintWaiting
			return errors.Join(dberr, err)
		}
		return s.refused(ctx, j, info, err)
	}
	if ctx.Err() != nil {
		// The next start follows it
		return errors.Join(err, s.untried(ctx, j))
	}
	if !errors.Is(err, ipp.ErrMaybe) {
		// Nothing of the document left the server
		takeOff(ctx, c, id)
		if unreadable(err) {
			return s.end(ctx, j, PrintFailed, PrintNoDocument)
		}
		return s.refused(ctx, j, info, err)
	}
	if unreadable(err) {
		// The pages before the one that does not read may be out
		var st ipp.Status
		if steps {
			st, _ = c.Status(ctx, id)
			_ = c.Cancel(ctx, id)
		}
		if st.Printed || !st.Known {
			return s.end(ctx, j, PrintUnsure, "")
		}
		return s.end(ctx, j, PrintFailed, PrintNoDocument)
	}
	return s.follow(ctx, c, j)
}

// follow asks the printer how far a job is that it has or may have.
func (s *Service) follow(ctx context.Context, c *ipp.Client, j *printJob) error {
	if j.job == 0 {
		if !j.oneStep {
			// Made without an answer, so its document never left
			return s.again(ctx, j)
		}
		id, ok, err := c.FindJob(ctx, j.name)
		if err != nil {
			return s.unanswered(ctx, j, err)
		}
		if !ok {
			return s.end(ctx, j, PrintUnsure, "")
		}
		j.job = id
	}
	st, err := c.Status(ctx, j.job)
	if err != nil {
		return s.unanswered(ctx, j, err)
	}
	info, err := c.Info(ctx)
	if err != nil {
		return s.unanswered(ctx, j, err)
	}
	switch st.State {
	case ipp.StateDone:
		s.printerState(ctx, j.printer.Int64, "")
		return s.end(ctx, j, PrintPrinted, "")
	case ipp.StateEmpty:
		// The document never arrived whole
		if j.state == PrintSending {
			_ = c.Cancel(ctx, j.job)
			// It may print while it receives
			if after, err := c.Status(ctx, j.job); err == nil && after.Printed {
				st.Printed = true
			}
			switch {
			case st.Printed || st.Started && !st.Known:
				return s.end(ctx, j, PrintUnsure, "")
			case j.attempts >= maxGivenUp:
				return s.end(ctx, j, PrintFailed, PrintGaveUp)
			}
			return s.again(ctx, j)
		}
	case ipp.StateStopped:
		switch {
		case st.Cancelled:
			return s.end(ctx, j, PrintFailed, PrintCancelledThere)
		case st.Printed || !st.Known:
			return s.end(ctx, j, PrintUnsure, "")
		case j.attempts >= maxGivenUp:
			return s.end(ctx, j, PrintFailed, PrintGaveUp)
		}
		return s.again(ctx, j)
	case ipp.StateGone:
		// Printers forget a job soon after it came out. It is printed when the
		// printer had it and has not been off since.
		away := s.now().Sub(j.seenAt.Time)
		if j.state == PrintPrinting && (info.RanSince(away) || info.UpTime == 0 && away < 2*time.Minute) {
			s.printerState(ctx, j.printer.Int64, "")
			return s.end(ctx, j, PrintPrinted, "")
		}
		return s.end(ctx, j, PrintUnsure, "")
	}
	j.state = PrintPrinting
	reason := ""
	if info.Stopped {
		reason = reasonOfPrinter(nil, info)
	} else if j.since(s.now()) > printStuck {
		reason = PrintBusy
	}
	s.printerState(ctx, j.printer.Int64, reason)
	pause := 3 * time.Second
	switch age := j.since(s.now()); {
	case age > time.Hour:
		pause = time.Minute
	case age > 2*time.Minute:
		pause = 15 * time.Second
	}
	j.seenAt = httpx.TimeOf(s.now())
	return s.keep(ctx, j, reason, pause)
}

// unanswered keeps a job the printer cannot be asked about now.
func (s *Service) unanswered(ctx context.Context, j *printJob, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	if ipp.IsStatus(err, 0x0501) {
		// It takes jobs and tells nothing about them: taken is printed, a lost
		// answer stays open
		if j.state == PrintPrinting {
			return s.end(ctx, j, PrintPrinted, "")
		}
		return s.end(ctx, j, PrintUnsure, "")
	}
	reason := reasonOfPrinter(err, ipp.Info{})
	s.printerState(ctx, j.printer.Int64, reason)
	return s.keep(ctx, j, reason, printPause(s.now().Sub(j.seenAt.Time)))
}

// again puts a job back that certainly printed nothing.
func (s *Service) again(ctx context.Context, j *printJob) error {
	j.state, j.job, j.oneStep = PrintWaiting, 0, false
	return s.keep(ctx, j, "", 20*time.Second)
}

// hold keeps a job for later and notes what is wrong with its printer.
func (s *Service) hold(ctx context.Context, j *printJob, reason string) error {
	s.printerState(ctx, j.printer.Int64, reason)
	p, err := GetPrinter(ctx, s.o.DB, j.printer.Int64)
	if err != nil {
		return err
	}
	return s.keep(ctx, j, reason, printPause(s.now().Sub(p.ProblemSince.Time)))
}

// keep writes a job that goes on after a pause.
func (s *Service) keep(ctx context.Context, j *printJob, reason string, pause time.Duration) error {
	j.reason = reason
	res, err := s.o.DB.Exec(ctx, `UPDATE fax_prints SET state = ?, reason = ?, job_id = ?, one_step = ?, attempts = ?, seen_at = ?, sent_at = ?, next_at = ? WHERE id = ? AND state = ? AND COALESCE(printer_id, 0) = ?`,
		j.state, reason, j.job, boolInt(j.oneStep), j.attempts, timeOrNil(j.seenAt.Time), timeOrNil(j.sentAt.Time), store.TimeValue(s.now().Add(pause)), j.id, j.was, j.printer.Int64)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	j.was = j.state
	if now := j.state + " " + reason; now != j.told {
		j.told = now
		s.printed(ctx, j)
	}
	return nil
}

// end writes how a print ended, with the audit entry of a fax that came out or
// did not.
func (s *Service) end(ctx context.Context, j *printJob, state, reason string) error {
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(ctx, `UPDATE fax_prints SET state = ?, reason = ?, finished_at = ? WHERE id = ? AND state = ? AND COALESCE(printer_id, 0) = ?`,
			state, reason, store.TimeValue(s.now()), j.id, j.was, j.printer.Int64)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 || !j.fax.Valid || state == PrintCancelled {
			return nil
		}
		f, err := GetFax(ctx, tx, j.fax.Int64)
		if errors.Is(err, ErrFaxNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return endEntry(ctx, tx, j.id, f, state, reason)
	})
	if err == nil {
		s.printed(ctx, j)
	}
	return err
}

// endEntry is the audit entry of a print that ended.
func endEntry(ctx context.Context, tx *store.Tx, id int64, f Fax, state, reason string) error {
	action := "fax.printed"
	if state != PrintPrinted {
		action = "fax.print_failed"
	}
	var name, computer, account string
	if err := tx.QueryRow(ctx, `SELECT x.printer_name, COALESCE(p.computer_name, ''), COALESCE(a.username, '') FROM fax_prints x
		LEFT JOIN fax_printers p ON p.id = x.printer_id LEFT JOIN accounts a ON a.id = p.account_id WHERE x.id = ?`, id).Scan(&name, &computer, &account); err != nil {
		return err
	}
	details := map[string]any{"box": f.BoxName, "printer": name, "pages": f.Pages, "state": state, "error": reason}
	if computer != "" {
		// Whose computer had the pages
		details["computer"], details["account"] = computer, account
	}
	return auditlog.Write(ctx, tx, systemActor, auditlog.Entry{Action: action, TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID, Details: details})
}

// printed tells whoever sees the fax that its print changed.
func (s *Service) printed(ctx context.Context, j *printJob) {
	if !j.fax.Valid {
		return
	}
	if f, err := GetFax(ctx, s.o.DB, j.fax.Int64); err == nil {
		s.Notify(ctx, "print", f)
	}
}

// printerState notes what is wrong with a printer, and gives the reason to the
// faxes that wait behind the first one.
func (s *Service) printerState(ctx context.Context, id int64, reason string) {
	res, err := s.o.DB.Exec(ctx, `UPDATE fax_printers SET problem = ?, problem_since = ? WHERE id = ? AND problem <> ?`,
		reason, timeOrNil(map[bool]time.Time{true: s.now()}[reason != ""]), id, reason)
	if err != nil {
		logging.Logf("fax", "WARN: printer %d: %v", id, err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if _, err := s.o.DB.Exec(ctx, `UPDATE fax_prints SET reason = ? WHERE printer_id = ? AND state = 'waiting'`, reason, id); err != nil {
			logging.Logf("fax", "WARN: printer %d: %v", id, err)
		}
	}
}

// printLimits are the limits of a document to print: a fax with its cover.
var printLimits = document.Limits{MaxPages: 400, MaxPagePixels: document.ReceiveLimits.MaxPagePixels}

// unreadable reports a document that will not read the next time either.
func unreadable(err error) bool {
	return errors.Is(err, document.ErrCorrupt) || errors.Is(err, document.ErrUnsupported) || errors.Is(err, document.ErrTooLarge)
}

// pagesToPrint opens the document of a fax, whose pages are read one at a time,
// dot for dot as they came. A document of another writer (a fax taken back from
// a copy) is drawn into a file first. Call done after the last page.
func (s *Service) pagesToPrint(ctx context.Context, f Fax) (pages document.Pages, done func(), err error) {
	if s.folder(f.file) == "" || !f.HasDocument {
		return nil, nil, ErrNoDocument
	}
	file, err := os.Open(s.document(f.file))
	if errors.Is(err, os.ErrNotExist) {
		// It moved to its drive, or comes back from its copy
		data, derr := s.Document(ctx, f)
		if derr != nil {
			return nil, nil, derr
		}
		if file, err = os.Open(s.document(f.file)); err != nil {
			return s.openPages(ctx, bytes.NewReader(data), int64(len(data)), func() {})
		}
	}
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return s.openPages(ctx, file, info.Size(), func() { file.Close() })
}

func (s *Service) openPages(ctx context.Context, r io.ReaderAt, size int64, done func()) (document.Pages, func(), error) {
	pages, err := document.OpenPDF(r, size, printLimits)
	if err == nil {
		return pages, done, nil
	}
	defer done()
	if !errors.Is(err, document.ErrUnsupported) || s.o.Rasterizer == nil || size > maxUploadBytesLimit {
		return nil, nil, ErrNoDocument
	}
	data := make([]byte, size)
	if _, err := r.ReadAt(data, 0); err != nil && !errors.Is(err, io.EOF) {
		return nil, nil, err
	}
	drawn, err := os.CreateTemp("", "neopbx-print-*.pdf")
	if err != nil {
		return nil, nil, err
	}
	// Gone from the folder at once, and from the disk when it is closed
	_ = os.Remove(drawn.Name())
	const dpi = 204
	w := document.NewPDF(drawn)
	err = s.o.Rasterizer.Rasterize(ctx, data, dpi, printLimits.MaxPages, 40, func(g *document.Gray) error {
		return w.AddPage(document.Fit(g, dpi, document.FineYRes, 1, false))
	})
	if err == nil {
		err = w.Close("Fax", time.Time{})
	}
	if err == nil {
		size, err = drawn.Seek(0, io.SeekEnd)
	}
	if err == nil {
		pages, err = document.OpenPDF(drawn, size, printLimits)
	}
	if err != nil {
		drawn.Close()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, ErrNoDocument
	}
	return pages, func() { drawn.Close() }, nil
}

// reasonOfPrinter is what keeps a printer from printing: an error of the
// connection, or what it says about itself.
func reasonOfPrinter(err error, info ipp.Info) string {
	switch {
	case errors.Is(err, ipp.ErrCertificateChanged):
		return PrintCertificate
	case errors.Is(err, ipp.ErrPlainLogin):
		return PrintPlainLogin
	case errors.Is(err, ipp.ErrLogin), ipp.IsStatus(err, 0x0401, 0x0402, 0x0403):
		return PrintLogin
	case errors.Is(err, ipp.ErrNotPrinter), errors.Is(err, ipp.ErrAddress), errors.Is(err, ipp.ErrLocalPort):
		return PrintNoPrinter
	case errors.Is(err, paper.ErrFormat), ipp.WrongFormat(err):
		return PrintFormat
	case errors.Is(err, ipp.ErrUnreachable):
		return PrintUnreachable
	}
	if r := ipp.ReasonOf(info.Reasons); r != "" {
		return r
	}
	if err != nil {
		return PrintBusy
	}
	return PrintStopped
}

// withPrints sets the newest print of each fax.
func withPrints(ctx context.Context, q store.Querier, faxes []Fax) error {
	if len(faxes) == 0 {
		return nil
	}
	at := map[int64]int{}
	args := make([]any, len(faxes))
	for i := range faxes {
		at[faxes[i].ID], args[i] = i, faxes[i].ID
	}
	rows, err := q.Query(ctx, `SELECT fax_id, state, reason, printer_name, created_at, finished_at FROM fax_prints WHERE id IN
		(SELECT MAX(id) FROM fax_prints WHERE fax_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+`) GROUP BY fax_id)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var p Print
		if err := rows.Scan(&id, &p.State, &p.Reason, &p.PrinterName, &p.CreatedAt, &p.FinishedAt); err != nil {
			return err
		}
		faxes[at[id]].Print = &p
	}
	return rows.Err()
}

// PrintersInTrouble are the printers with a problem for longer than since while
// faxes wait for them: those of computers that somebody has to look after first,
// then the longest.
func PrintersInTrouble(ctx context.Context, q store.Querier, since time.Time) ([]Printer, error) {
	all, _, err := ListPrinters(ctx, q, PrinterFilter{Scope: access.Scope{All: true}}, 1000, 0)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(p Printer) bool { return p.Problem == "" || p.Waiting == 0 || p.ProblemSince.After(since) })
	slices.SortStableFunc(all, func(a, b Printer) int {
		if gone := boolInt(b.Problem == PrintComputerGone) - boolInt(a.Problem == PrintComputerGone); gone != 0 {
			return gone
		}
		return a.ProblemSince.Compare(b.ProblemSince.Time)
	})
	return all, nil
}

// PrintersLeft are the printers of computers whose account was deleted while
// boxes still print there.
func PrintersLeft(ctx context.Context, q store.Querier) ([]Printer, error) {
	all, _, err := ListPrinters(ctx, q, PrinterFilter{Scope: access.Scope{All: true}}, 1000, 0)
	return slices.DeleteFunc(all, func(p Printer) bool { return p.computerID == "" || p.accountID != 0 || p.Boxes == 0 }), err
}

// OldestPrint is the fax that waits longest at a printer, or that its computer
// has; 0 for none, or one of a person's own box, which only they open.
func OldestPrint(ctx context.Context, q store.Querier, printer int64) (int64, error) {
	var id sql.NullInt64
	err := q.QueryRow(ctx, `SELECT x.fax_id FROM fax_prints x JOIN faxes f ON f.id = x.fax_id JOIN fax_boxes b ON b.id = f.box_id
		WHERE x.printer_id = ? AND x.state IN ('waiting', 'sending', 'printing') AND b.kind <> 'user' ORDER BY x.id LIMIT 1`, printer).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	return id.Int64, err
}

// BoxOn is the first box that prints on a printer; 0 for none.
func BoxOn(ctx context.Context, q store.Querier, printer int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM fax_boxes WHERE printer_id = ? ORDER BY id LIMIT 1`, printer).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	return id, err
}
