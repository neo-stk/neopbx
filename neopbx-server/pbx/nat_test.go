package pbx

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// An apply writes a line on the IP version its provider's name has, and
// keeps it there while the name gets no answer (#2657).
func TestAnApplyKeepsALinesIPVersionWithoutAnAnswer(t *testing.T) {
	h := newHarness(t)
	var silent atomic.Bool
	h.svc.o.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
		if silent.Load() {
			return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
		}
		return []netip.Addr{netip.MustParseAddr("2001:db8::7")}, nil
	}
	h.start()
	h.change(func(m *Model) {
		m.Asterisk.System.IPv6Address = "::"
		m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{ID: "7", Mode: astconf.TrunkAddress, Host: "sip.example.net",
			Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
	})
	over6 := func() bool { return strings.Contains(h.file(astconf.FilePJSIPTrunks), "transport = transport-udp6") }
	if !over6() {
		t.Fatal("a name with an IPv6 address only is not on the IPv6 transport")
	}
	silent.Store(true)
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 12002 })
	if !over6() {
		t.Error("the line moved to IPv4 while its name got no answer")
	}
}

// A line at a name that leads into the local networks, such as the router's,
// keeps the server's own address in From, as one at the address does (#156).
func TestALineAtALocalNameKeepsTheServersAddressInFrom(t *testing.T) {
	h := newHarness(t)
	var silent atomic.Bool
	h.svc.o.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
		switch {
		case silent.Load():
			return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
		case name == "router.example":
			return []netip.Addr{netip.MustParseAddr("fd00::1"), netip.MustParseAddr("192.168.7.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("198.51.100.7")}, nil
	}
	h.start()
	h.change(func(m *Model) {
		m.Asterisk.System.ExternalAddress, m.Asterisk.System.LocalNetworks = "203.0.113.10", []string{"192.168.7.0/24"}
		for id, host := range map[string]string{"7": "router.example", "8": "sip.example.net"} {
			m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{ID: id, Mode: astconf.TrunkAddress, Host: host,
				Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
		}
	})
	check := func(when string) {
		t.Helper()
		for id, want := range map[string]bool{"7": false, "8": true} {
			_, endpoint, _ := strings.Cut(h.file(astconf.FilePJSIPTrunks), "\n["+astconf.TrunkEndpoint(id)+"]\ntype = endpoint\n")
			endpoint, _, _ = strings.Cut(endpoint, "\n[")
			if endpoint == "" || strings.Contains(endpoint, "from_domain = 203.0.113.10") != want {
				t.Errorf("%s: line %s names the external address: want %v in\n%s", when, id, want, endpoint)
			}
		}
	}
	check("with an answer")
	silent.Store(true)
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 12002 })
	check("without an answer")
}

// What the provider sees settles what the server cannot know behind a NAT
// (#156): a missing external address gets a value to enter, and another one
// than the set one is wrong.
func TestWhatTheProviderSeesNamesTheWrongExternalAddress(t *testing.T) {
	set, other := netip.MustParseAddr("203.0.113.10"), netip.MustParseAddr("203.0.113.99")
	behind := LineNAT{External: set.String(), ExternalIPs: []netip.Addr{set}, Behind: true}
	missing := LineNAT{NATProblem: astconf.NATProblem{Kind: astconf.NATExternalMissing}, Behind: true}
	for _, tc := range []struct {
		name string
		line LineNAT
		seen netip.Addr
		kind string
		addr netip.Addr
	}{
		{"the external address", behind, set, "", netip.Addr{}},
		{"another address", behind, other, astconf.NATExternalWrong, other},
		{"no external address set", missing, other, astconf.NATExternalMissing, other},
		{"a private address, through a VPN", behind, netip.MustParseAddr("10.0.0.7"), "", netip.Addr{}},
		{"an address of the carrier's own network", behind, netip.MustParseAddr("100.64.0.7"), "", netip.Addr{}},
		{"nonsense for a missing one", missing, netip.MustParseAddr("127.0.0.1"), astconf.NATExternalMissing, netip.Addr{}},
		{"not behind a NAT", LineNAT{External: set.String(), ExternalIPs: []netip.Addr{set}}, other, "", netip.Addr{}},
	} {
		if got := tc.line.SeenAt(tc.seen); got.Kind != tc.kind || got.Address != tc.addr {
			t.Errorf("%s: %q at %v, want %q at %v", tc.name, got.Kind, got.Address, tc.kind, tc.addr)
		}
	}
}

// Web callers' and lines' contacts are no phones the local networks need.
func TestPhoneAddressesAreTheDevicesOwn(t *testing.T) {
	got := ParsePhoneAddresses(`  Contact:  dev-1/sip:dev-1@192.168.8.20:5060           1234567890 Avail         5.1
  Contact:  dev-2/sip:x@192.168.8.21:41000;transport=ws    1234567890 NonQual       nan
  Contact:  trk-1/sip:192.168.8.22:5060                    1234567890 Avail         5.1
`)
	if len(got) != 1 || got[0].String() != "192.168.8.20" {
		t.Errorf("phones at %v", got)
	}
}
