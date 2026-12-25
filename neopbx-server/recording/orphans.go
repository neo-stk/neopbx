package recording

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The entry of a recording that starts while the database does not answer
// waits in the server's memory (#2803). A server that stops writes what
// waits; when it cannot, the next one finds the audio in Asterisk's
// recording folder and makes an entry for it from the call's journal
// (#2836). So no audio stays that nobody can see or delete.

// saveOnStop bounds how long a server that stops waits for the entries.
const saveOnStop = 5 * time.Second

// saveWaiting writes the entries and ends that still wait in memory.
func (s *Service) saveWaiting() {
	ctx, cancel := context.WithTimeout(context.Background(), saveOnStop)
	done := make(chan struct{})
	go func() {
		defer cancel()
		defer close(done)
		s.writeWaiting(ctx)
	}()
	// A commit waits for the disk whatever the context says
	select {
	case <-done:
	case <-time.After(saveOnStop + time.Second):
		s.log.Error("the database does not answer; entries of recordings are not written, and the next start looks for their audio")
	}
}

func (s *Service) writeWaiting(ctx context.Context) {
	s.written(ctx)
	s.mu.Lock()
	q := append(s.queue, s.unwritten...)
	s.queue, s.unwritten = nil, nil
	s.mu.Unlock()
	failed := func(id string, err error) {
		s.log.Error("an entry of a recording is not written; the next start looks for its audio", "recording", id, "err", err)
	}
	for _, m := range q {
		switch m := m.(type) {
		case started:
			p := s.pendingFor(m.ID)
			p.start, p.noRow = &m, !m.saved
		case ended:
			p := s.pendingFor(m.ID)
			p.end = &m
			if m.saved || p.noRow {
				continue
			}
			if _, err := writeEnd(ctx, s.o.Store, m); err != nil {
				failed(m.ID, err)
			}
		case adopted:
			if m.asked {
				continue // the next server asks
			}
			if _, err := s.ensureRow(ctx, m.started); err != nil {
				failed(m.ID, err)
			}
		case keepMessage:
			// The next start makes its file (recover)
			start, end := m.m.span()
			p := s.pendingFor(m.m.ID)
			p.start, p.end, p.noRow = &start, &end, true
		case roomLimit, note, LostMessage:
			s.handle(ctx, m)
		}
	}
	for id, p := range s.pend {
		if !p.noRow || p.start == nil || p.end != nil && p.end.Empty {
			continue
		}
		var err error
		if p.end != nil {
			err = s.lateRow(ctx, p)
		} else {
			err = s.insertRow(ctx, *p.start)
		}
		if err != nil {
			failed(id, err)
		}
	}
	s.tellLost(ctx)
}

// ensureRow writes the row of a span a former server started, if it has
// none. finished says that its file was made already.
func (s *Service) ensureRow(ctx context.Context, m started) (finished bool, err error) {
	var state string
	err = s.o.Store.QueryRow(ctx, `SELECT state FROM recordings WHERE id = ?`, m.ID).Scan(&state)
	if !noRows(err) {
		return err == nil && state != StateRecording && state != StateProcessing, err
	}
	if gone, err := s.wasDeleted(ctx, m.ID); gone || err != nil {
		return false, err
	}
	s.log.Warn("made the missing entry of a recording that goes on", "recording", m.ID, "call", m.CallID)
	return false, s.insertRow(ctx, m)
}

// storedRecordings is a port that lists the finished recordings Asterisk
// has (the ARI client, the fake).
type storedRecordings interface {
	StoredRecordings(ctx context.Context) ([]string, error)
}

// adoptOrphans makes an entry for each recording in Asterisk's folder that
// has none, that this server does not wait for and that nothing writes any
// more. recover then makes its file. It reports false while some are not
// looked at: Asterisk or the database does not answer, or one is still
// written.
func (s *Service) adoptOrphans(ctx context.Context) bool {
	port, ok := s.recordings().(storedRecordings)
	if !ok {
		return true
	}
	names, err := port.StoredRecordings(ctx)
	if err != nil {
		return false
	}
	spans := map[string][]string{}
	for _, name := range names {
		if id := spanOf(name); id != "" && validSpanID(id) {
			spans[id] = append(spans[id], name)
		}
	}
	done := true
	for id, tracks := range spans {
		if _, waiting := s.pend[id]; waiting {
			continue
		}
		var state string
		err := s.o.Store.QueryRow(ctx, `SELECT state FROM recordings WHERE id = ?`, id).Scan(&state)
		if err == nil {
			if _, seen := s.over[id]; !seen && state != StateRecording && state != StateProcessing {
				// The former server stopped before it removed what it kept
				s.dropSpan(ctx, id)
				s.over[id] = s.o.Now()
			}
			continue
		}
		if !noRows(err) || s.anyLive(ctx, tracks) {
			done = false
			continue
		}
		if gone, err := s.wasDeleted(ctx, id); err != nil {
			done = false
			continue
		} else if gone {
			s.log.Warn("removed the audio of a recording that was deleted before", "recording", id)
			s.dropTracks(ctx, s.recordings(), tracks)
			s.dropSpan(ctx, id)
			continue
		}
		if never, err := s.neverRan(ctx, id); err != nil {
			done = false
			continue
		} else if never {
			s.log.Warn("removed the audio of a recording that never ran", "recording", id)
			done = s.dropEmpty(ctx, id, tracks) && done
			continue
		}
		slices.Sort(tracks)
		w, err := s.leftSpan(ctx, id)
		if err != nil {
			done = false
			continue
		}
		if w != nil && w.End != nil && w.End.Empty {
			done = s.dropEmpty(ctx, id, tracks) && done
			continue
		}
		m, known := started{}, w != nil
		if known {
			// recover ends it where the word says
			m = w.Start
			m.Tracks = tracks
		} else {
			m, known, err = s.orphan(ctx, id, tracks)
		}
		var limit int64
		if err == nil && known && (w == nil || w.End == nil) {
			limit, err = s.cutOf(ctx, id, m.At)
		}
		if w == nil && (m.RoomID != "" || slices.Contains(tracks, NamePrefix+id+roomTrack)) {
			// Nobody can say whether someone missed the notice, or when
			limit = 1
		}
		if err == nil {
			err = s.o.Store.InTx(ctx, func(tx *store.Tx) error {
				if err := insert(ctx, tx, m, s.keepUntil(m), s.o.Now()); err != nil || limit == 0 {
					return err
				}
				if w != nil {
					// The journal knows of an end the word does not
					if m.LimitMS > 0 {
						limit = min(limit, m.LimitMS)
					}
					_, err := writeEnd(ctx, tx, ended{ID: id, At: m.At.Add(time.Duration(limit) * time.Millisecond), LimitMS: limit, NoTranscript: m.NoTranscript})
					return err
				}
				return writeLimit(ctx, tx, roomLimit{ID: id, LimitMS: limit})
			})
		}
		if err != nil {
			s.log.Error("could not make an entry for a recording that has none", "recording", id, "err", err)
			done = false
			continue
		}
		if known {
			s.log.Warn("made the missing entry of a recording from its call", "recording", id, "call", m.CallID, "room", m.RoomID)
		} else {
			s.log.Warn("found a recording without an entry and without its call; it is listed without who talked", "recording", id)
		}
	}
	return done
}

// wasDeleted reports whether somebody deleted the recording: its audio may
// have stayed with Asterisk when its file could not be made.
func (s *Service) wasDeleted(ctx context.Context, id string) (bool, error) {
	var one int
	err := s.o.Store.QueryRow(ctx, `SELECT 1 FROM audit_log WHERE action = 'recording.deleted' AND target_type = 'recording' AND target_id = ? LIMIT 1`, id).Scan(&one)
	if noRows(err) {
		return false, nil
	}
	return err == nil, err
}

// neverRan reports whether the journal says that a recording ended as it was
// asked for: Asterisk refused it, or did not confirm that it began, and the
// people on the call were told that nothing is recorded.
func (s *Service) neverRan(ctx context.Context, id string) (bool, error) {
	var one int
	err := s.o.Store.QueryRow(ctx, `SELECT 1 FROM call_segments WHERE recording_id = ? AND kind = 'recording' AND result = 'failed' AND ended_at = started_at LIMIT 1`, id).Scan(&one)
	if noRows(err) {
		return false, nil
	}
	return err == nil, err
}

// neverWritten reports whether a recording without an entry never had one: the
// queue may have written it later, and somebody deleted it since.
func (s *Service) neverWritten(ctx context.Context, id string) bool {
	gone, err := s.wasDeleted(ctx, id)
	return err == nil && !gone
}

// cutOf is the length after which a recording that began at start was to
// stop, from the segments that name it, as endSpan cuts it; 0 when one of
// them was still open, also when only the start of the server closed it.
// Asterisk may have written on after that.
func (s *Service) cutOf(ctx context.Context, id string, start time.Time) (int64, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT ended_at, result FROM call_segments WHERE recording_id = ? AND kind = 'recording'`, id)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var limit int64
	for rows.Next() {
		var at httpx.Time
		var result string
		if err := rows.Scan(&at, &result); err != nil {
			return 0, err
		}
		if at.IsZero() || result == string(engine.OutcomeInterrupted) {
			return 0, nil
		}
		end := at.Time
		if result == ResultFax {
			end = end.Add(faxCutSlack)
		}
		limit = max(limit, end.Sub(start).Milliseconds(), 1)
	}
	return limit, rows.Err()
}

// orphan is what is known of a recording that has no entry: its call, or
// its conference room, from the journal, which names the recording in a
// segment. known is false when no call names it; it then counts from now.
func (s *Service) orphan(ctx context.Context, id string, tracks []string) (m started, known bool, err error) {
	m = started{ID: id, At: s.o.Now(), Reason: ReasonRecovered, Tracks: tracks, Stereo: !slices.Contains(tracks, NamePrefix+id+"-m") && !slices.Contains(tracks, NamePrefix+id+roomTrack)}
	var dept int64
	var at httpx.Time
	var target, targetID string
	var helpLine int
	err = s.o.Store.QueryRow(ctx, `SELECT c.id, c.department_id, c.direction, c.emergency, c.help_line, c.from_number, c.from_name, c.from_extension_id,
		c.to_number, c.to_name, c.to_extension_id, c.trunk_id, s.extension_id, s.started_at,
		COALESCE((SELECT r.target_kind FROM call_segments r WHERE r.call_id = c.id AND r.target_kind = ? AND r.started_at <= s.started_at
			ORDER BY r.position DESC LIMIT 1), ''),
		COALESCE((SELECT r.target_id FROM call_segments r WHERE r.call_id = c.id AND r.target_kind = ? AND r.started_at <= s.started_at
			ORDER BY r.position DESC LIMIT 1), '')
		FROM call_segments s JOIN calls c ON c.id = s.call_id
		WHERE s.recording_id = ? AND s.kind = 'recording' ORDER BY s.started_at, c.id LIMIT 1`,
		string(engine.DestinationConferenceRoom), string(engine.DestinationConferenceRoom), id).
		Scan(&m.CallID, &dept, &m.Direction, &m.Emergency, &helpLine, &m.From.Number, &m.From.Name, &m.From.ExtensionID,
			&m.To.Number, &m.To.Name, &m.To.ExtensionID, &m.TrunkID, &m.StartedBy, &at, &target, &targetID)
	if noRows(err) {
		return m, false, nil
	}
	if err != nil {
		return m, false, err
	}
	if dept != 0 {
		m.DepartmentID = strconv.FormatInt(dept, 10)
	}
	if !at.IsZero() {
		m.At = at.Time
	}
	m.NoTranscript = m.Emergency || m.Direction == DirectionEmergency || helpLine == 1
	if !m.NoTranscript {
		if m.NoTranscript, err = s.maybeCallBack(ctx, m.CallID); err != nil {
			return m, false, err
		}
	}
	if target != "" {
		// A room's recording has no call and no parties of its own
		m.CallID, m.RoomID, m.Direction, m.Emergency = "", targetID, DirectionInternal, false
		m.From, m.To, m.TrunkID = CallParty{}, CallParty{}, ""
		err := s.o.Store.QueryRow(ctx, `SELECT number, name, department_id FROM conference_rooms WHERE id = ?`, targetID).
			Scan(&m.From.Number, &m.From.Name, &dept)
		if err == nil {
			m.DepartmentID = strconv.FormatInt(dept, 10)
		} else if !noRows(err) {
			return m, false, err
		}
		return m, true, nil
	}
	// Who talked in it: the devices on the call when it began or after
	rows, err := s.o.Store.Query(ctx, `SELECT DISTINCT extension_id FROM call_legs WHERE call_id = ? AND extension_id <> ''
		AND (role = 'caller' OR answered_at IS NOT NULL) AND (ended_at IS NULL OR ended_at >= ?)`, m.CallID, store.TimeValue(m.At))
	if err != nil {
		return m, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var ext string
		if err := rows.Scan(&ext); err != nil {
			return m, false, err
		}
		m.Extensions = append(m.Extensions, ext)
	}
	return m, true, rows.Err()
}

// maybeCallBack reports whether a call of the journal may have been the
// emergency service calling back (engine.Call.MayBeCallBack). Which
// departments an emergency call reached is known only while the engine
// remembers it, so here one of any department counts.
func (s *Service) maybeCallBack(ctx context.Context, callID string) (bool, error) {
	var direction string
	var from, until httpx.Time
	err := s.o.Store.QueryRow(ctx, `SELECT direction, started_at, ended_at FROM calls WHERE id = ?`, callID).Scan(&direction, &from, &until)
	if err != nil || direction != DirectionInbound {
		return false, err
	}
	if until.IsZero() {
		until = httpx.TimeOf(s.o.Now())
	}
	var n int
	err = s.o.Store.QueryRow(ctx, `SELECT COUNT(*) FROM calls WHERE started_at >= ? AND started_at <= ? AND (emergency = 1 OR emergency_ms > 0)
		AND (ended_at IS NULL OR ended_at >= ?)`, store.TimeValue(from.Add(-24*time.Hour)), store.TimeValue(until.Time),
		store.TimeValue(from.Add(-engine.EmergencyCallBackWindow))).Scan(&n)
	return n > 0, err
}

// WithoutCall counts the recordings that were found without their call and
// are still there.
func WithoutCall(ctx context.Context, q store.Querier) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM recordings WHERE reason = ? AND call_id = '' AND conference_room_id IS NULL AND department_id IS NULL`,
		ReasonRecovered).Scan(&n)
	return n, err
}

func noRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

func validSpanID(id string) bool {
	return len(id) == 16 && strings.Trim(id, "0123456789abcdef") == ""
}
