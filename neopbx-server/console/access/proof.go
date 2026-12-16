package access

import (
	"context"
	"database/sql"
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// ProvedFor refuses a write about the account's sign-in, state, role or
// panel access without proof of the sign-in settings check while the
// account holds a system role (decision P151d). A system role is what
// carries the right to change server settings, integrations or roles:
// department roles never grant those, and panel access only lowers what a
// role grants. An account that does not exist needs none.
func ProvedFor(ctx context.Context, q store.Querier, proof signinproof.Proof, id int64) error {
	var role string
	err := q.QueryRow(ctx, `SELECT system_role FROM accounts WHERE id = ?`, id).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if role == "" {
		return nil
	}
	return signinproof.RequireFor(proof, id)
}

// ProvedForRole refuses a change of what a role grants without proof when
// the role is a system role, or a department role that an account with a
// system role holds too: the highest level of an account's roles counts.
func ProvedForRole(ctx context.Context, q store.Querier, proof signinproof.Proof, key string) error {
	info, ok, err := FindRole(ctx, q, key)
	if err != nil {
		return err
	}
	held := ok && info.System()
	if !held {
		if held, err = HeldWithSystemRole(ctx, q, key); err != nil {
			return err
		}
	}
	if !held {
		return nil
	}
	return signinproof.Require(proof)
}

// ProvedForSystemRole refuses a change of a system role's permissions
// without proof. A department role's permissions never grant the right to
// change server settings, integrations or roles (Load leaves system
// permissions out of them), so they need none.
func ProvedForSystemRole(ctx context.Context, q store.Querier, proof signinproof.Proof, key string) error {
	info, ok, err := FindRole(ctx, q, key)
	if err != nil {
		return err
	}
	if !ok || !info.System() {
		return nil
	}
	return signinproof.Require(proof)
}
