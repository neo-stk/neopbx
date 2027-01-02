package provisioning

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"text/template"
)

// The Mitel driver writes the files of the 6800 and 6900 SIP phones
// (Mitel 6800/6900/6900w Series SIP Phones Administrator Guide, Release
// 6.4 SP3). A phone fetches startup.cfg, then <model>.cfg, then <MAC>.cfg
// with the MAC address in upper case, each of "parameter: value" lines
// with # comments. The first two are the same for every phone; <MAC>.cfg
// holds the lines. On the MAC path <MAC>.cfg names the phone's own folder
// as its configuration server.

func init() {
	driverMakers["mitel"] = func(v *Vendor) (Driver, error) {
		d, err := newTemplateDriver(v, template.FuncMap{"v": mitelValue}, mitelView)
		if err != nil {
			return nil, err
		}
		return &mitelDriver{d}, nil
	}
}

type mitelDriver struct{ *templateDriver }

const mitelText = "text/plain; charset=utf-8"

var (
	mitelMACFile   = regexp.MustCompile(`^([0-9A-F]{12})\.cfg$`)
	mitelModelFile = regexp.MustCompile(`^(68[0-9]{2}i|69[0-9]{2})\.cfg$`)
	// The guide names no User-Agent; the parser takes a header that names
	// Mitel or Aastra and a 6800 or 6900 model
	mitelUA = regexp.MustCompile(`(?i)\b(?:Mitel|Aastra)\b.*?\b(68[0-9]{2}i|69[0-9]{2})\b(?:[/ ;(_-]+(?:SIP)?[/ _-]*v?([0-9]+(?:\.[0-9]+)+))?`)
)

func mitelMACName(mac string) string { return strings.ToUpper(mac) + ".cfg" }

func (d *mitelDriver) Files(m *Model, mac string) []FileSpec {
	return []FileSpec{
		{Name: "startup.cfg", Kind: FilePlaceholder, Template: "startup.cfg.tmpl", ContentType: mitelText},
		{Name: m.Name + ".cfg", Kind: FilePlaceholder, Template: "model.cfg.tmpl", ContentType: mitelText},
		{Name: mitelMACName(mac), Kind: FileConfig, Template: "mac.cfg.tmpl", Secret: true, Keeps: true, ContentType: mitelText},
	}
}

func (d *mitelDriver) PhoneURL(folder string) string { return folder }

func (d *mitelDriver) BootstrapFile(name string) (FileSpec, string, bool) {
	switch {
	case name == "startup.cfg":
		return FileSpec{Name: name, Kind: FilePlaceholder, Template: "startup.cfg.tmpl", ContentType: mitelText}, "", true
	case mitelModelFile.MatchString(name):
		return FileSpec{Name: name, Kind: FilePlaceholder, Template: "model.cfg.tmpl", ContentType: mitelText}, "", true
	}
	if m := mitelMACFile.FindStringSubmatch(name); m != nil {
		mac, _ := NormalizeMAC(m[1])
		return FileSpec{Name: name, Kind: FileBootstrap, Template: "bootstrap.cfg.tmpl", Secret: true, ContentType: mitelText}, mac, true
	}
	return FileSpec{}, "", false
}

func (d *mitelDriver) ParseUserAgent(header string) (UserAgent, bool) {
	m := mitelUA.FindStringSubmatch(header)
	if m == nil {
		return UserAgent{}, false
	}
	return UserAgent{Model: strings.ToLower(m[1]), Firmware: m[2], MAC: macInUserAgent(header)}, true
}

// mitelValue writes a value for a "parameter: value" line. A # starts a
// comment unless it is in double quotes ("Sample Configuration Files"),
// so such a value goes in quotes; a double quote cannot be written.
func mitelValue(v any) (string, error) {
	s := fmt.Sprint(v)
	if strings.ContainsAny(s, "\"\r\n\x00") {
		return "", fmt.Errorf("a value holds a double quote or a line break")
	}
	if strings.Contains(s, "#") || strings.TrimSpace(s) != s {
		return `"` + s + `"`, nil
	}
	return s, nil
}

type mitelLine struct {
	N                                        int
	Active                                   bool
	User, Password, DisplayName, Label, Host string
	Port, Expires, SRTP                      int
	Voicemail                                string
}

type mitelKey struct {
	Name, Type, Label, Value string
	Line                     int
}

type mitelData struct {
	ModelName, MAC            string
	Host, Dir                 string
	Port, Transport           int
	Codecs                    string
	Lines                     []mitelLine
	Keys                      []mitelKey
	AdminPassword, TimeServer string
	TimeZone, LogServer       string
	VLAN, LogPort             int
	SyslogOff                 bool
	DailyResync               bool
	Authority                 string
	Phonebook                 *Phonebook
}

// folder sets the phone's own folder as its configuration server.
func (d *mitelData) folder(folder string) error {
	u, err := url.Parse(folder)
	if err != nil || u.Host == "" || u.Scheme != "https" {
		return fmt.Errorf("provisioning: the phone URL %q is no HTTPS URL", folder)
	}
	d.Host, d.Dir = u.Hostname(), strings.Trim(u.Path, "/")
	d.Port = 443
	if p := u.Port(); p != "" {
		d.Port, _ = strconv.Atoi(p)
	}
	return nil
}

// mitelKeyTypes are the key types of "Softkey/Programmable Key/Expansion
// Module Key" parameters. A speeddial key sends its digits as DTMF during
// a call; speeddialmwi dials a voicemail account.
var mitelKeyTypes = map[KeyKind]string{
	KeyNone: "none", KeyLine: "line", KeyBLF: "blf", KeySpeedDial: "speeddial", KeyDTMF: "speeddial",
	KeyIntercom: "icom", KeyVoicemail: "speeddialmwi", KeyPark: "park",
}

// mitelAdminPassword is what "admin password" takes: up to 15 letters and
// digits
var mitelAdminPassword = regexp.MustCompile(`^[A-Za-z0-9]{1,15}$`)

func mitelView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	m := in.Model
	d := mitelData{MAC: strings.ToUpper(in.MAC)}
	switch spec.Kind {
	case FilePlaceholder:
		return d, nil
	case FileBootstrap:
		d.ModelName = m.Name
		return d, d.folder(in.PhoneURL)
	}
	p := in.Profile
	d.ModelName = m.Name
	if strings.HasPrefix(p.ProvisioningURL, "https://") {
		if err := d.folder(p.ProvisioningURL); err != nil {
			return nil, err
		}
	}
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s holds %d lines", m.Name, m.Lines)
	}
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	var list []string
	for _, c := range codecs {
		list = append(list, "payload="+v.Maps["codecs"][c]+";ptime=20;silsupp=off")
	}
	d.Codecs = strings.Join(list, ",")
	d.Transport = map[string]int{TransportUDP: 1, TransportTCP: 2, TransportTLS: 4}[p.Server.Transport]
	if in.Trust.givenURL() != "" {
		// A file name is loaded from the phone's configuration server, its
		// own folder
		d.Authority = AuthorityFile
	}
	if p.Server.Transport == TransportTLS && in.Trust == nil {
		warn("Mitel checks the SIP server against its trusted certificates: load the server's CA into sips trusted certificates on the phone")
	}
	if p.Server.Transport == TransportTLS && p.Server.TLSMinVersion == "1.3" {
		warn("Mitel documents no lowest TLS version for SIP; the phone negotiates")
	}
	srtp := map[string]int{SRTPOff: 0, SRTPOptional: 1, SRTPRequired: 2}[p.Server.SRTP]
	for i := range m.Lines {
		l := mitelLine{N: i + 1}
		if i < len(p.Lines) {
			pl := p.Lines[i]
			for field, val := range map[string]string{"user": pl.User, "password": pl.Password, "voicemail_number": pl.VoicemailNumber} {
				if strings.Contains(val, `"`) {
					return nil, invalid(fmt.Sprintf("lines[%d].%s", i, field), "a Mitel configuration file cannot carry a double quote")
				}
			}
			name, label := pl.DisplayName, pl.Label
			if label == "" {
				label = pl.Extension
			}
			if strings.Contains(name+label, `"`) {
				warn("line %d: Mitel cannot carry a double quote in a name; the phone shows none", i+1)
				name, label = strings.ReplaceAll(name, `"`, ""), strings.ReplaceAll(label, `"`, "")
			}
			l = mitelLine{N: i + 1, Active: true, User: pl.User, Password: pl.Password, DisplayName: name, Label: label,
				Host: p.Server.Host, Port: p.Server.Port, Expires: p.Server.RegisterSeconds, SRTP: srtp, Voicemail: pl.VoicemailNumber}
			if pl.AutoAnswer {
				warn("set auto answer for line %d on the Mitel phone", i+1)
			}
		}
		d.Lines = append(d.Lines, l)
	}
	slots, err := placeKeys(p, m)
	if err != nil {
		return nil, err
	}
	family := m.Vars["keys"]
	for _, s := range slots {
		k := mitelKey{Name: family + strconv.Itoa(s.Position), Type: mitelKeyTypes[s.Kind], Line: s.Line}
		if s.Module > 0 {
			k.Name = "expmod" + strconv.Itoa(s.Module) + " key" + strconv.Itoa(s.Position)
		}
		switch s.Kind {
		case KeyBLF, KeySpeedDial, KeyDTMF, KeyIntercom, KeyPark:
			k.Value = s.Value
		case KeyVoicemail:
			if s.Line <= len(p.Lines) {
				k.Value = p.Lines[s.Line-1].VoicemailNumber
			}
		}
		if s.Set {
			if strings.Contains(s.Label+k.Value, `"`) {
				warn("key %d: Mitel cannot carry a double quote; the key stays empty", s.Index)
				k = mitelKey{Name: k.Name, Type: "none", Line: s.Line}
			} else {
				k.Label = s.Label
			}
		}
		d.Keys = append(d.Keys, k)
	}
	if p.AdminPassword != "" {
		if p.AdminPassword == redactedPassword || mitelAdminPassword.MatchString(p.AdminPassword) {
			d.AdminPassword = p.AdminPassword
		} else {
			warn("Mitel takes an admin password of up to 15 letters and digits; the phone keeps its own")
		}
	}
	if len(p.NTPServers) > 0 {
		d.TimeServer = p.NTPServers[0]
	}
	if len(p.NTPServers) > 1 {
		warn("NeoPBX gives Mitel phones one time server")
	}
	d.TimeZone = lookup(v, "time_zone", p.TimeZone, "time zone", warn)
	if p.Language != "" {
		warn("Mitel loads languages as language packs; set the language on the phone")
	}
	if p.Country != "" {
		warn("set the Mitel call progress tones on the phone")
	}
	if p.Network.VLANID != 0 {
		d.VLAN = p.Network.VLANID
	}
	d.SyslogOff = p.SyslogOff()
	if p.Syslog != nil {
		d.LogServer, d.LogPort = p.Syslog.Host, p.Syslog.Port
		if d.LogPort == 0 {
			d.LogPort = 514
		}
	}
	// "auto resync mode" 1 checks the configuration files once a day at
	// "auto resync time"
	switch p.ResyncMinutes {
	case 0:
	case 24 * 60:
		d.DailyResync = true
	default:
		warn("Mitel phones resync once a day, not every %d minutes; NeoPBX sets the daily check", p.ResyncMinutes)
		d.DailyResync = true
	}
	if pb := p.Phonebook; pb != nil {
		// The file has no way to write a quotation mark
		named := *pb
		named.Name = csvField(pb.Name)
		d.Phonebook = &named
	}
	if len(p.Paging) > 0 || p.Firmware != nil {
		warn("set the Mitel paging and firmware on the phone")
	}
	return d, nil
}
