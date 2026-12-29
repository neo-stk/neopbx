package provisioning

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
)

// These are the account and codec tables in the HT80x V2 1.0.15.3 and
// GDS372x 1.0.3.9 numbered templates. Account two is not an offset from
// account one, and an FXS port is not a GDS SIP account.
type grandstreamAccount struct {
	active, label, server, user, auth, password, display, register int
	transport, expiry, domain, chain, srtp, autoAnswer             int
	// voicemail is the account's voicemail access number, 0 where the
	// template has none
	voicemail int
	// opus is the template's vocoder number for Opus
	opus  int
	codec []int
}

var grandstreamFXS = []grandstreamAccount{
	{active: 271, server: 47, user: 35, auth: 36, password: 34, display: 3, register: 31, transport: 130,
		expiry: 32, domain: 2311, chain: 2367, srtp: 183, codec: []int{57, 58, 59, 60, 61, 62, 46, 98}},
	{active: 401, server: 747, user: 735, auth: 736, password: 734, display: 703, register: 731, transport: 830,
		expiry: 732, domain: 2411, chain: 2467, srtp: 443, codec: []int{757, 758, 759, 760, 761, 762, 814, 815}},
}

var grandstreamDoorAccounts = []grandstreamAccount{
	{active: 271, label: 270, server: 47, user: 35, auth: 36, password: 34, display: 3, register: 31,
		transport: 130, expiry: 32, domain: 2311, chain: 2367, srtp: 183, autoAnswer: 90, codec: []int{57, 58, 59, 60, 61, 62, 46, 98}},
	{active: 401, label: 417, server: 402, user: 404, auth: 405, password: 406, display: 407, register: 410,
		transport: 448, expiry: 412, domain: 2411, chain: 2467, srtp: 443, autoAnswer: 425, codec: []int{451, 452, 453, 454, 455, 456, 457, 458}},
	{active: 501, label: 517, server: 502, user: 504, auth: 505, password: 506, display: 507, register: 510,
		transport: 548, expiry: 512, domain: 2511, chain: 2567, srtp: 543, autoAnswer: 525, codec: []int{551, 552, 553, 554, 555, 556, 557, 558}},
}

// grandstreamGDSAccounts are the four accounts of the GDS3710 and GDS3712
// 1.0.13.15 and the GDS3702 and GDS3705 1.0.3.18 templates ("SIP
// Settings", "Account N"): the numbers of the GDS372x door accounts, a
// fourth in the 600 block, four vocoder choices each, and no settings for
// registration, the account label, the certificate chain or auto answer,
// which is one setting for the whole station (P14580).
var grandstreamGDSAccounts = []grandstreamAccount{
	{active: 271, server: 47, user: 35, auth: 36, password: 34, display: 3, transport: 130, expiry: 32, domain: 2311,
		srtp: 183, codec: []int{57, 58, 59, 60}},
	{active: 401, server: 402, user: 404, auth: 405, password: 406, display: 407, transport: 448, expiry: 412, domain: 2411,
		srtp: 443, codec: []int{451, 452, 453, 454}},
	{active: 501, server: 502, user: 504, auth: 505, password: 506, display: 507, transport: 548, expiry: 512, domain: 2511,
		srtp: 543, codec: []int{551, 552, 553, 554}},
	{active: 601, server: 602, user: 604, auth: 605, password: 606, display: 607, transport: 648, expiry: 612, domain: 2611,
		srtp: 643, codec: []int{651, 652, 653, 654}},
}

// grandstreamDeskAccounts are the accounts of the GXP16xx 1.0.9.1 and
// GXP17xx 1.0.1.133 numbered templates ("Account N / General Settings",
// "SIP Settings", "Audio Settings"): accounts 1 to 3 are the door station's
// numbers, account 4 (GXP1780/1782 only) is the 600 block.
var grandstreamDeskAccounts = func() []grandstreamAccount {
	out := slices.Clone(grandstreamDoorAccounts)
	for i, vm := range []int{33, 426, 526} {
		out[i].voicemail = vm
	}
	out = append(out, grandstreamAccount{active: 601, label: 617, server: 602, user: 604, auth: 605, password: 606,
		display: 607, register: 610, transport: 648, expiry: 612, domain: 2611, chain: 2667, srtp: 643, autoAnswer: 625,
		voicemail: 626, codec: []int{651, 652, 653, 654, 655, 656, 657, 658}})
	for i := range out {
		out[i].opus = 125
	}
	return out
}()

func (c *grandstreamConfig) number(n int, value string) {
	c.set("P"+strconv.Itoa(n), value)
}

func (c *grandstreamConfig) integer(n, value int) {
	c.number(n, strconv.Itoa(value))
}

func gsBit(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (c *grandstreamConfig) configServer(m *Model, url string) {
	if c.Numbered {
		// HT80x V2 1.0.15.3, DP75x 1.0.21.33 and GDS372x 1.0.3.9,
		// Upgrade and Provisioning. The GDS P8463 polarity is reversed.
		c.integer(212, 2)
		c.number(237, strings.TrimPrefix(url, "https://"))
		c.integer(145, 0)
		if m.Family != "GXP17xx" && m.Family != "GDS37xx" {
			// GXP17xx 1.0.1.133 and the GDS37xx templates have no
			// setting for the hostname check
			c.integer(22030, gsBit(c.Trust.checksFetch(m)))
		}
		c.integer(8463, gsBit(c.Trust.checksFetch(m) != (m.Family == "GDS372x")))
		c.authority(m)
		return
	}
	c.set("provisioning.config.protocol", "HTTPS")
	c.set("provisioning.config.serverPath", url)
	c.set("provisioning.override.dhcp.allowCommonOptions", "No")
	c.set("provisioning.config.processAll.enable", "No")
	for _, name := range grandstreamDialectOf(m).certificates {
		c.set(name, gsYes(c.Trust.checksFetch(m)))
	}
	c.authority(m)
}

// grandstreamAuthority names a family's settings for authorities beside the
// phone's own list: the slots, which take a certificate as PEM text, and
// the switch that makes the phone use both lists.
type grandstreamAuthority struct {
	slots       []string
	load, value string
}

// grandstreamAuthorityOf follows the families' templates of the archive of
// 2026-12-02 ("Trusted CA Certificates", "Load CA Certificates"). The
// templates of the GXP21xx, WP810/822/825 and GHP63x have the switch and no
// slot, those of the GXP17xx and the WP856 neither.
func grandstreamAuthorityOf(m *Model) grandstreamAuthority {
	const slot, load = "trustedCACertificates.trustedCACertificate.", "trustedCACertificates.load"
	switch m.Family {
	case "GRP26xx", "GRP26xx Pro", "GRP260x", "GHP6xx", "WP8x6":
		// The XML templates of the GRP26xx write slot 1's name for all six. The
		// text templates of the same firmware number them P8433 to P8438, as
		// those of the GRP260x do, whose XML template names slots 1 to 6, and
		// the administration guide has "Trusted CA Certificates (1 - 6)"
		return grandstreamAuthority{[]string{slot + "1", slot + "2"}, load, "All Certificates"}
	case "WP820", "GXV34x0", "GXV33xx":
		// The XML template of the GXV33xx names one. Its text template has the
		// sixteen numbers from P2386 on that the GXV34x0's has, whose XML
		// template names them CACertificates.1 to 16
		return grandstreamAuthority{slots: []string{"CACertificates.1", "CACertificates.2"}}
	case "GAC2570":
		return grandstreamAuthority{slots: []string{"CACertificates.1"}}
	case "GXP16xx", "DP75x", "DP755":
		return grandstreamAuthority{[]string{"P8433", "P8434"}, "P8502", "2"}
	case "HT80x V2", "HT81x V2", "GDS372x":
		return grandstreamAuthority{[]string{"P2386", "P2486"}, "P8502", "2"}
	case "GDS37xx":
		return grandstreamAuthority{slots: []string{"P8433", "P8434"}}
	}
	return grandstreamAuthority{}
}

// authority writes the authority of the server's certificate.
func (c *grandstreamConfig) authority(m *Model) {
	a := grandstreamAuthorityOf(m)
	if !c.Trust.Given() || len(a.slots) == 0 {
		return
	}
	if a.load != "" {
		c.set(a.load, a.value)
	}
	for i, text := range c.Trust.pems()[:min(len(c.Trust.Authorities), len(a.slots))] {
		c.Settings = append(c.Settings, grandstreamSetting{Name: a.slots[i], PEM: text})
	}
}

func (c *grandstreamConfig) numbered(v *Vendor, m *Model, p *Profile, warn func(string, ...any)) error {
	if m.SharesSIPSettings() {
		p = sharedHandsets(m, p, warn)
	}
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return invalid("codecs", "none of the requested codecs are available on the %s", m.Name)
	}
	desk := m.Family == "GXP16xx" || m.Family == "GXP17xx"
	if len(p.Keys) > 0 && !desk && m.Family != "GDS37xx" {
		return invalid("keys", "%s has no keys this driver provisions", m.Name)
	}
	if p.Server.RegisterSeconds%60 != 0 {
		warn("Grandstream SIP registration expiry is rounded up to whole minutes")
	}
	switch m.Family {
	case "DP75x", "HT81x V2":
		c.sharedAccounts(m, p, codecs, warn)
	case "DP755":
		c.dp755(m, p, codecs, warn)
	case "HT80x V2":
		c.numberedAccounts(m, p, codecs, grandstreamFXS[:m.Lines], warn)
	case "GDS372x":
		c.numberedAccounts(m, p, codecs, grandstreamDoorAccounts[:m.Lines], warn)
		// Calling Timeout of each account: after so many seconds without an
		// answer the station ends its call, 10 to 300, 90 by default. The
		// bell's own (P15630) goes before it and stays as it is
		for _, n := range []int{95025, 95125, 95225}[:m.Lines] {
			c.integer(n, 300)
		}
	case "GDS37xx":
		if err := c.gdsDoor(m, p, codecs, warn); err != nil {
			return err
		}
	case "GXP16xx", "GXP17xx":
		accounts := slices.Clone(grandstreamDeskAccounts[:m.Lines])
		if m.Family == "GXP16xx" {
			// GXP16xx 1.0.9.1 has seven vocoder choices per account
			for i := range accounts {
				accounts[i].codec = accounts[i].codec[:7]
			}
		}
		c.numberedAccounts(m, p, codecs, accounts, warn)
		if err := c.numberedKeys(m, p, warn); err != nil {
			return err
		}
	default:
		return fmt.Errorf("provisioning: unknown Grandstream parameter layout for %s", m.Name)
	}
	c.numberedSystem(v, m, p, warn)
	return nil
}

func (c *grandstreamConfig) numberedAccounts(m *Model, p *Profile, codecs []string, accounts []grandstreamAccount, warn func(string, ...any)) {
	for i, a := range accounts {
		c.integer(a.active, gsBit(i < len(p.Lines)))
		if i >= len(p.Lines) {
			c.number(a.password, "")
			continue
		}
		line := p.Lines[i]
		own, codecs := p.ForLine(line), codecs
		if line.Media != nil {
			codecs = codecsFor(own, m, warn)
		}
		c.number(a.server, net.JoinHostPort(own.Server.Host, strconv.Itoa(own.Server.Port)))
		c.number(a.user, line.User)
		c.number(a.auth, line.User)
		c.number(a.password, line.Password)
		c.number(a.display, line.DisplayName)
		if a.register != 0 {
			c.integer(a.register, 1)
		}
		if a.label != 0 {
			c.number(a.label, firstString(line.Label, line.Extension))
		}
		if a.autoAnswer != 0 {
			c.integer(a.autoAnswer, gsBit(line.AutoAnswer))
		} else if line.AutoAnswer {
			warn("line %d needs an analogue phone that handles auto answer", i+1)
		}
		if a.voicemail != 0 {
			c.number(a.voicemail, line.VoicemailNumber)
		} else if line.VoicemailNumber != "" {
			warn("line %d has no provisioned voicemail key", i+1)
		}
		c.numberedSIP(own.Server, a, c.Trust.checksSIP(m), false)
		opus := a.opus
		if opus == 0 {
			opus = 123
		}
		c.numberedCodecs(codecs, a.codec, opus, false)
	}
}

func (c *grandstreamConfig) numberedSIP(s Server, a grandstreamAccount, check, dect bool) {
	transport := map[string]int{TransportUDP: 0, TransportTCP: 1, TransportTLS: 2}[s.Transport]
	srtp := map[string]int{SRTPOff: 0, SRTPOptional: 1, SRTPRequired: 2}[s.SRTP]
	if dect && s.SRTP == SRTPOptional {
		srtp = 3
	}
	c.integer(a.transport, transport)
	c.integer(a.expiry, (s.RegisterSeconds+59)/60)
	c.integer(a.domain, gsBit(s.Transport == TransportTLS && check))
	if a.chain != 0 {
		c.integer(a.chain, gsBit(s.Transport == TransportTLS && check))
	}
	c.integer(a.srtp, srtp)
}

// numberedCodecs writes the vocoder choices. Opus is 123 in the HT8xx V2
// templates and 125 in the DP75x and GXP17xx ones (opus).
func (c *grandstreamConfig) numberedCodecs(codecs []string, params []int, opus int, dect bool) {
	numbers := map[string]int{CodecPCMU: 0, CodecPCMA: 8, CodecG722: 9, CodecG729: 18, CodecOpus: opus}
	for i, param := range params {
		value := numbers[codecs[min(i, len(codecs)-1)]]
		if dect && i >= len(codecs) {
			value = 999
		}
		c.integer(param, value)
	}
}

// sharedHandsets is the profile of a base whose handsets share one SIP
// profile: it offers the codecs of every handset's device, the base's own
// first, so each finds one its endpoint takes (#2602). Transport and SRTP
// are the base's; a handset whose device does something else is named.
func sharedHandsets(m *Model, p *Profile, warn func(string, ...any)) *Profile {
	q := *p
	q.Codecs = slices.Clone(p.Codecs)
	for _, l := range p.Lines {
		if l.Media == nil {
			continue
		}
		for _, codec := range l.Media.Codecs {
			if !slices.Contains(q.Codecs, codec) {
				q.Codecs = append(q.Codecs, codec)
			}
		}
		if l.Media.Transport != p.Server.Transport || l.Media.SRTP != p.Server.SRTP {
			warn("the %s has one transport and SRTP setting for all its handsets: handset %d's device uses %s with SRTP %s, the base's %s with SRTP %s; give both devices the same",
				m.Name, l.Handset, l.Media.Transport, l.Media.SRTP, p.Server.Transport, p.Server.SRTP)
		}
	}
	return &q
}

func (c *grandstreamConfig) sharedAccounts(m *Model, p *Profile, codecs []string, warn func(string, ...any)) {
	// DP75x 1.0.21.33 DECT and HT81x V2 1.0.15.3 Ports assign accounts
	// to a shared SIP profile. DP handset assignments stay on the base.
	dect := m.Family == "DP75x"
	for i := range m.Lines {
		c.integer(4595+i, gsBit(i < len(p.Lines)))
		if i >= len(p.Lines) {
			c.number(4120+i, "")
			continue
		}
		line := p.Lines[i]
		c.number(4060+i, line.User)
		c.number(4090+i, line.User)
		c.number(4120+i, line.Password)
		c.integer(4150+i, 0)
		c.number(4180+i, firstString(line.DisplayName, line.Label, line.Extension))
		if line.AutoAnswer || line.VoicemailNumber != "" {
			warn("line %d needs handset or analogue phone settings for auto answer and voicemail", i+1)
		}
	}
	c.number(47, net.JoinHostPort(p.Server.Host, strconv.Itoa(p.Server.Port)))
	c.integer(31, 1)
	c.numberedSIP(p.Server, grandstreamFXS[0], c.Trust.checksSIP(m), dect)
	opus := 123
	if dect {
		opus = 125
	}
	c.numberedCodecs(codecs, grandstreamFXS[0].codec, opus, dect)
	if dect {
		c.dectHandsets(m, p, warn)
	} else {
		c.integer(271, 1)
	}
}

// dpHandsetLines are the ten line settings of each DP75x handset, and
// dpHandsetName the first handset's name (DP75x 1.0.21.33, Handset N /
// Handset Line Settings and General Settings). The numbers do not follow
// one pattern past handset 3. Every one is written, so a line set by hand
// on the base gives no handset another account.
var dpHandsetLines = [][10]int{
	{4300, 4301, 4302, 4303, 4304, 4305, 4306, 4307, 4308, 4309},
	{4310, 4311, 4312, 4313, 4314, 4315, 4316, 4317, 4318, 4319},
	{4320, 4321, 4322, 4323, 4324, 4325, 4326, 4327, 4328, 4329},
	{4250, 4251, 21320, 21321, 21322, 21323, 21324, 21325, 21326, 21327},
	{21328, 21329, 21330, 21331, 21332, 21333, 21334, 21335, 21336, 21337},
}

const dpHandsetName = 27020

// dectHandsets gives each handset the account of its line as line 1 and
// nothing else: a handset without a line gets no account, so it cannot
// call with somebody else's login. Pairing stays on the base.
func (c *grandstreamConfig) dectHandsets(m *Model, p *Profile, warn func(string, ...any)) {
	if m.DECTHandsets > len(dpHandsetLines) {
		warn("the %s pairs %d handsets; the template names line settings for %d", m.Name, m.DECTHandsets, len(dpHandsetLines))
	}
	for h := 1; h <= min(m.DECTHandsets, len(dpHandsetLines)); h++ {
		account, label := 0, ""
		for i, l := range p.Lines {
			if l.Handset == h {
				account, label = i+1, firstString(l.Label, l.Extension)
			}
		}
		for i, param := range dpHandsetLines[h-1] {
			if i == 0 {
				c.integer(param, account)
			} else {
				c.integer(param, 0)
			}
		}
		if len(label) > 10 {
			warn("handset %d's name is longer than the 10 characters the base takes; the base keeps its own", h)
			label = ""
		}
		if label != "" {
			c.number(dpHandsetName+h-1, label)
		}
	}
	warn("pair the handsets on the base; NeoPBX gives each paired handset its account")
}

func (c *grandstreamConfig) numberedSystem(v *Vendor, m *Model, p *Profile, warn func(string, ...any)) {
	// HT80x V2 1.0.15.3, DP75x 1.0.21.33 and GDS372x 1.0.3.9, the
	// system, date/time, security, diagnostics and upgrade sections.
	if p.ProvisioningURL != "" {
		c.configServer(m, p.ProvisioningURL)
	}
	c.number(22293, strings.ReplaceAll(p.Server.TLSMinVersion, ".", ""))
	isATA := m.Family == "HT80x V2" || m.Family == "HT81x V2"
	dp := m.Family == "DP75x" || m.Family == "DP755"
	if p.AdminPassword != "" {
		if isATA && (len(p.AdminPassword) < 4 || len(p.AdminPassword) > 30) {
			warn("Grandstream HT8xx V2 admin passwords require 4 to 30 characters")
		} else {
			c.number(2, p.AdminPassword)
		}
	}
	if strings.HasPrefix(m.Family, "GDS") {
		// The GDS templates list fixed offsets by number, with daylight
		// saving as a string of its own
		if p.TimeZone != "" {
			name := m.Family
			if name == "GDS37xx" {
				name = m.Name
			}
			warn("configure the Grandstream %s time zone on the device", name)
		}
	} else if zone := lookup(v, "timezone", p.TimeZone, "time zone", warn); zone != "" {
		c.number(64, zone)
		c.integer(143, 0)
	}
	if len(p.NTPServers) > 0 {
		c.number(30, p.NTPServers[0])
		c.integer(144, 0)
		if m.Family == "GDS37xx" {
			c.integer(5006, 1)
		}
	}
	if isATA && len(p.NTPServers) > 1 {
		c.number(8333, p.NTPServers[1])
	}
	if len(p.NTPServers) > 2 || (!isATA && len(p.NTPServers) > 1) {
		warn("Grandstream %s has fewer time server settings than requested", m.Family)
	}
	gds := m.Family == "GDS37xx"
	switch {
	case gds && p.NTPIntervalSeconds >= 3600:
		// GDS37xx: Update Interval (m), 60 to 1440
		c.integer(10006, min((p.NTPIntervalSeconds+59)/60, 1440))
	case p.NTPIntervalSeconds > 0 && (!dp || p.NTPIntervalSeconds < 300):
		warn("Grandstream %s keeps its own NTP update interval", m.Family)
	}
	if dp && p.NTPIntervalSeconds >= 300 {
		c.integer(5005, (p.NTPIntervalSeconds+59)/60)
	}
	if m.Family == "DP755" {
		// Enable Manual VLAN Configuration, then P51 and P87 below
		c.integer(22174, gsBit(p.Network.VLANID != 0))
	}
	if m.Family == "DP75x" {
		c.integer(27004, gsBit(p.Network.VLANID != 0))
		c.integer(5038, p.Network.VLANPriority)
		c.integer(5042, p.Network.VLANPriority)
	}
	if isATA {
		c.integer(22174, gsBit(p.Network.VLANID != 0))
		c.integer(8601, 46)
	}
	if m.Family != "DP75x" {
		c.integer(87, p.Network.VLANPriority)
	}
	c.integer(1684, gsBit(p.Network.LLDP))
	c.integer(51, p.Network.VLANID)
	off := p.SyslogOff()
	if sl := p.Syslog; sl != nil {
		if sl.Transport == TransportTCP || sl.Port != 514 {
			warn("Grandstream %s syslog uses a documented UDP or TLS server with the default port", m.Family)
			off = true
		} else {
			levels := []int{4, 4, 4, 4, 3, 3, 2, 1}
			c.integer(8402, gsBit(sl.Transport == TransportTLS))
			c.number(207, sl.Host)
			c.integer(208, levels[sl.Level])
		}
	}
	if off {
		// Syslog Level 0: None
		c.number(207, "")
		c.integer(208, 0)
	}
	mode, minimum := 194, 60
	if isATA {
		mode, minimum = 22296, 30
	}
	switch {
	case p.ResyncMinutes == 0:
		c.integer(mode, 0)
	case p.ResyncMinutes < minimum:
		warn("Grandstream %s periodic provisioning requires at least %d minutes", m.Family, minimum)
	default:
		// DP75x and GDS372x: 3 checks every P193 minutes; GXP: 1 does
		periodicMode := 3
		if m.Family == "GXP16xx" || m.Family == "GXP17xx" {
			periodicMode = 1
		}
		if isATA || m.Family == "DP755" || gds {
			// DP755 1.0.3.27 and GDS37xx: 1 checks every P193 minutes
			periodicMode = 1
		}
		c.integer(mode, periodicMode)
		c.integer(193, p.ResyncMinutes)
	}
	if writesDoorCode(m) && p.DoorCode != "" {
		// Remote PIN to Open the Door: digits, at most 8
		if p.DoorCode != redactedPassword && strings.Trim(p.DoorCode, "0123456789") != "" {
			warn("the %s takes a door code of digits alone", m.Name)
		} else {
			c.number(10457, p.DoorCode)
			c.integer(14858, 1)
		}
	}
	if writesCallHistory(m) {
		// Call Log of account 1: 0 log all, 2 disable
		c.integer(182, 2*gsBit(p.Shared))
	}
	if writesKeyTransfer(m) && p.KeyTransfer != "" {
		// GXP16xx 1.0.9.1 and GXP17xx 1.0.1.133, Transfer Mode via VPK: 0 blind, 1 attended
		c.integer(8390, gsBit(p.KeyTransfer == KeyTransferAttended))
	}
	if p.Language != "" || p.Country != "" {
		warn("Grandstream %s display language and tones are left to the device", m.Family)
	}
	if p.Phonebook != nil || len(p.Paging) != 0 {
		warn("Grandstream %s phonebook and multicast groups are left to the device", m.Family)
	}
	c.firmware(m, p.Firmware, warn)
}
