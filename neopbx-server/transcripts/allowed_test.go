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
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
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

// journal writes the call of a recording, which is over, with the queue it
// went through.
func (e *env) journal(id string, emergency, helpLine int, queue int64) {
	e.t.Helper()
	at := store.TimeValue(time.Now().Add(-time.Minute))
	e.exec(`INSERT INTO calls (id, department_id, direction, started_at, ended_at, emergency, help_line) VALUES (?, 1, 'inbound', ?, ?, ?, ?)`,
		"call-"+id, at, store.TimeValue(time.Now().Add(time.Second)), emergency, helpLine)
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
			recovered  string // found again: "alone", or with its "call"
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
			{name: "found again without its call", server: true, queue: "on", extensions: []string{"on"}, recovered: "alone", err: ErrCallUnknown},
			{name: "found again with its call", server: true, recovered: "call", auto: true},
			{name: "found again, an emergency call", server: true, protect: "call", recovered: "call", err: ErrProtectedCall},
			{name: "found again, a call to a help line", server: true, protect: "help line", recovered: "call", err: ErrProtectedCall},
			{name: "found again, someone objected", server: true, protect: "objection", recovered: "call", err: ErrObjected},
			{name: "found again, an extension off", server: true, extensions: []string{"off"}, recovered: "call", err: ErrSwitchedOff},
		} {
			t.Run(tc.name, func(t *testing.T) {
				set := e.svc.Settings()
				set.TranscribeRecordings = tc.server
				set.TextGeneration, set.SummaryDepartmentIDs = "fake-text", []string{"1"}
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
				if tc.protect == "objection" {
					e.segment("call-"+id, 1, "recording", "", "", "", "objected", "")
				}
				if tc.recovered != "" {
					e.exec(`UPDATE recordings SET reason = ? WHERE id = ?`, recording.ReasonRecovered, id)
				}
				if tc.recovered == "alone" {
					e.exec(`UPDATE recordings SET call_id = '' WHERE id = ?`, id)
				}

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
				if tc.err == ErrProtectedCall || tc.err == ErrCallUnknown {
					// Nor does a transcript from before go to the text service.
					e.exec(`UPDATE recordings SET transcript = 'from before', transcript_state = 'done' WHERE id = ?`, id)
					if err := e.svc.RequestSummary(e.ctx, SourceRecording, id, "1"); !errors.Is(err, tc.err) {
						t.Fatalf("a request for a summary gives %v", err)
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

// segment adds a segment to the call of a recording.
func (e *env) segment(call string, position int, kind, ext, targetKind, target, result, recordingID string) {
	e.t.Helper()
	e.exec(`INSERT INTO call_segments (call_id, position, kind, extension_id, target_kind, target_id, result, recording_id, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, call, position, kind, ext, targetKind, target, result, recordingID, store.TimeValue(time.Now()))
}

// An "off" counts wherever it is on the call, not only among the people
// and queues of the recorded part; a phone that only rang along in a
// queue, and an "on" elsewhere, do not count. Nobody's objection is
// passed over either (#602).
func TestAnOffAnywhereOnTheCallKeepsItFromATranscript(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		e := newEnv(t, db, func(s *speech.Settings) { s.TranscribeRecordings = true })
		on, plain := e.extension("201", 1), e.extension("202", 1)
		off := e.extension("203", 1)
		onID, offID := fmt.Sprint(on), fmt.Sprint(off)
		e.exec(`UPDATE extensions SET recording_transcripts = 'on' WHERE id = ?`, on)
		e.exec(`UPDATE extensions SET recording_transcripts = 'off' WHERE id = ?`, off)
		offQueue, onQueue := fmt.Sprint(e.queue("700", "off")), fmt.Sprint(e.queue("701", "on"))
		now := store.TimeValue(time.Now())
		n := 0
		for _, tc := range []struct {
			name string
			call func(id, call string)
			err  error
		}{
			{"nobody has it off", func(id, call string) { e.segment(call, 1, "talk", onID, "", "", "", "") }, nil},
			{"transferred to a queue that has it off", func(id, call string) { e.segment(call, 1, "queue", "", "queue", offQueue, "", "") }, ErrSwitchedOff},
			{"transferred to an extension that has it off", func(id, call string) { e.segment(call, 1, "talk", offID, "", "", "", "") }, ErrSwitchedOff},
			{"called, and a colleague picked it up", func(id, call string) {
				e.exec(`UPDATE calls SET to_extension_id = ? WHERE id = ?`, offID, call)
			}, ErrSwitchedOff},
			{"forwarded to a mobile", func(id, call string) { e.segment(call, 1, "ring", offID, "", "", "forwarded", "") }, ErrSwitchedOff},
			{"the caller of an internal call", func(id, call string) {
				e.exec(`UPDATE calls SET from_extension_id = ? WHERE id = ?`, offID, call)
			}, ErrSwitchedOff},
			{"a phone that only rang along in a queue", func(id, call string) { e.segment(call, 1, "queue_offer", offID, "queue", onQueue, "no_answer", "") }, nil},
			{"a party brought in by an attended transfer had waited in the queue", func(id, call string) {
				e.exec(`INSERT INTO calls (id, department_id, direction, started_at, ended_at) VALUES (?, 1, 'internal', ?, ?)`, call+"-2", now, now)
				e.exec(`INSERT INTO call_legs (call_id, position, channel_id, role, started_at) VALUES (?, 0, ?, 'callee', ?)`, call+"-2", "ch-"+call, now)
				e.exec(`INSERT INTO call_legs (call_id, position, channel_id, role, started_at) VALUES (?, 0, ?, 'transfer', ?)`, call, "ch-"+call, now)
				e.segment(call+"-2", 1, "queue", "", "queue", offQueue, "", "")
			}, ErrSwitchedOff},
			{"a supervisor who barged in", func(id, call string) {
				e.exec(`INSERT INTO calls (id, department_id, direction, started_at, ended_at, from_extension_id) VALUES (?, 1, 'internal', ?, ?, ?)`, call+"-m", now, now, offID)
				e.segment(call+"-m", 0, "barge", "", "call", call, "", "")
			}, ErrSwitchedOff},
			{"someone objected later on the call", func(id, call string) { e.segment(call, 1, "recording", "", "", "", "objected", "") }, ErrObjected},
			{"a help line joined later on the call", func(id, call string) { e.exec(`UPDATE calls SET help_line = 1 WHERE id = ?`, call) }, ErrProtectedCall},
			{"a conference with someone who has it off", func(id, call string) {
				e.exec(`UPDATE recordings SET call_id = '' WHERE id = ?`, id)
				e.exec(`UPDATE calls SET from_extension_id = ? WHERE id = ?`, offID, call)
				e.segment(call, 1, "recording", "", "", "", "", id)
			}, ErrSwitchedOff},
		} {
			t.Run(tc.name, func(t *testing.T) {
				n++
				id := e.recording(1, on, plain)
				e.journal(id, 0, 0, 0)
				tc.call(id, "call-"+id)
				// The recording was over a moment after its segments began
				e.exec(`UPDATE recordings SET ended_at = ? WHERE id = ?`, store.TimeValue(time.Now().Add(time.Second)), id)
				if auto, err := e.svc.allowed(e.ctx, e.db, e.row(id)); !errors.Is(err, tc.err) || auto != (tc.err == nil) {
					t.Fatalf("allowed gives %v, %v; want %v", auto, err, tc.err)
				}
			})
		}
	})
}

// While the call goes on nobody knows whom it still reaches: the
// transcript of a part recorded so far waits for its end (#602).
func TestATranscriptWaitsForTheEndOfTheCall(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), func(s *speech.Settings) { s.TranscribeRecordings = true })
	id := e.recording(1)
	e.journal(id, 0, 0, 0)
	e.exec(`UPDATE calls SET ended_at = NULL WHERE id = ?`, "call-"+id)
	(recordingSeam{e.svc}).Queue(e.row(id))
	waiting := func() *job {
		e.svc.mu.Lock()
		defer e.svc.mu.Unlock()
		if len(e.svc.queue) == 1 && !e.svc.queue[0].later.IsZero() {
			return e.svc.queue[0]
		}
		return nil
	}
	e.until("the job that waits", func() bool { return waiting() != nil })
	if s, text := e.recordingState(id); s != recording.TranscriptPending || text != "" {
		t.Fatalf("state %q, transcript %q while the call goes on", s, text)
	}
	e.segment("call-"+id, 1, "queue", "", "queue", fmt.Sprint(e.queue("700", "off")), "", "")
	e.exec(`UPDATE calls SET ended_at = ? WHERE id = ?`, store.TimeValue(time.Now()), "call-"+id)
	j := waiting()
	e.svc.mu.Lock()
	j.later = time.Time{}
	e.svc.mu.Unlock()
	e.svc.kick()
	e.until("an empty queue", func() bool { q, _ := e.svc.QueueList(); return len(q) == 0 })
	if s, _ := e.recordingState(id); s != recording.TranscriptNone {
		t.Fatalf("state %q after the call went into a queue that has them off", s)
	}
}

// A server that starts again still knows which waiting transcripts nobody
// asked for: with the setting off since, only the others are made (#602).
func TestAWaitingTranscriptFollowsTheSettingAcrossARestart(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	auto, asked := e.recording(1), e.recording(1)
	e.exec(`UPDATE recordings SET transcript_state = 'pending', transcript_auto = 1 WHERE id = ?`, auto)
	e.exec(`UPDATE recordings SET transcript_state = 'pending' WHERE id = ?`, asked)
	if _, err := e.svc.pickUp(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.until("an empty queue", func() bool { q, _ := e.svc.QueueList(); return len(q) == 0 })
	for id, want := range map[string]string{auto: recording.TranscriptNone, asked: recording.TranscriptDone} {
		if s, _ := e.recordingState(id); s != want {
			t.Errorf("state %q, want %q", s, want)
		}
	}
}

// A transcript and a score that wait while the recording is found again
// without its call are not made, and nothing goes to the text service.
func TestNothingThatWaitsIsMadeOfARecordingWithoutItsCall(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	set := e.svc.Settings()
	set.TranscribeRecordings, set.ScoreSentiment = true, true
	// fake-text is no engine the settings know: set it past Check.
	set.TextGeneration, set.SummaryDepartmentIDs = "fake-text", []string{"1"}
	e.svc.Apply(set)
	e.text.score = "5"
	waiting, scored := e.recording(1), e.recording(1)
	e.exec(`UPDATE recordings SET reason = ?, call_id = ''`, recording.ReasonRecovered)
	e.exec(`UPDATE recordings SET transcript_state = 'pending' WHERE id = ?`, waiting)
	e.exec(`UPDATE recordings SET transcript = 'from before', transcript_state = 'done' WHERE id = ?`, scored)
	now := store.TimeValue(time.Now())
	e.exec(`INSERT INTO speech_results (recording_id, sentiment_state, transcribed_at, created_at, updated_at) VALUES (?, 'pending', ?, ?, ?)`, scored, now, now, now)
	if _, err := e.svc.pickUp(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.until("an empty queue", func() bool { q, _ := e.svc.QueueList(); return len(q) == 0 })
	if s, text := e.recordingState(waiting); s != recording.TranscriptNone || text != "" {
		t.Errorf("the waiting one has state %q, transcript %q", s, text)
	}
	r, err := e.svc.Result(e.ctx, SourceRecording, scored)
	if err != nil || r.SentimentScore != nil || r.SentimentState != SummaryNone || len(e.text.inputs) != 0 {
		t.Errorf("the score: %+v, %v, sent %q", r, err, e.text.inputs)
	}
}

// Switched off while the engine works: what it made is not kept (#602).
func TestATranscriptSwitchedOffWhileItIsMadeIsNotKept(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), func(s *speech.Settings) { s.TranscribeRecordings = true })
	ext := e.extension("201", 1)
	id := e.recording(1, ext)
	block := make(chan struct{})
	e.stt.mu.Lock()
	e.stt.block = block
	e.stt.mu.Unlock()
	(recordingSeam{e.svc}).Queue(e.row(id))
	e.until("the engine", func() bool { return e.stt.running.Load() == 1 })
	e.exec(`UPDATE extensions SET recording_transcripts = 'off' WHERE id = ?`, ext)
	close(block)
	e.until("an empty queue", func() bool { q, _ := e.svc.QueueList(); return len(q) == 0 })
	if s, text := e.recordingState(id); s != recording.TranscriptNone || text != "" {
		t.Fatalf("state %q, transcript %q", s, text)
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
		// A message left in a call flow gets a transcript and no score.
		e.text.mu.Lock()
		e.text.inputs = nil
		e.text.mu.Unlock()
		message := e.recording(sales)
		e.exec(`UPDATE recordings SET reason = ? WHERE id = ?`, recording.ReasonFlowMessage, message)
		if m, sent := e.scoreOf(t, message); m.TranscriptState != recording.TranscriptDone || m.SentimentScore != nil || m.SentimentState != SummaryNone || len(sent) != 0 {
			t.Fatalf("a message of a call flow: %+v, sent %q", m, sent)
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

// A summary that waited, also over a restart, is made only when the
// department still gets summaries and the call may have one. A check that
// cannot be made sends nothing.
func TestAWaitingSummaryIsCheckedAgain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		e := newEnv(t, db, nil)
		sales := e.department("Sales")
		set := e.svc.Settings()
		set.TextGeneration = "fake-text"
		set.SummaryDepartmentIDs = []string{"1"}
		// fake-text is no engine the settings know: set it past Check.
		e.svc.Apply(set)
		e.close()
		off := e.extension("203", 1)
		e.exec(`UPDATE extensions SET recording_transcripts = 'off' WHERE id = ?`, off)
		call := func(dept int64, parties ...int64) string {
			id := e.recording(dept, parties...)
			e.exec(`UPDATE recordings SET transcript = 'from before', transcript_state = 'done' WHERE id = ?`, id)
			return id
		}
		message := func(number string, dept int64) string {
			return fmt.Sprint(e.message(e.box(e.extension(number, dept), dept, voicemail.DeliveryNone), 300, "Please call me back.").ID)
		}
		protected := call(1)
		e.exec(`UPDATE recordings SET no_transcript = 1 WHERE id = ?`, protected)
		wait := []struct{ what, source, id, want string }{
			{"a call", SourceRecording, call(1), SummaryDone},
			{"a call with transcripts off since", SourceRecording, call(1, off), SummaryDone},
			{"a message", SourceVoicemail, message("201", 1), SummaryDone},
			{"a protected call", SourceRecording, protected, SummaryNone},
			{"a call of another department", SourceRecording, call(sales), SummaryNone},
			{"a message of another department", SourceVoicemail, message("301", sales), SummaryNone},
		}
		run := func(want func(string) string, sent int) {
			t.Helper()
			e.text.mu.Lock()
			e.text.inputs = nil
			e.text.mu.Unlock()
			for _, w := range wait {
				if err := setSummary(e.ctx, db, w.source, w.id, SummaryPending, "", "", "", "", time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			state := func(source, id string) (state string) {
				col, _ := sourceColumn(source)
				if err := db.QueryRow(e.ctx, `SELECT summary_state FROM speech_results WHERE `+col+` = ?`, sourceKey(source, id)).Scan(&state); err != nil {
					t.Fatal(err)
				}
				return state
			}
			e.start()
			for _, w := range wait {
				e.until(w.what, func() bool { return state(w.source, w.id) != SummaryPending })
				if got := state(w.source, w.id); got != want(w.want) {
					t.Errorf("%s: %q, want %q", w.what, got, want(w.want))
				}
			}
			e.close()
			if len(e.text.inputs) != sent {
				t.Errorf("the engine got %q, want %d requests", e.text.inputs, sent)
			}
		}
		run(func(want string) string { return want }, 3)

		all := wait
		wait = []struct{ what, source, id, want string }{all[2]}
		e.exec(`ALTER TABLE sites RENAME TO sites_away`)
		if err := e.svc.RequestSummary(e.ctx, wait[0].source, wait[0].id, "1"); err == nil {
			t.Error("a message: a summary was queued without the countries read")
		}
		run(func(string) string { return SummaryFailed }, 0)
		e.exec(`ALTER TABLE sites_away RENAME TO sites`)
		wait = all

		e.exec(`ALTER TABLE calls RENAME TO calls_away`)
		defer e.exec(`ALTER TABLE calls_away RENAME TO calls`)
		for _, w := range wait[:3] {
			if err := e.svc.RequestSummary(e.ctx, w.source, w.id, "1"); err == nil {
				t.Errorf("%s: a summary was queued without the check", w.what)
			}
		}
		wait = wait[:3]
		run(func(string) string { return SummaryFailed }, 0)
	})
}
