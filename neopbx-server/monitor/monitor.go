// Package monitor lets a supervisor listen to a live call, whisper to the
// agent, or barge in (docs/supervisor.md). The supervisor's device rings
// or dials, and once it is up the engine makes a snoop channel on the
// agent's channel of the other call and bridges it with the supervisor:
//
//	mode     snoop spy  snoop whisper  supervisor hears  who hears the supervisor
//	listen   both       none           agent and caller  nobody
//	whisper  both       out            agent and caller  the agent
//	barge    both       both           agent and caller  agent and caller
//
// The monitoring call is a call of its own in the engine and the journal
// (segments listen, whisper, barge with the target call), so the call
// listened to and its parties learn nothing, unless the tone setting asks
// for a tone into their call. Emergency calls are never listened to.
//
// Who may listen to whom is the server's decision (Options.Authorize): the
// dial codes ask it before anything is connected; the API asks before it
// starts the call.
package monitor

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Mode is how a supervisor takes part in a call.
type Mode string

// The modes.
const (
	Listen  Mode = "listen"
	Whisper Mode = "whisper"
	Barge   Mode = "barge"
)

// Modes lists the modes in order.
var Modes = []Mode{Listen, Whisper, Barge}

// Valid reports whether m is a mode.
func (m Mode) Valid() bool { return m == Listen || m == Whisper || m == Barge }

// Directions returns the snoop channel's spy and whisper directions of a
// mode, seen from the agent's channel.
func (m Mode) Directions() (spy, whisper asterisk.Direction) {
	switch m {
	case Whisper:
		return asterisk.DirectionBoth, asterisk.DirectionOut
	case Barge:
		return asterisk.DirectionBoth, asterisk.DirectionBoth
	}
	return asterisk.DirectionBoth, asterisk.DirectionNone
}

// The features of the dial codes in the feature code table. Each takes
// an extension's number after it: *80201 listens to extension 201.
const (
	FeatureListen  = "monitor.listen"
	FeatureWhisper = "monitor.whisper"
	FeatureBarge   = "monitor.barge"
)

// FeatureModes maps each feature to its mode.
var FeatureModes = map[string]Mode{FeatureListen: Listen, FeatureWhisper: Whisper, FeatureBarge: Barge}

// The keys a supervisor presses during a session to change the mode, as
// Asterisk's ChanSpy has them.
var modeKeys = map[string]Mode{"4": Listen, "5": Whisper, "6": Barge}

// The sources of a session.
const (
	SourceDialCode = "dial_code"
	SourceAPI      = "api"
)

// The reasons a session is refused or ends.
const (
	ReasonNoCall     = "no_call"
	ReasonNotAllowed = "not_allowed"
	ReasonEmergency  = "emergency"
	ReasonFailed     = "failed"
)

// The prompts the dial codes play when they refuse (docs/prompts.md).
const (
	PromptNoCall  = "status.monitor_no_call"
	PromptRefused = "status.monitor_refused"
	// PromptTone is the tone the parties hear when someone starts to
	// listen and the setting asks for it.
	PromptTone = "tone.monitor"
)

// Session is a supervisor listening to a call.
type Session struct {
	// CallID is the monitoring call.
	CallID                string
	SupervisorExtensionID string
	SupervisorDeviceID    string
	Mode                  Mode
	// Target is the call and party listened to.
	TargetCallID      string
	TargetExtensionID string
	DepartmentID      string
	Source            string
	StartedAt         time.Time
	// Began is when the monitoring call began, before the listening did:
	// it says whose the supervisor's extension was (engine.Person).
	Began time.Time
}

// Change is what Options.Record gets: a session that started, changed its
// mode, ended, or was refused.
type Change struct {
	// Kind is started, mode_changed, ended or refused.
	Kind    string
	Session Session
	// From is the mode before a mode change.
	From Mode
	// Reason says why a session was refused.
	Reason string
	At     time.Time
}

// Options are what the service needs.
type Options struct {
	// Authorize decides whether the supervisor's extension may listen to
	// the target. It runs outside the engine's loop and may read the
	// store. Nil allows nothing through the dial codes.
	Authorize func(ctx context.Context, supervisorExtensionID string, t engine.Target) error
	// Record gets every change, in the engine's loop: it must not block.
	Record func(Change)
	// Tone reports whether the call's parties hear a tone when someone
	// starts to listen. Nil means no tone.
	Tone func() bool
	// Media resolves a prompt to the media Asterisk plays, nil when it
	// has none. Without it refusals only hang up.
	Media func(c *engine.Call, key string) []string
	// PromptTimeout ends a refused call when its prompt never finishes;
	// the default is 20 seconds.
	PromptTimeout time.Duration
}

// Service runs the sessions.
type Service struct {
	o   Options
	eng *engine.Engine
}

// New returns a service.
func New(o Options) *Service {
	if o.PromptTimeout <= 0 {
		o.PromptTimeout = 20 * time.Second
	}
	return &Service{o: o}
}

// Attach gives the service the engine it starts sessions in.
func (s *Service) Attach(e *engine.Engine) {
	s.eng = e
	e.OnMove(s.moved)
	e.OnEmergency(s.emergency)
}

// emergency ends every session that listens to a call that became an
// emergency call, as such a call is refused at the start (P138b): the
// snoop channel goes at once, and the supervisor hears why.
func (s *Service) emergency(c *engine.Call) {
	s.eng.EachCall(func(mc *engine.Call) {
		a, ok := mc.App().(*app)
		if !ok || a.refused || a.target.CallID != c.ID {
			return
		}
		a.changes++
		if a.snoop != nil {
			mc.Hangup(a.snoop, asterisk.CauseNormal, engine.LegResult("emergency"))
			a.snoop = nil
		}
		a.refuse(mc, ReasonEmergency)
	})
}

// moved follows a party that moved its call to another of its devices
// (docs/own-devices.md): every session that listens to that party makes a
// new snoop channel on the new leg, so it goes on.
func (s *Service) moved(c *engine.Call, from, to *engine.Leg) {
	s.eng.EachCall(func(mc *engine.Call) {
		a, ok := mc.App().(*app)
		if !ok || !a.active || a.target.CallID != c.ID || a.target.Party.ExtensionID != from.Device.ExtensionID {
			return
		}
		a.resnoop(context.Background(), mc, a.mode, "moved", a.changes, func(err error) {
			if err != nil {
				mc.Logger().Warn("could not follow the party listened to after it moved", "err", err)
			}
		})
	})
}

// The errors of the service.
var (
	ErrNotRunning = errors.New("monitor: the call engine does not run")
	ErrNotSession = errors.New("monitor: this call listens to no other call")
	ErrMode       = errors.New("monitor: unknown mode")
	// ErrReplaced answers a mode change that waited for the call's
	// recording to stop when a later change of the same session came
	// first: the last request wins.
	ErrReplaced = errors.New("monitor: a later mode change replaced this one")
)

// RegisterFeatures adds the dial codes to the engine's features.
func (s *Service) RegisterFeatures(f *engine.DialCodes) {
	for feature, mode := range FeatureModes {
		f.Handle(feature, true, func(c *engine.Call, fc engine.FeatureCall) engine.Application {
			return &app{s: s, mode: mode, number: fc.Arg, source: SourceDialCode}
		})
	}
}

// StartRequest starts a session through the API: the supervisor's device
// (or every online device of the extension) rings, and once it answers it
// joins the call in the mode. The caller of Start has decided that the
// supervisor may.
type StartRequest struct {
	SupervisorExtensionID string
	DeviceID              string
	Mode                  Mode
	CallID                string
	// ExtensionID is the party listened to; empty for the party that
	// answered the call.
	ExtensionID string
}

// Start rings the supervisor's devices and returns the monitoring call's
// id.
func (s *Service) Start(ctx context.Context, req StartRequest) (string, error) {
	if s.eng == nil {
		return "", ErrNotRunning
	}
	if !req.Mode.Valid() {
		return "", ErrMode
	}
	a := &app{s: s, mode: req.Mode, callID: req.CallID, extensionID: req.ExtensionID, authorized: true, source: SourceAPI}
	return s.eng.MakeCall(ctx, engine.CallRequest{ExtensionID: req.SupervisorExtensionID, DeviceID: req.DeviceID, Then: a})
}

// Target answers the party of a live call a supervisor would listen to,
// for the API's checks before Start.
func (s *Service) Target(ctx context.Context, callID, extensionID, supervisorExtensionID string) (engine.Target, error) {
	if s.eng == nil {
		return engine.Target{}, ErrNotRunning
	}
	return s.eng.Target(ctx, callID, extensionID, supervisorExtensionID)
}

// SetMode changes the mode of a session.
func (s *Service) SetMode(ctx context.Context, callID string, mode Mode) error {
	if s.eng == nil {
		return ErrNotRunning
	}
	if !mode.Valid() {
		return ErrMode
	}
	// A barge may wait for the call's recording to stop: the answer comes
	// once the mode changed or was refused.
	out := make(chan error, 1)
	if err := s.eng.WithCall(ctx, callID, func(c *engine.Call) error {
		a, ok := c.App().(*app)
		if !ok || !a.active {
			return ErrNotSession
		}
		a.setMode(ctx, c, mode, func(err error) { out <- err })
		return nil
	}); err != nil {
		return err
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		// The request ended: no later round carries the change out. One
		// the loop ran meanwhile has its answer in out.
		_ = s.eng.WithCall(context.Background(), callID, func(*engine.Call) error { return nil })
		select {
		case err := <-out:
			return err
		default:
			return ctx.Err()
		}
	}
}

// Sessions lists the sessions that run, oldest first.
func (s *Service) Sessions(ctx context.Context) ([]Session, error) {
	if s.eng == nil {
		return nil, ErrNotRunning
	}
	calls, err := s.eng.Calls(ctx)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, c := range calls {
		if c.Monitor == nil || c.State != engine.CallTalking {
			continue
		}
		out = append(out, Session{
			CallID: c.ID, SupervisorExtensionID: c.From.ExtensionID, SupervisorDeviceID: c.From.DeviceID,
			Mode: Mode(c.Monitor.Mode), TargetCallID: c.Monitor.CallID, TargetExtensionID: c.Monitor.ExtensionID,
			DepartmentID: c.Monitor.DepartmentID, StartedAt: c.AnsweredAt, Began: c.StartedAt,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out, nil
}

// app is the monitoring call's application.
type app struct {
	s          *Service
	mode       Mode
	source     string
	authorized bool
	// number is the extension's number a dial code named; callID and
	// extensionID the target the API named.
	number      string
	callID      string
	extensionID string

	target   engine.Target
	snoop    *engine.Leg
	bridged  bool
	active   bool
	refused  bool
	playback asterisk.PlaybackID
	started  time.Time
	// changes counts the supervisor's mode changes: one that waits for
	// the call's recording to stop goes ahead only while no later one
	// came (P138b: the last request wins).
	changes int
}

// The application's timers.
const (
	timerAuthorize = "monitor.authorize"
	timerPrompt    = "monitor.prompt"
)

// authorized is the result of Authorize as the call keeps it.
type authorized struct{ err error }

func (a *app) Name() string { return "monitor" }

func (a *app) Enter(c *engine.Call) {
	ext := a.extensionID
	if a.number != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		dest, err := c.Directory().ResolveNumber(ctx, a.number)
		cancel()
		if err != nil || dest.Kind != engine.DestinationExtension {
			a.refuse(c, ReasonNoCall)
			return
		}
		ext = dest.Extension.ID
		if ext == "" {
			ext = dest.ID
		}
	} else if a.source == SourceDialCode {
		a.refuse(c, ReasonNoCall)
		return
	}
	a.extensionID = ext
	t, err := c.TargetOf(a.callID, ext)
	if err != nil {
		reason := ReasonNoCall
		if errors.Is(err, engine.ErrMonitorRefused) {
			reason = ReasonNotAllowed
			if t.Emergency {
				reason = ReasonEmergency
			}
		}
		a.refuse(c, reason)
		return
	}
	a.target = t
	// Marked at once, so the live events of this call go only to those
	// who may listen in. At another company's extension Authorize comes
	// first (Timer)
	if a.authorized || a.reaches(c) {
		a.mark(c)
	}
	if a.authorized {
		a.connect(c)
		return
	}
	if a.s.o.Authorize == nil {
		a.refuse(c, ReasonNotAllowed)
		return
	}
	sup, auth := c.Caller().Device.ExtensionID, a.s.o.Authorize
	c.Await(timerAuthorize, 10*time.Second, func(ctx context.Context) any {
		return authorized{err: auth(ctx, sup, t)}
	})
}

func (a *app) Timer(c *engine.Call, name string) {
	switch name {
	case timerAuthorize:
		res, _ := c.Value(timerAuthorize).(authorized)
		c.SetValue(timerAuthorize, nil)
		if res.err != nil {
			a.refuse(c, ReasonNotAllowed)
			return
		}
		if c.MonitorOf() == nil {
			a.mark(c)
		}
		a.connect(c)
	case timerPrompt:
		c.End(engine.OutcomeFeature, engine.EndedBySystem, asterisk.CauseRejected)
	}
}

// reaches reports whether the extension belongs to the supervisor's own
// company; outside multi-company mode every one does.
func (a *app) reaches(c *engine.Call) bool {
	return c.MayReach(engine.Ref{Kind: engine.DestinationExtension, ID: a.extensionID})
}

// mark makes the call a monitoring call for its live events.
func (a *app) mark(c *engine.Call) {
	c.SetMonitor(&engine.Monitor{Mode: string(a.mode), CallID: a.target.CallID, ExtensionID: a.target.Party.ExtensionID, DepartmentID: a.target.DepartmentID})
}

// session is the session as Options.Record gets it.
func (a *app) session(c *engine.Call) Session {
	return Session{
		CallID: c.ID, SupervisorExtensionID: c.Caller().Device.ExtensionID, SupervisorDeviceID: c.Caller().Device.ID,
		Mode: a.mode, TargetCallID: a.target.CallID, TargetExtensionID: a.target.Party.ExtensionID,
		DepartmentID: a.target.DepartmentID, Source: a.source, StartedAt: a.started,
	}
}

func (a *app) record(c *engine.Call, ch Change) {
	if a.s.o.Record == nil {
		return
	}
	ch.Session = a.session(c)
	ch.At = c.Now()
	a.s.o.Record(ch)
}

// connect makes the snoop channel; bridging waits for its StasisStart
// because Asterisk answers POST /channels/{id}/snoop before the snoop
// channel enters the application.
func (a *app) connect(c *engine.Call) {
	spy, whisper := a.mode.Directions()
	// A barge may wait for the call's recording to stop (Guarded).
	c.Guarded(context.Background(), func() error {
		if c.Ended() || c.App() != a {
			return nil
		}
		leg, err := c.Snoop(a.target, spy, whisper)
		if err != nil {
			return err
		}
		a.snoop = leg
		a.bridged = false
		return nil
	}, func(err error) {
		if err == nil || c.Ended() || c.App() != a {
			return
		}
		reason := ReasonNoCall
		switch {
		case errors.Is(err, engine.ErrMonitorRefused):
			reason = ReasonEmergency
		case !errors.Is(err, engine.ErrCallNotFound) && !errors.Is(err, engine.ErrNotAnswered) && !errors.Is(err, engine.ErrNotParty):
			reason = ReasonFailed
		}
		a.refuse(c, reason)
	})
}

// attachSnoop bridges the snoop channel once it has entered Stasis. For
// the initial snoop it also bridges the supervisor and starts the session.
func (a *app) attachSnoop(c *engine.Call, leg *engine.Leg) {
	if !a.active {
		if err := c.BridgeLeg(c.Caller()); err != nil {
			a.snoop = nil
			c.Hangup(leg, asterisk.CauseNormal, engine.LegFailed)
			a.refuse(c, ReasonFailed)
			return
		}
		if err := c.BridgeLeg(leg); err != nil {
			a.snoop = nil
			c.Hangup(leg, asterisk.CauseNormal, engine.LegFailed)
			a.refuse(c, ReasonFailed)
			return
		}
		a.bridged = true
		a.active = true
		a.started = c.Now()
		c.MarkAnswered(c.Caller(), string(a.mode))
		c.SetSegmentTarget(engine.Ref{Kind: "call", ID: a.target.CallID}, a.target.Party.ExtensionID)
		if a.s.o.Tone != nil && a.s.o.Tone() {
			a.tone(c)
		}
		a.record(c, Change{Kind: "started"})
		return
	}
	if err := c.BridgeLeg(leg); err != nil {
		c.Logger().Warn("could not bridge the monitoring snoop", "err", err)
		c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
		return
	}
	a.bridged = true
}

// tone plays the monitoring tone into the target call.
func (a *app) tone(c *engine.Call) {
	media := []string{"tone:!1400/120,!0/80,!1400/120"}
	if a.s.o.Media != nil {
		if m := a.s.o.Media(c, PromptTone); len(m) > 0 {
			media = m
		}
	}
	if _, err := c.PlayInto(a.target.CallID, media...); err != nil {
		c.Logger().Warn("could not play the monitoring tone", "err", err)
	}
}

// setMode replaces the snoop channel with one of the new mode and calls
// done with the result, at once or, for a barge that waits for the call's
// recording to stop, once that is answered. A barge the recording refuses
// keeps the session as it was and is told to the supervisor only.
//
// The last request wins (P138b): a change replaces one that still waits,
// which then answers ErrReplaced and makes no snoop channel. The wait
// belongs to ctx: once it ends, the change is not carried out.
func (a *app) setMode(ctx context.Context, c *engine.Call, mode Mode, done func(error)) {
	a.changes++
	if mode == a.mode {
		// Back to the mode the session has: a change that waits is off
		done(nil)
		return
	}
	from := a.mode
	a.resnoop(ctx, c, mode, "mode_changed", a.changes, func(err error) {
		if err != nil {
			if errors.Is(err, engine.ErrRecordingNotStopped) && !c.Ended() {
				a.tell(c, PromptRefused)
			}
			done(err)
			return
		}
		a.modeChanged(c, mode, from)
		done(nil)
	})
}

// modeChanged notes the session's new mode.
func (a *app) modeChanged(c *engine.Call, mode, from Mode) {
	a.mode = mode
	c.CloseSegmentWith("mode_changed", "")
	c.OpenSegment(string(mode), engine.Ref{Kind: "call", ID: a.target.CallID})
	c.SetSegmentTarget(engine.Ref{Kind: "call", ID: a.target.CallID}, a.target.Party.ExtensionID)
	c.SetMonitor(&engine.Monitor{Mode: string(mode), CallID: a.target.CallID, ExtensionID: a.target.Party.ExtensionID, DepartmentID: a.target.DepartmentID})
	a.record(c, Change{Kind: "mode_changed", From: from})
}

// resnoop replaces the snoop channel with one in mode on the target
// party's current leg; the old one ends with result once the new one is
// made, so a barge the call's recording refuses (or holds back while it
// stops) leaves the supervisor listening as before. Bridging waits for the
// new snoop channel's StasisStart. done gets the result; when the snoop
// fails for any other reason the session ends.
func (a *app) resnoop(ctx context.Context, c *engine.Call, mode Mode, result string, change int, done func(error)) {
	spy, whisper := mode.Directions()
	c.Guarded(ctx, func() error {
		if c.Ended() || c.App() != a {
			return engine.ErrCallNotFound
		}
		if change != a.changes {
			return ErrReplaced
		}
		leg, err := c.Snoop(a.target, spy, whisper)
		if err != nil {
			return err
		}
		old := a.snoop
		a.snoop, a.bridged = leg, false
		if old != nil {
			c.Hangup(old, asterisk.CauseNormal, engine.LegResult(result))
		}
		return nil
	}, func(err error) {
		if err != nil && !errors.Is(err, engine.ErrRecordingNotStopped) && !errors.Is(err, ErrReplaced) &&
			!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !c.Ended() {
			c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
		}
		done(err)
	})
}

// tell plays a prompt to the supervisor only; the session goes on.
func (a *app) tell(c *engine.Call, key string) {
	if a.s.o.Media == nil {
		return
	}
	if media := a.s.o.Media(c, key); len(media) > 0 {
		if _, err := c.Play(c.Caller(), media...); err != nil {
			c.Logger().Warn("could not tell the supervisor", "prompt", key, "err", err)
		}
	}
}

func (a *app) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	switch ev := ev.(type) {
	case asterisk.StasisStart:
		if leg != nil && leg == a.snoop && !a.bridged {
			a.attachSnoop(c, leg)
		}
		return
	case asterisk.PlaybackFinished:
		if a.refused && ev.Playback.ID == a.playback {
			c.End(engine.OutcomeFeature, engine.EndedBySystem, asterisk.CauseRejected)
		}
		return
	case asterisk.ChannelDTMF:
		if a.active && leg == c.Caller() {
			if m, ok := modeKeys[ev.Digit]; ok {
				a.setMode(context.Background(), c, m, func(err error) {
					if err != nil {
						c.Logger().Warn("could not change the monitoring mode", "err", err)
					}
				})
			}
		}
		return
	}
	if leg != nil && leg == a.snoop && leg.Gone {
		if a.active {
			// The party's channel went away: the call listened to ended or
			// the agent left it.
			c.End(engine.OutcomeAnswered, engine.EndedByCallee, asterisk.CauseNormal)
		} else if !a.refused {
			a.snoop = nil
			a.refuse(c, ReasonNoCall)
		}
	}
}

func (a *app) Leave(c *engine.Call) {
	if a.active {
		a.active = false
		a.record(c, Change{Kind: "ended"})
	}
}

// refuse ends the call: with a prompt when the server has one, else at
// once.
func (a *app) refuse(c *engine.Call, reason string) {
	a.record(c, Change{Kind: "refused", Reason: reason})
	key := PromptRefused
	// One answer for every refusal at another company's extension
	if reason == ReasonNoCall || !a.active && (reason == ReasonNotAllowed || reason == ReasonEmergency) && !a.reaches(c) {
		key = PromptNoCall
	}
	var media []string
	if a.s.o.Media != nil {
		media = a.s.o.Media(c, key)
	}
	if len(media) == 0 || a.source == SourceAPI {
		c.End(engine.OutcomeFeature, engine.EndedBySystem, asterisk.CauseRejected)
		return
	}
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	id, err := c.Play(c.Caller(), media...)
	if err != nil {
		c.End(engine.OutcomeFeature, engine.EndedBySystem, asterisk.CauseRejected)
		return
	}
	a.refused, a.playback = true, id
	c.After(timerPrompt, a.s.o.PromptTimeout)
}
