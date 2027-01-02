package music

import (
	"context"
	"slices"
	"strconv"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neo-stk/neopbx/neopbx-server/logging"
	"github.com/neo-stk/neopbx/neopbx-server/pbx"
)

// Part is the pbx.Part of music on hold: it adds every class that has a
// file to Asterisk's configuration, and makes each device of a department
// with a class of its own suggest that class. Add it after the Part of
// core calling and before calling's MusicPart, which gives the other
// devices the server's default class.
type Part struct{ S *Service }

var _ pbx.Part = Part{}

// Fill adds the classes and the departments' classes.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	classes := map[string]bool{}
	for _, c := range m.Asterisk.MusicOnHold {
		classes[c.Name] = true
	}
	add := func(c Class) {
		if c.Files == 0 || classes[c.Name] {
			return
		}
		sort := c.Sort
		if sort == "" {
			sort = SortRandom
		}
		m.Asterisk.MusicOnHold = append(m.Asterisk.MusicOnHold, astconf.MusicOnHoldClass{Name: c.Name, Directory: c.dir, Sort: sort,
			Revision: revision(c.dir)})
		classes[c.Name] = true
	}
	for _, c := range p.S.packClasses() {
		add(c)
	}
	up, err := p.S.uploaded(ctx, p.S.DB)
	if err != nil {
		return err
	}
	for _, c := range up {
		add(c)
	}
	// The default class's folder changes too when the music pack or the
	// chime changes; its revision makes Asterisk read it again.
	for i := range m.Asterisk.MusicOnHold {
		if c := &m.Asterisk.MusicOnHold[i]; c.Name == "default" && c.Revision == "" {
			c.Revision = revision(c.Directory)
		}
	}

	rows, err := p.S.DB.Query(ctx, `SELECT d.id, m.class FROM devices d JOIN extensions x ON x.id = d.extension_id
		JOIN department_music m ON m.department_id = x.department_id`)
	if err != nil {
		return err
	}
	byDevice := map[string]string{}
	for rows.Next() {
		var id int64
		var class string
		if err := rows.Scan(&id, &class); err != nil {
			rows.Close()
			return err
		}
		byDevice[strconv.FormatInt(id, 10)] = class
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	warned := map[string]bool{}
	for i := range m.Asterisk.Devices {
		d := &m.Asterisk.Devices[i]
		class, ok := byDevice[d.ID]
		if !ok || d.MusicOnHold != "" {
			continue
		}
		if !classes[class] {
			if !warned[class] {
				logging.Logf("music", "WARN: the music on hold class %q has no files; its departments play the default class", class)
				warned[class] = true
			}
			continue
		}
		d.MusicOnHold = class
	}
	slices.SortFunc(m.Asterisk.MusicOnHold, func(a, b astconf.MusicOnHoldClass) int {
		switch {
		case a.Name < b.Name:
			return -1
		case a.Name > b.Name:
			return 1
		}
		return 0
	})
	return nil
}
