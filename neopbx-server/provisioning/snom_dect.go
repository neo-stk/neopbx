package provisioning

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// The Snom M300, M400, M700 and M900 DECT bases (firmware 4.50 and
// higher) fetch the same file names as Snom's desk phones, but their
// settings file has a global, a server and an extension part (Snom,
// Provisioning Guide M900, M700, M300 v1.06; the M400 shares the M900's
// architecture). NeoPBX writes one account per handset, and one SIP server,
// or one more for each other set of transport, SRTP and codecs a handset's
// device has: account n on handset n, so a handset keeps its slot when another one is
// removed. Every other account of the base is switched off and its login
// emptied, so a removed handset's login does not stay on the base: the
// base keeps any setting a file leaves out ("DECT M-Series Provisioning").
//
// The file never sets a handset's IPUI. Pairing stays on the base, and a
// slot's default IPUI FFFFFFFFFF takes the next handset that pairs.

func snomDECT(m *Model) bool { return m.Vars["format"] == "dect" }

type snomDECTAccount struct {
	Line
	Slot int
	// Server is the number of the account's SIP server
	Server int
	// Bit is the M300's handset mask for the account (subscr_sip_ua_
	// subscribed_hs: 1 for handset 1, 2 for handset 2, 4 for handset 3)
	Bit int
}

// snomDECTServers is how many SIP servers a base takes (Server Settings:
// "Up to 10 servers with idx 1 to 10").
const snomDECTServers = 10

// snomDECTServer is one SIP server of the base: the same host with one
// set of transport, SRTP and codecs.
type snomDECTServer struct {
	N                                 int
	Outbound, Transport, SRTP, Codecs string
}

type snomDECTData struct {
	snomData
	Servers               []snomDECTServer
	SyslogPort, SyslogTLS int
	SubscribedHS          bool
	Accounts              []snomDECTAccount
	Unused                []int
}

func snomDECTView(v *Vendor, base snomData, in RenderInput, warn func(string, ...any)) (any, error) {
	m, p := in.Model, in.Profile
	d := snomDECTData{snomData: base, SubscribedHS: m.Vars["subscribed_hs"] == "on"}
	d.Profile = p
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s holds %d accounts", m.Name, m.Lines)
	}
	sets := newSnomDECTSets(v, m, p, warn)
	if p.Server.TLSMinVersion == "1.3" {
		warn("Snom documents no setting for the lowest TLS version on the %s; the base negotiates", m.Name)
	}
	used := map[int]bool{}
	for i, l := range p.Lines {
		slot := l.Handset
		if slot == 0 {
			// A profile without handsets (a test, or one line): line n on
			// handset n
			slot = i + 1
		}
		if slot < 1 || slot > m.DECTHandsets || used[slot] {
			return nil, invalid("handsets", "the %s has no handset %d, or it is listed twice", m.Name, slot)
		}
		used[slot] = true
		if l.AutoAnswer {
			warn("the %s cannot answer calls by itself on handset %d", m.Name, slot)
		}
		a := snomDECTAccount{Line: l, Slot: slot, Server: 1}
		var fits bool
		if a.Server, fits = sets.of(l); !fits {
			warn("the %s takes %d sets of transport, SRTP and codecs; handset %d gets the base's", m.Name, snomDECTServers, slot)
		}
		if d.SubscribedHS {
			a.Bit = 1 << (slot - 1)
		}
		d.Accounts = append(d.Accounts, a)
	}
	d.Servers = sets.servers
	for n := 1; n <= m.DECTHandsets; n++ {
		if !used[n] {
			d.Unused = append(d.Unused, n)
		}
	}
	d.LanguageName = lookup(v, "dect_language", p.Language, "language", warn)
	if p.Language != "" {
		d.WebLanguage, _ = v.Map("dect_web_language", p.Language)
	}
	d.TimeZone = lookup(v, "time_zone", p.TimeZone, "time zone", warn)
	d.Tones = lookup(v, "tones", p.Country, "country", warn)
	if len(p.NTPServers) > 0 {
		// ntp_server takes one name or address
		d.NTP = p.NTPServers[0]
		if len(p.NTPServers) > 1 {
			warn("the %s takes one time server; it gets %s", m.Name, d.NTP)
		}
	}
	d.NTPRefresh = p.NTPIntervalSeconds
	if sl := p.Syslog; sl != nil {
		d.Syslog, d.SyslogPort = sl.Host, sl.Port
		switch sl.Transport {
		case TransportTLS:
			// syslog_tls 1: TCP with TLS
			d.SyslogTLS = 1
		case TransportTCP:
			warn("the %s sends syslog over UDP or TLS only; it uses UDP", m.Name)
		}
	}
	if !p.Network.LLDP {
		warn("the guide names no LLDP setting for the %s", m.Name)
	}
	if p.Phonebook != nil {
		warn("the Snom driver does not set a remote phone book on the %s yet", m.Name)
	}
	if len(p.Paging) > 0 {
		warn("the %s has no multicast paging", m.Name)
	}
	if p.Firmware != nil {
		warn("the %s takes its firmware from a firmware-settings file NeoPBX does not write yet; update it on the base", m.Name)
	}
	if p.ResyncMinutes > 0 {
		warn("the guide names no timer for the %s to fetch its settings again; it fetches when it starts and when NeoPBX tells it", m.Name)
	}
	if len(p.Keys) > 0 {
		warn("the %s's handsets take no keys from the base's file", m.Name)
	}
	return d, nil
}

// snomDECTSets hands out the SIP servers of one base: server 1 does what
// the base's own device does, and each other set of transport, SRTP and
// codecs gets one of the next.
type snomDECTSets struct {
	v       *Vendor
	m       *Model
	p       *Profile
	warn    func(string, ...any)
	servers []snomDECTServer
}

func newSnomDECTSets(v *Vendor, m *Model, p *Profile, warn func(string, ...any)) *snomDECTSets {
	return &snomDECTSets{v: v, m: m, p: p, warn: warn, servers: []snomDECTServer{snomDECTServerOf(v, m, p, 1, warn)}}
}

// of is the number of the line's SIP server; fits is false when the base
// has no server left for it, and the line gets the base's.
func (s *snomDECTSets) of(l Line) (server int, fits bool) {
	if l.Media == nil {
		return 1, true
	}
	own := snomDECTServerOf(s.v, s.m, s.p.ForLine(l), len(s.servers)+1, s.warn)
	at := slices.IndexFunc(s.servers, func(x snomDECTServer) bool {
		x.N = own.N
		return x == own
	})
	switch {
	case at >= 0:
		return at + 1, true
	case len(s.servers) < snomDECTServers:
		s.servers = append(s.servers, own)
		return own.N, true
	}
	return 1, false
}

// HandsetsOverSets lists the handsets of a DECT base that get the base's
// transport, SRTP and codecs in place of their device's, because the base
// takes no further set of them (the Snom bases hold ten).
func (s *Service) HandsetsOverSets(ctx context.Context, set Settings, ph Phone) ([]int, error) {
	m := s.Catalog.Model(ph.Model)
	if m == nil || !snomDECT(m) || len(ph.Handsets) < snomDECTServers {
		return nil, nil
	}
	p, err := s.Profile(ctx, set, ph)
	if err != nil {
		return nil, err
	}
	sets := newSnomDECTSets(s.Catalog.Vendor(m.VendorID), m, &p, func(string, ...any) {})
	var out []int
	for _, l := range p.Lines {
		if _, fits := sets.of(l); !fits {
			out = append(out, l.Handset)
		}
	}
	return out, nil
}

// snomDECTServerOf is SIP server n of the base with the profile's
// transport, SRTP and codecs.
func snomDECTServerOf(v *Vendor, m *Model, p *Profile, n int, warn func(string, ...any)) snomDECTServer {
	// codec_priority_list takes at most five
	var names []string
	codecs := codecsFor(p, m, warn)
	for _, c := range codecs[:min(len(codecs), 5)] {
		names = append(names, v.Maps["codecs"][c])
	}
	// user_outbound takes addr:port (Server Settings, user_outbound)
	out := snomDECTServer{N: n, Outbound: fmt.Sprintf("%s:%d", hostForURI(p.Server.Host), p.Server.Port),
		Transport: p.Server.Transport, SRTP: "off", Codecs: strings.Join(names, ",")}
	switch {
	case p.Server.SRTP != SRTPOff && !m.SRTP:
		warn("the %s does not encrypt audio", m.Name)
	case p.Server.SRTP == SRTPRequired:
		// user_srtp and srv_srtp_auth go on together; the guide has no
		// setting that refuses a call without SRTP
		out.SRTP = "on"
		warn("the %s offers SRTP but has no setting to refuse a call without it", m.Name)
	case p.Server.SRTP == SRTPOptional:
		out.SRTP = "on"
	}
	return out
}
