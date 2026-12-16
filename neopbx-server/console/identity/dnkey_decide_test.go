package identity

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

const sharedDN = "uid=u0000,ou=people,dc=fernhill,dc=test"

// twoOnOneDN makes two directory accounts that hold one DN without keys,
// with these entry ids, as a server held them before the keys.
func twoOnOneDN(t *testing.T, db *store.DB, ids [2]string) {
	t.Helper()
	ctx := context.Background()
	err := db.InTx(ctx, func(tx *store.Tx) error {
		for i, name := range []string{"u0000", "u0001"} {
			id, err := authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: name, IdentitySource: authn.SourceLDAP, ExternalID: sharedDN}, time.Now())
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE accounts SET directory_entry_id = ?, directory_dn_key = '' WHERE id = ?`, ids[i], id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func dnAndKey(t *testing.T, db *store.DB, name string) (string, string) {
	t.Helper()
	var dn, key string
	if err := db.QueryRow(context.Background(), `SELECT external_id, directory_dn_key FROM accounts WHERE username = ?`, name).Scan(&dn, &key); err != nil {
		t.Fatal(err)
	}
	return dn, key
}

// The branches of the directory's decision over a shared DN (decision
// P151): a tie releases both, a name match that an id contradicts does not
// count, a DN without an entry releases both, and a directory that does not
// answer changes nothing until the next run.
func TestTheDirectoryDecidesASharedDNInEveryCase(t *testing.T) {
	entry := func(name, id string, found bool, err error) EntryAt {
		return func(context.Context, string) (string, string, bool, error) { return name, id, found, err }
	}
	cases := []struct {
		what       string
		ids        [2]string
		at         EntryAt
		keep       string // the account that keeps the DN, "" for none
		releaseAll bool
		untouched  bool
	}{
		{"both match the entry's id", [2]string{"entryuuid:7", "entryuuid:7"}, entry("", "entryuuid:7", true, nil), "", true, false},
		{"the name matches but the id says another entry", [2]string{"entryuuid:1", ""}, entry("u0000", "entryuuid:9", true, nil), "", true, false},
		{"the id matches, the other name does not count", [2]string{"", "entryuuid:9"}, entry("u0000", "entryuuid:9", true, nil), "u0001", false, false},
		{"no entry at the DN", [2]string{"", ""}, entry("u0000", "", false, nil), "", true, false},
		{"the directory does not answer", [2]string{"", ""}, entry("", "", false, errors.New("connection refused")), "", false, true},
	}
	for _, c := range cases {
		t.Run(c.what, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				twoOnOneDN(t, db, c.ids)
				if err := FillDNKeys(context.Background(), db, time.Now(), c.at); err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"u0000", "u0001"} {
					dn, key := dnAndKey(t, db, name)
					switch {
					case c.untouched:
						if dn != sharedDN || key != "" {
							t.Errorf("%s after a directory failure: %q, key %q", name, dn, key)
						}
					case name == c.keep:
						if dn != sharedDN || key != ldap.DNKey(sharedDN) {
							t.Errorf("%s should keep the DN: %q, key %q", name, dn, key)
						}
					default:
						if dn != "" || key != "" {
							t.Errorf("%s should let the DN go: %q, key %q", name, dn, key)
						}
					}
				}
			})
		})
	}
}
