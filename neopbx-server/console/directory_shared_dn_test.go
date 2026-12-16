package console

import (
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// dnOf is the DN and DN key of a directory account.
func dnOf(t *testing.T, db *store.DB, name string) (dn, key string) {
	t.Helper()
	if err := db.QueryRow(t.Context(), `SELECT external_id, directory_dn_key FROM accounts WHERE username = ?`, name).Scan(&dn, &key); err != nil {
		t.Fatal(err)
	}
	return dn, key
}

// signedInAs signs in with a directory password and names the account the
// session belongs to ("" when the sign-in was refused).
func signedInAs(t *testing.T, app *server, ip, username, password string) string {
	t.Helper()
	c := app.client(ip)
	if a := c.do("POST", "/api/auth/login", map[string]any{"username": username, "password": password}); a.status != 200 {
		return ""
	}
	name, _ := c.do("GET", "/api/me", nil).data()["username"].(string)
	return name
}

// Two accounts that held one DN before the keys: the directory's own entry
// at that DN decides who keeps it, never the accounts' age (decision P151).
// Here the newer account's entry, known by its id, was renamed onto the
// older account's DN after the older one's entry was deleted.
func TestTheDirectoryEntryDecidesASharedDN(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, directory := ownershipDirectory(t, db, 2)
		directory.Put(person(ownershipDN(0), "u0000", dirPassword, "", ""))
		directory.Put(person(ownershipDN(1), "u0001", dirPassword+"-1", "entryUUID", uuidOf(7)))
		run := entryJob(t, app, db)
		run("learn u0001's id")
		directory.Remove(ownershipDN(0))
		directory.Rename(ownershipDN(1), ownershipDN(0))
		// What a sign-in wrote before the keys: both hold DN0, no keys
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET external_id = ? WHERE username = 'u0001'`, ownershipDN(0)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET directory_dn_key = ''`); err != nil {
			t.Fatal(err)
		}
		run("decide")
		if dn, key := dnOf(t, db, "u0001"); dn != ownershipDN(0) || key == "" {
			t.Errorf("the account of the entry at the DN: %q, key %q", dn, key)
		}
		if dn, _ := dnOf(t, db, "u0000"); dn != "" {
			t.Errorf("the account whose entry is gone keeps %q", dn)
		}
		for range 2 {
			run("after")
		}
		if got := signedInAs(t, app, "192.0.2.215", "u0001", dirPassword+"-1"); got != "u0001" {
			t.Errorf("the moved person signs in to %q", got)
		}
		owner := app.login("olivia", ownerPassword, "192.0.2.216")
		entries := auditActions(t, owner, "account.directory_entry_released")
		if len(entries) != 1 || entries[0]["details"].(map[string]any)["username"] != "u0000" {
			t.Errorf("audit of the release: %v", entries)
		}
	})
}

// When the entry at a shared DN is neither account's, both let it go.
func TestASharedDNOfNeitherAccountIsReleasedFromBoth(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, directory := ownershipDirectory(t, db, 2)
		directory.Put(person(ownershipDN(0), "u0009", dirPassword, "", ""))
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET directory_dn_key = ''`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET external_id = ? WHERE username = 'u0001'`, "UID=u0000, OU=people, dc=fernhill, dc=test"); err != nil {
			t.Fatal(err)
		}
		entryJob(t, app, db)("decide")
		for _, name := range []string{"u0000", "u0001"} {
			if dn, key := dnOf(t, db, name); dn != "" || key != "" {
				t.Errorf("%s keeps %q (key %q)", name, dn, key)
			}
		}
	})
}

// The keys are filled when the server starts, before a sign-in: a DN that
// one account holds is its own at once; a DN two accounts hold gets no key
// and is refused to every sign-in until the job asks the directory.
func TestDNKeysAreFilledAtTheStart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, directory := ownershipDirectory(t, db, 3)
		directory.Put(person(ownershipDN(0), "u0000", dirPassword, "entryUUID", uuidOf(1)))
		directory.Put(person(ownershipDN(1), "u0001", dirPassword, "", ""))
		entryJob(t, app, db)("learn one id")
		// As right after migration 0072: no keys. u0002 holds u0001's DN in
		// another spelling, as before the keys
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET directory_dn_key = ''`); err != nil {
			t.Fatal(err)
		}
		directory.Remove(ownershipDN(1))
		directory.Rename(ownershipDN(0), ownershipDN(1))
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET external_id = ? WHERE username = 'u0002'`, "UID=u0001, OU=people, dc=fernhill, dc=test"); err != nil {
			t.Fatal(err)
		}
		restarted := newServer(t, db, nil)
		if _, key := dnOf(t, db, "u0000"); key == "" {
			t.Error("u0000's DN has no key after the start")
		}
		for _, name := range []string{"u0001", "u0002"} {
			if _, key := dnOf(t, db, name); key != "" {
				t.Errorf("%s got the key of a DN two accounts hold, before the directory was asked", name)
			}
		}
		// u0000's entry moved onto DN1, which others hold: the sign-in
		// leaves it to them
		if got := signedInAs(t, restarted, "192.0.2.217", "u0000", dirPassword); got != "" {
			t.Errorf("a sign-in onto a DN two accounts hold, before the job: %q", got)
		}
		if dn, _ := dnOf(t, db, "u0000"); dn != ownershipDN(0) {
			t.Errorf("u0000 took %q at sign-in while two accounts hold it", dn)
		}
	})
}

// Every place that moves a directory account to another DN moves its DN
// key with it, so the unique key keeps guarding the new DN: the sign-in,
// the job's follow and the admin's bind (neopbx-server
// forget-directory-entry --dn).
func TestEveryMoveOfADNMovesItsKey(t *testing.T) {
	const moved = "uid=u0000,ou=moved," + ownershipOU
	for _, writer := range []string{"sign-in", "job", "bind"} {
		t.Run(writer, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				app, directory := ownershipDirectory(t, db, 2)
				directory.Put(person(ownershipDN(0), "u0000", dirPassword, "entryUUID", uuidOf(1)))
				directory.Put(person(ownershipDN(1), "u0001", dirPassword, "", ""))
				run := entryJob(t, app, db)
				run("learn the id")
				directory.Rename(ownershipDN(0), moved)
				switch writer {
				case "sign-in":
					if got := signedInAs(t, app, "192.0.2.219", "u0000", dirPassword); got != "u0000" {
						t.Fatalf("the moved person signs in to %q", got)
					}
				case "job":
					run("follow")
				case "bind":
					sealer, err := auth.NewSealer("a-test-secret-of-length")
					if err != nil {
						t.Fatal(err)
					}
					if _, err := identity.BindEntry(t.Context(), db, signinproof.ForTest(), sealer, "u0000", moved, auditlog.Actor{Name: "root", Via: auditlog.ViaLocal},
						app.clock.Now()); err != nil {
						t.Fatal(err)
					}
				}
				if dn, key := dnOf(t, db, "u0000"); dn != moved || key != ldap.DNKey(moved) {
					t.Errorf("after the %s: DN %q, key %q", writer, dn, key)
				}
			})
		})
	}
}

// Letting a directory entry go takes the right to administer accounts on
// the whole server: only the server's local command binds the account
// again. A department manager may disable their member, not release its
// entry (decision P151).
func TestOnlyAServerAdminReleasesADirectoryEntry(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, _ := ownershipDirectory(t, db, 2)
		owner := app.login("olivia", ownerPassword, "192.0.2.220")
		owner.stepUp(ownerPassword)
		sales := app.department(owner, "Sales")
		app.addUser(owner, "mia", sales, "manager")
		member := ownerIDOf(t, db, "u0001")
		owner.do("PUT", fmt.Sprintf("/api/departments/%s/members/%d", sales, member), map[string]any{"role": "user"}).want(t, 200, "u0001 into Sales")
		owner.do("POST", fmt.Sprintf("/api/users/%d/disable", member), nil).want(t, 200, "disable u0001")
		mia := app.login("mia", "mia-password", "192.0.2.221")
		mia.stepUp("mia-password")
		path := fmt.Sprintf("/api/users/%d/directory-entry/release", member)
		if a := mia.do("POST", path, nil); a.status != 403 {
			t.Errorf("a manager of the member's department releases its entry: %d %s", a.status, a.raw)
		}
		if dn, _ := dnOf(t, db, "u0001"); dn == "" {
			t.Fatal("the entry was released")
		}
		owner.do("POST", path, nil).want(t, 200, "the owner releases it")
		if dn, _ := dnOf(t, db, "u0001"); dn != "" {
			t.Errorf("after the owner's release the account keeps %q", dn)
		}
	})
}

// A sign-in never picks one of two accounts that hold one directory name:
// before the job has settled it, both are refused (decision P151a). Here
// in a directory without entry ids, where only the name can find them.
func TestASignInOntoASharedDNIsRefusedUntilItIsSettled(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, directory := ownershipDirectory(t, db, 2)
		directory.Put(person(ownershipDN(0), "u0000", dirPassword, "", ""))
		directory.Put(person(ownershipDN(1), "u0001", dirPassword+"-1", "", ""))
		run := entryJob(t, app, db)
		run("learn")
		directory.Remove(ownershipDN(0))
		directory.Rename(ownershipDN(1), ownershipDN(0))
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET external_id = ? WHERE username = 'u0001'`, ownershipDN(0)); err != nil {
			t.Fatal(err)
		}
		// What the start fill leaves for a DN two accounts hold
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET directory_dn_key = '' WHERE identity_source = 'ldap'`); err != nil {
			t.Fatal(err)
		}
		c := app.client("192.0.2.222")
		if a := c.do("POST", "/api/auth/login", map[string]any{"username": "u0001", "password": dirPassword + "-1"}); a.status != 409 ||
			a.code() != "account_signs_in_otherwise" {
			t.Fatalf("a sign-in onto a DN two accounts hold, before the job: %d %s", a.status, a.raw)
		}
		for _, name := range []string{"u0000", "u0001"} {
			if _, key := dnOf(t, db, name); key != "" {
				t.Errorf("the refused sign-in gave %s the key", name)
			}
		}
		run("settle")
		if got := signedInAs(t, app, "192.0.2.223", "u0001", dirPassword+"-1"); got != "u0001" {
			t.Errorf("after the job the moved person signs in to %q", got)
		}
	})
}

// A directory account the first sign-in makes gets its DN key at once, so
// the unique key guards its DN from the start.
func TestANewDirectoryAccountGetsItsKeyAtTheFirstSignIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, directory := ownershipDirectory(t, db, 0)
		directory.Put(person("uid=newbie,"+ownershipOU, "newbie", dirPassword, "", ""))
		if got := signedInAs(t, app, "192.0.2.224", "newbie", dirPassword); got != "newbie" {
			t.Fatalf("the first sign-in: %q", got)
		}
		if dn, key := dnOf(t, db, "newbie"); key == "" || key != ldap.DNKey(dn) {
			t.Errorf("the new account's DN %q has key %q", dn, key)
		}
	})
}
