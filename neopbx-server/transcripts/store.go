package transcripts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
)

// The kinds of what a transcript is made of.
const (
	SourceVoicemail = "voicemail"
	SourceRecording = "recording"
)

// The states of a summary.
const (
	SummaryNone    = "none"
	SummaryPending = "pending"
	SummaryDone    = "done"
	SummaryFailed  = "failed"
)

// Result is what the speech engines made of one message or recording, as
// the API answers it.
type Result struct {
	Source string `json:"source"`
	// SourceID is the message's or the recording's id.
	SourceID string `json:"source_id"`
	// TranscriptState is the source's own state: for voicemail "",
	// pending, done or failed; for recordings none, pending, done or
	// failed. "" and none both mean no transcript was asked for.
	TranscriptState string           `json:"transcript_state"`
	Text            string           `json:"text"`
	Language        string           `json:"language"`
	Segments        []speech.Segment `json:"segments"`
	// Speakers name the channels of a recording with a channel per party.
	Speakers         []Speaker   `json:"speakers"`
	Engine           string      `json:"engine"`
	Model            string      `json:"model"`
	Error            string      `json:"error"`
	TranscribedAt    *httpx.Time `json:"transcribed_at"`
	ProcessingMS     int64       `json:"processing_ms"`
	AudioMS          int64       `json:"audio_ms"`
	Summary          string      `json:"summary"`
	SummaryState     string      `json:"summary_state"`
	SummaryEngine    string      `json:"summary_engine"`
	SummaryModel     string      `json:"summary_model"`
	SummaryError     string      `json:"summary_error"`
	SummarizedAt     *httpx.Time `json:"summarized_at"`
	DepartmentID     string      `json:"department_id"`
	SummaryAvailable bool        `json:"summary_available"`
	// SentimentScore is the mood of a recorded call from 1 (very negative)
	// to 5 (very positive), nil without one; SentimentState is as
	// SummaryState (#601).
	SentimentScore *int   `json:"sentiment_score"`
	SentimentState string `json:"sentiment_state"`
	SentimentError string `json:"sentiment_error"`
}

// Speaker is one channel of a stereo recording.
type Speaker struct {
	Channel int    `json:"channel"`
	Name    string `json:"name"`
	Number  string `json:"number"`
}

// row is a speech_results row.
type row struct {
	language, segments, engine, model, transcriptError string
	transcribedAt                                      httpx.Time
	processingMS, audioMS                              int64
	summary, summaryState, summaryEngine               string
	summaryModel, summaryError                         string
	summarizedAt                                       httpx.Time
	sentimentState, sentimentError                     string
	sentimentScore                                     sql.NullInt64
	found                                              bool
}

func sourceColumn(source string) (string, bool) {
	switch source {
	case SourceVoicemail:
		return "voicemail_message_id", true
	case SourceRecording:
		return "recording_id", true
	}
	return "", false
}

// sourceKey is the value of the source's column: a number for a message.
func sourceKey(source, id string) any {
	if source == SourceVoicemail {
		n, _ := strconv.ParseInt(id, 10, 64)
		return n
	}
	return id
}

func readRow(ctx context.Context, q store.Querier, source, id string) (row, error) {
	col, ok := sourceColumn(source)
	if !ok {
		return row{}, errors.New("transcripts: unknown source")
	}
	var r row
	err := q.QueryRow(ctx, `SELECT language, segments, transcript_engine, transcript_model, transcript_error, transcribed_at,
		processing_ms, audio_ms, summary, summary_state, summary_engine, summary_model, summary_error, summarized_at,
		sentiment_state, sentiment_score, sentiment_error
		FROM speech_results WHERE `+col+` = ?`, sourceKey(source, id)).Scan(&r.language, &r.segments, &r.engine, &r.model,
		&r.transcriptError, &r.transcribedAt, &r.processingMS, &r.audioMS, &r.summary, &r.summaryState, &r.summaryEngine,
		&r.summaryModel, &r.summaryError, &r.summarizedAt, &r.sentimentState, &r.sentimentScore, &r.sentimentError)
	if errors.Is(err, sql.ErrNoRows) {
		return row{summaryState: SummaryNone}, nil
	}
	if err != nil {
		return r, err
	}
	r.found = true
	return r, nil
}

// ensureRow makes the source's row when it has none. A source that is
// gone makes the insert fail on its foreign key: that is ErrGone.
func ensureRow(ctx context.Context, q store.Querier, source, id string, now time.Time) error {
	col, _ := sourceColumn(source)
	ts := store.TimeValue(now)
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM speech_results WHERE `+col+` = ?`, sourceKey(source, id)).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := q.Exec(ctx, `INSERT INTO speech_results (`+col+`, created_at, updated_at) VALUES (?, ?, ?)`, sourceKey(source, id), ts, ts)
	if err != nil && !abortedSave(err) {
		return ErrGone
	}
	return err
}

func abortedSave(err error) bool {
	var databaseError interface{ SQLState() string }
	return errors.As(err, &databaseError) && (databaseError.SQLState() == "40P01" || databaseError.SQLState() == "40001")
}

func clearUnreadableSummary(ctx context.Context, tx *store.Tx, key *recording.Key, id string) error {
	var summary string
	var progress storage.Progress
	if err := tx.QueryRow(ctx, `SELECT summary, COALESCE((SELECT value FROM server_config WHERE key = ?), '')
		FROM speech_results WHERE recording_id = ?`, storage.ProgressSetting, id).Scan(&summary, &progress); err != nil {
		return err
	}
	if _, err := key.ReadSpeech(progress, id, "summary", summary); err == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE speech_results SET summary = '', summary_state = ?, summary_engine = '',
		summary_model = '', summary_error = '', summarized_at = NULL WHERE recording_id = ?`, SummaryNone, id)
	return err
}

// ErrGone says the message or recording was deleted while a job ran.
var ErrGone = errors.New("transcripts: the message or recording is gone")

// saveTranscript stores the segments and how they were made.
func saveTranscript(ctx context.Context, q store.Querier, key *recording.Key, source, id string, t speech.Transcript, engine, model string,
	processing time.Duration, audioMS int64, now time.Time) error {
	if err := ensureRow(ctx, q, source, id, now); err != nil {
		return err
	}
	segs := t.Segments
	if segs == nil {
		segs = []speech.Segment{}
	}
	raw, err := json.Marshal(segs)
	if err != nil {
		return err
	}
	segments := string(raw)
	if key != nil {
		segments, err = key.SealSpeech(id, "segments", segments)
		if err != nil {
			return err
		}
	}
	col, _ := sourceColumn(source)
	_, err = q.Exec(ctx, `UPDATE speech_results SET language = ?, segments = ?, transcript_engine = ?, transcript_model = ?,
		transcript_error = '', `+clearSentiment+`, transcribed_at = ?, processing_ms = ?, audio_ms = ?, updated_at = ? WHERE `+col+` = ?`,
		t.Language, segments, engine, model, store.TimeValue(now), processing.Milliseconds(), audioMS, store.TimeValue(now),
		sourceKey(source, id))
	return err
}

// saveTranscriptError stores why a transcript failed.
func saveTranscriptError(ctx context.Context, q store.Querier, source, id, reason, engine string, now time.Time) error {
	if err := ensureRow(ctx, q, source, id, now); err != nil {
		return err
	}
	col, _ := sourceColumn(source)
	_, err := q.Exec(ctx, `UPDATE speech_results SET transcript_error = ?, transcript_engine = ?, segments = '[]', language = '',
		`+clearSentiment+`, updated_at = ? WHERE `+col+` = ?`, reason, engine, store.TimeValue(now), sourceKey(source, id))
	return err
}

// setSummary stores a summary's state, and its text and engine once done.
func setSummary(ctx context.Context, q store.Querier, source, id, state, text, engine, model, reason string, now time.Time) error {
	if err := ensureRow(ctx, q, source, id, now); err != nil {
		return err
	}
	col, _ := sourceColumn(source)
	var at any
	if state == SummaryDone {
		at = store.TimeValue(now)
	}
	_, err := q.Exec(ctx, `UPDATE speech_results SET summary_state = ?, summary = ?, summary_engine = ?, summary_model = ?,
		summary_error = ?, summarized_at = COALESCE(?, summarized_at), updated_at = ? WHERE `+col+` = ?`,
		state, text, engine, model, reason, at, store.TimeValue(now), sourceKey(source, id))
	return err
}

// pendingSummaries lists the sources whose summary was asked for and not
// made, for the restart.
func pendingSummaries(ctx context.Context, q store.Querier, limit int) ([][2]string, error) {
	rows, err := q.Query(ctx, `SELECT voicemail_message_id, recording_id FROM speech_results WHERE summary_state = ? ORDER BY id LIMIT ?`, SummaryPending, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var vm sql.NullInt64
		var rec sql.NullString
		if err := rows.Scan(&vm, &rec); err != nil {
			return nil, err
		}
		if vm.Valid {
			out = append(out, [2]string{SourceVoicemail, strconv.FormatInt(vm.Int64, 10)})
		} else if rec.Valid {
			out = append(out, [2]string{SourceRecording, rec.String})
		}
	}
	return out, rows.Err()
}

// pendingScores lists the recordings whose sentiment score was queued and
// not made, for the restart.
func pendingScores(ctx context.Context, q store.Querier, limit int) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT recording_id FROM speech_results WHERE sentiment_state = ? AND recording_id IS NOT NULL ORDER BY id LIMIT ?`,
		SummaryPending, limit)
	if err != nil {
		return nil, err
	}
	return texts(rows, nil)
}

// speed is the CPU time the local engine took for the audio of its last
// jobs: processing per audio, 0 when it has none yet.
func speed(ctx context.Context, q store.Querier) (float64, int, error) {
	rows, err := q.Query(ctx, `SELECT processing_ms, audio_ms FROM speech_results WHERE transcript_engine = ? AND audio_ms > 0
		ORDER BY transcribed_at DESC LIMIT 20`, speech.EngineLocal)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var p, a int64
	n := 0
	for rows.Next() {
		var pm, am int64
		if err := rows.Scan(&pm, &am); err != nil {
			return 0, 0, err
		}
		p, a, n = p+pm, a+am, n+1
	}
	if a == 0 {
		return 0, 0, rows.Err()
	}
	return float64(p) / float64(a), n, rows.Err()
}

// fill puts a row into a result.
func (r row) fill(out *Result) {
	out.Language, out.Engine, out.Model, out.Error = r.language, r.engine, r.model, r.transcriptError
	out.ProcessingMS, out.AudioMS = r.processingMS, r.audioMS
	out.Summary, out.SummaryState, out.SummaryEngine, out.SummaryModel, out.SummaryError = r.summary, r.summaryState,
		r.summaryEngine, r.summaryModel, r.summaryError
	if out.SummaryState == "" {
		out.SummaryState = SummaryNone
	}
	out.SentimentState, out.SentimentError = r.sentimentState, r.sentimentError
	if out.SentimentState == "" {
		out.SentimentState = SummaryNone
	}
	if r.sentimentScore.Valid {
		n := int(r.sentimentScore.Int64)
		out.SentimentScore = &n
	}
	if !r.transcribedAt.IsZero() {
		t := r.transcribedAt
		out.TranscribedAt = &t
	}
	if !r.summarizedAt.IsZero() {
		t := r.summarizedAt
		out.SummarizedAt = &t
	}
	out.Segments = []speech.Segment{}
	if r.segments != "" {
		_ = json.Unmarshal([]byte(r.segments), &out.Segments)
	}
	for i := range out.Segments {
		if out.Segments[i].Words == nil {
			out.Segments[i].Words = []speech.Word{}
		}
	}
}

// snippet is the part of a text around the first place a query is in,
// at most about 200 characters, with "…" where it was cut.
func snippet(text, query string) string {
	runes := []rune(text)
	lower := []rune(strings.ToLower(text))
	q := []rune(strings.ToLower(query))
	at := indexRunes(lower, q)
	if at < 0 {
		at = 0
	}
	start := max(at-80, 0)
	end := min(at+len(q)+120, len(runes))
	// Cut between words, not inside one.
	for start > 0 && start < at && !unicode.IsSpace(runes[start-1]) {
		start++
	}
	for end < len(runes) && end > at+len(q) && !unicode.IsSpace(runes[end]) {
		end--
	}
	out := strings.TrimSpace(string(runes[start:end]))
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}

func indexRunes(s, sub []rune) int {
	if len(sub) == 0 {
		return 0
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := range sub {
			if s[i+j] != sub[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
