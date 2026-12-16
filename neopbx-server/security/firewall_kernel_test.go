package security

import (
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The firewall set on a real kernel, only where NEOPBX_TEST_NFT asks for
// it: in a throwaway network namespace (a container) with nft, never on a
// development machine's own firewall.
//
//	NEOPBX_TEST_NFT=allowed  with CAP_NET_ADMIN: the table goes in with the
//	                         protected address cut out, and Clear removes it
//	                         (NEOPBX_TEST_NFT_KEEP=1 leaves it for a packet test)
//	NEOPBX_TEST_NFT=denied   without it: the server falls back, naming why
func TestTheFirewallSetOnARealKernel(t *testing.T) {
	mode := os.Getenv("NEOPBX_TEST_NFT")
	if mode == "" {
		t.Skip("NEOPBX_TEST_NFT is not set")
	}
	table, _ := FirewallTableName("kerneltest")
	fw, reason := DetectNFTables(t.Context(), table)
	if mode == "denied" {
		if fw != nil || reason != FirewallNoPermission {
			t.Fatalf("without the right: firewall %v, reason %q", fw, reason)
		}
		return
	}
	if fw == nil {
		t.Fatalf("no firewall: %s", reason)
	}
	entries := FirewallEntries([]netip.Prefix{netip.MustParsePrefix("10.213.47.0/24")},
		[]netip.Prefix{netip.MustParsePrefix("10.213.47.12/32"), netip.MustParsePrefix("10.213.47.2/32")})
	if err := fw.Apply(t.Context(), entries, []SIPPort{{Proto: "udp", Port: 5060}}); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("nft", "list", "table", "inet", table).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	listed := string(out)
	// The elements as nft lists them, one token each
	var elems []string
	if i := strings.Index(listed, "elements = {"); i >= 0 {
		body := listed[i+len("elements = {"):]
		body = body[:strings.Index(body, "}")]
		for _, f := range strings.FieldsFunc(body, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
			elems = append(elems, f)
		}
	}
	for _, want := range []string{"10.213.47.0/31", "10.213.47.3", "10.213.47.13", "10.213.47.128/25"} {
		if !slices.Contains(elems, want) {
			t.Errorf("the set lacks %s: %v", want, elems)
		}
	}
	for _, e := range elems {
		p, err := netip.ParsePrefix(e)
		if err != nil {
			a, aerr := netip.ParseAddr(e)
			if aerr != nil {
				t.Fatalf("element %q", e)
			}
			p = netip.PrefixFrom(a, 32)
		}
		for _, kept := range []string{"10.213.47.12", "10.213.47.2"} {
			if p.Contains(netip.MustParseAddr(kept)) {
				t.Errorf("the set holds protected %s in %s", kept, e)
			}
		}
	}
	if !strings.Contains(listed, "th dport 5060 drop") {
		t.Errorf("the chain does not drop the SIP port:\n%s", listed)
	}
	if os.Getenv("NEOPBX_TEST_NFT_KEEP") == "1" {
		return
	}
	if err := fw.Clear(t.Context()); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("nft", "list", "table", "inet", table).CombinedOutput(); err == nil {
		t.Errorf("the table is still there after Clear:\n%s", out)
	}
}
