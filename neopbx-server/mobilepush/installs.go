package mobilepush

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

// A phone can also register for the account's notices without a calling
// device (#1614): a person whose voicemail box stays while they have no
// extension still gets message, voicemail and fax wakes. Such an install
// belongs to one sign-in on the phone (a session or an app session) and
// ends with it, with the account's disabling and with its deletion; it is
// never tied to an extension, so it never passes to the extension's next
// holder. It takes alert wakes only: incoming calls stay with the calling
// device (Register).

// ErrCallsNeedDevice refuses a VoIP token on an account registration:
// calls wake only a calling device.
var ErrCallsNeedDevice = errors.New("mobile push: calls need a calling device")

// ErrHasDevice refuses an account registration for a sign-in that has an
// active calling device: that device takes the phone's wakes, calls with
// them (#1614).
var ErrHasDevice = errors.New("mobile push: the sign-in has a calling device")

// lockToken serializes the registrations of one push token on PostgreSQL
// for the rest of the transaction. Register and RegisterAccount each take
// the token from the other's table; without the lock two at once would
// both keep it, and the phone would get each wake twice. SQLite runs one
// writer at a time already.
func lockToken(ctx context.Context, tx *store.Tx, platform protocol.Platform, tokenHash string) error {
	if tx.Dialect() != store.Postgres {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, "mobile push token "+string(platform)+" "+tokenHash)
	return err
}

const installJoins = ` FROM mobile_push_installs p
	JOIN accounts a ON a.id = p.account_id
	LEFT JOIN sessions s ON s.id = p.session_id AND s.account_id = a.id
	LEFT JOIN app_sessions ap ON ap.id = p.app_session_id AND ap.account_id = a.id `

const installActive = ` a.status = 'active'
	AND ((s.id IS NOT NULL AND s.must_enrol = 0 AND s.impersonating_id IS NULL AND s.expires_at > ?)
	OR (ap.id IS NOT NULL AND ap.expires_at > ?)) `

// RegisterAccount stores the phone's alert token for the account's
// notices, for the sign-in it is made with. A new credential replaces the
// install's earlier one, so the items of an earlier registration are
// dropped. The same token leaves any other registration, a calling
// device's too, so a phone gets each wake once.
func (s *Service) RegisterAccount(ctx context.Context, account int64, owner Owner, in Registration, audit func(*store.Tx) error) error {
	if !in.valid() {
		return ErrToken
	}
	if in.Platform == protocol.IOSVoIP {
		return ErrCallsNeedDevice
	}
	if !owner.valid() {
		return ErrCredential
	}
	if in.Platform != protocol.Android {
		in.Token = strings.ToLower(in.Token)
	}
	tokenHash := digest(in.Token)
	sealed, err := s.sealer.Seal(in.Token)
	if err != nil {
		return err
	}
	credential := digest(in.DeviceCredential)
	tookFromDevice := false
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := lockToken(ctx, tx, in.Platform, tokenHash); err != nil {
			return err
		}
		column, value := "session_id", any(owner.SessionID)
		if owner.AppSessionID != "" {
			column, value = "app_session_id", any(owner.AppSessionID)
		}
		// A sign-in with an active calling device registers there: an app
		// that does not know its device yet must not take the phone's
		// token from it
		now := store.TimeValue(s.now())
		var devices int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*)`+deviceJoins+`WHERE `+deviceActive+` AND p.`+column+` = ?`, now, now, value).Scan(&devices); err != nil {
			return err
		}
		if devices > 0 {
			return ErrHasDevice
		}
		var id int64
		var stored string
		err := tx.QueryRow(ctx, `SELECT id, credential_hash FROM mobile_push_installs WHERE `+column+` = ?`, value).Scan(&id, &stored)
		if err == nil || errors.Is(err, sql.ErrNoRows) {
			// A credential is one registration's. The account's earlier
			// sign-in on the phone, which the app keeps its credential
			// across, gives it up; another account's keeps it
			var others int
			if qerr := tx.QueryRow(ctx, `SELECT COUNT(*) FROM mobile_push_installs WHERE credential_hash = ? AND `+column+` IS DISTINCT FROM ? AND account_id <> ?`,
				credential, value, account).Scan(&others); qerr != nil {
				return qerr
			}
			if others > 0 {
				return ErrCredentialTaken
			}
			if _, qerr := tx.Exec(ctx, `DELETE FROM mobile_push_installs WHERE credential_hash = ? AND `+column+` IS DISTINCT FROM ? AND account_id = ?`,
				credential, value, account); qerr != nil {
				return qerr
			}
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if id, err = tx.Insert(ctx, `INSERT INTO mobile_push_installs (account_id, `+column+`, credential_hash, alert_message, alert_voicemail, alert_fax, alert_knock)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, account, value, credential, in.alertOn(protocol.Message), in.alertOn(protocol.Voicemail), in.alertOn(protocol.Fax), in.alertOn(protocol.Knock)); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if stored != credential {
				// A new credential is a new registration on the phone: the
				// earlier one's items must not reach it
				if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_install_pending WHERE install_id = ?`, id); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE mobile_push_installs SET credential_hash = ?, alert_message = ?, alert_voicemail = ?, alert_fax = ?, alert_knock = ?
				WHERE id = ?`, credential, in.alertOn(protocol.Message), in.alertOn(protocol.Voicemail), in.alertOn(protocol.Fax), in.alertOn(protocol.Knock), id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_install_tokens WHERE platform = ? AND token_hash = ? AND install_id <> ?`, in.Platform, tokenHash, id); err != nil {
			return err
		}
		res, err := tx.Exec(ctx, `DELETE FROM mobile_push_tokens WHERE platform = ? AND token_hash = ?`, in.Platform, tokenHash)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			tookFromDevice = true
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mobile_push_install_tokens (install_id, platform, kind, app_version, app_id, sealed_token, token_hash)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (install_id, platform) DO UPDATE SET kind = excluded.kind,
			app_version = excluded.app_version, app_id = excluded.app_id, sealed_token = excluded.sealed_token, token_hash = excluded.token_hash`,
			id, in.Platform, in.Kind, in.AppVersion, in.AppID, sealed, tokenHash); err != nil {
			return err
		}
		if audit != nil {
			return audit(tx)
		}
		return nil
	})
	if err == nil && tookFromDevice {
		// The device may not take calls by push any more: the engine's
		// wakeable list follows now, not at its next reload
		s.TriggerRefresh()
	}
	return err
}

// ErrCredentialTaken refuses a credential another registration holds.
var ErrCredentialTaken = errors.New("mobile push: the credential is taken")

// RemoveAccount ends the account registration of the sign-in and
// reports whether there was one.
func (s *Service) RemoveAccount(ctx context.Context, owner Owner, audit func(*store.Tx) error) (bool, error) {
	if !owner.valid() {
		return false, ErrCredential
	}
	removed := false
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		column, value := "session_id", any(owner.SessionID)
		if owner.AppSessionID != "" {
			column, value = "app_session_id", any(owner.AppSessionID)
		}
		res, err := tx.Exec(ctx, `DELETE FROM mobile_push_installs WHERE `+column+` = ?`, value)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		removed = true
		if audit != nil {
			return audit(tx)
		}
		return nil
	})
	return removed, err
}

// PendingAccount lists the items of the account registration whose
// credential this is, newest first, as Pending does for a device.
func (s *Service) PendingAccount(ctx context.Context, credential, handle string, limit, offset int) (out []Item, total int, err error) {
	if !validCredential(credential) {
		return nil, 0, ErrCredential
	}
	if handle != "" && !protocol.ValidHandle(handle) {
		return nil, 0, ErrToken
	}
	var session int64
	var appSession string
	err = s.db.InSnapshot(ctx, func(q *store.Tx) error {
		var id int64
		var stored string
		now := store.TimeValue(s.now())
		err := q.QueryRow(ctx, `SELECT p.id, p.credential_hash, COALESCE(p.session_id, 0), COALESCE(p.app_session_id, '')`+installJoins+`WHERE `+installActive+` AND p.credential_hash = ?`,
			now, now, digest(credential)).Scan(&id, &stored, &session, &appSession)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrCredential
		}
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(stored), []byte(digest(credential))) != 1 {
			return ErrCredential
		}
		cond := ` FROM mobile_push_install_pending WHERE install_id = ? AND created_at >= ? AND state = 'new'`
		args := []any{id, store.TimeValue(s.now().Add(-retention))}
		if handle != "" {
			cond += ` AND handle = ?`
			args = append(args, handle)
		}
		if err := q.QueryRow(ctx, `SELECT COUNT(*)`+cond, args...).Scan(&total); err != nil {
			return err
		}
		rows, err := q.Query(ctx, `SELECT handle, kind, item_id, state, created_at`+cond+` ORDER BY created_at DESC, handle LIMIT ? OFFSET ?`, append(args, limit, offset)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = []Item{}
		for rows.Next() {
			var i Item
			if err := rows.Scan(&i.Handle, &i.Kind, &i.ItemID, &i.State, &i.At); err != nil {
				return err
			}
			out = append(out, i)
		}
		return rows.Err()
	})
	if err == nil && handle != "" && total == 0 {
		if kept, err := s.keptPending(ctx, handle, bySignIn(session, appSession)); err != nil || len(kept) > 0 {
			return kept, len(kept), err
		}
	}
	return out, total, err
}

// installTokens are the alert tokens of the account registrations of the
// accounts that take this kind of alert.
func (s *Service) installTokens(ctx context.Context, accounts []any, kind protocol.Kind) ([]token, error) {
	column, ok := alertColumns[kind]
	if !ok || len(accounts) == 0 {
		return nil, nil
	}
	platforms := `t.platform IN ('ios_alert', 'android')`
	if kind == protocol.Knock {
		platforms = `t.platform = 'android'`
	}
	now := store.TimeValue(s.now())
	query := `SELECT p.id, t.platform, t.sealed_token, t.token_hash` + installJoins + `JOIN mobile_push_install_tokens t ON t.install_id = p.id WHERE ` +
		installActive + ` AND ` + platforms + ` AND p.` + column + ` = 1 AND p.account_id IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(accounts)), ",") + `) ORDER BY p.id, t.platform`
	rows, err := s.db.Query(ctx, query, append([]any{now, now}, accounts...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []token
	for rows.Next() {
		var t token
		if err := rows.Scan(&t.install, &t.platform, &t.sealed, &t.hash); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// addInstallItem keeps the item the wake is about for the registration.
func (s *Service) addInstallItem(ctx context.Context, t token, handle string, kind protocol.Kind, item string, at time.Time) error {
	_, err := s.db.Exec(ctx, `INSERT INTO mobile_push_install_pending (handle, install_id, kind, item_id, state, created_at) VALUES (?, ?, ?, ?, 'new', ?)`,
		handle, t.install, kind, item, store.TimeValue(at))
	return err
}

// installTokenValid reports whether the registration of the wake still
// has the token and the item, so a wake for a registration that ended in
// the meantime does not go out.
func (s *Service) installTokenValid(ctx context.Context, d delivery) (bool, error) {
	var n int
	now := store.TimeValue(s.now())
	err := s.db.QueryRow(ctx, `SELECT COUNT(*)`+installJoins+`JOIN mobile_push_install_tokens t ON t.install_id = p.id
		JOIN mobile_push_install_pending i ON i.install_id = p.id
		WHERE `+installActive+` AND i.handle = ? AND t.install_id = ? AND t.platform = ? AND t.sealed_token = ?`,
		now, now, d.handle, d.token.install, d.token.platform, d.token.sealed).Scan(&n)
	return n > 0, err
}
