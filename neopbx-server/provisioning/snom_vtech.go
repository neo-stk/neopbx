package provisioning

import (
	"slices"
	"strconv"
	"strings"
)

// The Snom C620 and C520 conference phones read "<module>.<setting> =
// <value>" lines (C620 Administrator and Provisioning Manual, Rev. 3
// 12/24, and C520 WiMi Administrator and Provisioning Manual, Rev. 2
// 6/17, "Configuration File Parameter Guide"), not the desk phones' XML.
// Each holds three SIP accounts. A text value is written as it is; %NULL
// clears a setting ("Clearing parameters with %NULL"), so an account
// NeoPBX does not use is switched off with its password cleared.

func snomVtech(m *Model) bool { return m.Vars["format"] == "vtech" }

type snomVtechAccount struct {
	Line
	N                         int
	Transport, Voicemail, MWI string
	Codecs                    []string
}

type snomVtechData struct {
	snomData
	FileURL, SRTP, TimeZone, WebLanguage string
	Accounts                             []snomVtechAccount
	Unused                               []int
	SyslogPort, ResyncMinutes            int
	// OwnHTTPS: the phone meets the certificate at its fetches too
	OwnHTTPS bool
	// Checks: the phone has the authority, so its check goes on
	Checks bool
}

// vtechCodecs are the codec_priority values (sip_account.x.codec_priority.n)
var vtechCodecs = map[string]string{CodecPCMU: "g711u", CodecPCMA: "g711a", CodecG729: "g729", CodecG722: "g722"}

// vtechText refuses what a "name = value" line cannot carry: a line
// break, spaces at either end (the reader trims them) and %NULL, which
// clears the setting instead of writing it.
func vtechText(field, s string) error {
	if strings.ContainsAny(s, "\r\n\x00") {
		return invalid(field, "a line break cannot be written")
	}
	if strings.TrimSpace(s) != s {
		return invalid(field, "the C620 drops spaces at the start and end of a value")
	}
	if strings.EqualFold(s, "%NULL") {
		return invalid(field, "%%NULL clears the setting on the C620")
	}
	return nil
}

func snomVtechView(v *Vendor, base snomData, in RenderInput, warn func(string, ...any)) (any, error) {
	m, p := in.Model, in.Profile
	d := snomVtechData{snomData: base}
	// Neither manual says whether the phone also wants the certificate to
	// name the server. The check was off so far, so it goes on only where
	// the certificate does
	if in.Trust.Given() && in.Trust.Unnamed == "" {
		d.AuthorityURL, d.AuthorityURLs, d.OwnHTTPS = in.Trust.URL, in.Trust.urls(9), in.Trust.HTTPS
		d.Checks = in.Trust.Held
	}
	d.Profile = p
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s holds %d lines", m.Name, m.Lines)
	}
	// The C620 fetches exactly the file its URL names
	d.FileURL = strings.ReplaceAll(p.ProvisioningURL, "{mac}", strings.ToUpper(in.MAC))
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	// sip_account.x.codec_priority.1 to .7 on the C620, .1 to .5 on the
	// C520
	slots := 7
	if n, err := strconv.Atoi(m.Vars["codec_slots"]); err == nil {
		slots = n
	}
	var names []string
	for _, c := range codecs[:min(len(codecs), slots)] {
		names = append(names, vtechCodecs[c])
	}
	d.SRTP = "0"
	switch {
	case p.Server.SRTP != SRTPOff && !m.SRTP:
		warn("the %s does not encrypt audio", m.Name)
	case p.Server.SRTP == SRTPRequired:
		d.SRTP = "1"
		warn("the %s has SRTP on or off; nothing refuses a call without it", m.Name)
	case p.Server.SRTP == SRTPOptional:
		d.SRTP = "1"
	}
	if err := vtechText("admin_password", p.AdminPassword); err != nil {
		return nil, err
	}
	if len(p.AdminPassword) > 15 {
		return nil, invalid("admin_password", "the %s takes at most 15 characters", m.Name)
	}
	for i, l := range p.Lines {
		for field, val := range map[string]string{"label": l.Label, "display_name": l.DisplayName, "password": l.Password} {
			if err := vtechText(field, val); err != nil {
				return nil, err
			}
		}
		a := snomVtechAccount{Line: l, N: i + 1, Transport: p.Server.Transport, Codecs: names, MWI: "0"}
		if l.VoicemailNumber != "" {
			a.Voicemail, a.MWI = l.VoicemailNumber, "1"
		}
		if l.AutoAnswer {
			warn("line %d: the %s has no auto answer per account", i+1, m.Name)
		}
		d.Accounts = append(d.Accounts, a)
	}
	for n := len(p.Lines) + 1; n <= m.Lines; n++ {
		d.Unused = append(d.Unused, n)
	}
	if p.TimeZone != "" {
		// time_date.selected_timezone takes the zone's own name from a list
		if _, ok := v.Map("vtech_time_zone", p.TimeZone); ok {
			d.TimeZone = p.TimeZone
		} else {
			warn("the %s does not list the time zone %s; it keeps its own", m.Name, p.TimeZone)
		}
	}
	if p.Language != "" {
		d.WebLanguage, _ = v.Map("vtech_web_language", p.Language)
		// The C520's web interface speaks en, fr and es only
		if list := m.Vars["web_languages"]; list != "" && d.WebLanguage != "" && !slices.Contains(strings.Split(list, ","), d.WebLanguage) {
			warn("the %s's web interface has no %s; it keeps its own", m.Name, d.WebLanguage)
			d.WebLanguage = ""
		}
	}
	if len(p.NTPServers) > 1 {
		warn("the %s takes one time server; it gets %s", m.Name, p.NTPServers[0])
	}
	if p.Server.TLSMinVersion == "1.3" {
		warn("Snom documents no setting for the lowest TLS version on the %s", m.Name)
	}
	if sl := p.Syslog; sl != nil {
		if sl.Transport != TransportUDP {
			warn("the %s sends syslog over UDP only", m.Name)
		}
		d.Syslog, d.SyslogPort = sl.Host, sl.Port
		if m.Vars["syslog_ipv4"] == "yes" && strings.Contains(sl.Host, ":") {
			// The C520 takes an IPv4 syslog address
			warn("the %s sends syslog to an IPv4 address only; it sends none", m.Name)
			d.Syslog = ""
		}
	}
	switch {
	case p.ResyncMinutes == 0:
	case p.ResyncMinutes < 60:
		// provisioning.resync_time: 60 to 65535 minutes ("Resynchronization")
		warn("the %s checks for its file every 60 minutes at the most often", m.Name)
		d.ResyncMinutes = 60
	default:
		d.ResyncMinutes = min(p.ResyncMinutes, 65535)
	}
	if p.Firmware != nil {
		d.FirmwareURL = p.Firmware.URL
		if err := vtechText("firmware_url", d.FirmwareURL); err != nil {
			return nil, err
		}
	}
	if len(p.Keys) > 0 {
		warn("the %s takes no keys from NeoPBX", m.Name)
	}
	if p.Phonebook != nil {
		warn("the Snom driver does not set a remote phone book on the %s yet", m.Name)
	}
	if len(p.Paging) > 0 {
		warn("the %s has no multicast paging", m.Name)
	}
	return d, nil
}
