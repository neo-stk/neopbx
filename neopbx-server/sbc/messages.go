package sbc

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// ALPN is the protocol the QUIC tunnel names in its TLS handshake.
const ALPN = "neopbx-site/1"

// SocketPath is the WebSocket of the tunnel on the console's address.
const SocketPath = "/ws/sites"

// PairPath is the route a gateway redeems its pairing code at.
const PairPath = "/api/sites/pair"

// Hello is the gateway's first frame. Secret is the gateway's secret from
// the pairing; the server compares its SHA-256 with the one it stored.
type Hello struct {
	Secret     string `json:"secret"`
	Version    string `json:"version"`
	Host       string `json:"host"`
	Arch       string `json:"arch"`
	LANAddress string `json:"lan_address"`
	// Can is what the gateway knows beyond the first version (CanLine, CanGiveUp).
	Can []string `json:"can,omitempty"`
}

// Settings are the gateway's settings, set in the console and pushed over
// the tunnel (HOST-09). Zero values take the defaults (Defaults).
type Settings struct {
	SIPPort              int    `json:"sip_port"`
	MediaPorts           string `json:"media_ports"`
	ProvisioningPort     int    `json:"provisioning_port"`
	ProvisioningHTTPPort int    `json:"provisioning_http_port"`
	PnP                  bool   `json:"pnp"`
	LogLevel             string `json:"log_level"`
}

// The defaults of a gateway's settings.
const (
	DefaultSIPPort          = 5060
	DefaultMediaPorts       = "20000-20999"
	DefaultProvisioningPort = 3377
	DefaultLogLevel         = "info"
)

// LogLevels are the levels a gateway logs at.
var LogLevels = []string{"error", "info", "debug"}

// WithDefaults fills in the defaults of zero values.
func (s Settings) WithDefaults() Settings {
	if s.SIPPort == 0 {
		s.SIPPort = DefaultSIPPort
	}
	if s.MediaPorts == "" {
		s.MediaPorts = DefaultMediaPorts
	}
	if s.LogLevel == "" {
		s.LogLevel = DefaultLogLevel
	}
	return s
}

// Validate reports the first setting that is out of range, by its JSON
// name; nil when all are fine.
func (s Settings) Validate() error {
	port := func(name string, v int, zeroOK bool) error {
		if (v == 0 && zeroOK) || (v >= 1 && v <= 65535) {
			return nil
		}
		return fmt.Errorf("%s", name)
	}
	if err := port("sip_port", s.SIPPort, true); err != nil {
		return err
	}
	if err := port("provisioning_port", s.ProvisioningPort, true); err != nil {
		return err
	}
	if err := port("provisioning_http_port", s.ProvisioningHTTPPort, true); err != nil {
		return err
	}
	if s.MediaPorts != "" {
		if _, _, err := ParsePortRange(s.MediaPorts); err != nil {
			return fmt.Errorf("media_ports")
		}
	}
	if s.LogLevel != "" {
		ok := false
		for _, l := range LogLevels {
			ok = ok || l == s.LogLevel
		}
		if !ok {
			return fmt.Errorf("log_level")
		}
	}
	ports := map[int]bool{}
	for _, p := range []int{s.WithDefaults().SIPPort, s.ProvisioningPort, s.ProvisioningHTTPPort} {
		if p != 0 && ports[p] {
			return fmt.Errorf("ports")
		}
		ports[p] = true
	}
	return nil
}

// ParsePortRange reads "20000-20999": at least four ports.
func ParsePortRange(s string) (lo, hi int, err error) {
	a, b, ok := strings.Cut(strings.TrimSpace(s), "-")
	if !ok {
		return 0, 0, fmt.Errorf("sbc: port range %q needs a hyphen", s)
	}
	lo, err1 := strconv.Atoi(strings.TrimSpace(a))
	hi, err2 := strconv.Atoi(strings.TrimSpace(b))
	if err1 != nil || err2 != nil || lo < 1024 || hi > 65535 || hi-lo < 3 {
		return 0, 0, fmt.Errorf("sbc: port range %q is not between 1024 and 65535 with at least four ports", s)
	}
	return lo, hi, nil
}

// RoomForTwoCalls reports whether the audio ports, empty for the default,
// have room for two calls: each takes an even port and the next one. A
// gateway also runs with a range saved before that has room for one.
func (s Settings) RoomForTwoCalls() bool {
	lo, hi, err := ParsePortRange(s.WithDefaults().MediaPorts)
	return err == nil && hi-(lo+lo%2) >= 3
}

// Welcome is the server's answer to a good Hello, and the body of a
// config frame later.
type Welcome struct {
	SiteID   string   `json:"site_id"`
	SiteName string   `json:"site_name"`
	Settings Settings `json:"settings"`
	// Pins are the SHA-256 of the server certificate's public key, in
	// hex, current and newer; the gateway saves them (docs/sbc.md, "Trust
	// in the server").
	Pins []string `json:"pins"`
	// Line is the site's own emergency line, nil without one.
	Line *EmergencyLine `json:"emergency_line,omitempty"`
	// KeepLine says that the server could not read the line now: the gateway keeps
	// the one it has.
	KeepLine bool `json:"keep_emergency_line,omitempty"`
}

// Stats is what a gateway reports every 30 seconds.
type Stats struct {
	Phones        int    `json:"phones"`
	MediaSessions int    `json:"media_sessions"`
	PacketsIn     uint64 `json:"packets_in"`
	PacketsOut    uint64 `json:"packets_out"`
	BytesIn       uint64 `json:"bytes_in"`
	BytesOut      uint64 `json:"bytes_out"`
	RTTMs         int64  `json:"rtt_ms"`
}

// Refusal tells the gateway why the server refused a phone's request.
type Refusal struct {
	Flow   string `json:"flow"`
	User   string `json:"user"`
	Reason string `json:"reason"`
}

// The reasons of a refusal.
const (
	ReasonNotOfSite    = "device_not_of_site"
	ReasonNoDevice     = "no_device"
	ReasonAuthMismatch = "auth_user_mismatch"
	ReasonDisabled     = "device_disabled"
	ReasonMalformed    = "malformed"
)

// Discovered is a phone that asked for its provisioning server over SIP
// plug and play on the site's LAN.
type Discovered struct {
	MAC        string `json:"mac"`
	Vendor     string `json:"vendor"`
	Model      string `json:"model"`
	Firmware   string `json:"firmware"`
	LANAddress string `json:"lan_address"`
}

// PairRequest is the body of POST /api/sites/pair.
type PairRequest struct {
	Code    string `json:"code"`
	Version string `json:"version"`
	Host    string `json:"host"`
	Arch    string `json:"arch"`
}

// PairAnswer is what the server answers a good code, inside the API's
// envelope.
type PairAnswer struct {
	SiteID   string `json:"site_id"`
	SiteName string `json:"site_name"`
	Secret   string `json:"secret"`
	// TunnelPort is the server's UDP port for QUIC, 0 when QUIC is off.
	TunnelPort int      `json:"tunnel_port"`
	Pins       []string `json:"pins"`
	// Settings are the site's gateway settings, so the gateway opens the
	// right ports from its first start.
	Settings Settings `json:"settings"`
}

// HashSecret is the form a secret or a code is stored in.
func HashSecret(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
