package queuestore

import (
	"context"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// loginKey is a queue login key of a phone (#308): the lamp it shows and
// the hint that follows the lamp, in the department of the phone's
// extension.
type loginKey struct {
	lamp queues.Lamp
	hint string
	dept int64
}

// loginKeys reads the queue login keys of every device, one per hint. A
// key whose queue is not a queue of its extension's department gets none:
// it still toggles the login (*64801*201) but shows no lamp.
func loginKeys(ctx context.Context, q store.Querier) ([]loginKey, error) {
	type queueRow struct{ id, dept int64 }
	byNumber := map[string]queueRow{}
	rows, err := q.Query(ctx, `SELECT id, number, department_id FROM queues`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r queueRow
		var number string
		if err := rows.Scan(&r.id, &number, &r.dept); err != nil {
			rows.Close()
			return nil, err
		}
		byNumber[number] = r
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT k.value, e.id, e.number, e.department_id FROM device_keys k
		JOIN devices d ON d.id = k.device_id JOIN extensions e ON e.id = d.extension_id
		WHERE k.kind = 'queue_login' ORDER BY e.number, k.value`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []loginKey
	seen := map[string]bool{}
	for rows.Next() {
		var value, number string
		var ext, dept int64
		if err := rows.Scan(&value, &ext, &number, &dept); err != nil {
			return nil, err
		}
		k := loginKey{lamp: queues.Lamp{ExtensionID: strconv.FormatInt(ext, 10)}, dept: dept,
			hint: queues.CodeToggle + value + "*" + number}
		if value != "" {
			r, ok := byNumber[value]
			if !ok || r.dept != dept {
				continue
			}
			k.lamp.QueueID = strconv.FormatInt(r.id, 10)
		}
		if !seen[k.hint] {
			seen[k.hint] = true
			out = append(out, k)
		}
	}
	return out, rows.Err()
}

// Part is the pbx.Part of the queues: a hint for each queue login key, in
// its extension's department, that follows the key's lamp. Add it after
// presence's part, which rebuilds the hints of extensions.
type Part struct{ s *Service }

var _ pbx.Part = Part{}

// Part returns the service's pbx.Part.
func (s *Service) Part() Part { return Part{s: s} }

// Fill adds the hints.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	keys, err := loginKeys(ctx, p.s.db)
	if err != nil {
		return err
	}
	for _, k := range keys {
		m.Asterisk.Hints = append(m.Asterisk.Hints, astconf.Hint{Extension: k.hint, State: k.lamp.Name(),
			Department: strconv.FormatInt(k.dept, 10)})
	}
	return nil
}
