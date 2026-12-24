package provisioning

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"path"
	"strings"
	"testing"
	"time"
)

// issuer makes an authority below ca that ends at the given time.
func (ca *testCA) issuer(t *testing.T, name string, until time.Time) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: until, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return &testCA{cert: cert, key: key}
}

// algoStandIn is an authority with the shape of Algo's: a root, an
// intermediate and the issuing authority that signs the units.
func algoStandIn(t *testing.T) (issuing *testCA, pool *x509.CertPool) {
	t.Helper()
	root := newTestCA(t, "Algo Root Certificate Authority")
	until := time.Now().Add(24 * time.Hour)
	middle := root.issuer(t, "Algo Intermediate Certificate Authority", until)
	issuing = middle.issuer(t, "Algo Issuing Certificate Authority", until)
	pool = x509.NewCertPool()
	for _, ca := range []*testCA{root, middle, issuing} {
		pool.AddCert(ca.cert)
	}
	return issuing, pool
}

// TestTheAlgoAuthorityIsTheOneAlgoPublishes pins the shipped files to the
// fingerprints in vendors/algo/ca/SOURCE.md.
func TestTheAlgoAuthorityIsTheOneAlgoPublishes(t *testing.T) {
	want := map[string]string{
		"algo-root-ca.crt":         "8e60cc0f5e76d69b6d1aa80bf58124eb6acf4a1e8af2edfede14d7875cdce48a",
		"algo-intermediate-ca.crt": "488b4c1ec795f73411386fcf14f8f3ddf67d1074a697de71c7d3f71969130ae3",
		"algo-issuing-ca.crt":      "2ac2198cbce0eeddcd3120b27a3d033562e32c2fda77a5d7a3c8bce0ebed0e4e",
	}
	c, _ := testDrivers(t)
	v := c.Vendor("algo")
	if !v.HasClientCA() || len(v.ClientCA) != len(want) {
		t.Fatalf("Algo's authority: %v", v.ClientCA)
	}
	certs := map[string]*x509.Certificate{}
	for _, name := range v.ClientCA {
		data, err := vendorFiles.ReadFile(path.Join("vendors/algo/ca", name))
		if err != nil {
			t.Fatal(err)
		}
		block, rest := pem.Decode(data)
		if block == nil || len(strings.TrimSpace(string(rest))) > 0 {
			t.Fatalf("%s does not hold one certificate", name)
		}
		if sum := sha256.Sum256(block.Bytes); hex.EncodeToString(sum[:]) != want[name] {
			t.Errorf("%s has the fingerprint %x", name, sum)
		}
		if certs[name], err = x509.ParseCertificate(block.Bytes); err != nil {
			t.Fatal(err)
		}
	}
	root, middle, issuing := certs["algo-root-ca.crt"], certs["algo-intermediate-ca.crt"], certs["algo-issuing-ca.crt"]
	if err := middle.CheckSignatureFrom(root); err != nil {
		t.Errorf("the intermediate: %v", err)
	}
	if err := issuing.CheckSignatureFrom(middle); err != nil {
		t.Errorf("the issuing authority: %v", err)
	}
}

func TestAnAlgoUnitsFactoryCertificate(t *testing.T) {
	const mac = "00005e0053a1"
	issuing, pool := algoStandIn(t)
	c, _ := testDrivers(t)
	v := c.Vendor("algo")
	shipped := v.pool
	v.pool = pool
	snom := newTestCA(t, "Snom stand-in CA")
	c.Vendor("snom").pool = snom.pool
	lookalike, _ := algoStandIn(t)
	ends := time.Now().Add(-time.Minute)
	now := time.Now()
	for _, tc := range []struct {
		name string
		cert tls.Certificate
		at   time.Time
		want string
	}{
		{"the unit's own", issuing.device(t, "00005E0053A1"), now, CertVerified},
		{"the MAC address with colons", issuing.device(t, "00:00:5e:00:53:a1"), now, CertVerified},
		{"another unit's", issuing.device(t, "00005E0053A2"), now, CertInvalid},
		{"no MAC address in it", issuing.device(t, "Algo 8301"), now, CertInvalid},
		{"expired", issuing.deviceUntil(t, "00005E0053A1", ends), now, CertInvalid},
		{"an authority with the same names", lookalike.device(t, "00005E0053A1"), now, CertInvalid},
		{"another maker's authority", snom.device(t, "00005E0053A1"), now, CertInvalid},
	} {
		if got := CheckDeviceCertificate(stateWith(tc.cert), v, mac, tc.at); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	if got := CheckDeviceCertificate(&tls.ConnectionState{}, v, mac, now); got != CertNone {
		t.Errorf("no certificate: %s", got)
	}
	// The files NeoPBX ships do not take the stand-in
	v.pool = shipped
	if got := CheckDeviceCertificate(stateWith(issuing.device(t, "00005E0053A1")), v, mac, now); got != CertInvalid {
		t.Errorf("the stand-in against Algo's own authority: %s", got)
	}
}

// TestAnAlgoUnitFetchesWithItsFactoryCertificate runs the phones' HTTPS
// listener: outside the window an 8301 gets its file, which holds its SIP
// password, with its own certificate alone; a unit made before 2019, which
// has none, gets it in the window unless the setting requires one.
func TestAnAlgoUnitFetchesWithItsFactoryCertificate(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Now, e.svc.Guard.Now = time.Now, time.Now
	issuing, pool := algoStandIn(t)
	e.svc.Catalog.Vendor("algo").UseClientCA(pool)

	server := newTestCA(t, "Server stand-in CA")
	cert := server.serverCertificate(t, "127.0.0.1")
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, URLPrefix), "/")
		r.SetPathValue("id", parts[0])
		r.SetPathValue("token", parts[1])
		r.SetPathValue("file", parts[2])
		req := RequestOf(r, "192.0.2.10", true)
		req.Proxied = false
		e.svc.ServePhone(w, r, req)
	})
	srv := PhoneServer(handler, &tls.Config{Certificates: []tls.Certificate{cert}}, e.svc)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { srv.Close() })
	e.set.BaseURL = "https://" + ln.Addr().String()

	fetch := func(ph Phone, client *tls.Certificate) (int, string) {
		t.Helper()
		folder, err := e.svc.PhoneURL(e.set, ph)
		if err != nil {
			t.Fatal(err)
		}
		cfg := &tls.Config{RootCAs: server.pool}
		if client != nil {
			cfg.Certificates = []tls.Certificate{*client}
		}
		hc := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true}, Timeout: 10 * time.Second}
		req, _ := http.NewRequest(http.MethodGet, folder+algoFileName(ph.MAC), nil)
		req.Header.Set("User-Agent", "Algo 8301 5.5")
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	refused := func(what string, ph Phone, client *tls.Certificate, reason string) {
		t.Helper()
		code, body := fetch(ph, client)
		if code != http.StatusNotFound || strings.Contains(body, "sip-pass") {
			t.Errorf("%s: HTTP %d\n%s", what, code, body)
		}
		if got := e.lastFetch().Reason; got != reason {
			t.Errorf("%s: the fetch log says %s, want %s", what, got, reason)
		}
	}

	ph := e.phone("00005e0053a1", "algo-8301", "17")
	ph.WindowUntil = time.Time{}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	refused("no certificate after the window", ph, nil, ReasonFirstContact)
	other := issuing.device(t, "00005E0053A2")
	refused("another unit's certificate", ph, &other, ReasonCertInvalid)
	own := issuing.device(t, "00005E0053A1")
	if code, body := fetch(ph, &own); code != http.StatusOK || !strings.Contains(body, "sip-pass-17") || e.lastFetch().Certificate != CertVerified {
		t.Errorf("the unit's own certificate: HTTP %d, %+v", code, e.lastFetch())
	}
	// From then on the unit needs it, in a window too
	cur := e.reload(ph.ID)
	e.svc.OpenWindow(e.set, &cur)
	if err := e.store.UpdatePhone(context.Background(), cur); err != nil {
		t.Fatal(err)
	}
	refused("no certificate after a verified fetch", cur, nil, ReasonCertRequired)

	old := e.phone("00005e0053a3", "algo-8301", "18")
	if code, body := fetch(old, nil); code != http.StatusOK || !strings.Contains(body, "sip-pass-18") {
		t.Errorf("a unit without a certificate in its window: HTTP %d", code)
	}
	e.set.ClientCertificates = CertificatesRequire
	refused("a unit without a certificate under require", e.reload(old.ID), nil, ReasonCertRequired)
}
