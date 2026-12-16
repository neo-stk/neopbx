package console

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func sessionUsernames(t *testing.T, items []any) []string {
	t.Helper()
	out := make([]string, 0, len(items))
	for _, raw := range items {
		m := raw.(map[string]any)
		out = append(out, m["username"].(string))
	}
	slices.Sort(out)
	return out
}

// sessionPages reads GET /api/sessions one session per page, so the
// database's filter must be right on its own: a row it lets through that
// the check of the page hides takes a page and leaves it empty. It
// fails when a page holds anything but one session or the total differs
// from the number of sessions.
func sessionPages(t *testing.T, c *client) []string {
	t.Helper()
	first := c.do("GET", "/api/sessions?limit=1", nil).want(t, 200, "sessions page 1").data()
	total := int(first["total"].(float64))
	var all []any
	for i := 0; i < total; i++ {
		page := c.do("GET", fmt.Sprintf("/api/sessions?limit=1&offset=%d", i), nil).want(t, 200, "sessions page").data()
		items := page["items"].([]any)
		if len(items) != 1 || int(page["total"].(float64)) != total {
			t.Fatalf("sessions page %d of %d: %v", i+1, total, page)
		}
		all = append(all, items...)
	}
	return sessionUsernames(t, all)
}

func TestActiveSessionsTwoDepartments(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		// a system role changes after a step-up (P151c)
		owner.stepUp(ownerPassword)
		d1 := defaultDepartment(t, owner)
		d2 := owner.do("POST", "/api/departments", map[string]any{"name": "Sales"}).want(t, 201, "dept sales").data()["id"].(string)
		d3 := owner.do("POST", "/api/departments", map[string]any{"name": "Support"}).want(t, 201, "dept support").data()["id"].(string)

		// Accounts across departments and roles
		sysID := s.addUser(owner, "sam_admin", d1, "user")
		owner.do("PUT", "/api/users/"+sysID+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "sysadmin")
		s.addUser(owner, "mia_sales_mgr", d2, "manager")
		s.addUser(owner, "max_sales_mgr", d2, "manager")
		ulfID := s.addUser(owner, "ulf_sales", d2, "user")
		s.addUser(owner, "oskar_support", d3, "user")
		beaID := s.addUser(owner, "bea_both", d2, "user")
		owner.do("PUT", "/api/departments/"+d3+"/members/"+beaID, map[string]any{"role": "user"}).want(t, 200, "bea support")

		// Sign everyone in so every account holds an active session
		sys := s.login("sam_admin", "sam_admin-password", "192.0.2.10")
		mgr := s.login("mia_sales_mgr", "mia_sales_mgr-password", "192.0.2.11")
		_ = s.login("max_sales_mgr", "max_sales_mgr-password", "192.0.2.12")
		ulf := s.login("ulf_sales", "ulf_sales-password", "192.0.2.13")
		_ = s.login("oskar_support", "oskar_support-password", "192.0.2.14")
		_ = s.login("bea_both", "bea_both-password", "192.0.2.15")

		// Plain user is refused
		ulf.do("GET", "/api/sessions", nil).want(t, 403, "plain user refused")

		// Sales manager sees only own session and Sales-only lower-ranked user;
		// never Support user, multi-department user, peer manager, system admin or owner.
		mgrRes := mgr.do("GET", "/api/sessions", nil).want(t, 200, "manager sessions")
		gotMgr := sessionUsernames(t, mgrRes.items())
		wantMgr := []string{"mia_sales_mgr", "ulf_sales"}
		if !slices.Equal(gotMgr, wantMgr) {
			t.Fatalf("manager sessions = %v, want %v", gotMgr, wantMgr)
		}
		if paged := sessionPages(t, mgr); !slices.Equal(paged, wantMgr) {
			t.Fatalf("manager sessions page by page = %v, want %v", paged, wantMgr)
		}
		for _, raw := range mgrRes.items() {
			m := raw.(map[string]any)
			if m["username"] == "mia_sales_mgr" && (m["current"] != true || m["can_end"] != false) {
				t.Errorf("manager own current session flags: %v", m)
			}
			if m["username"] == "ulf_sales" && (m["current"] != false || m["can_end"] != true) {
				t.Errorf("manager target session flags: %v", m)
			}
		}

		// System admin sees own session and all non-owner, lower-ranked accounts, never owner.
		sysRes := sys.do("GET", "/api/sessions", nil).want(t, 200, "sysadmin sessions")
		gotSys := sessionUsernames(t, sysRes.items())
		wantSys := []string{"bea_both", "max_sales_mgr", "mia_sales_mgr", "oskar_support", "sam_admin", "ulf_sales"}
		if !slices.Equal(gotSys, wantSys) {
			t.Fatalf("system admin sessions = %v, want %v", gotSys, wantSys)
		}
		if paged := sessionPages(t, sys); !slices.Equal(paged, wantSys) {
			t.Fatalf("system admin sessions page by page = %v, want %v", paged, wantSys)
		}

		// Owner sees every active session across every department.
		ownRes := owner.do("GET", "/api/sessions", nil).want(t, 200, "owner sessions")
		gotOwn := sessionUsernames(t, ownRes.items())
		if len(gotOwn) != 7 || ownRes.data()["total"] != float64(7) {
			t.Fatalf("owner sessions = %v (len %d), want 7", gotOwn, len(gotOwn))
		}

		// A disabled account's session that is still in the table counts
		// for nobody, not even on a page of its own.
		if _, err := db.Exec(context.Background(), `UPDATE accounts SET status = 'disabled' WHERE username = 'bea_both'`); err != nil {
			t.Fatal(err)
		}
		if paged := sessionPages(t, sys); !slices.Equal(paged, []string{"max_sales_mgr", "mia_sales_mgr", "oskar_support", "sam_admin", "ulf_sales"}) {
			t.Fatalf("system admin sessions with bea disabled = %v", paged)
		}
		if _, err := db.Exec(context.Background(), `UPDATE accounts SET status = 'active' WHERE username = 'bea_both'`); err != nil {
			t.Fatal(err)
		}

		// Ending ulf's session removes it from /api/sessions
		var ulfSID string
		for _, raw := range mgrRes.items() {
			m := raw.(map[string]any)
			if m["account_id"] == ulfID {
				ulfSID = m["id"].(string)
			}
		}
		if ulfSID == "" {
			t.Fatal("ulf session id not found")
		}
		mgr.do("DELETE", "/api/users/"+ulfID+"/sessions/"+ulfSID, nil).want(t, 200, "end ulf session")
		after := sessionUsernames(t, mgr.do("GET", "/api/sessions", nil).want(t, 200, "after end").items())
		if !slices.Equal(after, []string{"mia_sales_mgr"}) {
			t.Fatalf("manager sessions after ending ulf = %v, want [mia_sales_mgr]", after)
		}
	})
}

func TestActiveSessionsMultiCompanyIsolation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		ctx := context.Background()
		if err := db.InTx(ctx, func(tx *store.Tx) error { return access.SetMultiCompany(ctx, tx, true) }); err != nil {
			t.Fatal(err)
		}

		c1 := owner.do("POST", "/api/departments", map[string]any{"name": "Company A"}).want(t, 201, "company a").data()["id"].(string)
		c2 := owner.do("POST", "/api/departments", map[string]any{"name": "Company B"}).want(t, 201, "company b").data()["id"].(string)

		s.addUser(owner, "mgr_a", c1, "manager")
		s.addUser(owner, "user_a", c1, "user")
		s.addUser(owner, "mgr_b", c2, "manager")
		s.addUser(owner, "user_b", c2, "user")

		mgrA := s.login("mgr_a", "mgr_a-password", "192.0.2.21")
		_ = s.login("user_a", "user_a-password", "192.0.2.22")
		mgrB := s.login("mgr_b", "mgr_b-password", "192.0.2.23")
		_ = s.login("user_b", "user_b-password", "192.0.2.24")

		gotA := sessionUsernames(t, mgrA.do("GET", "/api/sessions", nil).want(t, 200, "company a").items())
		if !slices.Equal(gotA, []string{"mgr_a", "user_a"}) {
			t.Fatalf("company A manager sessions = %v, want [mgr_a user_a]", gotA)
		}
		if paged := sessionPages(t, mgrA); !slices.Equal(paged, gotA) {
			t.Fatalf("company A manager sessions page by page = %v", paged)
		}

		gotB := sessionUsernames(t, mgrB.do("GET", "/api/sessions", nil).want(t, 200, "company b").items())
		if !slices.Equal(gotB, []string{"mgr_b", "user_b"}) {
			t.Fatalf("company B manager sessions = %v, want [mgr_b user_b]", gotB)
		}
		if paged := sessionPages(t, mgrB); !slices.Equal(paged, gotB) {
			t.Fatalf("company B manager sessions page by page = %v", paged)
		}
	})
}

func TestActiveSessionsNeedAccountView(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := owner.do("POST", "/api/departments", map[string]any{"name": "Sales"}).want(t, 201, "dept sales").data()["id"].(string)
		owner.do("POST", "/api/roles", map[string]any{
			"key": "sessions_only", "name": "Sessions only", "base_role": "manager",
			"permissions": []string{"account.sessions"},
		}).want(t, 201, "sessions_only role")
		s.addUser(owner, "nadia_sessions", sales, "sessions_only")
		ulfID := s.addUser(owner, "ulf_sales", sales, "user")
		nadia := s.login("nadia_sessions", "nadia_sessions-password", "192.0.2.31")
		_ = s.login("ulf_sales", "ulf_sales-password", "192.0.2.32")

		// The per-account list hides an account the caller may not view.
		nadia.do("GET", "/api/users/"+ulfID+"/sessions", nil).want(t, 404, "per-account list without account.view")
		// The list across accounts shows no more than the per-account list would.
		got := sessionUsernames(t, nadia.do("GET", "/api/sessions", nil).want(t, 200, "sessions only").items())
		if !slices.Equal(got, []string{"nadia_sessions"}) {
			t.Fatalf("sessions without account.view = %v, want [nadia_sessions]", got)
		}
		if paged := sessionPages(t, nadia); !slices.Equal(paged, got) {
			t.Fatalf("sessions without account.view page by page = %v", paged)
		}
	})
}

// The accounts of a page are checked again with their grants after the
// database picked the page, so a session the database lets through by
// mistake stays hidden. Here the account changes between the two (as an
// edit at that moment would): the database's rule saw it as manageable,
// the check of the page no longer does. sessionPages proves the
// database's rule on its own; this proves the check of the page.
func TestActiveSessionsCheckEachAccountOfThePageAgain(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		lab := s.department(owner, "Lab")
		owner.do("POST", "/api/roles", map[string]any{
			"key": "sessions_only", "name": "Sessions only", "base_role": "manager",
			"permissions": []string{"account.sessions"},
		}).want(t, 201, "sessions_only role")
		miaID := parseInt64(t, s.addUser(owner, "mia_sales_mgr", sales, "manager"))
		ulf := parseInt64(t, s.addUser(owner, "ulf_sales", sales, "user"))
		// In Lab mia may end sessions but not view accounts
		if _, err := db.Exec(context.Background(), `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'sessions_only', ?)`,
			miaID, parseInt64(t, lab), store.TimeValue(s.clock.Now())); err != nil {
			t.Fatal(err)
		}
		mia := s.login("mia_sales_mgr", "mia_sales_mgr-password", "192.0.2.41")
		_ = s.login("ulf_sales", "ulf_sales-password", "192.0.2.42")
		both := []string{"mia_sales_mgr", "ulf_sales"}
		if got := sessionUsernames(t, mia.do("GET", "/api/sessions", nil).want(t, 200, "sessions").items()); !slices.Equal(got, both) {
			t.Fatalf("sessions = %v, want %v", got, both)
		}
		ctx := context.Background()
		var armed atomic.Pointer[string]
		restore := db.SetQueryHook(func(qctx context.Context, q string) {
			// The read of the page's accounts, after the page's query
			if authn.FromContext(qctx) == nil || !strings.HasPrefix(q, "SELECT id, username") || !strings.Contains(q, "WHERE id IN") {
				return
			}
			if change := armed.Swap(nil); change != nil {
				if _, err := db.Exec(ctx, *change, ulf); err != nil {
					t.Error(err)
				}
			}
		})
		defer restore()
		for _, c := range []struct{ name, change, undo string }{
			{"promoted", `UPDATE accounts SET system_role = 'system_admin' WHERE id = ?`, `UPDATE accounts SET system_role = '' WHERE id = ?`},
			{"disabled", `UPDATE accounts SET status = 'disabled' WHERE id = ?`, `UPDATE accounts SET status = 'active' WHERE id = ?`},
			{"moved", `UPDATE memberships SET department_id = ` + support + ` WHERE account_id = ?`,
				`UPDATE memberships SET department_id = ` + sales + ` WHERE account_id = ?`},
			// Only account.view keeps this one out
			{"moved where mia may not view", `UPDATE memberships SET department_id = ` + lab + ` WHERE account_id = ?`,
				`UPDATE memberships SET department_id = ` + sales + ` WHERE account_id = ?`},
		} {
			armed.Store(&c.change)
			a := mia.do("GET", "/api/sessions", nil).want(t, 200, c.name)
			if armed.Load() != nil {
				t.Fatalf("%s: the page's accounts were never read", c.name)
			}
			if got := sessionUsernames(t, a.items()); !slices.Equal(got, []string{"mia_sales_mgr"}) || a.data()["total"] != float64(1) {
				t.Errorf("%s between the page and its check: %v, total %v", c.name, got, a.data()["total"])
			}
			if _, err := db.Exec(ctx, c.undo, ulf); err != nil {
				t.Fatal(err)
			}
			if got := sessionUsernames(t, mia.do("GET", "/api/sessions", nil).want(t, 200, "undone").items()); !slices.Equal(got, both) {
				t.Fatalf("%s undone: %v", c.name, got)
			}
		}
	})
}
