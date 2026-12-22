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

// An owner without any way to sign in may go while another one has a
// passkey: that takes nothing. One with a way, a passkey too, may not.
func TestAnOwnerWithoutAWayInMayGo(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		me := mustID(t, owner.do("GET", "/api/me", nil).data()["id"].(string))
		other := s.addUser(owner, "omar", "", "user")
		owner.do("PUT", "/api/users/"+other+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "second owner")
		ctx := t.Context()
		if _, err := db.Exec(ctx, `UPDATE accounts SET password_hash = '' WHERE system_role = 'owner'`); err != nil {
			t.Fatal(err)
		}
		remove := func(id int64) error {
			return db.InTx(ctx, func(tx *store.Tx) error {
				if err := lifecycle.Disable(ctx, tx, signinproof.ForTest(), id, time.Now()); err != nil {
					return err
				}
				return errRolledBack
			})
		}
		if err := remove(mustID(t, other)); !errors.Is(err, lifecycle.ErrLastOwner) {
			t.Errorf("no owner has a way in: %v", err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO passkeys (account_id, credential_id, rp_id, name, record, passwordless, created_at)
			VALUES (?, 'c1', 'pbx.example.com', 'Key', '{}', 1, '2026-12-05T09:00:00Z')`, me); err != nil {
			t.Fatal(err)
		}
		if err := remove(mustID(t, other)); !errors.Is(err, errRolledBack) {
			t.Errorf("an owner without a way in, while another has a passkey: %v", err)
		}
		if err := remove(me); !errors.Is(err, lifecycle.ErrLastOwner) {
			t.Errorf("the only owner with a passkey: %v", err)
		}
		if _, err := db.Exec(ctx, `UPDATE accounts SET password_hash = 'x' WHERE id = ?`, mustID(t, other)); err != nil {
			t.Fatal(err)
		}
		if err := remove(mustID(t, other)); !errors.Is(err, lifecycle.ErrLastOwner) {
			t.Errorf("the only owner with a password, while another has a passkey: %v", err)
		}
	})
}

var errRolledBack = errors.New("rolled back")

// The provider or the directory the last owner signs in at stays on, and
// that owner stays there; its other settings can still be repaired (#2653).
func TestTheLastOwnersWayToSignInStays(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		// Olivia is still signed in, but could not sign in again
		olivia := s.setup()
		olivia.stepUp(ownerPassword)
		provider := addProvider(t, olivia, idp(t, s), map[string]any{"group_map": []any{}})
		omar := s.addUser(olivia, "omar", "", "user")
		olivia.do("PUT", "/api/users/"+omar+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "second owner")
		set := func(q string) {
			t.Helper()
			if _, err := db.Exec(t.Context(), q); err != nil {
				t.Fatal(err)
			}
		}
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 409 || a.code() != "last_owner" {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}
		at := "/api/settings/oidc/providers/" + provider
		on, off := map[string]any{"enabled": true}, map[string]any{"enabled": false}
		olivia.do("PATCH", at, off).want(t, 200, "a provider no owner needs")
		olivia.do("PATCH", at, on).want(t, 200, "on again")

		set(`UPDATE accounts SET password_hash = '' WHERE system_role = 'owner'`)
		set(`UPDATE accounts SET identity_source = 'oidc', external_id = 'sub-omar', identity_provider_id = ` + provider + ` WHERE id = ` + omar)
		refused("the provider off", olivia.do("PATCH", at, off))
		olivia.do("PATCH", at, map[string]any{"name": "Repaired"}).want(t, 200, "another change of the provider")
		refused("back to a password omar does not have", olivia.do("PUT", "/api/users/"+omar+"/sign-in-source", map[string]any{"source": "local"}))

		set(`UPDATE accounts SET identity_source = 'ldap', external_id = 'uid=omar,dc=example', directory_dn_key = 'uid=omar,dc=example', identity_provider_id = NULL WHERE id = ` + omar)
		olivia.do("PATCH", "/api/settings/ldap", map[string]any{"enabled": true, "host": "ldap.example.com", "base_dn": "dc=example"}).want(t, 200, "the directory on")
		refused("the directory off", olivia.do("PATCH", "/api/settings/ldap", off))
	})
}

// Switching the provider of one owner off waits for the other owner to be
// disabled, so the two together do not take both ways in.
func TestAProviderGoingOffWaitsForAnOwnerChange(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		me := mustID(t, owner.do("GET", "/api/me", nil).data()["id"].(string))
		provider := addProvider(t, owner, idp(t, s), map[string]any{"group_map": []any{}})
		other := s.addUser(owner, "omar", "", "user")
		owner.do("PUT", "/api/users/"+other+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "second owner")
		ctx := t.Context()
		if _, err := db.Exec(ctx, `UPDATE accounts SET identity_source = 'oidc', password_hash = '', external_id = 'sub-omar', identity_provider_id = `+provider+` WHERE id = `+other); err != nil {
			t.Fatal(err)
		}
		disabled, first := make(chan struct{}), make(chan error, 1)
		go func() {
			first <- db.InTx(ctx, func(tx *store.Tx) error {
				defer close(disabled)
				if err := lifecycle.Disable(ctx, tx, signinproof.ForTest(), me, time.Now()); err != nil {
					return err
				}
				disabled <- struct{}{}
				time.Sleep(300 * time.Millisecond)
				return nil
			})
		}()
		<-disabled
		second := db.InTx(ctx, func(tx *store.Tx) error {
			return lifecycle.KeepOwner(ctx, tx, func() error {
				_, err := tx.Exec(ctx, `UPDATE oidc_providers SET enabled = 0 WHERE id = `+provider)
				return err
			})
		})
		if err := <-first; err != nil || !errors.Is(second, lifecycle.ErrLastOwner) {
			t.Errorf("disabling one owner: %v, the other's provider off: %v", err, second)
		}
	})
}
