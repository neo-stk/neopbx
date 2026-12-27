package ssrfguard

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestCheckRefusesLocalPrivateAndMetadataAddresses(t *testing.T) {
	var p Policy
	for _, s := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "100.64.0.1", "169.254.169.254",
		"0.0.0.0", "::1", "::", "fe80::1", "fd12::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
		"64:ff9b::a00:1", "2002:a00:1::", "64:ff9b:1::a00:1",
		"64:ff9b:1:a00:0:100:808:808", "64:ff9b:1:a:0:1:808:808", "64:ff9b:1:0:a:0:108:808", "224.0.0.1", "255.255.255.255",
	} {
		if err := p.Check(netip.MustParseAddr(s)); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s passed", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "2001:db8::1", "1.1.1.1", "64:ff9b::808:808", "64:ff9b:1::808:808"} {
		if err := p.Check(netip.MustParseAddr(s)); err != nil {
			t.Errorf("%s refused: %v", s, err)
		}
	}
}

func TestAllowedNetworksLetPrivateAddressesThroughButNeverMetadata(t *testing.T) {
	nets, err := ParseNetworks([]string{"10.20.0.0/16", "127.0.0.1", "169.254.0.0/16"})
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Allowed: nets}
	if err := p.Check(netip.MustParseAddr("10.20.5.5")); err != nil {
		t.Errorf("allowed network refused: %v", err)
	}
	if err := p.Check(netip.MustParseAddr("127.0.0.1")); err != nil {
		t.Errorf("allowed address refused: %v", err)
	}
	if err := p.Check(netip.MustParseAddr("10.21.0.1")); err == nil {
		t.Error("an address outside the allowed network passed")
	}
	if err := p.Check(netip.MustParseAddr("169.254.169.254")); err == nil {
		t.Error("the metadata address passed inside an allowed network")
	}
	if got := FormatNetworks(nets); got[1] != "127.0.0.1" || got[0] != "10.20.0.0/16" {
		t.Errorf("format: %v", got)
	}
	if _, err := ParseNetworks([]string{"not a network"}); err == nil {
		t.Error("text that is no network was read")
	}
}

// The check runs at connect, so a public URL that redirects to this host
// is refused too.
func TestHTTPClientRefusesLoopbackAtConnectAndAfterRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "ok") }))
	defer target.Close()
	c := Policy{}.HTTPClient(2 * time.Second)
	if _, err := c.Get(target.URL); !errors.Is(err, ErrBlocked) {
		t.Fatalf("loopback without an allowed network: %v", err)
	}
	allowed := Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}.HTTPClient(2 * time.Second)
	res, err := allowed.Get(target.URL)
	if err != nil {
		t.Fatalf("allowed loopback: %v", err)
	}
	_ = res.Body.Close()

	// A redirect from an allowed host to another, not allowed one
	other, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Skip("no 127.0.0.2 here")
	}
	_ = other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+other.Addr().String()+"/", http.StatusFound)
	}))
	defer redirect.Close()
	if _, err := allowed.Get(redirect.URL); !errors.Is(err, ErrBlocked) {
		t.Errorf("redirect to 127.0.0.2: %v", err)
	}
}

// A request to an https address stays on https through every redirect,
// unless http is allowed for the target.
func TestHTTPClientStaysOnHTTPS(t *testing.T) {
	plain := 0
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { plain++ }))
	defer target.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/twice" {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer secure.Close()
	for _, allowed := range []bool{false, true} {
		c := Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, RedirectToHTTP: allowed}.HTTPClient(2 * time.Second)
		c.Transport.(*http.Transport).TLSClientConfig = secure.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		for _, path := range []string{"/", "/twice"} {
			plain = 0
			res, err := c.Get(secure.URL + path)
			if err == nil {
				_ = res.Body.Close()
			}
			if allowed && (err != nil || plain != 1) || !allowed && (!errors.Is(err, ErrBlocked) || plain != 0) {
				t.Errorf("http allowed %v, %s: %v, %d requests over http", allowed, path, err, plain)
			}
		}
	}
}

func TestCheckURLWantsHTTPSWithoutCredentials(t *testing.T) {
	for _, s := range []string{"", "ftp://idp.example", "https://user:pw@idp.example", "https:///x", "idp.example/x", "https://idp.example/#frag"} {
		if _, err := CheckURL(s, false); err == nil {
			t.Errorf("%q passed", s)
		}
	}
	if _, err := CheckURL("http://idp.example", false); err == nil {
		t.Error("http passed without allowHTTP")
	}
	if _, err := CheckURL("http://idp.example", true); err != nil {
		t.Errorf("http with allowHTTP: %v", err)
	}
	if _, err := CheckURL("https://idp.example/realms/fernhill", false); err != nil {
		t.Errorf("https: %v", err)
	}
}

// An address of a local gateway passes only when its own network is
// allowed, and never when a way to read it gives a metadata address.
func TestLocalGatewayAddressesPassOnlyInTheirOwnNetwork(t *testing.T) {
	const site = "64:ff9b:1:808:8:800::"
	inner := Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("8.8.8.8/32")}}
	if err := inner.Check(netip.MustParseAddr(site)); !errors.Is(err, ErrBlocked) {
		t.Errorf("%s passed by its IPv4 address: %v", site, err)
	}
	own := Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("64:ff9b:1::/48")}}
	if err := own.Check(netip.MustParseAddr(site)); err != nil {
		t.Errorf("%s refused in its allowed network: %v", site, err)
	}
	for _, s := range []string{"64:ff9b:1:a9fe:a9:fe00:808:808", "64:ff9b:1:a9:fe:a9fe:808:808", "64:ff9b:1:0:a9:fea9:fe08:808", "64:ff9b:1:1::a9fe:a9fe"} {
		if err := own.Check(netip.MustParseAddr(s)); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s passed: %v", s, err)
		}
	}
}
