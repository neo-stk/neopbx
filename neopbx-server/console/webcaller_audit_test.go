package console

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/sipws"
	"strconv"
)

func TestWebCallerAuditFollowsTheExtension(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServer(t, db, nil)
				owner := server.setup()
				if mode == "companies" {
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				type group struct{ name, number, department, account, device, app string }
				groups := []group{{name: "sales", number: "201"}, {name: "support", number: "301"}}
				for index := range groups {
					team := &groups[index]
					team.department = server.department(owner, team.name)
					server.addUser(owner, team.name, team.department, "manager")
					username := team.name + "user"
					team.account = server.addUser(owner, username, team.department, "user")
					owner.do("POST", "/api/extensions", map[string]any{"number": team.number, "name": username,
						"department_id": team.department, "account_id": team.account}).want(t, 201, "extension")
					person := server.login(username, username+"-password", "192.0.2.61")
					for range 2 {
						reply := person.do("POST", "/api/webcaller/credentials", map[string]any{"client_id": team.name + "-browser-00001"})
						if reply.status != 200 {
							t.Fatalf("%s browser: %d %s", team.name, reply.status, reply.code())
						}
						team.device = reply.data()["device_id"].(string)
					}
					app := newPhoneApp(server)
					pair := passwordTokens(t, app.request("POST", "/api/app/sign-in/password", "", "", map[string]any{
						"username": username, "password": username + "-password", "install": map[string]string{"name": "Phone", "kind": "mobile"},
					}))
					team.app = app.request("POST", "/api/app/sip-credentials", pair.AccessToken, "", nil).want(t, 200, "app").data()["device_id"].(string)
				}
				for _, team := range groups {
					manager := server.login(team.name, team.name+"-password", "192.0.2.62")
					for action, devices := range map[string][]string{
						"device.client_added":                {team.device, team.app},
						"webcaller.credentials_issued":       {team.device},
						"app_session.sip_credentials_issued": {team.app},
					} {
						rows := manager.do("GET", "/api/audit-log?action="+action, nil).want(t, 200, "audit").items()
						if len(rows) != len(devices) {
							t.Errorf("%s saw %d entries for %s, want %d", team.name, len(rows), action, len(devices))
							continue
						}
						for _, raw := range rows {
							row := raw.(map[string]any)
							if row["department_id"] != team.department || row["actor_id"] != team.account || !slices.Contains(devices, row["target_id"].(string)) || row["target_type"] != "device" {
								t.Errorf("%s saw %s for device %v of %v in %v", team.name, action, row["target_id"], row["actor_id"], row["department_id"])
							}
						}
					}
				}
			})
		})
	}
}

func TestWebCallerRollsBackWhenTheAuditFails(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		account := server.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": account}).want(t, 201, "extension")
		person := server.login("ben", "ben-password", "192.0.2.63")
		refuse := `CREATE TRIGGER reject_browser_audit BEFORE INSERT ON audit_log WHEN NEW.action = 'webcaller.credentials_issued'
			BEGIN SELECT RAISE(FAIL, 'reject_browser_audit'); END`
		if db.Dialect() == store.Postgres {
			refuse = `ALTER TABLE audit_log ADD CONSTRAINT reject_browser_audit CHECK (action <> 'webcaller.credentials_issued')`
		}
		if _, err := db.Exec(t.Context(), refuse); err != nil {
			t.Fatal(err)
		}
		// An audit entry written beside the device's transaction instead of
		// in it would wait for that transaction on SQLite: the deadline ends
		// such a wait, and the time it took shows it
		person.deadline = 20 * time.Second
		start := time.Now()
		reply := person.do("POST", "/api/webcaller/credentials", map[string]any{"client_id": "office-browser-00001"})
		if took := time.Since(start); took > 10*time.Second {
			t.Fatalf("the request waited %s for its own transaction", took.Round(time.Second))
		}
		if reply.status != 500 {
			t.Fatalf("audit refused: got %d, want 500", reply.status)
		}
		var devices, entries int
		if err := db.QueryRow(t.Context(), `SELECT (SELECT COUNT(*) FROM devices WHERE kind = 'web'),
			(SELECT COUNT(*) FROM audit_log WHERE action = 'device.client_added')`).Scan(&devices, &entries); err != nil {
			t.Fatal(err)
		}
		if devices != 0 || entries != 0 {
			t.Errorf("failed audit left %d devices and %d entries", devices, entries)
		}
	})
}

// The web caller's devices work for a caller that writes no audit entry.
func TestWebDevicesIssueWithoutAnAuditFunction(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		calls, err := calling.New(db, "a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		server := newServerWith(t, db, nil, func(o *Options) { o.Calling = calls })
		owner := server.setup()
		account := server.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": account}).want(t, 201, "extension")
		id, err := strconv.ParseInt(account, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		c, err := webDevices{s: calls}.Issue(t.Context(), id, sipws.Client{ID: "office-browser-00001", Kind: "web"}, nil)
		if err != nil || !c.Created || c.Password == "" {
			t.Fatalf("issue without an audit function: %+v, %v", c, err)
		}
	})
}
