package voicemail

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// Recordings is how the server reads and removes what Asterisk recorded:
// *ari.Client has both. The server reads a recording over ARI, so it needs
// no rights on Asterisk's spool folder.
type Recordings interface {
	StoredRecording(ctx context.Context, name string, w io.Writer) error
	DeleteStoredRecording(ctx context.Context, name string) error
}

// maxStoredRecording is the largest recording the service reads: an hour
// of 8 kHz 16-bit audio is about 58 MB.
const maxStoredRecording = 64 << 20

// errRecordingTooLarge is what readStored answers for a larger one.
var errRecordingTooLarge = errors.New("the recording is too large")

// readStored reads a finished recording into memory, up to
// maxStoredRecording.
func readStored(ctx context.Context, rec Recordings, name string) ([]byte, error) {
	var b cappedBuffer
	if err := rec.StoredRecording(ctx, name, &b); err != nil {
		return nil, err
	}
	return b.buf.Bytes(), nil
}

// cappedBuffer is a bytes.Buffer that refuses to grow past
// maxStoredRecording.
type cappedBuffer struct{ buf bytes.Buffer }

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > maxStoredRecording {
		return 0, errRecordingTooLarge
	}
	return c.buf.Write(p)
}

// Lamps sets the message lamps of an extension's devices:
// *presence.Service has it.
type Lamps interface {
	SetMessages(ctx context.Context, extensionID int64, newMessages, oldMessages int) error
}

// Transcriber makes the transcripts of new messages. The speech part
// implements it (package transcripts) and sets it with
// Service.SetTranscriber; until then messages have no transcript.
type Transcriber interface {
	// Takes reports whether a new message of box b gets a transcript:
	// an engine is chosen and ready. The mail about such a message waits
	// for its transcript.
	Takes(b Box) bool
	// Queue asks for the transcript of a stored message; language is
	// the box's prompt language. The speech part calls FinishTranscript
	// when the transcript is done or failed.
	Queue(m Message, b Box, language string)
}

// Options are what a Service is made of. DB and Secret are required.
type Options struct {
	DB     *store.DB
	Secret string
	// Bus receives live voicemail events for /ws/console-events.
	Bus *events.Bus
	// MediaDir is the media folder; messages and greetings go under
	// MediaDir/voicemail.
	MediaDir string
	// DataDir is the server's data folder, where messages wait while the drive
	// with the others is away (WaitingDir); "" is MediaDir. DiskFull reports
	// whether its disk would be full with more bytes; nil is never.
	DataDir  string
	DiskFull func(ctx context.Context, more int64) bool
	// Library gives the prompts calls hear; nil plays nothing.
	Library func() *prompts.Library
	// DefaultLanguage is the server's language for prompts.
	DefaultLanguage func() string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Refresh is how often the service reads the boxes again without a
	// change. Zero means 30 seconds.
	Refresh time.Duration
	// FetchTimeout is how long the service waits for a recording to be
	// complete after the caller hung up. Zero means 15 seconds.
	FetchTimeout time.Duration
}

// Folder is the media folder's subfolder of voicemail.
const Folder = "voicemail"

// MessagesFolder is the media folder's subfolder of the recordings. Its
// marker (copies.Here) tells whether the drive with them is there, also one
// that holds nothing but them.
const MessagesFolder = Folder + "/messages"

// Service is the voicemail of one server. Make one with New, give it the
// link with Attach and run it with Run.
type Service struct {
	o    Options
	pins *PINs
	// tries counts the wrong PINs of each caller.
	tries callerTries

	mu   sync.Mutex
	snap *snapshot
	// refreshing makes refreshes run one at a time: one that read the
	// settings before a change must not store its snapshot after one that
	// read the change (#1154, #1166)
	refreshing sync.Mutex
	// settingsRead, when set (tests only), runs in each refresh right after
	// it read the settings
	settingsRead func()
	bus          *events.Bus
	recordings   Recordings
	lamps        Lamps
	linkChanged  func()
	// directory makes calling's directory read the tables again (Follow).
	directory   func()
	dests       *engine.Destinations
	mailer      Mailer
	transcriber Transcriber
	push        func(box, message int64, at time.Time)
	audit       func(ctx context.Context, q store.Querier, action string, box Box, details map[string]any) error
	pushed      map[int64][2]int
	takes       map[int64]*take // by account
	// recordingNow are the names of what people record by phone on this
	// server until it is fetched; sweepAt is when Asterisk's folder is
	// looked through for others, connected that a connection just came.
	recordingNow map[string]bool
	sweepAt      time.Time
	connected    bool
	calls        CallPlacer
	statuses     Statuses
	archive      *copies.Targets

	// waitMu keeps a move of a waiting message and the removal of its file
	// apart; broughtAt is when bringBack last ran.
	waitMu    sync.Mutex
	broughtAt time.Time

	kick chan struct{}
	// moved says that a message was moved to another box (FollowMoves).
	moved   chan struct{}
	jobs    sync.WaitGroup
	pending atomic.Int64
}

// CallPlacer rings an extension's device and places a call from it, as
// the call control API does: *pbx.Service has it.
type CallPlacer interface {
	MakeCall(ctx context.Context, req engine.CallRequest) (string, error)
	HangUp(ctx context.Context, id string, opts ...engine.ControlOption) error
}

// Statuses reads and changes the status of an extension for the dial-in
// menu: *forwarding.Store has it.
type Statuses interface {
	GetStatus(ctx context.Context, q store.Querier, extensionID int64) (forwarding.StatusInfo, error)
	SetStatusByMenu(ctx context.Context, extensionID int64, st forwarding.Status, callID string) error
}

// SetStatuses lets the dial-in menu change the status of the extension that
// dialled it.
func (s *Service) SetStatuses(st Statuses) {
	s.mu.Lock()
	s.statuses = st
	s.mu.Unlock()
}

func (s *Service) statusStore() Statuses {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statuses
}

// greetingRequest is a greeting someone asked to record by phone.
type greetingRequest struct {
	boxID     int64
	kind      string
	accountID int64
}

// New returns a service.
func New(o Options) (*Service, error) {
	if o.DB == nil {
		return nil, errors.New("voicemail: a store is required")
	}
	pins, err := NewPINs(o.Secret)
	if err != nil {
		return nil, err
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Refresh <= 0 {
		o.Refresh = 30 * time.Second
	}
	if o.FetchTimeout <= 0 {
		o.FetchTimeout = 15 * time.Second
	}
	if o.DefaultLanguage == nil {
		o.DefaultLanguage = func() string { return "en" }
	}
	return &Service{o: o, pins: pins, bus: o.Bus, kick: make(chan struct{}, 1), moved: make(chan struct{}, 1), pushed: map[int64][2]int{}, takes: map[int64]*take{}, recordingNow: map[string]bool{}}, nil
}

// DB is the store.
func (s *Service) DB() *store.DB { return s.o.DB }

// PINs hashes and checks PINs.
func (s *Service) PINs() *PINs { return s.pins }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.o.Now() }

// Attach gives the service what it needs of the link to Asterisk: where
// recordings are read, the message lamps, and the function that writes
// Asterisk's configuration again (after a box was added or removed).
func (s *Service) Attach(rec Recordings, lamps Lamps, changed func()) {
	s.mu.Lock()
	s.recordings, s.lamps, s.linkChanged = rec, lamps, changed
	s.pushed = map[int64][2]int{}
	s.mu.Unlock()
	s.Changed()
}

// Follow reads the boxes again after a change of calling, and has calling's
// directory read its tables again after a box came, went or changed its
// number or company. In multi-company mode a call reaches only the boxes the
// directory knows, and those of new extensions are made after its reading.
func (s *Service) Follow(c *calling.Store) {
	s.mu.Lock()
	s.directory = c.Directory().Invalidate
	s.mu.Unlock()
	c.OnChange(s.Changed)
}

// SetCalls gives the service the call control it rings a phone with to
// record a greeting.
func (s *Service) SetCalls(c CallPlacer) {
	s.mu.Lock()
	s.calls = c
	s.mu.Unlock()
}

// SetPush sends a notice after a new message commits to the store.
func (s *Service) SetPush(fn func(box, message int64, at time.Time)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.push = fn
}

// SetTranscriber sets what makes transcripts of new messages.
func (s *Service) SetTranscriber(t Transcriber) {
	s.mu.Lock()
	s.transcriber = t
	s.mu.Unlock()
}

// SetAudit sets how the service writes the audit entries of changes made
// by phone (a PIN, a greeting, a deleted message) and of new messages.
func (s *Service) SetAudit(f func(ctx context.Context, q store.Querier, action string, box Box, details map[string]any) error) {
	s.mu.Lock()
	s.audit = f
	s.mu.Unlock()
}

func (s *Service) writeAudit(ctx context.Context, q store.Querier, action string, box Box, details map[string]any) error {
	s.mu.Lock()
	f := s.audit
	s.mu.Unlock()
	if f == nil {
		return nil
	}
	return f(ctx, q, action, box, details)
}

// Changed says that boxes, members or messages changed: the service reads
// the boxes again and sets the lamps.
func (s *Service) Changed() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Observe takes the events of Asterisk: after a new connection the lamps
// are set again. It never blocks.
func (s *Service) Observe(ev asterisk.Event) {
	if _, ok := ev.(asterisk.ConnectionRestored); ok {
		s.mu.Lock()
		s.pushed = map[int64][2]int{}
		s.sweepAt, s.connected = s.o.Now(), true
		s.mu.Unlock()
		s.Changed()
	}
}

// Run keeps the boxes and the lamps up to date until ctx ends. Every
// extension gets its box here.
func (s *Service) Run(ctx context.Context) error {
	tick := time.NewTicker(s.o.Refresh)
	defer tick.Stop()
	// A move between companies changes who listens to a box: the lamps
	// follow at once (#766)
	var moved <-chan events.Event
	if bus := s.liveBus(); bus != nil {
		sub := bus.Subscribe(events.TypeAccessChanged)
		defer bus.Unsubscribe(sub)
		moved = sub.Ch
	}
	s.step(ctx)
	for {
		select {
		case <-ctx.Done():
			s.jobs.Wait()
			return nil
		case <-s.kick:
		case <-moved:
		case <-tick.C:
		}
		s.step(ctx)
	}
}

// Wait waits for the messages and greetings that are being saved.
func (s *Service) Wait() { s.jobs.Wait() }

func (s *Service) step(ctx context.Context) {
	if now := s.o.Now(); now.Sub(s.broughtAt) >= time.Minute {
		s.broughtAt = now
		if _, err := s.bringBack(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("voicemail", "WARN: looking after the messages that wait for their drive: %v", err)
		}
		if err := s.bringGreetingsBack(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("voicemail", "WARN: looking after the greetings that wait for their drive: %v", err)
		}
	}
	s.removeLeftovers(ctx)
	if err := s.Refresh(ctx); err != nil {
		if ctx.Err() == nil {
			logging.Logf("voicemail", "WARN: reading the boxes: %v", err)
		}
		return
	}
	s.pushLamps(ctx)
}

// Refresh makes the boxes of new extensions and reads every box again.
func (s *Service) Refresh(ctx context.Context) error {
	s.refreshing.Lock()
	defer s.refreshing.Unlock()
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil {
		return err
	}
	s.mu.Lock()
	hook := s.settingsRead
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	var made bool
	if err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		var err error
		made, err = EnsureBoxes(ctx, tx, set.DefaultDelivery, s.o.Now())
		return err
	}); err != nil {
		return err
	}
	snap, err := loadSnapshot(ctx, s.o.DB, set)
	if err != nil {
		return err
	}
	s.mu.Lock()
	old := s.snap
	s.snap = snap
	changed, directory := s.linkChanged, s.directory
	s.mu.Unlock()
	if (old == nil || old.boxSig != snap.boxSig) && directory != nil {
		directory()
	}
	if (made || old == nil || old.mailboxSig != snap.mailboxSig) && changed != nil {
		changed()
	}
	return nil
}

func (s *Service) current() *snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap
}

// fresh returns the snapshot, reading it when there is none yet.
func (s *Service) fresh(ctx context.Context) (*snapshot, error) {
	if snap := s.current(); snap != nil {
		return snap, nil
	}
	if err := s.Refresh(ctx); err != nil {
		return nil, err
	}
	return s.current(), nil
}

// Mailboxes says which extensions have a message lamp: those with a box
// that is on, and the members of shared boxes (presence.Mailboxes).
func (s *Service) Mailboxes(ctx context.Context) (map[int64]bool, error) {
	snap, err := s.fresh(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for ext := range snap.lamps() {
		out[ext] = true
	}
	return out, nil
}

// pushLamps sets the lamps whose counts changed since the last push.
func (s *Service) pushLamps(ctx context.Context) {
	s.mu.Lock()
	lamps := s.lamps
	snap := s.snap
	s.mu.Unlock()
	if lamps == nil || snap == nil {
		return
	}
	for ext, n := range snap.lamps() {
		s.mu.Lock()
		last, ok := s.pushed[ext]
		s.mu.Unlock()
		if ok && last == n {
			continue
		}
		if err := lamps.SetMessages(ctx, ext, n[0], n[1]); err != nil {
			if ctx.Err() == nil {
				logging.Logf("voicemail", "WARN: the message lamp of extension %d: %v", ext, err)
			}
			continue
		}
		s.mu.Lock()
		s.pushed[ext] = n
		s.mu.Unlock()
	}
}

// mediaPath is the absolute path of a file named relative to the media
// folder, or to the data folder while it waits for its drive.
func (s *Service) mediaPath(rel string) (string, error) {
	if (strings.HasPrefix(rel, WaitingDir+"/") || strings.HasPrefix(rel, GreetingsWaitingDir+"/")) && !strings.Contains(rel, "..") {
		return filepath.Join(s.dataDir(), filepath.FromSlash(rel)), nil
	}
	if rel == "" || strings.Contains(rel, "..") || !strings.HasPrefix(rel, Folder+"/") {
		return "", fmt.Errorf("voicemail: %q is no voicemail file", rel)
	}
	return filepath.Join(s.o.MediaDir, filepath.FromSlash(rel)), nil
}

// soundRef is the media reference Asterisk plays a file by: "sound:" and
// the absolute path without the extension.
func (s *Service) soundRef(rel string) string {
	p, err := s.mediaPath(rel)
	if err != nil {
		return ""
	}
	return "sound:" + strings.TrimSuffix(p, filepath.Ext(p))
}

// mkdir makes a folder with mode 2750, as the media folder's own: Asterisk
// reads through the group, which what is made inside keeps (#136).
func mkdir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	st, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSetgid == 0 || st.Mode().Perm() != 0o750 {
		_ = os.Chmod(dir, 0o750|os.ModeSetgid)
	}
	return nil
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// writeFile writes a file into the media folder through a temporary name,
// mode 0640.
func (s *Service) writeFile(rel string, data []byte) error {
	p, err := s.mediaPath(rel)
	if err != nil {
		return err
	}
	if err := mkdir(filepath.Dir(p)); err != nil {
		return err
	}
	tmp := p + ".part"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// removeFile removes a message's file, wherever a move that was cut short left
// one, or a greeting's folder.
func (s *Service) removeFile(rel string) {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	for _, rel := range bothPlaces(rel) {
		p, err := s.mediaPath(rel)
		if err != nil {
			continue
		}
		if err := os.RemoveAll(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			logging.Logf("voicemail", "WARN: removing %s: %v", rel, err)
		}
	}
}

// ReadMessageFile opens a message's recording for the API, also one that is
// gone from the server and has a copy in the archive (fromCopy).
func (s *Service) ReadMessageFile(ctx context.Context, m Message) (*os.File, error) {
	p, err := s.mediaPath(m.file)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return s.fromCopy(ctx, m, p)
	}
	return f, err
}

// Register adds the destination kinds to the engine's registry and keeps
// the registry for the operator key.
func (s *Service) Register(dests *engine.Destinations) {
	s.mu.Lock()
	s.dests = dests
	s.mu.Unlock()
	dests.Register(KindVoicemail, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
		id, ok := parseID(ref.ID)
		if !ok {
			return nil, ErrBoxNotFound
		}
		return s.leave(id, reasonOf(c)), nil
	}))
	dests.Register(KindMenu, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
		dept, _ := strconv.ParseInt(ref.ID, 10, 64)
		return s.menu(dept, ref.ID == ownBoxRef), nil
	}))
}

// reasonOf picks the greeting for a call a destination sent to a box: a
// forward because the extension was busy plays the busy greeting.
func reasonOf(c *engine.Call) string {
	if why, _ := c.Value(engine.ValueForwardReason).(string); why != "" {
		// A rule sends it here now, and its segment is not open yet
		if why == "busy" {
			return ReasonBusy
		}
		return ReasonUnavailable
	}
	segs := c.Record().Segments
	for i := len(segs) - 1; i >= 0; i-- {
		switch segs[i].Result {
		case "busy":
			return ReasonBusy
		case "":
			continue
		default:
			return ReasonUnavailable
		}
	}
	if c.Record().To.ExtensionID == "" {
		return ReasonDirect
	}
	return ReasonUnavailable
}

// ownBoxRef is the menu reference of the dial-in code: the caller's own
// box first.
const ownBoxRef = "own"

// Next sends a call the extension did not answer to its box, when the box
// is on and takes such calls (engine.Config.Next). A blind transfer to an
// extension that does not answer ends there too. Of several extensions the
// call was passed on to the one that rang last takes it; when their box does
// not, the one before.
func (s *Service) Next(c *engine.Call, outcome engine.Outcome) engine.Application {
	reason := ReasonUnavailable
	switch outcome {
	case engine.OutcomeNoAnswer, engine.OutcomeUnavailable:
	case engine.OutcomeBusy:
		reason = ReasonBusy
	default:
		return nil
	}
	snap := s.current()
	if snap == nil {
		return nil
	}
	for _, id := range c.CalledExtensions() {
		ext, ok := parseID(id)
		if !ok {
			continue
		}
		if b, ok := snap.extensionBox(ext); ok && b.Enabled && b.TakeUnanswered {
			return s.leave(b.ID, reason)
		}
	}
	return nil
}

// The dial code features of voicemail, as the feature code table names
// them.
const (
	// FeatureMenu opens the dial-in menu, at the caller's own box first.
	FeatureMenu = "voicemail.menu"
	// FeatureLeave, followed by an extension's or a shared box's number,
	// leaves a message there without ringing. A box of another company is
	// a number without one.
	FeatureLeave = "voicemail.leave"
)

// RegisterDialCodes adds the dial codes of voicemail to the engine.
func (s *Service) RegisterDialCodes(codes *engine.DialCodes) {
	codes.Handle(FeatureMenu, false, func(c *engine.Call, fc engine.FeatureCall) engine.Application {
		return s.menu(0, true)
	})
	codes.Handle(FeatureLeave, true, func(c *engine.Call, fc engine.FeatureCall) engine.Application {
		snap := s.current()
		if snap != nil {
			if b, ok := snap.boxByNumber(fc.Arg); ok && b.Enabled && c.MayReach(engine.Ref{Kind: KindVoicemail, ID: idText(b.ID)}) {
				return s.leave(b.ID, ReasonDirect)
			}
		}
		c.End(engine.OutcomeUnknownNumber, engine.EndedBySystem, asterisk.CauseUnallocated)
		return nil
	})
}

// RequestGreeting rings the account's extension and records a greeting
// of the box when the person answers. It returns the call's id.
func (s *Service) RequestGreeting(ctx context.Context, boxID int64, kind string, accountID, extensionID int64) (string, error) {
	if !validGreeting(kind) {
		return "", ErrGreetingKind
	}
	s.mu.Lock()
	calls := s.calls
	s.mu.Unlock()
	if calls == nil {
		return "", ErrNoPhone
	}
	return calls.MakeCall(ctx, engine.CallRequest{ExtensionID: idText(extensionID), Then: s.recordGreeting(greetingRequest{boxID: boxID, kind: kind, accountID: accountID})})
}

// ErrNoPhone refuses a greeting by phone while the server has no link to
// Asterisk.
var ErrNoPhone = &Problem{Status: 409, Code: "voicemail_no_phone"}

// callerPlayer is the prompt player a caller hears at a box: in the
// language they chose (a menu's language key, a call flow's language
// step), else the box's.
func (s *Service) callerPlayer(c *engine.Call, snap *snapshot, b Box) prompts.Player {
	p := s.player(snap, b)
	if call := c.StringValue(engine.ValueLanguage); call != "" {
		p.Languages = prompts.Languages(call, b.Language, snap.deptLanguage(b.DepartmentID), s.o.DefaultLanguage())
	}
	return p
}

// player is the prompt player of a box.
func (s *Service) player(snap *snapshot, b Box) prompts.Player {
	var lib *prompts.Library
	if s.o.Library != nil {
		lib = s.o.Library()
	}
	dept := ""
	if snap != nil {
		dept = snap.deptLang[b.DepartmentID]
	}
	p := prompts.Player{Library: lib, Languages: prompts.Languages("", b.Language, dept, s.o.DefaultLanguage()), Now: s.o.Now,
		Department: strconv.FormatInt(b.DepartmentID, 10)}
	if b.ExtensionID != nil {
		p.Extension = strconv.FormatInt(*b.ExtensionID, 10)
	}
	return p
}

// background runs work outside the engine's loop (engine.Call.Background)
// and counts it, so tests know when nothing is left to wait for.
func (s *Service) background(c *engine.Call, timeout time.Duration, work func(ctx context.Context) error, done func(c *engine.Call, err error)) {
	s.pending.Add(1)
	c.BackgroundSettled(timeout, work, done, func() { s.pending.Add(-1) })
}

// deptLanguage is a department's language, "" for none.
func (snap *snapshot) deptLanguage(dept int64) string {
	if snap == nil {
		return ""
	}
	return snap.deptLang[dept]
}
