package presence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// Ext is an extension as presence needs it.
type Ext struct {
	ID           int64
	Number       string
	Name         string
	DepartmentID int64
	AccountID    *int64
	Enabled      bool
	// Hidden leaves the extension out of the directories (EXT-30).
	Hidden bool
}

// Dev is a device as presence needs it.
type Dev struct {
	ID          int64
	ExtensionID int64
	Kind        string
	Enabled     bool
}

// World is one reading of what presence decides from: the extensions and
// devices, the departments, published and shared ones, the pickup rules
// and the grants of every account that has an extension. Load reads it;
// it is not changed afterwards.
type World struct {
	MultiCompany    bool
	Departments     []int64
	DepartmentNames map[int64]string
	Published       []int64
	// SharedTo maps a viewer department to the departments it also sees.
	SharedTo   map[int64][]int64
	Pickup     map[int64]string
	Extensions map[int64]Ext
	ByNumber   map[string]int64
	Devices    map[int64]Dev
	grants     map[int64]*access.Grants
}

// Load reads the world from the store.
func Load(ctx context.Context, q store.Querier) (*World, error) {
	w := &World{DepartmentNames: map[int64]string{}, SharedTo: map[int64][]int64{}, Pickup: map[int64]string{}, Extensions: map[int64]Ext{},
		ByNumber: map[string]int64{}, Devices: map[int64]Dev{}, grants: map[int64]*access.Grants{}}
	if err := w.loadReach(ctx, q); err != nil {
		return nil, err
	}
	if err := eachRow(ctx, q, `SELECT id, name FROM departments ORDER BY id`, func(s scanner) error {
		var id int64
		var name string
		err := s.Scan(&id, &name)
		w.Departments = append(w.Departments, id)
		w.DepartmentNames[id] = name
		return err
	}); err != nil {
		return nil, fmt.Errorf("read departments: %w", err)
	}
	if err := eachRow(ctx, q, `SELECT department_id, pickup FROM department_presence`, func(s scanner) error {
		var d int64
		var p string
		err := s.Scan(&d, &p)
		w.Pickup[d] = p
		return err
	}); err != nil {
		return nil, fmt.Errorf("read pickup rules: %w", err)
	}
	var accounts []int64
	if err := eachRow(ctx, q, `SELECT id, number, name, department_id, account_id, enabled, hide_in_phonebook FROM extensions`, func(s scanner) error {
		var x Ext
		var enabled, hidden int
		err := s.Scan(&x.ID, &x.Number, &x.Name, &x.DepartmentID, &x.AccountID, &enabled, &hidden)
		x.Enabled, x.Hidden = enabled == 1, hidden == 1
		w.Extensions[x.ID] = x
		w.ByNumber[x.Number] = x.ID
		if x.AccountID != nil {
			accounts = append(accounts, *x.AccountID)
		}
		return err
	}); err != nil {
		return nil, fmt.Errorf("read extensions: %w", err)
	}
	if err := eachRow(ctx, q, `SELECT id, extension_id, kind, enabled FROM devices`, func(s scanner) error {
		var d Dev
		var enabled int
		err := s.Scan(&d.ID, &d.ExtensionID, &d.Kind, &enabled)
		d.Enabled = enabled == 1
		w.Devices[d.ID] = d
		return err
	}); err != nil {
		return nil, fmt.Errorf("read devices: %w", err)
	}
	grants, err := access.LoadMany(ctx, q, accounts)
	if err != nil {
		return nil, fmt.Errorf("read the grants of the accounts: %w", err)
	}
	for _, a := range accounts {
		g, ok := grants[a]
		if !ok {
			return nil, fmt.Errorf("read the grants of account %d: %w", a, access.ErrNoAccount)
		}
		w.grants[a] = g
	}
	return w, nil
}

type scanner interface{ Scan(...any) error }

// loadReach reads what decides which departments an account's directory
// reaches besides its grants.
func (w *World) loadReach(ctx context.Context, q store.Querier) error {
	var err error
	if w.MultiCompany, err = access.MultiCompany(ctx, q); err != nil {
		return err
	}
	if w.Published, err = access.PublishedDepartments(ctx, q); err != nil {
		return fmt.Errorf("read published departments: %w", err)
	}
	if err := eachRow(ctx, q, `SELECT department_id, viewer_department_id FROM presence_shares ORDER BY department_id`, func(s scanner) error {
		var d, v int64
		err := s.Scan(&d, &v)
		w.SharedTo[v] = append(w.SharedTo[v], d)
		return err
	}); err != nil {
		return fmt.Errorf("read shares: %w", err)
	}
	return nil
}

// DirectoryOf is World.DirectoryOf for one account, without the rest of the
// world.
func DirectoryOf(ctx context.Context, q store.Querier, g *access.Grants) (Seen, error) {
	w := &World{SharedTo: map[int64][]int64{}}
	if err := w.loadReach(ctx, q); err != nil {
		return Seen{}, err
	}
	return w.DirectoryOf(g), nil
}

func eachRow(ctx context.Context, q store.Querier, query string, fn func(scanner) error) error {
	rows, err := q.Query(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Seen is the set of departments someone may see the presence of.
type Seen struct {
	All bool
	IDs []int64 // sorted; unused when All
}

// Contains reports whether the department is in the set.
func (s Seen) Contains(department int64) bool {
	return s.All || slices.Contains(s.IDs, department)
}

// SQL is the condition for a department column, like access.Scope.SQL.
func (s Seen) SQL(column string) (string, []any) {
	return access.Scope{All: s.All, IDs: s.IDs}.SQL(column)
}

// seen builds the set: what g's directory reaches (its departments, those
// presence.view reaches, and the published ones outside multi-company
// mode), the extra departments, and outside multi-company mode the
// departments shared with any of them.
func (w *World) seen(g *access.Grants, extra ...int64) Seen {
	set := map[int64]bool{}
	var own []int64
	if g != nil {
		s := g.Directory(w.Published, w.MultiCompany)
		if s.All {
			return Seen{All: true}
		}
		for _, id := range s.IDs {
			set[id] = true
		}
		for d := range g.Memberships() {
			own = append(own, d)
		}
	}
	for _, d := range extra {
		set[d] = true
		own = append(own, d)
	}
	if !w.MultiCompany {
		for _, d := range w.Published {
			set[d] = true
		}
		for _, d := range own {
			for _, shared := range w.SharedTo[d] {
				set[shared] = true
			}
		}
	}
	ids := make([]int64, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return Seen{IDs: ids}
}

// SeenBy is what an account with these grants sees in the console and the
// API, and what its open sockets hear of (Sight). A scoped token without
// presence.view, a session that must enrol a second factor first and
// nobody see nothing.
func (w *World) SeenBy(g *access.Grants) Seen {
	if !g.SeesPresence() {
		return Seen{}
	}
	return w.DirectoryOf(g)
}

// DirectoryOf is the departments whose extensions an account with these
// grants knows by number and name: as the targets of phone keys and next
// to a person's picture. It says nothing of what they do, which takes
// SeenBy. For a person the two are the same; a scoped token that manages
// phones without presence.view has only this one.
func (w *World) DirectoryOf(g *access.Grants) Seen {
	if g == nil || g.Restricted {
		return Seen{}
	}
	return w.seen(g)
}

// Sight makes the audiences of live messages about extensions from one
// world: the receivers are those who see the extension in the API
// (SeenBy), asked for each socket with the grants it holds now. It keeps
// each answer, because a change of many extensions asks the same of every
// open socket.
type Sight struct {
	w    *World
	mu   sync.Mutex
	seen map[*access.Grants]Seen
}

// Sight returns the audiences of this world.
func (w *World) Sight() *Sight { return &Sight{w: w, seen: map[*access.Grants]Seen{}} }

// Sees reports whether an account with these grants sees the presence of
// the department.
func (s *Sight) Sees(g *access.Grants, department int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen, ok := s.seen[g]
	if !ok {
		seen = s.w.SeenBy(g)
		s.seen[g] = seen
	}
	return seen.Contains(department)
}

// Audience is who may learn what an extension of the department does:
// whoever sees it in the presence list, and the extension's own person.
func (s *Sight) Audience(extension, department int64) live.Audience {
	return live.Audience{Extensions: []string{strconv.FormatInt(extension, 10)}, Reach: func(v live.Granter) bool {
		g, ok := v.(*access.Grants)
		return ok && s.Sees(g, department)
	}}
}

// SeenFrom is what the person of an extension sees: their account's view
// plus the extension's own department. An extension without an account
// sees its department, and outside multi-company mode the published
// departments and those shared with it.
func (w *World) SeenFrom(extensionID int64) Seen {
	x, ok := w.Extensions[extensionID]
	if !ok {
		return Seen{}
	}
	var g *access.Grants
	if x.AccountID != nil {
		g = w.grants[*x.AccountID]
	}
	return w.seen(g, x.DepartmentID)
}

// MayPickUp reports whether the person of extension picker may pick up a
// call that rings at extension target: an extension of the same
// department when its rule is PickupDepartment, or an account with
// call.control in the target's department.
func (w *World) MayPickUp(picker, target int64) bool {
	return w.mayPickUp(picker, target, func(account int64) *access.Grants { return w.grants[account] })
}

// mayPickUp is MayPickUp with the picker's grants from grantsOf.
func (w *World) mayPickUp(picker, target int64, grantsOf func(account int64) *access.Grants) bool {
	p, ok1 := w.Extensions[picker]
	t, ok2 := w.Extensions[target]
	if !ok1 || !ok2 || !p.Enabled {
		return false
	}
	// A call that rings at one's own extension is one's own call.
	if picker == target {
		return true
	}
	rule := w.Pickup[t.DepartmentID]
	if rule == "" {
		rule = PickupDepartment
	}
	if rule == PickupDepartment && p.DepartmentID == t.DepartmentID {
		return true
	}
	if p.AccountID != nil {
		if g := grantsOf(*p.AccountID); g != nil && g.HasIn("call.control", t.DepartmentID) {
			return true
		}
	}
	return false
}

// scopeOf names a set of departments for Asterisk: the same set always
// gets the same id, made of lowercase letters and digits.
func (w *World) scopeOf(s Seen) (id string, departments []string) {
	ids := s.IDs
	if s.All {
		ids = w.Departments
	}
	for _, d := range ids {
		departments = append(departments, strconv.FormatInt(d, 10))
	}
	sort.Strings(departments)
	sum := sha256.Sum256([]byte(strings.Join(departments, ",")))
	return "v" + hex.EncodeToString(sum[:])[:12], departments
}
