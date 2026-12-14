package console

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
)

const ownershipOU = "ou=people,dc=fernhill,dc=test"

func ownershipDN(index int) string {
	return fmt.Sprintf("uid=u%04d,%s", index, ownershipOU)
}

func ownershipDirectory(t *testing.T, db *store.DB, count int) (*server, *fakeldap.Server) {
	t.Helper()
	app := newServer(t, db, nil)
	owner := app.setup()
	owner.stepUp(ownerPassword)
	directory, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(directory.Close)
	owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, directory, map[string]any{"group_map": []any{}})).want(t, 200, "save")
	directoryAccounts(t, db, app.clock.Now(), count, func(int) string { return ownershipOU })
	return app, directory
}

func checkDirectoryID(t *testing.T, db *store.DB, name, want string) {
	t.Helper()
	var got string
	if err := db.QueryRow(t.Context(), `SELECT directory_entry_id FROM accounts WHERE username = ?`, name).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Error("directory ID did not stay with its original account")
	}
}

// An entry with an id moves to the DN of an account followed by its DN
// alone, whose own entry is gone. That account is gone: the check disables
// it like any other, which ends its sessions and tokens. The moved person
// keeps their id, and neither the check nor their sign-in gives them the
// DN the other account still has.
func TestAnEntryMovedOntoAGoneAccountsDNDisablesThatAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, directory := ownershipDirectory(t, db, 2)
		directory.Put(person(ownershipDN(0), "u0000", dirPassword, "entryUUID", uuidOf(1)))
		directory.Put(person(ownershipDN(1), "u0001", dirPassword, "", ""))
		run := entryJob(t, app, db)
		run("learn one ID")
		checkDirectoryID(t, db, "u0000", "entryuuid:"+uuidOf(1))
		// u0001 may make API tokens
		var goneID int64
		if err := db.QueryRow(t.Context(), `SELECT id FROM accounts WHERE username = 'u0001'`).Scan(&goneID); err != nil {
			t.Fatal(err)
		}
		owner := app.login("olivia", ownerPassword, "192.0.2.209")
		owner.stepUp(ownerPassword)
		owner.do("PUT", fmt.Sprintf("/api/users/%d/system-role", goneID), map[string]any{"role": "system_admin"}).want(t, 200, "role")
		gone := app.client("192.0.2.210")
		gone.do("POST", "/api/auth/login", map[string]any{"username": "u0001", "password": dirPassword}).want(t, 200, "u0001 signs in")
		script := app.client("192.0.2.211")
		gone.stepUp(dirPassword)
		script.bearer = gone.do("POST", "/api/tokens", map[string]any{"name": "script", "permissions": []string{"account.view"}}).
			want(t, 201, "token").data()["token"].(string)
		directory.Remove(ownershipDN(1))
		if directory.Rename(ownershipDN(0), ownershipDN(1)) != 1 {
			t.Fatal("entry did not move")
		}
		if got := run("after the move"); len(got.Moved) != 0 || len(got.Waiting) != 1 || got.Waiting[0] != "u0001" {
			t.Fatalf("first run after the move: moved %v, waiting %v", got.Moved, got.Waiting)
		}
		if got := run("confirmed"); len(got.Disabled) != 1 || got.Disabled[0] != "u0001" {
			t.Fatalf("second run after the move: disabled %v", got.Disabled)
		}
		gone.do("GET", "/api/me", nil).want(t, 401, "the gone account's session")
		script.do("GET", "/api/me", nil).want(t, 401, "the gone account's token")
		checkDirectoryID(t, db, "u0001", "")
		checkDirectoryID(t, db, "u0000", "entryuuid:"+uuidOf(1))

		// The moved person's sign-in refuses the DN the other account has
		moved := app.client("192.0.2.212")
		if a := moved.do("POST", "/api/auth/login", map[string]any{"username": "u0000", "password": dirPassword}); a.status != 409 ||
			a.code() != "account_signs_in_otherwise" {
			t.Errorf("sign-in at a DN another account has: %d %s", a.status, a.raw)
		}
		var holders int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM accounts WHERE lower(external_id) = lower(?)`, ownershipDN(1)).Scan(&holders); err != nil || holders != 1 {
			t.Errorf("%d accounts hold one DN: %v", holders, err)
		}
	})
}

// Two directory accounts never hold one DN, whatever writes it.
func TestTwoDirectoryAccountsCannotHoldOneDN(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ownershipDirectory(t, db, 2)
		_, err := db.Exec(t.Context(), `UPDATE accounts SET external_id = ? WHERE username = 'u0000'`, strings.ToUpper(ownershipDN(1)))
		if err == nil {
			t.Fatal("a second account took a directory DN")
		}
	})
}

func TestDirectorySignInStoresASharedIDOnlyOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, directory := ownershipDirectory(t, db, 2)
		for index := range 3 {
			name := fmt.Sprintf("u%04d", index)
			directory.Put(person(ownershipDN(index), name, dirPassword, "entryUUID", uuidOf(1)))
			client := app.client(fmt.Sprintf("192.0.2.%d", 203+index))
			client.do("POST", "/api/auth/login", map[string]any{"username": name, "password": dirPassword}).want(t, 200, "sign in")
			if client.do("GET", "/api/me", nil).want(t, 200, "me").data()["username"] != name {
				t.Fatal("shared ID changed the signed-in account")
			}
		}
		checkDirectoryID(t, db, "u0000", "entryuuid:"+uuidOf(1))
		checkDirectoryID(t, db, "u0001", "")
		checkDirectoryID(t, db, "u0002", "")
	})
}

func TestSameDNRebindRefusesAnOwnedID(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, directory := ownershipDirectory(t, db, 2)
		directory.Put(person(ownershipDN(0), "u0000", "", "entryUUID", uuidOf(1)))
		directory.Put(person(ownershipDN(1), "u0001", "", "", ""))
		entryJob(t, app, db)("learn one ID")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET status = 'disabled' WHERE username = 'u0000'`); err != nil {
			t.Fatal(err)
		}
		sealer, err := auth.NewSealer("a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		bind := func(index int) (identity.Rebound, error) {
			directory.Put(person(ownershipDN(1), "u0001", "", "entryUUID", uuidOf(index)))
			return identity.BindEntry(t.Context(), db, sealer, "u0001", ownershipDN(1), auditlog.Actor{Via: auditlog.ViaLocal}, app.clock.Now())
		}
		if _, err := bind(1); !errors.Is(err, identity.ErrEntryTaken) {
			t.Error("rebind did not refuse the disabled account's ID")
		}
		checkDirectoryID(t, db, "u0001", "")
		if result, err := bind(2); err != nil || !result.Unchanged {
			t.Fatal("a free ID at the same DN should keep the entry")
		}
		checkDirectoryID(t, db, "u0001", "entryuuid:"+uuidOf(2))
	})
}

func TestDirectoryHoldBackCountsOnlyClearAnswers(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, directory := ownershipDirectory(t, db, 14)
		for index := 3; index < 14; index++ {
			directory.Put(person(ownershipDN(index), fmt.Sprintf("u%04d", index), "", "", ""))
		}
		directory.AnswerSearches(func(base string) int64 {
			if ldapSame(base, ownershipDN(6)) {
				return 10
			}
			for index := 7; index < 14; index++ {
				if ldapSame(base, ownershipDN(index)) {
					return 50
				}
			}
			return 0
		})
		run := entryJob(t, app, db)
		for range 2 {
			got := run("three of six clear answers are missing")
			if !got.Held || got.Accounts != 14 || got.Unchecked != 8 || len(got.Waiting)+len(got.Disabled) != 0 {
				t.Fatalf("expected hold at half of the clear answers: %+v", got)
			}
		}
		directory.AnswerSearches(nil)
		if got := run("three of fourteen are missing"); got.Held || got.Unchecked != 0 || len(got.Waiting) != 3 {
			t.Fatalf("expected the first confirmation after recovery: %+v", got)
		}
	})
}
