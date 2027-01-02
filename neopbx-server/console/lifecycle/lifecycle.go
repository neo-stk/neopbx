// Package lifecycle changes an account's state: disable, enable, delete
// and the system role, with the rules that keep the server usable.
//
// A disabled account cannot sign in, its sessions end at once and its
// API tokens are refused at their next use. The last active owner who can
// sign in can be neither disabled, deleted nor lose the owner role, so
// there is always someone who can do everything.
package lifecycle

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// ErrLastOwner is the error for a change that leaves no active owner who
// can sign in.
var ErrLastOwner = errors.New("lifecycle: the last owner who can sign in must stay an active owner")

// directoryKey is identity.DirectoryKey, which this package cannot import.
const directoryKey = "ldap.directory"

// waysIn is the condition of an account with a working way to sign in: a
// password here, an enabled provider, or the directory while it is on and
// has their entry. One who was put back to a password and has none yet does
// not count, nor does a passkey alone: it works only while the setting and
// the server's address allow it.
func waysIn(ctx context.Context, q store.Querier) (string, error) {
	var raw string
	if err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, directoryKey).Scan(&raw); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	var directory struct {
		Enabled bool `json:"enabled"`
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &directory); err != nil {
			return "", err
		}
	}
	ways := `(identity_source = 'local' AND password_hash <> '')
		OR (identity_source = 'oidc' AND identity_provider_id IN (SELECT id FROM oidc_providers WHERE enabled = 1))`
	if directory.Enabled {
		ways += ` OR (identity_source = 'ldap' AND external_id <> '' AND directory_gone_since IS NULL)`
	}
	return ways, nil
}

// notDue leaves out the accounts whose provider's word asks for a new sign-in
// there (authn.ProviderStale), now or soon: whether they can is not known.
const notDue = ` AND (identity_source <> 'oidc' OR provider_sign_in_due IS NULL)`

// otherOwners counts the active owners besides the account who have a
// working way to sign in (waysIn) and meet the condition more.
func otherOwners(ctx context.Context, q store.Querier, id int64, more string, args ...any) (int, error) {
	ways, err := waysIn(ctx, q)
	if err != nil {
		return 0, err
	}
	var n int
	err = q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE system_role = ? AND status = 'active' AND id <> ? AND (`+ways+`)`+more,
		append([]any{auth.RoleOwner, id}, args...)...).Scan(&n)
	return n, err
}

// LastOwner reports whether the account is an active owner and no other active
// owner is known to have a way in now. A provider's word about people does not
// stop such an account.
func LastOwner(ctx context.Context, q store.Querier, id int64, now time.Time) (bool, error) {
	owner, err := isActiveOwner(ctx, q, id)
	if err != nil || !owner {
		return false, err
	}
	n, err := otherOwners(ctx, q, id, ` AND (identity_source <> 'oidc' OR provider_sign_in_due IS NULL OR provider_sign_in_due > ?)`, store.TimeValue(now))
	return n == 0, err
}

func isActiveOwner(ctx context.Context, q store.Querier, id int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE id = ? AND system_role = ? AND status = 'active'`, id, auth.RoleOwner).Scan(&n)
	return n == 1, err
}

// lockOwners makes changes that may take an owner's way in wait for each
// other. SQLite writes one transaction at a time already.
func lockOwners(ctx context.Context, tx *store.Tx) error {
	if tx.Dialect() != store.Postgres {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT id FROM accounts WHERE system_role = ? AND status = 'active' ORDER BY id FOR UPDATE`, auth.RoleOwner)
	return err
}

// GuardOwner refuses a change that would take the last active owner who
// can sign in away, or their way to sign in. An owner without any way in,
// not even a passkey, may go while another one has a passkey.
func GuardOwner(ctx context.Context, tx *store.Tx, id int64) error {
	owner, err := isActiveOwner(ctx, tx, id)
	if err != nil || !owner {
		return err
	}
	if err := lockOwners(ctx, tx); err != nil {
		return err
	}
	n, err := otherOwners(ctx, tx, id, notDue)
	if err != nil || n > 0 {
		return err
	}
	ways, err := waysIn(ctx, tx)
	if err != nil {
		return err
	}
	const passkey = `id IN (SELECT account_id FROM passkeys WHERE passwordless = 1)`
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE system_role = ? AND status = 'active' AND id <> ? AND `+passkey+`
		AND NOT EXISTS (SELECT 1 FROM accounts WHERE id = ? AND (`+ways+` OR `+passkey+`))`, auth.RoleOwner, id, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrLastOwner
	}
	return nil
}

// KeepOwner runs a change of a provider or the directory and refuses it
// with ErrLastOwner when it takes the last way in of the active owners.
// Where none of them had one before, it takes nothing.
func KeepOwner(ctx context.Context, tx *store.Tx, change func() error) error {
	count := func() (all, sure int, err error) {
		if all, err = otherOwners(ctx, tx, 0, ""); err == nil {
			sure, err = otherOwners(ctx, tx, 0, notDue)
		}
		return all, sure, err
	}
	before, sure, err := count()
	if err != nil {
		return err
	}
	if err := change(); err != nil || before == 0 {
		return err
	}
	// After the change's own locks, in the order of identity.lockProvider
	if err := lockOwners(ctx, tx); err != nil {
		return err
	}
	after, still, err := count()
	if err == nil && (after == 0 || sure > 0 && still == 0) {
		err = ErrLastOwner
	}
	return err
}

// Disable disables the account, ends its sessions and sign-in challenges and
// logs its extension out of shared phones. The calls placed from the phones of
// its extension reach emergency numbers alone from then on
// (engine.Extension.EmergencyOnly), its PINs open nothing, and all of it works
// again once it is enabled.
//
// Everything here about an account with a system role needs proof of the
// sign-in settings check (decision P151d).
func Disable(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, now time.Time) error {
	if err := access.ProvedFor(ctx, tx, proof, id); err != nil {
		return err
	}
	if err := GuardOwner(ctx, tx, id); err != nil {
		return err
	}
	// Whoever disables an account takes it from the directory check's
	// hands (directory_disabled_at, console/identity)
	if _, err := tx.Exec(ctx, `UPDATE accounts SET status = 'disabled', disabled_at = ?, directory_disabled_at = NULL, updated_at = ? WHERE id = ?`,
		store.TimeValue(now), store.TimeValue(now), id); err != nil {
		return err
	}
	if err := leaveSharedPhones(ctx, tx, id, now); err != nil {
		return err
	}
	return endAccess(ctx, tx, proof, id)
}

// leaveSharedPhones logs a disabled account out at the desk phones people
// take turns at.
func leaveSharedPhones(ctx context.Context, tx *store.Tx, id int64, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE hotdesk_devices SET extension_id = NULL, logged_in_at = NULL, updated_at = ?
		WHERE extension_id IN (SELECT x.id FROM extensions x JOIN accounts a ON a.id = x.account_id WHERE a.id = ? AND a.status = 'disabled')`,
		store.TimeValue(now), id)
	return err
}

// Enable makes a disabled account active again.
func Enable(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, now time.Time) error {
	if err := access.ProvedFor(ctx, tx, proof, id); err != nil {
		return err
	}
	// An account disabled by a release that left the person logged in there
	if err := leaveSharedPhones(ctx, tx, id, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE accounts SET status = 'active', disabled_at = NULL, directory_disabled_at = NULL, updated_at = ? WHERE id = ?`,
		store.TimeValue(now), id)
	return err
}

var deleteCleanups struct {
	sync.Mutex
	fns []func(ctx context.Context, tx *store.Tx, id int64) error
}

// RegisterDeleteCleanup adds a function Delete runs in its transaction
// before the account goes, for what belongs to the person and goes with
// them (their fax boxes). A package calls it from init.
func RegisterDeleteCleanup(fn func(ctx context.Context, tx *store.Tx, id int64) error) {
	deleteCleanups.Lock()
	defer deleteCleanups.Unlock()
	deleteCleanups.fns = append(deleteCleanups.fns, fn)
}

// Delete removes the account with its sessions, tokens, memberships and
// panel access rows, and what the parts registered to go with it
// (RegisterDeleteCleanup).
func Delete(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64) error {
	if err := access.ProvedFor(ctx, tx, proof, id); err != nil {
		return err
	}
	if err := GuardOwner(ctx, tx, id); err != nil {
		return err
	}
	deleteCleanups.Lock()
	fns := append([]func(ctx context.Context, tx *store.Tx, id int64) error{}, deleteCleanups.fns...)
	deleteCleanups.Unlock()
	for _, fn := range fns {
		if err := fn(ctx, tx, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE sessions SET impersonating_id = NULL WHERE impersonating_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM panel_access WHERE subject = ?`, "account:"+strconv.FormatInt(id, 10)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM accounts WHERE id = ?`, id)
	return err
}

// SetSystemRole gives the account a system role ("" takes it away).
func SetSystemRole(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, role string, now time.Time) error {
	if err := access.ProvedFor(ctx, tx, proof, id); err != nil {
		return err
	}
	if role != "" {
		if err := signinproof.Require(proof); err != nil {
			return err
		}
	}
	if role != auth.RoleOwner {
		if err := GuardOwner(ctx, tx, id); err != nil {
			return err
		}
	}
	var had string
	if err := tx.QueryRow(ctx, `SELECT system_role FROM accounts WHERE id = ?`, id).Scan(&had); err != nil {
		return err
	}
	// The roles it holds, so what one of them grants is not changed under
	// the old system role meanwhile (access.LockRole)
	if err := LockHeldRoles(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET system_role = ?, updated_at = ? WHERE id = ?`, role, store.TimeValue(now), id); err != nil {
		return err
	}
	if had == "" && role != "" {
		return FirstSystemRole(ctx, tx, proof, id, now)
	}
	if role == auth.RoleOwner && had != role {
		return endTokens(ctx, tx, id, now)
	}
	return nil
}

// endTokens revokes the account's API tokens as it gets its first system role or
// becomes an owner: a token has the rights its account has at each use. One made
// for one purpose holds none and stays.
func endTokens(ctx context.Context, tx *store.Tx, id int64, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE api_tokens SET revoked_at = ? WHERE account_id = ? AND revoked_at IS NULL AND purpose = ''`, store.TimeValue(now), id)
	return err
}

// FirstSystemRole ends what others set up to sign in as an account that
// gets its first system role, in the transaction that gives it (decisions
// P151e, P151f): its browser and app sign-ins, its API tokens (a token has the
// rights its account has at each use), its open password links, app
// invitations and address changes waiting for their link end, and an address
// its holder did not confirm through the mailed link counts as unconfirmed. A
// token made for one purpose holds no rights and stays. The password, the
// second factor, passkeys and a provider's link carry over: whoever gives the
// role sees them first (SignInChanges).
func FirstSystemRole(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, now time.Time) error {
	// Its browser and app sign-ins end, also an app's: an app session
	// reaches what the account may (decision P151f). A sign-in that brings
	// the role through a group mapping makes its own session afterwards.
	if err := endAccess(ctx, tx, proof, id); err != nil {
		return err
	}
	for _, stmt := range []string{
		`DELETE FROM password_links WHERE account_id = ? AND used_at IS NULL`,
		// An address change waiting for its link is a way in too
		`DELETE FROM email_confirmations WHERE account_id = ?`,
	} {
		if _, err := tx.Exec(ctx, stmt, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE app_invitations SET state = 'withdrawn', ended_at = ? WHERE account_id = ? AND state = 'open'`,
		store.TimeValue(now), id); err != nil {
		return err
	}
	if err := endTokens(ctx, tx, id, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE accounts SET email_confirmed = 0 WHERE id = ? AND email_confirmed_by_holder = 0`, id)
	return err
}

// endAccess ends the account's sessions, challenges and the impersonations
// that speak for it.
func endAccess(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64) error {
	if err := access.ProvedFor(ctx, tx, proof, id); err != nil {
		return err
	}
	if _, err := appsession.EndAccount(ctx, tx, proof, id); err != nil {
		return err
	}
	for _, stmt := range []string{
		`DELETE FROM sessions WHERE account_id = ?`,
		`DELETE FROM sign_in_challenges WHERE account_id = ?`,
		`UPDATE sessions SET impersonating_id = NULL, impersonation_reason = '', impersonation_started_at = NULL,
			impersonation_expires_at = NULL, impersonation_extended = 0 WHERE impersonating_id = ?`,
	} {
		if _, err := tx.Exec(ctx, stmt, id); err != nil {
			return err
		}
	}
	return nil
}

// EndAccess ends every session and challenge of the account, for a
// password change by someone else and for "sign out everywhere".
func EndAccess(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64) error {
	return endAccess(ctx, tx, proof, id)
}

// Ended counts what EndCredentials ended.
type Ended struct {
	Sessions    int64
	AppSessions int64
	Tokens      int64
	Passkeys    int64
	// Invitations are the open app invitations.
	Invitations  int64
	SecondFactor bool
	// VoicemailPIN and HotDeskPIN say whether the extension's voicemail
	// PIN and its PIN for shared phones were reset.
	VoicemailPIN, HotDeskPIN bool
	// Phones are what kept working: the extension's devices that sign in
	// with a password of their own (not through the server's socket), and
	// shared phones logged in as the extension.
	Phones []Phone
}

// Phone is a device that kept working after EndCredentials.
type Phone struct {
	ID   int64  `json:"id,string"`
	Name string `json:"name"`
	// Kind is the device's kind, or "shared" for a shared phone logged in
	// as the extension.
	Kind string `json:"kind"`
}

// PhoneNames lists the phones' names, for an event's sentence.
func PhoneNames(phones []Phone) string {
	names := make([]string, len(phones))
	for i, p := range phones {
		names[i] = p.Name
	}
	return strings.Join(names, ", ")
}

// EndCredentials ends every way to sign in to the account or act as it
// that existed before: console and app sessions with their step-ups,
// sign-in challenges, impersonations that speak for it, API tokens,
// passkeys, the second factor and recovery codes, the password and the
// links that set one, app invitations, an address change that waits,
// web push subscriptions, the secret of faxes sent by mail and click to
// call pairings that were approved but have no token yet; and of its
// extension the voicemail PIN and the PIN for shared phones. The profile
// picture goes too: it shows the former holder's face. An
// identity provider's person who takes over a local account, or another
// directory entry an admin gives a directory account (console/identity),
// gets it with nothing of its former holder's left.
//
// The web caller's and the apps' SIP logins work only through the
// server's socket, which needs a session of the account, so they end with
// the sessions. Phones that sign in with a password of their own keep
// working: a phone on a desk is a thing, not the person's credential, and
// a new password would take its line down. Ended.Phones names them, so an
// admin can set them up again.
func EndCredentials(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, now time.Time) (Ended, error) {
	if err := access.ProvedFor(ctx, tx, proof, id); err != nil {
		return Ended{}, err
	}
	e, err := EndWaysIn(ctx, tx, proof, id, now)
	if err != nil {
		return e, err
	}
	var factor string
	if err := tx.QueryRow(ctx, `SELECT second_factor FROM accounts WHERE id = ?`, id).Scan(&factor); err != nil {
		return e, err
	}
	e.SecondFactor = factor != ""
	if _, err := tx.Exec(ctx, `UPDATE accounts SET password_hash = '', second_factor = '', totp_secret = '', totp_pending_secret = '',
		recovery_codes = '', updated_at = ? WHERE id = ?`, store.TimeValue(now), id); err != nil {
		return e, err
	}
	for _, query := range []string{
		`DELETE FROM push_subscriptions WHERE account_id = ?`,
		// The former holder's face, and what the server saw of their
		// provider's or directory's picture, so the new holder's is taken
		`DELETE FROM account_pictures WHERE account_id = ?`,
	} {
		if _, err := tx.Exec(ctx, query, id); err != nil {
			return e, err
		}
	}
	err = endExtensionSecrets(ctx, tx, id, &e)
	return e, err
}

// EndWaysIn is the part of EndCredentials for an account that stays the same
// person's: its sessions, passkeys, API tokens, open links and invitations
// end, and the provider's refresh token goes. The password, the
// extension's PINs and the picture stay, and so does accounts.second_factor:
// the caller brings it in line with the passkeys that went
// (authn.SyncSecondFactor, which this package cannot import).
func EndWaysIn(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, now time.Time) (Ended, error) {
	var e Ended
	if err := access.ProvedFor(ctx, tx, proof, id); err != nil {
		return e, err
	}
	count := func(query string) (int64, error) {
		res, err := tx.Exec(ctx, query, id)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil
	}
	var err error
	if e.AppSessions, err = appsession.EndAccount(ctx, tx, proof, id); err != nil {
		return e, err
	}
	if e.Sessions, err = count(`DELETE FROM sessions WHERE account_id = ?`); err != nil {
		return e, err
	}
	if err := endAccess(ctx, tx, proof, id); err != nil {
		return e, err
	}
	res, err := tx.Exec(ctx, `UPDATE api_tokens SET revoked_at = ? WHERE account_id = ? AND revoked_at IS NULL`, store.TimeValue(now), id)
	if err != nil {
		return e, err
	}
	e.Tokens, _ = res.RowsAffected()
	if e.Passkeys, err = count(`DELETE FROM passkeys WHERE account_id = ?`); err != nil {
		return e, err
	}
	if res, err = tx.Exec(ctx, `UPDATE app_invitations SET state = 'withdrawn', ended_at = ? WHERE account_id = ? AND state = 'open'`,
		store.TimeValue(now), id); err != nil {
		return e, err
	}
	e.Invitations, _ = res.RowsAffected()
	for _, query := range []string{
		`DELETE FROM password_links WHERE account_id = ?`,
		`DELETE FROM email_confirmations WHERE account_id = ?`,
		`DELETE FROM oidc_refresh_tokens WHERE account_id = ?`,
		`DELETE FROM fax_mail_secrets WHERE account_id = ?`,
		// A pairing approved but not yet polled would make a token
		`DELETE FROM click_to_call_pairings WHERE account_id = ?`,
	} {
		if _, err := tx.Exec(ctx, query, id); err != nil {
			return e, err
		}
	}
	return e, nil
}

// endExtensionSecrets resets the PINs of the account's extension and lists
// the phones that keep working.
func endExtensionSecrets(ctx context.Context, tx *store.Tx, id int64, e *Ended) error {
	var ext int64
	err := tx.QueryRow(ctx, `SELECT id FROM extensions WHERE account_id = ?`, id).Scan(&ext)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `UPDATE voicemail_boxes SET pin_hash = '', pin_failures = 0, locked_until = NULL
		WHERE kind = 'extension' AND extension_id = ? AND pin_hash <> ''`, ext)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	e.VoicemailPIN = n > 0
	if res, err = tx.Exec(ctx, `UPDATE hotdesk_users SET pin_hash = '', failures = 0, locked_until = NULL
		WHERE extension_id = ? AND pin_hash <> ''`, ext); err != nil {
		return err
	}
	n, _ = res.RowsAffected()
	e.HotDeskPIN = n > 0
	rows, err := tx.Query(ctx, `SELECT id, name, kind FROM devices WHERE extension_id = ? AND transport <> 'ws'
		UNION ALL SELECT d.id, d.name, 'shared' FROM hotdesk_devices h JOIN devices d ON d.id = h.device_id WHERE h.extension_id = ?
		ORDER BY 1`, ext, ext)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p Phone
		if err := rows.Scan(&p.ID, &p.Name, &p.Kind); err != nil {
			return err
		}
		e.Phones = append(e.Phones, p)
	}
	return rows.Err()
}

// LockHeldRoles locks the roles the account holds in its departments, as
// every writer of a system role does before it writes one (P151f).
func LockHeldRoles(ctx context.Context, tx *store.Tx, id int64) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT role FROM memberships WHERE account_id = ? ORDER BY role`, id)
	if err != nil {
		return err
	}
	var roles []string
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			rows.Close()
			return err
		}
		roles = append(roles, role)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, role := range roles {
		if err := access.LockRole(ctx, tx, role); err != nil {
			return err
		}
	}
	return nil
}
