package calling

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/csvfile"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The CSV imports of extensions and numbers. A name in a cell (a
// department, a trunk, a destination, an account's address, a DID) is
// looked up only among what the caller may use or see; anything else reads
// as a name that does not exist.

// phoneCell reads a phone number of a cell in E.164: with a plus, with the
// international or the national prefix, or, as a spreadsheet leaves
// "+4930..." without its plus, as digits that start with the server's own
// country code.
func phoneCell(plan *numbering.Plan, row csvfile.Row, field string) (string, error) {
	cell := row.Get(field)
	if cell == "" {
		return "", nil
	}
	if csvfile.Rounded(cell) {
		return "", routeutil.Cell(field, "import_number_rounded", nil)
	}
	digits := numbering.WithoutSeparators(cell)
	forms := []string{digits}
	if strings.HasPrefix(digits, plan.CountryCode) {
		forms = append(forms, "+"+digits)
	}
	for _, form := range forms {
		// A short number (110, 116 117) and a help line are nobody's own
		// number, also as the digits that start with the country code
		_, emergency := plan.Emergency(form)
		if _, help := plan.HelpLine(form); emergency || help || plan.ShortNumber(form) {
			break
		}
		if e, err := plan.Dialled(form, ""); err == nil {
			return e, nil
		}
	}
	return "", routeutil.Cell(field, "phone_number_invalid", nil)
}

// extensionColumns are 3CX's columns of its user export and bulk import
// (V20) that an extension has, and NeoPBX's own four after them.
var extensionColumns = []csvfile.Column{
	{Field: "number", Names: []string{"Number", "Extension"}},
	{Field: "first_name", Names: []string{"FirstName"}},
	{Field: "last_name", Names: []string{"LastName"}},
	{Field: "email", Names: []string{"EmailAddress"}},
	{Field: "outbound_caller_id", Names: []string{"OutboundCallerID"}},
	{Field: "did", Names: []string{"DID"}},
	{Field: "department", Names: []string{"Department"}},
	{Field: "disabled", Names: []string{"Disabled"}},
	{Field: "outbound_calls", Names: []string{"OutboundCalls"}},
	{Field: "emergency_caller_id", Names: []string{"EmergencyCallerID"}},
	{Field: "ring_seconds", Names: []string{"RingSeconds"}},
	{Field: "show_number", Names: []string{"ShowNumber"}},
	{Field: "hide_in_phonebook", Names: []string{"HideInPhonebook"}},
}

// importedExtension is one row of the file as the preview shows it.
type importedExtension struct {
	Row        int    `json:"row"`
	OK         bool   `json:"ok"`
	ID         string `json:"id"`
	Number     string `json:"number"`
	Name       string `json:"name"`
	Department string `json:"department"`
	// Person is the linked account's name, "" for none.
	Person string `json:"person"`
	// DIDs are the numbers that will lead to the extension.
	DIDs []string `json:"dids"`
}

// departments are the departments a permission reaches, by lower-case
// name, and the one for rows without a name.
type departments struct {
	byName   map[string]access.Department
	fallback access.Department
}

// departmentsFor reads the departments permission reaches; asked is the
// department_id of the request for rows without a department. It answers
// a refusal itself.
func (h *handlers) departmentsFor(w http.ResponseWriter, r *http.Request, permission string) (departments, bool) {
	out := departments{byName: map[string]access.Department{}}
	ctx, g := r.Context(), authn.Grants(r)
	dept, err := h.departmentFor(r, r.URL.Query().Get("department_id"))
	if err != nil {
		problem(w, r, err)
		return out, false
	}
	scope := g.Scope(permission)
	if r.URL.Query().Get("department_id") == "" && !scope.Contains(dept) && len(scope.IDs) == 1 {
		dept = scope.IDs[0]
	}
	list, _, err := access.ListDepartments(ctx, h.d.Store, scope, 100000, 0)
	if err != nil {
		routeutil.Internal(w, r, "departments", err)
		return out, false
	}
	for _, d := range list {
		out.byName[strings.ToLower(d.Name)] = d
		if d.ID == dept {
			out.fallback = d
		}
	}
	if r.URL.Query().Get("department_id") != "" && out.fallback.ID == 0 {
		problem(w, r, calling.ErrDepartmentInvalid)
		return out, false
	}
	return out, true
}

// of is the department a row names, or the one for rows without a name.
func (d departments) of(row csvfile.Row) (access.Department, error) {
	name := row.Get("department")
	if name == "" {
		if d.fallback.ID == 0 {
			return d.fallback, routeutil.Cell("department", "import_cell_empty", nil)
		}
		return d.fallback, nil
	}
	found, ok := d.byName[strings.ToLower(name)]
	if !ok {
		return found, routeutil.Cell("department", "import_department_unknown", kit.Vars{"value": name})
	}
	return found, nil
}

// oneOf reads a cell that takes one of a few words; "" without a value.
func oneOf(row csvfile.Row, field string, words ...string) (string, error) {
	v := strings.ToLower(row.Get(field))
	if v == "" || slices.Contains(words, v) {
		return v, nil
	}
	return "", routeutil.Cell(field, "import_value_unknown", kit.Vars{"value": row.Get(field), "values": strings.Join(words, ", ")})
}

// importExtensions makes extensions from a CSV in the layout of 3CX's user
// export (#332, EXT-41). EmailAddress links the account with that address
// and DID points existing numbers without a destination of their own at the
// extension; one that does not match, or leads elsewhere already, is left
// out of its row.
func (h *handlers) importExtensions(w http.ResponseWriter, r *http.Request) {
	in, ok := routeutil.ReadImport(w, r, extensionColumns, "number")
	if !ok {
		return
	}
	depts, ok := h.departmentsFor(w, r, "extension.edit")
	if !ok {
		return
	}
	g := authn.Grants(r)
	plan, err := calling.Plan(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "plan", err)
		return
	}
	var dids []calling.DID
	linked := false
	before := func() { dids, linked = nil, false }
	answer, ok := routeutil.Import(w, r, h.d.Store, in, before,
		func(ctx context.Context, tx *store.Tx, row csvfile.Row, leaveOut routeutil.LeaveOut) (importedExtension, error) {
			v := importedExtension{Number: row.Get("number"), Name: strings.TrimSpace(row.Get("first_name") + " " + row.Get("last_name")), DIDs: []string{}}
			x := calling.Extension{Number: v.Number, Enabled: true, OutboundCalls: calling.OutboundAll, ShowNumber: calling.ShowDepartment}
			dept, err := depts.of(row)
			if err != nil {
				return v, err
			}
			v.Department, x.DepartmentID = dept.Name, dept.ID
			if x.Number == "" {
				return v, routeutil.Cell("number", "import_cell_empty", nil)
			}
			if email := row.Get("email"); email != "" {
				id, name, err := accountByAddress(ctx, tx, g, email)
				if err != nil {
					return v, err
				}
				if id == 0 {
					leaveOut(routeutil.Cell("email", "import_person_unknown", kit.Vars{"value": email}))
				} else {
					x.AccountID, v.Person = &id, name
				}
			}
			if v.Name == "" {
				v.Name = v.Person
			}
			if x.Name = v.Name; x.Name == "" {
				return v, routeutil.Cell("first_name", "import_cell_empty", nil)
			}
			if x.OutboundCallerID, err = phoneCell(plan, row, "outbound_caller_id"); err != nil {
				return v, err
			}
			if x.EmergencyCallerID, err = phoneCell(plan, row, "emergency_caller_id"); err != nil {
				return v, err
			}
			off, err := oneOf(row, "disabled", "0", "1", "false", "true", "no", "yes")
			if err != nil {
				return v, err
			}
			x.Enabled = off != "1" && off != "true" && off != "yes"
			if s, err := oneOf(row, "outbound_calls", calling.OutboundAll, calling.OutboundNational, calling.OutboundInternal); err != nil {
				return v, err
			} else if s != "" {
				x.OutboundCalls = s
			}
			if s, err := oneOf(row, "show_number", calling.ShowDepartment, calling.ShowAlways, calling.ShowNever); err != nil {
				return v, err
			} else if s != "" {
				x.ShowNumber = s
			}
			hide, err := oneOf(row, "hide_in_phonebook", "0", "1", "false", "true", "no", "yes")
			if err != nil {
				return v, err
			}
			x.HideInPhonebook = hide == "1" || hide == "true" || hide == "yes"
			if s := row.Get("ring_seconds"); s != "" {
				if x.RingSeconds, err = strconv.Atoi(s); err != nil || x.RingSeconds < 0 || x.RingSeconds > 600 {
					return v, routeutil.Cell("ring_seconds", "import_value_unknown", kit.Vars{"value": s, "values": "0 - 600"})
				}
			}
			if err := mayLink(r, tx, x); err != nil {
				return v, refusal(err, extensionField(err))
			}
			id, err := h.s.CreateExtension(ctx, tx, x)
			if err != nil {
				return v, refusal(err, extensionField(err))
			}
			if !in.Check {
				v.ID = idText(id)
			}
			if err := audit(r, tx, auditlog.Entry{Action: "extension.created", TargetType: "extension", TargetID: idText(id),
				DepartmentID: x.DepartmentID, Details: map[string]any{"number": x.Number, "name": x.Name, "import": true}}); err != nil {
				return v, err
			}
			linked = linked || x.AccountID != nil
			if row.Get("did") == "" {
				return v, nil
			}
			if dids == nil {
				if dids, _, err = calling.ListDIDsBy(ctx, tx, g.Scope("number.edit"), calling.DIDFilter{}, 100000, 0); err != nil {
					return v, err
				}
			}
			for _, entry := range strings.Split(row.Get("did"), ":") {
				if entry = strings.TrimSpace(entry); entry == "" {
					continue
				}
				i := matchDID(entry, dids)
				if i >= 0 && dids[i].Destination != nil {
					// It leads somewhere already, or to an earlier row: it stays
					// there, and where to is not said, as the caller may not see it
					leaveOut(routeutil.Cell("did", "import_did_in_use", kit.Vars{"value": dids[i].Number}))
					continue
				}
				if i >= 0 {
					d := dids[i]
					d.Destination = &calling.Destination{Kind: calling.KindExtension, ID: idText(id)}
					err := h.mayUseTrunk(ctx, tx, g, d.TrunkID, d.DepartmentID)
					if err == nil {
						err = h.s.UpdateDID(ctx, tx, d)
					}
					if err == nil {
						dids[i] = d
						v.DIDs = append(v.DIDs, d.Number)
						if err := audit(r, tx, auditlog.Entry{Action: "did.updated", TargetType: "did", TargetID: idText(d.ID),
							DepartmentID: d.DepartmentID, Details: map[string]any{"number": d.Number, "import": true}}); err != nil {
							return v, err
						}
						continue
					}
					if _, ok := calling.AsProblem(err); !ok {
						return v, err
					}
				}
				leaveOut(routeutil.Cell("did", "import_did_unknown", kit.Vars{"value": entry}))
			}
			return v, nil
		},
		func(v *importedExtension, line int, ok bool) { v.Row, v.OK = line, ok })
	if !ok {
		return
	}
	h.s.Changed()
	if linked {
		h.d.AccessChanged()
	}
	kit.Created(w, r, answer)
}

// extensionField is the column a refusal of CreateExtension is about.
func extensionField(err error) string {
	p, _ := calling.AsProblem(err)
	if p == nil {
		return "number"
	}
	switch p.Code {
	case "account_not_in_department", "account_has_extension":
		return "email"
	case "name_invalid":
		return "first_name"
	}
	return "number"
}

// accountByAddress is the account with the address among the ones the
// caller may see; 0 for none, and for an address several of them have.
func accountByAddress(ctx context.Context, tx *store.Tx, g *access.Grants, address string) (int64, string, error) {
	cond, args := "1=1", []any{strings.ToLower(address)}
	if scope := g.Scope("account.view"); !scope.All {
		c, a := scope.SQL("m.department_id")
		cond = `a.id IN (SELECT m.account_id FROM memberships m WHERE ` + c + `)`
		args = append(args, a...)
	}
	rows, err := tx.Query(ctx, `SELECT a.id, a.first_name, a.last_name, a.username FROM accounts a WHERE lower(a.email) = ? AND `+cond+` LIMIT 2`, args...)
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	var id int64
	var name string
	n := 0
	for rows.Next() {
		var first, last, username string
		if err := rows.Scan(&id, &first, &last, &username); err != nil {
			return 0, "", err
		}
		name = access.DisplayName(first, last, username)
		n++
	}
	if n != 1 {
		id, name = 0, ""
	}
	return id, name, rows.Err()
}

// matchDID is the place of the DID an entry of 3CX means, -1 for none:
// the exact number, or for an entry 3CX keeps as a mask ("*4930...") or
// without the country code the one DID whose number ends in its digits.
func matchDID(entry string, dids []calling.DID) int {
	want := strings.TrimLeft(digitsOf(entry), "0")
	if len(want) < 3 || csvfile.Rounded(entry) {
		return -1
	}
	found := -1
	for i, d := range dids {
		have := digitsOf(d.Number)
		if have == want {
			return i
		}
		if strings.HasSuffix(have, want) {
			if found >= 0 {
				found = len(dids)
				continue
			}
			found = i
		}
	}
	if found == len(dids) {
		return -1
	}
	return found
}

func digitsOf(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// didColumns are the columns of a list of numbers.
var didColumns = []csvfile.Column{
	{Field: "number", Names: []string{"Number", "DID", "DID Number", "Phone number"}},
	{Field: "name", Names: []string{"Name", "Description", "DID Name"}},
	{Field: "trunk", Names: []string{"Trunk", "SIP Trunk"}},
	{Field: "department", Names: []string{"Department"}},
	{Field: "destination", Names: []string{"Destination", "Extension"}},
}

// importedDID is one row of the file as the preview shows it.
type importedDID struct {
	Row        int    `json:"row"`
	OK         bool   `json:"ok"`
	ID         string `json:"id"`
	Number     string `json:"number"`
	Name       string `json:"name"`
	Trunk      string `json:"trunk"`
	Department string `json:"department"`
	// Destination is the internal number its calls go to and the name
	// behind it, "" for the trunk's default destination.
	Destination string `json:"destination"`
}

// importDIDs adds numbers from a CSV (TRK-08, #345): the number, and in
// columns of their own or for the whole file in the query the trunk and
// the department, a name and the internal number its calls go to.
func (h *handlers) importDIDs(w http.ResponseWriter, r *http.Request) {
	in, ok := routeutil.ReadImport(w, r, didColumns, "number")
	if !ok {
		return
	}
	depts, ok := h.departmentsFor(w, r, "number.edit")
	if !ok {
		return
	}
	ctx, g := r.Context(), authn.Grants(r)
	plan, err := calling.Plan(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "plan", err)
		return
	}
	trunks, _, err := calling.ListTrunks(ctx, h.d.Store, g.Scope("number.edit"), 100000, 0)
	if err != nil {
		routeutil.Internal(w, r, "trunks", err)
		return
	}
	byName := map[string]calling.Trunk{}
	for _, t := range trunks {
		if _, twice := byName[strings.ToLower(t.Name)]; twice {
			t.ID = 0 // two trunks of one name: the name says neither
		}
		byName[strings.ToLower(t.Name)] = t
	}
	var fallback calling.Trunk
	if asked := r.URL.Query().Get("trunk_id"); asked != "" {
		i := slices.IndexFunc(trunks, func(t calling.Trunk) bool { return idText(t.ID) == asked })
		if i < 0 {
			problem(w, r, calling.ErrTrunkNotFound)
			return
		}
		fallback = trunks[i]
	}
	answer, ok := routeutil.Import(w, r, h.d.Store, in, func() {},
		func(ctx context.Context, tx *store.Tx, row csvfile.Row, _ routeutil.LeaveOut) (importedDID, error) {
			v := importedDID{Number: row.Get("number"), Name: row.Get("name"), Trunk: row.Get("trunk"), Destination: row.Get("destination")}
			if v.Number == "" {
				return v, routeutil.Cell("number", "import_cell_empty", nil)
			}
			number, err := phoneCell(plan, row, "number")
			if err != nil {
				return v, err
			}
			v.Number = number
			dept, err := depts.of(row)
			if err != nil {
				return v, err
			}
			v.Department = dept.Name
			trunk := fallback
			if v.Trunk != "" {
				trunk = byName[strings.ToLower(v.Trunk)]
				if trunk.ID == 0 {
					return v, routeutil.Cell("trunk", "import_trunk_unknown", kit.Vars{"value": v.Trunk})
				}
			}
			if trunk.ID == 0 {
				return v, routeutil.Cell("trunk", "import_cell_empty", nil)
			}
			v.Trunk = trunk.Name
			if err := h.mayUseTrunk(ctx, tx, g, trunk.ID, dept.ID); err != nil {
				return v, refusal(err, "trunk")
			}
			d := calling.DID{Number: number, Name: v.Name, TrunkID: trunk.ID, DepartmentID: dept.ID}
			if v.Destination != "" {
				entry, found, err := calling.Lookup(ctx, tx, v.Destination)
				if err != nil {
					return v, err
				}
				if !found || !slices.Contains(calling.DestinationKinds(), entry.Kind) ||
					!slices.ContainsFunc(destinationViews, func(p string) bool { return g.HasIn(p, entry.DepartmentID) }) {
					return v, routeutil.Cell("destination", "import_destination_unknown", kit.Vars{"value": v.Destination})
				}
				d.Destination = &calling.Destination{Kind: entry.Kind, ID: entry.OwnerID}
				v.Destination = strings.TrimSpace(entry.Number + " " + entry.Name)
			}
			ids, err := h.s.CreateDIDs(ctx, tx, []string{number}, d)
			if err != nil {
				field := "number"
				if p, ok := calling.AsProblem(err); ok {
					switch p.Code {
					case "destination_invalid":
						field = "destination"
					case "name_invalid":
						field = "name"
					}
				}
				return v, refusal(err, field)
			}
			if !in.Check {
				v.ID = idText(ids[0])
			}
			return v, audit(r, tx, auditlog.Entry{Action: "did.created", TargetType: "did", TargetID: idText(ids[0]),
				DepartmentID: dept.ID, Details: map[string]any{"number": number, "import": true}})
		},
		func(v *importedDID, line int, ok bool) { v.Row, v.OK = line, ok })
	if !ok {
		return
	}
	h.s.Changed()
	kit.Created(w, r, answer)
}

// mayUseTrunk is trunkUsable for a row of an import.
func (h *handlers) mayUseTrunk(ctx context.Context, tx *store.Tx, g *access.Grants, trunk, department int64) error {
	if g.Scope("number.edit").All {
		return nil
	}
	return calling.TrunkUsableBy(ctx, tx, trunk, department)
}
