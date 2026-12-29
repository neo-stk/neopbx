package provisioning

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template"
)

// The Yealink driver writes the two files a Yealink phone of the T3x, T4x
// and T5x families fetches when its provisioning server holds no boot
// file: the common file y0000000000XX.cfg (XX from the model's hardware,
// vars.common_file) first, then <mac>.cfg. The parameters and their values
// follow the Administrator's Guide V86.60 (vendor.json, sources); the
// templates name the guide's section next to every parameter that is not
// obvious.

func init() { driverMakers["yealink"] = newYealinkDriver }

type yealinkDriver struct{ *templateDriver }

func newYealinkDriver(v *Vendor) (Driver, error) {
	td, err := newTemplateDriver(v, template.FuncMap{"v": noLineBreak, "vc": yealinkValue}, yealinkView)
	if err != nil {
		return nil, err
	}
	return &yealinkDriver{td}, nil
}

// yealinkClear takes a value off a phone ("If you want to reset the
// configuration of a parameter, set the value of the parameter to !NULL! or
// %NULL%", Auto Provisioning Guide V73.40, appendix; V86.60 writes
// sip.reserve_characters so). Leaving the value blank or the parameter out keeps
// what the phone has: only a boot file changes that, and NeoPBX serves none
// ("overwrite_mode", V86.60; Auto Provisioning Guide V81.73).
const yealinkClear = "%NULL%"

// yealinkValue is the template function "vc": a value, or what clears it.
func yealinkValue(s string) (string, error) {
	if s == "" {
		return yealinkClear, nil
	}
	return noLineBreak(s)
}

// yealinkPagingGroups is how many groups a phone listens to
// (multicast.listen_address.X, X 1 to 31).
const yealinkPagingGroups = 31

// yealinkMultiCell is the DECT manager of a multi-cell system (W75DM,
// W80DM, W90DM): accounts name a SIP server template and belong to the
// handset of the same number, which its IPUI registers. All of it goes into
// <mac>.cfg, which every firmware fetches: Yealink names the common file of
// the W80DM and W90DM alone (y000000000103.cfg), and a setting in the MAC
// file wins over it.
func yealinkMultiCell(m *Model) bool { return m.Firmware == "multicell" }

func (d *yealinkDriver) Files(m *Model, mac string) []FileSpec {
	if yealinkMultiCell(m) {
		return []FileSpec{{Name: mac + ".cfg", Kind: FileConfig, Template: "multicell.cfg.tmpl", Secret: true, Keeps: true, ContentType: "text/plain; charset=utf-8"}}
	}
	return []FileSpec{
		// The common file holds the phone's admin password, so it is
		// secret too.
		{Name: m.Vars["common_file"], Kind: FileConfig, Template: "common.cfg.tmpl", Secret: true, Keeps: true, ContentType: "text/plain; charset=utf-8"},
		{Name: mac + ".cfg", Kind: FileConfig, Template: "mac.cfg.tmpl", Secret: true, ContentType: "text/plain; charset=utf-8"},
	}
}

// PhoneURL is the folder: the phone appends the file names itself (Auto
// Provisioning Guide V1.3, "Editing Common CFG File" and "Editing
// MAC-Oriented CFG File").
func (d *yealinkDriver) PhoneURL(folder string) string { return folder }

var (
	yealinkMACFile    = regexp.MustCompile(`^([0-9a-f]{12})\.cfg$`)
	yealinkCommonFile = regexp.MustCompile(`^y0{9}[0-9]{3}\.cfg$`)
	// "Yealink SIP-T46G 28.82.0.20" is the form the Administrator's Guide
	// V86.60 shows in its SIP examples. With
	// static.auto_provision.user_agent_mac.enable the phone adds its MAC
	// address to the header of its provisioning requests; the guide does
	// not show where, so the MAC is taken from any place in the header.
	// The T19P E2 and T21P E2 name themselves "SIP-T21P_E2".
	yealinkUA    = regexp.MustCompile(`(?i)^Yealink\s+(?:SIP[-_ ]?)?([A-Z]+[0-9]+[A-Z]*(?:[_ ]E2)?)(?:\s+([0-9]+(?:\.[0-9]+)+))?`)
	uaMACColons  = regexp.MustCompile(`(?i)\b([0-9a-f]{2}(?::[0-9a-f]{2}){5})\b`)
	uaMACPlain   = regexp.MustCompile(`(?i)\b([0-9a-f]{12})\b`)
	yealinkCodec = []string{"opus", "g722", "pcmu", "pcma", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "g723_53", "g723_63", "ilbc_15_2kpbs", "ilbc_13_33kpbs"}
)

// BootstrapFile: on the MAC path a phone asks for its common file, then
// for <mac>.cfg. The common file is a placeholder; <mac>.cfg moves the
// phone to its own URL. The guide asks for the MAC in lower case.
func (d *yealinkDriver) BootstrapFile(name string) (FileSpec, string, bool) {
	if m := yealinkMACFile.FindStringSubmatch(name); m != nil {
		return FileSpec{Name: name, Kind: FileBootstrap, Template: "bootstrap.cfg.tmpl", Secret: true, ContentType: "text/plain; charset=utf-8"}, m[1], true
	}
	if yealinkCommonFile.MatchString(name) {
		return FileSpec{Name: name, Kind: FilePlaceholder, Template: "placeholder.cfg.tmpl", ContentType: "text/plain; charset=utf-8"}, "", true
	}
	return FileSpec{}, "", false
}

func (d *yealinkDriver) ParseUserAgent(ua string) (UserAgent, bool) {
	m := yealinkUA.FindStringSubmatch(ua)
	if m == nil {
		return UserAgent{}, false
	}
	out := UserAgent{Model: strings.ToUpper(strings.Replace(m[1], " ", "_", 1)), Firmware: m[2]}
	out.MAC = macInUserAgent(ua)
	return out, true
}

// macInUserAgent finds a MAC address in a header, with colons or without.
func macInUserAgent(ua string) string {
	if m := uaMACColons.FindStringSubmatch(ua); m != nil {
		mac, _ := NormalizeMAC(m[1])
		return mac
	}
	if m := uaMACPlain.FindStringSubmatch(ua); m != nil {
		mac, _ := NormalizeMAC(m[1])
		return mac
	}
	return ""
}

// yealinkSettingSet is what differs between the firmware lines beyond the
// setting names, which vendors/yealink/firmware/<line>.json lists: the
// prefix of the language parameters, the languages the firmware lacks and
// the codec parameters it knows. A model names its line in "firmware".
type yealinkSettingSet struct {
	// LangPrefix goes before lang.gui and lang.wui: "static." on the
	// firmware 83 line (Administrator Guide V83.10, "Language"), nothing
	// on later ones (V86.60).
	LangPrefix string
	// NoLanguages are the vendor's language names the firmware lacks
	// (V86.60, lang.gui: the lists for the T48G, T46G, T42G, T41P and for
	// the T40P, T40G, T29G, T23P, T23G, T21(P) E2, T19(P) E2).
	NoLanguages []string
	// Codecs are the codec names of account.X.codec.<name> the firmware
	// knows (V86.60, "Supported Audio Codecs" per phone model).
	Codecs []string
	// NoLangGUI leaves out lang.gui: a DECT base has no screen of its own
	// and sets the handsets' language apart (W70B guide V85.30)
	NoLangGUI bool
	// NoAutoAnswer leaves out account.X.auto_answer, which a DECT base
	// does not have per account
	NoAutoAnswer bool
	// ClearUnused empties the login of every account no line uses: a
	// base keeps what a file leaves out, and a handset's account passes
	// to whoever gets the handset next
	ClearUnused bool
	// Guide is the guide whose chapters the files' sections name; ""
	// is the desk phones' Administrator's Guide V86.60
	Guide string
}

var yealinkSettingSets = map[string]yealinkSettingSet{
	// The current models, the T4S, T5S, T3 and the T27G
	"86": {Codecs: yealinkCodec},
	// T44U, T44W, T34W: firmware 86 without Opus (their datasheets)
	"86-noopus": {Codecs: []string{"g722", "pcmu", "pcma", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "g723_53", "g723_63", "ilbc_15_2kpbs", "ilbc_13_33kpbs"}},
	// T48G, T46G, T42G, T41P, T29G: last firmware 83, no Opus
	"83": {LangPrefix: "static.", NoLanguages: []string{"Arabic", "Czech"},
		Codecs: []string{"g722", "pcmu", "pcma", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "g723_53", "g723_63", "ilbc_15_2kpbs", "ilbc_13_33kpbs"}},
	// T58A, T58W and CP965 (Android): Administrator's Guide V86.11
	"86-android": {Codecs: yealinkCodec, Guide: "Administrator's Guide for VP59, SIP-T58 and CP96X V86.11"},
	// T56A and T58V (Android), last firmware 83: one iLBC setting, menus
	// without Arabic and Czech
	"83-android": {NoLanguages: []string{"Arabic", "Czech"}, Guide: "Administrator's Guide for SIP-T58V, T58A, T56A and CP960 V83.25",
		Codecs: []string{"opus", "g722", "pcmu", "pcma", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "g723_53", "g723_63", "ilbc"}},
	// W70B DECT base (and its W73P, W76P, W79P bundles): Administrator's
	// Guide for DECT IP Phones V85.30; one iLBC setting, no G.723, web
	// languages without Arabic, Czech and Chinese
	"85-dect": {NoLangGUI: true, NoAutoAnswer: true, ClearUnused: true, Guide: "Administrator's Guide for DECT IP Phones V85.30", NoLanguages: []string{"Arabic", "Czech", "Chinese_S", "Chinese_T"},
		Codecs: []string{"opus", "g722", "pcmu", "pcma", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "ilbc"}},
	// W75DM, W80DM and W90DM: Administrator's Guide for W80 DECT IP
	// Multi-Cell System V83.80 and V85.10, and Yealink Support, W90DM/W90B
	// Account Registration
	"multicell": {NoLangGUI: true, NoAutoAnswer: true, ClearUnused: true, Guide: "Administrator's Guide for the W80 DECT IP Multi-Cell System V85.10",
		NoLanguages: []string{"Arabic", "Czech", "Chinese_S", "Chinese_T"},
		Codecs:      []string{"opus", "g722", "pcmu", "pcma", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "ilbc"}},
	// T40P, T40G, T23P, T23G, T21P E2, T19P E2: Opus, no G.723
	"84": {NoLanguages: []string{"Arabic", "Czech"},
		Codecs: []string{"opus", "g722", "pcmu", "pcma", "g729", "g726_16", "g726_24", "g726_32", "g726_40", "ilbc_15_2kpbs", "ilbc_13_33kpbs"}},
}

// yealinkSettingsOf is the setting set of a model's firmware line.
func yealinkSettingsOf(m *Model) (yealinkSettingSet, bool) {
	set, ok := yealinkSettingSets[m.Firmware]
	return set, ok
}

// yealinkHandset is one DECT handset of a base: the account it rings on
// and calls out with (handset N has account N), and its name; Line is 0
// for a handset without a line, which gets the base's default name.
type yealinkHandset struct {
	N, Line int
	Name    string
}

type yealinkAccount struct {
	N int
	Line
	Port, Transport, SRTP, Expires int
	// Template is the SIP server template of a multi-cell system's account
	Template int
	Codecs   []yealinkCodecSetting
}

// yealinkTemplate is a SIP server template of a multi-cell system: one for
// each transport the handsets' devices have (template.X, X 1 to 10).
type yealinkTemplate struct {
	N, Port, Transport int
	Name               string
}

type yealinkCodecSetting struct {
	Name     string
	Enable   int
	Priority int
}

type yealinkKey struct {
	keySlot
	Type int
}

type yealinkPaging struct {
	N int
	PagingGroup
}

type yealinkData struct {
	*Profile
	ModelName, MACColons                   string
	Accounts                               []yealinkAccount
	UnusedAccounts                         []int
	Gone                                   string // the handsets a multi-cell manager drops
	Templates                              []yealinkTemplate
	Handsets                               []yealinkHandset
	NoLangGUI, NoAutoAnswer, ClearUnused   bool
	TimeZoneOffset, TimeZoneName           string
	LanguageName, Tones, LangPrefix, Guide string
	SSLMethod                              int
	LineKeys, ModuleKeys                   []yealinkKey
	SyslogTransport                        int
	SyslogLevel                            int
	Paging                                 []yealinkPaging
	PhonebookRefresh                       int
	PhonebookOnEntry                       bool
	NTP1, NTP2                             string
	KeyTransfer                            int
	WritesCallHistory                      bool
	// DNDPhone and DNDAccount: the firmware has the codes of its do not disturb
	// button for the whole phone, or for each account of a DECT base.
	DNDPhone, DNDAccount                       bool
	FirmwareURL, PhoneURL, CommonFile, MACFile string
	AuthorityURL                               string
	AnswersByHeader                            bool
}

// yealinkKeyTypes are linekey.X.type's values (Administrator's Guide
// V86.60, "Line Keys"): 15 Line, 16 BLF, 13 SpeedDial, 11 DTMF,
// 14 Intercom, 12 Voice Mail, 10 Call Park, 0 N/A.
var yealinkKeyTypes = map[KeyKind]int{
	KeyLine: 15, KeyBLF: 16, KeySpeedDial: 13, KeyDTMF: 11, KeyIntercom: 14, KeyVoicemail: 12, KeyPark: 10, KeyNone: 0,
}

func yealinkView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	if spec.Kind == FilePlaceholder {
		// The same for every phone: no model, no MAC
		return struct{}{}, nil
	}
	m := in.Model
	set, ok := yealinkSettingsOf(m)
	if !ok {
		return nil, fmt.Errorf("model %s: firmware line %q has no setting set", m.ID, m.Firmware)
	}
	guide := set.Guide
	if guide == "" {
		guide = "Administrator's Guide V86.60"
	}
	d := yealinkData{Guide: guide, LangPrefix: set.LangPrefix, NoLangGUI: set.NoLangGUI, NoAutoAnswer: set.NoAutoAnswer, ClearUnused: set.ClearUnused, ModelName: m.Name, MACColons: FormatMAC(in.MAC), PhoneURL: in.PhoneURL,
		CommonFile: m.Vars["common_file"], MACFile: in.MAC + ".cfg"}
	if spec.Kind != FileConfig {
		return d, nil
	}
	p := in.Profile
	firmware := v.FirmwareLine(m.Firmware)
	d.DNDPhone, d.DNDAccount = firmware.Knows("features.dnd.on_code"), firmware.Knows("account.X.dnd.on_code")
	d.Profile, d.AuthorityURL, d.AnswersByHeader = p, in.Trust.givenURL(), AnswersByHeader(m)
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s holds %d lines", m.Name, m.Lines)
	}
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	srtpOf := func(mode string) int {
		n := map[string]int{SRTPOff: 0, SRTPOptional: 1, SRTPRequired: 2}[mode]
		if !m.SRTP && n != 0 {
			warn("the %s does not encrypt audio", m.Name)
			return 0
		}
		return n
	}
	srtp := srtpOf(p.Server.SRTP)
	transports := map[string]int{TransportUDP: 0, TransportTCP: 1, TransportTLS: 2}
	// On a DECT base account N belongs to handset N (Number Assignment,
	// handset.X.incoming_lines): a handset without a line keeps a
	// disabled account and never calls with somebody else's login
	used := map[int]bool{}
	for i, l := range p.Lines {
		n := i + 1
		if m.DECTHandsets > 0 && l.Handset > 0 {
			n = l.Handset
		}
		if n > m.Lines {
			return nil, invalid("lines", "the %s holds %d lines", m.Name, m.Lines)
		}
		if used[n] {
			// Two lines on one account would leave the second login in the
			// first one's account block
			return nil, invalid("lines", "the %s has two lines on account %d", m.Name, n)
		}
		used[n] = true
		a := yealinkAccount{N: n, Line: l, Port: p.Server.Port, Transport: transports[p.Server.Transport], SRTP: srtp, Expires: p.Server.RegisterSeconds}
		codecs := codecs
		if own := p.ForLine(l); l.Media != nil {
			a.Port, a.Transport, a.SRTP = own.Server.Port, transports[own.Server.Transport], srtpOf(own.Server.SRTP)
			codecs = codecsFor(own, m, warn)
		}
		if a.Label == "" {
			a.Label = l.Extension
		}
		prio := map[string]int{}
		for j, c := range codecs {
			prio[c] = j + 1
		}
		for _, c := range set.Codecs {
			if c == CodecOpus && yealinkMultiCell(m) && !m.Supports(c) {
				// The W75DM shares the settings of the larger managers but
				// has no Opus (its datasheet)
				continue
			}
			s := yealinkCodecSetting{Name: c}
			if n, ok := prio[c]; ok {
				s.Enable, s.Priority = 1, n
			}
			a.Codecs = append(a.Codecs, s)
		}
		d.Accounts = append(d.Accounts, a)
	}
	slices.SortFunc(d.Accounts, func(a, b yealinkAccount) int { return a.N - b.N })
	for n := 1; n <= m.Lines; n++ {
		if !used[n] {
			d.UnusedAccounts = append(d.UnusedAccounts, n)
		}
	}
	if yealinkMultiCell(m) {
		d.multiCell(p, warn)
	}
	for h := 1; h <= min(m.DECTHandsets, m.Lines) && !yealinkMultiCell(m); h++ {
		hs := yealinkHandset{N: h}
		for _, a := range d.Accounts {
			if a.N == h {
				hs.Line, hs.Name = h, a.Label
				// handset.X.name takes 24 characters; blank shows the
				// base's own "Handset N"
				if len([]rune(hs.Name)) > 24 {
					warn("handset %d's name is longer than the base's 24 characters", h)
					hs.Name = ""
				}
			}
		}
		d.Handsets = append(d.Handsets, hs)
	}
	if p.TimeZone != "" {
		d.TimeZoneOffset = lookup(v, "time_zone_offset", p.TimeZone, "time zone", warn)
		if d.TimeZoneOffset != "" {
			d.TimeZoneName, _ = v.Map("time_zone_name", p.TimeZone)
		}
	}
	d.LanguageName = lookup(v, "language", p.Language, "language", warn)
	if slices.Contains(set.NoLanguages, d.LanguageName) {
		warn("the %s has no %s menus; it keeps its own language", m.Name, d.LanguageName)
		d.LanguageName = ""
	}
	d.Tones = lookup(v, "tones", p.Country, "country", warn)
	// static.security.default_ssl_method: 3 negotiates and starts at TLS
	// 1.2, 6 is TLS 1.3 only
	d.SSLMethod = 3
	if p.Server.TLSMinVersion == "1.3" {
		if contains(m.TLSVersions, "1.3") {
			d.SSLMethod = 6
		} else {
			warn("the %s speaks no TLS 1.3", m.Name)
		}
	}
	if len(p.NTPServers) > 0 {
		d.NTP1 = p.NTPServers[0]
	}
	if len(p.NTPServers) > 1 {
		d.NTP2 = p.NTPServers[1]
	}
	if len(p.NTPServers) > 2 {
		warn("Yealink phones take two time servers; the others are left out")
	}
	slots, err := placeKeys(p, m)
	if err != nil {
		return nil, err
	}
	for _, s := range slots {
		k := yealinkKey{keySlot: s, Type: yealinkKeyTypes[s.Kind]}
		if s.Kind == KeyVoicemail && p.Lines[s.Line-1].VoicemailNumber == "" {
			warn("key %d dials voicemail, but line %d has no voicemail number", s.Index, s.Line)
		}
		if s.Module == 0 {
			d.LineKeys = append(d.LineKeys, k)
		} else {
			d.ModuleKeys = append(d.ModuleKeys, k)
		}
	}
	if sl := p.Syslog; sl != nil {
		d.SyslogTransport = map[string]int{TransportUDP: 0, TransportTCP: 1, TransportTLS: 2}[sl.Transport]
		// static.syslog.level lists 0 (emergency) to 6 (informational)
		d.SyslogLevel = min(sl.Level, 6)
	}
	if len(p.Paging) > yealinkPagingGroups {
		return nil, invalid("paging", "Yealink phones listen to %d groups at most", yealinkPagingGroups)
	}
	for i := range yealinkPagingGroups {
		g := yealinkPaging{N: i + 1}
		if i < len(p.Paging) {
			g.PagingGroup = p.Paging[i]
		}
		d.Paging = append(d.Paging, g)
	}
	if pb := p.Phonebook; pb != nil {
		d.PhonebookRefresh = pb.RefreshSeconds
		if d.PhonebookRefresh == 0 {
			d.PhonebookRefresh = 21600
		}
		d.PhonebookOnEntry = pb.Own && refreshesPhonebookOnEntry(m)
	}
	d.WritesCallHistory = writesCallHistory(m)
	if writesKeyTransfer(m) {
		// transfer.dsskey_deal_type: 1 Attended Transfer, 2 Blind Transfer
		d.KeyTransfer = map[string]int{KeyTransferAttended: 1, KeyTransferBlind: 2}[p.KeyTransfer]
	}
	if p.Firmware != nil {
		d.FirmwareURL = p.Firmware.URL
	}
	return d, nil
}

// multiCell gives each account its server template and names the handsets
// the manager cannot take in by itself.
func (d *yealinkData) multiCell(p *Profile, warn func(string, ...any)) {
	d.Gone = strings.Join(p.GoneIPUIs, ",")
	names := []string{"udp", "tcp", "tls"}
	for i, a := range d.Accounts {
		at := slices.IndexFunc(d.Templates, func(t yealinkTemplate) bool { return t.Transport == a.Transport && t.Port == a.Port })
		if at < 0 {
			at = len(d.Templates)
			d.Templates = append(d.Templates, yealinkTemplate{N: at + 1, Port: a.Port, Transport: a.Transport, Name: "NeoPBX " + names[a.Transport]})
		}
		d.Accounts[i].Template = d.Templates[at].N
		if a.IPUI == "" {
			warnCode(warn, WarnIPUIMissing, a.N)
		}
		if a.AutoAnswer {
			warn("the %s cannot answer calls by itself on handset %d", d.ModelName, a.N)
		}
	}
	if len(p.Paging) > 0 {
		warn("the %s plays no multicast paging", d.ModelName)
	}
}
