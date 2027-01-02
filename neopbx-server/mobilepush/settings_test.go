package mobilepush

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/ssrfguard"
)

// An own relay on a private address is reached only when its network is
// allowed with NEOPBX_PUSH_RELAY_NETWORKS; every other private address stays
// refused, as for every request an admin's input points the server at.
func TestOwnRelayOnAPrivateNetworkNeedsItsNetworkAllowed(t *testing.T) {
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer relay.Close()

	_, err := clientWithNoRedirect(nil, nil).Get(relay.URL)
	if !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Fatalf("a relay on loopback without an allowed network: %v, want blocked", err)
	}

	other := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	_, err = clientWithNoRedirect(nil, other).Get(relay.URL)
	if !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Fatalf("a relay outside the allowed network: %v, want blocked", err)
	}

	allowed := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	_, err = clientWithNoRedirect(nil, allowed).Get(relay.URL)
	if err == nil || errors.Is(err, ssrfguard.ErrBlocked) {
		// The test server's certificate is not trusted: the request goes out
		// and fails on TLS, which is what an allowed network changes.
		t.Fatalf("a relay in the allowed network: %v, want a TLS error", err)
	}
}
