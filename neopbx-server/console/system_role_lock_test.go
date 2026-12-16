package console

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A write about an account reads whether the account holds a system role
// under a lock on its row (decision P151e): a role given in a transaction
// that is still open when the write starts is the role the write sees, on
// both databases, so the address is not written without proof.
func TestAWriteSeesASystemRoleGivenWhileItRuns(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		var carl int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			carl, err = authn.CreateAccount(ctx, tx, signinproof.Proof{}, authn.NewAccount{Username: "carl"}, time.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		given, release := make(chan struct{}), make(chan struct{})
		grant := make(chan error, 1)
		go func() {
			grant <- db.InTx(ctx, func(tx *store.Tx) error {
				if err := lifecycle.SetSystemRole(ctx, tx, signinproof.ForTest(), carl, "system_admin", time.Now()); err != nil {
					return err
				}
				close(given)
				<-release
				return nil
			})
		}()
		<-given
		write := make(chan error, 1)
		go func() {
			write <- db.InTx(ctx, func(tx *store.Tx) error {
				return authn.SetEmail(ctx, tx, signinproof.Proof{}, carl, "it-help@elsewhere.example", true, time.Now())
			})
		}()
		// The write has started and waits for the role's transaction
		time.Sleep(300 * time.Millisecond)
		close(release)
		if err := <-grant; err != nil {
			t.Fatal(err)
		}
		if err := <-write; !errors.Is(err, signinproof.ErrNoProof) {
			t.Errorf("the address written without proof while the role was given: %v", err)
		}
		var role, email string
		if err := db.QueryRow(ctx, `SELECT system_role, email FROM accounts WHERE id = ?`, carl).Scan(&role, &email); err != nil {
			t.Fatal(err)
		}
		if role != "system_admin" || email == "it-help@elsewhere.example" {
			t.Errorf("carl is %q with %q", role, email)
		}
	})
}
