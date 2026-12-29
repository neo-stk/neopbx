package provisioning

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"unicode"
)

// Profile is what a phone should do, without any vendor's names. Build
// fills it; a Driver writes it into the vendor's files.
type Profile struct {
	// MAC is the phone's MAC address: 12 lowercase hex digits.
	MAC string
	// Model is the catalog id of the phone's model ("yealink-t54w").
	Model string

	// Lines are the SIP accounts, line 1 first.
	Lines []Line
	// Server is where the lines register.
	Server Server
	// Codecs in order of preference, by their generic names (Codec*).
	// They are the device's endpoint's; the driver leaves out the ones the
	// model lacks, with a warning.
	Codecs []string

	// TimeZone is an IANA zone ("Europe/Berlin").
	TimeZone string
	// NTPServers are host names or addresses, the first preferred.
	NTPServers []string
	// NTPIntervalSeconds is how often the phone asks the time server.
	NTPIntervalSeconds int
	// Language is the phone's display language, a code of the console's
	// languages ("de").
	Language string
	// Country is an ISO 3166 code ("DE"); it picks the call progress tones.
	Country string

	// AdminPassword protects the phone's own web interface and its admin
	// menu. The server makes one per phone.
	AdminPassword string

	// Keys are the programmable keys, on the phone and on its expansion
	// modules.
	Keys []Key
	// Phonebook is the remote phone book, nil for none: the file then
	// switches it off, so a phone does not keep one removed here.
	Phonebook *Phonebook
	// Firmware is the firmware the phone should run, nil to leave it.
	Firmware *Firmware
	// Syslog sends the phone's log to a server, nil for none: the file then
	// switches it off, so a phone does not keep one removed here.
	Syslog *Syslog
	// SyslogUnresolved says the log server's name has no address just now:
	// Syslog is nil and the file says nothing, so the phone keeps its own.
	SyslogUnresolved bool
	// Network holds VLAN and LLDP.
	Network Network
	// Paging are the multicast paging groups the phone listens to.
	Paging []PagingGroup
	// KeyTransfer is what a BLF or speed dial key does during a call:
	// KeyTransferBlind, KeyTransferAttended, or "" to leave it to the phone.
	KeyTransfer string
	// Shared says people take turns at the phone (hot desking): it keeps no
	// list of calls, where the model's file can say so, and every key of
	// every expansion module is written, so nothing of the person before is
	// left on it (#454).
	Shared bool
	// DoorCode is the code a door station opens on during a call, "" to
	// leave what is set on the station.
	DoorCode string
	// DNDOn and DNDOff are what the phone's own do not disturb button dials, so
	// that it sets the person's status, both "" for nothing.
	DNDOn, DNDOff string
	// GoneIPUIs are handsets a multi-cell manager took in by an earlier file
	// and is to drop.
	GoneIPUIs []string
	// LeftOut are the settings the server's rules took out.
	LeftOut []LeftOut

	// ProvisioningURL is where the phone fetches its files from now on:
	// its own URL with the token.
	ProvisioningURL string
	// ResyncMinutes makes the phone fetch its files again at this
	// interval; 0 turns it off. Resync over SIP NOTIFY works either way.
	ResyncMinutes int
}

// Line is one SIP account of a phone.
type Line struct {
	// Label is what the phone shows for the line.
	Label string
	// DisplayName is the caller name the phone sends.
	DisplayName string
	// User is the SIP user name and the authentication name: the device's
	// endpoint, dev-<id> (decision P8).
	User string
	// Password is the device's SIP password.
	Password string
	// Extension is the user's internal number, for display and for the
	// voicemail key.
	Extension string
	// VoicemailNumber is what the phone dials for voicemail, "" for none.
	VoicemailNumber string
	// AutoAnswer answers every call at once: door phones, paging stations.
	AutoAnswer bool
	// Handset is the DECT handset the line rings on, from 1; 0 on a
	// phone that is no DECT base.
	Handset int
	// IPUI is the handset's DECT hardware ID on a base that takes handsets
	// in by it (Model.BindsHandsets), "" while it is not known.
	IPUI string
	// Media is what the endpoint of a handset's own device does where it
	// differs from the base's Server and Codecs; nil takes those.
	Media *LineMedia
}

// LineMedia are the SIP and media settings of one line.
type LineMedia struct {
	Port            int
	Transport, SRTP string
	Codecs          []string
}

// ForLine is the profile with the line's own media settings in Server and
// Codecs, for a driver that writes them per account.
func (p *Profile) ForLine(l Line) *Profile {
	if l.Media == nil {
		return p
	}
	q := *p
	q.Server.Port, q.Server.Transport, q.Server.SRTP = l.Media.Port, l.Media.Transport, l.Media.SRTP
	q.Codecs = l.Media.Codecs
	return &q
}

// Transports a line can use.
const (
	TransportUDP = "udp"
	TransportTCP = "tcp"
	TransportTLS = "tls"
)

// SRTP modes.
const (
	SRTPOff      = "off"
	SRTPOptional = "optional"
	SRTPRequired = "required"
)

// Server is the SIP server as the phone sees it.
type Server struct {
	// Host is the server's DNS name or address.
	Host string
	// Port is the SIP port of Transport.
	Port int
	// Transport is TransportUDP, TransportTCP or TransportTLS.
	Transport string
	// SRTP is SRTPOff, SRTPOptional or SRTPRequired. SRTP needs TLS: the
	// keys travel in the SDP (docs/asterisk-config.md).
	SRTP string
	// TLSMinVersion is "1.2" or "1.3".
	TLSMinVersion string
	// RegisterSeconds is the registration's expiry.
	RegisterSeconds int
}

// The generic codec names.
const (
	CodecOpus = "opus"
	CodecG722 = "g722"
	CodecPCMA = "pcma"
	CodecPCMU = "pcmu"
	CodecG729 = "g729"
	// CodecGSM is a codec an endpoint may take and no model has.
	CodecGSM = "gsm"
)

// DefaultCodecs are the codecs of a phone whose device names none.
var DefaultCodecs = []string{CodecG722, CodecPCMA, CodecPCMU}

// KnownCodecs are the codec names a profile may use.
var KnownCodecs = []string{CodecOpus, CodecG722, CodecPCMA, CodecPCMU, CodecG729, CodecGSM}

// KeyKind is what a programmable key does.
type KeyKind string

// The key kinds. Value is the extension or number the key works on.
const (
	// KeyLine is a line key of Line.
	KeyLine KeyKind = "line"
	// KeyBLF shows another extension's state and calls or picks it up.
	KeyBLF KeyKind = "blf"
	// KeySpeedDial dials Value.
	KeySpeedDial KeyKind = "speed_dial"
	// KeyDTMF sends Value as DTMF during a call: a door opener code.
	KeyDTMF KeyKind = "dtmf"
	// KeyIntercom calls Value so that it answers by itself.
	KeyIntercom KeyKind = "intercom"
	// KeyVoicemail dials the line's voicemail number.
	KeyVoicemail KeyKind = "voicemail"
	// KeyPark parks the call; Value is the park number.
	KeyPark KeyKind = "park"
	// KeyNone empties the key.
	KeyNone KeyKind = "none"
)

// KeyKinds are the kinds a key may have.
var KeyKinds = []KeyKind{KeyLine, KeyBLF, KeySpeedDial, KeyDTMF, KeyIntercom, KeyVoicemail, KeyPark, KeyNone}

// Key is one programmable key.
type Key struct {
	// Index counts from 1: the phone's own keys first, then the keys of
	// expansion module 1, module 2, and so on (Model.KeyCapacity).
	Index int     `json:"index"`
	Kind  KeyKind `json:"kind"`
	// Value is the extension, number or digits; empty for line,
	// voicemail and none.
	Value string `json:"value"`
	// Label is shown next to the key; empty lets the phone choose.
	Label string `json:"label"`
	// Line is the account the key uses, from 1. 0 means line 1.
	Line int `json:"line"`
}

// Phonebook is a remote phone book the phone loads.
type Phonebook struct {
	Name           string
	URL            string
	RefreshSeconds int
	// Own is the server's phonebook (Service.phonebook).
	Own bool
}

// Firmware is the firmware the phone should run.
type Firmware struct {
	// URL is the firmware image.
	URL string
	// Version is the version of the image; the phone skips an image of
	// the version it runs.
	Version string
}

// SyslogOff reports whether the file switches the phone's log server off.
func (p *Profile) SyslogOff() bool { return p.Syslog == nil && !p.SyslogUnresolved }

// Syslog is a log server.
type Syslog struct {
	Host string
	// Port is the server's port, 514 by default.
	Port int
	// Transport is udp, tcp or tls.
	Transport string
	// Level is the lowest severity sent, 0 (emergency) to 7 (debug), as
	// in RFC 5424.
	Level int
}

// Network holds the phone's VLAN and LLDP.
type Network struct {
	// VLANID tags the phone's traffic, 0 for none.
	VLANID int
	// VLANPriority is the 802.1p priority, 0 to 7.
	VLANPriority int
	// LLDP lets the phone learn its VLAN from the switch.
	LLDP bool
}

// PagingGroup is a multicast address the phone plays.
type PagingGroup struct {
	// Address is an IPv4 multicast address with a port: 239.1.1.1:5000.
	Address string
	Label   string
}

// ErrInvalid wraps every error of Validate.
var ErrInvalid = errors.New("provisioning: invalid profile")

// FieldError names the field of a profile that does not fit.
type FieldError struct {
	Field  string
	Reason string
}

func (e *FieldError) Error() string { return e.Field + ": " + e.Reason }

func (e *FieldError) Unwrap() error { return ErrInvalid }

func invalid(field, format string, args ...any) error {
	return &FieldError{Field: field, Reason: fmt.Sprintf(format, args...)}
}

var (
	// ipuiPattern: "String within 10 characters (only contain numbers and
	// letters)" (Yealink, handset.X.ipui); NeoPBX keeps upper case
	ipuiPattern = regexp.MustCompile(`^[0-9A-Z]{10}$`)
	macPattern  = regexp.MustCompile(`^[0-9a-f]{12}$`)
	userPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	// dialPattern is what a key or voicemail number may hold: digits, *, #
	// and + first.
	dialPattern = regexp.MustCompile(`^\+?[0-9*#]{1,32}$`)
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
	zonePattern = regexp.MustCompile(`^[A-Za-z_]+(/[A-Za-z0-9_+-]+){0,2}$`)
)

// NormalizeMAC returns a MAC address as 12 lowercase hex digits. It takes
// the forms people type: with colons, dashes or dots, in either case.
func NormalizeMAC(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer(":", "", "-", "", ".", "").Replace(s)
	if !macPattern.MatchString(s) || s == "000000000000" || s == "ffffffffffff" {
		return "", false
	}
	return s, true
}

// FormatMAC writes a MAC address with colons: 00:15:65:aa:bb:cc.
func FormatMAC(mac string) string {
	var b strings.Builder
	for i := 0; i < len(mac); i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(mac[i : i+2])
	}
	return b.String()
}

// checkText refuses text a configuration file cannot carry unchanged:
// control characters (line breaks end a Yealink line, and no format
// takes them), white space at either end, and more than max bytes.
func checkText(field, s string, max int) error {
	if len(s) > max {
		return invalid(field, "longer than %d bytes", max)
	}
	if strings.TrimSpace(s) != s {
		return invalid(field, "starts or ends with white space")
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == unicode.ReplacementChar || r == ' ' || r == ' ' {
			return invalid(field, "holds a control character")
		}
	}
	return nil
}

func checkHost(field, s string) error {
	if s == "" {
		return invalid(field, "is empty")
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return nil
	}
	if len(s) > 253 || !hostPattern.MatchString(s) {
		return invalid(field, "is not a host name or an address")
	}
	return nil
}

// checkURL takes an absolute http or https URL without spaces, quotes or
// control characters.
func checkURL(field, s string, max int) error {
	if err := checkText(field, s, max); err != nil {
		return err
	}
	if !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
		return invalid(field, "is not an http or https address")
	}
	if strings.ContainsAny(s, " \"'<>\\`") {
		return invalid(field, "holds a character an address cannot have")
	}
	return nil
}

// Validate checks every field. Every value that reaches a file passes
// through here first, so a driver may trust what it writes.
func (p *Profile) Validate() error {
	if !macPattern.MatchString(p.MAC) {
		return invalid("mac", "is not 12 lowercase hex digits")
	}
	if len(p.Lines) == 0 {
		return invalid("lines", "the phone has no line")
	}
	handsets := map[int]bool{}
	for i, l := range p.Lines {
		f := fmt.Sprintf("lines[%d]", i)
		if l.Handset < 0 || l.Handset > 0 && handsets[l.Handset] {
			return invalid(f+".handset", "is negative or taken by another line")
		}
		handsets[l.Handset] = l.Handset > 0
		if !userPattern.MatchString(l.User) {
			return invalid(f+".user", "is not a SIP user name NeoPBX makes")
		}
		if l.Password == "" {
			return invalid(f+".password", "is empty")
		}
		if l.IPUI != "" && !ipuiPattern.MatchString(l.IPUI) {
			return invalid(f+".ipui", "is not 10 letters and digits")
		}
		for _, t := range []struct {
			name, value string
			max         int
		}{{"label", l.Label, 64}, {"display_name", l.DisplayName, 64}, {"password", l.Password, 64}} {
			if err := checkText(f+"."+t.name, t.value, t.max); err != nil {
				return err
			}
		}
		if l.Extension != "" && !dialPattern.MatchString(l.Extension) {
			return invalid(f+".extension", "is not a number")
		}
		if l.VoicemailNumber != "" && !dialPattern.MatchString(l.VoicemailNumber) {
			return invalid(f+".voicemail_number", "is not a number")
		}
	}
	s := p.Server
	if err := checkHost("server.host", s.Host); err != nil {
		return err
	}
	if s.Port < 1 || s.Port > 65535 {
		return invalid("server.port", "is not a port")
	}
	switch s.Transport {
	case TransportUDP, TransportTCP, TransportTLS:
	default:
		return invalid("server.transport", "is not udp, tcp or tls")
	}
	switch s.SRTP {
	case SRTPOff:
	case SRTPOptional, SRTPRequired:
		if s.Transport != TransportTLS {
			return invalid("server.srtp", "needs TLS, the keys travel in the SDP")
		}
	default:
		return invalid("server.srtp", "is not off, optional or required")
	}
	for _, l := range p.Lines {
		if l.Media != nil {
			own := *p.ForLine(l)
			own.Lines = []Line{l}
			own.Lines[0].Media = nil
			if err := own.Validate(); err != nil {
				return err
			}
		}
	}
	if s.TLSMinVersion != "1.2" && s.TLSMinVersion != "1.3" {
		return invalid("server.tls_min_version", "is not 1.2 or 1.3")
	}
	if s.RegisterSeconds < 60 || s.RegisterSeconds > 86400 {
		return invalid("server.register_seconds", "is not between 60 and 86400")
	}
	if len(p.Codecs) == 0 {
		return invalid("codecs", "no codec is left")
	}
	seen := map[string]bool{}
	for _, c := range p.Codecs {
		if !contains(KnownCodecs, c) {
			return invalid("codecs", "%q is not a codec NeoPBX knows", c)
		}
		if seen[c] {
			return invalid("codecs", "%q is listed twice", c)
		}
		seen[c] = true
	}
	if p.TimeZone != "" && !zonePattern.MatchString(p.TimeZone) {
		return invalid("time_zone", "is not a time zone name")
	}
	for i, n := range p.NTPServers {
		if err := checkHost(fmt.Sprintf("ntp_servers[%d]", i), n); err != nil {
			return err
		}
	}
	if p.NTPIntervalSeconds != 0 && (p.NTPIntervalSeconds < 60 || p.NTPIntervalSeconds > 86400) {
		return invalid("ntp_interval_seconds", "is not between 60 and 86400")
	}
	if p.Language != "" && !regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`).MatchString(p.Language) {
		return invalid("language", "is not a language code")
	}
	if p.Country != "" && !regexp.MustCompile(`^[A-Z]{2}$`).MatchString(p.Country) {
		return invalid("country", "is not a country code")
	}
	if err := checkText("admin_password", p.AdminPassword, 32); err != nil {
		return err
	}
	// Yealink takes "<user>:<password>"; a colon or a space needs the
	// phone's web interface (Administrator's Guide V86.60,
	// static.security.user_password)
	if strings.ContainsAny(p.AdminPassword, ": ") {
		return invalid("admin_password", "holds a colon or a space")
	}
	if err := p.validateKeys(); err != nil {
		return err
	}
	if pb := p.Phonebook; pb != nil {
		if err := checkText("phonebook.name", pb.Name, 64); err != nil {
			return err
		}
		if err := checkURL("phonebook.url", pb.URL, 511); err != nil {
			return err
		}
		if pb.RefreshSeconds != 0 && (pb.RefreshSeconds < 3600 && !(pb.Own && pb.RefreshSeconds >= minPhonebookRefresh) || pb.RefreshSeconds > 1296000) {
			return invalid("phonebook.refresh_seconds", "is not between 3600 and 1296000")
		}
	}
	if fw := p.Firmware; fw != nil {
		if err := checkURL("firmware.url", fw.URL, 511); err != nil {
			return err
		}
		if err := checkText("firmware.version", fw.Version, 64); err != nil {
			return err
		}
	}
	if sl := p.Syslog; sl != nil {
		if err := checkHost("syslog.host", sl.Host); err != nil {
			return err
		}
		if sl.Port < 1 || sl.Port > 65535 {
			return invalid("syslog.port", "is not a port")
		}
		if sl.Transport != TransportUDP && sl.Transport != TransportTCP && sl.Transport != TransportTLS {
			return invalid("syslog.transport", "is not udp, tcp or tls")
		}
		if sl.Level < 0 || sl.Level > 7 {
			return invalid("syslog.level", "is not between 0 and 7")
		}
	}
	if n := p.Network; n.VLANID < 0 || n.VLANID > 4094 || n.VLANPriority < 0 || n.VLANPriority > 7 {
		return invalid("network", "the VLAN id is 1 to 4094 (0 for none), the priority 0 to 7")
	}
	for i, g := range p.Paging {
		f := fmt.Sprintf("paging[%d]", i)
		ap, err := netip.ParseAddrPort(g.Address)
		if err != nil || !ap.Addr().Is4() || !ap.Addr().IsMulticast() || ap.Port() == 0 {
			return invalid(f+".address", "is not an IPv4 multicast address with a port")
		}
		if err := checkText(f+".label", g.Label, 64); err != nil {
			return err
		}
	}
	if !validKeyTransfer(p.KeyTransfer) {
		return invalid("key_transfer", "is not blind or attended")
	}
	if p.ProvisioningURL != "" {
		if err := checkURL("provisioning_url", p.ProvisioningURL, 511); err != nil {
			return err
		}
	}
	if p.ResyncMinutes < 0 || p.ResyncMinutes > 43200 {
		return invalid("resync_minutes", "is not between 0 and 43200")
	}
	return nil
}

func (p *Profile) validateKeys() error {
	seen := map[int]bool{}
	for i, k := range p.Keys {
		f := fmt.Sprintf("keys[%d]", i)
		if k.Index < 1 {
			return invalid(f+".index", "counts from 1")
		}
		if seen[k.Index] {
			return invalid(f+".index", "key %d is listed twice", k.Index)
		}
		seen[k.Index] = true
		if k.Line < 0 || k.Line > len(p.Lines) {
			return invalid(f+".line", "the phone has no line %d", k.Line)
		}
		if err := checkText(f+".label", k.Label, 32); err != nil {
			return err
		}
		switch k.Kind {
		case KeyLine, KeyVoicemail, KeyNone:
			if k.Value != "" {
				return invalid(f+".value", "a %s key takes no value", k.Kind)
			}
		case KeyBLF, KeySpeedDial, KeyDTMF, KeyIntercom, KeyPark:
			if !dialPattern.MatchString(k.Value) {
				return invalid(f+".value", "is not a number")
			}
		default:
			return invalid(f+".kind", "%q is not a key kind", k.Kind)
		}
	}
	return nil
}

func contains[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
