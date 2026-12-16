package mobilepush

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

func init() { calling.RegisterDevicesLeaving(keepAlerts) }

// keepAlerts moves the alert tokens of calling devices that leave their
// sign-ins to the sign-ins' account registrations (#1917): when a person's
// extension is taken away or deleted while the app is closed, nothing else
// would, and the phone would get no message, voicemail or fax wakes until
// the app is opened again. The registration keeps the device's credential
// and alert switches, so the app reads its items at /api/me/push/pending
// with the credential it has. The device's VoIP token ends with it: calls
// wake only a calling device. Nothing moves for a sign-in that has ended,
// that has another active calling device (that device takes the phone's
// wakes), or whose credential a registration of another account holds.
// The device's pending items stay behind: the next holder of the
// extension may have its voicemail box.
func keepAlerts(ctx context.Context, tx *store.Tx, devices []int64, now time.Time) error {
	if len(devices) == 0 {
		return nil
	}
	in := strings.TrimSuffix(strings.Repeat("?,", len(devices)), ",")
	ids := make([]any, len(devices))
	for i, id := range devices {
		ids[i] = id
	}
	at := store.TimeValue(now)
	type leaving struct {
		device                 int64
		account                int64
		column                 string
		value                  any
		credential             string
		message, voicemail, fx int
	}
	// The sign-in's own account, not the extension's: the extension may
	// already name its next holder
	rows, err := tx.Query(ctx, `SELECT p.device_id, a.id, p.session_id, p.app_session_id, p.credential_hash, p.alert_message, p.alert_voicemail, p.alert_fax
		FROM mobile_push_devices p
		LEFT JOIN sessions s ON s.id = p.session_id
		LEFT JOIN app_sessions ap ON ap.id = p.app_session_id
		JOIN accounts a ON a.id = COALESCE(s.account_id, ap.account_id)
		WHERE p.device_id IN (`+in+`) AND a.status = 'active'
		AND ((s.id IS NOT NULL AND s.must_enrol = 0 AND s.impersonating_id IS NULL AND s.expires_at > ?)
		OR (ap.id IS NOT NULL AND ap.expires_at > ?))
		ORDER BY p.device_id`, append(ids, at, at)...)
	if err != nil {
		return err
	}
	var moves []leaving
	for rows.Next() {
		var l leaving
		var session *int64
		var app *string
		if err := rows.Scan(&l.device, &l.account, &session, &app, &l.credential, &l.message, &l.voicemail, &l.fx); err != nil {
			rows.Close()
			return err
		}
		switch {
		case app != nil:
			l.column, l.value = "app_session_id", *app
		case session != nil:
			l.column, l.value = "session_id", *session
		default:
			continue
		}
		moves = append(moves, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, l := range moves {
		if err := keepAlert(ctx, tx, l.device, l.account, l.column, l.value, l.credential, [3]int{l.message, l.voicemail, l.fx}, in, ids, at); err != nil {
			return err
		}
	}
	return nil
}

func keepAlert(ctx context.Context, tx *store.Tx, device, account int64, column string, value any, credential string, alerts [3]int, in string, leaving []any, at any) error {
	type tok struct {
		platform, kind, version, app, sealed, hash string
	}
	rows, err := tx.Query(ctx, `SELECT platform, kind, app_version, app_id, sealed_token, token_hash FROM mobile_push_tokens
		WHERE device_id = ? AND platform IN (?, ?) ORDER BY platform`, device, protocol.Android, protocol.IOSAlert)
	if err != nil {
		return err
	}
	var toks []tok
	for rows.Next() {
		var t tok
		if err := rows.Scan(&t.platform, &t.kind, &t.version, &t.app, &t.sealed, &t.hash); err != nil {
			rows.Close()
			return err
		}
		toks = append(toks, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(toks) == 0 {
		return err
	}
	// Another active calling device of the sign-in takes the phone's
	// wakes, as RegisterAccount refuses then
	var others int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*)`+deviceJoins+`WHERE `+deviceActive+` AND p.`+column+` = ? AND p.device_id NOT IN (`+in+`)`,
		append([]any{at, at, value}, leaving...)...).Scan(&others); err != nil {
		return err
	}
	if others > 0 {
		return nil
	}
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM mobile_push_installs WHERE credential_hash = ? AND account_id <> ?`, credential, account).Scan(&others); err != nil {
		return err
	}
	if others > 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_installs WHERE credential_hash = ? AND `+column+` IS DISTINCT FROM ?`, credential, value); err != nil {
		return err
	}
	var id int64
	var stored string
	err = tx.QueryRow(ctx, `SELECT id, credential_hash FROM mobile_push_installs WHERE `+column+` = ?`, value).Scan(&id, &stored)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if id, err = tx.Insert(ctx, `INSERT INTO mobile_push_installs (account_id, `+column+`, credential_hash, alert_message, alert_voicemail, alert_fax)
			VALUES (?, ?, ?, ?, ?, ?)`, account, value, credential, alerts[0], alerts[1], alerts[2]); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if stored != credential {
			if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_install_pending WHERE install_id = ?`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE mobile_push_installs SET credential_hash = ?, alert_message = ?, alert_voicemail = ?, alert_fax = ? WHERE id = ?`,
			credential, alerts[0], alerts[1], alerts[2], id); err != nil {
			return err
		}
	}
	for _, t := range toks {
		if err := lockToken(ctx, tx, protocol.Platform(t.platform), t.hash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_tokens WHERE platform = ? AND token_hash = ?`, t.platform, t.hash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_install_tokens WHERE platform = ? AND token_hash = ? AND install_id <> ?`, t.platform, t.hash, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mobile_push_install_tokens (install_id, platform, kind, app_version, app_id, sealed_token, token_hash)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (install_id, platform) DO UPDATE SET kind = excluded.kind,
			app_version = excluded.app_version, app_id = excluded.app_id, sealed_token = excluded.sealed_token, token_hash = excluded.token_hash`,
			id, t.platform, t.kind, t.version, t.app, t.sealed, t.hash); err != nil {
			return err
		}
	}
	return nil
}
