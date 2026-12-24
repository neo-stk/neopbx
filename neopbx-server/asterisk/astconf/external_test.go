package astconf

import (
	"context"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

// The transports name the address of an external host name, never the name:
// Asterisk would look it up at every reload and forget the address without
// an answer (#2980). Without any address they name none, so the SDP keeps
// the machine's own.
func TestTheTransportsNameTheAddressOfAnExternalHostName(t *testing.T) {
	const name = "pbx.example.net"
	for _, tc := range []struct {
		title, external, ip, want string
	}{
		{"an address", "203.0.113.10", "", "203.0.113.10"},
		{"a name", name, "203.0.113.11", "203.0.113.11"},
		{"a name nothing is known of", name, "", ""},
	} {
		t.Run(tc.title, func(t *testing.T) {
			conf := renderSample(t, func(c *Config) {
				c.System.ExternalAddress = tc.external
				c.System.ExternalIP, _ = netip.ParseAddr(tc.ip)
			})[FilePJSIPTransport]
			var want []string
			if tc.want != "" {
				want = []string{tc.want}
			}
			for _, tr := range []Transport{TransportUDP, TransportTCP, TransportTLS, TransportWS} {
				o := sectionOptions(t, conf, TransportName(tr))
				if !reflect.DeepEqual(o["external_media_address"], want) || !reflect.DeepEqual(o["external_signaling_address"], want) {
					t.Errorf("%s names %q and %q, want %q", tr, o["external_media_address"], o["external_signaling_address"], want)
				}
			}
			if strings.Contains(string(conf), "= "+name) {
				t.Error("an option names the host name")
			}
			got := WrittenExternalIP(conf)
			if got.IsValid() != (tc.want != "") || got.IsValid() && got.String() != tc.want {
				t.Errorf("read back as %s, want %q", got, tc.want)
			}
		})
	}
}

func TestTheAddressOfAnExternalHostNameStaysWithoutAnAnswer(t *testing.T) {
	addr := netip.MustParseAddr
	was := addr("203.0.113.10")
	for _, tc := range []struct {
		title string
		addrs []netip.Addr
		err   error
		want  string
		ok    bool
	}{
		{"no answer", nil, &net.DNSError{Err: "i/o timeout", IsTimeout: true}, "203.0.113.10", false},
		{"no such name", nil, &net.DNSError{Err: "no such host", IsNotFound: true}, "203.0.113.10", false},
		{"an IPv6 address only", []netip.Addr{addr("2001:db8::1")}, nil, "203.0.113.10", false},
		{"another address", []netip.Addr{addr("2001:db8::1"), addr("203.0.113.12")}, nil, "203.0.113.12", true},
		{"the private address of a resolver inside", []netip.Addr{addr("192.168.7.2")}, nil, "203.0.113.10", false},
		{"a loopback address while the router is offline", []netip.Addr{addr("127.0.0.1")}, nil, "203.0.113.10", false},
		{"a private one before the public one", []netip.Addr{addr("10.0.0.2"), addr("203.0.113.12")}, nil, "203.0.113.12", true},
		{"several with the one it had", []netip.Addr{addr("203.0.113.9"), was}, nil, "203.0.113.10", true},
		{"several others, whatever their order", []netip.Addr{addr("203.0.113.12"), addr("203.0.113.11")}, nil, "203.0.113.11", true},
	} {
		ip, ok := LookupExternal(context.Background(), func(context.Context, string) ([]netip.Addr, error) { return tc.addrs, tc.err }, "pbx.example.net", was)
		if ip.String() != tc.want || ok != tc.ok {
			t.Errorf("%s: %s %v, want %s %v", tc.title, ip, ok, tc.want, tc.ok)
		}
	}
}

// A server with a public address of its own next to a private one names the
// public one in From, to providers outside and to phones, when no external
// address is set (#2973).
func TestAServerNamesItsOwnPublicAddressInFrom(t *testing.T) {
	addr := netip.MustParseAddr
	const public = "203.0.113.10"
	hosted := func(to netip.Addr) (netip.Addr, bool) {
		if to.IsPrivate() {
			return addr("10.0.0.2"), true
		}
		return addr(public), true
	}
	office := func(netip.Addr) (netip.Addr, bool) { return addr("192.168.7.2"), true }
	lookup := func(_ context.Context, name string) ([]netip.Addr, error) {
		switch name {
		case "sip.example.net":
			return []netip.Addr{addr("198.51.100.7")}, nil
		case "gateway.example.net":
			return []netip.Addr{addr("10.0.0.9")}, nil
		}
		return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	}
	for _, tc := range []struct {
		title, host, external, fromDomain, bind string
		source                                  func(netip.Addr) (netip.Addr, bool)
		line, phone                             string
	}{
		{title: "a provider by name", host: "sip.example.net", source: hosted, line: public, phone: public},
		{title: "a provider at an address", host: "198.51.100.7", source: hosted, line: public, phone: public},
		{title: "a name without an answer", host: "silent.example.net", source: hosted, line: public, phone: public},
		{title: "a gateway in the server's own network", host: "10.0.0.9", source: hosted, phone: public},
		{title: "a gateway by name", host: "gateway.example.net", source: hosted, phone: public},
		{title: "a From domain of its own", host: "sip.example.net", fromDomain: "example.com", source: hosted, line: "example.com", phone: public},
		{title: "a bind to the public address", host: "sip.example.net", bind: public, source: office, line: public, phone: public},
		{title: "a server in an office", host: "sip.example.net", source: office},
		{title: "an external address", host: "sip.example.net", external: "203.0.113.99", source: hosted, line: "203.0.113.99", phone: "203.0.113.99"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			cfg := sampleConfig()
			s := &cfg.System
			s.ExternalAddress, s.LocalNetworks, s.UDP.Address = tc.external, nil, "0.0.0.0"
			if tc.bind != "" {
				s.UDP.Address = tc.bind
			}
			for i := range cfg.Trunks {
				if tr := &cfg.Trunks[i]; tr.ID == "t1" {
					tr.Host, tr.OutboundProxy, tr.FromDomain, tr.Second = tc.host, "", tc.fromDomain, nil
				}
			}
			cfg = WithPublicAddress(context.Background(), cfg, lookup, tc.source)
			cfg, _ = WithLocalTrunks(context.Background(), cfg, lookup, nil)
			for i := range cfg.Trunks {
				if tr := cfg.Trunks[i]; tr.ID == "t1" {
					if got := trunkFromDomain(cfg.System, tr); got != tc.line {
						t.Errorf("the line's From names %q, want %q", got, tc.line)
					}
				}
			}
			if got := cfg.System.fromAddress(); got != tc.phone {
				t.Errorf("phones get %q in From, want %q", got, tc.phone)
			}
		})
	}
}
