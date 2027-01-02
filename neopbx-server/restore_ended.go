package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// keptEnded is what carryEnded ended again.
type keptEnded struct {
	// earlier says that the database is an earlier state of the one it replaced.
	earlier          bool
	tokens, passkeys int
	// disabled are the accounts that were disabled here, deleted the ones that
	// were deleted and are back disabled, and open the ones that would have been
	// either but stay on, so an owner can sign in.
	disabled, deleted, open []string
	// notCompared are the parts of which nothing tells what had ended
	// (backup.Result.NotCompared), so some of it may be back.
	notCompared []string
}

func (k keptEnded) audit(details map[string]any) {
	details["earlier_state"] = k.earlier
	// The log hides a value whose name speaks of a token or a key (auditlog.Redact)
	if k.tokens+k.passkeys > 0 {
		details["stays_ended"] = fmt.Sprintf("API tokens: %d, passkeys: %d", k.tokens, k.passkeys)
	}
	for name, list := range map[string][]string{"accounts_kept_disabled": k.disabled, "deleted_accounts_disabled": k.deleted, "accounts_left_on": k.open,
		"not_compared": k.notCompared} {
		if len(list) > 0 {
			details[name] = list
		}
	}
}

// takeEnded ends again what the note of the restore says has ended. told is
// false where the audit log of the restore has nothing to say about it.
func takeEnded(ctx context.Context, cfg *config.Config, db *store.DB, res *backup.Result) (k keptEnded, told bool, err error) {
	e, err := backup.TakeEnded(cfg.DataDir)
	if res.TakeOver != nil {
		// What a standby knew says nothing of the active server's database
		return keptEnded{}, false, err
	}
	if err != nil {
		return keptEnded{notCompared: allParts()}, true, err
	}
	if e == nil {
		return keptEnded{}, !putBackByWayBack(ctx, db), nil
	}
	k, err = carryEnded(ctx, db, e, res.RequestedByID, res.RequestedBy, time.Now())
	if err == nil && len(k.disabled)+len(k.deleted)+len(k.open)+k.tokens+k.passkeys > 0 {
		log.Printf("Stays as it was on this server: %d revoked API tokens, %d removed passkeys, disabled accounts %q. Deleted accounts that the backup brings back are disabled: %q. Left on, so an owner can sign in: %q",
			k.tokens, k.passkeys, k.disabled, k.deleted, k.open)
	}
	if err == nil && len(k.notCompared) > 0 {
		log.Printf("WARN: nothing tells what of these had ended on this server, so some of it may work again: %s. Look through them.", strings.Join(k.notCompared, ", "))
	}
	if err == nil && !k.earlier {
		log.Printf("The backup is not an earlier state of the database it replaced: accounts that were deleted here and passkeys that were removed are back as in the backup. Look through the accounts.")
	}
	return k, true, err
}

func allParts() []string {
	return []string{backup.PartTokens, backup.PartAccounts, backup.PartPasskeys}
}

// putBackByWayBack reports whether the latest entry of db's audit log is that
// of a manager's way back from an update (putBack), which ended again what has
// ended and said so there.
func putBackByWayBack(ctx context.Context, db *store.DB) bool {
	var action, details string
	err := db.QueryRow(ctx, `SELECT action, details FROM audit_log ORDER BY at DESC, id DESC LIMIT 1`).Scan(&action, &details)
	return err == nil && action == "update.go_back_requested" && strings.Contains(details, `"earlier_state"`)
}

// carryEnded ends in db, a database that was put back, what e, the one it
// replaced, says has ended: a revoked API token stays revoked on any server.
// Where db is an earlier state of the same database, a disabled account stays
// disabled, a deleted one comes back disabled and a removed passkey stays
// removed. Else only an account that was disabled after everything db knows
// stays disabled. The account that asked for it and the last owner who can sign in
// stay on.
func carryEnded(ctx context.Context, db *store.DB, e *backup.Ended, by int64, byName string, now time.Time) (keptEnded, error) {
	var k keptEnded
	proof := signinproof.Server(signinproof.Restore)
	err := db.InTx(ctx, func(tx *store.Tx) error {
		k = keptEnded{}
		for hash, at := range e.RevokedTokens {
			res, err := tx.Exec(ctx, `UPDATE api_tokens SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL`, store.TimeValue(at), hash)
			if err != nil {
				return fmt.Errorf("API tokens: %w", err)
			}
			n, _ := res.RowsAffected()
			k.tokens += int(n)
		}
		var last backup.AuditMark
		var lastAt httpx.Time
		if err := tx.QueryRow(ctx, `SELECT id, at, action FROM audit_log ORDER BY at DESC, id DESC LIMIT 1`).Scan(&last.ID, &lastAt, &last.Action); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("audit log: %w", err)
		}
		last.At = lastAt.Time
		// False for another server's database or a later state than the one it
		// replaced: then nothing says that what it has was ended here
		k.earlier = e.Earlier(last)
		// Without the whole log nobody knows whether it is one, and a deleted
		// account and a removed passkey count as ended only in one
		logRead := k.earlier || e.Read(backup.PartAuditLog)
		for _, part := range allParts() {
			if !e.Read(part) || part != backup.PartTokens && !logRead {
				k.notCompared = append(k.notCompared, part)
			}
		}
		type account struct {
			id      int64
			name    string
			created httpx.Time
			active  bool
		}
		rows, err := tx.Query(ctx, `SELECT id, username, created_at, status FROM accounts ORDER BY id`)
		if err != nil {
			return fmt.Errorf("accounts: %w", err)
		}
		var list []account
		for rows.Next() {
			var a account
			var status string
			if err := rows.Scan(&a.id, &a.name, &a.created, &status); err != nil {
				rows.Close()
				return err
			}
			a.active = status == "active"
			list = append(list, a)
		}
		if err := errors.Join(rows.Close(), rows.Err()); err != nil {
			return err
		}
		if len(e.Accounts) == 0 {
			// The accounts of before could not be read
			list = nil
		}
		for _, a := range list {
			was, known := e.Accounts[a.id]
			known = known && was.CreatedAt.Equal(a.created.Time)
			ended := k.earlier && !known || known && was.Disabled && (k.earlier || was.DisabledAt.After(last.At))
			if !a.active || !ended {
				continue
			}
			if by != 0 && a.id == by && a.name == byName {
				k.open = append(k.open, a.name)
				continue
			}
			switch err := lifecycle.Disable(ctx, tx, proof, a.id, now); {
			case errors.Is(err, lifecycle.ErrLastOwner):
				k.open = append(k.open, a.name)
			case err != nil:
				return fmt.Errorf("disable %s: %w", a.name, err)
			case known:
				if !was.DirectoryDisabledAt.IsZero() {
					if _, err := tx.Exec(ctx, `UPDATE accounts SET directory_disabled_at = ?, directory_disabled_reason = ? WHERE id = ?`,
						store.TimeValue(was.DirectoryDisabledAt), was.DirectoryReason, a.id); err != nil {
						return err
					}
				}
				k.disabled = append(k.disabled, a.name)
			default:
				k.deleted = append(k.deleted, a.name)
			}
		}
		if !k.earlier || !e.Read(backup.PartPasskeys) {
			return nil
		}
		return carryPasskeys(ctx, tx, proof, e, &k, now)
	})
	if err != nil {
		return keptEnded{notCompared: allParts()}, err
	}
	return k, nil
}

// carryPasskeys removes the passkeys the database before had no more. One of
// an account with no other way to sign in stays.
func carryPasskeys(ctx context.Context, tx *store.Tx, proof signinproof.Proof, e *backup.Ended, k *keptEnded, now time.Time) error {
	if err := signinproof.Require(proof); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT p.id, p.account_id, p.credential_id FROM passkeys p JOIN accounts a ON a.id = p.account_id
		WHERE a.identity_source <> 'local' OR a.password_hash <> ''`)
	if err != nil {
		return fmt.Errorf("passkeys: %w", err)
	}
	gone, people := []int64{}, map[int64]bool{}
	for rows.Next() {
		var id, account int64
		var credential string
		if err := rows.Scan(&id, &account, &credential); err != nil {
			rows.Close()
			return err
		}
		if !slices.Contains(e.Passkeys, credential) {
			gone, people[account] = append(gone, id), true
		}
	}
	if err := errors.Join(rows.Close(), rows.Err()); err != nil {
		return err
	}
	for _, id := range gone {
		if _, err := tx.Exec(ctx, `DELETE FROM passkeys WHERE id = ?`, id); err != nil {
			return err
		}
		k.passkeys++
	}
	for id := range people {
		if _, err := authn.SyncSecondFactor(ctx, tx, proof, id, now); err != nil {
			return err
		}
	}
	return nil
}
