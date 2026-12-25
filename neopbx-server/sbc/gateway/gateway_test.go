package gateway

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

func TestTheStateFileIsPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sbc")
	if _, err := LoadState(dir); !errors.Is(err, ErrNotPaired) {
		t.Fatalf("an empty folder: %v", err)
	}
	if err := SaveState(dir, State{Server: "https://pbx.example.com", Secret: "s", SiteID: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState(dir); err != nil {
		t.Fatal(err)
	}
	os.Chmod(filepath.Join(dir, StateFile), 0o644)
	if _, err := LoadState(dir); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("a state file others may read: %v", err)
	}
}

func TestPairingNeedsHTTPSAndSaysWhatTheServerRefused(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	code := sbc.NewCode()
	if _, err := Pair(ctx, PairOptions{Server: "http://pbx.example.com", Code: code}); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("plain http: %v", err)
	}
	if _, err := Pair(ctx, PairOptions{Server: "https://pbx.example.com", Code: "short"}); err == nil {
		t.Fatal("a short code was sent")
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The console's CSRF rule: a write needs the token of the state
		if r.Method == http.MethodGet && r.URL.Path == statePath {
			json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"csrf_token": "t0k"}})
			return
		}
		if r.Header.Get(csrfHeader) != "t0k" {
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "no token", "code": "csrf_invalid"})
			return
		}
		var req sbc.PairRequest
		json.NewDecoder(r.Body).Decode(&req)
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "This code does not work.", "code": "site_code_invalid"})
	}))
	defer srv.Close()
	pin := sbc.PinOf(srv.Certificate())
	_, err := Pair(ctx, PairOptions{Server: srv.URL, Code: code, Pin: pin})
	var se *ServerError
	if !errors.As(err, &se) || se.Code != "site_code_invalid" || se.Status != 400 {
		t.Fatalf("a refused code: %v", err)
	}
}

func TestBackoffGrowsWithAShareOfChance(t *testing.T) {
	for range 100 {
		d := jitter(time.Second)
		if d < time.Second || d > 1200*time.Millisecond {
			t.Fatalf("jitter %s", d)
		}
	}
}

func TestSIPIsCutOutOfAStream(t *testing.T) {
	read := func(stream string) (got []string, pings int, err error) {
		// One byte at a time, as a slow network brings it
		r := bufio.NewReaderSize(iotest.OneByteReader(strings.NewReader(stream)), 8<<10)
		for {
			var b []byte
			if b, err = readSIP(r, func() { pings++ }, func() {}); err != nil {
				return got, pings, err
			}
			got = append(got, string(b))
		}
	}
	a := "MESSAGE sip:a@b SIP/2.0\r\nContent-Length: 5\r\n\r\nhello"
	b := "SIP/2.0 200 OK\r\nl: 0\r\n\r\n"
	got, pings, err := read("\r\n\r\n" + a + b + "\r\n\r\n" + a)
	if len(got) != 3 || got[0] != a || got[1] != b || got[2] != a || pings != 2 || !errors.Is(err, io.EOF) {
		t.Fatalf("%q, %d pings, %v", got, pings, err)
	}
	for name, stream := range map[string]string{
		"another protocol": "GET / HTTP/1.1\r\nHost: x\r\n\r\n",
		"no line end":      strings.Repeat("x", 20<<10),
		"endless headers":  "INVITE sip:a@b SIP/2.0\r\n" + strings.Repeat("X: "+strings.Repeat("y", 1000)+"\r\n", 40),
		"two lengths":      "INVITE sip:a@b SIP/2.0\r\nContent-Length: 5\r\nl: 0\r\n\r\nhello",
		"a negative one":   "INVITE sip:a@b SIP/2.0\r\nContent-Length: -1\r\n\r\n",
		"a huge one":       "INVITE sip:a@b SIP/2.0\r\nContent-Length: 999999999\r\n\r\n",
	} {
		if got, _, err := read(stream); len(got) != 0 || !errors.Is(err, errNotSIPStream) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

// TestARefusedCertificateSaysWhy: the gateway takes no certificate of
// another name or of an authority nobody knows, and says which it was.
func TestARefusedCertificateSaysWhy(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	addr := srv.Listener.Addr().String()
	dial := func(name string, roots *x509.CertPool) error {
		c, err := tls.Dial("tcp", addr, sbc.ClientTLS(name, roots, nil))
		if err == nil {
			c.Close()
		}
		return err
	}
	if err := dial("example.com", roots); err != nil {
		t.Fatalf("a trusted certificate: %v", err)
	}
	if err := dial("pbx.test", roots); !errors.Is(err, sbc.ErrUntrusted) || !strings.Contains(err.Error(), "pbx.test") {
		t.Errorf("another name: %v", err)
	}
	if err := dial("example.com", x509.NewCertPool()); !errors.Is(err, sbc.ErrUntrusted) || !strings.Contains(err.Error(), "unknown authority") {
		t.Errorf("an unknown authority: %v", err)
	}
}

// A phone that takes nothing keeps its provisioning connection for a limited
// time, also when the server has ended its side.
func TestAPhoneThatTakesNothingLosesItsConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		phone, lan := net.Pipe()
		defer phone.Close()
		tunnel, server := net.Pipe()
		go func() { _, _ = server.Write([]byte("a file")); server.Close() }()
		start := time.Now()
		passBoth(lan, tunnel)
		if took := time.Since(start); took != provStall {
			t.Errorf("it ended after %v", took)
		}
		lan.Close()
		tunnel.Close()
	})
}
