package identity

import (
	"context"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A directory account keeps the DN of its entry, and a sign-in of another
// entry of the same name is refused (findExternal). When the person's
// entry moved, an admin gives the account the new entry on the server
// (neopbx-server forget-directory-entry USERNAME [--dn DN], BindEntry),
// so no sign-in ever takes an account by its name.

// The refusals of BindEntry.
var (
	ErrNotDirectoryAccount = errors.New("the account does not sign in through the directory")
	ErrDirectoryOff        = errors.New("no directory is set up")
	ErrNoEntry             = errors.New("the directory has no entry that signs in as this account")
	ErrSeveralEntries      = errors.New("the directory has more than one entry that would sign in as this account")
	ErrEntryOfAnotherName  = errors.New("the entry signs in under another name")
	ErrEntryTaken          = errors.New("another account has this entry")
)

// EntryRefusal is a refusal with the entries or the account it is about.
type EntryRefusal struct {
	Err error
	// DNs are the entries of ErrSeveralEntries, the DN of the others.
	DNs []string
	// Name is the entry's name (ErrEntryOfAnotherName) or the account
	// that has the entry (ErrEntryTaken).
	Name string
}

func (e *EntryRefusal) Error() string {
	switch {
	case errors.Is(e.Err, ErrSeveralEntries):
		return e.Err.Error() + ": " + strings.Join(e.DNs, "; ")
	case e.Name != "":
		return e.Err.Error() + ": " + e.Name
	}
	return e.Err.Error()
}
func (e *EntryRefusal) Unwrap() error { return e.Err }

// Rebound is what BindEntry did.
type Rebound struct {
	Username string
	Old, New string
	// Unchanged is set when the account had this entry already.
	Unchanged bool
	// Ended is what ended with the change of entry.
	Ended lifecycle.Ended
}

func lockEntryID(ctx context.Context, tx *store.Tx, entryID string) error {
	if tx.Dialect() != store.Postgres || entryID == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext(current_schema()), hashtext(?))`, entryID)
	return err
}

func learnEntryID(ctx context.Context, tx *store.Tx, proof signinproof.Proof, accountID int64, previous, entryID string) error {
	if entryID == "" || entryID == previous {
		return nil
	}
	if err := authn.ProvedFor(ctx, tx, proof, accountID); err != nil {
		return err
	}
	if err := lockEntryID(ctx, tx, entryID); err != nil {
		return err
	}
	// <> '' lets SQLite use the partial index, as in dnTaken
	_, err := tx.Exec(ctx, `UPDATE accounts SET directory_entry_id = ? WHERE id = ? AND directory_entry_id = ?
		AND NOT EXISTS (SELECT 1 FROM accounts WHERE identity_source = 'ldap' AND directory_entry_id = ? AND directory_entry_id <> '' AND id <> ?)`,
		entryID, accountID, previous, entryID, accountID)
	return err
}

func checkEntryAvailable(ctx context.Context, tx *store.Tx, accountID int64, dn, entryID string) error {
	if err := lockEntryID(ctx, tx, entryID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT username, external_id, directory_entry_id FROM accounts WHERE identity_source = 'ldap' AND id <> ?`, accountID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var other, otherDN, otherID string
		if err := rows.Scan(&other, &otherDN, &otherID); err != nil {
			return err
		}
		if ldap.SameDN(otherDN, dn) || entryID != "" && otherID == entryID {
			return &EntryRefusal{Err: ErrEntryTaken, Name: other}
		}
	}
	return rows.Err()
}

// entryFor finds the entry an account of the name can sign in with: the
// one at dn, else the only one the directory has for the name. It answers
// the entry's DN and unique id. The directory's user filter must find it
// and its name must be the account's.
func entryFor(ctx context.Context, set Directory, sealer *auth.Sealer, username, dn string) (string, string, error) {
	if set.Host == "" {
		return "", "", ErrDirectoryOff
	}
	cfg, err := LDAPConfigOf(sealer, set)
	if err != nil {
		return "", "", err
	}
	dial := Dialer(set)
	dn = strings.TrimSpace(dn)
	if dn == "" {
		list, err := ldap.Candidates(ctx, cfg, dial, username)
		if err != nil {
			return "", "", err
		}
		switch len(list) {
		case 0:
			return "", "", ErrNoEntry
		case 1:
			dn = list[0]
		default:
			return "", "", &EntryRefusal{Err: ErrSeveralEntries, DNs: list}
		}
	}
	name, id, ok, err := ldap.EntryName(ctx, cfg, dial, dn)
	if err != nil {
		return "", "", err
	}
	if !ok {
		return "", "", ErrNoEntry
	}
	if name != "" && name != username {
		return "", "", &EntryRefusal{Err: ErrEntryOfAnotherName, Name: name}
	}
	return dn, id, nil
}

// BindEntry gives a directory account an entry: dn when it is set, else
// the one entry the directory has for the account's name. The entry must
// be one the directory's user filter finds and that signs in under the
// account's name, and no other account's. Another entry may be another
// person, so the change ends every credential the account had, as a
// provider's link does (lifecycle.EndCredentials): sessions, app
// sessions, API tokens, passkeys, the second factor and the rest. The
// audit log says account.directory_entry_changed with both DNs and what
// ended.
//
// For an account with a system role it needs proof (decision P151d).
func BindEntry(ctx context.Context, db *store.DB, proof signinproof.Proof, sealer *auth.Sealer, username, dn string, actor auditlog.Actor, now time.Time) (Rebound, error) {
	a, found, err := authn.FindAccount(ctx, db, username)
	if err != nil {
		return Rebound{}, err
	}
	if !found {
		return Rebound{}, authn.ErrNoAccount
	}
	out := Rebound{Username: a.Username, Old: a.ExternalID}
	if a.IdentitySource != authn.SourceLDAP {
		return out, ErrNotDirectoryAccount
	}
	set, err := LoadDirectory(ctx, db)
	if err != nil {
		return out, err
	}
	entryID := ""
	if dn, entryID, err = entryFor(ctx, set, sealer, a.Username, dn); err != nil {
		return out, err
	}
	out.New = dn
	err = db.InTx(ctx, func(tx *store.Tx) error {
		if err := checkEntryAvailable(ctx, tx, a.ID, dn, entryID); err != nil {
			return err
		}
		if err := authn.ProvedFor(ctx, tx, proof, a.ID); err != nil {
			return err
		}
		if ldap.SameDN(dn, a.ExternalID) && (!ldap.SameKindOfID(entryID, a.DirectoryEntryID) || entryID == a.DirectoryEntryID) {
			out.Unchanged = true
			if entryID != "" && entryID != a.DirectoryEntryID {
				_, err := tx.Exec(ctx, `UPDATE accounts SET directory_entry_id = ? WHERE id = ?`, entryID, a.ID)
				return err
			}
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET external_id = ?, directory_dn_key = ?, directory_entry_id = ?, directory_gone_since = NULL,
			directory_unchecked_since = NULL, directory_unchecked_late = 0, updated_at = ? WHERE id = ?`,
			dn, ldap.DNKey(dn), entryID, store.TimeValue(now), a.ID); err != nil {
			return err
		}
		ended, err := lifecycle.EndCredentials(ctx, tx, proof, a.ID, now)
		if err != nil {
			return err
		}
		out.Ended = ended
		if err := notePhones(ctx, tx, a.Username, "directory", ended, now); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "account.directory_entry_changed", TargetType: "account",
			TargetID: strconv.FormatInt(a.ID, 10), Details: endedDetails(map[string]any{"username": a.Username, "previous_dn": a.ExternalID,
				"dn": dn, "previous_entry_id": a.DirectoryEntryID, "entry_id": entryID}, ended)})
	})
	if err != nil {
		return out, fmt.Errorf("save the entry: %w", err)
	}
	return out, nil
}
