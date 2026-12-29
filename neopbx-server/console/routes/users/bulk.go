package users

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// assignable checks that the caller may give the department role in the
// department; nil when they may.
func assignable(ctx context.Context, q store.Querier, g *access.Grants, role string, dept int64) (*routeutil.Refusal, error) {
	info, found, err := access.FindRole(ctx, q, role)
	if err != nil {
		return nil, err
	}
	if !found || info.System() {
		return &routeutil.Refusal{Status: http.StatusBadRequest, Key: "api_errors.role_not_department", Code: "role_invalid"}, nil
	}
	held, err := access.RoleHolds(ctx, q, info)
	if err != nil {
		return nil, err
	}
	if !g.CanAssign(info.Rank(), held, dept) {
		return &routeutil.Refusal{Status: http.StatusForbidden, Key: "api_errors.role_above_yours", Code: "permission_denied"}, nil
	}
	return nil, nil
}

// bulkUpdate changes several accounts at once (#145): it disables or
// enables them, and puts them into a department with a role, with move
// out of their other departments. All or nothing in one transaction, each
// account under the rules of the route that changes one: account.edit and
// a rank above the account to disable it, department.members and
// role.assign and a rank above theirs in each department it joins or
// leaves. An account the caller may not see refuses the request as one
// that does not exist, one they may not change that way, their own
// included, with 403. An account
// with a system role is changed on its own page, where the change is
// proven and the owners are told.
func (h *handlers) bulkUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs          []string `json:"ids"`
		Check        bool     `json:"check"`
		Enabled      *bool    `json:"enabled"`
		DepartmentID string   `json:"department_id"`
		Role         string   `json:"role"`
		Move         bool     `json:"move"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ids, ok := routeutil.BulkIDs(w, r, in.IDs, func() { notFound(w, r) })
	if !ok {
		return
	}
	if in.DepartmentID == "" && (in.Role != "" || in.Move) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.bulk_role_department", "bulk_role_department")
		return
	}
	if in.Enabled == nil && in.DepartmentID == "" {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.bulk_no_change", "bulk_no_change")
		return
	}
	ctx, g := r.Context(), authn.Grants(r)
	var dept int64
	if in.DepartmentID != "" {
		dept, ok = routeutil.ParseID(in.DepartmentID)
		if ok && !g.HasIn("department.members", dept) && g.HasIn("department.view", dept) {
			routeutil.Forbidden(w, r, "department.members")
			return
		}
		if ok && g.HasIn("department.members", dept) {
			_, found, err := access.GetDepartment(ctx, h.d.Store, dept)
			if err != nil {
				routeutil.Internal(w, r, "department", err)
				return
			}
			ok = found
		} else {
			ok = false
		}
		if !ok {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
			return
		}
	}
	if in.Enabled != nil && g.Scope("account.edit").None() {
		routeutil.Forbidden(w, r, "account.edit")
		return
	}
	var disabled []authn.Account
	var released []calling.Unassigned
	answer, ok := routeutil.Bulk(w, r, h.d.Store, ids, in.Check, func() { notFound(w, r) },
		func(ctx context.Context, tx *store.Tx, id int64) (string, error) {
			a, found, err := authn.GetAccount(ctx, tx, id)
			if err != nil {
				return "", err
			}
			if !found {
				return "", routeutil.ErrNotThere
			}
			name := a.DisplayName()
			cannot := &routeutil.Refusal{Status: http.StatusForbidden, Key: "api_errors.cannot_manage_account", Code: "permission_denied"}
			if id == g.AccountID {
				if in.Enabled == nil {
					cannot.Key = "api_errors.own_membership"
				}
				return name, cannot
			}
			see, err := routeutil.Reaches(ctx, tx, g, "account.view", id)
			if err != nil {
				return "", err
			}
			target, err := access.Load(ctx, tx, id)
			if err != nil {
				return "", err
			}
			places := target.Memberships()
			if !see {
				return "", routeutil.ErrNotThere
			}
			if in.Enabled != nil && !g.CanManage(target, "account.edit") {
				return name, cannot
			}
			// The department joined, and with move the ones left
			for d := range places {
				if in.Move && d != dept && (!g.HasIn("department.members", d) || !outranks(g, target, d)) {
					return name, cannot
				}
			}
			if dept != 0 && !outranks(g, target, dept) {
				return name, cannot
			}
			if a.SystemRole != "" {
				return name, &routeutil.Refusal{Status: http.StatusConflict, Code: "bulk_system_role"}
			}
			// These accounts have no system role: a write that needs the
			// sign-in settings' proof is refused
			var none signinproof.Proof
			// Disabling one the directory check disabled takes it from the
			// check's hands, so it runs for a disabled account too
			if in.Enabled != nil && (!*in.Enabled || a.Status == "disabled") {
				entry := auditlog.Entry{Action: "account.enabled", TargetType: "account", TargetID: routeutil.IDText(id), Details: map[string]any{"bulk": true}}
				if *in.Enabled {
					err = lifecycle.Enable(ctx, tx, none, id, h.a.Now())
				} else {
					entry.Action = "account.disabled"
					err = lifecycle.Disable(ctx, tx, none, id, h.a.Now())
					disabled = append(disabled, a)
				}
				if err != nil {
					return name, accountRefusal(r, err, "")
				}
				if err := auditAccount(r, tx, id, entry); err != nil {
					return name, err
				}
			}
			if dept == 0 {
				return name, nil
			}
			if in.Move {
				for d, role := range places {
					if d == dept {
						continue
					}
					if err := access.RemoveMembership(ctx, tx, none, id, d); err != nil {
						return name, err
					}
					if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "department.member_removed", TargetType: "account",
						TargetID: routeutil.IDText(id), DepartmentID: d, Details: map[string]any{"role": role, "bulk": true}}); err != nil {
						return name, err
					}
				}
			}
			from := places[dept]
			role := in.Role
			if role == "" {
				if role = from; role == "" {
					role = auth.RoleUser
				}
			}
			if role != from {
				no, err := assignable(ctx, tx, g, role, dept)
				if err != nil {
					return name, err
				}
				if no != nil {
					return name, no
				}
				if err := access.SetMembership(ctx, tx, none, id, dept, role); err != nil {
					return name, accountRefusal(r, err, "")
				}
				if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "department.member_set", TargetType: "account",
					TargetID: routeutil.IDText(id), DepartmentID: dept, Details: map[string]any{"from": from, "to": role, "bulk": true}}); err != nil {
					return name, err
				}
			}
			if in.Move {
				// In multi-company mode the person's extension of the
				// company they left stays there, without them (#766)
				left, err := routeutil.ReleaseOutsideCompany(r, h.d, tx, id)
				if err != nil {
					return name, err
				}
				released = append(released, left...)
			}
			return name, nil
		}, nil)
	if !ok {
		return
	}
	// The installer's password file of a disabled account goes (#2536)
	for _, a := range disabled {
		firstowner.Forget(h.d.Store, h.d.DataDir(), authn.Actor(r), a.ID, a.Username)(ctx)
	}
	if h.d.Calling != nil && in.Enabled != nil {
		h.d.Calling.Changed()
	}
	routeutil.Released(h.d, released)
	kit.OK(w, r, answer)
}

// outranks is the rank rule of PUT /api/departments/{id}/members/{user_id}.
func outranks(g, target *access.Grants, dept int64) bool {
	return g.Owner || target.RankIn(dept) < g.RankIn(dept)
}

// accountRefusal is a refusal of the account's store as the shared bulk
// and import answers carry it; any other error stays as it is.
func accountRefusal(r *http.Request, err error, field string) error {
	status, key, code, ok := signin.AccountProblem(err)
	if !ok {
		return err
	}
	return &routeutil.Refusal{Status: status, Key: key, Code: code, Column: field}
}
