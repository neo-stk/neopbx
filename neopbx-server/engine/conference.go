package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Conference rooms: audio conferences on a mixing bridge of their own.
//
// A room is an internal number of the number space and a destination kind
// (DIDs, menus and forwarding may point at it). Each caller is a call of
// its own whose application is the room: the engine answers, asks for
// the PIN when the room has one (the moderator's PIN makes the caller a
// moderator), records the caller's name when the room announces names,
// and moves the caller's channel into the room's bridge. The bridge lives
// while someone is in the room.
//
// While in the room, with DTMF kept out of the bridge, a participant
// mutes and unmutes itself with 1; a moderator locks and unlocks the room
// with 2, mutes every participant with 3 and unmutes them with 4. The API
// does the same and also removes people, ends the conference and calls an
// extension into the room.
//
// Talk detection (TALK_DETECT) on every channel in a room says who
// speaks; the live state carries it.

// DestinationConferenceRoom is a conference room. Ref.ID is the room's
// id.
const DestinationConferenceRoom DestinationKind = "conference_room"

// ConferenceRole is a person's role in a room.
type ConferenceRole string

// The roles.
const (
	ConferenceParticipant ConferenceRole = "participant"
	ConferenceModerator   ConferenceRole = "moderator"
)

// The announcements a room makes when someone joins or leaves.
const (
	AnnounceTones = "tones"
	AnnounceNames = "names"
	AnnounceNone  = "none"
)

// OutcomeConferenceRefused: the room did not let the caller in (locked,
// full, closed, or the PIN was wrong).
const OutcomeConferenceRefused Outcome = "conference_refused"

// The errors of the conference requests.
var (
	ErrConferenceNotFound    = errors.New("engine: nobody is in this conference room")
	ErrConferenceParticipant = errors.New("engine: no such person in the conference")
	ErrConferenceFull        = errors.New("engine: the conference room is full")
	ErrConferenceLocked      = errors.New("engine: the conference room is locked")
)

// DefaultConferenceSize is how many people a room holds when it sets no
// limit.
const DefaultConferenceSize = 50

// The PIN lockout: this many wrong PINs from one caller within the window
// refuse that caller in the room until the window has passed. A caller
// from outside chooses the number it sends, so the room counts the wrong
// PINs of all callers as well: conferenceRoomPINFailures of them within
// the window hold the room's PIN prompt for every caller until the window
// has passed. Moderators the room knows by their extension still get in.
const (
	conferencePINFailures     = 10
	conferenceRoomPINFailures = 20
	conferencePINWindow       = 15 * time.Minute
	conferencePINTries        = 3
	conferencePINWait         = 15 * time.Second
	conferenceNameLength      = 3 * time.Second
)

// ConferenceRoom is a room as the engine sees it.
type ConferenceRoom struct {
	ID           string
	Number       string
	Name         string
	DepartmentID string
	// MaxParticipants limits the people in the room; zero means
	// DefaultConferenceSize.
	MaxParticipants int
	// AskPIN asks callers for a PIN (Conferences.Source.CheckPIN). A room
	// with only a moderator's PIN takes participants who press # alone.
	AskPIN bool
	// WaitForModerator plays music to participants until a moderator is
	// in the room. EndWithModerator ends the conference when the last
	// moderator leaves.
	WaitForModerator bool
	EndWithModerator bool
	// MuteOnJoin mutes participants (not moderators) when they join.
	MuteOnJoin bool
	// Announce is AnnounceTones (the default), AnnounceNames or
	// AnnounceNone.
	Announce string
	// MusicWhenAlone plays music on hold to a person alone in the room.
	MusicWhenAlone bool
	// DTMFPassthrough passes the keys people press on to the others. Off,
	// the keys control the conference (see above).
	DTMFPassthrough bool
	// Moderators are the extensions that are moderators without a PIN.
	Moderators []string
	// Opens and Closes limit when the room takes callers (a scheduled
	// conference); zero is no limit.
	Opens  time.Time
	Closes time.Time
	// MusicClass is the class of the music; "" is the call handling
	// settings' class.
	MusicClass string
}

func (r ConferenceRoom) size() int {
	if r.MaxParticipants <= 0 {
		return DefaultConferenceSize
	}
	return r.MaxParticipants
}

// ConferenceSource gives the rooms. The engine asks it from its loop, so
// it must answer from memory, and CheckPIN must be quick.
type ConferenceSource interface {
	ConferenceRoom(ctx context.Context, id string) (ConferenceRoom, bool, error)
	// CheckPIN says which role a PIN gives in a room: the moderator's PIN
	// a moderator, the participants' PIN (or "" when the room has none) a
	// participant, anything else "".
	CheckPIN(roomID, pin string) ConferenceRole
}

// Conferences sets up conference rooms. A nil *Conferences in Config
// turns them off.
type Conferences struct {
	Source ConferenceSource
	// Speak plays the prompts (conference.*, tone.join); nil plays none.
	Speak Speaker
	// OnChange runs in the engine's loop after someone joined, left,
	// started or stopped talking, or a moderator changed the room. It
	// must not block.
	OnChange func(ConferenceState)
	// OnPINLockout runs in the engine's loop when the wrong PINs of all
	// callers of a room reach the room's limit, once per lockout, with
	// how many came in within the window. It must not block.
	OnPINLockout func(room ConferenceRoom, failures int)
	// Companion makes what runs next to a room while people are in it (its
	// recorder); nil makes none.
	Companion func() ConferenceCompanion
}

// ConferenceMember is a person in a room.
type ConferenceMember struct {
	CallID string
	Party  Party
	Role   ConferenceRole
	Muted  bool
	// Talking is set while the person speaks (talk detection).
	Talking  bool
	JoinedAt time.Time
}

// ConferenceState is a room with the people in it.
type ConferenceState struct {
	RoomID       string
	DepartmentID string
	Locked       bool
	StartedAt    time.Time
	Members      []ConferenceMember
	Recording    ConferenceRecording
	// Calling are the people called into the room who are not in it: they
	// ring, did not come in, or left.
	Calling []ConferenceCallee
}

type confState struct {
	rooms    map[string]*confRoom
	bridges  map[asterisk.BridgeID]*confRoom
	failures map[string][]time.Time
	// roomLocked holds the rooms whose PIN prompt is held, so the lockout
	// is reported once.
	roomLocked map[string]bool
	seq        int
	// callees are the people called into each room (conference_call.go).
	callees map[string][]*confCallee
}

// confRoom is a room with people in it.
type confRoom struct {
	room    ConferenceRoom
	bridge  asterisk.BridgeID
	members []*confApp
	locked  bool
	moh     bool
	// entering are the people the companion holds before the bridge.
	entering  map[*confApp]bool
	startedAt time.Time
	names     int
	// changes counts the changes of the room's own state (lock, music,
	// who is in it), so a restart takes the room from its people's latest
	// snapshot (#2016)
	changes int
	// moderated is set while a room is rebuilt after a restart when a
	// moderator was in it (confRebuilt).
	moderated bool
	// companion records the room; companionDue asks it to look at the room
	// after the current step, companionState is its part of the latest
	// snapshot while the room is rebuilt.
	companion      ConferenceCompanion
	companionDue   bool
	companionState json.RawMessage
	// unseen: the connection to Asterisk was lost since the companion
	// last looked (LiveRoom.Unseen).
	unseen bool
	// mix is the recording of the room that leaves somebody out
	// (LiveRoom.RecordPeople).
	mix *confMix
	// notice is what the companion plays into the room now. People hear all
	// of it: what a key would say to one of them waits (answerKey).
	notice asterisk.PlaybackID
	// rebuilding is set from the first person a restart brings back until
	// confRebuilt: the companion waits for its state, and whoever wants in
	// waits for the companion.
	rebuilding bool
}

func (e *Engine) confs() *confState {
	if e.conf == nil {
		// The number begins at the clock: the bridge of a room that closed may
		// stay a while, also over a restart, and Asterisk refuses a second one
		// with its id
		e.conf = &confState{seq: int(e.now().Unix()), rooms: map[string]*confRoom{}, bridges: map[asterisk.BridgeID]*confRoom{}, failures: map[string][]time.Time{},
			roomLocked: map[string]bool{}}
	}
	return e.conf
}

// confBridge reports whether a bridge is a conference room's, or the one its
// recording has.
func (e *Engine) confBridge(id asterisk.BridgeID) bool {
	if e.conf == nil {
		return false
	}
	if _, ok := e.conf.bridges[id]; ok {
		return true
	}
	for _, r := range e.conf.rooms {
		if r.mix != nil && r.mix.bridge == id {
			return true
		}
	}
	return false
}

func (e *Engine) registerConferences() {
	if e.cfg.Conferences == nil {
		return
	}
	e.dests.Register(DestinationConferenceRoom, ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		room, err := e.conferenceRoom(ref.ID)
		if err != nil && !errors.Is(err, ErrUnknown) && c != nil && c.TakingOver() {
			// The rooms cannot be read now: the takeover waits (#2016)
			return nil, ErrNotReady
		}
		if err != nil {
			return nil, err
		}
		return &confApp{room: room}, nil
	}))
}

func (e *Engine) conferenceRoom(id string) (ConferenceRoom, error) {
	ctx, cancel := e.command()
	defer cancel()
	room, ok, err := e.cfg.Conferences.Source.ConferenceRoom(ctx, id)
	if err != nil {
		return ConferenceRoom{}, err
	}
	if !ok {
		return ConferenceRoom{}, ErrUnknown
	}
	return room, nil
}

// open reports whether people get in at now.
func (r ConferenceRoom) open(now time.Time) bool {
	return (r.Opens.IsZero() || !now.Before(r.Opens)) && (r.Closes.IsZero() || now.Before(r.Closes))
}

// confApp is one person's call in a room.
type confApp struct {
	room    ConferenceRoom
	role    ConferenceRole
	invited bool
	// outside: the room called them at a number; they press a key to join.
	outside bool

	step     string // "confirm", "pin", "name", "entering", "joined", "closing"
	digits   string
	tries    int
	playback asterisk.PlaybackID
	// then runs when the playback ends (or at once when nothing played).
	then func()
	// later is the answer to a key that waits for the room's notice.
	later *Say

	recording string
	name      string
	muted     bool
	forced    bool
	talking   bool
	joinedAt  time.Time
	call      *Call
	left      bool
	// confirmed: a person called at a number pressed the key.
	confirmed bool
	// cleared: the room's companion let the caller in.
	cleared bool
	// place orders people who joined at the same moment after a takeover.
	place int
}

func (a *confApp) Name() string { return "conference" }

func (a *confApp) speaker(c *Call) Speaker {
	if cf := c.e.cfg.Conferences; cf != nil {
		return cf.Speak
	}
	return nil
}

// say plays prompts to the caller and runs then when they end.
func (a *confApp) say(c *Call, then func(), items ...Say) {
	a.then = then
	a.playback = c.speak(a.speaker(c), c.caller, items...)
	if a.playback == "" {
		a.then = nil
		then()
	}
}

// answerKey says what a key did. While a notice plays into the room it
// waits: the person would miss a part of the notice.
func (a *confApp) answerKey(c *Call, r *confRoom, item Say) {
	if r.notice != "" {
		a.later = &item
		return
	}
	a.later = nil
	a.say(c, func() {}, item)
}

// forgetGreetings ends what plays to the people in the room after the
// connection to Asterisk was lost: it may have ended unseen, and the room's
// notice would wait for it for ever.
func (e *Engine) forgetGreetings(r *confRoom) {
	for _, a := range r.members {
		id := a.playback
		if id == "" || a.step != "joined" {
			continue
		}
		a.playback, a.then = "", nil
		ctx, cancel := e.command()
		if err := e.port.StopPlayback(ctx, id); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			a.call.Logger().Warn("could not stop a prompt", "err", err)
		}
		cancel()
	}
}

// noticeEnded says the answers that waited for the room's notice.
func (e *Engine) noticeEnded(r *confRoom) {
	for _, a := range slices.Clone(r.members) {
		if item := a.later; item != nil && r.notice == "" && a.step == "joined" && !a.call.ended {
			a.later = nil
			a.say(a.call, func() {}, *item)
			a.call.saveIfDirty()
		}
	}
}

// refuse tells the caller why and ends the call.
func (a *confApp) refuse(c *Call, key string) {
	a.step = "closing"
	a.say(c, func() { c.End(OutcomeConferenceRefused, EndedBySystem, asterisk.CauseNormal) }, Say{Key: key})
}

func (a *confApp) Enter(c *Call) {
	a.call = c
	e := c.e
	if err := c.Answer(); err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	if !a.invited {
		c.rec.To.Name = a.room.Name
	}
	now := e.now()
	if !a.room.open(now) {
		a.refuse(c, "conference.not_open")
		return
	}
	if r := e.confs().rooms[a.room.ID]; r != nil {
		switch {
		case r.locked && !a.invited:
			a.refuse(c, "conference.locked")
			return
		case len(r.members) >= a.room.size():
			a.refuse(c, "conference.full")
			return
		}
	}
	if a.outside && !a.confirmed {
		a.confirm(c)
		return
	}
	if a.role != "" {
		a.afterRole(c)
		return
	}
	if slices.Contains(a.room.Moderators, c.caller.Device.ExtensionID) && c.caller.Device.ExtensionID != "" {
		a.role = ConferenceModerator
		a.afterRole(c)
		return
	}
	if !a.room.AskPIN {
		a.role = ConferenceParticipant
		a.afterRole(c)
		return
	}
	if a.lockedOut(c) {
		a.refuse(c, "conference.wrong_pin")
		return
	}
	a.askPIN(c)
}

// confirm asks a person called at a number to press a key before they
// join, so a mailbox that answers does not.
func (a *confApp) confirm(c *Call) {
	a.step = "confirm"
	a.tries++
	a.say(c, func() { c.After("confirm", conferenceJoinWait) },
		Say{Key: "conference.called_in", Digits: map[string]string{"key": conferenceJoinKey}})
}

func (a *confApp) failureKey(c *Call) string {
	who := c.rec.From.Extension
	if who == "" {
		who = c.rec.From.Number
	}
	return a.room.ID + "|" + who
}

// roomKey counts the wrong PINs of every caller of the room.
func (a *confApp) roomKey() string { return a.room.ID }

// recent drops the failures under key that are older than the window and
// answers how many are left.
func (st *confState) recent(key string, now time.Time) int {
	var keep []time.Time
	for _, t := range st.failures[key] {
		if now.Sub(t) < conferencePINWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(st.failures, key)
	} else {
		st.failures[key] = keep
	}
	return len(keep)
}

// lockedOut reports whether the caller gave too many wrong PINs lately,
// or the room got too many from all callers together.
func (a *confApp) lockedOut(c *Call) bool {
	st := c.e.confs()
	now := c.e.now()
	if st.recent(a.roomKey(), now) >= conferenceRoomPINFailures {
		return true
	}
	delete(st.roomLocked, a.room.ID)
	return st.recent(a.failureKey(c), now) >= conferencePINFailures
}

// failed counts a wrong PIN for the caller and the room and reports the
// room's lockout when this one reached it.
func (a *confApp) failed(c *Call) {
	st := c.e.confs()
	now := c.e.now()
	st.failures[a.failureKey(c)] = append(st.failures[a.failureKey(c)], now)
	st.failures[a.roomKey()] = append(st.failures[a.roomKey()], now)
	n := st.recent(a.roomKey(), now)
	if n < conferenceRoomPINFailures {
		delete(st.roomLocked, a.room.ID)
		return
	}
	if st.roomLocked[a.room.ID] {
		return
	}
	st.roomLocked[a.room.ID] = true
	if cf := c.e.cfg.Conferences; cf != nil && cf.OnPINLockout != nil {
		cf.OnPINLockout(a.room, n)
	}
}

func (a *confApp) askPIN(c *Call) {
	a.step = "pin"
	a.digits = ""
	a.say(c, func() {}, Say{Key: "conference.enter_pin"})
	c.After("pin", conferencePINWait)
}

func (a *confApp) checkPIN(c *Call) {
	c.Cancel("pin")
	pin := a.digits
	a.digits = ""
	role := c.e.cfg.Conferences.Source.CheckPIN(a.room.ID, pin)
	if role != "" {
		a.role = role
		a.afterRole(c)
		return
	}
	a.tries++
	a.failed(c)
	if a.tries >= conferencePINTries || a.lockedOut(c) {
		a.refuse(c, "conference.wrong_pin")
		return
	}
	a.say(c, func() { a.askPIN(c) }, Say{Key: "conference.wrong_pin"})
}

// afterRole records the caller's name when the room announces names, then
// joins.
func (a *confApp) afterRole(c *Call) {
	if a.room.Announce != AnnounceNames {
		a.join(c)
		return
	}
	a.step = "name"
	// The beep is the catalogue's: Asterisk's own sounds are not in
	// NeoPBX's image (#1021)
	a.say(c, func() {
		st := c.e.confs()
		st.seq++
		// A bounded set of file names per room, overwritten in turn.
		a.recording = fmt.Sprintf("neopbx-conference/%s-%02d", a.room.ID, st.seq%100)
		err := c.StartRecording(c.caller, asterisk.RecordRequest{
			Name: a.recording, Format: "wav", MaxDuration: conferenceNameLength, MaxSilence: 2 * time.Second,
			IfExists: "overwrite", TerminateOn: "#",
		})
		if err != nil {
			a.recording = ""
			a.join(c)
		}
	}, Say{Key: "conference.record_name"}, Say{Key: "tone.beep"})
}

func (a *confApp) Event(c *Call, leg *Leg, ev asterisk.Event) {
	switch ev := ev.(type) {
	case asterisk.PlaybackFinished:
		if ev.Playback.ID == a.playback && a.playback != "" {
			a.playback = ""
			if then := a.then; then != nil {
				a.then = nil
				then()
			}
			if r := c.e.confs().rooms[a.room.ID]; r != nil && a.step == "joined" {
				// Their own prompt is over: they hear the room now
				r.companionDue = true
			}
		}
	case asterisk.RecordingFinished:
		if a.step == "name" && ev.Recording.Name == a.recording {
			a.name = "recording:" + a.recording
			a.join(c)
		}
	case asterisk.RecordingFailed:
		if a.step == "name" && ev.Recording.Name == a.recording {
			a.join(c)
		}
	case asterisk.ChannelDTMF:
		if leg != c.caller {
			return
		}
		a.key(c, ev.Digit, ev.Duration)
	case asterisk.ChannelHold, asterisk.ChannelUnhold:
		if r := c.e.confs().rooms[a.room.ID]; r != nil && (a.step == "joined" || a.step == "entering") {
			// Whoever has the room on hold hears no announcement
			r.companionDue = true
		}
	case asterisk.ChannelTalkingStarted:
		if leg == c.caller && a.step == "joined" && !a.talking {
			a.talking = true
			a.changed(c)
		}
	case asterisk.ChannelTalkingFinished:
		if leg == c.caller && a.step == "joined" && a.talking {
			a.talking = false
			a.changed(c)
		}
	}
}

// key handles a key the caller pressed.
func (a *confApp) key(c *Call, digit string, pressed time.Duration) {
	if a.step == "joined" || a.step == "entering" {
		if r := c.e.confs().rooms[a.room.ID]; r != nil && r.companion != nil && r.companion.Key(c.e.liveRoom(r), c, digit, pressed) {
			return
		}
	}
	switch a.step {
	case "confirm":
		if digit != conferenceJoinKey {
			return
		}
		c.Cancel("confirm")
		if a.playback != "" {
			id := a.playback
			a.playback, a.then = "", nil
			_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
		}
		a.confirmed, a.tries = true, 0
		// The room may have filled or closed while they were asked
		a.Enter(c)
	case "pin":
		if digit == "#" {
			a.checkPIN(c)
			return
		}
		if len(a.digits) < 16 {
			a.digits += digit
		}
		c.After("pin", conferencePINWait)
	case "joined":
		if a.room.DTMFPassthrough {
			return
		}
		r := c.e.confs().rooms[a.room.ID]
		if r == nil {
			return
		}
		switch {
		case digit == "1" && !a.forced:
			c.e.confMute(r, a, !a.muted, false)
			key := "conference.unmuted"
			if a.muted {
				key = "conference.muted"
			}
			a.answerKey(c, r, Say{Key: key})
		case digit == "2" && a.role == ConferenceModerator:
			r.locked = !r.locked
			c.e.confChanged(r)
			if r.locked {
				a.answerKey(c, r, Say{Key: "conference.locked"})
			} else {
				a.answerKey(c, r, Say{Key: "tone.confirm"})
			}
		case (digit == "3" || digit == "4") && a.role == ConferenceModerator:
			c.e.confMuteAll(r, digit == "3")
			a.answerKey(c, r, Say{Key: "tone.confirm"})
		}
	}
}

func (a *confApp) Timer(c *Call, name string) {
	if name == "confirm" && a.step == "confirm" {
		if a.tries >= conferenceJoinTries {
			c.End(OutcomeNoAnswer, EndedByCallee, asterisk.CauseNormal)
			return
		}
		a.confirm(c)
		return
	}
	if name == "pin" && a.step == "pin" {
		// No # after the last key: take what was pressed.
		if a.digits != "" {
			a.checkPIN(c)
			return
		}
		a.tries++
		if a.tries >= conferencePINTries {
			a.refuse(c, "conference.wrong_pin")
			return
		}
		a.askPIN(c)
	}
}

// entered goes on once the room's companion let the caller in, or turns
// them away with prompt. The room may have closed, filled or been locked
// meanwhile, so join looks at it again.
func (a *confApp) entered(c *Call, r *confRoom, prompt string) {
	if !r.entering[a] {
		// They hung up meanwhile
		return
	}
	delete(r.entering, a)
	switch {
	case prompt != "":
		a.refuse(c, prompt)
	default:
		a.cleared = c.e.confs().rooms[a.room.ID] == r
		a.join(c)
		a.cleared = false
	}
	c.e.closeIfEmpty(r)
	c.saveIfDirty()
}

// join moves the caller into the room's bridge.
func (a *confApp) join(c *Call) {
	e := c.e
	r, err := e.openRoom(a.room)
	if err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	if r.locked && !a.invited {
		a.refuse(c, "conference.locked")
		return
	}
	if len(r.members) >= a.room.size() {
		a.refuse(c, "conference.full")
		return
	}
	if r.rebuilding {
		e.after(0, func() {
			if !c.ended && c.app == a {
				a.join(c)
				c.saveIfDirty()
			}
		})
		return
	}
	if r.companion != nil && !a.cleared {
		a.step = "entering"
		if r.entering == nil {
			r.entering = map[*confApp]bool{}
		}
		r.entering[a] = true
		r.companion.Entering(e.liveRoom(r), c, func() { a.entered(c, r, "") }, func(prompt string) { a.entered(c, r, prompt) })
		return
	}
	leg := c.caller
	if err := c.seatInRoom(r, a.room, leg); err != nil {
		e.closeIfEmpty(r)
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	// Talk detection says who speaks; a failure only loses that.
	c.Do("talk detection", func(ctx context.Context, p asterisk.Port) error {
		return p.SetVariable(ctx, leg.Channel, asterisk.TalkDetectVar, "")
	})
	a.step = "joined"
	a.joinedAt = e.now()
	if a.role == ConferenceParticipant && a.room.MuteOnJoin {
		a.forced = true
		e.confMute(r, a, true, true)
	}
	others := len(r.members)
	r.members = append(r.members, a)
	now := e.now()
	if c.rec.AnsweredAt.IsZero() {
		c.rec.AnsweredAt = now
	}
	if a.invited {
		// The room called them: they answered, not the room
		p := c.partyOf(c.caller)
		if a.outside {
			p.Name = c.rec.To.Name
		}
		c.rec.AnsweredBy = &p
	} else {
		c.rec.AnsweredBy = &Party{Number: a.room.Number, Name: a.room.Name}
	}
	e.confJoinedCallee(a.room.ID, c.ID)
	c.state = CallTalking
	c.openSegment("conference_room", c.caller.Device.ExtensionID, c.caller.Device.ID)
	c.dirty = true
	c.publish(LiveCallAnswered)
	c.Logger().Info("joined a conference", "room", a.room.Number, "role", a.role)

	items := []Say{{Key: "conference.joined"}}
	if others == 0 {
		items = append(items, Say{Key: "conference.alone"})
	} else {
		items = append(items, Say{Key: "conference.others", Numbers: map[string]int64{"count": int64(others)}})
	}
	if a.room.WaitForModerator && a.role != ConferenceModerator && !r.hasModerator() {
		items = append(items, Say{Key: "conference.wait_for_host"})
	}
	a.say(c, func() {}, items...)
	e.confAnnounce(r, a, true)
	e.confMusic(r)
	e.confChanged(r)
}

// Leave takes the caller out of the room.
func (a *confApp) Leave(c *Call) {
	if a.step == "name" && a.recording != "" {
		// The caller left while recording their name (a fax machine, a
		// caller who hung up): nothing of it stays for the next joiner.
		name := a.recording
		a.recording = ""
		c.DiscardRecording(name)
	}
	if a.step == "entering" {
		if r := c.e.confs().rooms[a.room.ID]; r != nil && r.entering[a] {
			delete(r.entering, a)
			r.companion.Left(c.e.liveRoom(r), c)
			c.e.closeIfEmpty(r)
		}
		return
	}
	if a.step != "joined" && a.step != "closing" || a.left {
		return
	}
	a.left = true
	r := c.e.confs().rooms[a.room.ID]
	if r == nil {
		return
	}
	i := slices.Index(r.members, a)
	if i < 0 {
		return
	}
	r.members = slices.Delete(r.members, i, i+1)
	if err := c.e.roomForDoor(r, nil); err != nil {
		c.Logger().Warn("could not let the room's tones through after a door station left", "room", a.room.ID, "err", err)
	}
	if r.companion != nil {
		r.companion.Left(c.e.liveRoom(r), c)
	}
	if c.segment >= 0 {
		c.closeSegment("left")
	}
	e := c.e
	if len(r.members) == 0 {
		e.closeIfEmpty(r)
		e.confChanged(r)
		return
	}
	e.confAnnounce(r, a, false)
	if a.role == ConferenceModerator && a.room.EndWithModerator && !r.hasModerator() {
		// End the others from the loop, after this call has left.
		e.after(0, func() { e.confEnd(r) })
	}
	e.confMusic(r)
	e.confChanged(r)
}

func (r *confRoom) hasModerator() bool {
	for _, m := range r.members {
		if m.role == ConferenceModerator {
			return true
		}
	}
	return false
}

// openRoom returns the room with its bridge, making both on the first
// join.
func (e *Engine) openRoom(room ConferenceRoom) (*confRoom, error) {
	st := e.confs()
	if r := st.rooms[room.ID]; r != nil {
		r.room = room
		return r, nil
	}
	st.seq++
	id := asterisk.BridgeID(fmt.Sprintf("conf-%s-%d", room.ID, st.seq))
	ctx, cancel := e.command()
	defer cancel()
	// DTMFEvents keeps two people's audio out of a native bridge, which
	// would hand on the keys a leg's AbsorbDTMF keeps out (door.go)
	if _, err := e.port.CreateBridge(ctx, asterisk.BridgeRequest{ID: id, Type: asterisk.BridgeMixing, Name: "conference " + room.Number, DTMFEvents: true}); err != nil {
		e.log.Warn("could not make a conference bridge", "room", room.Number, "err", err)
		if unanswered(err) {
			e.lateBridge(id)
		}
		return nil, err
	}
	r := &confRoom{room: room, bridge: id, startedAt: e.now()}
	r.companion = e.newConfCompanion()
	st.rooms[room.ID] = r
	st.bridges[id] = r
	return r, nil
}

func (e *Engine) newConfCompanion() ConferenceCompanion {
	if cf := e.cfg.Conferences; cf != nil && cf.Companion != nil {
		return cf.Companion()
	}
	return nil
}

// closeIfEmpty closes a room nobody is in or about to enter.
func (e *Engine) closeIfEmpty(r *confRoom) {
	if len(r.members) == 0 && len(r.entering) == 0 && e.confs().rooms[r.room.ID] == r {
		e.closeRoom(r)
	}
}

// closeRoom destroys the bridge of a room nobody is in any more.
func (e *Engine) closeRoom(r *confRoom) {
	st := e.confs()
	if r.companion != nil {
		r.companion.Closed(e.liveRoom(r))
	}
	e.liveRoom(r).EndPeople()
	// The conference is over: who did not come in, or left, is no news
	for _, p := range slices.Clone(st.callees[r.room.ID]) {
		if !p.joined && p.State != ConferenceRinging {
			e.confForgetNow(r.room, p)
		}
	}
	delete(st.rooms, r.room.ID)
	remove := func() {
		ctx, cancel := e.command()
		err := e.port.DestroyBridge(ctx, r.bridge)
		cancel()
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("could not destroy a conference bridge; the orphan check removes it", "bridge", r.bridge, "err", err)
			// Leave it to the orphan check after the next reconnect.
		}
		delete(st.bridges, r.bridge)
	}
	for key, ref := range e.media {
		switch {
		case ref.room != r:
		case ref.bridge == "":
			delete(e.media, key) // a prompt: Asterisk reports its end through the bridge
		case ref.bridge == r.bridge:
			// More than one when the last one began right after a stop
			next := remove
			remove = func() { e.afterRecording(key, next) }
		}
	}
	remove()
}

// confMusic plays music to the room while one person is alone in it (when
// the room says so) or the participants wait for a moderator.
func (e *Engine) confMusic(r *confRoom) {
	want := (len(r.members) == 1 && r.room.MusicWhenAlone) || (r.room.WaitForModerator && len(r.members) > 0 && !r.hasModerator())
	if want == r.moh {
		return
	}
	ctx, cancel := e.command()
	defer cancel()
	var err error
	if want {
		class := r.room.MusicClass
		if class == "" {
			class = e.features().MusicClass
		}
		err = e.port.StartBridgeMOH(ctx, r.bridge, class)
	} else {
		err = e.port.StopBridgeMOH(ctx, r.bridge)
	}
	if err != nil {
		e.log.Warn("could not change the music of a conference", "room", r.room.Number, "err", err)
		return
	}
	r.moh = want
}

// confAnnounce tells the room that a joined or left.
func (e *Engine) confAnnounce(r *confRoom, a *confApp, joined bool) {
	cf := e.cfg.Conferences
	if cf.Speak == nil || r.room.Announce == AnnounceNone {
		return
	}
	var item Say
	switch {
	case r.room.Announce == AnnounceNames && a.name != "" && joined:
		item = Say{Key: "conference.person_joined", Media: map[string]string{"name": a.name}}
	case r.room.Announce == AnnounceNames && a.name != "":
		item = Say{Key: "conference.person_left", Media: map[string]string{"name": a.name}}
	case joined:
		item = Say{Key: "tone.join"}
	default:
		item = Say{Key: "tone.leave"}
	}
	media, err := cf.Speak(a.call, item)
	if err != nil {
		e.log.Warn("a conference announcement did not resolve", "err", err)
		return
	}
	e.playToBridge(r.bridge, media)
}

// confMute mutes or unmutes a person's audio into the room. forced says a
// moderator did it: the person cannot unmute with a key then.
func (e *Engine) confMute(r *confRoom, a *confApp, mute, forced bool) {
	if a.muted == mute {
		if keep := mute && (forced || a.forced); keep != a.forced {
			a.forced = keep
			e.confChanged(r)
		}
		return
	}
	id := a.call.caller.Channel
	err := a.call.Do("mute", func(ctx context.Context, p asterisk.Port) error {
		if mute {
			return p.Mute(ctx, id, asterisk.DirectionIn)
		}
		return p.Unmute(ctx, id, asterisk.DirectionIn)
	})
	if err != nil {
		return
	}
	a.muted = mute
	a.forced = mute && forced
	if mute {
		a.talking = false
	}
	e.confChanged(r)
}

// confMuteAll mutes or unmutes every participant; moderators keep their
// audio.
func (e *Engine) confMuteAll(r *confRoom, mute bool) {
	for _, m := range r.members {
		if m.role == ConferenceParticipant {
			e.confMute(r, m, mute, true)
		}
	}
	e.confChanged(r)
}

// confEnd ends the conference for everyone in the room: each hears that
// it ended, then hangs up.
func (e *Engine) confEnd(r *confRoom) {
	// Nobody whose phone still rings for it comes into an empty room
	for _, p := range slices.Clone(e.confs().callees[r.room.ID]) {
		if c := e.calls[p.CallID]; c != nil && !p.joined && !c.ended {
			c.End(OutcomeCancelled, EndedBySystem, asterisk.CauseNormal)
		}
	}
	for _, m := range append([]*confApp(nil), r.members...) {
		c := m.call
		if c.ended {
			continue
		}
		m.step = "closing"
		// The room has ended: a restart now must not put anyone back
		c.SnapshotChanged()
		m.say(c, func() { c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal) }, Say{Key: "conference.ended"})
		if !c.ended && c.dirty {
			c.save()
		}
	}
}

func (e *Engine) confChanged(r *confRoom) {
	r.companionDue = true
	e.confState(r)
}

// confState publishes the room's state and writes it into its people's
// snapshots.
func (e *Engine) confState(r *confRoom) {
	e.confPublish(r)
	// Each person's snapshot holds the room's state (#2016)
	r.changes++
	for _, m := range r.members {
		if m.call != nil {
			m.call.SnapshotChanged()
		}
	}
}

// confPublish tells the live state about the room.
func (e *Engine) confPublish(r *confRoom) {
	if cf := e.cfg.Conferences; cf != nil && cf.OnChange != nil {
		cf.OnChange(e.confRoomState(r))
	}
}

// confRoomState is the state of a room with people in it.
func (e *Engine) confRoomState(r *confRoom) ConferenceState {
	s := ConferenceState{RoomID: r.room.ID, DepartmentID: r.room.DepartmentID, Locked: r.locked, StartedAt: r.startedAt}
	if r.companion != nil && len(r.members) > 0 {
		s.Recording = r.companion.State()
	}
	s.Calling = e.confCallees(r.room.ID)
	for _, m := range r.members {
		party := m.call.partyOf(m.call.caller)
		if p := e.confCalleeOf(r.room.ID, m.call.ID); p != nil && p.Party.ExtensionID == "" {
			party = p.Party
		}
		s.Members = append(s.Members, ConferenceMember{
			CallID: m.call.ID, Party: party, Role: m.role,
			Muted: m.muted, Talking: m.talking, JoinedAt: m.joinedAt,
		})
	}
	return s
}

// changed tells the live state who speaks; nothing of it is in the
// snapshots.
func (a *confApp) changed(c *Call) {
	if r := c.e.confs().rooms[a.room.ID]; r != nil {
		c.e.confPublish(r)
	}
}

// inLoop runs fn in the engine's loop and returns its error. fn may still
// run after it returned (ctx ended), so one with a result hands it back
// through the function inLoop, never in a variable of the caller.
func (e *Engine) inLoop(ctx context.Context, fn func() error) error {
	_, err := inLoop(ctx, e, func() (struct{}, error) { return struct{}{}, fn() })
	return err
}

// Conferences returns every room that has people in it.
func (e *Engine) Conferences(ctx context.Context) ([]ConferenceState, error) {
	out, err := inLoop(ctx, e, func() ([]ConferenceState, error) {
		var out []ConferenceState
		for _, r := range e.confs().rooms {
			out = append(out, e.confRoomState(r))
		}
		return out, nil
	})
	slices.SortFunc(out, func(a, b ConferenceState) int {
		switch {
		case a.RoomID < b.RoomID:
			return -1
		case a.RoomID > b.RoomID:
			return 1
		}
		return 0
	})
	return out, err
}

// Conference returns a room's people; a room nobody is in answers an
// empty state.
func (e *Engine) Conference(ctx context.Context, roomID string) (ConferenceState, error) {
	return inLoop(ctx, e, func() (ConferenceState, error) {
		if r := e.confs().rooms[roomID]; r != nil {
			return e.confRoomState(r), nil
		}
		return ConferenceState{RoomID: roomID, Calling: e.confCallees(roomID)}, nil
	})
}

func (e *Engine) withRoom(ctx context.Context, roomID string, fn func(r *confRoom) error) error {
	return e.inLoop(ctx, func() error {
		r := e.confs().rooms[roomID]
		if r == nil {
			return ErrConferenceNotFound
		}
		return fn(r)
	})
}

func (r *confRoom) member(callID string) *confApp {
	for _, m := range r.members {
		if m.call.ID == callID {
			return m
		}
	}
	return nil
}

// ConferenceMute mutes or unmutes one person; a person a moderator muted
// cannot unmute with a key.
func (e *Engine) ConferenceMute(ctx context.Context, roomID, callID string, mute bool) error {
	return e.withRoom(ctx, roomID, func(r *confRoom) error {
		m := r.member(callID)
		if m == nil {
			return ErrConferenceParticipant
		}
		e.confMute(r, m, mute, true)
		return nil
	})
}

// ConferenceMuteAll mutes or unmutes every participant.
func (e *Engine) ConferenceMuteAll(ctx context.Context, roomID string, mute bool) error {
	return e.withRoom(ctx, roomID, func(r *confRoom) error {
		e.confMuteAll(r, mute)
		return nil
	})
}

// ConferenceLock locks the room (nobody new gets in) or unlocks it.
func (e *Engine) ConferenceLock(ctx context.Context, roomID string, locked bool) error {
	return e.withRoom(ctx, roomID, func(r *confRoom) error {
		r.locked = locked
		e.confChanged(r)
		return nil
	})
}

// ConferenceKick removes a person from the room, or stops calling one in.
func (e *Engine) ConferenceKick(ctx context.Context, roomID, callID string) error {
	stopped, err := inLoop(ctx, e, func() (bool, error) {
		// Someone who rings, or decides whether to join
		p := e.confCalleeOf(roomID, callID)
		stopped := p != nil && !p.joined
		if stopped {
			if c := e.calls[callID]; c != nil && !c.ended {
				c.End(OutcomeCancelled, EndedBySystem, asterisk.CauseNormal)
			}
			if room, err := e.conferenceRoom(roomID); err == nil && slices.Contains(e.confs().callees[roomID], p) {
				e.confDrop(room, p)
			}
		}
		return stopped, nil
	})
	if err != nil || stopped {
		return err
	}
	return e.withRoom(ctx, roomID, func(r *confRoom) error {
		m := r.member(callID)
		if m == nil {
			return ErrConferenceParticipant
		}
		m.call.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
		return nil
	})
}

// ConferenceEnd ends the conference for everyone in the room.
func (e *Engine) ConferenceEnd(ctx context.Context, roomID string) error {
	return e.withRoom(ctx, roomID, func(r *confRoom) error {
		e.confEnd(r)
		return nil
	})
}

// ConferenceInvite calls an extension into a room: its devices ring with
// the room's name and number, and the first to answer joins with role
// without a PIN. It returns the new call's id.
func (e *Engine) ConferenceInvite(ctx context.Context, roomID, extensionID string, role ConferenceRole) (string, error) {
	return e.ConferenceCallIn(ctx, roomID, ConferenceCall{ExtensionID: extensionID, Role: role})
}

func (e *Engine) inviteCall(room ConferenceRoom, extensionID string, role ConferenceRole) (string, error) {
	ctx, cancel := e.command()
	x, err := e.cfg.Directory.Extension(ctx, extensionID)
	if err != nil {
		cancel()
		return "", err
	}
	if id := e.confRingingFor(room.ID, Party{ExtensionID: x.ID, Number: x.Number}); id != "" {
		cancel()
		return id, nil
	}
	devices, err := e.cfg.Directory.Devices(ctx, x.ID)
	cancel()
	if err != nil {
		return "", err
	}
	if role == "" {
		role = ConferenceParticipant
	}
	now := e.now()
	c := &Call{ID: e.cfg.NewID(), e: e, state: CallRinging, timers: map[string]*timer{}, segment: -1}
	c.rec = CallRecord{ID: c.ID, StartedAt: now, Direction: DirectionInternal, DepartmentID: room.DepartmentID,
		From: Party{Name: room.Name, Number: room.Number}, To: Party{ExtensionID: x.ID, Extension: x.Number, Name: x.Name}}
	c.shownNumber = room.Number
	c.precall = true
	app := &confDial{room: room, role: role}
	e.calls[c.ID] = c
	e.order = append(e.order, c)
	c.app = app
	ring := x.RingTimeout
	if ring <= 0 {
		ring = e.cfg.RingTimeout
	}
	for _, dev := range devices {
		known, on := endpointState(c, dev)
		if !known {
			continue
		}
		leg, err := c.Dial(dev, ring)
		if err != nil && !on {
			c.dropLeg(leg)
			continue
		}
		if c.caller == nil {
			c.caller = leg
		}
		if err == nil {
			app.legs = append(app.legs, leg)
		}
	}
	if len(app.legs) == 0 {
		if c.caller == nil {
			delete(e.calls, c.ID)
			e.order = e.order[:len(e.order)-1]
			return "", ErrNoDevice
		}
		c.End(OutcomeUnavailable, EndedBySystem, asterisk.CauseSubscriberAbsent)
		return "", ErrNoDevice
	}
	c.openSegment("ring", x.ID, "")
	c.After("invite", ring)
	c.publish(LiveCallStarted)
	c.save()
	e.confCalled(room, c, Party{ExtensionID: x.ID, Extension: x.Number, Name: x.Name, Number: x.Number}, role)
	return c.ID, nil
}

// confDial rings the devices of an extension called into a room, or a
// number outside; the first to answer joins it.
type confDial struct {
	room ConferenceRoom
	role ConferenceRole
	legs []*Leg
	// number: an outside number rings, through trunks from next on.
	number    bool
	trunks    []TrunkChoice
	next      int
	anonymous bool
	tones     string
}

func (d *confDial) Name() string  { return "conference_invite" }
func (d *confDial) Enter(c *Call) {}

func (d *confDial) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg == nil {
		return
	}
	if leg.State == LegUp && !leg.Gone {
		for _, l := range d.legs {
			if l != leg && !l.Gone {
				c.Hangup(l, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
			}
		}
		leg.Result = LegAnswered
		c.caller = leg
		c.precall = false
		c.syncLeg(leg)
		c.closeSegment("answered")
		if d.number {
			// The outside call costs from now on, also while they decide
			c.Cancel("outbound")
			if c.rec.AnsweredAt.IsZero() {
				c.rec.AnsweredAt = c.e.now()
			}
			c.startDurationLimit()
			c.sendTones(leg, d.tones)
		}
		c.Enter(&confApp{room: d.room, role: d.role, invited: true, outside: d.number})
		return
	}
	if d.number && !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, resultFor(leg))
	}
	for _, l := range d.legs {
		if !l.Gone {
			return
		}
	}
	if d.number && leg.Failover() && d.dialNext(c) == nil {
		return
	}
	outcome := OutcomeNoAnswer
	for _, l := range d.legs {
		switch l.Result {
		case LegBusy:
			outcome = OutcomeBusy
		case LegUnavailable, LegFailed:
			if d.number && outcome == OutcomeNoAnswer {
				outcome = OutcomeTrunksFailed
			}
		}
	}
	c.End(outcome, EndedBySystem, asterisk.CauseNoAnswer)
}

func (d *confDial) Timer(c *Call, name string) {
	if name == "invite" || name == "outbound" && d.number {
		c.End(OutcomeNoAnswer, EndedBySystem, asterisk.CauseNoAnswer)
	}
}

func (d *confDial) Leave(c *Call) {
	for _, l := range d.legs {
		if !l.Gone && l != c.caller {
			c.Hangup(l, asterisk.CauseNormal, LegCancelled)
		}
	}
}
