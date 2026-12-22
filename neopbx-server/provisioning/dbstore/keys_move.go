package dbstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// emptyKeysAcross empties the phones' own blf and intercom keys between
// the extension that moves to the department dept and its old company, in
// multi-company mode, as calling does with the device keys (#512): the
// keys of its own phone to extensions elsewhere, and other companies' keys
// to it. A key keeps its place. It runs before calling writes the
// extension's own row, so the extension's old department is still there.
func emptyKeysAcross(ctx context.Context, tx *store.Tx, ext, dept int64, version time.Time) ([]calling.EmptiedPhoneKeys, error) {
	multi, err := access.MultiCompany(ctx, tx)
	if err != nil || !multi {
		return nil, err
	}
	// Where every number is after the move
	at := map[string]int64{}
	rows, err := tx.Query(ctx, `SELECT number, CASE WHEN id = ? THEN ? ELSE department_id END FROM extensions`, ext, dept)
	if err != nil {
		return nil, fmt.Errorf("extensions of the companies: %w", err)
	}
	for rows.Next() {
		var number string
		var d int64
		if err := rows.Scan(&number, &d); err != nil {
			rows.Close()
			return nil, err
		}
		at[number] = d
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// FOR UPDATE holds the rows on PostgreSQL until the write below, so keys
	// somebody saves meanwhile are not overwritten; SQLite has one writer
	rows, err = tx.Query(ctx, `SELECT p.id, p.keys, CASE WHEN x.id = ? THEN ? ELSE x.department_id END
		FROM phones p JOIN devices d ON d.id = p.device_id JOIN extensions x ON x.id = d.extension_id
		WHERE x.id = ? OR p.keys LIKE '%"value":"' || (SELECT number FROM extensions WHERE id = ?) || '"%' ORDER BY p.id`+
		tx.Pick("", " FOR UPDATE OF p"), ext, dept, ext, ext)
	if err != nil {
		return nil, fmt.Errorf("phone keys across companies: %w", err)
	}
	var out []calling.EmptiedPhoneKeys
	changed := map[string][]prov.Key{}
	for rows.Next() {
		var id, department int64
		var raw string
		if err := rows.Scan(&id, &raw, &department); err != nil {
			rows.Close()
			return nil, err
		}
		var keys []prov.Key
		if err := json.Unmarshal([]byte(raw), &keys); err != nil {
			rows.Close()
			return nil, fmt.Errorf("phone %d: keys: %w", id, err)
		}
		keys, positions := prov.EmptyKeys(keys, func(number string) bool {
			d, ok := at[number]
			return ok && d != department
		})
		if len(positions) == 0 {
			continue
		}
		phone := strconv.FormatInt(id, 10)
		changed[phone] = keys
		out = append(out, calling.EmptiedPhoneKeys{PhoneID: phone, DepartmentID: department, Positions: positions})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, p := range out {
		raw, err := json.Marshal(changed[p.PhoneID])
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE phones SET keys = ?, updated_at = ? WHERE id = ?`, string(raw), store.TimeValue(version), p.PhoneID); err != nil {
			return nil, fmt.Errorf("phone %s: keys: %w", p.PhoneID, err)
		}
	}
	return out, nil
}
