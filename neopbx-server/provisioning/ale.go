package provisioning

import (
	"regexp"
	"strings"
	"text/template"
)

// The ALE driver writes one settings file per Alcatel-Lucent Enterprise
// Myriad phone, config.<mac>.xml with <setting id value override/>
// entries, as the template of the Cloud Edition and Myriad Series SIP
// Phones Deployment Guide shows. The phone fetches it from its Auto
// Provision URL. The guide names no setting for that URL, so NeoPBX
// cannot move a phone from the MAC path to its own URL: the URL is typed
// in under Settings > Auto Provision, and a URL from DHCP option 66 takes
// precedence over it.

func init() {
	driverMakers["ale"] = func(v *Vendor) (Driver, error) {
		d, err := newTemplateDriver(v, template.FuncMap{"x": xmlText}, aleView)
		if err != nil {
			return nil, err
		}
		return &aleDriver{d}, nil
	}
}

type aleDriver struct{ *templateDriver }

// The documents name no User-Agent; the parser takes a header that names
// the maker and a Myriad model
var aleUA = regexp.MustCompile(`(?i)\b(?:ALE|Alcatel(?:-Lucent)?(?: Enterprise)?)\b.*?\b(M[357])\b(?:[/ ;(]+v?([0-9]+(?:\.[0-9]+)+))?`)

func (d *aleDriver) Files(_ *Model, mac string) []FileSpec {
	return []FileSpec{{Name: "config." + mac + ".xml", Kind: FileConfig, Template: "config.xml.tmpl", Secret: true, ContentType: provisioningXML}}
}

func (d *aleDriver) PhoneURL(folder string) string { return folder }

func (d *aleDriver) BootstrapFile(string) (FileSpec, string, bool) {
	// No setting moves the phone to another provisioning URL
	return FileSpec{}, "", false
}

func (d *aleDriver) ParseUserAgent(header string) (UserAgent, bool) {
	m := aleUA.FindStringSubmatch(header)
	if m == nil {
		return UserAgent{}, false
	}
	return UserAgent{Model: strings.ToUpper(m[1]), Firmware: m[2], MAC: macInUserAgent(header)}, true
}

type aleAccount struct {
	N, Port, Expires, Transport, SRTP int
	Active, AutoAnswer                bool
	User, Password, DisplayName       string
	Label, Host, Codecs, Voicemail    string
}

type aleKey struct {
	Position, Type, Account int
	Label, Number           string
}

type aleData struct {
	ModelName, MACColons string
	Accounts             []aleAccount
	Keys                 []aleKey
	AdminPassword, NTP   string
	NTPSeconds           int
	UTCOffset, Location  string
	DNDOn, DNDOff        string
}

// aleKeyTypes are the program key types of a Myriad phone ("Program Key
// for Myriad Phone")
var aleKeyTypes = map[KeyKind]int{
	KeyNone: 0, KeySpeedDial: 1, KeyVoicemail: 5, KeyDTMF: 14, KeyPark: 17, KeyIntercom: 21, KeyBLF: 59, KeyLine: 60,
}

func aleView(v *Vendor, _ FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	p, m := in.Profile, in.Model
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s holds %d SIP accounts", m.Name, m.Lines)
	}
	if p.Server.Transport == TransportTLS && !contains(m.TLSVersions, p.Server.TLSMinVersion) {
		return nil, invalid("server.tls_min_version", "the %s does not support TLS %s", m.Name, p.Server.TLSMinVersion)
	}
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	var payloads []string
	for _, c := range codecs {
		payloads = append(payloads, v.Maps["codecs"][c])
	}
	slots, err := placeKeys(p, m)
	if err != nil {
		return nil, err
	}
	d := aleData{ModelName: m.Name, MACColons: FormatMAC(in.MAC), AdminPassword: p.AdminPassword, DNDOn: p.DNDOn, DNDOff: p.DNDOff}
	transport := map[string]int{TransportUDP: 0, TransportTCP: 1, TransportTLS: 2}[p.Server.Transport]
	srtp := map[string]int{SRTPOff: 0, SRTPOptional: 1, SRTPRequired: 2}[p.Server.SRTP]
	for i := range m.Lines {
		a := aleAccount{N: i + 1}
		if i < len(p.Lines) {
			l := p.Lines[i]
			label := l.Label
			if label == "" {
				label = l.Extension
			}
			a = aleAccount{N: i + 1, Active: true, User: l.User, Password: l.Password, DisplayName: l.DisplayName,
				Label: label, Host: p.Server.Host, Port: p.Server.Port, Expires: p.Server.RegisterSeconds,
				Transport: transport, SRTP: srtp, Codecs: strings.Join(payloads, ";"), Voicemail: l.VoicemailNumber,
				AutoAnswer: l.AutoAnswer}
		}
		d.Accounts = append(d.Accounts, a)
	}
	for _, s := range slots {
		k := aleKey{Position: s.Position, Type: aleKeyTypes[s.Kind], Account: s.Line, Label: s.Label}
		switch s.Kind {
		case KeyLine:
			k.Account = s.Line
		case KeyBLF, KeySpeedDial, KeyDTMF, KeyIntercom, KeyPark:
			k.Number = s.Value
		}
		d.Keys = append(d.Keys, k)
	}
	if len(p.NTPServers) > 0 {
		d.NTP = p.NTPServers[0]
	}
	if len(p.NTPServers) > 1 {
		warn("ALE phones take one time server")
	}
	d.NTPSeconds = p.NTPIntervalSeconds
	if tz := lookup(v, "time_zone", p.TimeZone, "time zone", warn); tz != "" {
		// "<offset> <location>"; the guide's template sets daylight
		// saving to 2 with a location
		d.UTCOffset, d.Location, _ = strings.Cut(tz, " ")
	}
	if p.Language != "" {
		warn("the ALE guide lists no codes for the display language; set it on the phone")
	}
	if p.Country != "" {
		warn("the ALE guide lists no codes for the call progress tones; set them on the phone")
	}
	if p.ResyncMinutes != 0 {
		warn("set the ALE phone's configuration file polling on the phone")
	}
	if p.Phonebook != nil || len(p.Paging) > 0 || p.Syslog != nil || p.Firmware != nil {
		warn("set the ALE phone book, paging, syslog and firmware on the phone")
	}
	if p.Network != (Network{}) {
		warn("set the ALE VLAN and LLDP on the phone")
	}
	return d, nil
}
