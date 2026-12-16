package security

import (
	"context"
	"math/rand/v2"
	"net/netip"
	"strings"
	"testing"
)

func prefixes(t *testing.T, list ...string) []netip.Prefix {
	t.Helper()
	var out []netip.Prefix
	for _, s := range list {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, aerr := netip.ParseAddr(s)
			if aerr != nil {
				t.Fatal(err)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		out = append(out, p)
	}
	return out
}

// firstOverlap is the first entry that overlaps a protected network.
func firstOverlap(entries, protected []netip.Prefix) (netip.Prefix, netip.Prefix, bool) {
	for _, e := range entries {
		for _, p := range protected {
			if e.Overlaps(p) {
				return e, p, true
			}
		}
	}
	return netip.Prefix{}, netip.Prefix{}, false
}

// A protected address never goes into the firewall set, however the block
// list covers it (decision P154): an allowed network, a trunk, a
// registered phone, loopback and the unspecified address. A wrong entry
// here cuts a customer's trunk off.
func TestTheFirewallSetNeverHoldsAProtectedAddress(t *testing.T) {
	cases := []struct {
		name               string
		blocked, protected []string
		want               []string
	}{
		{"a trunk inside a blocked /24", []string{"198.51.100.0/24"}, []string{"198.51.100.7"},
			[]string{"198.51.100.0/30", "198.51.100.4/31", "198.51.100.6/32", "198.51.100.8/29", "198.51.100.16/28", "198.51.100.32/27", "198.51.100.64/26", "198.51.100.128/25"}},
		{"a phone network that holds the block", []string{"203.0.113.9"}, []string{"203.0.113.0/24"}, nil},
		{"the exact address", []string{"203.0.113.9/32"}, []string{"203.0.113.9/32"}, nil},
		{"no overlap", []string{"192.0.2.0/24"}, []string{"198.51.100.1"}, []string{"192.0.2.0/24"}},
		{"loopback in a wide block", []string{"0.0.0.0/0", "127.0.0.0/8"}, nil, nil},
		{"IPv6 phone in a blocked /48", []string{"2001:db8:1::/48"}, []string{"2001:db8:1:2::5"}, nil},
		{"nested blocks once", []string{"192.0.2.0/24", "192.0.2.128/25", "192.0.2.5"}, nil, []string{"192.0.2.0/24"}},
		{"IPv4 phone does not cut IPv6", []string{"2001:db8::/32"}, []string{"192.0.2.1"}, []string{"2001:db8::/32"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			blocked, protected := prefixes(t, c.blocked...), prefixes(t, c.protected...)
			got := FirewallEntries(blocked, protected)
			if e, p, bad := firstOverlap(got, protected); bad {
				t.Fatalf("entry %s holds protected %s", e, p)
			}
			for _, e := range got {
				if Protected(e) {
					t.Fatalf("entry %s holds loopback or the unspecified address", e)
				}
			}
			if c.want != nil {
				var s []string
				for _, e := range got {
					s = append(s, e.String())
				}
				if strings.Join(s, " ") != strings.Join(c.want, " ") {
					t.Errorf("entries %v, want %v", s, c.want)
				}
			} else if c.name != "IPv6 phone in a blocked /48" && len(got) != 0 {
				t.Errorf("entries %v, want none", got)
			}
		})
	}
}

// Random block lists and protected addresses: no entry ever holds a
// protected address, and every blocked address that is not protected is
// still in the set.
func TestTheFirewallSetCutsOutExactlyTheProtectedAddresses(t *testing.T) {
	r := rand.New(rand.NewPCG(1187, 154))
	addr := func() netip.Addr {
		return netip.AddrFrom4([4]byte{198, 51, byte(r.IntN(4)), byte(r.IntN(256))})
	}
	for round := 0; round < 500; round++ {
		var blocked, protected []netip.Prefix
		for i := r.IntN(4) + 1; i > 0; i-- {
			blocked = append(blocked, netip.PrefixFrom(addr(), 20+r.IntN(13)).Masked())
		}
		for i := r.IntN(6); i > 0; i-- {
			protected = append(protected, netip.PrefixFrom(addr(), 24+r.IntN(9)).Masked())
		}
		got := FirewallEntries(blocked, protected)
		if e, p, bad := firstOverlap(got, protected); bad {
			t.Fatalf("round %d: entry %s holds protected %s (blocked %v, protected %v)", round, e, p, blocked, protected)
		}
		// Every address of 198.51.0.0/22 is in the set exactly when a block
		// holds it and no protected network does
		for i := 0; i < 1024; i++ {
			a := netip.AddrFrom4([4]byte{198, 51, byte(i >> 8), byte(i)})
			in := func(list []netip.Prefix) bool {
				for _, p := range list {
					if p.Contains(a) {
						return true
					}
				}
				return false
			}
			if want := in(blocked) && !in(protected); in(got) != want {
				t.Fatalf("round %d: %s in the set %v, want %v (blocked %v, protected %v)", round, a, in(got), want, blocked, protected)
			}
		}
	}
}

// Each listener's port with its own protocol only: UDP 5060 and TLS
// 5061 drop UDP to 5060 and TCP to 5061, nothing else (decision P154a).
func TestTheFirewallScriptDropsOnlyTheSIPPortsOfItsSets(t *testing.T) {
	ports := []SIPPort{{Proto: "udp", Port: 5060}, {Proto: "tcp", Port: 5061}, {Proto: "udp", Port: 5060}, {Proto: "sctp", Port: 1}, {Proto: "tcp", Port: 0}}
	got := FirewallScript("neopbx_sip_abc", prefixes(t, "192.0.2.0/24", "2001:db8::/32"), ports)
	for _, want := range []string{
		"add table inet neopbx_sip_abc\ndelete table inet neopbx_sip_abc\n",
		"table inet neopbx_sip_abc {",
		"elements = { 192.0.2.0/24 }",
		"elements = { 2001:db8::/32 }",
		"type filter hook input priority filter - 10; policy accept;",
		"ip saddr @blocked4 udp dport { 5060 } drop",
		"ip6 saddr @blocked6 udp dport { 5060 } drop",
		"ip saddr @blocked4 tcp dport { 5061 } drop",
		"ip6 saddr @blocked6 tcp dport { 5061 } drop",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("script lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "accept\n") || strings.Contains(got, "reject") || strings.Count(got, "drop") != 4 ||
		strings.Contains(got, "tcp dport { 5060") || strings.Contains(got, "udp dport { 5061") || strings.Contains(got, "sctp") {
		t.Errorf("the script does more than drop the sets' SIP packets on each listener's protocol:\n%s", got)
	}
	if empty := FirewallScript("neopbx_sip_abc", nil, ports); empty != "add table inet neopbx_sip_abc\ndelete table inet neopbx_sip_abc\n" {
		t.Errorf("without entries the table is only removed: %q", empty)
	}
}

// The table carries the server's id; nothing but letters and digits gets
// into its name.
func TestTheFirewallTableIsNamedAfterTheServer(t *testing.T) {
	if name, ok := FirewallTableName("3f9a00c21b7e4d55"); !ok || name != "neopbx_sip_3f9a00c21b7e4d55" {
		t.Errorf("FirewallTableName = %q, %v", name, ok)
	}
	for _, bad := range []string{"", "ABC", "a b", "a;flush ruleset", "x}", strings.Repeat("a", 33)} {
		if _, ok := FirewallTableName(bad); ok {
			t.Errorf("FirewallTableName(%q) is accepted", bad)
		}
	}
}

func TestNFTablesRunsTheScript(t *testing.T) {
	var scripts []string
	n := NFTables{Table: "neopbx_sip_abc", Run: func(_ context.Context, s string) error { scripts = append(scripts, s); return nil }}
	if err := n.Apply(t.Context(), prefixes(t, "192.0.2.1"), []SIPPort{{Proto: "udp", Port: 5060}}); err != nil {
		t.Fatal(err)
	}
	if err := n.Clear(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(scripts) != 2 || !strings.Contains(scripts[0], "192.0.2.1") || strings.Contains(scripts[1], "chain") {
		t.Errorf("scripts %q", scripts)
	}
}

// Present finds its own table by its whole name among the inet tables.
func TestNFTablesFindsItsOwnTable(t *testing.T) {
	list := "table inet filter\ntable inet neopbx_sip_abcd\ntable inet neopbx_sip_ab\n"
	for table, want := range map[string]bool{"neopbx_sip_ab": true, "neopbx_sip_abcd": true, "neopbx_sip_abc": false, "neopbx_sip_x": false} {
		n := NFTables{Table: table, List: func(context.Context) ([]byte, error) { return []byte(list), nil }}
		if got, err := n.Present(t.Context()); err != nil || got != want {
			t.Errorf("Present(%s) = %v, %v; want %v", table, got, err, want)
		}
	}
}
