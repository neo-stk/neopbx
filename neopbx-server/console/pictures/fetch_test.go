package pictures

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// pictureHost is an https server on 127.0.0.1 and a fetcher that trusts
// it and may reach it.
func pictureHost(t *testing.T, h http.HandlerFunc) (*httptest.Server, Fetcher) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	f := Fetcher{
		ProviderHosts: []string{"127.0.0.1"},
		Policy:        ssrfguard.Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}},
		TLS:           srv.Client().Transport.(*http.Transport).TLSClientConfig,
	}
	return srv, f
}

func TestFetchReadsAPictureOverHTTPS(t *testing.T) {
	want := pngOf(t, field(30, 30, red, blue))
	srv, f := pictureHost(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(want) })
	got, err := f.Fetch(context.Background(), srv.URL+"/me.png")
	if err != nil || string(got) != string(want) {
		t.Fatalf("fetch: %v", err)
	}
}

func TestFetchRefusesAPrivateAddressOutsideTheAllowedNetworks(t *testing.T) {
	srv, f := pictureHost(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(pngOf(t, field(4, 4, red, blue))) })
	f.Policy = ssrfguard.Policy{}
	_, err := f.Fetch(context.Background(), srv.URL+"/me.png")
	if !errors.Is(err, ErrFetch) || !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Fatalf("a private address: %v", err)
	}
}

func TestFetchRefusesARedirectToAPrivateAddress(t *testing.T) {
	// 127.0.0.2 is outside the one allowed address
	srv, f := pictureHost(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://127.0.0.2/inside.png", http.StatusFound)
	})
	_, err := f.Fetch(context.Background(), srv.URL+"/me.png")
	if !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Fatalf("a redirect to a private address: %v", err)
	}
	// and the metadata service, which no allowed network opens
	srv2, f2 := pictureHost(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://169.254.169.254/latest/meta-data", http.StatusFound)
	})
	f2.Policy = ssrfguard.Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}}
	if _, err := f2.Fetch(context.Background(), srv2.URL+"/me.png"); !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Fatalf("a redirect to the metadata service: %v", err)
	}
}

func TestFetchFollowsRedirectsOnlyToHTTPSAndOnlyAFew(t *testing.T) {
	srv, f := pictureHost(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plain":
			http.Redirect(w, r, "http://127.0.0.1:1/me.png", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/once":
			http.Redirect(w, r, "/me.png", http.StatusFound)
		default:
			_, _ = w.Write(pngOf(t, field(4, 4, red, blue)))
		}
	})
	if _, err := f.Fetch(context.Background(), srv.URL+"/plain"); !errors.Is(err, ErrFetch) || !strings.Contains(err.Error(), "redirect to http") {
		t.Errorf("a redirect to http: %v", err)
	}
	if _, err := f.Fetch(context.Background(), srv.URL+"/loop"); !errors.Is(err, ErrFetch) || !strings.Contains(err.Error(), "too many") {
		t.Errorf("a redirect loop: %v", err)
	}
	if _, err := f.Fetch(context.Background(), srv.URL+"/once"); err != nil {
		t.Errorf("one redirect: %v", err)
	}
}

func TestFetchRefusesPlainHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("the server was asked") }))
	defer srv.Close()
	f := Fetcher{Policy: ssrfguard.Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}}
	if _, err := f.Fetch(context.Background(), srv.URL+"/me.png"); !errors.Is(err, ErrFetch) {
		t.Fatalf("http: %v", err)
	}
}

func TestFetchRefusesATooLargeBody(t *testing.T) {
	big := make([]byte, MaxFetchBytes+1)
	srv, f := pictureHost(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chunked" {
			// No length given: the reader stops at the limit
			w.(http.Flusher).Flush()
		}
		_, _ = w.Write(big)
	})
	for _, path := range []string{"/sized", "/chunked"} {
		if _, err := f.Fetch(context.Background(), srv.URL+path); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestFetchGivesUpOnASlowBody(t *testing.T) {
	release := make(chan struct{})
	srv, f := pictureHost(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
		w.(http.Flusher).Flush()
		// The body stops; the handler does not end it when the client gives up
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
	})
	defer close(release)
	f.Timeout = 300 * time.Millisecond
	start := time.Now()
	_, err := f.Fetch(context.Background(), srv.URL+"/slow.png")
	if !errors.Is(err, ErrFetch) {
		t.Fatalf("a slow body: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("gave up after %s", d)
	}
}

func TestFetchDecodesDataAddressesInPlaceAndRefusesSVG(t *testing.T) {
	want := pngOf(t, field(8, 8, red, blue))
	f := Fetcher{}
	got, err := f.Fetch(context.Background(), "data:image/png;base64,"+base64.StdEncoding.EncodeToString(want))
	if err != nil || string(got) != string(want) {
		t.Fatalf("a png data address: %v", err)
	}
	got, err = f.Fetch(context.Background(), "DATA:IMAGE/PNG;BASE64,"+base64.RawURLEncoding.EncodeToString(want))
	if err != nil || string(got) != string(want) {
		t.Fatalf("in capitals and url-safe: %v", err)
	}
	svg := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>MN</text></svg>`))
	if _, err := f.Fetch(context.Background(), "data:image/svg+xml;base64,"+svg); !errors.Is(err, ErrType) {
		t.Errorf("an svg data address: %v", err)
	}
	if _, err := f.Fetch(context.Background(), "data:image/png;base64,!!!not base64!!!"); !errors.Is(err, ErrBroken) {
		t.Errorf("broken base64: %v", err)
	}
	huge := base64.StdEncoding.EncodeToString(make([]byte, MaxFetchBytes+10))
	if _, err := f.Fetch(context.Background(), "data:image/png;base64,"+huge); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a huge data address: %v", err)
	}
}

// Two pictures fetched at the same moment must not share a TLS
// configuration that a transport writes to: every fetch gets its own copy.
func TestFetchLeavesTheSharedTLSConfigurationAlone(t *testing.T) {
	want := pngOf(t, field(8, 8, red, blue))
	srv, f := pictureHost(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(want) })
	shared := &tls.Config{RootCAs: f.TLS.RootCAs}
	f.TLS = shared
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := f.Fetch(context.Background(), srv.URL+"/me.png"); err != nil || string(got) != string(want) {
				t.Errorf("fetch: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(shared.NextProtos) != 0 {
		t.Fatalf("a fetch wrote %v into the shared TLS configuration", shared.NextProtos)
	}
}
