package fax

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// Printers of a computer (docs/fax.md, Through a computer): a server that
// reaches no printer hands its faxes to the desktop app of a computer that
// does. The app reports in one request which printers the computer has and how
// far the jobs are that it holds, and the answer names what to print. The
// app writes a job down before the computer's print system gets it, so an answer
// that repeats a job prints it once.

// Computer is what the desktop app of a computer reports.
type Computer struct {
	// ID is the app's own, made with its list of jobs: a computer that lost
	// the list is a new one.
	ID   string
	Name string
	// AccountID is the person signed in on it.
	AccountID int64
	// Departments are the departments whose boxes may use its printers, none for
	// all. A new printer is for the first.
	Departments []int64
	Printers    []ComputerPrinter
	Jobs        []ComputerJob
	// Held are jobs the computer's list has without an end, also those nobody
	// follows now.
	Held []string
}

// ComputerAnswer is what a computer shall do.
type ComputerAnswer struct {
	// Jobs are the faxes to print.
	Jobs []ComputerWork `json:"jobs"`
	// Drop are jobs the computer has that are not to be printed any more: the
	// fax was deleted, or it is printed elsewhere.
	Drop []string `json:"drop"`
	// Refused are the printers, as people see them, that an administrator
	// deleted: they are offered again once the person there switches the
	// printers off and on.
	Refused []string `json:"refused"`
}

// ComputerPrinter is a printer of the computer by the name its system knows.
type ComputerPrinter struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Model string `json:"model"`
}

// ComputerJob is how far a job is that the computer took.
type ComputerJob struct {
	ID string `json:"id"`
	// State is printing, printed, failed or unsure.
	State  string `json:"state"`
	Reason string `json:"reason"`
}

// ComputerWork is a fax for the computer to print.
type ComputerWork struct {
	ID       string `json:"id"`
	Printer  string `json:"printer"`
	TwoSided bool   `json:"two_sided"`
	Copies   int    `json:"copies"`
}

// PrintComputerOff: the computer with the printer is off, or the app is not
// running on it; PrintComputerGone: for over computerGone. PrintMissing: the
// computer has the printer no more.
const (
	PrintComputerOff  = "computer_off"
	PrintComputerGone = "computer_gone"
	PrintMissing      = "missing"
)

// ErrComputerInvalid refuses a report that does not read, ErrComputerNotFound a
// computer another account reports, or a job it does not have.
var (
	ErrComputerInvalid  = problem(http.StatusUnprocessableEntity, "fax_computer_invalid")
	ErrComputerNotFound = problem(http.StatusNotFound, "fax_computer_not_found")
)

const (
	maxComputerPrinters = 50
	maxComputerJobs     = 500
	// computerAway is how long after its last report a computer counts as
	// off; the app reports every minute.
	computerAway = 3 * time.Minute
	// computerGone is after how long somebody has to look after its faxes.
	computerGone = 24 * time.Hour
)

var reComputer = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (c Computer) check() bool {
	if !reComputer.MatchString(c.ID) || !checkText(c.Name, 80, true) || len(c.Printers) > maxComputerPrinters || len(c.Jobs) > maxComputerJobs || len(c.Held) > maxComputerJobs {
		return false
	}
	seen := map[string]bool{}
	for _, p := range c.Printers {
		if !checkText(p.Name, 200, true) || !checkText(p.Label, 80, true) || !checkText(p.Model, 120, false) || seen[p.Name] {
			return false
		}
		seen[p.Name] = true
	}
	for _, j := range c.Jobs {
		if _, _, ok := parseJob(j.ID); !ok || !slices.Contains([]string{PrintPrinting, PrintPrinted, PrintFailed, PrintUnsure}, j.State) || !knownReason(j.Reason) {
			return false
		}
	}
	return !slices.ContainsFunc(c.Held, func(id string) bool { _, _, ok := parseJob(id); return !ok })
}

// jobName is the id a computer knows a print by. The number alone comes again:
// on another phone system, and on this one after a backup was restored. A
// computer that printed the other fax would call this one printed.
func jobName(j printJob) string {
	return idText(j.id) + "-" + j.name[strings.LastIndexByte(j.name, ' ')+1:]
}

var reJobName = regexp.MustCompile(`^([0-9]{1,19})-([0-9a-f]{12})$`)

func parseJob(name string) (id int64, token string, ok bool) {
	m := reJobName.FindStringSubmatch(name)
	if m == nil {
		return 0, "", false
	}
	id, ok = parseID(m[1])
	return id, m[2], ok
}

// knownReason: a computer names a reason of the list or none, so nothing it
// sends is shown as it came.
func knownReason(r string) bool {
	return slices.Contains([]string{"", PrintUnreachable, PrintNoPaper, PrintJam, PrintNoToner, PrintOpen, PrintStopped, PrintBusy, PrintFormat, PrintGaveUp,
		PrintCancelledThere, PrintNoDocument, PrintMissing}, r)
}

// ReportComputer takes the report of a computer's app: it keeps the list of its
// printers, notes how its jobs went and answers what the computer shall
// print. A job stays in the answer until the computer reports it. added runs in
// the transaction with the names of the printers that are new.
func (s *Service) ReportComputer(ctx context.Context, c Computer, added func(tx *store.Tx, names []string) error) (ComputerAnswer, error) {
	out := ComputerAnswer{Jobs: []ComputerWork{}, Drop: []string{}, Refused: []string{}}
	if !c.check() {
		return out, ErrComputerInvalid
	}
	now := s.now()
	known := map[string]int64{}
	first := int64(0)
	if len(c.Departments) > 0 {
		first = c.Departments[0]
	}
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		clear(known)
		out.Refused = []string{}
		// Only this account's: what another one offered here, also one that was
		// deleted, stays as it is
		rows, err := tx.Query(ctx, `SELECT id, system_name FROM fax_printers WHERE computer_id = ? AND account_id = ?`, c.ID, c.AccountID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return err
			}
			known[name] = id
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		at := store.TimeValue(now)
		if err := keepToDepartments(ctx, tx, c, now); err != nil {
			return err
		}
		var names []string
		refused, err := refusedPrinters(ctx, tx, c)
		if err != nil {
			return err
		}
		for _, p := range c.Printers {
			if refused[p.Name] {
				out.Refused = append(out.Refused, p.Label)
				continue
			}
			if id, ok := known[p.Name]; ok {
				if _, err := tx.Exec(ctx, `UPDATE fax_printers SET computer_name = ?, model = ?, seen_at = ? WHERE id = ?`, c.Name, p.Model, at, id); err != nil {
					return err
				}
				continue
			}
			id, err := tx.Insert(ctx, `INSERT INTO fax_printers (name, department_id, host, port, path, model, computer_id, computer_name, system_name, account_id,
				seen_at, created_at, updated_at) VALUES (?, ?, '', 0, '', ?, ?, ?, ?, ?, ?, ?, ?)`, p.Label, extensionValue(orNil(first)), p.Model, c.ID, c.Name, p.Name, c.AccountID, at, at, at)
			if err != nil {
				return err
			}
			known[p.Name] = id
			names = append(names, p.Label)
		}
		if len(names) > 0 {
			if err := added(tx, names); err != nil {
				return err
			}
		}
		for name, id := range known {
			if slices.ContainsFunc(c.Printers, func(p ComputerPrinter) bool { return p.Name == name }) {
				continue
			}
			// Gone from the computer: it goes from the list too, unless a box
			// prints on it
			res, err := tx.Exec(ctx, `DELETE FROM fax_printers WHERE id = ? AND NOT EXISTS (SELECT 1 FROM fax_boxes b WHERE b.printer_id = fax_printers.id)`, id)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				delete(known, name)
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	multi, err := access.MultiCompany(ctx, s.o.DB)
	if err != nil {
		return out, err
	}
	if err := s.endUnserved(ctx, c, multi); err != nil {
		return out, err
	}
	reported := map[int64]bool{}
	for _, r := range c.Jobs {
		id, _, _ := parseJob(r.ID)
		j, err := s.computerJob(ctx, c, r.ID)
		if isNoRows(err) {
			// Ended or deleted meanwhile
			if r.State == PrintPrinting {
				out.Drop = append(out.Drop, r.ID)
			}
			continue
		}
		if err != nil {
			return out, err
		}
		reported[id] = true
		if err := s.computerReport(ctx, &j, r); err != nil {
			return out, err
		}
	}
	for name, id := range known {
		problem := ""
		if !slices.ContainsFunc(c.Printers, func(p ComputerPrinter) bool { return p.Name == name }) {
			problem = PrintMissing
		}
		s.computerState(ctx, id, problem)
	}
	for _, id := range c.Held {
		if slices.ContainsFunc(c.Jobs, func(j ComputerJob) bool { return j.ID == id }) {
			continue
		}
		if _, err := s.computerJob(ctx, c, id); isNoRows(err) {
			out.Drop = append(out.Drop, id)
		} else if err != nil {
			return out, err
		}
	}
	work, err := s.computerWork(ctx, c, multi, reported)
	if err == nil {
		out.Jobs = work
	}
	return out, err
}

// refusedPrinters are the printers of a computer an administrator deleted,
// whoever had offered them.
func refusedPrinters(ctx context.Context, q store.Querier, c Computer) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT system_name FROM fax_printer_refusals WHERE computer_id = ?`, c.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}

// RefusePrinter keeps a printer of a computer that an administrator deletes from
// coming back with the computer's next report; call it before DeletePrinter.
func RefusePrinter(ctx context.Context, tx *store.Tx, p Printer, now time.Time) error {
	if p.computerID == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO fax_printer_refusals (computer_id, system_name, created_at)
		SELECT computer_id, system_name, ? FROM fax_printers WHERE id = ? ON CONFLICT DO NOTHING`, store.TimeValue(now), p.ID)
	return err
}

// leaveComputers keeps the printers of a deleted account's computers that boxes
// print on, as ones whose computer is off, and says so in the audit log. The
// others go.
func leaveComputers(ctx context.Context, tx *store.Tx, account int64) error {
	now := time.Now()
	rows, err := tx.Query(ctx, `SELECT id FROM fax_printers WHERE account_id = ? AND computer_id <> '' ORDER BY id`, account)
	if err != nil {
		return err
	}
	ids, err := idsOf(rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		p, err := GetPrinter(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.Boxes == 0 {
			if err := DeletePrinter(ctx, tx, id, now); err != nil {
				return err
			}
			continue
		}
		var person string
		if err := tx.QueryRow(ctx, `SELECT username FROM accounts WHERE id = ?`, account).Scan(&person); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE fax_printers SET problem = ?, problem_since = ? WHERE id = ?`, PrintComputerOff, store.TimeValue(now), id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE fax_prints SET reason = ? WHERE printer_id = ? AND state = 'waiting'`, PrintComputerOff, id); err != nil {
			return err
		}
		e := auditlog.Entry{Action: "fax_printer.computer_left", TargetType: "fax_printer", TargetID: idText(id),
			Details: map[string]any{"name": p.Name, "computer": p.Computer, "account": person, "boxes": p.Boxes, "waiting": p.Waiting}}
		if p.DepartmentID != nil {
			e.DepartmentID = *p.DepartmentID
		}
		if err := auditlog.Write(ctx, tx, systemActor, e); err != nil {
			return err
		}
	}
	return nil
}

// keepToDepartments takes the printers of a computer from the boxes its person
// may not serve any more: whoever goes to another company, or is no
// administrator of the server any more, gets no further fax of the old boxes.
func keepToDepartments(ctx context.Context, tx *store.Tx, c Computer, now time.Time) error {
	if len(c.Departments) == 0 {
		return nil
	}
	in, may := access.Scope{IDs: c.Departments}.SQL("department_id")
	rows, err := tx.Query(ctx, `SELECT id FROM fax_printers WHERE computer_id = ? AND account_id = ? AND (department_id IS NULL OR NOT (`+in+`))`, append([]any{c.ID, c.AccountID}, may...)...)
	if err != nil {
		return err
	}
	ids, err := idsOf(rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE fax_printers SET department_id = ? WHERE id = ?`, c.Departments[0], id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM fax_boxes WHERE printer_id = ? AND department_id <> ?`, id, c.Departments[0])
		if err != nil {
			return err
		}
		boxes, err := idsOf(rows)
		if err != nil {
			return err
		}
		for _, box := range boxes {
			var dept int64
			if err := tx.QueryRow(ctx, `SELECT department_id FROM fax_boxes WHERE id = ?`, box).Scan(&dept); err != nil {
				return err
			}
			if err := clearPrinter(ctx, tx, box, dept, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// serves reports whether a computer may have a fax of a department on one of its
// printers now, whatever was true when the print was asked for.
func (c Computer) serves(multi bool, printer *int64, department int64) bool {
	return !multi || (printer == nil || *printer == department) && (len(c.Departments) == 0 || slices.Contains(c.Departments, department))
}

// endUnserved ends the prints of a computer whose fax it may not have any more:
// what waits is not printed, what it got already may be on paper.
func (s *Service) endUnserved(ctx context.Context, c Computer, multi bool) error {
	if !multi {
		return nil
	}
	rows, err := s.o.DB.Query(ctx, `SELECT x.id, x.job_name, p.department_id, f.department_id FROM fax_prints x JOIN fax_printers p ON p.id = x.printer_id JOIN faxes f ON f.id = x.fax_id
		WHERE p.computer_id = ? AND p.account_id = ? AND x.state IN ('waiting', 'sending', 'printing') ORDER BY x.id`, c.ID, c.AccountID)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var j printJob
		var printer *int64
		var department int64
		if err := rows.Scan(&j.id, &j.name, &printer, &department); err != nil {
			rows.Close()
			return err
		}
		if !c.serves(multi, printer, department) {
			names = append(names, jobName(j))
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, name := range names {
		j, err := s.computerJob(ctx, c, name)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		state, reason := PrintFailed, PrintOther
		if j.state != PrintWaiting {
			state, reason = PrintUnsure, ""
		}
		if err := s.end(ctx, &j, state, reason); err != nil {
			return err
		}
	}
	return nil
}

func idsOf(rows *sql.Rows) ([]int64, error) {
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func orNil(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

// computerState sets or lifts what the server itself knows of a computer's
// printer. What a job said of paper or toner stays until a job says otherwise.
func (s *Service) computerState(ctx context.Context, id int64, problem string) {
	p, err := GetPrinter(ctx, s.o.DB, id)
	if err != nil || problem == "" && p.Problem != PrintComputerOff && p.Problem != PrintComputerGone && p.Problem != PrintMissing {
		return
	}
	s.printerState(ctx, id, problem)
}

func (s *Service) computerJob(ctx context.Context, c Computer, name string) (printJob, error) {
	id, _, _ := parseJob(name)
	j, err := scanPrint(s.o.DB.QueryRow(ctx, `SELECT `+printColumns+` FROM fax_prints WHERE id = ? AND fax_id IS NOT NULL AND state IN ('waiting', 'sending', 'printing')
		AND printer_id IN (SELECT id FROM fax_printers WHERE computer_id = ? AND account_id = ?)`, id, c.ID, c.AccountID))
	if err == nil && jobName(j) != name {
		return j, sql.ErrNoRows
	}
	return j, err
}

// computerReport writes how far a job is that the computer holds.
func (s *Service) computerReport(ctx context.Context, j *printJob, r ComputerJob) error {
	j.seenAt = httpx.TimeOf(s.now())
	if r.State == PrintPrinting {
		s.printerState(ctx, j.printer.Int64, r.Reason)
		j.state = PrintPrinting
		return s.keep(ctx, j, r.Reason, time.Minute)
	}
	if r.State == PrintPrinted {
		s.printerState(ctx, j.printer.Int64, "")
	}
	return s.end(ctx, j, r.State, r.Reason)
}

// computerWork are the jobs a computer has not reported yet, one for each
// printer. They count as with the computer from here on. A fax the computer may
// not have is never among them.
func (s *Service) computerWork(ctx context.Context, c Computer, multi bool, reported map[int64]bool) ([]ComputerWork, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT x.id, x.printer_id, x.job_name, p.system_name, p.two_sided, p.copies, p.department_id, f.department_id
		FROM fax_prints x JOIN fax_printers p ON p.id = x.printer_id JOIN faxes f ON f.id = x.fax_id
		WHERE p.computer_id = ? AND p.account_id = ? AND x.state IN ('waiting', 'sending', 'printing') AND p.problem <> ? ORDER BY x.printer_id, x.id`, c.ID, c.AccountID, PrintMissing)
	if err != nil {
		return nil, err
	}
	out := []ComputerWork{}
	last := int64(0)
	for rows.Next() {
		var j printJob
		var printer int64
		var w ComputerWork
		var two int
		var printerDept *int64
		var department int64
		if err := rows.Scan(&j.id, &printer, &j.name, &w.Printer, &two, &w.Copies, &printerDept, &department); err != nil {
			rows.Close()
			return nil, err
		}
		if !c.serves(multi, printerDept, department) {
			continue
		}
		first := printer != last
		if last = printer; !first || reported[j.id] {
			continue
		}
		w.ID, w.TwoSided = jobName(j), two != 0
		out = append(out, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, w := range out {
		j, err := s.computerJob(ctx, c, w.ID)
		if err != nil {
			continue
		}
		if j.state == PrintWaiting {
			j.sentAt = httpx.TimeOf(s.now())
		}
		j.state, j.seenAt = PrintSending, httpx.TimeOf(s.now())
		if err := s.keep(ctx, &j, "", computerAway); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ComputerDocument is the document of a job a computer got, while it may have
// the fax. A fax without a document that reads ends there: the faxes behind it
// wait for it.
func (s *Service) ComputerDocument(ctx context.Context, c Computer, job string) ([]byte, error) {
	id, _, ok := parseJob(job)
	if !ok {
		return nil, ErrComputerNotFound
	}
	multi, err := access.MultiCompany(ctx, s.o.DB)
	if err != nil {
		return nil, err
	}
	var printer *int64
	var department int64
	err = s.o.DB.QueryRow(ctx, `SELECT p.department_id, f.department_id FROM fax_prints x JOIN fax_printers p ON p.id = x.printer_id JOIN faxes f ON f.id = x.fax_id
		WHERE x.id = ? AND p.computer_id = ? AND p.account_id = ?`, id, c.ID, c.AccountID).Scan(&printer, &department)
	if isNoRows(err) || err == nil && !c.serves(multi, printer, department) {
		return nil, ErrComputerNotFound
	}
	if err != nil {
		return nil, err
	}
	j, err := s.computerJob(ctx, c, job)
	if isNoRows(err) || err == nil && j.state == PrintWaiting {
		return nil, ErrComputerNotFound
	}
	if err != nil {
		return nil, err
	}
	f, err := GetFax(ctx, s.o.DB, j.fax.Int64)
	if errors.Is(err, ErrFaxNotFound) {
		return nil, ErrComputerNotFound
	}
	if err != nil {
		return nil, err
	}
	data, err := s.Document(ctx, f)
	if errors.Is(err, ErrNoDocument) {
		return nil, errors.Join(s.end(ctx, &j, PrintFailed, PrintNoDocument), ErrComputerNotFound)
	}
	if err != nil {
		return nil, err
	}
	if _, err := document.OpenPDF(bytes.NewReader(data), int64(len(data)), printLimits); !errors.Is(err, document.ErrUnsupported) {
		return data, nil
	}
	// The computer reads our own PDF only; another writer's is drawn here
	pages, done, err := s.pagesToPrint(ctx, f)
	if errors.Is(err, ErrNoDocument) {
		return nil, errors.Join(s.end(ctx, &j, PrintFailed, PrintNoDocument), ErrComputerNotFound)
	}
	if err != nil {
		return nil, err
	}
	defer done()
	var drawn bytes.Buffer
	w := document.NewPDF(&drawn)
	for i := range pages.Len() {
		pg, err := pages.Page(i)
		if err == nil {
			err = w.AddPage(pg)
		}
		if err != nil {
			return nil, err
		}
	}
	err = w.Close("Fax", time.Time{})
	return drawn.Bytes(), err
}

// RemoveComputer takes a computer's printers out of the list.
func RemoveComputer(ctx context.Context, tx *store.Tx, computer string, account int64, now time.Time) (int, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM fax_printers WHERE computer_id = ? AND computer_id <> '' AND account_id = ?`, computer, account)
	if err != nil {
		return 0, err
	}
	ids, err := idsOf(rows)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := DeletePrinter(ctx, tx, id, now); err != nil {
			return 0, err
		}
	}
	// Switched on again, the person offers all of them by hand
	if _, err := tx.Exec(ctx, `DELETE FROM fax_printer_refusals WHERE computer_id = ?`, computer); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// onComputer moves a print on a computer's printer: the app takes it with its
// next report, which a message brings at once.
func (s *Service) onComputer(ctx context.Context, p Printer, j *printJob) error {
	if !j.fax.Valid && j.state != PrintWaiting {
		// The computer may be printing it; its report finds the job gone and
		// takes it back, so it is asked for one now
		_, err := s.o.DB.Exec(ctx, `DELETE FROM fax_prints WHERE id = ?`, j.id)
		s.askComputer(p)
		return err
	}
	if !j.fax.Valid {
		return s.takeBack(ctx, nil, *j)
	}
	if j.since(s.now()) > printWait {
		if j.state == PrintWaiting {
			return s.end(ctx, j, PrintFailed, PrintTooLate)
		}
		return s.end(ctx, j, PrintUnsure, "")
	}
	reason := p.Problem
	switch away := s.now().Sub(p.SeenAt.Time); {
	case away > computerGone:
		reason = PrintComputerGone
		s.printerState(ctx, p.ID, reason)
	case away > computerAway:
		reason = PrintComputerOff
		s.printerState(ctx, p.ID, reason)
	case j.state == PrintWaiting:
		s.askComputer(p)
	}
	return s.keep(ctx, j, reason, time.Minute)
}

// askComputer makes the app of a printer's computer report now.
func (s *Service) askComputer(p Printer) {
	if s.o.Bus != nil && p.accountID != 0 {
		live.PublishFaxPrintWaiting(s.o.Bus, p.accountID, p.computerID)
	}
}

// ComputerDepartments are the departments whose boxes may use the printers of an
// account's computer: all (none named) for who changes the server's fax settings,
// else in multi-company mode those whose boxes the account edits.
func ComputerDepartments(ctx context.Context, q store.Querier, server bool, edit access.Scope) ([]int64, error) {
	multi, err := access.MultiCompany(ctx, q)
	if err != nil || server || !multi || edit.All {
		return nil, err
	}
	return edit.IDs, nil
}
