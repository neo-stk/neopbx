package provisioning

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"text/template"
)

// The Panasonic driver writes one configuration file per KX-HDV phone,
// Config<mac>.cfg, in the format of the KX-HDV Administrator Guide
// (Document Version 2019-02): CRLF lines, the designated first line,
// NAME="value" and an empty last line. The phone's own URL is its
// Standard File URL, .../Config{mac}.cfg; the phone replaces {mac}. On
// the MAC path DHCP options 66 and 67 name a pre-provisioning file,
// {MODEL}.cfg, which carries the Standard File URL. The phone's own file
// then turns the DHCP and PnP sources off, so nothing takes it elsewhere.

func init() {
	driverMakers["panasonic"] = func(v *Vendor) (Driver, error) {
		d, err := newTemplateDriver(v, template.FuncMap{"q": panasonicQuote}, panasonicView)
		if err != nil {
			return nil, err
		}
		return &panasonicDriver{d}, nil
	}
}

type panasonicDriver struct{ *templateDriver }

var (
	panasonicModelFile = regexp.MustCompile(`^(KX-HDV[0-9]{3})\.cfg$`)
	// "Panasonic_{MODEL}/{fwver} ({mac})", the default of HTTP_USER_AGENT
	panasonicUA = regexp.MustCompile(`^Panasonic_(KX-[A-Z]+[0-9]+[A-Z]*)/([0-9][0-9A-Za-z.-]*)(?: \(([0-9a-fA-F]{12})\))?`)
)

const panasonicText = "text/plain; charset=utf-8"

func (d *panasonicDriver) Files(_ *Model, mac string) []FileSpec {
	return []FileSpec{{Name: "Config" + mac + ".cfg", Kind: FileConfig, Template: "config.cfg.tmpl", Secret: true, ContentType: panasonicText}}
}

func (d *panasonicDriver) PhoneURL(folder string) string { return folder + "Config{mac}.cfg" }

func (d *panasonicDriver) BootstrapFile(name string) (FileSpec, string, bool) {
	if !panasonicModelFile.MatchString(name) {
		return FileSpec{}, "", false
	}
	// The name carries the model, not the MAC: the User-Agent has it
	return FileSpec{Name: name, Kind: FileBootstrap, Template: "bootstrap.cfg.tmpl", Secret: true, ContentType: panasonicText}, "", true
}

func (d *panasonicDriver) ParseUserAgent(header string) (UserAgent, bool) {
	m := panasonicUA.FindStringSubmatch(header)
	if m == nil {
		return UserAgent{}, false
	}
	mac, _ := NormalizeMAC(m[3])
	return UserAgent{Model: m[1], Firmware: m[2], MAC: mac}, true
}

func (d *panasonicDriver) Render(spec FileSpec, in RenderInput) (Rendered, error) {
	r, err := d.templateDriver.Render(spec, in)
	if err != nil {
		return Rendered{}, err
	}
	// "Each line must end with <CR><LF>"
	r.Body = []byte(strings.ReplaceAll(string(r.Body), "\n", "\r\n"))
	return r, nil
}

// panasonicQuote writes a value in double quotes; the guide gives no way
// to write one inside a value.
func panasonicQuote(v any) (string, error) {
	s := fmt.Sprint(v)
	if strings.ContainsAny(s, "\"\r\n\x00") {
		return "", fmt.Errorf("a value holds a double quote or a line break")
	}
	return `"` + s + `"`, nil
}

type panasonicCodec struct {
	Index, Enable, Priority string
}

type panasonicLine struct {
	N                                 int
	Active, TLS                       bool
	User, Password, DisplayName, Host string
	Port, Expires, Transport, SRTP    int
	Voicemail                         string
	Codecs                            []panasonicCodec
}

type panasonicKey struct {
	Prefix, Act, Arg, Label string
	X                       int
}

type panasonicData struct {
	ModelName, MAC, PhoneURL            string
	Lines                               []panasonicLine
	Keys                                []panasonicKey
	AdminPassword, NTP, POSIX, Language string
	VLAN, VLANPriority                  int
	LLDP                                string // Y or N, empty beside a VLAN
	Syslog                              string
	SyslogOff                           bool
	SyslogPort                          int
	ProvisioningURL, AuthorityURL       string
	// Verify is 0 until the phone has the authority: its file then says
	// nothing about the check
	Verify int
	// OwnHTTPS: the phone meets the certificate at its fetches too
	OwnHTTPS      bool
	ResyncMinutes int
}

// panasonicCodecOrder is every codec of CODEC_ENABLEx_n, by x
var panasonicCodecOrder = []string{CodecG722, CodecPCMA, CodecG729, CodecPCMU}

func panasonicView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	m := in.Model
	d := panasonicData{ModelName: m.Name, MAC: in.MAC}
	if spec.Kind == FileBootstrap {
		d.PhoneURL = in.PhoneURL
		return d, nil
	}
	p := in.Profile
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s holds %d lines", m.Name, m.Lines)
	}
	if p.Server.Transport == TransportTLS && !contains(m.TLSVersions, p.Server.TLSMinVersion) {
		return nil, invalid("server.tls_min_version", "the %s does not support TLS %s", m.Name, p.Server.TLSMinVersion)
	}
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	var cs []panasonicCodec
	for _, c := range panasonicCodecOrder {
		pc := panasonicCodec{Index: v.Maps["codecs"][c], Enable: "N"}
		for i, want := range codecs {
			if want == c {
				pc.Enable, pc.Priority = "Y", strconv.Itoa(i+1)
			}
		}
		cs = append(cs, pc)
	}
	transport := map[string]int{TransportUDP: 0, TransportTCP: 1, TransportTLS: 2}[p.Server.Transport]
	// 0 SRTP only; 3 SRTP offered, RTP when the answer has no a=crypto; 1
	// RTP outgoing, either incoming: the guide has no mode without SRTP
	srtp := map[string]int{SRTPRequired: 0, SRTPOptional: 3, SRTPOff: 1}[p.Server.SRTP]
	for i := range m.Lines {
		l := panasonicLine{N: i + 1}
		if i < len(p.Lines) {
			pl := p.Lines[i]
			for field, val := range map[string]string{"user": pl.User, "password": pl.Password, "voicemail_number": pl.VoicemailNumber} {
				if strings.Contains(val, `"`) {
					return nil, invalid(fmt.Sprintf("lines[%d].%s", i, field), "a Panasonic configuration file cannot carry a double quote")
				}
			}
			name := pl.DisplayName
			if strings.Contains(name, `"`) {
				warn("line %d: Panasonic cannot carry a double quote in the display name; the phone shows none", i+1)
				name = ""
			}
			l = panasonicLine{N: i + 1, Active: true, User: pl.User, Password: pl.Password, DisplayName: name,
				Host: p.Server.Host, Port: p.Server.Port, Expires: p.Server.RegisterSeconds, Transport: transport,
				TLS: p.Server.Transport == TransportTLS, SRTP: srtp, Voicemail: pl.VoicemailNumber, Codecs: cs}
			if pl.AutoAnswer {
				warn("set auto answer for line %d on the Panasonic phone", i+1)
			}
		}
		d.Lines = append(d.Lines, l)
	}
	slots, err := placeKeys(p, m)
	if err != nil {
		return nil, err
	}
	for _, s := range slots {
		k := panasonicKey{Prefix: "FLEX_BUTTON", X: s.Position}
		if s.Module > 0 {
			// DSS console 1 uses keys 1-40, console 2 keys 41-80
			k = panasonicKey{Prefix: "DSS_BUTTON", X: (s.Module-1)*m.Expansion.Keys + s.Position}
		}
		line := strconv.Itoa(s.Line)
		switch s.Kind {
		case KeyLine:
			k.Act, k.Arg = "X_PANASONIC_IPTEL_LINE", line
		case KeyBLF:
			k.Act, k.Arg = "X_PANASONIC_IPTEL_BLF", s.Value+","+line
		case KeySpeedDial:
			k.Act, k.Arg = "X_PANASONIC_IPTEL_ONETOUCH", s.Value+","+line
		case KeyPark:
			k.Act, k.Arg = "X_PANASONIC_IPTEL_CALLPARK", s.Value
		case KeyNone:
		default:
			warn("Panasonic has no %s key; key %d stays empty", s.Kind, s.Index)
		}
		if k.Act != "" && s.Label != "" {
			if strings.Contains(s.Label, `"`) || len([]rune(s.Label)) > 20 {
				warn("key %d: Panasonic takes a label of up to 20 characters without a double quote; the phone shows its own", s.Index)
			} else {
				k.Label = s.Label
			}
		}
		d.Keys = append(d.Keys, k)
	}
	if p.AdminPassword != "" {
		if n := len(p.AdminPassword); n < 6 || n > 64 || strings.HasPrefix(p.AdminPassword, "-") || strings.Contains(p.AdminPassword, `"`) {
			warn("Panasonic takes an admin password of 6 to 64 characters that does not start with - and has no double quote; the phone keeps its own")
		} else {
			d.AdminPassword = p.AdminPassword
		}
	}
	if len(p.NTPServers) > 0 {
		d.NTP = p.NTPServers[0]
	}
	if len(p.NTPServers) > 1 {
		warn("Panasonic phones take one time server")
	}
	d.POSIX = lookup(v, "time_zone", p.TimeZone, "time zone", warn)
	d.Language = lookup(v, "language", p.Language, "language", warn)
	if p.Country != "" {
		warn("set the Panasonic call progress tones on the phone")
	}
	if p.Network.VLANID != 0 {
		d.VLAN, d.VLANPriority = p.Network.VLANID, p.Network.VLANPriority
	} else {
		d.LLDP = "Y"
	}
	if !p.Network.LLDP {
		d.LLDP = "N"
	}
	d.SyslogOff = p.SyslogOff()
	if p.Syslog != nil {
		d.Syslog, d.SyslogPort = p.Syslog.Host, p.Syslog.Port
		if d.SyslogPort == 0 {
			d.SyslogPort = 514
		}
	}
	d.ProvisioningURL, d.AuthorityURL = p.ProvisioningURL, in.Trust.givenURL()
	if d.AuthorityURL != "" {
		// 2 also checks the server's name. The check was off so far: a
		// certificate that does not name the server keeps the phone working
		// with 1, which checks everything else
		if d.OwnHTTPS = in.Trust.HTTPS; in.Trust.Held {
			d.Verify = 2
			if in.Trust.Unnamed != "" {
				d.Verify = 1
			}
		}
	}
	if p.ResyncMinutes > 40320 {
		warn("Panasonic checks its file at most every 40320 minutes")
	}
	d.ResyncMinutes = min(p.ResyncMinutes, 40320)
	if p.Phonebook != nil || len(p.Paging) > 0 || p.Firmware != nil {
		warn("set the Panasonic phone book, paging and firmware on the phone")
	}
	return d, nil
}
