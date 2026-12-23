package voicemail

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// Take is something a person speaks into their own phone for the console:
// a prompt, an announcement (#234). The server rings their extension and
// records after the tone, and keeps the take in memory for the page that
// asked, which plays it and uploads it like a file once the person saves
// it. Nothing a caller hears changes before that.
type Take struct {
	ID     string `json:"id"`
	CallID string `json:"call_id"`
	State  string `json:"state"`
}

// The states of a take.
const (
	TakeRinging   = "ringing"
	TakeRecording = "recording"
	TakeReady     = "ready"
	TakeFailed    = "failed"
)

const (
	// takeLimit is the longest take, takeQuiet the pause that ends one.
	takeLimit = 5 * time.Minute
	takeQuiet = 10 * time.Second
	// takeKept is how long a take waits to be saved.
	takeKept = 15 * time.Minute
	// maxTakes is how many takes the server holds at once, one per account
	// (five minutes are about 5 MB).
	maxTakes = 20
)

// ErrTooManyTakes refuses a take while the server holds maxTakes of others.
var ErrTooManyTakes = &Problem{Status: 409, Code: "phone_recordings_busy"}

type take struct {
	Take
	audio []byte
	timer *time.Timer
}

// RequestTake rings the account's extension and records what the person
// says when they answer. An earlier take of the account goes, with its call
// when that still rings or records: a person has one at a time.
func (s *Service) RequestTake(ctx context.Context, accountID, extensionID int64) (Take, error) {
	t := &take{Take: Take{ID: randomToken(8), State: TakeRinging}}
	s.mu.Lock()
	calls := s.calls
	if calls == nil {
		s.mu.Unlock()
		return Take{}, ErrNoPhone
	}
	if s.takes[accountID] == nil && len(s.takes) >= maxTakes {
		s.mu.Unlock()
		return Take{}, ErrTooManyTakes
	}
	earlier := ""
	if old := s.takes[accountID]; old != nil {
		old.timer.Stop()
		earlier = old.CallID
	}
	s.takes[accountID] = t
	t.timer = time.AfterFunc(takeKept, func() { s.dropTake(accountID, t) })
	s.mu.Unlock()
	if earlier != "" {
		endTakeCall(ctx, calls, earlier)
	}
	id, err := calls.MakeCall(ctx, engine.CallRequest{ExtensionID: idText(extensionID), Own: true, Then: &takeApp{s: s, take: t, extension: extensionID}})
	if err != nil {
		s.dropTake(accountID, t)
		return Take{}, err
	}
	s.mu.Lock()
	t.CallID = id
	now, replaced := t.Take, s.takes[accountID] != t
	s.mu.Unlock()
	if replaced {
		// Another request or a cancel came while this one's phone began to
		// ring
		endTakeCall(ctx, calls, id)
	}
	return now, nil
}

// CancelTake drops the account's take and ends its call, whether it rings
// or records; false when there is none.
func (s *Service) CancelTake(ctx context.Context, accountID int64) bool {
	s.mu.Lock()
	t, calls := s.takes[accountID], s.calls
	call := ""
	if t != nil {
		call = t.CallID
	}
	s.mu.Unlock()
	if t == nil {
		return false
	}
	// A call that is still being placed sees that its take is gone
	s.dropTake(accountID, t)
	if call != "" && calls != nil {
		endTakeCall(ctx, calls, call)
	}
	return true
}

func endTakeCall(ctx context.Context, calls CallPlacer, id string) {
	if err := calls.HangUp(ctx, id); err != nil && !errors.Is(err, engine.ErrCallNotFound) {
		logging.Logf("voicemail", "WARN: a recording by phone did not end: %v", err)
	}
}

func (s *Service) dropTake(accountID int64, t *take) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t.timer.Stop()
	if s.takes[accountID] == t {
		delete(s.takes, accountID)
	}
}

// TakeOf is the account's take with its audio (WAV) once it is ready.
func (s *Service) TakeOf(accountID int64) (Take, []byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.takes[accountID]
	if t == nil {
		return Take{}, nil, false
	}
	return t.Take, t.audio, true
}

func (s *Service) setTake(t *take, state string, audio []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t.State, t.audio = state, audio
}

// takeApp is the call of a take once the person answered.
type takeApp struct {
	voice
	s         *Service
	take      *take
	extension int64
	rec       string
	recording bool
}

func (a *takeApp) Name() string { return "phone_recording" }

func (a *takeApp) Enter(c *engine.Call) {
	a.player = prompts.Player{Languages: prompts.Languages("", "", "", a.s.o.DefaultLanguage()), Now: a.s.o.Now,
		Department: c.DepartmentID(), Extension: idText(a.extension)}
	if snap := a.s.current(); snap != nil {
		// The person hears the languages of their own box
		if b, ok := snap.boxes[snap.byExtension[a.extension]]; ok {
			a.player = a.s.player(snap, b)
		}
	}
	if a.s.o.Library != nil {
		a.player.Library = a.s.o.Library()
	}
	if err := c.Answer(); err != nil {
		a.fail(c)
		return
	}
	c.StartSegment(SegmentKind, "")
	a.alone(c, func(c *engine.Call) {
		a.say(c, a.record, say("voicemail.record_after_tone"), say("tone.beep"))
	})
}

func (a *takeApp) fail(c *engine.Call) {
	a.s.setTake(a.take, TakeFailed, nil)
	c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
}

func (a *takeApp) record(c *engine.Call) {
	a.rec = a.s.byPhone(takePrefix + c.ID)
	if err := c.StartRecording(c.Caller(), asterisk.RecordRequest{Name: a.rec, Format: RecordFormat, IfExists: "overwrite",
		TerminateOn: "#", MaxDuration: takeLimit, MaxSilence: takeQuiet}); err != nil {
		a.fail(c)
		return
	}
	a.recording = true
	a.s.setTake(a.take, TakeRecording, nil)
}

func (a *takeApp) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg != nil && leg == c.Caller() && leg.Gone {
		c.End(OutcomeVoicemail, engine.EndedByCaller, asterisk.CauseNormal)
		return
	}
	switch e := ev.(type) {
	case asterisk.RecordingFinished:
		if a.recording && e.Recording.Name == a.rec {
			a.recording = false
			a.keep()
			a.say(c, func(c *engine.Call) { c.End(OutcomeVoicemail, engine.EndedBySystem, asterisk.CauseNormal) }, say("recording.stopped"))
		}
		return
	case asterisk.RecordingFailed:
		if a.recording && e.Recording.Name == a.rec {
			a.recording = false
			a.fail(c)
		}
		return
	}
	a.event(c, leg, ev)
}

func (a *takeApp) Timer(c *engine.Call, name string) { a.timer(c, name) }

// Leave keeps what the person said before they hung up.
func (a *takeApp) Leave(c *engine.Call) {
	a.stop(c)
	if a.recording {
		a.recording = false
		a.keep()
		return
	}
	if a.rec == "" {
		a.s.setTake(a.take, TakeFailed, nil)
	}
}

// keep fetches the recording from Asterisk, where it goes, into the take.
func (a *takeApp) keep() {
	a.s.jobs.Add(1)
	go func() {
		defer a.s.jobs.Done()
		ctx, cancel := context.WithTimeout(context.Background(), a.s.o.FetchTimeout+10*time.Second)
		defer cancel()
		data, err := a.s.fetchTake(ctx, a.rec)
		if err != nil {
			logging.Logf("voicemail", "WARN: a recording made by phone was not kept: %v", err)
			a.s.setTake(a.take, TakeFailed, nil)
			return
		}
		a.s.setTake(a.take, TakeReady, data)
	}()
}

func (s *Service) fetchTake(ctx context.Context, name string) ([]byte, error) {
	s.mu.Lock()
	rec := s.recordings
	s.mu.Unlock()
	if rec == nil {
		return nil, errors.New("no link to Asterisk")
	}
	defer s.byPhoneDone(name)
	data, err := s.fetchComplete(ctx, rec, name)
	dctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if derr := rec.DeleteStoredRecording(dctx, name); derr != nil && !errors.Is(derr, asterisk.ErrNotFound) {
		logging.Logf("voicemail", "WARN: removing the recording %s from Asterisk: %v", name, derr)
	}
	return data, err
}
