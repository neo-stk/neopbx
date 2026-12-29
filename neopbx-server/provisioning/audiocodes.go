package provisioning

import (
	"regexp"
	"strings"
	"text/template"
)

// The AudioCodes driver writes one configuration file per 400HD phone,
// <MAC>.cfg, of name=value lines ("File Syntax", 400HD Series IP Phones
// Administrator's Manual Ver. 3.5.1). The phone's own URL is a static
// provisioning URL that names its file. On the
// MAC path the same name moves the phone there: provisioning/method
// Static and provisioning/configuration/url. Yealink spells the MAC file
// alike; decideMAC lets the phone's own vendor answer.

func init() {
	driverMakers["audiocodes"] = func(v *Vendor) (Driver, error) {
		d, err := newTemplateDriver(v, template.FuncMap{"v": noLineBreak}, audiocodesView)
		if err != nil {
			return nil, err
		}
		return &audiocodesDriver{d}, nil
	}
}

type audiocodesDriver struct{ *templateDriver }

var (
	audiocodesMACFile = regexp.MustCompile(`^([0-9A-Fa-f]{12})\.cfg$`)
	// The manual names no User-Agent; the parser takes a header that names
	// AudioCodes and a 400HD model
	audiocodesUA = regexp.MustCompile(`(?i)\bAudioCodes\b.*?\b(425HD|445HD|C450HD)\b(?:[/ ;(_-]+v?([0-9]+(?:\.[0-9]+)+))?`)
)

func (d *audiocodesDriver) Files(_ *Model, mac string) []FileSpec {
	return []FileSpec{{Name: mac + ".cfg", Kind: FileConfig, Template: "mac.cfg.tmpl", Secret: true, ContentType: "text/plain; charset=utf-8"}}
}

func (d *audiocodesDriver) PhoneURL(folder string) string { return folder }

// PhoneFileURL names the phone's own file: the static provisioning URL
// takes a file name ("provisioning/configuration/url").
func (d *audiocodesDriver) PhoneFileURL(folder string, _ *Model, mac string) (string, bool) {
	return folder + mac + ".cfg", true
}

func (d *audiocodesDriver) BootstrapFile(name string) (FileSpec, string, bool) {
	m := audiocodesMACFile.FindStringSubmatch(name)
	if m == nil {
		return FileSpec{}, "", false
	}
	mac, _ := NormalizeMAC(m[1])
	return FileSpec{Name: name, Kind: FileBootstrap, Template: "bootstrap.cfg.tmpl", Secret: true, ContentType: "text/plain; charset=utf-8"}, mac, true
}

func (d *audiocodesDriver) ParseUserAgent(header string) (UserAgent, bool) {
	m := audiocodesUA.FindStringSubmatch(header)
	if m == nil {
		return UserAgent{}, false
	}
	return UserAgent{Model: strings.ToUpper(m[1]), Firmware: m[2], MAC: macInUserAgent(header)}, true
}

type audiocodesLine struct {
	N                           int
	Active                      bool
	User, Password, DisplayName string
}

type audiocodesKey struct {
	N, Line             int
	Type, Label, Number string
}

type audiocodesData struct {
	ModelName, PhoneURL               string
	Host, Transport, SRTP             string
	Port, Expires, VLAN, VLANPriority int
	Codecs                            []string
	Lines                             []audiocodesLine
	Keys                              []audiocodesKey
	Voicemail, NTP, NTP2, GMTOffset   string
	Language, ProvisioningURL         string
	// AuthorityURLs are the addresses of the authorities, one each
	AuthorityURLs []string
	PhonebookURL  string
}

// audiocodesKeyIndex is the n of personal_settings/functional_key/n for a
// key ("Configuring Function and Programmable Keys"): the 445HD numbers
// function keys 1-12 as 0-11 and 13-33 as 18-38; the 425HD and C450HD
// their keys 1-8 as 0-7, the C450HD's module keys from 8.
func audiocodesKeyIndex(m *Model, s keySlot) int {
	if s.Module > 0 {
		return m.LineKeys + s.Position - 1
	}
	if m.Name == "445HD" && s.Position > 12 {
		return s.Position + 5
	}
	return s.Position - 1
}

func audiocodesView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	m := in.Model
	d := audiocodesData{ModelName: m.Name}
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
	for _, c := range codecsFor(p, m, warn) {
		d.Codecs = append(d.Codecs, v.Maps["codecs"][c])
	}
	if len(d.Codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	if len(d.Codecs) > 5 {
		warn("AudioCodes takes five codecs; the phone gets the first five")
		d.Codecs = d.Codecs[:5]
	}
	d.Host, d.Port, d.Expires = p.Server.Host, p.Server.Port, p.Server.RegisterSeconds
	d.Transport = strings.ToUpper(p.Server.Transport)
	d.SRTP = map[string]string{SRTPOff: "DoNotSupportEncryption", SRTPOptional: "SupportEncryption", SRTPRequired: "RequireEncryption"}[p.Server.SRTP]
	for i := range m.Lines {
		l := audiocodesLine{N: i}
		if i < len(p.Lines) {
			pl := p.Lines[i]
			l = audiocodesLine{N: i, Active: true, User: pl.User, Password: pl.Password, DisplayName: pl.DisplayName}
			if pl.AutoAnswer {
				warn("set auto answer for line %d on the AudioCodes phone", i+1)
			}
			if pl.VoicemailNumber != "" {
				if d.Voicemail == "" {
					d.Voicemail = pl.VoicemailNumber
				} else if d.Voicemail != pl.VoicemailNumber {
					warn("AudioCodes has one voicemail number for all lines; line %d keeps %s", i+1, d.Voicemail)
				}
			}
		}
		d.Lines = append(d.Lines, l)
	}
	slots, err := placeKeys(p, m)
	if err != nil {
		return nil, err
	}
	for _, s := range slots {
		k := audiocodesKey{N: audiocodesKeyIndex(m, s), Line: s.Line - 1, Type: "EMPTY"}
		switch s.Kind {
		case KeyLine:
			k.Type = "SIP_ACCOUNT"
		case KeySpeedDial:
			k.Type, k.Number = "SPEED_DIAL", s.Value
		case KeyNone:
		default:
			warn("AudioCodes has no %s key; key %d stays empty", s.Kind, s.Index)
		}
		if k.Type != "EMPTY" {
			k.Label = s.Label
		}
		d.Keys = append(d.Keys, k)
	}
	if len(p.NTPServers) > 0 {
		d.NTP = p.NTPServers[0]
	}
	if len(p.NTPServers) > 1 {
		d.NTP2 = p.NTPServers[1]
	}
	if tz := lookup(v, "time_zone", p.TimeZone, "time zone", warn); tz != "" {
		d.GMTOffset = tz
		warn("set the AudioCodes daylight saving dates on the phone")
	}
	d.Language = lookup(v, "language", p.Language, "language", warn)
	if p.Network.VLANID != 0 {
		d.VLAN, d.VLANPriority = p.Network.VLANID, p.Network.VLANPriority
	}
	d.ProvisioningURL, d.AuthorityURLs = p.ProvisioningURL, in.Trust.urls(5)
	if p.AdminPassword != "" {
		warn("AudioCodes takes the admin password only encrypted by its own tool; set it on the phone")
	}
	if p.Country != "" {
		warn("set the AudioCodes call progress tones on the phone")
	}
	if p.ResyncMinutes != 0 {
		warn("set the AudioCodes provisioning period on the phone")
	}
	if p.Phonebook != nil {
		d.PhonebookURL = p.Phonebook.URL
	}
	if len(p.Paging) > 0 || p.Syslog != nil || p.Firmware != nil {
		warn("set the AudioCodes paging, syslog and firmware on the phone")
	}
	return d, nil
}
