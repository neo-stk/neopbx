package voicemail

import (
	"context"
	"errors"
	"os"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The name of a message's copy says whose it is after a restore. A message
// that is moved to another mailbox gets a copy with that mailbox's name, and
// the old one goes only once the new one is on the target (#2918). That holds
// also while the archive is off or writes to another target by now.

// movedSQL picks the messages x whose copy names another mailbox. A copy from
// before the name had the mailbox's id goes back to nobody and stays.
const movedSQL = `x.archived_at IS NOT NULL AND x.archive_target_id IS NOT NULL AND x.archive_name LIKE '%-box%' AND x.archive_name NOT LIKE '%-box' || x.box_id || '-%'`

// Moved says that a message was moved, so its copy is looked after at once.
func (s *Service) Moved() {
	select {
	case s.moved <- struct{}{}:
	default:
	}
}

// MovedKicked says when FollowMoves has something to do.
func (s *Service) MovedKicked() <-chan struct{} { return s.moved }

// FollowMoves renames the copies of messages that were moved and removes the
// old ones. It runs in the housekeeping's job, never beside it.
func (s *Service) FollowMoves(ctx context.Context) error {
	return errors.Join(s.renameMoved(ctx), archive.Remove(ctx, s.o.DB, s.archiveTargets(), s.o.Now()))
}

type movedCopy struct {
	id, target int64
	name       string
}

func (s *Service) renameMoved(ctx context.Context) error {
	rows, err := s.o.DB.Query(ctx, `SELECT x.id, x.archive_target_id, x.archive_name FROM voicemail_messages x WHERE `+movedSQL+` ORDER BY x.archive_target_id, x.id LIMIT ?`, copies.Batch)
	if err != nil {
		return err
	}
	defer rows.Close()
	var list []movedCopy
	for rows.Next() {
		var c movedCopy
		if err := rows.Scan(&c.id, &c.target, &c.name); err != nil {
			return err
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	open := map[int64]target.Target{}
	var failed error
	for _, c := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		t, tried := open[c.target]
		if !tried {
			if t, err = archive.Open(ctx, s.o.DB, s.archiveTargets(), c.target, s.o.Now()); err != nil {
				failed, t = err, nil
			} else {
				defer t.Close()
			}
			open[c.target] = t
		}
		if t == nil {
			continue // its target does not answer; the next run looks again
		}
		if err := s.rename(ctx, t, c); err != nil {
			failed = err
			logging.Logf("voicemail", "WARN: the copy of message %d still has the name of its former mailbox: %v", c.id, err)
		}
	}
	return failed
}

// rename gives one copy its new name. It is made of the file on the server, or
// of the old copy when that is gone.
func (s *Service) rename(ctx context.Context, t target.Target, c movedCopy) error {
	m, err := GetMessage(ctx, s.o.DB, c.id)
	if errors.Is(err, ErrMessageNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	b, err := GetBox(ctx, s.o.DB, m.BoxID)
	if err != nil {
		return err
	}
	local, err := s.mediaPath(m.file)
	if err != nil {
		return err
	}
	if _, err := os.Stat(local); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		data, err := archive.ReadBack(ctx, s.o.DB, s.archiveTargets(), m.ID, m.SizeBytes, func(name string) bool {
			return name == c.name && token(name) == token(m.file)
		})
		if err != nil {
			return err
		}
		f, err := os.CreateTemp("", "neopbx-voicemail-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
		local = f.Name()
	}
	hash, err := copies.HashPart(ctx, local)
	if err != nil {
		return err
	}
	_, err = archive.Replace(ctx, s.o.DB, t, c.target, m.ID, c.name, archiveName(m, b.Number, hash), local, s.o.Now())
	return err
}
