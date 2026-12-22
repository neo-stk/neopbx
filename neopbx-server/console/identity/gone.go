package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

// A directory account signs in with its directory password only while the
// directory has its entry. What signs in without the password (a passkey,
// a session, an app session, an API token) follows the entry too.
//
// An entry is followed by its unique id where the directory gives one
// (entryUUID, objectGUID; auth/ldap, entryid.go), which the account keeps
// (accounts.directory_entry_id): the job fills it in the first time it
// finds the entry at the account's DN, a sign-in when it signs in. An
// entry found by its id under another DN moved (an OU renamed or moved)
// and is the same person: the account takes the new DN. An entry at the
// account's DN with another id is another person (EntryReplaced). Without
// an id the DN alone decides, as before.
//
//   - A passkey sign-in asks the directory each time (directory.Holds) and
//     passes only when the user filter finds the entry and it is not
//     disabled; a directory that cannot be reached refuses it.
//   - The job "directory entries" (CheckEntries, every EntryInterval) asks
//     for the entry of every directory account and disables an account
//     only on a clear answer for that entry (missing, disabled in Active
//     Directory, or replaced) heard in two runs in a row. A replaced
//     entry's account loses every credential too (lifecycle.EndCredentials)
//     and changes holder only by an admin's action (BindEntry). The job
//     enables the accounts it disabled again when their entry is back,
//     unless an admin enabled or disabled them meanwhile. Followed by its
//     DN alone, an entry that was missing and is back may be another
//     person's, so that account comes back with its credentials ended.
//
// The job never acts on a search that found less than it should: an entry
// the user filter no longer finds, outside the base DN, a referral, a
// directory that cannot be reached. A search the directory refused for one
// entry is that entry's alone: the others are still checked. Accounts it
// could not check for longer than the directory's unchecked_alert_hours
// are marked late, which the Admin home and the event log tell the admins
// (markUnchecked). When the directory says of hold_back_percent of the
// entries or more at once that they are gone, it holds back and tells the
// admins instead.

// EntryInterval is how often the job asks the directory for the entries
// of the directory accounts.
const EntryInterval = 15 * time.Minute

// confirmAfter is how long the job waits between hearing that an entry is
// gone and disabling the account: the next run must hear it again.
const confirmAfter = EntryInterval / 2

// CheckStateKey is the server_config key of the job's last run.
const CheckStateKey = "identity.directory_check"

// CheckState is the job's last run, for the Admin home.
type CheckState struct {
	At httpx.Time `json:"at"`
	// Held is set when the directory said of too many entries at once
	// that they are gone and the job changed nothing.
	Held bool `json:"held"`
	// Gone and Accounts count the entries the directory said are gone and
	// the active directory accounts asked for.
	Gone     int `json:"gone"`
	Accounts int `json:"accounts"`
	// Unchecked counts the active accounts whose entry the run could not
	// check, Late those marked late (accounts.directory_unchecked_late).
	Unchecked int `json:"unchecked"`
	Late      int `json:"late"`
}

// ReadCheckState reads the job's last run; false before the first one.
func ReadCheckState(ctx context.Context, q store.Querier) (CheckState, bool, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, CheckStateKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return CheckState{}, false, nil
	}
	if err != nil {
		return CheckState{}, false, err
	}
	var s CheckState
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return CheckState{}, false, nil
	}
	return s, true, nil
}

// Holds asks the directory whether the account's entry still signs in:
// the entry of its id wherever it is now, else the one at its DN.
func (d directory) Holds(ctx context.Context, a authn.Account) error {
	set, err := LoadDirectory(ctx, d.s.db)
	if err != nil {
		return err
	}
	cfg, err := d.s.LDAPConfig(set)
	if err != nil {
		return authn.ErrDirectoryDown
	}
	answers, err := ldap.EntryStates(ctx, cfg, Dialer(set), []ldap.EntryRef{{DN: a.ExternalID, ID: a.DirectoryEntryID, Name: a.Username}})
	if err != nil {
		d.s.log("directory entry of %s: %v", a.Username, err)
		return authn.ErrDirectoryDown
	}
	switch answers[0].State {
	case ldap.EntryHere:
		return nil
	case ldap.EntryUnchecked:
		d.s.log("directory entry of %s: %v", a.Username, answers[0].Err)
		return authn.ErrDirectoryDown
	}
	return authn.ErrEntryGone
}

// Checked is what CheckEntries did.
type Checked struct {
	// Accounts is how many active directory accounts it asked for.
	Accounts int
	// Waiting names the accounts whose entry it heard gone for the first
	// time, Disabled those it disabled, Enabled those it enabled again.
	Waiting, Disabled, Enabled []string
	// Moved names the accounts whose entry it found under a new DN.
	Moved []string
	// Unchecked counts the accounts whose entry it could not check: the
	// directory refused the search, or the answer proved nothing.
	Unchecked int
	// Held is set when the directory said of too many entries at once
	// that they are gone, and nothing was disabled.
	Held bool
	// here are the active accounts whose entry is there, for their photos
	// (RefreshPhotos).
	here []hereEntry
}

type hereEntry struct {
	account int64
	entry   ldap.EntryRef
}

// tooMany says whether gone of active entries at once looks like a fault
// of the directory or its settings rather than people who left: all of
// several, or at least three and percent of them or more.
func tooMany(gone, active, percent int) bool {
	return (gone >= 2 && gone == active) || (gone >= 3 && 100*gone >= percent*active)
}

// goneState is whether an answer says the entry no longer signs in, and
// why: the reason the job writes when it disables the account.
func goneState(st ldap.EntryState) (string, bool) {
	switch st {
	case ldap.EntryMissing:
		return "missing", true
	case ldap.EntryDisabled:
		return "disabled", true
	case ldap.EntryReplaced:
		return "replaced", true
	}
	return "", false
}

// ownedElsewhere turns the answer for an account followed by its DN alone
// into EntryReplaced when another account's entry, found by its id, now
// sits at that DN: the account's own entry is gone, and another person's
// entry moved into its place. It is then disabled like any account whose
// entry is gone, and keeps no access through the other person's entry. An
// id attribute that several people share is no such move: the owner's
// entry is still at its own DN.
func ownedElsewhere(list []entryAccount, answers []ldap.EntryAnswer) {
	owner := map[string]int{}
	for i, a := range list {
		if a.entryID != "" {
			owner[a.entryID] = i
		}
	}
	for i, a := range list {
		ans := answers[i]
		if a.entryID != "" || ans.ID == "" || (ans.State != ldap.EntryHere && ans.State != ldap.EntryDisabled) {
			continue
		}
		o, ok := owner[ans.ID]
		if !ok || o == i {
			continue
		}
		moved := answers[o]
		if (moved.State == ldap.EntryHere || moved.State == ldap.EntryDisabled) && moved.DN != "" && ldap.SameDN(moved.DN, a.dn) {
			answers[i] = ldap.EntryAnswer{State: ldap.EntryReplaced, ID: ans.ID}
		}
	}
}

// entryAccount is a directory account as the job reads it.
type entryAccount struct {
	id           int64
	name, dn     string
	entryID      string
	active       bool
	goneSince    time.Time
	disabledByUs bool
	// reason is why the job disabled it: missing, disabled or replaced
	reason string
}

// CheckEntries runs the check once (see the top of this file).
func CheckEntries(ctx context.Context, db *store.DB, sealer *auth.Sealer, now time.Time) (Checked, error) {
	var out Checked
	set, err := LoadDirectory(ctx, db)
	if err != nil {
		return out, err
	}
	var at EntryAt
	if set.Enabled && set.Host != "" {
		if cfg, err := LDAPConfigOf(sealer, set); err == nil {
			dial := Dialer(set)
			at = func(ctx context.Context, dn string) (string, string, bool, error) {
				return ldap.EntryName(ctx, cfg, dial, dn)
			}
		}
	}
	if err := FillDNKeys(ctx, db, now, at); err != nil {
		return out, err
	}
	if !set.Enabled || set.Host == "" {
		// Nothing is asked, so nothing is late
		_, err := db.Exec(ctx, `UPDATE accounts SET directory_unchecked_since = NULL, directory_unchecked_late = 0
			WHERE directory_unchecked_since IS NOT NULL OR directory_unchecked_late <> 0`)
		return out, err
	}
	var list []entryAccount
	rows, err := db.Query(ctx, `SELECT id, username, external_id, directory_entry_id, status, directory_gone_since,
		directory_disabled_at IS NOT NULL, directory_disabled_reason FROM accounts
		WHERE identity_source = 'ldap' AND (status = ? OR directory_disabled_at IS NOT NULL) ORDER BY id`, access.StatusActive)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var a entryAccount
		var status string
		var since httpx.Time
		if err := rows.Scan(&a.id, &a.name, &a.dn, &a.entryID, &status, &since, &a.disabledByUs, &a.reason); err != nil {
			rows.Close()
			return out, err
		}
		a.active = status == access.StatusActive
		a.goneSince = since.Time
		list = append(list, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	was, _, err := ReadCheckState(ctx, db)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, nil
	}
	for _, a := range list {
		if a.active {
			out.Accounts++
		}
	}
	answers, err := askEntries(ctx, sealer, set, list)
	if err != nil {
		// Nobody was checked: that counts towards the admins' notice
		out.Unchecked = out.Accounts
		var unchecked []int64
		for _, a := range list {
			unchecked = append(unchecked, a.id)
		}
		late, lerr := markUnchecked(ctx, db, set, unchecked, nil, was, now)
		if lerr != nil {
			return out, lerr
		}
		// The rest of the last run's state stays
		st := was
		st.Late, st.Unchecked = late, out.Unchecked
		raw, _ := json.Marshal(st)
		if lerr := db.SetConfig(ctx, CheckStateKey, string(raw)); lerr != nil {
			return out, lerr
		}
		return out, err
	}
	ownedElsewhere(list, answers)
	for i, a := range list {
		// An account without a DN (its entry was released) has no entry
		// to ask for: it is gone until an admin binds it (BindEntry)
		if a.dn == "" {
			answers[i] = ldap.EntryAnswer{State: ldap.EntryMissing}
		}
	}
	gone := 0
	for index, account := range list {
		if !account.active {
			continue
		}
		state := answers[index].State
		if state == ldap.EntryUnclear || state == ldap.EntryUnchecked {
			out.Unchecked++
		} else if _, ok := goneState(state); ok {
			gone++
		}
	}
	out.Held = tooMany(gone, out.Accounts-out.Unchecked, set.HoldBackPercent)
	actor := auditlog.Actor{Via: auditlog.ViaSystem}
	if out.Moved, err = followAll(ctx, db, list, answers, actor, now); err != nil {
		return out, err
	}
	var unchecked, checked []int64
	for i, a := range list {
		ans := answers[i]
		var err error
		switch ans.State {
		case ldap.EntryUnclear, ldap.EntryUnchecked:
			unchecked = append(unchecked, a.id)
			continue
		}
		checked = append(checked, a.id)
		reason, isGone := goneState(ans.State)
		switch {
		case ans.State == ldap.EntryHere:
			if a.active {
				out.here = append(out.here, hereEntry{account: a.id, entry: ldap.EntryRef{DN: ans.DN, ID: ans.ID, Name: a.name}})
			}
			var back bool
			if back, err = entryBack(ctx, db, a, actor, now); err == nil && back {
				out.Enabled = append(out.Enabled, a.name)
			}
		case !isGone:
		case !a.active:
			// Disabled by the job before: a DN that now holds another
			// person's entry ends what the account had
			if reason == "replaced" && a.disabledByUs && a.reason != "replaced" {
				err = replacedWhileDisabled(ctx, db, a, ans, actor, now)
			}
		case out.Held:
		case a.goneSince.IsZero():
			_, err = db.Exec(ctx, `UPDATE accounts SET directory_gone_since = ? WHERE id = ?`, store.TimeValue(now), a.id)
			out.Waiting = append(out.Waiting, a.name)
		case now.Sub(a.goneSince) < confirmAfter:
		default:
			var disabled bool
			disabled, err = disableGone(ctx, db, a, ans, reason, actor, now)
			if errors.Is(err, lifecycle.ErrLastOwner) {
				err = nil
			}
			if err == nil && disabled {
				out.Disabled = append(out.Disabled, a.name)
			}
		}
		if err != nil {
			return out, err
		}
	}
	late, err := markUnchecked(ctx, db, set, unchecked, checked, was, now)
	if err != nil {
		return out, err
	}
	state := CheckState{At: httpx.TimeOf(now), Held: out.Held, Gone: gone, Accounts: out.Accounts, Unchecked: out.Unchecked, Late: late}
	raw, _ := json.Marshal(state)
	if err := db.SetConfig(ctx, CheckStateKey, string(raw)); err != nil {
		return out, err
	}
	// The event log, which mails the admins (topic accounts)
	if out.Held && !was.Held {
		if err := eventlog.Write(ctx, db, eventlog.CodeDirectoryCheckHeld, map[string]string{"gone": itoa(int64(gone)),
			"accounts": itoa(int64(out.Accounts))}, now); err != nil {
			return out, err
		}
	}
	for code, names := range map[string][]string{eventlog.CodeDirectoryDisabled: out.Disabled, eventlog.CodeDirectoryEnabled: out.Enabled} {
		if len(names) == 0 {
			continue
		}
		if err := eventlog.Write(ctx, db, code, map[string]string{"count": itoa(int64(len(names))), "names": nameList(names)}, now); err != nil {
			return out, err
		}
	}
	return out, nil
}

// PhotoInterval is how often the job reads the photos of the entries: they
// change rarely, and are far larger than what the check asks for.
const PhotoInterval = 6 * time.Hour

// RefreshPhotos takes the directory photos that changed since they were
// last seen, for the accounts whose entry a check found, so that a person
// who does not sign in with the password for weeks has the new one too
// (#1100). A photo removed in the directory goes here as well.
func RefreshPhotos(ctx context.Context, db *store.DB, sealer *auth.Sealer, pics *pictures.Service, got Checked) error {
	if pics == nil || len(got.here) == 0 {
		return nil
	}
	if on, err := pictures.FromSignIn(ctx, db); err != nil || !on {
		return err
	}
	set, err := LoadDirectory(ctx, db)
	if err != nil {
		return err
	}
	cfg, err := LDAPConfigOf(sealer, set)
	if err != nil {
		return err
	}
	refs := make([]ldap.EntryRef, len(got.here))
	for i, h := range got.here {
		refs[i] = h.entry
	}
	return ldap.Photos(ctx, cfg, Dialer(set), refs, func(i int, photo []byte) {
		switch {
		case len(photo) > 0:
			pics.TakeNow(ctx, got.here[i].account, pictures.SourceDirectory, photo)
		case cfg.DirectBindDN == "":
			// With a direct bind the sign-in reads the photo as the person;
			// what the job may not see is not gone
			pics.Drop(got.here[i].account, pictures.SourceDirectory)
		}
	})
}

// askEntries asks the directory for the entries of the accounts.
func askEntries(ctx context.Context, sealer *auth.Sealer, set Directory, list []entryAccount) ([]ldap.EntryAnswer, error) {
	cfg, err := LDAPConfigOf(sealer, set)
	if err != nil {
		return nil, err
	}
	refs := make([]ldap.EntryRef, len(list))
	for i, a := range list {
		refs[i] = ldap.EntryRef{DN: a.dn, ID: a.entryID, Name: a.name}
	}
	return ldap.EntryStates(ctx, cfg, Dialer(set), refs)
}

// followAll keeps what the directory said of the entries that are there
// (follow), up to 500 accounts in a transaction. It names the accounts
// whose entry moved.
func followAll(ctx context.Context, db *store.DB, list []entryAccount, answers []ldap.EntryAnswer, actor auditlog.Actor, now time.Time) ([]string, error) {
	var todo []int
	for i, a := range list {
		ans := answers[i]
		if ans.State != ldap.EntryHere && ans.State != ldap.EntryDisabled {
			continue
		}
		if ans.Moved(ldap.EntryRef{DN: a.dn, ID: a.entryID}) || ans.ID != "" && ans.ID != a.entryID && !ldap.SameKindOfID(ans.ID, a.entryID) {
			todo = append(todo, i)
		}
	}
	var moved []string
	for len(todo) > 0 {
		part := todo[:min(len(todo), 500)]
		todo = todo[len(part):]
		var names []string
		err := db.InTx(ctx, func(tx *store.Tx) error {
			names = names[:0]
			for _, i := range part {
				ok, err := follow(ctx, tx, list[i], answers[i], actor, now)
				if err != nil {
					return err
				}
				if ok {
					names = append(names, list[i].name)
				}
			}
			return nil
		})
		if err != nil {
			return moved, err
		}
		moved = append(moved, names...)
	}
	return moved, nil
}

// follow keeps what the directory said of an entry that is there: its id
// the first time (or of another attribute, after the setting changed),
// and the DN it moved to, which the audit log says
// (account.directory_entry_moved). A DN another directory account has is
// left alone. It reports whether the entry moved.
func follow(ctx context.Context, tx *store.Tx, a entryAccount, ans ldap.EntryAnswer, actor auditlog.Actor, now time.Time) (bool, error) {
	if err := authn.ProvedFor(ctx, tx, directoryProof(), a.id); err != nil {
		return false, err
	}
	ref := ldap.EntryRef{DN: a.dn, ID: a.entryID}
	newID := ans.ID != "" && ans.ID != a.entryID && !ldap.SameKindOfID(ans.ID, a.entryID)
	moved := ans.Moved(ref)
	var done bool
	err := func() error {
		if newID {
			if err := learnEntryID(ctx, tx, directoryProof(), a.id, a.entryID, ans.ID); err != nil {
				return err
			}
		}
		if !moved {
			return nil
		}
		if taken, err := dnTaken(ctx, tx, a.id, ans.DN); err != nil || taken {
			return err
		}
		if ok, err := claim(ctx, tx, `UPDATE accounts SET external_id = ?, directory_dn_key = ?, updated_at = ? WHERE id = ? AND external_id = ?`,
			ans.DN, ldap.DNKey(ans.DN), store.TimeValue(now), a.id, a.dn); err != nil || !ok {
			return err
		}
		done = true
		return auditlog.WriteForAccount(ctx, tx, actor, a.id, auditlog.Entry{Action: "account.directory_entry_moved", TargetType: "account",
			TargetID: itoa(a.id), Details: map[string]any{"username": a.name, "previous_dn": a.dn, "dn": ans.DN}})
	}()
	return done, err
}

// entryBack clears what the job heard of an entry that is there, and
// enables an account the job disabled (unless an admin enabled or
// disabled it since). It reports whether it enabled the account.
func entryBack(ctx context.Context, db *store.DB, a entryAccount, actor auditlog.Actor, now time.Time) (bool, error) {
	if a.goneSince.IsZero() && (a.active || !a.disabledByUs) {
		return false, nil
	}
	enabled := false
	err := db.InTx(ctx, func(tx *store.Tx) error {
		if !a.goneSince.IsZero() {
			if _, err := tx.Exec(ctx, `UPDATE accounts SET directory_gone_since = NULL WHERE id = ?`, a.id); err != nil {
				return err
			}
		}
		if a.active || !a.disabledByUs {
			return nil
		}
		// Only while the account is still the job's: an admin may have
		// enabled or disabled it since the list was read
		if ok, err := claim(ctx, tx, `UPDATE accounts SET updated_at = ? WHERE id = ? AND status = ? AND directory_disabled_at IS NOT NULL`,
			store.TimeValue(now), a.id, access.StatusDisabled); err != nil || !ok {
			return err
		}
		if err := lifecycle.Enable(ctx, tx, directoryProof(), a.id, now); err != nil {
			return err
		}
		enabled = true
		details := map[string]any{"username": a.name, "dn": a.dn, "reason": a.reason}
		// Followed by its DN alone, an entry the directory had no object
		// of and has again is a new object, which may be another person's
		// (a directory that reuses a name): the account comes back with
		// nothing of its former holder's, as after a change of entry. With
		// an id the entry is the same object (a restored one), and an
		// entry Active Directory disabled and enabled again is too: both
		// keep their credentials.
		if a.reason == "missing" && a.entryID == "" {
			ended, err := lifecycle.EndCredentials(ctx, tx, directoryProof(), a.id, now)
			if err != nil {
				return err
			}
			if err := notePhones(ctx, tx, a.name, "directory", ended, now); err != nil {
				return err
			}
			details = endedDetails(details, ended)
		}
		return auditlog.WriteForAccount(ctx, tx, actor, a.id, auditlog.Entry{Action: "account.directory_entry_back", TargetType: "account",
			TargetID: itoa(a.id), Details: details})
	})
	return enabled, err
}

// disableGone disables an account whose entry the directory said twice
// is gone, only while the account is as the list was read (an admin who
// disabled it meanwhile keeps it). A DN that holds another person's entry
// (replaced) ends every credential of the account too: it changes holder
// only by an admin's action (BindEntry). It reports whether it disabled
// the account.
func disableGone(ctx context.Context, db *store.DB, a entryAccount, ans ldap.EntryAnswer, reason string, actor auditlog.Actor, now time.Time) (bool, error) {
	disabled := false
	err := db.InTx(ctx, func(tx *store.Tx) error {
		if ok, err := claim(ctx, tx, `UPDATE accounts SET directory_gone_since = NULL WHERE id = ? AND status = ? AND directory_gone_since IS NOT NULL`,
			a.id, access.StatusActive); err != nil || !ok {
			return err
		}
		disabled = true
		if err := lifecycle.Disable(ctx, tx, directoryProof(), a.id, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET directory_disabled_at = ?, directory_disabled_reason = ?, directory_gone_since = NULL WHERE id = ?`,
			store.TimeValue(now), reason, a.id); err != nil {
			return err
		}
		details := map[string]any{"username": a.name, "dn": a.dn, "reason": reason}
		if reason == "replaced" {
			var err error
			if details, err = endReplaced(ctx, tx, a, ans, details, now); err != nil {
				return err
			}
		}
		return auditlog.WriteForAccount(ctx, tx, actor, a.id, auditlog.Entry{Action: "account.directory_entry_gone", TargetType: "account",
			TargetID: itoa(a.id), Details: details})
	})
	return disabled, err
}

// replacedWhileDisabled is an account the job disabled for an entry that
// was missing or disabled, whose DN now holds an entry of another id: the
// reason becomes replaced and every credential ends.
func replacedWhileDisabled(ctx context.Context, db *store.DB, a entryAccount, ans ldap.EntryAnswer, actor auditlog.Actor, now time.Time) error {
	return db.InTx(ctx, func(tx *store.Tx) error {
		if ok, err := claim(ctx, tx, `UPDATE accounts SET directory_disabled_reason = 'replaced' WHERE id = ? AND status = ?
			AND directory_disabled_at IS NOT NULL AND directory_disabled_reason <> 'replaced'`, a.id, access.StatusDisabled); err != nil || !ok {
			return err
		}
		details, err := endReplaced(ctx, tx, a, ans, map[string]any{"username": a.name, "dn": a.dn, "reason": "replaced"}, now)
		if err != nil {
			return err
		}
		return auditlog.WriteForAccount(ctx, tx, actor, a.id, auditlog.Entry{Action: "account.directory_entry_gone", TargetType: "account",
			TargetID: itoa(a.id), Details: details})
	})
}

// endReplaced ends the credentials of an account whose DN holds another
// entry, and adds what ended and both ids to the audit details.
func endReplaced(ctx context.Context, tx *store.Tx, a entryAccount, ans ldap.EntryAnswer, details map[string]any, now time.Time) (map[string]any, error) {
	ended, err := lifecycle.EndCredentials(ctx, tx, directoryProof(), a.id, now)
	if err != nil {
		return nil, err
	}
	if err := notePhones(ctx, tx, a.name, "directory", ended, now); err != nil {
		return nil, err
	}
	details["entry_id"], details["entry_id_now"] = a.entryID, ans.ID
	return endedDetails(details, ended), nil
}

// markUnchecked keeps when the job first could not check each account's
// entry, and marks those it could not check for longer than the
// directory's unchecked_alert_hours as late (People's Not checked, the
// Admin home). When accounts became late and none were before, the event
// log tells the admins (accounts.directory_unchecked).
func markUnchecked(ctx context.Context, db *store.DB, set Directory, unchecked, checked []int64, was CheckState, now time.Time) (int, error) {
	for len(checked) > 0 {
		n := min(len(checked), 500)
		in, args := store.In(checked[:n])
		if _, err := db.Exec(ctx, `UPDATE accounts SET directory_unchecked_since = NULL, directory_unchecked_late = 0
			WHERE (directory_unchecked_since IS NOT NULL OR directory_unchecked_late <> 0) AND id IN `+in, args...); err != nil {
			return 0, err
		}
		checked = checked[n:]
	}
	for len(unchecked) > 0 {
		n := min(len(unchecked), 500)
		in, args := store.In(unchecked[:n])
		if _, err := db.Exec(ctx, `UPDATE accounts SET directory_unchecked_since = ? WHERE directory_unchecked_since IS NULL AND id IN `+in,
			append([]any{store.TimeValue(now)}, args...)...); err != nil {
			return 0, err
		}
		unchecked = unchecked[n:]
	}
	cutoff := now.Add(-time.Duration(set.UncheckedAlertHours) * time.Hour)
	if _, err := db.Exec(ctx, `UPDATE accounts SET directory_unchecked_late = 1 WHERE identity_source = 'ldap'
		AND directory_unchecked_late = 0 AND directory_unchecked_since IS NOT NULL AND directory_unchecked_since <= ?`,
		store.TimeValue(cutoff)); err != nil {
		return 0, err
	}
	late, err := lateCount(ctx, db)
	if err != nil {
		return 0, err
	}
	if late > 0 && was.Late == 0 {
		if err := eventlog.Write(ctx, db, eventlog.CodeDirectoryUnchecked, map[string]string{"count": itoa(int64(late)),
			"hours": itoa(int64(set.UncheckedAlertHours))}, now); err != nil {
			return 0, err
		}
	}
	return late, nil
}

// lateCount counts the active directory accounts marked late.
func lateCount(ctx context.Context, q store.Querier) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE identity_source = 'ldap' AND status = ? AND directory_unchecked_late = 1`,
		access.StatusActive).Scan(&n)
	return n, err
}

// claim runs a conditional UPDATE of one account and says whether it
// matched, so the job acts on an account only while it is as the job read
// it.
func claim(ctx context.Context, tx *store.Tx, query string, args ...any) (bool, error) {
	res, err := tx.Exec(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// nameList is up to ten names, for an event's sentence.
func nameList(names []string) string {
	if len(names) > 10 {
		return strings.Join(names[:10], ", ") + ", …"
	}
	return strings.Join(names, ", ")
}
