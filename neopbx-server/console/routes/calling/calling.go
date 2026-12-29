// Package calling holds the routes of core calling: extensions and their
// devices, the number space, provider templates, trunks and their
// departments, DIDs, inbound and outbound rules with their dry run,
// blocked numbers, refused ranges, the emergency route, the calling
// settings, the call journal, the live calls and the call control seed.
// docs/calling.md describes the model.
//
// A record outside the departments a permission reaches answers 404, as
// everywhere. Records of the whole server (trunks, the server's rules and
// blocked numbers, refused ranges) are changed only with a permission
// from a system role.
package calling

import (
	"cmp"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/siplogins"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/lines"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
	s *calling.Store
	// tests lets one connection test of a line run at a time.
	tests lines.TestGate
	// logins counts the SIP logins and devices an account gets (#1152,
	// P91, P98)
	logins *siplogins.Limits
	// chats reads the messages with somebody for the history
	chats *chat.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Calling == nil {
		return
	}
	o := chat.Options{DB: d.Store, Now: a.Now}
	if d.Queues != nil && d.Queues.Manager != nil {
		o.Queues = d.Queues.Manager
	}
	h := &handlers{d: d, a: a, s: d.Calling, logins: siplogins.For(d), chats: chat.New(o)}
	h.registerExtensions()
	h.registerTrunks()
	h.registerRules()
	h.registerCalls()
	h.registerMissed()
	h.registerCallLog()
	h.registerTrunkPages()
	h.registerLines()
	h.registerControl()
	h.registerEmergencyCheck()
}

// fail answers an error: a refusal of the store with its code, anything
// else as 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		vars := kit.Vars{}
		for k, v := range p.Vars {
			vars[k] = v
		}
		kit.FailCode(w, r, p.Status, kit.T(r, "api_errors."+cmp.Or(p.Text, p.Code), vars), p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

// problem answers a refusal of the store.
func problem(w http.ResponseWriter, r *http.Request, err error) {
	fail(w, r, "", err)
}

// pathID reads the id in the path; a bad one answers like a missing
// record.
func pathID(w http.ResponseWriter, r *http.Request, name string, missing error) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		problem(w, r, missing)
		return 0, false
	}
	return id, true
}

// reach checks a record of a department: one the view permission does not
// reach answers 404, one it reaches but the needed permission does not
// answers 403.
func reach(w http.ResponseWriter, r *http.Request, view, need string, department int64, missing error) bool {
	g := authn.Grants(r)
	if !g.HasIn(view, department) && !g.HasIn(need, department) {
		problem(w, r, missing)
		return false
	}
	if !g.HasIn(need, department) {
		routeutil.Forbidden(w, r, need)
		return false
	}
	return true
}

// reachServer checks a record of the whole server (department nil): any
// grant of the view permission sees it; changing it (an .edit
// permission) needs the permission in every department.
func reachServer(w http.ResponseWriter, r *http.Request, view, need string, department *int64, missing error) bool {
	if department != nil {
		return reach(w, r, view, need, *department, missing)
	}
	g := authn.Grants(r)
	if g.Scope(view).None() && g.Scope(need).None() {
		problem(w, r, missing)
		return false
	}
	if strings.HasSuffix(need, ".edit") && !g.Scope(need).All {
		routeutil.ForbiddenServer(w, r, need)
		return false
	}
	return true
}

// write runs a change and its audit entry in one transaction, and tells
// the engine and Asterisk after it was committed.
func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		if !errors.Is(err, routeutil.ErrAnswered) {
			fail(w, r, where, err)
		}
		return false
	}
	h.s.Changed()
	return true
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

func page[T any](items []T, total, limit, offset int) kit.Page[T] {
	return kit.Page[T]{Items: items, Total: total, Limit: limit, Offset: offset}
}

// departmentFor picks the department of a new record: the one asked for,
// else the default department.
func (h *handlers) departmentFor(r *http.Request, asked string) (int64, error) {
	if asked != "" {
		id, ok := routeutil.ParseID(asked)
		if !ok {
			return 0, calling.ErrDepartmentInvalid
		}
		return id, nil
	}
	return access.DefaultDepartment(r.Context(), h.d.Store)
}

// off answers a request that needs the call engine while the server runs
// without Asterisk.
func off(w http.ResponseWriter, r *http.Request) {
	kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.pbx_asterisk_off", nil), "asterisk_off")
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

// RevealsPerHour is how many SIP passwords one account gets an hour
// (package siplogins).
const RevealsPerHour = siplogins.LoginsPerHour
