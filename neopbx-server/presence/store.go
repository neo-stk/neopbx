package presence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

var (
	reDialled = regexp.MustCompile(`^[0-9*#+]{1,32}$`)
	reDTMF    = regexp.MustCompile(`^[0-9*#A-D]{1,32}$`)
	reSlot    = regexp.MustCompile(`^[0-9]{1,8}$`)
	reBridge  = regexp.MustCompile(`^[1-9][0-9]{1,23}$`)
	reQueue   = regexp.MustCompile(`^[0-9]{0,8}$`)
	reStatus  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

const maxLabel = 40

// Keys returns the keys of a device in order, with the number and name of
// each target extension.
func Keys(ctx context.Context, q store.Querier, deviceID int64) ([]Key, error) {
	rows, err := q.Query(ctx, `SELECT k.position, k.kind, k.label, k.extension_id, COALESCE(e.number, ''), COALESCE(e.name, ''), k.value, k.line
		FROM device_keys k LEFT JOIN extensions e ON e.id = k.extension_id
		WHERE k.device_id = ? ORDER BY k.position`, deviceID)
	if err != nil {
		return nil, fmt.Errorf("list keys: %w", err)
	}
	defer rows.Close()
	out := []Key{}
	for rows.Next() {
		var k Key
		var ext *int64
		if err := rows.Scan(&k.Position, &k.Kind, &k.Label, &ext, &k.Number, &k.Name, &k.Value, &k.Line); err != nil {
			return nil, err
		}
		k.ExtensionID = ext
		out = append(out, k)
	}
	return out, rows.Err()
}

// CheckKeys checks a device's keys and numbers them in their order. visible
// says whether the device's person may see an extension; blf and intercom
// keys may only point at those.
func CheckKeys(keys []Key, visible func(extensionID int64) bool) ([]Key, error) {
	if len(keys) > MaxKeys {
		return nil, ErrKeysTooMany
	}
	out := make([]Key, len(keys))
	for i, k := range keys {
		k.Position = i + 1
		k.Number, k.Name = "", ""
		k.Label = strings.TrimSpace(k.Label)
		if utf8.RuneCountInString(k.Label) > maxLabel || strings.IndexFunc(k.Label, unicode.IsControl) >= 0 {
			return nil, ErrKeyLabelInvalid
		}
		if k.Line == 0 {
			k.Line = 1
		}
		if k.Line < 1 || k.Line > 16 {
			return nil, ErrKeyLineInvalid
		}
		switch k.Kind {
		case KeyBLF, KeyIntercom:
			if k.ExtensionID == nil {
				return nil, ErrKeyTargetMissing
			}
			if !visible(*k.ExtensionID) {
				return nil, ErrKeyTargetHidden
			}
			k.Value = ""
		case KeyBridge, KeySpeedDial, KeyDTMF, KeyPark, KeyQueueLogin, KeyStatus:
			k.ExtensionID = nil
			k.Value = strings.TrimSpace(k.Value)
			re := map[KeyKind]*regexp.Regexp{KeyBridge: reBridge, KeySpeedDial: reDialled, KeyDTMF: reDTMF, KeyPark: reSlot, KeyQueueLogin: reQueue, KeyStatus: reStatus}[k.Kind]
			if !re.MatchString(k.Value) {
				return nil, ErrKeyValueInvalid
			}
		case KeyLine, KeyVoicemail, KeyNone:
			k.ExtensionID, k.Value = nil, ""
		default:
			return nil, ErrKeyKindInvalid
		}
		out[i] = k
	}
	return out, nil
}

// Whoever writes a device's keys holds, in this order, the device's extension
// and those the new keys point at (HoldTargets), the devices by id, their key rows (HoldKeys) and
// then an account's favourites. An extension's own row comes before all of it
// (calling.UpdateExtension). On PostgreSQL two that keep to it wait for each
// other and never lock each other out; SQLite has one writer.

// HoldTargets keeps the extensions the keys point at, and the one whose device
// has them, from moving to another department and from being deleted until the
// transaction ends. departments
// has the department of each as it was checked; false when one is gone or in
// another by now.
func HoldTargets(ctx context.Context, tx *store.Tx, departments map[int64]int64) (bool, error) {
	for _, id := range slices.Sorted(maps.Keys(departments)) {
		var now int64
		err := tx.QueryRow(ctx, `SELECT department_id FROM extensions WHERE id = ?`+tx.Pick("", " FOR SHARE"), id).Scan(&now)
		if isNoRows(err) || err == nil && now != departments[id] {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("hold a key's extension: %w", err)
		}
	}
	return true, nil
}

// HoldKeys waits for whoever changes a device's keys without its row, such as
// the deletion of an extension they point at, and keeps others out. The caller
// holds the device: a list without rows has nothing to hold.
func HoldKeys(ctx context.Context, tx *store.Tx, deviceID int64) error {
	if _, err := tx.Exec(ctx, `SELECT position FROM device_keys WHERE device_id = ? ORDER BY position`+tx.Pick("", " FOR UPDATE"), deviceID); err != nil {
		return fmt.Errorf("hold the keys: %w", err)
	}
	return nil
}

// SetKeys replaces the keys of a device. Check them with CheckKeys first.
func SetKeys(ctx context.Context, tx *store.Tx, deviceID int64, keys []Key) error {
	if _, err := tx.Exec(ctx, `DELETE FROM device_keys WHERE device_id = ?`, deviceID); err != nil {
		return fmt.Errorf("clear keys: %w", err)
	}
	for _, k := range keys {
		if _, err := tx.Exec(ctx, `INSERT INTO device_keys (device_id, position, kind, label, extension_id, value, line)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, deviceID, k.Position, string(k.Kind), k.Label, k.ExtensionID, k.Value, k.Line); err != nil {
			return fmt.Errorf("save key %d: %w", k.Position, err)
		}
	}
	return nil
}

// GetRules returns a department's presence settings; a department without
// its own has the defaults.
func GetRules(ctx context.Context, q store.Querier, departmentID int64) (Rules, error) {
	r := Rules{DepartmentID: departmentID, Pickup: PickupDepartment, SharedWith: IDs{}}
	var pickup string
	err := q.QueryRow(ctx, `SELECT pickup FROM department_presence WHERE department_id = ?`, departmentID).Scan(&pickup)
	switch {
	case err == nil:
		r.Pickup = pickup
	case !isNoRows(err):
		return r, fmt.Errorf("read the pickup rule: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT viewer_department_id FROM presence_shares WHERE department_id = ? ORDER BY viewer_department_id`, departmentID)
	if err != nil {
		return r, fmt.Errorf("read the shares: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return r, err
		}
		r.SharedWith = append(r.SharedWith, id)
	}
	return r, rows.Err()
}

// SetRules saves a department's presence settings. Shares name other
// departments that exist, and are refused in multi-company mode.
func SetRules(ctx context.Context, tx *store.Tx, r Rules, now time.Time) error {
	if r.Pickup != PickupDepartment && r.Pickup != PickupPermission {
		return ErrPickupInvalid
	}
	if len(r.SharedWith) > 0 {
		mc, err := access.MultiCompany(ctx, tx)
		if err != nil {
			return err
		}
		if mc {
			return ErrShareCompanies
		}
	}
	seen := map[int64]bool{}
	for _, id := range r.SharedWith {
		if id == r.DepartmentID || seen[id] {
			return ErrShareInvalid
		}
		seen[id] = true
		if _, ok, err := access.GetDepartment(ctx, tx, id); err != nil {
			return err
		} else if !ok {
			return ErrShareInvalid
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO department_presence (department_id, pickup, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (department_id) DO UPDATE SET pickup = excluded.pickup, updated_at = excluded.updated_at`,
		r.DepartmentID, r.Pickup, store.TimeValue(now)); err != nil {
		return fmt.Errorf("save the pickup rule: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM presence_shares WHERE department_id = ?`, r.DepartmentID); err != nil {
		return fmt.Errorf("clear the shares: %w", err)
	}
	for _, id := range r.SharedWith {
		if _, err := tx.Exec(ctx, `INSERT INTO presence_shares (department_id, viewer_department_id) VALUES (?, ?)`, r.DepartmentID, id); err != nil {
			return fmt.Errorf("save a share: %w", err)
		}
	}
	return nil
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
