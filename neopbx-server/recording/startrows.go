package recording

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A server that takes calls over asks for each recording whether it goes on.
// Asterisk answers it (spanWord, word), and Preload, which reads once, before
// the first call, which recordings run by the database. Nothing is read in the
// engine's step, so no call waits for the database because of another one
// (#2922). What neither can say is asked beside the step (look): the recording
// goes on meanwhile and ends when the answer says so, its file where the
// database has its end.

// startRow is what the database says of a recording as the server starts.
type startRow struct {
	call, room string
	runs       bool
	limitMS    int64
	// cut says where a room's recording ended for good (CutHalted).
	cut Cut
}

// startRows are the recordings that ran as the server started, and those of
// rooms that were halted in the last day.
type startRows struct {
	byID   map[string]startRow
	byCall map[string][]started
}

// Preload reads what the takeover of calls needs. Without it, or when it fails,
// every recording is asked for beside the step.
func (s *Service) Preload(ctx context.Context) error {
	rows, err := s.runningRows(ctx, "", nil)
	if err != nil {
		return err
	}
	out := &startRows{byID: map[string]startRow{}, byCall: map[string][]started{}}
	for _, m := range rows {
		out.byCall[m.CallID] = append(out.byCall[m.CallID], m)
	}
	if err := s.eachStartRow(ctx, `state = ? OR started_at >= ? AND cut_reason LIKE ?`, []any{StateRecording, store.TimeValue(s.o.Now().Add(-24 * time.Hour)), CutHalted + "%"},
		func(id string, r startRow) { out.byID[id] = r }); err != nil {
		return err
	}
	s.atStart.Store(out)
	return nil
}

// eachStartRow reads the rows that match where.
func (s *Service) eachStartRow(ctx context.Context, where string, args []any, each func(id string, r startRow)) error {
	rows, err := s.o.Store.Query(ctx, `SELECT id, call_id, COALESCE(CAST(conference_room_id AS TEXT), ''), state, limit_ms, cut_reason, cut_from, cut_to
		FROM recordings WHERE `+where, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, state, reason string
		var from, to httpx.Time
		var r startRow
		if err := rows.Scan(&id, &r.call, &r.room, &state, &r.limitMS, &reason, &from, &to); err != nil {
			return err
		}
		r.runs, r.cut = state == StateRecording, cutOfRow(reason, from.Time, to.Time)
		each(id, r)
	}
	return rows.Err()
}

// runningRows reads the recordings of calls whose rows say that they run, those
// that match where.
func (s *Service) runningRows(ctx context.Context, where string, args []any) ([]started, error) {
	rows, err := s.rows(ctx, `r.call_id <> '' AND r.state = ? AND r.reason <> ?`+where+` ORDER BY r.started_at, r.id`, append([]any{StateRecording, ReasonFlowMessage}, args...)...)
	if err != nil {
		return nil, err
	}
	accounts, err := s.o.Store.Query(ctx, `SELECT id, started_by_account_id FROM recordings r WHERE r.started_by_account_id IS NOT NULL AND r.state = ?`+where, append([]any{StateRecording}, args...)...)
	if err != nil {
		return nil, err
	}
	defer accounts.Close()
	by := map[string]int64{}
	for accounts.Next() {
		var id string
		var account int64
		if err := accounts.Scan(&id, &account); err != nil {
			return nil, err
		}
		by[id] = account
	}
	out := make([]started, 0, len(rows))
	for _, r := range rows {
		out = append(out, started{ID: r.ID, CallID: r.CallID, At: r.StartedAt.Time, Tracks: r.Tracks, Reason: r.Reason, RuleID: r.RuleID,
			StartedBy: r.StartedByExtensionID, AccountID: by[r.ID]})
	}
	return out, accounts.Err()
}

// The verdict about a recording of a snapshot.
type verdict int

const (
	spanForeign verdict = iota // not the call's or the room's
	spanRuns
	spanOver  // it was stopped or deleted, and its row says so
	spanEnded // Asterisk has its end; the row may not
	spanAsked // it seems to run; the database has to say
)

// verdictOf says whether a recording of a snapshot goes on, by what Asterisk
// keeps of it (w, nil for nothing) and what Preload read. unsaved says that the
// former server had not written its row when it made the snapshot.
func (s *Service) verdictOf(id, call, room string, unsaved bool, w *spanWord) (verdict, startRow) {
	all := s.atStart.Load()
	row, known := startRow{}, false
	if all != nil {
		row, known = all.byID[id]
	}
	switch {
	case !validSpanID(id), w != nil && (w.Start.CallID != call || w.Start.RoomID != room), known && (row.call != call || row.room != room):
		return spanForeign, row
	case known && !row.runs, all != nil && !known && !unsaved:
		return spanOver, row // a row that was there and does not run
	case w != nil && w.End != nil:
		return spanEnded, row
	case known, s.o.Store == nil:
		return spanRuns, row
	}
	return spanAsked, row
}

// spanNames reports whether a span of a snapshot has only names of its own.
func spanNames(ts *takeoverSpan) bool {
	own := NamePrefix + ts.ID + "-"
	return validSpanID(ts.ID) && !slices.ContainsFunc(ts.Tracks, func(t takeoverTrack) bool {
		return !strings.HasPrefix(t.Name, own) || t.Snoop != "" && !strings.HasPrefix(t.Snoop, own) ||
			slices.ContainsFunc(t.Pieces, func(p takeoverPiece) bool { return !strings.HasPrefix(p.Name, own) })
	})
}

// look is a question about a taken over call or room to the database.
type look struct {
	// span is a recording that goes on until the answer (spanAsked), "" for
	// none; unsaved as in verdictOf.
	span, call, room string
	unsaved          bool
	start            time.Time
	// journal is a recording the call's journal names last, without its end.
	journal string
	// runs asks for the recordings of the call that run.
	runs bool
	// answer gets what was found, outside the engine's loop. It gets an error
	// first when the database does not answer at once.
	answer func(lookedUp)
	late   bool // it got that
}

type lookedUp struct {
	err error
	// runs: the recording goes on. row is its row, zero for none.
	runs bool
	row  startRow
	// never: the recording of look.journal has no row and never had one.
	never   bool
	running []started
}

// checked is the message that the database knows now whether a recording goes on
// that was taken over before it answered.
type checked struct {
	ID   string
	Runs bool
}

// ask has the database answer a question beside the engine's step. All that
// wait are read together.
func (s *Service) ask(l look) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, l)
	s.answerLocked()
}

func (s *Service) answerLocked() {
	if len(s.asked) > 0 && s.answering == nil {
		s.answering = make(chan struct{})
		go s.answerAll()
	}
}

// askAgain asks what the database did not answer before.
func (s *Service) askAgain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, s.unanswered...)
	s.unanswered = nil
	s.answerLocked()
}

func (s *Service) answerAll() {
	for {
		s.mu.Lock()
		all := s.asked
		s.asked = nil
		if len(all) == 0 {
			close(s.answering)
			s.answering = nil
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		type answers struct {
			found []lookedUp
			err   error
		}
		out := make(chan answers, 1)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		go func(all []look) { // a copy: tell writes to it meanwhile
			f, err := s.lookAll(ctx, all)
			out <- answers{f, err}
		}(slices.Clone(all))
		tell := func(err error) {
			for i := range all {
				if !all[i].late {
					all[i].late = true
					all[i].answer(lookedUp{err: err})
				}
			}
		}
		var a answers
		timer := time.NewTimer(rowWriteTimeout)
		select {
		case a = <-out:
		case <-timer.C:
			tell(errRowWriteLate)
			a = <-out
		}
		timer.Stop()
		cancel()
		if a.err != nil {
			s.log.Error("could not look for recordings that ran as the server started; it is tried again", "err", a.err)
			tell(a.err)
			s.mu.Lock()
			s.unanswered = append(s.unanswered, all...)
			s.mu.Unlock()
			continue
		}
		for i, l := range all {
			if l.span != "" {
				s.enqueue(checked{l.span, a.found[i].runs})
			}
			l.answer(a.found[i])
		}
	}
}

// answered waits until nothing is asked any more, or ctx ends.
func (s *Service) answered(ctx context.Context) {
	for {
		s.mu.Lock()
		w := s.answering
		s.mu.Unlock()
		if w == nil {
			return
		}
		select {
		case <-w:
		case <-ctx.Done():
			return
		}
	}
}

// lookAll answers questions with a few statements, however many there are.
func (s *Service) lookAll(ctx context.Context, all []look) ([]lookedUp, error) {
	var ids, calls []string
	for _, l := range all {
		for _, id := range []string{l.span, l.journal} {
			if id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if l.runs {
			calls = append(calls, l.call)
		}
	}
	rows, deleted, cuts := map[string]startRow{}, map[string]bool{}, map[string]time.Time{}
	open := map[string]bool{}
	for some := range slices.Chunk(ids, 500) {
		list, args := store.In(some)
		if err := s.eachStartRow(ctx, `id IN `+list, args, func(id string, r startRow) { rows[id] = r }); err != nil {
			return nil, err
		}
		if err := s.each(ctx, `SELECT target_id FROM audit_log WHERE action = 'recording.deleted' AND target_type = 'recording' AND target_id IN `+list, args,
			func(scan func(...any) error) error {
				var id string
				err := scan(&id)
				deleted[id] = true
				return err
			}); err != nil {
			return nil, err
		}
		// One the journal says was stopped ends there (adoptOrphans)
		if err := s.each(ctx, `SELECT recording_id, ended_at, result FROM call_segments WHERE kind = 'recording' AND recording_id IN `+list, args,
			func(scan func(...any) error) error {
				var id, result string
				var at httpx.Time
				err := scan(&id, &at, &result)
				if at.IsZero() || result == string(engine.OutcomeInterrupted) {
					open[id] = true
				}
				cuts[id] = at.Time
				return err
			}); err != nil {
			return nil, err
		}
	}
	running := map[string][]started{}
	for some := range slices.Chunk(calls, 500) {
		list, args := store.In(some)
		more, err := s.runningRows(ctx, ` AND r.call_id IN `+list, args)
		if err != nil {
			return nil, err
		}
		for _, m := range more {
			running[m.CallID] = append(running[m.CallID], m)
		}
	}
	out := make([]lookedUp, len(all))
	for i, l := range all {
		f := &out[i]
		if row, ok := rows[l.span]; ok {
			f.row, f.runs = row, row.runs && row.call == l.call && row.room == l.room
		} else if l.span != "" {
			_, ended := cuts[l.span]
			f.runs = l.unsaved && !deleted[l.span] && (!ended || open[l.span])
		}
		if l.journal != "" {
			_, there := rows[l.journal]
			f.never = !there && !deleted[l.journal]
		}
		f.running = running[l.call]
	}
	return out, nil
}

func (s *Service) each(ctx context.Context, query string, args []any, row func(scan func(...any) error) error) error {
	rows, err := s.o.Store.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := row(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}
