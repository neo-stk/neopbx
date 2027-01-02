// Package asterisk is the one way the call engine talks to Asterisk.
//
// Port is the interface: channels, bridges, media, snoop channels, device
// and mailbox state, endpoints and modules, plus a typed event stream. It
// speaks in engine terms (originate a channel, add it to a bridge, play a
// list of media), not in HTTP terms. Two packages implement it:
//
//   - asterisk/ari talks to a real Asterisk over ARI (REST and the event
//     WebSocket).
//   - asterisk/fake keeps a whole phone system in memory with a clock the
//     test controls, so engine tests play calls in milliseconds.
//
// Every call takes a context. Errors are *Error values that match one of
// the sentinel errors below with errors.Is. An operation an implementation
// does not support returns ErrNotImplemented; none of them is a silent
// no-op.
//
// Ids of channels, bridges, playbacks, snoop channels and recordings are
// chosen by the caller, so the engine knows an object before Asterisk
// reports it. Events for an object can arrive before the call that made it
// returns.
package asterisk

import "context"

// AppName is the Stasis application every NeoPBX call enters (decision P8).
const AppName = "neopbx"

// Port is the engine's view of Asterisk.
type Port interface {
	// Events returns the event stream. It is the same channel on every
	// call and is meant for one reader. Events arrive in the order
	// Asterisk sent them. The stream also carries ConnectionLost and
	// ConnectionRestored.
	Events() <-chan Event

	// Originate makes an outgoing channel with the id in the request. The
	// channel enters the application at once (StasisStart with the
	// request's AppArgs, state Down) and then dials its endpoint. Dial
	// events report how the dialling goes; ChannelStateChange to Up means
	// the far end answered.
	Originate(ctx context.Context, req OriginateRequest) (Channel, error)
	// Channel returns a channel's current state.
	Channel(ctx context.Context, id ChannelID) (Channel, error)
	// Channels returns the current state of every channel Asterisk has, those of
	// other applications and of the dialplan too, in one question.
	Channels(ctx context.Context) ([]Channel, error)
	// Answer answers a channel that rings in the application.
	Answer(ctx context.Context, id ChannelID) error
	// Ring sends ringing to the channel's far end; StopRing ends it.
	Ring(ctx context.Context, id ChannelID) error
	StopRing(ctx context.Context, id ChannelID) error
	// Progress sends call progress (early media) to the far end.
	Progress(ctx context.Context, id ChannelID) error
	// Hangup hangs a channel up with a cause.
	Hangup(ctx context.Context, id ChannelID, cause Cause) error
	// Hold and Unhold tell the far end the call is on hold.
	Hold(ctx context.Context, id ChannelID) error
	Unhold(ctx context.Context, id ChannelID) error
	// Mute and Unmute stop and restart audio in one or both directions.
	Mute(ctx context.Context, id ChannelID, dir Direction) error
	Unmute(ctx context.Context, id ChannelID, dir Direction) error
	// SendDTMF sends digits to the channel.
	SendDTMF(ctx context.Context, id ChannelID, dtmf DTMF) error
	// Variable reads a channel variable or dialplan function.
	Variable(ctx context.Context, id ChannelID, name string) (string, error)
	// SetVariable sets a channel variable or dialplan function.
	SetVariable(ctx context.Context, id ChannelID, name, value string) error
	// GlobalVariable reads a global variable; "" when it is not set.
	// Unlike a channel's, a global variable is read and written at once,
	// also while a playback runs on a channel.
	GlobalVariable(ctx context.Context, name string) (string, error)
	// SetGlobalVariable sets a global variable; "" removes it.
	SetGlobalVariable(ctx context.Context, name, value string) error
	// Redirect sends a channel that has not been answered to another
	// endpoint of the same technology (a SIP 302).
	Redirect(ctx context.Context, id ChannelID, endpoint string) error
	// Continue sends the channel out of the application into the
	// dialplan.
	Continue(ctx context.Context, id ChannelID, to DialplanTarget) error
	// TransferProgress tells a phone how a transfer it asked for goes
	// (after ChannelTransfer). Asterisk sends it on in a NOTIFY.
	TransferProgress(ctx context.Context, id ChannelID, state TransferState) error
	// StartMOH plays music on hold to a channel; StopMOH stops it.
	StartMOH(ctx context.Context, id ChannelID, class string) error
	StopMOH(ctx context.Context, id ChannelID) error

	// CreateBridge makes a bridge with the id in the request.
	CreateBridge(ctx context.Context, req BridgeRequest) (Bridge, error)
	// Bridge returns a bridge's current state.
	Bridge(ctx context.Context, id BridgeID) (Bridge, error)
	// AddToBridge puts a channel into a bridge. A channel is in at most
	// one bridge: adding it to a second one moves it.
	AddToBridge(ctx context.Context, bridge BridgeID, channel ChannelID, opts BridgeOptions) error
	// RemoveFromBridge takes a channel out of a bridge.
	RemoveFromBridge(ctx context.Context, bridge BridgeID, channel ChannelID) error
	// DestroyBridge removes the bridge. Its channels stay in the
	// application.
	DestroyBridge(ctx context.Context, id BridgeID) error
	// StartBridgeMOH plays music on hold into a bridge; StopBridgeMOH
	// stops it.
	StartBridgeMOH(ctx context.Context, id BridgeID, class string) error
	StopBridgeMOH(ctx context.Context, id BridgeID) error

	// Play plays a list of media to a channel or a bridge under the
	// request's playback id. PlaybackStarted and PlaybackFinished follow.
	Play(ctx context.Context, req PlayRequest) error
	// StopPlayback stops a playback; PlaybackFinished follows.
	StopPlayback(ctx context.Context, id PlaybackID) error
	// Record records a channel or a bridge into a named file.
	// RecordingStarted follows, and RecordingFinished or RecordingFailed
	// when it ends.
	Record(ctx context.Context, req RecordRequest) error
	// StopRecording ends a recording and keeps the file.
	StopRecording(ctx context.Context, name string) error
	// CancelRecording ends a recording and deletes the file.
	CancelRecording(ctx context.Context, name string) error

	// Snoop makes a channel that listens to (spy) and talks into
	// (whisper) another channel, for listen, whisper and barge. The snoop
	// channel enters the application with the request's AppArgs.
	Snoop(ctx context.Context, req SnoopRequest) (Channel, error)
	// ExternalMedia makes a channel that sends and receives the audio of
	// the call to an outside program, for transcription and speech.
	ExternalMedia(ctx context.Context, req ExternalMediaRequest) (Channel, error)

	// SetDeviceState sets a device state that dialplan hints can follow
	// (BLF). The name is NeoPBX's own; implementations add the "Stasis:"
	// prefix Asterisk needs.
	SetDeviceState(ctx context.Context, name string, state DeviceState) error
	// DeleteDeviceState removes a device state set with SetDeviceState.
	DeleteDeviceState(ctx context.Context, name string) error
	// SetMailbox sets the message counts of a mailbox (message lamps).
	SetMailbox(ctx context.Context, name string, state MailboxState) error
	// DeleteMailbox removes a mailbox set with SetMailbox.
	DeleteMailbox(ctx context.Context, name string) error
	// Endpoint returns the state of an endpoint such as PJSIP/dev-ab12.
	Endpoint(ctx context.Context, tech, resource string) (Endpoint, error)
	// ReloadModule reloads one Asterisk module, for example
	// res_pjsip.so after the configuration writer changed pjsip.conf.
	ReloadModule(ctx context.Context, module string) error
	// Application returns what the application owns: the channels and
	// bridges it is subscribed to. The engine uses it after a reconnect
	// to find channels no call knows.
	Application(ctx context.Context) (Application, error)
}
