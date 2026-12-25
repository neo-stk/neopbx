// Package fake is an Asterisk in memory. It implements asterisk.Port with
// a clock the test controls, and scripted phones that ring, answer, are
// busy, cannot be reached, hang up and send DTMF.
//
// The fake keeps the rules Asterisk keeps: a channel is in at most one
// bridge, a destroyed channel gives asterisk.ErrNotFound, a channel that
// left the application gives asterisk.ErrNotInApplication, and events
// come in the order Asterisk sends them (for a hangup: ChannelHangupRequest,
// ChannelLeftBridge, StasisEnd, ChannelDestroyed).
//
// Events reach the application the way Asterisk's subscriptions deliver
// them. A channel that entered from the dialplan is watched only while it
// is in the application: after its StasisEnd nothing more about it
// arrives, ChannelDestroyed included, unless it is a PJSIP channel and the
// application is subscribed to endpoint:PJSIP (as the ARI client does
// after each connect; Options.NoEndpointSubscription turns that off).
// Channels made through the port (Originate) have a second subscription
// and are watched until they are destroyed. Local channels, which a
// phone's transfer puts into the application (Phone.Transfer,
// Phone.AttendedTransfer), send nothing after their StasisEnd.
//
// It records every operation the engine called (Actions), so a test can
// assert on what the engine did, and it can drop the connection
// (Disconnect, Reconnect) to test what the engine does when Asterisk is
// gone for a while.
package fake

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// EventBuffer is the size of the event channel. The fake panics when it is
// full, because that means nobody reads the events.
const EventBuffer = 4096

// Fake is an Asterisk in memory. Make one with New.
type Fake struct {
	mu sync.Mutex
	// failReads counts reads of a channel that fail (FailChannelReads).
	failReads map[asterisk.ChannelID]int
	// failVars counts reads of a channel's variables that fail (FailVariableReads).
	failVars map[asterisk.ChannelID]int
	// nextFailVars and nextFailWrites are for the next call that comes in
	// (FailNextCallsVariables): it has them before anyone hears of it.
	nextFailVars, nextFailWrites int
	// failWrites counts writes of a channel's variables that fail
	// (FailVariableWrites).
	failWrites map[asterisk.ChannelID]int
	clock      clock.Clock
	faxScript  *FaxScript // plays every fax that enters a fax helper (PlayFaxes)
	events     chan asterisk.Event
	connected  bool
	// observe sees every event before the engine does (SetObserver).
	observe func(asterisk.Event)

	seq        int
	channels   map[asterisk.ChannelID]*channel
	bridges    map[asterisk.BridgeID]*bridge
	playbacks  map[asterisk.PlaybackID]*playback
	recordings map[string]*recording
	globals    map[string]string
	// stored are the files of finished recordings (StoredRecording).
	stored    map[string][]byte
	phones    map[string]*Phone
	devices   map[string]asterisk.DeviceState
	mailboxes map[string]asterisk.MailboxState
	presence  map[string]asterisk.Presence
	actions   []string
	reloads   []string
	stalls    map[string]int
	lost      map[string]int
	// externalLate makes the next external media channel appear late
	// (MakeExternalLate).
	externalLate time.Duration
	// quiet holds channels whose events no longer reach the
	// application.
	quiet map[asterisk.ChannelID]bool
	// held are the events about a channel HoldEvents keeps back, in
	// order, until ReleaseEvents.
	held map[asterisk.ChannelID][]asterisk.Event

	noEndpointSub bool

	// MediaLength is how long each media URI of a playback plays.
	mediaLength time.Duration
	lengthOf    func(uri string) time.Duration
	holdLeave   time.Duration
	// snoopEnterDelay delays a new snoop channel entering Stasis.
	snoopEnterDelay time.Duration
	// silentRecordings writes recordings as silence.
	silentRecordings bool
	// endsLost and startsLate: LoseRecordingEnds, DelayRecordingStarts.
	endsLost, startsLate bool
	// recordsLate and lateRecords: LateRecordings, BeginLate.
	recordsLate int
	// lateQueued: QueueRecordings, startsLost: LoseRecordingStarts.
	lateQueued, startsLost bool
	lateRecords            []asterisk.RecordRequest
	// phoneStartDelay holds back the StasisStart of a phone's new call
	// while its channel is already in the application, as Asterisk shows
	// a channel a moment before the engine hears of it (SetPhoneStartDelay).
	phoneStartDelay time.Duration
	// appLists counts Application requests (ApplicationLists).
	appLists int
	// externalEnterDelay delays a new external media channel entering
	// Stasis.
	externalEnterDelay time.Duration
}

// Options configure a Fake.
type Options struct {
	// MediaLength is how long each media URI of a playback plays. The
	// default is two seconds.
	MediaLength time.Duration
	// MediaLengthOf, when set, says how long a media URI plays; zero takes
	// MediaLength.
	MediaLengthOf func(uri string) time.Duration
	// NoEndpointSubscription plays an application that is not subscribed
	// to endpoint:PJSIP: a phone's channel that entered from the dialplan
	// sends nothing after its StasisEnd, ChannelDestroyed included.
	NoEndpointSubscription bool
	// SnoopEnterDelay delays a new snoop channel entering the Stasis
	// application after Snoop returns, as Asterisk 24 answers the HTTP
	// request before the snoop channel's StasisStart arrives. Operations
	// on the channel in between fail with asterisk.ErrNotInApplication.
	SnoopEnterDelay time.Duration
	// SilentRecordings writes every recording as silence, as of a caller
	// who says nothing.
	SilentRecordings bool
	// ExternalEnterDelay delays a new external media channel entering the
	// Stasis application after ExternalMedia returns, as Asterisk 24
	// answers the HTTP request once the channel dials and sends its
	// StasisStart only after the outside program took the connection.
	// Operations on the channel in between fail with
	// asterisk.ErrNotInApplication.
	ExternalEnterDelay time.Duration
	// HoldLeaveDelay delays the channels of a holding bridge leaving it
	// after DestroyBridge returns, as Asterisk answers the request before
	// each channel has left. A playback asked for on such a channel in
	// between is answered and never starts, as the phone farm saw (#1643).
	HoldLeaveDelay time.Duration
}

// New returns a connected fake that uses clk for every delay.
func New(clk clock.Clock, opts Options) *Fake {
	if opts.MediaLength <= 0 {
		opts.MediaLength = 2 * time.Second
	}
	return &Fake{
		clock:       clk,
		events:      make(chan asterisk.Event, EventBuffer),
		connected:   true,
		channels:    map[asterisk.ChannelID]*channel{},
		bridges:     map[asterisk.BridgeID]*bridge{},
		playbacks:   map[asterisk.PlaybackID]*playback{},
		recordings:  map[string]*recording{},
		stored:      map[string][]byte{},
		phones:      map[string]*Phone{},
		devices:     map[string]asterisk.DeviceState{},
		mailboxes:   map[string]asterisk.MailboxState{},
		presence:    map[string]asterisk.Presence{},
		quiet:       map[asterisk.ChannelID]bool{},
		mediaLength: opts.MediaLength,
		lengthOf:    opts.MediaLengthOf,
		holdLeave:   opts.HoldLeaveDelay,

		noEndpointSub:      opts.NoEndpointSubscription,
		snoopEnterDelay:    opts.SnoopEnterDelay,
		externalEnterDelay: opts.ExternalEnterDelay,

		silentRecordings: opts.SilentRecordings,
	}
}

var _ asterisk.Port = (*Fake)(nil)

type channel struct {
	// sipCause is the SIP status the call ends with (IsGone).
	sipCause int
	asterisk.Channel
	inApp  bool
	bridge asterisk.BridgeID
	// leavingHold is set while the channel leaves a destroyed holding
	// bridge (Options.HoldLeaveDelay)
	leavingHold bool
	phone       *Phone
	outgoing    bool
	dialing     bool // dial started and not finished
	caller      asterisk.ChannelID
	timers      []clock.Timer
	vars        map[string]string
	held        bool
	phoneHeld   bool // the phone put the call on hold
	musicCut    bool // a stop of the ringing ended the music of the other side's hold
	muted       asterisk.Direction
	// bridgeMute: added to its bridge with BridgeOptions.Mute
	bridgeMute bool
	// bridgeDeaf: added with BridgeOptions.AbsorbDTMF, its digits reach
	// nobody else in the bridge
	bridgeDeaf bool
	moh        string
	ringing    bool // the far end hears ringing from us (Ring)
	snoopOf    asterisk.ChannelID
	// external is the host of an external media channel, format its
	// format.
	external  string
	format    string
	spy       asterisk.Direction
	whisper   asterisk.Direction
	dialplan  asterisk.DialplanTarget
	fax       *faxPlay // the fax the channel plays (FaxScript), nil for none
	destroyed bool
	// hangupSent: the hang-up request went out already (a redirect's
	// request before its Dial event)
	hangupSent bool
	// subs counts the application's subscriptions to the channel: one
	// while it is in the application, one more for channels made through
	// the port.
	subs int
	// localPeer is the other half of a Local channel pair.
	localPeer *channel
	// number is the outside number of a channel through a trunk, and
	// behaviour how its far end answers.
	number    string
	behaviour *Behaviour
}

type bridge struct {
	asterisk.Bridge
	moh   string
	proxy bool
}

type playback struct {
	asterisk.Playback
	channel asterisk.ChannelID
	bridge  asterisk.BridgeID
	timer   clock.Timer
}

type recording struct {
	asterisk.Recording
	channel asterisk.ChannelID
	bridge  asterisk.BridgeID
	started time.Time
	timer   clock.Timer
	// mutedAt is set while the recording is muted; muted lists the spans
	// that were.
	mutedAt time.Time
	// askedMute: the last of MuteRecording and UnmuteRecording was a mute.
	askedMute bool
	muted     [][2]time.Time
	// late: nobody heard yet that it began (DelayRecordingStarts).
	late bool
}

// Events returns the event stream.
func (f *Fake) Events() <-chan asterisk.Event { return f.events }

// Pending returns the number of events nobody has read yet.
func (f *Fake) Pending() int { return len(f.events) }

// emitLocked sends an event, or drops it while the connection is down
// and when the application no longer watches the channel it is about.
// Bridge events come through the bridge's subscription and always arrive.
// SetObserver hands every event to fn as it is sent, as the server's
// pbx.Options.Observe sees each event before the engine. fn must not call
// the fake.
func (f *Fake) SetObserver(fn func(asterisk.Event)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.observe = fn
}

func (f *Fake) emitLocked(ev asterisk.Event) {
	if !f.connected {
		return
	}
	if ch, ok := asterisk.ChannelOf(ev); ok && f.quiet[ch.ID] {
		switch ev.(type) {
		case asterisk.ChannelEnteredBridge, asterisk.ChannelLeftBridge:
		default:
			return
		}
	}
	if ch, ok := asterisk.ChannelOf(ev); ok {
		if q, held := f.held[ch.ID]; held {
			f.held[ch.ID] = append(q, ev)
			return
		}
	}
	f.sendLocked(ev)
}

func (f *Fake) sendLocked(ev asterisk.Event) {
	if f.observe != nil {
		f.observe(ev)
	}
	select {
	case f.events <- ev:
	default:
		panic("fake: event buffer full, nobody reads Events")
	}
}

// HoldEvents keeps the events about a channel back until ReleaseEvents:
// Asterisk has changed the channel, and the engine has not yet read the
// event that says so.
func (f *Fake) HoldEvents(id asterisk.ChannelID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.held == nil {
		f.held = map[asterisk.ChannelID][]asterisk.Event{}
	}
	if _, ok := f.held[id]; !ok {
		f.held[id] = []asterisk.Event{}
	}
}

// ReleaseEvents sends the events HoldEvents kept back, in order, and
// stops holding the channel's.
func (f *Fake) ReleaseEvents(id asterisk.ChannelID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.held[id]
	delete(f.held, id)
	if !f.connected {
		return
	}
	for _, ev := range q {
		f.sendLocked(ev)
	}
}

func (f *Fake) at() asterisk.At { return asterisk.At{At: f.clock.Now()} }

// recordLocked adds an operation to the action log.
func (f *Fake) recordLocked(format string, args ...any) {
	f.actions = append(f.actions, fmt.Sprintf(format, args...))
}

// Actions returns every operation the port's user called, in order, as
// lines such as "answer 1765.1" or "hangup c-2 answered_elsewhere".
func (f *Fake) Actions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.actions...)
}

// Did reports whether an action that starts with prefix was recorded.
func (f *Fake) Did(prefix string) bool {
	for _, a := range f.Actions() {
		if strings.HasPrefix(a, prefix) {
			return true
		}
	}
	return false
}

// Count returns how many recorded actions start with prefix.
func (f *Fake) Count(prefix string) int {
	n := 0
	for _, a := range f.Actions() {
		if strings.HasPrefix(a, prefix) {
			n++
		}
	}
	return n
}

// Disconnect drops the connection: the stream gets ConnectionLost, events
// until Reconnect are lost, and operations return asterisk.ErrUnavailable.
// Phones and channels go on as before.
func (f *Fake) Disconnect() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.connected {
		return
	}
	f.emitLocked(asterisk.ConnectionLost{At: f.at(), Err: fmt.Errorf("fake: connection dropped")})
	f.connected = false
}

// Replace plays what the ARI client does when another client registers
// the application: the stream gets ApplicationReplaced, then
// ConnectionLost, and the fake is disconnected until Reconnect.
func (f *Fake) Replace() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.connected {
		return
	}
	f.emitLocked(asterisk.ApplicationReplaced{At: f.at()})
	f.emitLocked(asterisk.ConnectionLost{At: f.at(), Err: fmt.Errorf("fake: another client took over the application")})
	f.connected = false
}

// Reconnect restores the connection; the stream gets ConnectionRestored.
func (f *Fake) Reconnect() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.connected {
		return
	}
	f.connected = true
	f.emitLocked(asterisk.ConnectionRestored{At: f.at()})
}

// RequestHangup hangs a channel up from outside the application, as
// "channel request hangup" on Asterisk's console or Asterisk's own dial
// limit does: a soft ChannelHangupRequest with cause 32, StasisEnd, and
// ChannelDestroyed with cause. It reports false when there is no such
// channel.
func (f *Fake) RequestHangup(id asterisk.ChannelID, cause asterisk.Cause) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.channels[id]
	if !ok {
		return false
	}
	f.recordLocked("request-hangup %s %s", id, cause)
	f.hangupLocked(c, cause, true)
	return true
}

// Leftovers lists the channels, bridges, playbacks and recordings that
// still exist, one line each. A finished call leaves none.
func (f *Fake) Leftovers() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for id, c := range f.channels {
		out = append(out, fmt.Sprintf("channel %s %s %s", id, c.Name, c.State))
	}
	for id, b := range f.bridges {
		out = append(out, fmt.Sprintf("bridge %s with %v", id, b.Channels))
	}
	for id := range f.playbacks {
		out = append(out, fmt.Sprintf("playback %s", id))
	}
	for name := range f.recordings {
		out = append(out, fmt.Sprintf("recording %s", name))
	}
	sort.Strings(out)
	return out
}

// ChannelState returns a channel's state and whether it exists.
func (f *Fake) ChannelState(id asterisk.ChannelID) (asterisk.ChannelState, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.channels[id]
	if !ok {
		return "", false
	}
	return c.State, true
}

// BridgeOf returns the bridge a channel is in, or "".
func (f *Fake) BridgeOf(id asterisk.ChannelID) asterisk.BridgeID {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.channels[id]; ok {
		return c.bridge
	}
	return ""
}

// DeviceState returns a device state set through the port.
func (f *Fake) DeviceState(name string) asterisk.DeviceState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.devices[name]
}

// Presence returns a custom presence set through the port.
func (f *Fake) Presence(name string) (asterisk.Presence, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.presence[name]
	return p, ok
}

// Mailbox returns a mailbox state set through the port.
func (f *Fake) Mailbox(name string) (asterisk.MailboxState, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.mailboxes[name]
	return m, ok
}

// Reloads returns the modules reloaded through the port, in order.
func (f *Fake) Reloads() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.reloads...)
}

// Stall makes the next n operations named op hang the way a request to an
// Asterisk that does not answer hangs: each waits until its context ends
// and then returns asterisk.ErrUnavailable, and changes nothing. op is the
// name in the operation's errors, such as "originate", "hang up channel"
// or "add channel to bridge". An operation whose context has no deadline
// waits for good, which is the fault a test with Stall shows. The action
// log gets "stalled <op>" for each.
func (f *Fake) Stall(op string, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stalls == nil {
		f.stalls = map[string]int{}
	}
	f.stalls[op] += n
}

// LoseAnswers makes the next n operations named op do their work and then
// lose the answer, the way a request whose answer does not come back in
// time does: Asterisk made the change, and the caller waits until its
// context ends and gets asterisk.ErrUnavailable. ExternalMedia, CreateBridge, AddToBridge and
// Answer honour it, and Originate, whose channel is hung up at once.
// The action log gets "lost the answer to <op>" for each.
func (f *Fake) LoseAnswers(op string, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lost == nil {
		f.lost = map[string]int{}
	}
	f.lost[op] += n
}

// loseAnswerLocked waits out the context of an operation whose answer
// LoseAnswers takes, and returns its error; nil for the others.
func (f *Fake) loseAnswerLocked(ctx context.Context, op string) error {
	if f.lost[op] <= 0 {
		return nil
	}
	f.lost[op]--
	f.recordLocked("lost the answer to %s", op)
	f.mu.Unlock()
	<-ctx.Done()
	f.mu.Lock()
	return &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
}

// checkLocked returns the error every operation gives while disconnected,
// and stalls the operation when Stall asked for it.
func (f *Fake) checkLocked(ctx context.Context, op string) error {
	if f.stalls[op] > 0 {
		f.stalls[op]--
		f.recordLocked("stalled %s", op)
		f.mu.Unlock()
		<-ctx.Done()
		f.mu.Lock()
		return &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
	}
	if err := ctx.Err(); err != nil {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Err: err}
	}
	if !f.connected {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Message: "not connected"}
	}
	return nil
}

// controlLocked finds a channel the application controls.
func (f *Fake) controlLocked(ctx context.Context, op string, id asterisk.ChannelID) (*channel, error) {
	if err := f.checkLocked(ctx, op); err != nil {
		return nil, err
	}
	c, ok := f.channels[id]
	if !ok {
		return nil, &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Channel not found"}
	}
	if !c.inApp {
		return nil, &asterisk.Error{Op: op, Kind: asterisk.ErrNotInApplication, Status: 409, Message: "Channel not in Stasis application"}
	}
	return c, nil
}

func (f *Fake) newIDLocked() asterisk.ChannelID {
	f.seq++
	return asterisk.ChannelID(fmt.Sprintf("%d.%d", f.clock.Now().Unix(), f.seq))
}

func (f *Fake) channelNameLocked(endpoint string) string {
	f.seq++
	return fmt.Sprintf("%s-%08x", endpoint, f.seq)
}

// afterLocked runs fn under the lock after d, tied to the channel so it
// is dropped when the channel goes. A zero d runs fn at once.
func (f *Fake) afterLocked(c *channel, d time.Duration, fn func()) {
	if d <= 0 {
		fn()
		return
	}
	t := f.clock.AfterFunc(d, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if c.destroyed {
			return
		}
		fn()
	})
	c.timers = append(c.timers, t)
}

func (f *Fake) snapshotLocked(id asterisk.ChannelID) *asterisk.Channel {
	if c, ok := f.channels[id]; ok {
		ch := c.Channel
		return &ch
	}
	return nil
}

func (f *Fake) setStateLocked(c *channel, s asterisk.ChannelState) {
	if c.State == s {
		return
	}
	c.State = s
	f.emitLocked(asterisk.ChannelStateChange{At: f.at(), Channel: c.Channel})
}

// hangupLocked ends a channel with the events Asterisk 24 sends, in its
// order (checked against a real Asterisk, see asterisk/ari/testdata).
// soft is set for hangups through the port and for dials that time out.
func (f *Fake) hangupLocked(c *channel, cause asterisk.Cause, soft bool) {
	if c.destroyed {
		return
	}
	// Asterisk 24 sends no Dial event when a dial fails or is cancelled:
	// the cause of ChannelHangupRequest and ChannelDestroyed tells why.
	c.dialing = false
	// A hangup through ARI is soft and carries cause 32 in the request;
	// only ChannelDestroyed has the cause that was asked for.
	reqCause := cause
	if soft {
		reqCause = 32
	}
	if !c.hangupSent {
		f.emitLocked(asterisk.ChannelHangupRequest{At: f.at(), Channel: c.Channel, Cause: reqCause, SIPCause: c.sipCause, Soft: soft})
	}
	f.faxHangupLocked(c)
	c.destroyed = true
	for _, t := range c.timers {
		t.Stop()
	}
	c.timers = nil
	if c.bridge != "" {
		f.leaveBridgeLocked(c)
	}
	for id, p := range f.playbacks {
		if p.channel == c.ID {
			f.finishPlaybackLocked(id, asterisk.PlaybackDone)
		}
	}
	for name, r := range f.recordings {
		if r.channel == c.ID {
			f.finishRecordingLocked(name, asterisk.RecordingStateDone)
		}
	}
	if c.inApp {
		f.leaveAppLocked(c)
	}
	delete(f.channels, c.ID)
	if c.phone != nil {
		c.phone.dropLocked(c.ID)
	}
	f.emitLocked(asterisk.ChannelDestroyed{At: f.at(), Channel: c.Channel, Cause: cause, CauseText: causeText(cause), SIPCause: c.sipCause})
	delete(f.quiet, c.ID)
	// The two halves of a Local channel end together.
	if p := c.localPeer; p != nil && !p.destroyed {
		f.hangupLocked(p, cause, false)
	}
	// Snoop channels end with the channel they snoop on.
	for _, s := range f.channels {
		if s.snoopOf == c.ID {
			f.hangupLocked(s, asterisk.CauseNormal, false)
		}
	}
}

// leaveAppLocked takes a channel out of the application: StasisEnd, and
// Asterisk drops the subscription the application had while the channel
// was in it.
func (f *Fake) leaveAppLocked(c *channel) {
	c.inApp = false
	f.emitLocked(asterisk.StasisEnd{At: f.at(), Channel: c.Channel})
	f.unsubscribeLocked(c)
}

// unsubscribeLocked drops one subscription to a channel. When none is
// left, only the endpoint subscription still brings its events.
func (f *Fake) unsubscribeLocked(c *channel) {
	if c.subs > 0 {
		c.subs--
	}
	if c.subs == 0 && !f.endpointWatchedLocked(c) {
		f.quiet[c.ID] = true
	}
}

// endpointWatchedLocked reports whether the endpoint:PJSIP subscription
// brings the channel's events.
func (f *Fake) endpointWatchedLocked(c *channel) bool {
	return !f.noEndpointSub && strings.HasPrefix(c.Name, "PJSIP/")
}

func causeText(c asterisk.Cause) string {
	switch c {
	case asterisk.CauseNormal:
		return "Normal Clearing"
	case asterisk.CauseBusy:
		return "User busy"
	case asterisk.CauseNoAnswer:
		return "No answer"
	case asterisk.CauseNoUserResponse:
		return "No user responding"
	case asterisk.CauseSubscriberAbsent:
		return "Subscriber absent"
	case asterisk.CauseUnallocated:
		return "Unallocated (unassigned) number"
	case asterisk.CauseAnsweredElsewhere:
		return "Answered elsewhere"
	}
	return c.String()
}

func (f *Fake) leaveBridgeLocked(c *channel) {
	b, ok := f.bridges[c.bridge]
	c.bridge, c.bridgeMute, c.bridgeDeaf = "", false, false
	if !ok {
		return
	}
	for i, id := range b.Channels {
		if id == c.ID {
			b.Channels = append(b.Channels[:i:i], b.Channels[i+1:]...)
			break
		}
	}
	f.emitLocked(asterisk.ChannelLeftBridge{At: f.at(), Bridge: b.snapshot(), Channel: c.Channel})
}

func (b *bridge) snapshot() asterisk.Bridge {
	s := b.Bridge
	s.Channels = append([]asterisk.ChannelID(nil), b.Channels...)
	return s
}

// Muted returns the direction a channel is muted in, "" when it is not:
// a channel added to a bridge listen-only is muted inbound.
func (f *Fake) Muted(id asterisk.ChannelID) asterisk.Direction {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.channels[id]; ok {
		return f.mutedLocked(c)
	}
	return ""
}

// mutedLocked is the direction c is muted in. A mute from AddToBridge
// counts as Asterisk 24 honours it: only in a bridge with proxy media or
// of three or more channels, never in a native bridge of two.
func (f *Fake) mutedLocked(c *channel) asterisk.Direction {
	if c.muted != "" || !c.bridgeMute {
		return c.muted
	}
	if b := f.bridges[c.bridge]; b != nil && (b.proxy || len(b.Channels) > 2) {
		return asterisk.DirectionIn
	}
	return ""
}

// Tell puts an event on the stream that no phone or channel of the fake
// causes, such as asterisk.ContactsListed.
func (f *Fake) Tell(ev asterisk.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.emitLocked(ev)
}
