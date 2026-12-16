package access

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// LoadMany gives each account what Load gives it alone: reading many at
// once mixes nobody's roles, overrides or panel rows into another's.
func TestLoadManyGivesEachAccountWhatLoadGives(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w, ids := mixedWorld(t, db)
		all, err := LoadMany(w.ctx, db, append(ids, 999999))
		if err != nil {
			t.Fatal(err)
		}
		if len(all) != len(ids) {
			t.Fatalf("LoadMany read %d accounts of %d", len(all), len(ids))
		}
		for _, id := range ids {
			if one := w.grants(id); !reflect.DeepEqual(one, all[id]) {
				t.Errorf("account %d: Load %+v, LoadMany %+v", id, one, all[id])
			}
		}
	})
}

// LoadMany reads more accounts than one statement takes parameters
// (SQLite takes 32,766, PostgreSQL 65,535): presence loads the grants of
// every account with an extension at once.
func TestLoadManyReadsMoreAccountsThanAStatementTakes(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w, ids := mixedWorld(t, db)
		many := slices.Clone(ids)
		for i := range 70000 {
			many = append(many, int64(10_000_000+i))
		}
		all, err := LoadMany(w.ctx, db, many)
		if err != nil {
			t.Fatal(err)
		}
		if len(all) != len(ids) {
			t.Fatalf("LoadMany read %d accounts of %d", len(all), len(ids))
		}
		for _, id := range ids {
			if one := w.grants(id); !reflect.DeepEqual(one, all[id]) {
				t.Errorf("account %d: Load %+v, LoadMany %+v", id, one, all[id])
			}
		}
	})
}

// ManageSQL must pick exactly the accounts CanManage allows, for every
// actor and every target of a world with built-in and custom roles, a
// role key that names nothing, a system role held as a membership, panel
// caps and a token's limit. A list that filters in the database with it
// shows nobody the per-account check would hide, and hides nobody it
// would show.
// mixedWorld is a world with built-in and custom roles, a role key that
// names nothing, system roles held as memberships, panel caps on an
// account and on a role, and returns its accounts.
func mixedWorld(t *testing.T, db *store.DB) (*world, []int64) {
	t.Helper()
	{
		w := newWorld(t, db)
		now := store.TimeValue(time.Now())
		if err := w.tx(func(tx *store.Tx) error {
			for _, r := range [][2]string{{"team_lead", auth.RoleManager}, {"helper", auth.RoleUser}, {"deputy", auth.RoleSystemAdmin},
				{"chief", auth.RoleSystemAdmin}, {"shift_lead", auth.RoleGroupAdmin}} {
				if _, err := tx.Exec(w.ctx, `INSERT INTO custom_roles (key, name, base_role, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
					r[0], r[0], r[1], now, now); err != nil {
					return err
				}
			}
			// The custom manager may end sessions, as a manager does
			_, err := tx.Exec(w.ctx, `INSERT INTO role_permissions (role, permission, granted) VALUES ('team_lead', 'account.sessions', 1), ('team_lead', 'account.view', 1)`)
			if err != nil {
				return err
			}
			// A custom system role that may manage accounts, and a custom
			// department role of a lower rank that may end sessions
			_, err = tx.Exec(w.ctx, `INSERT INTO role_permissions (role, permission, granted) VALUES ('chief', 'account.sessions', 1),
				('chief', 'account.edit', 1), ('chief', 'account.view', 1), ('shift_lead', 'account.sessions', 1), ('shift_lead', 'account.view', 1)`)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var ids []int64
		add := func(name, system string, roles map[int64]string) int64 {
			id := w.account(name, system, roles)
			ids = append(ids, id)
			return id
		}
		add("olivia", auth.RoleOwner, nil)
		add("otto", auth.RoleOwner, nil)
		add("sam", auth.RoleSystemAdmin, nil)
		add("sara", auth.RoleSystemAdmin, nil)
		add("dora", "deputy", nil)
		add("mia", "", map[int64]string{w.d2: auth.RoleManager})
		add("max", "", map[int64]string{w.d2: auth.RoleManager})
		add("gina", "", map[int64]string{w.d2: auth.RoleGroupAdmin, w.d3: auth.RoleManager})
		add("tl", "", map[int64]string{w.d2: "team_lead"})
		add("rita", "", map[int64]string{w.d2: auth.RoleReceptionist})
		add("ulf", "", map[int64]string{w.d2: auth.RoleUser})
		add("bea", "", map[int64]string{w.d2: auth.RoleUser, w.d3: auth.RoleUser})
		add("hank", "", map[int64]string{w.d2: "helper"})
		add("oskar", "", map[int64]string{w.d3: auth.RoleUser})
		add("nora", "", map[int64]string{w.d2: "no_such_role"})
		add("sven", "", map[int64]string{w.d2: auth.RoleSystemAdmin})
		add("mona", auth.RoleManager, map[int64]string{w.d2: auth.RoleUser})
		add("sami", auth.RoleSystemAdmin, map[int64]string{w.d2: auth.RoleManager})
		add("sue", auth.RoleSystemAdmin, map[int64]string{w.d2: auth.RoleUser})
		add("dino", "deputy", map[int64]string{w.d2: auth.RoleUser})
		add("lena", "", nil)
		// A system role without the permission beside a department role
		// with it: the department rule runs with the system role's rank
		add("dave", "deputy", map[int64]string{w.d2: auth.RoleManager})
		add("chloe", "chief", nil)
		add("chad", "chief", map[int64]string{w.d3: auth.RoleUser})
		// One role in one department and another in the second, both ways
		add("kurt", "", map[int64]string{w.d2: auth.RoleManager, w.d3: "shift_lead"})
		add("gus", "", map[int64]string{w.d2: auth.RoleUser, w.d3: "shift_lead"})
		add("stan", "", map[int64]string{w.d3: "shift_lead"})
		add("tia", "", map[int64]string{w.d1: auth.RoleUser, w.d3: auth.RoleUser})
		// Disabled accounts keep their roles: as targets they are managed
		// as before, as actors they manage nobody
		zed := add("zed", "", map[int64]string{w.d2: auth.RoleManager})
		zoe := add("zoe", "", map[int64]string{w.d2: auth.RoleUser})
		if _, err := db.Exec(w.ctx, `UPDATE accounts SET status = 'disabled' WHERE id IN (?, ?)`, zed, zoe); err != nil {
			t.Fatal(err)
		}
		capped := add("cara", "", map[int64]string{w.d2: auth.RoleManager})
		if err := w.tx(func(tx *store.Tx) error {
			if err := SetPanelRows(w.ctx, tx, signinproof.ForTest(), RoleSubject("helper"), map[string]string{SectionOf("account.sessions"): string(LevelNone)}); err != nil {
				return err
			}
			return SetPanelRows(w.ctx, tx, signinproof.ForTest(), AccountSubject(capped), map[string]string{SectionOf("account.sessions"): string(LevelRead)})
		}); err != nil {
			t.Fatal(err)
		}
		return w, ids
	}
}

func TestManageSQLPicksWhomCanManageAllows(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w, ids := mixedWorld(t, db)

		checked := 0
		for _, actor := range ids {
			for _, p := range []string{"account.sessions", "account.edit"} {
				for _, token := range []string{"", "limit", "limit with it", "read only", "restricted"} {
					g := w.grants(actor)
					switch token {
					case "limit":
						g.Restrict([]string{"account.view"}, false)
					case "limit with it":
						g.Restrict([]string{"account.view", p}, false)
					case "read only":
						g.Restrict(nil, true)
					case "restricted":
						g.Restricted = true
					}
					var want []int64
					for _, target := range ids {
						if g.CanManage(w.grants(target), p) {
							want = append(want, target)
						}
					}
					cond, args, err := g.ManageSQL(w.ctx, db, p, "a")
					if err != nil {
						t.Fatal(err)
					}
					var got []int64
					rows, err := db.Query(w.ctx, `SELECT a.id FROM accounts a WHERE `+cond+` ORDER BY a.id`, args...)
					if err != nil {
						t.Fatalf("%s: %v", cond, err)
					}
					for rows.Next() {
						var id int64
						if err := rows.Scan(&id); err != nil {
							t.Fatal(err)
						}
						got = append(got, id)
					}
					rows.Close()
					slices.Sort(want)
					if !slices.Equal(got, want) {
						t.Errorf("account %d, %s, token %q: SQL picks %v, CanManage allows %v (%s)", actor, p, token, got, want, cond)
					}
					if len(want) > 0 {
						checked++
					}
				}
			}
		}
		if checked < 10 {
			t.Fatalf("only %d actors may manage anyone: the world tests too little", checked)
		}
		// The world holds the cases it is there for
		id := func(name string) int64 {
			var n int64
			if err := db.QueryRow(w.ctx, `SELECT id FROM accounts WHERE username = ?`, name).Scan(&n); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return n
		}
		for _, c := range []struct {
			actor, target string
			want          bool
		}{
			{"dave", "mia", true},    // the system role's rank in a department role's rule
			{"mia", "max", false},    // a peer
			{"chloe", "mia", true},   // a custom system role below its rank
			{"chloe", "chad", false}, // and not at it
			{"chloe", "zoe", true},   // a disabled account is still managed
			{"zed", "zoe", false},    // but manages nobody
			{"kurt", "zoe", true},
			{"kurt", "gus", false}, // outranks gus in one department, not in the other
			{"stan", "tia", false}, // tia is also in a department stan has no role in
		} {
			if got := w.grants(id(c.actor)).CanManage(w.grants(id(c.target)), "account.sessions"); got != c.want {
				t.Errorf("%s manages %s: %v, want %v", c.actor, c.target, got, c.want)
			}
		}
	})
}
