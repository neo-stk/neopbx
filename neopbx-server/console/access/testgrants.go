package access

import "github.com/neo-stk/neopbx/neopbx-server/auth"

// TestGrants are grants of an account without a system role that holds
// the listed permissions in each department, for tests of the parts that
// ask grants (the live push). Real grants come from Load.
func TestGrants(departments map[int64][]string) *Grants {
	g := &Grants{system: auth.Set{}, departments: map[int64]auth.Set{}, roles: map[int64]string{}, ranks: map[int64]int{}}
	for d, perms := range departments {
		g.departments[d] = auth.NewSet(perms...)
		g.roles[d] = "user"
	}
	return g
}
