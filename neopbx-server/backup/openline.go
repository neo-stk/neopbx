package backup

import (
	"context"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// What shows only once the server spoke to a target is kept from then on: whether
// a file server encrypts, for the list of targets, and that the target answered,
// for whoever wants it to trust another host key or certificate.

func openLineKey(id int64) string { return "backup.target_open_line." + strconv.FormatInt(id, 10) }

func answeredKey(id int64) string { return "backup.target_answered." + strconv.FormatInt(id, 10) }

// opened notes what an open target showed.
func (s *Service) opened(ctx context.Context, t TargetRow, tg target.Target) error {
	if err := s.noteLine(ctx, t, tg); err != nil {
		return err
	}
	if t.Settings.Kind != target.KindSFTP && t.Settings.Kind != target.KindFTP {
		return nil // nothing to trust
	}
	who := accountAt(t.Settings)
	if was, _, err := s.env.Store.GetConfig(ctx, answeredKey(t.ID)); err != nil || was == who {
		return err
	}
	return s.env.Store.SetConfig(ctx, answeredKey(t.ID), who)
}

// accountAt is a target's server and the account there, without the folder.
func accountAt(s target.Settings) string {
	s.Folder, s.Share, s.Path, s.Prefix = "", "", "", ""
	return s.Kind + " " + s.TLS + " " + s.Place()
}

// Answered are the targets of list that took the server's sign-in before, with
// the account they have now.
func Answered(ctx context.Context, db *store.DB, list []TargetRow) (map[int64]bool, error) {
	out := map[int64]bool{}
	for _, t := range list {
		who, _, err := db.GetConfig(ctx, answeredKey(t.ID))
		if err != nil {
			return nil, err
		}
		out[t.ID] = who == accountAt(t.Settings)
	}
	return out, nil
}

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
