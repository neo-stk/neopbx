package users

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/csvfile"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
)

// accountColumns are the columns of an accounts file, NeoPBX's own names
// and 3CX's of its user export, so one file from 3CX makes the accounts
// here and the extensions in POST /api/extensions/import. A password is
// no column: a file with passwords goes around by mail.
var accountColumns = []csvfile.Column{
	{Field: "username"},
	{Field: "email", Names: []string{"EmailAddress"}},
	{Field: "first_name", Names: []string{"FirstName"}},
	{Field: "last_name", Names: []string{"LastName"}},
	{Field: "department"},
	{Field: "role"},
	{Field: "language"},
	{Field: "time_zone"},
}

// importedAccount is one row of the file as the preview shows it.
type importedAccount struct {
	Row        int    `json:"row"`
	OK         bool   `json:"ok"`
	ID         string `json:"id"`
	Username   string `json:"username"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Department string `json:"department"`
	Role       string `json:"role"`
	// PasswordLink is where the person sets their password, shown this
	// once; nil in a check.
	PasswordLink *linkAnswer `json:"password_link"`
}

// tcxRole is a role as 3CX's export writes it: <role name="users" />.
var tcxRole = regexp.MustCompile(`^<role name="([a-z_]+)"\s*(/>|></role>)$`)

// tcxRoles are the 3CX roles with a department role here. Its system
// roles have none: an import never gives a system role.
var tcxRoles = map[string]string{"users": auth.RoleUser, "receptionists": auth.RoleReceptionist, "managers": auth.RoleManager,
	"group_admins": auth.RoleGroupAdmin, "group_owners": auth.RoleGroupAdmin}

// importAccounts makes accounts from a CSV (#145, EXT-41): each with a
// one-time password link, mailed unless send_mail is false. Each row is
// checked as POST /api/users checks one: account.create in its department
// and a role the caller may give there.
func (h *handlers) importAccounts(w http.ResponseWriter, r *http.Request) {
	in, ok := routeutil.ReadImport(w, r, accountColumns)
	if !ok {
		return
	}
	if !in.Has("username") && !in.Has("email") && !in.Has("last_name") {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.import_column_missing", kit.Vars{"column": "username"}), "import_column_missing")
		return
	}
	ctx, g, q := r.Context(), authn.Grants(r), r.URL.Query()
	var send *bool
	switch q.Get("send_mail") {
	case "":
	case "true", "false":
		v := q.Get("send_mail") == "true"
		send = &v
	default:
		routeutil.BadFilter(w, r, "send_mail")
		return
	}
	publicURL := ""
	if in.Check {
		_, missing, err := h.addressMissing(ctx, in.Has("email"), send)
		if err != nil {
			routeutil.Internal(w, r, "mail settings", err)
			return
		}
		if missing {
			in.Warnings = append(in.Warnings, routeutil.MailAddressWarning(r))
		}
	} else if publicURL, ok = h.linkAddress(w, r, in.Has("email"), send); !ok {
		return
	}
	list, _, err := access.ListDepartments(ctx, h.d.Store, g.Scope("account.create"), 100000, 0)
	if err != nil {
		routeutil.Internal(w, r, "departments", err)
		return
	}
	asked, _ := routeutil.ParseID(q.Get("department_id"))
	if q.Get("department_id") == "" {
		if asked, err = access.DefaultDepartment(ctx, h.d.Store); err != nil {
			routeutil.Internal(w, r, "departments", err)
			return
		}
		if len(list) == 1 {
			asked = list[0].ID
		}
	}
	byName := map[string]access.Department{}
	var fallback access.Department
	for _, d := range list {
		byName[strings.ToLower(d.Name)] = d
		if d.ID == asked {
			fallback = d
		}
	}
	if q.Get("department_id") != "" && fallback.ID == 0 {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
		return
	}
	sender := securitymail.New(h.d)
	answer, ok := routeutil.Import(w, r, h.d.Store, in, func() { sender = securitymail.New(h.d) },
		func(ctx context.Context, tx *store.Tx, row csvfile.Row, _ routeutil.LeaveOut) (importedAccount, error) {
			f := accountFields{Username: row.Get("username"), Email: row.Get("email"), FirstName: row.Get("first_name"), LastName: row.Get("last_name"),
				Language: row.Get("language"), TimeZone: row.Get("time_zone"), SendMail: send}
			if f.Username == "" {
				f.Username = suggestUsername(f.Email, f.FirstName, f.LastName)
			}
			v := importedAccount{Username: authn.NormalizeUsername(f.Username), Name: strings.TrimSpace(f.FirstName + " " + f.LastName), Email: f.Email}
			dept := fallback
			if name := row.Get("department"); name != "" {
				if dept, ok = byName[strings.ToLower(name)]; !ok {
					return v, routeutil.Cell("department", "import_department_unknown", kit.Vars{"value": name})
				}
			}
			if dept.ID == 0 {
				return v, routeutil.Cell("department", "import_cell_empty", nil)
			}
			v.Department = dept.Name
			role := row.Get("role")
			if m := tcxRole.FindStringSubmatch(role); m != nil {
				role = tcxRoles[m[1]]
			} else if role == "" {
				role = auth.RoleUser
			}
			role = strings.ToLower(role)
			no, err := assignable(ctx, tx, g, role, dept.ID)
			if err != nil {
				return v, err
			}
			if no != nil {
				no.Column = "role"
				return v, no
			}
			v.Role = routeutil.RoleLabel(ctx, r, tx, role)
			if f.Username == "" {
				return v, routeutil.Cell("username", "import_cell_empty", nil)
			}
			id, link, err := h.insertAccount(r, tx, newAccount{publicURL: publicURL, in: f, dept: dept.ID, role: role}, sender)
			if err != nil {
				return v, accountRefusal(r, err, accountField(err))
			}
			if !in.Check {
				v.ID, v.PasswordLink = routeutil.IDText(id), link
			}
			return v, nil
		},
		func(v *importedAccount, line int, ok bool) {
			v.Row, v.OK = line, ok
		})
	if !ok {
		return
	}
	sender.Wake()
	h.d.AccessChanged()
	kit.Created(w, r, answer)
}

// accountField is the column a refusal of insertAccount is about.
func accountField(err error) string {
	switch err {
	case authn.ErrEmail:
		return "email"
	case authn.ErrName, authn.ErrNameLink:
		return "first_name"
	case authn.ErrLanguage:
		return "language"
	case authn.ErrTimeZone:
		return "time_zone"
	}
	return "username"
}

// suggestUsername is the username Add a person suggests
// (web-ui/src/lib/people/add-person.ts): the address before the @, else
// first.last, in plain letters.
func suggestUsername(email, first, last string) string {
	keep := func(s, more string) string {
		return strings.Map(func(c rune) rune {
			if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune(more, c) {
				return c
			}
			return -1
		}, s)
	}
	local, _, found := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
	name := ""
	if found {
		name = keep(local, "._-")
	}
	if name == "" {
		var parts []string
		for _, w := range []string{first, last} {
			w = strings.ReplaceAll(strings.ToLower(norm.NFKD.String(w)), "ß", "ss")
			w = strings.Map(func(c rune) rune {
				if unicode.Is(unicode.Mn, c) {
					return -1
				}
				return c
			}, w)
			if w = keep(w, ""); w != "" {
				parts = append(parts, w)
			}
		}
		name = strings.Join(parts, ".")
	}
	return name[:min(len(name), 64)]
}

// exportHeader are the columns of the accounts export: the import's, then
// what an import does not read.
var exportHeader = []string{"username", "email", "first_name", "last_name", "department", "role", "language", "time_zone", "other_departments", "status"}

// export writes the accounts of the list, with its filters, as CSV. The
// import reads the file again; texts are written so that a spreadsheet
// never runs one as a formula.
func (h *handlers) export(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	where, args, some := accountFilter(r)
	rows := [][]string{}
	if some {
		ids, err := h.accountIDs(ctx, `SELECT a.id FROM accounts a WHERE `+where+` ORDER BY a.username`, args)
		if err != nil {
			routeutil.Internal(w, r, "export", err)
			return
		}
		for len(ids) > 0 {
			part := ids[:min(len(ids), 500)]
			ids = ids[len(part):]
			users, err := h.usersOf(r, part)
			if err != nil {
				routeutil.Internal(w, r, "export", err)
				return
			}
			for _, u := range users {
				dept, role := "", u.SystemRole
				var others []string
				for i, m := range u.Memberships {
					if i == 0 {
						dept, role = m.DepartmentName, m.Role
						continue
					}
					others = append(others, m.DepartmentName)
				}
				row := []string{u.Username, u.Email, u.FirstName, u.LastName, dept, role, u.Language, u.TimeZone, strings.Join(others, ", "), u.Status}
				for i := range row {
					row[i] = exportfile.Text(row[i])
				}
				rows = append(rows, row)
			}
		}
	}
	data, err := exportfile.CSV(exportHeader, rows)
	if err == nil {
		err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "account.exported", TargetType: "account",
				Details: map[string]any{"count": len(rows)}})
		})
	}
	if err != nil {
		routeutil.Internal(w, r, "export", err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+exportfile.Name("people", "csv", h.a.Now())+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
