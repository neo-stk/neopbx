package asterisk

import "time"

// Event is one event on the stream. Use a type switch on the concrete
// types below.
type Event interface {
	// Time is when Asterisk (or the connection, for ConnectionLost and
	// ConnectionRestored) says the event happened.
	Time() time.Time
	// Kind is the event's name, as in ARI ("StasisStart") or
	// "ConnectionLost" and "ConnectionRestored".
	Kind() string
}

// At carries an event's time. Every event embeds it.
type At struct{ At time.Time }

// Time returns the event's time.
func (a At) Time() time.Time { return a.At }

// StasisStart says a channel entered the application. Calls from devices
// carry the argument "device", calls from trunks "trunk" (decision P8);
// channels NeoPBX made carry the AppArgs of their request.
type StasisStart struct {
	At
	Channel Channel
	Args    []string
	// Replaced is the channel this one replaces after a transfer, if any.
	Replaced *Channel
}

// StasisEnd says a channel left the application: it hung up or went on in
// the dialplan.
type StasisEnd struct {
	At
	Channel Channel
}

// ChannelStateChange says a channel's state changed, for example to
// Ringing or Up.
type ChannelStateChange struct {
	At
	Channel Channel
}

// ChannelHangupRequest says someone asked for the channel to hang up: the
// far end, or a Hangup call. ChannelDestroyed follows.
type ChannelHangupRequest struct {
	At
	Channel Channel
	Cause   Cause
	// SIPCause is the SIP status the call ended with, 0 when there is none.
	SIPCause int
	Soft     bool
}

// ChannelDestroyed says a channel is gone. After it, every operation on
// the channel returns ErrNotFound.
type ChannelDestroyed struct {
	At
	Channel   Channel
	Cause     Cause
	CauseText string
	// SIPCause is the SIP status the call ended with, 0 when there is none.
	SIPCause int
}

// ChannelDTMF says a channel sent a digit. It arrives when the digit ends.
type ChannelDTMF struct {
	At
	Channel  Channel
	Digit    string
	Duration time.Duration
}

// ChannelHold says the far end put the call on hold.
type ChannelHold struct {
	At
	Channel    Channel
	MusicClass string
}

// ChannelUnhold says the far end took the call off hold.
type ChannelUnhold struct {
	At
	Channel Channel
}

// ChannelTransfer says a phone asked to transfer a call with a SIP REFER on
// a channel whose transfer handling is "ari-only" (TransferHandlingVar).
// Asterisk then does nothing itself: it accepts the REFER and waits for
// the application to carry the transfer out and to report how it went
// with Port.TransferProgress, which it passes on to the phone in NOTIFY.
//
// A blind transfer names the number in Destination. An attended transfer
// names the dialog to replace (ReplacesCallID, a SIP Call-ID); when that
// dialog is a call of the same Asterisk, Replaced is its channel and
// ReplacedPeer the channel bridged with it.
type ChannelTransfer struct {
	At
	// State is what Asterisk says about the transfer request.
	State string
	// Channel is the channel the REFER came in on; Peer is the channel
	// bridged with it, if any.
	Channel Channel
	Peer    *Channel
	// Destination is the user part of Refer-To in a blind transfer.
	Destination string
	// ReplacesCallID is the SIP Call-ID of the dialog an attended transfer
	// replaces.
	ReplacesCallID string
	// Replaced is the channel of that dialog, ReplacedPeer the channel
	// bridged with it.
	Replaced     *Channel
	ReplacedPeer *Channel
	// Params are the protocol's further parameters of Refer-To.
	Params map[string]string
}

// TransferHandlingVar is the dialplan function that decides who carries
// out a phone's transfers on a PJSIP channel. Written with the value
// TransferHandlingARI, Asterisk sends ChannelTransfer to the application
// instead of moving the channels itself (Asterisk 22.3 and later).
const (
	TransferHandlingVar = "PJSIP_TRANSFER_HANDLING()"
	TransferHandlingARI = "ari-only"
)

// TransferState is how a transfer the application carries out went, for
// Port.TransferProgress. Asterisk turns it into the sipfrag of the NOTIFY
// the transferring phone gets.
type TransferState string

// The transfer states ARI knows.
const (
	TransferProgress    TransferState = "channel_progress"
	TransferAnswered    TransferState = "channel_answered"
	TransferUnavailable TransferState = "channel_unavailable"
	TransferDeclined    TransferState = "channel_declined"
)

// ChannelTalkingStarted says a channel began to talk: its audio rose above
// the threshold of the dialplan function TALK_DETECT, which must be set on
// the channel first (TalkDetectVar).
type ChannelTalkingStarted struct {
	At
	Channel Channel
}

// ChannelTalkingFinished says a channel stopped talking. Duration is how
// long it talked.
type ChannelTalkingFinished struct {
	At
	Channel  Channel
	Duration time.Duration
}

// TalkDetectVar turns talk detection on for a channel: written with the
// value "" (Asterisk's defaults), Asterisk sends ChannelTalkingStarted and
// ChannelTalkingFinished for it.
const TalkDetectVar = "TALK_DETECT(set)"

// ChannelVarset says a channel variable changed. Asterisk sends it only
// for variables set with events turned on.
type ChannelVarset struct {
	At
	Channel  *Channel
	Variable string
	Value    string
}

// PlaybackStarted says a playback began.
type PlaybackStarted struct {
	At
	Playback Playback
}

// PlaybackFinished says a playback ended: it played to the end, was
// stopped, or failed (State says which).
type PlaybackFinished struct {
	At
	Playback Playback
}

// RecordingStarted says a recording began.
type RecordingStarted struct {
	At
	Recording Recording
}

// RecordingFinished says a recording ended and the file is complete.
type RecordingFinished struct {
	At
	Recording Recording
}

// RecordingFailed says a recording could not be made or broke off.
type RecordingFailed struct {
	At
	Recording Recording
}

// ChannelEnteredBridge says a channel joined a bridge.
type ChannelEnteredBridge struct {
	At
	Bridge  Bridge
	Channel Channel
}

// ChannelLeftBridge says a channel left a bridge.
type ChannelLeftBridge struct {
	At
	Bridge  Bridge
	Channel Channel
}

// BridgeDestroyed says a bridge is gone.
type BridgeDestroyed struct {
	At
	Bridge Bridge
}

// EndpointStateChange says an endpoint went online or offline.
type EndpointStateChange struct {
	At
	Endpoint Endpoint
}

// ContactStatusChange says one registered contact of an endpoint changed:
// it registered, was removed, or became reachable or unreachable.
type ContactStatusChange struct {
	At
	Endpoint Endpoint
	Contact  Contact
}

// Dial reports the progress of an outgoing channel. Peer is the channel
// being dialled, Caller the channel it is dialled for, if any.
type Dial struct {
	At
	Caller     *Channel
	Peer       Channel
	Status     DialStatus
	DialString string
	// Forward is where the far end forwarded the call to, if it did.
	Forward string
}

// DeviceStateChanged says a device state changed.
type DeviceStateChanged struct {
	At
	Name  string
	State DeviceState
}

// TextMessage says a SIP MESSAGE arrived from an endpoint.
type TextMessage struct {
	At
	// Endpoint is the PJSIP endpoint that sent it, as Asterisk identified
	// and authenticated it.
	Endpoint string
	Body     string
}

// ApplicationReplaced says another client registered the application, so
// this connection gets no more events.
type ApplicationReplaced struct{ At }

// ConnectionLost says the connection to Asterisk broke, or could not be
// made at the start. Events that happen until ConnectionRestored are
// lost, and operations may fail with ErrUnavailable.
type ConnectionLost struct {
	At
	Err error
}

// ConnectionRestored says the connection to Asterisk is up, the first time
// and after every ConnectionLost. Whoever reads the stream must compare
// what it knows with Asterisk again, because events may have been lost.
type ConnectionRestored struct{ At }

// ContactsListed brings Asterisk's list of contacts, once after every
// ConnectionRestored. It comes from the server (pbx.Service), not from
// Asterisk. Failed says the list kept failing: Contacts are then the endpoints
// that are online, and the list may still follow in another event.
type ContactsListed struct {
	At
	Contacts []ListedContact
	Failed   bool
}

// Kind implementations.

func (StasisStart) Kind() string            { return "StasisStart" }
func (StasisEnd) Kind() string              { return "StasisEnd" }
func (ChannelStateChange) Kind() string     { return "ChannelStateChange" }
func (ChannelHangupRequest) Kind() string   { return "ChannelHangupRequest" }
func (ChannelDestroyed) Kind() string       { return "ChannelDestroyed" }
func (ChannelDTMF) Kind() string            { return "ChannelDtmfReceived" }
func (ChannelHold) Kind() string            { return "ChannelHold" }
func (ChannelUnhold) Kind() string          { return "ChannelUnhold" }
func (ChannelVarset) Kind() string          { return "ChannelVarset" }
func (ChannelTalkingStarted) Kind() string  { return "ChannelTalkingStarted" }
func (ChannelTalkingFinished) Kind() string { return "ChannelTalkingFinished" }
func (ChannelTransfer) Kind() string        { return "ChannelTransfer" }
func (PlaybackStarted) Kind() string        { return "PlaybackStarted" }
func (PlaybackFinished) Kind() string       { return "PlaybackFinished" }
func (RecordingStarted) Kind() string       { return "RecordingStarted" }
func (RecordingFinished) Kind() string      { return "RecordingFinished" }
func (RecordingFailed) Kind() string        { return "RecordingFailed" }
func (ChannelEnteredBridge) Kind() string   { return "ChannelEnteredBridge" }
func (ChannelLeftBridge) Kind() string      { return "ChannelLeftBridge" }
func (BridgeDestroyed) Kind() string        { return "BridgeDestroyed" }
func (EndpointStateChange) Kind() string    { return "EndpointStateChange" }
func (ContactStatusChange) Kind() string    { return "ContactStatusChange" }
func (Dial) Kind() string                   { return "Dial" }
func (DeviceStateChanged) Kind() string     { return "DeviceStateChanged" }
func (TextMessage) Kind() string            { return "TextMessageReceived" }
func (ApplicationReplaced) Kind() string    { return "ApplicationReplaced" }
func (ConnectionLost) Kind() string         { return "ConnectionLost" }
func (ConnectionRestored) Kind() string     { return "ConnectionRestored" }
func (ContactsListed) Kind() string         { return "ContactsListed" }

// ChannelOf returns the channel an event is about and true, or false for
// events that are not about one channel. For Dial it is the peer.
func ChannelOf(e Event) (Channel, bool) {
	switch e := e.(type) {
	case StasisStart:
		return e.Channel, true
	case StasisEnd:
		return e.Channel, true
	case ChannelStateChange:
		return e.Channel, true
	case ChannelHangupRequest:
		return e.Channel, true
	case ChannelDestroyed:
		return e.Channel, true
	case ChannelDTMF:
		return e.Channel, true
	case ChannelHold:
		return e.Channel, true
	case ChannelUnhold:
		return e.Channel, true
	case ChannelTransfer:
		return e.Channel, true
	case ChannelTalkingStarted:
		return e.Channel, true
	case ChannelTalkingFinished:
		return e.Channel, true
	case ChannelVarset:
		if e.Channel != nil {
			return *e.Channel, true
		}
	case ChannelEnteredBridge:
		return e.Channel, true
	case ChannelLeftBridge:
		return e.Channel, true
	case Dial:
		return e.Peer, true
	}
	return Channel{}, false
}
