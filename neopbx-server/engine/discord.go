package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Discord voice channels: a caller dials a channel's number and talks
// with the people in a Discord voice channel (docs/discord.md).
//
// Each channel with callers is a room: a mixing bridge with the callers'
// channels and one external media channel that carries the room's audio
// to the Discord bot and back (16 kHz linear audio over AudioSocket on
// the loopback). Asterisk mixes: each caller hears the channel and the other
// callers, the bot gets the callers' mix without what it sent itself.
// The bot joins with the first caller and leaves with the last; while it
// connects the caller hears a short notice and music on hold.
//
// Who may enter is the Source's to say (the caller's number, the
// channel's list, the permissions of a person inside); the engine asks
// callers from outside for the channel's PIN when it has one. In the room
// a caller mutes and unmutes itself with 1, the call ends after the
// channel's longest time, and no call is recorded while it is in a
// channel: it gets no companions there.
//
// A call that cannot get into the channel, or whose time there is over,
// goes on where the call flow's step says (DiscordStep), or without a flow
// to the channel's fallback; without either it hears why and ends.

// DestinationDiscordChannel is a Discord voice channel. Ref.ID is the
// channel's id in the phone system.
const DestinationDiscordChannel DestinationKind = "discord_channel"

// OutcomeDiscordRefused: the channel did not let the caller in (not
// allowed, wrong PIN, or the bot could not join).
const OutcomeDiscordRefused Outcome = "discord_refused"

// The PIN: three tries per call, then the call ends; the Source counts
// wrong PINs per caller and per channel across calls.
const (
	discordPINTries = 3
	discordPINWait  = 15 * time.Second
	// discordOpenTimeout limits how long the bot may take to join.
	discordOpenTimeout = 30 * time.Second
	// discordMediaTimeout limits how long Asterisk may take to connect
	// the room's audio to the bot and put its channel into the
	// application.
	discordMediaTimeout = 10 * time.Second
	// discordRejoinNotice: callers hear that the connection is being
	// restored when the bot has been joining the channel again that long.
	discordRejoinNotice = 3 * time.Second
	// discordMessageTime is how long the message of a ringing call may take.
	// Whoever writes it gives up earlier and says so (DiscordUnwritten).
	discordMessageTime = 15 * time.Second
	// DiscordMuteKey mutes and unmutes the caller.
	DiscordMuteKey = "1"
)

// The errors of the Discord requests.
var (
	ErrDiscordNotFound = errors.New("engine: nobody is in this Discord channel")
	ErrDiscordOff      = errors.New("engine: Discord channels are not set up")
)

// DiscordChannel is a channel as the engine sees it.
type DiscordChannel struct {
	ID           string
	Number       string
	Name         string
	DepartmentID string
	// AskPIN asks callers from outside for the channel's PIN.
	AskPIN bool
	// MaxDuration ends a call after this long; zero means no limit.
	MaxDuration time.Duration
	// Alone is how long a caller stays with nobody from Discord in the
	// channel; zero means without end.
	Alone time.Duration
	// Fallback takes a call that reached the channel without a call flow's
	// step, when the channel cannot be reached or nobody is there; empty
	// tells the caller why and ends the call.
	Fallback Ref
	Hears    DiscordHears
	// Message writes about each call into the channel's chat (Discord.OnCall).
	Message bool
	// Answerable says that somebody can answer a ringing call there: a
	// message goes out, and there are people who may press its buttons.
	Answerable bool
	// Sounds are what people in the channel hear.
	Sounds DiscordSounds
	// OnlySound is set for DiscordPeer.Open when nobody but calls that ring
	// want the bot there (DiscordYielder).
	OnlySound bool
	// Ring is how long a call rings in Discord before it enters; zero lets
	// it enter at once. Only a call flow's step sets it.
	Ring time.Duration
}

// DiscordSounds name the sounds people in a channel hear (DiscordSounder),
// "" for none.
type DiscordSounds struct {
	Join, Leave, Ring string
}

// The sounds that are not a prompt's or an announcement's key.
const (
	DiscordSoundJoin  = "join"
	DiscordSoundLeave = "leave"
	DiscordSoundRing  = "ring"
)

// Set sets the sounds from settings: "" keeps one, DiscordSilent is none,
// DiscordStandard the standard one, else the key of an announcement.
func (s *DiscordSounds) Set(join, leave, ring string) {
	for _, x := range []struct {
		to            *string
		set, standard string
	}{{&s.Join, join, DiscordSoundJoin}, {&s.Leave, leave, DiscordSoundLeave}, {&s.Ring, ring, DiscordSoundRing}} {
		switch x.set {
		case "":
		case DiscordSilent:
			*x.to = ""
		case DiscordStandard:
			*x.to = x.standard
		default:
			*x.to = x.set
		}
	}
}

// DiscordHears is what callers of a channel hear besides the people there.
type DiscordHears struct {
	// Welcome is what they hear first: "" the standard sentences,
	// DiscordSilent nothing, else the key of a prompt or an announcement,
	// which plays to its end before they enter.
	Welcome string
	// Waiting is what they hear until they enter: "" music, DiscordRinging
	// or DiscordSilent.
	Waiting string
	// MusicClass is the music; "" is the server's.
	MusicClass string
	// NoMuteHint leaves out how to mute oneself; the key works all the same.
	NoMuteHint bool
}

// The values of DiscordHears besides its own ones.
const (
	DiscordSilent  = "none"
	DiscordRinging = "ringing"
	// DiscordStandard is a standard sound (DiscordSounds).
	DiscordStandard = "standard"
)

// DiscordEnd is how a caller's time with a channel ended. A call flow's
// step has a way for each.
type DiscordEnd string

const (
	// DiscordEnded: the caller was with people in the channel, and they
	// left.
	DiscordEnded DiscordEnd = "ended"
	// DiscordNoAnswer: nobody was in the channel within the time a caller
	// waits alone.
	DiscordNoAnswer DiscordEnd = "no_answer"
	// DiscordUnavailable: the bot could not join, or its connection broke.
	DiscordUnavailable DiscordEnd = "unavailable"
	// DiscordNotAllowed: the channel's rules or its PIN kept the caller out.
	DiscordNotAllowed DiscordEnd = "not_allowed"
	// DiscordTimeUp: the longest call is over.
	DiscordTimeUp DiscordEnd = "time_up"
	// DiscordDeclined: somebody in Discord declined the ringing call.
	DiscordDeclined DiscordEnd = "declined"
	// DiscordSentOn: somebody in Discord sent the call on.
	DiscordSentOn DiscordEnd = "sent_on"
)

// DiscordStep is a call flow's step that sends the call into a channel. Its
// times are the step's; the channel's own longest call holds too.
type DiscordStep struct {
	Alone, MaxDuration time.Duration
	// Hears is what the caller hears, from what the channel has; nil leaves
	// that as it is.
	Hears func(channel DiscordHears) DiscordHears
	// Change is a last change to the channel for this call: its message, its
	// sounds, how long it rings; nil changes nothing.
	Change func(ch *DiscordChannel)
	// Ways are the ends the step has a way for. Without one the caller
	// hears why, and the call ends.
	Ways []DiscordEnd
	// Next takes the call when its time with the channel ended in one of
	// Ways. The call has left the channel's bridge. reason says more than
	// the end: not_allowed, wrong_pin, busy, full, lost, ...
	Next func(c *Call, end DiscordEnd, reason string)
	// Left runs instead when the call ends or something else takes it.
	Left func(c *Call, result string)
}

// maxDiscordVisits is how many channels one call may enter, so channels
// that are each other's fallback do not send it round without end.
const maxDiscordVisits = 20

const (
	valueDiscordVisits = "discord.visits"
	// valueDiscordWarned is set once the call's log says that a channel's
	// fallback is out of reach.
	valueDiscordWarned = "discord.warned"
)

// DiscordCaller is who calls a channel.
type DiscordCaller struct {
	// Internal is set for a call from an extension of the phone system.
	Internal    bool
	ExtensionID string
	// Number is the caller's number; "" when it is withheld.
	Number    string
	Anonymous bool
	Name      string
}

// DiscordSource gives the channels and decides who gets in. The engine
// calls Admit and CheckPIN outside its loop; DiscordChannel and PINLocked
// must answer quickly.
type DiscordSource interface {
	DiscordChannel(ctx context.Context, id string) (DiscordChannel, bool, error)
	// Admit says whether the caller may enter the channel, and the name
	// the phone system knows the caller by ("" when it does not), a person's
	// or a contact's, which the bot may show.
	Admit(ctx context.Context, ch DiscordChannel, caller DiscordCaller) (bool, string, error)
	// CheckPIN checks a PIN and counts a wrong one; locked reports that
	// the caller or the channel has had too many wrong PINs lately.
	CheckPIN(ctx context.Context, ch DiscordChannel, caller DiscordCaller, pin string) (ok, locked bool, err error)
	// PINLocked reports whether the caller may not try a PIN now.
	PINLocked(ch DiscordChannel, caller DiscordCaller) bool
}

// DiscordPeer connects the bot to a channel.
type DiscordPeer interface {
	// Open joins the channel; it blocks until the bot is in it or failed.
	Open(ctx context.Context, ch DiscordChannel) (DiscordLink, error)
	// RefusalPrompt is the prompt that tells a caller why Open failed.
	RefusalPrompt(err error) string
}

// DiscordLink is the bot in a channel.
type DiscordLink interface {
	// Address is where Asterisk connects for the room's audio
	// (host:port), Session the UUID it names there (AudioSocket).
	Address() string
	Session() string
	// Done is closed when the bot left the channel on Discord's side.
	Done() <-chan struct{}
	// EndPrompt is the prompt that tells callers why it ended.
	EndPrompt() string
	// Callers tells the bot who is connected, for its nickname: the names
	// Admit gave, "" for a caller it did not know. It must not block.
	Callers(names []string)
	// Humans counts the people in the Discord channel.
	Humans() int
	// Close leaves the channel; it may block for a moment.
	Close()
}

// DiscordRejoiner is a DiscordLink that leaves and joins its channel
// again to repair its connection: Rejoining says true when it starts and
// false when it is back. The callers hear nothing from the channel
// meanwhile, so the engine tells them after discordRejoinNotice.
type DiscordRejoiner interface {
	Rejoining() <-chan bool
}

// DiscordPeople is a DiscordLink that says when somebody in Discord joined
// or left its channel: PeopleChanged gets a value then, and Humans counts
// them.
type DiscordPeople interface {
	PeopleChanged() <-chan struct{}
}

// DiscordSounder is a DiscordLink that plays sounds to the people in its
// channel, not to the callers. Play must not block; Played waits, a moment at
// most, until what plays is over.
type DiscordSounder interface {
	Play(sound string)
	Played()
}

// DiscordYielder is a DiscordLink that gives way at once, while on, to a call
// for another channel its bot has to go to: it is in the channel for a sound
// only.
type DiscordYielder interface {
	GiveWay(on bool)
}

// DiscordCallState is where a call is with a channel.
type DiscordCallState string

// The states of DiscordCall.
const (
	DiscordRingingState DiscordCallState = "ringing" // until somebody accepts it
	DiscordWaiting      DiscordCallState = "waiting" // entering, or in the channel with nobody there
	DiscordTalking      DiscordCallState = "talking"
	DiscordOver         DiscordCallState = "ended"
)

// DiscordCall is a call's state for the message about it.
type DiscordCall struct {
	Channel DiscordChannel
	CallID  string
	// Visit tells apart the times calls came to a channel: a call may come
	// back.
	Visit int64
	// Person is whom the phone system knows the caller as, from Admit, ""
	// when it does not: never the name the line sent. Number is "" when
	// withheld.
	Person, Number string
	State          DiscordCallState
	// Started is when the call came to the channel, Since when the state
	// began.
	Started, Since time.Time
	// AcceptedBy is the Discord user who took the ringing call, EndedBy the
	// one who declined it, hung up or sent it on, "" for nobody. Reason is why
	// it is over: no_answer, declined, sent_on, hung_up, over, left (the
	// caller hung up), busy, lost, ...
	AcceptedBy, EndedBy string
	Reason              string
	// Muted is set while Discord mutes the caller, SelfMuted while the caller
	// does.
	Muted, SelfMuted bool
	// SendOn says there is somewhere to send the call on to.
	SendOn bool
}

// DiscordAction is a button under a call's message.
type DiscordAction string

// The actions of DiscordPress.
const (
	DiscordAccept  DiscordAction = "accept"
	DiscordDecline DiscordAction = "decline"
	DiscordMute    DiscordAction = "mute"
	DiscordUnmute  DiscordAction = "unmute"
	DiscordHangUp  DiscordAction = "hang_up"
	DiscordSendOn  DiscordAction = "send_on"
)

// ErrDiscordTooLate: the call is not in the state the button was for; it was
// answered, is over or went on.
var ErrDiscordTooLate = errors.New("engine: the call in the Discord channel has moved on")

// Discord sets up Discord voice channels. A nil *Discord in Config turns
// them off.
type Discord struct {
	Source DiscordSource
	Peer   DiscordPeer
	// Speak plays the prompts (discord.*, tone.mute, tone.unmute).
	Speak Speaker
	// Format is the external media format; "" is slin16. The media
	// channel speaks AudioSocket over TCP.
	Format string
	// MusicClass is the music while the bot connects; "" is the call
	// handling settings' class.
	MusicClass string
	// OnChange runs in the engine's loop after a caller joined or left, a
	// caller muted, or a channel's bot connected. It must not block.
	OnChange func(DiscordState)
	// OnJoin runs in the engine's loop when a caller entered a channel
	// (for the audit log). It must not block.
	OnJoin func(ch DiscordChannel, callID string, from Party)
	// OnCall runs in the engine's loop when a call's state in a channel with
	// Message changed. It must not block.
	OnCall func(DiscordCall)
}

// DiscordMember is a caller in a channel.
type DiscordMember struct {
	CallID   string
	Party    Party
	Muted    bool
	JoinedAt time.Time
}

// DiscordState is a channel with callers.
type DiscordState struct {
	ChannelID    string
	DepartmentID string
	// Connected is set once the bot is in the channel.
	Connected bool
	StartedAt time.Time
	Members   []DiscordMember
	// Waiting counts callers who wait for the bot.
	Waiting int
}

type discordState struct {
	rooms   map[string]*discordRoom
	bridges map[asterisk.BridgeID]*discordRoom
	chans   map[asterisk.ChannelID]*discordRoom
	// last holds, per channel, the gone channel of the channel's last
	// room: the next room's bot joins only once that room's bot failed to
	// join or has left, so the bridge does not find the channel busy and
	// the old link's leave cannot take the new one out.
	last map[string]chan struct{}
	seq  int
	// visits counts the times a call came to a channel.
	visits int64
}

// discordRoom is a channel with callers. A room is one join of the bot:
// every caller of the channel waits for it and then attaches to it. It
// opens in two steps, the bot joining (link) and Asterisk connecting the
// room's audio to it (media entering the application); callers wait
// until both are done.
type discordRoom struct {
	ch        DiscordChannel
	bridge    asterisk.BridgeID
	media     asterisk.ChannelID
	link      DiscordLink
	mediaWait *timer
	// ringing repeats the sound of a call that rings.
	ringing *timer
	// rejoin runs while the bot repairs its connection, until callers
	// are told.
	rejoin *timer
	open   bool
	closed bool
	// abandoned is set when the room closed; a bot that has not started
	// to join yet does not.
	abandoned atomic.Bool
	// gone is closed once the room's bot failed to join or has left.
	gone      chan struct{}
	goneOnce  sync.Once
	members   []*discordApp
	waiting   []*discordApp
	startedAt time.Time
}

func (e *Engine) discords() *discordState {
	if e.dc == nil {
		e.dc = &discordState{rooms: map[string]*discordRoom{}, bridges: map[asterisk.BridgeID]*discordRoom{}, chans: map[asterisk.ChannelID]*discordRoom{},
			last: map[string]chan struct{}{}}
	}
	return e.dc
}

// discordBridge reports whether a bridge is a Discord room's.
func (e *Engine) discordBridge(id asterisk.BridgeID) bool {
	if e.dc == nil {
		return false
	}
	_, ok := e.dc.bridges[id]
	return ok
}

// discordChan reports whether a channel is the media channel of a room
// that is still open. A closed room's channel is left to the orphan check
// when the room could not hang it up.
func (e *Engine) discordChan(id asterisk.ChannelID) bool {
	if e.dc == nil {
		return false
	}
	r, ok := e.dc.chans[id]
	return ok && !r.closed
}

func (e *Engine) registerDiscord() {
	if e.cfg.Discord == nil {
		return
	}
	e.dests.Register(DestinationDiscordChannel, ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		ctx, cancel := e.command()
		defer cancel()
		ch, ok, err := e.cfg.Discord.Source.DiscordChannel(ctx, ref.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrUnknown
		}
		return &discordApp{ch: ch}, nil
	}))
}

// DiscordFlow is the application of a call flow's step that sends the call
// into a channel. It answers ErrDiscordOff without Discord channels and
// ErrUnknown for a channel that is not there.
func (c *Call) DiscordFlow(id string, step DiscordStep) (Application, error) {
	if c.e.cfg.Discord == nil {
		return nil, ErrDiscordOff
	}
	ref := Ref{Kind: DestinationDiscordChannel, ID: id}
	c.Trace(TraceDestination, ref, "")
	app, err := c.e.dests.Application(c, ref)
	if err != nil {
		return nil, err
	}
	a, ok := app.(*discordApp)
	if !ok {
		return nil, ErrUnknown
	}
	a.flow = &step
	a.ch.Alone = step.Alone
	if step.Hears != nil {
		a.ch.Hears = step.Hears(a.ch.Hears)
	}
	if step.Change != nil {
		step.Change(&a.ch)
	}
	if step.MaxDuration > 0 && (a.ch.MaxDuration == 0 || step.MaxDuration < a.ch.MaxDuration) {
		a.ch.MaxDuration = step.MaxDuration
	}
	c.dest = Destination{Kind: ref.Kind, ID: ref.ID}
	return a, nil
}

// discordApp is one caller's call into a channel.
type discordApp struct {
	ch     DiscordChannel
	caller DiscordCaller
	call   *Call
	// flow is the call flow's step that sent the call here, nil without.
	flow *DiscordStep
	// asked is what companionsAsked was before the channel, for where the
	// call goes next.
	asked bool
	// toName is whom the record named before the channel.
	toName string
	// room is the room the caller waits for or is in.
	room *discordRoom
	// met is set once somebody from Discord was in the channel with the
	// caller.
	met bool
	// result is what a flow's step gets when the call ends here (Left).
	result string

	step     string // "admit", "pin", "checking", "waiting", "joined", "closing"
	digits   string
	tries    int
	playback asterisk.PlaybackID
	then     func()
	// notice is the playback that tells the caller the connection is
	// being restored; it stops when the bot is back.
	notice asterisk.PlaybackID
	music  bool
	// muted is what Asterisk does: the caller muted themselves (selfMuted),
	// or Discord did (held), which only Discord takes back.
	muted, selfMuted, held bool
	// greeting is set while an own welcome plays: the caller enters after it.
	greeting bool
	// acceptedBy is who in Discord took the ringing call, endedBy who ended it.
	acceptedBy, endedBy string
	// offered is set once the message about the ringing call is there.
	offered bool
	// visit is the number of this time in a channel.
	visit int64
	// startedAt is when the call came to the channel, told its last state
	// for the message about it.
	startedAt time.Time
	told      DiscordCall
	// alone is set while the time alone in the channel runs, isAnswered
	// once the channel counts as having answered the call.
	alone, isAnswered bool
	// person is who the caller is in the phone system, from Admit.
	person   string
	joinedAt time.Time
	left     bool
}

func (a *discordApp) Name() string { return "discord" }

func (a *discordApp) cfg(c *Call) *Discord { return c.e.cfg.Discord }

// say plays prompts to the caller and runs then when they end.
func (a *discordApp) say(c *Call, then func(), items ...Say) {
	a.then = then
	a.playback = c.speak(a.cfg(c).Speak, c.caller, items...)
	if a.playback == "" {
		a.then = nil
		then()
	}
}

// discordEnds are the ends of a caller's time with a channel by the prompt
// that says why. What an administrator ended goes on nowhere.
var discordEnds = map[string]DiscordEnd{
	"discord.not_allowed": DiscordNotAllowed, "discord.wrong_pin": DiscordNotAllowed, "discord.unavailable": DiscordUnavailable,
	"discord.busy": DiscordUnavailable, "discord.full": DiscordUnavailable, "discord.removed": DiscordUnavailable, "discord.lost": DiscordUnavailable,
	"discord.no_message": DiscordUnavailable, "discord.time_up": DiscordTimeUp,
}

// next is where the call goes at an end, nil when it ends here.
func (a *discordApp) next(c *Call, end DiscordEnd, key string) func() bool {
	if a.flow != nil {
		if !slices.Contains(a.flow.Ways, end) {
			return nil
		}
		return func() bool {
			a.flow.Next(c, end, discordReason(key))
			return true
		}
	}
	ref := a.ch.Fallback
	if ref.IsZero() || end == DiscordTimeUp || end == DiscordNotAllowed {
		// Who may not enter the channel does not get past it either
		return nil
	}
	if !c.MayReachFrom(a.ch.DepartmentID, ref) {
		if warned, _ := c.Value(valueDiscordWarned).(bool); !warned {
			c.SetValue(valueDiscordWarned, true)
			c.Logger().Warn("the Discord channel's fallback lies in another company", "channel", a.ch.Number, "kind", ref.Kind, "id", ref.ID)
		}
		return nil
	}
	return func() bool {
		app := c.towards(ref)
		if app == nil {
			return false
		}
		c.save()
		c.Enter(app)
		return true
	}
}

// goesOn takes the caller out of the channel and sends the call on. It
// reports false when the call has nowhere to go.
func (a *discordApp) goesOn(c *Call, end DiscordEnd, key string) bool {
	next := a.next(c, end, key)
	if next == nil {
		return false
	}
	a.leaveRoom(c)
	if c.segment < 0 || c.rec.Segments[c.segment].Kind != string(DestinationDiscordChannel) {
		// Refused before the channel: the record says why all the same
		c.openSegment(string(DestinationDiscordChannel), c.caller.Device.ExtensionID, c.caller.Device.ID)
	}
	c.closeSegment(discordReason(key))
	a.tellOver(c, discordReason(key))
	c.Logger().Info("a call goes on from a Discord channel", "channel", a.ch.Number, "end", string(end), "reason", discordReason(key))
	a.left = true
	if next() {
		return true
	}
	a.left = false
	return false
}

// leaveRoom takes the caller out of the room: silent for it, out of its
// bridge and heard again.
func (a *discordApp) leaveRoom(c *Call) {
	c.Cancel("pin")
	c.Cancel("alone")
	c.Cancel("limit")
	c.Cancel("ring")
	a.stopSaying(c)
	a.stopMusic(c)
	a.setMute(false, false)
	if a.step == "joined" {
		if err := c.LeaveBridge(c.caller); err != nil {
			c.Logger().Warn("could not take a caller out of a Discord channel's bridge", "err", err)
		}
	}
	a.step, a.greeting = "left", false
	a.dropFromRoom(c)
	if c.state == CallTalking {
		// Nobody is on the line until somebody takes the call
		c.state = CallRouting
		c.publish(LiveCallChanged)
	}
	if !a.asked {
		// The recording rules count again for whom the call goes to
		c.companionsAsked, c.companionsDue = false, false
	}
	if c.rec.AnsweredAt.IsZero() {
		c.rec.To.Name = a.toName
	}
}

// stopSaying stops what the caller hears of the prompts.
func (a *discordApp) stopSaying(c *Call) {
	id := a.playback
	a.playback, a.then, a.notice = "", nil, ""
	if id != "" {
		_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
	}
}

// refuse sends a caller who did not get into the channel on, or tells them
// why and ends the call.
func (a *discordApp) refuse(c *Call, key string) {
	end := discordEnds[key]
	if key == "discord.wrong_pin" && a.step != "told" && a.next(c, end, key) != nil {
		// Whose PIN was wrong hears so before the call goes on
		c.Cancel("pin")
		a.step = "told"
		a.say(c, func() { a.refuse(c, key) }, Say{Key: key})
		return
	}
	if a.goesOn(c, end, key) {
		return
	}
	a.result = string(end)
	a.stopWaiting(c)
	a.step, a.greeting = "closing", false
	a.tellOver(c, discordReason(key))
	if key == "discord.no_message" {
		key = "discord.unavailable"
	}
	// Why comes at once, not after what still plays
	a.stopSaying(c)
	c.Cancel("pin")
	a.stopMusic(c)
	if c.segment >= 0 {
		c.closeSegment(discordReason(key))
	}
	a.say(c, func() { c.End(OutcomeDiscordRefused, EndedBySystem, asterisk.CauseNormal) }, Say{Key: key})
}

func (a *discordApp) Enter(c *Call) {
	a.call = c
	if err := c.AnswerAsService(); err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	// A call is never recorded in a Discord channel: it gets no
	// companions there, whatever the recording rules say.
	a.asked, a.toName = c.companionsAsked, c.rec.To.Name
	c.companionsAsked = true
	visits, _ := c.Value(valueDiscordVisits).(int)
	c.SetValue(valueDiscordVisits, visits+1)
	if visits >= maxDiscordVisits {
		c.Logger().Warn("a call went round through Discord channels and ends", "channel", a.ch.Number)
		a.flow, a.ch.Fallback = nil, Ref{}
		a.refuse(c, "discord.unavailable")
		return
	}
	c.rec.To.Name = a.ch.Name
	// A trunk's default brings calls without a DID and so without a
	// department; such a call belongs to the channel's, as one to an
	// extension belongs to the extension's.
	if c.rec.DepartmentID == "" {
		c.rec.DepartmentID = a.ch.DepartmentID
	}
	from := c.rec.From
	a.caller = DiscordCaller{Internal: c.caller.Device.ExtensionID != "", ExtensionID: c.caller.Device.ExtensionID,
		Number: from.Number, Anonymous: c.rec.Anonymous, Name: from.Name}
	if a.caller.Anonymous {
		a.caller.Number = ""
	}
	a.step = "admit"
	src := a.cfg(c).Source
	var ok bool
	var person string
	c.Background(10*time.Second, func(ctx context.Context) error {
		var err error
		ok, person, err = src.Admit(ctx, a.ch, a.caller)
		return err
	}, func(c *Call, err error) {
		a.person = person
		if err != nil || !ok {
			if err != nil {
				c.Logger().Warn("could not decide who may enter a Discord channel", "channel", a.ch.Number, "err", err)
			}
			a.refuse(c, "discord.not_allowed")
			return
		}
		if a.ch.AskPIN && !a.caller.Internal {
			if src.PINLocked(a.ch, a.caller) {
				a.refuse(c, "discord.wrong_pin")
				return
			}
			a.askPIN(c)
			return
		}
		a.enter(c)
	})
}

// enter lets an admitted caller into the channel, or rings there first.
func (a *discordApp) enter(c *Call) {
	st := c.e.discords()
	st.visits++
	a.startedAt, a.visit = c.e.now(), st.visits
	if a.ch.Ring > 0 {
		a.ring(c)
		return
	}
	a.connect(c)
}

// ring lets the call ring in Discord: a message with buttons goes out, and
// the caller hears ringing until somebody accepts, declines or the time is
// up. With a sound for it the bot goes into the channel meanwhile.
func (a *discordApp) ring(c *Call) {
	// The caller may have spent a while with the PIN: who can answer is asked
	// again
	ctx, cancel := c.e.command()
	if ch, ok, err := a.cfg(c).Source.DiscordChannel(ctx, a.ch.ID); err == nil {
		a.ch.Answerable = ok && ch.Answerable
	}
	cancel()
	if !a.ch.Answerable || !a.ch.Message || a.cfg(c).OnCall == nil {
		c.Logger().Warn("a call cannot ring in a Discord channel: no message goes out, or nobody may answer it", "channel", a.ch.Number)
		a.refuse(c, "discord.no_message")
		return
	}
	a.step = "ringing"
	c.openSegment(string(DestinationDiscordChannel), c.caller.Device.ExtensionID, c.caller.Device.ID)
	// The time to answer starts once the message is there (DiscordWritten)
	c.After("ring", discordMessageTime)
	a.tell(c, DiscordRingingState)
	if a.ownWelcome() {
		a.greeting = true
		a.say(c, func() { a.greeted(c) }, Say{Key: a.ch.Hears.Welcome})
	} else {
		a.startWaiting(c)
	}
	if a.ch.Sounds.Ring != "" {
		ch := a.ch
		ch.OnlySound = true
		a.room = c.e.discordRoom(ch)
		a.room.waiting = append(a.room.waiting, a)
		c.e.discordRings(a.room)
	}
}

func (a *discordApp) ownWelcome() bool {
	return a.ch.Hears.Welcome != "" && a.ch.Hears.Welcome != DiscordSilent
}

// tell gives the call's state to whoever writes about it.
func (a *discordApp) tell(c *Call, state DiscordCallState) {
	d := a.cfg(c)
	if !a.ch.Message || d.OnCall == nil || a.told.State == DiscordOver {
		return
	}
	now := c.e.now()
	x := DiscordCall{Channel: a.ch, CallID: c.ID, Visit: a.visit, Person: a.person, State: state, Started: a.startedAt, Since: now, AcceptedBy: a.acceptedBy, Muted: a.held, SelfMuted: a.selfMuted,
		SendOn: a.next(c, DiscordSentOn, "discord.sent_on") != nil}
	if x.State == a.told.State {
		x.Since = a.told.Since
	}
	if !c.rec.Anonymous {
		x.Number = a.caller.Number
	}
	if x == a.told {
		return
	}
	a.told = x
	d.OnCall(x)
}

// tellOver says that the call's time with the channel is over, once.
func (a *discordApp) tellOver(c *Call, reason string) {
	if a.told.State == "" || a.told.State == DiscordOver {
		return
	}
	d := a.cfg(c)
	x := a.told
	x.State, x.Since, x.EndedBy, x.Reason = DiscordOver, c.e.now(), a.endedBy, reason
	a.told = x
	d.OnCall(x)
}

func (a *discordApp) askPIN(c *Call) {
	a.step = "pin"
	a.digits = ""
	a.say(c, func() {}, Say{Key: "discord.enter_pin"})
	c.After("pin", discordPINWait)
}

func (a *discordApp) checkPIN(c *Call) {
	c.Cancel("pin")
	pin := a.digits
	a.digits = ""
	a.step = "checking"
	var ok, locked bool
	src := a.cfg(c).Source
	c.Background(10*time.Second, func(ctx context.Context) error {
		var err error
		ok, locked, err = src.CheckPIN(ctx, a.ch, a.caller, pin)
		return err
	}, func(c *Call, err error) {
		if err == nil && ok {
			a.enter(c)
			return
		}
		a.tries++
		if locked || a.tries >= discordPINTries {
			a.refuse(c, "discord.wrong_pin")
			return
		}
		a.say(c, func() { a.askPIN(c) }, Say{Key: "discord.wrong_pin"})
	})
}

// connect puts the caller into the room, or makes the caller wait while
// the bot joins.
func (a *discordApp) connect(c *Call) {
	e := c.e
	r := a.room
	if r == nil || r.closed {
		r = e.discordRoom(a.ch)
	}
	a.room = r
	// A call that rang has heard the welcome, or still does
	own := a.ownWelcome() && a.acceptedBy == ""
	if r.open && !own && !a.greeting {
		a.tell(c, DiscordWaiting)
		r.waiting = slices.DeleteFunc(r.waiting, func(x *discordApp) bool { return x == a })
		a.join(c, r)
		return
	}
	a.step = "waiting"
	if !slices.Contains(r.waiting, a) {
		r.waiting = append(r.waiting, a)
	}
	r.giveWay()
	// The call log's stretch in the channel starts while the caller
	// waits for the bot, so a bot that cannot join shows there too.
	if c.segment < 0 || c.rec.Segments[c.segment].Kind != string(DestinationDiscordChannel) {
		c.openSegment(string(DestinationDiscordChannel), c.caller.Device.ExtensionID, c.caller.Device.ID)
	}
	a.tell(c, DiscordWaiting)
	switch {
	case a.acceptedBy != "":
		// What they hear since it rang goes on until they are in
	case own:
		a.greeting = true
		a.say(c, func() { a.greeted(c) }, Say{Key: a.ch.Hears.Welcome})
	case a.ch.Hears.Welcome == DiscordSilent:
		a.startWaiting(c)
	default:
		a.say(c, func() { a.startWaiting(c) }, Say{Key: "discord.connecting"})
	}
	e.discordChanged(r)
}

// greeted goes on after an own welcome: into the room when it is open, else
// the caller waits for it.
func (a *discordApp) greeted(c *Call) {
	a.greeting = false
	r := a.room
	if a.step == "ringing" {
		a.startWaiting(c)
		return
	}
	if a.step != "waiting" || r == nil {
		return
	}
	if !r.open {
		a.startWaiting(c)
		return
	}
	r.waiting = slices.DeleteFunc(r.waiting, func(x *discordApp) bool { return x == a })
	a.join(c, r)
}

// startWaiting plays what a caller hears until they enter.
func (a *discordApp) startWaiting(c *Call) {
	switch a.ch.Hears.Waiting {
	case DiscordSilent:
	case DiscordRinging:
		if a.step == "waiting" || a.step == "ringing" {
			c.RingCaller()
		}
	default:
		a.startMusic(c)
	}
}

func (a *discordApp) startMusic(c *Call) {
	if a.step != "waiting" && a.step != "ringing" || a.music {
		return
	}
	class := a.ch.Hears.MusicClass
	if class == "" {
		class = a.cfg(c).MusicClass
	}
	if class == "" {
		class = c.e.features().MusicClass
	}
	leg := c.caller
	if err := c.Do("music", func(ctx context.Context, p asterisk.Port) error { return p.StartMOH(ctx, leg.Channel, class) }); err == nil {
		a.music = true
	}
}

func (a *discordApp) stopMusic(c *Call) {
	c.StopRingingCaller()
	if !a.music {
		return
	}
	a.music = false
	leg := c.caller
	_ = c.Do("stop music", func(ctx context.Context, p asterisk.Port) error { return p.StopMOH(ctx, leg.Channel) })
}

// join moves the caller into the room's bridge.
func (a *discordApp) join(c *Call, r *discordRoom) {
	e := c.e
	a.stopSaying(c)
	a.stopMusic(c)
	leg := c.caller
	if err := c.Do("join Discord channel", func(ctx context.Context, p asterisk.Port) error {
		return p.AddToBridge(ctx, r.bridge, leg.Channel, asterisk.BridgeOptions{AbsorbDTMF: true})
	}); err != nil {
		if errors.Is(err, asterisk.ErrNotFound) {
			// The caller hung up and the engine has not heard yet: the
			// hang-up ends the call.
			a.step = "closing"
			return
		}
		a.refuse(c, "discord.unavailable")
		return
	}
	leg.bridge = r.bridge
	a.step = "joined"
	now := e.now()
	a.joinedAt = now
	r.members = append(r.members, a)
	r.giveWay()
	if c.segment < 0 || c.rec.Segments[c.segment].Kind != string(DestinationDiscordChannel) {
		c.openSegment(string(DestinationDiscordChannel), c.caller.Device.ExtensionID, c.caller.Device.ID)
	}
	c.dirty = true
	a.met = r.people() > 0
	if a.met || a.ch.Alone == 0 {
		a.answered(c)
	}
	a.waitAlone(c)
	if a.met {
		a.tell(c, DiscordTalking)
	} else {
		a.tell(c, DiscordWaiting)
	}
	r.play(a.ch.Sounds.Join)
	c.Logger().Info("joined a Discord channel", "channel", a.ch.Number)
	if a.ch.MaxDuration > 0 {
		c.After("limit", a.ch.MaxDuration)
	}
	if items := a.joinedItems(); len(items) > 0 {
		a.say(c, func() {}, items...)
	}
	if d := a.cfg(c); d.OnJoin != nil {
		d.OnJoin(a.ch, c.ID, c.rec.From)
	}
	e.discordChanged(r)
}

// joinedItems is what a caller hears who entered the channel.
func (a *discordApp) joinedItems() []Say {
	key := map[string]string{"key": DiscordMuteKey}
	h := a.ch.Hears
	var items []Say
	switch {
	case h.Welcome == "" && !h.NoMuteHint:
		items = append(items, Say{Key: "discord.joined", Digits: key})
	case h.Welcome == "":
		items = append(items, Say{Key: "discord.entered"})
	case !h.NoMuteHint:
		items = append(items, Say{Key: "discord.mute_hint", Digits: key})
	}
	if !a.met && h.Welcome != DiscordSilent {
		items = append(items, Say{Key: "discord.alone"})
	}
	return items
}

// answered marks the call as answered by the channel. A caller who waits
// for somebody for a set time is not answered before somebody comes.
func (a *discordApp) answered(c *Call) {
	if a.isAnswered {
		return
	}
	a.isAnswered = true
	if c.rec.AnsweredAt.IsZero() {
		c.rec.AnsweredAt = c.e.now()
	}
	c.rec.AnsweredBy = &Party{Number: a.ch.Number, Name: a.ch.Name}
	c.state = CallTalking
	c.dirty = true
	// Like any answered call the engine would offer it to the companions
	// now; companionsAsked (set in Enter) is what keeps the recorder away.
	c.partiesChanged()
	c.publish(LiveCallAnswered)
}

// waitAlone starts the time a caller stays with nobody from Discord in the
// channel, or ends it when somebody is there.
func (a *discordApp) waitAlone(c *Call) {
	if a.ch.Alone <= 0 || a.step != "joined" || a.room == nil {
		return
	}
	if a.room.people() > 0 {
		c.Cancel("alone")
		a.alone = false
		return
	}
	if !a.alone {
		a.alone = true
		c.After("alone", a.ch.Alone)
	}
}

// nobody ends a caller's time in a channel where nobody is.
func (a *discordApp) nobody(c *Call) {
	// "ended" is the record's word for an administrator's end
	end, word := DiscordNoAnswer, "no_answer"
	if a.met {
		end, word = DiscordEnded, "over"
	}
	// Without a flow a call people took is over when they left; the
	// fallback is for one nobody took
	if (!a.met || a.flow != nil) && a.goesOn(c, end, "discord."+word) {
		return
	}
	a.result = string(end)
	if c.segment >= 0 {
		c.closeSegment(word)
	}
	a.tellOver(c, word)
	a.closing(c, "discord.alone", "general.goodbye")
}

func (a *discordApp) Event(c *Call, leg *Leg, ev asterisk.Event) {
	switch ev := ev.(type) {
	case asterisk.PlaybackFinished:
		if ev.Playback.ID == a.playback && a.playback != "" {
			a.playback = ""
			if then := a.then; then != nil {
				a.then = nil
				then()
			}
		}
	case asterisk.ChannelDTMF:
		if leg != c.caller {
			return
		}
		a.key(c, ev.Digit)
	}
}

// key handles a key the caller pressed.
func (a *discordApp) key(c *Call, digit string) {
	switch a.step {
	case "pin":
		if digit == "#" {
			a.checkPIN(c)
			return
		}
		if len(a.digits) < 16 {
			a.digits += digit
		}
		c.After("pin", discordPINWait)
	case "joined":
		if digit != DiscordMuteKey {
			return
		}
		if a.held {
			// The caller hears that they still are
			a.say(c, func() {}, Say{Key: "tone.mute"})
			return
		}
		if !a.setMute(!a.selfMuted, false) {
			return
		}
		a.sayMuted(c)
	}
}

func (a *discordApp) Timer(c *Call, name string) {
	switch name {
	case "pin":
		if a.step != "pin" {
			return
		}
		if a.digits != "" {
			a.checkPIN(c)
			return
		}
		a.tries++
		if a.tries >= discordPINTries {
			a.refuse(c, "discord.wrong_pin")
			return
		}
		a.askPIN(c)
	case "limit":
		if a.step == "joined" {
			if a.goesOn(c, DiscordTimeUp, "discord.time_up") {
				return
			}
			a.result = string(DiscordTimeUp)
			a.closing(c, "discord.time_up")
		}
	case "ring":
		if a.step != "ringing" {
			return
		}
		if !a.offered {
			// Nobody had a button to answer with
			a.refuse(c, "discord.no_message")
			return
		}
		if a.goesOn(c, DiscordNoAnswer, "discord.no_answer") {
			return
		}
		a.unanswered(c, DiscordNoAnswer)
	case "alone":
		a.alone = false
		if a.step == "joined" && a.room != nil && a.room.people() == 0 {
			a.nobody(c)
		}
	}
}

// unanswered ends a call that rang in vain and has no way to go on.
func (a *discordApp) unanswered(c *Call, end DiscordEnd) {
	a.result = string(end)
	a.tellOver(c, string(end))
	if c.segment >= 0 {
		c.closeSegment(string(end))
	}
	a.closing(c, "discord.unavailable")
}

// stopWaiting takes a caller who is not in the room yet off its list: whose
// call is ending does not enter once the room opens, nor go on when it fails.
func (a *discordApp) stopWaiting(c *Call) {
	if a.step != "joined" {
		a.dropFromRoom(c)
	}
}

// closing tells a caller in the room why the call ends, then ends it.
func (a *discordApp) closing(c *Call, key string, more ...string) {
	a.stopWaiting(c)
	a.step, a.greeting = "closing", false
	a.tellOver(c, discordReason(key))
	a.stopSaying(c)
	a.stopMusic(c)
	if c.segment >= 0 {
		c.closeSegment(discordReason(key))
	}
	items := []Say{{Key: key}}
	for _, k := range more {
		items = append(items, Say{Key: k})
	}
	a.say(c, func() {
		outcome := OutcomeAnswered
		if c.rec.AnsweredAt.IsZero() {
			outcome = OutcomeNoAnswer
		}
		c.End(outcome, EndedBySystem, asterisk.CauseNormal)
	}, items...)
	if !c.ended && c.dirty {
		c.save()
	}
}

// Leave takes the caller out of the room.
func (a *discordApp) Leave(c *Call) {
	if a.left {
		return
	}
	a.left = true
	if c.segment >= 0 && c.rec.Segments[c.segment].Kind == string(DestinationDiscordChannel) {
		c.closeSegment("left")
	}
	if !a.asked {
		c.companionsAsked = false
	}
	a.tellOver(c, "left")
	if a.flow != nil && a.flow.Left != nil {
		if a.result == "" {
			a.result = "left"
		}
		a.flow.Left(c, a.result)
	}
	a.dropFromRoom(c)
}

// dropFromRoom takes the caller off the room's lists and closes the room
// after the last one.
func (a *discordApp) dropFromRoom(c *Call) {
	e := c.e
	r := a.room
	a.room = nil
	if r == nil {
		return
	}
	if i := slices.Index(r.members, a); i >= 0 {
		r.members = slices.Delete(r.members, i, i+1)
		r.play(a.ch.Sounds.Leave)
	}
	if i := slices.Index(r.waiting, a); i >= 0 {
		r.waiting = slices.Delete(r.waiting, i, i+1)
	}
	if len(r.members) == 0 && len(r.waiting) == 0 {
		e.closeDiscordRoom(r)
	}
	r.giveWay()
	e.discordChanged(r)
}

// giveWay tells the bot whether anybody but calls that ring needs it here.
func (r *discordRoom) giveWay() {
	if y, ok := r.link.(DiscordYielder); ok && !r.closed {
		y.GiveWay(len(r.members) == 0 && !slices.ContainsFunc(r.waiting, func(a *discordApp) bool { return a.step != "ringing" }))
	}
}

// discordRoom returns the channel's room, making it and starting the bot
// on the first caller.
func (e *Engine) discordRoom(ch DiscordChannel) *discordRoom {
	st := e.discords()
	if r := st.rooms[ch.ID]; r != nil {
		r.ch = ch
		return r
	}
	st.seq++
	r := &discordRoom{ch: ch, bridge: asterisk.BridgeID(fmt.Sprintf("discord-%s-%d", ch.ID, st.seq)), startedAt: e.now()}
	st.rooms[ch.ID] = r
	ctx, cancel := e.command()
	_, err := e.port.CreateBridge(ctx, asterisk.BridgeRequest{ID: r.bridge, Type: asterisk.BridgeMixing, Name: "discord " + ch.Number})
	cancel()
	if err != nil {
		if unanswered(err) {
			e.lateBridge(r.bridge)
		}
		r.closed = true
		delete(st.rooms, ch.ID)
		// The callers hear that the channel is not reachable.
		e.after(0, func() { e.discordFailed(r, "discord.unavailable", fmt.Errorf("making the bridge: %w", err)) })
		return r
	}
	st.bridges[r.bridge] = r
	peer := e.cfg.Discord.Peer
	prev := st.last[ch.ID]
	r.gone = make(chan struct{})
	st.last[ch.ID] = r.gone
	go func() {
		if prev != nil {
			// The bot of the channel's last room is still joining or
			// leaving; joining now would find the channel busy, or have
			// that leave take the new join out with it.
			select {
			case <-prev:
			case <-e.runCtx.Done():
				r.left()
				return
			}
		}
		if r.abandoned.Load() {
			// Every caller hung up while the last bot left.
			r.left()
			return
		}
		ctx, cancel := context.WithTimeout(e.runCtx, discordOpenTimeout)
		link, err := peer.Open(ctx, ch)
		cancel()
		if !e.post(func() { e.discordOpened(r, link, err) }) {
			if link != nil {
				link.Close()
			}
			r.left()
		}
	}()
	return r
}

// left marks the room's bot as gone: it failed to join or has left.
func (r *discordRoom) left() {
	r.goneOnce.Do(func() { close(r.gone) })
}

// discordLeave lets a room's bot leave the channel outside the loop; the
// channel's next join waits until it has.
func (e *Engine) discordLeave(r *discordRoom, link DiscordLink) {
	go func() {
		if y, ok := link.(DiscordYielder); ok {
			y.GiveWay(true)
		}
		if s, ok := link.(DiscordSounder); ok {
			// The last caller's leaving is heard before the bot goes
			s.Played()
		}
		link.Close()
		r.left()
		e.post(func() {
			if st := e.discords(); st.last[r.ch.ID] == r.gone {
				delete(st.last, r.ch.ID)
			}
		})
	}()
}

// discordOpened runs when the bot joined or failed.
func (e *Engine) discordOpened(r *discordRoom, link DiscordLink, err error) {
	if link == nil {
		r.left()
	}
	if r.closed {
		if link != nil {
			e.discordLeave(r, link)
		}
		return
	}
	if err != nil {
		e.discordFailed(r, e.cfg.Discord.Peer.RefusalPrompt(err), err)
		return
	}
	r.link = link
	r.giveWay()
	e.discordRings(r)
	if rj, ok := link.(DiscordRejoiner); ok {
		go func() {
			for {
				select {
				case on := <-rj.Rejoining():
					e.post(func() { e.discordRejoining(r, link, on) })
				case <-link.Done():
					return
				}
			}
		}()
	}
	if p, ok := link.(DiscordPeople); ok {
		go func() {
			for {
				select {
				case <-p.PeopleChanged():
					e.post(func() { e.discordPeople(r, link) })
				case <-link.Done():
					return
				}
			}
		}()
	}
	// The bot may leave on Discord's side at any time from now on.
	go func() {
		<-link.Done()
		e.post(func() {
			if !r.closed && r.link == link {
				e.discordLost(r, link.EndPrompt())
			}
		})
	}()
	format := e.cfg.Discord.Format
	if format == "" {
		format = "slin16"
	}
	st := e.discords()
	st.seq++
	r.media = asterisk.ChannelID(fmt.Sprintf("%s%s-%d", discordMediaPrefix, r.ch.ID, st.seq))
	st.chans[r.media] = r
	ctx, cancel := e.command()
	_, err = e.port.ExternalMedia(ctx, asterisk.ExternalMediaRequest{ID: r.media, Host: link.Address(), Format: format,
		Encapsulation: "audiosocket", Transport: "tcp", Data: link.Session()})
	cancel()
	if err != nil {
		// Asterisk may have made the channel although the request failed
		// (its answer timed out): it stays the room's, so closing the room
		// hangs it up and a late StasisStart does not become a call.
		e.discordFailed(r, "discord.unavailable", fmt.Errorf("connecting the audio: %w", err))
		return
	}
	// Asterisk answers once the channel dials the bot; it enters the
	// application, and may join a bridge, only after the bot took the
	// connection (StasisStart, discordMediaUp).
	r.mediaWait = e.after(discordMediaTimeout, func() {
		r.mediaWait = nil
		if !r.closed && !r.open {
			e.discordFailed(r, "discord.unavailable", errors.New("the audio channel did not enter the application in time"))
		}
	})
}

// people counts who is in the channel in Discord.
func (r *discordRoom) people() int {
	if r.link == nil {
		return 0
	}
	return r.link.Humans()
}

// discordPeople runs when somebody in Discord joined or left the room's
// channel.
func (e *Engine) discordPeople(r *discordRoom, link DiscordLink) {
	if r.closed || r.link != link {
		return
	}
	there := r.people() > 0
	for _, a := range slices.Clone(r.members) {
		if a.call.ended || a.step != "joined" {
			continue
		}
		if there {
			a.met = true
			a.answered(a.call)
			a.tell(a.call, DiscordTalking)
		} else {
			a.tell(a.call, DiscordWaiting)
		}
		a.waitAlone(a.call)
		if !a.call.ended && a.call.dirty {
			a.call.save()
		}
	}
}

// discordRejoining runs when the room's bot starts joining the channel
// again to repair its connection (on) and when it is back: callers who
// have heard nothing for discordRejoinNotice are told why.
func (e *Engine) discordRejoining(r *discordRoom, link DiscordLink, on bool) {
	if r.closed || r.link != link {
		return
	}
	if r.rejoin != nil {
		e.cancel(r.rejoin)
		r.rejoin = nil
	}
	if !on {
		// The channel is back: a caller still hearing why it was gone
		// hears the channel again at once.
		for _, a := range r.members {
			a.stopNotice()
		}
		return
	}
	r.rejoin = e.after(discordRejoinNotice, func() {
		r.rejoin = nil
		if r.closed || r.link != link {
			return
		}
		for _, a := range r.members {
			if a.step != "joined" || a.call.ended {
				continue
			}
			c := a.call
			if a.playback != "" {
				id := a.playback
				a.playback, a.then = "", nil
				_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
			}
			a.say(c, func() {}, Say{Key: "discord.reconnecting"})
			a.notice = a.playback
		}
	})
}

// stopNotice stops the playback that tells the caller the connection is
// being restored, if it still plays.
func (a *discordApp) stopNotice() {
	id := a.notice
	a.notice = ""
	if id == "" || a.playback != id || a.call == nil || a.call.ended {
		return
	}
	a.playback, a.then = "", nil
	_ = a.call.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
}

// discordMediaUp runs when the room's media channel entered the
// application: it joins the bridge and the waiting callers join the room.
func (e *Engine) discordMediaUp(r *discordRoom) {
	if r.closed || r.open {
		return
	}
	ctx, cancel := e.command()
	err := e.port.AddToBridge(ctx, r.bridge, r.media, asterisk.BridgeOptions{})
	cancel()
	if errors.Is(err, asterisk.ErrNotInApplication) {
		// Only after a reconnect (discordReconcile): the channel has not
		// entered the application yet, its StasisStart is still to come.
		return
	}
	if err != nil {
		e.discordFailed(r, "discord.unavailable", fmt.Errorf("connecting the audio: %w", err))
		return
	}
	if r.mediaWait != nil {
		e.cancel(r.mediaWait)
		r.mediaWait = nil
	}
	r.open = true
	for _, a := range slices.Clone(r.waiting) {
		if (a.greeting || a.step == "ringing") && !a.call.ended {
			continue // enters once the welcome has played (greeted), or somebody accepts
		}
		// The others stay on the list: one who cannot join does not close
		// the room under them
		r.waiting = slices.DeleteFunc(r.waiting, func(x *discordApp) bool { return x == a })
		if !a.call.ended && a.step == "waiting" {
			a.join(a.call, r)
			if !a.call.ended && a.call.dirty {
				a.call.save()
			}
		}
	}
	if len(r.members) == 0 && len(r.waiting) == 0 {
		e.closeDiscordRoom(r)
	}
	e.discordChanged(r)
}

// discordFailed closes a room the bot could not join. The waiting callers
// go on where their flow or the channel says, or hear why and their calls
// end. The room closes first, so a caller who goes on to the same channel
// gets a room of its own.
func (e *Engine) discordFailed(r *discordRoom, prompt string, err error) {
	e.log.Warn("a Discord channel could not be connected",
		"channel", r.ch.Number, "reason", discordReason(prompt), "callers", len(r.waiting), "err", err)
	waiting := r.waiting
	r.waiting = nil
	e.closeDiscordRoom(r)
	e.discordChanged(r)
	for _, a := range waiting {
		a.room = nil
		// A call that rings goes on ringing: the bot was there for the sound
		if !a.call.ended && a.step == "waiting" {
			a.refuse(a.call, prompt)
			if !a.call.ended && a.call.dirty {
				a.call.save()
			}
		}
	}
}

// discordLost ends the calls of a room whose bot left on Discord's side.
func (e *Engine) discordLost(r *discordRoom, prompt string) {
	if prompt == "" {
		prompt = "discord.removed"
	}
	if !r.open {
		// Nobody is in the room yet: the callers waiting for it are
		// refused, as when the bot could not join.
		e.discordFailed(r, prompt, errors.New("the bot left before the room was open"))
		return
	}
	e.log.Warn("a Discord channel's connection ended with callers in it", "channel", r.ch.Number, "reason", discordReason(prompt),
		"callers", len(r.members)+len(r.waiting))
	callers := append(append([]*discordApp(nil), r.members...), r.waiting...)
	var on []*discordApp
	for _, a := range callers {
		if a.call.ended || a.step == "ringing" || a.step == "closing" {
			continue // rings on without the sound, or hears already why it ends
		}
		if a.next(a.call, DiscordUnavailable, prompt) != nil {
			// Out of the bridge before it goes, and on once the room is
			// closed, so the same channel gives a room of its own
			if err := a.call.LeaveBridge(a.call.caller); err != nil {
				a.call.Logger().Warn("could not take a caller out of a Discord channel's bridge", "err", err)
			}
			on = append(on, a)
			continue
		}
		a.result = string(DiscordUnavailable)
		a.closing(a.call, prompt)
	}
	for _, a := range callers {
		a.room = nil
	}
	r.members, r.waiting = nil, nil
	e.closeDiscordRoom(r)
	e.discordChanged(r)
	for _, a := range on {
		if a.call.ended {
			continue
		}
		if !a.goesOn(a.call, DiscordUnavailable, prompt) {
			a.result = string(DiscordUnavailable)
			a.closing(a.call, prompt)
		}
		if !a.call.ended && a.call.dirty {
			a.call.save()
		}
	}
}

// closeDiscordRoom lets the bot leave and removes the room's media.
func (e *Engine) closeDiscordRoom(r *discordRoom) {
	if r.closed {
		return
	}
	r.closed = true
	r.abandoned.Store(true)
	st := e.discords()
	if st.rooms[r.ch.ID] == r {
		delete(st.rooms, r.ch.ID)
	}
	if r.mediaWait != nil {
		e.cancel(r.mediaWait)
		r.mediaWait = nil
	}
	if r.rejoin != nil {
		e.cancel(r.rejoin)
		r.rejoin = nil
	}
	if r.ringing != nil {
		e.cancel(r.ringing)
		r.ringing = nil
	}
	if link := r.link; link != nil {
		e.discordLeave(r, link)
	}
	ctx, cancel := e.command()
	defer cancel()
	if r.media != "" {
		err := e.port.Hangup(ctx, r.media, asterisk.CauseNormal)
		switch {
		case errors.Is(err, asterisk.ErrNotFound):
			// Asterisk has no such channel (yet): a StasisStart that still
			// comes hangs it up (discordEvent); after the time the audio
			// had to connect, the id is forgotten.
			media := r.media
			e.after(discordMediaTimeout, func() {
				if st.chans[media] == r {
					delete(st.chans, media)
				}
			})
		case err != nil:
			e.log.Warn("could not hang up a Discord channel's media", "channel", r.media, "err", err)
		}
	}
	if err := e.port.DestroyBridge(ctx, r.bridge); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		e.log.Warn("could not destroy a Discord channel's bridge; the orphan check removes it", "bridge", r.bridge, "err", err)
	}
	delete(st.bridges, r.bridge)
}

// discordEvent handles an event of a room's media channel. It reports
// false for other channels.
func (e *Engine) discordEvent(id asterisk.ChannelID, ev asterisk.Event) bool {
	if e.dc == nil {
		return false
	}
	r, ok := e.dc.chans[id]
	if !ok {
		return false
	}
	switch ev.(type) {
	case asterisk.StasisStart:
		if r.closed {
			// The room closed before Asterisk connected its audio.
			ctx, cancel := e.command()
			err := e.port.Hangup(ctx, id, asterisk.CauseNormal)
			cancel()
			if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
				e.log.Warn("could not hang up a Discord channel's media", "channel", id, "err", err)
			}
			return true
		}
		if r.media == id {
			e.discordMediaUp(r)
		}
	case asterisk.ChannelDestroyed:
		delete(e.dc.chans, id)
		switch {
		case r.closed:
		case !r.open:
			// Asterisk could not connect the room's audio to the bot.
			e.discordFailed(r, "discord.unavailable", errors.New("the audio channel ended before it was connected"))
		default:
			// Asterisk dropped the room's audio: the callers cannot
			// talk to the channel any more.
			e.discordLost(r, "discord.lost")
		}
	}
	return true
}

// discordReconcile runs after the connection to Asterisk came back: a
// room whose media channel entered the application while the connection
// was down (its StasisStart is lost) opens now, one whose channel is gone
// is refused.
func (e *Engine) discordReconcile() {
	if e.dc == nil {
		return
	}
	for _, r := range e.dc.rooms {
		if r.closed || r.open || r.media == "" || r.mediaWait == nil {
			continue
		}
		ctx, cancel := e.command()
		_, err := e.port.Channel(ctx, r.media)
		cancel()
		switch {
		case errors.Is(err, asterisk.ErrNotFound):
			delete(e.dc.chans, r.media)
			r.media = ""
			e.discordFailed(r, "discord.unavailable", errors.New("the audio channel ended while the connection to Asterisk was down"))
		case err != nil:
			e.log.Warn("could not check a Discord channel's media after the reconnect", "channel", r.media, "err", err)
		default:
			e.discordMediaUp(r)
		}
	}
}

// discordMediaPrefix starts the id of every room's media channel.
const discordMediaPrefix = "discord-media-"

// discordStray hangs up a room's media channel that enters the application
// after the engine forgot it (Asterisk made it long after the request
// failed), instead of letting it become a call. It reports whether the
// channel was one.
func (e *Engine) discordStray(id asterisk.ChannelID) bool {
	if !strings.HasPrefix(string(id), discordMediaPrefix) {
		return false
	}
	ctx, cancel := e.command()
	defer cancel()
	if err := e.port.Hangup(ctx, id, asterisk.CauseNormal); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		e.log.Warn("could not hang up a Discord channel's media that came late", "channel", id, "err", err)
	}
	return true
}

// discordReason is the word for a prompt that ends a call into a
// channel, for the call log and the server's log: "discord.busy" is
// "busy".
func discordReason(prompt string) string {
	return strings.TrimPrefix(prompt, "discord.")
}

// setMute sets who mutes the caller, and with it whether Asterisk does.
func (a *discordApp) setMute(self, held bool) bool {
	if (self || held) != a.muted && !a.call.e.discordMute(a, self || held) {
		return false
	}
	a.selfMuted, a.held = self, held
	return true
}

// sayMuted tells the caller and everybody else what a mute changed.
func (a *discordApp) sayMuted(c *Call) {
	key := "tone.unmute"
	if a.muted {
		key = "tone.mute"
	}
	a.say(c, func() {}, Say{Key: key})
	a.tell(c, a.told.State)
	if a.room != nil {
		c.e.discordChanged(a.room)
	}
}

func (e *Engine) discordMute(a *discordApp, mute bool) bool {
	c := a.call
	id := c.caller.Channel
	err := c.Do("mute", func(ctx context.Context, p asterisk.Port) error {
		if mute {
			return p.Mute(ctx, id, asterisk.DirectionIn)
		}
		return p.Unmute(ctx, id, asterisk.DirectionIn)
	})
	if err != nil {
		return false
	}
	a.muted = mute
	return true
}

func (e *Engine) discordChanged(r *discordRoom) {
	if r.link != nil && !r.closed {
		names := make([]string, 0, len(r.members))
		for _, m := range r.members {
			names = append(names, m.person)
		}
		r.link.Callers(names)
	}
	if d := e.cfg.Discord; d != nil && d.OnChange != nil {
		d.OnChange(r.state())
	}
}

func (r *discordRoom) state() DiscordState {
	s := DiscordState{ChannelID: r.ch.ID, DepartmentID: r.ch.DepartmentID, Connected: r.open && !r.closed, StartedAt: r.startedAt, Waiting: len(r.waiting)}
	for _, m := range r.members {
		s.Members = append(s.Members, DiscordMember{CallID: m.call.ID, Party: m.call.partyOf(m.call.caller), Muted: m.muted, JoinedAt: m.joinedAt})
	}
	return s
}

// discordRinging lists the calls that ring in a channel, "" in any.
func (e *Engine) discordRinging(channelID string) []*discordApp {
	var out []*discordApp
	for _, c := range e.calls {
		if a, ok := c.app.(*discordApp); ok && !c.ended && a.step == "ringing" && (channelID == "" || a.ch.ID == channelID) {
			out = append(out, a)
		}
	}
	return out
}

// DiscordChannels returns every channel with callers.
func (e *Engine) DiscordChannels(ctx context.Context) ([]DiscordState, error) {
	return inLoop(ctx, e, func() ([]DiscordState, error) {
		if e.dc == nil {
			return nil, nil
		}
		var out []DiscordState
		for _, r := range e.dc.rooms {
			out = append(out, r.state())
		}
		// A call that rings without a sound has no room
		for _, a := range e.discordRinging("") {
			if a.room != nil {
				continue
			}
			i := slices.IndexFunc(out, func(s DiscordState) bool { return s.ChannelID == a.ch.ID })
			if i < 0 {
				i = len(out)
				out = append(out, DiscordState{ChannelID: a.ch.ID, DepartmentID: a.ch.DepartmentID, StartedAt: a.startedAt})
			}
			out[i].Waiting++
		}
		slices.SortFunc(out, func(a, b DiscordState) int { return a.StartedAt.Compare(b.StartedAt) })
		return out, nil
	})
}

// play plays a sound to the people in the room's channel, "" none.
func (r *discordRoom) play(sound string) {
	if s, ok := r.link.(DiscordSounder); ok && sound != "" && !r.closed {
		s.Play(sound)
	}
}

// discordRingEvery is how often the sound of a ringing call plays.
const discordRingEvery = 6 * time.Second

// discordRings plays the sound of the calls that ring in a room, again and
// again while one does.
func (e *Engine) discordRings(r *discordRoom) {
	if r.closed || r.link == nil || r.ringing != nil {
		return
	}
	i := slices.IndexFunc(r.waiting, func(a *discordApp) bool { return a.step == "ringing" && a.ch.Sounds.Ring != "" })
	if i < 0 {
		return
	}
	r.play(r.waiting[i].ch.Sounds.Ring)
	r.ringing = e.after(discordRingEvery, func() {
		r.ringing = nil
		e.discordRings(r)
	})
}

// discordCaller is a call's application in a channel, nil when that visit is
// over.
func (e *Engine) discordCaller(callID string, visit int64) *discordApp {
	c := e.calls[callID]
	if c == nil || c.ended {
		return nil
	}
	a, ok := c.app.(*discordApp)
	if !ok || a.visit != visit {
		return nil
	}
	return a
}

// DiscordPress does what a button under a call's message says, once: a second
// press, or one for a call that has moved on, answers ErrDiscordTooLate, and
// nothing happens once ctx has ended. Who may press is the caller's to check;
// by is their Discord user id.
func (e *Engine) DiscordPress(ctx context.Context, callID string, visit int64, action DiscordAction, by string) error {
	return e.inLoop(ctx, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		a := e.discordCaller(callID, visit)
		if a == nil {
			return ErrDiscordTooLate
		}
		c := a.call
		defer func() {
			if !c.ended && c.dirty {
				c.save()
			}
		}()
		in := a.step == "joined" || a.step == "waiting"
		switch {
		case action == DiscordAccept && a.step == "ringing":
			c.Cancel("ring")
			a.acceptedBy = by
			a.connect(c)
		case action == DiscordDecline && a.step == "ringing":
			a.endedBy = by
			if !a.goesOn(c, DiscordDeclined, "discord.declined") {
				a.unanswered(c, DiscordDeclined)
			}
		case (action == DiscordMute || action == DiscordUnmute) && a.step == "joined":
			hold := action == DiscordMute
			if a.held == hold || !a.setMute(a.selfMuted, hold) {
				return ErrDiscordTooLate
			}
			a.sayMuted(c)
		case action == DiscordHangUp && in:
			a.endedBy = by
			// Without a flow the call ends: the fallback is for one nobody took
			if a.flow != nil && a.goesOn(c, DiscordEnded, "discord.hung_up") {
				return nil
			}
			a.result = string(DiscordEnded)
			a.tellOver(c, "hung_up")
			if c.segment >= 0 {
				c.closeSegment("hung_up")
			}
			outcome := OutcomeAnswered
			if c.rec.AnsweredAt.IsZero() {
				outcome = OutcomeDiscordRefused
			}
			c.End(outcome, EndedByCallee, asterisk.CauseNormal)
		case action == DiscordSendOn && in && a.next(c, DiscordSentOn, "discord.sent_on") != nil:
			a.endedBy = by
			if !a.goesOn(c, DiscordSentOn, "discord.sent_on") {
				a.result = string(DiscordSentOn)
				a.closing(c, "discord.unavailable")
			}
		default:
			return ErrDiscordTooLate
		}
		return nil
	})
}

// DiscordWritten says that the message about a call is there: the time a call
// rings starts now.
func (e *Engine) DiscordWritten(ctx context.Context, callID string, visit int64) error {
	return e.inLoop(ctx, func() error {
		if a := e.discordCaller(callID, visit); a != nil && a.step == "ringing" && !a.offered {
			a.offered = true
			a.call.After("ring", a.ch.Ring)
		}
		return nil
	})
}

// DiscordUnwritten says that the message about a call did not go out, or that
// nobody can answer it there any more: a call that rings goes on at once, every
// other one goes on without a message.
func (e *Engine) DiscordUnwritten(ctx context.Context, callID string, visit int64) error {
	return e.inLoop(ctx, func() error {
		if a := e.discordCaller(callID, visit); a != nil && a.step == "ringing" {
			a.refuse(a.call, "discord.no_message")
			if !a.call.ended && a.call.dirty {
				a.call.save()
			}
		}
		return nil
	})
}

// DiscordEnd ends every call in a channel: each caller hears that an
// admin ended it.
func (e *Engine) DiscordEnd(ctx context.Context, channelID string) error {
	return e.inLoop(ctx, func() error {
		if e.cfg.Discord == nil {
			return ErrDiscordOff
		}
		callers := e.discordRinging(channelID)
		if r := e.discords().rooms[channelID]; r != nil {
			callers = append(append(callers, r.members...), r.waiting...)
		}
		if len(callers) == 0 {
			return ErrDiscordNotFound
		}
		for _, a := range callers {
			if a.step == "closing" {
				continue // on both lists, or ending already
			}
			if !a.call.ended {
				a.result = "closed"
				a.closing(a.call, "discord.ended")
			}
		}
		return nil
	})
}
