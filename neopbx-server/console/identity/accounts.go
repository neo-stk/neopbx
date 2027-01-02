package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/linktext"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

// Person is someone a directory or a provider signed in, as the account
// rules need them.
type Person struct {
	// Source is authn.SourceLDAP or authn.SourceOIDC.
	Source string
	// ProviderID is the OpenID Connect provider, 0 for the directory.
	ProviderID int64
	// ExternalID is the provider's sub or the directory entry's DN.
	ExternalID string
	// EntryID is the directory entry's unique id (ldap.Person.EntryID),
	// "" for a provider's person and an entry without one.
	EntryID string
	// Username is the name the account gets, lower-cased.
	Username      string
	Email         string
	EmailVerified bool
	DisplayName   string
	// Picture is the provider's picture claim (an https or data:
	// address); Photo the directory entry's photo. Both are taken beside
	// the sign-in (console/pictures).
	Picture string
	Photo   []byte
	// NoPicture is set when the provider said everything it has of the
	// person and named no picture (#1147).
	NoPicture bool
	// Matches reports whether a group map entry names one of the person's
	// groups.
	Matches func(group string) bool
	// GroupsUnknown: the source could not say which groups the person is
	// in, so Matches proves nothing and roles stay as they are.
	GroupsUnknown bool
	// GroupsMissing: a provider that sends the groups claim did not this time,
	// and granted less than it was asked for or did not say what it granted. The
	// sign-in changes no roles then and makes no account.
	GroupsMissing bool
}

// Rules are what a source allows.
type Rules struct {
	// Create makes an account for a person without one.
	Create bool
	// LinkByEmail links a local account whose confirmed e-mail address
	// is the person's verified address (providers only).
	LinkByEmail bool
	// Sync: the directory sync asks, not the person (sync.go). What it
	// changes is in the audit log, with the sync as the actor.
	Sync    bool
	Mapping Mapping
	// Linked runs in the transaction of a link, after the account's
	// earlier credentials ended: the notice to the account's address.
	// provider is the provider's name.
	Linked func(ctx context.Context, tx *store.Tx, a authn.Account, provider string, ended lifecycle.Ended) error
	// ProviderName is the provider's name, for Linked.
	ProviderName string
	// Promoted runs in the transaction in which the group mapping gave an
	// account its first system role: the owners' notice, naming the
	// mapping as the cause (decision P151f). source is the account's
	// identity source, provider the provider's name ("" for the
	// directory).
	Promoted func(ctx context.Context, tx *store.Tx, a authn.Account, source, provider string) error
	// Moved runs in the transaction in which the group mapping changed an
	// account's memberships or system role: in multi-company mode the
	// extensions it held in a company it left stay there (#766).
	Moved func(ctx context.Context, tx *store.Tx, account int64, actor auditlog.Actor) error
}

// Desired is the roles a person's groups give: department roles by
// department and an optional system role.
type Desired struct {
	Departments map[int64]string
	SystemRole  string
}

// rankOf is a role's rank, 0 for an unknown role.
func rankOf(ctx context.Context, q store.Querier, role string) (int, bool, error) {
	info, ok, err := access.FindRole(ctx, q, role)
	if err != nil || !ok {
		return 0, false, err
	}
	return info.Rank(), info.System(), nil
}

// Resolve applies a mapping to a person: for each department the highest
// role of the rules that match (the first rule's of two on one rank), and
// the highest system role. A person no rule matches gets the default
// department and role. In multi-company mode only the department of the
// highest role stays.
func Resolve(ctx context.Context, q store.Querier, m Mapping, matches func(string) bool, multiCompany bool) (Desired, error) {
	d := Desired{Departments: map[int64]string{}}
	rank := map[int64]int{}
	systemRank := 0
	matched := false
	for _, r := range m.Rules {
		if matches == nil || !matches(r.Group) {
			continue
		}
		n, system, err := rankOf(ctx, q, r.Role)
		if err != nil {
			return d, err
		}
		if n == 0 {
			continue
		}
		matched = true
		if system {
			if n > systemRank {
				d.SystemRole, systemRank = r.Role, n
			}
			continue
		}
		if n > rank[r.DepartmentID] {
			d.Departments[r.DepartmentID], rank[r.DepartmentID] = r.Role, n
		}
	}
	if !matched || len(d.Departments) == 0 && d.SystemRole == "" {
		d.Departments = map[int64]string{m.DefaultDepartmentID: m.DefaultRole}
		return d, nil
	}
	if len(d.Departments) == 0 {
		d.Departments[m.DefaultDepartmentID] = m.DefaultRole
	}
	if multiCompany && len(d.Departments) > 1 {
		var keep int64
		best := -1
		for _, r := range m.Rules {
			if role, ok := d.Departments[r.DepartmentID]; ok && role == r.Role && rank[r.DepartmentID] > best {
				keep, best = r.DepartmentID, rank[r.DepartmentID]
			}
		}
		d.Departments = map[int64]string{keep: d.Departments[keep]}
	}
	return d, nil
}

// apply makes the account's memberships and system role the desired ones.
// The owner role is never given or taken here. It reports whether
// anything changed, and the departments the account was or is in.
func apply(ctx context.Context, tx *store.Tx, proof signinproof.Proof, a authn.Account, d Desired) (changed bool, touched []int64, err error) {
	if err := authn.ProvedFor(ctx, tx, proof, a.ID); err != nil {
		return false, nil, err
	}
	rows, err := tx.Query(ctx, `SELECT department_id, role FROM memberships WHERE account_id = ?`, a.ID)
	if err != nil {
		return false, nil, err
	}
	have := map[int64]string{}
	for rows.Next() {
		var id int64
		var role string
		if err := rows.Scan(&id, &role); err != nil {
			rows.Close()
			return false, nil, err
		}
		have[id] = role
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, nil, err
	}
	for id := range have {
		if _, keep := d.Departments[id]; !keep {
			if err := access.RemoveMembership(ctx, tx, proof, a.ID, id); err != nil {
				return false, nil, err
			}
			changed = true
		}
	}
	for id, role := range d.Departments {
		if have[id] == role {
			continue
		}
		if err := access.SetMembership(ctx, tx, proof, a.ID, id, role); err != nil {
			return false, nil, err
		}
		changed = true
	}
	if a.SystemRole != auth.RoleOwner && a.SystemRole != d.SystemRole {
		if err := lifecycle.LockHeldRoles(ctx, tx, a.ID); err != nil {
			return false, nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET system_role = ? WHERE id = ?`, d.SystemRole, a.ID); err != nil {
			return false, nil, err
		}
		if a.SystemRole == "" && d.SystemRole != "" {
			if err := lifecycle.FirstSystemRole(ctx, tx, proof, a.ID, time.Now()); err != nil {
				return false, nil, err
			}
		}
		changed = true
	}
	for id := range d.Departments {
		have[id] = ""
	}
	return changed, slices.Sorted(maps.Keys(have)), nil
}

// names splits a display name into first and last name at the last space.
func names(display string) (string, string) {
	display = strings.TrimSpace(display)
	// A name with a link is never stored: it would reach sign-in mails
	// (P151). The account keeps the name it has.
	if linktext.InName(display) {
		return "", ""
	}
	if utf8.RuneCountInString(display) > 200 {
		display = string([]rune(display)[:200])
	}
	i := strings.LastIndex(display, " ")
	if i <= 0 {
		return cut(display), ""
	}
	return cut(display[:i]), cut(display[i+1:])
}

func cut(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 100 {
		return string([]rune(s)[:100])
	}
	return s
}

// usableEmail is the address when it reads as one, else "".
func usableEmail(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || (authn.Profile{Email: s}).Check() != nil {
		return ""
	}
	return s
}

// ErrEntryChanged is a directory sign-in whose name belongs to a
// directory account of another entry (another DN). It is an
// authn.ErrCollision.
var ErrEntryChanged = fmt.Errorf("%w: the account belongs to another directory entry", authn.ErrCollision)

// EntryError is ErrEntryChanged with the account and both entries, for the
// audit entry of the refusal: another DN, or the account's DN with an
// entry of another id in it.
type EntryError struct {
	AccountID          int64
	Username           string
	StoredDN, SignInDN string
	StoredID, SignInID string
}

func (e *EntryError) Error() string { return ErrEntryChanged.Error() }
func (e *EntryError) Unwrap() error { return ErrEntryChanged }

// accountID reads one account id, false when there is none.
func accountID(ctx context.Context, q store.Querier, query string, args ...any) (int64, bool, error) {
	var id int64
	err := q.QueryRow(ctx, query, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// findExternal finds the account of a person: a provider's by provider
// and sub; a directory account by its entry's id wherever the entry is
// now, else by its entry's DN, else by its name when its stored DN is the
// same entry in another spelling (ldap.SameDN). A directory account of
// the name whose entry is another one (another DN, or the account's DN
// with an entry of another id in it), or that has none, is an
// *EntryError: in a directory whose name attribute is not unique, or that
// gave a departed person's DN to a new entry, another entry never gets
// in. An admin gives an account another entry on the server (BindEntry).
func findExternal(ctx context.Context, q store.Querier, p Person) (authn.Account, bool, error) {
	if p.Source == authn.SourceOIDC {
		id, ok, err := accountID(ctx, q, `SELECT id FROM accounts WHERE identity_source = 'oidc' AND identity_provider_id = ? AND external_id = ?`,
			p.ProviderID, p.ExternalID)
		if !ok {
			return authn.Account{}, false, err
		}
		return authn.GetAccount(ctx, q, id)
	}
	if p.EntryID != "" {
		id, ok, err := accountID(ctx, q, `SELECT id FROM accounts WHERE identity_source = 'ldap' AND directory_entry_id = ? AND directory_entry_id <> ''`, p.EntryID)
		if err != nil {
			return authn.Account{}, false, err
		}
		if ok {
			a, found, err := authn.GetAccount(ctx, q, id)
			if err != nil {
				return a, found, err
			}
			// An id is the account's only with its DN or its name: an id
			// attribute people can write, set to a colleague's value, or one
			// several people share, never signs in to another's account. The
			// DN and the name decide then, as without an id.
			if found && (ldap.SameDN(a.ExternalID, p.ExternalID) || a.Username == p.Username) {
				return a, true, nil
			}
		}
	}
	holders, err := dnHolders(ctx, q, p.ExternalID)
	if err != nil {
		return authn.Account{}, false, err
	}
	if len(holders) > 1 {
		// Two accounts hold the DN, from before the keys: a sign-in never
		// picks one of them. The directory job or an administrator settles
		// it first (decision P151a)
		return authn.Account{}, false, &EntryError{AccountID: holders[0], SignInDN: p.ExternalID, SignInID: p.EntryID}
	}
	id, ok := int64(0), len(holders) == 1
	if ok {
		id = holders[0]
	}
	if !ok {
		if id, ok, err = accountID(ctx, q, `SELECT id FROM accounts WHERE identity_source = 'ldap' AND username = ?`, p.Username); !ok {
			return authn.Account{}, false, err
		}
	}
	a, found, err := authn.GetAccount(ctx, q, id)
	if err != nil || !found {
		return a, found, err
	}
	if !ldap.SameDN(a.ExternalID, p.ExternalID) || ldap.SameKindOfID(a.DirectoryEntryID, p.EntryID) && a.DirectoryEntryID != p.EntryID {
		return authn.Account{}, false, &EntryError{AccountID: a.ID, Username: a.Username, StoredDN: a.ExternalID, SignInDN: p.ExternalID,
			StoredID: a.DirectoryEntryID, SignInID: p.EntryID}
	}
	return a, true, nil
}

// dnHolders are the directory accounts that hold the DN: by its key, or
// without a key with the same DN in any spelling. More than one is a DN
// two accounts held before the keys (FillDNKeys).
func dnHolders(ctx context.Context, q store.Querier, dn string) ([]int64, error) {
	key := ldap.DNKey(dn)
	if key == "" {
		return nil, nil
	}
	rows, err := q.Query(ctx, `SELECT id, external_id, directory_dn_key FROM accounts WHERE identity_source = 'ldap' AND external_id <> ''
		AND (directory_dn_key = ? OR directory_dn_key = '') ORDER BY id`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		var ext, k string
		if err := rows.Scan(&id, &ext, &k); err != nil {
			return nil, err
		}
		if k == key || (k == "" && ldap.DNKey(ext) == key) {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// Outcome says what Account did, for the audit entry of the sign-in.
type Outcome struct {
	Created, Linked, RolesChanged bool
	// Promoted says the group mapping gave the account its first system
	// role, which ended its app sign-ins (lifecycle.FirstSystemRole)
	Promoted bool
	// Changed names what followed the source: name, email or dn.
	Changed []string
}

// Account finds, links or makes the account of a person, under the
// rules, inside tx:
//
//  1. The account of this source, provider and id (a directory account by
//     its entry's DN in any spelling; findExternal)
//     is the person's. Its e-mail address (a provider's only when
//     verified) and name follow the source; with a group map its roles
//     follow the groups, unless those could not be read.
//  2. Else with LinkByEmail and a verified address: the one local account
//     with that address as a confirmed one (an admin set it, or the
//     person confirmed it by mail: authn.Account.EmailConfirmed) becomes
//     the provider's account. Every credential it had ends
//     (lifecycle.EndCredentials) and rules.Linked tells it. An account
//     with a system role is never linked this way.
//  3. Else with Create: a new account, unless the name is taken
//     (authn.ErrCollision) or its roles hang on groups that could not be
//     read (authn.ErrDirectoryDown).
//  4. Else authn.ErrNoAccount.
//
// A disabled account is authn.ErrDisabled.
//
// Its writes of an account's sign-in, state and role take the proof of the
// caller: the directory's own (signinproof.DirectorySync) or a provider's
// sign-in (signinproof.ProviderSignIn), which links no account with a
// system role (decision P151d).
func Account(ctx context.Context, tx *store.Tx, proof signinproof.Proof, p Person, rules Rules, actor auditlog.Actor, now time.Time) (authn.Account, Outcome, error) {
	var out Outcome
	multi, err := access.MultiCompany(ctx, tx)
	if err != nil {
		return authn.Account{}, out, err
	}
	desired, err := Resolve(ctx, tx, rules.Mapping, p.Matches, multi)
	if err != nil {
		return authn.Account{}, out, err
	}
	first, last := names(p.DisplayName)
	email := usableEmail(p.Email)
	a, found, err := findExternal(ctx, tx, p)
	if err != nil {
		return authn.Account{}, out, err
	}
	if !found && p.Source == authn.SourceOIDC && rules.LinkByEmail && p.EmailVerified && email != "" {
		var ids []int64
		// An address the account's holder typed and never confirmed links
		// nothing: anyone could have typed a colleague's
		rows, err := tx.Query(ctx, `SELECT id FROM accounts WHERE identity_source = 'local' AND system_role = '' AND email_confirmed = 1
			AND lower(email) = lower(?)`, email)
		if err != nil {
			return authn.Account{}, out, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return authn.Account{}, out, err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return authn.Account{}, out, err
		}
		if len(ids) == 1 {
			if err := authn.ProvedFor(ctx, tx, proof, ids[0]); err != nil {
				return authn.Account{}, out, err
			}
			if _, err := tx.Exec(ctx, `UPDATE accounts SET identity_source = 'oidc', identity_provider_id = ?, external_id = ?,
				updated_at = ? WHERE id = ?`, p.ProviderID, p.ExternalID, store.TimeValue(now), ids[0]); err != nil {
				return authn.Account{}, out, err
			}
			ended, err := lifecycle.EndCredentials(ctx, tx, proof, ids[0], now)
			if err != nil {
				return authn.Account{}, out, err
			}
			if a, found, err = authn.GetAccount(ctx, tx, ids[0]); err != nil {
				return authn.Account{}, out, err
			}
			out.Linked = true
			actor.ID, actor.Name = a.ID, a.Username
			if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "account.identity_linked", TargetType: "account",
				TargetID: itoa(a.ID), Details: endedDetails(map[string]any{"identity_source": p.Source, "provider_id": itoa(p.ProviderID)},
					ended)}); err != nil {
				return authn.Account{}, out, err
			}
			if err := notePhones(ctx, tx, a.Username, rules.ProviderName, ended, now); err != nil {
				return authn.Account{}, out, err
			}
			if rules.Linked != nil {
				if err := rules.Linked(ctx, tx, a, rules.ProviderName, ended); err != nil {
					return authn.Account{}, out, err
				}
			}
		}
	}
	if found {
		if a.Status != access.StatusActive {
			return a, out, authn.ErrDisabled
		}
		// An address the provider did not verify never replaces the
		// account's; the directory's count as verified. One that follows
		// the source is confirmed.
		confirmed := a.EmailConfirmed
		if email == "" || !p.EmailVerified {
			email = a.Email
		} else {
			confirmed = true
		}
		if a.SystemRole != "" {
			// What SetEmail stores for an account with a system role: a new
			// address waits for its holder's confirmation, the address it
			// has stays as it is, so a sign-in does not write it again
			confirmed = email == a.Email && a.EmailConfirmed
		}
		if first == "" && last == "" {
			first, last = a.FirstName, a.LastName
		}
		if p.Source == authn.SourceLDAP {
			// The entry moved to a DN another directory account has: the
			// nightly check leaves such a move alone (follow), and so does
			// the sign-in, so two accounts never share a DN
			if !ldap.SameDN(a.ExternalID, p.ExternalID) {
				taken, err := dnTaken(ctx, tx, a.ID, p.ExternalID)
				if err != nil {
					return authn.Account{}, out, err
				}
				if taken {
					return authn.Account{}, out, &EntryError{AccountID: a.ID, Username: a.Username, StoredDN: a.ExternalID,
						SignInDN: p.ExternalID, StoredID: a.DirectoryEntryID, SignInID: p.EntryID}
				}
			}
			if err := heardOf(ctx, tx, proof, a, p, actor, now); err != nil {
				return authn.Account{}, out, err
			}
		}
		if p.Source == authn.SourceOIDC {
			if err := SignedInAtProvider(ctx, tx, a.ID, now); err != nil {
				return authn.Account{}, out, err
			}
		}
		if email != a.Email || confirmed != a.EmailConfirmed || first != a.FirstName || last != a.LastName ||
			(p.Source == authn.SourceLDAP && a.ExternalID != p.ExternalID) {
			ext := a.ExternalID
			if p.Source == authn.SourceLDAP {
				ext = p.ExternalID
			}
			if first != a.FirstName || last != a.LastName {
				out.Changed = append(out.Changed, "name")
			}
			if email != a.Email || confirmed != a.EmailConfirmed {
				out.Changed = append(out.Changed, "email")
			}
			if !ldap.SameDN(ext, a.ExternalID) && p.Source == authn.SourceLDAP {
				out.Changed = append(out.Changed, "dn")
			}
			if err := authn.ProvedFor(ctx, tx, proof, a.ID); err != nil {
				return authn.Account{}, out, err
			}
			if _, err := tx.Exec(ctx, `UPDATE accounts SET first_name = ?, last_name = ?, external_id = ?, updated_at = ? WHERE id = ?`,
				first, last, ext, store.TimeValue(now), a.ID); err != nil {
				return authn.Account{}, out, err
			}
			if p.Source == authn.SourceLDAP {
				if err := setDNKey(ctx, tx, proof, a.ID, ext); err != nil {
					return authn.Account{}, out, err
				}
			}
			if email != a.Email || confirmed != a.EmailConfirmed {
				if err := authn.SetEmail(ctx, tx, proof, a.ID, email, confirmed, now); err != nil {
					return authn.Account{}, out, err
				}
			}
			if rules.Sync && len(out.Changed) > 0 {
				if err := auditlog.WriteForAccount(ctx, tx, actor, a.ID, auditlog.Entry{Action: "account.directory_synced", TargetType: "account",
					TargetID: itoa(a.ID), Details: map[string]any{"username": a.Username, "changed": out.Changed}}); err != nil {
					return authn.Account{}, out, err
				}
			}
		}
		// An owner may be the last who can sign in: they get in without the
		// groups, and their roles stay
		ownerKept := p.GroupsMissing && a.SystemRole == auth.RoleOwner
		if len(rules.Mapping.Rules) > 0 && !p.GroupsUnknown && !ownerKept {
			had := a.SystemRole
			var touched []int64
			if out.RolesChanged, touched, err = apply(ctx, tx, proof, a, desired); err != nil {
				return authn.Account{}, out, err
			}
			// Refused, and nothing changes
			if out.RolesChanged && p.GroupsMissing {
				return authn.Account{}, out, fmt.Errorf("%w: the provider sent no groups and did not grant all it was asked for, or did not say so", ErrRefused)
			}
			if out.RolesChanged && rules.Moved != nil {
				if err := rules.Moved(ctx, tx, a.ID, syncActor(p, rules, actor)); err != nil {
					return authn.Account{}, out, err
				}
			}
			if out.RolesChanged {
				// The sync changed the roles, not the account (P151f)
				if err := auditlog.WriteForDepartments(ctx, tx, syncActor(p, rules, actor), touched, auditlog.Entry{Action: "account.roles_synced", TargetType: "account",
					TargetID: itoa(a.ID), Details: map[string]any{"identity_source": p.Source, "system_role": desired.SystemRole,
						"departments": departmentRoles(desired)}}); err != nil {
					return authn.Account{}, out, err
				}
			}
			if had == "" && desired.SystemRole != "" {
				out.Promoted = true
				if rules.Promoted != nil {
					if err := rules.Promoted(ctx, tx, a, p.Source, rules.ProviderName); err != nil {
						return authn.Account{}, out, err
					}
				}
			}
		}
		if len(rules.Mapping.Rules) > 0 && p.Source == authn.SourceOIDC && (p.GroupsUnknown || ownerKept) {
			reason := "too_many_groups"
			if ownerKept {
				reason = "no_groups"
			}
			if err := rolesKept(ctx, tx, a, reason, syncActor(p, rules, actor), now); err != nil {
				return authn.Account{}, out, err
			}
		}
		a, _, err = authn.GetAccount(ctx, tx, a.ID)
		return a, out, err
	}
	if !rules.Create {
		return authn.Account{}, out, authn.ErrNoAccount
	}
	if len(rules.Mapping.Rules) > 0 && p.GroupsMissing {
		return authn.Account{}, out, fmt.Errorf("%w: the provider sent no groups for a new person", ErrRefused)
	}
	if len(rules.Mapping.Rules) > 0 && p.GroupsUnknown && p.Source == authn.SourceLDAP {
		return authn.Account{}, out, authn.ErrDirectoryDown
	}
	if _, taken, err := authn.FindAccount(ctx, tx, p.Username); err != nil {
		return authn.Account{}, out, err
	} else if taken {
		return authn.Account{}, out, authn.ErrCollision
	}
	n := authn.NewAccount{
		Username: p.Username, Profile: authn.Profile{Email: email, FirstName: first, LastName: last},
		IdentitySource: p.Source, IdentityProviderID: p.ProviderID, ExternalID: p.ExternalID, EmailConfirmed: p.EmailVerified,
	}
	id, err := authn.CreateAccount(ctx, tx, proof, n, now)
	if errors.Is(err, authn.ErrUsername) {
		return authn.Account{}, out, ErrUnusableName
	}
	if errors.Is(err, authn.ErrUsernameTaken) {
		return authn.Account{}, out, authn.ErrCollision
	}
	if err != nil {
		return authn.Account{}, out, err
	}
	if p.Source == authn.SourceLDAP {
		if err := setDNKey(ctx, tx, proof, id, p.ExternalID); err != nil {
			return authn.Account{}, out, err
		}
	}
	if err := learnEntryID(ctx, tx, proof, id, "", p.EntryID); err != nil {
		return authn.Account{}, out, err
	}
	if p.Source == authn.SourceOIDC {
		if err := SignedInAtProvider(ctx, tx, id, now); err != nil {
			return authn.Account{}, out, err
		}
	}
	a, _, err = authn.GetAccount(ctx, tx, id)
	if err != nil {
		return authn.Account{}, out, err
	}
	_, touched, err := apply(ctx, tx, proof, a, desired)
	if err != nil {
		return authn.Account{}, out, err
	}
	if desired.SystemRole != "" {
		out.Promoted = true
		if rules.Promoted != nil {
			if err := rules.Promoted(ctx, tx, a, p.Source, rules.ProviderName); err != nil {
				return authn.Account{}, out, err
			}
		}
		// The sync gave the role, not the account it made (P151f)
		if err := auditlog.WriteForDepartments(ctx, tx, syncActor(p, rules, actor), touched, auditlog.Entry{Action: "account.roles_synced", TargetType: "account",
			TargetID: itoa(a.ID), Details: map[string]any{"identity_source": p.Source, "system_role": desired.SystemRole,
				"departments": departmentRoles(desired)}}); err != nil {
			return authn.Account{}, out, err
		}
	}
	out.Created = true
	created := "account.created_by_directory_sync"
	if !rules.Sync {
		created = "account.created_at_sign_in"
		actor.ID, actor.Name = a.ID, a.Username
	}
	if err := auditlog.WriteForAccount(ctx, tx, actor, a.ID, auditlog.Entry{Action: created, TargetType: "account", TargetID: itoa(a.ID),
		Details: map[string]any{"identity_source": p.Source, "provider_id": itoa(p.ProviderID),
			"system_role": desired.SystemRole, "departments": departmentRoles(desired)}}); err != nil {
		return authn.Account{}, out, err
	}
	a, _, err = authn.GetAccount(ctx, tx, a.ID)
	return a, out, err
}

// SignedInAtProvider records that a provider account signed in or
// stepped up at its provider now (authn.ProviderStale).
func SignedInAtProvider(ctx context.Context, q store.Querier, id int64, now time.Time) error {
	_, err := q.Exec(ctx, `UPDATE accounts SET provider_signed_in_at = ?, provider_sign_in_due = NULL WHERE id = ? AND identity_source = 'oidc'`, store.TimeValue(now), id)
	return err
}

// heardOf records a directory sign-in on its account: the entry is there,
// so the job's marks of an entry it found gone or could not check go; the
// entry's id is kept (the first time, or when the directory gives one of
// another attribute); and an entry found by its id under another DN moved,
// which the audit log says (account.directory_entry_moved). The DN itself
// is written by Account.
func heardOf(ctx context.Context, tx *store.Tx, proof signinproof.Proof, a authn.Account, p Person, actor auditlog.Actor, now time.Time) error {
	if err := learnEntryID(ctx, tx, proof, a.ID, a.DirectoryEntryID, p.EntryID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET directory_gone_since = NULL, directory_unchecked_since = NULL,
		directory_unchecked_late = 0 WHERE id = ?`, a.ID); err != nil {
		return err
	}
	if ldap.SameDN(a.ExternalID, p.ExternalID) {
		return nil
	}
	actor.ID, actor.Name = a.ID, a.Username
	// In each of the person's departments, as the job writes it (#1714)
	return auditlog.WriteForAccount(ctx, tx, actor, a.ID, auditlog.Entry{Action: "account.directory_entry_moved", TargetType: "account",
		TargetID: itoa(a.ID), Details: map[string]any{"username": a.Username, "previous_dn": a.ExternalID, "dn": p.ExternalID}})
}

func departmentRoles(d Desired) map[string]string {
	out := map[string]string{}
	for id, role := range d.Departments {
		out[itoa(id)] = role
	}
	return out
}

// endedDetails adds what lifecycle.EndCredentials ended, and the phones
// that kept working, to an audit entry's details.
func endedDetails(d map[string]any, e lifecycle.Ended) map[string]any {
	d["sessions_ended"] = e.Sessions
	d["app_sessions_ended"] = e.AppSessions
	d["api_access_revoked"] = e.Tokens
	d["webauthn_credentials_removed"] = e.Passkeys
	d["second_factor_removed"] = e.SecondFactor
	d["voicemail_pin_reset"] = e.VoicemailPIN
	d["hotdesk_pin_reset"] = e.HotDeskPIN
	phones := e.Phones
	if phones == nil {
		phones = []lifecycle.Phone{}
	}
	d["phones_kept"] = phones
	return d
}

// notePhones tells the admins, through the event log (which mails the
// topic accounts), which phones of the account's extension kept working
// after its holder changed, so they can set them up again.
func notePhones(ctx context.Context, tx *store.Tx, username, source string, e lifecycle.Ended, now time.Time) error {
	if len(e.Phones) == 0 {
		return nil
	}
	return eventlog.Write(ctx, tx, eventlog.CodeLinkedPhonesKept, map[string]string{"username": username, "source": source,
		"phones": lifecycle.PhoneNames(e.Phones)}, now)
}

// rolesKept writes that a person's roles stayed as they were, once in a day:
// their provider's token names too many groups for them to be read, or, for an
// owner, none where it did before.
func rolesKept(ctx context.Context, tx *store.Tx, a authn.Account, reason string, actor auditlog.Actor, now time.Time) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'account.roles_kept' AND at > ? AND target_id = ?`,
		store.TimeValue(now.Add(-24*time.Hour)), itoa(a.ID)).Scan(&n); err != nil || n > 0 {
		return err
	}
	return auditlog.WriteForAccount(ctx, tx, actor, a.ID, auditlog.Entry{Action: "account.roles_kept", TargetType: "account",
		TargetID: itoa(a.ID), Details: map[string]any{"username": a.Username, "reason": reason}})
}

// syncActor is who the event log names for a change the directory or a
// provider's group mapping made: the sync, not the account (decision
// P151f).
func syncActor(p Person, rules Rules, actor auditlog.Actor) auditlog.Actor {
	name := rules.ProviderName
	if p.Source == authn.SourceLDAP || name == "" {
		name = "directory"
	}
	return auditlog.Actor{Name: name, Via: auditlog.ViaSystem, IP: actor.IP}
}
