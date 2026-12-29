package access

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// world is a server with three departments and accounts in them.
type world struct {
	t   *testing.T
	db  *store.DB
	ctx context.Context
	d1  int64 // the default department
	d2  int64
	d3  int64
}

func newWorld(t *testing.T, db *store.DB) *world {
	t.Helper()
	ctx := context.Background()
	w := &world{t: t, db: db, ctx: ctx}
	var err error
	if w.d1, err = DefaultDepartment(ctx, db); err != nil {
		t.Fatal(err)
	}
	w.d2 = w.department("Sales")
	w.d3 = w.department("Support")
	return w
}

func (w *world) department(name string) int64 {
	w.t.Helper()
	var id int64
	err := w.db.InTx(w.ctx, func(tx *store.Tx) error {
		var err error
		id, err = CreateDepartment(w.ctx, tx, Department{Name: name})
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return id
}

// account adds an account with a system role and memberships.
func (w *world) account(name, systemRole string, roles map[int64]string) int64 {
	w.t.Helper()
	now := store.TimeValue(time.Now())
	id, err := w.db.Insert(w.ctx, `INSERT INTO accounts (username, system_role, created_at, updated_at) VALUES (?, ?, ?, ?)`, name, systemRole, now, now)
	if err != nil {
		w.t.Fatal(err)
	}
	for d, role := range roles {
		if err := w.db.InTx(w.ctx, func(tx *store.Tx) error { return SetMembership(w.ctx, tx, signinproof.ForTest(), id, d, role) }); err != nil {
			w.t.Fatal(err)
		}
	}
	return id
}

func (w *world) grants(id int64) *Grants {
	w.t.Helper()
	g, err := Load(w.ctx, w.db, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return g
}

func (w *world) tx(fn func(tx *store.Tx) error) error { return w.db.InTx(w.ctx, fn) }

func TestScopesFollowMemberships(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		owner := w.grants(w.account("olivia", auth.RoleOwner, nil))
		admin := w.grants(w.account("sam", auth.RoleSystemAdmin, nil))
		mgr := w.grants(w.account("mia", "", map[int64]string{w.d2: auth.RoleManager, w.d3: auth.RoleUser}))
		user := w.grants(w.account("ulf", "", map[int64]string{w.d2: auth.RoleUser}))

		if s := owner.Scope("recording.view"); !s.All {
			t.Errorf("owner: %+v", s)
		}
		if s := admin.Scope("account.view"); !s.All {
			t.Errorf("system admin: %+v", s)
		}
		if admin.Has("recording.view") || admin.Has("call.listen") {
			t.Error("system admin hears recordings by default")
		}
		if s := mgr.Scope("account.view"); s.All || !slices.Equal(s.IDs, []int64{w.d2}) {
			t.Errorf("manager of d2 sees accounts in %+v", s)
		}
		if mgr.HasIn("account.edit", w.d3) || mgr.HasIn("account.edit", w.d1) {
			t.Error("the manager acts outside its department")
		}
		if !mgr.HasIn("account.edit", w.d2) {
			t.Error("the manager cannot act in its department")
		}
		if s := mgr.Scope("presence.view"); !slices.Equal(s.IDs, []int64{w.d2, w.d3}) {
			t.Errorf("presence of the manager: %+v", s)
		}
		if s := user.Scope("account.view"); !s.None() {
			t.Errorf("a user sees accounts: %+v", s)
		}
		for _, p := range []string{"server.config", "department.create", "role.edit", "trunk.edit", "metrics.view"} {
			if mgr.Has(p) {
				t.Errorf("a department role holds the system permission %s", p)
			}
		}
		if cond, args := mgr.Scope("account.view").SQL("x.department_id"); cond != "x.department_id IN (?)" || args[0] != w.d2 {
			t.Errorf("SQL %q %v", cond, args)
		}
		if cond, _ := user.Scope("account.view").SQL("x"); cond != "1=0" {
			t.Errorf("SQL of none: %q", cond)
		}
		if cond, _ := owner.Scope("account.view").SQL("x"); cond != "1=1" {
			t.Errorf("SQL of all: %q", cond)
		}
		list, total, err := ListDepartments(w.ctx, db, mgr.Scope("department.view"), 50, 0)
		if err != nil || total != 1 || len(list) != 1 || list[0].ID != w.d2 {
			t.Errorf("departments of the manager: %d %v", total, err)
		}
		list, total, _ = ListDepartments(w.ctx, db, owner.Scope("department.view"), 50, 0)
		if total != 3 || len(list) != 3 {
			t.Errorf("departments of the owner: %d", total)
		}
	})
}

func TestASystemPermissionInADepartmentRowCountsForNothing(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		id := w.account("mia", "", map[int64]string{w.d1: auth.RoleManager})
		if _, err := db.Exec(w.ctx, `INSERT INTO role_permissions (role, permission, granted) VALUES ('manager', 'server.config', 1)`); err != nil {
			t.Fatal(err)
		}
		if w.grants(id).Has("server.config") {
			t.Error("a row gave a department role a system permission")
		}
		info, _, _ := FindRole(w.ctx, db, auth.RoleManager)
		if err := w.tx(func(tx *store.Tx) error {
			return SetRolePermissions(w.ctx, tx, signinproof.ForTest(), info, []string{"server.config"})
		}); !errors.Is(err, ErrAboveCeiling) {
			t.Errorf("setting it: %v", err)
		}
	})
}

func TestOverridesStayUnderTheCeiling(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		user := w.account("ulf", "", map[int64]string{w.d1: auth.RoleUser})
		mgr := w.account("mia", "", map[int64]string{w.d1: auth.RoleManager})
		info, _, _ := FindRole(w.ctx, db, auth.RoleUser)
		if err := w.tx(func(tx *store.Tx) error {
			return SetRolePermissions(w.ctx, tx, signinproof.ForTest(), info, []string{"presence.view", "call.view"})
		}); err != nil {
			t.Fatal(err)
		}
		g := w.grants(user)
		if !g.Has("call.view") || g.Has("phonebook.view") {
			t.Errorf("user after overrides: %v", g.Permissions())
		}
		if err := w.tx(func(tx *store.Tx) error {
			return SetRolePermissions(w.ctx, tx, signinproof.ForTest(), info, []string{"account.edit"})
		}); !errors.Is(err, ErrAboveCeiling) {
			t.Errorf("account.edit for users: %v", err)
		}
		minfo, _, _ := FindRole(w.ctx, db, auth.RoleManager)
		perms := RolePermissions(minfo, nil).Names()
		perms = slices.DeleteFunc(perms, func(p string) bool { return p == "extension.edit" })
		if err := w.tx(func(tx *store.Tx) error { return SetRolePermissions(w.ctx, tx, signinproof.ForTest(), minfo, perms) }); err != nil {
			t.Fatal(err)
		}
		if w.grants(mgr).HasIn("extension.edit", w.d1) {
			t.Error("a removed default is still there")
		}
		oinfo, _, _ := FindRole(w.ctx, db, auth.RoleOwner)
		if err := w.tx(func(tx *store.Tx) error { return SetRolePermissions(w.ctx, tx, signinproof.ForTest(), oinfo, nil) }); !errors.Is(err, ErrFixedRole) {
			t.Errorf("owner: %v", err)
		}
	})
}

func TestCustomRoles(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		err := w.tx(func(tx *store.Tx) error {
			return CreateCustomRole(w.ctx, tx, "night_desk", "Night desk", "", auth.RoleReceptionist, []string{"call.view", "call.control"})
		})
		if err != nil {
			t.Fatal(err)
		}
		id := w.account("nora", "", map[int64]string{w.d2: "night_desk"})
		g := w.grants(id)
		if !g.HasIn("call.control", w.d2) || g.Has("presence.view") || g.RankIn(w.d2) != 20 {
			t.Errorf("custom role: %v rank %d", g.Permissions(), g.RankIn(w.d2))
		}
		if err := w.tx(func(tx *store.Tx) error {
			return CreateCustomRole(w.ctx, tx, "night_desk", "Again", "", auth.RoleUser, nil)
		}); !errors.Is(err, ErrRoleKeyTaken) {
			t.Errorf("same key: %v", err)
		}
		if err := w.tx(func(tx *store.Tx) error {
			return CreateCustomRole(w.ctx, tx, "boss", "Boss", "", auth.RoleOwner, nil)
		}); !errors.Is(err, ErrRoleBase) {
			t.Errorf("based on owner: %v", err)
		}
		if err := w.tx(func(tx *store.Tx) error {
			return CreateCustomRole(w.ctx, tx, "sneaky", "Sneaky", "", auth.RoleUser, []string{"account.delete"})
		}); !errors.Is(err, ErrAboveCeiling) {
			t.Errorf("above the base's ceiling: %v", err)
		}
		if err := w.tx(func(tx *store.Tx) error { return DeleteCustomRole(w.ctx, tx, "night_desk") }); !errors.Is(err, ErrRoleInUse) {
			t.Errorf("deleting a role in use: %v", err)
		}
		if err := w.tx(func(tx *store.Tx) error { return DeleteCustomRole(w.ctx, tx, auth.RoleUser) }); !errors.Is(err, ErrBuiltInRole) {
			t.Errorf("deleting a built-in role: %v", err)
		}
	})
}

func TestWhoMayManageWhom(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		owner := w.grants(w.account("olivia", auth.RoleOwner, nil))
		owner2 := w.grants(w.account("otto", auth.RoleOwner, nil))
		admin := w.grants(w.account("sam", auth.RoleSystemAdmin, nil))
		admin2 := w.grants(w.account("sara", auth.RoleSystemAdmin, nil))
		mgr := w.grants(w.account("mia", "", map[int64]string{w.d2: auth.RoleManager}))
		mgr2 := w.grants(w.account("max", "", map[int64]string{w.d2: auth.RoleManager}))
		user := w.grants(w.account("ulf", "", map[int64]string{w.d2: auth.RoleUser}))
		both := w.grants(w.account("bea", "", map[int64]string{w.d2: auth.RoleUser, w.d3: auth.RoleUser}))
		other := w.grants(w.account("oskar", "", map[int64]string{w.d3: auth.RoleUser}))
		loose := w.grants(w.account("lena", "", nil))

		cases := []struct {
			name          string
			actor, target *Grants
			want          bool
		}{
			{"owner manages a system admin", owner, admin, true},
			{"owner manages another owner", owner, owner2, true},
			{"owner manages itself", owner, owner, false},
			{"system admin manages the owner", admin, owner, false},
			{"system admin manages a system admin", admin, admin2, false},
			{"system admin manages a manager", admin, mgr, true},
			{"manager manages a user of its department", mgr, user, true},
			{"manager manages a peer manager", mgr, mgr2, false},
			{"manager manages a user also in another department", mgr, both, false},
			{"manager manages a user of another department", mgr, other, false},
			{"manager manages an account without department", mgr, loose, false},
			{"manager manages a system admin", mgr, admin, false},
			{"user manages a user", user, both, false},
		}
		for _, c := range cases {
			if got := c.actor.CanManage(c.target, "account.edit"); got != c.want {
				t.Errorf("%s: %v", c.name, got)
			}
		}
		holds := func(p ...string) auth.Set { return auth.NewSet(p...) }
		if !mgr.CanAssign(30, holds("route.edit", "call.control"), w.d2) || mgr.CanAssign(40, nil, w.d2) || mgr.CanAssign(10, nil, w.d3) {
			t.Error("a manager gives roles up to its own rank or outside its department")
		}
		if mgr.CanAssign(30, holds("door.edit"), w.d2) {
			t.Error("a manager gives a right they do not hold")
		}
		if !admin.CanAssign(40, holds("recording.view"), w.d3) || admin.CanAssignSystemRole() || !owner.CanAssignSystemRole() {
			t.Error("system role assignment")
		}
	})
}

func TestPanelAccessLowersNeverRaises(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		mgr := w.account("mia", "", map[int64]string{w.d1: auth.RoleManager})
		user := w.account("ulf", "", map[int64]string{w.d1: auth.RoleUser})
		owner := w.account("olivia", auth.RoleOwner, nil)
		set := func(subject string, levels map[string]string) {
			t.Helper()
			if err := w.tx(func(tx *store.Tx) error { return SetPanelRows(w.ctx, tx, signinproof.ForTest(), subject, levels) }); err != nil {
				t.Fatal(err)
			}
		}
		set(RoleSubject(auth.RoleManager), map[string]string{"users": "read", "recordings": "none"})
		g := w.grants(mgr)
		if !g.Has("account.view") || g.Has("account.edit") || g.Has("account.create") || g.Has("recording.view") {
			t.Errorf("manager with users read: %v", g.Permissions())
		}
		if g.PanelLevel("users") != LevelRead || g.PanelLevel("recordings") != LevelNone || g.PanelLevel("extensions") != LevelWrite {
			t.Errorf("levels %s %s %s", g.PanelLevel("users"), g.PanelLevel("recordings"), g.PanelLevel("extensions"))
		}
		set(AccountSubject(mgr), map[string]string{"users": "write"})
		if g := w.grants(mgr); !g.Has("account.edit") {
			t.Error("the account's row does not win over the role's")
		}
		set(AccountSubject(user), map[string]string{"users": "write"})
		if g := w.grants(user); g.Has("account.edit") || g.PanelLevel("users") != LevelNone {
			t.Error("panel access raised a user")
		}
		set(RoleSubject(auth.RoleOwner), map[string]string{"settings": "none"})
		set(AccountSubject(owner), map[string]string{"settings": "none"})
		if !w.grants(owner).Has("server.config") {
			t.Error("panel access capped the owner")
		}
		if err := w.tx(func(tx *store.Tx) error {
			return SetPanelRows(w.ctx, tx, signinproof.ForTest(), "role:x", map[string]string{"nope": "read"})
		}); !errors.Is(err, ErrUnknownSection) {
			t.Errorf("unknown section: %v", err)
		}
	})
}

func TestTokenLimitsAndDisabledAccounts(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		id := w.account("mia", "", map[int64]string{w.d1: auth.RoleManager})
		g := w.grants(id)
		g.Restrict([]string{"account.view", "server.config"}, true)
		if !g.Has("account.view") || g.Has("account.edit") || g.Has("server.config") || !g.ReadOnly {
			t.Errorf("token-limited grants: %v", g.Permissions())
		}
		if _, err := db.Exec(w.ctx, `UPDATE accounts SET status = 'disabled' WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		if p := w.grants(id).Permissions(); len(p) != 0 {
			t.Errorf("a disabled account holds %v", p)
		}
		if _, err := Load(w.ctx, db, 9999); !errors.Is(err, ErrNoAccount) {
			t.Errorf("no account: %v", err)
		}
	})
}

func TestDirectoryAndMultiCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		if _, err := db.Exec(w.ctx, `UPDATE departments SET published = 1 WHERE id = ?`, w.d3); err != nil {
			t.Fatal(err)
		}
		uid := w.account("ulf", "", map[int64]string{w.d2: auth.RoleUser})
		g := w.grants(uid)
		pub, _ := PublishedDepartments(w.ctx, db)
		if s := g.Directory(pub, false); !slices.Equal(s.IDs, []int64{w.d2, w.d3}) {
			t.Errorf("single company: %+v", s)
		}
		if s := g.Directory(pub, true); !slices.Equal(s.IDs, []int64{w.d2}) {
			t.Errorf("multi-company sees a published company: %+v", s)
		}

		// Two departments for one account block the switch
		w.account("bea", "", map[int64]string{w.d2: auth.RoleUser, w.d3: auth.RoleUser})
		if err := w.tx(func(tx *store.Tx) error { return SetMultiCompany(w.ctx, tx, true) }); !errors.Is(err, ErrManyMemberships) {
			t.Errorf("switch with two memberships: %v", err)
		}
		if _, err := db.Exec(w.ctx, `DELETE FROM memberships WHERE department_id = ?`, w.d3); err != nil {
			t.Fatal(err)
		}
		if err := w.tx(func(tx *store.Tx) error { return SetMultiCompany(w.ctx, tx, true) }); err != nil {
			t.Fatal(err)
		}
		if on, _ := MultiCompany(w.ctx, db); !on {
			t.Fatal("not on")
		}
		if err := w.tx(func(tx *store.Tx) error {
			return SetMembership(w.ctx, tx, signinproof.ForTest(), uid, w.d3, auth.RoleUser)
		}); !errors.Is(err, ErrOneDepartment) {
			t.Errorf("second department in multi-company mode: %v", err)
		}
		if err := w.tx(func(tx *store.Tx) error {
			return SetMembership(w.ctx, tx, signinproof.ForTest(), uid, w.d2, auth.RoleReceptionist)
		}); err != nil {
			t.Errorf("changing the role in the one department: %v", err)
		}

		// Number ranges may not overlap in multi-company mode
		save := func(id int64, start, end string) error {
			d, _, _ := GetDepartment(w.ctx, db, id)
			d.NumberRangeStart, d.NumberRangeEnd = start, end
			return w.tx(func(tx *store.Tx) error { return UpdateDepartment(w.ctx, tx, d) })
		}
		if err := save(w.d2, "200", "299"); err != nil {
			t.Fatal(err)
		}
		if err := save(w.d3, "250", "350"); !errors.Is(err, ErrRangesOverlap) {
			t.Errorf("overlap: %v", err)
		}
		if err := save(w.d3, "300", "399"); err != nil {
			t.Errorf("next range: %v", err)
		}
		if err := save(w.d3, "399", "300"); !errors.Is(err, ErrNumberRange) {
			t.Errorf("reversed: %v", err)
		}
	})
}

func TestDepartmentRules(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		if err := w.tx(func(tx *store.Tx) error { _, err := CreateDepartment(w.ctx, tx, Department{Name: "sales"}); return err }); !errors.Is(err, ErrDepartmentNameTaken) {
			t.Errorf("same name in other case: %v", err)
		}
		// SQLite's lower() leaves the umlauts alone
		w.department("Büro Ägypten")
		if err := w.tx(func(tx *store.Tx) error {
			_, err := CreateDepartment(w.ctx, tx, Department{Name: "büro ägypten"})
			return err
		}); !errors.Is(err, ErrDepartmentNameTaken) {
			t.Errorf("same name with umlauts in other case: %v", err)
		}
		if err := w.tx(func(tx *store.Tx) error { return DeleteDepartment(w.ctx, tx, w.d1) }); !errors.Is(err, ErrDefaultDepartment) {
			t.Errorf("deleting the default: %v", err)
		}
		w.account("ulf", "", map[int64]string{w.d2: auth.RoleUser})
		if err := w.tx(func(tx *store.Tx) error { return DeleteDepartment(w.ctx, tx, w.d2) }); !errors.Is(err, ErrDepartmentNotEmpty) {
			t.Errorf("deleting with members: %v", err)
		}
		if err := w.tx(func(tx *store.Tx) error { return DeleteDepartment(w.ctx, tx, w.d3) }); err != nil {
			t.Errorf("deleting an empty one: %v", err)
		}
	})
}

func TestNavShowsWhatTheAccountMaySee(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		t1 := func(k string) string { return k }
		areaIDs := func(g *Grants) []string {
			var out []string
			for _, a := range Nav(g, t1) {
				out = append(out, a.ID)
			}
			return out
		}
		entryIDs := func(g *Grants, area string) []string {
			var out []string
			for _, a := range Nav(g, t1) {
				if a.ID != area {
					continue
				}
				for _, e := range a.Entries {
					out = append(out, e.ID)
				}
			}
			return out
		}
		tabIDs := func(g *Grants, area, entry string) []string {
			var out []string
			for _, a := range Nav(g, t1) {
				if a.ID != area {
					continue
				}
				for _, e := range a.Entries {
					if e.ID != entry {
						continue
					}
					for _, tab := range e.Tabs {
						out = append(out, tab.ID)
					}
				}
			}
			return out
		}

		// 1. Plain user: sees only the Phone area (no rail), with every personal page reachable.
		user := w.grants(w.account("ulf", "", map[int64]string{w.d1: auth.RoleUser}))
		if got := areaIDs(user); !slices.Equal(got, []string{"phone"}) {
			t.Errorf("plain user areas: %v, want [phone]", got)
		}
		for _, want := range []string{"phone-caller", "phone-chat", "phone-meetings", "phone-queues", "phone-status", "phone-voicemail", "phone-recordings", "phone-transcripts", "phone-calls", "phone-click-to-call"} {
			if !slices.Contains(entryIDs(user, "phone"), want) {
				t.Errorf("plain user lacks phone entry %s", want)
			}
		}

		// 2. Department supervisor (one department): Phone and Supervisor only, no Admin.
		if err := w.tx(func(tx *store.Tx) error {
			return CreateCustomRole(w.ctx, tx, "dept_supervisor", "Department supervisor", "", auth.RoleManager, []string{
				"call.view", "call.control", "call.listen",
				"queue.view", "queue.agents", "parking.view",
				"presence.view", "status.edit",
				"recording.view", "fax.view", "report.view",
			})
		}); err != nil {
			t.Fatal(err)
		}
		sup := w.grants(w.account("sven", "", map[int64]string{w.d2: "dept_supervisor"}))
		if got := areaIDs(sup); !slices.Equal(got, []string{"phone", "supervisor"}) {
			t.Errorf("department supervisor areas: %v, want [phone supervisor]", got)
		}
		if got := entryIDs(sup, "supervisor"); !slices.Equal(got, []string{"live", "wallboard", "calls", "reports"}) {
			t.Errorf("department supervisor entries: %v", got)
		}
		if got := tabIDs(sup, "supervisor", "live"); len(got) != 0 {
			t.Errorf("department supervisor live tabs: %v, want empty", got)
		}
		if got := tabIDs(sup, "supervisor", "calls"); !slices.Equal(got, []string{"call-log", "faxes", "fax-boxes"}) {
			t.Errorf("department supervisor calls tabs: %v", got)
		}
		if sup.Has("account.view") || sup.Has("server.config") || sup.HasIn("call.view", w.d3) {
			t.Error("department supervisor escaped its role or department")
		}

		// 3. Owner: sees all three areas and all entries and tabs.
		owner := w.grants(w.account("olivia", auth.RoleOwner, nil))
		if got := areaIDs(owner); !slices.Equal(got, []string{"phone", "supervisor", "admin"}) {
			t.Errorf("owner areas: %v", got)
		}
		if got := entryIDs(owner, "admin"); !slices.Equal(got, []string{"admin-home", "people", "incoming-calls", "lines", "devices", "messaging", "settings"}) {
			t.Errorf("owner admin entries: %v", got)
		}
		if got := tabIDs(owner, "admin", "settings"); len(got) != 8 {
			t.Errorf("owner settings sections: %d (%v), want 8", len(got), got)
		}
		// Fax has one place: Supervisor > Calls > Faxes, none under Incoming calls.
		if got := tabIDs(owner, "admin", "incoming-calls"); slices.Contains(got, "fax-numbers") {
			t.Errorf("owner incoming-calls tabs still have fax: %v", got)
		}
		if got := tabIDs(owner, "supervisor", "calls"); !slices.Contains(got, "faxes") {
			t.Errorf("owner calls tabs lack faxes: %v", got)
		}
		// Who looks after boxes without reading faxes (fax.edit alone) finds
		// the same place; who has neither fax.view nor fax.edit does not.
		if err := w.tx(func(tx *store.Tx) error {
			if err := CreateCustomRole(w.ctx, tx, "fax_keeper", "Fax keeper", "", auth.RoleManager, []string{"fax.edit"}); err != nil {
				return err
			}
			return CreateCustomRole(w.ctx, tx, "fax_sender", "Fax sender", "", auth.RoleManager, []string{"fax.send", "call.view"})
		}); err != nil {
			t.Fatal(err)
		}
		fiona := w.account("fiona", "", map[int64]string{w.d2: "fax_keeper"})
		if got := tabIDs(w.grants(fiona), "supervisor", "calls"); !slices.Equal(got, []string{"faxes", "fax-boxes"}) {
			t.Errorf("fax.edit alone: calls tabs %v, want [faxes fax-boxes]", got)
		}
		// Panel access none for fax hides it again
		if err := w.tx(func(tx *store.Tx) error {
			return SetPanelRows(w.ctx, tx, signinproof.ForTest(), AccountSubject(fiona), map[string]string{"fax": "none"})
		}); err != nil {
			t.Fatal(err)
		}
		if got := tabIDs(w.grants(fiona), "supervisor", "calls"); slices.Contains(got, "faxes") || slices.Contains(got, "fax-boxes") {
			t.Errorf("fax panel none: calls tabs %v, want no faxes", got)
		}
		sender := w.grants(w.account("felix", "", map[int64]string{w.d2: "fax_sender"}))
		if got := tabIDs(sender, "supervisor", "calls"); slices.Contains(got, "faxes") || slices.Contains(got, "fax-boxes") {
			t.Errorf("without fax.view and fax.edit: calls tabs %v, want no faxes", got)
		}

		// 4. Panel access none removes the tab and updates the entry's landing href.
		mid := w.account("mia", "", map[int64]string{w.d1: auth.RoleManager})
		if !slices.Contains(tabIDs(w.grants(mid), "admin", "people"), "users") {
			t.Error("a manager lacks users")
		}
		if err := w.tx(func(tx *store.Tx) error {
			return SetPanelRows(w.ctx, tx, signinproof.ForTest(), AccountSubject(mid), map[string]string{"users": "none"})
		}); err != nil {
			t.Fatal(err)
		}
		mg := w.grants(mid)
		if slices.Contains(tabIDs(mg, "admin", "people"), "users") {
			t.Error("panel access none still shows users")
		}
		for _, a := range Nav(mg, t1) {
			if a.ID == "admin" {
				for _, e := range a.Entries {
					if e.ID == "people" && e.Href != "/admin/people/departments" {
						t.Errorf("people href with users hidden: %s, want /admin/people/departments", e.Href)
					}
				}
			}
		}

		// No area or entry is ever empty.
		for _, g := range []*Grants{user, sup, owner, mg} {
			for _, a := range Nav(g, t1) {
				if len(a.Entries) == 0 {
					t.Errorf("empty area %s", a.ID)
				}
			}
		}
	})
}

func TestNavRoleAndPanelSectionParity(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		t1 := func(k string) string { return k }

		areaIDs := func(g *Grants) []string {
			var out []string
			for _, a := range Nav(g, t1) {
				out = append(out, a.ID)
			}
			return out
		}
		entryIDs := func(g *Grants, area string) []string {
			var out []string
			for _, a := range Nav(g, t1) {
				if a.ID != area {
					continue
				}
				for _, e := range a.Entries {
					out = append(out, e.ID)
				}
			}
			return out
		}
		tabIDs := func(g *Grants, area, entry string) []string {
			var out []string
			for _, a := range Nav(g, t1) {
				if a.ID != area {
					continue
				}
				for _, e := range a.Entries {
					if e.ID != entry {
						continue
					}
					for _, tab := range e.Tabs {
						out = append(out, tab.ID)
					}
				}
			}
			return out
		}

		// Compare every built-in role the seed has against its exact feature set.
		userID := w.account("seed_user", "", map[int64]string{w.d1: auth.RoleUser})
		recID := w.account("seed_receptionist", "", map[int64]string{w.d1: auth.RoleReceptionist})
		grpID := w.account("seed_group_admin", "", map[int64]string{w.d1: auth.RoleGroupAdmin})
		mgrID := w.account("seed_manager", "", map[int64]string{w.d1: auth.RoleManager})
		sysID := w.account("seed_system_admin", auth.RoleSystemAdmin, nil)
		ownID := w.account("seed_owner", auth.RoleOwner, nil)

		// 1. Plain user: only Phone area.
		ug := w.grants(userID)
		if got := areaIDs(ug); !slices.Equal(got, []string{"phone"}) {
			t.Fatalf("user areas: %v, want [phone]", got)
		}

		// 2. Receptionist: Phone, Supervisor (Live, Wallboard, Calls without Recordings/Transcripts, no Reports),
		// and Admin (People: Users/Departments/Phonebook; Incoming calls: Office hours; Devices: Conference rooms).
		rg := w.grants(recID)
		if got := areaIDs(rg); !slices.Equal(got, []string{"phone", "supervisor", "admin"}) {
			t.Fatalf("receptionist areas: %v", got)
		}
		if got := entryIDs(rg, "supervisor"); !slices.Equal(got, []string{"live", "wallboard", "calls"}) {
			t.Errorf("receptionist supervisor entries: %v", got)
		}
		if got := tabIDs(rg, "supervisor", "live"); len(got) != 0 {
			t.Errorf("receptionist live tabs: %v, want empty", got)
		}
		if got := tabIDs(rg, "supervisor", "calls"); !slices.Equal(got, []string{"call-log", "faxes", "fax-boxes"}) {
			t.Errorf("receptionist calls tabs: %v", got)
		}
		if got := entryIDs(rg, "admin"); !slices.Equal(got, []string{"admin-home", "people", "incoming-calls", "devices"}) {
			t.Errorf("receptionist admin entries: %v", got)
		}
		if got := tabIDs(rg, "admin", "people"); !slices.Equal(got, []string{"users", "departments", "phonebook"}) {
			t.Errorf("receptionist people tabs: %v", got)
		}
		if got := tabIDs(rg, "admin", "incoming-calls"); !slices.Equal(got, []string{"office-hours"}) {
			t.Errorf("receptionist incoming-calls tabs: %v", got)
		}
		if got := tabIDs(rg, "admin", "devices"); !slices.Equal(got, []string{"conference-rooms"}) {
			t.Errorf("receptionist devices tabs: %v", got)
		}

		// 3. Group admin: Phone, Supervisor (no Reports, no Recordings/Transcripts), Admin (no Shared voicemail, no Meetings admin, Settings has Integrations+Logs).
		gg := w.grants(grpID)
		if got := entryIDs(gg, "supervisor"); !slices.Equal(got, []string{"live", "wallboard", "calls"}) {
			t.Errorf("group_admin supervisor entries: %v", got)
		}
		if got := tabIDs(gg, "supervisor", "calls"); !slices.Equal(got, []string{"call-log", "faxes", "fax-boxes"}) {
			t.Errorf("group_admin calls tabs: %v", got)
		}
		if got := tabIDs(gg, "admin", "incoming-calls"); slices.Contains(got, "shared-voicemail") || len(got) != 7 {
			t.Errorf("group_admin incoming-calls tabs: %v", got)
		}
		if got := tabIDs(gg, "admin", "messaging"); !slices.Equal(got, []string{"team-chat", "live-chat", "sms", "discord"}) {
			t.Errorf("group_admin messaging tabs: %v", got)
		}
		if got := tabIDs(gg, "admin", "settings"); !slices.Equal(got, []string{"settings-integrations", "settings-logs"}) {
			t.Errorf("group_admin settings tabs: %v", got)
		}

		// 4. Manager: full department supervision + admin, Settings has Recording (rules), Integrations (tokens/api), Logs (audit).
		mg := w.grants(mgrID)
		if got := entryIDs(mg, "supervisor"); !slices.Equal(got, []string{"live", "wallboard", "calls", "reports"}) {
			t.Errorf("manager supervisor entries: %v", got)
		}
		if got := tabIDs(mg, "supervisor", "calls"); !slices.Equal(got, []string{"call-log", "faxes", "fax-boxes"}) {
			t.Errorf("manager calls tabs: %v", got)
		}
		if got := tabIDs(mg, "admin", "incoming-calls"); len(got) != 8 {
			t.Errorf("manager incoming-calls tabs: %v", got)
		}
		if got := tabIDs(mg, "admin", "messaging"); !slices.Equal(got, []string{"team-chat", "live-chat", "sms", "meetings-admin", "discord"}) {
			t.Errorf("manager messaging tabs: %v", got)
		}
		if got := tabIDs(mg, "admin", "settings"); !slices.Equal(got, []string{"settings-recording", "settings-integrations", "settings-logs"}) {
			t.Errorf("manager settings tabs: %v", got)
		}

		// 5. System admin: all 8 Settings sections and all Admin tabs, Supervisor without Recordings or Reports (Transcripts stays via voicemail.view).
		sg := w.grants(sysID)
		if got := entryIDs(sg, "supervisor"); !slices.Equal(got, []string{"live", "wallboard", "calls"}) {
			t.Errorf("system_admin supervisor entries: %v", got)
		}
		if got := tabIDs(sg, "supervisor", "calls"); !slices.Equal(got, []string{"call-log", "faxes", "fax-boxes"}) {
			t.Errorf("system_admin calls tabs: %v, want [call-log faxes]", got)
		}
		if got := tabIDs(sg, "admin", "settings"); len(got) != 8 {
			t.Errorf("system_admin settings tabs: %v", got)
		}

		// 6. Owner: every area, entry, and tab.
		og := w.grants(ownID)
		if got := entryIDs(og, "supervisor"); !slices.Equal(got, []string{"live", "wallboard", "calls", "reports"}) {
			t.Errorf("owner supervisor entries: %v", got)
		}
		if got := tabIDs(og, "admin", "settings"); len(got) != 8 {
			t.Errorf("owner settings tabs: %v", got)
		}

		// 7. Restricted session (no permissions granted) and impersonating (read-only) session.
		restricted := w.grants(ownID)
		restricted.Restrict([]string{}, true)
		if len(restricted.Permissions()) != 0 {
			t.Errorf("restricted session kept permissions: %v", restricted.Permissions())
		}
		if got := areaIDs(restricted); !slices.Equal(got, []string{"phone"}) {
			t.Errorf("restricted session areas: %v, want [phone]", got)
		}

		impersonated := w.grants(mgrID)
		impersonated.Restrict(nil, true)
		if !impersonated.ReadOnly {
			t.Error("impersonated session is not marked ReadOnly")
		}
		wantMgrNav := Nav(mg, t1)
		gotImpNav := Nav(impersonated, t1)
		if len(gotImpNav) != len(wantMgrNav) {
			t.Fatalf("impersonated nav areas: %d, want %d", len(gotImpNav), len(wantMgrNav))
		}
		for i := range wantMgrNav {
			if !slices.Equal(entryIDs(impersonated, wantMgrNav[i].ID), entryIDs(mg, wantMgrNav[i].ID)) {
				t.Errorf("impersonated entries in %s differ from viewed manager", wantMgrNav[i].ID)
			}
		}

		// 8. Stored panel section keys preserve their exact catalog meaning, and single-section
		// custom roles show Supervisor and/or Admin if and only if at least one page in that area is allowed.
		wantSections := []section{
			{"users", "account.view", "account.edit"},
			{"departments", "department.view", "department.edit"},
			{"roles", "role.view", "role.edit"},
			{"extensions", "extension.view", "extension.edit"},
			{"phones", "device.view", "device.edit"},
			{"office_hours", "officehours.view", "officehours.edit"},
			{"ring_groups", "ringgroup.view", "ringgroup.edit"},
			{"queues", "queue.view", "queue.edit"},
			{"receptionists", "ivr.view", "ivr.edit"},
			{"call_flows", "callflow.view", "callflow.edit"},
			{"prompts", "prompt.view", "prompt.edit"},
			{"phonebook", "phonebook.view", "phonebook.edit"},
			{"trunks", "trunk.view", "trunk.edit"},
			{"numbers", "number.view", "number.edit"},
			{"call_rules", "route.view", "route.edit"},
			{"parking", "parking.view", "parking.edit"},
			{"conferences", "conference.view", "conference.edit"},
			{"live_calls", "call.view", "call.control"},
			{"recordings", "recording.view", "recording.delete"},
			{"voicemail", "voicemail.view", "voicemail.edit"},
			{"fax", "fax.view", "fax.send"},
			{"reports", "report.view", "report.schedule"},
			{"chat", "chat.view", "chat.edit"},
			{"meetings", "meeting.view", "meeting.edit"},
			{"discord", "discord.view", "discord.edit"},
			{"integrations", "integration.view", "integration.edit"},
			{"tokens", "token.create", "token.create"},
			{"audit", "audit.view", ""},
			{"logs", "log.view", ""},
			{"backup", "backup.view", "backup.run"},
			{"settings", "server.config", "server.config"},
		}
		if !slices.Equal(sections, wantSections) {
			t.Fatalf("panel sections catalog changed: got %v, want %v", sections, wantSections)
		}

		// Test custom roles with single panel sections across all 30 sections at both read and write levels.
		var allWithoutStatusEdit []string
		for _, p := range auth.Permissions {
			if p.Name != "status.edit" && p.Name != "forwarding.edit" {
				allWithoutStatusEdit = append(allWithoutStatusEdit, p.Name)
			}
		}
		if err := w.tx(func(tx *store.Tx) error {
			return CreateCustomRole(w.ctx, tx, "panel_matrix_base", "Panel matrix", "", auth.RoleSystemAdmin, allWithoutStatusEdit)
		}); err != nil {
			t.Fatal(err)
		}
		singleAcc := w.account("single_panel", "panel_matrix_base", nil)
		for _, sec := range wantSections {
			for _, lvl := range []string{"read", "write"} {
				rows := make(map[string]string, len(wantSections))
				for _, other := range wantSections {
					rows[other.Key] = "none"
				}
				rows[sec.Key] = lvl
				if err := w.tx(func(tx *store.Tx) error {
					return SetPanelRows(w.ctx, tx, signinproof.ForTest(), RoleSubject("panel_matrix_base"), rows)
				}); err != nil {
					t.Fatal(err)
				}
				g := w.grants(singleAcc)
				nav := Nav(g, t1)
				areas := areaIDs(g)
				if len(areas) == 0 || areas[0] != "phone" {
					t.Fatalf("section %s (%s): missing phone area in %v", sec.Key, lvl, areas)
				}
				for _, a := range nav {
					if len(a.Entries) == 0 {
						t.Errorf("section %s (%s): empty area %s", sec.Key, lvl, a.ID)
					}
					for _, e := range a.Entries {
						if e.Href == "" {
							t.Errorf("section %s (%s): empty href on entry %s", sec.Key, lvl, e.ID)
						}
					}
				}
				// At write level, every one of the 30 panel sections unlocks at least Supervisor or Admin.
				// At read level, chat/meetings/phonebook grant personal/caller read permissions (in Phone),
				// while all other 27 sections unlock at least Supervisor or Admin.
				personalReadOnly := lvl == "read" && (sec.Key == "chat" || sec.Key == "meetings" || sec.Key == "phonebook")
				if personalReadOnly {
					if !slices.Equal(areas, []string{"phone"}) {
						t.Errorf("section %s (read): areas = %v, want [phone]", sec.Key, areas)
					}
				} else if !slices.Contains(areas, "supervisor") && !slices.Contains(areas, "admin") {
					t.Errorf("section %s (%s): no Supervisor or Admin area appeared (%v)", sec.Key, lvl, areas)
				}
			}
		}
	})
}
