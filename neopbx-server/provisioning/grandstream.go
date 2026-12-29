package provisioning

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"text/template"
)

func init() {
	driverMakers["grandstream"] = func(v *Vendor) (Driver, error) {
		d, err := newTemplateDriver(v, template.FuncMap{"x": xmlText}, grandstreamView)
		if err != nil {
			return nil, err
		}
		return &grandstreamDriver{d}, nil
	}
}

type grandstreamDriver struct{ *templateDriver }

const provisioningXML = "application/xml; charset=utf-8"

var (
	grandstreamMACFile = regexp.MustCompile(`(?i)^cfg([0-9a-f]{12})\.xml$`)
	grandstreamUA      = regexp.MustCompile(`(?i)^(?:Grandstream[ /]+)?((?:GRP|GXP|GXV|GHP|GAC|WP|DP|HT|GDS)[0-9]+[a-z0-9]*(?: V2| Pro)?)(?:[/ ;(]+([0-9]+(?:\.[0-9]+)+))?(?:$|[ ;(])`)
	agentMAC           = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{12}|[0-9a-f]{2}(?::[0-9a-f]{2}){5}|[0-9a-f]{2}(?:-[0-9a-f]{2}){5})\b`)
)

func (d *grandstreamDriver) Files(_ *Model, mac string) []FileSpec {
	return []FileSpec{{Name: "cfg" + mac + ".xml", Kind: FileConfig, Template: "settings.xml.tmpl", Secret: true, ContentType: provisioningXML}}
}

func (d *grandstreamDriver) PhoneURL(folder string) string { return folder }

func (d *grandstreamDriver) BootstrapFile(name string) (FileSpec, string, bool) {
	match := grandstreamMACFile.FindStringSubmatch(name)
	if match == nil {
		return FileSpec{}, "", false
	}
	return FileSpec{Name: name, Kind: FileBootstrap, Template: "settings.xml.tmpl", Secret: true, ContentType: provisioningXML}, strings.ToLower(match[1]), true
}

func (d *grandstreamDriver) ParseUserAgent(header string) (UserAgent, bool) {
	match := grandstreamUA.FindStringSubmatch(header)
	if match == nil {
		return UserAgent{}, false
	}
	mac, _ := NormalizeMAC(agentMAC.FindString(header[len(match[0]):]))
	return UserAgent{Model: match[1], Firmware: match[2], MAC: mac}, true
}

type grandstreamSetting struct {
	Name  string
	Value string
	// PEM is a certificate, whose lines stay lines
	PEM string
}

type grandstreamConfig struct {
	MAC      string
	Numbered bool
	// Lower writes the names in lower case, as the GHP63x template has
	// them
	Lower    bool
	Settings []grandstreamSetting
	// Trust is what the phone needs to check the server
	Trust *PhoneTrust
}

func (c *grandstreamConfig) set(name, value string) {
	if c.Lower {
		name = strings.ToLower(name)
	}
	c.Settings = append(c.Settings, grandstreamSetting{Name: name, Value: value})
}

func gsYes(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}

func grandstreamView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	m := in.Model
	cfg := &grandstreamConfig{MAC: in.MAC, Numbered: m.Vars["format"] == "numbered", Lower: m.Family == "GHP63x", Trust: in.Trust}
	if !macPattern.MatchString(cfg.MAC) {
		return nil, invalid("mac", "is not 12 lowercase hex digits")
	}
	if spec.Kind == FileBootstrap {
		if !strings.HasPrefix(in.PhoneURL, "https://") {
			return nil, invalid("phone_url", "Grandstream provisioning requires HTTPS")
		}
		cfg.configServer(m, in.PhoneURL)
		return cfg, nil
	}
	p := in.Profile
	if p.ProvisioningURL != "" && !strings.HasPrefix(p.ProvisioningURL, "https://") {
		return nil, invalid("provisioning_url", "Grandstream provisioning requires HTTPS")
	}
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "%s takes up to %d SIP accounts", m.Name, m.Lines)
	}
	if !contains(m.TLSVersions, p.Server.TLSMinVersion) {
		return nil, invalid("server.tls_min_version", "%s does not support TLS %s", m.Name, p.Server.TLSMinVersion)
	}
	if cfg.Numbered {
		return cfg, cfg.numbered(v, m, p, warn)
	}
	if err := cfg.desktop(v, m, p, warn); err != nil {
		return nil, err
	}
	return cfg, nil
}

// grandstreamDialect is how a family's alias template differs from the
// desk phones' (GRP26xx, GRP260x, GXP21xx). The zero value is theirs. The
// values are those the template's comments list for each setting.
type grandstreamDialect struct {
	// userID is the name of the authentication ID
	userID string
	// tls is TLS as the SIP transport
	tls string
	// srtpOff and srtpOptional are values of audio.srtpMode
	srtpOff, srtpOptional string
	// codecs is the vendor map of the codec names, choices how many
	// codec.choice.N an account has; -1 for none
	codecs  string
	choices int
	// noIntercom: no intercom.allowAutoAnswer
	noIntercom bool
	// checkSync is the switch that keeps a check-sync NOTIFY from
	// rebooting the phone, "" for none
	checkSync string
	// minTLS names the lowest TLS version, minTLSForm its value for 1.2
	minTLS, minTLSForm string
	// language and zones are the vendor maps
	language, zones string
	// timeServers is how many time servers it takes, noNTPInterval that
	// it has no update interval
	timeServers   int
	noNTPInterval bool
	// periodic is the provisioning.auto.mode that checks every N minutes
	periodic string
	// vlanByTag: it tags when the VLAN is not 0, without a switch
	vlanByTag bool
	// certificates are the switches that check the provisioning server's
	// certificate
	certificates []string
	// bookMinutes are the refresh intervals of the phone book it takes;
	// nil is 5 to 720
	bookMinutes []int
	// What the template has no settings for
	noLanguage, noPhonebook, noKeys, noPort bool
}

// The Android phones (GAC2570, WP820, GXV33xx, GXV34x0) share most names.
var grandstreamDialects = map[string]grandstreamDialect{
	// GHP610 to GHP621(W), 1.0.1.101: no language, phone book or keys
	"GHP6xx": {noLanguage: true, noPhonebook: true, noKeys: true},
	// WP816, WP826, WP836, 1.0.3.44: no LLDP, Ethernet VLAN or keys
	"WP8x6": {noKeys: true, noPort: true},
	// WP810, WP822, WP825, 1.0.11.86: SRTP "No, EnabledButNotForced, ...",
	// seven vocoders, Czech is cs and there is no Swedish
	"WP8xx": {srtpOff: "No", choices: 7, language: "language_wp8xx", noKeys: true, noPort: true},
	// GAC2570, 1.0.3.38: it has MPKs, but NeoPBX sets no keys on a
	// conference phone. One switch, Validate Certification Chain
	"GAC2570": {userID: "userId", tls: "TlsOrTcp", srtpOptional: "EnabledButNotForced", noIntercom: true,
		minTLS: "security.tls.minversion", language: "language_gac", zones: "timezone_gac", timeServers: 1, noNTPInterval: true,
		vlanByTag: true, certificates: []string{"provisioning.validateCertificationChain.enable"}, noKeys: true},
	// GHP630(W), GHP631(W), 1.0.1.52 (ghp63x_config_alias): the desk
	// names in lower case, and its own keys (hotelKeys)
	"GHP63x": {checkSync: "sip.notify.checksync.defaultreboot.enable"},
	// WP820, 1.0.7.90 (wp820_config_alias): Validate Server Certificates
	// is provisioning.validateCertificationChain.enable
	"WP820": {userID: "userId", tls: "TlsOrTcp", srtpOptional: "EnabledButNotForced", codecs: "codec_android", noIntercom: true,
		minTLS: "security.tls.minversion", minTLSForm: "TLS1.2", language: "language_wp820", zones: "timezone_wp820",
		timeServers: 1, noNTPInterval: true, periodic: "CheckbyPeriod",
		certificates: []string{"provisioning.validateCertificationChain.enable"}, bookMinutes: grandstreamBookMinutes,
		noKeys: true, noPort: true},
	// WP856, 1.0.3.16 (wp856_config_alias): no codec choices; its MPK
	// section is "temporarily not available on WP856"
	"WP856": {srtpOptional: "EnabledButNotForced", choices: -1, noIntercom: true,
		minTLS: "security.tls.minversion", minTLSForm: "TLS1.2", language: "language_gac", zones: "timezone_gac",
		timeServers: 1, periodic: "CheckbyPeriod",
		certificates: []string{"provisioning.validateCertificationChain.enable", "security.validate.serverCertificate"},
		bookMinutes:  grandstreamBookMinutes, noKeys: true, noPort: true},
	// GXV3450, GXV3470, GXV3480, 1.0.5.47 (gxv34x0_config_alias)
	"GXV34x0": {userID: "userId", tls: "TlsOrTcp", codecs: "codec_android", noIntercom: true,
		checkSync: "sip.notify.checkSync.defaultReboot.enable",
		minTLS:    "security.tls.minversion", minTLSForm: "TLS1.2", language: "language_gac", zones: "timezone_gac",
		timeServers: 1, periodic: "CheckbyPeriod", vlanByTag: true,
		certificates: []string{"provisioning.validateCertificationChain.enable"}, bookMinutes: grandstreamBookMinutes, noKeys: true},
	// GXV3350, GXV3370, GXV3380, 1.0.3.57 (gxv33xx_config_alias)
	"GXV33xx": {userID: "userId", tls: "TlsOrTcp", srtpOptional: "EnabledButNotForced", codecs: "codec_android", noIntercom: true,
		minTLS: "security.tls.minversion", minTLSForm: "TLS1.2", language: "language_gac", zones: "timezone_gac",
		timeServers: 1, periodic: "CheckbyPeriod", vlanByTag: true,
		certificates: []string{"provisioning.validateCertificationChain.enable"}, bookMinutes: []int{0, 120, 240, 360, 480, 720}, noKeys: true},
	"GRP26xx":     {checkSync: "sip.notify.checksync.defaultreboot.enable"},
	"GRP26xx Pro": {checkSync: "sip.notify.checksync.defaultreboot.enable"},
}

// grandstreamBookMinutes are the intervals of the WP820, WP856 and
// GXV34x0 ("Automatic Download Interval").
var grandstreamBookMinutes = []int{0, 5, 30, 60, 120, 240, 360, 480, 720}

// grandstreamDialectOf is the family's dialect with the desk phones'
// values where it has none of its own.
func grandstreamDialectOf(m *Model) grandstreamDialect {
	d := grandstreamDialects[m.Family]
	d.userID = firstString(d.userID, "userid")
	d.tls = firstString(d.tls, "Tls Or Tcp")
	d.srtpOff = firstString(d.srtpOff, "Disabled")
	d.srtpOptional = firstString(d.srtpOptional, "Optional")
	d.codecs = firstString(d.codecs, "codec")
	d.minTLS = firstString(d.minTLS, "security.minimum.TLS.version")
	d.minTLSForm = firstString(d.minTLSForm, "TLS_1_2")
	d.language = firstString(d.language, "language")
	d.zones = firstString(d.zones, "timezone")
	d.periodic = firstString(d.periodic, "YesUpgradeMin")
	if d.choices == 0 {
		d.choices = 8
	}
	if d.timeServers == 0 {
		d.timeServers = 2
	}
	if d.certificates == nil {
		d.certificates = []string{"provisioning.validateHostnameInCertificate", "security.validate.serverCertificate"}
	}
	return d
}

// gsAndroid are the firmware lines of the phones that run Android.
var gsAndroid = map[string]bool{"gac2570": true, "gxv33xx": true, "gxv34x0": true, "wp820": true, "wp856": true}

func (c *grandstreamConfig) desktop(v *Vendor, m *Model, p *Profile, warn func(string, ...any)) error {
	// GRP26xx 1.0.15.23, GRP260x 1.0.7.71 and GXP21xx 1.0.11.106
	// alias templates, Account, Security, Network and Upgrade sections;
	// the other families differ by their dialect.
	own := grandstreamDialectOf(m)
	transport := map[string]string{TransportUDP: "UDP", TransportTCP: "TCP", TransportTLS: own.tls}[p.Server.Transport]
	srtp := map[string]string{SRTPOff: own.srtpOff, SRTPOptional: own.srtpOptional, SRTPRequired: "EnabledAndForced"}[p.Server.SRTP]
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return invalid("codecs", "none of the requested codecs are available on the %s", m.Name)
	}
	if p.Server.RegisterSeconds%60 != 0 {
		warn("Grandstream SIP registration expiry is rounded up to whole minutes")
	}
	server := net.JoinHostPort(p.Server.Host, strconv.Itoa(p.Server.Port))
	for i := 1; i <= m.Lines; i++ {
		prefix := fmt.Sprintf("account.%d.", i)
		set := func(name, value string) { c.set(prefix+name, value) }
		set("enable", gsYes(i <= len(p.Lines)))
		if i > len(p.Lines) {
			set("sip.subscriber.password", "")
			continue
		}
		l := p.Lines[i-1]
		set("name", firstString(l.Label, l.Extension))
		set("sip.server.1.address", server)
		set("sip.userid", l.User)
		set("sip.subscriber."+own.userID, l.User)
		set("sip.subscriber.password", l.Password)
		set("sip.subscriber.name", l.DisplayName)
		set("sip.voicemail.number", l.VoicemailNumber)
		set("sip.transport", transport)
		set("sip.registerExpiration", strconv.Itoa((p.Server.RegisterSeconds+59)/60))
		set("sip.validate.domainCertificates", gsYes(p.Server.Transport == TransportTLS && c.Trust.checksSIP(m)))
		set("sip.validate.certificationChain", gsYes(p.Server.Transport == TransportTLS && c.Trust.checksSIP(m)))
		set("audio.srtpMode", srtp)
		set("call.autoAnswer", gsYes(l.AutoAnswer))
		if firmware := v.FirmwareLine(m.Firmware); firmware.Knows("account.N.featureCodes.dndOn") {
			// The do not disturb button dials these only while the phone does
			// not run its call features itself (Enable Local Call Features);
			// the Android phones do not by default
			set("featureCodes.dndOn", p.DNDOn)
			set("featureCodes.dndOff", p.DNDOff)
			if !gsAndroid[m.Firmware] {
				local := gsYes(p.DNDOn == "")
				if m.Firmware == "grp260x" {
					local = map[string]string{"Yes": "Enabled", "No": "Disabled"}[local]
				}
				set("featureCodes.callFeatures", local)
			}
		}
		if writesCallHistory(m) {
			// Call Log: All, IncomingAndOutgoing, Disable
			log := "All"
			if p.Shared {
				log = "Disable"
			}
			set("call.callLog", log)
		}
		// Answering by header stays off (AnswersByHeader). The Android
		// phones have no such setting.
		if !own.noIntercom {
			set("intercom.allowAutoAnswer", "No")
		}
		if own.checkSync != "" {
			set(own.checkSync, "No")
		}
		// The named choice list has no off value. Repeating the least
		// preferred codec also replaces factory choices after the list.
		for slot := 1; slot <= own.choices; slot++ {
			codec, _ := v.Map(own.codecs, codecs[min(slot, len(codecs))-1])
			set(fmt.Sprintf("codec.choice.%d", slot), codec)
		}
	}
	if own.choices < 0 {
		warn("the Grandstream %s template has no codec settings; order the codecs on the phone", m.Name)
	}
	if m.Family == "WP856" && p.ProvisioningURL != "" {
		// Its template says of Validate Server Certificates "alias not
		// working yet"
		warn("turn on Validate Server Certificates on the WP856 itself: firmware 1.0.3.16 may not take it from its file")
	}
	c.set(own.minTLS, strings.TrimSuffix(own.minTLSForm, "2")+strings.TrimPrefix(p.Server.TLSMinVersion, "1."))
	if p.AdminPassword != "" {
		c.set("users.admin.password", p.AdminPassword)
	}
	if own.noLanguage {
		if p.Language != "" {
			warn("set the language of the Grandstream %s on the phone", m.Name)
		}
	} else if lang := lookup(v, own.language, p.Language, "language", warn); lang != "" {
		c.set("language.gui", lang)
	}
	if p.Country != "" {
		warn("Grandstream call-progress tones need individual tone definitions")
	}
	if zone := lookup(v, own.zones, p.TimeZone, "time zone", warn); zone != "" {
		if m.Family == "WP856" {
			// Automatic Time Zone is on by default and would win
			c.set("dateTime.timezone.autoconfig.enable", "No")
		}
		c.set("dateTime.timezone", zone)
		c.set("dateTime.override.dhcp.allowOption2", "No")
	}
	for i, host := range p.NTPServers[:min(own.timeServers, len(p.NTPServers))] {
		c.set(fmt.Sprintf("dateTime.ntp.server.%d", i+1), host)
	}
	if len(p.NTPServers) > 0 {
		c.set("dateTime.override.dhcp.allowOption42", "No")
	}
	if len(p.NTPServers) > own.timeServers {
		warn("the Grandstream %s takes %s", m.Name, map[int]string{1: "one time server", 2: "two time servers"}[own.timeServers])
	}
	if own.noNTPInterval && p.NTPIntervalSeconds > 0 {
		warn("the Grandstream %s keeps its own NTP update interval", m.Name)
	} else if p.NTPIntervalSeconds > 0 {
		minutes := (p.NTPIntervalSeconds + 59) / 60
		if minutes >= 5 {
			c.set("dateTime.ntp.updateInterval", strconv.Itoa(minutes))
		} else {
			warn("Grandstream NTP interval must be at least five minutes")
		}
	}
	if p.ProvisioningURL != "" {
		c.configServer(m, p.ProvisioningURL)
	}
	switch {
	case p.ResyncMinutes == 0:
		c.set("provisioning.auto.mode", "No")
	case p.ResyncMinutes < 60:
		warn("Grandstream periodic provisioning requires at least 60 minutes")
	default:
		c.set("provisioning.auto.mode", own.periodic)
		c.set("provisioning.auto.minute", strconv.Itoa(p.ResyncMinutes))
	}
	c.firmware(m, p.Firmware, warn)
	if own.noPort {
		if p.Network.VLANID != 0 {
			warn("the Grandstream %s has no Ethernet VLAN; set its Wi-Fi network on the phone", m.Name)
		}
	} else {
		c.set("network.lldp.enable", gsYes(p.Network.LLDP))
		if !own.vlanByTag {
			// The Android phones tag when the tag is not 0
			c.set("network.port.eth.1.vlan.enable", gsYes(p.Network.VLANID != 0))
		}
		c.set("network.port.eth.1.vlan.tag", strconv.Itoa(p.Network.VLANID))
		c.set("network.port.eth.1.vlan.priority", strconv.Itoa(p.Network.VLANPriority))
	}
	c.desktopDirectory(p, own, warn)
	if writesKeyTransfer(m) && p.KeyTransfer != "" {
		// Transfer Mode via VPK/MPK: BlindTransfer, AttendedTransfer, NewCall
		c.set("call.transfer.modeViaVpk", map[string]string{KeyTransferBlind: "BlindTransfer", KeyTransferAttended: "AttendedTransfer"}[p.KeyTransfer])
	}
	if m.Family == "GHP63x" {
		return c.hotelKeys(m, p, warn)
	}
	if own.noKeys {
		if len(p.Keys) > 0 {
			warn("the Grandstream %s template has no programmable keys; set them on the phone", m.Name)
		}
		return nil
	}
	return c.desktopKeys(m, p, warn)
}

func (c *grandstreamConfig) desktopDirectory(p *Profile, own grandstreamDialect, warn func(string, ...any)) {
	// GRP26xx 1.0.15.23, GRP260x 1.0.7.71 and GXP21xx 1.0.11.106
	// alias templates, Phonebook, Multicast Listening and Syslog.
	off := p.SyslogOff()
	if sl := p.Syslog; sl != nil {
		protocol := map[string]string{TransportUDP: "UDP", TransportTLS: "SSL_TLS"}[sl.Transport]
		if protocol == "" {
			warn("Grandstream syslog uses UDP or TLS")
			off = true
		} else {
			levels := []string{"Error", "Error", "Error", "Error", "Warning", "Warning", "Info", "Debug"}
			c.set("maintain.syslog.protocol", protocol)
			c.set("maintain.syslog.server", net.JoinHostPort(sl.Host, strconv.Itoa(sl.Port)))
			c.set("maintain.syslog.level", levels[sl.Level])
		}
	}
	if off {
		c.set("maintain.syslog.server", "")
		c.set("maintain.syslog.level", "None")
	}
	if own.noPhonebook {
		if p.Phonebook != nil {
			warn("set the Grandstream phone book on the phone")
		}
	} else if pb := p.Phonebook; pb != nil {
		if len(pb.URL) > 256 {
			warn("Grandstream phonebook URL exceeds 256 bytes")
		} else {
			mode := "EnabledUseHTTP"
			if strings.HasPrefix(pb.URL, "https://") {
				mode = "EnabledUseHTTPS"
			}
			c.set("phonebook.download.mode", mode)
			// "host[:port]/dir", without the protocol, which the mode names,
			// and without phonebook.xml, which the phone looks for by itself
			// (GXP Series XML Phonebook Guide)
			c.set("phonebook.download.server", strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(pb.URL, "https://"), "http://"), "/"+PhonebookFile))
			minutes := pb.RefreshSeconds / 60
			if own.bookMinutes != nil && (pb.RefreshSeconds%60 != 0 || !contains(own.bookMinutes, minutes)) {
				warn("the Grandstream phone book refreshes every %s minutes only", strings.Trim(fmt.Sprint(own.bookMinutes[1:]), "[]"))
			} else if minutes == 0 || (minutes >= 5 && minutes <= 720 && pb.RefreshSeconds%60 == 0) {
				c.set("phonebook.download.interval", strconv.Itoa(minutes))
			} else {
				warn("Grandstream phonebook refresh requires 5 to 720 whole minutes")
			}
		}
	} else {
		c.set("phonebook.download.mode", "Disabled")
	}
	if len(p.Paging) > 10 {
		warn("Grandstream phones listen to the first ten multicast groups")
	}
	for i := range 10 {
		var group PagingGroup
		if i < len(p.Paging) {
			group = p.Paging[i]
		}
		c.set(fmt.Sprintf("multicast.listening.%d.address", i+1), group.Address)
		c.set(fmt.Sprintf("multicast.listening.%d.label", i+1), group.Label)
	}
}

// hotelKeys writes the six soft keys of the GHP63x (template 1.0.1.52,
// "Programmable Keys/Multi-Purpose Keys"): their modes are none,
// speeddial, dialdtmf, voicemail, callreturn and gdsopendoor, account 0 is
// Account 1.
func (c *grandstreamConfig) hotelKeys(m *Model, p *Profile, warn func(string, ...any)) error {
	slots, err := placeKeys(p, m)
	if err != nil {
		return err
	}
	modes := map[KeyKind]string{KeyNone: "none", KeySpeedDial: "speeddial", KeyDTMF: "dialdtmf", KeyVoicemail: "voicemail"}
	for _, key := range slots {
		kind := key.Kind
		if _, ok := modes[kind]; !ok {
			if key.Set {
				warn("Grandstream key %d cannot use %s mode", key.Index, kind)
			}
			kind = KeyNone
		}
		label, value := key.Label, key.Value
		if kind == KeyNone {
			label, value = "", ""
		}
		prefix := fmt.Sprintf("pks.vpk.%d.", key.Position)
		c.set(prefix+"keymode", modes[kind])
		c.set(prefix+"account", strconv.Itoa(key.Line-1))
		c.set(prefix+"description", label)
		c.set(prefix+"value", value)
	}
	return nil
}

func (c *grandstreamConfig) desktopKeys(m *Model, p *Profile, warn func(string, ...any)) error {
	// The Programmable Keys sections use numeric modes for virtual keys,
	// and named modes and one-based account names for physical keys.
	slots, err := placeKeys(p, m)
	if err != nil {
		return err
	}
	fixed, _ := strconv.Atoi(m.Vars["fixed_keys"])
	virtual, _ := strconv.Atoi(m.Vars["virtual_keys"])
	modes := map[KeyKind]int{KeyNone: -1, KeySpeedDial: 0, KeyBLF: 1, KeyDTMF: 5, KeyVoicemail: 6, KeyPark: 9, KeyIntercom: 10, KeyLine: 31}
	names := map[KeyKind]string{KeyNone: "None", KeySpeedDial: "SpeedDial", KeyBLF: "BLF", KeyDTMF: "DialDTMF", KeyVoicemail: "VoiceMail", KeyPark: "CallPark", KeyIntercom: "Intercom"}
	for _, key := range slots {
		var prefix, mode, account string
		kind := key.Kind
		if key.Module == 0 && key.Position <= virtual {
			if kind == KeyLine && key.Position > fixed {
				if key.Set {
					warn("Grandstream key %d is dynamic and cannot select a line", key.Index)
				}
				kind = KeyNone
			}
			prefix = fmt.Sprintf("pks.vpk.%d.", key.Position)
			mode = strconv.Itoa(modes[kind])
			account = strconv.Itoa(key.Line - 1)
		} else {
			if kind == KeyLine || (kind == KeyIntercom && m.Family == "GRP260x") {
				if key.Set {
					warn("Grandstream key %d cannot use %s mode", key.Index, kind)
				}
				kind = KeyNone
			}
			prefix = fmt.Sprintf("pks.mpk.%d.", key.Position-virtual)
			if key.Module > 0 {
				prefix = fmt.Sprintf("pks.ext.%d.", (key.Module-1)*m.Expansion.Keys+key.Position)
			}
			mode = names[kind]
			account = fmt.Sprintf("Account%d", key.Line)
		}
		c.set(prefix+"keyMode", mode)
		c.set(prefix+"account", account)
		label, value := key.Label, key.Value
		if kind == KeyNone {
			label, value = "", ""
		} else if len(label) > 32 {
			warn("Grandstream key %d label exceeds 32 bytes", key.Index)
			label = ""
		}
		c.set(prefix+"description", label)
		c.set(prefix+"value", value)
	}
	return nil
}

func (c *grandstreamConfig) firmware(m *Model, fw *Firmware, warn func(string, ...any)) {
	if fw == nil {
		return
	}
	// The vendor appends its firmware basename to the server path.
	// Sources: SIP Device Provisioning Guide, 2026-03-12, and the
	// firmware releases named in vendor.json.
	u, err := url.Parse(fw.URL)
	name := m.Vars["firmware_file"]
	if err != nil || name == "" || !strings.HasSuffix(u.EscapedPath(), "/"+name) || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		warn("Grandstream %s firmware needs a server folder with the documented image name", m.Name)
		return
	}
	folder := strings.TrimSuffix(strings.TrimPrefix(fw.URL, u.Scheme+"://"), name)
	if c.Numbered {
		protocol := 1
		if u.Scheme == "https" {
			protocol = 2
		}
		c.integer(6767, protocol)
		c.number(192, folder)
		if m.Family != "GDS37xx" {
			// The GDS37xx templates have no such switch
			c.integer(238, 0)
		}
		return
	}
	c.set("provisioning.firmware.protocol", strings.ToUpper(u.Scheme))
	c.set("provisioning.firmware.serverPath", folder)
	c.set("provisioning.firmware.checkCondition", "AlwaysCheck")
}
