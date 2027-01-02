package fax

import (
	"context"

	"github.com/neo-stk/neopbx/neopbx-server/pbx"
)

// Part is the pbx.Part of fax: it writes the dialplan helpers and, with
// AdapterT38 on, T.38 on the endpoints of analogue adapters, so a fax
// machine behind one relays its faxes over T.38.
type Part struct{ s *Service }

// Part returns the part. Add it after core calling's, which adds the
// devices.
func (s *Service) Part() Part { return Part{s: s} }

// Fill implements pbx.Part.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	m.Asterisk.Fax.Enabled = true
	set, err := LoadSettings(ctx, p.s.o.DB)
	if err != nil {
		return err
	}
	if !set.AdapterT38 {
		return nil
	}
	rows, err := p.s.o.DB.Query(ctx, `SELECT id FROM devices WHERE kind = 'adapter'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	adapters := map[string]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		adapters[idText(id)] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range m.Asterisk.Devices {
		if adapters[m.Asterisk.Devices[i].ID] && !m.Asterisk.Devices[i].WebRTC {
			m.Asterisk.Devices[i].T38 = true
		}
	}
	return nil
}
