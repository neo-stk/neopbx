package access

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/auth"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// ErrNoAccount is Load's error for an account that does not exist.
var ErrNoAccount = errors.New("access: no such account")

// RoleInfo is a role as the access checks see it: built-in or custom.
type RoleInfo struct {
	Key string
	// Base is the built-in role whose rank, ceiling and kind (system or
	// department) the role has: the role itself when it is built in.
	Base   auth.Role
	Custom bool
}

// System reports a system role.
func (r RoleInfo) System() bool { return r.Base.System }

// Rank is the role's rank.
func (r RoleInfo) Rank() int { return r.Base.Rank }

// FindRole reads the role of key: a built-in one, or a custom one from the
// store. ok is false for a key that names neither.
func FindRole(ctx context.Context, q store.Querier, key string) (RoleInfo, bool, error) {
	if r, ok := auth.BuiltIn(key); ok {
		return RoleInfo{Key: key, Base: r}, true, nil
	}
	var base string
	err := q.QueryRow(ctx, `SELECT base_role FROM custom_roles WHERE key = ?`, key).Scan(&base)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleInfo{}, false, nil
	}
	if err != nil {
		return RoleInfo{}, false, fmt.Errorf("read role %s: %w", key, err)
	}
	b, ok := auth.BuiltIn(base)
	if !ok || b.Fixed {
		return RoleInfo{}, false, nil
	}
	return RoleInfo{Key: key, Base: b, Custom: true}, true, nil
}

// Overrides are a role's rows of role_permissions: true grants, false
// takes away.
type Overrides map[string]bool

// readOverrides reads the role_permissions rows of the roles.
func readOverrides(ctx context.Context, q store.Querier, roles []string) (map[string]Overrides, error) {
	out := map[string]Overrides{}
	if len(roles) == 0 {
		return out, nil
	}
	args := make([]any, len(roles))
	for i, r := range roles {
		args[i] = r
	}
	rows, err := q.Query(ctx, `SELECT role, permission, granted FROM role_permissions WHERE role IN (`+
		strings.TrimSuffix(strings.Repeat("?,", len(roles)), ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("read role permissions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var role, perm string
		var granted int
		if err := rows.Scan(&role, &perm, &granted); err != nil {
			return nil, err
		}
		if out[role] == nil {
			out[role] = Overrides{}
		}
		out[role][perm] = granted == 1
	}
	return out, rows.Err()
}

// RolePermissions are the permissions of a role with its overrides: for a
// built-in role its defaults with the rows applied, for a custom role the
// rows that grant; never above the base role's ceiling, and never a system
// permission for a department role. The owner holds every permission.
func RolePermissions(r RoleInfo, o Overrides) auth.Set {
	if r.Base.Fixed {
		return auth.NewSet(r.Base.Ceiling...)
	}
	set := auth.Set{}
	if !r.Custom {
		for _, p := range r.Base.Defaults {
			set[p] = true
		}
	}
	for p, granted := range o {
		if granted {
			set[p] = true
		} else {
			delete(set, p)
		}
	}
	out := set.Intersect(auth.NewSet(r.Base.Ceiling...))
	if !r.Base.System {
		for p := range out {
			if perm, _ := auth.Lookup(p); perm.System {
				delete(out, p)
			}
		}
	}
	return out
}

// Load works out the grants of an account from the store. A disabled
// account gets no permissions (the sign-in step refuses it before this),
// but keeps its roles and ranks, so the checks of who may manage it see
// what it is.
func Load(ctx context.Context, q store.Querier, accountID int64) (*Grants, error) {
	all, err := LoadMany(ctx, q, []int64{accountID})
	if err != nil {
		return nil, err
	}
	g, ok := all[accountID]
	if !ok {
		return nil, ErrNoAccount
	}
	return g, nil
}

// loadBatch is how many accounts LoadMany reads with one set of queries:
// a statement takes a bounded number of parameters (SQLite 32,766,
// PostgreSQL 65,535), and the query of the panel rows names every account
// and role of the batch.
const loadBatch = 5000

// LoadMany is Load for many accounts with the same five queries for one
// account or thousands (five per 5,000 accounts), by account id. An id
// without an account is left out.
func LoadMany(ctx context.Context, q store.Querier, ids []int64) (map[int64]*Grants, error) {
	out := make(map[int64]*Grants, len(ids))
	for start := 0; start < len(ids); start += loadBatch {
		part, err := loadMany(ctx, q, ids[start:min(start+loadBatch, len(ids))])
		if err != nil {
			return nil, err
		}
		maps.Copy(out, part)
	}
	return out, nil
}

// loadMany is LoadMany for one batch.
func loadMany(ctx context.Context, q store.Querier, ids []int64) (map[int64]*Grants, error) {
	out := make(map[int64]*Grants, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	in, args := store.In(ids)
	systemRoles := map[int64]string{}
	if err := eachGrantRow(ctx, q, `SELECT id, system_role, status FROM accounts WHERE id IN `+in, args, func(s scanRow) error {
		var id int64
		var systemRole, status string
		if err := s.Scan(&id, &systemRole, &status); err != nil {
			return err
		}
		systemRoles[id] = systemRole
		out[id] = &Grants{
			AccountID: id, system: auth.Set{},
			departments: map[int64]auth.Set{}, roles: map[int64]string{}, ranks: map[int64]int{},
			disabled: status != StatusActive,
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read accounts: %w", err)
	}
	if len(out) == 0 {
		return out, nil
	}
	if err := eachGrantRow(ctx, q, `SELECT account_id, department_id, role FROM memberships WHERE account_id IN `+in, args, func(s scanRow) error {
		var account, d int64
		var role string
		if err := s.Scan(&account, &d, &role); err != nil {
			return err
		}
		if g := out[account]; g != nil {
			g.roles[d] = role
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read memberships: %w", err)
	}

	// The roles involved, per account and all together, each resolved once
	keysOf := make(map[int64][]string, len(out))
	var allKeys []string
	known := map[string]bool{}
	for id, g := range out {
		seen := map[string]bool{}
		add := func(k string) {
			if k != "" && !seen[k] {
				seen[k] = true
				keysOf[id] = append(keysOf[id], k)
				if !known[k] {
					known[k] = true
					allKeys = append(allKeys, k)
				}
			}
		}
		add(systemRoles[id])
		for _, r := range g.roles {
			add(r)
		}
	}
	infos, err := findRoles(ctx, q, allKeys)
	if err != nil {
		return nil, err
	}
	overrides, err := readOverrides(ctx, q, allKeys)
	if err != nil {
		return nil, err
	}

	// Panel access rows of every account and every role involved
	subjects := make([]string, 0, len(out)+len(allKeys))
	for id := range out {
		subjects = append(subjects, AccountSubject(id))
	}
	for _, k := range allKeys {
		subjects = append(subjects, RoleSubject(k))
	}
	pin, pargs := store.In(subjects)
	roleRows := map[string]map[string]Level{}    // role -> section -> level
	accountRows := map[string]map[string]Level{} // account subject -> section -> level
	if err := eachGrantRow(ctx, q, `SELECT subject, section, level FROM panel_access WHERE subject IN `+pin, pargs, func(s scanRow) error {
		var subject, sec, level string
		if err := s.Scan(&subject, &sec, &level); err != nil {
			return err
		}
		if !ValidLevel(level) || !ValidSection(sec) {
			return nil
		}
		if strings.HasPrefix(subject, "account:") {
			if accountRows[subject] == nil {
				accountRows[subject] = map[string]Level{}
			}
			accountRows[subject][sec] = Level(level)
			return nil
		}
		role := strings.TrimPrefix(subject, "role:")
		if roleRows[role] == nil {
			roleRows[role] = map[string]Level{}
		}
		roleRows[role][sec] = Level(level)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read panel access: %w", err)
	}

	for id, g := range out {
		systemRole := systemRoles[id]
		if info, ok := infos[systemRole]; ok && info.System() {
			g.SystemRole = systemRole
			g.SystemRank = info.Rank()
			g.Owner = info.Base.Fixed
			g.system = RolePermissions(info, overrides[systemRole])
		}
		for d, role := range g.roles {
			info, ok := infos[role]
			if !ok || info.System() {
				// A department role that names no role, or a system role in
				// a membership, gives nothing.
				g.departments[d] = auth.Set{}
				continue
			}
			g.departments[d] = RolePermissions(info, overrides[role])
			g.ranks[d] = info.Rank()
		}
		if g.Owner {
			// The owner's panel is never capped: someone has to be able to
			// undo every row.
			continue
		}
		// Panel access: the role rows (the highest level of the account's
		// roles in a section counts), then the account's rows over them.
		keys := keysOf[id]
		roleLevels := map[string]map[string]Level{}
		for _, k := range keys {
			for sec, l := range roleRows[k] {
				if roleLevels[sec] == nil {
					roleLevels[sec] = map[string]Level{}
				}
				roleLevels[sec][k] = l
			}
		}
		g.panel = map[string]Level{}
		for sec, byRole := range roleLevels {
			// A role of the account without a row for the section does not
			// cap it, so the section is capped only when every role has one.
			if len(byRole) < len(keys) {
				continue
			}
			top := LevelNone
			for _, l := range byRole {
				if l.rank() > top.rank() {
					top = l
				}
			}
			g.panel[sec] = top
		}
		for sec, l := range accountRows[AccountSubject(id)] {
			g.panel[sec] = l
		}
	}
	return out, nil
}

// findRoles is FindRole for many keys with at most one query.
func findRoles(ctx context.Context, q store.Querier, keys []string) (map[string]RoleInfo, error) {
	out := map[string]RoleInfo{}
	var custom []string
	for _, k := range keys {
		if r, ok := auth.BuiltIn(k); ok {
			out[k] = RoleInfo{Key: k, Base: r}
		} else {
			custom = append(custom, k)
		}
	}
	if len(custom) == 0 {
		return out, nil
	}
	in, args := store.In(custom)
	err := eachGrantRow(ctx, q, `SELECT key, base_role FROM custom_roles WHERE key IN `+in, args, func(s scanRow) error {
		var key, base string
		if err := s.Scan(&key, &base); err != nil {
			return err
		}
		if b, ok := auth.BuiltIn(base); ok && !b.Fixed {
			out[key] = RoleInfo{Key: key, Base: b, Custom: true}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read roles: %w", err)
	}
	return out, nil
}

type scanRow interface{ Scan(...any) error }

func eachGrantRow(ctx context.Context, q store.Querier, query string, args []any, fn func(scanRow) error) error {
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

// The statuses of an account.
const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
)
