package astconf

import (
	"fmt"
	"net"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// FieldError is one problem with one field of a Config.
type FieldError struct {
	// Field names the field, such as "devices[2].display_name".
	Field   string
	Problem string
}

func (e FieldError) Error() string { return e.Field + ": " + e.Problem }

// ValidationError lists every problem Validate found.
type ValidationError []FieldError

func (v ValidationError) Error() string {
	parts := make([]string, len(v))
	for i, e := range v {
		parts[i] = e.Error()
	}
	return "asterisk config: " + strings.Join(parts, "; ")
}

// reCipherList is a list of OpenSSL cipher names.
// The number plan of the failsafe's blocks (CallerBlocks)
var (
	reBlockCountry = regexp.MustCompile(`^[1-9][0-9]{0,2}$`)
	reBlockPrefix  = regexp.MustCompile(`^[0-9]{0,4}$`)
)

var reCipherList = regexp.MustCompile(`^[A-Za-z0-9_+!:-]+(,[A-Za-z0-9_+!:-]+)*$`)

var (
	reCertID    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reID        = regexp.MustCompile(`^[a-z0-9]{1,40}$`)
	reExtension = regexp.MustCompile(`^[0-9]{1,20}$`)
	// reHintExtension is a hint's extension: an extension's number, or a
	// dial code of digits and stars such as a queue login key's *64801*201
	reHintExtension   = regexp.MustCompile(`^[0-9*]{1,32}$`)
	reHintState       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	reNumber          = regexp.MustCompile(`^\+?[0-9]{1,20}$`)
	reFailsafeMark    = regexp.MustCompile(`^[0-9]{10,32}$`)
	reEmergencyNumber = regexp.MustCompile(`^[0-9]{1,15}$`)
	reEmergencyAlias  = regexp.MustCompile(`^\+?[0-9]{1,15}$`)
	reCountry         = regexp.MustCompile(`^[A-Z]{2}$`)
	reModule          = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
	reMOHName         = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	rePath            = regexp.MustCompile(`^/[A-Za-z0-9._/@+-]{0,254}$`)
	reSystemUser      = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	reHostLabel       = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	reURIUser         = regexp.MustCompile(`^[A-Za-z0-9._~+-]{1,64}$`)
	reAuthUser        = regexp.MustCompile(`^[A-Za-z0-9._~+@-]{1,128}$`)
	reMailbox         = regexp.MustCompile(`^[0-9]{1,20}@` + MailboxContext + `$`)
	reToken           = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	reRevision        = regexp.MustCompile(`^[0-9a-f]{8,64}$`)
	reUserAgent       = regexp.MustCompile(`^[A-Za-z0-9._/()-]([A-Za-z0-9._/() -]{0,62}[A-Za-z0-9._/()-])?$`)
)

// knownCodecs are the codec names Asterisk's "allow" option accepts that
// NeoPBX offers.
var knownCodecs = map[string]bool{
	"opus": true, "g722": true, "alaw": true, "ulaw": true, "gsm": true,
	"g729": true, "ilbc": true, "speex": true, "speex16": true, "g726": true,
	"slin": true, "slin16": true,
	"h264": true, "vp8": true, "vp9": true, "h263": true, "h263p": true,
}

const (
	minDevicePasswordLen = 12
	minARIPasswordLen    = 16
	maxPasswordLen       = 128
	maxDisplayNameLen    = 80
	// MaxRingDevices is how many devices the inbound fallback rings and a
	// hint follows. Each is one dialplan line, and Asterisk skips a line
	// longer than 8190 bytes; 100 devices with the longest ids make about
	// 5100.
	MaxRingDevices = 100
)

type checker struct {
	errs ValidationError
}

func (c *checker) add(field, format string, args ...any) {
	c.errs = append(c.errs, FieldError{Field: field, Problem: fmt.Sprintf(format, args...)})
}

// reSoundFile is a sound file the failsafe plays: an absolute path that
// the dialplan's Playback takes as it is (no comma, ampersand, bracket or
// space).
var reSoundFile = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)

// MaxFailsafeSounds bounds the files of one failsafe prompt.
const MaxFailsafeSounds = 20

// FailsafeSoundOK says whether the failsafe can play a sound file at path
// (FailsafeSounds): Validate refuses the configuration with one it cannot,
// so whoever fills the sounds leaves such a prompt out first.
func FailsafeSoundOK(path string) bool {
	return reSoundFile.MatchString(path) && !strings.Contains(path, "..")
}

// Validate checks every field of the config. Render refuses a config that
// does not pass. The store can call it before saving, so a person sees the
// problem where they made it.
func Validate(cfg Config) error {
	c := &checker{}
	c.system(cfg.System)
	c.acl(cfg.ACL, cfg.System.HTTP)
	c.requestLimit(cfg.RequestLimit)
	c.blocked(cfg.Blocked, cfg.System.HTTP)
	c.guests(cfg.Guests)

	moh := map[string]bool{}
	for i, m := range cfg.MusicOnHold {
		f := fmt.Sprintf("music_on_hold[%d]", i)
		if !reMOHName.MatchString(m.Name) || m.Name == "general" {
			c.add(f+".name", "must be lowercase letters, digits, - and _, and not \"general\"")
		} else if moh[m.Name] {
			c.add(f+".name", "%q is used twice", m.Name)
		}
		moh[m.Name] = true
		c.path(f+".directory", m.Directory, true)
		if m.Sort != "" && m.Sort != "random" && m.Sort != "alpha" {
			c.add(f+".sort", "must be random or alpha")
		}
		if m.Revision != "" && !reRevision.MatchString(m.Revision) {
			c.add(f+".revision", "must be 8 to 64 lowercase hex digits")
		}
	}
	if !moh["default"] {
		c.add("music_on_hold", "needs a class named \"default\"")
	}

	devices := map[string]bool{}
	for i, d := range cfg.Devices {
		f := fmt.Sprintf("devices[%d]", i)
		if !reID.MatchString(d.ID) {
			c.add(f+".id", "must be 1 to 40 lowercase letters and digits")
		} else if devices[d.ID] {
			c.add(f+".id", "%q is used twice", d.ID)
		}
		devices[d.ID] = true
		if !reExtension.MatchString(d.Extension) {
			c.add(f+".extension", "must be 1 to 20 digits")
		}
		c.displayName(f+".display_name", d.DisplayName)
		c.password(f+".password", d.Password, minDevicePasswordLen)
		c.transport(f+".transport", d.Transport, cfg.System, true)
		if d.WebRTC != (d.Transport == TransportWS) {
			c.add(f+".webrtc", "WebRTC devices use the ws transport, and only they do")
		}
		if d.SRTP && d.WebRTC {
			c.add(f+".srtp", "WebRTC devices always encrypt with DTLS; SDES-SRTP does not apply")
		} else if d.SRTP && d.Transport != TransportTLS {
			c.add(f+".srtp", "needs the tls transport, because the keys travel in the SDP")
		}
		if d.SRTPOptional && d.WebRTC {
			c.add(f+".srtp_optional", "WebRTC devices always encrypt with DTLS; SDES-SRTP does not apply")
		} else if d.SRTPOptional && d.Transport != TransportTLS {
			c.add(f+".srtp_optional", "needs the tls transport, because the keys travel in the SDP")
		}
		if d.SRTPOptional && d.SRTP {
			c.add(f+".srtp_optional", "SRTP is either required or optional")
		}
		if d.DTMF != "" && !dtmfModes[d.DTMF] {
			c.add(f+".dtmf", "must be rfc4733, inband, info, auto or auto_info")
		} else if d.WebRTC && d.DTMF != "" && d.DTMF != "rfc4733" {
			c.add(f+".dtmf", "WebRTC devices send DTMF as rfc4733")
		}
		if d.WebRTC && (d.NATOff || d.ICE) {
			c.add(f+".nat_off", "WebRTC devices always use ICE and the NAT helpers do not apply")
		}
		c.codecs(f+".codecs", d.Codecs)
		if d.MaxContacts < 0 || d.MaxContacts > 10 {
			c.add(f+".max_contacts", "must be 0 to 10")
		}
		if d.Mailbox != "" && !reMailbox.MatchString(d.Mailbox) {
			c.add(f+".mailbox", "must be <extension>@%s", MailboxContext)
		}
		if d.MusicOnHold != "" && !moh[d.MusicOnHold] {
			c.add(f+".music_on_hold", "no class named %q", d.MusicOnHold)
		}
	}

	trunks := map[string]bool{}
	for i, t := range cfg.Trunks {
		f := fmt.Sprintf("trunks[%d]", i)
		if !reID.MatchString(t.ID) {
			c.add(f+".id", "must be 1 to 40 lowercase letters and digits")
		} else if trunks[t.ID] {
			c.add(f+".id", "%q is used twice", t.ID)
		}
		trunks[t.ID] = true
		switch t.Mode {
		case TrunkRegister:
			if t.Username == "" || t.Password == "" {
				c.add(f, "a registration trunk needs a username and a password")
			}
		case TrunkAddress:
		case TrunkPeer:
			// The other system registers with the endpoint's name and this
			// password, and is found by nothing else.
			if t.Password == "" {
				c.add(f+".password", "a peer trunk needs a password")
			} else if len(t.Password) < minDevicePasswordLen {
				c.add(f+".password", "a peer trunk's password needs at least %d characters", minDevicePasswordLen)
			}
			if t.Host != "" || len(t.Match) > 0 || t.OutboundProxy != "" || t.Username != "" || t.AuthUsername != "" || t.Realm != "" {
				c.add(f+".host", "a peer trunk has no host, match, proxy, username or realm: the other system registers")
			}
		default:
			c.add(f+".mode", "must be register, address or peer")
		}
		if t.Mode != TrunkPeer {
			c.host(f+".host", t.Host, true)
			c.trunkSource(f+".host", t.Host, cfg.System.HTTP)
		}
		if t.Port < 0 || t.Port > 65535 {
			c.add(f+".port", "must be 0 to 65535")
		}
		if t.Transport == TransportWS {
			c.add(f+".transport", "trunks use udp, tcp or tls")
		} else {
			c.transport(f+".transport", t.Transport, cfg.System, false)
		}
		if t.Username != "" && !reURIUser.MatchString(t.Username) {
			c.add(f+".username", "must be 1 to 64 of A-Z a-z 0-9 . _ ~ + -")
		}
		if t.Password != "" {
			c.password(f+".password", t.Password, 1)
		}
		if t.AuthUsername != "" && !reAuthUser.MatchString(t.AuthUsername) {
			c.add(f+".auth_username", "must be 1 to 128 of A-Z a-z 0-9 . _ ~ + - @")
		}
		if t.AuthUsername != "" && t.Password == "" {
			c.add(f+".auth_username", "needs a password")
		}
		if t.Mode == TrunkAddress && t.Password != "" && t.Username == "" && t.AuthUsername == "" {
			c.add(f+".username", "a password needs a username or an auth username")
		}
		if t.FromUser != "" && !reURIUser.MatchString(t.FromUser) {
			c.add(f+".from_user", "must be 1 to 64 of A-Z a-z 0-9 . _ ~ + -")
		}
		if t.FromDomain != "" {
			c.host(f+".from_domain", t.FromDomain, true)
		}
		if t.ContactUser != "" && !reURIUser.MatchString(t.ContactUser) {
			c.add(f+".contact_user", "must be 1 to 64 of A-Z a-z 0-9 . _ ~ + -")
		} else if t.ContactUser != "" && (strings.HasPrefix(t.ContactUser, "_") || specialExtensions[t.ContactUser] ||
			(cfg.Fax.Enabled && t.ContactUser == FaxDetectExtension) ||
			strings.Trim(t.ContactUser, "-") == "") {
			// Calls to the registered contact carry it as the extension,
			// and the trunks' context gets an entry for it: "_" would make
			// that a pattern, the special names would change what Asterisk
			// does on hangup or timeout, and dashes alone are no name.
			c.add(f+".contact_user", "must not start with _, be only dashes, or be one of a e h i o t T")
		}
		if t.BulkRegistration && t.Mode != TrunkRegister {
			c.add(f+".bulk_registration", "only a registration trunk registers")
		}
		if t.BulkRegistration && t.ContactUser != "" {
			c.add(f+".contact_user", "must be empty: a registration for a block of numbers has no user in its contact")
		}
		for j, m := range t.Match {
			field := fmt.Sprintf("%s.match[%d]", f, j)
			if _, err := netip.ParsePrefix(m); err != nil {
				c.host(field, m, true)
			}
			c.trunkSource(field, m, cfg.System.HTTP)
		}
		c.codecs(f+".codecs", t.Codecs)
		if t.SRTP && t.Transport != TransportTLS {
			c.add(f+".srtp", "needs the tls transport, because the keys travel in the SDP")
		}
		if t.SendsLocation && t.Transport != TransportTCP && t.Transport != TransportTLS {
			c.add(f+".sends_location", "needs the tcp or tls transport, because the call does not fit a UDP packet")
		}
		if t.SendsLocation && t.Mode == TrunkPeer {
			c.add(f+".sends_location", "is for a provider's line")
		}
		if t.RegistrationSeconds != 0 && (t.RegistrationSeconds < 60 || t.RegistrationSeconds > 86400) {
			c.add(f+".registration_seconds", "must be 0 or 60 to 86400")
		}
		if t.RegistrationSeconds != 0 && t.Mode != TrunkRegister {
			c.add(f+".registration_seconds", "only a registration trunk registers")
		}
		if t.OutboundProxy != "" {
			c.host(f+".outbound_proxy", t.OutboundProxy, true)
		}
		if t.IPVersion != IPAuto && t.IPVersion != IPv4 && t.IPVersion != IPv6 {
			c.add(f+".ip_version", "must be empty, ipv4 or ipv6")
		}
		if t.Mode != TrunkPeer && t.IPv6() {
			field := f + ".host"
			if t.OutboundProxy != "" {
				field = f + ".outbound_proxy"
			}
			if !cfg.System.ReachesIPv6(t.Transport) {
				c.add(field, "is reached over IPv6: turn on SIP over IPv6 for trunks to reach it")
			} else if ip, err := netip.ParseAddr(cfg.System.MediaAddress); err == nil && !ip.Is6() {
				c.add(field, "is reached over IPv6, but the media address binds audio to IPv4")
			}
		}
		if t.OutboundProxyPort < 0 || t.OutboundProxyPort > 65535 || (t.OutboundProxyPort != 0 && t.OutboundProxy == "") {
			c.add(f+".outbound_proxy_port", "must be 0 to 65535, and only with an outbound proxy")
		}
		if sec := t.Second; sec != nil {
			if t.Mode == TrunkPeer {
				c.add(f+".second.host", "a peer trunk has no second server: the other system registers")
			} else {
				c.host(f+".second.host", sec.Host, true)
				c.trunkSource(f+".second.host", sec.Host, cfg.System.HTTP)
			}
			if sec.Port < 0 || sec.Port > 65535 {
				c.add(f+".second.port", "must be 0 to 65535")
			}
			if sec.OutboundProxy != "" {
				c.host(f+".second.outbound_proxy", sec.OutboundProxy, true)
			}
			if sec.OutboundProxyPort < 0 || sec.OutboundProxyPort > 65535 || (sec.OutboundProxyPort != 0 && sec.OutboundProxy == "") {
				c.add(f+".second.outbound_proxy_port", "must be 0 to 65535, and only with an outbound proxy")
			}
		}
		if t.SecondRegisters && (t.Second == nil || t.Mode != TrunkRegister) {
			c.add(f+".second", "only a registration trunk with a second server registers there")
		}
		if t.ServerUser != "" && !reURIUser.MatchString(t.ServerUser) {
			c.add(f+".server_user", "must be 1 to 64 of A-Z a-z 0-9 . _ ~ + -")
		}
		if t.ClientDomain != "" {
			c.host(f+".client_domain", t.ClientDomain, true)
		}
		if t.ClientPort < 0 || t.ClientPort > 65535 {
			c.add(f+".client_port", "must be 0 to 65535")
		}
		if (t.ServerUser != "" || t.ClientDomain != "" || t.ClientPort != 0) && t.Mode != TrunkRegister {
			c.add(f+".client_domain", "only a registration trunk registers")
		}
		if t.Realm != "" {
			if t.Password == "" {
				c.add(f+".realm", "needs a password")
			}
			c.host(f+".realm", t.Realm, true)
		}
		if t.DTMF != "" && !dtmfModes[t.DTMF] {
			c.add(f+".dtmf", "must be rfc4733, inband, info, auto or auto_info")
		}
		if t.SRTPOptional && t.Transport != TransportTLS {
			c.add(f+".srtp_optional", "needs the tls transport, because the keys travel in the SDP")
		}
		if t.SRTPOptional && t.SRTP {
			c.add(f+".srtp_optional", "SRTP is either required or optional")
		}
		if t.SessionTimers != "" && !sessionTimerModes[t.SessionTimers] {
			c.add(f+".session_timers", "must be no, yes, required or always")
		}
		if t.SessionMinSeconds != 0 && (t.SessionMinSeconds < 90 || t.SessionMinSeconds > 86400) {
			c.add(f+".session_min_seconds", "must be 0 or 90 to 86400")
		}
		if t.SessionExpiresSeconds != 0 && (t.SessionExpiresSeconds < 90 || t.SessionExpiresSeconds > 86400 ||
			(t.SessionMinSeconds != 0 && t.SessionExpiresSeconds < t.SessionMinSeconds)) {
			c.add(f+".session_expires_seconds", "must be 0 or 90 to 86400, and not below the minimum")
		}
		if t.QualifySeconds < -1 || t.QualifySeconds > 3600 {
			c.add(f+".qualify_seconds", "must be -1, 0 or up to 3600")
		}
		if t.KeepAliveSeconds < 0 || t.KeepAliveSeconds > 3600 || (t.KeepAliveSeconds > 0 && t.KeepAliveSeconds < 10) {
			c.add(f+".keep_alive_seconds", "must be 0 or 10 to 3600")
		}
		dids := map[string]bool{}
		for j, n := range t.DIDs {
			if !reNumber.MatchString(n) {
				c.add(fmt.Sprintf("%s.dids[%d]", f, j), "must be digits with an optional leading +")
			} else if dids[n] {
				c.add(fmt.Sprintf("%s.dids[%d]", f, j), "%q is listed twice", n)
			}
			dids[n] = true
		}
	}

	e := cfg.Emergency
	if r := e.RingSeconds; r != 0 && (r < MinEmergencyRingSeconds || r > MaxEmergencyRingSeconds) {
		c.add("emergency.ring_seconds", "%d is not from %d to %d", r, MinEmergencyRingSeconds, MaxEmergencyRingSeconds)
	}
	for field, files := range map[string][]string{"emergency.sounds.refused": e.Sounds.Refused, "emergency.sounds.no_route": e.Sounds.NoRoute} {
		if len(files) > MaxFailsafeSounds {
			c.add(field, "names at most %d files", MaxFailsafeSounds)
		}
		for i, f := range files {
			if !FailsafeSoundOK(f) {
				c.add(fmt.Sprintf("%s[%d]", field, i), "must be an absolute path of A-Z a-z 0-9 . _ / -")
			}
		}
	}
	for i, country := range e.Countries {
		if emergencyPlan(country) == nil {
			c.add(fmt.Sprintf("emergency.countries[%d]", i), "no number plan with emergency numbers for %q", country)
		}
	}
	for i, n := range e.Numbers {
		if !reEmergencyNumber.MatchString(n) {
			c.add(fmt.Sprintf("emergency.numbers[%d]", i), "must be 1 to 15 digits")
		}
	}
	routes := len(e.Route) > 0
	checkRoute(c, "emergency.route", e.Route, trunks, cfg.Trunks)
	for i, d := range cfg.Devices {
		routes = routes || len(d.EmergencyRoute) > 0
		checkRoute(c, fmt.Sprintf("devices[%d].emergency_route", i), d.EmergencyRoute, trunks, cfg.Trunks)
		if d.EmergencyCountry != "" && !reCountry.MatchString(d.EmergencyCountry) {
			c.add(fmt.Sprintf("devices[%d].emergency_country", i), "must be two capital letters")
		}
	}
	if routes && len(emergencyNumberSet(e)) == 0 {
		c.add("emergency.countries", "an emergency route needs at least one country or number")
	}
	for _, a := range sortedKeys(e.Aliases) {
		n := e.Aliases[a]
		if !reEmergencyAlias.MatchString(a) || !reEmergencyNumber.MatchString(n) {
			c.add("emergency.aliases", "%q must be 1 to 15 digits with an optional leading +, %q 1 to 15 digits", a, n)
		}
	}

	fb := cfg.InboundFallback
	seen := map[string]bool{}
	for i, id := range fb.DeviceIDs {
		f := fmt.Sprintf("inbound_fallback.device_ids[%d]", i)
		if !devices[id] {
			c.add(f, "no device %q", id)
		} else if seen[id] {
			c.add(f, "%q is listed twice", id)
		}
		seen[id] = true
	}
	if len(fb.DeviceIDs) > MaxRingDevices {
		c.add("inbound_fallback.device_ids", "rings at most %d devices", MaxRingDevices)
	}
	// The patterns and prefixes go into the dialplan's regular
	// expressions and comparisons: digits and the pattern's + and * only
	bl := fb.Blocks
	for i, p := range bl.Patterns {
		if !numbering.ValidPattern(p) || p == "*" {
			c.add(fmt.Sprintf("inbound_fallback.blocks.patterns[%d]", i), "%q is no block pattern", p)
		}
	}
	if len(bl.Patterns) > 0 {
		if !reBlockCountry.MatchString(bl.CountryCode) {
			c.add("inbound_fallback.blocks.country_code", "%q must be 1 to 3 digits", bl.CountryCode)
		}
		if !reBlockPrefix.MatchString(bl.InternationalPrefix) || bl.InternationalPrefix == "" {
			c.add("inbound_fallback.blocks.international_prefix", "%q must be 1 to 4 digits", bl.InternationalPrefix)
		}
		if !reBlockPrefix.MatchString(bl.NationalPrefix) {
			c.add("inbound_fallback.blocks.national_prefix", "%q must be up to 4 digits", bl.NationalPrefix)
		}
		if bl.NationalWithoutPrefix < 0 || bl.NationalWithoutPrefix > 15 {
			c.add("inbound_fallback.blocks.national_without_prefix", "must be 0 to 15 digits")
		}
	}
	for i, id := range bl.TrunksWithoutPlus {
		if !slices.ContainsFunc(cfg.Trunks, func(t Trunk) bool { return t.ID == id }) {
			c.add(fmt.Sprintf("inbound_fallback.blocks.trunks_without_plus[%d]", i), "no trunk %q", id)
		}
	}
	if fb.Number != "" {
		for _, t := range cfg.Trunks {
			for _, did := range t.DIDs {
				if sameNumber(fb.Number, did) {
					// The provider sends the call back here, and the
					// failsafe dials out again, until the channels run out.
					c.add("inbound_fallback.number", "is %s's own number %s; the call would come back here", TrunkEndpoint(t.ID), did)
				}
			}
		}
	}
	if (fb.Number == "") != (fb.TrunkID == "") {
		c.add("inbound_fallback", "number and trunk_id go together")
	}
	if fb.Number != "" && !reFailsafeMark.MatchString(fb.Mark) {
		c.add("inbound_fallback.mark", "must be 10 to 32 digits")
	}
	if fb.Number != "" && !reNumber.MatchString(fb.Number) {
		c.add("inbound_fallback.number", "must be digits with an optional leading +")
	}
	if fb.TrunkID != "" && !trunks[fb.TrunkID] {
		c.add("inbound_fallback.trunk_id", "no trunk %q", fb.TrunkID)
	}
	if fb.RingSeconds < 0 || fb.RingSeconds > 600 {
		c.add("inbound_fallback.ring_seconds", "must be 0 to 600")
	}

	scopes := map[string]bool{}
	for i, s := range cfg.SubscribeScopes {
		f := fmt.Sprintf("subscribe_scopes[%d]", i)
		if !reID.MatchString(s.ID) {
			c.add(f+".id", "must be 1 to 40 lowercase letters and digits")
		} else if scopes[s.ID] {
			c.add(f+".id", "%q is used twice", s.ID)
		}
		scopes[s.ID] = true
		seen := map[string]bool{}
		for j, d := range s.Departments {
			if !reID.MatchString(d) {
				c.add(fmt.Sprintf("%s.departments[%d]", f, j), "must be 1 to 40 lowercase letters and digits")
			} else if seen[d] {
				c.add(fmt.Sprintf("%s.departments[%d]", f, j), "%q is listed twice", d)
			}
			seen[d] = true
		}
	}
	for i, d := range cfg.Devices {
		if d.SubscribeScope != "" && !scopes[d.SubscribeScope] {
			c.add(fmt.Sprintf("devices[%d].subscribe_scope", i), "no subscribe scope %q", d.SubscribeScope)
		}
	}

	hints := map[string]bool{}
	for i, h := range cfg.Hints {
		f := fmt.Sprintf("hints[%d]", i)
		if h.Department != "" && !reID.MatchString(h.Department) {
			c.add(f+".department", "must be 1 to 40 lowercase letters and digits")
		}
		if !reHintExtension.MatchString(h.Extension) || !strings.ContainsAny(h.Extension, "0123456789") {
			c.add(f+".extension", "must be 1 to 32 digits and stars")
		} else if hints[h.Extension] {
			c.add(f+".extension", "%q has two hints", h.Extension)
		}
		hints[h.Extension] = true
		if h.State != "" && !reHintState.MatchString(h.State) {
			c.add(f+".state", "must be 1 to 64 lowercase letters, digits and dashes")
		}
		if len(h.DeviceIDs) == 0 && !h.CustomState && h.State == "" {
			c.add(f+".device_ids", "needs at least one device or the custom state")
		} else if len(h.DeviceIDs) > MaxRingDevices {
			c.add(f+".device_ids", "follows at most %d devices", MaxRingDevices)
		}
		seen := map[string]bool{}
		for j, id := range h.DeviceIDs {
			if !devices[id] {
				c.add(fmt.Sprintf("%s.device_ids[%d]", f, j), "no device %q", id)
			} else if seen[id] {
				c.add(fmt.Sprintf("%s.device_ids[%d]", f, j), "%q is listed twice", id)
			}
			seen[id] = true
		}
	}

	for i, b := range cfg.BridgeHints {
		f := fmt.Sprintf("bridge_hints[%d]", i)
		if !reID.MatchString(b.TrunkID) || b.Department != "" && !reID.MatchString(b.Department) {
			c.add(f, "the trunk and the department must be 1 to 40 lowercase letters and digits")
		}
		if !reBlockPrefix.MatchString(b.Prefix) || b.Prefix == "" {
			c.add(f+".prefix", "must be 1 to 4 digits")
		}
		if len(b.Prepend) > 20 || strings.Trim(b.Prepend, "0123456789") != "" {
			c.add(f+".prepend", "must be at most 20 digits")
		}
	}

	modules := map[string]bool{}
	for i, m := range cfg.Modules {
		name := strings.TrimSuffix(m, ".so")
		if !reModule.MatchString(name) {
			c.add(fmt.Sprintf("modules[%d]", i), "%q is not a module name", m)
		} else if modules[name] {
			c.add(fmt.Sprintf("modules[%d]", i), "%q is listed twice", m)
		}
		modules[name] = true
	}
	for _, m := range requiredModules(cfg) {
		if !modules[m] {
			c.add("modules", "%s is needed by the generated files but not listed", m)
		}
	}

	if len(c.errs) > 0 {
		return c.errs
	}
	return nil
}

func (c *checker) system(s System) {
	d := s.Directories
	for _, p := range []struct{ field, value string }{
		{"config", d.Config}, {"modules", d.Modules}, {"var_lib", d.VarLib}, {"db", d.DB},
		{"keys", d.Keys}, {"data", d.Data}, {"agi", d.AGI}, {"spool", d.Spool},
		{"run", d.Run}, {"log", d.Log}, {"sbin", d.Sbin}, {"cache", d.Cache},
	} {
		c.path("system.directories."+p.field, p.value, false)
	}
	if s.ControlSocket != "" && (!reToken.MatchString(s.ControlSocket) || strings.Trim(s.ControlSocket, ".") == "") {
		c.add("system.control_socket", "must be a file name of 1 to 64 of A-Z a-z 0-9 . _ -")
	}
	if s.RunUser != "" && !reSystemUser.MatchString(s.RunUser) {
		c.add("system.run_user", "is not a system user name")
	}
	if s.RunGroup != "" && !reSystemUser.MatchString(s.RunGroup) {
		c.add("system.run_group", "is not a system group name")
	}

	c.listener("system.udp", s.UDP)
	c.listener("system.tcp", s.TCP)
	c.listener("system.tls", s.TLS)
	if s.IPv6Address != "" {
		if ip, err := netip.ParseAddr(s.IPv6Address); err != nil || !ip.Is6() || ip.Is4In6() || ip.Zone() != "" {
			c.add("system.ipv6_address", "must be an IPv6 address")
		}
	}
	if s.TCP.Enabled && s.TLS.Enabled && s.TCP.Port == s.TLS.Port && sameBind(s.TCP.Address, s.TLS.Address) {
		c.add("system.tls.port", "TCP already listens on %d", s.TLS.Port)
	}
	if s.TLS.Enabled {
		if s.TLSCertFile == "" || s.TLSKeyFile == "" {
			c.add("system.tls", "needs a certificate file and a key file")
		}
	}
	c.path("system.tls_cert_file", s.TLSCertFile, false)
	c.path("system.tls_key_file", s.TLSKeyFile, false)
	c.path("system.tls_ca_file", s.TLSCAFile, false)
	if s.TLSCertID != "" && !reCertID.MatchString(s.TLSCertID) {
		c.add("system.tls_cert_id", "must be a SHA-256 in lowercase hex")
	}

	if s.MediaAddress != "" {
		if ip, err := netip.ParseAddr(s.MediaAddress); err != nil || ip.Zone() != "" || ip.IsUnspecified() {
			c.add("system.media_address", "must be one IP address")
		} else if s.IPv6Address != "" {
			c.add("system.ipv6_address", "must be empty with a media address: the server listens on that address only")
		}
	}
	if s.TLSCiphers != "" && !reCipherList.MatchString(s.TLSCiphers) {
		c.add("system.tls_ciphers", "must be OpenSSL cipher names, comma separated")
	}
	if s.RTPPortStart < 1024 || s.RTPPortEnd > 65535 || s.RTPPortStart >= s.RTPPortEnd {
		c.add("system.rtp_port_start", "the RTP range must lie in 1024 to 65535 with start below end")
	}
	if s.STUNServer != "" {
		host, port, err := net.SplitHostPort(s.STUNServer)
		if err != nil {
			host, port = s.STUNServer, ""
		}
		c.host("system.stun_server", host, true)
		if port != "" {
			if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
				c.add("system.stun_server", "has no valid port")
			}
		}
	}
	if s.TURNServer != "" {
		host, port, err := net.SplitHostPort(s.TURNServer)
		if err != nil {
			host, port = s.TURNServer, ""
		}
		c.host("system.turn_server", host, true)
		if port != "" {
			if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
				c.add("system.turn_server", "has no valid port")
			}
		}
		if s.TURNUsername == "" || s.TURNPassword == "" {
			c.add("system.turn_server", "needs a username and a password")
		}
		if s.TURNUsername != "" && !reAuthUser.MatchString(s.TURNUsername) {
			c.add("system.turn_username", "must be 1 to 128 of A-Z a-z 0-9 . _ ~ + - @")
		}
		if s.TURNPassword != "" {
			c.password("system.turn_password", s.TURNPassword, 1)
		}
	} else if s.TURNUsername != "" || s.TURNPassword != "" {
		c.add("system.turn_server", "a username and a password need a TURN server")
	}
	locals := map[string]bool{}
	for i, h := range s.ICEHostCandidates {
		f := fmt.Sprintf("system.ice_host_candidates[%d]", i)
		// The local address is the option's name, which takes no colon.
		local, err := netip.ParseAddr(h.Local)
		if err != nil || !local.Is4() {
			c.add(f+".local", "must be an IPv4 address")
		} else if locals[local.String()] {
			c.add(f+".local", "%s is listed twice", h.Local)
		} else {
			locals[local.String()] = true
		}
		if public, err := netip.ParseAddr(h.Public); err != nil || !public.Is4() {
			c.add(f+".public", "must be an IPv4 address")
		}
	}
	if s.ExternalAddress != "" {
		c.host("system.external_address", s.ExternalAddress, true)
		if ip, err := netip.ParseAddr(s.ExternalAddress); err == nil && !ip.Is4() {
			c.add("system.external_address", "must be an IPv4 address or a host name with an IPv4 address")
		}
		if ip, err := netip.ParseAddr(s.MediaAddress); err == nil && ip.Is6() {
			c.add("system.media_address", "must be IPv4 when an external address is set")
		}
	}
	for i, n := range s.LocalNetworks {
		if _, err := netip.ParsePrefix(n); err != nil {
			c.add(fmt.Sprintf("system.local_networks[%d]", i), "is not a CIDR network")
		}
	}

	c.password("system.ari_password", s.ARIPassword, minARIPasswordLen)
	if ip, err := netip.ParseAddr(s.HTTP.Address); err != nil || ip.Zone() != "" {
		c.add("system.http.address", "must be an IP address")
	} else if ip = ip.Unmap(); !ip.IsLoopback() && !(s.HTTP.AllowPrivateAddress && ip.IsPrivate()) {
		// ARI runs on this server without TLS and controls every call.
		if s.HTTP.AllowPrivateAddress {
			c.add("system.http.address", "must be a loopback or a private address")
		} else {
			c.add("system.http.address", "must be a loopback address")
		}
	}
	if len(s.HTTP.Peers) > MaxHTTPPeers {
		c.add("system.http.peers", "holds more than %d networks", MaxHTTPPeers)
	}
	for i, n := range s.HTTP.Peers {
		// The peers reach every web caller's and app's endpoint without a
		// check of the session: never a public network.
		if p, err := netip.ParsePrefix(n); err != nil || !innerNetwork(p) {
			c.add(fmt.Sprintf("system.http.peers[%d]", i), "must be a loopback or private network in CIDR form")
		}
	}
	if s.HTTP.Port < 1 || s.HTTP.Port > 65535 {
		c.add("system.http.port", "must be 1 to 65535")
	}
	if s.AMI.Port != 0 {
		if s.AMI.Port < 1 || s.AMI.Port > 65535 || s.AMI.Port == s.HTTP.Port {
			c.add("system.ami.port", "must be 1 to 65535 and not the HTTP server's port")
		}
		c.password("system.ami.secret", s.AMI.Secret, minARIPasswordLen)
	}
	if s.UserAgent != "" && !reUserAgent.MatchString(s.UserAgent) {
		c.add("system.user_agent", "must be 1 to 64 of A-Z a-z 0-9 space . _ / ( ) -, without space at either end")
	}
	if _, ok := toneZones[s.ToneZone]; !ok {
		c.add("system.tone_zone", "no tones known for %q", s.ToneZone)
	}
	if s.Realm != "" && !reToken.MatchString(s.Realm) {
		c.add("system.realm", "must be 1 to 64 of A-Z a-z 0-9 . _ -")
	}
}

// acl checks the address list: networks in CIDR form, at most
// MaxACLEntries, and no network to deny that holds a loopback address or
// the address of Asterisk's HTTP server: the server's own requests and
// the web callers' come from there.
func (c *checker) acl(a ACL, http HTTPServer) {
	if len(a.Deny)+len(a.Permit) > MaxACLEntries {
		c.add("acl", "holds more than %d networks", MaxACLEntries)
		return
	}
	c.networks("acl.deny", a.Deny, ownAddresses(http))
	c.networks("acl.permit", a.Permit, nil)
}

// ownAddresses are where the server's own requests to Asterisk and the web
// callers' come from.
func ownAddresses(http HTTPServer) []netip.Addr {
	own := []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.IPv6Loopback()}
	if ip, err := netip.ParseAddr(http.Address); err == nil {
		own = append(own, ip.Unmap())
	}
	return own
}

// networks checks a list of networks in CIDR form, none of which may hold
// an address of own.
func (c *checker) networks(field string, list []string, own []netip.Addr) {
	for i, n := range list {
		f := fmt.Sprintf("%s[%d]", field, i)
		p, err := netip.ParsePrefix(n)
		if err != nil || p.Addr().Zone() != "" {
			c.add(f, "is not a network in CIDR form")
			continue
		}
		for _, ip := range own {
			if p.Masked().Contains(ip) {
				c.add(f, "holds %s, which the server's own requests come from", ip)
				break
			}
		}
	}
}

// specialExtensions are the extension names Asterisk gives a meaning of its
// own ("s" is the trunks' entry for calls without a number).
var specialExtensions = map[string]bool{"a": true, "e": true, "h": true, "i": true, "o": true, "t": true, "T": true}

// Limits for the networks a trunk's calls may come from. A wider network
// would let far more than one provider call in without a password.
const (
	minTrunkPrefixIPv4 = 16
	minTrunkPrefixIPv6 = 32
)

// notTrunkSources are the networks no provider calls from: requests from
// them are the server's own (the web callers' WebSocket comes from the
// loopback address), or no single host sends from them.
var notTrunkSources = []struct {
	prefix netip.Prefix
	what   string
}{
	{netip.MustParsePrefix("0.0.0.0/8"), "the unspecified network"},
	{netip.MustParsePrefix("127.0.0.0/8"), "the loopback network"},
	{netip.MustParsePrefix("169.254.0.0/16"), "a link-local network"},
	{netip.MustParsePrefix("224.0.0.0/4"), "a multicast network"},
	{netip.MustParsePrefix("240.0.0.0/4"), "a reserved network"},
	{netip.MustParsePrefix("::/128"), "the unspecified address"},
	{netip.MustParsePrefix("::1/128"), "the loopback address"},
	{netip.MustParsePrefix("::ffff:0:0/96"), "an IPv4-mapped network"},
	{netip.MustParsePrefix("fe80::/10"), "a link-local network"},
	{netip.MustParsePrefix("ff00::/8"), "a multicast network"},
}

// trunkSource checks a trunk's host or match entry. Every request from a
// matching address is the trunk's, without a password, so it must name
// one provider: no loopback, unspecified, link-local or multicast address,
// no network wider than /16 (IPv4) or /32 (IPv6), and not the address of
// Asterisk's HTTP server, which the web callers' requests come from. A
// host name is checked by name only: "localhost" is refused, and
// CheckTrunkNames checks what other names resolve to.
func (c *checker) trunkSource(field, v string, http HTTPServer) {
	if v == "" {
		return
	}
	var p netip.Prefix
	if ip, err := netip.ParseAddr(v); err == nil {
		if ip.Zone() != "" {
			return // refused by host
		}
		p = netip.PrefixFrom(ip, ip.BitLen())
	} else if pp, err := netip.ParsePrefix(v); err == nil {
		p = pp.Masked()
		if p.Addr().Is4() && p.Bits() < minTrunkPrefixIPv4 || p.Addr().Is6() && p.Bits() < minTrunkPrefixIPv6 {
			c.add(field, "is wider than /%d for IPv4 or /%d for IPv6", minTrunkPrefixIPv4, minTrunkPrefixIPv6)
			return
		}
	} else {
		name := strings.ToLower(strings.TrimSuffix(v, "."))
		if name == "localhost" || strings.HasSuffix(name, ".localhost") {
			c.add(field, "must not name the server itself")
		}
		return
	}
	if what := notTrunkSource(p); what != "" {
		c.add(field, "is in %s; no provider calls from there", what)
		return
	}
	if ip, err := netip.ParseAddr(http.Address); err == nil && p.Contains(ip.Unmap()) {
		c.add(field, "contains the address of Asterisk's HTTP server, which the web callers' requests come from")
	}
}

// notTrunkSource names the network of notTrunkSources p overlaps, or "".
func notTrunkSource(p netip.Prefix) string {
	for _, n := range notTrunkSources {
		if n.prefix.Overlaps(p) {
			return n.what
		}
	}
	return ""
}

// sameNumber reports whether two phone numbers are the same line: the same
// digits once a leading "+" or "00" is dropped, or a national number with a
// leading 0 whose rest ends the international one after a country code of
// one to three digits.
func sameNumber(a, b string) bool {
	intl := func(n string) (string, bool) {
		switch {
		case strings.HasPrefix(n, "+"):
			return n[1:], true
		case strings.HasPrefix(n, "00"):
			return n[2:], true
		}
		return n, false
	}
	da, ia := intl(a)
	db, ib := intl(b)
	if da == db {
		return true
	}
	national := func(n, full string) bool {
		if !strings.HasPrefix(n, "0") || strings.HasPrefix(n, "00") {
			return false
		}
		rest := n[1:]
		cc := len(full) - len(rest)
		return rest != "" && cc >= 1 && cc <= 3 && strings.HasSuffix(full, rest)
	}
	return ib && !ia && national(a, db) || ia && !ib && national(b, da)
}

func sameBind(a, b string) bool {
	if a == b {
		return true
	}
	wild := func(s string) bool { return s == "0.0.0.0" || s == "::" }
	return wild(a) || wild(b)
}

func (c *checker) listener(field string, l Listener) {
	if !l.Enabled {
		return
	}
	if ip, err := netip.ParseAddr(l.Address); err != nil || ip.Zone() != "" {
		c.add(field+".address", "must be an IP address")
	}
	if l.Port < 1 || l.Port > 65535 {
		c.add(field+".port", "must be 1 to 65535")
	}
}

func (c *checker) transport(field string, t Transport, s System, device bool) {
	switch t {
	case TransportUDP:
		if !s.UDP.Enabled {
			c.add(field, "UDP is turned off")
		}
	case TransportTCP:
		if !s.TCP.Enabled {
			c.add(field, "TCP is turned off")
		}
	case TransportTLS:
		if !s.TLS.Enabled {
			c.add(field, "TLS is turned off")
		}
	case TransportWS:
		if device && !s.WebSocket {
			c.add(field, "the WebSocket transport is turned off")
		}
	default:
		c.add(field, "must be udp, tcp, tls or ws")
	}
}

func (c *checker) codecs(field string, codecs []string) {
	if len(codecs) == 0 {
		c.add(field, "needs at least one codec")
	}
	seen := map[string]bool{}
	for i, name := range codecs {
		f := fmt.Sprintf("%s[%d]", field, i)
		if !knownCodecs[name] {
			c.add(f, "%q is not a codec NeoPBX offers", name)
		} else if seen[name] {
			c.add(f, "%q is listed twice", name)
		}
		seen[name] = true
	}
}

// path checks an absolute path. Paths are limited to a safe set of
// characters, so none can carry a comment, a line break or a directive.
func (c *checker) path(field, p string, required bool) {
	if p == "" {
		if required {
			c.add(field, "is needed")
		}
		return
	}
	if !rePath.MatchString(p) || path.Clean(p) != p {
		c.add(field, "must be a clean absolute path of A-Z a-z 0-9 . _ / @ + -")
	}
}

// host checks a host name or an IP address.
func (c *checker) host(field, h string, required bool) {
	if h == "" {
		if required {
			c.add(field, "is needed")
		}
		return
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		if ip.Zone() != "" {
			c.add(field, "must not carry a zone")
		}
		return
	}
	if len(h) > 253 {
		c.add(field, "is too long for a host name")
		return
	}
	for _, label := range strings.Split(h, ".") {
		if !reHostLabel.MatchString(label) {
			c.add(field, "is neither an IP address nor a host name")
			return
		}
	}
}

// password checks a free-text secret. Anything printable goes, because
// renderValue escapes the comment character; line breaks and other control
// characters are refused, and so is white space at either end, which
// Asterisk's parser would strip.
func (c *checker) password(field, p string, minLen int) {
	n := utf8.RuneCountInString(p)
	switch {
	case p == "":
		c.add(field, "is needed")
	case n < minLen:
		c.add(field, "must be at least %d characters", minLen)
	case n > maxPasswordLen:
		c.add(field, "must be at most %d characters", maxPasswordLen)
	default:
		if problem := freeTextProblem(p); problem != "" {
			c.add(field, "%s", problem)
		}
	}
}

// displayName checks a caller ID name. It goes between double quotes in the
// endpoint's callerid option, so quotes, angle brackets and backslashes are
// refused on top of what every free-text field refuses.
func (c *checker) displayName(field, name string) {
	if name == "" {
		return
	}
	if utf8.RuneCountInString(name) > maxDisplayNameLen {
		c.add(field, "must be at most %d characters", maxDisplayNameLen)
		return
	}
	if problem := freeTextProblem(name); problem != "" {
		c.add(field, "%s", problem)
		return
	}
	if strings.ContainsAny(name, "\"<>\\") {
		c.add(field, "must not contain \" < > or \\")
	}
}

// freeTextProblem says what is wrong with a free-text value, or "" when it
// can be written into a configuration file.
func freeTextProblem(s string) string {
	if !utf8.ValidString(s) {
		return "is not valid UTF-8"
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == '\ufeff' {
			return "must not contain line breaks or control characters"
		}
	}
	if strings.TrimSpace(s) != s {
		return "must not start or end with white space"
	}
	return ""
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// checkRoute checks an emergency route: known trunks, each once, caller
// IDs that are numbers, and chosen trunks that can carry the caller ID.
func checkRoute(c *checker, field string, route []EmergencyHop, trunks map[string]bool, all []Trunk) {
	if len(route) > MaxEmergencyHops {
		c.add(field, "names at most %d trunks", MaxEmergencyHops)
	}
	byID := map[string]Trunk{}
	for _, t := range all {
		byID[t.ID] = t
	}
	seen := map[string]bool{}
	for i, hop := range route {
		f := fmt.Sprintf("%s[%d]", field, i)
		if !trunks[hop.TrunkID] {
			c.add(f+".trunk_id", "no trunk %q", hop.TrunkID)
		} else if seen[hop.Endpoint()] {
			c.add(f+".trunk_id", "%q is listed twice", hop.Endpoint())
		} else if t := byID[hop.TrunkID]; hop.Second && (t.Second == nil || t.Mode == TrunkPeer) {
			c.add(f+".second", "trunk %q has no second server", hop.TrunkID)
		}
		seen[hop.Endpoint()] = true
		if hop.CallerID != "" && !reNumber.MatchString(hop.CallerID) {
			c.add(f+".caller_id", "must be digits with an optional leading +")
		}
		// from_user replaces the caller ID in From, so the emergency
		// caller ID would reach the provider nowhere. Only a trunk an
		// admin chose is refused: the trunks a route adds by itself are
		// tried anyway, last, because a call with the trunk's own number
		// beats none (decision P42).
		if t, ok := byID[hop.TrunkID]; ok && hop.Chosen && !t.CarriesCallerID() {
			c.add(f+".trunk_id", "the trunk sets from_user, so it needs send_pai to carry the emergency caller ID")
		}
	}
}

// innerNetworks are the loopback and private networks.
var innerNetworks = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("fc00::/7"),
}

// innerNetwork reports whether p lies wholly in a loopback or private
// network.
func innerNetwork(p netip.Prefix) bool {
	if p.Addr().Zone() != "" || p.Addr().Is4In6() {
		return false
	}
	for _, n := range innerNetworks {
		if n.Addr().BitLen() == p.Addr().BitLen() && p.Bits() >= n.Bits() && n.Contains(p.Addr()) {
			return true
		}
	}
	return false
}
