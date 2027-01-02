package phonefarm_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/phonefarm"
)

// testTLSConfig makes a throwaway certificate for 127.0.0.1 and a TLS
// configuration that serves it and trusts only it.
func testTLSConfig(t *testing.T) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "phonefarm test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key, Leaf: cert}},
		RootCAs:      pool,
		MinVersion:   tls.VersionTLS12,
	}
}

func TestTLS(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t, phonefarm.WithTransport(phonefarm.TLS), phonefarm.WithTLSConfig(testTLSConfig(t)))
	ctx := f.Context()
	alice, bob := f.Phone("alice"), f.Phone("bob")
	if !strings.Contains(alice.URI(), "transport=tls") {
		t.Fatalf("URI %s does not ask for TLS", alice.URI())
	}
	out, in := connect(t, ctx, alice, bob)
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))
	if !strings.Contains(bob.Log(), "Via: SIP/2.0/TLS") {
		t.Error("bob's log shows no request sent over TLS")
	}
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
}

// SIP over WebSocket (#6): calls, audio and hang-up between two phones on
// WS and on WSS, the way the web caller talks.
func TestWebSocket(t *testing.T) {
	t.Parallel()
	for _, tr := range []phonefarm.Transport{phonefarm.WS, phonefarm.WSS} {
		t.Run(string(tr), func(t *testing.T) {
			t.Parallel()
			f := phonefarm.New(t, phonefarm.WithTransport(tr), phonefarm.WithTLSConfig(testTLSConfig(t)))
			ctx := f.Context()
			alice, bob := f.Phone("alice"), f.Phone("bob")
			if !strings.Contains(alice.URI(), "transport="+string(tr)) {
				t.Fatalf("URI %s does not ask for %s", alice.URI(), tr)
			}
			out, in := connect(t, ctx, alice, bob)
			must(t, out.HearsOnly(ctx, bob.Tone()))
			must(t, in.HearsOnly(ctx, alice.Tone()))
			via := "Via: SIP/2.0/" + strings.ToUpper(string(tr)) + " "
			if !strings.Contains(bob.Log(), via) || !strings.Contains(alice.Log(), via) {
				t.Errorf("the logs show no request sent over %s", tr)
			}
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
		})
	}
}
