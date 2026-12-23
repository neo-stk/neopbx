package asterisk

import (
	"context"
	"io"
	"strconv"
	"strings"
	"time"
)

// ChannelID is the id of a channel. NeoPBX chooses it for the channels it
// makes; Asterisk chooses it for channels that call in.
type ChannelID string

// BridgeID is the id of a bridge.
type BridgeID string

// PlaybackID is the id of a playback.
type PlaybackID string

// ChannelState is a channel's state with Asterisk's names.
type ChannelState string

// The channel states Asterisk reports.
const (
	StateDown           ChannelState = "Down"
	StateReserved       ChannelState = "Rsrved"
	StateOffHook        ChannelState = "OffHook"
	StateDialing        ChannelState = "Dialing"
	StateRing           ChannelState = "Ring"
	StateRinging        ChannelState = "Ringing"
	StateUp             ChannelState = "Up"
	StateBusy           ChannelState = "Busy"
	StateDialingOffhook ChannelState = "Dialing Offhook"
	StatePreRing        ChannelState = "Pre-ring"
	StateUnknown        ChannelState = "Unknown"
)

// Party is a name and number, as in caller id and connected line.
type Party struct {
	Name   string
	Number string
}

// DialplanLocation is where in the dialplan a channel is.
type DialplanLocation struct {
	Context   string
	Extension string
	Priority  int
}

// Channel is a channel as Asterisk reports it.
type Channel struct {
	ID        ChannelID
	Name      string // for example PJSIP/dev-ab12-00000007
	State     ChannelState
	Caller    Party
	Connected Party
	Dialplan  DialplanLocation
	Language  string
	CreatedAt time.Time
}

// Endpoint returns the endpoint the channel belongs to, such as
// PJSIP/dev-ab12, or "" when the name has no endpoint part.
func (c Channel) Endpoint() string { return ChannelEndpoint(c.Name) }

// ChannelEndpoint returns the endpoint part of a channel name: the name
// without the sequence number Asterisk appends ("PJSIP/dev-ab12-00000007"
// gives "PJSIP/dev-ab12"). A name without a technology or a sequence
// number gives "".
func ChannelEndpoint(name string) string {
	slash := strings.IndexByte(name, '/')
	dash := strings.LastIndexByte(name, '-')
	if slash <= 0 || dash <= slash+1 {
		return ""
	}
	return name[:dash]
}

// Cause is a hangup cause, numbered as in Q.850.
type Cause int

// The causes the engine uses.
const (
	CauseUnallocated      Cause = 1
	CauseNoRoute          Cause = 3
	CauseNormal           Cause = 16
	CauseBusy             Cause = 17
	CauseNoUserResponse   Cause = 18
	CauseNoAnswer         Cause = 19
	CauseSubscriberAbsent Cause = 20
	CauseRejected         Cause = 21
	// CauseRedirected: the far end asked for the call to go elsewhere
	// (SIP 302); the Dial event's Forward names where.
	CauseRedirected          Cause = 23
	CauseAnsweredElsewhere   Cause = 26
	CauseDestinationOutOrder Cause = 27
	CauseNumberIncomplete    Cause = 28
	CauseNormalUnspecified   Cause = 31
	CauseCongestion          Cause = 34
	CauseFailure             Cause = 38
	CauseCodecMismatch       Cause = 58
	CauseInterworking        Cause = 127
)

var causeNames = map[Cause]string{
	CauseUnallocated:         "unallocated",
	CauseNoRoute:             "no_route",
	CauseNormal:              "normal",
	CauseBusy:                "busy",
	CauseNoUserResponse:      "no_user_response",
	CauseNoAnswer:            "no_answer",
	CauseSubscriberAbsent:    "subscriber_absent",
	CauseRejected:            "rejected",
	CauseAnsweredElsewhere:   "answered_elsewhere",
	CauseDestinationOutOrder: "destination_out_of_order",
	CauseNumberIncomplete:    "number_incomplete",
	CauseNormalUnspecified:   "normal_unspecified",
	CauseCongestion:          "congestion",
	CauseFailure:             "failure",
	CauseCodecMismatch:       "codec_mismatch",
	CauseInterworking:        "interworking",
}

// String returns a lowercase name for the cause, or "cause_<n>".
func (c Cause) String() string {
	if n, ok := causeNames[c]; ok {
		return n
	}
	return "cause_" + strconv.Itoa(int(c))
}

// Direction is a direction of audio as the channel sees it: "in" is what
// the far end says, "out" what it hears.
type Direction string

// The directions.
const (
	DirectionNone Direction = "none"
	DirectionIn   Direction = "in"
	DirectionOut  Direction = "out"
	DirectionBoth Direction = "both"
)

// DTMF is a string of digits to send.
type DTMF struct {
	Digits   string        // 0-9, A-D, * and #; "," pauses
	Duration time.Duration // length of each digit; zero means Asterisk's default
	Between  time.Duration // gap between digits; zero means Asterisk's default
}

// DialplanTarget is where Continue sends a channel. Empty fields keep the
// channel's current value.
type DialplanTarget struct {
	Context   string
	Extension string
	Priority  int
	Label     string
}

// OriginateRequest describes an outgoing channel.
type OriginateRequest struct {
	ID ChannelID
	// Endpoint to dial, such as PJSIP/dev-ab12 or PJSIP/+493023125100@trk-x1.
	Endpoint string
	// Caller is the channel this one is dialled for, if any. Asterisk
	// takes the connected line and some settings from it.
	Caller ChannelID
	// CallerID is what the called phone shows.
	CallerID Party
	// Timeout is how long Asterisk lets it ring before it gives up. The
	// engine keeps its own ring timer; this is the backstop. Zero means
	// no limit.
	Timeout time.Duration
	// AppArgs are the arguments of the channel's StasisStart.
	AppArgs []string
	// Variables are set on the channel before it dials.
	Variables map[string]string
	// Dialplan, when set, keeps the channel out of the application: once
	// answered it runs the dialplan there, as a channel Asterisk
	// originates does. Its events still reach the application through the
	// endpoint subscription of PJSIP channels, and it joins the
	// application when that dialplan runs Stasis(). A channel the
	// application made itself cannot continue into the dialplan, so this
	// is how a call that has to run a dialplan application on the far
	// end's channel (SendFAX) starts.
	Dialplan *DialplanTarget
}

// BridgeType says how a bridge treats audio.
type BridgeType string

// The bridge types.
const (
	// BridgeMixing mixes the audio of everyone in it: calls and
	// conferences.
	BridgeMixing BridgeType = "mixing"
	// BridgeHolding plays to callers who wait and lets announcers talk to
	// them: queues and parking.
	BridgeHolding BridgeType = "holding"
)

// BridgeRequest describes a new bridge.
type BridgeRequest struct {
	ID   BridgeID
	Type BridgeType
	Name string
	// DTMFEvents passes DTMF through the bridge as events.
	DTMFEvents bool
	// ProxyMedia sends all audio through Asterisk's core. Without it a
	// mixing bridge of two RTP channels passes the audio natively, past
	// a channel added with BridgeOptions.Mute.
	ProxyMedia bool
}

// Bridge is a bridge as Asterisk reports it.
type Bridge struct {
	ID       BridgeID
	Type     BridgeType
	Name     string
	Channels []ChannelID
}

// BridgeOptions are the options for a channel added to a bridge.
type BridgeOptions struct {
	// Role is "announcer" or "participant" in a holding bridge.
	Role string
	// Mute keeps the channel's audio out of the bridge. Asterisk honours
	// it only where the audio goes through its core: a bridge made with
	// ProxyMedia, or one of three or more channels.
	Mute bool
	// AbsorbDTMF keeps the channel's DTMF out of the bridge.
	AbsorbDTMF bool
	// KeepNames makes Asterisk tell nobody in the bridge of two who the
	// other is when the channel joins.
	KeepNames bool
}

// PlayRequest plays media to a channel or a bridge. Exactly one of
// Channel and Bridge is set.
type PlayRequest struct {
	ID      PlaybackID
	Channel ChannelID
	Bridge  BridgeID
	// Media are URIs such as sound:hello-world, recording:vm/1,
	// tone:ring, digits:1234. They play one after the other. A URI must
	// not contain a comma, because ARI takes the list as one
	// comma-separated parameter.
	Media    []string
	Language string
}

// PlaybackState is a playback's state.
type PlaybackState string

// The playback states.
const (
	PlaybackQueued     PlaybackState = "queued"
	PlaybackPlaying    PlaybackState = "playing"
	PlaybackContinuing PlaybackState = "continuing"
	PlaybackDone       PlaybackState = "done"
	PlaybackFailed     PlaybackState = "failed"
)

// Playback is a playback as Asterisk reports it.
type Playback struct {
	ID       PlaybackID
	MediaURI string
	// Target is "channel:<id>" or "bridge:<id>".
	Target string
	State  PlaybackState
}

// RecordRequest records a channel or a bridge. Exactly one of Channel and
// Bridge is set.
type RecordRequest struct {
	// Name is the file name without extension, relative to Asterisk's
	// recording folder.
	Name        string
	Channel     ChannelID
	Bridge      BridgeID
	Format      string // wav, gsm, ...
	MaxDuration time.Duration
	MaxSilence  time.Duration
	// IfExists is fail (the default), overwrite or append.
	IfExists string
	Beep     bool
	// TerminateOn is none (the default), any, * or #.
	TerminateOn string
}

// RecordingState is a recording's state.
type RecordingState string

// The recording states.
const (
	RecordingStateQueued    RecordingState = "queued"
	RecordingStateRecording RecordingState = "recording"
	RecordingStatePaused    RecordingState = "paused"
	RecordingStateDone      RecordingState = "done"
	RecordingStateFailed    RecordingState = "failed"
	RecordingStateCanceled  RecordingState = "canceled"
)

// Recording is a live recording as Asterisk reports it.
type Recording struct {
	Name     string
	Format   string
	Target   string
	State    RecordingState
	Duration time.Duration
	Cause    string
}

// SnoopRequest makes a snoop channel on another channel.
type SnoopRequest struct {
	ID      ChannelID
	Channel ChannelID
	// Spy is the audio the snoop channel hears: none, in, out or both.
	Spy Direction
	// Whisper is where the snoop channel's audio goes: none, in, out or
	// both.
	Whisper Direction
	AppArgs []string
}

// ExternalMediaRequest makes a channel that carries audio to an outside
// program.
type ExternalMediaRequest struct {
	ID ChannelID
	// Host is the program's address as host:port.
	Host string
	// Format is the codec, such as ulaw or slin16.
	Format string
	// Encapsulation is rtp (the default) or audiosocket.
	Encapsulation string
	// Transport is udp (the default) or tcp.
	Transport string
	// Data is what the encapsulation needs besides the host: for
	// audiosocket the connection's UUID, which Asterisk sends first.
	Data string
}

// DeviceState is the state of a device for BLF.
type DeviceState string

// The device states.
const (
	DeviceUnknown     DeviceState = "UNKNOWN"
	DeviceNotInUse    DeviceState = "NOT_INUSE"
	DeviceInUse       DeviceState = "INUSE"
	DeviceBusy        DeviceState = "BUSY"
	DeviceInvalid     DeviceState = "INVALID"
	DeviceUnavailable DeviceState = "UNAVAILABLE"
	DeviceRinging     DeviceState = "RINGING"
	DeviceRingInUse   DeviceState = "RINGINUSE"
	DeviceOnHold      DeviceState = "ONHOLD"
)

// PresenceState is a presence of Asterisk's presence states, as the
// function PRESENCE_STATE takes it.
type PresenceState string

// The presence states.
const (
	PresenceNotSet      PresenceState = "not_set"
	PresenceUnavailable PresenceState = "unavailable"
	PresenceAvailable   PresenceState = "available"
	PresenceAway        PresenceState = "away"
	PresenceXA          PresenceState = "xa"
	PresenceChat        PresenceState = "chat"
	PresenceDND         PresenceState = "dnd"
)

// Presence is the custom presence of a name (CustomPresence:<name>): a
// state, a subtype and a message, all shown to phones that subscribe to
// presence.
type Presence struct {
	State   PresenceState
	Subtype string
	Message string
}

// PresenceSetter is implemented by ports that can set a custom presence.
// It is not part of Port: Asterisk sets it through the dialplan function
// PRESENCE_STATE, not through a resource of its own.
type PresenceSetter interface {
	// SetPresence sets CustomPresence:<name>.
	SetPresence(ctx context.Context, name string, p Presence) error
}

// MessageSender is implemented by ports that can send a SIP MESSAGE to an
// endpoint. It is not part of Port: only bridges use it, to share the
// state of extensions with the other server (package bridges).
type MessageSender interface {
	// SendMessage sends body as text to a PJSIP endpoint. from is a SIP
	// URI. It returns once Asterisk took the message, not when it arrived.
	SendMessage(ctx context.Context, endpoint, from, body string) error
}

// StateLister is implemented by ports that can list the device states set
// with SetDeviceState and forget a custom presence. Asterisk keeps both in
// its database, also across its own restart.
type StateLister interface {
	// DeviceStates returns the names of the device states, without the
	// "Stasis:" prefix.
	DeviceStates(ctx context.Context) ([]string, error)
	// DeletePresence removes CustomPresence:<name>; one that is not there
	// is no error.
	DeletePresence(ctx context.Context, name string) error
}

// Recordings is implemented by ports that can mute a live recording and
// hand over and delete the files of finished ones. It is not part of
// Port, so ports that do not record (and wrappers of them) keep working;
// call recording (package recording) needs it.
type Recordings interface {
	// MuteRecording makes a live recording write silence until
	// UnmuteRecording: the file keeps its length and its time line, the
	// audio of that span is not in it.
	MuteRecording(ctx context.Context, name string) error
	UnmuteRecording(ctx context.Context, name string) error
	// StoredRecording writes the file of a finished recording to w.
	StoredRecording(ctx context.Context, name string, w io.Writer) error
	// DeleteStoredRecording removes the file of a finished recording.
	DeleteStoredRecording(ctx context.Context, name string) error
}

// MailboxState is the message count of a mailbox.
type MailboxState struct {
	New int
	Old int
}

// EndpointState is an endpoint's state.
type EndpointState string

// The endpoint states.
const (
	EndpointUnknown EndpointState = "unknown"
	EndpointOffline EndpointState = "offline"
	EndpointOnline  EndpointState = "online"
)

// Endpoint is an endpoint as Asterisk reports it.
type Endpoint struct {
	Tech     string
	Resource string
	State    EndpointState
	Channels []ChannelID
}

// Name returns the endpoint as Tech/Resource.
func (e Endpoint) Name() string { return e.Tech + "/" + e.Resource }

// ContactStatus is the state of one registered contact.
type ContactStatus string

// The contact states.
const (
	ContactReachable    ContactStatus = "Reachable"
	ContactUnreachable  ContactStatus = "Unreachable"
	ContactUnknown      ContactStatus = "Unknown"
	ContactNonQualified ContactStatus = "NonQualified"
	ContactRemoved      ContactStatus = "Removed"
)

// Contact is one registered address of an endpoint.
type Contact struct {
	URI       string
	AOR       string
	Status    ContactStatus
	RoundTrip time.Duration
}

// DialStatus is the progress of a dial, as in Dial events.
type DialStatus string

// The dial states. An empty status means the dial started.
const (
	DialStarted     DialStatus = ""
	DialRinging     DialStatus = "RINGING"
	DialProgress    DialStatus = "PROGRESS"
	DialProceeding  DialStatus = "PROCEEDING"
	DialAnswer      DialStatus = "ANSWER"
	DialBusy        DialStatus = "BUSY"
	DialNoAnswer    DialStatus = "NOANSWER"
	DialCancel      DialStatus = "CANCEL"
	DialCongestion  DialStatus = "CONGESTION"
	DialUnavailable DialStatus = "CHANUNAVAIL"
	DialDontCall    DialStatus = "DONTCALL"
	DialTorture     DialStatus = "TORTURE"
	DialInvalidArgs DialStatus = "INVALIDARGS"
)

// Final reports whether the status ends the dial.
func (s DialStatus) Final() bool {
	switch s {
	case DialStarted, DialRinging, DialProgress, DialProceeding:
		return false
	}
	return true
}

// Application is what the application owns in Asterisk.
type Application struct {
	Name     string
	Channels []ChannelID
	Bridges  []BridgeID
}
