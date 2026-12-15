package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A directory account's DN belongs to one account. accounts.directory_dn_key
// holds ldap.DNKey of the DN, the one spelling every spelling of the same
// entry shares, under a unique index (migration 0071): the sign-in, the
// job's follow and BindEntry compare by it, as SameDN does.

// ReleasedKey is the server_config row with the directory accounts whose
// entry the server released last, newest first, for the directory
// settings page.
const ReleasedKey = "identity.released_entries"

// releasedKeep is how many released accounts the row keeps.
const releasedKeep = 20

// Why an entry was released.
const (
	// ReleasedSharedDN: the account held a DN another, older account
	// holds too; the older one keeps it.
	ReleasedSharedDN = "shared_dn"
	// ReleasedByAdmin: an admin released the entry of a disabled account,
	// so the person whose entry is there now can sign in.
	ReleasedByAdmin = "admin"
)

// Released is an account whose directory entry the server released.
type Released struct {
	Username string     `json:"username"`
	DN       string     `json:"dn"`
	Reason   string     `json:"reason"`
	At       httpx.Time `json:"at"`
}

// ErrNotDisabled refuses to release the entry of an account that is not
// disabled.
var ErrNotDisabled = errors.New("the account is not disabled")

// dnTaken reports whether another directory account holds the DN.
func dnTaken(ctx context.Context, q store.Querier, account int64, dn string) (bool, error) {
	key := ldap.DNKey(dn)
	if key == "" {
		return false, nil
	}
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE identity_source = 'ldap' AND id <> ? AND directory_dn_key = ?`,
		account, key).Scan(&n)
	return n > 0, err
}

// setDNKey stores the key of the account's DN.
func setDNKey(ctx context.Context, tx *store.Tx, account int64, dn string) error {
	_, err := tx.Exec(ctx, `UPDATE accounts SET directory_dn_key = ? WHERE id = ?`, ldap.DNKey(dn), account)
	return err
}

// FillDNKeys gives the directory accounts without a DN key theirs, oldest
// account first. An account whose DN an older one holds already loses it:
// its DN and id are released, the audit log says
// account.directory_entry_released (reason shared_dn), and the directory
// settings page lists it. The job then treats it as an account whose entry
// is gone, until an admin binds it to an entry (BindEntry).
func FillDNKeys(ctx context.Context, db *store.DB, now time.Time) error {
	return db.InTx(ctx, func(tx *store.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, username, external_id FROM accounts
			WHERE identity_source = 'ldap' AND external_id <> '' AND directory_dn_key = '' ORDER BY id`)
		if err != nil {
			return err
		}
		type row struct {
			id       int64
			name, dn string
		}
		var list []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.name, &r.dn); err != nil {
				rows.Close()
				return err
			}
			list = append(list, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range list {
			taken, err := dnTaken(ctx, tx, r.id, r.dn)
			if err != nil {
				return err
			}
			if !taken {
				if err := setDNKey(ctx, tx, r.id, r.dn); err != nil {
					return err
				}
				continue
			}
			if err := release(ctx, tx, r.id, r.name, r.dn, ReleasedSharedDN, auditlog.Actor{Via: auditlog.ViaSystem}, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReleaseEntry lets go of the directory entry of a disabled directory
// account: its DN and id are cleared, so the person whose entry is at
// that DN now (one whose entry moved there) signs in and takes it. The
// account stays disabled and needs BindEntry before it signs in again.
func ReleaseEntry(ctx context.Context, db *store.DB, username string, actor auditlog.Actor, now time.Time) (Released, error) {
	var out Released
	err := db.InTx(ctx, func(tx *store.Tx) error {
		a, found, err := authn.FindAccount(ctx, tx, username)
		if err != nil {
			return err
		}
		if !found {
			return authn.ErrNoAccount
		}
		if a.IdentitySource != authn.SourceLDAP {
			return ErrNotDirectoryAccount
		}
		if a.Status != access.StatusDisabled {
			return ErrNotDisabled
		}
		out = Released{Username: a.Username, DN: a.ExternalID, Reason: ReleasedByAdmin, At: httpx.TimeOf(now)}
		return release(ctx, tx, a.ID, a.Username, a.ExternalID, ReleasedByAdmin, actor, now)
	})
	return out, err
}

// release clears an account's DN, key and id, writes the audit entry and
// puts the account on the directory settings page's list.
func release(ctx context.Context, tx *store.Tx, account int64, username, dn, reason string, actor auditlog.Actor, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE accounts SET external_id = '', directory_dn_key = '', directory_entry_id = '', updated_at = ?
		WHERE id = ?`, store.TimeValue(now), account); err != nil {
		return err
	}
	if err := writeForAccount(ctx, tx, actor, account, auditlog.Entry{Action: "account.directory_entry_released",
		TargetType: "account", TargetID: itoa(account), Details: map[string]any{"username": username, "dn": dn, "reason": reason}}); err != nil {
		return err
	}
	list, err := ReleasedEntries(ctx, tx)
	if err != nil {
		return err
	}
	list = append([]Released{{Username: username, DN: dn, Reason: reason, At: httpx.TimeOf(now)}}, list...)
	if len(list) > releasedKeep {
		list = list[:releasedKeep]
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, ReleasedKey, string(raw), store.TimeValue(now))
	return err
}

// ReleasedEntries are the accounts whose entry the server released last.
func ReleasedEntries(ctx context.Context, q store.Querier) ([]Released, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, ReleasedKey).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return []Released{}, nil
		}
		return nil, err
	}
	out := []Released{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return []Released{}, nil
		}
	}
	return out, nil
}

// writeForAccount writes the entry once for each of the account's
// departments, so their managers see it; once for the server without one.
func writeForAccount(ctx context.Context, tx *store.Tx, actor auditlog.Actor, account int64, e auditlog.Entry) error {
	rows, err := tx.Query(ctx, `SELECT department_id FROM memberships WHERE account_id = ? ORDER BY department_id`, account)
	if err != nil {
		return err
	}
	var departments []int64
	for rows.Next() {
		var d int64
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return err
		}
		departments = append(departments, d)
	}
	rows.Close()
	if len(departments) == 0 {
		departments = []int64{0}
	}
	for _, d := range departments {
		e.DepartmentID = d
		if err := auditlog.Write(ctx, tx, actor, e); err != nil {
			return err
		}
	}
	return nil
}
