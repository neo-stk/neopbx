package console

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"

	ldapv3 "github.com/go-ldap/ldap/v3"
)

const syncGroup = "cn=reception,ou=groups,dc=fernhill,dc=test"

// staff is an entry of a person for the sync.
func staff(uid, display, mail string, extra map[string][]string) fakeldap.Entry {
	attrs := map[string][]string{"uid": {uid}, "displayName": {display}, "mail": {mail}, "objectClass": {"person"}}
	for k, v := range extra {
		attrs[k] = v
	}
	return fakeldap.Entry{DN: "uid=" + uid + ",ou=people,dc=fernhill,dc=test", Password: uid + "-directory-pass", Attrs: attrs}
}

// syncRig is a server with a directory of four people, of whom Lea, Tom and
// Ida signed in.
type syncRig struct {
	s     *server
	owner *client
	dir   *fakeldap.Server
}

func newSyncRig(t *testing.T, db *store.DB, extra map[string]any) *syncRig {
	t.Helper()
	s := newServer(t, db, nil)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	d, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword},
		staff("lea", "Lea Brandt", "lea@fernhill.test", map[string][]string{"memberOf": {syncGroup}}),
		staff("tom", "Tom Berg", "tom@fernhill.test", nil), staff("ida", "Ida Falk", "ida@fernhill.test", nil),
		staff("zoe", "Zoe Lang", "zoe@fernhill.test", map[string][]string{"memberOf": {syncGroup}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, extra)).want(t, 200, "save")
	for i, uid := range []string{"lea", "tom", "ida"} {
		if got := signedInAs(t, s, fmt.Sprintf("192.0.2.%d", 150+i), uid, uid+"-directory-pass"); got != uid {
			t.Fatalf("%s signs in as %q", uid, got)
		}
	}
	return &syncRig{s: s, owner: owner, dir: d}
}

func (g *syncRig) sync(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	return g.owner.do("POST", "/api/settings/ldap/sync", body).want(t, 200, "sync").data()
}

func (g *syncRig) user(t *testing.T, username string) map[string]any {
	t.Helper()
	for _, raw := range g.owner.do("GET", "/api/users?q="+username, nil).want(t, 200, "users").items() {
		if u := raw.(map[string]any); u["username"] == username {
			return u
		}
	}
	return nil
}

func roleOf(u map[string]any) string {
	ms, _ := u["memberships"].([]any)
	if len(ms) != 1 {
		return fmt.Sprint(len(ms), " memberships")
	}
	return ms[0].(map[string]any)["role"].(string)
}

// expectSync checks the counts of a sync's answer.
func expectSync(t *testing.T, what string, got map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if n, ok := v.(int); ok {
			v = float64(n)
		}
		if got[k] != v {
			t.Errorf("%s: %s is %v, want %v (%v)", what, k, got[k], v, got)
		}
	}
}

// A sync brings names, addresses and roles of the directory's accounts up
// to date without a sign-in, makes accounts ahead of the first one only
// when that is on, and never touches a local account, not even one that
// has an entry's username. A dry run changes nothing (#182).
func TestTheDirectorySyncFollowsTheDirectory(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		g := newSyncRig(t, db, map[string]any{"attr_entry_id": "entryUUID"})
		g.dir.Put(staff("lea", "Lea Brandt-Holm", "lea.holm@fernhill.test", nil))
		// Not people, though the user filter finds them, and the owner's name
		g.dir.Put(staff("printer01", "Printer", "", map[string][]string{"objectClass": {"person", "computer"}}))
		g.dir.Put(staff("olivia", "Somebody Else", "else@fernhill.test", nil))

		expectSync(t, "dry run", g.sync(t, map[string]any{"dry_run": true}),
			map[string]any{"held": "", "people": 6, "accounts": 3, "missing": 0, "updated": 1, "roles": 1, "created": 0, "skipped": 0})
		if u := g.user(t, "lea"); u["last_name"] != "Brandt" || roleOf(u) != "receptionist" {
			t.Fatalf("a dry run changed lea: %v", u)
		}
		if v := g.owner.do("GET", "/api/settings/ldap", nil).data(); v["last_sync"] != nil || v["sync_hours"] != float64(0) || v["sync_create"] != false {
			t.Errorf("settings before the first sync: %v %v", v["last_sync"], v["sync_hours"])
		}

		expectSync(t, "sync", g.sync(t, nil), map[string]any{"updated": 1, "roles": 1, "created": 0})
		if u := g.user(t, "lea"); u["last_name"] != "Brandt-Holm" || u["email"] != "lea.holm@fernhill.test" || roleOf(u) != "user" {
			t.Errorf("lea after the sync: %v", u)
		}
		if actor, d := lastAudit(t, db, "account.directory_synced"); actor != "directory" || d["username"] != "lea" || fmt.Sprint(d["changed"]) != "[name email]" {
			t.Errorf("audit: %s %v", actor, d)
		}
		if u := g.user(t, "zoe"); u != nil {
			t.Errorf("zoe has an account: %v", u)
		}
		expectSync(t, "nothing new", g.sync(t, nil), map[string]any{"updated": 0, "roles": 0})

		g.owner.do("PATCH", "/api/settings/ldap", map[string]any{"sync_create": true}).want(t, 200, "make accounts")
		expectSync(t, "with accounts made", g.sync(t, nil), map[string]any{"created": 1, "skipped": 1, "updated": 0})
		if u := g.user(t, "zoe"); u == nil || u["identity_source"] != "ldap" || roleOf(u) != "receptionist" || u["last_sign_in_at"] != nil {
			t.Errorf("zoe ahead of her first sign-in: %v", u)
		}
		if g.user(t, "printer01") != nil {
			t.Error("a computer has an account")
		}
		if u := g.user(t, "olivia"); u["identity_source"] != "local" || u["first_name"] != "Olivia" || u["system_role"] != "owner" {
			t.Errorf("the sync touched the local owner: %v", u)
		}
		if actor, _ := lastAudit(t, db, "account.created_by_directory_sync"); actor != "directory" {
			t.Errorf("zoe was made by %s", actor)
		}
		if got := signedInAs(t, g.s, "192.0.2.160", "zoe", "zoe-directory-pass"); got != "zoe" {
			t.Errorf("zoe signs in as %q", got)
		}
	})
}

// A directory that is down, refuses the search, answers nobody, leaves out
// too many or would change the roles of too many changes nothing; an admin
// who saw how many roles change may let it.
func TestTheDirectorySyncHoldsBack(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		g := newSyncRig(t, db, map[string]any{"sync_create": true,
			"group_map": []map[string]any{{"group": "reception", "role": "receptionist", "department_id": defaultDepartmentID(t, db)}}})
		unchanged := func(what string) {
			t.Helper()
			if u := g.user(t, "tom"); u["last_name"] != "Berg" || u["status"] != "active" {
				t.Errorf("%s: tom is %v", what, u)
			}
			if g.user(t, "zoe") != nil {
				t.Errorf("%s: zoe has an account", what)
			}
			if u := g.user(t, "lea"); roleOf(u) != "receptionist" {
				t.Errorf("%s: lea is %s", what, roleOf(u))
			}
		}
		g.dir.Put(staff("tom", "Tom Changed", "tom@fernhill.test", nil))

		// Refused, and down for every search after the bind
		for _, code := range []int64{ldapv3.LDAPResultInsufficientAccessRights, ldapv3.LDAPResultBusy, ldapv3.LDAPResultSizeLimitExceeded} {
			g.dir.AnswerSearches(func(string) int64 { return code })
			if a := g.owner.do("POST", "/api/settings/ldap/sync", nil); a.status != 503 || a.code() != "directory_unavailable" {
				t.Errorf("the search answers %d: %d %s", code, a.status, a.raw)
			}
			unchanged(fmt.Sprint("search answers ", code))
		}
		if v := g.owner.do("GET", "/api/settings/ldap", nil).data()["last_sync"].(map[string]any); v["failed"] != true {
			t.Errorf("last sync after a failure: %v", v)
		}
		g.dir.AnswerSearches(nil)

		// Nobody, then too few, by a filter changed by mistake
		filter := func(f string) {
			t.Helper()
			g.owner.do("PATCH", "/api/settings/ldap", map[string]any{"user_filter": f}).want(t, 200, "filter "+f)
		}
		filter("(&(title=nobody)(uid={username}))")
		expectSync(t, "nobody", g.sync(t, nil), map[string]any{"held": "empty", "people": 0, "missing": 3})
		unchanged("nobody")
		filter("(&(uid=zoe)(uid={username}))")
		expectSync(t, "nobody with an account", g.sync(t, nil), map[string]any{"held": "missing", "people": 1, "missing": 3})
		unchanged("nobody with an account")
		var events int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM event_log WHERE code = 'accounts.directory_sync_held'`).Scan(&events); err != nil || events != 1 {
			t.Errorf("%d events for two syncs held back in a row (%v)", events, err)
		}
		filter("(&(objectClass=person)(uid={username}))")

		// The groups say something else of everybody
		g.owner.do("PATCH", "/api/settings/ldap", map[string]any{"sync_create": false, "group_map": []map[string]any{
			{"group": "reception", "role": "manager", "department_id": defaultDepartmentID(t, db)}}, "default_role": "group_admin"}).want(t, 200, "map")
		expectSync(t, "roles", g.sync(t, nil), map[string]any{"held": "roles", "roles": 3, "updated": 0})
		unchanged("roles")
		expectSync(t, "roles accepted", g.sync(t, map[string]any{"accept_role_changes": true}), map[string]any{"held": "", "roles": 3, "updated": 1})
		if u := g.user(t, "lea"); roleOf(u) != "manager" {
			t.Errorf("lea is %s", roleOf(u))
		}
	})
}

// The sync runs on its schedule, only a directory that can be listed can
// have one, and only a server's administrator starts one: nobody of a
// department, in one company or two.
func TestWhoAndWhenTheDirectorySyncs(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		g := newSyncRig(t, db, nil)
		sales := g.s.department(g.owner, "Sales")
		support := g.s.department(g.owner, "Support")
		g.s.addUser(g.owner, "mia", sales, "manager")
		g.s.addUser(g.owner, "una", support, "manager")
		mia, una := g.s.login("mia", "mia-password", "192.0.2.170"), g.s.login("una", "una-password", "192.0.2.171")
		mia.stepUp("mia-password")
		una.stepUp("una-password")
		check := func(stage string) {
			t.Helper()
			for name, c := range map[string]*client{"mia": mia, "una": una} {
				if a := c.do("POST", "/api/settings/ldap/sync", nil); a.status != 403 {
					t.Errorf("%s: %s starts a sync: %d %s", stage, name, a.status, a.raw)
				}
			}
		}
		check("one company")
		g.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode on")
		check("two companies")
		fresh := g.s.login("olivia", ownerPassword, "192.0.2.172")
		if a := fresh.do("POST", "/api/settings/ldap/sync", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without a step-up: %d %s", a.status, a.raw)
		}
		for _, bad := range []struct {
			body map[string]any
			code string
		}{
			{map[string]any{"sync_hours": 169}, "directory_sync_hours_invalid"},
			{map[string]any{"sync_hours": -1}, "directory_sync_hours_invalid"},
			{map[string]any{"sync_hours": 6, "direct_bind_dn": "uid={username},ou=people,dc=fernhill,dc=test"}, "directory_sync_needs_search"},
		} {
			if a := g.owner.do("PATCH", "/api/settings/ldap", bad.body); a.status != 400 || a.code() != bad.code {
				t.Errorf("%v: %d %s", bad.body, a.status, a.raw)
			}
		}

		svc := identityService(t, g.s)
		due := func(want bool, what string) {
			t.Helper()
			if got, err := svc.SyncDue(t.Context()); err != nil || got != want {
				t.Errorf("%s: due %v (%v)", what, got, err)
			}
		}
		due(false, "off")
		g.owner.do("PATCH", "/api/settings/ldap", map[string]any{"sync_hours": 6}).want(t, 200, "every six hours")
		due(true, "never ran")
		g.sync(t, nil)
		due(false, "just ran")
		g.s.clock.Add(6 * time.Hour)
		due(true, "six hours later")
		g.dir.Close()
		if _, err := svc.SyncDirectory(t.Context(), identity.SyncRun{}); err == nil || !strings.Contains(err.Error(), ldap.ErrDirectory.Error()) {
			t.Errorf("a directory that is down: %v", err)
		}
		due(true, "a sync the directory did not answer")
	})
}

// defaultDepartmentID is the default department's id as the API writes it.
func defaultDepartmentID(t *testing.T, db *store.DB) string {
	t.Helper()
	var id int64
	if err := db.QueryRow(t.Context(), `SELECT id FROM departments WHERE is_default = 1`).Scan(&id); err != nil {
		// Before the setup there is none: directorySettings' own map counts
		return "1"
	}
	return fmt.Sprint(id)
}
