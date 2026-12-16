package sipfirewall

import (
	"context"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The helper on a real kernel, only where NEOPBX_TEST_NFT asks for it: in
// a throwaway network namespace (a container) with nft, never on a
// development machine's own firewall.
//
//	NEOPBX_TEST_NFT=allowed  with CAP_NET_ADMIN: the table goes in, with the
//	                         listener's protocol only, and the removal takes
//	                         it out again
//	NEOPBX_TEST_NFT=denied   without it: the helper says it may not
func TestTheHelperOnARealKernel(t *testing.T) {
	mode := os.Getenv("NEOPBX_TEST_NFT")
	if mode == "" {
		t.Skip("NEOPBX_TEST_NFT is not set")
	}
	h := &Helper{Instance: "kerneltest", PeerUID: os.Getuid(), AsteriskUID: 5060, ProcNet: procNet(t),
		LocalAddrs: func() ([]netip.Addr, error) { return nil, nil }}
	code, err := h.Check(t.Context())
	if mode == "denied" {
		if code != CodeNoPermission {
			t.Fatalf("without the right: %s, %v", code, err)
		}
		return
	}
	if err != nil {
		t.Fatalf("the helper cannot keep its table: %s, %v", code, err)
	}
	resp := h.Handle(t.Context(), Request{Op: OpApply, Instance: "kerneltest",
		Networks: []string{"10.213.47.0/24", "2001:db8:47::/48"}, Ports: []Port{{"udp", 5060}, {"tcp", 5061}}})
	if !resp.OK {
		t.Fatalf("apply: %+v", resp)
	}
	out, err := exec.Command("nft", "list", "table", "inet", "neopbx_sip_kerneltest").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	listed := string(out)
	for _, want := range []string{"10.213.47.0/24", "2001:db8:47::/48", "udp dport 5060 drop", "tcp dport 5061 drop"} {
		if !strings.Contains(listed, want) {
			t.Errorf("the table lacks %q:\n%s", want, listed)
		}
	}
	if strings.Contains(listed, "tcp dport 5060") || strings.Contains(listed, "udp dport 5061") {
		t.Errorf("the table drops another protocol:\n%s", listed)
	}
	if r := h.Handle(t.Context(), Request{Op: OpPresent, Instance: "kerneltest"}); !r.OK || !r.Present {
		t.Errorf("present: %+v", r)
	}
	if os.Getenv("NEOPBX_TEST_NFT_KEEP") == "1" {
		return
	}
	if r := h.Handle(context.Background(), Request{Op: OpRemove, Instance: "kerneltest"}); !r.OK {
		t.Fatalf("remove: %+v", r)
	}
	if out, err := exec.Command("nft", "list", "table", "inet", "neopbx_sip_kerneltest").CombinedOutput(); err == nil {
		t.Errorf("the table is still there after the removal:\n%s", out)
	}
}
