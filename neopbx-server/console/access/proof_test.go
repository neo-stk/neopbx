package access

import (
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// An account with a system role needs proof for every change of its
// sign-in, state, role or panel access; an account without one does not.
// A system role's permissions need proof; a department role's do not, and
// its panel access does only while an account with a system role holds it
// (decision P151d).
func TestTheChecksAskForProofWhereASystemRoleIsAtStake(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		admin := w.account("sam", "system_admin", map[int64]string{w.d2: "agent"})
		plain := w.account("ben", "", map[int64]string{w.d3: "manager"})
		ctx := w.ctx
		if err := ProvedFor(ctx, db, signinproof.Proof{}, admin); !errors.Is(err, signinproof.ErrNoProof) {
			t.Errorf("a system admin without proof: %v", err)
		}
		if err := ProvedFor(ctx, db, signinproof.ForTest(), admin); err != nil {
			t.Errorf("a system admin with proof: %v", err)
		}
		if err := ProvedFor(ctx, db, signinproof.Proof{}, plain); err != nil {
			t.Errorf("an account without a system role: %v", err)
		}
		if err := ProvedFor(ctx, db, signinproof.Proof{}, 424242); err != nil {
			t.Errorf("an account that does not exist: %v", err)
		}
		if err := ProvedForSystemRole(ctx, db, signinproof.Proof{}, "system_admin"); !errors.Is(err, signinproof.ErrNoProof) {
			t.Errorf("the system admin role's permissions without proof: %v", err)
		}
		if err := ProvedForSystemRole(ctx, db, signinproof.Proof{}, "agent"); err != nil {
			t.Errorf("a department role's permissions: %v", err)
		}
		if err := ProvedForRole(ctx, db, signinproof.Proof{}, "agent"); !errors.Is(err, signinproof.ErrNoProof) {
			t.Errorf("the panel access of a department role a system admin holds, without proof: %v", err)
		}
		if err := ProvedForRole(ctx, db, signinproof.Proof{}, "manager"); err != nil {
			t.Errorf("the panel access of a department role no system admin holds: %v", err)
		}
	})
}
