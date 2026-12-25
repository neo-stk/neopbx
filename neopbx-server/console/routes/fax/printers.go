package fax

import (
	"net/http"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
)

// Printers (docs/fax.md, Printing). Whoever changes the fax settings sets them
// up; whoever edits boxes sees their names to pick one, not their addresses.

func registerPrinters(d *kit.Deps, h *handlers) {
	h.prints = limits.New(limits.Config{Name: "fax_print", WindowMs: printsIn.Milliseconds(), Max: maxPrints, Now: h.a.Now,
		KeyKind: "person", Key: func(r *http.Request) string { return idText(accountID(r)) },
		MessageFor: func(r *http.Request) any {
			return map[string]any{"success": false, "error": kit.T(r, "api_errors.fax_print_rate_limited", nil), "code": "fax_print_rate_limited"}
		}})
	r := d.Router
	need := d.RequirePermission("server.config")
	r.Get("/api/fax/printers", h.listPrinters, d.RequireAuth)
	r.Get("/api/fax/printers/found", h.findPrinters, need)
	r.Post("/api/fax/printers", h.createPrinter, need, h.a.StepUpForSessions)
	r.Get("/api/fax/printers/{id}", h.getPrinter, need)
	r.Patch("/api/fax/printers/{id}", h.updatePrinter, need, h.a.StepUpForSessions)
	r.Delete("/api/fax/printers/{id}", h.deletePrinter, need, h.a.StepUpForSessions)
	r.Post("/api/fax/printers/{id}/test", h.testPrinter, need)
	r.Post("/api/fax/printers/{id}/trust", h.trustPrinter, need, h.a.StepUpForSessions)
	r.Get("/api/faxes/{id}/printers", h.otherPrinters, d.RequireAuth)
	r.Post("/api/faxes/{id}/print", h.printFax, d.RequireAuth)
	r.Put("/api/fax/computers/{computer}", h.reportComputer, d.RequireAuth)
	r.Delete("/api/fax/computers/{computer}", h.removeComputer, d.RequireAuth)
	r.Get("/api/fax/computers/{computer}/jobs/{job}/document", h.computerDocument, d.RequireAuth)
}

// A person prints maxPrints faxes in printsIn, so nobody empties a printer's
// paper. What boxes print by themselves does not count.
const (
	maxPrints = 20
	printsIn  = 5 * time.Minute
)

// printerView is a printer with its problem as a sentence.
type printerView struct {
	fax.Printer
	ProblemText string `json:"problem_text"`
}

func reasonText(r *http.Request, reason string) string {
	if reason == "" {
		return ""
	}
	return kit.T(r, "fax.print.reason."+reason, nil)
}

func viewPrinter(r *http.Request, p fax.Printer) printerView {
	return printerView{Printer: p, ProblemText: reasonText(r, p.Problem)}
}

func (h *handlers) listPrinters(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	g := authn.Grants(r)
	config := g.HasSystem("server.config")
	f := fax.PrinterFilter{Scope: g.Scope("fax.edit")}
	if config {
		f.Scope = access.Scope{All: true}
	} else if f.Scope.None() {
		routeutil.Forbidden(w, r, "fax.edit")
		return
	}
	list, total, err := fax.ListPrinters(r.Context(), h.d.Store, f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list printers", err)
		return
	}
	items := make([]printerView, len(list))
	for i, p := range list {
		if !config {
			p.Address, p.Username, p.PasswordSet = "", "", false
		}
		items[i] = viewPrinter(r, p)
	}
	kit.OK(w, r, kit.Page[printerView]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) findPrinters(w http.ResponseWriter, r *http.Request) {
	list, err := h.s.FindPrinters(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "find printers", err)
		return
	}
	kit.OK(w, r, map[string]any{"items": list})
}

func (h *handlers) pathPrinter(w http.ResponseWriter, r *http.Request) (fax.Printer, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", fax.ErrPrinterNotFound)
		return fax.Printer{}, false
	}
	p, err := fax.GetPrinter(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read printer", err)
		return p, false
	}
	return p, true
}

func (h *handlers) getPrinter(w http.ResponseWriter, r *http.Request) {
	if p, ok := h.pathPrinter(w, r); ok {
		kit.OK(w, r, viewPrinter(r, p))
	}
}

type printerFields struct {
	Name         *string `json:"name"`
	Address      *string `json:"address"`
	Username     *string `json:"username"`
	Password     *string `json:"password"`
	DepartmentID *string `json:"department_id"`
	TwoSided     *bool   `json:"two_sided"`
	Copies       *int    `json:"copies"`
}

func (f printerFields) input() (fax.PrinterInput, error) {
	in := fax.PrinterInput{Name: f.Name, Address: f.Address, Username: f.Username, Password: f.Password, TwoSided: f.TwoSided, Copies: f.Copies}
	if f.DepartmentID != nil {
		var id int64
		if *f.DepartmentID != "" {
			var ok bool
			if id, ok = routeutil.ParseID(*f.DepartmentID); !ok {
				return in, fax.ErrPrinterInvalid
			}
		}
		in.DepartmentID = &id
	}
	return in, nil
}

func (h *handlers) createPrinter(w http.ResponseWriter, r *http.Request) {
	h.savePrinter(w, r, fax.Printer{}, "fax_printer.created", http.StatusCreated)
}

func (h *handlers) updatePrinter(w http.ResponseWriter, r *http.Request) {
	if p, ok := h.pathPrinter(w, r); ok {
		h.savePrinter(w, r, p, "fax_printer.updated", http.StatusOK)
	}
}

func (h *handlers) savePrinter(w http.ResponseWriter, r *http.Request, p fax.Printer, action string, status int) {
	var f printerFields
	if !kit.Bind(w, r, &f) {
		return
	}
	in, err := f.input()
	if err == nil && p.ID == 0 && in.Address == nil {
		err = fax.ErrPrinterAddress
	}
	if err == nil {
		p, err = h.s.PreparePrinter(r.Context(), p, in)
	}
	if err != nil {
		fail(w, r, "printer", err)
		return
	}
	h.writePrinter(w, r, p, action, status)
}

// writePrinter stores a printer the service prepared and tries what waits for
// it.
func (h *handlers) writePrinter(w http.ResponseWriter, r *http.Request, p fax.Printer, action string, status int) {
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		id, err := fax.SavePrinter(r.Context(), tx, p, h.a.Now())
		if err != nil {
			return err
		}
		p.ID = id
		e := auditlog.Entry{Action: action, TargetType: "fax_printer", TargetID: idText(id), Details: map[string]any{"name": p.Name, "address": p.Address}}
		if p.DepartmentID != nil {
			e.DepartmentID = *p.DepartmentID
		}
		return audit(r, tx, e)
	})
	if err != nil {
		fail(w, r, "save printer", err)
		return
	}
	h.s.PrinterBack(r.Context(), p.ID)
	h.s.Changed(r.Context())
	if p, err = fax.GetPrinter(r.Context(), h.d.Store, p.ID); err != nil {
		routeutil.Internal(w, r, "read printer", err)
		return
	}
	if status == http.StatusCreated {
		kit.Created(w, r, viewPrinter(r, p))
		return
	}
	kit.OK(w, r, viewPrinter(r, p))
}

func (h *handlers) deletePrinter(w http.ResponseWriter, r *http.Request) {
	p, ok := h.pathPrinter(w, r)
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := fax.RefusePrinter(r.Context(), tx, p, h.a.Now()); err != nil {
			return err
		}
		if err := fax.DeletePrinter(r.Context(), tx, p.ID, h.a.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_printer.deleted", TargetType: "fax_printer", TargetID: idText(p.ID),
			Details: map[string]any{"name": p.Name, "boxes": p.Boxes, "waiting": p.Waiting}})
	})
	if err != nil {
		fail(w, r, "delete printer", err)
		return
	}
	h.s.Changed(r.Context())
	kit.OK(w, r, nil)
}

type testView struct {
	fax.Test
	ReasonText string `json:"reason_text"`
}

func (h *handlers) testPrinter(w http.ResponseWriter, r *http.Request) {
	p, ok := h.pathPrinter(w, r)
	if !ok {
		return
	}
	// The page's font has Latin, Greek and Cyrillic letters only, so the page
	// itself is in English
	t, err := h.s.TestPrinter(r.Context(), p, []string{"NeoPBX", "", "Test page", p.Name, p.Model})
	if err != nil {
		fail(w, r, "test printer", err)
		return
	}
	if err := auditDone(r, h.d.Store, auditlog.Entry{Action: "fax_printer.tested", TargetType: "fax_printer", TargetID: idText(p.ID),
		Details: map[string]any{"name": p.Name, "printed": t.Printed, "error": t.Reason}}); err != nil {
		routeutil.Internal(w, r, "test printer", err)
		return
	}
	kit.OK(w, r, testView{Test: t, ReasonText: reasonText(r, t.Reason)})
}

// auditDone writes an entry for what changed nothing in the database.
func auditDone(r *http.Request, db *store.DB, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), db, authn.Actor(r), e)
}

func (h *handlers) trustPrinter(w http.ResponseWriter, r *http.Request) {
	p, ok := h.pathPrinter(w, r)
	if !ok {
		return
	}
	p, err := h.s.TrustPrinter(r.Context(), p)
	if err != nil {
		fail(w, r, "trust printer", err)
		return
	}
	h.writePrinter(w, r, p, "fax_printer.trusted", http.StatusOK)
}

// otherPrinters lists the printers a fax can be printed on instead of its box's,
// by name, for whoever may read the fax.
func (h *handlers) otherPrinters(w http.ResponseWriter, r *http.Request) {
	f, b, ok := h.pathFax(w, r)
	if !ok {
		return
	}
	list, err := h.s.OtherPrinters(r.Context(), f, b)
	if err != nil {
		routeutil.Internal(w, r, "list other printers", err)
		return
	}
	kit.OK(w, r, map[string]any{"items": list})
}

// printFax prints a fax on its box's printer, or on another one its box may use
// that the request names. Who may read the fax may print it on either (#3049),
// a token as mayPrint says; a read-only one is refused before the route runs.
func (h *handlers) printFax(w http.ResponseWriter, r *http.Request) {
	f, _, ok := h.pathFax(w, r)
	if !ok {
		return
	}
	var in struct {
		PrinterID string `json:"printer_id"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	if !mayPrint(r) {
		routeutil.Forbidden(w, r, "fax.send")
		return
	}
	printer := int64(0)
	if in.PrinterID != "" {
		if printer, ok = routeutil.ParseID(in.PrinterID); !ok {
			fail(w, r, "", fax.ErrPrinterNotFound)
			return
		}
	}
	if !h.prints.Allow(w, r) {
		return
	}
	printed := false
	got, err := h.s.PrintFax(r.Context(), f, accountID(r), printer, func(tx *store.Tx, printer, before string) error {
		printed = true
		details := map[string]any{"box": f.BoxName, "printer": printer}
		if before != "" {
			details["printer_before"] = before
		}
		return audit(r, tx, auditlog.Entry{Action: "fax.print_requested", TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID, Details: details})
	})
	if err != nil || !printed {
		// Refused, or on its way already: no sheet more
		h.prints.Forgive(r)
	}
	if err != nil {
		fail(w, r, "print fax", err)
		return
	}
	h.answerFax(w, r, http.StatusOK, got)
}

// Through a computer (docs/fax.md): the desktop app offers the printers of its
// computer, for who changes the fax settings or edits fax boxes, and gets the
// faxes to print on them.

type computerBody struct {
	Name     string                `json:"name"`
	Printers []fax.ComputerPrinter `json:"printers"`
	Jobs     []fax.ComputerJob     `json:"jobs"`
	Held     []string              `json:"held"`
}

// offersPrinters checks that the request may offer a computer's printers.
func offersPrinters(w http.ResponseWriter, r *http.Request) bool {
	if g := authn.Grants(r); g.HasSystem("server.config") || !g.Scope("fax.edit").None() {
		return true
	}
	routeutil.Forbidden(w, r, "fax.edit")
	return false
}

// computerOf is the computer a request speaks for, with the departments its
// person may serve now.
func (h *handlers) computerOf(w http.ResponseWriter, r *http.Request) (fax.Computer, bool) {
	g := authn.Grants(r)
	depts, err := fax.ComputerDepartments(r.Context(), h.d.Store, g.HasSystem("server.config"), g.Scope("fax.edit"))
	if err != nil {
		routeutil.Internal(w, r, "computer", err)
		return fax.Computer{}, false
	}
	return fax.Computer{ID: r.PathValue("computer"), AccountID: accountID(r), Departments: depts}, true
}

func (h *handlers) reportComputer(w http.ResponseWriter, r *http.Request) {
	if !offersPrinters(w, r) {
		return
	}
	var in computerBody
	if !kit.Bind(w, r, &in) {
		return
	}
	c, ok := h.computerOf(w, r)
	if !ok {
		return
	}
	var dept int64 // that a new printer is for
	if len(c.Departments) > 0 {
		dept = c.Departments[0]
	}
	c.Name, c.Printers, c.Jobs, c.Held = in.Name, in.Printers, in.Jobs, in.Held
	answer, err := h.s.ReportComputer(r.Context(), c, func(tx *store.Tx, names []string) error {
		return audit(r, tx, auditlog.Entry{Action: "fax_printer.computer_offered", TargetType: "fax_printer", TargetID: "", DepartmentID: dept,
			Details: map[string]any{"computer": in.Name, "printers": names}})
	})
	if err != nil {
		fail(w, r, "report computer", err)
		return
	}
	kit.OK(w, r, answer)
}

func (h *handlers) removeComputer(w http.ResponseWriter, r *http.Request) {
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		n, err := fax.RemoveComputer(r.Context(), tx, r.PathValue("computer"), accountID(r), h.a.Now())
		if err != nil || n == 0 {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_printer.computer_removed", TargetType: "fax_printer", TargetID: "", Details: map[string]any{"printers": n}})
	})
	if err != nil {
		fail(w, r, "remove computer", err)
		return
	}
	h.s.Changed(r.Context())
	kit.OK(w, r, nil)
}

func (h *handlers) computerDocument(w http.ResponseWriter, r *http.Request) {
	if !offersPrinters(w, r) {
		return
	}
	c, ok := h.computerOf(w, r)
	if !ok {
		return
	}
	data, err := h.s.ComputerDocument(r.Context(), c, r.PathValue("job"))
	if err != nil {
		fail(w, r, "computer document", err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
