package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

// The directory sync does for every directory account what a sign-in does
// for one (Account): names, the mail address and, with a group map, the
// roles follow the directory. With Directory.SyncCreate it also makes the
// accounts of people who never signed in. It runs every Directory.SyncHours
// (0: never) and when an admin asks for it.
//
// It never disables or deletes an account: entries that are gone are the
// job "directory entries" (gone.go). It touches only accounts of the
// directory, found as a sign-in finds them, and takes no account by its
// name. It changes nothing at all when
//
//   - the directory could not be reached, refused the search or any page of
//     it;
//   - the directory answered nobody while accounts are linked to it
//     (HeldEmpty), or left out hold_back_percent of them or more
//     (HeldMissing): a base DN or a filter changed by mistake, or a replica
//     that is not filled yet, answers like that;
//   - it would change the roles of hold_back_percent of the accounts or more
//     (HeldRoles), as when the service account no longer sees the groups. An
//     admin who saw the numbers may let it (SyncRun.AcceptRoles).

// SyncStateKey is the server_config key of the last sync.
const SyncStateKey = "identity.directory_sync"

// MaxSyncHours is the longest SyncHours: a week.
const MaxSyncHours = 168

// syncTick is how often the job looks whether a sync is due.
const syncTick = 5 * time.Minute

// syncTimeout ends a sync that hangs.
const syncTimeout = 10 * time.Minute

// Why a sync held back (SyncState.Held).
const (
	HeldEmpty   = "empty"
	HeldMissing = "missing"
	HeldRoles   = "roles"
)

// ErrSyncOff: the directory is off, or its settings cannot list people.
var ErrSyncOff = errors.New("directory_sync_off")

// SyncState is what a sync did, or with SyncRun.Dry would do.
type SyncState struct {
	// At is when the last sync that got an answer ran.
	At httpx.Time `json:"at"`
	// Failed is set while the directory does not answer: the last try
	// changed nothing, and At is the one before.
	Failed bool `json:"failed"`
	// Held says why it held back and changed nothing, "" when it did not.
	Held string `json:"held"`
	// People counts the entries the directory listed, Accounts the active
	// accounts linked to the directory, Missing the ones not among them.
	People   int `json:"people"`
	Accounts int `json:"accounts"`
	Missing  int `json:"missing"`
	// Updated counts accounts whose names or address changed, Roles those
	// whose roles changed, Created new ones.
	Updated int `json:"updated"`
	Roles   int `json:"roles"`
	Created int `json:"created"`
	// Skipped counts people without an account the sync could not make one
	// for: their username is taken, unusable, or two entries have it.
	Skipped int `json:"skipped"`
}

// ReadSyncState reads the last sync; false before the first one.
func ReadSyncState(ctx context.Context, q store.Querier) (SyncState, bool, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, SyncStateKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return SyncState{}, false, nil
	}
	if err != nil {
		return SyncState{}, false, err
	}
	var s SyncState
	if json.Unmarshal([]byte(raw), &s) != nil {
		return SyncState{}, false, nil
	}
	return s, true, nil
}

// SyncRun is one sync.
type SyncRun struct {
	// Dry works out what the sync would do and changes nothing.
	Dry bool
	// AcceptRoles lets it change the roles of many accounts at once
	// (HeldRoles): an admin saw how many.
	AcceptRoles bool
}

// syncAccount is a directory account as the sync compares it.
type syncAccount struct {
	id                    int64
	active                bool
	username, dn, entryID string
	email, first, last    string
	confirmed             bool
	systemRole            string
	departments           map[int64]string
}

// errDry rolls the transaction of a dry run back.
var errDry = errors.New("identity: a dry run changes nothing")

// SyncDirectory runs one sync.
func (s *Service) SyncDirectory(ctx context.Context, run SyncRun) (SyncState, error) {
	s.syncing.Lock()
	defer s.syncing.Unlock()
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	was, _, err := ReadSyncState(ctx, s.db)
	if err != nil {
		return SyncState{}, err
	}
	set, err := LoadDirectory(ctx, s.db)
	if err != nil {
		return SyncState{}, err
	}
	cfg, err := s.LDAPConfig(set)
	if err != nil {
		return SyncState{}, err
	}
	if !set.Enabled || set.Host == "" || !cfg.CanList() {
		return SyncState{}, ErrSyncOff
	}
	withRoles := len(set.GroupMap) > 0
	people, err := ldap.People(ctx, cfg, Dialer(set), withRoles)
	if err != nil {
		if !run.Dry {
			st := was
			st.Failed = true
			if serr := s.saveSync(ctx, st); serr != nil {
				return st, serr
			}
		}
		return SyncState{}, fmt.Errorf("%w: %w", authn.ErrDirectoryDown, err)
	}
	now := s.now()
	st := SyncState{At: httpx.TimeOf(now), People: len(people)}
	out, err := s.syncPeople(ctx, set, people, run, &st, now)
	if err != nil {
		return st, err
	}
	if run.Dry {
		return st, nil
	}
	s.appsEnded(out)
	if err := s.saveSync(ctx, st); err != nil {
		return st, err
	}
	if st.Held != "" && was.Held == "" {
		// The event log, which mails the admins (topic accounts)
		return st, eventlog.Write(ctx, s.db, eventlog.CodeDirectorySyncHeld, map[string]string{"reason": st.Held}, now)
	}
	return st, nil
}

func (s *Service) saveSync(ctx context.Context, st SyncState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.db.SetConfig(ctx, SyncStateKey, string(raw))
}

// syncPeople compares the listed people with the accounts, holds back where
// the answer looks like a fault, and brings each account up to date in a
// transaction of its own.
func (s *Service) syncPeople(ctx context.Context, set Directory, people []ldap.Listed, run SyncRun, st *SyncState, now time.Time) (Outcome, error) {
	var all Outcome
	accounts, err := s.syncAccounts(ctx)
	if err != nil {
		return all, err
	}
	byID, byDN := map[string]*syncAccount{}, map[string]*syncAccount{}
	for _, a := range accounts {
		if a.active {
			st.Accounts++
		}
		if a.entryID != "" {
			byID[a.entryID] = a
		}
		if key := ldap.DNKey(a.dn); key != "" {
			byDN[key] = a
		}
	}
	multi, err := access.MultiCompany(ctx, s.db)
	if err != nil {
		return all, err
	}
	mapping := set.Mapping()
	type work struct {
		person  Person
		account *syncAccount
		create  bool
		roles   bool
	}
	var todo []work
	names := map[string]int{}
	for _, l := range people {
		names[l.Username]++
	}
	seen := map[int64]bool{}
	changing := 0
	for _, l := range people {
		p := personOfEntry(l.Person)
		a := byID[l.EntryID]
		if l.EntryID == "" || a == nil {
			a = byDN[ldap.DNKey(l.DN)]
		}
		if a == nil {
			if !set.SyncCreate || l.Disabled || !l.IsPerson {
				continue
			}
			if names[l.Username] > 1 || l.GroupsErr != nil {
				st.Skipped++
				continue
			}
			todo = append(todo, work{person: p, create: true, roles: true})
			continue
		}
		if seen[a.id] {
			continue
		}
		seen[a.id] = true
		if !a.active || l.Disabled {
			// The job "directory entries" decides about these
			continue
		}
		roles := false
		if len(mapping.Rules) > 0 && l.GroupsErr == nil {
			d, err := Resolve(ctx, s.db, mapping, p.Matches, multi)
			if err != nil {
				return all, err
			}
			roles = !maps.Equal(d.Departments, a.departments) || a.systemRole != auth.RoleOwner && a.systemRole != d.SystemRole
			if roles {
				changing++
			}
		}
		if roles || a.differs(p) {
			todo = append(todo, work{person: p, account: a, roles: roles})
		}
	}
	for _, a := range accounts {
		if a.active && !seen[a.id] {
			st.Missing++
		}
	}
	switch {
	case st.Accounts > 0 && len(people) == 0:
		st.Held = HeldEmpty
	case tooMany(st.Missing, st.Accounts, set.HoldBackPercent):
		st.Held = HeldMissing
	case tooMany(changing, st.Accounts, set.HoldBackPercent) && !run.AcceptRoles:
		st.Held = HeldRoles
	}
	if st.Held != "" {
		st.Roles = changing
		return all, nil
	}
	for _, w := range todo {
		if err := ctx.Err(); err != nil {
			return all, err
		}
		rules := Rules{Create: w.create, Sync: true, Promoted: s.promoted, Moved: s.moved}
		rules.Mapping = mapping
		if !w.roles {
			// The groups say nothing new, or could not be read
			rules.Mapping.Rules = nil
		}
		var out Outcome
		err := s.db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			if _, out, err = Account(ctx, tx, directoryProof(), w.person, rules, auditlog.Actor{Name: "directory", Via: auditlog.ViaSystem}, now); err != nil {
				return err
			}
			if run.Dry {
				return errDry
			}
			return nil
		})
		switch {
		case err == nil, errors.Is(err, errDry):
		case errors.Is(err, authn.ErrCollision), errors.Is(err, authn.ErrNoAccount), errors.Is(err, authn.ErrDisabled),
			errors.Is(err, ErrUnusableName):
			// Another account has the name, the entry or the DN, or an admin
			// changed the account since it was read
			if w.create {
				st.Skipped++
			}
			continue
		default:
			return all, fmt.Errorf("sync %s: %w", w.person.Username, err)
		}
		if out.Created {
			st.Created++
			all.RolesChanged = true
			continue
		}
		if len(out.Changed) > 0 {
			st.Updated++
		}
		if out.RolesChanged {
			st.Roles++
		}
		all.RolesChanged = all.RolesChanged || out.RolesChanged
		all.Promoted = all.Promoted || out.Promoted
	}
	return all, nil
}

// differs reports whether the directory says something else of the person
// than the account does, as Account would write it.
func (a *syncAccount) differs(p Person) bool {
	first, last := names(p.DisplayName)
	email := usableEmail(p.Email)
	return (first != "" || last != "") && (first != a.first || last != a.last) ||
		email != "" && (email != a.email || !a.confirmed && a.systemRole == "") ||
		p.ExternalID != a.dn || p.EntryID != "" && p.EntryID != a.entryID
}

// syncAccounts reads the accounts linked to the directory with their roles.
func (s *Service) syncAccounts(ctx context.Context) (map[int64]*syncAccount, error) {
	rows, err := s.db.Query(ctx, `SELECT id, status, username, external_id, directory_entry_id, email, email_confirmed, first_name, last_name, system_role
		FROM accounts WHERE identity_source = 'ldap'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*syncAccount{}
	for rows.Next() {
		a := &syncAccount{departments: map[int64]string{}}
		var status string
		var confirmed int
		if err := rows.Scan(&a.id, &status, &a.username, &a.dn, &a.entryID, &a.email, &confirmed, &a.first, &a.last, &a.systemRole); err != nil {
			return nil, err
		}
		a.active, a.confirmed = status == access.StatusActive, confirmed == 1
		out[a.id] = a
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	members, err := s.db.Query(ctx, `SELECT m.account_id, m.department_id, m.role FROM memberships m JOIN accounts a ON a.id = m.account_id
		WHERE a.identity_source = 'ldap'`)
	if err != nil {
		return nil, err
	}
	defer members.Close()
	for members.Next() {
		var id, dept int64
		var role string
		if err := members.Scan(&id, &dept, &role); err != nil {
			return nil, err
		}
		if a := out[id]; a != nil {
			a.departments[dept] = role
		}
	}
	return out, members.Err()
}

// personOfEntry is a directory entry as the account rules need it.
func personOfEntry(p ldap.Person) Person {
	return Person{Source: authn.SourceLDAP, ExternalID: p.DN, EntryID: p.EntryID, Username: p.Username, Email: p.Email,
		EmailVerified: true, DisplayName: p.DisplayName, Photo: p.Photo, GroupsUnknown: p.GroupsErr != nil,
		Matches: func(group string) bool { return ldap.GroupMatches(group, p) }}
}

// RunSyncs runs a sync whenever one is due.
func (s *Service) RunSyncs(ctx context.Context) {
	t := time.NewTicker(syncTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			due, err := s.SyncDue(ctx)
			if err != nil {
				jobs.Ran(ctx, err)
				s.log("WARN: directory sync: %v", err)
				continue
			}
			if !due {
				continue
			}
			got, err := s.SyncDirectory(ctx, SyncRun{})
			jobs.Ran(ctx, err)
			switch {
			case err != nil:
				s.log("WARN: directory sync: %v", err)
			case got.Held != "":
				s.log("WARN: the directory sync held back (%s): %d people listed, %d of %d accounts missing, roles of %d would change",
					got.Held, got.People, got.Missing, got.Accounts, got.Roles)
			case got.Updated+got.Roles+got.Created > 0:
				s.log("Directory sync: %d accounts updated, roles of %d changed, %d created", got.Updated, got.Roles, got.Created)
			}
		}
	}
}

// SyncDue reports whether SyncHours passed since the last sync that got an
// answer. One the directory did not answer is tried again at the next tick.
func (s *Service) SyncDue(ctx context.Context) (bool, error) {
	set, err := LoadDirectory(ctx, s.db)
	if err != nil || !set.Enabled || set.SyncHours == 0 {
		return false, err
	}
	was, ran, err := ReadSyncState(ctx, s.db)
	if err != nil {
		return false, err
	}
	return !ran || s.now().Sub(was.At.Time) >= time.Duration(set.SyncHours)*time.Hour, nil
}

// checkSync refuses sync settings that cannot work.
func checkSync(d Directory) error {
	if d.SyncHours < 0 || d.SyncHours > MaxSyncHours {
		return ErrSyncHours
	}
	if d.SyncHours > 0 && (strings.TrimSpace(d.BaseDN) == "" || d.DirectBindDN != "") {
		return ErrSyncNeedsSearch
	}
	return nil
}
