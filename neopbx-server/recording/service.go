package recording

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
)

// Dir is the folder of the recordings in the media folder.
const Dir = "recordings"

// Event types the service publishes on the bus. Data: "call_id" and
// "recording_id"; the storage events carry "reason".
const (
	EventStarted      events.Type = "recording.started"
	EventStopped      events.Type = "recording.stopped"
	EventPaused       events.Type = "recording.paused"
	EventResumed      events.Type = "recording.resumed"
	EventObjected     events.Type = "recording.objected"
	EventReady        events.Type = "recording.ready"
	EventStorageFull  events.Type = "recording.storage_full"
	EventStorageFixed events.Type = "recording.storage_ok"
)

// Transcriber makes the transcripts of finished recordings. The speech
// part (package transcripts) sets one with SetTranscriber; until then
// recordings keep the transcript state "none".
type Transcriber interface {
	// Queue is told about a recording that is ready. The speech part
	// decides whether it gets a transcript, reads its audio with Open and
	// stores the result with SaveTranscript.
	Queue(rec Row)
}

// The states of a recording's transcript.
const (
	TranscriptNone    = "none"
	TranscriptPending = "pending"
	TranscriptDone    = "done"
	TranscriptFailed  = "failed"
)

// SaveTranscript stores the state and the text of a recording's
// transcript.
func SaveTranscript(ctx context.Context, q store.Querier, id, state, text string) error {
	_, err := q.Exec(ctx, `UPDATE recordings SET transcript_state = ?, transcript = ? WHERE id = ?`, state, text, id)
	return err
}

// Transcript reads a recording's transcript text.
func Transcript(ctx context.Context, q store.Querier, id string, key *Key) (string, bool, error) {
	var text string
	var encrypted int
	var progress storage.Progress
	if err := q.QueryRow(ctx, `SELECT transcript, encrypted, COALESCE((SELECT value FROM server_config WHERE key = ?), '')
		FROM recordings WHERE id = ?`, storage.ProgressSetting, id).Scan(&text, &encrypted, &progress); err != nil {
		return "", false, err
	}
	if encrypted == 0 {
		return text, false, nil
	}
	if key == nil {
		return "", true, ErrDecrypt
	}
	plain, err := key.ReadSpeech(progress, id, "transcript", text)
	return plain, true, err
}

// Options are what a Service is made of. Store and MediaDir are required.
type Options struct {
	Store    *store.DB
	MediaDir string
	// DataDir is the server's data folder, where recordings wait while the
	// drive with the others is away; "" is MediaDir.
	DataDir string
	// SpoolDir is Asterisk's spool folder, "" when the server does not see it: a
	// track's file there says when Asterisk ended it (overOf).
	SpoolDir string
	// Secret is the server secret, for encrypted recordings.
	Secret string
	// Library speaks the notices in Language (the server's default
	// language); Notice, when set, resolves them instead (tests).
	Library  *prompts.Library
	Language func() string
	Notice   func(key, objectionKey string) ([]string, error)
	Bus      *events.Bus
	// Alert is told when the storage became full, and again a day later
	// while it stays full, and when it is fine again.
	Alert func(ctx context.Context, full bool, st StorageStatus)
	// Target opens the settings of a backup target, for the archive.
	Target func(ctx context.Context, id int64) (target.Settings, error)
	// TakesCopies answers why a backup target gets no new copies, such as
	// one that is switched off. What is there already still plays and goes
	// through Target; nil lets every target take them.
	TakesCopies func(ctx context.Context, id int64) error
	// TargetOptions are the archive's dialer options.
	TargetOptions target.Options
	// QueuesOf names the queues a call went through, for queue rules;
	// nil reads them from the journal's queue segments (QueuesInJournal).
	QueuesOf func(engine.CallRecord) []string
	Now      func() time.Time
	Logger   *slog.Logger
}

// Service records calls: it gives the engine a recorder for every
// answered call, keeps the rules and settings the recorders read, turns
// Asterisk's recordings into files of the media folder and keeps an eye on
// the storage.
type Service struct {
	o        Options
	key      *Key
	queuesOf func(engine.CallRecord) []string
	log      *slog.Logger

	rulesV    atomic.Pointer[[]Rule]
	settingsV atomic.Pointer[Settings]
	full      atomic.Bool
	dirty     atomic.Bool
	lag       refresh.Lag
	port      atomic.Pointer[portBox]
	fileTime  atomic.Pointer[func() bool]

	mu    sync.Mutex
	queue []any
	// unwritten are the messages whose rows writeRows writes first, writing is
	// closed once it did.
	unwritten []any
	writing   chan struct{}
	wake      chan struct{}
	pend      map[string]*pending
	lost      []LostMessage // not in the event log yet (tellLost)
	// early are the tracks that finished before their span was known, over the
	// spans that are done, each since when.
	early   map[string]trackDone
	over    map[string]time.Time
	status  StorageStatus
	alerted time.Time

	transcriber atomic.Pointer[transcriberBox]
	rooms       atomic.Pointer[func()]
	alert       atomic.Pointer[alertBox]
	ready       atomic.Pointer[func(ctx context.Context, id string)]
	// recovered is set once the spans a stopped server left are handled,
	// roomsSeenAt when seeRooms wrote last.
	recovered   bool
	roomsSeenAt time.Time

	// atStart is what Preload read. asked waits for answerAll, which closes
	// answering once it is through; unanswered is asked again.
	atStart           atomic.Pointer[startRows]
	asked, unanswered []look
	answering         chan struct{}
	// sharedNoted is where noteSharedCopies wrote its list, by target.
	sharedNoted map[int64]string

	holdMu sync.Mutex
	holds  map[string]*holding
	// lateWrites counts the writes of writeInStep that still run.
	lateWrites atomic.Int32
}

type alertBox struct {
	fn func(ctx context.Context, full bool, st StorageStatus)
}

// SetAlert sets who is told when the storage gets full and when it has
// room again (the mail to the admins); it replaces Options.Alert.
func (s *Service) SetAlert(fn func(ctx context.Context, full bool, st StorageStatus)) {
	s.alert.Store(&alertBox{fn})
}

// SetReady sets what is told of each recording that got ready to play: the
// console mails the people who asked for it.
func (s *Service) SetReady(fn func(ctx context.Context, id string)) { s.ready.Store(&fn) }

// Ready tells it.
func (s *Service) Ready(ctx context.Context, id string) {
	if f := s.ready.Load(); f != nil {
		(*f)(ctx, id)
	}
}

func (s *Service) alertFn() func(ctx context.Context, full bool, st StorageStatus) {
	if b := s.alert.Load(); b != nil {
		return b.fn
	}
	return s.o.Alert
}

type portBox struct{ r asterisk.Recordings }
type transcriberBox struct{ t Transcriber }

// started is the message of a span that began.
type started struct {
	ID, CallID, DepartmentID, Direction string
	Emergency                           bool
	TrunkID                             string
	From, To                            CallParty
	Reason, RuleID, StartedBy           string
	AccountID                           int64
	At                                  time.Time
	Tracks                              []string
	Stereo                              bool
	Extensions                          []string
	// ConsentNumbers are the numbers of the callers whose yes in a call
	// flow covers a recording the flow started (#1770).
	ConsentNumbers []string
	RetentionDays  int
	// QueueIDs are the queues the call went through before the span.
	QueueIDs []string
	// NoTranscript: neverTranscribed of the call, or of one in the room.
	NoTranscript bool
	// RoomID is the conference room a recording of a room holds; it has no
	// call and no parties of its own.
	RoomID string
	// LimitMS is where a room's file ends should nobody end it, 0 for
	// nowhere (roomLimit).
	LimitMS int64
	// LeftOut: a room's file lacks somebody who was in it (CutLeftOut).
	LeftOut bool
	// saved: the row was written already (writeRows, saveStart), row tells the
	// recorder.
	saved bool
	row   *atomic.Bool
}

type trackInfo struct {
	Name     string
	OffsetMS int64
	// Channel is the file's channel the track goes to (track.Channel).
	Channel int
}

// ended is the message of a span that ended.
type ended struct {
	ID     string
	At     time.Time
	Pauses []Pause
	// Missing says where the file of a stereo span lacks a side.
	Missing []MissingSide `json:",omitempty"`
	Result  string
	Tracks  []trackInfo
	// LimitMS is the longest the file may be, 0 for no limit: a span
	// that ended while the call went on (stopped, new parties, a fax)
	// ends where it stopped, also when Asterisk stopped the tracks late
	// or never. The row keeps it (limit_ms) for recover.
	LimitMS int64
	// Began is when Asterisk began the first track, and Lost what LimitMS leaves
	// out for the keys pressed since (filetime.go).
	Began time.Time     `json:",omitzero"`
	Lost  time.Duration `json:",omitempty"`
	// Over is when Asterisk ended the last track, zero until it is known. Only
	// Asterisk keeps it, for the next server (keepOver).
	Over time.Time `json:",omitzero"`
	// NoTranscript: neverTranscribed of the call by now, or of one that was
	// in the room.
	NoTranscript bool
	// Cut says where and why a room's file ends early.
	Cut Cut
	// Empty: the span ended before Asterisk began to record it (heldNothing).
	// Nothing stays of it, neither its row nor what Asterisk wrote after all.
	Empty bool
	// saved: the row has the end already (writeRows, saveEnd). left: it is what a
	// former server kept (parseSpan).
	saved, left bool
}

// heldNothing reports whether a span ended before Asterisk began to record it,
// moments after it was asked to: somebody stopped it at once, or who talks
// changed. One that did not begin for longer than that has failed.
func heldNothing(began, asked, now time.Time, result string) bool {
	return began.IsZero() && result != "failed" && now.Sub(asked) < 5*time.Second
}

type trackDone struct {
	Name   string
	Failed bool
	// At is when it ended as Asterisk's event says, Heard when the server knew.
	At, Heard time.Time
}

// pending is a span the service waits on: for its end and its tracks.
type pending struct {
	start   *started
	end     *ended
	done    map[string]bool
	endedAt time.Time
	// overAt is when Asterisk ended the last track, told as overSaid by an event.
	overAt   time.Time
	overSaid bool
	// noRow: the queue could not write the row either (lateRow). noEnd: it has
	// no end yet. noLimit: nor the limit of a room's recording that runs.
	noRow, noEnd, noLimit bool
	// asked: the span was taken over before the database said whether it goes on
	// (checked). Nothing is written or made of it until then.
	asked bool
	// finished: a former server made the file already.
	finished bool
	// message is set for a message of a call flow (KeepMessage): it hears
	// how the file came out. keepCopy leaves Asterisk's copy until the call
	// is over (DropCopy).
	message  chan error
	keepCopy bool
}

// answer tells KeepMessage how a message came out.
func (p *pending) answer(err error) {
	if p.message != nil {
		p.message <- err
		p.message = nil
	}
}

// New makes the service. It does nothing in the background until Run.
func New(o Options) (*Service, error) {
	if o.Store == nil || o.MediaDir == "" {
		return nil, errors.New("recording: Store and MediaDir are required")
	}
	if o.DataDir == "" {
		o.DataDir = o.MediaDir
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.QueuesOf == nil {
		o.QueuesOf = QueuesInJournal
	}
	s := &Service{o: o, queuesOf: o.QueuesOf, log: o.Logger.With("part", "recording"), wake: make(chan struct{}, 1),
		pend: map[string]*pending{}, early: map[string]trackDone{}, over: map[string]time.Time{}}
	if o.Secret != "" {
		k, err := NewKey(o.Secret)
		if err != nil {
			return nil, err
		}
		s.key = k
	}
	def := DefaultSettings()
	s.settingsV.Store(&def)
	empty := []Rule{}
	s.rulesV.Store(&empty)
	s.dirty.Store(true)
	return s, nil
}

// QueueKind is the destination kind of a call queue, as the queues part
// marks the segments of a call that waited in one.
const QueueKind engine.DestinationKind = "queue"

// QueuesInJournal names the queues a call went through, from the targets
// of its journal segments, each once in the order the call met them.
func QueuesInJournal(rec engine.CallRecord) []string {
	var ids []string
	seen := map[string]bool{}
	for _, sg := range rec.Segments {
		if sg.Target.Kind == QueueKind && sg.Target.ID != "" && !seen[sg.Target.ID] {
			seen[sg.Target.ID] = true
			ids = append(ids, sg.Target.ID)
		}
	}
	return ids
}

// Dir is the recordings' folder.
func (s *Service) Dir() string { return filepath.Join(s.o.MediaDir, Dir) }

// SetPort gives the service Asterisk's recordings: muting, the files of
// finished recordings and their removal.
func (s *Service) SetPort(r asterisk.Recordings) {
	if r == nil {
		s.port.Store(nil)
		return
	}
	s.port.Store(&portBox{r})
}

func (s *Service) recordings() asterisk.Recordings {
	if b := s.port.Load(); b != nil {
		return b.r
	}
	return nil
}

// SetTarget sets how the archive opens a backup target's settings (the
// backup part's store) and which targets take new copies; it replaces
// Options.Target and Options.TakesCopies. Call it before Run and RunJobs.
func (s *Service) SetTarget(fn func(ctx context.Context, id int64) (target.Settings, error),
	takes func(ctx context.Context, id int64) error, o target.Options) {
	s.o.Target, s.o.TakesCopies, s.o.TargetOptions = fn, takes, o
}

// SetTranscriber sets the speech part's transcriber.
func (s *Service) SetTranscriber(t Transcriber) {
	if t == nil {
		s.transcriber.Store(nil)
		return
	}
	s.transcriber.Store(&transcriberBox{t})
}

// Companions is the engine's Config.Companions: every answered call gets a
// recorder, which follows the rules.
func (s *Service) Companions(c *engine.Call) []engine.Companion {
	return []engine.Companion{&recorder{svc: s}}
}

// Changed says the rules or the settings changed; the recorders read the
// new ones within a second.
func (s *Service) Changed() {
	s.lag.Changed()
	s.dirty.Store(true)
	s.poke()
}

func (s *Service) rules() []Rule      { return *s.rulesV.Load() }
func (s *Service) settings() Settings { return *s.settingsV.Load() }
func (s *Service) Settings() Settings { return s.settings() }
func (s *Service) MayRecord() bool    { return !s.full.Load() }
func (s *Service) poke()              { trySend(s.wake) }
func trySend(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
func (s *Service) storageFullHit() { s.poke() }
func (s *Service) Key() *Key       { return s.key }

// Reload reads the rules and settings now.
func (s *Service) Reload(ctx context.Context) (err error) {
	began := time.Now()
	defer func() { s.lag.Read(began, err, !s.dirty.Load()) }()
	rules, err := AllRules(ctx, s.o.Store)
	if err != nil {
		return err
	}
	set, err := LoadSettings(ctx, s.o.Store)
	if err != nil {
		return err
	}
	s.rulesV.Store(&rules)
	s.settingsV.Store(&set)
	s.roomsChanged()
	return nil
}

// Behind is since when calls are recorded by older rules or settings, and why:
// while the new ones could not be read (refresh.Lag).
func (s *Service) Behind() (since time.Time, err error) { return s.lag.Failed() }

// notice resolves a prompt of the recording group to media, as the
// department (a call's or a room's) says it.
func (s *Service) notice(department, key, objectionKey string) ([]string, error) {
	if s.o.Notice != nil {
		return s.o.Notice(key, objectionKey)
	}
	if s.o.Library == nil {
		return nil, errors.New("recording: no prompts")
	}
	lang := ""
	if s.o.Language != nil {
		lang = s.o.Language()
	}
	var vars map[string]prompts.Value
	if key == "recording.notice_key" || key == "recording.ask_key" {
		vars = map[string]prompts.Value{"key": prompts.Key(objectionKey)}
	}
	p := prompts.Player{Library: s.o.Library, Languages: prompts.Languages("", "", "", lang), Department: department}
	return p.Media(prompts.Say(key, vars))
}

// mute mutes or unmutes a live recording, from the engine's loop, and reports
// whether Asterisk did it; a recording that is gone needs neither. Never mute
// one that may be muted: Asterisk 24 then unmutes it. An unmute more does
// nothing.
func (s *Service) mute(name string, on bool) bool {
	err := s.setMute(name, on)
	return err == nil || errors.Is(err, asterisk.ErrNotFound)
}

func (s *Service) setMute(name string, on bool) error {
	r := s.recordings()
	if r == nil {
		return errors.New("recording: no link to Asterisk")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var err error
	if on {
		err = r.MuteRecording(ctx, name)
	} else {
		err = r.UnmuteRecording(ctx, name)
	}
	if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		s.log.Warn("could not change the mute of a recording", "recording", name, "mute", on, "err", err)
	}
	return err
}

func (s *Service) publish(c *engine.Call, what, id string) {
	if s.o.Bus == nil {
		return
	}
	s.o.Bus.Publish(events.Event{Type: events.Type(what), Data: map[string]string{"call_id": c.ID, "recording_id": id}})
}

// trackDone notes a finished Asterisk recording; Observe and the recorder
// both call it, the second call does nothing.
func (s *Service) trackDone(name string, failed bool) { s.trackDoneAt(name, failed, time.Time{}) }

func (s *Service) trackDoneAt(name string, failed bool, at time.Time) {
	if !strings.HasPrefix(name, NamePrefix) {
		return
	}
	s.enqueue(trackDone{Name: name, Failed: failed, At: at, Heard: s.o.Now()})
}

// Observe sees every event from Asterisk (pbx.Options.Observe), so a
// recording that finishes after the engine forgot its call is still
// picked up.
func (s *Service) Observe(ev asterisk.Event) {
	switch e := ev.(type) {
	case asterisk.RecordingFinished:
		s.trackDoneAt(e.Recording.Name, e.Recording.State == asterisk.RecordingStateFailed, e.At.At)
	case asterisk.RecordingFailed:
		s.trackDoneAt(e.Recording.Name, true, e.At.At)
	}
}

// spanOf returns the recording id of an Asterisk recording's name.
func spanOf(name string) string {
	rest := strings.TrimPrefix(name, NamePrefix)
	if i := strings.LastIndexByte(rest, '-'); i > 0 {
		return rest[:i]
	}
	return ""
}

// Run runs the service until ctx ends: it saves what the recorders report,
// makes the files of finished spans, reloads rules and settings after a
// change and checks the storage every minute.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	lastCheck := time.Time{}
	startedAt := s.o.Now()
	for {
		if s.dirty.Swap(false) {
			if err := s.Reload(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn("could not read the recording rules", "err", err)
				s.dirty.Store(true)
			}
		}
		// Spans a new engine took over are this service's before the
		// clean-up of left spans looks at them
		s.askAgain()
		s.drain(ctx)
		if !s.recovered && s.o.Now().Sub(startedAt) >= 15*time.Second {
			s.recovered = s.recover(ctx)
		}
		if now := s.o.Now(); now.Sub(lastCheck) >= time.Minute {
			lastCheck = now
			s.CheckStorage(ctx)
		}
		select {
		case <-ctx.Done():
			s.saveWaiting()
			return
		case <-s.wake:
		case <-tick.C:
		}
	}
}

// Sync handles what is queued now, for tests.
func (s *Service) Sync(ctx context.Context) {
	if s.dirty.Swap(false) {
		_ = s.Reload(ctx)
	}
	s.askAgain()
	s.answered(ctx)
	s.written(ctx)
	s.drain(ctx)
}

func (s *Service) drain(ctx context.Context) {
	s.mu.Lock()
	at, all := s.o.Now(), s.writing == nil
	s.mu.Unlock()
	for {
		s.mu.Lock()
		q := s.queue
		s.queue = nil
		s.mu.Unlock()
		if len(q) == 0 {
			break
		}
		for _, m := range q {
			s.handle(ctx, m)
		}
	}
	// Spans whose tracks never reported in are made from what Asterisk
	// has after half a minute.
	now := s.o.Now()
	for id, p := range s.pend {
		if p.end != nil && now.Sub(p.endedAt) > 30*time.Second {
			s.finish(ctx, id, p)
		} else if p.noRow || p.end != nil {
			s.maybeFinish(ctx, id, p)
		} else if p.noLimit {
			s.handle(ctx, roomLimit{id, p.start.LimitMS})
		}
	}
	maps.DeleteFunc(s.early, func(_ string, d trackDone) bool { return now.Sub(d.Heard) > time.Hour })
	maps.DeleteFunc(s.over, func(_ string, at time.Time) bool { return now.Sub(at) > time.Hour })
	if all {
		s.seeRooms(ctx, at)
	}
	s.tellLost(ctx)
}

func (s *Service) handle(ctx context.Context, m any) {
	switch m := m.(type) {
	case started:
		p := s.pendingFor(m.ID)
		if !m.saved {
			if err := s.insertRow(ctx, m); err != nil {
				s.log.Error("could not save a recording; it is tried again once it ended", "recording", m.ID, "err", err)
				p.noRow = true
			}
		}
		p.start = &m
		for _, t := range m.Tracks {
			s.takeEarly(p, t)
		}
	case adopted:
		// A span a former server started: its row is there, unless that
		// server stopped before the database took it (#2836)
		p := s.pendingFor(m.ID)
		var err error
		if p.asked = m.asked; p.asked {
			// checked does it
		} else if p.finished, err = s.ensureRow(ctx, m.started); err != nil {
			s.log.Error("could not look after the entry of a recording that goes on", "recording", m.ID, "err", err)
			p.noRow = true
		}
		p.start = &m.started
		for _, t := range m.done {
			p.done[t] = true
		}
		for _, t := range m.Tracks {
			s.takeEarly(p, t)
		}
	case checked:
		p, ok := s.pend[m.ID]
		if !ok || !p.asked {
			return
		}
		if !m.Runs {
			// Its row says where it ends, or it was deleted: recover sees to it
			delete(s.pend, m.ID)
			s.recovered = false
			return
		}
		p.asked = false
		if _, err := s.ensureRow(ctx, *p.start); err != nil {
			s.log.Error("could not look after the entry of a recording that goes on", "recording", m.ID, "err", err)
			p.noRow = true
		}
		if p.end != nil {
			s.endRow(ctx, m.ID, p)
			s.maybeFinish(ctx, m.ID, p)
		}
	case roomLimit:
		err := writeLimit(ctx, s.o.Store, m)
		if errors.Is(err, ErrRecordingNotFound) {
			err = nil
		}
		if err != nil {
			s.log.Error("could not save the limit of a room's recording; it is tried again", "recording", m.ID, "err", err)
		}
		if p, ok := s.pend[m.ID]; ok && p.start != nil {
			p.start.LimitMS = m.LimitMS // the row may be made once more (noRow)
			p.noLimit = err != nil && p.end == nil
		}
	case roomNever:
		if p, ok := s.pend[m.ID]; ok && p.start != nil {
			// The row may be made once more (noRow)
			p.start.NoTranscript = true
		}
		if err := writeNever(ctx, s.o.Store, m.ID); err != nil {
			s.log.Error("could not save that a room's recording gets no transcript", "recording", m.ID, "err", err)
		}
	case roomHalted:
		if p, ok := s.pend[m.ID]; ok && p.end != nil {
			// Its end may be written once more (lateRow)
			if p.end.Cut.From.IsZero() || p.end.Cut.Reason == CutLeftOut {
				p.end.Cut.From = m.From
			}
			p.end.Cut.Reason = CutHalted
		}
		if err := writeHalted(ctx, s.o.Store, m); err != nil {
			s.log.Error("could not save why a room's recording ended", "recording", m.ID, "err", err)
		}
	case note:
		s.writeNote(ctx, m)
	case ended:
		p := s.pendingFor(m.ID)
		p.end, p.endedAt = &m, s.o.Now()
		for _, t := range m.Tracks {
			s.takeEarly(p, t.Name)
		}
		p.noEnd = !m.saved
		s.endRow(ctx, m.ID, p)
		s.maybeFinish(ctx, m.ID, p)
	case keepMessage:
		s.keepMessage(ctx, m)
	case LostMessage:
		if len(s.lost) < maxLost {
			s.lost = append(s.lost, m)
		}
	case dropTrack:
		s.dropMessageCopy(ctx, m.track)
	case notRecorded:
		s.dropSpan(ctx, m.id)
	case trackDone:
		id := spanOf(m.Name)
		p, ok := s.pend[id]
		if !ok {
			// Its start may still wait in the queue. The end of a recording is
			// told more than once
			if _, over := s.over[id]; !over {
				if had, ok := s.early[m.Name]; !ok || had.At.IsZero() {
					s.early[m.Name] = m
				}
			}
			return
		}
		p.trackOver(m)
		s.maybeFinish(ctx, id, p)
	}
}

// takeEarly counts the end of a track that was told before its span.
func (s *Service) takeEarly(p *pending, track string) {
	if d, ok := s.early[track]; ok {
		delete(s.early, track)
		p.trackOver(d)
	}
}

// trackOver notes the end of a track.
func (p *pending) trackOver(d trackDone) {
	p.done[d.Name] = true
	if !d.At.IsZero() {
		if !p.overSaid || d.At.After(p.overAt) {
			p.overAt, p.overSaid = d.At, true
		}
	} else if !p.overSaid && p.overAt.IsZero() {
		p.overAt = d.Heard
	}
}

// done drops a span whose file is made, or that has none.
func (s *Service) done(id string) {
	delete(s.pend, id)
	s.over[id] = s.o.Now()
}

func (s *Service) pendingFor(id string) *pending {
	p, ok := s.pend[id]
	if !ok {
		p = &pending{done: map[string]bool{}}
		s.pend[id] = p
	}
	return p
}

// endRow writes the end of a span into its row unless it is there. Then
// Asterisk need not keep it any more, unless the file is measured before it is
// cut: the row does not say by what (keepOver).
func (s *Service) endRow(ctx context.Context, id string, p *pending) {
	if p.noRow || p.asked {
		return // lateRow does, or checked
	}
	if p.noEnd {
		if _, err := writeEnd(ctx, s.o.Store, *p.end); err != nil {
			s.log.Error("could not save the end of a recording", "recording", id, "err", err)
			return
		}
		p.noEnd = false
	}
	if !p.end.Empty && !p.end.measured() { // else the next server has to know it until the audio is gone
		s.dropSpan(ctx, id)
	}
}

// measured reports whether the file is compared with the time Asterisk
// recorded before it is cut.
func (e *ended) measured() bool { return e.LimitMS > 0 && !e.Began.IsZero() }

// fileTimeStep is more than a file's time runs behind the clock: the kernel
// takes it from its last tick.
const fileTimeStep = 10 * time.Millisecond

// overOf is when Asterisk ended the last track of a recording a former server
// ended, zero when nothing says: as that server kept it, as this one heard it, or
// when Asterisk wrote the file last. It writes a file's header as it closes it, a
// moment after the end, so with fileTimeStep that is never too early and the file
// never too long. The tracks must be over.
func (s *Service) overOf(e *ended) (over time.Time) {
	if !e.Over.IsZero() {
		return e.Over
	}
	for _, t := range e.Tracks {
		at := s.early[t.Name].At
		if at.IsZero() && s.o.SpoolDir != "" {
			if info, err := os.Stat(filepath.Join(s.o.SpoolDir, "recording", filepath.Base(t.Name)+".wav")); err == nil {
				at = info.ModTime().Add(fileTimeStep)
			}
		}
		if at.IsZero() {
			return time.Time{}
		}
		if at.After(over) {
			over = at
		}
	}
	return over
}

// keepOver keeps in Asterisk when it ended a recording whose file is cut: a
// server that stops before it made the file leaves that to the next one, which
// compares the file with it too (#3027).
func (s *Service) keepOver(ctx context.Context, p *pending) {
	if p.start == nil || !p.end.measured() || p.overAt.IsZero() || p.end.Over.Equal(p.overAt) {
		return
	}
	p.end.Over = p.overAt
	g, ok := s.recordings().(globals)
	if !ok {
		return
	}
	b, err := json.Marshal(spanWord{Start: *p.start, End: p.end})
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err = g.SetGlobalVariable(ctx, spanPrefix+p.end.ID, string(b))
	}
	if err != nil {
		s.log.Warn("could not keep when Asterisk ended a recording", "recording", p.end.ID, "err", err)
	}
}

func (s *Service) maybeFinish(ctx context.Context, id string, p *pending) {
	if p.end != nil && p.over() {
		s.finish(ctx, id, p)
	}
}

// over reports whether Asterisk said of every track of an ended span that it is
// over.
func (p *pending) over() bool {
	return !slices.ContainsFunc(p.end.Tracks, func(t trackInfo) bool { return !p.done[t.Name] })
}

// finish makes the file of a span and drops it from the waiting list.
func (s *Service) finish(ctx context.Context, id string, p *pending) {
	if p.asked {
		return
	}
	if p.finished {
		s.dropSpan(ctx, id)
		s.done(id)
		return
	}
	if p.end.Empty {
		if p.noEnd && !p.noRow {
			s.endRow(ctx, id, p)
		}
		names := make([]string, 0, len(p.end.Tracks))
		for _, t := range p.end.Tracks {
			names = append(names, t.Name)
		}
		if p.noEnd && !p.noRow {
			return // tried again
		}
		if asked, err := s.unconfirmed(ctx, names); err == nil && asked {
			// The engine of this or the next server removes it
			s.dropSpan(ctx, id)
			s.done(id)
			return
		}
		if s.anyLive(ctx, names) {
			return // tried again
		}
		if !s.dropEmpty(ctx, id, names) {
			p.endedAt = s.o.Now() // tried again in a while
			return
		}
		s.done(id)
		return
	}
	if p.end.left && !p.overSaid {
		// This server heard only later that it is over
		p.overAt = p.end.Over
	}
	s.keepOver(ctx, p)
	if age := s.o.Now().Sub(p.endedAt); age <= 30*time.Second && !s.closed(ctx, p.end.Tracks, 500*time.Millisecond) ||
		age <= closeGiveUp && p.over() && !s.closed(ctx, p.end.Tracks, 0) {
		return // tried again
	}
	if p.end.left && !p.overSaid {
		p.overAt = s.overOf(p.end) // the files are closed now
	}
	if p.noRow {
		if err := s.lateRow(ctx, p); err != nil {
			if s.o.Now().Sub(p.endedAt) > rowGiveUp {
				s.done(id)
				s.recovered = false
				s.log.Error("a recording has no entry in the database; it is looked for in Asterisk's folder until the database takes one", "recording", id, "err", err)
				s.notKept(p)
				p.answer(err)
			}
			return
		}
	} else if p.noEnd {
		s.endRow(ctx, id, p)
	}
	s.done(id)
	var keep *time.Time
	var start time.Time
	if p.start != nil {
		start = p.start.At
		until := s.keepUntil(*p.start)
		keep = &until
	}
	err := s.makeFile(ctx, id, p.end.Tracks, keep, start, p.end.At, p.end.cutAt(p.overAt), p.keepCopy)
	if err != nil {
		s.log.Error("could not make the file of a recording", "recording", id, "err", err)
		if s.markFailed(ctx, id, errorCode(err)) {
			s.notKept(p)
			s.dropSpan(ctx, id)
		} else {
			s.recovered = false // recover sees to it
		}
	}
	s.CheckStorage(ctx)
	p.answer(err)
}

// markFailed writes that a recording has no file, and reports whether the
// database took it.
func (s *Service) markFailed(ctx context.Context, id, code string) bool {
	_, err := s.o.Store.Exec(ctx, `UPDATE recordings SET state = ?, error = ? WHERE id = ?`, StateFailed, code, id)
	if err != nil {
		s.log.Error("could not save that a recording failed; it is tried again", "recording", id, "err", err)
	}
	return err == nil
}

// dropEmpty removes what Asterisk has of a span that held nothing. While it
// cannot, it reports false and Asterisk keeps the word that says so: without it
// the next server would make a recording of the audio.
func (s *Service) dropEmpty(ctx context.Context, id string, tracks []string) bool {
	if port := s.recordings(); port == nil || !s.dropTracks(ctx, port, tracks) {
		return false
	}
	s.dropSpan(ctx, id)
	return true
}

// notKept notes that a span's file did not come out, when it was a message.
func (s *Service) notKept(p *pending) {
	if p.start != nil && p.start.Reason == ReasonFlowMessage {
		s.MessageLost(LostMessage{CallID: p.start.CallID, Flow: p.start.To.Name, Why: MessageNotKept, At: p.start.At})
	}
}

// keepUntil is when the recording of a span goes: after its rule's own days,
// else after the setting's for its kind, zero for never.
func (s *Service) keepUntil(m started) time.Time {
	days := m.RetentionDays
	if days == 0 {
		days = s.settings().DaysFor(m.Reason)
	}
	if days == 0 {
		return time.Time{}
	}
	return m.At.AddDate(0, 0, days)
}

// orNull is a time for the store, NULL when it is zero.
func orNull(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return store.TimeValue(t)
}

// rowGiveUp is how long after its end a recording without a row waits for
// the database to take one.
const rowGiveUp = time.Hour

// closeGiveUp is how long after its end a recording that is over waits for
// Asterisk to close its file, as on a slow disk: read before, its end is missing.
const closeGiveUp = 5 * time.Minute

// lateRow writes the row of an ended span the database refused so far, with
// its end. Until it is there no file is made, which nothing would delete.
func (s *Service) lateRow(ctx context.Context, p *pending) error {
	err := s.insertRow(ctx, *p.start)
	if err == nil {
		_, err = writeEnd(ctx, s.o.Store, *p.end)
	}
	if p.noRow = err != nil; !p.noRow {
		p.noEnd = false
		if !p.end.measured() {
			s.dropSpan(ctx, p.start.ID)
		}
	}
	return err
}

// ErrNoAudio is a span whose recordings Asterisk does not have.
var ErrNoAudio = errors.New("recording: Asterisk has none of the span's recordings")

func errorCode(err error) string {
	switch {
	case errors.Is(err, ErrNoAudio):
		return "no_audio"
	case errors.Is(err, ErrWAV):
		return "bad_audio"
	}
	return "file_failed"
}

// makeFile fetches a span's tracks from Asterisk, joins them into one
// file in the media folder (encrypted when the setting says so) and marks
// the recording ready. keep says until when it stays, nil for what the row has; cut
// says where the file ends; keepCopy leaves Asterisk's
// recordings, unless the row is gone. While the drive with the recordings is
// away the file goes into WaitingDir.
func (s *Service) makeFile(ctx context.Context, id string, tracks []trackInfo, keep *time.Time, start, end time.Time, cut fileCut, keepCopy bool) error {
	port := s.recordings()
	if port == nil {
		return errors.New("recording: no link to Asterisk")
	}
	dir := Dir
	if away, err := s.FilesAway(ctx); err != nil {
		return err
	} else if away {
		dir = WaitingDir
	}
	tmp := filepath.Join(s.path(dir), ".tmp")
	if err := os.MkdirAll(tmp, 0o750); err != nil {
		return err
	}
	var parts []track
	var fetched []string
	var lost []trackInfo
	defer func() {
		for _, t := range parts {
			os.Remove(t.Path)
		}
	}()
	for _, t := range tracks {
		f, err := os.CreateTemp(tmp, "track-*.wav")
		if err != nil {
			return err
		}
		fctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err = port.StoredRecording(fctx, t.Name, f)
		cancel()
		f.Close()
		if err != nil {
			os.Remove(f.Name())
			if errors.Is(err, asterisk.ErrNotFound) {
				s.log.Warn("Asterisk has no file of a track", "track", t.Name)
				lost = append(lost, t)
				continue
			}
			return err
		}
		parts = append(parts, track{Path: f.Name(), OffsetMS: t.OffsetMS, Channel: t.Channel})
		fetched = append(fetched, t.Name)
	}
	if len(parts) == 0 {
		s.dropSpan(ctx, id) // before the entry says so, as below
		return ErrNoAudio
	}
	if len(lost) > 0 {
		s.lostSides(ctx, id, lost, tracks)
	}
	merged, err := os.CreateTemp(tmp, "merged-*.wav")
	if err != nil {
		return err
	}
	defer os.Remove(merged.Name())
	limitMS, earlier := cutAt(parts, cut)
	duration, channels, err := mergeTracks(merged, parts, limitMS)
	if cerr := merged.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	set := s.settings()
	encrypt := set.Encrypt && s.key != nil
	at := start
	if at.IsZero() {
		at = s.o.Now()
	}
	rel := filepath.Join(dir, at.UTC().Format("2006"), at.UTC().Format("01"), id+".wav")
	if encrypt {
		rel += encryptedEx
	}
	final := s.path(rel)
	if err := os.MkdirAll(filepath.Dir(final), 0o750); err != nil {
		return err
	}
	size, sum, err := s.writeFinal(merged.Name(), final, encrypt)
	if err != nil {
		return err
	}
	q := `UPDATE recordings SET state = ?, error = '', file = ?, size_bytes = ?, sha256 = ?, channels = ?, stereo = ?,
		encrypted = ?, duration_ms = ?, location = ?`
	args := []any{StateReady, rel, size, sum, channels, boolInt(channels == 2), boolInt(encrypt), duration, LocationLocal}
	if keep != nil {
		q += `, keep_until = ?`
		args = append(args, orNull(*keep))
	}
	if earlier {
		// The entry of a conference says where its file was cut
		q += `, cut_from = CASE WHEN cut_reason LIKE ? OR cut_reason = ? THEN ? ELSE cut_from END`
		args = append(args, CutNoticeMissed+"%", CutHalted, store.TimeValue(cut.Began.Add(time.Duration(limitMS)*time.Millisecond)))
	}
	if cut.Unseen && duration >= cut.LimitMS {
		// Until when the room went on nobody saw
		q += `, cut_reason = ` + endsFor + `, cut_from = ?`
		args = append(args, CutLeftOut, CutNoticeMissed+andLeftOut, CutNoticeMissed, store.TimeValue(start.Add(time.Duration(cut.LimitMS)*time.Millisecond)))
	}
	if !end.IsZero() {
		q += `, ended_at = COALESCE(ended_at, ?)`
		args = append(args, store.TimeValue(end))
	}
	res, err := s.o.Store.Exec(ctx, q+` WHERE id = ?`, append(args, id)...)
	if err != nil {
		os.Remove(final)
		return err
	}
	// Before the tracks: a server that stops in between leaves both, and the next
	// one finds the word by the tracks (adoptOrphans)
	s.dropSpan(ctx, id)
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		// Deleted before its file was made: nothing of it stays
		os.Remove(final)
		s.dropTracks(ctx, port, fetched)
		return nil
	}
	if !keepCopy {
		s.dropTracks(ctx, port, fetched)
	}
	if s.o.Bus != nil {
		s.o.Bus.Publish(events.Event{Type: EventReady, Data: map[string]string{"recording_id": id}})
	}
	s.transcribe(id)
	s.Ready(ctx, id)
	return nil
}

// dropTracks removes Asterisk's copies of tracks.
func (s *Service) dropTracks(ctx context.Context, port asterisk.Recordings, names []string) (gone bool) {
	gone = true
	for _, name := range names {
		dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := port.DeleteStoredRecording(dctx, name); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			s.log.Warn("could not remove Asterisk's copy of a track", "track", name, "err", err)
			gone = false
		}
		cancel()
	}
	return gone
}

// writeFinal moves or encrypts the merged file to its place and returns
// the size and SHA-256 of what is on disk.
func (s *Service) writeFinal(src, final string, encrypt bool) (int64, string, error) {
	tmp := final + ".partial"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return 0, "", err
	}
	in, err := os.Open(src)
	if err != nil {
		out.Close()
		os.Remove(tmp)
		return 0, "", err
	}
	defer in.Close()
	h := sha256.New()
	w := io.MultiWriter(out, h)
	if encrypt {
		info, err := in.Stat()
		if err == nil {
			err = s.key.Encrypt(w, in, info.Size())
		}
		if err != nil {
			out.Close()
			os.Remove(tmp)
			return 0, "", err
		}
	} else if _, err := io.Copy(w, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return 0, "", err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return 0, "", err
	}
	info, err := out.Stat()
	out.Close()
	if err != nil {
		os.Remove(tmp)
		return 0, "", err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return 0, "", err
	}
	return info.Size(), hex.EncodeToString(h.Sum(nil)), nil
}

// recover finishes the spans a stopped server left: recordings still in
// the states recording or processing are made from the tracks Asterisk
// kept, cut where their stop was asked for (limit_ms), or marked failed.
func (s *Service) recover(ctx context.Context) bool {
	done := s.adoptOrphans(ctx)
	rows, err := s.o.Store.Query(ctx, `SELECT id, tracks, started_at, limit_ms, state, department_id, reason, call_id, to_name, keep_until,
		COALESCE((SELECT u.retention_days FROM recording_rules u WHERE u.id = recordings.rule_id), 0),
		CASE WHEN conference_room_id IS NULL THEN 0 ELSE 1 END FROM recordings WHERE state IN (?, ?)`, StateRecording, StateProcessing)
	if err != nil {
		return false
	}
	type left struct {
		id     string
		tracks []string
		at     time.Time
		limit  int64
		state  string
		dept   sql.NullString
		// reason, call and to are for a message that is lost.
		reason, call, to string
		// keep is until when the row says it stays; without it retention,
		// the days of the rule that started it, 0 for the setting, counts
		keep      httpx.Time
		retention int
		room      bool
	}
	var list []left
	for rows.Next() {
		var l left
		var tracks string
		var at httpx.Time
		if err := rows.Scan(&l.id, &tracks, &at, &l.limit, &l.state, &l.dept, &l.reason, &l.call, &l.to, &l.keep, &l.retention, &l.room); err != nil {
			s.log.Error("could not read a recording a stopped server left", "recording", l.id, "err", err)
			continue
		}
		_ = json.Unmarshal([]byte(tracks), &l.tracks)
		l.at = at.Time
		list = append(list, l)
	}
	if err := rows.Err(); err != nil {
		s.log.Warn("could not read every recording a stopped server left; the rest is tried again", "err", err)
		done = false
	}
	rows.Close()
	lost := func(l left) {
		if l.reason == ReasonFlowMessage {
			s.MessageLost(LostMessage{CallID: l.call, Flow: l.to, Why: MessageNotKept, At: l.at})
		}
	}
	for _, l := range list {
		if _, waiting := s.pend[l.id]; waiting {
			// A span of this process: it finishes the usual way.
			continue
		}
		if s.recordings() == nil {
			if !s.markFailed(ctx, l.id, "server_stopped") {
				done = false
				continue
			}
			lost(l)
			continue
		}
		if s.anyLive(ctx, l.tracks) {
			// Asterisk still writes it: a call the new engine takes over,
			// or one that ends soon. Look again later.
			done = false
			continue
		}
		var tracks []trackInfo
		for _, t := range l.tracks {
			tracks = append(tracks, trackInfo{Name: t})
		}
		var cut fileCut
		if l.state == StateProcessing && l.limit > 0 {
			// The row does not say when Asterisk began and ended it
			w, err := s.leftSpan(ctx, l.id)
			if err != nil {
				done = false
				continue
			}
			if w != nil && w.End != nil {
				cut = w.End.cutAt(s.overOf(w.End))
				if len(w.End.Tracks) > 0 {
					tracks = w.End.Tracks
				}
			}
		}
		if l.state == StateRecording {
			// Asterisk may know more than a row nobody ended
			w, err := s.leftSpan(ctx, l.id)
			if err != nil {
				done = false
				continue
			}
			if w == nil && l.room && l.limit == 0 {
				// Asterisk stopped too: only what the database had is sure
				if l.limit, err = s.sureUntil(ctx, l.at); err != nil {
					done = false
					continue
				}
			}
			if w != nil {
				l.limit = w.Start.LimitMS
				if w.End != nil {
					if err := s.endLeft(ctx, w.Start, *w.End); err != nil {
						done = false
						continue
					}
					l.state, l.limit = StateProcessing, w.End.LimitMS
					cut = w.End.cutAt(s.overOf(w.End))
					if len(w.End.Tracks) > 0 {
						tracks = w.End.Tracks
					}
					if w.End.Empty {
						// No file is made of it, which could fail and leave the audio
						names := make([]string, 0, len(tracks))
						for _, t := range tracks {
							names = append(names, t.Name)
						}
						done = s.dropEmpty(ctx, l.id, names) && done
						continue
					}
				}
			}
		}
		cut.LimitMS = l.limit
		// Nobody ended it: the limit is a room's (watchHold)
		cut.Unseen = l.state == StateRecording && l.limit > 0
		// A span that ended while the call went on keeps its cut
		var keep *time.Time
		if l.keep.IsZero() {
			until := s.keepUntil(started{Reason: l.reason, At: l.at, RetentionDays: l.retention})
			keep = &until
		}
		err := s.makeFile(ctx, l.id, tracks, keep, l.at, time.Time{}, cut, false)
		if errors.Is(err, asterisk.ErrUnavailable) {
			// Asterisk is not reachable yet: try again later.
			done = false
			continue
		}
		if err != nil {
			if !s.markFailed(ctx, l.id, "server_stopped") {
				done = false
				continue
			}
			lost(l)
		} else if cut.Unseen && s.lasts(ctx, l.id, l.limit) {
			s.writeNote(ctx, noteCut(l.id, l.dept.String, l.limit))
		}
		s.dropSpan(ctx, l.id)
	}
	return done
}

// liveRecordings is a port that can say whether Asterisk still writes a
// recording (the ARI client, the fake).
type liveRecordings interface {
	LiveRecording(ctx context.Context, name string) (bool, error)
}

// unconfirmed reports whether nobody knows yet that one of the tracks began, or
// the engine is still removing one that must not (engine.AskedVar). One without
// a file holds nothing up: should it still begin, the engine removes it.
func (s *Service) unconfirmed(ctx context.Context, tracks []string) (bool, error) {
	port := s.recordings()
	g, ok := port.(globals)
	if !ok {
		return false, nil
	}
	var asked []string
	for _, t := range tracks {
		v, err := g.GlobalVariable(ctx, engine.AskedVar(t))
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			return false, err
		}
		if v != "" {
			asked = append(asked, t)
		}
	}
	files, ok := port.(storedRecordings)
	if len(asked) == 0 || !ok {
		return len(asked) > 0, nil
	}
	names, err := files.StoredRecordings(ctx)
	return slices.ContainsFunc(asked, func(t string) bool { return slices.Contains(names, t) }), err
}

// anyLive reports whether Asterisk still writes one of the tracks, or may
// (unconfirmed), or cannot say.
func (s *Service) anyLive(ctx context.Context, tracks []string) bool {
	if asked, err := s.unconfirmed(ctx, tracks); asked || err != nil {
		return true
	}
	return s.writes(ctx, tracks)
}

// closed waits until Asterisk has closed the files of a span, which it does a
// moment after it ended the recordings, for wait at most.
func (s *Service) closed(ctx context.Context, tracks []trackInfo, wait time.Duration) bool {
	names := make([]string, 0, len(tracks))
	for _, t := range tracks {
		names = append(names, t.Name)
	}
	for until := time.Now().Add(wait); s.writes(ctx, names); {
		if time.Now().After(until) || ctx.Err() != nil {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

// writes reports whether Asterisk still writes one of the tracks, or cannot say.
func (s *Service) writes(ctx context.Context, tracks []string) bool {
	lr, ok := s.recordings().(liveRecordings)
	if !ok {
		return false
	}
	for _, t := range tracks {
		if live, err := lr.LiveRecording(ctx, t); live || (err != nil && !errors.Is(err, asterisk.ErrNotFound)) {
			return true
		}
	}
	return false
}

// StorageStatus is what the recordings take and what is left.
type StorageStatus struct {
	Count      int   `json:"count"`
	UsedBytes  int64 `json:"used_bytes"`
	QuotaBytes int64 `json:"quota_bytes"`
	FreeBytes  int64 `json:"free_bytes"`
	MinFree    int64 `json:"min_free_bytes"`
	Full       bool  `json:"full"`
	// Reason is quota or disk while Full.
	Reason string `json:"reason"`
}

// Storage returns the last check's status.
func (s *Service) Storage() StorageStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// freeBytes is what the media folder's disk has free; -1 when unknown.
var freeBytes = func(dir string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// CheckStorage measures the storage and stops new recordings while it is
// full: over the quota, or with less free disk than the setting keeps.
// Calls are never held up by it.
func (s *Service) CheckStorage(ctx context.Context) StorageStatus {
	set := s.settings()
	count, used, err := Usage(ctx, s.o.Store)
	if err != nil {
		return s.Storage()
	}
	dir := s.Dir()
	if _, err := os.Stat(dir); err != nil {
		dir = s.o.MediaDir
	}
	if away, err := s.FilesAway(ctx); away || err != nil {
		dir = s.o.DataDir // where new ones wait
	}
	st := StorageStatus{Count: count, UsedBytes: used, QuotaBytes: set.QuotaBytes, FreeBytes: freeBytes(dir), MinFree: set.MinFreeBytes}
	switch {
	case set.QuotaBytes > 0 && used >= set.QuotaBytes:
		st.Full, st.Reason = true, "quota"
	case st.FreeBytes >= 0 && set.MinFreeBytes > 0 && st.FreeBytes < set.MinFreeBytes:
		st.Full, st.Reason = true, "disk"
	}
	was := s.full.Swap(st.Full)
	now := s.o.Now()
	s.mu.Lock()
	s.status = st
	alert := false
	if st.Full && (!was || now.Sub(s.alerted) >= 24*time.Hour) {
		s.alerted, alert = now, true
	}
	if !st.Full {
		s.alerted = time.Time{}
	}
	s.mu.Unlock()
	switch {
	case alert:
		s.log.Error("the recording storage is full; new calls are not recorded", "reason", st.Reason, "used_bytes", used, "free_bytes", st.FreeBytes)
		if s.o.Bus != nil {
			s.o.Bus.Publish(events.Event{Type: EventStorageFull, Data: map[string]string{"reason": st.Reason}})
		}
		if fn := s.alertFn(); fn != nil {
			fn(ctx, true, st)
		}
	case was && !st.Full:
		s.log.Info("the recording storage has room again")
		if s.o.Bus != nil {
			s.o.Bus.Publish(events.Event{Type: EventStorageFixed, Data: map[string]string{}})
		}
		if fn := s.alertFn(); fn != nil {
			fn(ctx, false, st)
		}
	}
	return st
}

// Control runs a recording action on a live call through the engine's
// loop. ext is the acting extension, "" for someone with call.control
// outside the call.
//
// A stop answers once Asterisk answered it: ErrStopFailed when the
// recording still runs (the file ends where the stop was asked for all
// the same, and another stop asks again). A pause or a resume Asterisk did not
// carry out stops the recording: ErrPauseFailed or ErrResumeFailed, or
// ErrStopFailed when that failed too.
func (s *Service) Control(ctx context.Context, withCall WithCall, callID, action, ext string, account int64) (State, error) {
	var st State
	var wait chan struct{}
	var failed error
	err := withCall(ctx, callID, func(c *engine.Call) error {
		if c.FaxCall() {
			// A fax is never recorded (docs/fax.md).
			return engine.ErrFaxCall
		}
		if ext == "" && c.Record().Emergency {
			// Only the people on an emergency call change it
			return engine.ErrEmergencyCall
		}
		r, ok := c.Companion(CompanionName).(*recorder)
		if !ok {
			return ErrNoRecorder
		}
		err := r.control(c, action, ext, account)
		if errors.Is(err, ErrPauseFailed) || errors.Is(err, ErrResumeFailed) {
			failed = err
		} else if err != nil {
			return err
		}
		if (action == ActionStop || failed != nil) && len(r.stopping) > 0 {
			wait = make(chan struct{})
			r.stopWaiters = append(r.stopWaiters, wait)
		}
		st = r.state(c, ext)
		return nil
	})
	if err == nil && wait == nil {
		err = failed
	}
	if err != nil || wait == nil {
		return st, err
	}
	select {
	case <-wait:
	case <-ctx.Done():
		return st, ctx.Err()
	}
	err = withCall(ctx, callID, func(c *engine.Call) error {
		r, ok := c.Companion(CompanionName).(*recorder)
		if !ok {
			return nil
		}
		st = r.state(c, ext)
		if len(r.stuck) > 0 {
			return ErrStopFailed
		}
		return nil
	})
	if errors.Is(err, engine.ErrCallNotFound) {
		// The call ended meanwhile, and its recording with it.
		return State{Announcement: st.Announcement}, nil
	}
	if err == nil {
		err = failed
	}
	return st, err
}

// CallState says how a live call is recorded.
func (s *Service) CallState(ctx context.Context, withCall WithCall, callID, ext string) (State, error) {
	var st State
	err := withCall(ctx, callID, func(c *engine.Call) error {
		r, ok := c.Companion(CompanionName).(*recorder)
		if !ok {
			st = State{Announcement: AnnounceNone}
			return nil
		}
		st = r.state(c, ext)
		return nil
	})
	return st, err
}

// WithCall runs a function on a live call in the engine's loop
// (engine.Engine.WithCall).
type WithCall func(ctx context.Context, callID string, fn func(c *engine.Call) error) error

var fileName = regexp.MustCompile(`^[0-9a-f]{16}\.wav(\.enc)?$`)

// Open opens a recording's audio for playing: a local file, else the
// archive's copy fetched into a temporary file. Encrypted files are
// opened with the server's key. A copy that is not the file that was archived
// is ErrCopyChanged. The caller closes it.
func (s *Service) Open(ctx context.Context, row Row) (io.ReadSeekCloser, int64, error) {
	if row.State != StateReady {
		return nil, 0, ErrNotReady
	}
	var f *os.File
	var cleanup string
	if row.Location != LocationArchive && row.File != "" {
		var err error
		f, err = os.Open(s.path(row.File))
		if err != nil {
			return nil, 0, err
		}
	} else {
		// Also where other copies are missing: reading takes nothing away
		set, _, err := s.archiveTarget(ctx, row.ArchiveTargetID)
		if err != nil {
			return nil, 0, err
		}
		dir, name := splitCopy(row.ArchiveName)
		t, err := target.OpenFiles(ctx, set, s.o.TargetOptions, path.Join(Dir, dir), copyNames)
		if err != nil {
			return nil, 0, err
		}
		defer t.Close()
		tmp := filepath.Join(s.Dir(), ".tmp")
		if err := os.MkdirAll(tmp, 0o750); err != nil {
			return nil, 0, err
		}
		f, err = os.CreateTemp(tmp, "archive-*")
		if err != nil {
			return nil, 0, err
		}
		cleanup = f.Name()
		p, err := getCopy(ctx, t, name, row.SizeBytes, f)
		if err == nil && !p.Is(row.SizeBytes, row.SHA256) {
			err = ErrCopyChanged
		}
		if err != nil {
			f.Close()
			os.Remove(cleanup)
			return nil, 0, err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			f.Close()
			os.Remove(cleanup)
			return nil, 0, err
		}
	}
	closer := func() error {
		err := f.Close()
		if cleanup != "" {
			os.Remove(cleanup)
		}
		return err
	}
	if !row.Encrypted {
		info, err := f.Stat()
		if err != nil {
			closer()
			return nil, 0, err
		}
		return readSeekCloser{f, closer}, info.Size(), nil
	}
	if s.key == nil {
		closer()
		return nil, 0, ErrDecrypt
	}
	r, err := s.key.OpenReader(f)
	if err != nil {
		closer()
		return nil, 0, err
	}
	return readSeekCloser{r, closer}, r.Size(), nil
}

type readSeekCloser struct {
	io.ReadSeeker
	close func() error
}

func (r readSeekCloser) Close() error { return r.close() }

func (s *Service) archiveTarget(ctx context.Context, id string) (target.Settings, int64, error) {
	n, ok := parseID(id)
	if !ok || s.o.Target == nil {
		return target.Settings{}, 0, errors.New("recording: no archive target")
	}
	set, err := s.o.Target(ctx, n)
	return set, n, err
}

// transcribe tells the transcriber about a ready recording, when there
// is one.
func (s *Service) transcribe(id string) {
	b := s.transcriber.Load()
	if b == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	row, err := Get(ctx, s.o.Store, id)
	if err != nil || row.Reason == ReasonRecovered && row.CallID == "" && row.ConferenceRoomID == "" {
		// Nobody can say who talked in one found without its call, nor
		// whether it may be transcribed
		return
	}
	b.t.Queue(row)
}

// rowWriteTimeout is how long the recorder waits for the database when it
// writes a span's row in the step that starts or ends it.
const rowWriteTimeout = 2 * time.Second

// errRowWriteLate is a write in the engine's step that the database did
// not finish in time, or that found a former one still running.
var errRowWriteLate = errors.New("the database has not answered in time")

// writeInStep runs write in the engine's step and waits rowWriteTimeout for
// it at most. The context alone does not bound it: a commit waits for the
// disk whatever its context says, and every call would wait with it
// (#2803). While a write that came too late still runs, the next ones do
// not wait at all. write must do no harm when the queue writes the same again.
func (s *Service) writeInStep(write func(ctx context.Context) error) error {
	if s.lateWrites.Load() > 0 {
		return errRowWriteLate
	}
	ctx, cancel := context.WithTimeout(context.Background(), rowWriteTimeout)
	s.lateWrites.Add(1)
	done := make(chan error, 1)
	go func() {
		defer cancel()
		err := write(ctx)
		s.lateWrites.Add(-1)
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return errRowWriteLate
	}
}

// saveCall saves a call's journal before its people hear what it says: that
// the recording is paused or goes on, or that somebody objected, when Asterisk
// did not take the word of it (keepWord). The next server reads it there when the
// snapshot is older (catchUp).
func (s *Service) saveCall(c *engine.Call) {
	if err := s.writeInStep(c.SaveNow()); err != nil {
		c.Logger().Warn("could not save the call before its people hear how it is recorded; the journal tries again", "err", err)
	}
}

// insertRow writes the row of a span that starts and its parties, together
// or not at all. A row that is there already stays as it is.
func (s *Service) insertRow(ctx context.Context, m started) error {
	return s.o.Store.InTx(ctx, func(tx *store.Tx) error {
		if m.RoomID != "" {
			if err := firstSeen(ctx, tx, m.At); err != nil {
				return err
			}
		}
		return insert(ctx, tx, m, s.keepUntil(m), s.o.Now())
	})
}

// saveStart writes the row of a span that starts in the engine's step, when
// Asterisk did not take the word of it (keepSpan). A write that fails is left
// to the queue.
func (s *Service) saveStart(m *started) bool {
	row := *m
	if err := s.writeInStep(func(ctx context.Context) error { return s.insertRow(ctx, row) }); err != nil {
		s.log.Warn("could not save a recording at its start; the queue tries again", "recording", m.ID, "err", err)
		return false
	}
	m.saved = true
	return true
}

// saveEnd does the same for the end of a span (keepEnd).
func (s *Service) saveEnd(m *ended) {
	row, wrote := *m, false
	if err := s.writeInStep(func(ctx context.Context) (err error) { wrote, err = writeEnd(ctx, s.o.Store, row); return err }); err != nil {
		s.log.Warn("could not save the end of a recording at its stop; the queue tries again", "recording", m.ID, "err", err)
		return
	}
	m.saved = wrote
}

// writeEnd stores the end of a span that runs for its row: when, its pauses
// and where its file is cut. It reports false when there is no such row: it is
// not written yet, was deleted, or has its end.
func writeEnd(ctx context.Context, q store.Querier, m ended) (bool, error) {
	if m.Empty {
		_, err := q.Exec(ctx, `DELETE FROM recordings WHERE id = ? AND state = ?`, m.ID, StateRecording)
		return err == nil, err
	}
	var paused int64
	for _, ps := range m.Pauses {
		paused += ps.ToMS - ps.FromMS
	}
	res, err := q.Exec(ctx, `UPDATE recordings SET ended_at = ?, state = ?, pauses = ?, paused_ms = ?, limit_ms = ?,
		cut_reason = ?, cut_from = ?, cut_to = ?,
		no_transcript = CASE WHEN ? = 1 THEN 1 ELSE no_transcript END WHERE id = ? AND state = ?`,
		store.TimeValue(m.At), StateProcessing, storedStretches(m.Pauses, m.Missing), paused, m.LimitMS,
		m.Cut.stored(), optTimeValue(m.Cut.From), optTimeValue(m.Cut.To), boolInt(m.NoTranscript), m.ID, StateRecording)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
