package backup

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// A folder target or an SFTP server may be the empty mount point of a drive
// that is away. A backup written there is no copy: it hides below the drive
// when that comes back (#2823). So the server remembers which backups it
// copied to each target and looks for the marker or for them first
// (copies.Place), as the archives do for their copies.

// lookEvery is how often a target that is away is looked at again.
const lookEvery = time.Hour

// held are the backups this server copied to a target and has not removed
// there since.
type held struct {
	// Place is where the target pointed then (target.Settings.Place).
	Place string   `json:"place"`
	Names []string `json:"names"`
}

func heldKey(id int64) string {
	return "backup_target." + strconv.FormatInt(id, 10) + "." + copies.Backups + ".held"
}

func (s *Service) held(ctx context.Context, id int64) (h held, known bool, err error) {
	raw, known, err := s.env.Store.GetConfig(ctx, heldKey(id))
	if err != nil || !known {
		return h, false, err
	}
	return h, true, json.Unmarshal([]byte(raw), &h)
}

// noteHeld keeps that the target holds name now, and of the backups copied
// before those that are not in gone.
func (s *Service) noteHeld(ctx context.Context, t TargetRow, name string, gone []string) error {
	h, _, err := s.held(ctx, t.ID)
	if err != nil {
		return err
	}
	if at := t.Settings.Place(); h.Place != at {
		h = held{Place: at}
	}
	h.Names = slices.DeleteFunc(append(h.Names, name), func(n string) bool { return slices.Contains(gone, n) })
	h.Names = h.Names[max(0, len(h.Names)-copies.HereSample):]
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return s.env.Store.SetConfig(ctx, heldKey(t.ID), string(raw))
}

// openForCopy opens a target to copy a backup to it. A folder or an SFTP
// server that does not hold the backups the server copied there is
// copies.ErrAway, and a folder on the server's own disk that never took one and
// nobody confirmed ErrOwnDisk. A storage has no drive that goes away, and rules for old
// objects may empty it.
//
// A target that was pointed at another place since takes the next backup
// there: each is whole, and no record says that an earlier one is there.
func (s *Service) openForCopy(ctx context.Context, t TargetRow) (target.Target, error) {
	if t.Settings.Kind == target.KindS3 {
		return target.Open(ctx, t.Settings, s.targetOptions)
	}
	p := copies.Place{TargetID: t.ID, DataDir: s.env.Config.DataDir, Expected: func() ([]string, error) {
		h, known, err := s.held(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		if known {
			if h.Place != t.Settings.Place() {
				return nil, nil
			}
			return h.Names, nil
		}
		if t.LastUploadAt.IsZero() || t.UpdatedAt.After(t.LastUploadAt) {
			return nil, nil
		}
		// From before the server kept them: the target took a backup, so
		// one that has none at all is not the place
		list, err := s.listOn(ctx, t.Settings)
		if err != nil || len(list) > 0 {
			return nil, err
		}
		return []string{FileName("neopbx-" + t.LastUploadAt.UTC().Format("20060102-150405") + "-" + KindScheduled + "-000000")}, nil
	}}
	tg, err := p.Open(ctx, s.env.Store, t.Settings, s.targetOptions, s.clock.Now())
	if err != nil {
		return nil, err
	}
	if err := s.noteLine(ctx, t, tg); err != nil {
		tg.Close()
		return nil, err
	}
	asks, err := s.lookAtDisk(ctx, t)
	if err == nil && asks {
		if took, tookErr := s.tookBackups(ctx, t); tookErr != nil || !took {
			err = errors.Join(tookErr, ownDiskError(t))
		}
	}
	if err != nil {
		tg.Close()
		return nil, err
	}
	return tg, nil
}

// away names the targets whose backups were not there when they were last
// opened.
func (s *Service) away(ctx context.Context) ([]int64, error) {
	places, err := copies.AwayPlaces(ctx, s.env.Store)
	var ids []int64
	for _, p := range places {
		if p.Feature == copies.Backups {
			ids = append(ids, p.TargetID)
		}
	}
	return ids, err
}

// roomWhileAway is ErrNoSpace when a target of the schedule is away, so that
// no old backup goes, and one more would fill the disk, which the database
// may be on too. The ones that are there stay.
func (s *Service) roomWhileAway(ctx context.Context, targetIDs []int64) error {
	away := func() (bool, error) {
		ids, err := s.away(ctx)
		return slices.ContainsFunc(ids, func(id int64) bool { return slices.Contains(targetIDs, id) }), err
	}
	if is, err := away(); err != nil || !is || s.full == nil {
		return err
	}
	list, err := List(s.env.Config.BackupDir)
	if err != nil {
		return err
	}
	var size int64 // of the newest one, which comes first
	if i := slices.IndexFunc(list, func(b Info) bool { return b.Manifest.Kind == KindScheduled }); i >= 0 {
		size = list[i].SizeBytes
	}
	// Its contents lie next to it until it is complete
	if !s.full(ctx, 2*size) {
		return nil
	}
	// The drive may be back since the last look
	s.lookAgain(ctx)
	if is, err := away(); err != nil || !is {
		return err
	}
	return ErrNoSpace
}

// watched are the targets that are away, and those on the server's own disk that
// nobody confirmed.
func (s *Service) watched(ctx context.Context) ([]int64, error) {
	ids, err := s.away(ctx)
	if err != nil {
		return nil, err
	}
	more, err := s.unconfirmed(ctx)
	for _, id := range more {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, err
}

// watchAway looks once an hour at the targets that are away or wait for their
// drive, so Admin home names them no longer than that once it is there; the
// schedule may come only once a week.
func (s *Service) watchAway(ctx context.Context) {
	ids, err := s.watched(ctx)
	if err != nil {
		log.Printf("WARN: backup: read the targets that are away: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(ids) == 0 || s.lookTimer != nil || s.ctx.Err() != nil {
		return
	}
	s.lookTimer = clock.AfterFuncAt(s.clock, s.clock.Now().Add(lookEvery), func() {
		s.mu.Lock()
		s.lookTimer = nil
		s.mu.Unlock()
		s.lookAgain(s.ctx)
		s.watchAway(s.ctx)
	})
}

func (s *Service) lookAgain(ctx context.Context) {
	ids, err := s.watched(ctx)
	if err != nil {
		return // watchAway logs it
	}
	for _, id := range ids {
		t, err := s.Target(ctx, id)
		if err != nil {
			continue
		}
		tg, err := s.openForCopy(ctx, t)
		if err == nil {
			tg.Close()
		} else if !errors.Is(err, copies.ErrAway) && !errors.Is(err, ErrOwnDisk) && ctx.Err() == nil {
			log.Printf("WARN: backup: look for the drive of the target %s: %v", t.Name, err)
		}
	}
}
