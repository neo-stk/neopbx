package console

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"image/color"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestAccountChangesReachOnlyTheMembersDepartments(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServer(t, db, nil)
				owner := server.setup()
				owner.stepUp(ownerPassword)
				if mode == "companies" {
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				type group struct{ dept, manager, member, session string }
				var groups []group
				for _, name := range []string{"sales", "support"} {
					dept := server.department(owner, name)
					server.addUser(owner, name, dept, "manager")
					username := name + "user"
					id := server.addUser(owner, username, dept, "user")
					path := "/api/users/" + id
					server.login(username, username+"-password", "192.0.2.65")
					session := owner.do("GET", path+"/sessions", nil).want(t, 200, "sessions").items()[0].(map[string]any)["id"].(string)
					groups = append(groups, group{dept, name, id, session})
					owner.do("DELETE", path+"/sessions/"+session, nil).want(t, 200, "end one session")
					owner.do("DELETE", path+"/sessions", nil).want(t, 200, "end all sessions")
					owner.do("PATCH", path, map[string]any{"email": username + "@example.org", "email_confirmed": false}).want(t, 200, "edit")
					owner.do("POST", "/api/users/email-confirmations", map[string]any{"user_ids": []string{id}}).want(t, 200, "confirm")
					upload(owner, path+"/avatar", colourField(t, color.NRGBA{G: 200, A: 255}, 40)).want(t, 200, "picture")
					owner.do("DELETE", path+"/avatar", nil).want(t, 200, "remove picture")
					owner.do("POST", path+"/password-link", nil).want(t, 201, "link")
					owner.do("DELETE", path+"/second-factor", nil).want(t, 200, "second factor")
					owner.do("PUT", path+"/panel-access", map[string]any{"sections": map[string]string{"users": "read"}}).want(t, 200, "panel access")
					owner.do("POST", path+"/disable", nil).want(t, 200, "disable")
					owner.do("POST", path+"/enable", nil).want(t, 200, "enable")
					owner.do("PUT", path+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "assign role")
					owner.do("DELETE", path, nil).want(t, 200, "delete")
				}
				for _, own := range groups {
					manager := server.login(own.manager, own.manager+"-password", "192.0.2.66")
					want := map[string]int{"account.updated": 2, "account.disabled": 1, "account.enabled": 1, "account.deleted": 1,
						"account.system_role_changed": 1, "account.password_link_created": 1, "account.second_factor_removed": 1,
						"account.panel_access_changed": 1, "account.sessions_ended": 1, "session.ended": 1,
						"account.picture_set": 1, "account.picture_removed": 1}
					for _, raw := range manager.do("GET", "/api/audit-log", nil).want(t, 200, "audit").items() {
						row := raw.(map[string]any)
						action := row["action"].(string)
						if _, ok := want[action]; !ok {
							continue
						}
						target := own.member
						if action == "session.ended" {
							target = own.session
						}
						if row["department_id"] != own.dept || row["target_id"] != target {
							t.Errorf("%s saw %s for %v in %v", own.manager, action, row["target_id"], row["department_id"])
						}
						want[action]--
					}
					for action, missing := range want {
						if missing != 0 {
							t.Errorf("%s: %d missing entries for %s", own.manager, missing, action)
						}
					}
				}
			})
		})
	}
}

func TestAuditUsesEveryMembershipBeforeDelete(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		sales := server.department(owner, "Sales")
		support := server.department(owner, "Support")
		member := server.addUser(owner, "shared", sales, "user")
		owner.do("PUT", "/api/departments/"+support+"/members/"+member, map[string]any{"role": "user"}).want(t, 200, "second membership")
		owner.do("DELETE", "/api/users/"+member, nil).want(t, 200, "delete")
		entries := owner.do("GET", "/api/audit-log?action=account.deleted", nil).want(t, 200, "audit").items()
		seen := map[any]bool{}
		for _, raw := range entries {
			seen[raw.(map[string]any)["department_id"]] = true
		}
		if len(entries) != 2 || !seen[sales] || !seen[support] {
			t.Errorf("deletion departments: %v", seen)
		}
	})
}

func TestConcurrentOwnerChangesKeepAnActiveOwner(t *testing.T) {
	for _, change := range []string{"disable", "demote", "delete"} {
		t.Run(change, func(t *testing.T) {
			db := storetest.PostgresMigrated(t)
			server := newServer(t, db, nil)
			owner := server.setup()
			// a system role changes after a step-up (P151c)
			owner.stepUp(ownerPassword)
			first := mustID(t, owner.do("GET", "/api/me", nil).data()["id"].(string))
			secondID := server.addUser(owner, "otto", "", "user")
			owner.do("PUT", "/api/users/"+secondID+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "second owner")
			second := mustID(t, secondID)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			result := make(chan error, 1)
			err := db.InTx(ctx, func(tx *store.Tx) error {
				if err := lifecycle.Disable(ctx, tx, signinproof.ForTest(), first, time.Now()); err != nil {
					return err
				}
				pid := make(chan int, 1)
				go func() {
					result <- db.InTx(ctx, func(other *store.Tx) error {
						var backend int
						if err := other.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&backend); err != nil {
							return err
						}
						pid <- backend
						switch change {
						case "demote":
							return lifecycle.SetSystemRole(ctx, other, signinproof.ForTest(), second, "", time.Now())
						case "delete":
							return lifecycle.Delete(ctx, other, signinproof.ForTest(), second)
						default:
							return lifecycle.Disable(ctx, other, signinproof.ForTest(), second, time.Now())
						}
					})
				}()
				var backend int
				for {
					select {
					case backend = <-pid:
					case err := <-result:
						result <- err
						return nil
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(5 * time.Millisecond):
						var waiting bool
						if err := tx.QueryRow(ctx, `SELECT pg_backend_pid() = ANY(pg_blocking_pids(?))`, backend).Scan(&waiting); err != nil || waiting {
							return err
						}
					}
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := <-result; !errors.Is(err, lifecycle.ErrLastOwner) {
				t.Errorf("second change: %v, want last owner refusal", err)
			}
			var active int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE status = 'active' AND system_role = 'owner'`).Scan(&active); err != nil || active != 1 {
				t.Fatalf("%d active owners: %v", active, err)
			}
		})
	}
}
