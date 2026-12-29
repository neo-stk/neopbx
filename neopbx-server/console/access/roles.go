package access

import (
	"context"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The refusals of the role functions.
var (
	ErrRoleKey         = errors.New("access: a custom role's key is 2 to 40 lower-case letters, digits and underscores and no built-in role's")
	ErrRoleKeyTaken    = errors.New("access: a role with this key exists")
	ErrRoleName        = errors.New("access: a role needs a name of 1 to 80 characters")
	ErrRoleBase        = errors.New("access: a custom role is based on a built-in role other than owner")
	ErrAboveCeiling    = errors.New("access: the role cannot hold this permission")
	ErrUnknownPerm     = errors.New("access: there is no such permission")
	ErrFixedRole       = errors.New("access: the owner's permissions cannot be changed")
	ErrRoleInUse       = errors.New("access: accounts still hold this role")
	ErrBuiltInRole     = errors.New("access: built-in roles cannot be deleted")
	ErrUnknownSection  = errors.New("access: there is no such section")
	ErrUnknownLevel    = errors.New("access: a level is none, read or write")
	ErrOwnerPanelFixed = errors.New("access: the owner's panel access cannot be limited")
)

// RoleView is a role as the API lists it.
type RoleView struct {
	Key         string     `json:"key"`
	Custom      bool       `json:"custom"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	BaseRole    string     `json:"base_role"`
	Scope       string     `json:"scope"`
	Rank        int        `json:"rank"`
	Permissions []string   `json:"permissions"`
	Ceiling     []string   `json:"ceiling"`
	Accounts    int        `json:"accounts"`
	CreatedAt   httpx.Time `json:"created_at"`
	UpdatedAt   httpx.Time `json:"updated_at"`
}

// Roles lists the built-in roles, then the custom ones by key, with their
// permissions after overrides. name names a built-in role in the request
// language.
func Roles(ctx context.Context, q store.Querier, name func(key string) string) ([]RoleView, error) {
	var out []RoleView
	for _, r := range auth.Roles {
		out = append(out, RoleView{Key: r.Key, Name: name(r.Key), BaseRole: r.Key, Rank: r.Rank})
	}
	rows, err := q.Query(ctx, `SELECT key, name, description, base_role, created_at, updated_at FROM custom_roles ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("list custom roles: %w", err)
	}
	for rows.Next() {
		var v RoleView
		if err := rows.Scan(&v.Key, &v.Name, &v.Description, &v.BaseRole, &v.CreatedAt, &v.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		v.Custom = true
		out = append(out, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := fillRole(ctx, q, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Role reads one role; ok is false when key names none.
func Role(ctx context.Context, q store.Querier, key string, name func(key string) string) (RoleView, bool, error) {
	all, err := Roles(ctx, q, name)
	if err != nil {
		return RoleView{}, false, err
	}
	for _, r := range all {
		if r.Key == key {
			return r, true, nil
		}
	}
	return RoleView{}, false, nil
}

func fillRole(ctx context.Context, q store.Querier, v *RoleView) error {
	info, ok, err := FindRole(ctx, q, v.Key)
	if err != nil || !ok {
		return err
	}
	o, err := readOverrides(ctx, q, []string{v.Key})
	if err != nil {
		return err
	}
	v.Rank = info.Rank()
	v.Scope = "department"
	if info.System() {
		v.Scope = "system"
	}
	v.Permissions = RolePermissions(info, o[v.Key]).Names()
	ceiling := auth.NewSet(info.Base.Ceiling...)
	if !info.System() {
		for p := range ceiling {
			if perm, _ := auth.Lookup(p); perm.System {
				delete(ceiling, p)
			}
		}
	}
	v.Ceiling = ceiling.Names()
	n, err := RoleHolders(ctx, q, v.Key)
	v.Accounts = n
	return err
}

// RoleHolds are the permissions the role holds now, overrides included.
func RoleHolds(ctx context.Context, q store.Querier, info RoleInfo) (auth.Set, error) {
	o, err := readOverrides(ctx, q, []string{info.Key})
	if err != nil {
		return nil, err
	}
	return RolePermissions(info, o[info.Key]), nil
}

// RoleHolders counts the accounts that hold the role, as a system role or
// in a department.
func RoleHolders(ctx context.Context, q store.Querier, key string) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE system_role = ? OR id IN (SELECT account_id FROM memberships WHERE role = ?)`, key, key).Scan(&n)
	return n, err
}

// checkPermissions refuses names that are no permission or above the
// role's ceiling.
func checkPermissions(info RoleInfo, perms []string) error {
	ceiling := auth.NewSet(info.Base.Ceiling...)
	for _, p := range perms {
		perm, ok := auth.Lookup(p)
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownPerm, p)
		}
		if !ceiling.Has(p) || (perm.System && !info.System()) {
			return fmt.Errorf("%w: %s", ErrAboveCeiling, p)
		}
	}
	return nil
}

// CreateCustomRole adds a custom role with its permissions.
func CreateCustomRole(ctx context.Context, tx *store.Tx, key, name, description, base string, perms []string) error {
	if !auth.ValidCustomKey(key) {
		return ErrRoleKey
	}
	if !auth.ValidBase(base) {
		return ErrRoleBase
	}
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return ErrRoleName
	}
	if _, ok, err := FindRole(ctx, tx, key); err != nil {
		return err
	} else if ok {
		return ErrRoleKeyTaken
	}
	b, _ := auth.BuiltIn(base)
	info := RoleInfo{Key: key, Base: b, Custom: true}
	if err := checkPermissions(info, perms); err != nil {
		return err
	}
	now := store.TimeValue(time.Now())
	if _, err := tx.Exec(ctx, `INSERT INTO custom_roles (key, name, description, base_role, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		key, name, strings.TrimSpace(description), base, now, now); err != nil {
		return err
	}
	// A new role nobody holds yet: giving it is what needs proof
	for _, r := range permissionRows(info, perms) {
		if _, err := tx.Exec(ctx, `INSERT INTO role_permissions (role, permission, granted) VALUES (?, ?, ?)`, key, r.name, boolInt(r.granted)); err != nil {
			return err
		}
	}
	return nil
}

// UpdateCustomRole changes a custom role's name and description.
func UpdateCustomRole(ctx context.Context, tx *store.Tx, key, name, description string) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return ErrRoleName
	}
	_, err := tx.Exec(ctx, `UPDATE custom_roles SET name = ?, description = ?, updated_at = ? WHERE key = ?`,
		name, strings.TrimSpace(description), store.TimeValue(time.Now()), key)
	return err
}

// DeleteCustomRole removes a custom role nobody holds, with its rows.
func DeleteCustomRole(ctx context.Context, tx *store.Tx, key string) error {
	info, ok, err := FindRole(ctx, tx, key)
	if err != nil || !ok {
		return err
	}
	if !info.Custom {
		return ErrBuiltInRole
	}
	n, err := RoleHolders(ctx, tx, key)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrRoleInUse
	}
	for _, stmt := range []struct{ sql, arg string }{
		{`DELETE FROM role_permissions WHERE role = ?`, key},
		{`DELETE FROM panel_access WHERE subject = ?`, RoleSubject(key)},
		{`DELETE FROM custom_roles WHERE key = ?`, key},
	} {
		if _, err := tx.Exec(ctx, stmt.sql, stmt.arg); err != nil {
			return err
		}
	}
	return nil
}

// SetRolePermissions makes perms the role's permissions: for a built-in
// role as overrides against its defaults, for a custom role as its rows.
// The owner's are fixed.
//
// What a system role grants is a sign-in setting: its change needs proof
// (decision P151d).
func SetRolePermissions(ctx context.Context, tx *store.Tx, proof signinproof.Proof, info RoleInfo, perms []string) error {
	if err := ProvedForSystemRole(ctx, tx, proof, info.Key); err != nil {
		return err
	}
	if info.Base.Fixed && !info.Custom {
		return ErrFixedRole
	}
	if err := checkPermissions(info, perms); err != nil {
		return err
	}
	return writePermissions(ctx, tx, proof, info, perms)
}

func writePermissions(ctx context.Context, tx *store.Tx, proof signinproof.Proof, info RoleInfo, perms []string) error {
	if err := ProvedForSystemRole(ctx, tx, proof, info.Key); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM role_permissions WHERE role = ?`, info.Key); err != nil {
		return err
	}
	for _, r := range permissionRows(info, perms) {
		if _, err := tx.Exec(ctx, `INSERT INTO role_permissions (role, permission, granted) VALUES (?, ?, ?)`, info.Key, r.name, boolInt(r.granted)); err != nil {
			return err
		}
	}
	return nil
}

type permissionRow struct {
	name    string
	granted bool
}

// permissionRows are the role_permissions rows of a role that grants perms:
// for a custom role every permission, for a built-in role the overrides of
// its defaults, sorted by name.
func permissionRows(info RoleInfo, perms []string) []permissionRow {
	want := auth.NewSet(perms...)
	rows := map[string]bool{}
	if info.Custom {
		for p := range want {
			rows[p] = true
		}
	} else {
		defaults := auth.NewSet(info.Base.Defaults...)
		for p := range want {
			if !defaults.Has(p) {
				rows[p] = true
			}
		}
		for p := range defaults {
			if !want.Has(p) {
				rows[p] = false
			}
		}
	}
	out := make([]permissionRow, 0, len(rows))
	for p, g := range rows {
		out = append(out, permissionRow{p, g})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].name < out[b].name })
	return out
}

// RoleSubject and AccountSubject are the panel_access subjects of a role
// and an account.
func RoleSubject(key string) string { return "role:" + key }

// AccountSubject is the panel_access subject of an account.
func AccountSubject(id int64) string { return "account:" + strconv.FormatInt(id, 10) }

// HeldWithSystemRole reports whether an account with a system role holds
// the role in one of its departments too.
func HeldWithSystemRole(ctx context.Context, q store.Querier, key string) (bool, error) {
	// In a transaction the role is locked, so no account with a system role
	// takes it, and none that holds it gets a system role, before the write
	// commits (LockRole, decisions P151e, P151f)
	if tx, ok := q.(*store.Tx); ok {
		if err := LockRole(ctx, tx, key); err != nil {
			return false, err
		}
	}
	rows, err := q.Query(ctx, `SELECT a.system_role FROM memberships m JOIN accounts a ON a.id = m.account_id WHERE m.role = ?`, key)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	held := false
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			return false, err
		}
		held = held || role != ""
	}
	return held, rows.Err()
}

// PanelRows reads the panel access rows of a subject.
func PanelRows(ctx context.Context, q store.Querier, subject string) (map[string]Level, error) {
	rows, err := q.Query(ctx, `SELECT section, level FROM panel_access WHERE subject = ?`, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Level{}
	for rows.Next() {
		var s, l string
		if err := rows.Scan(&s, &l); err != nil {
			return nil, err
		}
		out[s] = Level(l)
	}
	return out, rows.Err()
}

// SetPanelRows replaces the panel access rows of a subject. A section not
// in levels is not capped. Panel access caps what a system role grants:
// that of a system role, of a role an account with a system role holds,
// or of such an account needs proof (decision P151d).
func SetPanelRows(ctx context.Context, tx *store.Tx, proof signinproof.Proof, subject string, levels map[string]string) error {
	if key, ok := strings.CutPrefix(subject, "role:"); ok {
		if err := ProvedForRole(ctx, tx, proof, key); err != nil {
			return err
		}
	} else if rest, ok := strings.CutPrefix(subject, "account:"); !ok {
		return fmt.Errorf("panel access: the subject %q is neither a role nor an account", subject)
	} else if id, err := strconv.ParseInt(rest, 10, 64); err != nil {
		return fmt.Errorf("panel access: the subject %q names no account", subject)
	} else if err := ProvedFor(ctx, tx, proof, id); err != nil {
		return err
	}
	for s, l := range levels {
		if !ValidSection(s) {
			return fmt.Errorf("%w: %s", ErrUnknownSection, s)
		}
		if !ValidLevel(l) {
			return ErrUnknownLevel
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM panel_access WHERE subject = ?`, subject); err != nil {
		return err
	}
	keys := make([]string, 0, len(levels))
	for s := range levels {
		keys = append(keys, s)
	}
	sort.Strings(keys)
	for _, s := range keys {
		if _, err := tx.Exec(ctx, `INSERT INTO panel_access (subject, section, level) VALUES (?, ?, ?)`, subject, s, levels[s]); err != nil {
			return err
		}
	}
	return nil
}

// LockRole locks a role for the rest of the transaction: the writers of who
// holds it (a membership, a system role for an account that holds it) and
// of what it grants take it, so whether an account with a system role
// holds the role cannot change under one of them (decision P151f). On
// PostgreSQL it is an advisory lock on the role's key, since built-in
// roles have no row; SQLite runs one writer at a time.
func LockRole(ctx context.Context, tx *store.Tx, key string) error {
	if stmt := tx.Pick("", `SELECT pg_advisory_xact_lock(hashtext(?))`); stmt != "" {
		if _, err := tx.Exec(ctx, stmt, "neopbx.role:"+key); err != nil {
			return err
		}
	}
	return nil
}
