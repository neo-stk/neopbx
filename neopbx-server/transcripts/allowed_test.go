package transcripts

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
)

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(e.ctx, q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

func (e *env) queue(number, transcripts string) int64 {
	e.t.Helper()
	now := store.TimeValue(time.Now())
	id, err := e.db.Insert(e.ctx, `INSERT INTO queues (number, department_id, name, strategy, recording_transcripts, created_at, updated_at)
		VALUES (?, 1, ?, 'ring_all', ?, ?, ?)`, number, "Queue "+number, transcripts, now, now)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// journal writes the call of a recording, with the queue it went through.
func (e *env) journal(id string, emergency, helpLine int, queue int64) {
	e.t.Helper()
	at := store.TimeValue(time.Now().Add(-time.Minute))
	e.exec(`INSERT INTO calls (id, department_id, direction, started_at, emergency, help_line) VALUES (?, 1, 'inbound', ?, ?, ?)`, "call-"+id, at, emergency, helpLine)
	if queue != 0 {
		e.exec(`INSERT INTO call_segments (call_id, position, kind, target_kind, target_id, started_at) VALUES (?, 0, 'queue', 'queue', ?, ?)`,
			"call-"+id, fmt.Sprint(queue), at)
	}
}

func (e *env) row(id string) recording.Row {
	e.t.Helper()
	row, err := recording.Get(e.ctx, e.db, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return row
}

// One "off" of a queue or an extension of the call wins over every "on",
// one "on" over the server's setting, and an emergency call and a call to
// a help line get none in any case (#602).
func TestWhichRecordingsGetATranscript(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		e := newEnv(t, db, nil)
		n := 0
		number := func() string { n++; return fmt.Sprint(300 + n) }
		for _, tc := range []struct {
			name       string
			server     bool
			queue      string // "" for a call without a queue
			oldQueue   bool   // the queue is only in the journal
			extensions []string
			protect    string
			auto       bool
			err        error
		}{
			{name: "the server's setting, off"},
			{name: "the server's setting, on", server: true, queue: "server", extensions: []string{"server"}, auto: true},
			{name: "a queue on", queue: "on", extensions: []string{"server"}, auto: true},
			{name: "an extension on", extensions: []string{"on"}, auto: true},
			{name: "a queue off", server: true, queue: "off", err: ErrSwitchedOff},
			{name: "a queue off, known from the journal", server: true, queue: "off", oldQueue: true, err: ErrSwitchedOff},
			{name: "an extension off", server: true, extensions: []string{"server", "off"}, err: ErrSwitchedOff},
			{name: "off wins over on", server: true, queue: "on", extensions: []string{"on", "off"}, err: ErrSwitchedOff},
			{name: "an emergency recording", server: true, queue: "on", protect: "recording", err: ErrProtectedCall},
			{name: "an emergency call", server: true, queue: "on", protect: "call", err: ErrProtectedCall},
			{name: "a call to a help line", server: true, extensions: []string{"on"}, protect: "help line", err: ErrProtectedCall},
			{name: "marked by the recorder", server: true, protect: "mark", err: ErrProtectedCall},
		} {
			t.Run(tc.name, func(t *testing.T) {
				set := e.svc.Settings()
				set.TranscribeRecordings = tc.server
				e.svc.Apply(set)
				var parties []int64
				for _, v := range tc.extensions {
					id := e.extension(number(), 1)
					e.exec(`UPDATE extensions SET recording_transcripts = ? WHERE id = ?`, v, id)
					parties = append(parties, id)
				}
				id := e.recording(1, parties...)
				var queue int64
				if tc.queue != "" {
					queue = e.queue(number(), tc.queue)
				}
				if queue != 0 && !tc.oldQueue {
					e.exec(`UPDATE recordings SET queue_ids = ? WHERE id = ?`, fmt.Sprintf(`["%d"]`, queue), id)
					queue = 0
				}
				bit := func(v string) int { return map[bool]int{true: 1}[tc.protect == v] }
				e.journal(id, bit("call"), bit("help line"), queue)
				e.exec(`UPDATE recordings SET emergency = ?, no_transcript = ? WHERE id = ?`, bit("recording"), bit("mark"), id)

				auto, err := e.svc.allowed(e.ctx, e.db, e.row(id))
				if auto != tc.auto || !errors.Is(err, tc.err) {
					t.Fatalf("allowed gives %v, %v; want %v, %v", auto, err, tc.auto, tc.err)
				}
				// The queue follows it, and so does a request.
				(recordingSeam{e.svc}).Queue(e.row(id))
				if tc.auto {
					e.until("the transcript", func() bool { s, _ := e.recordingState(id); return s == recording.TranscriptDone })
				} else if s, _ := e.recordingState(id); s != recording.TranscriptNone {
					t.Fatalf("state %q", s)
				}
				if tc.err != nil {
					if err := e.svc.RequestTranscript(e.ctx, SourceRecording, id); !errors.Is(err, tc.err) {
						t.Fatalf("a request gives %v, want %v", err, tc.err)
					}
				}
			})
		}
	})
}

// A switch that goes off while a recording waits keeps it from a
// transcript; one from before stays (#602).
func TestATranscriptSwitchedOffWhileItWaitsIsNotMade(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), func(s *speech.Settings) { s.TranscribeRecordings = true })
	first, auto := e.recording(1), e.recording(1)
	ext := e.extension("201", 1)
	own := e.recording(1, ext)
	again := e.recording(1, ext)
	e.exec(`UPDATE recordings SET transcript = 'from before', transcript_state = 'done' WHERE id = ?`, again)
	e.stt.mu.Lock()
	block := make(chan struct{})
	e.stt.block = block
	e.stt.mu.Unlock()
	seam := recordingSeam{e.svc}
	seam.Queue(e.row(first))
	e.until("the first job", func() bool { return e.stt.running.Load() == 1 })
	for _, id := range []string{auto, own, again} {
		seam.Queue(e.row(id))
		if s, _ := e.recordingState(id); s != recording.TranscriptPending {
			t.Fatalf("state %q", s)
		}
	}
	set := e.svc.Settings()
	set.TranscribeRecordings = false
	e.svc.Apply(set)
	e.exec(`UPDATE extensions SET recording_transcripts = 'off' WHERE id = ?`, ext)
	close(block)
	e.until("an empty queue", func() bool { q, _ := e.svc.QueueList(); return len(q) == 0 })
	for id, want := range map[string]string{auto: recording.TranscriptNone, own: recording.TranscriptNone, again: recording.TranscriptDone} {
		if s, _ := e.recordingState(id); s != want {
			t.Errorf("state %q, want %q", s, want)
		}
	}
	if _, text := e.recordingState(again); text != "from before" {
		t.Errorf("the transcript from before is %q", text)
	}
}

// scored makes a recording's transcript with an engine that answers a
// score, and returns the result and what the engine got.
func (e *env) scored(t *testing.T, answer string, dept int64) (Result, []string) {
	t.Helper()
	e.text.mu.Lock()
	e.text.score, e.text.inputs = answer, nil
	e.text.mu.Unlock()
	id := e.recording(dept)
	return e.scoreOf(t, id)
}

func (e *env) scoreOf(t *testing.T, id string) (Result, []string) {
	t.Helper()
	if err := e.svc.RequestTranscript(e.ctx, SourceRecording, id); err != nil {
		t.Fatal(err)
	}
	e.until("an empty queue", func() bool { q, _ := e.svc.QueueList(); return len(q) == 0 })
	r, err := e.svc.Result(e.ctx, SourceRecording, id)
	if err != nil {
		t.Fatal(err)
	}
	e.text.mu.Lock()
	defer e.text.mu.Unlock()
	return r, append([]string(nil), e.text.inputs...)
}

// A call gets a score from its transcript in a department that gets them,
// and none, not zero, anywhere else (#601).
func TestTheSentimentScoreOfACall(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		e := newEnv(t, db, nil)
		sales := e.department("Sales")
		set := e.svc.Settings()
		set.TextGeneration = "fake-text"
		set.SummaryDepartmentIDs = []string{fmt.Sprint(sales)}
		// fake-text is no engine the settings know: set it past Check.
		e.svc.Apply(set)
		if r, sent := e.scored(t, "4", sales); r.SentimentScore != nil || r.SentimentState != SummaryNone || len(sent) != 0 {
			t.Fatalf("scored while switched off: %+v, sent %q", r, sent)
		}
		set.ScoreSentiment = true
		e.svc.Apply(set)
		if r, sent := e.scored(t, "4", 1); r.SentimentScore != nil || r.SentimentState != SummaryNone || len(sent) != 0 {
			t.Fatalf("scored in a department without scores: %+v, sent %q", r, sent)
		}
		r, sent := e.scored(t, " 4.\n", sales)
		if r.SentimentScore == nil || *r.SentimentScore != 4 || r.SentimentState != SummaryDone {
			t.Fatalf("result %+v", r)
		}
		if len(sent) != 1 || !strings.HasPrefix(sent[0], sentimentPrompt+"|") || !strings.HasSuffix(sent[0], "Anna Agent: high") {
			t.Fatalf("the engine got %q", sent)
		}
		// A transcript made again drops the score of the old one.
		e.text.mu.Lock()
		e.text.score = "The caller sounds happy, 5"
		e.text.mu.Unlock()
		if r, _ := e.scoreOf(t, r.SourceID); r.SentimentScore != nil || r.SentimentState != SummaryFailed || r.SentimentError != "no_score" {
			t.Fatalf("an answer that is no score: %+v", r)
		}
		// The score goes with the recording.
		e.exec(`DELETE FROM recordings WHERE id = ?`, r.SourceID)
		var n int
		if err := db.QueryRow(e.ctx, `SELECT COUNT(*) FROM speech_results WHERE recording_id = ?`, r.SourceID).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%d results left, %v", n, err)
		}
	})
}
