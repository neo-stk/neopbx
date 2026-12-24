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
