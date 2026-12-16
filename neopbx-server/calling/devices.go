package calling

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const deviceColumns = `d.id, d.extension_id, e.department_id, d.name, d.kind, d.transport, d.emergency_caller_id,
	d.enabled, d.credential_expires_at, d.created_at, d.updated_at, d.sip_password, d.client_id, d.client_kind, d.last_seen_at,
	COALESCE(d.app_session_id, ''), d.login_generation, d.login_change`

func scanDevice(s interface{ Scan(...any) error }) (Device, error) {
	var d Device
	var enabled int
	var expires, seen httpx.Time
	err := s.Scan(&d.ID, &d.ExtensionID, &d.DepartmentID, &d.Name, &d.Kind, &d.Transport, &d.EmergencyCallerID,
		&enabled, &expires, &d.CreatedAt, &d.UpdatedAt, &d.sealed, &d.clientID, &d.ClientKind, &seen, &d.appSessionID,
		&d.loginGeneration, &d.loginChange)
	d.Enabled = enabled == 1
	if !expires.IsZero() {
		d.CredentialExpiresAt = &expires
	}
	if !seen.IsZero() {
		d.LastSeenAt = &seen
	}
	d.Username = astconf.DeviceEndpoint(idText(d.ID))
	return d, err
}

// ListDevices lists the devices in scope, of one extension when
// extensionID is not 0.
func ListDevices(ctx context.Context, q store.Querier, scope access.Scope, extensionID int64, limit, offset int) ([]Device, int, error) {
	cond, args := scope.SQL("e.department_id")
	if extensionID != 0 {
		cond += ` AND d.extension_id = ?`
		args = append(args, extensionID)
	}
	from := ` FROM devices d JOIN extensions e ON e.id = d.extension_id WHERE ` + cond
	total, err := count(ctx, q, `SELECT COUNT(*)`+from, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count devices: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+deviceColumns+from+` ORDER BY d.id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// DevicesOf reads the devices of the extensions with one query, by
// extension, each extension's by id.
func DevicesOf(ctx context.Context, q store.Querier, extensionIDs []int64) (map[int64][]Device, error) {
	out := map[int64][]Device{}
	if len(extensionIDs) == 0 {
		return out, nil
	}
	in, args := store.In(extensionIDs)
	rows, err := q.Query(ctx, `SELECT `+deviceColumns+` FROM devices d JOIN extensions e ON e.id = d.extension_id
		WHERE d.extension_id IN `+in+` ORDER BY d.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out[d.ExtensionID] = append(out[d.ExtensionID], d)
	}
	return out, rows.Err()
}

// GetDevice reads one device.
func GetDevice(ctx context.Context, q store.Querier, id int64) (Device, error) {
	d, err := scanDevice(q.QueryRow(ctx, `SELECT `+deviceColumns+` FROM devices d JOIN extensions e ON e.id = d.extension_id WHERE d.id = ?`, id))
	if isNoRows(err) {
		return d, ErrDeviceNotFound
	}
	return d, err
}

func checkDevice(d Device) error {
	if err := checkName(d.Name); err != nil {
		return err
	}
	if !slices.Contains(DeviceKinds, d.Kind) {
		return ErrDeviceKindInvalid
	}
	switch astconf.Transport(d.Transport) {
	case astconf.TransportUDP, astconf.TransportTCP, astconf.TransportTLS:
	case astconf.TransportWS:
		if d.Kind != DeviceWeb && d.Kind != DeviceApp {
			return ErrTransportInvalid
		}
	default:
		return ErrTransportInvalid
	}
	return checkE164(d.EmergencyCallerID)
}

// DefaultTransport is the transport of a device kind when none is given.
func DefaultTransport(kind string) string {
	if kind == DeviceWeb {
		return string(astconf.TransportWS)
	}
	return string(astconf.TransportUDP)
}

// CreateDevice adds a device to an extension with a new random SIP
// password and returns the password, which the caller shows once. The
// password has no end, also for a web or app device: only credentials
// the web caller issues (IssueWebCredential) expire (decision P42).
func (s *Store) CreateDevice(ctx context.Context, tx *store.Tx, d Device) (int64, string, error) {
	if d.Transport == "" {
		d.Transport = DefaultTransport(d.Kind)
	}
	if err := checkDevice(d); err != nil {
		return 0, "", err
	}
	if _, err := GetExtension(ctx, tx, d.ExtensionID); err != nil {
		return 0, "", err
	}
	password := newPassword()
	sealed, err := s.sealer.Seal(password)
	if err != nil {
		return 0, "", err
	}
	now := s.now()
	id, err := tx.Insert(ctx, `INSERT INTO devices (extension_id, name, kind, transport, sip_password, emergency_caller_id,
		enabled, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ExtensionID, d.Name, d.Kind, d.Transport, sealed, d.EmergencyCallerID, boolInt(d.Enabled),
		store.TimeValue(now), store.TimeValue(now))
	return id, password, err
}

// UpdateDevice saves a device's name, transport, emergency caller ID and
// whether it is on.
func (s *Store) UpdateDevice(ctx context.Context, tx *store.Tx, d Device) error {
	if err := checkDevice(d); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE devices SET name = ?, transport = ?, emergency_caller_id = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		d.Name, d.Transport, d.EmergencyCallerID, boolInt(d.Enabled), store.TimeValue(s.now()), d.ID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE app_sessions SET name = ? WHERE id = (SELECT app_session_id FROM devices WHERE id = ?)`, d.Name, d.ID)
	return err
}

// RegeneratePassword gives a device a new random SIP password and returns
// it. The old one stops working at the next apply. A password an admin
// sets has no end, so an expiry the web caller's credentials had goes
// with them (decision P42).
func (s *Store) RegeneratePassword(ctx context.Context, tx *store.Tx, id int64) (string, error) {
	password := newPassword()
	sealed, err := s.sealer.Seal(password)
	if err != nil {
		return "", err
	}
	now := store.TimeValue(s.now())
	res, err := tx.Exec(ctx, `UPDATE devices SET sip_password = ?, credential_expires_at = NULL, updated_at = ?,
		login_generation = login_generation + 1, login_change = 'retire', login_changed_at = ? WHERE id = ?`,
		sealed, now, now, id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrDeviceNotFound
	}
	return password, nil
}

// RevealPassword returns a device's SIP password.
func (s *Store) RevealPassword(d Device) (string, error) {
	return s.sealer.Open(d.sealed)
}

// DeleteDevice removes a device. A device of the phone app ends the app's
// sign-in with it, which for an account with a system role needs proof
// (decision P151d).
func (s *Store) DeleteDevice(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64) error {
	var account int64
	err := tx.QueryRow(ctx, `SELECT a.account_id FROM devices d JOIN app_sessions a ON a.id = d.app_session_id WHERE d.id = ?`, id).Scan(&account)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		if err := access.ProvedForOwnSignIn(ctx, tx, proof, account); err != nil {
			return err
		}
	}
	ended, err := tx.Exec(ctx, `DELETE FROM app_sessions WHERE id = (SELECT app_session_id FROM devices WHERE id = ?)`, id)
	if err != nil {
		return err
	}
	if n, _ := ended.RowsAffected(); n > 0 {
		return nil
	}
	if err := s.leaving(ctx, tx, `SELECT id FROM devices WHERE id = ?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `DELETE FROM devices WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDeviceNotFound
	}
	return nil
}
