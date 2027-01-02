// Package mediaconf holds the media settings of the phone system
// (docs/media.md): the codecs in order, SRTP and TLS as off, optional or
// required, the DTMF mode and the NAT handling, for each kind of device
// and for trunks, with overrides per device and per trunk; the STUN and
// TURN servers and the ICE candidates for web and app devices; and the
// tone zone whose dial tone, ringing and busy tones callers hear.
//
// Part turns them into Asterisk's configuration after core calling wrote
// its devices and trunks. A setting marked required is enforced: a device
// or trunk that cannot meet it (TLS required, but it uses UDP) is left out
// of Asterisk and named in LeftOut, so it gets no service instead of an
// insecure one.
package mediaconf

import (
	"slices"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
)

// Targets of the server's defaults: the device kinds and trunks.
const TargetTrunk = "trunk"

// Targets lists the kinds the server keeps defaults for, in the order the
// console shows them.
var Targets = []string{calling.DeviceDeskPhone, calling.DeviceWeb, calling.DeviceApp, calling.DeviceAdapter, calling.DeviceSIP, TargetTrunk}

// The modes of SRTP and TLS. Inherit ("") takes the next level's value:
// a device's override the kind's, a trunk's override the trunk default's,
// the trunk default what the trunk's template says.
const (
	Inherit  = ""
	Off      = "off"
	Optional = "optional"
	Required = "required"
)

// The NAT modes.
const (
	// NATAuto turns the NAT helpers on: symmetric RTP, forced rport and
	// contact rewriting. Phones behind a router need them.
	NATAuto = "auto"
	// NATOff turns them off, for phones on the local network or a VPN.
	NATOff = "off"
	// NATICE is NATAuto with ICE, for softphones that offer candidates.
	NATICE = "ice"
)

// DTMFModes are the DTMF modes Asterisk offers.
var DTMFModes = []string{"rfc4733", "inband", "info", "auto", "auto_info"}

// Codec is a codec the build carries, as the console lists it.
type Codec struct {
	Name string `json:"name"`
	// Transcoded is true when Asterisk converts it to and from the other
	// codecs; G.729 passes through only between two ends that have it.
	Transcoded bool `json:"transcoded"`
	// Browsers is true when web callers offer it.
	Browsers bool `json:"browsers"`
	// Wideband is true for codecs with more than telephone bandwidth.
	Wideband bool `json:"wideband"`
}

// Codecs are the audio codecs of NeoPBX's Asterisk build (pbx/modules.txt):
// codec_opus_open_source, codec_g722, codec_alaw, codec_ulaw, codec_gsm,
// and the G.729 format without a codec module.
var Codecs = []Codec{
	{Name: "opus", Transcoded: true, Browsers: true, Wideband: true},
	{Name: "g722", Transcoded: true, Browsers: true, Wideband: true},
	{Name: "alaw", Transcoded: true, Browsers: true},
	{Name: "ulaw", Transcoded: true, Browsers: true},
	{Name: "gsm", Transcoded: true},
	{Name: "g729"},
}

func codec(name string) (Codec, bool) {
	for _, c := range Codecs {
		if c.Name == name {
			return c, true
		}
	}
	return Codec{}, false
}

// Profile is the media settings of one level. Empty fields inherit.
type Profile struct {
	Codecs []string `json:"codecs"`
	SRTP   string   `json:"srtp"`
	TLS    string   `json:"tls"`
	DTMF   string   `json:"dtmf"`
	NAT    string   `json:"nat"`
}

// Defaults are the built-in settings of each target, used until an admin
// changes them. Web callers always run over the server's HTTPS and
// encrypt with DTLS; adapters carry fax, which needs G.711; trunks keep
// what their templates say.
func Defaults() map[string]Profile {
	phone := Profile{Codecs: []string{"g722", "alaw", "ulaw"}, SRTP: Off, TLS: Optional, DTMF: "rfc4733", NAT: NATAuto}
	webrtc := Profile{Codecs: []string{"opus", "g722", "alaw", "ulaw"}, SRTP: Required, TLS: Required, DTMF: "rfc4733", NAT: NATICE}
	return map[string]Profile{
		calling.DeviceDeskPhone: phone,
		calling.DeviceWeb:       webrtc,
		calling.DeviceApp:       {Codecs: []string{"opus", "g722", "alaw", "ulaw"}, SRTP: Optional, TLS: Optional, DTMF: "rfc4733", NAT: NATAuto},
		calling.DeviceAdapter:   {Codecs: []string{"alaw", "ulaw"}, SRTP: Off, TLS: Optional, DTMF: "rfc4733", NAT: NATAuto},
		calling.DeviceSIP:       phone,
		TargetTrunk:             {Codecs: []string{"alaw", "ulaw"}, SRTP: Inherit, TLS: Optional, DTMF: Inherit, NAT: Inherit},
	}
}

// Over returns p with the fields o sets.
func (p Profile) Over(o Profile) Profile {
	if len(o.Codecs) > 0 {
		p.Codecs = slices.Clone(o.Codecs)
	}
	if o.SRTP != "" {
		p.SRTP = o.SRTP
	}
	if o.TLS != "" {
		p.TLS = o.TLS
	}
	if o.DTMF != "" {
		p.DTMF = o.DTMF
	}
	if o.NAT != "" {
		p.NAT = o.NAT
	}
	return p
}

// IsZero reports a profile that sets nothing.
func (p Profile) IsZero() bool {
	return len(p.Codecs) == 0 && p.SRTP == "" && p.TLS == "" && p.DTMF == "" && p.NAT == ""
}

// Problem is a refusal with its HTTP status and code; each code has the
// text api_errors.<code> in every language file.
type Problem = calling.Problem

func invalid(code string) error { return &Problem{Status: 400, Code: code} }

// The refusals.
var (
	ErrCodecs        = invalid("media_codecs_invalid")
	ErrMode          = invalid("media_mode_invalid")
	ErrDTMF          = invalid("media_dtmf_invalid")
	ErrNAT           = invalid("media_nat_invalid")
	ErrSRTPNeedsTLS  = invalid("media_srtp_needs_tls")
	ErrWebFixed      = invalid("media_web_fixed")
	ErrBrowserCodec  = invalid("media_browser_codec")
	ErrTarget        = invalid("media_target_invalid")
	ErrServer        = invalid("media_server_invalid")
	ErrTURN          = invalid("media_turn_incomplete")
	ErrTURNTransport = invalid("media_turn_transport_invalid")
	ErrCandidate     = invalid("media_candidate_invalid")
	ErrToneZone      = invalid("media_tone_zone_invalid")
	ErrNotFound      = &Problem{Status: 404, Code: "media_override_not_found"}
	ErrEmpty         = invalid("media_override_empty")
)

// Refusals lists every refusal, for the test that each has its text.
var Refusals = []error{ErrCodecs, ErrMode, ErrDTMF, ErrNAT, ErrSRTPNeedsTLS, ErrWebFixed, ErrBrowserCodec, ErrTarget, ErrServer,
	ErrTURN, ErrTURNTransport, ErrCandidate, ErrToneZone, ErrNotFound, ErrEmpty}

// Check refuses a profile of a target whose fields do not read, or that
// no device of the kind could follow. inherit allows empty fields, as an
// override has them; the server's default of a device kind sets every
// field, a trunk default may leave SRTP and DTMF to the templates.
func Check(target string, p Profile, inherit bool) error {
	if !slices.Contains(Targets, target) {
		return ErrTarget
	}
	if len(p.Codecs) == 0 && !inherit {
		return ErrCodecs
	}
	seen := map[string]bool{}
	browser := false
	for _, name := range p.Codecs {
		c, ok := codec(name)
		if !ok || seen[name] {
			return ErrCodecs
		}
		seen[name] = true
		browser = browser || c.Browsers
	}
	modeOK := func(v string, empty bool) bool {
		return v == Off || v == Optional || v == Required || (v == "" && empty)
	}
	trunk := target == TargetTrunk
	if !modeOK(p.SRTP, inherit || trunk) || !modeOK(p.TLS, inherit) {
		return ErrMode
	}
	if !(slices.Contains(DTMFModes, p.DTMF) || (p.DTMF == "" && (inherit || trunk))) {
		return ErrDTMF
	}
	if !(p.NAT == NATAuto || p.NAT == NATOff || p.NAT == NATICE || (p.NAT == "" && (inherit || trunk))) {
		return ErrNAT
	}
	// SDES keys travel in the signalling: without TLS anyone on the way
	// could read them.
	if (p.SRTP == Optional || p.SRTP == Required) && p.TLS == Off {
		return ErrSRTPNeedsTLS
	}
	if target == calling.DeviceWeb {
		// A web caller always runs over the server's HTTPS, encrypts with
		// DTLS, sends DTMF as RFC 4733 and finds its way with ICE.
		if (p.SRTP != "" && p.SRTP != Required) || (p.TLS != "" && p.TLS != Required) ||
			(p.DTMF != "" && p.DTMF != "rfc4733") || (p.NAT != "" && p.NAT != NATICE) {
			return ErrWebFixed
		}
	}
	if (target == calling.DeviceWeb || target == calling.DeviceApp) && len(p.Codecs) > 0 && !browser {
		return ErrBrowserCodec
	}
	return nil
}

// Warning is a combination a device or trunk may not cope with, said in
// the console next to where it is set.
type Warning struct {
	Target string `json:"target"`
	Code   string `json:"code"`
}

// Warnings names the combinations of the effective settings of a target
// that phones or providers often cannot do.
func Warnings(target string, p Profile) []Warning {
	var out []Warning
	add := func(code string) { out = append(out, Warning{Target: target, Code: code}) }
	if len(p.Codecs) > 0 {
		if (target == calling.DeviceDeskPhone || target == calling.DeviceAdapter) && p.Codecs[0] == "opus" {
			add("opus_desk_phones")
		}
		if !slices.Contains(p.Codecs, "alaw") && !slices.Contains(p.Codecs, "ulaw") {
			add("no_g711")
		}
		if slices.Contains(p.Codecs, "g729") {
			add("g729_passthrough")
		}
		if target == calling.DeviceAdapter && p.Codecs[0] != "alaw" && p.Codecs[0] != "ulaw" {
			add("adapter_fax")
		}
	}
	if p.SRTP == Required && p.TLS == Optional && target != calling.DeviceWeb {
		add("srtp_required_tls_optional")
	}
	if p.TLS == Required && target != calling.DeviceWeb && target != TargetTrunk {
		add("tls_required")
	}
	if p.NAT == NATICE && (target == calling.DeviceDeskPhone || target == calling.DeviceAdapter) {
		add("ice_desk_phones")
	}
	return out
}

// WarningCodes lists every warning code, for the test that each has its
// text.
var WarningCodes = []string{"opus_desk_phones", "no_g711", "g729_passthrough", "adapter_fax", "srtp_required_tls_optional",
	"tls_required", "ice_desk_phones"}

// normalize trims a profile's lists.
func normalize(p Profile) Profile {
	var codecs []string
	for _, c := range p.Codecs {
		if c = strings.ToLower(strings.TrimSpace(c)); c != "" {
			codecs = append(codecs, c)
		}
	}
	p.Codecs = codecs
	return p
}
