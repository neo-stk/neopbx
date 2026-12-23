package recording

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Where the file of a room's recording is clean, should nobody end it, is with
// Asterisk (roomRecorder.keepLimit), and a moment later in the row. When the
// server and Asterisk stop together, as in a power cut, only the row is left,
// and it may be old: the database may have taken nothing for a while. So while a
// room is recorded the queue writes every few seconds that the database has all
// it was given. The file is kept up to the last of these moments (#2896).

// roomsSeenKey holds the last such moment in server_config. A server of an
// earlier version wrote none.
const roomsSeenKey = "recording.rooms_seen"

const roomsSeenEvery = 4 * time.Second

// seeRooms writes that the rows of the rooms' recordings say all there was to
// say at a moment.
//
// Not before the recordings a former server left are handled: they go by the
// moment that one wrote (sureUntil).
func (s *Service) seeRooms(ctx context.Context, at time.Time) {
	if !s.recovered || at.Sub(s.roomsSeenAt) < roomsSeenEvery {
		return
	}
	runs := false
	for _, p := range s.pend {
		if p.start == nil || p.start.RoomID == "" || p.end != nil {
			continue
		}
		if p.noRow || p.noLimit {
			return
		}
		runs = true
	}
	if !runs {
		return
	}
	if err := store.PutConfig(ctx, s.o.Store, roomsSeenKey, at.UTC().Format(time.RFC3339Nano), at); err != nil {
		s.log.Warn("could not save up to when the rooms' recordings are known", "err", err)
		return
	}
	s.roomsSeenAt = at
}

// firstSeen makes the key with the first recording of a room.
func firstSeen(ctx context.Context, tx *store.Tx, at time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT (key) DO NOTHING`,
		roomsSeenKey, at.UTC().Format(time.RFC3339Nano), store.TimeValue(at))
	return err
}

// sureUntil is the length up to which a room's recording that began at start is
// surely clean, by the database alone; 0 when an earlier version wrote its row. An
// event may still have been on its way at the moment kept, so it counts less.
func (s *Service) sureUntil(ctx context.Context, start time.Time) (int64, error) {
	v, ok, err := s.o.Store.GetConfig(ctx, roomsSeenKey)
	if err != nil || !ok {
		return 0, err
	}
	at, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return 1, nil
	}
	return max(1, at.Add(-holdCheck).Sub(start).Milliseconds()), nil
}

// lasts reports whether a finished file is as long as its limit, so something
// was cut.
func (s *Service) lasts(ctx context.Context, id string, limitMS int64) bool {
	var ms int64
	err := s.o.Store.QueryRow(ctx, `SELECT duration_ms FROM recordings WHERE id = ?`, id).Scan(&ms)
	return err != nil || ms >= limitMS
}
