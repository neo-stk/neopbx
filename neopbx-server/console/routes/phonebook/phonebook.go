// Package phonebook holds the routes of the personal and the company
// phonebooks (docs/phonebook.md): the list with search, the entries, CSV
// and vCard import and export, and the lookup of a caller's name by
// number.
//
// Every signed-in account has its own book and needs no permission for
// it. The company book follows phonebook.view and phonebook.edit in the
// entry's department; a record the account does not see answers 404.
package phonebook

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	lookuproutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/phonebook"
)

type handlers struct {
	d   *kit.Deps
	now func() time.Time
}

// Register adds the group's routes.
func Register(d *kit.Deps) {
	if d.Store == nil {
		return
	}
	h := &handlers{d: d, now: time.Now}
	d.Router.Get("/api/phonebook", h.list, d.RequireAuth)
	d.Router.Post("/api/phonebook", h.create, d.RequireAuth)
	d.Router.Post("/api/phonebook/delete", h.removeMany, d.RequireAuth)
	d.Router.Get("/api/phonebook/settings", h.settings, d.RequirePermission("server.config"))
	d.Router.Patch("/api/phonebook/settings", h.saveSettings, d.RequirePermission("server.config"))
	d.Router.Get("/api/phonebook/lookup", h.lookup, d.RequireAuth)
	d.Router.Get("/api/phonebook/export", h.export, d.RequireAuth)
	d.Router.Post("/api/phonebook/import", h.importFile, d.RequireAuth, kit.Upload(phonebook.MaxImportBytes+64<<10))
	d.Router.Get("/api/phonebook/{id}", h.get, d.RequireAuth)
	d.Router.Patch("/api/phonebook/{id}", h.update, d.RequireAuth)
	d.Router.Delete("/api/phonebook/{id}", h.remove, d.RequireAuth)
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if phonebook.IsForbidden(err) {
		routeutil.Forbidden(w, r, "phonebook.edit")
		return
	}
	if p, ok := phonebook.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func (h *handlers) viewer(w http.ResponseWriter, r *http.Request) (phonebook.Viewer, bool) {
	p := authn.From(r)
	if p == nil {
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.sign_in_required", "sign_in_required")
		return phonebook.Viewer{}, false
	}
	v, err := phonebook.ViewerOf(r.Context(), h.d.Store, p.Account.ID, authn.Grants(r))
	if err != nil {
		routeutil.Internal(w, r, "viewer", err)
		return v, false
	}
	return v, true
}

// plan is the server's number plan and area code, for numbers people
// type.
func (h *handlers) plan(r *http.Request) (*numbering.Plan, string, error) {
	p, err := calling.Plan(r.Context(), h.d.Store)
	if err != nil {
		return nil, "", err
	}
	e, err := calling.GetEmergency(r.Context(), h.d.Store)
	if err != nil {
		return nil, "", err
	}
	return p, e.AreaCode, nil
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := phonebook.Filter{Scope: q.Get("scope"), Search: q.Get("search")}
	if s := q.Get("department_id"); s != "" {
		if f.DepartmentID, ok = routeutil.ParseID(s); !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
	}
	items, total, err := phonebook.List(r.Context(), h.d.Store, v, f, limit, offset)
	if err != nil {
		fail(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[phonebook.Entry]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) entryID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return routeutil.ID(w, r, "id", "api_errors.phonebook_entry_not_found", "phonebook_entry_not_found")
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := h.entryID(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	e, err := phonebook.Get(r.Context(), h.d.Store, v, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, e)
}

type createInput struct {
	phonebook.Input
	Scope        string `json:"scope"`
	DepartmentID string `json:"department_id"`
}

// departmentOf reads an optional department id of a body or query.
func departmentOf(w http.ResponseWriter, r *http.Request, s string) (int64, bool) {
	if s == "" {
		return 0, true
	}
	id, ok := routeutil.ParseID(s)
	if !ok {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.phonebook_department_missing", "phonebook_department_missing")
	}
	return id, ok
}

func auditDepartment(e phonebook.Entry) int64 {
	if e.DepartmentID != nil {
		return *e.DepartmentID
	}
	return 0
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in createInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	dept, ok := departmentOf(w, r, in.DepartmentID)
	if !ok {
		return
	}
	plan, area, err := h.plan(r)
	if err != nil {
		routeutil.Internal(w, r, "plan", err)
		return
	}
	e, err := phonebook.Check(in.Input, plan, area)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	var id int64
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		o, err := phonebook.Place(r.Context(), tx, v, in.Scope, dept)
		if err != nil {
			return err
		}
		if id, err = phonebook.Create(r.Context(), tx, o, e, h.now()); err != nil {
			return err
		}
		e.Scope = in.Scope
		saved, err := phonebook.Get(r.Context(), tx, v, id)
		if err != nil {
			return err
		}
		e = saved
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "phonebook.entry_created", TargetType: "phonebook_entry",
			TargetID: routeutil.IDText(id), DepartmentID: auditDepartment(e), Details: map[string]any{"scope": e.Scope, "name": e.DisplayName}})
	})
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	kit.Created(w, r, e)
}

type updateInput struct {
	FirstName *string             `json:"first_name"`
	LastName  *string             `json:"last_name"`
	Company   *string             `json:"company"`
	Email     *string             `json:"email"`
	Numbers   *[]phonebook.Number `json:"numbers"`
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := h.entryID(w, r)
	if !ok {
		return
	}
	var in updateInput
	if !kit.Bind(w, r, &in) {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	plan, area, err := h.plan(r)
	if err != nil {
		routeutil.Internal(w, r, "plan", err)
		return
	}
	var out phonebook.Entry
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		old, err := phonebook.Get(r.Context(), tx, v, id)
		if err != nil {
			return err
		}
		if !old.CanEdit {
			return forbidden
		}
		next := phonebook.Input{FirstName: old.FirstName, LastName: old.LastName, Company: old.Company, Email: old.Email, Numbers: old.Numbers}
		for _, f := range []struct {
			src *string
			dst *string
		}{{in.FirstName, &next.FirstName}, {in.LastName, &next.LastName}, {in.Company, &next.Company}, {in.Email, &next.Email}} {
			if f.src != nil {
				*f.dst = *f.src
			}
		}
		if in.Numbers != nil {
			next.Numbers = *in.Numbers
		}
		e, err := phonebook.Check(next, plan, area)
		if err != nil {
			return err
		}
		if err := phonebook.Update(r.Context(), tx, old, e, h.now()); err != nil {
			return err
		}
		if out, err = phonebook.Get(r.Context(), tx, v, id); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "phonebook.entry_updated", TargetType: "phonebook_entry",
			TargetID: routeutil.IDText(id), DepartmentID: auditDepartment(out), Details: map[string]any{"scope": out.Scope, "name": out.DisplayName}})
	})
	if err != nil {
		fail(w, r, "update", err)
		return
	}
	kit.OK(w, r, out)
}

// forbidden: the account sees the entry but may not change it.
var forbidden = phonebook.ErrForbidden

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := h.entryID(w, r)
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error { return h.removeOne(r, tx, v, id, false) })
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	kit.OK(w, r, map[string]any{"deleted": true})
}

// removeOne deletes an entry the viewer may change and audits it.
func (h *handlers) removeOne(r *http.Request, tx *store.Tx, v phonebook.Viewer, id int64, bulk bool) error {
	old, err := phonebook.Get(r.Context(), tx, v, id)
	if err != nil {
		return err
	}
	if !old.CanEdit {
		return forbidden
	}
	if err := phonebook.Delete(r.Context(), tx, id); err != nil {
		return err
	}
	details := map[string]any{"scope": old.Scope, "name": old.DisplayName}
	if bulk {
		details["bulk"] = true
	}
	return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "phonebook.entry_deleted", TargetType: "phonebook_entry",
		TargetID: routeutil.IDText(id), DepartmentID: auditDepartment(old), Details: details})
}

// maxDelete is how many entries one request deletes.
const maxDelete = 500

// removeMany deletes several entries (SYS-27): all or none, each audited
// as DELETE /api/phonebook/{id} does.
func (h *handlers) removeMany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > maxDelete {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.phonebook_ids_invalid", "phonebook_ids_invalid")
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	seen := map[int64]bool{}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		clear(seen)
		for _, s := range in.IDs {
			id, ok := routeutil.ParseID(s)
			if !ok {
				return phonebook.ErrNotFound
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			if err := h.removeOne(r, tx, v, id, true); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		fail(w, r, "delete several", err)
		return
	}
	kit.OK(w, r, map[string]int{"deleted": len(seen)})
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	st, err := phonebook.ReadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	kit.OK(w, r, st)
}

func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MatchDigits *int    `json:"match_digits"`
		Sort        *string `json:"sort"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	var st phonebook.Settings
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) (err error) {
		if st, err = phonebook.ReadSettings(r.Context(), tx); err != nil {
			return err
		}
		old := st
		if in.MatchDigits != nil {
			st.MatchDigits = *in.MatchDigits
		}
		if in.Sort != nil {
			st.Sort = *in.Sort
		}
		if err := st.Check(); err != nil {
			return err
		}
		if st == old {
			return nil
		}
		if err := phonebook.WriteSettings(r.Context(), tx, st, h.now()); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "phonebook.settings_updated", TargetType: "settings",
			TargetID: "phonebook", Details: map[string]any{"match_digits": st.MatchDigits, "sort": st.Sort}})
	})
	if err != nil {
		fail(w, r, "save settings", err)
		return
	}
	kit.OK(w, r, st)
}

// lookupAnswer is who a number belongs to, as an incoming call shows it.
type lookupAnswer struct {
	// Number is the number in E.164, or the internal number as given.
	Number string `json:"number"`
	// Source is extension, personal, company, provider, or empty when
	// nothing has the number.
	Source      string  `json:"source"`
	Name        string  `json:"name"`
	Company     string  `json:"company"`
	Kind        string  `json:"kind"`
	EntryID     *string `json:"entry_id"`
	ExtensionID *string `json:"extension_id"`
	// Contact is what a lookup provider knows, when one found the
	// number (source provider).
	Contact *lookuproutes.ContactView `json:"contact"`
}

// lookupWait is how long the lookup waits for the providers.
const lookupWait = 4 * time.Second

func (h *handlers) lookup(w http.ResponseWriter, r *http.Request) {
	// The lookup answers for a call of the account's own extension, which
	// a scoped token does not act for (#1051, #2558)
	if routeutil.RefuseTokenNotForSelf(w, r) {
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("number"))
	if raw == "" || len(raw) > 40 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.phonebook_number_invalid", "phonebook_number_invalid")
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	n, internal, err := calling.Lookup(ctx, h.d.Store, raw)
	if err != nil {
		routeutil.Internal(w, r, "lookup", err)
		return
	}
	number := raw
	if !internal {
		plan, area, err := h.plan(r)
		if err != nil {
			routeutil.Internal(w, r, "plan", err)
			return
		}
		number, err = plan.Dialled(raw, area)
		if err != nil {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.phonebook_number_invalid", "phonebook_number_invalid")
			return
		}
	}
	extension, found, err := calling.ExtensionOfAccount(ctx, h.d.Store, v.AccountID)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if !found {
		noCallerLookup(w, r)
		return
	}
	otherExtID := ""
	if internal && n.Kind == calling.KindExtension {
		otherExtID = n.OwnerID
	}
	found, onServer := h.hasCallWith(w, r, extension, otherExtID, raw, number)
	if !found {
		return
	}
	// An internal number: the extension's name, when the account may see
	// its department in directories.
	if internal {
		ans := lookupAnswer{Number: raw}
		if n.Kind == calling.KindExtension {
			if dept := n.DepartmentID; v.Grants.Directory(v.Published, v.MultiCompany).Contains(dept) {
				ans.Source, ans.Name = "extension", n.Name
				id := n.OwnerID
				ans.ExtensionID = &id
			}
		}
		kit.OK(w, r, ans)
		return
	}
	ans := lookupAnswer{Number: number}
	// The phonebooks first, then the lookup providers of the extension's
	// department. A slow provider counts as not knowing the number.
	book := func(ctx context.Context, n string) (lookup.BookMatch, bool, error) {
		m, found, err := phonebook.Lookup(ctx, h.d.Store, v, n)
		if err != nil || !found {
			return lookup.BookMatch{}, false, err
		}
		return lookup.BookMatch{Source: m.Entry.Scope, EntryID: m.Entry.ID, Name: m.Entry.DisplayName, Company: m.Entry.Company, Kind: m.Kind, LastDigits: m.LastDigits}, true, nil
	}
	q := lookup.Query{E164: number, Departments: []int64{extension.DepartmentID}, Book: book,
		NoProviders: onServer || r.URL.Query().Get("providers") == "off"}
	lctx, cancel := context.WithTimeout(ctx, lookupWait)
	defer cancel()
	res, err := h.d.Lookup.Resolve(lctx, q)
	if err != nil {
		routeutil.Internal(w, r, "lookup", err)
		return
	}
	switch {
	case res.Book != nil:
		id := routeutil.IDText(res.Book.EntryID)
		ans.Source, ans.Name, ans.Company, ans.Kind, ans.EntryID = res.Book.Source, res.Book.Name, res.Book.Company, res.Book.Kind, &id
	case res.Contact != nil:
		ans.Source, ans.Name, ans.Company = "provider", res.Contact.Display(), res.Contact.Company
		ans.Contact = lookuproutes.ContactOf(res.Contact)
	}
	kit.OK(w, r, ans)
}

// readImport reads the form field file of a multipart body.
func readImport(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	missing := func() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.phonebook_import_invalid", "phonebook_import_invalid")
	}
	mr, err := r.MultipartReader()
	if err != nil {
		missing()
		return nil, false
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				fail(w, r, "", phonebook.ErrImportTooLarge)
			} else {
				missing()
			}
			return nil, false
		}
		if part.FormName() != "file" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, phonebook.MaxImportBytes+1))
		if err != nil || len(data) > phonebook.MaxImportBytes {
			fail(w, r, "", phonebook.ErrImportTooLarge)
			return nil, false
		}
		if len(data) == 0 {
			missing()
			return nil, false
		}
		return data, true
	}
}

// skipped is one entry of a file that did not go in.
type skipped struct {
	Line    int    `json:"line"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type importAnswer struct {
	Format  string    `json:"format"`
	Read    int       `json:"read"`
	Created int       `json:"created"`
	Skipped []skipped `json:"skipped"`
}

func (h *handlers) importFile(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scope := q.Get("scope")
	if scope == "" {
		scope = phonebook.ScopePersonal
	}
	format := q.Get("format")
	if format != "" && format != phonebook.FormatCSV && format != phonebook.FormatVCard {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.phonebook_import_invalid", "phonebook_import_invalid")
		return
	}
	dept, ok := departmentOf(w, r, q.Get("department_id"))
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	// The book is checked before the file is read, so a refused import
	// costs nothing.
	o, err := phonebook.Place(r.Context(), h.d.Store, v, scope, dept)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	data, ok := readImport(w, r)
	if !ok {
		return
	}
	if format == "" {
		format = phonebook.DetectFormat(data)
	}
	var rows []phonebook.Row
	if format == phonebook.FormatVCard {
		rows, err = phonebook.ParseVCard(data)
	} else {
		rows, err = phonebook.ParseCSV(data)
	}
	if err != nil {
		fail(w, r, "", err)
		return
	}
	plan, area, err := h.plan(r)
	if err != nil {
		routeutil.Internal(w, r, "plan", err)
		return
	}
	ans := importAnswer{Format: format, Read: len(rows), Skipped: []skipped{}}
	skip := func(line int, p *phonebook.Problem) {
		ans.Skipped = append(ans.Skipped, skipped{Line: line, Code: p.Code, Message: kit.T(r, "api_errors."+p.Code, nil)})
	}
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		now := h.now()
		for _, row := range rows {
			e, err := phonebook.Check(row.Input, plan, area)
			if err == nil {
				_, err = phonebook.Create(r.Context(), tx, o, e, now)
			}
			if p, ok := phonebook.AsProblem(err); ok {
				skip(row.Line, p)
				continue
			}
			if err != nil {
				return err
			}
			ans.Created++
		}
		var department int64
		if o.Department() != nil {
			department = *o.Department()
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "phonebook.imported", TargetType: "phonebook",
			TargetID: scope, DepartmentID: department, Details: map[string]any{"format": format, "read": ans.Read, "created": ans.Created, "skipped": len(ans.Skipped)}})
	})
	if err != nil {
		fail(w, r, "import", err)
		return
	}
	kit.OK(w, r, ans)
}

func (h *handlers) export(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scope := q.Get("scope")
	if scope == "" {
		scope = phonebook.ScopePersonal
	}
	if scope != phonebook.ScopePersonal && scope != phonebook.ScopeCompany {
		fail(w, r, "", phonebook.ErrScopeInvalid)
		return
	}
	format := q.Get("format")
	if format == "" {
		format = phonebook.FormatCSV
	}
	if format != phonebook.FormatCSV && format != phonebook.FormatVCard {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.phonebook_format_invalid", "phonebook_format_invalid")
		return
	}
	dept, ok := departmentOf(w, r, q.Get("department_id"))
	if !ok {
		return
	}
	v, ok := h.viewer(w, r)
	if !ok {
		return
	}
	if scope == phonebook.ScopeCompany && v.CompanyScope().None() {
		routeutil.Forbidden(w, r, "phonebook.view")
		return
	}
	entries, err := phonebook.Book(r.Context(), h.d.Store, v, scope, dept)
	if err != nil {
		routeutil.Internal(w, r, "export", err)
		return
	}
	var body []byte
	var ctype, ext string
	if format == phonebook.FormatVCard {
		body, ctype, ext = phonebook.WriteVCard(entries), "text/vcard; charset=utf-8", "vcf"
	} else {
		if body, err = phonebook.WriteCSV(entries); err != nil {
			routeutil.Internal(w, r, "export", err)
			return
		}
		ctype, ext = "text/csv; charset=utf-8", "csv"
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "phonebook.exported", TargetType: "phonebook",
			TargetID: scope, DepartmentID: dept, Details: map[string]any{"format": format, "entries": len(entries)}})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, exportfile.Name("phonebook-"+scope, ext, h.now())))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
