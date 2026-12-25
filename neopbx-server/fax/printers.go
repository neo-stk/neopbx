package fax

import (
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/paper"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

// Printer is a printer of the network received faxes are printed on
// (docs/fax.md, Printing). Only who edits the fax settings sets one up; a box
// picks one of them.
type Printer struct {
	ID   int64  `json:"id,string"`
	Name string `json:"name"`
	// DepartmentID is the department whose boxes may print on it, null for
	// all. It counts in multi-company mode.
	DepartmentID *int64 `json:"department_id,string"`
	// Address is where the server reaches it, as an IPP address.
	Address string `json:"address"`
	// Username is its login, "" for none; the password never leaves the
	// server.
	Username    string `json:"username"`
	PasswordSet bool   `json:"password_set"`
	// Model is the make and model it names.
	Model    string `json:"model"`
	TwoSided bool   `json:"two_sided"`
	Copies   int    `json:"copies"`
	// Problem is why it does not print now (the reasons of Print), "" for
	// nothing, since ProblemSince.
	Problem      string     `json:"problem"`
	ProblemSince httpx.Time `json:"problem_since"`
	// Waiting counts the faxes that wait for it, Boxes the boxes that print on
	// it.
	Waiting int `json:"waiting"`
	// Computer is the computer whose desktop app prints on it, "" for a
	// printer the server reaches itself; SeenAt is the app's last report.
	Computer  string     `json:"computer"`
	SeenAt    httpx.Time `json:"seen_at"`
	Boxes     int        `json:"boxes"`
	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`

	at     ipp.Address
	sealed string

	computerID string
	accountID  int64
}

// MaxCopies is the most copies of a fax a printer makes.
const MaxCopies = 10

// The refusals of printers and of printing.
var (
	ErrPrinterNotFound    = problem(http.StatusNotFound, "fax_printer_not_found")
	ErrPrinterInvalid     = problem(http.StatusUnprocessableEntity, "fax_printer_invalid")
	ErrPrinterAddress     = problem(http.StatusUnprocessableEntity, "fax_printer_address_invalid")
	ErrPrinterUnreachable = problem(http.StatusUnprocessableEntity, "fax_printer_unreachable")
	ErrPrinterNone        = problem(http.StatusUnprocessableEntity, "fax_printer_none_there")
	ErrPrinterLogin       = problem(http.StatusUnprocessableEntity, "fax_printer_login_refused")
	// ErrPrinterPlainLogin refuses a printer that takes the password only
	// unencrypted, unless its address says so (ipp://, http://).
	ErrPrinterPlainLogin = problem(http.StatusUnprocessableEntity, "fax_printer_plain_login")
	// ErrPrinterLocalPort refuses a port of the server itself that is not
	// CUPS's.
	ErrPrinterLocalPort = problem(http.StatusUnprocessableEntity, "fax_printer_local_port")
	ErrPrinterFormat    = problem(http.StatusUnprocessableEntity, "fax_printer_format")
	ErrPrinterPassword  = problem(http.StatusUnprocessableEntity, "fax_printer_password_required")
	// ErrPrinterOnComputer refuses what only a printer the server reaches
	// itself has: an address, a login, a test page, a certificate.
	ErrPrinterOnComputer = problem(http.StatusConflict, "fax_printer_on_computer")
	// ErrPrinterInUse refuses giving a printer to one department while boxes
	// of others print on it.
	ErrPrinterInUse = problem(http.StatusConflict, "fax_printer_in_use")
	// ErrPrinterOther refuses a box a printer of another department.
	ErrPrinterOther = problem(http.StatusUnprocessableEntity, "fax_printer_other_department")
	// ErrNoPrinter refuses printing a fax of a box without a printer.
	ErrNoPrinter = problem(http.StatusConflict, "fax_no_printer")
	// ErrStillPrinting refuses printing a fax on another printer while one has
	// it.
	ErrStillPrinting = problem(http.StatusConflict, "fax_still_printing")
	// ErrNotPrintable refuses printing a fax without pages.
	ErrNotPrintable = problem(http.StatusConflict, "fax_not_printable")
)

// printerColumns are the columns of a printer p. boxes and faxes are the
// conditions on what is counted: the fax boxes b and the faxes f.
func printerColumns(boxes, faxes string) string {
	return `p.id, p.name, p.department_id, p.host, p.port, p.path, p.tls, p.plain_login, p.pin, p.username, p.password_sealed, p.model, p.two_sided,
	p.copies, p.problem, p.problem_since, p.created_at, p.updated_at, p.computer_id, p.computer_name, p.account_id, p.seen_at,
	(SELECT COUNT(*) FROM fax_prints x JOIN faxes f ON f.id = x.fax_id WHERE x.printer_id = p.id AND x.state IN ('waiting', 'sending', 'printing') AND ` + faxes + `),
	(SELECT COUNT(*) FROM fax_boxes b WHERE b.printer_id = p.id AND ` + boxes + `)`
}

func scanPrinter(s interface{ Scan(...any) error }) (Printer, error) {
	var p Printer
	var dept, account sql.NullInt64
	var tls, plain, two int
	err := s.Scan(&p.ID, &p.Name, &dept, &p.at.Host, &p.at.Port, &p.at.Path, &tls, &plain, &p.at.Pin, &p.Username, &p.sealed, &p.Model, &two,
		&p.Copies, &p.Problem, &p.ProblemSince, &p.CreatedAt, &p.UpdatedAt,
		&p.computerID, &p.Computer, &account, &p.SeenAt, &p.Waiting, &p.Boxes)
	if dept.Valid {
		p.DepartmentID = &dept.Int64
	}
	p.at.TLS, p.at.Plain, p.TwoSided = tls != 0, plain != 0, two != 0
	p.at.User = p.Username
	if p.PasswordSet, p.accountID = p.sealed != "", account.Int64; p.computerID == "" {
		p.Address = showAddress(p.at)
	}
	return p, err
}

// showAddress is a printer's address as the settings show it. One without
// encryption that nobody entered as such has no scheme: with ipp:// in front it
// says that a password may go there unencrypted.
func showAddress(a ipp.Address) string {
	if a.TLS || a.Plain {
		return a.URI()
	}
	return strings.TrimPrefix(a.URI(), "ipp://")
}

// PrinterFilter narrows a list of printers: Scope to those the boxes of its
// departments may print on.
type PrinterFilter struct{ Scope access.Scope }

// ListPrinters lists the printers by name.
func ListPrinters(ctx context.Context, q store.Querier, f PrinterFilter, limit, offset int) ([]Printer, int, error) {
	cond, args := f.Scope.SQL("p.department_id")
	if !f.Scope.All {
		multi, err := access.MultiCompany(ctx, q)
		if err != nil {
			return nil, 0, err
		}
		if cond = "(p.department_id IS NULL OR " + cond + ")"; !multi {
			cond, args = "1 = 1", nil
		}
	}
	// A printer of several companies tells each only of its own faxes
	faxes, count := f.Scope.SQL("f.department_id")
	boxes, more := f.Scope.SQL("b.department_id")
	args = append(append(count, more...), args...)
	rows, err := q.Query(ctx, `SELECT `+printerColumns(boxes, faxes)+` FROM fax_printers p WHERE `+cond, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	all := []Printer{}
	for rows.Next() {
		p, err := scanPrinter(rows)
		if err != nil {
			return nil, 0, err
		}
		all = append(all, p)
	}
	// The same order on both databases (#1515)
	slices.SortFunc(all, func(a, b Printer) int {
		if c := strings.Compare(sortName(a.Name), sortName(b.Name)); c != 0 {
			return c
		}
		return int(a.ID - b.ID)
	})
	return all[min(offset, len(all)):min(offset+limit, len(all))], len(all), rows.Err()
}

// PrintersFor answers how many printers the boxes of a department may use, by
// the rule of checkBoxPrinter.
func PrintersFor(ctx context.Context, q store.Querier) (func(department int64) int, error) {
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT COALESCE(department_id, 0), COUNT(*) FROM fax_printers GROUP BY department_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all, of := 0, map[int64]int{}
	for rows.Next() {
		var department int64
		var n int
		if err := rows.Scan(&department, &n); err != nil {
			return nil, err
		}
		if all += n; multi {
			of[department] = n
		}
	}
	return func(department int64) int {
		if !multi {
			return all
		}
		return of[0] + of[department]
	}, rows.Err()
}

// PrinterChoice is a printer to print a fax on, by name only: who reads the
// fax picks it, and learns nothing else of it.
type PrinterChoice struct {
	ID   int64  `json:"id,string"`
	Name string `json:"name"`
}

// OtherPrinters are the printers a fax can be printed on now instead: those its
// box may use, without the ones in trouble or on a computer that is off and the
// one that has the fax or would print it anyway.
func (s *Service) OtherPrinters(ctx context.Context, f Fax, b Box) ([]PrinterChoice, error) {
	q := s.o.DB
	var has sql.NullInt64
	err := q.QueryRow(ctx, `SELECT printer_id FROM fax_prints WHERE fax_id = ? AND state IN ('waiting', 'sending', 'printing') ORDER BY id DESC LIMIT 1`, f.ID).Scan(&has)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if !has.Valid && b.PrinterID != nil {
		has = sql.NullInt64{Int64: *b.PrinterID, Valid: true}
	}
	all, _, err := ListPrinters(ctx, q, PrinterFilter{Scope: access.Scope{IDs: []int64{f.DepartmentID}}}, maxChoice, 0)
	if err != nil {
		return nil, err
	}
	out := []PrinterChoice{}
	for _, p := range all {
		// A computer without a fax to print has no problem noted while it is off
		off := p.computerID != "" && s.now().Sub(p.SeenAt.Time) > computerAway
		if p.Problem == "" && !off && (!has.Valid || p.ID != has.Int64) {
			out = append(out, PrinterChoice{ID: p.ID, Name: p.Name})
		}
	}
	return out, nil
}

// maxChoice is how many printers a person picks from.
const maxChoice = 500

// GetPrinter reads a printer.
func GetPrinter(ctx context.Context, q store.Querier, id int64) (Printer, error) {
	p, err := scanPrinter(q.QueryRow(ctx, `SELECT `+printerColumns("1 = 1", "1 = 1")+` FROM fax_printers p WHERE p.id = ?`, id))
	if isNoRows(err) {
		return p, ErrPrinterNotFound
	}
	return p, err
}

// PrinterInput is what an administrator enters; nil keeps what is stored.
type PrinterInput struct {
	Name *string
	// Address is a name or IP address, or a whole address.
	Address  *string
	Username *string
	Password *string
	// DepartmentID is 0 for all departments.
	DepartmentID *int64
	TwoSided     *bool
	Copies       *int
}

// findError is why no printer was found at an address, as a refusal.
func findError(err error) error {
	switch {
	case errors.Is(err, ipp.ErrInvalid), errors.Is(err, ipp.ErrAddress):
		return ErrPrinterAddress
	case errors.Is(err, ipp.ErrPlainLogin):
		return ErrPrinterPlainLogin
	case errors.Is(err, ipp.ErrLocalPort):
		return ErrPrinterLocalPort
	case errors.Is(err, ipp.ErrLogin):
		return ErrPrinterLogin
	case errors.Is(err, ipp.ErrUnreachable), errors.Is(err, context.DeadlineExceeded):
		return ErrPrinterUnreachable
	case errors.Is(err, ipp.ErrNotPrinter):
		return ErrPrinterNone
	}
	return err
}

// findWait is how long looking for a printer at an address may take.
const findWait = 25 * time.Second

// PreparePrinter applies what an administrator entered to a printer (a new one
// has ID 0) and, for a new address or login, asks the printer there: the
// server finds the port and the path and trusts the certificate it sees. It
// writes nothing.
func (s *Service) PreparePrinter(ctx context.Context, p Printer, in PrinterInput) (Printer, error) {
	fresh := p.ID == 0
	if p.computerID != "" && (in.Address != nil && *in.Address != "" || in.Username != nil && *in.Username != "" || in.Password != nil && *in.Password != "") {
		return p, ErrPrinterOnComputer
	}
	if fresh {
		p.Copies = 1
	}
	if in.TwoSided != nil {
		p.TwoSided = *in.TwoSided
	}
	if in.Copies != nil {
		p.Copies = *in.Copies
	}
	if in.DepartmentID != nil {
		if p.DepartmentID = nil; *in.DepartmentID != 0 {
			p.DepartmentID = in.DepartmentID
		}
	}
	if in.Name != nil {
		p.Name = strings.TrimSpace(*in.Name)
	}
	if p.Copies < 1 || p.Copies > MaxCopies || !checkText(p.Name, 80, false) {
		return p, ErrPrinterInvalid
	}
	if p.computerID != "" {
		if p.Name == "" {
			return p, ErrPrinterInvalid
		}
		return p, nil
	}
	address := p.Address
	moved := fresh || in.Address != nil && strings.TrimSpace(*in.Address) != p.Address
	if in.Address != nil {
		address = *in.Address
	}
	login := false
	if in.Username != nil && strings.TrimSpace(*in.Username) != p.Username {
		p.Username, login = strings.TrimSpace(*in.Username), true
	}
	if len(p.Username) > 128 || !plainText(p.Username, 128) || strings.Contains(p.Username, ":") {
		return p, ErrPrinterInvalid
	}
	switch {
	case p.Username == "":
		p.sealed = ""
	case in.Password != nil && *in.Password != "":
		if s.o.Sealer == nil || !plainText(*in.Password, 200) {
			return p, ErrPrinterInvalid
		}
		sealed, err := s.o.Sealer.Seal(*in.Password)
		if err != nil {
			return p, err
		}
		p.sealed, login = sealed, true
	case moved && p.sealed != "", login:
		// The password goes only to the printer it was typed for
		return p, ErrPrinterPassword
	}
	if moved || login {
		password, err := s.printerPassword(p)
		if err != nil {
			return p, err
		}
		ctx, cancel := context.WithTimeout(ctx, findWait)
		defer cancel()
		var at ipp.Address
		var info ipp.Info
		if moved {
			at, info, err = ipp.Find(ctx, address, p.Username, password)
		} else {
			// Another login is no reason to trust another certificate
			at = p.at
			at.User, at.Password = p.Username, password
			info, err = (&ipp.Client{Address: at, Wait: 8 * time.Second}).Info(ctx)
			if errors.Is(err, ipp.ErrCertificateChanged) {
				// The login is kept and goes out once somebody trusts it
				s.printerState(ctx, p.ID, PrintCertificate)
				info, err = ipp.Info{Model: p.Model, Formats: []string{ipp.FormatPDF}}, nil
			}
		}
		if err != nil {
			return p, findError(err)
		}
		if info.Format() == "" {
			return p, ErrPrinterFormat
		}
		at.User, at.Password = p.Username, ""
		p.at, p.Address, p.Model = at, showAddress(at), info.Model
		if p.Name == "" {
			if p.Name = info.Name; p.Name == "" {
				p.Name = info.Model
			}
			if p.Name == "" {
				p.Name = at.Host
			}
		}
	}
	if p.Name == "" {
		return p, ErrPrinterInvalid
	}
	p.PasswordSet = p.sealed != ""
	return p, nil
}

func (s *Service) printerPassword(p Printer) (string, error) {
	if p.sealed == "" || s.o.Sealer == nil {
		return "", nil
	}
	return s.o.Sealer.Open(p.sealed)
}

// SavePrinter writes a prepared printer and answers its id. A printer that is
// given to one department keeps no box of another.
func SavePrinter(ctx context.Context, tx *store.Tx, p Printer, now time.Time) (int64, error) {
	if p.DepartmentID != nil {
		if _, found, err := access.GetDepartment(ctx, tx, *p.DepartmentID); err != nil {
			return 0, err
		} else if !found {
			return 0, ErrPrinterInvalid
		}
	}
	at := store.TimeValue(now)
	if p.ID == 0 {
		return tx.Insert(ctx, `INSERT INTO fax_printers (name, department_id, host, port, path, tls, plain_login, pin, username, password_sealed, model, two_sided, copies,
			created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, p.Name, extensionValue(p.DepartmentID), p.at.Host, p.at.Port, p.at.Path,
			boolInt(p.at.TLS), boolInt(p.at.Plain), p.at.Pin, p.Username, p.sealed, p.Model, boolInt(p.TwoSided), p.Copies, at, at)
	}
	if p.DepartmentID != nil {
		multi, err := access.MultiCompany(ctx, tx)
		if err != nil {
			return 0, err
		}
		var others int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM fax_boxes WHERE printer_id = ? AND department_id <> ?`, p.ID, *p.DepartmentID).Scan(&others); err != nil {
			return 0, err
		}
		if multi && others > 0 {
			return 0, ErrPrinterInUse
		}
	}
	_, err := tx.Exec(ctx, `UPDATE fax_printers SET name = ?, department_id = ?, host = ?, port = ?, path = ?, tls = ?, plain_login = ?, pin = ?, username = ?,
		password_sealed = ?, model = ?, two_sided = ?, copies = ?, updated_at = ? WHERE id = ?`, p.Name, extensionValue(p.DepartmentID), p.at.Host, p.at.Port, p.at.Path,
		boolInt(p.at.TLS), boolInt(p.at.Plain), p.at.Pin, p.Username, p.sealed, p.Model, boolInt(p.TwoSided), p.Copies, at, p.ID)
	return p.ID, err
}

// DeletePrinter removes a printer. Its boxes print no more; what still waits
// for it is cancelled.
func DeletePrinter(ctx context.Context, tx *store.Tx, id int64, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE fax_prints SET state = CASE WHEN state = 'waiting' THEN 'cancelled' ELSE 'unsure' END, reason = '', finished_at = ?
		WHERE printer_id = ? AND state IN ('waiting', 'sending', 'printing')`, store.TimeValue(now), id); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `DELETE FROM fax_printers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPrinterNotFound
	}
	return nil
}

// checkBoxPrinter refuses a box a printer that is gone or, in multi-company
// mode, another department's.
func checkBoxPrinter(ctx context.Context, q store.Querier, b Box) error {
	if b.PrinterID == nil {
		return nil
	}
	p, err := GetPrinter(ctx, q, *b.PrinterID)
	if err != nil {
		return err
	}
	if p.DepartmentID == nil || *p.DepartmentID == b.DepartmentID {
		return nil
	}
	multi, err := access.MultiCompany(ctx, q)
	if err == nil && multi {
		return ErrPrinterOther
	}
	return err
}

// client speaks to a printer; it trusts only the certificate pinned.
func (s *Service) client(p Printer) (*ipp.Client, error) {
	if p.computerID != "" {
		return nil, ErrPrinterOnComputer
	}
	password, err := s.printerPassword(p)
	if err != nil {
		return nil, err
	}
	at := p.at
	at.Password = password
	return &ipp.Client{Address: at}, nil
}

// Test is how a test page went.
type Test struct {
	// Printed is whether the page came out; false with an empty Reason while
	// the printer still works on it.
	Printed bool `json:"printed"`
	// Reason is what keeps it from printing, "" for nothing.
	Reason string `json:"reason"`
	// Message are the printer's own words, "" for none.
	Message string `json:"message"`
	Model   string `json:"model"`
	// Paper is the paper it took, such as A4.
	Paper string `json:"paper"`
}

// testWait is how long a test page is followed.
const testWait = 12 * time.Second

// TestPrinter prints a page and says how the printer answers. lines are the
// page's text, the first one its title.
func (s *Service) TestPrinter(ctx context.Context, p Printer, lines []string) (Test, error) {
	c, err := s.client(p)
	if err != nil {
		return Test{}, err
	}
	t := Test{Model: p.Model}
	stop := func(err error, info ipp.Info) (Test, error) {
		if errors.Is(err, context.Canceled) {
			return t, err
		}
		t.Reason, t.Message = reasonOfPrinter(err, info), info.Message
		var refused *ipp.StatusError
		if errors.As(err, &refused) && refused.Text != "" {
			t.Message = refused.Text
		}
		s.printerState(ctx, p.ID, t.Reason)
		return t, nil
	}
	info, err := c.Info(ctx)
	if err != nil {
		return stop(err, info)
	}
	t.Model, t.Message = info.Model, info.Message
	if info.Stopped || !info.Accepting {
		return stop(nil, info)
	}
	page, err := document.Cover(strings.Join(lines, "\n"), document.FineYRes)
	if err != nil {
		return t, err
	}
	job, err := paper.Lay(document.PageList{page}, info, paper.Options{})
	if err != nil {
		return stop(err, info)
	}
	t.Paper = paperName(job.Media)
	job.Name = "NeoPBX " + newToken()[:8]
	id, err := c.Deliver(ctx, job, info)
	if err != nil {
		return stop(err, info)
	}
	for end := time.Now().Add(testWait); time.Now().Before(end); {
		select {
		case <-ctx.Done():
			return t, ctx.Err()
		case <-time.After(700 * time.Millisecond):
		}
		st, err := c.Status(ctx, id)
		if err != nil {
			break
		}
		if st.State == ipp.StateDone || st.State == ipp.StateGone {
			t.Printed = true
			break
		}
		if info, err = c.Info(ctx); err == nil {
			t.Message = info.Message
		}
		if st.State == ipp.StateStopped {
			if t.Reason = PrintGaveUp; st.Cancelled {
				t.Reason = PrintCancelledThere
			}
			return t, nil
		}
		if info.Stopped {
			return stop(nil, info)
		}
	}
	s.printerState(ctx, p.ID, "")
	s.PrinterBack(ctx, p.ID)
	return t, nil
}

func paperName(media string) string {
	switch media {
	case ipp.A4.Name:
		return "A4"
	case ipp.Letter.Name:
		return "Letter"
	}
	name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(media, "iso_"), "na_"), "_")
	return ipp.Clean(strings.ToUpper(name), 20)
}

// TrustPrinter reads the certificate a printer shows now and answers the
// printer with it pinned; the caller writes it.
func (s *Service) TrustPrinter(ctx context.Context, p Printer) (Printer, error) {
	if p.computerID != "" {
		return p, ErrPrinterOnComputer
	}
	if !p.at.TLS {
		return p, nil
	}
	// Without the login: it goes to the printer once its certificate is
	// trusted
	at := p.at
	at.Pin, at.User, at.Password = "", "", ""
	var seen *x509.Certificate
	c := &ipp.Client{Address: at, Seen: func(x *x509.Certificate) { seen = x }}
	// Whatever it answers, busy too: the certificate is what counts
	if _, err := c.Info(ctx); seen == nil {
		if err != nil {
			return p, findError(err)
		}
		return p, ErrPrinterUnreachable
	}
	p.at.Pin = ipp.PinOf(seen)
	return p, nil
}

// FoundPrinter is a printer that announces itself in the network.
type FoundPrinter struct {
	Name    string `json:"name"`
	Model   string `json:"model"`
	Address string `json:"address"`
	// Added is whether it is one of the server's already.
	Added bool `json:"added"`
}

// FindPrinters lists the printers that announce themselves in the server's
// network.
func (s *Service) FindPrinters(ctx context.Context) ([]FoundPrinter, error) {
	list, err := ipp.Browse(ctx, 2500*time.Millisecond)
	if err != nil {
		return nil, err
	}
	have, _, err := ListPrinters(ctx, s.o.DB, PrinterFilter{Scope: access.Scope{All: true}}, 1000, 0)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, p := range have {
		known[net.JoinHostPort(p.at.Host, strconv.Itoa(p.at.Port))+p.at.Path] = true
	}
	out := []FoundPrinter{}
	for _, f := range list {
		out = append(out, FoundPrinter{Name: f.Name, Model: f.Model, Address: f.Find,
			Added: known[net.JoinHostPort(f.Address.Host, strconv.Itoa(f.Address.Port))+f.Address.Path]})
	}
	return out, nil
}

// movePrints takes the faxes of a box that wait along to the printer the box has
// now; without one they are not printed.
func movePrints(ctx context.Context, q store.Querier, b Box, now time.Time) error {
	at := store.TimeValue(now)
	if b.PrinterID == nil {
		_, err := q.Exec(ctx, `UPDATE fax_prints SET state = 'failed', reason = ?, finished_at = ? WHERE state = 'waiting' AND fax_id IN (SELECT id FROM faxes WHERE box_id = ?)`,
			PrintBoxChanged, at, b.ID)
		return err
	}
	p, err := GetPrinter(ctx, q, *b.PrinterID)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `UPDATE fax_prints SET printer_id = ?, printer_name = ?, reason = ?, attempts = 0, next_at = ?
		WHERE state = 'waiting' AND printer_id <> ? AND fax_id IN (SELECT id FROM faxes WHERE box_id = ?)`, p.ID, p.Name, p.Problem, at, p.ID, b.ID)
	return err
}

// clearPrinter takes the printer from a box whose person changed company, when
// the box may not use it any more, and with it what waits there.
func clearPrinter(ctx context.Context, q store.Querier, box, from int64, now time.Time) error {
	b, err := GetBox(ctx, q, box)
	if err != nil {
		return err
	}
	if err := checkBoxPrinter(ctx, q, b); err == nil {
		return nil
	} else if _, refused := AsProblem(err); !refused {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE fax_boxes SET printer_id = NULL WHERE id = ?`, box); err != nil {
		return err
	}
	name := b.PrinterName
	b.PrinterID = nil
	if err := movePrints(ctx, q, b, now); err != nil {
		return err
	}
	return auditlog.Write(ctx, q, systemActor, auditlog.Entry{Action: "fax_box.printer_cleared", TargetType: "fax_box", TargetID: idText(box), DepartmentID: from,
		Details: map[string]any{"box": b.Name, "printer": name}})
}
