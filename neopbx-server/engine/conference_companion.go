package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// ConferenceCompanion runs next to a conference room while people are in
// it, as a Companion runs next to a call: the recorder of the room
// (package recording). It works on the room's bridge, never on a person's
// call. The engine calls its methods from its loop, one at a time.
type ConferenceCompanion interface {
	// Changed runs after the step that changed who is in the room, the
	// room's music or what someone in it hears, and when the phone of a
	// person in it or at its door takes the room on or off hold.
	Changed(r *LiveRoom)
	// Entering runs before a person enters the bridge. enter lets them in,
	// refuse turns them away with a prompt of the catalogue; the companion
	// calls one of them once, now or later in the loop. Nobody hears the
	// room or is heard in it before enter.
	Entering(r *LiveRoom, c *Call, enter func(), refuse func(prompt string))
	// Moving runs when a person in the room answered at a phone number they
	// move their call to, before that phone enters the bridge. done is
	// called once, now or later in the loop: true once nothing records any
	// more, false when that cannot be reached and the move is refused.
	Moving(r *LiveRoom, c *Call, done func(ok bool))
	// Left runs when a person leaves the room, before their call's record
	// is saved.
	Left(r *LiveRoom, c *Call)
	// Key gets a key a person pressed in the room or while they enter, and for
	// how long; an answer of true keeps it from controlling the room.
	Key(r *LiveRoom, c *Call, digit string, pressed time.Duration) bool
	// Event gets the events of the playbacks and recordings it started.
	Event(r *LiveRoom, ev asterisk.Event)
	// Closed runs when the last person left, before the bridge goes.
	Closed(r *LiveRoom)
	// State is what the live state says about the recording.
	State() ConferenceRecording
	// TakeoverSnapshot is what a fresh server needs to go on after a
	// restart, nil for nothing; Resume takes it over once the people are
	// back in the room.
	TakeoverSnapshot() json.RawMessage
	Resume(r *LiveRoom, state json.RawMessage)
}

// ConferenceRecording says how a room is recorded now.
type ConferenceRecording struct {
	Recording bool
	// Announcing: the notice before the recording plays, or waits for the
	// prompts of someone who just joined.
	Announcing bool
	// MayStart and MayStop say what a moderator can do about it now.
	MayStart bool
	MayStop  bool
	// Halted: people came back without having heard the notice too often, so
	// the room is not recorded until a moderator records again.
	Halted bool
	// LeftOut are the calls of the people in the room who are in no recording,
	// as they came back so more than once.
	LeftOut []string
	// Cut is the last recording of this conference whose file ends early.
	Cut RecordingCut
}

// Same reports whether two states say the same.
func (s ConferenceRecording) Same(o ConferenceRecording) bool {
	return s.Recording == o.Recording && s.Announcing == o.Announcing && s.MayStart == o.MayStart && s.MayStop == o.MayStop &&
		s.Halted == o.Halted && s.Cut == o.Cut && slices.Equal(s.LeftOut, o.LeftOut)
}

// RecordingCut says where and why the file of a room's recording ends early:
// at From. To is the end of what was cut, zero when nothing was. Without a
// reason there is none.
type RecordingCut struct {
	Recording string    `json:"recording"`
	Reason    string    `json:"reason"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to,omitzero"`
	// LeftOut: somebody in the room is not in the recording.
	LeftOut bool `json:"left_out,omitempty"`
}

// LiveRoom is a room with people in it, as its companion sees it.
type LiveRoom struct {
	e *Engine
	r *confRoom
}

// Room is the room's settings.
func (l *LiveRoom) Room() ConferenceRoom { return l.r.room }

// Calls are the calls of the people in the room, in the order they joined.
func (l *LiveRoom) Calls() []*Call {
	out := make([]*Call, 0, len(l.r.members))
	for _, m := range l.r.members {
		out = append(out, m.call)
	}
	return out
}

// Talks reports whether the conference goes on: two people or more are in
// the room and hear each other instead of music.
func (l *LiveRoom) Talks() bool { return len(l.r.members) >= 2 && !l.r.moh }

// Prompted reports whether someone in the room still hears a prompt of
// their own (the greeting of a person who just joined) and would miss what
// plays into the room now.
func (l *LiveRoom) Prompted() bool {
	return slices.ContainsFunc(l.r.members, func(m *confApp) bool { return m.playback != "" })
}

// OnHold reports whether a person's phone has the room on hold, so they
// hear nothing of it.
func (l *LiveRoom) OnHold(c *Call) bool { return c.caller != nil && c.caller.held }

// OffHoldAt is when a person's phone took the room off hold last, zero when
// it did not.
func (l *LiveRoom) OffHoldAt(c *Call) time.Time {
	if c.caller == nil {
		return time.Time{}
	}
	return c.caller.unheldAt
}

// Unseen reports whether the connection to Asterisk was lost since the
// companion last looked: a phone may have taken the room off hold
// meanwhile, and OnHold does not know it.
func (l *LiveRoom) Unseen() bool { return l.r.unseen }

// Blind reports whether the engine may not know what the people in the
// room did: the connection to Asterisk is down, or was (Unseen).
func (l *LiveRoom) Blind() bool { return l.r.unseen || !l.e.connected }

// Reachable asks Asterisk for the room's bridge: true says that what the
// engine knows of its people is what Asterisk said until a moment ago. An
// engine that is behind with its events does not know it.
func (l *LiveRoom) Reachable() bool {
	if l.Blind() {
		return false
	}
	ctx, cancel := l.e.command()
	defer cancel()
	_, err := l.e.port.Bridge(ctx, l.r.bridge)
	return err == nil && len(l.e.port.Events()) == 0
}

// Do runs a command on Asterisk for the room, as Call.Do does for a call.
func (l *LiveRoom) Do(op string, fn func(ctx context.Context, p asterisk.Port) error) error {
	ctx, cancel := l.e.command()
	defer cancel()
	err := fn(ctx, l.e.port)
	if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		l.Logger().Warn("Asterisk command failed", "op", op, "err", err)
	}
	return err
}

// After runs fn in the loop once d has passed, also when the room closed
// meanwhile.
func (l *LiveRoom) After(d time.Duration, fn func()) { l.e.after(d, fn) }

// Later is Call.Later for a room: an answer that comes after it closed is
// dropped.
func (l *LiveRoom) Later() (answer func(handle func())) {
	return l.e.later(func(handle func()) {
		if l.e.confs().rooms[l.r.room.ID] == l.r {
			handle()
			l.r.companionDue = true
		}
	})
}

// Now returns the engine clock's time.
func (l *LiveRoom) Now() time.Time { return l.e.now() }

// Directory returns the engine's directory.
func (l *LiveRoom) Directory() Directory { return l.e.cfg.Directory }

// Logger returns a logger that names the room.
func (l *LiveRoom) Logger() *slog.Logger { return l.e.log.With("room", l.r.room.Number) }

// StateChanged says the companion's state changed: the live state hears of
// it and the people's snapshots are written again.
func (l *LiveRoom) StateChanged() { l.e.confState(l.r) }

// Play plays media into the room, or to one person's channel when c is
// set. Its events go to the companion's Event.
func (l *LiveRoom) Play(c *Call, media ...string) (asterisk.PlaybackID, error) {
	e := l.e
	e.seq++
	id := asterisk.PlaybackID(fmt.Sprintf("%s-p%d", l.r.bridge, e.seq))
	req := asterisk.PlayRequest{ID: id, Media: media, Bridge: l.r.bridge}
	if c != nil {
		req.Bridge, req.Channel = "", c.caller.Channel
	}
	key := playbackKey(id)
	e.media[key] = &mediaRef{room: l.r}
	ctx, cancel := e.command()
	defer cancel()
	if err := e.port.Play(ctx, req); err != nil {
		delete(e.media, key)
		return "", err
	}
	if c == nil {
		l.r.notice = id
	}
	return id, nil
}

// StopPlayback stops a playback the companion started.
func (l *LiveRoom) StopPlayback(id asterisk.PlaybackID) {
	ctx, cancel := l.e.command()
	defer cancel()
	if err := l.e.port.StopPlayback(ctx, id); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		l.Logger().Warn("could not stop a playback", "err", err)
	}
}

// Record starts a recording of everyone in the room. After an error nothing is
// recorded (Engine.record).
func (l *LiveRoom) Record(name string) error {
	key := recordingKey(name)
	l.e.media[key] = &mediaRef{room: l.r, bridge: l.r.bridge}
	err := l.e.record(asterisk.RecordRequest{Name: name, Bridge: l.r.bridge, Format: "wav"}, false)
	if err != nil {
		delete(l.e.media, key)
	}
	return err
}

// AdoptRecording sends the events of a recording a former server started
// to the companion.
func (l *LiveRoom) AdoptRecording(name string) {
	l.e.media[recordingKey(name)] = &mediaRef{room: l.r, bridge: l.r.bridge}
}

// StopRecordingLater asks Asterisk to stop a recording outside the loop;
// done runs in the loop with the answer, also after the room closed.
func (l *LiveRoom) StopRecordingLater(name string, done func(err error)) {
	e := l.e
	e.stopsOut.Add(1)
	port, parent, timeout := e.port, e.runCtx, e.cfg.CommandTimeout
	go func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		err := port.StopRecording(ctx, name)
		cancel()
		if !e.post(func() {
			defer e.stopsOut.Add(-1)
			done(err)
		}) {
			e.stopsOut.Add(-1)
		}
	}()
}

// live is the room for its companion, nil when it has none.
func (e *Engine) liveRoom(r *confRoom) *LiveRoom { return &LiveRoom{e: e, r: r} }

// confCompanions tells the companions of the rooms that changed in this
// step.
func (e *Engine) confCompanions() {
	if e.conf == nil {
		return
	}
	for _, r := range e.conf.rooms {
		if !r.companionDue || r.companion == nil || r.rebuilding {
			continue
		}
		r.companionDue = false
		r.companion.Changed(e.liveRoom(r))
		r.unseen = false
		for _, m := range r.members {
			if !m.call.ended && m.call.dirty {
				m.call.save()
			}
		}
	}
}

// ConferencesChanged makes every room's companion look at its room again,
// after the recording rules changed.
func (e *Engine) ConferencesChanged() {
	e.post(func() {
		if e.conf == nil {
			return
		}
		for _, r := range e.conf.rooms {
			r.companionDue = true
		}
	})
}

// WithConference runs fn on a room with people in it in the engine's loop;
// ErrConferenceNotFound when nobody is in it.
func (e *Engine) WithConference(ctx context.Context, roomID string, fn func(r *LiveRoom, comp ConferenceCompanion) error) error {
	return e.withRoom(ctx, roomID, func(r *confRoom) error { return fn(e.liveRoom(r), r.companion) })
}
