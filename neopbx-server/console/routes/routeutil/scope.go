package routeutil

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Reaches reports whether the permission reaches the account: its scope
// covers every department (a system role holds it) or one the account is
// a member of. An account without a department is reached only by a
// scope of all.
func Reaches(ctx context.Context, q store.Querier, g *access.Grants, permission string, accountID int64) (bool, error) {
	scope := g.Scope(permission)
	if scope.All {
		return true, nil
	}
	if scope.None() {
		return false, nil
	}
	cond, args := scope.SQL("department_id")
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM memberships WHERE account_id = ? AND `+cond, append([]any{accountID}, args...)...).Scan(&n)
	return n > 0, err
}

// ForDepartment narrows a list to what a record of the department in the
// query's for_department may use: in multi-company mode that department's own,
// else everything in scope. It answers a bad id itself and returns false.
func ForDepartment(w http.ResponseWriter, r *http.Request, q store.Querier, scope access.Scope) (access.Scope, bool) {
	v := r.URL.Query().Get("for_department")
	if v == "" {
		return scope, true
	}
	id, ok := ParseID(v)
	if !ok {
		BadFilter(w, r, "for_department")
		return scope, false
	}
	multi, err := access.MultiCompany(r.Context(), q)
	if err != nil {
		Internal(w, r, "companies", err)
		return scope, false
	}
	if !multi {
		return scope, true
	}
	if !scope.Contains(id) {
		return access.Scope{}, true
	}
	return access.Scope{IDs: []int64{id}}, true
}
