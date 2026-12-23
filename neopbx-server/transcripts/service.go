// Package transcripts puts the speech engines (package speech) to work:
// transcripts of voicemail messages and call recordings, with a channel
// per party for stereo recordings, summaries through text generation,
// search over transcripts, and the job queue that runs all of it without
// taking the CPU from calls. It implements the transcript seams of
// packages voicemail and recording.
//
// Nothing leaves the server unless an admin set a role to the
// OpenAI-compatible service: the registry makes that engine only for such
// a role (speech.Registry.Engine), and the tests check that with every
// role off or local no connection is tried.
package transcripts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
	"github.com/neodeskapp/neopbx/neopbx-server/speech/openai"
	"github.com/neodeskapp/neopbx/neopbx-server/speech/whisper"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// MaxQueue is how many jobs wait at most; more are refused (a recording
// keeps no transcript, a voicemail message gets its mail without one).
const MaxQueue = 500

// Options are what a Service is made of. Store and Dir are required.
type Options struct {
	Store *store.DB
	// Secret is the server secret, which seals the service's key.
	Secret string
	// Dir is the speech folder: the local engine and its models.
	Dir string
	// Self is the server's binary, which starts the local engine with
	// its limits. Empty takes os.Executable.
	Self string
	// Voicemail and Recording are the parts whose transcripts this
	// service makes; nil leaves that part out.
	Voicemail *voicemail.Service
	Recording *recording.Service
	// Registry makes the engines; nil makes the standard one with the
	// local engine and the service's engine.
	Registry *speech.Registry
	// Download is the client that fetches the local engine and models;
	// nil makes one.
	Download *http.Client
	// DefaultLanguage is the server's language, for recordings when the
	// settings name none.
	DefaultLanguage func() string
	Now             func() time.Time
	Logger          *slog.Logger
}

// Service runs the speech features.
type Service struct {
	o            Options
	sealer       *auth.Sealer
	recordingKey *recording.Key
	reg          *speech.Registry
	log          *slog.Logger

	settings atomic.Pointer[speech.Settings]

	mu      sync.Mutex
	queue   []*job
	running map[string]*job
	wake    chan struct{}
	last    []Done
	install InstallState
	started bool
}

// job is one piece of work.
type job struct {
	Kind     string `json:"kind"` // transcript, summary or sentiment
	Source   string `json:"source"`
	SourceID string `json:"source_id"`
	// Language is what to expect, "" to detect.
	Language  string     `json:"language"`
	Priority  int        `json:"-"`
	QueuedAt  httpx.Time `json:"queued_at"`
	StartedAt *httpx.Time
	// Auto: nobody asked for it, so it follows the server's setting also
	// when that changes before the job runs.
	Auto bool `json:"-"`
	// later is when a job put back may run, zero for now.
	later time.Time
}

// callWait is how long a transcript waits before it looks again whether
// its call is over.
const callWait = 10 * time.Second

func (j *job) key() string { return j.Kind + ":" + j.Source + ":" + j.SourceID }

// The kinds of jobs.
const (
	JobTranscript = "transcript"
	JobSummary    = "summary"
)

// Done is a finished job, for the console's list of the last ones.
type Done struct {
	Kind       string     `json:"kind"`
	Source     string     `json:"source"`
	SourceID   string     `json:"source_id"`
	Engine     string     `json:"engine"`
	OK         bool       `json:"ok"`
	Error      string     `json:"error"`
	DurationMS int64      `json:"duration_ms"`
	FinishedAt httpx.Time `json:"finished_at"`
}

// New makes the service. Run starts its work.
func New(o Options) (*Service, error) {
	if o.Store == nil || o.Dir == "" {
		return nil, errors.New("transcripts: Store and Dir are required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Self == "" {
		o.Self, _ = os.Executable()
	}
	if o.Download == nil {
		o.Download = &http.Client{Timeout: 2 * time.Hour}
	}
	sealer, err := auth.NewSealerFor(o.Secret, "speech-service-key")
	if err != nil {
		return nil, err
	}
	key, err := recording.NewKey(o.Secret)
	if err != nil {
		return nil, err
	}
	s := &Service{o: o, sealer: sealer, recordingKey: key, reg: o.Registry, log: o.Logger.With("part", "speech"),
		running: map[string]*job{}, wake: make(chan struct{}, 1)}
	if s.reg == nil {
		s.reg = speech.NewRegistry()
		s.reg.Add(speech.EngineLocal, whisper.Factory(o.Dir, o.Self))
		s.reg.Add(speech.EngineOpenAI, openai.Factory())
	}
	set, err := s.load(context.Background())
	if err != nil {
		return nil, err
	}
	s.settings.Store(&set)
	if o.Voicemail != nil {
		o.Voicemail.SetTranscriber(voicemailSeam{s})
	}
	if o.Recording != nil {
		o.Recording.SetTranscriber(recordingSeam{s})
	}
	return s, nil
}

// Dir is the speech folder.
func (s *Service) Dir() string { return s.o.Dir }

// Registry is the engines' registry.
func (s *Service) Registry() *speech.Registry { return s.reg }

// stored is the settings as the store keeps them: the key sealed.
type stored struct {
	speech.Settings
	SealedKey string `json:"sealed_api_key"`
}

func (s *Service) load(ctx context.Context) (speech.Settings, error) {
	var raw string
	err := s.o.Store.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, speech.SettingsKey).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return speech.DefaultSettings(), nil
		}
		return speech.Settings{}, err
	}
	var st stored
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		s.log.Warn("the saved speech settings do not read; using the defaults", "err", err)
		return speech.DefaultSettings(), nil
	}
	set, err := st.Settings.Check()
	if err != nil {
		s.log.Warn("the saved speech settings are not valid; using the defaults", "err", err)
		return speech.DefaultSettings(), nil
	}
	set.Service.APIKey = ""
	if st.SealedKey != "" {
		key, err := s.sealer.Open(st.SealedKey)
		if err != nil {
			s.log.Warn("the service's key cannot be opened with this server secret")
		} else {
			set.Service.APIKey = key
		}
	}
	return set, nil
}

// Settings are the current settings, with the key.
func (s *Service) Settings() speech.Settings {
	return *s.settings.Load()
}

// SaveSettings checks and saves settings in the transaction; they apply
// once the transaction is committed and Apply is called.
func (s *Service) SaveSettings(ctx context.Context, tx *store.Tx, set speech.Settings) (speech.Settings, error) {
	set, err := set.Check()
	if err != nil {
		return set, err
	}
	st := stored{Settings: set}
	if set.Service.APIKey != "" {
		if st.SealedKey, err = s.sealer.Seal(set.Service.APIKey); err != nil {
			return set, err
		}
	}
	st.Settings.Service.APIKey = ""
	raw, err := json.Marshal(st)
	if err != nil {
		return set, err
	}
	err = store.PutConfig(ctx, tx, speech.SettingsKey, string(raw), s.o.Now())
	return set, err
}

// Apply makes saved settings the current ones.
func (s *Service) Apply(set speech.Settings) {
	s.settings.Store(&set)
	s.kick()
}

// Reload reads the settings from the store again (after a restore).
func (s *Service) Reload(ctx context.Context) error {
	set, err := s.load(ctx)
	if err != nil {
		return err
	}
	s.Apply(set)
	return nil
}

// Engine makes the engine of a role with the current settings.
func (s *Service) Engine(role speech.Role) (speech.Engine, error) {
	return s.reg.Engine(s.Settings(), role)
}

// Ready reports whether a role has an engine that can run now.
func (s *Service) Ready(role speech.Role) bool {
	_, err := s.Engine(role)
	return err == nil
}

func (s *Service) kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// add puts a job into the queue unless the same one waits or runs. It
// reports whether the job is queued now.
func (s *Service) add(j *job) bool {
	ok, _, _ := s.addMarked(j, nil)
	return ok
}

// addMarked is add that first runs mark, which writes the source's
// pending state, when the job is new and fits. mark runs under the
// queue's lock, so the job cannot start, and write its result, before
// the pending state is stored. A failing mark queues nothing.
func (s *Service) addMarked(j *job, mark func() error) (ok, added bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.running[j.key()]; ok {
		return true, false, nil
	}
	for _, q := range s.queue {
		if q.key() == j.key() {
			return true, false, nil
		}
	}
	if len(s.queue) >= MaxQueue {
		return false, false, nil
	}
	if mark != nil {
		if err := mark(); err != nil {
			return false, false, err
		}
	}
	j.QueuedAt = httpx.TimeOf(s.o.Now())
	s.queue = append(s.queue, j)
	// Voicemail first (a mail waits), then recordings, then summaries;
	// inside one kind, the oldest first.
	sort.SliceStable(s.queue, func(a, b int) bool { return s.queue[a].Priority < s.queue[b].Priority })
	s.kick()
	return true, true, nil
}

// next takes the first job, when fewer than the settings' jobs run.
func (s *Service) next() *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.running) >= s.Settings().Local.MaxJobs {
		return nil
	}
	now := time.Now()
	i := slices.IndexFunc(s.queue, func(j *job) bool { return !j.later.After(now) })
	if i < 0 {
		return nil
	}
	j := s.queue[i]
	s.queue = slices.Delete(s.queue, i, i+1)
	at := httpx.TimeOf(s.o.Now())
	j.StartedAt = &at
	s.running[j.key()] = j
	return j
}

// putBack returns a running job to the queue, to run again after wait.
func (s *Service) putBack(j *job, wait time.Duration) {
	s.mu.Lock()
	delete(s.running, j.key())
	j.StartedAt, j.later = nil, time.Now().Add(wait)
	s.queue = append(s.queue, j)
	sort.SliceStable(s.queue, func(a, b int) bool { return s.queue[a].Priority < s.queue[b].Priority })
	s.mu.Unlock()
	time.AfterFunc(wait, s.kick)
	s.kick()
}

func (s *Service) finish(j *job, d Done) {
	s.mu.Lock()
	delete(s.running, j.key())
	s.last = append([]Done{d}, s.last...)
	if len(s.last) > 20 {
		s.last = s.last[:20]
	}
	s.mu.Unlock()
	s.kick()
}

// Run runs the queue until ctx ends: first the jobs a stopped server
// left, then what comes.
func (s *Service) Run(ctx context.Context) {
	s.mu.Lock()
	s.started = true
	s.mu.Unlock()
	if err := s.recover(ctx); err != nil {
		s.log.Warn("could not pick up the unfinished speech jobs", "err", err)
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() {
		for {
			err := s.recordingKey.ProtectExisting(ctx, s.o.Store, s.log)
			if err == nil || ctx.Err() != nil {
				return
			}
			if errors.Is(err, storage.ErrStalled) {
				s.log.Warn("protecting existing recording transcripts makes no progress, as something else keeps changing them; if a server of an older release still runs on this database, stop it. Retrying in a minute from the last checkpoint", "err", err)
			} else {
				s.log.Warn("could not protect existing recording transcripts; retrying in a minute", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Minute):
			}
		}
	})
	for {
		for {
			j := s.next()
			if j == nil {
				break
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				s.run(ctx, j)
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-time.After(time.Minute):
		}
	}
}

// recover queues what a stopped server left: messages and recordings
// whose transcript was asked for, and summaries.
func (s *Service) recover(ctx context.Context) error {
	if s.o.Voicemail != nil {
		list, err := voicemail.PendingTranscripts(ctx, s.o.Store, MaxQueue)
		if err != nil {
			return err
		}
		for _, m := range list {
			b, err := voicemail.GetBox(ctx, s.o.Store, m.BoxID)
			if err != nil {
				continue
			}
			s.queueVoicemail(m, b, b.Language)
		}
	}
	if s.o.Recording != nil {
		rows, err := s.o.Store.Query(ctx, `SELECT id, transcript_auto FROM recordings WHERE transcript_state = ? ORDER BY started_at LIMIT ?`,
			recording.TranscriptPending, MaxQueue)
		if err != nil {
			return err
		}
		var jobs []*job
		for rows.Next() {
			var id string
			var auto int
			if err := rows.Scan(&id, &auto); err == nil {
				jobs = append(jobs, &job{Kind: JobTranscript, Source: SourceRecording, SourceID: id, Priority: 1, Auto: auto == 1})
			}
		}
		rows.Close()
		for _, j := range jobs {
			s.add(j)
		}
	}
	list, err := pendingSummaries(ctx, s.o.Store)
	if err != nil {
		return err
	}
	for _, p := range list {
		s.add(&job{Kind: JobSummary, Source: p[0], SourceID: p[1], Priority: 2})
	}
	scores, err := pendingScores(ctx, s.o.Store)
	if err != nil {
		return err
	}
	for _, id := range scores {
		s.add(&job{Kind: JobSentiment, Source: SourceRecording, SourceID: id, Priority: 2})
	}
	return nil
}

// QueueItem is a job as the status lists it.
type QueueItem struct {
	Kind      string      `json:"kind"`
	Source    string      `json:"source"`
	SourceID  string      `json:"source_id"`
	Running   bool        `json:"running"`
	QueuedAt  httpx.Time  `json:"queued_at"`
	StartedAt *httpx.Time `json:"started_at"`
}

// Queue lists the running jobs, then the waiting ones in order.
func (s *Service) QueueList() ([]QueueItem, []Done) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []QueueItem{}
	run := make([]*job, 0, len(s.running))
	for _, j := range s.running {
		run = append(run, j)
	}
	sort.Slice(run, func(a, b int) bool { return run[a].QueuedAt.Before(run[b].QueuedAt.Time) })
	for _, j := range run {
		out = append(out, QueueItem{Kind: j.Kind, Source: j.Source, SourceID: j.SourceID, Running: true, QueuedAt: j.QueuedAt, StartedAt: j.StartedAt})
	}
	for _, j := range s.queue {
		out = append(out, QueueItem{Kind: j.Kind, Source: j.Source, SourceID: j.SourceID, QueuedAt: j.QueuedAt})
	}
	return out, append([]Done{}, s.last...)
}

// Speed is the CPU time the local engine took on this server for the
// audio of its last jobs, as a factor (0.5 is half the audio's length),
// and how many jobs that is; 0 and 0 before the first.
func (s *Service) Speed(ctx context.Context) (float64, int, error) {
	return speed(ctx, s.o.Store)
}

// errReason is the stable word the API stores for why a job failed.
func errReason(err error) string {
	switch {
	case errors.Is(err, speech.ErrBudget):
		return "time_budget"
	case errors.Is(err, speech.ErrTooLong):
		return "too_long"
	case errors.Is(err, speech.ErrTooLarge):
		return "too_large"
	case errors.Is(err, speech.ErrAudio):
		return "audio"
	case errors.Is(err, speech.ErrNotReady), errors.Is(err, speech.ErrOff), errors.Is(err, speech.ErrUnsupported):
		return "engine_not_ready"
	case errors.Is(err, openai.ErrService):
		return "service_refused"
	case errors.Is(err, errScore):
		return "no_score"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "engine_failed"
}

// tempDir is where jobs keep their files; it is emptied at the start.
func (s *Service) tempDir() string { return filepath.Join(s.o.Dir, "tmp") }

// CleanTemp removes what jobs of a stopped server left.
func (s *Service) CleanTemp() {
	_ = os.RemoveAll(s.tempDir())
}

func label(p recording.CallParty, fallback string) string {
	switch {
	case strings.TrimSpace(p.Name) != "":
		return strings.TrimSpace(p.Name)
	case p.Number != "":
		return p.Number
	}
	return fallback
}

// String names the service in logs.
func (s *Service) String() string {
	return fmt.Sprintf("speech (%s)", s.Settings())
}
