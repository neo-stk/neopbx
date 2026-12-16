package sipfirewall

import (
	"net/netip"
	"strings"
	"testing"
)

// Each listener's port with its own protocol only: UDP 5060 and TLS 5061
// drop UDP to 5060 and TCP to 5061, nothing else (decision P154a).
func TestTheScriptDropsOnlyEachListenersProtocol(t *testing.T) {
	ports := []Port{{"udp", 5060}, {"tcp", 5061}, {"udp", 5060}, {"sctp", 1}, {"tcp", 0}}
	nets := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("2001:db8::/32")}
	got := Script("neopbx_sip_abc", nets, ports)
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
	if empty := Script("neopbx_sip_abc", nil, ports); empty != "add table inet neopbx_sip_abc\ndelete table inet neopbx_sip_abc\n" {
		t.Errorf("without networks the table is only removed: %q", empty)
	}
}

// The table carries the instance's name; nothing but letters and digits
// gets into it.
func TestTheTableIsNamedAfterTheInstance(t *testing.T) {
	if name, ok := TableName("fernhill2"); !ok || name != "neopbx_sip_fernhill2" {
		t.Errorf("TableName = %q, %v", name, ok)
	}
	for _, bad := range []string{"", "ABC", "a b", "a;flush ruleset", "x}", strings.Repeat("a", 33)} {
		if _, ok := TableName(bad); ok {
			t.Errorf("TableName(%q) is accepted", bad)
		}
	}
}
