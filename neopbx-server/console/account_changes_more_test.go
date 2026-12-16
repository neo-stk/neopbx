package console

import (
	"context"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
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
				return access.SetMembership(context.Background(), tx, signinproof.ForTest(), id, mustID(t, sales), auth.RoleUser)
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

// Every directory entry about a member reaches its department, whichever
// of them writes it (#1714): the entry that came back, the gone entry of
// an account whose DN now holds another person's entry, and the moved
// entry a sign-in notices before the job. The manager reads who, what and
// when, but no address and no directory names (decision P151); the owner
// reads both.
func TestEveryDirectoryEntryAboutAMemberReachesItsDepartment(t *testing.T) {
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
		directoryAccounts(t, db, app.clock.Now(), 3, func(int) string { return ou })
		sales := app.department(owner, "Sales")
		app.addUser(owner, "salesboss", sales, "manager")
		for _, name := range []string{"u0000", "u0001", "u0002"} {
			var id int64
			if err := db.QueryRow(t.Context(), `SELECT id FROM accounts WHERE username = ?`, name).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if err := db.InTx(context.Background(), func(tx *store.Tx) error {
				return access.SetMembership(context.Background(), tx, signinproof.ForTest(), id, mustID(t, sales), auth.RoleUser)
			}); err != nil {
				t.Fatal(err)
			}
		}
		directory.Put(person("uid=u0000,"+ou, "u0000", "", "entryUUID", uuidOf(1)))
		directory.Put(person("uid=u0001,"+ou, "u0001", "", "", ""))
		directory.Put(person("uid=u0002,"+ou, "u0002", "u0002-pass", "entryUUID", uuidOf(2)))
		run := entryJob(t, app, db)
		run("learn the ids")
		// u0000's entry goes, the job disables it, then another person's
		// entry is made at its DN; u0001's entry goes and comes back
		directory.Remove("uid=u0000," + ou)
		directory.Remove("uid=u0001," + ou)
		run("gone")
		run("confirmed gone")
		directory.Put(person("uid=u0000,"+ou, "u0000", "", "entryUUID", uuidOf(9)))
		directory.Put(person("uid=u0001,"+ou, "u0001", "", "", ""))
		run("replaced and back")
		// u0002's entry moves and u0002 signs in before the job notices
		directory.Rename("uid=u0002,"+ou, "uid=u0002,ou=staff,"+ou)
		app.client("192.0.2.153").do("POST", "/api/auth/login", map[string]any{"username": "u0002", "password": "u0002-pass"}).want(t, 200, "u0002 signs in")

		seen := func(c *client) map[string]map[string]any {
			out := map[string]map[string]any{}
			for _, raw := range c.do("GET", "/api/audit-log?action=account.", nil).want(t, 200, "audit").items() {
				row := raw.(map[string]any)
				details, _ := row["details"].(map[string]any)
				key := row["action"].(string)
				if key == "account.directory_entry_gone" {
					key += "/" + details["reason"].(string)
				}
				if strings.HasPrefix(key, "account.directory_entry_") && row["department_id"] == sales {
					out[key] = row
				}
			}
			return out
		}
		manager := app.login("salesboss", "salesboss-password", "192.0.2.154")
		got := seen(manager)
		for _, want := range []string{"account.directory_entry_back", "account.directory_entry_gone/replaced", "account.directory_entry_moved"} {
			row, ok := got[want]
			if !ok {
				t.Errorf("the manager does not see %s: %v", want, got)
				continue
			}
			details, _ := row["details"].(map[string]any)
			for _, name := range []string{"dn", "previous_dn", "entry_id", "entry_id_now"} {
				if _, has := details[name]; has {
					t.Errorf("the manager reads %s in %s: %v", name, want, details)
				}
			}
			if row["ip"] != "" || details["username"] == nil {
				t.Errorf("the manager's %s: ip %q, details %v", want, row["ip"], details)
			}
		}
		if moved := seen(app.login("olivia", ownerPassword, "192.0.2.155"))["account.directory_entry_moved"]; moved == nil || moved["details"].(map[string]any)["dn"] == nil {
			t.Errorf("the owner does not read the DN of the moved entry: %v", moved)
		}
	})
}

// What a department's manager may not see in the audit list, the audit
// report and its export hide the same way (decision P151a): the address
// an administrator signed in as a member from.
func TestTheAuditReportAndItsExportHideWhatTheListHides(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		sales := server.department(owner, "Sales")
		server.addUser(owner, "salesboss", sales, "manager")
		member := server.addUser(owner, "lena", sales, "user")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": member, "reason": "Check her voicemail"}).want(t, 200, "sign in as")
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		query := "?action=impersonation&from=2026-06-01&to=2027-06-30&time_zone=UTC"
		addresses := func(c *client) []string {
			var out []string
			for _, raw := range c.do("GET", "/api/reports/audit"+query, nil).want(t, 200, "audit report").items() {
				out = append(out, raw.(map[string]any)["address"].(string))
			}
			return out
		}
		ownerAddresses := addresses(owner)
		if len(ownerAddresses) != 2 || ownerAddresses[0] == "" {
			t.Fatalf("the owner's report: %v", ownerAddresses)
		}
		manager := server.login("salesboss", "salesboss-password", "192.0.2.156")
		got := addresses(manager)
		if len(got) != 2 {
			t.Fatalf("the manager's report: %v", got)
		}
		for _, a := range got {
			if a != "" {
				t.Errorf("the manager's report shows the address %q", a)
			}
		}
		csv := manager.do("GET", "/api/reports/audit/export"+query, nil)
		if csv.status != 200 || !strings.Contains(string(csv.raw), "impersonation.started") {
			t.Fatalf("the manager's export: %d %s", csv.status, csv.raw)
		}
		if strings.Contains(string(csv.raw), ownerAddresses[0]) {
			t.Errorf("the manager's export shows the address %s:\n%s", ownerAddresses[0], csv.raw)
		}
	})
}
