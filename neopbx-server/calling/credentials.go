package calling

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The web caller works with short-lived SIP credentials: a password that
// stops working at credential_expires_at. It asks for new ones before
// they run out (IssueWebCredential); a device whose credentials ran out
// gets a random password nobody receives (ExpireCredentials). A password
// an admin made (CreateDevice, RegeneratePassword) has no end, also on a
// web or app device, until the apps can renew theirs (decision P42).
// This is the store's side of the web caller's sipws.Devices
// (docs/web-caller.md).

// CredentialTTL is how long the credentials the web caller issues work.
const CredentialTTL = 12 * time.Hour

// ReuseAbove is how much time a credential must have left to be handed out
// again instead of a new one. A new password means an apply of Asterisk's
// configuration, so a page that loads often does not cause one each time.
const ReuseAbove = CredentialTTL / 2

// WebCallerName is the name of the web device IssueWebCredential makes for
// an extension that has none.
const WebCallerName = "Web caller"

// The errors of the web credentials. They are not Problems: the web
// caller's routes answer each with their own code.
var (
	// ErrNoExtension: the account has no extension.
	ErrNoExtension = errors.New("calling: the account has no extension")
	// ErrNotYourWebDevice: no web device of the account's own extension
	// has this id. One error for all cases, so ids cannot be probed.
	ErrNotYourWebDevice = errors.New("calling: no such web device for this account")
	// ErrWebDeviceDisabled: the device or its extension is switched off.
	ErrWebDeviceDisabled = errors.New("calling: the web device is disabled")
	// ErrCredentialExpired: the device's credentials ran out.
	ErrCredentialExpired = errors.New("calling: the web device's credentials have expired")
)

// WebCredential is what the web caller registers with.
type WebCredential struct {
	DeviceID     string
	DepartmentID int64
	Username     string
	Password     string
	Extension    string
	DisplayName  string
	ExpiresAt    time.Time
	// DeviceName is the device's name, ClientKind the kind of its client
	// ("" for a client without an id).
	DeviceName string
	ClientKind string
	// Issued is true when this call made a new password, false when it
	// handed out the current one again; Created is true when it made the
	// device.
	Issued  bool
	Created bool
}

// WebDevice is an account's web device as the web caller's socket checks
// it.
type WebDevice struct {
	ID        string
	AccountID int64
	// Username is the device's SIP user, "dev-<ID>".
	Username  string
	ExpiresAt time.Time
}

// SetApply gives the store the function that brings a change into
// Asterisk and waits for it (pbx.Service.Apply). IssueWebCredential
// returns only after it, so the browser's REGISTER right after the answer
// works. Without it (no Asterisk) Issue does not wait.
func (s *Store) SetApply(apply func(ctx context.Context) error) { s.apply = apply }

// IssueWebCredential gives the device of one client of the account
// credentials (docs/own-devices.md). Every browser, desktop app install and
// phone app is a device of its own, found by the extension and the client's
// id; a client without a device gets one named client.Name, unless the
// extension has a device the web caller made before clients had ids, which
// it takes over, or the person reached max devices made by clients
// (ErrDeviceLimit; 0 means no limit). A client without an id uses the
// extension's first web device without one, as before. With more than
// ReuseAbove left on the current password it returns that one with Issued
// false; otherwise it stores a new random password (sealed) that expires
// after CredentialTTL. audit, when not nil, runs in the same transaction
// when a device was made or a new password stored, for the caller's audit
// entry. A new password is applied to Asterisk before the call returns.
//
// Two requests at once are one after the other: the extension's row is
// locked first (PostgreSQL; SQLite has one writer), and the unique index
// on (extension, client id) holds the rest (#328).
func (s *Store) IssueWebCredential(ctx context.Context, accountID int64, client Client, max int, audit func(tx *store.Tx, c WebCredential) error) (WebCredential, error) {
	var c WebCredential
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		x, found, err := ExtensionOfAccount(ctx, tx, accountID)
		if err != nil {
			return err
		}
		if !found {
			return ErrNoExtension
		}
		if tx.Dialect() == store.Postgres {
			if _, err := tx.Exec(ctx, `SELECT id FROM extensions WHERE id = ? FOR UPDATE`, x.ID); err != nil {
				return err
			}
		}
		if !x.Enabled {
			return ErrWebDeviceDisabled
		}
		devID, created, err := s.clientDevice(ctx, tx, x, client, max)
		if err != nil {
			return err
		}
		d, err := GetDevice(ctx, tx, devID)
		if err != nil {
			return err
		}
		if !d.Enabled || d.Transport != string(astconf.TransportWS) {
			return ErrWebDeviceDisabled
		}
		// A new web device gets the account's favourites as its keys; one
		// the web caller made before clients had ids keeps the keys it has
		if created && d.Kind == DeviceWeb {
			if err := copyFavourites(ctx, tx, accountID, x, d.ID); err != nil {
				return err
			}
		}
		c, err = s.issueCredential(ctx, tx, x, d, created, client.ID != "", audit)
		return err
	})
	return s.applyCredential(ctx, c, err)
}

func (s *Store) issueCredential(ctx context.Context, tx *store.Tx, x Extension, d Device, created, touchSeen bool,
	audit func(*store.Tx, WebCredential) error) (WebCredential, error) {
	now := s.now()
	if touchSeen {
		if _, err := tx.Exec(ctx, `UPDATE devices SET last_seen_at = ? WHERE id = ?`, store.TimeValue(now), d.ID); err != nil {
			return WebCredential{}, err
		}
	}
	c := WebCredential{DeviceID: idText(d.ID), Username: d.Username, Extension: x.Number, DisplayName: x.Name,
		DepartmentID: x.DepartmentID, DeviceName: d.Name, ClientKind: d.ClientKind, Created: created}
	if !created && d.CredentialExpiresAt != nil && d.CredentialExpiresAt.Sub(now) > ReuseAbove {
		password, err := s.RevealPassword(d)
		c.Password, c.ExpiresAt = password, d.CredentialExpiresAt.Time
		return c, err
	}
	password := newPassword()
	sealed, err := s.sealer.Seal(password)
	if err != nil {
		return WebCredential{}, err
	}
	c.Password, c.ExpiresAt, c.Issued = password, now.Add(CredentialTTL).UTC(), true
	if _, err := tx.Exec(ctx, `UPDATE devices SET sip_password = ?, credential_expires_at = ?, updated_at = ? WHERE id = ?`,
		sealed, store.TimeValue(c.ExpiresAt), store.TimeValue(now), d.ID); err != nil {
		return WebCredential{}, err
	}
	if audit != nil {
		err = audit(tx, c)
	}
	return c, err
}

func (s *Store) applyCredential(ctx context.Context, c WebCredential, err error) (WebCredential, error) {
	if err != nil {
		return WebCredential{}, err
	}
	if c.Issued {
		s.Changed()
		if s.apply != nil {
			if err := s.apply(ctx); err != nil {
				return WebCredential{}, fmt.Errorf("apply the new credentials: %w", err)
			}
		}
	}
	return c, nil
}

// IssueAppCredential uses the calling device linked to the app install.
// It creates the device on the first request from an account that has an
// extension, registering it as one of the person's own devices so it is
// listed, renamed and removed together with the app session.
func (s *Store) IssueAppCredential(ctx context.Context, sess appsession.Session, max int, audit func(*store.Tx, WebCredential) error) (WebCredential, error) {
	var c WebCredential
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		var name, kind string
		err := tx.QueryRow(ctx, `SELECT name, kind FROM app_sessions WHERE id = ? AND account_id = ? AND created_at = ? AND expires_at > ?`+
			tx.Pick("", " FOR UPDATE"), sess.ID, sess.AccountID, store.TimeValue(sess.CreatedAt.Time), store.TimeValue(s.now())).Scan(&name, &kind)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotYourWebDevice
		}
		if err != nil {
			return err
		}
		x, found, err := ExtensionOfAccount(ctx, tx, sess.AccountID)
		if err != nil {
			return err
		}
		if !found {
			return ErrNoExtension
		}
		if tx.Dialect() == store.Postgres {
			if _, err := tx.Exec(ctx, `SELECT id FROM extensions WHERE id = ? FOR UPDATE`, x.ID); err != nil {
				return err
			}
		}
		if !x.Enabled {
			return ErrWebDeviceDisabled
		}
		var id, extensionID int64
		err = tx.QueryRow(ctx, `SELECT id, extension_id FROM devices WHERE app_session_id = ?`, sess.ID).Scan(&id, &extensionID)
		created := errors.Is(err, sql.ErrNoRows)
		if created {
			if max > 0 {
				var n int
				if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE extension_id = ? AND client_id <> ''`, x.ID).Scan(&n); err != nil {
					return err
				}
				if n >= max {
					return ErrDeviceLimit
				}
			}
			devName, err := s.freeName(ctx, tx, x.ID, name)
			if err != nil {
				return err
			}
			devKind := Client{Kind: kind}.DeviceKind()
			id, _, err = s.CreateDevice(ctx, tx, Device{ExtensionID: x.ID, Name: devName, Kind: devKind,
				Transport: string(astconf.TransportWS), Enabled: true})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE devices SET app_session_id = ?, client_id = ?, client_kind = ? WHERE id = ?`,
				sess.ID, "app_"+sess.ID, kind, id); err != nil {
				return err
			}
			if devName != name {
				if _, err := tx.Exec(ctx, `UPDATE app_sessions SET name = ? WHERE id = ?`, devName, sess.ID); err != nil {
					return err
				}
			}
		} else if err != nil {
			return err
		} else if extensionID != x.ID {
			return ErrNotYourWebDevice
		}
		d, err := GetDevice(ctx, tx, id)
		if err != nil {
			return err
		}
		if !d.Enabled || d.Transport != string(astconf.TransportWS) || (d.Kind != DeviceApp && d.Kind != DeviceWeb) {
			return ErrWebDeviceDisabled
		}
		c, err = s.issueCredential(ctx, tx, x, d, created, true, audit)
		return err
	})
	return s.applyCredential(ctx, c, err)
}

// AppDevice checks that this device belongs to the install that opens SIP.
func (s *Store) AppDevice(ctx context.Context, sess appsession.Session, deviceID string) (WebDevice, error) {
	id, ok := parseID(deviceID)
	if !ok {
		return WebDevice{}, ErrNotYourWebDevice
	}
	var d WebDevice
	var deviceEnabled, extensionEnabled int
	var transport string
	var expires httpx.Time
	err := s.db.QueryRow(ctx, `SELECT d.enabled, e.enabled, d.transport, d.credential_expires_at FROM devices d
		JOIN extensions e ON e.id = d.extension_id JOIN app_sessions s ON s.id = d.app_session_id
		WHERE d.id = ? AND s.id = ? AND e.account_id = ? AND s.account_id = ? AND d.kind IN (?, ?)`,
		id, sess.ID, sess.AccountID, sess.AccountID, DeviceApp, DeviceWeb).Scan(&deviceEnabled, &extensionEnabled, &transport, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotYourWebDevice
	}
	if err != nil {
		return d, err
	}
	if transport != string(astconf.TransportWS) {
		return d, ErrNotYourWebDevice
	}
	if deviceEnabled == 0 || extensionEnabled == 0 {
		return d, ErrWebDeviceDisabled
	}
	if !s.now().Before(expires.Time) {
		return d, ErrCredentialExpired
	}
	return WebDevice{ID: deviceID, AccountID: sess.AccountID, Username: "dev-" + deviceID, ExpiresAt: expires.Time}, nil
}

// clientDevice finds or makes the device of a client of extension x and
// reports whether it made one.
func (s *Store) clientDevice(ctx context.Context, tx *store.Tx, x Extension, client Client, max int) (int64, bool, error) {
	if strings.HasPrefix(client.ID, "app_") {
		return 0, false, ErrNotYourWebDevice
	}
	var devID int64
	if client.ID == "" {
		err := tx.QueryRow(ctx, `SELECT id FROM devices WHERE extension_id = ? AND kind = ? AND client_id = '' AND app_session_id IS NULL ORDER BY id LIMIT 1`,
			x.ID, DeviceWeb).Scan(&devID)
		if isNoRows(err) {
			devID, _, err = s.CreateDevice(ctx, tx, Device{ExtensionID: x.ID, Name: WebCallerName, Kind: DeviceWeb,
				Transport: string(astconf.TransportWS), Enabled: true})
			return devID, err == nil, err
		}
		return devID, false, err
	}
	var appSession sql.NullString
	err := tx.QueryRow(ctx, `SELECT id, app_session_id FROM devices WHERE extension_id = ? AND client_id = ?`, x.ID, client.ID).Scan(&devID, &appSession)
	if err == nil && appSession.String != "" {
		return 0, false, ErrNotYourWebDevice
	}
	if err == nil || !isNoRows(err) {
		return devID, false, err
	}
	kind := client.DeviceKind()
	name, err := s.freeName(ctx, tx, x.ID, client.Name)
	if err != nil {
		return 0, false, err
	}
	// A device the web caller made before clients had ids becomes this
	// client's, with its favourites; it keeps no password the old client
	// could still use, because the caller gets a new one.
	err = tx.QueryRow(ctx, `SELECT id FROM devices WHERE extension_id = ? AND kind = ? AND client_id = '' AND app_session_id IS NULL AND name = ? ORDER BY id LIMIT 1`,
		x.ID, kind, WebCallerName).Scan(&devID)
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE devices SET client_id = ?, client_kind = ?, name = ?, credential_expires_at = NULL, updated_at = ? WHERE id = ?`,
			client.ID, client.Kind, name, store.TimeValue(s.now()), devID)
		return devID, true, err
	}
	if !isNoRows(err) {
		return 0, false, err
	}
	if max > 0 {
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE extension_id = ? AND client_id <> ''`, x.ID).Scan(&n); err != nil {
			return 0, false, err
		}
		if n >= max {
			return 0, false, ErrDeviceLimit
		}
	}
	devID, _, err = s.CreateDevice(ctx, tx, Device{ExtensionID: x.ID, Name: name, Kind: kind,
		Transport: string(astconf.TransportWS), Enabled: true})
	if err != nil {
		return 0, false, err
	}
	_, err = tx.Exec(ctx, `UPDATE devices SET client_id = ?, client_kind = ? WHERE id = ?`, client.ID, client.Kind, devID)
	return devID, true, err
}

// freeName returns name, or name with a number after it when another
// device of the extension has it: "Chrome on Windows (2)".
func (s *Store) freeName(ctx context.Context, tx *store.Tx, extensionID int64, name string) (string, error) {
	if checkName(name) != nil {
		name = WebCallerName
	}
	taken := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT name FROM devices WHERE extension_id = ?`, extensionID)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return "", err
		}
		taken[n] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	out := name
	for i := 2; taken[out]; i++ {
		out = fmt.Sprintf("%s (%d)", name, i)
	}
	return out, nil
}

// WebDevice checks a web or client-owned app device for the SIP WebSocket:
// it must be a WebSocket web device or client-owned app device of the
// account's own extension (ErrNotYourWebDevice), on with its extension
// (ErrWebDeviceDisabled), with credentials that have not run out
// (ErrCredentialExpired).
func (s *Store) WebDevice(ctx context.Context, accountID int64, deviceID string) (WebDevice, error) {
	id, ok := parseID(deviceID)
	if !ok {
		return WebDevice{}, ErrNotYourWebDevice
	}
	d, err := GetDevice(ctx, s.db, id)
	if errors.Is(err, ErrDeviceNotFound) || err == nil && (d.appSessionID != "" || d.Transport != string(astconf.TransportWS) || d.Kind != DeviceWeb && (d.Kind != DeviceApp || d.clientID == "")) {
		return WebDevice{}, ErrNotYourWebDevice
	}
	if err != nil {
		return WebDevice{}, err
	}
	x, err := GetExtension(ctx, s.db, d.ExtensionID)
	if err != nil {
		return WebDevice{}, err
	}
	if x.AccountID == nil || *x.AccountID != accountID {
		return WebDevice{}, ErrNotYourWebDevice
	}
	if !d.Enabled || !x.Enabled {
		return WebDevice{}, ErrWebDeviceDisabled
	}
	if d.CredentialExpiresAt == nil || !s.now().Before(d.CredentialExpiresAt.Time) {
		return WebDevice{}, ErrCredentialExpired
	}
	return WebDevice{ID: idText(d.ID), AccountID: accountID, Username: d.Username, ExpiresAt: d.CredentialExpiresAt.Time}, nil
}

// ExpireCredentials gives every web and app device whose credentials ran
// out a new random password that nobody receives, so the old one stops
// working in Asterisk at the next apply, and marks it as having no
// credentials (credential_expires_at empty). Each device gets the audit
// entry device.credentials_expired. It returns how many devices it
// changed; the caller applies the change (Changed).
func (s *Store) ExpireCredentials(ctx context.Context) (int, error) {
	now := s.now()
	n := 0
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		rows, err := tx.Query(ctx, `SELECT d.id, e.department_id FROM devices d JOIN extensions e ON e.id = d.extension_id
			WHERE d.kind IN (?, ?) AND d.credential_expires_at IS NOT NULL AND d.credential_expires_at <= ?`,
			DeviceWeb, DeviceApp, store.TimeValue(now))
		if err != nil {
			return err
		}
		type expired struct{ id, dept int64 }
		var list []expired
		for rows.Next() {
			var e expired
			if err := rows.Scan(&e.id, &e.dept); err != nil {
				rows.Close()
				return err
			}
			list = append(list, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, e := range list {
			sealed, err := s.sealer.Seal(newPassword())
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE devices SET sip_password = ?, credential_expires_at = NULL, updated_at = ? WHERE id = ?`,
				sealed, store.TimeValue(now), e.id); err != nil {
				return err
			}
			if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "device.credentials_expired",
				TargetType: "device", TargetID: idText(e.id), DepartmentID: e.dept}); err != nil {
				return err
			}
		}
		n = len(list)
		return nil
	})
	return n, err
}

// RunCredentialExpiry runs ExpireCredentials every minute until ctx ends
// and applies what it changed. The server runs it as a job.
func (s *Store) RunCredentialExpiry(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		n, err := s.ExpireCredentials(ctx)
		if err != nil && ctx.Err() == nil {
			logging.Logf("calling", "WARN: expired device credentials not replaced yet: %v", err)
		}
		if n > 0 {
			s.Changed()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// FavouriteTargets answers which extensions the person of an extension
// may have as keys: those the favourites list shows them (#2543).
type FavouriteTargets func(ctx context.Context, q store.Querier, extensionID int64) (func(target int64) bool, error)

var favouriteTargets FavouriteTargets

// RegisterFavouriteTargets sets the FavouriteTargets. Presence calls it
// from init.
func RegisterFavouriteTargets(fn FavouriteTargets) { favouriteTargets = fn }

// copyFavourites gives the new web device of extension x the account's
// favourites as blf keys, at their positions, when it has no keys yet:
// only those the person sees (FavouriteTargets), as the favourites list
// shows them. Without a FavouriteTargets only the extension's own
// department counts.
func copyFavourites(ctx context.Context, tx *store.Tx, accountID int64, x Extension, device int64) error {
	var keys int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM device_keys WHERE device_id = ?`, device).Scan(&keys); err != nil || keys > 0 {
		return err
	}
	type favourite struct {
		position, extension, department int64
		label                           string
	}
	rows, err := tx.Query(ctx, `SELECT f.position, f.extension_id, e.department_id, f.label FROM account_favourites f
		JOIN extensions e ON e.id = f.extension_id WHERE f.account_id = ? ORDER BY f.position`, accountID)
	if err != nil {
		return err
	}
	var list []favourite
	for rows.Next() {
		var f favourite
		if err := rows.Scan(&f.position, &f.extension, &f.department, &f.label); err != nil {
			rows.Close()
			return err
		}
		list = append(list, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(list) == 0 {
		return err
	}
	sees := func(f favourite) bool { return f.department == x.DepartmentID }
	if favouriteTargets != nil {
		seen, err := favouriteTargets(ctx, tx, x.ID)
		if err != nil {
			return err
		}
		sees = func(f favourite) bool { return seen(f.extension) }
	}
	for _, f := range list {
		if !sees(f) {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO device_keys (device_id, position, kind, label, extension_id, value, line)
			VALUES (?, ?, 'blf', ?, ?, '', 1)`, device, f.position, f.label, f.extension); err != nil {
			return err
		}
	}
	return nil
}
