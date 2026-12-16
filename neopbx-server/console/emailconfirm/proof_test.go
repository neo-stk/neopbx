package emailconfirm

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A link for a new address takes a proof; the mail again takes none, but
// only for the address the account has or one that waits for its link.
func TestALinkForANewAddressTakesAProofAndTheMailAgainOnlyAKnownAddress(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := time.Now()
		var id int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			id, err = tx.Insert(ctx, `INSERT INTO accounts (username, email, email_confirmed, created_at, updated_at) VALUES (?, ?, 1, ?, ?)`,
				"mia", "mia@fernhill.test", store.TimeValue(now), store.TimeValue(now))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		in := func(fn func(tx *store.Tx) error) error { return db.InTx(ctx, fn) }
		create := func(p signinproof.Proof, email string) error {
			return in(func(tx *store.Tx) error { _, _, err := Create(ctx, tx, p, id, email, now); return err })
		}
		again := func(email string, at time.Time) error {
			return in(func(tx *store.Tx) error { _, _, err := Again(ctx, tx, id, email, at); return err })
		}

		if err := create(signinproof.Proof{}, "new@fernhill.test"); !errors.Is(err, signinproof.ErrNoProof) {
			t.Errorf("a link for a new address without proof: %v, want ErrNoProof", err)
		}
		if err := again("new@fernhill.test", now); !errors.Is(err, ErrNotWaiting) {
			t.Errorf("the mail again for an address nobody asked for: %v, want ErrNotWaiting", err)
		}
		if err := again("mia@fernhill.test", now); err != nil {
			t.Errorf("the mail again for the account's own address: %v", err)
		}
		if err := create(signinproof.ForTest(), "new@fernhill.test"); err != nil {
			t.Fatalf("a link for a new address with proof: %v", err)
		}
		if err := again("new@fernhill.test", now); err != nil {
			t.Errorf("the mail again for the address that waits: %v", err)
		}
		if err := again("new@fernhill.test", now.Add(Lifetime+time.Minute)); !errors.Is(err, ErrNotWaiting) {
			t.Errorf("the mail again for an address whose link ended: %v, want ErrNotWaiting", err)
		}
	})
}
