package backup

import (
	"context"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Whether a file server encrypts shows only once the server spoke to it. So
// each test and each copy keeps it, for the list of targets.

func openLineKey(id int64) string { return "backup.target_open_line." + strconv.FormatInt(id, 10) }

func (s *Service) noteLine(ctx context.Context, t TargetRow, tg target.Target) error {
	line, ok := tg.(interface{ OpenLine() bool })
	if !ok || t.Settings.Kind != target.KindSMB {
		return nil
	}
	place := ""
	if line.OpenLine() {
		place = t.Settings.Place()
	}
	was, _, err := s.env.Store.GetConfig(ctx, openLineKey(t.ID))
	if err != nil || was == place {
		return err
	}
	return s.env.Store.SetConfig(ctx, openLineKey(t.ID), place)
}

// OpenLines are the targets of list whose files can be read on the way: by their
// settings, or a file server that did not encrypt when the server last spoke to
// it.
func OpenLines(ctx context.Context, db *store.DB, list []TargetRow) (map[int64]bool, error) {
	out := map[int64]bool{}
	for _, t := range list {
		if t.Settings.Kind != target.KindSMB {
			out[t.ID] = t.Settings.InTheClear()
			continue
		}
		at, _, err := db.GetConfig(ctx, openLineKey(t.ID))
		if err != nil {
			return nil, err
		}
		out[t.ID] = at != "" && at == t.Settings.Place()
	}
	return out, nil
}
