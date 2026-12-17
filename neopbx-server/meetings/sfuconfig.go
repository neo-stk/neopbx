package meetings

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Settings are the process settings of meetings, from the server's
// environment (NEOPBX_MEETINGS_*; docs/meetings.md lists them).
type Settings struct {
	// On runs meetings; off answers every meeting route that needs the SFU
	// with meetings_off.
	On bool
	// SFUURL is LiveKit's HTTP address on the loopback interface.
	SFUURL string
	// ConfigDir is where the server writes the configuration files of
	// LiveKit, LiveKit SIP, Egress and Valkey.
	ConfigDir string
	// RTCPortStart to RTCPortEnd are the UDP ports of the media; RTCTCPPort
	// takes ICE over TCP for networks that block UDP.
	RTCPortStart, RTCPortEnd, RTCTCPPort int
	// NodeIP is the address browsers reach the media ports by; empty lets
	// LiveKit offer every address of the machine.
	NodeIP string
	// DialIn runs LiveKit SIP for dial-in and dial-out by phone.
	DialIn bool
	// SIPPort is LiveKit SIP's port on 127.0.0.1; SIPRTPStart to
	// SIPRTPEnd its RTP ports, also on 127.0.0.1.
	SIPPort, SIPRTPStart, SIPRTPEnd int
	// FenceMark is the file the meetings fence writes once LiveKit SIP's
	// RTP ports are kept to this machine (the Docker install's, #2407);
	// empty where the install fences them otherwise
	FenceMark string
	// BusAddress is Valkey's address on 127.0.0.1, which LiveKit SIP and
	// Egress need.
	BusAddress string
	// Recording runs Egress.
	Recording bool
	// RecordingsDir is the folder Egress writes recordings to, the same
	// path in its container and the server's.
	RecordingsDir string
	// WebhookURL is where LiveKit sends its events: the server's own
	// listener on the loopback interface.
	WebhookURL string
}

// NeedsBus reports whether Valkey must run.
func (s Settings) NeedsBus() bool { return s.On && (s.DialIn || s.Recording) }

// APIKey is the name of the key pair the server and LiveKit share.
const APIKey = "neopbx"

// keySealPurpose is the purpose of the key the SFU's secrets are sealed
// with.
const keySealPurpose = "neopbx meetings keys"

const (
	configSecret    = "meetings.sfu_secret"
	configBusSecret = "meetings.bus_password"
)

// Keys are the secrets the server makes for the SFU: LiveKit's API secret
// and Valkey's password.
type Keys struct {
	Secret      string
	BusPassword string
}

// LoadKeys reads the SFU's secrets from the store, making and sealing them
// on first use.
func LoadKeys(ctx context.Context, db *store.DB, serverSecret string) (Keys, error) {
	sealer, err := auth.NewSealerFor(serverSecret, keySealPurpose)
	if err != nil {
		return Keys{}, err
	}
	get := func(key string) (string, error) {
		saved, ok, err := db.GetConfig(ctx, key)
		if err != nil {
			return "", err
		}
		if ok && saved != "" {
			return sealer.Open(saved)
		}
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		plain := hex.EncodeToString(b)
		sealed, err := sealer.Seal(plain)
		if err != nil {
			return "", err
		}
		if err := db.SetConfig(ctx, key, sealed); err != nil {
			return "", err
		}
		return plain, nil
	}
	var k Keys
	if k.Secret, err = get(configSecret); err != nil {
		return Keys{}, fmt.Errorf("meetings: SFU secret: %w", err)
	}
	if k.BusPassword, err = get(configBusSecret); err != nil {
		return Keys{}, fmt.Errorf("meetings: bus password: %w", err)
	}
	return k, nil
}

// The files WriteConfigs writes into the configuration folder.
const (
	FileLiveKit = "livekit.yaml"
	FileSIP     = "sip.yaml"
	FileEgress  = "egress.yaml"
	FileValkey  = "valkey.conf"
)

const header = "# Written by NeoPBX from its settings (docs/meetings.md). Changes here are lost at the next start.\n"

func hostPort(rawURL string) (string, int, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", 0, err
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		return "", 0, err
	}
	p, err := strconv.Atoi(port)
	return host, p, err
}

func quote(s string) string { return strconv.Quote(s) }

// Configs returns the configuration files for the settings, by name. A
// file a part that is off does not need is left out.
func Configs(s Settings, k Keys) (map[string][]byte, error) {
	host, port, err := hostPort(s.SFUURL)
	if err != nil {
		return nil, fmt.Errorf("meetings: SFU address %q: %w", s.SFUURL, err)
	}
	// The bus: a socket path (the native install's) or host:port
	var busHost, busPort string
	if !strings.HasPrefix(s.BusAddress, "/") {
		busHost, busPort, err = net.SplitHostPort(s.BusAddress)
		if err != nil {
			return nil, fmt.Errorf("meetings: bus address %q: %w", s.BusAddress, err)
		}
	}
	out := map[string][]byte{}
	var b bytes.Buffer
	b.WriteString(header)
	fmt.Fprintf(&b, "port: %d\nbind_addresses: [%s]\n", port, quote(host))
	b.WriteString("rtc:\n")
	fmt.Fprintf(&b, "  port_range_start: %d\n  port_range_end: %d\n  tcp_port: %d\n  use_external_ip: false\n", s.RTCPortStart, s.RTCPortEnd, s.RTCTCPPort)
	if s.NodeIP != "" {
		fmt.Fprintf(&b, "  node_ip: %s\n", quote(s.NodeIP))
	}
	fmt.Fprintf(&b, "keys:\n  %s: %s\n", APIKey, quote(k.Secret))
	// Rooms exist only when the server made them; a token for a room that
	// is not there does not open one.
	b.WriteString("room:\n  auto_create: false\n  empty_timeout: 300\n  departure_timeout: 20\n")
	if s.WebhookURL != "" {
		fmt.Fprintf(&b, "webhook:\n  api_key: %s\n  urls:\n    - %s\n", APIKey, quote(s.WebhookURL))
	}
	if s.NeedsBus() {
		fmt.Fprintf(&b, "redis:\n  address: %s\n  password: %s\n", quote(s.BusAddress), quote(k.BusPassword))
	}
	b.WriteString("logging:\n  level: info\n")
	out[FileLiveKit] = b.Bytes()

	wsURL := "ws://" + net.JoinHostPort(host, strconv.Itoa(port))
	common := func(b *bytes.Buffer) {
		b.WriteString(header)
		fmt.Fprintf(b, "api_key: %s\napi_secret: %s\nws_url: %s\n", APIKey, quote(k.Secret), quote(wsURL))
		fmt.Fprintf(b, "redis:\n  address: %s\n  password: %s\n", quote(s.BusAddress), quote(k.BusPassword))
		b.WriteString("logging:\n  level: info\n")
	}
	if s.On && s.DialIn {
		var b bytes.Buffer
		common(&b)
		// LiveKit SIP talks to Asterisk on this machine only.
		fmt.Fprintf(&b, "sip_port: %d\nsip_port_listen: %d\nlisten_ip: \"127.0.0.1\"\nnat_1_to_1_ip: \"127.0.0.1\"\nmedia_nat_1_to_1_ip: \"127.0.0.1\"\nuse_external_ip: false\n", s.SIPPort, s.SIPPort)
		fmt.Fprintf(&b, "rtp_port: %d-%d\n", s.SIPRTPStart, s.SIPRTPEnd)
		out[FileSIP] = b.Bytes()
	}
	if s.On && s.Recording {
		var b bytes.Buffer
		common(&b)
		// The default layout is composed by GStreamer instead of Chrome, and
		// the template reaches LiveKit over plain WebSocket on 127.0.0.1.
		b.WriteString("enable_template_sdk: true\ninsecure: true\n")
		out[FileEgress] = b.Bytes()
	}
	if s.NeedsBus() {
		var b bytes.Buffer
		b.WriteString(header)
		// On a socket alone (no TCP port), or on the loopback; a bus with
		// nothing to keep: no file on disk, and a memory limit that refuses
		// writes past it rather than dropping keys
		if busHost == "" {
			fmt.Fprintf(&b, "port 0\nunixsocket %s\nunixsocketperm 770\n", quote(s.BusAddress))
		} else {
			fmt.Fprintf(&b, "bind %s\nport %s\n", busHost, busPort)
		}
		fmt.Fprintf(&b, "protected-mode yes\nrequirepass %s\nsave \"\"\nappendonly no\nmaxmemory 64mb\nmaxmemory-policy noeviction\n", quote(k.BusPassword))
		out[FileValkey] = b.Bytes()
	}
	return out, nil
}

// WriteConfigs writes the configuration files into s.ConfigDir: each one
// whose content changed, through a temporary file renamed into place,
// readable by the folder's group only. Files of parts that are off are
// removed. It reports whether anything changed.
func WriteConfigs(s Settings, k Keys) (bool, error) {
	files, err := Configs(s, k)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(s.ConfigDir, 0o750); err != nil {
		return false, fmt.Errorf("meetings: config folder: %w", err)
	}
	changed := false
	for _, name := range []string{FileLiveKit, FileSIP, FileEgress, FileValkey} {
		path := filepath.Join(s.ConfigDir, name)
		data, ok := files[name]
		if !ok || !s.On {
			if err := os.Remove(path); err == nil {
				changed = true
			} else if !os.IsNotExist(err) {
				return changed, err
			}
			continue
		}
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
			continue
		}
		tmp, err := os.CreateTemp(s.ConfigDir, "."+name+".*")
		if err != nil {
			return changed, err
		}
		_, werr := tmp.Write(data)
		cerr := tmp.Close()
		if werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Chmod(tmp.Name(), 0o640)
		}
		if werr == nil {
			werr = os.Rename(tmp.Name(), path)
		}
		if werr != nil {
			_ = os.Remove(tmp.Name())
			return changed, fmt.Errorf("meetings: write %s: %w", name, werr)
		}
		changed = true
	}
	return changed, nil
}
