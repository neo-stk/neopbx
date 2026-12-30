// Package people holds the routes of the People page: each account with its
// extension, its devices and whether calls reach it right now
// (GET /api/people), and one person (GET /api/people/{id}).
//
// The answer joins what the separate routes answer, each part under the
// permission of its own route, so the page shows nobody more than the old
// pages did: the account under account.view (as GET /api/users), the
// extension under extension.view in its department (GET /api/extensions),
// the devices and their registration under device.view there
// (GET /api/devices, GET /api/devices/registrations), the direct numbers
// under number.view (GET /api/dids), the status under the presence
// directory (GET /api/presence) and the voicemail box under voicemail.view
// (GET /api/voicemail/boxes). A part the caller may not see is left out,
// and the reach is "unknown" when it would need such a part.
// docs/people.md describes the page.
package people

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// The reach of a person: whether a call to them rings somewhere now.
const (
	// ReachReachable: at least one device of the extension is registered.
	ReachReachable = "reachable"
	// ReachUnreachable: the extension has devices and none is registered.
	ReachUnreachable = "unreachable"
	// ReachNoDevice: the extension has no device that is on.
	ReachNoDevice = "no_device"
	// ReachNoExtension: the caller sees no extension of the person.
	ReachNoExtension = "no_extension"
	// ReachExtensionOff: the extension is switched off.
	ReachExtensionOff = "extension_off"
	// ReachDisabled: the account is disabled.
	ReachDisabled = "disabled"
	// ReachUnknown: the caller may not see the devices, or the server has
	// no connection to the phone engine.
	ReachUnknown = "unknown"
)

type handlers struct {
	d *kit.Deps
}

// Register adds the group's routes.
func Register(d *kit.Deps) {
	h := &handlers{d: d}
	d.Router.Get("/api/people", h.list, d.RequirePermission("account.view"))
	d.Router.Get("/api/people/{id}", h.get, d.RequirePermission("account.view"))
}

// Extension is the part of a person's extension the page shows.
type Extension struct {
	ID               string `json:"id"`
	Number           string `json:"number"`
	Name             string `json:"name"`
	DepartmentID     string `json:"department_id"`
	DepartmentName   string `json:"department_name"`
	Enabled          bool   `json:"enabled"`
	OutboundCallerID string `json:"outbound_caller_id"`
}

// Device is one device of the extension with its registration.
type Device struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	ClientKind string `json:"client_kind"`
	Enabled    bool   `json:"enabled"`
	// State is online, offline or unknown (no connection to the engine).
	State      string      `json:"state"`
	LastSeenAt *httpx.Time `json:"last_seen_at"`
}

// Presence is the status and the line of the extension.
type Presence struct {
	Status        string `json:"status"`
	StatusMessage string `json:"status_message"`
	Line          string `json:"line"`
}

// Person is one row of the People page.
type Person struct {
	User routeutil.User `json:"user"`
	// Extension is nil when the person has none the caller may see.
	Extension *Extension `json:"extension"`
	// Devices is nil when the caller may not see the extension's devices.
	Devices []Device `json:"devices"`
	// DirectNumbers are the numbers (DIDs) that lead to the extension,
	// nil when the caller may not see numbers.
	DirectNumbers []string `json:"direct_numbers"`
	// Presence is nil outside the caller's presence directory.
	Presence *Presence `json:"presence"`
	// VoicemailBoxID is the extension's box, "" when it has none or the
	// caller may not see it.
	VoicemailBoxID string `json:"voicemail_box_id"`
	Reach          string `json:"reach"`
}

// Counts are the people of a list per reach, before the reach filter.
type Counts struct {
	Everyone    int `json:"everyone"`
	Reachable   int `json:"reachable"`
	Unreachable int `json:"unreachable"`
	NoDevice    int `json:"no_device"`
}

// Page is the answer of GET /api/people.
type Page struct {
	Items  []Person `json:"items"`
	Total  int      `json:"total"`
	Limit  int      `json:"limit"`
	Offset int      `json:"offset"`
	Counts Counts   `json:"counts"`
	// Engine is off, connected or disconnected: whether the registrations
	// are known.
	Engine string `json:"engine"`
}

// PersonAnswer is the answer of GET /api/people/{id}: the person,
// whether the registrations of the devices are known and what the reader
// may change.
type PersonAnswer struct {
	Person
	// Engine is off, connected or disconnected, as on the list.
	Engine string `json:"engine"`
	May    May    `json:"may"`
}

// May is what the reader may change of the person, each as the route that
// changes it decides for this person and their departments (#883), so
// the page offers a field only where saving it would pass.
type May struct {
	// EditAccount: PATCH /api/users/{id} and the account's actions
	// (account.edit over every department of the person, ranked above
	// them).
	EditAccount bool `json:"edit_account"`
	// ManageSignIn: with EditAccount, how the person signs in: a password
	// link, an app invitation, the mail address, the sign-in source and
	// turning off the second factor. For somebody who can open or set up a door
	// it takes door.edit too (access.OpensDoorBeyond).
	ManageSignIn bool `json:"manage_sign_in"`
	// DeleteAccount: DELETE /api/users/{id} (account.delete, the same way).
	DeleteAccount bool `json:"delete_account"`
	// ReleaseDirectoryEntry: POST /api/users/{id}/directory-entry/release
	// and PUT /api/users/{id}/sign-in-source, which take account.edit in every department (P151, #1826).
	ReleaseDirectoryEntry bool `json:"release_directory_entry"`
	// EditExtension and DeleteExtension: the extension's routes
	// (extension.edit, extension.delete in its department). For a person
	// without an extension EditExtension says whether the reader may give
	// them one: POST /api/extensions.
	EditExtension   bool `json:"edit_extension"`
	DeleteExtension bool `json:"delete_extension"`
	// EditStatus: the extension's status (one's own, or status.edit or
	// extension.edit in its department).
	EditStatus bool `json:"edit_status"`
	// EditForwarding: the extension's forwarding (one's own, or
	// forwarding.edit or extension.edit in its department).
	EditForwarding bool `json:"edit_forwarding"`
	// EditVoicemail: the extension's box (voicemail.edit in the box's
	// department).
	EditVoicemail bool `json:"edit_voicemail"`
}

// may works out May for the reader and the person's row.
func (h *handlers) may(ctx context.Context, g *access.Grants, p Person, id int64) (May, error) {
	var m May
	if id != g.AccountID {
		target, err := access.Load(ctx, h.d.Store, id)
		if err != nil {
			return m, err
		}
		m.EditAccount = g.CanManage(target, "account.edit")
		m.DeleteAccount = g.CanManage(target, "account.delete")
		if m.EditAccount {
			beyond, err := access.OpensDoorBeyond(ctx, h.d.Store, g, id)
			if err != nil {
				return m, err
			}
			m.ManageSignIn = !beyond
		}
		m.ReleaseDirectoryEntry = m.ManageSignIn && g.Scope("account.edit").All
	}
	if p.Extension != nil {
		dept, _ := routeutil.ParseID(p.Extension.DepartmentID)
		m.EditExtension = g.HasIn("extension.edit", dept)
		m.DeleteExtension = g.HasIn("extension.delete", dept)
		own := id == g.AccountID && g.ActsForSelf() || m.EditExtension
		m.EditStatus = own || g.HasIn("status.edit", dept)
		m.EditForwarding = own || g.HasIn("forwarding.edit", dept)
	} else {
		var err error
		if m.EditExtension, err = h.mayAddExtension(ctx, g, id); err != nil {
			return m, err
		}
	}
	if box, ok := routeutil.ParseID(p.VoicemailBoxID); ok {
		var dept int64
		err := h.d.Store.QueryRow(ctx, `SELECT department_id FROM voicemail_boxes WHERE id = ?`, box).Scan(&dept)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return m, err
		}
		m.EditVoicemail = err == nil && g.HasIn("voicemail.edit", dept)
	}
	return m, nil
}

// mayAddExtension reports whether the reader may give the account its
// extension: extension.edit in a department the account can have one in, and
// no extension yet, also none the reader does not see.
func (h *handlers) mayAddExtension(ctx context.Context, g *access.Grants, id int64) (bool, error) {
	scope := g.Scope("extension.edit")
	if scope.None() {
		return false, nil
	}
	var has int
	if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM extensions WHERE account_id = ?`, id).Scan(&has); err != nil || has > 0 {
		return false, err
	}
	target, err := access.Load(ctx, h.d.Store, id)
	if err != nil {
		return false, err
	}
	if scope.All {
		// Without a department and a system role no department takes them
		return target.SystemRole != "" || len(target.Memberships()) > 0, nil
	}
	for d := range target.Memberships() {
		if scope.Contains(d) {
			return true, nil
		}
	}
	// A system role reaches every department without a membership
	return target.SystemRole != "" && (id == g.AccountID && g.ActsForSelf() || g.CanManage(target, "account.edit")), nil
}

// candidate is what the list reads of every account it may show before
// it pages: enough to search, count and filter it. The rest of a person
// is read for the page only.
type candidate struct {
	id                                   int64
	username, email, first, last, status string
	// ext is the extension the caller may see, nil for none.
	ext *Extension
	// extID and dept are ext's, 0 without one.
	extID, dept int64
	// devicesOn and devicesOnline count the devices that are on and the
	// ones of those that are registered, when the caller may see them.
	devicesOn, devicesOnline int
	numbers                  []string
	reach                    string
	lastSignIn               httpx.Time
}

// people reads what the list needs of the accounts the condition picks,
// with one query each for the accounts with their extensions, their
// devices and the direct numbers, whatever the number of accounts.
// Filtering by reach and by the search happens after it, in Go: the reach
// needs the engine's registrations, which only the engine knows, and the
// search also matches direct numbers the caller may see.
func (h *handlers) people(ctx context.Context, g *access.Grants, where string, args []any, engine string, online map[string]bool) ([]candidate, error) {
	rows, err := h.d.Store.Query(ctx, `SELECT a.id, a.username, a.email, a.first_name, a.last_name, a.status, a.last_sign_in_at,
		e.id, e.number, e.name, e.department_id, e.enabled, e.outbound_caller_id
		FROM accounts a LEFT JOIN extensions e ON e.account_id = a.id
		WHERE `+where+` ORDER BY lower(a.first_name || ' ' || a.last_name), a.username`, args...)
	if err != nil {
		return nil, err
	}
	var list []candidate
	byExt := map[int64]int{}
	seesExtensions := !g.Scope("extension.view").None()
	for rows.Next() {
		var c candidate
		var extID, dept sql.NullInt64
		var number, name, outbound sql.NullString
		var enabled sql.NullInt64
		if err := rows.Scan(&c.id, &c.username, &c.email, &c.first, &c.last, &c.status, &c.lastSignIn,
			&extID, &number, &name, &dept, &enabled, &outbound); err != nil {
			rows.Close()
			return nil, err
		}
		if seesExtensions && extID.Valid && g.HasIn("extension.view", dept.Int64) {
			c.extID, c.dept = extID.Int64, dept.Int64
			c.ext = &Extension{ID: routeutil.IDText(extID.Int64), Number: number.String, Name: name.String,
				DepartmentID: routeutil.IDText(dept.Int64), Enabled: enabled.Int64 == 1, OutboundCallerID: outbound.String}
			byExt[c.extID] = len(list)
		}
		list = append(list, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(byExt) > 0 {
		devRows, err := h.d.Store.Query(ctx, `SELECT d.id, d.extension_id, d.enabled
			FROM devices d JOIN extensions e ON e.id = d.extension_id JOIN accounts a ON a.id = e.account_id
			WHERE `+where, args...)
		if err != nil {
			return nil, err
		}
		for devRows.Next() {
			var id, ext int64
			var enabled int
			if err := devRows.Scan(&id, &ext, &enabled); err != nil {
				devRows.Close()
				return nil, err
			}
			i, ok := byExt[ext]
			if !ok || enabled != 1 {
				continue
			}
			list[i].devicesOn++
			if engine == "connected" && online[astconf.DeviceEndpoint(routeutil.IDText(id))] {
				list[i].devicesOnline++
			}
		}
		devRows.Close()
		if err := devRows.Err(); err != nil {
			return nil, err
		}
	}
	if scope := g.Scope("number.view"); len(byExt) > 0 && !scope.None() {
		cond, cargs := scope.SQL("d.department_id")
		didRows, err := h.d.Store.Query(ctx, `SELECT d.number, d.destination_id FROM dids d
			WHERE d.destination_kind = ? AND `+cond+` ORDER BY d.number`, append([]any{calling.KindExtension}, cargs...)...)
		if err != nil {
			return nil, err
		}
		for didRows.Next() {
			var number, dest string
			if err := didRows.Scan(&number, &dest); err != nil {
				didRows.Close()
				return nil, err
			}
			ext, ok := routeutil.ParseID(dest)
			if !ok {
				continue
			}
			if i, ok := byExt[ext]; ok && g.HasIn("number.view", list[i].dept) {
				list[i].numbers = append(list[i].numbers, number)
			}
		}
		didRows.Close()
		if err := didRows.Err(); err != nil {
			return nil, err
		}
	}
	for i := range list {
		c := &list[i]
		if c.numbers == nil && c.ext != nil && g.HasIn("number.view", c.dept) {
			c.numbers = []string{}
		}
		c.reach = reachOfCandidate(g, *c, engine)
	}
	return list, nil
}

// reachOfCandidate is the reach the person's row shows, by ReachOf, as far
// as the caller may see the parts it needs.
func reachOfCandidate(g *access.Grants, c candidate, engine string) string {
	disabled := c.status == "disabled"
	switch {
	case g.Scope("extension.view").None():
		if disabled {
			return ReachDisabled
		}
		return ReachUnknown
	case c.ext == nil:
		// As GET /api/extensions?account_id= answers: an extension
		// outside the scope is not there
		if disabled {
			return ReachDisabled
		}
		return ReachNoExtension
	case !g.HasIn("device.view", c.dept):
		if disabled {
			return ReachDisabled
		}
		return ReachUnknown
	}
	return ReachOf(disabled, c.ext.Enabled, c.devicesOn, c.devicesOnline, engine)
}

// rows builds the rows of the page's people: their accounts, devices,
// status and voicemail boxes, each read once for the whole page.
func (h *handlers) rows(ctx context.Context, r *http.Request, g *access.Grants, page []candidate, engine string, online map[string]bool) ([]Person, error) {
	out := make([]Person, 0, len(page))
	if len(page) == 0 {
		return out, nil
	}
	ids := make([]int64, 0, len(page))
	var exts, deviceExts, boxExts []int64
	depts := map[int64]bool{}
	for _, c := range page {
		ids = append(ids, c.id)
		if c.ext == nil {
			continue
		}
		exts = append(exts, c.extID)
		depts[c.dept] = true
		if g.HasIn("device.view", c.dept) {
			deviceExts = append(deviceExts, c.extID)
		}
		if g.HasIn("voicemail.view", c.dept) {
			boxExts = append(boxExts, c.extID)
		}
	}
	accounts, err := authn.GetAccounts(ctx, h.d.Store, ids)
	if err != nil {
		return nil, err
	}
	found := make([]authn.Account, 0, len(page))
	kept := make([]candidate, 0, len(page))
	for _, c := range page {
		if a, ok := accounts[c.id]; ok {
			found = append(found, a)
			kept = append(kept, c)
		}
	}
	users, err := routeutil.UsersOf(ctx, r, h.d.Store, found)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	if len(depts) > 0 {
		list := make([]int64, 0, len(depts))
		for d := range depts {
			list = append(list, d)
		}
		in, args := store.In(list)
		if err := eachRow(ctx, h.d.Store, `SELECT id, name FROM departments WHERE id IN `+in, args, func(s scanner) error {
			var id int64
			var name string
			if err := s.Scan(&id, &name); err != nil {
				return err
			}
			names[id] = name
			return nil
		}); err != nil {
			return nil, err
		}
	}
	devices, err := calling.DevicesOf(ctx, h.d.Store, deviceExts)
	if err != nil {
		return nil, err
	}
	boxes := map[int64]int64{}
	if len(boxExts) > 0 {
		in, args := store.In(boxExts)
		if err := eachRow(ctx, h.d.Store, `SELECT id, extension_id FROM voicemail_boxes WHERE extension_id IN `+in, args, func(s scanner) error {
			var id, ext int64
			if err := s.Scan(&id, &ext); err != nil {
				return err
			}
			boxes[ext] = id
			return nil
		}); err != nil {
			return nil, err
		}
	}
	presences := map[int64]presence.Entry{}
	if h.d.Presence != nil && len(exts) > 0 {
		entries, err := h.d.Presence.Visible(ctx, g)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			presences[e.ExtensionID] = e
		}
	}
	for i, c := range kept {
		p := Person{User: users[i], Reach: c.reach}
		if c.ext != nil {
			x := *c.ext
			x.DepartmentName = names[c.dept]
			p.Extension = &x
			if c.numbers != nil {
				p.DirectNumbers = append([]string{}, c.numbers...)
				sort.Strings(p.DirectNumbers)
			}
			if e, ok := presences[c.extID]; ok {
				p.Presence = &Presence{Status: e.Status, StatusMessage: e.StatusMessage, Line: e.Line}
			}
			if id, ok := boxes[c.extID]; ok {
				p.VoicemailBoxID = routeutil.IDText(id)
			}
			if g.HasIn("device.view", c.dept) {
				p.Devices = make([]Device, 0, len(devices[c.extID]))
				for _, d := range devices[c.extID] {
					state := "unknown"
					if engine == "connected" {
						state = "offline"
						if online[d.Username] {
							state = "online"
						}
					}
					p.Devices = append(p.Devices, Device{ID: routeutil.IDText(d.ID), Name: d.Name, Kind: d.Kind,
						ClientKind: d.ClientKind, Enabled: d.Enabled, State: state, LastSeenAt: d.LastSeenAt})
				}
			}
		}
		out = append(out, p)
	}
	return out, nil
}

type scanner interface{ Scan(...any) error }

// eachRow runs a query and hands each row to fn.
func eachRow(ctx context.Context, q store.Querier, query string, args []any, fn func(scanner) error) error {
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// EngineState says whether the devices' registrations are known: "off"
// without a link to Asterisk, "disconnected" while the link is down and
// "connected" with the endpoints that are registered now.
func EngineState(p *pbx.Service) (string, map[string]bool, error) {
	_, connected, err := p.Registered(nil)
	switch {
	case errors.Is(err, pbx.ErrOff):
		return "off", nil, nil
	case err != nil:
		return "", nil, err
	case connected:
		return "connected", p.RegisteredEndpoints(), nil
	default:
		return "disconnected", nil, nil
	}
}

// ReachOf is the rule of a person's reach, from the account, the
// extension, the number of its devices that are on and of those that are
// registered, and the engine's state (EngineState). The People page and
// Admin Home both use it.
func ReachOf(disabled, extensionEnabled bool, devicesOn, devicesOnline int, engine string) string {
	switch {
	case disabled:
		return ReachDisabled
	case !extensionEnabled:
		return ReachExtensionOff
	case devicesOn == 0:
		return ReachNoDevice
	case engine != "connected":
		return ReachUnknown
	case devicesOnline > 0:
		return ReachReachable
	default:
		return ReachUnreachable
	}
}

// The flags of the list (?flag=), which the Admin home's rows open:
//
//   - FlagEmailUnconfirmed: the local accounts whose address links no
//     provider's person because nobody confirmed it (only accounts without
//     a system role link);
//   - FlagEmailDuplicate: the local accounts whose confirmed address another
//     local account has confirmed too, which links neither. Only the other
//     accounts in scope count: an admin never learns of an account they
//     may not see (#1039);
//   - FlagDirectoryEntryGone: the directory accounts the directory check
//     disabled because their entry is gone (console/identity);
//   - FlagDirectoryUnchecked: the active directory accounts whose entry
//     the directory check could not check for longer than the directory's
//     unchecked_alert_hours.
const (
	FlagEmailUnconfirmed   = "email_unconfirmed"
	FlagEmailDuplicate     = "email_duplicate"
	FlagDirectoryEntryGone = "directory_entry_gone"
	FlagDirectoryUnchecked = "directory_unchecked"
)

// FlagFilter is the condition of a flag on accounts a with its arguments,
// for one who sees the accounts of scope; false for an unknown flag.
func FlagFilter(flag string, scope access.Scope) (string, []any, bool) {
	switch flag {
	case FlagEmailUnconfirmed:
		return `(a.identity_source = 'local' AND a.system_role = '' AND a.email <> '' AND a.email_confirmed = 0)`, nil, true
	case FlagEmailDuplicate:
		seen, args := "", []any(nil)
		if !scope.All {
			var cond string
			cond, args = scope.SQL("m2.department_id")
			seen = ` AND o.id IN (SELECT m2.account_id FROM memberships m2 WHERE ` + cond + `)`
		}
		return `(a.identity_source = 'local' AND a.email_confirmed = 1 AND EXISTS (SELECT 1 FROM accounts o WHERE o.id <> a.id
			AND o.identity_source = 'local' AND o.email_confirmed = 1 AND lower(o.email) = lower(a.email)` + seen + `))`, args, true
	case FlagDirectoryEntryGone:
		return `(a.identity_source = 'ldap' AND a.status = 'disabled' AND a.directory_disabled_at IS NOT NULL)`, nil, true
	case FlagDirectoryUnchecked:
		return `(a.identity_source = 'ldap' AND a.status = 'active' AND a.directory_unchecked_late = 1)`, nil, true
	}
	return "", nil, false
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	reach := q.Get("reach")
	switch reach {
	case "", ReachReachable, ReachUnreachable, ReachNoDevice:
	default:
		routeutil.BadFilter(w, r, "reach")
		return
	}
	order, down := strings.CutPrefix(q.Get("sort"), "-")
	switch order {
	case "name", SortExtension, SortLastSignIn:
	case "":
		if down {
			routeutil.BadFilter(w, r, "sort")
			return
		}
	default:
		routeutil.BadFilter(w, r, "sort")
		return
	}
	ctx := r.Context()
	g := authn.Grants(r)
	scope := g.Scope("account.view")
	out := Page{Items: []Person{}, Limit: limit, Offset: offset, Engine: "off"}
	conds, args := []string{}, []any{}
	if !scope.All {
		cond, a := scope.SQL("m.department_id")
		conds = append(conds, `a.id IN (SELECT m.account_id FROM memberships m WHERE `+cond+`)`)
		args = append(args, a...)
	}
	if dept := q.Get("department_id"); dept != "" {
		id, ok := routeutil.ParseID(dept)
		if !ok || !scope.Contains(id) {
			kit.OK(w, r, out)
			return
		}
		conds = append(conds, `a.id IN (SELECT account_id FROM memberships WHERE department_id = ?)`)
		args = append(args, id)
	}
	if s := q.Get("status"); s != "" {
		conds = append(conds, `a.status = ?`)
		args = append(args, s)
	}
	if f := q.Get("flag"); f != "" {
		cond, a, ok := FlagFilter(f, scope)
		if !ok {
			routeutil.BadFilter(w, r, "flag")
			return
		}
		conds = append(conds, cond)
		args = append(args, a...)
	}
	text := strings.ToLower(strings.TrimSpace(q.Get("q")))
	where := "1=1"
	if len(conds) > 0 {
		where = strings.Join(conds, " AND ")
	}
	engine, online, err := EngineState(h.d.PBX)
	if err != nil {
		routeutil.Internal(w, r, "people", err)
		return
	}
	out.Engine = engine
	all, err := h.people(ctx, g, where, args, engine, online)
	if err != nil {
		routeutil.Internal(w, r, "people", err)
		return
	}
	matched := []candidate{}
	for _, c := range all {
		if text != "" && !matches(c, text) {
			continue
		}
		out.Counts.Everyone++
		switch c.reach {
		case ReachReachable:
			out.Counts.Reachable++
		case ReachUnreachable:
			out.Counts.Unreachable++
		case ReachNoDevice:
			out.Counts.NoDevice++
		}
		if reach != "" && c.reach != reach {
			continue
		}
		matched = append(matched, c)
	}
	sortCandidates(matched, order, down)
	out.Total = len(matched)
	if offset < len(matched) {
		end := min(offset+limit, len(matched))
		if out.Items, err = h.rows(ctx, r, g, matched[offset:end], engine, online); err != nil {
			routeutil.Internal(w, r, "person", err)
			return
		}
	}
	kit.OK(w, r, out)
}

// The orders of the list next to the one by name (?sort=, with "-" in
// front from the end).
const (
	SortExtension  = "extension"
	SortLastSignIn = "last_sign_in"
)

// sortCandidates puts the people, who come by name, into the order. People
// without an extension the caller sees, or who never signed in, come last
// either way.
func sortCandidates(list []candidate, order string, down bool) {
	switch order {
	case SortExtension:
		slices.SortStableFunc(list, func(a, b candidate) int {
			if a.ext == nil || b.ext == nil {
				return last(a.ext == nil, b.ext == nil)
			}
			return turn(cmp.Or(cmp.Compare(len(a.ext.Number), len(b.ext.Number)), cmp.Compare(a.ext.Number, b.ext.Number)), down)
		})
	case SortLastSignIn:
		slices.SortStableFunc(list, func(a, b candidate) int {
			if a.lastSignIn.IsZero() || b.lastSignIn.IsZero() {
				return last(a.lastSignIn.IsZero(), b.lastSignIn.IsZero())
			}
			return turn(a.lastSignIn.Compare(b.lastSignIn.Time), down)
		})
	default:
		if down {
			slices.Reverse(list)
		}
	}
}

func turn(c int, down bool) int {
	if down {
		return -c
	}
	return c
}

// last puts the one without a value behind the other.
func last(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// matches says whether a person matches the search: the name, the
// username, the address, the extension's number or a direct number. A
// direct number matches by its digits when the search is written as a
// number ("+49 30 23125-201", "(030) 23125201"); digits inside a word, such
// as a username's, do not.
func matches(c candidate, text string) bool {
	name := authn.Account{Username: c.username, FirstName: c.first, LastName: c.last}.DisplayName()
	for _, s := range []string{name, c.first + " " + c.last, c.username, c.email} {
		if strings.Contains(strings.ToLower(s), text) {
			return true
		}
	}
	if c.ext != nil && strings.Contains(c.ext.Number, text) {
		return true
	}
	digits, ok := numberDigits(text)
	if !ok {
		return false
	}
	for _, n := range c.numbers {
		if d, _ := numberDigits(n); strings.Contains(d, digits) {
			return true
		}
	}
	return false
}

// numberDigits gives the digits of text when text is written as a phone
// number: digits with spaces, dashes, dots, slashes, brackets and a leading
// plus, and at least one digit.
func numberDigits(text string) (string, bool) {
	var b strings.Builder
	for i, r := range text {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0, r == ' ', r == '-', r == '.', r == '/', r == '(', r == ')':
		default:
			return "", false
		}
	}
	return b.String(), b.Len() > 0
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.account_not_found", "account_not_found")
	if !ok {
		return
	}
	ctx := r.Context()
	a, found, err := authn.GetAccount(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	g := authn.Grants(r)
	see := false
	if found {
		if see, err = routeutil.Reaches(ctx, h.d.Store, g, "account.view", id); err != nil {
			routeutil.Internal(w, r, "scope", err)
			return
		}
	}
	if !found || !see && id != g.AccountID {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.account_not_found", "account_not_found")
		return
	}
	engine, online, err := EngineState(h.d.PBX)
	if err != nil {
		routeutil.Internal(w, r, "people", err)
		return
	}
	list, err := h.people(ctx, g, "a.id = ?", []any{a.ID}, engine, online)
	if err != nil {
		routeutil.Internal(w, r, "people", err)
		return
	}
	rows, err := h.rows(ctx, r, g, list, engine, online)
	if err != nil {
		routeutil.Internal(w, r, "person", err)
		return
	}
	if len(rows) == 0 {
		// Removed between the two reads
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.account_not_found", "account_not_found")
		return
	}
	may, err := h.may(ctx, g, rows[0], a.ID)
	if err != nil {
		routeutil.Internal(w, r, "person", err)
		return
	}
	kit.OK(w, r, PersonAnswer{Person: rows[0], Engine: engine, May: may})
}
