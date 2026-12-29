package transcripts

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
	"github.com/neodeskapp/neopbx/neopbx-server/speech/openai"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

const secret = "transcripts-test-secret-of-some-length"

// toneSTT is a speech-to-text engine for tests: it "hears" the pitch of
// a tone, "low" below 600 Hz and "high" above, so a test sees which
// channel a text came from. block, when set, holds every job until it is
// closed.
type toneSTT struct {
	mu      sync.Mutex
	calls   int
	running atomic.Int32
	most    atomic.Int32
	block   chan struct{}
	order   []int64
}

func (f *toneSTT) Transcribe(ctx context.Context, req speech.TranscribeRequest) (speech.Transcript, error) {
	n := f.running.Add(1)
	defer f.running.Add(-1)
	for {
		m := f.most.Load()
		if n <= m || f.most.CompareAndSwap(m, n) {
			break
		}
	}
	f.mu.Lock()
	f.calls++
	f.order = append(f.order, req.DurationMS)
	block := f.block
	f.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return speech.Transcript{}, ctx.Err()
		}
	}
	s, err := audio.ReadWAV(req.WAV, 0)
	if err != nil {
		return speech.Transcript{}, err
	}
	// Zero crossings per second, halved, is the pitch; the first
	// non-silent sample is where speech starts.
	cross, first := 0, -1
	for i := 1; i < len(s.Samples); i++ {
		if first < 0 && math.Abs(s.Samples[i]) > 0.01 {
			first = i
		}
		if (s.Samples[i-1] < 0) != (s.Samples[i] < 0) {
			cross++
		}
	}
	word := "low"
	if float64(cross)/2/s.Duration().Seconds() > 600 {
		word = "high"
	}
	start := int64(first) * 1000 / int64(s.Rate)
	return speech.Transcript{Language: req.Language, Text: word,
		Segments: []speech.Segment{{StartMS: start, EndMS: start + 500, Text: word, Words: []speech.Word{{Text: word, StartMS: start, EndMS: start + 500}}}}}, nil
}

type fakeText struct {
	mu     sync.Mutex
	inputs []string
	// score answers a request for a sentiment score
	score string
}

func (f *fakeText) Generate(ctx context.Context, req speech.GenerateRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, req.System+"|"+req.Input)
	if req.System == sentimentPrompt {
		return f.score, nil
	}
	return "The caller asks for a call back.", nil
}

type mailer struct {
	mu   sync.Mutex
	sent []voicemail.Message
}

func (m *mailer) Queue(ctx context.Context, q store.Querier, b voicemail.Box, msg voicemail.Message, wav []byte, set voicemail.Settings) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, msg)
	return true, nil
}
func (m *mailer) Wake() {}
func (m *mailer) mails() []voicemail.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]voicemail.Message(nil), m.sent...)
}

type env struct {
	t     *testing.T
	ctx   context.Context
	db    *store.DB
	media string
	vm    *voicemail.Service
	rec   *recording.Service
	svc   *Service
	stt   *toneSTT
	text  *fakeText
	mail  *mailer
	stop  context.CancelFunc
	done  chan struct{}
}

// newEnv makes the voicemail and recording services on a real store and
// the speech service with a local engine that hears tones and a text
// engine that writes a fixed summary; the service's engine is the real
// one. edit changes the settings before the service starts.
func newEnv(t *testing.T, db *store.DB, edit func(*speech.Settings)) *env {
	t.Helper()
	e := &env{t: t, ctx: context.Background(), db: db, media: t.TempDir(), stt: &toneSTT{}, text: &fakeText{}, mail: &mailer{}}
	var err error
	if e.vm, err = voicemail.New(voicemail.Options{DB: db, Secret: secret, MediaDir: e.media}); err != nil {
		t.Fatal(err)
	}
	e.vm.SetMailer(e.mail)
	if e.rec, err = recording.New(recording.Options{Store: db, MediaDir: e.media, Secret: secret}); err != nil {
		t.Fatal(err)
	}
	reg := speech.NewRegistry()
	reg.Add(speech.EngineLocal, func(set speech.Settings, role speech.Role) (speech.Engine, error) {
		if role != speech.RoleSpeechToText {
			return speech.Engine{}, speech.ErrUnsupported
		}
		return speech.Engine{Name: speech.EngineLocal, Model: "tone", STT: e.stt}, nil
	})
	reg.Add("fake-text", func(set speech.Settings, role speech.Role) (speech.Engine, error) {
		return speech.Engine{Name: "fake-text", Text: e.text}, nil
	})
	reg.Add(speech.EngineOpenAI, openai.Factory())
	if edit != nil {
		set := speech.DefaultSettings()
		edit(&set)
		e.save(set)
	}
	e.svc, err = New(Options{Store: db, Secret: secret, Dir: t.TempDir(), Voicemail: e.vm, Recording: e.rec, Registry: reg,
		DefaultLanguage: func() string { return "de" }})
	if err != nil {
		t.Fatal(err)
	}
	e.start()
	t.Cleanup(e.close)
	return e
}

func (e *env) start() {
	ctx, cancel := context.WithCancel(context.Background())
	e.stop, e.done = cancel, make(chan struct{})
	go func() {
		defer close(e.done)
		e.svc.Run(ctx)
	}()
}

func (e *env) close() {
	if e.stop != nil {
		e.stop()
		<-e.done
		e.stop = nil
	}
}

func (e *env) save(set speech.Settings) {
	e.t.Helper()
	svc := e.svc
	if svc == nil {
		var err error
		if svc, err = New(Options{Store: e.db, Secret: secret, Dir: e.t.TempDir()}); err != nil {
			e.t.Fatal(err)
		}
	}
	err := e.db.InTx(e.ctx, func(tx *store.Tx) error {
		var err error
		set, err = svc.SaveSettings(e.ctx, tx, set)
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
	if e.svc != nil {
		e.svc.Apply(set)
	}
}

func (e *env) until(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func tone(freq float64, d time.Duration) []int16 {
	n := int(d.Seconds() * 8000)
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(9000 * math.Sin(2*math.Pi*freq*float64(i)/8000))
	}
	return out
}

func (e *env) write(rel string, data []byte) {
	e.t.Helper()
	p := filepath.Join(e.media, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o640); err != nil {
		e.t.Fatal(err)
	}
}

var ids atomic.Int64

// extension makes an extension in a department.
func (e *env) extension(number string, dept int64) int64 {
	e.t.Helper()
	now := store.TimeValue(time.Now())
	id, err := e.db.Insert(e.ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		number, dept, "Ext "+number, now, now)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) department(name string) int64 {
	e.t.Helper()
	now := store.TimeValue(time.Now())
	id, err := e.db.Insert(e.ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES (?, ?, ?)`, name, now, now)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// box makes the box of an extension.
func (e *env) box(ext, dept int64, delivery string) voicemail.Box {
	e.t.Helper()
	now := store.TimeValue(time.Now())
	id, err := e.db.Insert(e.ctx, `INSERT INTO voicemail_boxes (kind, department_id, extension_id, delivery, created_at, updated_at)
		VALUES ('extension', ?, ?, ?, ?, ?)`, dept, ext, delivery, now, now)
	if err != nil {
		e.t.Fatal(err)
	}
	b, err := voicemail.GetBox(e.ctx, e.db, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

// message stores a message of a tone whose mail waits for the
// transcript, as voicemail does with a transcriber that takes it.
func (e *env) message(b voicemail.Box, freq float64, transcript string) voicemail.Message {
	e.t.Helper()
	rel := fmt.Sprintf("voicemail/messages/%d/m%d.wav", b.ID, ids.Add(1))
	e.write(rel, audio.WAVFromPCM(8000, tone(freq, 2*time.Second)))
	status := voicemail.TranscriptPending
	if transcript != "" {
		status = voicemail.TranscriptDone
	}
	id, err := e.db.Insert(e.ctx, `INSERT INTO voicemail_messages (box_id, caller_number, received_at, duration_ms, size_bytes, file,
		transcript, transcript_status, mail_waits) VALUES (?, '+493023125017', ?, 2000, 32044, ?, ?, ?, ?)`,
		b.ID, store.TimeValue(time.Now()), rel, transcript, status, map[bool]int{true: 1, false: 0}[transcript == ""])
	if err != nil {
		e.t.Fatal(err)
	}
	m, err := voicemail.GetMessage(e.ctx, e.db, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return m
}

// recording stores a ready stereo recording: the caller says a low tone
// first, the called party a high one a second later.
func (e *env) recording(dept int64, parties ...int64) string {
	e.t.Helper()
	id := fmt.Sprintf("%016x", ids.Add(1)+0xabc000)
	rel := "recordings/2026/12/" + id + ".wav"
	low := tone(300, time.Second)
	high := append(make([]int16, 8000), tone(1200, time.Second)...)
	e.write(rel, speech.StereoWAV(8000, low, high))
	now := store.TimeValue(time.Now())
	if _, err := e.db.Exec(e.ctx, `INSERT INTO recordings (id, call_id, department_id, direction, from_number, from_name, to_number, to_name,
		reason, started_at, ended_at, duration_ms, state, tracks, channels, stereo, encrypted, file, size_bytes, location, created_at)
		VALUES (?, ?, ?, 'inbound', '+493023125017', 'Clara Caller', '201', 'Anna Agent', 'rule', ?, ?, 2000, 'ready', '[]', 2, 1, 0, ?, 64044, 'local', ?)`,
		id, "call-"+id, dept, now, now, rel, now); err != nil {
		e.t.Fatal(err)
	}
	for _, p := range parties {
		if _, err := e.db.Exec(e.ctx, `INSERT INTO recording_parties (recording_id, extension_id) VALUES (?, ?)`, id, p); err != nil {
			e.t.Fatal(err)
		}
	}
	return id
}

func (e *env) recordingState(id string) (string, string) {
	var state, text string
	if err := e.db.QueryRow(e.ctx, `SELECT transcript_state, transcript FROM recordings WHERE id = ?`, id).Scan(&state, &text); err != nil {
		e.t.Fatal(err)
	}
	return state, text
}

func TestAVoicemailTranscriptIsMadeAndMailed(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	ext := e.extension("201", 1)
	b := e.box(ext, 1, voicemail.DeliveryNotify)
	if !(voicemailSeam{e.svc}).Takes(b) {
		t.Fatal("the default settings with a ready local engine take no voicemail")
	}
	m := e.message(b, 300, "")
	(voicemailSeam{e.svc}).Queue(m, b, "en")
	e.until("the transcript", func() bool {
		got, _ := voicemail.GetMessage(e.ctx, e.db, m.ID)
		return got.TranscriptStatus == voicemail.TranscriptDone
	})
	got, _ := voicemail.GetMessage(e.ctx, e.db, m.ID)
	if got.Transcript != "low" {
		t.Fatalf("transcript %q", got.Transcript)
	}
	sent := e.mail.mails()
	if len(sent) != 1 || sent[0].Transcript != "low" {
		t.Fatalf("mails %+v", sent)
	}
	r, err := e.svc.Result(e.ctx, SourceVoicemail, fmt.Sprint(m.ID))
	if err != nil {
		t.Fatal(err)
	}
	if r.Language != "en" || len(r.Segments) != 1 || r.Segments[0].Words[0].Text != "low" || r.Engine != "local" ||
		r.AudioMS != 2000 || r.TranscribedAt == nil || r.SummaryState != SummaryNone || r.SummaryAvailable {
		t.Fatalf("result %+v", r)
	}
}

func TestAStereoRecordingKeepsWhoSaidWhat(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), func(s *speech.Settings) { s.TranscribeRecordings = true })
	id := e.recording(1)
	row, err := recording.Get(e.ctx, e.db, id)
	if err != nil {
		t.Fatal(err)
	}
	(recordingSeam{e.svc}).Queue(row)
	e.until("the transcript", func() bool { s, _ := e.recordingState(id); return s == recording.TranscriptDone })
	_, text := e.recordingState(id)
	if text != "Clara Caller: low\nAnna Agent: high" {
		t.Fatalf("text %q", text)
	}
	r, err := e.svc.Result(e.ctx, SourceRecording, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Segments) != 2 || r.Segments[0].Channel != 1 || r.Segments[1].Channel != 2 || r.Segments[1].StartMS < 900 {
		t.Fatalf("segments %+v", r.Segments)
	}
	if len(r.Speakers) != 2 || r.Speakers[0].Name != "Clara Caller" || r.Speakers[1].Number != "201" || r.Language != "de" {
		t.Fatalf("result %+v", r)
	}
}

func TestRecordingsAreLeftAloneUntilSwitchedOn(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	id := e.recording(1)
	row, _ := recording.Get(e.ctx, e.db, id)
	(recordingSeam{e.svc}).Queue(row)
	time.Sleep(100 * time.Millisecond)
	if s, _ := e.recordingState(id); s != recording.TranscriptNone {
		t.Fatalf("state %q", s)
	}
	// On request it gets one.
	if err := e.svc.RequestTranscript(e.ctx, SourceRecording, id); err != nil {
		t.Fatal(err)
	}
	e.until("the transcript", func() bool { s, _ := e.recordingState(id); return s == recording.TranscriptDone })
}

func TestSummariesFollowTheDepartments(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	sales := e.department("Sales")
	set := e.svc.Settings()
	set.TextGeneration = "fake-text"
	set.SummarizeVoicemail = true
	set.SummaryDepartmentIDs = []string{fmt.Sprint(sales)}
	// fake-text is no engine the settings know: set it past Check.
	e.svc.Apply(set)
	b1 := e.box(e.extension("201", 1), 1, voicemail.DeliveryNone)
	b2 := e.box(e.extension("301", sales), sales, voicemail.DeliveryNone)
	m1, m2 := e.message(b1, 300, ""), e.message(b2, 300, "")
	(voicemailSeam{e.svc}).Queue(m1, b1, "")
	(voicemailSeam{e.svc}).Queue(m2, b2, "")
	e.until("the summary", func() bool {
		r, _ := e.svc.Result(e.ctx, SourceVoicemail, fmt.Sprint(m2.ID))
		return r.SummaryState == SummaryDone
	})
	r1, _ := e.svc.Result(e.ctx, SourceVoicemail, fmt.Sprint(m1.ID))
	r2, _ := e.svc.Result(e.ctx, SourceVoicemail, fmt.Sprint(m2.ID))
	if r1.SummaryState != SummaryNone || r1.SummaryAvailable {
		t.Fatalf("a department without summaries got one: %+v", r1)
	}
	if r2.Summary != "The caller asks for a call back." || !r2.SummaryAvailable || r2.Language != "de" {
		t.Fatalf("summary %+v", r2)
	}
	e.text.mu.Lock()
	input := e.text.inputs[0]
	e.text.mu.Unlock()
	if !strings.HasPrefix(input, DefaultSummaryPrompt+"|") || !strings.HasSuffix(input, "low") {
		t.Fatalf("the engine got %q", input)
	}
	if err := e.svc.RequestSummary(e.ctx, SourceVoicemail, fmt.Sprint(m1.ID), "1"); err != ErrDepartment {
		t.Fatalf("a summary in a department without them: %v", err)
	}
}

// TestAQuickSummaryIsNotLeftPending: an engine that answers at once
// finishes the job right after it is queued; the summary's pending state
// is written before that, never over the result.
func TestAQuickSummaryIsNotLeftPending(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	set := e.svc.Settings()
	set.TextGeneration = "fake-text"
	set.SummaryDepartmentIDs = []string{"1"}
	// fake-text is no engine the settings know: set it past Check.
	e.svc.Apply(set)
	b := e.box(e.extension("201", 1), 1, voicemail.DeliveryNone)
	m := e.message(b, 300, "Please call me back.")
	id := fmt.Sprint(m.ID)
	for i := range 200 {
		if err := e.svc.RequestSummary(e.ctx, SourceVoicemail, id, "1"); err != nil {
			t.Fatal(err)
		}
		e.until("an empty queue", func() bool {
			q, _ := e.svc.QueueList()
			return len(q) == 0
		})
		result, err := e.svc.Result(e.ctx, SourceVoicemail, id)
		if err != nil {
			t.Fatal(err)
		}
		if result.SummaryState != SummaryDone {
			t.Fatalf("request %d: the summary stayed %q after its job ran", i, result.SummaryState)
		}
	}
}

// TestNothingLeavesTheServerWithTheServiceOff: with every role off or
// local, no request reaches the service an admin configured, whatever
// the server does; set to the service, the same work reaches it.
func TestNothingLeavesTheServerWithTheServiceOff(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"summary"}}],"text":"x"}`))
	}))
	defer srv.Close()
	e := newEnv(t, storetest.Migrated(t), func(s *speech.Settings) {
		s.Transcription = speech.EngineLocal
		s.TranscribeRecordings = true
		s.TextGeneration = speech.EngineOff
		s.TextToSpeech = speech.EngineOff
		s.SummarizeVoicemail, s.SummarizeRecordings = true, true
		s.SummaryDepartmentIDs = []string{"1"}
		s.Service = speech.ServiceSettings{BaseURL: srv.URL + "/v1", APIKey: "sk-test", SpeechModel: "whisper-1",
			TextModel: "gpt-4o-mini", VoiceModel: "tts-1", AllowPrivate: true}
	})
	b := e.box(e.extension("201", 1), 1, voicemail.DeliveryNone)
	m := e.message(b, 300, "")
	(voicemailSeam{e.svc}).Queue(m, b, "")
	id := e.recording(1)
	row, _ := recording.Get(e.ctx, e.db, id)
	(recordingSeam{e.svc}).Queue(row)
	e.until("both transcripts", func() bool {
		got, _ := voicemail.GetMessage(e.ctx, e.db, m.ID)
		s, _ := e.recordingState(id)
		return got.TranscriptStatus == voicemail.TranscriptDone && s == recording.TranscriptDone
	})
	if err := e.svc.RequestSummary(e.ctx, SourceRecording, id, "1"); err != ErrNotReady {
		t.Fatalf("a summary with text generation off: %v", err)
	}
	if _, err := e.svc.Speak(e.ctx, "Hallo", "de"); err != ErrNotReady {
		t.Fatalf("speech with text to speech off: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := hits.Load(); n != 0 {
		t.Fatalf("%d requests reached the service while it was off", n)
	}
	// The same summary with text generation on the service reaches it.
	set := e.svc.Settings()
	set.TextGeneration = speech.EngineOpenAI
	e.save(set)
	if err := e.svc.RequestSummary(e.ctx, SourceRecording, id, "1"); err != nil {
		t.Fatal(err)
	}
	e.until("the summary", func() bool {
		r, _ := e.svc.Result(e.ctx, SourceRecording, id)
		return r.SummaryState == SummaryDone
	})
	if hits.Load() == 0 {
		t.Fatal("the summary did not reach the service")
	}
}

func TestTheQueueRunsOneJobAtATimeVoicemailFirst(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), func(s *speech.Settings) { s.TranscribeRecordings = true })
	e.stt.block = make(chan struct{})
	b := e.box(e.extension("201", 1), 1, voicemail.DeliveryNone)
	rec1 := e.recording(1)
	row, _ := recording.Get(e.ctx, e.db, rec1)
	(recordingSeam{e.svc}).Queue(row)
	e.until("the first job", func() bool { return e.stt.running.Load() == 1 })
	// While the recording runs, another recording and a message wait;
	// the message goes first.
	rec2 := e.recording(1)
	row2, _ := recording.Get(e.ctx, e.db, rec2)
	(recordingSeam{e.svc}).Queue(row2)
	m := e.message(b, 300, "")
	(voicemailSeam{e.svc}).Queue(m, b, "")
	list, _ := e.svc.QueueList()
	if len(list) != 3 || !list[0].Running || list[1].Source != SourceVoicemail || list[2].SourceID != rec2 {
		t.Fatalf("queue %+v", list)
	}
	close(e.stt.block)
	e.until("every job", func() bool { s, _ := e.recordingState(rec2); return s == recording.TranscriptDone })
	if most := e.stt.most.Load(); most != 1 {
		t.Fatalf("%d jobs ran at once", most)
	}
	// The order of the work: the first recording's two channels, the
	// message, then the second recording.
	e.stt.mu.Lock()
	order := append([]int64(nil), e.stt.order...)
	e.stt.mu.Unlock()
	if len(order) != 5 || order[2] != 2000 {
		t.Fatalf("order of the audio lengths %v", order)
	}
}

func TestUnfinishedWorkIsPickedUpAfterARestart(t *testing.T) {
	db := storetest.Migrated(t)
	e := newEnv(t, db, nil)
	b := e.box(e.extension("201", 1), 1, voicemail.DeliveryNotify)
	// The box speaks English on a German server: the transcript after
	// the restart still expects the box's language.
	if _, err := e.db.Exec(e.ctx, `UPDATE voicemail_boxes SET language = 'en' WHERE id = ?`, b.ID); err != nil {
		t.Fatal(err)
	}
	e.close()
	// A message stored while no speech service ran.
	m := e.message(b, 300, "")
	e.start()
	e.until("the transcript", func() bool {
		got, _ := voicemail.GetMessage(e.ctx, e.db, m.ID)
		return got.TranscriptStatus == voicemail.TranscriptDone
	})
	if len(e.mail.mails()) != 1 {
		t.Fatal("the mail that waited was not sent")
	}
	r, err := e.svc.Result(e.ctx, SourceVoicemail, fmt.Sprint(m.ID))
	if err != nil {
		t.Fatal(err)
	}
	if r.Language != "en" {
		t.Fatalf("the transcript after the restart expected %q, want the box's en", r.Language)
	}
}

func TestAMessageGoesWithoutTranscriptWhenTheEngineIsGone(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	b := e.box(e.extension("201", 1), 1, voicemail.DeliveryNotify)
	set := e.svc.Settings()
	set.Transcription = speech.EngineOff
	e.save(set)
	m := e.message(b, 300, "")
	(voicemailSeam{e.svc}).Queue(m, b, "")
	e.until("the mail", func() bool {
		got, _ := voicemail.GetMessage(e.ctx, e.db, m.ID)
		return len(e.mail.mails()) == 1 && got.TranscriptStatus != voicemail.TranscriptPending
	})
	got, _ := voicemail.GetMessage(e.ctx, e.db, m.ID)
	if got.TranscriptStatus != voicemail.TranscriptNone || e.mail.mails()[0].Transcript != "" {
		t.Fatalf("message %+v", got)
	}
}

func TestTheKeyIsSealed(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	set := e.svc.Settings()
	set.Service = speech.ServiceSettings{BaseURL: "https://api.example.org/v1", APIKey: "sk-very-secret-value", SpeechModel: "whisper-1"}
	set.Transcription = speech.EngineOpenAI
	e.save(set)
	var raw string
	if err := e.db.QueryRow(e.ctx, `SELECT value FROM server_config WHERE key = ?`, speech.SettingsKey).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "sk-very-secret-value") {
		t.Fatal("the key is in the store in plain text")
	}
	again, err := New(Options{Store: e.db, Secret: secret, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if again.Settings().Service.APIKey != "sk-very-secret-value" {
		t.Fatal("the key does not come back")
	}
	other, err := New(Options{Store: e.db, Secret: "another-secret-of-enough-length-1234", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if other.Settings().Service.APIKey != "" {
		t.Fatal("another server secret opens the key")
	}
}

// TestTranscriptsGoWithWhatTheyWereMadeOf: deleting a message or a
// recording deletes its transcript, segments and summary.
func TestTranscriptsGoWithWhatTheyWereMadeOf(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		e := newEnv(t, db, func(s *speech.Settings) { s.TranscribeRecordings = true })
		b := e.box(e.extension("201", 1), 1, voicemail.DeliveryNone)
		m := e.message(b, 300, "")
		(voicemailSeam{e.svc}).Queue(m, b, "")
		id := e.recording(1)
		if err := e.svc.RequestTranscript(e.ctx, SourceRecording, id); err != nil {
			t.Fatal(err)
		}
		count := func() int {
			var n int
			if err := db.QueryRow(e.ctx, `SELECT COUNT(*) FROM speech_results`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		e.until("both results", func() bool { return count() == 2 })
		if err := e.db.InTx(e.ctx, func(tx *store.Tx) error {
			_, err := voicemail.DeleteMessage(e.ctx, tx, m)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		row, err := recording.Get(e.ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if gone, err := recording.Delete(e.ctx, db, row); err != nil || !gone {
			t.Fatal(gone, err)
		}
		if n := count(); n != 0 {
			t.Fatalf("%d results outlived their message and recording", n)
		}
	})
}

func TestSearchKeepsToWhatThePersonMaySee(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		e := newEnv(t, db, nil)
		sales := e.department("Sales")
		anna := e.extension("201", 1)
		ben := e.extension("301", sales)
		bAnna := e.box(anna, 1, voicemail.DeliveryNone)
		bBen := e.box(ben, sales, voicemail.DeliveryNone)
		mA := e.message(bAnna, 300, "Please send the invoice for order 4711.")
		mB := e.message(bBen, 300, "The invoice is wrong, call me back.")
		r1 := e.recording(1, anna)
		r2 := e.recording(sales, ben)
		for id, text := range map[string]string{r1: "Anna: the invoice came today", r2: "Ben: no invoice here"} {
			if err := recording.SaveTranscript(e.ctx, db, id, recording.TranscriptDone, text); err != nil {
				t.Fatal(err)
			}
		}
		if err := setSummary(e.ctx, db, SourceRecording, r2, SummaryDone, "Customer wants a refund.", "x", "y", "", time.Now()); err != nil {
			t.Fatal(err)
		}
		find := func(sc Scope, q, source string) string {
			hits, total, err := e.svc.Search(e.ctx, sc, SearchQuery{Text: q, Source: source, Limit: 50})
			if err != nil {
				t.Fatal(err)
			}
			if total != len(hits) {
				t.Fatalf("total %d for %d hits", total, len(hits))
			}
			var out []string
			for _, h := range hits {
				out = append(out, h.Source+":"+h.SourceID)
				if !strings.Contains(strings.ToLower(h.Snippet), strings.ToLower(q)) {
					t.Errorf("snippet %q lacks %q", h.Snippet, q)
				}
			}
			sort.Strings(out)
			return strings.Join(out, ",")
		}
		set := func(items ...string) string { sort.Strings(items); return strings.Join(items, ",") }
		vm := func(m voicemail.Message) string { return "voicemail:" + fmt.Sprint(m.ID) }
		// Anna sees her own box and her own recording only.
		own := Scope{OwnExtension: anna, Own: calling.Own{Held: []calling.Held{{ExtensionID: anna}}}}
		if got, want := find(own, "INVOICE", ""), set(vm(mA), "recording:"+r1); got != want {
			t.Fatalf("Anna finds %s, want %s", got, want)
		}
		// A manager of sales sees sales' box and recording.
		mgr := Scope{RecordingCond: "r.department_id = ?", RecordingArgs: []any{sales}, VoicemailCond: "b.department_id = ?", VoicemailArgs: []any{sales}}
		if got, want := find(mgr, "invoice", ""), set(vm(mB), "recording:"+r2); got != want {
			t.Fatalf("the sales manager finds %s, want %s", got, want)
		}
		if got := find(mgr, "refund", SourceRecording); got != "recording:"+r2 {
			t.Fatalf("the summary is not searched: %v", got)
		}
		if got := find(mgr, "invoice", SourceVoicemail); got != vm(mB) {
			t.Fatalf("voicemail only: %v", got)
		}
		if got := find(Scope{}, "invoice", ""); got != "" {
			t.Fatalf("someone without rights finds %v", got)
		}
		if _, _, err := e.svc.Search(e.ctx, own, SearchQuery{Text: "a"}); err != ErrQuery {
			t.Fatalf("a one-letter search: %v", err)
		}
	})
}

func TestSnippet(t *testing.T) {
	text := strings.Repeat("word ", 100) + "the needle is here " + strings.Repeat("more ", 100)
	s := snippet(text, "NEEDLE")
	if !strings.HasPrefix(s, "…") || !strings.HasSuffix(s, "…") || !strings.Contains(s, "needle") || len([]rune(s)) > 220 {
		t.Fatalf("snippet %q", s)
	}
	// The cut falls between words.
	long := strings.Repeat("abcdefghij ", 20) + "needle " + strings.Repeat("klmnopqrst ", 30)
	cut := strings.Trim(snippet(long, "needle"), "…")
	for _, w := range strings.Fields(cut) {
		if w != "abcdefghij" && w != "needle" && w != "klmnopqrst" {
			t.Fatalf("snippet %q cuts the word %q", cut, w)
		}
	}
	if snippet("short text", "short") != "short text" {
		t.Fatal("a short text is cut")
	}
}

// A request for a job that already waits queues nothing more, and says so.
func TestAskingAgainForAWaitingJobAddsNothing(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	e.close()
	id := e.recording(1)
	for i, want := range []bool{true, false} {
		added, err := e.svc.AskTranscript(e.ctx, SourceRecording, id)
		if err != nil || added != want {
			t.Fatalf("request %d: added %v, %v; want %v", i+1, added, err, want)
		}
	}
	if pending, _ := e.svc.QueueList(); len(pending) != 1 {
		t.Fatalf("%d jobs wait, want one", len(pending))
	}
}

// A database that does not take the request is no full queue.
func TestARequestTheDatabaseRefusesSaysSo(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	e.close()
	id := e.recording(1)
	if _, err := e.db.Exec(e.ctx, `CREATE TRIGGER no_state BEFORE UPDATE OF transcript_state ON recordings BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AskTranscript(e.ctx, SourceRecording, id); err == nil || errors.Is(err, ErrQueueFull) {
		t.Fatalf("answered %v", err)
	}
}

func TestSearchTakesWildcardsAsTheyAreTyped(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		e := newEnv(t, db, nil)
		b := e.box(e.extension("201", 1), 1, voicemail.DeliveryNone)
		e.message(b, 300, "It is order4711.")
		want := e.message(b, 300, `Order_4711 is 50% off, see C:\\offers.`)
		for q, found := range map[string]bool{"order_4711": true, "50%": true, `c:\\o`: true, "%%": false, "__": false} {
			hits, total, err := e.svc.Search(e.ctx, Scope{VoicemailCond: "1=1"}, SearchQuery{Text: q})
			if err != nil {
				t.Fatal(err)
			}
			if ok := total == 1 && len(hits) == 1 && hits[0].SourceID == fmt.Sprint(want.ID); ok != found || !found && total != 0 {
				t.Errorf("%q finds %+v", q, hits)
			}
		}
	})
}
