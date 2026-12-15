package console

import (
	"context"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
)

// An administrator signing in as someone shows in the log of that
// person's department, and only there (#1714).
func TestSignInAsShowsInTheMembersDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		sales, support := server.department(owner, "Sales"), server.department(owner, "Support")
		server.addUser(owner, "salesboss", sales, "manager")
		server.addUser(owner, "supportboss", support, "manager")
		member := server.addUser(owner, "lena", sales, "user")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": member, "reason": "Check her voicemail"}).want(t, 200, "sign in as")
		owner.do("POST", "/api/impersonation/extend", nil).want(t, 200, "extend")
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		for name, want := range map[string]int{"salesboss": 3, "supportboss": 0} {
			manager := server.login(name, name+"-password", "192.0.2.150")
			seen := 0
			for _, raw := range manager.do("GET", "/api/audit-log?action=impersonation.", nil).want(t, 200, "audit").items() {
				row := raw.(map[string]any)
				if row["target_id"] != member || row["department_id"] != sales {
					t.Errorf("%s saw %s for %v in %v", name, row["action"], row["target_id"], row["department_id"])
				}
				seen++
			}
			if seen != want {
				t.Errorf("%s saw %d sign-in-as entries, want %d", name, seen, want)
			}
		}
	})
}

// The directory check's entries about an account go to the account's
// departments (#1714).
func TestDirectoryCheckEntriesReachTheMembersDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		const ou = "ou=people,dc=fernhill,dc=test"
		app := newServer(t, db, nil)
		owner := app.setup()
		owner.stepUp(ownerPassword)
		directory, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(directory.Close)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, directory, map[string]any{"group_map": []any{}})).want(t, 200, "directory")
		directoryAccounts(t, db, app.clock.Now(), 2, func(int) string { return ou })
		sales := app.department(owner, "Sales")
		app.addUser(owner, "salesboss", sales, "manager")
		for _, name := range []string{"u0000", "u0001"} {
			var id int64
			if err := db.QueryRow(t.Context(), `SELECT id FROM accounts WHERE username = ?`, name).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if err := db.InTx(context.Background(), func(tx *store.Tx) error {
				return access.SetMembership(context.Background(), tx, id, mustID(t, sales), auth.RoleUser)
			}); err != nil {
				t.Fatal(err)
			}
		}
		directory.Put(person("uid=u0000,"+ou, "u0000", "", "entryUUID", uuidOf(1)))
		directory.Put(person("uid=u0001,"+ou, "u0001", "", "", ""))
		run := entryJob(t, app, db)
		run("learn the ID")
		directory.Rename("uid=u0000,"+ou, "uid=u0000,ou=staff,ou=people,dc=fernhill,dc=test")
		run("moved")
		directory.Remove("uid=u0001," + ou)
		run("gone")
		run("confirmed gone")
		manager := app.login("salesboss", "salesboss-password", "192.0.2.152")
		got := map[string]bool{}
		for _, raw := range manager.do("GET", "/api/audit-log?action=account.", nil).want(t, 200, "audit").items() {
			if row := raw.(map[string]any); strings.HasPrefix(row["action"].(string), "account.directory_entry_") {
				got[row["action"].(string)] = row["department_id"] == sales
			}
		}
		if !got["account.directory_entry_moved"] || !got["account.directory_entry_gone"] {
			t.Errorf("the manager sees %v of the directory check's entries", got)
		}
	})
}
