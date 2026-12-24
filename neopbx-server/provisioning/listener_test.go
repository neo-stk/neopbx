package provisioning

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// tlsRefused lists the fetch log's tls_refused lines.
func tlsRefused(t *testing.T, s Store) []Fetch {
	t.Helper()
	all, _, err := s.Fetches(context.Background(), FetchFilter{AllDepartments: true}, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []Fetch
	for _, f := range all {
		if f.Reason == ReasonTLSRefused {
			out = append(out, f)
		}
	}
	return out
}

// waitLines waits until the fetch log has n tls_refused lines; ConnState
// reports a close after the client is gone.
func waitLines(t *testing.T, s Store, n int) []Fetch {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := tlsRefused(t, s)
		if len(got) >= n || time.Now().After(deadline) {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// serverCertificate makes a server certificate for an address.
func (ca *testCA) serverCertificate(t *testing.T, ip string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(3), Subject: pkix.Name{CommonName: "pbx.example.com"},
		IPAddresses: []net.IP{net.ParseIP(ip)}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// TestAFailedHandshakeGoesIntoTheFetchLog runs the phones' TLS listener
// (PhoneServer with the service) and lets clients fail their handshake: a
// firmware that speaks TLS 1.1 at most, and a phone that does not trust
// the server's certificate. Each failure is a tls_refused line with the
// address, one a minute per address; a good connection and a port scan
// that sends no client hello leave none.
func TestAFailedHandshakeGoesIntoTheFetchLog(t *testing.T) {
	e := newTestEnv(t)
	ca := newTestCA(t, "Server stand-in CA")
	base := &tls.Config{Certificates: []tls.Certificate{ca.serverCertificate(t, "127.0.0.1")}}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.svc.ServePhone(w, r, RequestOf(r, "127.0.0.1", true))
	})
	srv := PhoneServer(handler, base, e.svc)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { srv.Close() })
	addr := ln.Addr().String()
	dial := func(cfg *tls.Config) error {
		c, err := tls.Dial("tcp", addr, cfg)
		if err == nil {
			c.Close()
		}
		return err
	}

	// A port scan: connected and gone without a client hello
	if c, err := net.Dial("tcp", addr); err == nil {
		c.Close()
	}
	// A good phone: handshake and a request
	good := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca.pool}}}
	resp, err := good.Get("https://" + addr + "/provisioning/mac/y000000000096.cfg")
	if err != nil {
		t.Fatalf("a good phone: %v", err)
	}
	resp.Body.Close()
	good.CloseIdleConnections()
	time.Sleep(200 * time.Millisecond)
	if got := tlsRefused(t, e.store); len(got) != 0 {
		t.Fatalf("a good connection or a port scan was logged: %+v", got)
	}

	// Old firmware: TLS 1.1 at most
	if err := dial(&tls.Config{RootCAs: ca.pool, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}); err == nil {
		t.Fatal("a TLS 1.1 client got through")
	}
	got := waitLines(t, e.store, 1)
	if len(got) != 1 || got[0].Address != "127.0.0.1" || got[0].PhoneID != "" || got[0].Result != "refused" || !got[0].Secure {
		t.Fatalf("the refused handshake: %+v", got)
	}
	// The same address again within the minute: no second line
	if err := dial(&tls.Config{RootCAs: ca.pool, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}); err == nil {
		t.Fatal("a TLS 1.1 client got through")
	}
	time.Sleep(200 * time.Millisecond)
	if got := tlsRefused(t, e.store); len(got) != 1 {
		t.Fatalf("a retry within the minute added a line: %d", len(got))
	}

	// A minute later: a phone that does not trust the server's certificate
	e.clock.Add(time.Minute)
	if err := dial(&tls.Config{RootCAs: x509.NewCertPool()}); err == nil {
		t.Fatal("a client without the CA got through")
	}
	if got := waitLines(t, e.store, 2); len(got) != 2 {
		t.Fatalf("an untrusted certificate was not logged: %+v", got)
	}
}

// TestARefusedHandshakeFromThePhonesAddressNamesTheFirmware: a T46G set
// up by hand registers from 198.51.100.46; after the switch to automatic
// set-up its old firmware fails the handshake from that address, and the
// phone's answer names the firmware it needs. The same failure from
// another address names nothing, and a model without a minimum never.
func TestARefusedHandshakeFromThePhonesAddressNamesTheFirmware(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Contacts = fakeContacts{"dev-17": {"198.51.100.46"}}
	ph := e.phone("001565aabb46", "yealink-t46g", "17")
	ctx := context.Background()
	need := func() string {
		t.Helper()
		got, err := e.svc.FirmwareNeeded(ctx, e.reload(ph.ID))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := need(); got != "" {
		t.Fatalf("before any handshake: %q", got)
	}
	e.clock.Add(time.Minute)
	e.svc.HandshakeFailed(HandshakeFailure{Address: "203.0.113.9"})
	if got := need(); got != "" {
		t.Errorf("a stranger's failed handshake named the phone's firmware: %q", got)
	}
	e.clock.Add(time.Minute)
	e.svc.HandshakeFailed(HandshakeFailure{Address: "198.51.100.46"})
	if got := need(); got != "28.83.0.136" {
		t.Errorf("a failed handshake from the phone's registered address: %q", got)
	}
	other := e.phone("001565aabb54", "yealink-t54w", "18")
	e.svc.Contacts = fakeContacts{"dev-18": {"198.51.100.46"}}
	if got, _ := e.svc.FirmwareNeeded(ctx, e.reload(other.ID)); got != "" {
		t.Errorf("a model without a minimum: %q", got)
	}
}

// TestRefusedHandshakesAreLimitedForTheWholeServer: a sender with many
// addresses gets TLSRefusedPerMinute lines a minute and no more; the rest
// are counted and reported in one line of the server's log with the first
// failure of the next minute. Addresses in one IPv6 /64 count as one, and
// the remembered addresses stay within the lines written.
func TestRefusedHandshakesAreLimitedForTheWholeServer(t *testing.T) {
	e := newTestEnv(t)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	// Fifty addresses of one /64: one line
	for i := 0; i < 50; i++ {
		e.svc.HandshakeFailed(HandshakeFailure{Address: fmt.Sprintf("2001:db8:1:2::%x", i+1)})
	}
	if got := len(tlsRefused(t, e.store)); got != 1 {
		t.Fatalf("one /64 wrote %d lines", got)
	}
	// A hundred addresses more: 59 lines fill the minute, 41 are counted
	for i := 0; i < 100; i++ {
		e.svc.HandshakeFailed(HandshakeFailure{Address: fmt.Sprintf("198.51.100.%d", i)})
	}
	if got := len(tlsRefused(t, e.store)); got != TLSRefusedPerMinute {
		t.Fatalf("%d tls_refused lines in a minute, want %d", got, TLSRefusedPerMinute)
	}
	e.svc.handshakesMu.Lock()
	remembered, dropped := len(e.svc.handshakes), e.svc.handshakeDropped
	e.svc.handshakesMu.Unlock()
	if remembered > TLSRefusedPerMinute || dropped != 41 {
		t.Errorf("remembered %d addresses, counted %d past the limit; want at most %d and 41", remembered, dropped, TLSRefusedPerMinute)
	}
	if strings.Contains(logged.String(), "more refused handshakes") {
		t.Error("the count was logged before the minute ended")
	}

	e.clock.Add(time.Minute)
	e.svc.HandshakeFailed(HandshakeFailure{Address: "203.0.113.1"})
	if !strings.Contains(logged.String(), "41 more refused handshakes") {
		t.Errorf("the next minute logged no count: %q", logged.String())
	}
	if got := len(tlsRefused(t, e.store)); got != TLSRefusedPerMinute+1 {
		t.Errorf("the next minute wrote no line: %d", got)
	}
	e.svc.handshakesMu.Lock()
	remembered = len(e.svc.handshakes)
	e.svc.handshakesMu.Unlock()
	if remembered != 1 {
		t.Errorf("the last minute's addresses are still remembered: %d", remembered)
	}
}
