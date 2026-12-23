package backup

import (
	"context"
	"errors"
	"log"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
)

// marks is the server's mark on the target t (copies.Marks).
func (s *Service) marks(t TargetRow) copies.Marks {
	return copies.Marks{DB: s.env.Store, DataDir: s.env.Config.DataDir, TargetID: t.ID, Settings: t.Settings, Options: s.targetOptions, Now: s.clock.Now()}
}

// WatchMarks looks at the marks on the targets the server uses, at its start
// and every hour, so a second server with its id shows on Admin home also while
// there is nothing to copy or to remove.
func (s *Service) WatchMarks(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.LookAtMarks(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// LookAtMarks looks at each of them once.
func (s *Service) LookAtMarks(ctx context.Context) {
	list, err := s.Targets(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("WARN: backup: look for other servers on the targets: %v", err)
		}
		return
	}
	for _, t := range list {
		if used, err := s.used(ctx, t); err != nil || !used {
			continue
		}
		if err := s.marks(t).Look(ctx, false); err != nil && !errors.Is(err, copies.ErrOtherServer) && ctx.Err() == nil {
			log.Printf("WARN: backup: look for another server on the target %s: %v", t.Name, err)
		}
	}
}

// used reports whether the server has backups or copies on the target.
func (s *Service) used(ctx context.Context, t TargetRow) (bool, error) {
	if !t.Enabled || t.LastError == "secrets_unreadable" {
		return false, nil
	}
	if !t.LastUploadAt.IsZero() {
		return true, nil
	}
	var n int
	err := s.env.Store.QueryRow(ctx, `SELECT COUNT(*) FROM server_config WHERE key LIKE ?`, "backup_target."+strconv.FormatInt(t.ID, 10)+".%").Scan(&n)
	return n > 0, err
}

// TakeOverTarget is an admin's word that this server, and not another one with
// the same id, goes on at the target.
func (s *Service) TakeOverTarget(ctx context.Context, id int64) (TargetRow, error) {
	t, err := s.Target(ctx, id)
	if err != nil {
		return t, err
	}
	if err := s.marks(t).TakeOver(ctx); err != nil {
		return t, &TargetError{err}
	}
	return t, nil
}

// OtherServers answers, by the id of a target, since when another server with
// this one's id uses it.
func (s *Service) OtherServers(ctx context.Context, list []TargetRow) (map[int64]time.Time, error) {
	places, err := copies.OtherServers(ctx, s.env.Store, s.env.Config.DataDir)
	out := map[int64]time.Time{}
	for _, t := range list {
		if at, there := places[t.Settings.Place()]; there {
			out[t.ID] = at
		}
	}
	return out, err
}
