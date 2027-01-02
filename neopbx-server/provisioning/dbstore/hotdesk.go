package dbstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// hotDeskFeature is hot desking's row in the feature code table
// (hotdesk.Feature, whose package this one does not need otherwise).
const hotDeskFeature = "hotdesk"

// sharedPhone reads whether people take turns at a device, and the
// extension logged in at it, 0 for nobody. An extension that was turned off,
// or whose person's account is disabled, counts as nobody, so the phone gives
// up its keys.
func (s *Store) sharedPhone(ctx context.Context, device int64) (*prov.Shared, int64, error) {
	var person, department int64
	err := s.db.QueryRow(ctx, `SELECT CASE WHEN a.status = 'disabled' THEN 0 ELSE COALESCE(x.id, 0) END,
		CASE WHEN a.status = 'disabled' THEN 0 ELSE COALESCE(x.department_id, 0) END FROM hotdesk_devices h
		LEFT JOIN extensions x ON x.id = h.extension_id AND x.enabled = 1
		LEFT JOIN accounts a ON a.id = x.account_id WHERE h.device_id = ?`, device).Scan(&person, &department)
	if isNoRows(err) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	sh := &prov.Shared{Person: person != 0, PersonDepartment: department}
	code, on, found, err := forwarding.FeatureCodeOf(ctx, s.db, hotDeskFeature)
	if err != nil {
		return nil, 0, err
	}
	if found && on {
		sh.Code = code
	}
	return sh, person, nil
}

// personKeys are the keys a person takes along to a shared phone: those of
// their own desk phone, else of their web caller, which holds their
// favourites. Shared phones are nobody's own. A key to an extension the
// person may not see (anymore) is empty.
func (s *Store) personKeys(ctx context.Context, extension int64) ([]presence.Key, error) {
	rows, err := s.db.Query(ctx, `SELECT d.id, COALESCE(p.keys, '[]') FROM devices d LEFT JOIN phones p ON p.device_id = d.id
		WHERE d.extension_id = ? AND NOT EXISTS (SELECT 1 FROM hotdesk_devices h WHERE h.device_id = d.id)
		ORDER BY CASE d.kind WHEN 'desk_phone' THEN 0 WHEN 'sip' THEN 1 WHEN 'adapter' THEN 2 WHEN 'web' THEN 3 ELSE 4 END, d.id`, extension)
	if err != nil {
		return nil, fmt.Errorf("list a person's devices: %w", err)
	}
	type own struct {
		id    int64
		phone string
	}
	var devices []own
	for rows.Next() {
		var d own
		if err := rows.Scan(&d.id, &d.phone); err != nil {
			rows.Close()
			return nil, err
		}
		devices = append(devices, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(devices) == 0 {
		return nil, err
	}
	world, err := presence.Load(ctx, s.db)
	if err != nil {
		return nil, err
	}
	seen := world.SeenFrom(extension)
	for _, d := range devices {
		keys, err := presence.Keys(ctx, s.db, d.id)
		if err != nil {
			return nil, err
		}
		if len(keys) == 0 {
			if keys, err = phoneKeys(world, d.phone); err != nil {
				return nil, fmt.Errorf("device %d: keys: %w", d.id, err)
			}
		}
		if len(keys) == 0 {
			continue
		}
		for i, k := range keys {
			if k.Kind != presence.KeyBLF && k.Kind != presence.KeyIntercom {
				continue
			}
			if k.ExtensionID == nil || !seen.Contains(world.Extensions[*k.ExtensionID].DepartmentID) {
				keys[i] = presence.Key{Position: k.Position, Kind: presence.KeyNone}
			}
		}
		return keys, nil
	}
	return nil, nil
}

// phoneKeys reads the keys an admin set on a phone itself (phones.keys),
// which name extensions by number.
func phoneKeys(world *presence.World, raw string) ([]presence.Key, error) {
	var list []prov.Key
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, err
	}
	var out []presence.Key
	for _, k := range list {
		pk := presence.Key{Position: k.Index, Kind: presence.KeyKind(k.Kind), Label: k.Label, Value: k.Value, Line: k.Line}
		if k.Kind == prov.KeyBLF || k.Kind == prov.KeyIntercom {
			// A number that is no extension (a parking slot's or a bridge's
			// lamp) stays out: who may see it is not known here
			if id, ok := world.ByNumber[k.Value]; ok {
				pk.ExtensionID, pk.Number, pk.Value = &id, k.Value, ""
			}
		}
		out = append(out, pk)
	}
	return out, nil
}
