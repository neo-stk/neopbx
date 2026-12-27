package transcripts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// Errors of a recording that gets no transcript, whoever asks.
var (
	// ErrProtectedCall says the call was an emergency call or a call to a
	// help line.
	ErrProtectedCall = errors.New("transcripts: emergency calls and calls to help lines get no transcript")
	// ErrSwitchedOff says a queue or an extension of the call has
	// recording transcripts off.
	ErrSwitchedOff = errors.New("transcripts: a queue or an extension of the call has transcripts off")
	// ErrBoxOff says the mailbox of the message has transcripts off.
	ErrBoxOff = errors.New("transcripts: the mailbox has transcripts off")
	// ErrObjected says someone on the call objected to being recorded: the
	// parts recorded before that get no transcript either.
	ErrObjected = errors.New("transcripts: someone on the call objected to being recorded")
	// ErrCallUnknown says the recording was found again without its call:
	// nobody can say whether it may have a transcript.
	ErrCallUnknown = errors.New("transcripts: the call of the recording is not known")
	// errCallGoesOn says it is not known yet: the call is not over.
	errCallGoesOn = errors.New("transcripts: the call still goes on")
)

// allowed says whether a recording gets a transcript by itself (auto), or
// why it gets none, also not on request (err). An emergency call, a call to
// a help line and a call on which someone objected to being recorded never
// do, and neither does a recording that was found again without its call
// (recording.ReasonRecovered). Then one "off" of a queue or an extension of the call, also one from
// before or after the recording, wins over every "on"; one "on" of a queue
// the call had gone through or of an extension that talks in the recording
// wins over the server's setting, and that decides the rest. While the call
// goes on it is errCallGoesOn, with auto as it stands now: a queue or an
// extension that is off may still join it.
func (s *Service) allowed(ctx context.Context, q store.Querier, row recording.Row) (auto bool, err error) {
	if row.Emergency || row.Direction == recording.DirectionEmergency {
		return false, ErrProtectedCall
	}
	if row.Reason == recording.ReasonRecovered && row.CallID == "" && row.ConferenceRoomID == "" {
		return false, ErrCallUnknown
	}
	var never int
	var rawQueues string
	if err := q.QueryRow(ctx, `SELECT no_transcript, queue_ids FROM recordings WHERE id = ?`, row.ID).Scan(&never, &rawQueues); err != nil {
		return false, err
	}
	if never == 1 {
		return false, ErrProtectedCall
	}
	call, err := touched(ctx, q, row)
	switch {
	case err != nil:
		return false, err
	case call.protected:
		return false, ErrProtectedCall
	case call.objected:
		return false, ErrObjected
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
	if queues, err = texts(rows, queues); err != nil {
		return false, err
	}
	own, err := choices(ctx, q, queues, row.ExtensionIDs)
	if err != nil {
		return false, err
	}
	whole, err := choices(ctx, q, call.queues, call.extensions)
	if err != nil {
		return false, err
	}
	if slices.Contains(own, calling.TranscriptsOff) || slices.Contains(whole, calling.TranscriptsOff) {
		return false, ErrSwitchedOff
	}
	auto = slices.Contains(own, calling.TranscriptsOn) || s.Settings().TranscribeRecordings
	if call.goesOn {
		return auto, errCallGoesOn
	}
	return auto, nil
}

// touchedBy is what the journal says about the call of a recording.
type touchedBy struct {
	queues, extensions          []string
	protected, objected, goesOn bool
}

// touched reads the call of a recording, for a conference the calls that
// were in it, and the calls whose party a transfer brought into it. Its
// extensions are the ones that were called or talked: a colleague whose
// phone only rang along in a group or a queue is not one.
func touched(ctx context.Context, q store.Querier, row recording.Row) (touchedBy, error) {
	var out touchedBy
	calls := []string{row.CallID}
	if row.CallID == "" {
		rows, err := q.Query(ctx, `SELECT DISTINCT s.call_id FROM call_segments s JOIN recordings r ON r.id = s.recording_id
			WHERE r.id = ? AND s.target_kind = '' AND s.started_at >= r.started_at AND (r.ended_at IS NULL OR s.started_at <= r.ended_at)`, row.ID)
		if err != nil {
			return out, err
		}
		if calls, err = texts(rows, nil); err != nil {
			return out, err
		}
	}
	for i := 0; i < len(calls); i++ {
		var emergency, helpLine int
		var started, ended httpx.Time
		var from, to, answered string
		err := q.QueryRow(ctx, `SELECT emergency, help_line, started_at, ended_at, from_extension_id, to_extension_id, answered_extension_id
			FROM calls WHERE id = ?`, calls[i]).Scan(&emergency, &helpLine, &started, &ended, &from, &to, &answered)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return out, err
		}
		out.protected = out.protected || emergency == 1 || helpLine == 1
		out.goesOn = out.goesOn || ended.IsZero()
		until := ended.Time
		if ended.IsZero() {
			until = time.Now()
		}
		out.extensions = append(out.extensions, from, to, answered)
		for _, read := range []struct {
			into *[]string
			sql  string
			args []any
		}{
			{&out.queues, `SELECT DISTINCT target_id FROM call_segments WHERE call_id = ? AND target_kind = ?`, []any{calls[i], string(recording.QueueKind)}},
			{&out.extensions, `SELECT DISTINCT extension_id FROM call_segments WHERE call_id = ? AND kind IN ('ring', 'dial', 'talk', 'move')`, []any{calls[i]}},
			{&out.extensions, `SELECT DISTINCT extension_id FROM call_legs WHERE call_id = ? AND answered_at IS NOT NULL AND role <> 'snoop'`, []any{calls[i]}},
			// A supervisor who barged in talks from a call of their own
			{&out.extensions, `SELECT DISTINCT b.from_extension_id FROM call_segments s JOIN calls b ON b.id = s.call_id
				WHERE s.target_kind = 'call' AND s.target_id = ? AND s.kind = 'barge' AND s.started_at >= ? AND s.started_at <= ?`,
				[]any{calls[i], store.TimeValue(started.Time), store.TimeValue(until)}},
		} {
			rows, err := q.Query(ctx, read.sql, read.args...)
			if err != nil {
				return out, err
			}
			if *read.into, err = texts(rows, *read.into); err != nil {
				return out, err
			}
		}
		var objections int
		if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM call_segments WHERE call_id = ? AND kind = 'recording' AND result = 'objected'`,
			calls[i]).Scan(&objections); err != nil {
			return out, err
		}
		out.objected = out.objected || objections > 0
		// A party a transfer moved in kept its channel, and the call it
		// left knows the queues it came through. That call began at most a
		// day before.
		rows, err := q.Query(ctx, `SELECT DISTINCT o.id FROM call_legs l JOIN calls o ON o.started_at >= ? AND o.started_at <= ?
			JOIN call_legs m ON m.call_id = o.id AND m.channel_id = l.channel_id
			WHERE l.call_id = ? AND l.role = 'transfer' AND o.id <> l.call_id`,
			store.TimeValue(started.Add(-24*time.Hour)), store.TimeValue(until), calls[i])
		if err != nil {
			return out, err
		}
		before, err := texts(rows, nil)
		if err != nil {
			return out, err
		}
		for _, id := range before {
			if !slices.Contains(calls, id) {
				calls = append(calls, id)
			}
		}
	}
	return out, nil
}

// choices reads what queues and extensions say about transcripts.
func choices(ctx context.Context, q store.Querier, queues, extensions []string) ([]string, error) {
	var out []string
	for _, from := range []struct {
		table string
		ids   []string
	}{{"queues", queues}, {"extensions", extensions}} {
		var marks []string
		var args []any
		for _, id := range from.ids {
			if n, err := strconv.ParseInt(id, 10, 64); err == nil && !slices.Contains(args, any(n)) {
				marks, args = append(marks, "?"), append(args, n)
			}
		}
		if len(args) == 0 {
			continue
		}
		rows, err := q.Query(ctx, `SELECT recording_transcripts FROM `+from.table+` WHERE id IN (`+strings.Join(marks, ", ")+`)`, args...)
		if err != nil {
			return out, err
		}
		if out, err = texts(rows, out); err != nil {
			return out, err
		}
	}
	return out, nil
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

// refuses reports whether err says that a recording gets no transcript.
func refuses(err error) bool {
	return errors.Is(err, ErrProtectedCall) || errors.Is(err, ErrSwitchedOff) || errors.Is(err, ErrObjected) ||
		errors.Is(err, ErrCallUnknown) || errors.Is(err, ErrBoxOff)
}

// voicemailAllowed is allowed for a voicemail message (#2843): whether it
// gets a transcript by itself, or why it gets none, also not on request. A
// message of an emergency call, of a call back after one or of a help line
// never does; then the mailbox it is in decides, and one that follows the
// server has the server's setting.
func (s *Service) voicemailAllowed(ctx context.Context, q store.Querier, m voicemail.Message, b voicemail.Box) (auto bool, err error) {
	if m.NoTranscript {
		return false, ErrProtectedCall
	}
	if emergency, err := calling.CheckEmergencyNumber(ctx, q, m.CallerNumber); err != nil {
		return false, err
	} else if emergency {
		return false, ErrProtectedCall
	}
	var emergency int
	err = q.QueryRow(ctx, `SELECT COUNT(*) FROM calls WHERE id = ? AND emergency = 1`, m.CallID).Scan(&emergency)
	if err != nil {
		return false, err
	}
	help, err := calling.HelpLineCall(ctx, q, m.CallID, m.CallerNumber)
	if err != nil {
		return false, err
	}
	if emergency > 0 || help {
		return false, ErrProtectedCall
	}
	if b.Transcripts == calling.TranscriptsOff {
		return false, ErrBoxOff
	}
	return s.boxAuto(b), nil
}

// boxAuto says whether the messages of a mailbox get a transcript by
// themselves.
func (s *Service) boxAuto(b voicemail.Box) bool {
	return b.Transcripts == calling.TranscriptsOn || b.Transcripts != calling.TranscriptsOff && s.Settings().TranscribeVoicemail
}

// messageAllowed is voicemailAllowed with the message and its mailbox read
// as they are now; the message may have moved.
func (s *Service) messageAllowed(ctx context.Context, q store.Querier, id int64) (auto bool, err error) {
	m, err := voicemail.GetMessage(ctx, q, id)
	if err != nil {
		return false, err
	}
	b, err := voicemail.GetBox(ctx, q, m.BoxID)
	if err != nil {
		return false, err
	}
	return s.voicemailAllowed(ctx, q, m, b)
}

// Overrides reports whether any queue or extension has a setting of its
// own for recordings, and any mailbox one for its messages, for the
// settings page.
func (s *Service) Overrides(ctx context.Context) (recordings, voicemail bool, err error) {
	var n, boxes int
	err = s.o.Store.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM queues WHERE recording_transcripts <> ?) +
		(SELECT COUNT(*) FROM extensions WHERE recording_transcripts <> ?), (SELECT COUNT(*) FROM voicemail_boxes WHERE transcripts <> ?)`,
		calling.TranscriptsServer, calling.TranscriptsServer, calling.TranscriptsServer).Scan(&n, &boxes)
	return n > 0, boxes > 0, err
}
