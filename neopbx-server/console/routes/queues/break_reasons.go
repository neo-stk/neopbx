package queues

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
)

// myBreakReasons serves GET /api/me/agent/break-reasons. Any signed-in
// account with an extension may call it without extra permissions; it
// returns only server-wide reasons (department_id null) and reasons of
// the account's own extension's department. Accounts without an extension
// receive 409 queue_no_extension.
func (h *handlers) myBreakReasons(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	x, ok := h.own(w, r)
	if !ok {
		return
	}
	items, total, err := queuestore.ListBreakReasonsForDepartment(r.Context(), h.d.Store, x.DepartmentID, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list break reasons", err)
		return
	}
	kit.OK(w, r, kit.Page[queuestore.BreakReason]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// listBreakReasons serves GET /api/queues/break-reasons (requires
// queue.view). Without department_id it lists server-wide reasons and
// reasons of departments where the caller holds queue.view; with
// department_id it lists only that department's reasons when in scope.
func (h *handlers) listBreakReasons(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	var deptID *int64
	if v := r.URL.Query().Get("department_id"); v != "" {
		id, ok := routeutil.ParseID(v)
		if !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
		deptID = &id
	}
	scope := authn.Grants(r).Scope("queue.view")
	items, total, err := queuestore.ListBreakReasons(r.Context(), h.d.Store, scope, !scope.None(), deptID, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list break reasons", err)
		return
	}
	kit.OK(w, r, kit.Page[queuestore.BreakReason]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// reachBreakReason checks whether the caller may manage a break reason:
// server-wide reasons require system-wide queue.edit (403 otherwise);
// department-scoped reasons require queue.edit in that department (404
// when outside queue.view and queue.edit, 403 when only queue.view).
func reachBreakReason(w http.ResponseWriter, r *http.Request, dept *int64) bool {
	g := authn.Grants(r)
	if dept == nil {
		if !g.Scope("queue.edit").All {
			routeutil.ForbiddenServer(w, r, "queue.edit")
			return false
		}
		return true
	}
	if !g.HasIn("queue.view", *dept) && !g.HasIn("queue.edit", *dept) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.not_found", "not_found")
		return false
	}
	if !g.HasIn("queue.edit", *dept) {
		routeutil.Forbidden(w, r, "queue.edit")
		return false
	}
	return true
}

// createBreakReason serves POST /api/queues/break-reasons (requires
// queue.edit). Creating a server-wide reason (department_id omitted or
// null) requires system-wide queue.edit; creating a department reason
// requires queue.edit in that department.
func (h *handlers) createBreakReason(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DepartmentID *string `json:"department_id"`
		Name         string  `json:"name"`
		Position     int     `json:"position"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	var dept *int64
	if in.DepartmentID != nil && *in.DepartmentID != "" {
		id, ok := routeutil.ParseID(*in.DepartmentID)
		if !ok {
			fail(w, r, "", calling.ErrDepartmentNotFound)
			return
		}
		dept = &id
	}
	if !reachBreakReason(w, r, dept) {
		return
	}
	var created queuestore.BreakReason
	if !h.write(w, r, "create break reason", func(tx *store.Tx) error {
		var err error
		created, err = h.s.Store.CreateBreakReason(r.Context(), tx, dept, in.Name, in.Position)
		if err != nil {
			return err
		}
		var auditDept int64
		if created.Department != nil {
			auditDept = *created.Department
		}
		return audit(r, tx, auditlog.Entry{
			Action:       "queue.break_reason_created",
			TargetType:   "queue_break_reason",
			TargetID:     idText(created.ID),
			DepartmentID: auditDept,
			Details:      map[string]any{"name": created.Name, "position": created.Position},
		})
	}) {
		return
	}
	kit.Created(w, r, created)
}

// updateBreakReason serves PATCH /api/queues/break-reasons/{id} (requires
// queue.edit in the reason's department, or system-wide queue.edit for
// server-wide reasons).
func (h *handlers) updateBreakReason(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.not_found", "not_found")
		return
	}
	cur, found, err := queuestore.GetBreakReason(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read break reason", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.not_found", "not_found")
		return
	}
	if !reachBreakReason(w, r, cur.Department) {
		return
	}
	var in struct {
		Name     *string `json:"name"`
		Position *int    `json:"position"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Name == nil && in.Position == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	name := cur.Name
	if in.Name != nil {
		name = *in.Name
	}
	pos := cur.Position
	if in.Position != nil {
		pos = *in.Position
	}
	var updated queuestore.BreakReason
	if !h.write(w, r, "update break reason", func(tx *store.Tx) error {
		var err error
		updated, err = h.s.Store.UpdateBreakReason(r.Context(), tx, id, name, pos)
		if err != nil {
			return err
		}
		var auditDept int64
		if updated.Department != nil {
			auditDept = *updated.Department
		}
		return audit(r, tx, auditlog.Entry{
			Action:       "queue.break_reason_updated",
			TargetType:   "queue_break_reason",
			TargetID:     idText(updated.ID),
			DepartmentID: auditDept,
			Details:      map[string]any{"name": updated.Name, "position": updated.Position},
		})
	}) {
		return
	}
	kit.OK(w, r, updated)
}

// deleteBreakReason serves DELETE /api/queues/break-reasons/{id} (requires
// queue.edit in the reason's department, or system-wide queue.edit for
// server-wide reasons).
func (h *handlers) deleteBreakReason(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.not_found", "not_found")
		return
	}
	cur, found, err := queuestore.GetBreakReason(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read break reason", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.not_found", "not_found")
		return
	}
	if !reachBreakReason(w, r, cur.Department) {
		return
	}
	if !h.write(w, r, "delete break reason", func(tx *store.Tx) error {
		if err := h.s.Store.DeleteBreakReason(r.Context(), tx, id); err != nil {
			return err
		}
		var auditDept int64
		if cur.Department != nil {
			auditDept = *cur.Department
		}
		return audit(r, tx, auditlog.Entry{
			Action:       "queue.break_reason_deleted",
			TargetType:   "queue_break_reason",
			TargetID:     idText(cur.ID),
			DepartmentID: auditDept,
			Details:      map[string]any{"name": cur.Name},
		})
	}) {
		return
	}
	kit.OK(w, r, nil)
}
