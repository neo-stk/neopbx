package config

import (
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

// Meetings are the settings of video meetings and the SFU next to the
// server (docs/meetings.md).
type Meetings struct {
	// On runs meetings through the SFU; off answers every meeting route
	// that needs it with meetings_off.
	On bool
	// SFUURL is LiveKit's HTTP address, on a loopback address.
	SFUURL string
	// ConfigDir is where the server writes the SFU's configuration.
	ConfigDir string
	// RTCPortStart to RTCPortEnd are the SFU's UDP media ports, RTCTCPPort
	// its port for ICE over TCP.
	RTCPortStart, RTCPortEnd, RTCTCPPort int
	// NodeIP is the address browsers reach the media ports by, "" for
	// every address of the machine.
	NodeIP string
	// DialIn runs LiveKit SIP for phone callers; SIPPort is its port on
	// 127.0.0.1 and SIPRTPStart to SIPRTPEnd its RTP ports there.
	DialIn                          bool
	SIPPort, SIPRTPStart, SIPRTPEnd int
	// EventsPort is the server's port on 127.0.0.1 for the SFU's events.
	EventsPort int
	// BusAddress is Valkey's address on 127.0.0.1.
	BusAddress string
	// Recording runs Egress; RecordingsDir is where it writes.
	Recording     bool
	RecordingsDir string
}

// meetings reads the NEOPBX_MEETINGS_* settings.
func (r *reader) meetings(c *Config) {
	m := Meetings{
		On:           r.on("NEOPBX_MEETINGS"),
		RTCPortStart: int(r.number("NEOPBX_MEETINGS_RTC_PORT_START", 1024, 65535)),
		RTCPortEnd:   int(r.number("NEOPBX_MEETINGS_RTC_PORT_END", 1024, 65535)),
		RTCTCPPort:   int(r.number("NEOPBX_MEETINGS_RTC_TCP_PORT", 1, 65535)),
		EventsPort:   int(r.number("NEOPBX_MEETINGS_EVENTS_PORT", 1, 65535)),
		NodeIP:       strings.TrimSpace(r.text("NEOPBX_MEETINGS_NODE_IP")),
		DialIn:       r.on("NEOPBX_MEETINGS_DIAL_IN"),
		SIPPort:      int(r.number("NEOPBX_MEETINGS_SIP_PORT", 1024, 65535)),
		Recording:    r.on("NEOPBX_MEETINGS_RECORDING"),
	}
	// The native install runs LiveKit, and LiveKit SIP and Valkey only when
	// neopbx.sh has installed them (#2257); Egress never
	if c.InstallKind == "native" {
		if m.On && m.DialIn && !r.on("NEOPBX_MEETINGS_NATIVE_DIAL_IN") {
			r.fail("NEOPBX_MEETINGS_DIAL_IN", "dial-in by phone needs the Docker install, or a native install with LiveKit SIP and Valkey (#2257); set it off")
		}
		if m.On && m.Recording {
			r.fail("NEOPBX_MEETINGS_RECORDING", "recordings need the Docker install for now (#2257); set it off")
		}
	}
	v := strings.TrimRight(r.text("NEOPBX_MEETINGS_SFU_URL"), "/")
	u, err := url.Parse(v)
	ok := err == nil && u.Scheme == "http" && u.User == nil && u.Path == "" && u.RawQuery == ""
	if ok {
		ip, err := netip.ParseAddr(u.Hostname())
		port, perr := strconv.Atoi(u.Port())
		ok = err == nil && ip.IsLoopback() && perr == nil && port > 0 && port < 65536
	}
	if !ok {
		r.fail("NEOPBX_MEETINGS_SFU_URL", "%q is not http://<loopback address>:<port>: the SFU's API stays on this machine", v)
		v = "http://127.0.0.1:7880"
	}
	m.SFUURL = v
	if m.RTCPortStart >= m.RTCPortEnd {
		r.fail("NEOPBX_MEETINGS_RTC_PORT_START", "%d is not below NEOPBX_MEETINGS_RTC_PORT_END (%d)", m.RTCPortStart, m.RTCPortEnd)
	}
	if m.On && m.RTCPortStart <= c.RTPPortEnd && c.RTPPortStart <= m.RTCPortEnd {
		r.fail("NEOPBX_MEETINGS_RTC_PORT_START", "the meetings' media ports %d-%d overlap Asterisk's RTP ports %d-%d", m.RTCPortStart, m.RTCPortEnd, c.RTPPortStart, c.RTPPortEnd)
	}
	if m.NodeIP != "" {
		if _, err := netip.ParseAddr(m.NodeIP); err != nil {
			r.fail("NEOPBX_MEETINGS_NODE_IP", "%q is not an IP address", m.NodeIP)
			m.NodeIP = ""
		}
	}
	// LiveKit SIP's RTP ports follow its SIP port, on the loopback only.
	m.SIPRTPStart, m.SIPRTPEnd = m.RTCPortEnd+1, m.RTCPortEnd+200
	if m.SIPRTPEnd > 65535 {
		m.SIPRTPStart, m.SIPRTPEnd = m.RTCPortStart-200, m.RTCPortStart-1
	}
	bus := strings.TrimSpace(r.text("NEOPBX_MEETINGS_BUS_ADDRESS"))
	host, port, err := net.SplitHostPort(bus)
	if ip, perr := netip.ParseAddr(host); err != nil || perr != nil || !ip.IsLoopback() || port == "" {
		r.fail("NEOPBX_MEETINGS_BUS_ADDRESS", "%q is not <loopback address>:<port>", bus)
		bus = "127.0.0.1:6390"
	}
	m.BusAddress = bus
	m.ConfigDir = r.dataPath(c, "NEOPBX_MEETINGS_CONFIG_DIR", "meetings")
	m.RecordingsDir = r.dataPath(c, "NEOPBX_MEETINGS_RECORDINGS_DIR", filepath.Join("meetings", "recordings"))
	c.Meetings = m
}

// dataPath reads a folder setting whose default lies in the data folder
// ("DATA_DIR/...").
func (r *reader) dataPath(c *Config, env, def string) string {
	v := r.text(env)
	if v == "" || strings.HasPrefix(v, "DATA_DIR/") {
		return filepath.Join(c.DataDir, def)
	}
	return r.absPath(env)
}
