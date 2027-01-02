package access

import (
	"context"
	"fmt"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/auth"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// ManageSQL is CanManage as a condition on a row of the accounts table:
// it holds for an account exactly when g.CanManage(Load(account), p)
// would. A list that filters, counts and pages accounts in the database
// uses it instead of loading the grants of every account. alias names the
// accounts table in the query and is written into it as it is, so it must
// be a fixed name from the code.
//
// It reads the custom roles once, so ranks and kinds come from the same
// rules as Load's (FindRole).
func (g *Grants) ManageSQL(ctx context.Context, q store.Querier, p, alias string) (string, []any, error) {
	if g == nil || !g.allowed(p) {
		return "1=0", nil, nil
	}
	self := alias + ".id <> ?"
	if g.Owner {
		return self, []any{g.AccountID}, nil
	}
	roles, err := allRoles(ctx, q)
	if err != nil {
		return "", nil, err
	}
	// The keys of the roles a target may hold that a rule looks at
	var owners, systems []string
	for _, r := range roles {
		if r.System() {
			systems = append(systems, r.Key)
			if r.Base.Fixed {
				owners = append(owners, r.Key)
			}
		}
	}
	// departmentRolesFrom are the department roles of rank or higher; a
	// membership in a system role, or in a role that does not exist, has
	// rank 0 there (Load).
	departmentRolesFrom := func(rank int) []string {
		var out []string
		for _, r := range roles {
			if !r.System() && r.Rank() >= rank {
				out = append(out, r.Key)
			}
		}
		return out
	}
	conds := []string{self}
	args := []any{g.AccountID}
	notIn := func(column string, keys []string) {
		if len(keys) > 0 {
			in, a := store.In(keys)
			conds = append(conds, column+" NOT IN "+in)
			args = append(args, a...)
		}
	}
	if g.system.Has(p) {
		// Not an owner, and every role of the target ranks below g's system role
		var high []string
		high = append(high, owners...)
		for _, r := range roles {
			if r.System() && r.Rank() >= g.SystemRank {
				high = append(high, r.Key)
			}
		}
		notIn(alias+".system_role", high)
		if keys := departmentRolesFrom(g.SystemRank); len(keys) > 0 {
			in, a := store.In(keys)
			conds = append(conds, `NOT EXISTS (SELECT 1 FROM memberships mm WHERE mm.account_id = `+alias+`.id AND mm.role IN `+in+`)`)
			args = append(args, a...)
		}
		return strings.Join(conds, " AND "), args, nil
	}
	// A department role: the target has no system role, is a member
	// somewhere, and in each of its departments g holds p and outranks it.
	var allowed []string
	var allowedArgs []any
	for d, set := range g.departments {
		rank := g.RankIn(d)
		if !set.Has(p) || rank <= 0 {
			continue
		}
		keys := departmentRolesFrom(rank)
		if len(keys) == 0 {
			allowed = append(allowed, "mm.department_id = ?")
			allowedArgs = append(allowedArgs, d)
			continue
		}
		in, a := store.In(keys)
		allowed = append(allowed, "(mm.department_id = ? AND mm.role NOT IN "+in+")")
		allowedArgs = append(append(allowedArgs, d), a...)
	}
	if len(allowed) == 0 {
		return "1=0", nil, nil
	}
	notIn(alias+".system_role", systems)
	conds = append(conds, `EXISTS (SELECT 1 FROM memberships mm WHERE mm.account_id = `+alias+`.id)`,
		`NOT EXISTS (SELECT 1 FROM memberships mm WHERE mm.account_id = `+alias+`.id AND NOT (`+strings.Join(allowed, " OR ")+`))`)
	args = append(args, allowedArgs...)
	return strings.Join(conds, " AND "), args, nil
}

// allRoles are the built-in roles and the custom roles of the store, as
// FindRole reads each.
func allRoles(ctx context.Context, q store.Querier) ([]RoleInfo, error) {
	out := make([]RoleInfo, 0, len(auth.Roles))
	for _, r := range auth.Roles {
		out = append(out, RoleInfo{Key: r.Key, Base: r})
	}
	rows, err := q.Query(ctx, `SELECT key, base_role FROM custom_roles`)
	if err != nil {
		return nil, fmt.Errorf("read roles: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, base string
		if err := rows.Scan(&key, &base); err != nil {
			return nil, err
		}
		if _, builtIn := auth.BuiltIn(key); builtIn {
			continue
		}
		if b, ok := auth.BuiltIn(base); ok && !b.Fixed {
			out = append(out, RoleInfo{Key: key, Base: b, Custom: true})
		}
	}
	return out, rows.Err()
}
