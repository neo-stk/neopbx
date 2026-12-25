package provisioning

import (
	"bytes"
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
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path"
	"slices"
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

// makerStandIn is an authority with the shape of Algo's: a root, an
// intermediate and the issuing authority that signs the devices, which ends
// at the given time. authorities are what the server trusts.
func makerStandIn(t *testing.T, maker string, until time.Time) (issuing *testCA, authorities []*x509.Certificate) {
	t.Helper()
	root := newTestCA(t, maker+" Root Certificate Authority")
	middle := root.issuer(t, maker+" Intermediate Certificate Authority", time.Now().Add(24*time.Hour))
	issuing = middle.issuer(t, maker+" Issuing Certificate Authority", until)
	return issuing, []*x509.Certificate{root.cert, middle.cert, issuing.cert}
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
	now := time.Now()
	issuing, authorities := makerStandIn(t, "Algo", now.Add(24*time.Hour))
	c, _ := testDrivers(t)
	v := c.Vendor("algo")
	shipped := v.authorities
	v.UseClientCA(authorities...)
	snom := newTestCA(t, "Snom stand-in CA")
	c.Vendor("snom").UseClientCA(snom.cert)
	lookalike, _ := makerStandIn(t, "Algo", now.Add(24*time.Hour))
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
		{"expired", issuing.deviceBetween(t, "00005E0053A1", now.Add(-time.Hour), now.Add(-time.Minute)), now, CertExpired},
		{"not valid yet", issuing.deviceBetween(t, "00005E0053A1", now.Add(time.Hour), now.Add(2*time.Hour)), now, CertInvalid},
		{"an authority with the same names", lookalike.device(t, "00005E0053A1"), now, CertUnknown},
		{"another maker's authority", snom.device(t, "00005E0053A1"), now, CertUnknown},
		{"an expired one of another authority", lookalike.deviceBetween(t, "00005E0053A1", now.Add(-time.Hour), now.Add(-time.Minute)), now, CertUnknown},
	} {
		if got := CheckDeviceCertificate(stateWith(tc.cert), v, mac, tc.at); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	if got := CheckDeviceCertificate(&tls.ConnectionState{}, v, mac, now); got != CertNone {
		t.Errorf("no certificate: %s", got)
	}
	// The files NeoPBX ships do not take the stand-in
	v.UseClientCA(shipped...)
	if got := CheckDeviceCertificate(stateWith(issuing.device(t, "00005E0053A1")), v, mac, now); got != CertUnknown {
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
	issuing, authorities := makerStandIn(t, "Algo", time.Now().Add(24*time.Hour))
	e.svc.Catalog.Vendor("algo").UseClientCA(authorities...)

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

	// A certificate an admin loaded onto a unit proves nothing and keeps
	// nothing from it
	own = newTestCA(t, "Fernhill IT CA").device(t, "speaker.fernhill.example")
	refused("an admin's certificate after a verified fetch", cur, &own, ReasonCertRequired)
	old := e.phone("00005e0053a3", "algo-8301", "18")
	if code, body := fetch(old, &own); code != http.StatusOK || !strings.Contains(body, "sip-pass-18") || e.lastFetch().Certificate != CertUnknown {
		t.Errorf("a unit with an admin's certificate in its window: HTTP %d, %+v", code, e.lastFetch())
	}
	if code, body := fetch(old, nil); code != http.StatusOK || !strings.Contains(body, "sip-pass-18") {
		t.Errorf("a unit without a certificate in its window: HTTP %d", code)
	}
	e.set.ClientCertificates = CertificatesRequire
	refused("a unit without a certificate under require", e.reload(old.ID), nil, ReasonCertRequired)
}

// certifiedDevice is a device of a maker whose certificates NeoPBX checks.
type certifiedDevice struct{ maker, model, mac, file, ua string }

var certifiedDevices = []certifiedDevice{
	{"snom", "snom-d385", "000413aabb01", "snom-000413AABB01.xml", snomUAStr},
	{"algo", "algo-8301", "00005e0053a1", algoFileName("00005e0053a1"), "Algo 8301 5.5"},
}

// refusals is how many refused requests count against the tests' address.
func (e *testEnv) refusals() int {
	e.svc.Guard.mu.Lock()
	defer e.svc.Guard.mu.Unlock()
	if w := e.svc.Guard.failures["192.0.2.10"]; w != nil {
		return w.count
	}
	return 0
}

// TestWhatEachCertificateGets: a certificate that is not the maker's counts
// as none, under each setting and for a device in each state. The maker's
// for another device and one that is not valid yet are refused. Once the
// device's own certificate or the maker's authority has ended, it counts as none
// too (#3021), but a device that proved itself keeps its settings, and
// its refusals do not count against the address.
func TestWhatEachCertificateGets(t *testing.T) {
	states := []struct {
		name    string
		prepare func(e *testEnv, ph *Phone)
	}{
		{"in its window", func(*testEnv, *Phone) {}},
		{"after its window", func(_ *testEnv, ph *Phone) { ph.WindowUntil = time.Time{} }},
		{"at a known address", func(_ *testEnv, ph *Phone) {
			ph.WindowUntil, ph.KnownAddresses = time.Time{}, []string{"192.0.2.10"}
		}},
		{"proven, in its window", func(_ *testEnv, ph *Phone) { ph.CertifiedMAC = ph.MAC }},
		{"require, in its window", func(e *testEnv, _ *Phone) { e.set.ClientCertificates = CertificatesRequire }},
		{"first contact open, after its window", func(e *testEnv, ph *Phone) {
			e.set.FirstContact, ph.WindowUntil = FirstContactOpen, time.Time{}
		}},
	}
	const (
		ok       = "served"
		invalid  = "certificate_invalid, counted"
		required = "certificate_required, counted"
		contact  = "first_contact, counted"
	)
	all := func(s string) []string { return slices.Repeat([]string{s}, len(states)) }
	asNone := []string{ok, contact, ok, required, required, ok}
	for _, d := range certifiedDevices {
		now := time.Now()
		upper := strings.ToUpper(d.mac)
		live, liveList := makerStandIn(t, d.maker, now.Add(20*time.Hour))
		short, shortList := makerStandIn(t, d.maker, now.Add(10*time.Hour))
		for _, tc := range []struct {
			name        string
			authorities []*x509.Certificate
			cert        *tls.Certificate
			want        []string
			logged      string
		}{
			{"no certificate", liveList, nil, asNone, CertNone},
			{"another authority's", liveList, new(newTestCA(t, "Fernhill IT CA").device(t, upper)), asNone, CertUnknown},
			{"its own", liveList, new(live.device(t, upper)), all(ok), CertVerified},
			{"another device's", liveList, new(live.device(t, "0000000000FF")), all(invalid), CertInvalid},
			{"expired", liveList, new(live.deviceBetween(t, upper, now, now.Add(time.Hour))),
				[]string{ok, "first_contact", ok, ok, "certificate_required", ok}, CertExpired},
			{"another device's, expired", liveList, new(live.deviceBetween(t, "0000000000FF", now, now.Add(time.Hour))), all(invalid), CertInvalid},
			{"not valid yet", liveList, new(live.deviceBetween(t, upper, now.Add(15*time.Hour), now.Add(16*time.Hour))), all(invalid), CertInvalid},
			{"its own, the authority ended", shortList, new(short.device(t, upper)),
				[]string{ok, "first_contact", ok, ok, "certificate_required", ok}, CertAuthorityExpired},
			{"another device's, the authority ended", shortList, new(short.device(t, "0000000000FF")), all(invalid), CertInvalid},
		} {
			for i, st := range states {
				t.Run(d.maker+"/"+tc.name+"/"+st.name, func(t *testing.T) {
					e := newTestEnv(t)
					at := now.Add(12 * time.Hour)
					e.svc.Now, e.svc.Guard.Now = func() time.Time { return at }, func() time.Time { return at }
					e.svc.Catalog.Vendor(d.maker).UseClientCA(tc.authorities...)
					ph := e.phone(d.mac, d.model, "17")
					st.prepare(e, &ph)
					if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
						t.Fatal(err)
					}
					ph = e.reload(ph.ID)
					req := e.own(ph, d.file, d.ua)
					if tc.cert != nil {
						req.TLS = stateWith(*tc.cert)
					}
					r, f := e.get(req), e.lastFetch()
					got := ok
					if r.status != http.StatusOK {
						if got = f.Reason; e.refusals() > 0 {
							got += ", counted"
						}
					}
					if got != tc.want[i] || strings.Contains(r.body, "sip-pass-17") != (got == ok) {
						t.Errorf("%s, want %s", got, tc.want[i])
					}
					if f.Certificate != tc.logged {
						t.Errorf("the fetch log says %q, want %q", f.Certificate, tc.logged)
					}
					if bound := e.reload(ph.ID).CertificateBound(); bound != (ph.CertificateBound() || tc.logged == CertVerified) {
						t.Errorf("needs its certificate from now on: %t", bound)
					}
					// When its authority ends is kept, to name the phone beforehand (#3155)
					if last := e.reload(ph.ID).LastFetch; got == ok && tc.logged == CertVerified && !last.CertificateEnds.Equal(now.Add(20*time.Hour).UTC().Truncate(time.Second)) ||
						got == ok && tc.logged != CertVerified && !last.CertificateEnds.IsZero() {
						t.Errorf("its authority ends %v", last.CertificateEnds)
					}
				})
			}
		}
	}
}

// TestACertificateThatProvesNothingLocksNobodyOut: more requests than lock
// an address, with an admin's certificate in the window or with one whose
// authority ended under "require", leave the address free for other phones.
func TestACertificateThatProvesNothingLocksNobodyOut(t *testing.T) {
	for _, d := range certifiedDevices {
		t.Run(d.maker, func(t *testing.T) {
			e := newTestEnv(t)
			at := time.Now()
			e.svc.Now, e.svc.Guard.Now = func() time.Time { return at }, func() time.Time { return at }
			issuing, authorities := makerStandIn(t, d.maker, at.Add(time.Hour))
			e.svc.Catalog.Vendor(d.maker).UseClientCA(authorities...)
			ph := e.phone(d.mac, d.model, "17")
			ask := func(cert tls.Certificate, want int) {
				t.Helper()
				req := e.own(ph, d.file, d.ua)
				req.TLS = stateWith(cert)
				for range e.svc.Guard.MaxFailures + 1 {
					if r := e.get(req); r.status != want {
						t.Fatalf("%d, want %d: %+v", r.status, want, e.lastFetch())
					}
				}
				if n := e.refusals(); n != 0 {
					t.Errorf("%d refusals count against the address", n)
				}
			}
			ask(newTestCA(t, "Fernhill IT CA").device(t, "speaker.fernhill.example"), http.StatusOK)
			at = at.Add(2 * time.Hour)
			e.set.ClientCertificates = CertificatesRequire
			ask(issuing.device(t, strings.ToUpper(d.mac)), http.StatusNotFound)
			other := e.phone("001565aabb01", "yealink-t54w", "18")
			if r := e.get(e.own(other, "001565aabb01.cfg", yealinkUAStr)); r.status != http.StatusOK {
				t.Errorf("another phone at the address: %d %+v", r.status, e.lastFetch())
			}
		})
	}
}

// TestTheLogsNameACertificateThatProvedNothing: the audit entry and the
// server's log have the subject and the fingerprint, in one line and without
// the certificate itself. A phone that proved itself leaves neither.
func TestTheLogsNameACertificateThatProvedNothing(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	e := newTestEnv(t)
	e.svc.Now, e.svc.Guard.Now = time.Now, time.Now
	issuing, authorities := makerStandIn(t, "Algo", time.Now().Add(time.Hour))
	e.svc.Catalog.Vendor("algo").UseClientCA(authorities...)
	d := certifiedDevices[1]
	ph := e.phone(d.mac, d.model, "17")
	req := e.own(ph, d.file, d.ua)
	cert := newTestCA(t, "Fernhill IT CA").device(t, "speaker\nERROR: "+strings.Repeat("x", 400))
	req.TLS = stateWith(cert)
	if r := e.get(req); r.status != http.StatusOK {
		t.Fatalf("in its window: %d", r.status)
	}
	sum := sha256.Sum256(cert.Certificate[0])
	details := e.audits[len(e.audits)-1].Details
	subject, _ := details["certificate_subject"].(string)
	if details["certificate"] != CertUnknown || details["certificate_sha256"] != hex.EncodeToString(sum[:]) ||
		!strings.HasPrefix(subject, "CN=speaker?ERROR: xxx") || len(subject) > 256 {
		t.Errorf("the audit entry: %+v", details)
	}
	if line := logged.String(); !strings.Contains(line, "not from Algo's authority") || !strings.Contains(line, hex.EncodeToString(sum[:])) || strings.Count(line, "\n") != 1 {
		t.Errorf("the server's log: %q", line)
	}
	logged.Reset()
	req.TLS = stateWith(issuing.device(t, d.mac))
	if r := e.get(req); r.status != http.StatusOK || e.lastFetch().Certificate != CertVerified {
		t.Fatalf("with its own: %d %+v", r.status, e.lastFetch())
	}
	if _, ok := e.audits[len(e.audits)-1].Details["certificate_sha256"]; ok || logged.Len() > 0 {
		t.Errorf("a proven phone's certificate is in the logs: %+v %q", e.audits[len(e.audits)-1].Details, logged.String())
	}
}

// TestWhenAMakersAuthorityEnds: the last of the authorities that sign devices
// counts, so one renewed with its key and the next one with a key of its own do
// from the day they are shipped (#3020). Those above them do not.
func TestWhenAMakersAuthorityEnds(t *testing.T) {
	c, _ := testDrivers(t)
	if got := c.Vendor("algo").ClientCAEnds().Format(time.DateOnly); got != "2028-12-14" {
		t.Errorf("Algo's: %s", got)
	}
	if got := c.Vendor("snom").ClientCAEnds().Format(time.DateOnly); got != "2037-12-31" {
		t.Errorf("Snom's: %s", got)
	}
	if got := c.Vendor("yealink").ClientCAEnds(); !got.IsZero() {
		t.Errorf("a maker without one: %s", got)
	}
	issuing, authorities := makerStandIn(t, "Algo", time.Now().Add(time.Hour))
	renewed := *issuing.cert
	renewed.NotAfter = time.Now().Add(20 * time.Hour)
	v := c.Vendor("algo")
	v.UseClientCA(append(authorities, &renewed)...)
	if got := v.ClientCAEnds(); !got.Equal(renewed.NotAfter) {
		t.Errorf("with the renewed one next to it: %s, want %s", got, renewed.NotAfter)
	}
	next, _ := makerStandIn(t, "Algo", time.Now().Add(30*time.Hour))
	v.UseClientCA(append(authorities, next.cert)...)
	if got := v.ClientCAEnds(); !got.Equal(next.cert.NotAfter) {
		t.Errorf("with the next one next to it: %s, want %s", got, next.cert.NotAfter)
	}
}

// sentWith is stateWith with every certificate the device sends, not its own
// alone.
func sentWith(t *testing.T, c tls.Certificate) *tls.ConnectionState {
	t.Helper()
	var state tls.ConnectionState
	for _, der := range c.Certificate {
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		state.PeerCertificates = append(state.PeerCertificates, cert)
	}
	return &state
}

// signed makes a certificate that names cn under the issuer's name, signed
// with signer's key.
func signed(t *testing.T, issuer *x509.Certificate, signer *ecdsa.PrivateKey, cn string, from, until time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	// CreateCertificate wants the issuer's own key; a forger has none
	named := *issuer
	named.PublicKey = &signer.PublicKey
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn}, NotBefore: from, NotAfter: until}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, &named, &key.PublicKey, signer)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// TestAForgedCertificateGetsNothingOfAProvenDevice: what a stranger can make
// or copy proves nothing, before the maker's authority ends and after: no
// request with it gets a file of a device that proved itself, each counts
// against the address, and the device stays bound to its certificate.
func TestAForgedCertificateGetsNothingOfAProvenDevice(t *testing.T) {
	for _, d := range certifiedDevices {
		now := time.Now()
		upper := strings.ToUpper(d.mac)
		issuing, authorities := makerStandIn(t, d.maker, now.Add(10*time.Hour))
		stranger, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		until := now.Add(20 * time.Hour)
		lookalike, _ := makerStandIn(t, d.maker, until)
		withChain := func(leaf tls.Certificate, rest ...[]byte) tls.Certificate {
			leaf.Certificate = append(slices.Clone(leaf.Certificate), rest...)
			return leaf
		}
		// Another device of the maker, whose owner has its key
		own := issuing.device(t, "0000000000FF")
		ownCert, err := x509.ParseCertificate(own.Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		for name, cert := range map[string]tls.Certificate{
			"in the authority's name":                     withChain(signed(t, issuing.cert, stranger, upper, now, until), issuing.cert.Raw),
			"from an authority of the same names":         withChain(lookalike.device(t, upper), lookalike.cert.Raw, issuing.cert.Raw),
			"signed by another device":                    withChain(signed(t, ownCert, own.PrivateKey.(*ecdsa.PrivateKey), upper, now, until), own.Certificate[0], issuing.cert.Raw),
			"with the device's own copied behind it":      withChain(lookalike.device(t, upper), issuing.device(t, upper).Certificate[0]),
			"signed by the authority, but after it ended": issuing.deviceBetween(t, upper, now.Add(11*time.Hour), until),
		} {
			for when, at := range map[string]time.Time{"before": now.Add(time.Minute), "after": now.Add(12 * time.Hour)} {
				if at.Before(now.Add(10*time.Hour)) && strings.HasPrefix(name, "signed by the authority") {
					continue
				}
				t.Run(d.maker+"/"+name+"/"+when, func(t *testing.T) {
					e := newTestEnv(t)
					e.svc.Now, e.svc.Guard.Now = func() time.Time { return at }, func() time.Time { return at }
					e.svc.Catalog.Vendor(d.maker).UseClientCA(authorities...)
					// Everything else speaks for the request
					e.set.FirstContact = FirstContactOpen
					ph := e.phone(d.mac, d.model, "17")
					ph.CertifiedMAC, ph.KnownAddresses, ph.WindowUntil = ph.MAC, []string{"192.0.2.10"}, at.Add(time.Hour)
					if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
						t.Fatal(err)
					}
					ph = e.reload(ph.ID)
					req := e.own(ph, d.file, d.ua)
					req.TLS = sentWith(t, cert)
					if r := e.get(req); r.status != http.StatusNotFound || strings.Contains(r.body, "sip-pass") {
						t.Errorf("HTTP %d\n%s", r.status, r.body)
					}
					if f := e.lastFetch(); f.Reason != ReasonCertRequired || f.Certificate != CertUnknown || e.refusals() != 1 {
						t.Errorf("%+v, %d counted", f, e.refusals())
					}
					if !e.reload(ph.ID).CertificateBound() {
						t.Error("the device no longer needs its certificate")
					}
				})
			}
		}
	}
}

// TestTheNextAuthorityNextToTheEndedOne: when a maker's next authority
// ships, the ended one stays beside it, or the devices it signed would be
// strangers' and those that proved themselves refused.
func TestTheNextAuthorityNextToTheEndedOne(t *testing.T) {
	const mac = "00005e0053a1"
	now := time.Now()
	c, _ := testDrivers(t)
	v := c.Vendor("algo")
	old, authorities := makerStandIn(t, "Algo", now.Add(time.Hour))
	next, more := makerStandIn(t, "Algo", now.Add(20*time.Hour))
	at := now.Add(2 * time.Hour)
	v.UseClientCA(slices.Concat(authorities, more)...)
	if got := CheckDeviceCertificate(stateWith(old.device(t, mac)), v, mac, at); got != CertAuthorityExpired {
		t.Errorf("a device of the ended authority: %s", got)
	}
	if got := CheckDeviceCertificate(stateWith(next.device(t, mac)), v, mac, at); got != CertVerified {
		t.Errorf("a device of the next: %s", got)
	}
	v.UseClientCA(more...)
	if got := CheckDeviceCertificate(stateWith(old.device(t, mac)), v, mac, at); got != CertUnknown {
		t.Errorf("without the ended authority: %s", got)
	}
}

// TestOnlyTheFirstCertificatesSentCount: the authorities a device sends
// behind its certificate complete the chain, but a long list is not searched.
func TestOnlyTheFirstCertificatesSentCount(t *testing.T) {
	const mac = "00005e0053a1"
	c, _ := testDrivers(t)
	v := c.Vendor("algo")
	issuing, authorities := makerStandIn(t, "Algo", time.Now().Add(time.Hour))
	v.UseClientCA(authorities[:2]...)
	cert := issuing.device(t, mac)
	other := newTestCA(t, "Fernhill IT CA").cert.Raw
	for before, want := range map[int]string{0: CertVerified, maxSentAuthorities - 1: CertVerified, maxSentAuthorities: CertUnknown} {
		sent := cert
		sent.Certificate = slices.Concat(cert.Certificate, slices.Repeat([][]byte{other}, before), [][]byte{issuing.cert.Raw})
		if got := CheckDeviceCertificate(sentWith(t, sent), v, mac, time.Now()); got != want {
			t.Errorf("behind %d others: %s, want %s", before, got, want)
		}
	}
}
