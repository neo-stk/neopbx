package astconf

import (
	"context"
	"net"
	"net/netip"
	"reflect"
	"testing"
)

// What the check of the NAT settings says (#156), with the server's own
// address towards the provider as the kernel would give it.
func TestTheNATCheckNamesTheSettingToChange(t *testing.T) {
	addr := netip.MustParseAddr
	lookup := func(_ context.Context, name string) ([]netip.Addr, error) {
		switch name {
		case "sip.provider.example":
			return []netip.Addr{addr("2001:db8::7"), addr("198.51.100.7")}, nil
		case "pbx.example":
			return []netip.Addr{addr("203.0.113.10")}, nil
		case "silent.example":
			return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
		}
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	const private, public = "192.168.7.10", "203.0.113.10"
	line := Trunk{ID: "t1", Mode: TrunkRegister, Host: "sip.provider.example"}
	for _, tc := range []struct {
		name, external, from string
		local                []string
		phones               []string
		mod                  func(*System, *Trunk)
		want                 *NATProblem
		behind               bool
	}{
		{name: "right behind a NAT", external: public, from: private, local: []string{"192.168.7.0/24"}, behind: true},
		{name: "right by name", external: "pbx.example", from: private, behind: true},
		{name: "a public address of its own", from: public},
		{name: "missing", from: private, behind: true, want: &NATProblem{Kind: NATExternalMissing, Trunks: []string{"t1"}}},
		{name: "a name without an address", external: "gone.example", from: private, behind: true, want: &NATProblem{Kind: NATExternalUnknown}},
		{name: "a name without an answer", external: "silent.example", from: private, behind: true},
		{name: "a private external address", external: "10.1.2.3", from: private, behind: true,
			want: &NATProblem{Kind: NATExternalPrivate, Address: addr("10.1.2.3"), Trunks: []string{"t1"}}},
		{name: "another public address of its own", external: "203.0.113.99", from: public,
			want: &NATProblem{Kind: NATExternalWrong, Address: addr(public), Trunks: []string{"t1"}}},
		{name: "a second public address of its own", external: "203.0.113.99", from: public,
			mod: func(s *System, _ *Trunk) { s.InterfaceAddresses = []netip.Addr{addr(public), addr("203.0.113.99")} }},
		{name: "the provider in the local networks", external: public, from: private, local: []string{"0.0.0.0/0"}, behind: true,
			want: &NATProblem{Kind: NATProviderLocal, Address: addr("198.51.100.7"), Network: "0.0.0.0/0", Trunks: []string{"t1"}}},
		{name: "a provider in the office", from: private, mod: func(_ *System, tr *Trunk) { tr.Host = "192.168.7.1" }},
		{name: "a line over IPv6", from: private, mod: func(_ *System, tr *Trunk) { tr.IPVersion = IPv6 }},
		{name: "a line the other side registers at", from: private, mod: func(_ *System, tr *Trunk) { tr.Mode = TrunkPeer }},
		{name: "phones outside the local networks", external: public, from: private, behind: true, local: []string{"192.168.7.0/24"},
			phones: []string{"192.168.7.20", "192.168.8.20", "192.168.8.21", "198.51.100.20", "127.0.0.1", private, "100.64.0.9"},
			mod:    func(s *System, _ *Trunk) { s.InterfaceAddresses = []netip.Addr{addr(private)} },
			want:   &NATProblem{Kind: NATPhonesNotLocal, Address: addr("192.168.8.20"), Network: "192.168.8.0/24", Phones: 3}},
		{name: "phones without an external address", from: public, phones: []string{"192.168.8.20"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, tr := System{ExternalAddress: tc.external, LocalNetworks: tc.local}, line
			if tc.mod != nil {
				tc.mod(&s, &tr)
			}
			var phones []netip.Addr
			for _, p := range tc.phones {
				phones = append(phones, addr(p))
			}
			v := NATView{Lookup: lookup, Source: func(netip.Addr) (netip.Addr, bool) { return addr(tc.from), true }}
			got := v.Problems(context.Background(), Config{System: s, Trunks: []Trunk{tr}}, phones)
			if tc.want == nil && len(got) > 0 || tc.want != nil && (len(got) != 1 || !reflect.DeepEqual(got[0], *tc.want)) {
				t.Errorf("found %+v, want %+v", got, tc.want)
			}
			if _, public := v.Line(context.Background(), s, tr); public.IsValid() != tc.behind {
				t.Errorf("behind a NAT: %v, want %v", public.IsValid(), tc.behind)
			}
		})
	}
}

// Asterisk looks an external host name up again (dnsmgr.conf), and only a
// server with one has the file.
func TestAnExternalHostNameIsLookedUpAgain(t *testing.T) {
	for address, want := range map[string]bool{"": false, "203.0.113.10": false, "pbx.example.net": true} {
		cfg := sampleConfig()
		cfg.System.ExternalAddress = address
		files, err := Render(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := files[FileDNS]; ok != want {
			t.Errorf("external address %q: dnsmgr.conf %v, want %v", address, ok, want)
		}
	}
}
