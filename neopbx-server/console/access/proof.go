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
	held, err := heldSystemRole(ctx, q, id)
	if err != nil || !held {
		return err
	}
	return signinproof.RequireFor(proof, id)
}

// ProvedForOwnSignIn is ProvedFor for a write of how one signs in as the
// account and of its own sign-ins ending, which a person's own proof
// covers for their own account (signinproof.RequireOwnSignIn).
func ProvedForOwnSignIn(ctx context.Context, q store.Querier, proof signinproof.Proof, id int64) error {
	held, err := heldSystemRole(ctx, q, id)
	if err != nil || !held {
		return err
	}
	return signinproof.RequireOwnSignIn(proof, id)
}

// heldSystemRole reads whether the account holds a system role. In a
// transaction it locks the account's row, so the role cannot change
// before the write commits (decision P151e): on PostgreSQL a role given
// meanwhile waits for this write, or this read waits for it.
func heldSystemRole(ctx context.Context, q store.Querier, id int64) (bool, error) {
	query := `SELECT system_role FROM accounts WHERE id = ?`
	if tx, ok := q.(*store.Tx); ok {
		query += tx.Pick("", " FOR UPDATE")
	}
	var role string
	err := q.QueryRow(ctx, query, id).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return role != "", err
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
