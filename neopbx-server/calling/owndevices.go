package calling

import (
	"context"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A person's own devices (docs/own-devices.md). Every browser, desktop app
// install and phone app of a person is a device of their extension with
// its own SIP login. The client keeps a random id of its own and sends it
// with each request for credentials; the store finds the client's device
// by it, or makes one. The person lists, renames and removes these
// devices; desk phones and other devices an admin made are listed too but
// stay the admin's.

// The kinds of client.
const (
	ClientWeb     = "web"
	ClientDesktop = "desktop"
	ClientMobile  = "mobile"
)

// ClientKinds lists the kinds of client.
var ClientKinds = []string{ClientWeb, ClientDesktop, ClientMobile}

// Client is the program that asks for credentials: its id, its kind and
// the name its device gets when it is made.
type Client struct {
	ID   string
	Kind string
	Name string
}

var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// ValidClientID reports whether id may name a client: 16 to 64 letters,
// digits, dashes and underscores, without the app_ prefix reserved for
// calling devices linked to app sessions.
func ValidClientID(id string) bool {
	return clientIDPattern.MatchString(id) && !strings.HasPrefix(id, "app_")
}

// ValidClientKind reports whether kind is a kind of client.
func ValidClientKind(kind string) bool {
	for _, k := range ClientKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// DeviceKind is the kind of device a client gets: the phone apps are app
// devices, browsers and the desktop app (the web caller in a window) web
// devices.
func (c Client) DeviceKind() string {
	if c.Kind == ClientMobile {
		return DeviceApp
	}
	return DeviceWeb
}

// CleanName makes text a device name the store takes: control characters
// and the characters names may not hold become spaces, runs of spaces one,
// and it is cut to max characters. It returns "" when nothing is left.
func CleanName(text string, max int) string {
	if !utf8.ValidString(text) {
		return ""
	}
	var b strings.Builder
	for _, r := range text {
		if r < 0x20 || r == 0x7f || strings.ContainsRune("\"<>\\;", r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(out) > max {
		out = strings.TrimSpace(string([]rune(out)[:max]))
	}
	return out
}

// OwnDevices lists every device of the account's extension, oldest first,
// and the extension. found is false when the account has no extension.
func OwnDevices(ctx context.Context, q store.Querier, accountID int64) ([]Device, Extension, bool, error) {
	x, found, err := ExtensionOfAccount(ctx, q, accountID)
	if err != nil || !found {
		return nil, x, found, err
	}
	rows, err := q.Query(ctx, `SELECT `+deviceColumns+` FROM devices d JOIN extensions e ON e.id = d.extension_id
		WHERE d.extension_id = ? ORDER BY d.id`, x.ID)
	if err != nil {
		return nil, x, true, err
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, x, true, err
		}
		out = append(out, d)
	}
	return out, x, true, rows.Err()
}

// OwnDevice reads a device of the account's own extension;
// ErrDeviceNotFound for any other.
func OwnDevice(ctx context.Context, q store.Querier, accountID, deviceID int64) (Device, error) {
	d, err := GetDevice(ctx, q, deviceID)
	if err != nil {
		return d, err
	}
	x, found, err := ExtensionOfAccount(ctx, q, accountID)
	if err != nil {
		return d, err
	}
	if !found || x.ID != d.ExtensionID {
		return Device{}, ErrDeviceNotFound
	}
	return d, nil
}

// IsOwn reports whether the person manages the device themself: one of
// their clients or app sessions made it.
func (d Device) IsOwn() bool { return d.clientID != "" || d.appSessionID != "" }

// RenameOwnDevice gives a device of the account's own clients a new name.
// A device an admin made is refused (ErrDeviceNotOwn).
func (s *Store) RenameOwnDevice(ctx context.Context, tx *store.Tx, accountID, deviceID int64, name string) (Device, error) {
	d, err := OwnDevice(ctx, tx, accountID, deviceID)
	if err != nil {
		return d, err
	}
	if !d.IsOwn() {
		return d, ErrDeviceNotOwn
	}
	if err := checkName(name); err != nil {
		return d, err
	}
	if _, err := tx.Exec(ctx, `UPDATE devices SET name = ?, updated_at = ? WHERE id = ?`, name, store.TimeValue(s.now()), d.ID); err != nil {
		return d, err
	}
	if d.appSessionID != "" {
		if _, err := tx.Exec(ctx, `UPDATE app_sessions SET name = ? WHERE id = ?`, name, d.appSessionID); err != nil {
			return d, err
		}
	}
	return GetDevice(ctx, tx, d.ID)
}

// DeleteOwnDevice removes a device of the account's own clients. A device
// an admin made is refused (ErrDeviceNotOwn). The caller applies the
// change (Changed) so its registration ends.
func (s *Store) DeleteOwnDevice(ctx context.Context, tx *store.Tx, proof signinproof.Proof, accountID, deviceID int64) (Device, error) {
	d, err := OwnDevice(ctx, tx, accountID, deviceID)
	if err != nil {
		return d, err
	}
	if !d.IsOwn() {
		return d, ErrDeviceNotOwn
	}
	return d, s.DeleteDevice(ctx, tx, proof, d.ID)
}

// SeeDevice notes that a device's client is there now (its socket opened).
func (s *Store) SeeDevice(ctx context.Context, deviceID int64) error {
	_, err := s.db.Exec(ctx, `UPDATE devices SET last_seen_at = ? WHERE id = ? AND client_id <> ''`, store.TimeValue(s.now()), deviceID)
	return err
}
