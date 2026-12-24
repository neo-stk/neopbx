package provisioning

import (
	"regexp"
	"strings"
	"text/template"
)

// The Auerswald driver writes one settings file per COMfortel D-series
// phone, a configuration of the settings sections the Auerswald DokuWiki
// documents (identities, provisioning, timeAndDate, locales; settings
// version 1.34.0). The phone's provisioning URL may hold the marker {mac},
// which it replaces with its MAC address in upper case without colons
// ("Provisioning", Marker replacement); NeoPBX gives it
// .../auerswald-{mac}.xml. DHCP options 66 and 67 combine to one URL, so
// option 67 "auerswald-<MACADR>.xml" on the MAC path reaches the
// bootstrap file: a reference file whose one URL is the phone's own.

func init() {
	driverMakers["auerswald"] = func(v *Vendor) (Driver, error) {
		d, err := newTemplateDriver(v, template.FuncMap{"x": xmlText}, auerswaldView)
		if err != nil {
			return nil, err
		}
		return &auerswaldDriver{d}, nil
	}
}

type auerswaldDriver struct{ *templateDriver }

var (
	auerswaldFile = regexp.MustCompile(`^auerswald-([0-9A-Fa-f]{12})\.xml$`)
	// The documents name no User-Agent; the parser takes a header that
	// names the maker or the product line and a D model
	auerswaldUA = regexp.MustCompile(`(?i)(?:auerswald|fontevo|comfortel)\b.*?\bD-?([0-9]{3})\b(?:[/ ;(]+v?([0-9]+(?:\.[0-9]+)+))?`)
)

func auerswaldFileName(mac string) string { return "auerswald-" + strings.ToUpper(mac) + ".xml" }

func (d *auerswaldDriver) Files(_ *Model, mac string) []FileSpec {
	return []FileSpec{{Name: auerswaldFileName(mac), Kind: FileConfig, Template: "configuration.xml.tmpl", Secret: true, ContentType: provisioningXML}}
}

func (d *auerswaldDriver) PhoneURL(folder string) string { return folder + "auerswald-{mac}.xml" }

func (d *auerswaldDriver) BootstrapFile(name string) (FileSpec, string, bool) {
	m := auerswaldFile.FindStringSubmatch(name)
	if m == nil {
		return FileSpec{}, "", false
	}
	mac, _ := NormalizeMAC(m[1])
	return FileSpec{Name: name, Kind: FileBootstrap, Template: "references.xml.tmpl", Secret: true, ContentType: provisioningXML}, mac, true
}

func (d *auerswaldDriver) ParseUserAgent(header string) (UserAgent, bool) {
	m := auerswaldUA.FindStringSubmatch(header)
	if m == nil {
		return UserAgent{}, false
	}
	return UserAgent{Model: "D" + m[1], Firmware: m[2], MAC: macInUserAgent(header)}, true
}

type auerswaldIdentity struct {
	Active                                 bool
	User, Password, DisplayName, Registrar string
	Port, RegisterMinutes                  int
	Protocol, SRTP, Voicemail              string
	Secure                                 bool
	Codecs                                 []string
}

type auerswaldData struct {
	ModelName, MACColons, PhoneURL    string
	Identities                        []auerswaldIdentity
	ProvisioningURL, SIPSender        string
	Language, Location, TimeZone, NTP string
	WriteProvisioning, WriteTime      bool
	// Authority is the server's authority as PEM, "" for a public one
	Authority string
}

func auerswaldView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	m := in.Model
	d := auerswaldData{ModelName: m.Name, MACColons: FormatMAC(in.MAC)}
	if spec.Kind == FileBootstrap {
		d.PhoneURL = strings.ReplaceAll(in.PhoneURL, "{mac}", strings.ToUpper(in.MAC))
		return d, nil
	}
	p := in.Profile
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s holds %d identities", m.Name, m.Lines)
	}
	d.Authority = strings.Join(in.Trust.pems(), "\n")
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	// G.711 is one entry for both laws
	var names []string
	for _, c := range codecs {
		if n := v.Maps["codecs"][c]; !contains(names, n) {
			names = append(names, n)
		}
	}
	protocol := map[string]string{TransportUDP: "udp", TransportTCP: "tcp", TransportTLS: "tcp"}[p.Server.Transport]
	srtp := map[string]string{SRTPOff: "disabled", SRTPOptional: "optional", SRTPRequired: "mandatory"}[p.Server.SRTP]
	if p.Server.TLSMinVersion == "1.3" {
		warn("Auerswald documents no setting for the lowest TLS version; the phone negotiates")
	}
	// registerInterval takes 5 to 60 minutes
	minutes := min(max((p.Server.RegisterSeconds+59)/60, 5), 60)
	if minutes*60 != p.Server.RegisterSeconds {
		warn("Auerswald registers for 5 to 60 whole minutes; the phone registers for %d", minutes)
	}
	for i := range m.Lines {
		if i >= len(p.Lines) {
			d.Identities = append(d.Identities, auerswaldIdentity{})
			continue
		}
		l := p.Lines[i]
		if l.AutoAnswer {
			warn("set auto answer for identity %d on the Auerswald phone", i+1)
		}
		d.Identities = append(d.Identities, auerswaldIdentity{Active: true, User: l.User, Password: l.Password,
			DisplayName: l.DisplayName, Registrar: p.Server.Host, Port: p.Server.Port, RegisterMinutes: minutes,
			Protocol: protocol, SRTP: srtp, Secure: p.Server.Transport == TransportTLS, Voicemail: l.VoicemailNumber,
			Codecs: names})
	}
	if p.ProvisioningURL != "" {
		// Only NeoPBX's own URL from now on: no DHCP, redirect or
		// multicast source can take the phone elsewhere. check-sync is
		// accepted from the SIP server alone
		d.WriteProvisioning = true
		d.ProvisioningURL = p.ProvisioningURL
		d.SIPSender = p.Server.Host
	}
	if p.ResyncMinutes != 0 && p.ResyncMinutes != 24*60 {
		warn("Auerswald phones fetch their files at start and once a day, not every %d minutes", p.ResyncMinutes)
	}
	d.Language = lookup(v, "language", p.Language, "language", warn)
	d.Location = lookup(v, "tones", p.Country, "country", warn)
	d.TimeZone = lookup(v, "time_zone", p.TimeZone, "time zone", warn)
	if len(p.NTPServers) > 0 {
		d.NTP = p.NTPServers[0]
	}
	if len(p.NTPServers) > 1 {
		warn("Auerswald phones take one time server")
	}
	d.WriteTime = d.TimeZone != "" || d.NTP != ""
	if p.AdminPassword != "" {
		warn("Auerswald takes the admin password only as a hash the phone's web interface makes; set it on the phone")
	}
	if len(p.Keys) > 0 {
		warn("the Auerswald driver does not set function keys yet")
	}
	if p.Phonebook != nil || len(p.Paging) > 0 || p.Syslog != nil || p.Firmware != nil {
		warn("set the Auerswald phone book, paging, syslog and firmware on the phone")
	}
	if p.Network.VLANID != 0 {
		warn("set the Auerswald VLAN on the phone")
	}
	return d, nil
}
