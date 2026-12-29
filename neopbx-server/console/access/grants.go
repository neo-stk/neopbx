// Package access decides what an account may do and where. It is the one
// place department isolation depends on: every list and every permission
// check of the server asks an account's Grants.
//
// # The model
//
// An account holds roles in two ways:
//
//   - a system role on the account (owner, system admin, or a custom role
//     based on system admin), valid in every department;
//   - a department role through each membership (manager, group admin,
//     receptionist, user, or a custom role based on one of them), valid in
//     that department only.
//
// A role's permissions are its defaults with the overrides of the
// role_permissions table, never above its ceiling (auth.Roles). A
// permission marked System in auth.Permissions counts only from a system
// role. Panel access (rows per role and per account) can lower what an
// account may do in a console section, never raise it.
//
// An API token acts as its creator with at most the token's permissions,
// and a read-only token only reads (Grants.Restrict).
//
// # Scopes
//
// Grants.Scope(p) answers "in which departments may this account use p":
// all of them (a system role holds p), a list, or none. Lists filter by it
// with Scope.SQL, single records with Grants.HasIn. docs/accounts.md says
// how a new table scopes by department.
package access

import (
	"slices"
	"sort"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
)

// Level is a panel access level.
type Level string

// The levels, from none to write.
const (
	LevelNone  Level = "none"
	LevelRead  Level = "read"
	LevelWrite Level = "write"
)

func (l Level) rank() int {
	switch l {
	case LevelRead:
		return 1
	case LevelWrite:
		return 2
	}
	return 0
}

// ValidLevel reports whether s is a level.
func ValidLevel(s string) bool {
	return s == string(LevelNone) || s == string(LevelRead) || s == string(LevelWrite)
}

func minLevel(a, b Level) Level {
	if a.rank() < b.rank() {
		return a
	}
	return b
}

// Grants are what one account may do, worked out once per request.
type Grants struct {
	AccountID int64
	// Owner holds every permission everywhere.
	Owner bool
	// SystemRole is the account's system role key, "" for none.
	SystemRole string
	// SystemRank is the rank of the system role, 0 for none.
	SystemRank int
	// system are the permissions valid in every department.
	system auth.Set
	// departments are the permissions per department of a membership.
	departments map[int64]auth.Set
	// roles and ranks are the role key and its rank per department.
	roles map[int64]string
	ranks map[int64]int
	// panel caps each section; a section without an entry is not capped.
	panel map[string]Level
	// limit is a token's permissions; nil when no token limits them.
	limit auth.Set
	// ReadOnly is set for a read-only token.
	ReadOnly bool
	// Restricted is set for a console socket whose session must enrol a
	// second factor first: it holds no permissions and is excluded from
	// directory and chat-online visibility.
	Restricted bool
	// disabled is set for a disabled account: it holds no permission, but
	// its roles and ranks stay for CanManage and RankIn.
	disabled bool
	// admin and leftOut are set while an admin is signed in as the account
	// (Both): the admin's own grants, and LeftOut.
	admin   *Grants
	leftOut []string
}

// allowed applies what caps every permission: the account's status, the
// token's set and the panel level of the permission's section.
func (g *Grants) allowed(p string) bool {
	if g.disabled || g.Restricted {
		return false
	}
	if g.limit != nil && !g.limit.Has(p) {
		return false
	}
	return g.panelAllows(p)
}

// panelAllows reports whether the panel level of p's section allows p:
// read for the section's read permission, write for any other in it.
func (g *Grants) panelAllows(p string) bool {
	perm, ok := auth.Lookup(p)
	if !ok {
		return false
	}
	if perm.Section == "" || g.panel == nil {
		return true
	}
	level, capped := g.panel[perm.Section]
	if !capped {
		return true
	}
	if s, ok := sectionByKey[perm.Section]; ok && s.Read == p {
		return level.rank() >= LevelRead.rank()
	}
	return level == LevelWrite
}

// Has reports whether the account may use p in at least one department
// (or server-wide, for a system permission). Route guards ask this; the
// handler then narrows to the record's department with HasIn or Scope.
func (g *Grants) Has(p string) bool {
	if g == nil || !g.allowed(p) {
		return false
	}
	if g.Owner || g.system.Has(p) {
		return true
	}
	for _, set := range g.departments {
		if set.Has(p) {
			return true
		}
	}
	return false
}

// HasSystem reports whether the account holds p server-wide, from its
// system role.
func (g *Grants) HasSystem(p string) bool {
	return g != nil && g.allowed(p) && (g.Owner || g.system.Has(p))
}

// HasIn reports whether the account may use p in the department.
func (g *Grants) HasIn(p string, department int64) bool {
	if g == nil || !g.allowed(p) {
		return false
	}
	if g.Owner || g.system.Has(p) {
		return true
	}
	return g.departments[department].Has(p)
}

// Scope is the departments a permission reaches.
type Scope struct {
	// All is set when the permission reaches every department.
	All bool
	// IDs are the departments otherwise, sorted.
	IDs []int64
}

// None reports a scope that reaches nothing.
func (s Scope) None() bool { return !s.All && len(s.IDs) == 0 }

// Contains reports whether the scope reaches the department.
func (s Scope) Contains(department int64) bool {
	return s.All || slices.Contains(s.IDs, department)
}

// SQL is a condition on a department id column for the scope, with its
// arguments: "1=1" for all, "column IN (?, ...)" for a list, "1=0" for
// none. column is written into the query as it is, so it must be a fixed
// name from the code, never input.
func (s Scope) SQL(column string) (string, []any) {
	if s.All {
		return "1=1", nil
	}
	if len(s.IDs) == 0 {
		return "1=0", nil
	}
	args := make([]any, len(s.IDs))
	for i, id := range s.IDs {
		args[i] = id
	}
	return column + " IN (" + strings.TrimSuffix(strings.Repeat("?,", len(s.IDs)), ",") + ")", args
}

// Scope is where the account may use p.
func (g *Grants) Scope(p string) Scope {
	if g == nil || !g.allowed(p) {
		return Scope{}
	}
	if g.Owner || g.system.Has(p) {
		return Scope{All: true}
	}
	var ids []int64
	for d, set := range g.departments {
		if set.Has(p) {
			ids = append(ids, d)
		}
	}
	slices.Sort(ids)
	return Scope{IDs: ids}
}

// SeesPresence reports whether the request may see the presence and the
// statuses of the account's directory: a person and a full token may, a
// scoped token only with presence.view among its permissions.
func (g *Grants) SeesPresence() bool {
	return g.ActsForSelfWith("presence.view") && !g.Restricted
}

// Directory is the departments whose members the account sees in
// directories and presence (presence.view): its own departments, the ones
// presence.view reaches, and in single-company mode the published ones.
// In multi-company mode a published department stays inside its company.
func (g *Grants) Directory(published []int64, multiCompany bool) Scope {
	s := g.Scope("presence.view")
	if s.All || g == nil || g.disabled || g.Restricted {
		return s
	}
	seen := map[int64]bool{}
	for _, id := range s.IDs {
		seen[id] = true
	}
	for d := range g.roles {
		seen[d] = true
	}
	if !multiCompany {
		for _, d := range published {
			seen[d] = true
		}
	}
	ids := make([]int64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return Scope{IDs: ids}
}

// Member reports whether the account is a member of the department.
func (g *Grants) Member(department int64) bool {
	_, ok := g.roles[department]
	return ok
}

// Memberships are the account's departments with their role keys.
func (g *Grants) Memberships() map[int64]string {
	out := make(map[int64]string, len(g.roles))
	for d, r := range g.roles {
		out[d] = r
	}
	return out
}

// RankIn is the account's rank in a department: its system role's or its
// department role's, whichever is higher.
func (g *Grants) RankIn(department int64) int {
	if g == nil {
		return 0
	}
	return max(g.SystemRank, g.ranks[department])
}

// TopRank is the account's highest rank anywhere.
func (g *Grants) TopRank() int {
	top := g.SystemRank
	for _, r := range g.ranks {
		top = max(top, r)
	}
	return top
}

// Permissions lists every permission the account holds somewhere, for the
// console's bootstrap.
func (g *Grants) Permissions() []string {
	var out []string
	for _, p := range auth.Permissions {
		if g.Has(p.Name) {
			out = append(out, p.Name)
		}
	}
	sort.Strings(out)
	return out
}

// Everywhere lists the permissions the account holds in every department
// (Scope(p).All), for the console's bootstrap: a page offers what such a
// permission allows only then (#367).
func (g *Grants) Everywhere() []string {
	out := []string{}
	for _, p := range auth.Permissions {
		if g.Scope(p.Name).All {
			out = append(out, p.Name)
		}
	}
	sort.Strings(out)
	return out
}

// PermissionsIn lists the permissions the account holds in the department
// (HasIn), for the console's bootstrap.
func (g *Grants) PermissionsIn(department int64) []string {
	out := []string{}
	for _, p := range auth.Permissions {
		if g.HasIn(p.Name, department) {
			out = append(out, p.Name)
		}
	}
	sort.Strings(out)
	return out
}

// Restrict limits the grants to a token's permissions (nil for a full
// token, which follows its creator) and to reads for a read-only token.
// It changes g.
func (g *Grants) Restrict(limit []string, readOnly bool) {
	if limit != nil {
		g.limit = auth.NewSet(limit...)
	}
	g.ReadOnly = readOnly
}

// ActsForSelf reports whether the request may act on the account's own
// extension, phones and calls without a permission: a browser session,
// the phone app and a full token may. A scoped token reaches only what its
// permissions name (#354), and a token made for one purpose only its
// purpose's routes.
func (g *Grants) ActsForSelf() bool {
	return g != nil && g.limit == nil
}

// ActsForSelfWith reports whether the request may act on the account's own
// things that permission p covers: as ActsForSelf, and a scoped token whose
// permissions name p (its own meetings for a token with the meeting
// permissions).
func (g *Grants) ActsForSelfWith(p string) bool {
	return g != nil && !g.disabled && (g.limit == nil || g.limit.Has(p))
}

// CanManage reports whether the account may use p (account.edit,
// account.delete, account.sessions) on the account target: the owner may
// manage everyone; only the owner manages an owner; a system role manages
// accounts whose rank is below its own; a department role manages an
// account only when every department of the target is one where it holds
// p and outranks the target, and the target has no system role. Nobody
// passes this for itself; a route that lets people change their own
// account says so on its own.
func (g *Grants) CanManage(target *Grants, p string) bool {
	if g == nil || target == nil || g.AccountID == target.AccountID || !g.allowed(p) {
		return false
	}
	if g.Owner {
		return true
	}
	if target.Owner {
		return false
	}
	if g.system.Has(p) {
		return target.TopRank() < g.SystemRank
	}
	if target.SystemRole != "" || len(target.roles) == 0 {
		return false
	}
	for d := range target.roles {
		if !g.departments[d].Has(p) || g.RankIn(d) <= target.RankIn(d) {
			return false
		}
	}
	return true
}

// CanAssignSystemRole reports whether the account may give or take a
// system role: only the owner may.
func (g *Grants) CanAssignSystemRole() bool {
	return g != nil && g.Owner && g.allowed("role.assign")
}

// CanAssign reports whether the account may give a department role of rank
// with the permissions held (RoleHolds) in the department: it needs role.assign
// there, must outrank the role and hold there every permission the role holds
// beyond the defaults of a plain user, so a role for adding people gives user. The
// built-in system administrator who may assign gives every department role, as
// they set up the managers, and the owner gives every role. An API
// token's own limit does not count for what the role holds: a script that makes
// accounts needs role.assign only.
func (g *Grants) CanAssign(rank int, held auth.Set, department int64) bool {
	if !g.HasIn("role.assign", department) {
		return false
	}
	if g.Owner {
		return true
	}
	if rank >= g.RankIn(department) {
		return false
	}
	if g.SystemRole == auth.RoleSystemAdmin && g.system.Has("role.assign") {
		return true
	}
	everybody, _ := auth.BuiltIn(auth.RoleUser)
	for p := range held {
		if !slices.Contains(everybody.Defaults, p) && !g.system.Has(p) && !g.departments[department].Has(p) {
			return false
		}
	}
	return true
}

// PanelLevel is the account's level in a section: what its permissions
// allow (write with the section's write permission, read with its read
// permission), lowered by panel access rows.
func (g *Grants) PanelLevel(section string) Level {
	s, ok := sectionByKey[section]
	if !ok {
		return LevelNone
	}
	derived := LevelNone
	switch {
	case s.Write != "" && g.has(s.Write):
		derived = LevelWrite
	case s.Read != "" && g.has(s.Read):
		derived = LevelRead
	}
	if cap, ok := g.panel[section]; ok {
		return minLevel(derived, cap)
	}
	return derived
}

// has is Has without the panel cap.
func (g *Grants) has(p string) bool {
	if g.disabled || (g.limit != nil && !g.limit.Has(p)) {
		return false
	}
	if g.Owner || g.system.Has(p) {
		return true
	}
	for _, set := range g.departments {
		if set.Has(p) {
			return true
		}
	}
	return false
}
