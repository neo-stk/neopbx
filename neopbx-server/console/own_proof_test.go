package console

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A person's own proof covers their own account's sign-in and nothing
// else (decision P151e): not a system role, the token switch, panel
// access, an account made with a system role, or another account's
// password. Their own password it still writes.
func TestAPersonsOwnProofCoversOnlyTheirOwnSignIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := time.Now()
		var ben, olga int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			if ben, err = authn.CreateAccount(ctx, tx, signinproof.Proof{}, authn.NewAccount{Username: "ben"}, now); err != nil {
				return err
			}
			// Ben holds a system role, so every write about him needs proof
			if err = lifecycle.SetSystemRole(ctx, tx, signinproof.ForTest(), ben, "system_admin", now); err != nil {
				return err
			}
			olga, err = authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "olga", SystemRole: "owner"}, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/", nil)
		r = r.WithContext(authn.WithPrincipal(r.Context(), &authn.Principal{Account: authn.Account{ID: ben}, Session: &session.Session{}}))
		own := signinsettings.Own(r, nil, true)
		if !own.Valid() {
			t.Fatal("no own proof for a stepped-up session")
		}
		refused := map[string]func(tx *store.Tx) error{
			"his own system role": func(tx *store.Tx) error { return lifecycle.SetSystemRole(ctx, tx, own, ben, "owner", now) },
			"the token switch": func(tx *store.Tx) error {
				return store.PutConfigProved(ctx, tx, own, "auth.tokens_change_sign_in", "1", now)
			},
			"a system role's panel access": func(tx *store.Tx) error {
				return access.SetPanelRows(ctx, tx, own, access.RoleSubject("system_admin"), map[string]string{"settings": "write"})
			},
			"an account made with a system role": func(tx *store.Tx) error {
				_, err := authn.CreateAccount(ctx, tx, own, authn.NewAccount{Username: "mallory", SystemRole: "owner"}, now)
				return err
			},
			"disabling himself":  func(tx *store.Tx) error { return lifecycle.Disable(ctx, tx, own, ben, now) },
			"another's password": func(tx *store.Tx) error { return authn.SetPassword(ctx, tx, own, olga, "$x$", now) },
		}
		for what, write := range refused {
			if err := db.InTx(ctx, write); !errors.Is(err, signinproof.ErrNoProof) {
				t.Errorf("%s with a person's own proof: %v, want ErrNoProof", what, err)
			}
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return authn.SetPassword(ctx, tx, own, ben, "$x$", now) }); err != nil {
			t.Errorf("his own password with his own proof: %v", err)
		}
		var role string
		if err := db.QueryRow(ctx, `SELECT system_role FROM accounts WHERE id = ?`, ben).Scan(&role); err != nil || role != "system_admin" {
			t.Errorf("his role is %q (%v)", role, err)
		}
	})
}
