package provisioning

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template"
)

// The Snom driver writes one XML settings file per phone for the D1xx,
// D3xx, D7xx and D8xx desk phones on firmware 10.1. The phone gets the URL
// https://.../snom-{mac}.xml: with {mac} in the setting URL the phone
// fetches that one file, with its MAC in place of {mac} (Snom Service Hub,
// "Auto Provisioning", step 2). The settings and their values follow the
// Service Hub's setting pages (vendor.json, sources). The M300, M400, M700
// and M900 DECT bases take the same file names in another format
// (snom_dect.go).

func init() { driverMakers["snom"] = newSnomDriver }

type snomDriver struct{ *templateDriver }

func newSnomDriver(v *Vendor) (Driver, error) {
	td, err := newTemplateDriver(v, template.FuncMap{"x": xmlText, "t": noLineBreak, "inc": func(i int) int { return i + 1 }}, snomView)
	if err != nil {
		return nil, err
	}
	return &snomDriver{td}, nil
}

// xmlText escapes a value for XML text and attributes.
func xmlText(s string) (string, error) {
	if _, err := noLineBreak(s); err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return "", err
	}
	return b.String(), nil
}

func snomFileName(mac string) string { return "snom-" + strings.ToUpper(mac) + ".xml" }

func (d *snomDriver) Files(m *Model, mac string) []FileSpec {
	tmpl := "settings.xml.tmpl"
	switch {
	case snomDECT(m):
		tmpl = "dect.xml.tmpl"
	case snomVtech(m):
		// The C620 reads the file named in its URL whatever its extension
		// (provisioning.server_address)
		return []FileSpec{{Name: snomFileName(mac), Kind: FileConfig, Template: "vtech.cfg.tmpl", Secret: true, Keeps: true, ContentType: "text/plain; charset=utf-8"}}
	}
	return []FileSpec{{Name: snomFileName(mac), Kind: FileConfig, Template: tmpl, Secret: true, Keeps: !snomDECT(m), ContentType: "application/xml; charset=utf-8"}}
}

func (d *snomDriver) PhoneURL(folder string) string { return folder + "snom-{mac}.xml" }

// PhoneFileURL: the C520 takes no MAC macro in its server address; it
// fetches only the file a URL names (C520 WiMi Administrator and
// Provisioning Manual, "The Provisioning Process"), so its URL names its
// own file with the MAC address written in.
func (d *snomDriver) PhoneFileURL(folder string, m *Model, mac string) (string, bool) {
	if m == nil || m.Vars["file_url"] != "own" {
		return "", false
	}
	return folder + snomFileName(mac), true
}

var (
	// Without a file name in the setting URL (DHCP option 66), a phone
	// asks for <phone type>.htm and <phone type>-<MAC>.htm, such as
	// snomD345.htm and snomD345-000413A11FA7.htm ("Auto Provisioning"); a
	// DECT base snomM900.htm and snomM900-<MAC>.htm ("DECT M-Series
	// Provisioning"); a C620 snomC620.htm and snomC620-<MAC>.htm, or
	// C620.cfg and C620_<MAC>.cfg (C620 Administrator and Provisioning
	// Manual, provisioning.server_address and "The Provisioning Process");
	// a C520 C520-WiMi.cfg and C520-WiMi_<MAC>.cfg (C520 WiMi manual, the
	// same section).
	snomTypeFile    = regexp.MustCompile(`^snom(D[0-9]{3}[A-Za-z]*|M[0-9]{3}|C[0-9]{3}|PA1P|SP[0-9]{3})\.htm$`)
	snomTypeMACFile = regexp.MustCompile(`^snom(D[0-9]{3}[A-Za-z]*|M[0-9]{3}|C[0-9]{3}|PA1P|SP[0-9]{3})-([0-9A-Fa-f]{12})\.htm$`)
	snomCfgFile     = regexp.MustCompile(`^(C[0-9]{3}(?:-WiMi)?)(?:_([0-9A-Fa-f]{12}))?\.cfg$`)
	snomOwnFile     = regexp.MustCompile(`^snom-([0-9A-Fa-f]{12})\.xml$`)
	// The PA1+ announcement system and the SP800 desk phone terminal run
	// the desk phones' firmware as phone types PA1P and SP800 (10.1.226.13
	// Release, downloads snomPA1P-... and snomSP800-...).
	// The phone's User-Agent is "Mozilla/4.0 (compatible; $(firmware_version)
	// $(uboot_version) $(mac) ...)" (setting http_user_agent_string); the
	// firmware_version setting starts with the phone type, and SIP
	// answers carry "snomD345/10.1.39.11" (setting challenge_checksync).
	// A DECT base sends "Mozilla/69.0 (compatible; Snom M900 4.50.0005
	// <MAC>)" (Provisioning Guide M900, M700, M300, "User Agent"), a C620
	// "snomC620/1.0.5.17 (MAC=000413BB0634)" in SIP (setting
	// sip_account.mac_info_in_every_sip_message).
	snomUA = regexp.MustCompile(`(?i)\bsnom ?(D[0-9]{3}[A-Z]*|M[0-9]{3}|C[0-9]{3}|PA1P|SP[0-9]{3})(?:-SIP)?[/ ]+([0-9]+(?:\.[0-9]+)+)`)
)

// BootstrapFile: the MAC path takes the names a phone asks for after DHCP
// option 66 and snom-<MAC>.xml, the name NeoPBX hands out over SIP PnP.
func (d *snomDriver) BootstrapFile(name string) (FileSpec, string, bool) {
	boot := FileSpec{Name: name, Kind: FileBootstrap, Template: "bootstrap.xml.tmpl", Secret: true, ContentType: "application/xml; charset=utf-8"}
	vtechBoot := FileSpec{Name: name, Kind: FileBootstrap, Template: "bootstrap-vtech.cfg.tmpl", Secret: true, ContentType: "text/plain; charset=utf-8"}
	vtechEmpty := FileSpec{Name: name, Kind: FilePlaceholder, Template: "placeholder-vtech.cfg.tmpl", ContentType: "text/plain; charset=utf-8"}
	if m := snomCfgFile.FindStringSubmatch(name); m != nil {
		if m[2] == "" {
			return vtechEmpty, "", true
		}
		mac, _ := NormalizeMAC(m[2])
		return vtechBoot, mac, true
	}
	if m := snomTypeMACFile.FindStringSubmatch(name); m != nil {
		mac, _ := NormalizeMAC(m[2])
		if strings.HasPrefix(m[1], "C") {
			return vtechBoot, mac, true
		}
		return boot, mac, true
	}
	if m := snomOwnFile.FindStringSubmatch(name); m != nil {
		mac, _ := NormalizeMAC(m[1])
		return boot, mac, true
	}
	if m := snomTypeFile.FindStringSubmatch(name); m != nil {
		tmpl := "placeholder.xml.tmpl"
		switch m[1][0] {
		case 'M':
			tmpl = "placeholder-dect.xml.tmpl"
		case 'C':
			return vtechEmpty, "", true
		}
		return FileSpec{Name: name, Kind: FilePlaceholder, Template: tmpl, ContentType: "application/xml; charset=utf-8"}, "", true
	}
	return FileSpec{}, "", false
}

func (d *snomDriver) ParseUserAgent(ua string) (UserAgent, bool) {
	m := snomUA.FindStringSubmatch(ua)
	if m == nil {
		return UserAgent{}, false
	}
	return UserAgent{Model: strings.ToUpper(m[1]), Firmware: m[2], MAC: macInUserAgent(ua)}, true
}

type snomAccount struct {
	N int
	Line
	Outbound, SRTP, SAVP, Codecs string
	Expiry                       int
}

type snomKey struct {
	Idx            int
	Context, Label string
	Value          string
}

type snomData struct {
	*Profile
	ModelName, MACColons, PhoneURL, OwnFile string
	Accounts                                []snomAccount
	UnusedAccounts                          []int
	LanguageName, WebLanguage, TimeZone     string
	Tones, NTP                              string
	NTPRefresh                              int
	WebServerLogin                          bool
	Keys                                    []snomKey
	Syslog, UpdatePolicy, FirmwareURL       string
	RefreshSeconds                          int
	// WritesPhonebook: the model loads a remote directory, every PhonebookSeconds
	WritesPhonebook  bool
	PhonebookSeconds int
	// QuickTransfer is quick_transfer, "" to leave it out
	QuickTransfer string
	// EndsCalls: the unit ends every call after a time of its own (pa1_call_timeout), and people
	// dial on it. The PA1+ has that too and keeps it: it ends a page somebody forgot
	EndsCalls bool
	// PA1Dial is what the PA1+'s small button dials (pa1_nr_to_dial)
	PA1Dial string
	// Authorities are the certificates tag's, AuthorityURL the C620's and
	// C520's address
	Authorities  []string
	AuthorityURL string
	// AuthorityURLs are the same one by one, for the C620
	AuthorityURLs []string
}

func snomView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	if spec.Kind == FilePlaceholder {
		// The same for every phone: no model, no MAC
		return struct{}{}, nil
	}
	m := in.Model
	d := snomData{ModelName: m.Name, MACColons: FormatMAC(in.MAC), PhoneURL: in.PhoneURL, OwnFile: snomFileName(in.MAC)}
	if in.PhoneURL != "" {
		// The setting-files container lists URLs, not the {mac} form
		d.PhoneURL = strings.ReplaceAll(in.PhoneURL, "{mac}", strings.ToUpper(in.MAC))
	}
	if spec.Kind != FileConfig {
		return d, nil
	}
	if snomDECT(m) {
		return snomDECTView(v, d, in, warn)
	}
	if snomVtech(m) {
		return snomVtechView(v, d, in, warn)
	}
	p := in.Profile
	d.Profile, d.Authorities = p, in.Trust.base64s()
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s holds %d lines", m.Name, m.Lines)
	}
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	var names []string
	for _, c := range codecs {
		names = append(names, v.Maps["codecs"][c])
	}
	// telephone-event keeps RFC 2833 DTMF (setting user_dtmf_info)
	names = append(names, "telephone-event")
	srtp, savp := "off", "off"
	switch {
	case p.Server.SRTP != SRTPOff && !m.SRTP:
		warn("the %s does not encrypt audio", m.Name)
	case p.Server.SRTP == SRTPOptional:
		// Crypto lines in an RTP/AVP offer (user_savp off)
		srtp = "on"
	case p.Server.SRTP == SRTPRequired:
		srtp, savp = "on", "mandatory"
	}
	for i, l := range p.Lines {
		a := snomAccount{N: i + 1, Line: l, SRTP: srtp, SAVP: savp, Codecs: strings.Join(names, ","), Expiry: p.Server.RegisterSeconds,
			// user_outbound takes "addr:port;transport=" (setting user_outbound)
			Outbound: fmt.Sprintf("%s:%d;transport=%s", hostForURI(p.Server.Host), p.Server.Port, p.Server.Transport)}
		d.Accounts = append(d.Accounts, a)
	}
	for n := len(p.Lines) + 1; n <= m.Lines; n++ {
		d.UnusedAccounts = append(d.UnusedAccounts, n)
	}
	d.LanguageName = lookup(v, "language", p.Language, "language", warn)
	if p.Language != "" {
		d.WebLanguage, _ = v.Map("web_language", p.Language)
	}
	d.TimeZone = lookup(v, "time_zone", p.TimeZone, "time zone", warn)
	d.Tones = lookup(v, "tones", p.Country, "country", warn)
	d.NTP = strings.Join(p.NTPServers, " ")
	if p.NTPIntervalSeconds != 0 {
		// ntp_refresh_timer takes 60 to 32400 seconds
		d.NTPRefresh = min(p.NTPIntervalSeconds, 32400)
	}
	if p.Server.TLSMinVersion == "1.3" && !contains(m.TLSVersions, "1.3") {
		warn("Snom documents no setting for the lowest TLS version; the phone negotiates")
	}
	d.WebServerLogin = m.Vars["web_login"] == "webserver"
	d.EndsCalls = m.Vars["ends_calls"] == "yes"
	slots, err := placeKeys(p, m)
	if err != nil {
		return nil, err
	}
	for _, s := range slots {
		if m.Vars["button"] == "pa1" {
			// The PA1+ has no function keys: key 1 is its small button,
			// which dials one number (setting pa1_nr_to_dial). A button
			// the profile leaves out, or empties, keeps the number set on
			// the unit
			switch {
			case !s.Set || s.Kind == KeyNone:
			case s.Kind == KeySpeedDial && digitsOnly(s.Value):
				d.PA1Dial = s.Value
			default:
				return nil, invalid("keys", "the %s button can only dial a number (speed dial)", m.Name)
			}
			continue
		}
		k := snomKey{Idx: s.Index - 1, Context: "active", Label: s.Label}
		if s.Module > 0 {
			k.Idx = m.Expansion.FirstIndex + (s.Module-1)*m.Expansion.Keys + s.Position - 1
		}
		host := hostForURI(p.Server.Host)
		switch s.Kind {
		case KeyLine:
			// context is the SIP identity a line key dials out with
			// ("Function Key Types", Line)
			k.Context, k.Value = fmt.Sprint(s.Line), "line"
		case KeyBLF:
			k.Value = fmt.Sprintf("blf sip:%s@%s;user=phone", s.Value, host)
		case KeySpeedDial:
			k.Value = "speed " + s.Value
		case KeyDTMF:
			k.Value = "dtmf " + s.Value
		case KeyIntercom:
			k.Value = "icom " + s.Value
		case KeyPark:
			k.Value = "orbit " + s.Value
		case KeyVoicemail:
			if vm := p.Lines[s.Line-1].VoicemailNumber; vm != "" {
				k.Value = "speed " + vm
			} else {
				warn("key %d dials voicemail, but line %d has no voicemail number", s.Index, s.Line)
				k.Value = "none"
			}
		default:
			k.Value = "none"
		}
		d.Keys = append(d.Keys, k)
	}
	if snomLoadsPhonebook(m) {
		// extdir_interval takes an hour to 14 days
		d.WritesPhonebook = true
		if p.Phonebook != nil {
			d.PhonebookSeconds = min(max(p.Phonebook.RefreshSeconds, 3600), 1209600)
		}
	} else if p.Phonebook != nil {
		warn("the %s loads no phone book from an address", m.Name)
	}
	if len(p.Paging) > 0 {
		warn("the Snom driver does not set multicast paging yet")
	}
	if sl := p.Syslog; sl != nil {
		// syslog_server takes an address and a port; Snom documents no
		// transport or level for it
		d.Syslog = fmt.Sprintf("%s:%d", hostForURI(sl.Host), sl.Port)
		if sl.Transport != TransportUDP {
			warn("Snom phones send syslog over UDP only")
		}
	}
	if writesKeyTransfer(m) {
		d.QuickTransfer = p.KeyTransfer
	}
	d.UpdatePolicy = "settings_only"
	if p.Firmware != nil {
		d.UpdatePolicy, d.FirmwareURL = "auto_update", p.Firmware.URL
	}
	d.RefreshSeconds = p.ResyncMinutes * 60
	return d, nil
}

// snomLoadsPhonebook reports whether the model has the remote directory of
// firmware 10.1.178.0 (Snom Service Hub, "Remote XML Directory"): the desk
// phones, without those whose last firmware is older (vendor.json, the release
// pages).
func snomLoadsPhonebook(m *Model) bool {
	return strings.HasPrefix(m.ID, "snom-d") &&
		!slices.Contains([]string{"snom-d120", "snom-d305", "snom-d345", "snom-d375", "snom-d725", "snom-d745", "snom-d765"}, m.ID)
}

// hostForURI puts an IPv6 address in brackets.
func hostForURI(h string) string {
	if strings.Contains(h, ":") {
		return "[" + h + "]"
	}
	return h
}
