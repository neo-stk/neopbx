// Package ringgroups holds the routes of ring groups, paging groups and
// the intercom settings (docs/ring-groups.md). A group belongs to a
// department: ringgroup.view and ringgroup.edit count in it, and a group
// the permission does not reach answers 404. Members and senders must be
// extensions the editor can see (extension.view or ringgroup.edit in
// their department). The intercom settings belong to the whole server and
// change only with ringgroup.edit from a system role.
package ringgroups

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

type handlers struct {
	d *kit.Deps
	s *ringgroups.Store
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Calling == nil {
		return
	}
	h := &handlers{d: d, s: ringgroups.For(d.Calling)}
	view, edit := d.RequirePermission("ringgroup.view"), d.RequirePermission("ringgroup.edit")
	d.Router.Get("/api/ring-groups", h.listRingGroups, view)
	d.Router.Post("/api/ring-groups", h.createRingGroup, edit)
	d.Router.Get("/api/ring-groups/{id}", h.getRingGroup, view)
	d.Router.Patch("/api/ring-groups/{id}", h.updateRingGroup, edit)
	d.Router.Delete("/api/ring-groups/{id}", h.deleteRingGroup, edit)

	d.Router.Get("/api/paging-groups", h.listPagingGroups, view)
	d.Router.Post("/api/paging-groups", h.createPagingGroup, edit)
	d.Router.Get("/api/paging-groups/{id}", h.getPagingGroup, view)
	d.Router.Patch("/api/paging-groups/{id}", h.updatePagingGroup, edit)
	d.Router.Delete("/api/paging-groups/{id}", h.deletePagingGroup, edit)

	d.Router.Get("/api/intercom/settings", h.getIntercom, view)
	d.Router.Patch("/api/intercom/settings", h.setIntercom, edit)
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

// fail answers an error: a refusal with its code, anything else as 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func problem(w http.ResponseWriter, r *http.Request, err error) { fail(w, r, "", err) }

// write runs a change and its audit entry in one transaction and tells
// the engine and Asterisk after the commit.
func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, where, err)
		return false
	}
	h.d.Calling.Changed()
	return true
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

// reach checks a group of a department: one the view permission does not
// reach answers 404, one it reaches without the needed permission 403.
func reach(w http.ResponseWriter, r *http.Request, need string, department int64, missing error) bool {
	g := authn.Grants(r)
	if !g.HasIn("ringgroup.view", department) && !g.HasIn(need, department) {
		problem(w, r, missing)
		return false
	}
	if !g.HasIn(need, department) {
		routeutil.Forbidden(w, r)
		return false
	}
	return true
}

// seesExtensions checks that the editor may name these extensions as
// members or senders: they can see them, or change ring groups in their
// department. An id that is no extension passes here; the store refuses
// it with members_invalid.
func (h *handlers) seesExtensions(w http.ResponseWriter, r *http.Request, ids []int64) bool {
	depts, err := ringgroups.MemberDepartments(r.Context(), h.d.Store, ids)
	if err != nil {
		routeutil.Internal(w, r, "members", err)
		return false
	}
	g := authn.Grants(r)
	for _, d := range depts {
		if !g.HasIn("extension.view", d) && !g.HasIn("ringgroup.edit", d) {
			problem(w, r, ringgroups.ErrMembersInvalid)
			return false
		}
	}
	return true
}

// seesDestination checks that the editor may send calls to a destination:
// they can see its department as a ring group or extension editor would.
func (h *handlers) seesDestination(w http.ResponseWriter, r *http.Request, d *calling.Destination) bool {
	if d == nil {
		return true
	}
	dept, err := calling.DestinationDepartment(r.Context(), h.d.Store, *d)
	if err != nil {
		problem(w, r, calling.ErrDestinationInvalid)
		return false
	}
	g := authn.Grants(r)
	if !g.HasIn("ringgroup.view", dept) && !g.HasIn("extension.view", dept) {
		problem(w, r, calling.ErrDestinationInvalid)
		return false
	}
	return true
}

// parseIDs reads a list of extension ids.
func parseIDs(list []string) ([]int64, bool) {
	out := make([]int64, 0, len(list))
	for _, v := range list {
		id, ok := routeutil.ParseID(v)
		if !ok {
			return nil, false
		}
		out = append(out, id)
	}
	return out, true
}

func asMembers(ids []int64) []ringgroups.Member {
	out := make([]ringgroups.Member, len(ids))
	for i, id := range ids {
		out[i] = ringgroups.Member{ExtensionID: id}
	}
	return out
}

func filter(w http.ResponseWriter, r *http.Request) (ringgroups.Filter, bool) {
	f := ringgroups.Filter{Search: r.URL.Query().Get("q")}
	if v := r.URL.Query().Get("department_id"); v != "" {
		id, ok := routeutil.ParseID(v)
		if !ok {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.filter_invalid", "filter_invalid")
			return f, false
		}
		f.DepartmentID = id
	}
	return f, true
}

func departmentFor(r *http.Request, d *kit.Deps, asked *string) (int64, error) {
	if asked != nil && *asked != "" {
		id, ok := routeutil.ParseID(*asked)
		if !ok {
			return 0, calling.ErrDepartmentInvalid
		}
		return id, nil
	}
	return access.DefaultDepartment(r.Context(), d.Store)
}

func page[T any](items []T, total, limit, offset int) kit.Page[T] {
	return kit.Page[T]{Items: items, Total: total, Limit: limit, Offset: offset}
}

// Ring groups.

type ringGroupFields struct {
	Number       *string             `json:"number"`
	Name         *string             `json:"name"`
	DepartmentID *string             `json:"department_id"`
	Strategy     *string             `json:"strategy"`
	RingSeconds  *int                `json:"ring_seconds"`
	NoAnswer     optionalDestination `json:"no_answer_destination"`
	MemberIDs    *[]string           `json:"member_ids"`
	// The group's office hours (#316)
	calling.HoursPatch
}

// optionalDestination tells a destination that was sent, null included,
// from one that was left out.
type optionalDestination struct {
	Set   bool
	Value *calling.Destination
}

func (o *optionalDestination) UnmarshalJSON(b []byte) error {
	o.Set = true
	return json.Unmarshal(b, &o.Value)
}

func (h *handlers) listRingGroups(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	f, ok := filter(w, r)
	if !ok {
		return
	}
	items, total, err := ringgroups.ListRingGroups(r.Context(), h.d.Store, authn.Grants(r).Scope("ringgroup.view"), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

// apply puts the sent fields onto g and checks what the editor may name.
func (h *handlers) applyRingGroup(w http.ResponseWriter, r *http.Request, in ringGroupFields, g *ringgroups.RingGroup) bool {
	if in.Number != nil {
		g.Number = *in.Number
	}
	if in.Name != nil {
		g.Name = *in.Name
	}
	if in.DepartmentID != nil {
		id, err := departmentFor(r, h.d, in.DepartmentID)
		if err != nil {
			problem(w, r, err)
			return false
		}
		g.DepartmentID = id
	}
	if in.Strategy != nil {
		g.Strategy = *in.Strategy
	}
	if in.RingSeconds != nil {
		g.RingSeconds = *in.RingSeconds
	}
	if in.NoAnswer.Set {
		g.NoAnswer = in.NoAnswer.Value
		if g.NoAnswer != nil && g.NoAnswer.Kind == "" && g.NoAnswer.ID == "" {
			g.NoAnswer = nil
		}
		if !h.seesDestination(w, r, g.NoAnswer) {
			return false
		}
	}
	in.HoursPatch.Apply(&g.OfficeHours)
	for _, d := range []calling.DestPatch{in.ClosedDestination, in.BreakDestination, in.HolidayDestination} {
		if d.Set && !h.seesDestination(w, r, d.Value) {
			return false
		}
	}
	if in.MemberIDs != nil {
		ids, ok := parseIDs(*in.MemberIDs)
		if !ok {
			problem(w, r, ringgroups.ErrMembersInvalid)
			return false
		}
		if !h.seesExtensions(w, r, ids) {
			return false
		}
		g.Members = asMembers(ids)
	}
	return true
}

func (h *handlers) createRingGroup(w http.ResponseWriter, r *http.Request) {
	var in ringGroupFields
	if !kit.Bind(w, r, &in) {
		return
	}
	dept, err := departmentFor(r, h.d, in.DepartmentID)
	if err != nil {
		problem(w, r, err)
		return
	}
	g := ringgroups.RingGroup{DepartmentID: dept}
	in.DepartmentID = nil
	if !authn.Grants(r).HasIn("ringgroup.edit", dept) {
		routeutil.Forbidden(w, r)
		return
	}
	if !h.applyRingGroup(w, r, in, &g) {
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.CreateRingGroup(r.Context(), tx, g); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "ring_group.created", TargetType: "ring_group", TargetID: idText(id),
			DepartmentID: g.DepartmentID, Details: map[string]any{"number": g.Number, "name": g.Name, "strategy": g.Strategy, "members": len(g.Members)}})
	}) {
		return
	}
	h.answerRingGroup(w, r, id, http.StatusCreated)
}

func (h *handlers) answerRingGroup(w http.ResponseWriter, r *http.Request, id int64, status int) {
	g, err := ringgroups.GetRingGroup(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if status == http.StatusCreated {
		kit.Created(w, r, g)
		return
	}
	kit.OK(w, r, g)
}

func (h *handlers) ringGroup(w http.ResponseWriter, r *http.Request, need string) (ringgroups.RingGroup, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		problem(w, r, ringgroups.ErrRingGroupNotFound)
		return ringgroups.RingGroup{}, false
	}
	g, err := ringgroups.GetRingGroup(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return g, false
	}
	return g, reach(w, r, need, g.DepartmentID, ringgroups.ErrRingGroupNotFound)
}

func (h *handlers) getRingGroup(w http.ResponseWriter, r *http.Request) {
	if g, ok := h.ringGroup(w, r, "ringgroup.view"); ok {
		kit.OK(w, r, g)
	}
}

func (h *handlers) updateRingGroup(w http.ResponseWriter, r *http.Request) {
	g, ok := h.ringGroup(w, r, "ringgroup.edit")
	if !ok {
		return
	}
	var in ringGroupFields
	if !kit.Bind(w, r, &in) {
		return
	}
	from := g.DepartmentID
	if !h.applyRingGroup(w, r, in, &g) {
		return
	}
	if g.DepartmentID != from && !authn.Grants(r).HasIn("ringgroup.edit", g.DepartmentID) {
		routeutil.Forbidden(w, r)
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := h.s.UpdateRingGroup(r.Context(), tx, g); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "ring_group.updated", TargetType: "ring_group", TargetID: idText(g.ID),
			DepartmentID: g.DepartmentID, Details: map[string]any{"number": g.Number, "strategy": g.Strategy, "members": len(g.Members)}})
	}) {
		return
	}
	h.answerRingGroup(w, r, g.ID, http.StatusOK)
}

func (h *handlers) deleteRingGroup(w http.ResponseWriter, r *http.Request) {
	g, ok := h.ringGroup(w, r, "ringgroup.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.DeleteRingGroup(r.Context(), tx, g.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "ring_group.deleted", TargetType: "ring_group", TargetID: idText(g.ID),
			DepartmentID: g.DepartmentID, Details: map[string]any{"number": g.Number, "name": g.Name}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// Paging groups.

type pagingGroupFields struct {
	Number       *string   `json:"number"`
	Name         *string   `json:"name"`
	DepartmentID *string   `json:"department_id"`
	Senders      *string   `json:"senders"`
	SenderIDs    *[]string `json:"sender_ids"`
	IncludeBusy  *bool     `json:"include_busy"`
	MaxSeconds   *int      `json:"max_seconds"`
	MemberIDs    *[]string `json:"member_ids"`
}

func (h *handlers) listPagingGroups(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	f, ok := filter(w, r)
	if !ok {
		return
	}
	items, total, err := ringgroups.ListPagingGroups(r.Context(), h.d.Store, authn.Grants(r).Scope("ringgroup.view"), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

func (h *handlers) applyPagingGroup(w http.ResponseWriter, r *http.Request, in pagingGroupFields, g *ringgroups.PagingGroup) bool {
	if in.Number != nil {
		g.Number = *in.Number
	}
	if in.Name != nil {
		g.Name = *in.Name
	}
	if in.DepartmentID != nil {
		id, err := departmentFor(r, h.d, in.DepartmentID)
		if err != nil {
			problem(w, r, err)
			return false
		}
		g.DepartmentID = id
	}
	if in.Senders != nil {
		g.Senders = *in.Senders
		if g.Senders != ringgroups.SendersListed {
			g.SenderList = nil
		}
	}
	if in.IncludeBusy != nil {
		g.IncludeBusy = *in.IncludeBusy
	}
	if in.MaxSeconds != nil {
		g.MaxSeconds = *in.MaxSeconds
	}
	for _, list := range []struct {
		ids *[]string
		to  *[]ringgroups.Member
		bad error
	}{{in.MemberIDs, &g.Members, ringgroups.ErrMembersInvalid}, {in.SenderIDs, &g.SenderList, ringgroups.ErrSendersInvalid}} {
		if list.ids == nil {
			continue
		}
		ids, ok := parseIDs(*list.ids)
		if !ok {
			problem(w, r, list.bad)
			return false
		}
		if !h.seesExtensions(w, r, ids) {
			return false
		}
		*list.to = asMembers(ids)
	}
	return true
}

func (h *handlers) createPagingGroup(w http.ResponseWriter, r *http.Request) {
	var in pagingGroupFields
	if !kit.Bind(w, r, &in) {
		return
	}
	dept, err := departmentFor(r, h.d, in.DepartmentID)
	if err != nil {
		problem(w, r, err)
		return
	}
	in.DepartmentID = nil
	if !authn.Grants(r).HasIn("ringgroup.edit", dept) {
		routeutil.Forbidden(w, r)
		return
	}
	g := ringgroups.PagingGroup{DepartmentID: dept, Senders: ringgroups.SendersDepartment, MaxSeconds: ringgroups.DefaultMaxSeconds}
	if !h.applyPagingGroup(w, r, in, &g) {
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.CreatePagingGroup(r.Context(), tx, g); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "paging_group.created", TargetType: "paging_group", TargetID: idText(id),
			DepartmentID: g.DepartmentID, Details: map[string]any{"number": g.Number, "name": g.Name, "senders": g.Senders, "members": len(g.Members)}})
	}) {
		return
	}
	h.answerPagingGroup(w, r, id, http.StatusCreated)
}

func (h *handlers) answerPagingGroup(w http.ResponseWriter, r *http.Request, id int64, status int) {
	g, err := ringgroups.GetPagingGroup(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if status == http.StatusCreated {
		kit.Created(w, r, g)
		return
	}
	kit.OK(w, r, g)
}

func (h *handlers) pagingGroup(w http.ResponseWriter, r *http.Request, need string) (ringgroups.PagingGroup, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		problem(w, r, ringgroups.ErrPagingGroupNotFound)
		return ringgroups.PagingGroup{}, false
	}
	g, err := ringgroups.GetPagingGroup(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return g, false
	}
	return g, reach(w, r, need, g.DepartmentID, ringgroups.ErrPagingGroupNotFound)
}

func (h *handlers) getPagingGroup(w http.ResponseWriter, r *http.Request) {
	if g, ok := h.pagingGroup(w, r, "ringgroup.view"); ok {
		kit.OK(w, r, g)
	}
}

func (h *handlers) updatePagingGroup(w http.ResponseWriter, r *http.Request) {
	g, ok := h.pagingGroup(w, r, "ringgroup.edit")
	if !ok {
		return
	}
	var in pagingGroupFields
	if !kit.Bind(w, r, &in) {
		return
	}
	from := g.DepartmentID
	if !h.applyPagingGroup(w, r, in, &g) {
		return
	}
	if g.DepartmentID != from && !authn.Grants(r).HasIn("ringgroup.edit", g.DepartmentID) {
		routeutil.Forbidden(w, r)
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := h.s.UpdatePagingGroup(r.Context(), tx, g); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "paging_group.updated", TargetType: "paging_group", TargetID: idText(g.ID),
			DepartmentID: g.DepartmentID, Details: map[string]any{"number": g.Number, "senders": g.Senders, "members": len(g.Members)}})
	}) {
		return
	}
	h.answerPagingGroup(w, r, g.ID, http.StatusOK)
}

func (h *handlers) deletePagingGroup(w http.ResponseWriter, r *http.Request) {
	g, ok := h.pagingGroup(w, r, "ringgroup.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.DeletePagingGroup(r.Context(), tx, g.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "paging_group.deleted", TargetType: "paging_group", TargetID: idText(g.ID),
			DepartmentID: g.DepartmentID, Details: map[string]any{"number": g.Number, "name": g.Name}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// Intercom settings.

func (h *handlers) getIntercom(w http.ResponseWriter, r *http.Request) {
	set, err := ringgroups.GetIntercom(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, set)
}

func (h *handlers) setIntercom(w http.ResponseWriter, r *http.Request) {
	if !authn.Grants(r).Scope("ringgroup.edit").All {
		routeutil.Forbidden(w, r)
		return
	}
	var in struct {
		Code  *string `json:"code"`
		Scope *string `json:"scope"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	set, err := ringgroups.GetIntercom(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if in.Code != nil {
		set.Code = *in.Code
	}
	if in.Scope != nil {
		set.Scope = *in.Scope
	}
	if !h.write(w, r, "save", func(tx *store.Tx) error {
		if err := h.s.SetIntercom(r.Context(), tx, set); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "intercom.settings_updated", TargetType: "settings", TargetID: "intercom",
			Details: map[string]any{"dial_prefix": set.Code, "scope": set.Scope}})
	}) {
		return
	}
	kit.OK(w, r, set)
}
