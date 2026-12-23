package transcripts

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// scoreGrace is how long after a step of the way to a score the next one
// may still be on its way without a trace in the database: from the end of
// the call to its transcript in the queue, and from the transcript to the
// score in the queue.
const scoreGrace = 30 * time.Second

// CallScore is the mood score of a call for a webhook or a lookup provider
// (#2844): of its longest scored recording in a department covers accepts,
// with that department, 0 for none. waiting says that a recording of the
// call may still get one. An emergency call, a call to a help line and one
// on which someone objected have none (allowed), and neither has a message
// a caller left in a call flow.
func (s *Service) CallScore(ctx context.Context, callID string, covers func(department int64) bool) (score int, department int64, waiting bool, err error) {
	if callID == "" {
		return 0, 0, false, nil
	}
	rows, err := s.o.Store.Query(ctx, `SELECT r.id, r.ended_at, r.transcript_state, p.sentiment_state, p.sentiment_score, p.transcribed_at
		FROM recordings r LEFT JOIN speech_results p ON p.recording_id = r.id
		WHERE r.call_id = ? AND r.reason <> ? AND r.state <> ? ORDER BY r.duration_ms DESC, r.id`,
		callID, recording.ReasonFlowMessage, recording.StateFailed)
	if err != nil {
		return 0, 0, false, err
	}
	type part struct {
		id, transcript string
		ended, made    httpx.Time
		state          sql.NullString
		score          sql.NullInt64
	}
	var parts []part
	for rows.Next() {
		var p part
		if err := rows.Scan(&p.id, &p.ended, &p.transcript, &p.state, &p.score, &p.made); err != nil {
			rows.Close()
			return 0, 0, false, err
		}
		parts = append(parts, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, false, err
	}
	now := s.o.Now()
	for _, p := range parts {
		row, err := recording.Get(ctx, s.o.Store, p.id)
		if errors.Is(err, recording.ErrRecordingNotFound) {
			continue
		}
		if err != nil {
			return 0, 0, false, err
		}
		dept, _ := strconv.ParseInt(row.DepartmentID, 10, 64)
		if !covers(dept) {
			continue
		}
		_, err = s.allowed(ctx, s.o.Store, row)
		if refuses(err) {
			continue
		}
		if err != nil && !errors.Is(err, errCallGoesOn) {
			return 0, 0, false, err
		}
		if err == nil && p.state.String == SummaryDone && p.score.Valid {
			if score == 0 {
				score, department = int(p.score.Int64), dept
			}
			continue
		}
		if !s.Settings().ScoresDepartment(row.DepartmentID) {
			continue
		}
		switch {
		case err != nil, row.State != recording.StateReady, p.transcript == recording.TranscriptPending, p.state.String == SummaryPending:
			waiting = true
		case p.transcript == recording.TranscriptDone && p.state.String == SummaryNone:
			waiting = waiting || now.Sub(p.made.Time) < scoreGrace
		case p.transcript == recording.TranscriptNone:
			waiting = waiting || now.Sub(p.ended.Time) < scoreGrace
		}
	}
	return score, department, waiting, nil
}
