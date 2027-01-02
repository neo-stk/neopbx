package sites

import (
	"net/http/httptest"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/config"
	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
)

// Behind a trusted proxy the tunnel's socket counts failed hellos against
// the gateway's address, not the proxy's: one wrong secret through the
// proxy must not lock every gateway out.
func TestTheTunnelSocketSeesTheGatewayBehindATrustedProxy(t *testing.T) {
	tp, err := httpx.ParseTrustProxy("10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	h := &handlers{d: &kit.Deps{Config: &config.Config{TrustProxy: tp}}}
	r := httptest.NewRequest("GET", "/ws/sites", nil)
	r.RemoteAddr = "10.0.0.5:41000"
	r.Header.Set("X-Forwarded-For", "198.51.100.7")
	if got := h.clientAddress(r); got != "198.51.100.7" {
		t.Fatalf("behind the proxy: %q", got)
	}
	// From an address the server does not trust, the header is the
	// sender's own claim.
	r.RemoteAddr = "203.0.113.9:41000"
	if got := h.clientAddress(r); got != "203.0.113.9" {
		t.Fatalf("from an untrusted sender: %q", got)
	}
}
