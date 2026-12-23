package transcripts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// Errors of a recording that gets no transcript, whoever asks.
var (
	// ErrProtectedCall says the call was an emergency call or a call to a
	// help line.
	ErrProtectedCall = errors.New("transcripts: emergency calls and calls to help lines get no transcript")
	// ErrSwitchedOff says a queue or an extension of the call has
	// recording transcripts off.
	ErrSwitchedOff = errors.New("transcripts: a queue or an extension of the call has transcripts off")
)

// allowed says whether a recording gets a transcript by itself (auto), or
// why it gets none, also not on request (err). An emergency call and a
// call to a help line never do. Then one "off" of a queue the call went
// through or of an extension that talked in it wins over every "on", one
// "on" wins over the server's setting, and that decides the rest.
func (s *Service) allowed(ctx context.Context, q store.Querier, row recording.Row) (auto bool, err error) {
	if row.Emergency || row.Direction == recording.DirectionEmergency {
		return false, ErrProtectedCall
	}
	var never int
	var rawQueues string
	if err := q.QueryRow(ctx, `SELECT no_transcript, queue_ids FROM recordings WHERE id = ?`, row.ID).Scan(&never, &rawQueues); err != nil {
		return false, err
	}
	var emergency, helpLine int
	err = q.QueryRow(ctx, `SELECT emergency, help_line FROM calls WHERE id = ?`, row.CallID).Scan(&emergency, &helpLine)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if never == 1 || emergency == 1 || helpLine == 1 {
		return false, ErrProtectedCall
	}
	var queues []string
	if err := json.Unmarshal([]byte(rawQueues), &queues); err != nil {
		return false, err
	}
	// A recording from before the row kept its queues has them only in the
	// journal.
	rows, err := q.Query(ctx, `SELECT DISTINCT s.target_id FROM call_segments s JOIN recordings r ON r.call_id = s.call_id
		WHERE r.id = ? AND s.target_kind = ? AND s.started_at <= r.started_at`, row.ID, string(recording.QueueKind))
	if err != nil {
		return false, err
	}
	queues, err = texts(rows, queues)
	if err != nil {
		return false, err
	}
	var choices []string
	for _, from := range []struct {
		table string
		ids   []string
	}{{"queues", queues}, {"extensions", row.ExtensionIDs}} {
		var marks []string
		var args []any
		for _, id := range from.ids {
			if n, err := strconv.ParseInt(id, 10, 64); err == nil {
				marks, args = append(marks, "?"), append(args, n)
			}
		}
		if len(args) == 0 {
			continue
		}
		rows, err := q.Query(ctx, `SELECT recording_transcripts FROM `+from.table+` WHERE id IN (`+strings.Join(marks, ", ")+`)`, args...)
		if err != nil {
			return false, err
		}
		if choices, err = texts(rows, choices); err != nil {
			return false, err
		}
	}
	switch {
	case slices.Contains(choices, calling.TranscriptsOff):
		return false, ErrSwitchedOff
	case slices.Contains(choices, calling.TranscriptsOn):
		return true, nil
	}
	return s.Settings().TranscribeRecordings, nil
}

// texts appends the one text column of rows to out and closes them.
func texts(rows *sql.Rows, out []string) ([]string, error) {
	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return out, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Overrides reports whether any queue or extension has a setting of its
// own, for the settings page.
func (s *Service) Overrides(ctx context.Context) (bool, error) {
	var n int
	err := s.o.Store.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM queues WHERE recording_transcripts <> ?) +
		(SELECT COUNT(*) FROM extensions WHERE recording_transcripts <> ?)`, calling.TranscriptsServer, calling.TranscriptsServer).Scan(&n)
	return n > 0, err
}
