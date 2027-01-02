// Package astconf turns NeoPBX's view of the phone system into Asterisk's
// configuration files and applies them.
//
// Asterisk's configuration belongs to NeoPBX: Render writes every file from a
// Config, and Apply replaces the files that changed and reloads only the
// Asterisk modules that read them. Nobody edits the files by hand. The
// custom/ folder next to them is included at fixed places for the cases that
// need it, and Apply never touches it.
//
// The names shared with the call engine follow decision P8: a device's PJSIP
// endpoint, aor and auth are "dev-<id>", a trunk's are "trk-<id>", devices
// enter the dialplan in "neopbx-devices" and trunks in "neopbx-trunks", the
// ARI application and user are both "neopbx".
package astconf

import (
	"net/netip"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Names shared with the call engine and the tests (decision P8).
const (
	// ARIApplication is the Stasis application every call enters.
	ARIApplication = "neopbx"
	// ARIUser is the ARI user the server signs in with.
	ARIUser = "neopbx"
	// DeviceContext is the dialplan context of every device endpoint.
	DeviceContext = "neopbx-devices"
	// TrunkContext is the dialplan context of every trunk endpoint.
	TrunkContext = "neopbx-trunks"
	// HintContext holds the hints that phones subscribe to for BLF and
	// presence.
	HintContext = "neopbx-hints"
	// DepartmentHintPrefix starts the context that holds the hints of one
	// department's extensions: "neopbx-hints-d<department id>".
	DepartmentHintPrefix = "neopbx-hints-d"
	// SubscribeScopePrefix starts a context a group of devices subscribes
	// in: "neopbx-blf-<scope id>". It includes the hint contexts of the
	// departments the devices' people may see, and nothing else, so a
	// phone cannot subscribe to an extension it may not see.
	SubscribeScopePrefix = "neopbx-blf-"
	// CustomStatePrefix starts the name of the device state the server
	// sets for an extension, "ext-<extension>". Asterisk knows it as
	// "Stasis:ext-<extension>"; it adds to the state of the extension's
	// devices what only the server knows, such as do not disturb.
	CustomStatePrefix = "ext-"
	// BridgeStatePrefix starts the name of the device state the server sets
	// for a number of a bridge's other side (BridgeStateName).
	BridgeStatePrefix = "bridge-"
	// BridgeNoState is a device state that is always unavailable: a key
	// for a number the other side does not share follows it alone.
	BridgeNoState = "bridge-none"
	// BridgeHintContext holds the hints of the bridges open to every
	// department.
	BridgeHintContext = "neopbx-hints-bridges"
	// MessageContext is the message_context of every device and trunk
	// endpoint. It is empty, so no SIP MESSAGE runs the call dialplan. The
	// server gets them as events and reads those of its bridges (package
	// bridges).
	MessageContext = "neopbx-messages"
	// FailsafeDeviceContext takes calls from devices when Stasis fails.
	FailsafeDeviceContext = "neopbx-failsafe-devices"
	// FailsafeContextPrefix begins the name of every context of the
	// failsafe: a channel in one is a call outside the engine.
	FailsafeContextPrefix = "neopbx-failsafe-"
	// FailsafeLinesContext reads an emergency number after the outside
	// line of an outbound rule (Emergency.OutsideLines).
	FailsafeLinesContext = "neopbx-failsafe-lines"
	// FailsafeOtherContext reads on past a form of another country than
	// the device's (P156a), with more than one country in use.
	FailsafeOtherContext = "neopbx-failsafe-other"
	// FailsafeEmergencyContext sends emergency calls to the emergency trunk.
	FailsafeEmergencyContext = "neopbx-failsafe-emergency"
	// FailsafeEmergencyNextContext is the subroutine that picks an
	// emergency call's next trunk, and goes back to the trunks left at the
	// ring time once the route is through (#2264).
	FailsafeEmergencyNextContext = "neopbx-failsafe-emergency-next"
	// FailsafeInboundContext rings the fallback destination for inbound
	// calls when Stasis fails.
	FailsafeInboundContext = "neopbx-failsafe-inbound"
	// FailsafeLoopContext tells a call the fallback's outside number sent
	// back here from a new one, and marks the calls to it (#111).
	FailsafeLoopContext = "neopbx-failsafe-loop"
	// FailsafeMarkHeader is the SIP header of that mark
	// (InboundFallback.Mark).
	FailsafeMarkHeader = "X-NeoPBX-Failsafe"
	// FailsafeDoorContext takes the tones off a door station the failsafe
	// is about to ring.
	FailsafeDoorContext = "neopbx-failsafe-door"
	// ServerWaitContext holds a device's call the failsafe would refuse
	// for a second, ringing, and hands it to the call engine again
	// (#2357): the
	// engine may only be on its way back. It is no context of the
	// failsafe (FailsafeContextPrefix), so a call waiting there holds no
	// reload as an emergency call does.
	ServerWaitContext = "neopbx-server-wait"
	// ServerWaitTries is how often a call goes back to the engine before
	// the failsafe refuses it, a second apart.
	ServerWaitTries = 5
	// EmergencyTrunkVar and EmergencyCallerIDVar, each followed by the
	// position from 1, are the channel variables of a device's own
	// emergency route (Device.EmergencyRoute): the PJSIP endpoint of each
	// trunk the failsafe tries in turn, and the caller ID that goes out on
	// it. A device without them takes the server's route. Channel
	// variables start with NPBX_: names that start with NEOPBX_ are
	// environment variables of the server, and console/config checks that
	// each one is a documented setting.
	EmergencyTrunkVar    = "NPBX_EMERGENCY_TRUNK_"
	EmergencyCallerIDVar = "NPBX_EMERGENCY_CALLERID_"
	// EmergencyCountryVar is the channel variable of a device's
	// Device.EmergencyCountry.
	EmergencyCountryVar = "NPBX_EMERGENCY_COUNTRY"
	// EmergencyOnlyVar is set on the endpoint of a device that may only
	// make emergency calls (Device.EmergencyOnly). Its calls run in the
	// failsafe's context while the server runs too, so a call it refuses
	// does not hear that the phone system is in emergency mode.
	EmergencyOnlyVar = "NPBX_EMERGENCY_ONLY"
	// DoorStationVar is set on the endpoint of a door station's device
	// (Device.DoorStation).
	DoorStationVar = "NPBX_DOOR_STATION"
	// BridgeVar is set on the endpoint of a bridge to another NeoPBX
	// server (Trunk.Bridge).
	BridgeVar = "NPBX_BRIDGE"
	// CallerHiddenVar marks the call of a caller who withholds their
	// number. Only the trunk entry of the dial plan sets it (hiddenCaller),
	// and Asterisk keeps the channel's caller as they are from then on
	// (docker/asterisk/hidden-caller.patch, #2933). It has no "_" in front, so
	// no other channel of the call inherits it.
	CallerHiddenVar = "NPBX_CALLER_HIDDEN"
	// NumberHiddenVar marks the leg to a line for a person here who hides
	// their number. The engine sets it when it dials (Call.dialTrunk), and
	// from then on Asterisk says who is on the call in the first INVITE
	// only, as the engine built it, and in no later message
	// (docker/asterisk/hidden-caller.patch, #2936). With NumberHiddenPrivacy
	// the INVITEs, UPDATEs and answers Asterisk writes for a change in the
	// call carry "Privacy: id". An emergency call never has
	// it, and no other channel of the call inherits it.
	NumberHiddenVar     = "NPBX_NUMBER_HIDDEN"
	NumberHiddenPrivacy = "id"
	// NumberKeptVar is set on the endpoint of a line to a provider, not on
	// a bridge's: until a call on it ends, every message repeats the caller
	// ID its first INVITE had, whoever is on this side by then. A call that
	// came in on the line has none, so its messages name nobody here
	// (docker/asterisk/hidden-caller.patch, #2950).
	NumberKeptVar = "NPBX_NUMBER_KEPT"
	// StreamRegisterSeconds is the longest registration a phone on TCP or TLS
	// gets, whatever it asks for. Its connection ends with Asterisk, which then
	// forgets the phone: it is back with its next registration at the latest
	// (#3077).
	StreamRegisterSeconds = 90
	// LineSilenceVar is set on the endpoint of a line or bridge: the
	// seconds without audio after which Asterisk asks the other side
	// whether an answered call is still there. Any answer keeps the call;
	// without one it ends (docker/asterisk/silent-line.patch, #2959).
	// AskSilentLines says whether lines get it.
	LineSilenceVar = "NPBX_LINE_SILENCE_SECONDS"
	// LineStaysVar marks a line's call that is never asked and so never
	// ends for silence: an emergency call and one that may be the emergency
	// service calling back. The engine sets it on their lines' channels, and
	// the failsafe on the call that dials the line, which hands it on, and on
	// an incoming one within CallBackSeconds of an emergency call (#2976).
	LineStaysVar = "NPBX_LINE_STAYS"
	// EmergencyAtVar is the global variable the engine keeps for the
	// failsafe: when an emergency call was last up, in seconds since 1970.
	EmergencyAtVar = "NPBX_EMERGENCY_AT"
	// EmergencyAtKey is the key of the same in Asterisk's database, which
	// outlives Asterisk, in the family EmergencyAtFamily. The failsafe has an
	// entry of its own (FailsafeEmergencyKey), so neither overwrites a later call
	// of the other.
	EmergencyAtFamily = fallbackFamily
	EmergencyAtKey    = "server-emergency"
	// CallBackSeconds is how long after an emergency call an incoming call
	// may be the emergency service calling back
	// (engine.EmergencyCallBackWindow).
	CallBackSeconds = 3600
	// LineSilenceSeconds is LineSilenceVar's time. Being asked costs a call
	// nothing, so the time needs no setting.
	LineSilenceSeconds = 60
	// AskSilentLines gives every line and bridge LineSilenceVar. It is off:
	// calls over a line do not end by themselves for now when the provider
	// is gone (a fault in Asterisk, details with the lead). The call tests
	// set Trunk.SilenceSeconds, which works without it.
	AskSilentLines = false
	// MaxEmergencyHops is how many trunks an emergency route may name: far
	// more than any server has lines (lines have no limit of their own),
	// so the failsafe keeps every line the engine's order has (#1997).
	MaxEmergencyHops = 256
	// MailboxContext is the context part of every mailbox name
	// ("<extension>@neopbx").
	MailboxContext = "neopbx"
)

// DefaultCAFile is the system's list of certificate authorities on Debian
// and Ubuntu, in the Asterisk image too. The TLS transport trusts it when
// System.TLSCAFile is empty.
const DefaultCAFile = "/etc/ssl/certs/ca-certificates.crt"

// DeviceEndpoint returns the PJSIP endpoint, aor and auth name of a device.
// It is also the SIP user name the device registers with.
func DeviceEndpoint(id string) string { return "dev-" + id }

// TrunkEndpoint returns the PJSIP endpoint, aor, auth, registration and
// identify name of a trunk.
func TrunkEndpoint(id string) string { return "trk-" + id }

// WebRTCFromDomain is the domain in the From header of the requests
// Asterisk sends a web caller. It only has to be a valid host name; the
// browser does not look at it.
const WebRTCFromDomain = "neopbx.invalid"

// How a web caller's endpoint keeps a call alive across the network
// (docs/web-caller.md, "Asterisk's side"). The browser restarts ICE within
// 30 seconds when its network changes, so Asterisk hangs up only a call
// that sent no audio for longer: a tab that closed or a laptop that went
// to sleep. On hold the browser still sends audio, but the far end may
// hold it for long.
const (
	WebRTCRTPTimeoutSeconds     = 45
	WebRTCRTPTimeoutHoldSeconds = 300
)

// TransportName returns the name of the PJSIP transport for a protocol.
func TransportName(t Transport) string { return "transport-" + string(t) }

// TransportName6 returns the name of the IPv6 transport for a protocol,
// "transport-udp6". It exists when System.IPv6Address is set.
func TransportName6(t Transport) string { return TransportName(t) + "6" }

// Transport is a SIP transport protocol.
type Transport string

// The transports NeoPBX offers. WebSocket is plain "ws" because the server
// terminates TLS on its own HTTPS port and proxies the WebSocket to
// Asterisk's HTTP server on the loopback address.
const (
	TransportUDP Transport = "udp"
	TransportTCP Transport = "tcp"
	TransportTLS Transport = "tls"
	TransportWS  Transport = "ws"
)

// Config is everything the configuration files are written from. The store
// fills it; Render checks it with Validate first.
type Config struct {
	System  System
	Devices []Device
	// Guests are the guest slots of the live chat widgets (guests.go).
	Guests []Guest
	// NoOpus leaves Opus out of the guests' codecs (WithoutOpus).
	NoOpus          bool
	Trunks          []Trunk
	Emergency       Emergency
	InboundFallback InboundFallback
	Hints           []Hint
	// SubscribeScopes are the contexts devices subscribe in for BLF and
	// presence (Device.SubscribeScope).
	SubscribeScopes []SubscribeScope
	// BridgeHints are the hints of the bridges' other sides.
	BridgeHints []BridgeHint
	MusicOnHold []MusicOnHoldClass
	// Fax writes the dialplan helpers for fax (fax.go).
	Fax Fax
	// ACL is the address list every SIP request passes before anything
	// else (pjsip_acl.conf, docs/security.md).
	ACL ACL
	// RequestLimit is how many SIP requests an address and a phone may
	// send (neopbx_limits.conf, limits.go).
	RequestLimit RequestLimit
	// Blocked is the address list for NeoPBX's own module, which lets a
	// blocked address reach emergency numbers (neopbx_limits.conf,
	// limits.go); nil on an Asterisk whose module doesn't read it. ACL is
	// empty once the module holds it.
	Blocked *Blocked
	// Names are the trunks' host names and where they lead (Names.Records):
	// Asterisk sends to these addresses and asks no name server for them
	// (neopbx_names.conf, #2991). A name without records leads nowhere. One
	// that is not in it is Asterisk's to look up.
	Names map[string]NameRecords
	// Modules lists the Asterisk modules to load, with or without ".so".
	// modules.conf turns autoload off and loads exactly these. The modules
	// the generated files need are written as "require", so Asterisk stops
	// at start when one of them cannot load.
	Modules []string
	// Meetings is LiveKit SIP for phone callers in video meetings; nil
	// when meetings take no phone calls (meetings.go).
	Meetings *MeetingsSFU
}

// System holds the server-wide settings.
type System struct {
	// Directories go into asterisk.conf. Empty fields keep the paths
	// compiled into the Asterisk build.
	Directories Directories
	// RunUser and RunGroup are the user and group Asterisk drops to after
	// start. Empty means Asterisk does not change user.
	RunUser  string
	RunGroup string
	// ControlSocket is the file name of Asterisk's control socket in the
	// run folder (Directories.Run). Empty means "asterisk.ctl". The socket
	// gets mode 0660, so members of Asterisk's group (the server) can use
	// it for reloads and restarts.
	ControlSocket string
	// MaxFiles is how many files and sockets Asterisk may have open. It sets its
	// limit to that at the start. When the system does not let it have so many, the
	// limit stays as it was. 0 changes nothing.
	MaxFiles int

	// SIP listeners. A disabled listener has no transport.
	UDP Listener
	TCP Listener
	TLS Listener
	// IPv6Address, when set, adds an IPv6 transport next to each enabled
	// UDP, TCP and TLS listener, bound to this address on the same port:
	// "::" for every IPv6 address. pjproject needs a transport per
	// address family. Devices then send audio over IPv6 too. The NAT
	// settings stay on the IPv4 transports: IPv6 has no NAT. Empty means
	// SIP and audio over IPv4 only. Which trunks run over IPv6 says
	// Trunk.IPv6.
	IPv6Address string
	// WebSocket adds the "ws" transport for web calling. It runs on
	// Asterisk's HTTP server (see HTTP); the server proxies it.
	WebSocket bool

	// RTP port range, both ends included.
	RTPPortStart int
	RTPPortEnd   int
	// MediaAddress, when set, is the one IP address every device and
	// trunk sends and takes audio on (media_address with
	// bind_rtp_to_media_address), for a machine that should listen on one
	// of its addresses only (#278). The SIP listeners get the same
	// address. Empty takes every address.
	MediaAddress string
	// STUNServer is an optional "host" or "host:port" that Asterisk asks
	// for its public address for ICE.
	STUNServer string
	// TURNServer is an optional "host" or "host:port" of a TURN server
	// Asterisk relays its ICE candidates through, with TURNUsername and
	// TURNPassword. Asterisk needs it only when it sits behind a NAT
	// that a STUN answer cannot open.
	TURNServer   string
	TURNUsername string
	TURNPassword string
	// ICEHostCandidates replace a local address in the ICE candidates
	// Asterisk offers with a public one, for an Asterisk behind a NAT
	// with a fixed public address (rtp.conf's ice_host_candidates).
	ICEHostCandidates []ICEHostCandidate

	// NAT. ExternalAddress is the public IP address or host name phones
	// outside LocalNetworks reach the server on. LocalNetworks are CIDR
	// networks that need no address rewriting.
	ExternalAddress string
	LocalNetworks   []string
	// ExternalIP is the IPv4 address ExternalAddress has when it is a host
	// name, as the server last learned it; the zero address while it never
	// did (external.go).
	ExternalIP netip.Addr
	// PublicAddress is the machine's own public IPv4 address, the one it
	// sends to the internet from, while no external address is set; the zero
	// address without one (WithPublicAddress).
	PublicAddress netip.Addr
	// InterfaceAddresses are the addresses in Asterisk's network namespace.
	InterfaceAddresses []netip.Addr

	// TLSCiphers are the TLS 1.2 cipher suites of the TLS transport in
	// OpenSSL's names, comma separated; empty means DefaultTLSCiphers.
	// TLS 1.3 has its own suites, all of them AEAD.
	TLSCiphers string

	// TLS certificate files for the TLS transport. TLSCAFile lists the
	// certificate authorities Asterisk trusts when it connects to a server
	// over TLS, a trunk's provider above all; empty means DefaultCAFile.
	TLSCertFile string
	TLSKeyFile  string
	TLSCAFile   string
	// TLSCertID names the certificate in TLSCertFile, the SHA-256 of the
	// leaf in lowercase hex, empty for none. It goes into pjsip.conf, so a
	// new certificate under the same file names changes that file and
	// res_pjsip.so reloads: Asterisk then reads the certificate and key of
	// the TLS transport again without a restart (it does that only while
	// the file names stay the same).
	TLSCertID string

	// ARIPassword is the password of the ARI user "neopbx".
	ARIPassword string
	// AMI is Asterisk's manager interface on HTTP.Address. NeoPBX only
	// reads Asterisk's security events there (docs/security.md); it is
	// off while AMI.Port is 0.
	AMI AMIServer
	// HTTP is Asterisk's own HTTP server that carries ARI and the
	// WebSocket transport. It stays on the loopback address.
	HTTP HTTPServer

	// UserAgent goes into the User-Agent and Server headers. Empty means
	// "NeoPBX".
	UserAgent string
	// Realm is the digest realm of Asterisk's challenges. Empty means
	// "neopbx".
	Realm string
	// ToneZone is the country whose call progress tones (dial tone, busy,
	// ringing) Asterisk plays, from tone_zones.json: "de".
	ToneZone string

	// LogFiles adds Asterisk's own log files, messages.log and
	// security.log in its log folder, next to the console. Off, Asterisk
	// logs to its output only, which the journal or Docker's log driver
	// keeps within a limit: a SIP flood writes a line or two per packet,
	// and nothing rotates the files in the Docker image.
	LogFiles bool
}

// ICEHostCandidate maps a local address of the server to the public
// address its ICE candidates name instead. KeepLocal offers the local
// address too, for browsers on the same network.
type ICEHostCandidate struct {
	Local     string
	Public    string
	KeepLocal bool
}

// Directories are the paths of asterisk.conf's [directories] section.
type Directories struct {
	Config  string // astetcdir: where these files live
	Modules string // astmoddir
	VarLib  string // astvarlibdir
	DB      string // astdbdir
	Keys    string // astkeydir
	Data    string // astdatadir
	AGI     string // astagidir
	Spool   string // astspooldir
	Run     string // astrundir
	Log     string // astlogdir
	Sbin    string // astsbindir
	Cache   string // astcachedir
}

// Listener is a SIP listener: an IP address and a port.
type Listener struct {
	Enabled bool
	// Address is the IP address to bind to: "0.0.0.0" for every IPv4
	// address, "::" for every address.
	Address string
	Port    int
}

// AMIServer is the manager interface: one user, AMIUser, that may read
// the security events and send the call class's actions, of which
// FAXSessions and FAXSession read how far a running fax got.
type AMIServer struct {
	// Port is the TCP port; 0 turns the manager interface off.
	Port int
	// Secret is AMIUser's password.
	Secret string
}

// AMIUser is the manager user of the server.
const AMIUser = "neopbx-security"

// ACL is the address list of every SIP request: Asterisk answers a
// request from a network of Deny with 403 and goes no further, unless a
// network of Permit holds the address too. Entries are networks in CIDR
// form, IPv4 and IPv6.
type ACL struct {
	Deny   []string
	Permit []string
}

// ACLName is the section of the address list in pjsip_acl.conf.
const ACLName = "neopbx-addresses"

// MaxACLEntries is the most networks Deny and Permit hold together.
// Asterisk checks them one by one for every request.
const MaxACLEntries = 20000

// HTTPServer is Asterisk's HTTP server. It has no TLS and carries ARI,
// which controls every call, so it listens on a loopback address.
type HTTPServer struct {
	// Address is a loopback address, "127.0.0.1" or "::1".
	Address string
	Port    int
	// AllowPrivateAddress lets Address be a private address (10.0.0.0/8,
	// 172.16.0.0/12, 192.168.0.0/16, fc00::/7) instead, for tests and for
	// setups where the server reaches Asterisk over a private network of
	// their own. Never the unspecified or a public address.
	AllowPrivateAddress bool
	// Peers are the networks the server connects to the WebSocket
	// transport from, in CIDR form. Web caller, app and guest endpoints
	// take SIP requests only from them, so their logins work only through
	// the server's own sockets, which check the session. Empty means the
	// loopback addresses. Only loopback and private networks, at most
	// MaxHTTPPeers.
	Peers []string
}

// MaxHTTPPeers is the most networks HTTPServer.Peers holds.
const MaxHTTPPeers = 16

// SocketPeers are the networks the server's sockets reach Asterisk from:
// Peers, or the loopback addresses when there are none.
func (h HTTPServer) SocketPeers() []string {
	if len(h.Peers) == 0 {
		return []string{"127.0.0.1/32", "::1/128"}
	}
	return h.Peers
}

// VideoCodecs are the video codecs a device with Video offers, VP8
// first: every browser has it.
var VideoCodecs = []string{"vp8", "h264"}

// Device is a phone, a web caller or an app: one PJSIP endpoint of its own.
type Device struct {
	// ID is the store's id, lowercase letters and digits. The endpoint is
	// "dev-<ID>", and that is also the SIP user name the device uses.
	ID string
	// Extension is the extension number the device belongs to. It is the
	// caller ID number of the device's calls.
	Extension string
	// DisplayName is the caller ID name.
	DisplayName string
	// Password is the SIP digest password.
	Password string
	// Transport the device uses. WebRTC devices use TransportWS.
	Transport Transport
	// Codecs in order of preference, as Asterisk names them ("g722",
	// "alaw", "opus").
	Codecs []string
	// SRTP turns on SDES-SRTP. It needs the TLS transport, because the
	// keys travel in the SDP.
	SRTP bool
	// SRTPOptional offers SDES-SRTP and takes plain RTP when the phone
	// answers without it. It needs the TLS transport, like SRTP.
	SRTPOptional bool
	// DTMF is the device's DTMF mode: rfc4733 (the default), inband, info,
	// auto or auto_info. WebRTC devices use rfc4733.
	DTMF string
	// NATOff turns off the NAT helpers (symmetric RTP, forced rport,
	// contact rewriting) for a phone that reaches the server without NAT,
	// on the local network or through a VPN.
	NATOff bool
	// ICE turns on ICE for a SIP device that is no web caller, such as a
	// softphone that offers ICE candidates. WebRTC devices always use it.
	ICE bool
	// EmergencyOnly puts the device into the failsafe's context: it can
	// call emergency numbers and nothing else, and the call engine does not
	// ring it. A device that cannot meet the security its settings require
	// (TLS required, but it registers over UDP) gets this instead of being
	// left out, so it can always reach the emergency services.
	EmergencyOnly bool
	// DoorStation marks the device of a door station: no tones reach it in
	// a call the failsafe connects (#2783). With the server up the call
	// engine keeps them from it.
	DoorStation bool
	// WebRTC turns on everything a browser needs: ICE, DTLS-SRTP, AVPF
	// and RTCP multiplexing.
	WebRTC bool
	// Video lets a WebRTC device send and take video (#396): VP8 and
	// H.264 after its audio codecs, one video stream. Asterisk passes it
	// through between two such devices and never transcodes it.
	Video bool
	// MaxContacts is how many registrations the device may hold. Zero means
	// one; a newer registration replaces the old one.
	MaxContacts       int
	PauseRegistration bool
	// EmergencyRoute is the device's own emergency route for the
	// failsafe: its department's emergency trunk first, or its own
	// emergency caller ID on every trunk. Empty means Emergency.Route.
	EmergencyRoute []EmergencyHop
	// EmergencyCountry is the country whose emergency numbers the
	// failsafe reads first for the device (P156a), when the server has
	// more than one country in use: a reading in another country counts
	// only when none in this one fits. Empty, or a country the failsafe
	// does not know, reads every country alike.
	EmergencyCountry string
	// Mailbox is the mailbox whose message lamp the device shows,
	// "<extension>@neopbx". Empty means none.
	Mailbox string
	// MusicOnHold is the class callers hear when this device holds a call.
	// Empty means "default".
	MusicOnHold string
	// SubscribeScope is the id of the SubscribeScope the device subscribes
	// in for BLF and presence. Empty means HintContext.
	SubscribeScope string
	// WatchesNobody lets the device subscribe to nothing: one that stays
	// for an emergency call after it was removed (#2840).
	WatchesNobody bool
	// T38 turns on fax relay with T.38 over UDPTL, for a fax machine
	// behind an analogue adapter.
	T38 bool
}

// RewritesContact reports whether Asterisk puts the address a device
// registers from into its contact. Otherwise the contact is what the device
// wrote itself.
func (d Device) RewritesContact() bool {
	return !d.WebRTC && (!d.NATOff || d.Transport == TransportTLS)
}

// TrunkMode says how a trunk finds the provider.
type TrunkMode string

// TrunkServer is a line's second server: a registrar or peer host, its
// port (0 for the transport's default or DNS SRV) and its own outbound
// proxy.
type TrunkServer struct {
	Host              string
	Port              int
	OutboundProxy     string
	OutboundProxyPort int
	// NameOverIPv6 is Trunk.NameOverIPv6 for this server, NameLocal
	// Trunk.NameLocal.
	NameOverIPv6 bool
	NameLocal    bool
}

// hasForeignEndpoint reports whether calls that show a number of somebody
// else need an endpoint of their own on the line.
func (t Trunk) hasForeignEndpoint() bool {
	return t.ForeignNumbers && !t.LineInFrom && t.SendPAI && t.FromUser == "" && !t.Bridge && t.Mode != TrunkPeer
}

// LineUser is the user a LineInFrom line names in From: its From user, else the
// name it signs in with, which can differ from the number it registers as.
func (t Trunk) LineUser() string {
	if t.FromUser == "" && reURIUser.MatchString(t.AuthUsername) {
		return t.AuthUsername
	}
	return orDefault(t.FromUser, t.Username)
}

// atSecond is the trunk as it reaches its second server.
func (t Trunk) atSecond() Trunk {
	sec := *t.Second
	t.Host, t.Port, t.OutboundProxy, t.OutboundProxyPort = sec.Host, sec.Port, sec.OutboundProxy, sec.OutboundProxyPort
	t.NameOverIPv6, t.NameLocal = sec.NameOverIPv6, sec.NameLocal
	return t
}

// SecondRegistration names the registration of a line's second server.
func SecondRegistration(id string) string { return TrunkEndpoint(id) + "-2" }

// SecondEndpoint names the endpoint calls out to a line's second server
// take; it is the second registration's name too.
func SecondEndpoint(id string) string { return TrunkEndpoint(id) + "-2" }

// LocationSuffix ends the name of the PJSIP endpoint an emergency call that
// carries the caller's location takes, at either server of a line (#2696). The
// engine dials it (engine.LocationSuffix).
const LocationSuffix = "-loc"

// LocationModules are the Asterisk modules that send a location. They load
// only while a line sends one, and never with "require": Asterisk starts
// without them, and such a call goes out without its location.
var LocationModules = []string{"res_geolocation", "res_pjsip_geolocation"}

// SendsLocations reports whether a line sends the caller's location with
// emergency calls.
func SendsLocations(cfg Config) bool {
	return slices.ContainsFunc(cfg.Trunks, func(t Trunk) bool { return t.SendsLocation })
}

// WithoutLocations is cfg for an Asterisk that cannot send a location.
func WithoutLocations(cfg Config) Config {
	cfg.Trunks = slices.Clone(cfg.Trunks)
	for i := range cfg.Trunks {
		cfg.Trunks[i].SendsLocation = false
	}
	return cfg
}

// ForeignPrefix starts the names of the endpoints forwarded calls take that
// show the caller's number (ForeignEndpoint). They are no lines of their own,
// so whatever watches the lines' endpoints ("trk-") never sees them.
const ForeignPrefix = "fwd-"

// ForeignEndpoint names the endpoint a forwarded call takes on a line that
// carries P-Asserted-Identity (or on its second server) when it shows its
// caller's number (#3188): the same line without send_pai, because Asterisk
// writes From and that header from one number. The engine adds the header with
// the line's own number. A LineInFrom line needs none: its own endpoint has no
// send_pai.
func ForeignEndpoint(id string, second bool) string {
	if second {
		return ForeignPrefix + id + "-2"
	}
	return ForeignPrefix + id
}

// The trunk modes.
const (
	// TrunkRegister registers with the provider's registrar.
	TrunkRegister TrunkMode = "register"
	// TrunkAddress is an address-based trunk: the provider is known by its
	// address, nothing registers.
	TrunkAddress TrunkMode = "address"
	// TrunkPeer is the other end of a registration trunk: another phone
	// system (a bridge's other server) registers here with the trunk's
	// endpoint name and password, like a device, and calls go to the
	// address it registered from. It has no host.
	TrunkPeer TrunkMode = "peer"
)

// Trunk is a connection to a phone provider or another PBX.
type Trunk struct {
	// ID is the store's id, lowercase letters and digits. Its PJSIP
	// objects are "trk-<ID>".
	ID   string
	Mode TrunkMode
	// Bridge: the other side is another NeoPBX server, no provider.
	Bridge bool
	// Host is the registrar or peer: a host name or an IP address.
	Host string
	// Port is the provider's port. Zero means the transport's default (or
	// DNS SRV for host names).
	Port      int
	Transport Transport
	// Username and Password are the credentials. A registration trunk needs
	// both; an address-based trunk uses them only to answer challenges.
	Username string
	Password string
	// AuthUsername is the digest user name when it differs from Username.
	AuthUsername string
	// FromUser and FromDomain set the From header of outgoing requests
	// when the provider asks for them.
	FromUser   string
	FromDomain string
	// ContactUser is the user part of the Contact the trunk registers.
	// Empty means Asterisk's default "s".
	ContactUser string
	// BulkRegistration registers the whole block of numbers behind the
	// line with one REGISTER (RFC 6140): the Contact has no user and
	// carries the bnc parameter, so ContactUser stays empty, and the
	// provider puts the number called into the Request-URI. It needs an
	// Asterisk build of level pbx.LevelBulkRegistration.
	BulkRegistration bool
	// Match lists more addresses (IP, CIDR network or host name) the
	// provider's calls come from. Host and OutboundProxy, and those of the
	// second server, always count, except the ones in NoSource.
	Match []string
	// NoSource are host names of the trunk's servers its calls cannot come
	// from now (WithTrunkSources).
	NoSource []string
	// IPVersion says over which IP version the trunk reaches the host names
	// of its servers. An address says it itself.
	IPVersion IPVersion
	// NameOverIPv6 is the answer for the name of the next hop while
	// IPVersion is IPAuto (WithTrunkFamilies).
	NameOverIPv6 bool
	// NameLocal says that the name of the next hop leads into the local
	// networks (WithLocalTrunks), as a router's own phone system does.
	NameLocal bool
	// Codecs in order of preference.
	Codecs []string
	// SRTP turns on SDES-SRTP. It needs the TLS transport.
	SRTP bool
	// SendPAI sends the caller ID in a P-Asserted-Identity header.
	SendPAI bool
	// ForeignNumbers: the provider lets a call show a number that is not the
	// line's (#3188). It renders ForeignEndpoint where the line needs it.
	ForeignNumbers bool
	// LineInFrom: every call names the line itself as the user in From, and
	// the number shown goes in the display name, P-Asserted-Identity and
	// P-Preferred-Identity (easybell). The line's endpoints then have neither
	// from_user, with which Asterisk drops the display name, nor send_pai,
	// with which it writes From's user into that header: the engine sets all
	// of it for its calls, and the failsafe for its own.
	LineInFrom bool
	// SendPPI marks a trunk whose provider reads the caller ID from a
	// P-Preferred-Identity header: the engine adds it to its calls, and
	// the failsafe to its emergency calls (P42a).
	SendPPI bool
	// SendsLocation gives the line an endpoint for emergency calls that carry
	// the caller's location (LocationSuffix). It needs TCP or TLS: over UDP
	// such a call does not fit one packet, and networks drop the parts.
	SendsLocation bool
	// RegistrationSeconds is the registration interval the trunk asks for.
	// Zero keeps Asterisk's default (3600).
	RegistrationSeconds int
	// DIDs are the provider's numbers that reach this trunk, in E.164
	// form. The call engine routes them; the config writer checks them.
	DIDs []string

	// OutboundProxy is a proxy every request of the trunk goes through:
	// a host name or an IP address. OutboundProxyPort zero leaves the port
	// to DNS (SRV, or NAPTR then SRV, which PJSIP resolves itself).
	OutboundProxy     string
	OutboundProxyPort int
	// Second is the line's second server, nil for none (#213): its host
	// takes the line's calls in as the first's does, and a registration
	// line registers there too while SecondRegisters.
	Second *TrunkServer
	// SecondRegisters renders the registration at the second server: the
	// line's setting "always", or the first server failing (package pbx
	// sets it then).
	SecondRegisters bool
	// SecondSince is when a line that registers at its second server only
	// while the first fails moved there, zero otherwise. It is written
	// into the configuration with the registration, so a restarted server
	// finds the line there again (SecondServersSince).
	SecondSince time.Time
	// ServerUser is the user part of the REGISTER request URI, for a
	// provider that wants one.
	ServerUser string
	// ClientDomain and ClientPort are the domain and port of the
	// registration's address of record (the To and From of REGISTER) when
	// they differ from FromDomain (or Host) and the transport's default.
	ClientDomain string
	ClientPort   int
	// Realm is the digest realm the trunk answers challenges of. Empty
	// answers any realm.
	Realm string
	// DTMF is the trunk's DTMF mode: rfc4733 (the default), inband, info,
	// auto or auto_info.
	DTMF string
	// T38 turns on fax relay with T.38 over UDPTL.
	T38 bool
	// SRTPOptional offers SDES-SRTP and takes plain RTP when the provider
	// answers without it. It needs the TLS transport, like SRTP.
	SRTPOptional bool
	// SessionTimers is the session timer mode: "" keeps Asterisk's
	// default (yes), else no, yes, required or always.
	SessionTimers string
	// SessionMinSeconds and SessionExpiresSeconds are the lowest and the
	// asked-for session interval; zero keeps Asterisk's defaults (90 and
	// 1800).
	SessionMinSeconds     int
	SessionExpiresSeconds int
	// QualifySeconds is how often Asterisk sends OPTIONS to the provider:
	// zero means every 60 seconds, -1 never.
	QualifySeconds int
	// KeepAliveSeconds asks for CRLF keep-alives on TCP and TLS
	// connections at this interval. Asterisk has one interval for every
	// connection, so the smallest of all trunks applies.
	KeepAliveSeconds int
	// NATOff turns off the NAT helpers (symmetric RTP, forced rport,
	// contact rewriting) for a provider that wants them off.
	NATOff bool
	// SilenceSeconds is LineSilenceVar's time for this line, whatever
	// AskSilentLines says; only the call tests set it. Zero means
	// LineSilenceSeconds, or never without AskSilentLines.
	SilenceSeconds int
}

// The session timer modes.
var sessionTimerModes = map[string]bool{"no": true, "yes": true, "required": true, "always": true}

// The DTMF modes a trunk can use.
var dtmfModes = map[string]bool{"rfc4733": true, "inband": true, "info": true, "auto": true, "auto_info": true}

// Emergency is what the failsafe needs to pass emergency calls.
type Emergency struct {
	// Countries whose emergency numbers apply, ISO 3166-1 alpha-2 ("DE").
	// The numbers, and the other forms people dial them in, come from the
	// countries' number plans (package numbering).
	Countries []string
	// Numbers are more emergency numbers on top of the countries' lists.
	Numbers []string
	// Route is the server's emergency route: the trunks the failsafe tries
	// in turn for a device without a route of its own, the next one after
	// any failure. Empty means devices without their own route have no
	// emergency route.
	Route []EmergencyHop
	// Aliases are more forms of the emergency numbers, mapped to the
	// number that goes out, on top of those of the countries' number
	// plans ("0112", "+49112" and the rest of numbering.Plan.EmergencyForms
	// for Germany).
	Aliases map[string]string
	// OutsideLines are the different outside lines of the outbound rules
	// of every company, in the rules' order (engine.AllOutsideLines): with
	// the server down nothing knows a caller's company, so the failsafe
	// reads the widest (P153a). An emergency number after any of them is
	// an emergency number. At most MaxOutsideLines.
	OutsideLines []numbering.OutsideLine
	// RingSeconds is how long an emergency call rings on one hop of its
	// route before the failsafe tries the next hop (#2264); 0 is
	// DefaultEmergencyRingSeconds. The last hop rings without a limit.
	RingSeconds int
	// Sounds are what the failsafe plays (#232), each a list of sound
	// files Asterisk plays one after the other: absolute paths without
	// their extension, from the installed sound pack or a recording of
	// the server's language. Empty plays nothing. Whoever fills them keeps
	// each list short (a minute at most): a refused call hears all of it
	// before it ends.
	Sounds FailsafeSounds
}

// FailsafeSounds are the prompts of the failsafe dialplan.
type FailsafeSounds struct {
	// Refused plays to a call the failsafe refuses, before it ends:
	// emergency.failsafe ("The phone system is in emergency mode. Only
	// emergency calls are possible at the moment.").
	Refused []string
	// NoRoute plays to an emergency call no line took, before it ends:
	// emergency.no_route.
	NoRoute []string
}

// The ring time of an emergency call on one hop, in seconds
// (Emergency.RingSeconds, NEOPBX_EMERGENCY_RING_SECONDS). The least leaves
// a working line time to put the call through to the control room; the
// most is the engine's outbound ring time, beyond which the setting would
// change nothing.
const (
	DefaultEmergencyRingSeconds = 30
	MinEmergencyRingSeconds     = 15
	MaxEmergencyRingSeconds     = 120
)

// MaxOutsideLines caps the different outside lines (Emergency.OutsideLines:
// a prefix, the digits it takes off and what a rule puts in front), so the
// failsafe stays small (P153a, P153b); a rule that would add one more is
// refused.
const MaxOutsideLines = 32

// EmergencyHop is one trunk of an emergency route, with the caller ID
// that goes out on it, in the format the trunk expects. An empty CallerID
// leaves the caller ID as it is.
type EmergencyHop struct {
	TrunkID  string
	CallerID string
	// Chosen marks a trunk an admin picked as an emergency trunk (the
	// server's or a department's). Validate refuses a chosen trunk that
	// cannot carry the caller ID; the trunks a route adds by itself may
	// (decision P42).
	Chosen bool
	// Second is the line's second server (Trunk.Second, #213): the hop
	// dials SecondEndpoint. It comes right after the line's own hop.
	Second bool
}

// Endpoint is the PJSIP endpoint the hop dials.
func (h EmergencyHop) Endpoint() string {
	if h.Second {
		return SecondEndpoint(h.TrunkID)
	}
	return TrunkEndpoint(h.TrunkID)
}

// CarriesCallerID reports whether the trunk can send the caller ID a call
// asks for: from_user replaces the user of From with the trunk's own,
// so without P-Asserted-Identity or P-Preferred-Identity the provider sees
// the trunk's number whatever the call sends.
func (t Trunk) CarriesCallerID() bool {
	return t.FromUser == "" || t.SendPAI || t.SendPPI || t.LineInFrom
}

// ppiDomain is the host in a trunk's P-Preferred-Identity header, as the
// engine writes it: the From domain, else the provider's host.
func (t Trunk) ppiDomain() string {
	if t.FromDomain != "" {
		return t.FromDomain
	}
	return t.Host
}

// Servers are the hosts the trunk's requests go to and its calls come
// from: its host and its outbound proxy, and those of its second server.
func (t Trunk) Servers() []string {
	out := []string{t.Host, t.OutboundProxy}
	if t.Second != nil {
		out = append(out, t.Second.Host, t.Second.OutboundProxy)
	}
	return slices.DeleteFunc(out, func(h string) bool { return h == "" })
}

// nextHop is where the trunk's requests go: its outbound proxy, or else its
// host.
func (t Trunk) nextHop() string {
	if t.OutboundProxy != "" {
		return t.OutboundProxy
	}
	return t.Host
}

// nextPort is the port of the next hop, 0 when none is set.
func (t Trunk) nextPort() int {
	if t.OutboundProxy != "" {
		return t.OutboundProxyPort
	}
	return t.Port
}

// IPv6 reports whether the trunk reaches its next hop (its outbound proxy,
// or else its host) over IPv6: at an IPv6 address, or at a name with
// IPVersion IPv6 or NameOverIPv6. Such a trunk sends on the IPv6 transport
// and its audio runs over IPv6, so it needs System.IPv6Address.
func (t Trunk) IPv6() bool {
	ip, err := netip.ParseAddr(t.nextHop())
	if err == nil {
		return ip.Is6() && !ip.Is4In6()
	}
	return t.IPVersion == IPv6 || t.IPVersion == IPAuto && t.NameOverIPv6
}

// FirstHopWithoutCallerID returns the first trunk of an emergency route
// when it cannot carry the caller ID (CarriesCallerID), so the status
// can warn that emergency calls go out with the trunk's own number. It
// returns "" when the route is empty or its first trunk carries it.
func FirstHopWithoutCallerID(route []EmergencyHop, trunks []Trunk) string {
	if len(route) == 0 {
		return ""
	}
	for _, t := range trunks {
		if t.ID == route[0].TrunkID && !t.CarriesCallerID() {
			return t.ID
		}
	}
	return ""
}

// InboundFallback is where inbound calls ring when the call engine is down.
type InboundFallback struct {
	// DeviceIDs ring together.
	DeviceIDs []string
	// Number is an outside number that rings along, dialled through
	// TrunkID. Both or neither must be set.
	Number  string
	TrunkID string
	// Mark is the server's own mark on its calls to Number, needed with
	// it: 10 to 32 random digits, which say nothing about the server
	// (FailsafeLoopContext). It stands in the dialplan, so Asterisk has it
	// while the server is down.
	Mark string
	// RingSeconds is how long the fallback rings. Zero means 60.
	RingSeconds int
	// Blocks are the server's blocks of inbound callers, which the
	// failsafe applies before it rings. A department's blocks need the
	// engine: the failsafe does not know the DID's department.
	Blocks CallerBlocks
}

// CallerBlocks are the blocks the inbound failsafe applies, and what it
// needs to read a caller number into E.164 as the engine does
// (numbering.Plan.Received).
type CallerBlocks struct {
	// Patterns are block patterns (numbering.ValidPattern, never "*"),
	// matched against the caller's E.164 number as numbering.Match does:
	// each block in the form it was written and in E.164
	// (numbering.Plan.PatternE164). "anonymous" blocks a caller without a
	// number the failsafe can read.
	Patterns []string
	// The server's number plan: a caller number in national or
	// international form is read into E.164 with these. Where
	// NationalPrefix is empty (open numbering) a number without a prefix
	// is a national one, as dialled.
	CountryCode         string
	NationalPrefix      string
	InternationalPrefix string
	// NationalWithoutPrefix is how many digits a whole national number
	// has where the national prefix may be left out (North America's ten,
	// numbering.Plan.NationalPrefixOptional), 0 where it may not.
	NationalWithoutPrefix int
	// TrunksWithoutPlus are the trunks whose provider sends E.164 numbers
	// without the plus (numbering.FormatE164NoPlus).
	TrunksWithoutPlus []string
}

// Hint is a dialplan hint: the state of an extension for BLF keys.
type Hint struct {
	Extension string
	// DeviceIDs whose state makes up the extension's state. A hint with
	// CustomState may have none: an extension without devices still has a
	// state the server sets.
	DeviceIDs []string
	// Presence adds the custom presence state "CustomPresence:<extension>"
	// that the call engine sets.
	Presence bool
	// CustomState adds the device state "Stasis:ext-<extension>" that the
	// server sets (CustomStateName). Asterisk takes the busiest of all
	// states in a hint, so the server can add a state, such as busy for
	// do not disturb, but not hide one of the devices.
	CustomState bool
	// Department is the id of the extension's department. The hint goes
	// into that department's hint context; empty puts it into
	// HintContext.
	Department string
	// State names a device state the server sets, "Stasis:<State>", in
	// place of the custom state of the extension: a queue login key's
	// lamp follows one agent's login (#308). Lowercase letters, digits
	// and dashes.
	State string
}

// CustomStateName returns the name of the device state the server sets
// for an extension, without Asterisk's "Stasis:" prefix.
func CustomStateName(extension string) string { return CustomStatePrefix + extension }

// BridgeStateName is the name of the device state of a number of a
// bridge's other side, without Asterisk's "Stasis:" prefix.
func BridgeStateName(trunk, number string) string { return BridgeStatePrefix + trunk + "-" + number }

// BridgeHint is the hints of every number of a bridge's other side, as
// phones here dial it: Prefix and the number. One pattern per length
// stands for all of them; Asterisk makes a hint when a phone subscribes.
type BridgeHint struct {
	// TrunkID is the bridge's trunk.
	TrunkID string
	Prefix  string
	// Prepend goes before the number on its way across, so the other side
	// shares it with these digits.
	Prepend string
	// Department limits the hints to the phones that see that department;
	// "" is every phone.
	Department string
}

// SubscribeScope is a context devices subscribe in: it holds the hints of
// the listed departments and no others.
type SubscribeScope struct {
	// ID is lowercase letters and digits; the context is
	// "neopbx-blf-<ID>".
	ID string
	// Departments are the ids of the departments whose hints the scope
	// holds.
	Departments []string
}

// DepartmentHintContext returns the hint context of a department.
func DepartmentHintContext(department string) string { return DepartmentHintPrefix + department }

// SubscribeScopeContext returns the context of a subscribe scope.
func SubscribeScopeContext(id string) string { return SubscribeScopePrefix + id }

// MusicOnHoldClass is a music on hold class that plays files from a folder.
type MusicOnHoldClass struct {
	Name      string
	Directory string
	// Sort is "random" or "alpha". Empty means "random".
	Sort string
	// Revision names the files in the folder (a hash of their names, 8
	// to 64 lowercase hex digits), empty for none. It goes into
	// musiconhold.conf as a comment, so new files in the folder change
	// that file and Asterisk reads the folder again on the reload.
	Revision string
}

// Defaults returns a Config with NeoPBX's default ports and settings and no
// devices or trunks. The store starts from it.
func Defaults() Config {
	return Config{
		System: System{
			UDP:          Listener{Enabled: true, Address: "0.0.0.0", Port: 5060},
			TCP:          Listener{Enabled: true, Address: "0.0.0.0", Port: 5060},
			TLS:          Listener{Enabled: false, Address: "0.0.0.0", Port: 5061},
			WebSocket:    true,
			MaxFiles:     65536,
			RTPPortStart: 10082,
			RTPPortEnd:   10999,
			HTTP:         HTTPServer{Address: "127.0.0.1", Port: 8088},
			ToneZone:     "de",
		},
		Emergency: Emergency{Countries: []string{"DE"}},
		MusicOnHold: []MusicOnHoldClass{
			{Name: "default", Directory: "/var/lib/asterisk/moh", Sort: "random"},
		},
	}
}

// Offer is which SIP transports the server offers devices, and whether it
// offers them no Opus because Asterisk's module for it did not load.
type Offer struct{ UDP, TCP, TLS, NoOpus bool }

// CodecsWithoutOpus is a list of codecs for an Asterisk without its Opus
// module. An endpoint with nothing but Opus takes the codecs every phone
// has instead, so its calls (emergency calls too) keep their audio.
func CodecsWithoutOpus(codecs []string) []string {
	out := slices.DeleteFunc(slices.Clone(codecs), func(c string) bool { return c == "opus" })
	if len(out) == 0 && len(codecs) > 0 {
		return []string{"g722", "alaw", "ulaw"}
	}
	return out
}

// WithoutOpus is cfg with CodecsWithoutOpus on every device, trunk and
// guest.
func WithoutOpus(cfg Config) Config {
	cfg.NoOpus = true
	cfg.Devices, cfg.Trunks = slices.Clone(cfg.Devices), slices.Clone(cfg.Trunks)
	for i := range cfg.Devices {
		cfg.Devices[i].Codecs = CodecsWithoutOpus(cfg.Devices[i].Codecs)
	}
	for i := range cfg.Trunks {
		cfg.Trunks[i].Codecs = CodecsWithoutOpus(cfg.Trunks[i].Codecs)
	}
	return cfg
}

// Offers is what the system's listeners offer.
func (s System) Offers() Offer {
	return Offer{UDP: s.UDP.Enabled, TCP: s.TCP.Enabled, TLS: s.TLS.Enabled}
}

// DeviceTransport is the transport a device set to t runs on: t while the
// server offers it, else UDP, else TCP. A device set to TLS runs on UDP
// while SIP over TLS is off (no certificate for Asterisk yet), and its
// phone's file says the same (mediaconf.DeviceEndpoint); the setting
// itself stays (#2573). WebSocket and a transport nothing can replace
// stay t.
func (o Offer) DeviceTransport(t Transport) Transport {
	switch t {
	case TransportUDP:
		if o.UDP {
			return t
		}
	case TransportTCP:
		if o.TCP {
			return t
		}
	case TransportTLS:
		if o.TLS {
			return t
		}
	default:
		return t
	}
	switch {
	case o.UDP:
		return TransportUDP
	case o.TCP:
		return TransportTCP
	}
	return t
}

// ReachesIPv6 reports whether requests on the transport can go to an IPv6
// address: the IPv6 transports exist (IPv6Address), or the transport's
// listener is bound to an IPv6 address itself.
func (s System) ReachesIPv6(t Transport) bool {
	if s.IPv6Address != "" {
		return true
	}
	l := s.UDP
	switch t {
	case TransportTCP:
		l = s.TCP
	case TransportTLS:
		l = s.TLS
	}
	ip, err := netip.ParseAddr(l.Address)
	return err == nil && ip.Is6() && !ip.Is4In6()
}
