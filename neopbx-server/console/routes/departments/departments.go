// Package departments holds the routes of departments and their members.
// A department role reaches only its own department; adding, changing and
// removing a member needs department.members there and a rank above the
// member's role.
package departments

import (
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d, a: a}
	d.Router.Get("/api/departments", h.list, d.RequirePermission("department.view"))
	d.Router.Post("/api/departments", h.create, d.RequirePermission("department.create"))
	d.Router.Get("/api/departments/{id}", h.get, d.RequirePermission("department.view"))
	d.Router.Patch("/api/departments/{id}", h.update, d.RequirePermission("department.edit"))
	d.Router.Delete("/api/departments/{id}", h.remove, d.RequirePermission("department.delete"))
	d.Router.Get("/api/departments/{id}/members", h.members, d.RequirePermission("department.view"))
	// The memberships of an account with a system role decide its panel
	// caps with it (P151d): the handlers call signinsettings.ChangeRoles
	roles := signinsettings.ChangesPart(d, a, signinsettings.AreaRoles)
	d.Router.Put("/api/departments/{id}/members/{user_id}", h.setMember, d.RequirePermission("department.members"), roles)
	d.Router.Delete("/api/departments/{id}/members/{user_id}", h.removeMember, d.RequirePermission("department.members"), roles)
}

func notFound(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
}

// department reads the department of the path when permission reaches it;
// one it does not reach answers 404 like one that does not exist.
func (h *handlers) department(w http.ResponseWriter, r *http.Request, permission string) (access.Department, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.department_not_found", "department_not_found")
	if !ok {
		return access.Department{}, false
	}
	g := authn.Grants(r)
	if !g.HasIn("department.view", id) && !g.HasIn(permission, id) {
		notFound(w, r)
		return access.Department{}, false
	}
	d, found, err := access.GetDepartment(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return d, false
	}
	if !found {
		notFound(w, r)
		return d, false
	}
	if !g.HasIn(permission, id) {
		routeutil.Forbidden(w, r, permission)
		return d, false
	}
	return d, true
}

// departmentError answers the refusals of the department functions.
func departmentError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case errors.Is(err, access.ErrNumberRange):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.number_range_invalid", "number_range_invalid")
	case errors.Is(err, access.ErrPromptSet), errors.Is(err, calling.ErrPromptSetInvalid):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.prompt_set_invalid", "prompt_set_invalid")
	case errors.Is(err, access.ErrRangesOverlap):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.number_ranges_overlap", "number_ranges_overlap")
	case errors.Is(err, access.ErrDefaultDepartment):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.default_department", "default_department")
	case errors.Is(err, access.ErrDepartmentNotEmpty):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.department_not_empty", "department_not_empty")
	case errors.Is(err, access.ErrDepartmentHasFaxes):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.department_has_faxes", "department_has_faxes")
	case errors.Is(err, access.ErrDepartmentInUse):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.department_in_use", "department_in_use")
	default:
		return signin.AccountError(w, r, err)
	}
	return true
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := access.ListDepartments(r.Context(), h.d.Store, authn.Grants(r).Scope("department.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[access.Department]{Items: items, Total: total, Limit: limit, Offset: offset})
}

type fields struct {
	Name             *string `json:"name"`
	Language         *string `json:"language"`
	TimeZone         *string `json:"time_zone"`
	Published        *bool   `json:"published"`
	NumberRangeStart *string `json:"number_range_start"`
	NumberRangeEnd   *string `json:"number_range_end"`
	HideNumber       *bool   `json:"hide_number"`
	VideoCalls       *bool   `json:"video_calls"`
	PromptSetID      *string `json:"prompt_set_id"`
}

// apply puts the sent fields onto d and checks language and time zone.
func (f fields) apply(d *access.Department) error {
	if f.Name != nil {
		d.Name = *f.Name
	}
	if f.Language != nil {
		d.Language = *f.Language
	}
	if f.TimeZone != nil {
		d.TimeZone = *f.TimeZone
	}
	if f.Published != nil {
		d.Published = *f.Published
	}
	if f.NumberRangeStart != nil {
		d.NumberRangeStart = *f.NumberRangeStart
	}
	if f.NumberRangeEnd != nil {
		d.NumberRangeEnd = *f.NumberRangeEnd
	}
	if f.HideNumber != nil {
		d.HideNumber = *f.HideNumber
	}
	if f.VideoCalls != nil {
		on := *f.VideoCalls
		d.VideoCalls = &on
	}
	if f.PromptSetID != nil {
		d.PromptSetID = *f.PromptSetID
	}
	return authn.Profile{Language: d.Language, TimeZone: d.TimeZone}.Check()
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	var d access.Department
	if err := in.apply(&d); err != nil {
		departmentError(w, r, err)
		return
	}
	ctx := r.Context()
	var id int64
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := routeutil.MayNamePromptSet(r, tx, d.PromptSetID, ""); err != nil {
			return err
		}
		var err error
		if id, err = access.CreateDepartment(ctx, tx, d); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "department.created", TargetType: "department",
			TargetID: routeutil.IDText(id), DepartmentID: id, Details: map[string]any{"name": d.Name}})
	})
	if err != nil {
		if departmentError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "create", err)
		return
	}
	if d.PromptSetID != "" && h.d.Media != nil {
		h.d.Media.Changed(ctx)
	}
	d, _, err = access.GetDepartment(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.Created(w, r, d)
}

// promptSetDetails names a changed prompt set in the audit log.
func promptSetDetails(was, now string) map[string]any {
	if was == now {
		return nil
	}
	return map[string]any{"prompt_set_from": was, "prompt_set_to": now}
}

type departmentDetail struct {
	access.Department
	CanEditCompanySettings bool `json:"can_edit_company_settings"`
	// LinesThatCannotHide are the lines a hidden call of the department's
	// extensions never uses; the sheet names them while hiding is on.
	LinesThatCannotHide []routeutil.NamedLine `json:"lines_that_cannot_hide,omitempty"`
}

func canEditCompanySettings(r *http.Request, query store.Querier, id int64) (bool, error) {
	grants := authn.Grants(r)
	if grants.HasSystem("department.edit") {
		return true, nil
	}
	if !grants.HasIn("department.edit", id) {
		return false, nil
	}
	multi, err := access.MultiCompany(r.Context(), query)
	return !multi, err
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	if d, ok := h.department(w, r, "department.view"); ok {
		allowed, err := canEditCompanySettings(r, h.d.Store, d.ID)
		if err != nil {
			routeutil.Internal(w, r, "read", err)
			return
		}
		lines, err := routeutil.LinesThatCannotHide(r, h.d.Calling, d.ID, "")
		if err != nil {
			routeutil.Internal(w, r, "routing", err)
			return
		}
		kit.OK(w, r, departmentDetail{d, allowed, lines})
	}
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	d, ok := h.department(w, r, "department.edit")
	if !ok {
		return
	}
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	missing := errors.New("department no longer exists")
	forbidden := errors.New("company settings require server-wide department edit")
	var allowed bool
	var spoke string
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		current, found, err := access.GetDepartmentForUpdate(ctx, tx, d.ID)
		if err != nil {
			return err
		}
		if !found {
			return missing
		}
		d, spoke = current, current.PromptSetID
		if err := in.apply(&d); err != nil {
			return err
		}
		if err := routeutil.MayNamePromptSet(r, tx, d.PromptSetID, spoke); err != nil {
			return err
		}
		allowed, err = canEditCompanySettings(r, tx, d.ID)
		if err != nil {
			return err
		}
		// The number range and publication reach other companies; hiding
		// the number on outside calls is the department's own preference,
		// which its administrator may change in any mode (P161 (3)).
		changed := d.Published != current.Published || d.NumberRangeStart != current.NumberRangeStart || d.NumberRangeEnd != current.NumberRangeEnd
		if changed && !allowed {
			return forbidden
		}
		if err := access.UpdateDepartment(ctx, tx, d); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "department.updated", TargetType: "department",
			TargetID: routeutil.IDText(d.ID), DepartmentID: d.ID, Details: promptSetDetails(spoke, d.PromptSetID)})
	})
	if err != nil {
		if errors.Is(err, missing) {
			notFound(w, r)
			return
		}
		if errors.Is(err, forbidden) {
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.company_settings_admin_only", "company_settings_admin_only")
			return
		}
		if departmentError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "update", err)
		return
	}
	// Office hours and IVR menus take the department's time zone and
	// language, and its extensions its default for their number; the
	// engine reads them again.
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	if d.PromptSetID != spoke && h.d.Media != nil {
		h.d.Media.Changed(ctx)
	}
	d, _, err = access.GetDepartment(ctx, h.d.Store, d.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	lines, err := routeutil.LinesThatCannotHide(r, h.d.Calling, d.ID, "")
	if err != nil {
		routeutil.Internal(w, r, "routing", err)
		return
	}
	kit.OK(w, r, departmentDetail{d, allowed, lines})
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	d, ok := h.department(w, r, "department.delete")
	if !ok {
		return
	}
	ctx := r.Context()
	// The department's prompt sets go with it by the foreign key; their
	// recordings' folders are removed after the commit (#260).
	var folders []string
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if folders, err = media.DepartmentFolders(ctx, tx, d.ID); err != nil {
			return err
		}
		if err := access.DeleteDepartment(ctx, tx, d.ID); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "department.deleted", TargetType: "department",
			TargetID: routeutil.IDText(d.ID), Details: map[string]any{"name": d.Name}})
	})
	if err != nil {
		if departmentError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "delete", err)
		return
	}
	// Its rules, bridges and block lists went with it: the engine and
	// Asterisk read calling again (#473)
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	if h.d.Media != nil && len(folders) > 0 {
		h.d.Media.Changed(ctx)
		for _, f := range folders {
			if err := h.d.Media.RemoveFolder(f); err != nil {
				logging.Logf("departments", "WARN: remove %s: %v", f, err)
			}
		}
	}
	kit.OK(w, r, nil)
}

func (h *handlers) members(w http.ResponseWriter, r *http.Request) {
	d, ok := h.department(w, r, "department.view")
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := access.Members(r.Context(), h.d.Store, d.ID, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "members", err)
		return
	}
	kit.OK(w, r, kit.Page[access.Member]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// member reads the account of the path for a change of its membership in
// d: not the actor itself, and when it is a member already, of a rank below
// the actor's there.
func (h *handlers) member(w http.ResponseWriter, r *http.Request, d access.Department) (authn.Account, string, bool) {
	id, ok := routeutil.ID(w, r, "user_id", "api_errors.account_not_found", "account_not_found")
	if !ok {
		return authn.Account{}, "", false
	}
	ctx := r.Context()
	g := authn.Grants(r)
	a, found, err := authn.GetAccount(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return a, "", false
	}
	tg, err := access.Load(ctx, h.d.Store, id)
	if err != nil && !errors.Is(err, access.ErrNoAccount) {
		routeutil.Internal(w, r, "grants", err)
		return a, "", false
	}
	see := false
	if found {
		if see, err = routeutil.Reaches(ctx, h.d.Store, g, "account.view", id); err != nil {
			routeutil.Internal(w, r, "scope", err)
			return a, "", false
		}
		// An account in no department and without a system role may be
		// placed by anyone who may manage members here.
		see = see || (len(tg.Memberships()) == 0 && tg.SystemRole == "")
	}
	if !found || !see {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.account_not_found", "account_not_found")
		return a, "", false
	}
	if id == g.AccountID {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.own_membership", "permission_denied")
		return a, "", false
	}
	current := tg.Memberships()[d.ID]
	if !g.Owner && tg.RankIn(d.ID) >= g.RankIn(d.ID) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.cannot_manage_account", "permission_denied")
		return a, "", false
	}
	return a, current, true
}

func (h *handlers) setMember(w http.ResponseWriter, r *http.Request) {
	d, ok := h.department(w, r, "department.members")
	if !ok {
		return
	}
	var in struct {
		Role string `json:"role"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	a, current, ok := h.member(w, r, d)
	if !ok {
		return
	}
	ctx := r.Context()
	info, found, err := access.FindRole(ctx, h.d.Store, in.Role)
	if err != nil {
		routeutil.Internal(w, r, "role", err)
		return
	}
	if !found || info.System() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.role_not_department", "role_invalid")
		return
	}
	held := auth.Set{}
	if in.Role != current {
		// The role somebody has already stays theirs
		if held, err = access.RoleHolds(ctx, h.d.Store, info); err != nil {
			routeutil.Internal(w, r, "role", err)
			return
		}
	}
	if !authn.Grants(r).CanAssign(info.Rank(), held, d.ID) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.role_above_yours", "permission_denied")
		return
	}
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := access.SetMembership(ctx, tx, signinsettings.ProofOf(r), a.ID, d.ID, in.Role); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "department.member_set", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), DepartmentID: d.ID, Details: map[string]any{"from": current, "to": in.Role}})
	})
	if err != nil {
		if departmentError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "member", err)
		return
	}
	routeutil.Released(h.d, nil)
	kit.OK(w, r, struct {
		UserID       string `json:"user_id"`
		DepartmentID string `json:"department_id"`
		Role         string `json:"role"`
	}{routeutil.IDText(a.ID), routeutil.IDText(d.ID), in.Role})
}

func (h *handlers) removeMember(w http.ResponseWriter, r *http.Request) {
	d, ok := h.department(w, r, "department.members")
	if !ok {
		return
	}
	a, current, ok := h.member(w, r, d)
	if !ok {
		return
	}
	if current == "" {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.membership_not_found", "membership_not_found")
		return
	}
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	ctx := r.Context()
	var released []calling.Unassigned
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := access.RemoveMembership(ctx, tx, signinsettings.ProofOf(r), a.ID, d.ID); err != nil {
			return err
		}
		if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "department.member_removed", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), DepartmentID: d.ID, Details: map[string]any{"role": current}}); err != nil {
			return err
		}
		// In multi-company mode the person's extensions of the company
		// they left stay there, without them (#766)
		var err error
		released, err = routeutil.ReleaseOutsideCompany(r, h.d, tx, a.ID)
		return err
	})
	if err != nil {
		routeutil.Internal(w, r, "member", err)
		return
	}
	kit.OK(w, r, struct {
		UserID               string                          `json:"user_id"`
		DepartmentID         string                          `json:"department_id"`
		UnassignedExtensions []routeutil.UnassignedExtension `json:"unassigned_extensions"`
	}{routeutil.IDText(a.ID), routeutil.IDText(d.ID), routeutil.Released(h.d, released)})
}
