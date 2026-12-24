package astconf

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// Which IP version a line reaches its provider's name over (#2657): IPv4
// while the name has an IPv4 address the server has a route to, else IPv6,
// unless the line says it itself; the endpoint's transport and its audio
// agree. With SIP over IPv6 off nothing moves.
func TestALineReachesItsProvidersNameOverTheRightIPVersion(t *testing.T) {
	v4, v6 := netip.MustParseAddr("198.51.100.7"), netip.MustParseAddr("2001:db8::7")
	names := map[string][]netip.Addr{"v4.example.net": {v4}, "v6.example.net": {v6}, "both.example.net": {v6, v4},
		"web6.example.net": {v6}, "_sip._udp.web6.example.net": {v4},
		"web4.example.net": {v4}, "_sip._udp.web4.example.net": {v6},
		"tcp4.example.net": {v6}, "_sip._tcp.tcp4.example.net": {v4}}
	lookup := func(ctx context.Context, name string) ([]netip.Addr, error) {
		// As LookupBy: SRV records are under names of their own
		if kind, _ := ctx.Value(lookupKind{}).(string); kind != hostItself {
			name = kind + name
		}
		if strings.HasSuffix(name, "silent.example.net") {
			return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
		}
		if a := names[name]; a != nil {
			return a, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	noIPv4 := func(ip netip.Addr) bool { return ip.Is6() }
	for _, tc := range []struct {
		name, host, proxy string
		port              int
		version           IPVersion
		route             func(netip.Addr) bool
		was               bool
		ipv6Off           bool
		want              bool
	}{
		{name: "an IPv4 name", host: "v4.example.net"},
		{name: "an IPv6 name", host: "v6.example.net", want: true},
		{name: "a name with both", host: "both.example.net"},
		{name: "a name with both, no route over IPv4", host: "both.example.net", route: noIPv4, want: true},
		{name: "a name with both, set to IPv6", host: "both.example.net", version: IPv6, want: true},
		{name: "an IPv6 name set to IPv4", host: "v6.example.net", version: IPv4},
		{name: "the proxy decides", host: "v4.example.net", proxy: "v6.example.net", want: true},
		{name: "a domain without records behind a proxy", host: "sip.provider.invalid", proxy: "both.example.net"},
		// Asterisk goes to the servers of the SRV records for the line's
		// transport, unless the line has a port (#2981)
		{name: "SRV records to IPv4, the name itself on IPv6", host: "web6.example.net"},
		{name: "SRV records to IPv6, the name itself on IPv4", host: "web4.example.net", want: true},
		{name: "SRV records and a port", host: "web6.example.net", port: 5070, want: true},
		{name: "SRV records for another transport", host: "tcp4.example.net", want: true},
		{name: "SRV records of the proxy", host: "v4.example.net", proxy: "web4.example.net", want: true},
		{name: "no answer keeps IPv6", host: "silent.example.net", was: true, want: true},
		{name: "no answer keeps IPv4", host: "silent.example.net"},
		{name: "SIP over IPv6 is off", host: "v6.example.net", ipv6Off: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := sampleConfig()
			if !tc.ipv6Off {
				cfg.System.IPv6Address = "::"
			}
			i := slices.IndexFunc(cfg.Trunks, func(tr Trunk) bool { return tr.ID == "t1" })
			tr := &cfg.Trunks[i]
			tr.Host, tr.OutboundProxy, tr.OutboundProxyPort, tr.IPVersion = tc.host, tc.proxy, 0, tc.version
			tr.Port, tr.Transport = tc.port, TransportUDP
			tr.Second = &TrunkServer{Host: "v6.example.net"}
			hop := tr.nextHopKey()
			cfg, now := WithTrunkFamilies(context.Background(), cfg, lookup, tc.route, map[string]bool{hop: tc.was}, false)
			if tc.version == IPAuto && now[hop] != tc.want {
				t.Errorf("remembered %v for %s, want %v", now[hop], hop, tc.want)
			}
			files, err := Render(cfg)
			if err != nil {
				t.Fatal(err)
			}
			check := func(section string, want bool) {
				t.Helper()
				transport, rtp := TransportName(TransportUDP), ""
				if want {
					transport, rtp = TransportName6(TransportUDP), "yes"
				}
				for _, s := range sectionsNamed(t, files[FilePJSIPTrunks], section) {
					switch s["type"][0] {
					case "endpoint":
						if s["transport"][0] != transport || strings.Join(s["rtp_ipv6"], "") != rtp {
							t.Errorf("%s: endpoint on %v with rtp_ipv6 %v, want %s and %q", section, s["transport"], s["rtp_ipv6"], transport, rtp)
						}
					case "registration":
						if s["transport"][0] != transport {
							t.Errorf("%s: registration on %v, want %s", section, s["transport"], transport)
						}
					}
				}
			}
			check(TrunkEndpoint("t1"), tc.want)
			// The second server's name has an IPv6 address only
			check(SecondEndpoint("t1"), !tc.ipv6Off && tc.version != IPv4)
		})
	}
}

// A line without a From domain of its own names the external address in From
// and P-Asserted-Identity, not the machine's private one (#156).
func TestALineBehindNATNamesTheExternalAddressInFrom(t *testing.T) {
	for _, tc := range []struct {
		name string
		mod  func(*System, *Trunk)
		want string
	}{
		{"a provider outside", func(*System, *Trunk) {}, "203.0.113.10"},
		{"its own domain wins", func(_ *System, t *Trunk) { t.FromDomain = "provider.example" }, "provider.example"},
		{"no external address", func(s *System, _ *Trunk) { s.ExternalAddress = "" }, ""},
		{"a provider in the local networks", func(_ *System, t *Trunk) { t.Host = "192.168.1.1" }, ""},
		{"a bridge", func(_ *System, t *Trunk) { t.Bridge = true }, ""},
		{"over IPv6", func(_ *System, t *Trunk) { t.IPVersion = IPv6 }, ""},
	} {
		s := System{ExternalAddress: "203.0.113.10", LocalNetworks: []string{"192.168.0.0/16"}}
		tr := Trunk{Host: "sip.provider.example"}
		tc.mod(&s, &tr)
		if got := trunkFromDomain(s, tr); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
