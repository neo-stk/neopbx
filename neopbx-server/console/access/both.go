package access

import (
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
)

// Both are the grants of an admin who is signed in as target: the rights both
// hold, in each department and server-wide (docs/accounts.md, "Sign in as").
// Nothing the person may do comes on top of the admin's own rights, and no
// right of the admin's comes on top of the person's. The memberships are the
// person's, so the console shows their departments; a rank is the lower of the
// two. LeftOut names what the person holds and the admin does not.
func Both(target, admin *Grants) *Grants {
	out := &Grants{
		AccountID: target.AccountID, Owner: target.Owner && admin.Owner,
		SystemRole: target.SystemRole, SystemRank: min(target.SystemRank, admin.SystemRank),
		system: auth.Set{}, departments: map[int64]auth.Set{}, roles: target.roles, ranks: map[int64]int{},
		disabled: target.disabled || admin.disabled, Restricted: target.Restricted || admin.Restricted,
	}
	for d := range target.roles {
		out.departments[d] = auth.Set{}
		out.ranks[d] = min(target.ranks[d], admin.RankIn(d))
	}
	out.admin = admin
	if out.disabled || out.Restricted {
		return out
	}
	// The panel levels of both are in what Scope answers, so out has none
	for _, perm := range auth.Permissions {
		p := perm.Name
		theirs, mine := target.Scope(p), admin.Scope(p)
		switch {
		case theirs.None():
		case theirs.All && mine.All:
			out.system[p] = true
		default:
			some := mine
			if mine.All {
				some = theirs
			}
			left := theirs.All
			for _, d := range some.IDs {
				if !theirs.Contains(d) {
					continue
				}
				if out.departments[d] == nil {
					out.departments[d] = auth.Set{}
				}
				out.departments[d][p] = true
			}
			left = left || slices.ContainsFunc(theirs.IDs, func(d int64) bool { return !mine.Contains(d) })
			if left {
				out.leftOut = append(out.leftOut, p)
			}
		}
	}
	return out
}

// OwnScope is where a request may use what is the account's own without a
// permission, when p is the permission for the same thing of others:
// everywhere, but for an admin signed in as somebody only where the admin holds
// p too.
func (g *Grants) OwnScope(p string) Scope {
	if g == nil || g.admin == nil {
		return Scope{All: true}
	}
	return g.admin.Scope(p)
}

// LeftOut are the permissions the person holds somewhere that an admin signed
// in as them does not have there (Both), nil for everybody else.
func (g *Grants) LeftOut() []string {
	if g == nil {
		return nil
	}
	return g.leftOut
}
