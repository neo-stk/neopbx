package provisioning

import (
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"text/template"
)

// The Avaya driver writes the scripts of a J100 phone in Open SIP
// ("Installing and Administering Avaya J100 Series SIP IP Phones in Open
// SIP", Release 4.0.11). The phone fetches J100Supgrade.txt, which GETs
// 46xxsettings.txt, which GETs $MACADDR.txt, the MAC address in lower
// case. The first two are the same for every phone; the last holds the
// SIP login. On the MAC path $MACADDR.txt moves the phone to its own
// folder, as the guide's MAC address file on a cloud server does: an
// empty HTTPSRVR and the provider's TLSSRVR and TLSDIR.

func init() {
	driverMakers["avaya"] = func(v *Vendor) (Driver, error) {
		d, err := newTemplateDriver(v, template.FuncMap{"q": avayaQuote}, avayaView)
		if err != nil {
			return nil, err
		}
		return &avayaDriver{d}, nil
	}
}

type avayaDriver struct{ *templateDriver }

const avayaText = "text/plain; charset=utf-8"

var (
	avayaMACFile = regexp.MustCompile(`^([0-9a-f]{12})\.txt$`)
	// The guide names no User-Agent; the parser takes a header that names
	// Avaya and a J100 model
	avayaUA = regexp.MustCompile(`(?i)\bAvaya\b.*?\b(J1[2-8]9)\b(?:[/ ;(_-]+(?:SIP)?[/ _-]*v?([0-9]+(?:\.[0-9]+)+))?`)
)

// avayaPlaceholders are the scripts every phone gets alike.
var avayaPlaceholders = map[string]string{"J100Supgrade.txt": "upgrade.txt.tmpl", "46xxsettings.txt": "settings.txt.tmpl"}

func (d *avayaDriver) Files(_ *Model, mac string) []FileSpec {
	return []FileSpec{
		{Name: "J100Supgrade.txt", Kind: FilePlaceholder, Template: "upgrade.txt.tmpl", ContentType: avayaText},
		{Name: "46xxsettings.txt", Kind: FilePlaceholder, Template: "settings.txt.tmpl", ContentType: avayaText},
		{Name: mac + ".txt", Kind: FileConfig, Template: "mac.txt.tmpl", Secret: true, Keeps: true, ContentType: avayaText},
	}
}

func (d *avayaDriver) PhoneURL(folder string) string { return folder }

func (d *avayaDriver) BootstrapFile(name string) (FileSpec, string, bool) {
	if t, ok := avayaPlaceholders[name]; ok {
		return FileSpec{Name: name, Kind: FilePlaceholder, Template: t, ContentType: avayaText, Clears: true}, "", true
	}
	if m := avayaMACFile.FindStringSubmatch(name); m != nil {
		return FileSpec{Name: name, Kind: FileBootstrap, Template: "bootstrap.txt.tmpl", Secret: true, ContentType: avayaText}, m[1], true
	}
	return FileSpec{}, "", false
}

func (d *avayaDriver) ParseUserAgent(header string) (UserAgent, bool) {
	m := avayaUA.FindStringSubmatch(header)
	if m == nil {
		return UserAgent{}, false
	}
	return UserAgent{Model: strings.ToUpper(m[1]), Firmware: m[2], MAC: macInUserAgent(header)}, true
}

// avayaQuote writes a value in double quotes: the settings file has no
// way to write a double quote inside one ("SET commands").
func avayaQuote(v any) (string, error) {
	s := fmt.Sprint(v)
	if strings.ContainsAny(s, "\"\r\n\x00") {
		return "", fmt.Errorf("a value holds a double quote or a line break")
	}
	return `"` + s + `"`, nil
}

type avayaData struct {
	ModelName, MAC                     string
	Host                               string
	Folder                             avayaFolder
	Controller, User, Password         string
	RegisterSeconds                    int
	MediaEncryption, Codecs, Voicemail string
	AdminPassword, NTP, Syslog         string
	GMTOffset, DSTOffset               string
	DSTStart, DSTStop                  string
	VLAN                               int
	SyslogOff                          bool
	LLDP                               bool
	Keys                               []string
	Authority                          string
}

// avayaFolder is a phone's own folder as the parameters of its file server
// take it.
type avayaFolder struct {
	Secure          bool
	Host, Port, Dir string
}

func avayaFolderOf(folder string) (avayaFolder, error) {
	u, err := url.Parse(folder)
	if err != nil || u.Host == "" {
		return avayaFolder{}, fmt.Errorf("provisioning: the phone URL %q has no host", folder)
	}
	f := avayaFolder{Secure: u.Scheme == "https", Host: u.Hostname(), Port: u.Port(), Dir: strings.Trim(u.Path, "/")}
	if f.Port == "" {
		f.Port = map[bool]string{true: "443", false: "80"}[f.Secure]
	}
	return f, nil
}

// avayaAdminPassword is what ADMIN_PASSWORD takes: 6 to 31 letters and
// digits
var avayaAdminPassword = regexp.MustCompile(`^[A-Za-z0-9]{6,31}$`)

func avayaView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	m := in.Model
	d := avayaData{MAC: in.MAC}
	switch spec.Kind {
	case FilePlaceholder:
		// The same for every phone: no model, no MAC address
		return d, nil
	case FileBootstrap:
		var err error
		d.Folder, err = avayaFolderOf(in.PhoneURL)
		return d, err
	}
	p := in.Profile
	d.ModelName = m.Name
	if p.ProvisioningURL != "" {
		// The settings file goes before DHCP option 242 ("Precedence of the
		// administration methods"), so the phone keeps to its own folder
		var err error
		if d.Folder, err = avayaFolderOf(p.ProvisioningURL); err != nil {
			return nil, err
		}
	}
	// File names in the phone's own folder (TLSDIR), one per certificate, at
	// most ten (MAX_TRUSTCERTS)
	files := in.Trust.urls(9)
	for i, u := range files {
		files[i] = path.Base(u)
	}
	d.Authority = strings.Join(files, ",")
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s registers one SIP account", m.Name)
	}
	if p.Server.Transport == TransportTLS && !contains(m.TLSVersions, p.Server.TLSMinVersion) {
		return nil, invalid("server.tls_min_version", "the %s does not support TLS %s", m.Name, p.Server.TLSMinVersion)
	}
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	var names []string
	for _, c := range codecs {
		names = append(names, v.Maps["codecs"][c])
	}
	d.Codecs = strings.Join(names, ",")
	host := p.Server.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	d.Controller = host + ":" + strconv.Itoa(p.Server.Port) + ";transport=" + p.Server.Transport
	d.Host = p.Server.Host
	if net.ParseIP(p.Server.Host) != nil {
		warn("Avaya takes only a DNS name as SIP server in Open SIP; the phone may not register to an address")
	}
	// aescm128-hmac80 first, then none when SRTP is optional ("MEDIAENCRYPTION")
	d.MediaEncryption = map[string]string{SRTPOff: "9", SRTPOptional: "1,9", SRTPRequired: "1"}[p.Server.SRTP]
	d.RegisterSeconds = p.Server.RegisterSeconds
	if len(p.Lines) > 0 {
		l := p.Lines[0]
		// A value in the script sits in double quotes, with no way to
		// write one inside
		for field, val := range map[string]string{"lines[0].user": l.User, "lines[0].password": l.Password, "lines[0].voicemail_number": l.VoicemailNumber} {
			if strings.Contains(val, `"`) {
				return nil, invalid(field, "an Avaya settings file cannot carry a double quote")
			}
		}
		d.User, d.Password, d.Voicemail = l.User, l.Password, l.VoicemailNumber
		if l.AutoAnswer {
			warn("set auto answer on the Avaya phone")
		}
	}
	if p.AdminPassword != "" {
		if p.AdminPassword == redactedPassword || avayaAdminPassword.MatchString(p.AdminPassword) {
			d.AdminPassword = p.AdminPassword
		} else {
			warn("Avaya takes an admin password of 6 to 31 letters and digits; the phone keeps its own")
		}
	}
	d.NTP = strings.Join(p.NTPServers, ",")
	if tz := lookup(v, "time_zone", p.TimeZone, "time zone", warn); tz != "" {
		parts := strings.Split(tz, "|")
		d.GMTOffset, d.DSTOffset, d.DSTStart, d.DSTStop = parts[0], parts[1], parts[2], parts[3]
	}
	if p.Network.VLANID != 0 {
		d.VLAN = p.Network.VLANID
	}
	d.LLDP = p.Network.LLDP
	d.SyslogOff = p.SyslogOff()
	if p.Syslog != nil {
		d.Syslog = p.Syslog.Host
	}
	slots, err := placeKeys(p, m)
	if err != nil {
		return nil, err
	}
	for _, s := range slots {
		if !s.Set {
			continue
		}
		key := "Key=" + strconv.Itoa(s.Position) + ";"
		switch s.Kind {
		case KeyLine:
			key += "Type=line;Name=primary;attr1=1"
		case KeyBLF:
			key += "Type=feature;Name=blf;attr1=" + s.Value
		case KeySpeedDial:
			key += "Type=autodial;Name=autodial;attr1=" + s.Value
		case KeyNone:
			continue
		default:
			warn("Avaya has no %s key in Open SIP; key %d stays as it is", s.Kind, s.Index)
			continue
		}
		if s.Label != "" {
			if strings.ContainsAny(s.Label, "\";=") {
				warn("key %d: Avaya cannot carry \", ; or = in a label; the phone shows its own", s.Index)
			} else {
				key += ";Label=" + s.Label
			}
		}
		d.Keys = append(d.Keys, key+";Forced")
	}
	if p.Language != "" {
		warn("Avaya loads languages from its own language files; set the language on the phone")
	}
	if p.Country != "" {
		warn("set the Avaya call progress tones on the phone")
	}
	if p.ResyncMinutes != 0 {
		warn("Avaya phones fetch their scripts at start; set a polling time on the phone")
	}
	if p.Phonebook != nil || len(p.Paging) > 0 || p.Firmware != nil {
		warn("set the Avaya phone book, paging and firmware on the phone")
	}
	return d, nil
}
