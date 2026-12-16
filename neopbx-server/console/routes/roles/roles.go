// Package roles holds the routes of roles: the built-in and custom roles
// with their permissions, the permission catalog, custom roles, and panel
// access per role. Changing a role needs role.edit and a rank above the
// role's, unless the actor is the owner, so nobody raises their own role.
package roles

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d, a: a}
	d.Router.Get("/api/permissions", h.catalog, d.RequirePermission("role.view"))
	d.Router.Get("/api/roles", h.list, d.RequirePermission("role.view"))
	d.Router.Post("/api/roles", h.create, d.RequirePermission("role.edit"))
	d.Router.Get("/api/roles/{key}", h.get, d.RequirePermission("role.view"))
	d.Router.Patch("/api/roles/{key}", h.update, d.RequirePermission("role.edit"))
	d.Router.Delete("/api/roles/{key}", h.remove, d.RequirePermission("role.edit"))
	// What a system role holds is a sign-in setting (P151c)
	d.Router.Put("/api/roles/{key}/permissions", h.setPermissions, d.RequirePermission("role.edit"),
		signinsettings.ChangesPart(d, a, signinsettings.AreaRoles))
	d.Router.Get("/api/roles/{key}/panel-access", h.panelAccess, d.RequirePermission("role.view"))
	// Panel access caps what a system role holds: of a system role, or of
	// a role an account with a system role holds too (P151d)
	d.Router.Put("/api/roles/{key}/panel-access", h.setPanelAccess, d.RequirePermission("role.edit"),
		signinsettings.ChangesPart(d, a, signinsettings.AreaRoles))
}

type permissionView struct {
	Name    string `json:"name"`
	Section string `json:"section"`
	System  bool   `json:"system"`
	About   string `json:"about"`
}

type catalog struct {
	Permissions []permissionView      `json:"permissions"`
	Sections    []access.CatalogEntry `json:"sections"`
}

func (h *handlers) catalog(w http.ResponseWriter, r *http.Request) {
	out := catalog{}
	for _, p := range auth.Permissions {
		out.Permissions = append(out.Permissions, permissionView{p.Name, p.Section, p.System, p.About})
	}
	out.Sections = access.Panel(authn.Grants(r)).Catalog
	kit.OK(w, r, out)
}

func (h *handlers) name(r *http.Request) func(string) string {
	return func(key string) string { return kit.T(r, "server.roles."+key, nil) }
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	list, err := access.Roles(r.Context(), h.d.Store, h.name(r))
	if err != nil {
		routeutil.Internal(w, r, "roles", err)
		return
	}
	kit.OK(w, r, kit.Page[access.RoleView]{Items: list, Total: len(list), Limit: len(list)})
}

func notFound(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.role_not_found", "role_not_found")
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	v, found, err := access.Role(r.Context(), h.d.Store, r.PathValue("key"), h.name(r))
	if err != nil {
		routeutil.Internal(w, r, "role", err)
		return
	}
	if !found {
		notFound(w, r)
		return
	}
	kit.OK(w, r, v)
}

// editable reads the role of the path and checks that the actor outranks
// it (the owner may change every role but the owner's).
func (h *handlers) editable(w http.ResponseWriter, r *http.Request) (access.RoleInfo, bool) {
	info, found, err := access.FindRole(r.Context(), h.d.Store, r.PathValue("key"))
	if err != nil {
		routeutil.Internal(w, r, "role", err)
		return info, false
	}
	if !found {
		notFound(w, r)
		return info, false
	}
	g := authn.Grants(r)
	if !g.Owner && info.Rank() >= g.SystemRank {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.role_above_yours", "permission_denied")
		return info, false
	}
	return info, true
}

func roleError(w http.ResponseWriter, r *http.Request, err error) bool {
	m := []struct {
		err       error
		status    int
		key, code string
	}{
		{access.ErrRoleKey, 400, "api_errors.role_key_invalid", "role_key_invalid"},
		{access.ErrRoleKeyTaken, 409, "api_errors.role_key_taken", "role_key_taken"},
		{access.ErrRoleName, 400, "api_errors.role_name_invalid", "role_name_invalid"},
		{access.ErrRoleBase, 400, "api_errors.role_base_invalid", "role_base_invalid"},
		{access.ErrAboveCeiling, 400, "api_errors.permission_above_ceiling", "permission_above_ceiling"},
		{access.ErrUnknownPerm, 400, "api_errors.permission_unknown", "permission_unknown"},
		{access.ErrFixedRole, 409, "api_errors.role_fixed", "role_fixed"},
		{access.ErrRoleInUse, 409, "api_errors.role_in_use", "role_in_use"},
		{access.ErrBuiltInRole, 409, "api_errors.role_built_in", "role_built_in"},
		{access.ErrUnknownSection, 400, "api_errors.panel_access_invalid", "panel_access_invalid"},
		{access.ErrUnknownLevel, 400, "api_errors.panel_access_invalid", "panel_access_invalid"},
	}
	for _, e := range m {
		if errors.Is(err, e.err) {
			routeutil.Fail(w, r, e.status, e.key, e.code)
			return true
		}
	}
	return false
}

func (h *handlers) answer(w http.ResponseWriter, r *http.Request, key string, created bool) {
	v, _, err := access.Role(r.Context(), h.d.Store, key, h.name(r))
	if err != nil {
		routeutil.Internal(w, r, "role", err)
		return
	}
	if created {
		kit.Created(w, r, v)
		return
	}
	kit.OK(w, r, v)
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key         string   `json:"key"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		BaseRole    string   `json:"base_role"`
		Permissions []string `json:"permissions"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	g := authn.Grants(r)
	if base, ok := auth.BuiltIn(in.BaseRole); ok && !g.Owner && base.Rank >= g.SystemRank {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.role_above_yours", "permission_denied")
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := access.CreateCustomRole(ctx, tx, in.Key, in.Name, in.Description, in.BaseRole, in.Permissions); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "role.created", TargetType: "role", TargetID: in.Key,
			Details: map[string]any{"base_role": in.BaseRole, "permissions": in.Permissions}})
	})
	if err != nil {
		if roleError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "create", err)
		return
	}
	h.answer(w, r, in.Key, true)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	info, ok := h.editable(w, r)
	if !ok {
		return
	}
	if !info.Custom {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.role_built_in", "role_built_in")
		return
	}
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := access.UpdateCustomRole(ctx, tx, info.Key, in.Name, in.Description); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "role.updated", TargetType: "role", TargetID: info.Key})
	})
	if err != nil {
		if roleError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "update", err)
		return
	}
	h.answer(w, r, info.Key, false)
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	info, ok := h.editable(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := access.DeleteCustomRole(ctx, tx, info.Key); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "role.deleted", TargetType: "role", TargetID: info.Key})
	})
	if err != nil {
		if roleError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "delete", err)
		return
	}
	kit.OK(w, r, nil)
}

func (h *handlers) setPermissions(w http.ResponseWriter, r *http.Request) {
	info, ok := h.editable(w, r)
	if !ok {
		return
	}
	var in struct {
		Permissions []string `json:"permissions"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if info.System() && !signinsettings.ChangeRoles(w, r) {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := access.SetRolePermissions(ctx, tx, signinsettings.ProofOf(r), info, in.Permissions); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "role.permissions_changed", TargetType: "role", TargetID: info.Key,
			Details: map[string]any{"permissions": in.Permissions}})
	})
	if err != nil {
		if roleError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "permissions", err)
		return
	}
	h.answer(w, r, info.Key, false)
}

type panelAccess struct {
	Sections map[string]access.Level `json:"sections"`
}

func (h *handlers) panelAccess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	info, found, err := access.FindRole(ctx, h.d.Store, r.PathValue("key"))
	if err != nil {
		routeutil.Internal(w, r, "role", err)
		return
	}
	if !found {
		notFound(w, r)
		return
	}
	rows, err := access.PanelRows(ctx, h.d.Store, access.RoleSubject(info.Key))
	if err != nil {
		routeutil.Internal(w, r, "panel access", err)
		return
	}
	kit.OK(w, r, panelAccess{Sections: rows})
}

func (h *handlers) setPanelAccess(w http.ResponseWriter, r *http.Request) {
	info, ok := h.editable(w, r)
	if !ok {
		return
	}
	if info.Base.Fixed && !info.Custom {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.role_fixed", "role_fixed")
		return
	}
	var in struct {
		Sections map[string]string `json:"sections"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	// The highest level of an account's roles counts, so a department
	// role's row lifts the cap of a system role held with it
	capsSystem := info.System()
	if !capsSystem {
		held, err := access.HeldWithSystemRole(ctx, h.d.Store, info.Key)
		if err != nil {
			routeutil.Internal(w, r, "holders", err)
			return
		}
		capsSystem = held
	}
	if capsSystem && !signinsettings.ChangeRoles(w, r) {
		return
	}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := access.SetPanelRows(ctx, tx, signinsettings.ProofOf(r), access.RoleSubject(info.Key), in.Sections); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "role.panel_access_changed", TargetType: "role", TargetID: info.Key,
			Details: map[string]any{"sections": in.Sections}})
	})
	if err != nil {
		if roleError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "panel access", err)
		return
	}
	rows, _ := access.PanelRows(ctx, h.d.Store, access.RoleSubject(info.Key))
	kit.OK(w, r, panelAccess{Sections: rows})
}
