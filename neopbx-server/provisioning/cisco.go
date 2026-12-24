package provisioning

import (
	"fmt"
	"regexp"
	"strings"
	"text/template"
)

// The Cisco driver writes the XML profile of the ATA 191 and ATA 192
// analogue adapters on multiplatform firmware ("Cisco ATA 191 and ATA 192
// Analog Telephone Adapter Provisioning Guide for Multiplatform
// Firmware"): a <flat-profile> with the voice parameters as elements, line
// N's with the suffix _N_ as in the guide's sample profile, and the
// router part nested in <router-configuration>.
//
// There is no MAC path. The factory Profile_Rule is ata$PSN.cfg without a
// scheme, which the adapter fetches over TFTP and which names no MAC
// address. The adapter's own URL goes into Profile_Rule by hand, with
// Cisco's macro $MA (the MAC address in lower case) in the file name.

func init() {
	driverMakers["cisco"] = func(v *Vendor) (Driver, error) {
		d, err := newTemplateDriver(v, template.FuncMap{"x": xmlText}, ciscoView)
		if err != nil {
			return nil, err
		}
		return &ciscoDriver{d}, nil
	}
}

type ciscoDriver struct{ *templateDriver }

// ciscoUA reads "Cisco/ATA192-MPP-11-1-0MPP-16(FCH2118DGQP)": the product
// name, the firmware, the serial number ("HTTP Provisioning"). It names no
// MAC address.
var ciscoUA = regexp.MustCompile(`(?i)\bCisco/(ATA19[12]-MPP)-([0-9][0-9A-Za-z-]*?)(?:\(|$)`)

func ciscoFileName(mac string) string { return "cisco-" + mac + ".xml" }

func (d *ciscoDriver) Files(_ *Model, mac string) []FileSpec {
	return []FileSpec{{Name: ciscoFileName(mac), Kind: FileConfig, Template: "profile.xml.tmpl", Secret: true, ContentType: "application/xml; charset=utf-8"}}
}

// PhoneURL is what goes into Profile_Rule by hand: $MA is the adapter's
// MAC address in lower case ("Macro Expansion Variables").
func (d *ciscoDriver) PhoneURL(folder string) string { return folder + "cisco-$MA.xml" }

func (d *ciscoDriver) BootstrapFile(string) (FileSpec, string, bool) { return FileSpec{}, "", false }

func (d *ciscoDriver) ParseUserAgent(header string) (UserAgent, bool) {
	m := ciscoUA.FindStringSubmatch(header)
	if m == nil {
		return UserAgent{}, false
	}
	return UserAgent{Model: strings.ToUpper(m[1]), Firmware: strings.TrimRight(m[2], "-")}, true
}

type ciscoLine struct {
	Line
	N                                  int
	Proxy, Transport, Secure, FaxCodec string
	Codecs                             [3]string
}

type ciscoData struct {
	*Profile
	ModelName, MACColons, ProfileRule string
	Lines                             []ciscoLine
	Unused                            []int
	TimeZone, NTP, FirmwareURL        string
	AuthorityURL                      string
	NTPSeconds, ResyncSeconds         int
}

func ciscoView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	m, p := in.Model, in.Profile
	d := ciscoData{Profile: p, AuthorityURL: in.Trust.givenURL(), ModelName: m.Name, MACColons: FormatMAC(in.MAC)}
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s has %d phone ports", m.Name, m.Lines)
	}
	// The adapter keeps fetching from the URL it was given, the file named
	// for its own MAC address
	d.ProfileRule = strings.ReplaceAll(p.ProvisioningURL, "$MA", in.MAC)
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	if len(codecs) > 3 {
		warn("the %s takes three codecs; it gets %s", m.Name, strings.Join(codecs[:3], ", "))
	}
	secure := "No"
	switch {
	case p.Server.SRTP != SRTPOff && !m.SRTP:
		warn("the %s does not encrypt audio", m.Name)
	case p.Server.SRTP == SRTPRequired:
		// Secure_Call_Setting: every outbound call is a secure call
		secure = "Yes"
	case p.Server.SRTP == SRTPOptional:
		warn("the %s encrypts every call or only those dialled with *18; it does not encrypt", m.Name)
	}
	// Fax: T.38, and G.711 by re-INVITE where the other side refuses it.
	// The adapter's own pass-through default, NSE, is Cisco's and not
	// one NeoPBX speaks (FAX_Passthru_Method: None, NSE or ReINVITE)
	faxCodec := "G711u"
	for _, c := range codecs {
		if c == CodecPCMA || c == CodecPCMU {
			faxCodec = v.Maps["codecs"][c]
			break
		}
	}
	for i, l := range p.Lines {
		cl := ciscoLine{Line: l, N: i + 1, Transport: strings.ToUpper(p.Server.Transport), Secure: secure, FaxCodec: faxCodec,
			Proxy: fmt.Sprintf("%s:%d", hostForURI(p.Server.Host), p.Server.Port)}
		if l.VoicemailNumber != "" {
			// Mailbox_ID is the mailbox, not the number to dial for it
			warn("line %d: dial %s for voicemail on the analogue phone", i+1, l.VoicemailNumber)
		}
		for j := range cl.Codecs {
			cl.Codecs[j] = "Unspecified"
			if j < len(codecs) {
				cl.Codecs[j] = v.Maps["codecs"][codecs[j]]
			}
		}
		if l.AutoAnswer {
			warn("line %d: the analogue phone on port %d has to answer by itself", i+1, i+1)
		}
		d.Lines = append(d.Lines, cl)
	}
	for n := len(p.Lines) + 1; n <= m.Lines; n++ {
		d.Unused = append(d.Unused, n)
	}
	d.TimeZone = lookup(v, "time_zone", p.TimeZone, "time zone", warn)
	if len(p.NTPServers) > 0 {
		// Time_Server takes one address or name
		d.NTP = p.NTPServers[0]
		if len(p.NTPServers) > 1 {
			warn("the %s takes one time server; it gets %s", m.Name, d.NTP)
		}
		d.NTPSeconds = p.NTPIntervalSeconds
	}
	if sl := p.Syslog; sl != nil {
		if sl.Transport != TransportUDP {
			warn("the %s sends syslog over UDP only", m.Name)
		}
		if strings.ContainsAny(sl.Host, ":") || !ipv4Address(sl.Host) {
			// Syslog_Server_IP takes an IPv4 address
			warn("the %s takes a syslog server as an IPv4 address; %s is left out", m.Name, sl.Host)
			d.Profile = cloneWithoutSyslog(p)
		}
	}
	d.ResyncSeconds = p.ResyncMinutes * 60
	if p.Firmware != nil {
		d.FirmwareURL = p.Firmware.URL
	}
	if p.Network.LLDP {
		warn("the guide names CDP and LLDP settings for the %s that NeoPBX does not set yet", m.Name)
	}
	if p.Server.TLSMinVersion == "1.3" {
		warn("Cisco documents no setting for the lowest TLS version on the %s", m.Name)
	}
	if p.Language != "" || p.Country != "" {
		warn("set the %s's tones and region on the adapter", m.Name)
	}
	if len(p.Keys) > 0 || p.Phonebook != nil || len(p.Paging) > 0 {
		warn("an analogue adapter takes no keys, phone book or paging")
	}
	return d, nil
}

// ipv4Address reports whether s is a dotted IPv4 address.
func ipv4Address(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 3 || strings.Trim(p, "0123456789") != "" {
			return false
		}
	}
	return true
}

func cloneWithoutSyslog(p *Profile) *Profile {
	q := *p
	q.Syslog = nil
	return &q
}
