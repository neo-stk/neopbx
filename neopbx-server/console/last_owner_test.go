package console

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An owner is disabled, demoted or deleted only while another active owner
// has a working way to sign in: a password here, or an enabled provider or
// directory that still has the person.
func TestTheLastOwnerWhoCanSignInStays(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		me := mustID(t, owner.do("GET", "/api/me", nil).data()["id"].(string))
		other := s.addUser(owner, "omar", "", "user")
		owner.do("PUT", "/api/users/"+other+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "second owner")
		provider := addProvider(t, owner, idp(t, s), map[string]any{"group_map": []any{}})
		ctx := t.Context()
		rollback := errors.New("rolled back")

		local := `UPDATE accounts SET identity_source = 'local', password_hash = '' WHERE id = ` + other
		oidc := `UPDATE accounts SET identity_source = 'oidc', password_hash = '', external_id = 'sub-omar', identity_provider_id = ` + provider + ` WHERE id = ` + other
		ldap := `UPDATE accounts SET identity_source = 'ldap', password_hash = '', external_id = 'uid=omar,dc=example', directory_dn_key = 'uid=omar,dc=example' WHERE id = ` + other
		on := `INSERT INTO server_config (key, value, updated_at) VALUES ('ldap.directory', '{"enabled":true}', '2026-12-05T09:00:00Z')`
		for _, c := range []struct {
			what  string
			state []string
			stays bool
		}{
			{"has a password", nil, false},
			{"has set no password yet", []string{local}, true},
			{"signs in at a provider", []string{oidc}, false},
			{"signs in at a disabled provider", []string{oidc, `UPDATE oidc_providers SET enabled = 0`}, true},
			{"signs in at the directory", []string{ldap, on}, false},
			{"signs in at a directory that is off", []string{ldap}, true},
			{"has no entry in the directory", []string{ldap, on, `UPDATE accounts SET external_id = '' WHERE id = ` + other}, true},
			{"is gone from the directory", []string{ldap, on, `UPDATE accounts SET directory_gone_since = '2026-12-05T09:00:00Z' WHERE id = ` + other}, true},
		} {
			for change, do := range map[string]func(ctx context.Context, tx *store.Tx) error{
				"disable": func(ctx context.Context, tx *store.Tx) error {
					return lifecycle.Disable(ctx, tx, signinproof.ForTest(), me, time.Now())
				},
				"demote": func(ctx context.Context, tx *store.Tx) error {
					return lifecycle.SetSystemRole(ctx, tx, signinproof.ForTest(), me, "", time.Now())
				},
				"delete": func(ctx context.Context, tx *store.Tx) error {
					return lifecycle.Delete(ctx, tx, signinproof.ForTest(), me)
				},
			} {
				var got error
				err := db.InTx(ctx, func(tx *store.Tx) error {
					for _, q := range c.state {
						if _, err := tx.Exec(ctx, q); err != nil {
							return err
						}
					}
					got = do(ctx, tx)
					return rollback
				})
				if !errors.Is(err, rollback) {
					t.Fatalf("%s: %v", c.what, err)
				}
				if c.stays && !errors.Is(got, lifecycle.ErrLastOwner) || !c.stays && got != nil {
					t.Errorf("%s while the other owner %s: %v", change, c.what, got)
				}
			}
		}
	})
}
