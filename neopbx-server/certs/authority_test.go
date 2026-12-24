package certs

import (
	"context"
	"crypto/x509"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// trusts reports whether somebody who has these authorities and no others
// takes the certificate for host.
func trusts(authorities []*x509.Certificate, b *Bundle, host string, at time.Time) error {
	roots, inter := x509.NewCertPool(), x509.NewCertPool()
	for _, c := range authorities {
		roots.AddCert(c)
	}
	for _, der := range b.TLS.Certificate[1:] {
		if c, err := x509.ParseCertificate(der); err == nil {
			inter.AddCert(c)
		}
	}
	_, err := b.TLS.Leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, DNSName: host, CurrentTime: at})
	return err
}

func TestTheOwnAuthoritySignsServerCertificatesAlone(t *testing.T) {
	s, now := NewStore(t.TempDir()), time.Now()
	b, err := s.SelfSigned("pbx.example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.authorities(now)
	if err != nil || len(list) != 1 {
		t.Fatalf("%d authorities, %v", len(list), err)
	}
	ca := list[0].cert
	if !b.Info.SelfSigned || b.Info.ChainLength != 2 {
		t.Errorf("the certificate counts as self-signed: %v, with a chain of %d", b.Info.SelfSigned, b.Info.ChainLength)
	}
	if err := trusts([]*x509.Certificate{ca}, b, "pbx.example.com", now); err != nil {
		t.Errorf("the authority does not check its certificate: %v", err)
	}
	if !ca.IsCA || !ca.MaxPathLenZero || ca.KeyUsage != x509.KeyUsageCertSign || len(ca.ExtKeyUsage) != 1 || ca.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Errorf("the authority may do more than sign server certificates: path length zero %v, usage %v, extended %v", ca.MaxPathLenZero, ca.KeyUsage, ca.ExtKeyUsage)
	}
	if ca.NotAfter.Before(now.AddDate(9, 0, 0)) || ca.NotAfter.After(time.Date(2038, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the authority ends on %s", ca.NotAfter)
	}
	fi, err := os.Stat(filepath.Join(s.Path(), authorityFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the authority's file: %v, %v", fi.Mode(), err)
	}
	// Its key is in that file and nowhere in what the server hands out
	if strings.Contains(string(b.CertPEM), "PRIVATE KEY") {
		t.Error("the chain holds a key")
	}
	again, err := NewStore(filepath.Dir(s.Path())).SelfSigned("sip.example.com", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := trusts([]*x509.Certificate{ca}, again, "sip.example.com", now.Add(time.Hour)); err != nil {
		t.Errorf("the certificate for a new host name needs another authority: %v", err)
	}
}

func TestPhonesHoldTheNextAuthorityBeforeItSigns(t *testing.T) {
	s, start := NewStore(t.TempDir()), time.Now()
	have := func(at time.Time) []*x509.Certificate {
		t.Helper()
		list, err := s.authorities(at)
		if err != nil {
			t.Fatal(err)
		}
		var out []*x509.Certificate
		for _, a := range list {
			out = append(out, a.cert)
		}
		return out
	}
	first := have(start)
	if again := have(start.AddDate(7, 11, 0)); len(again) != 1 || !again[0].Equal(first[0]) {
		t.Fatal("the authority changed before its last two years")
	}
	both := have(start.AddDate(8, 1, 0))
	if len(both) != 2 || !both[0].Equal(first[0]) {
		t.Fatalf("two years before the end there are %d authorities", len(both))
	}
	for _, at := range []time.Time{start.AddDate(8, 2, 0), start.AddDate(9, 1, 0), start.AddDate(9, 11, 0)} {
		b, err := s.SelfSigned("pbx.example.com", at)
		if err != nil {
			t.Fatal(err)
		}
		if err := trusts(both, b, "pbx.example.com", at); err != nil {
			t.Errorf("%s: phones with both authorities refuse the certificate: %v", at.Format(time.DateOnly), err)
		}
		if err := trusts(both, b, "pbx.example.com", b.Info.NotAfter.Add(-time.Hour)); err != nil {
			t.Errorf("%s: the certificate outlives its authority: %v", at.Format(time.DateOnly), err)
		}
	}
}

func TestAnUnreadableAuthorityIsPutAsideAndReplaced(t *testing.T) {
	s, now := NewStore(t.TempDir()), time.Now()
	before, err := s.authorities(now)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Path(), authorityFile)
	if err := os.WriteFile(path, []byte("half a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	after, err := s.authorities(now)
	if err != nil || after[0].cert.Equal(before[0].cert) {
		t.Fatalf("no new authority: %v", err)
	}
	if kept, err := os.ReadFile(path + brokenSuffix); err != nil || string(kept) != "half a file" {
		t.Errorf("the unreadable file is gone: %v", err)
	}
}

// Where the file system takes no hard link, a second writer still finds the
// first one's authority.
func TestAnAuthorityIsWrittenOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), authorityFile)
	if err := writeNew(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := writeNew(path, []byte("second")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second writer: %v", err)
	}
	fi, err := os.Stat(path)
	if data, _ := os.ReadFile(path); err != nil || string(data) != "first" || fi.Mode().Perm() != 0o600 {
		t.Errorf("the file holds %q, mode %v, %v", data, fi.Mode(), err)
	}
}

// What a phone needs, for each kind of certificate.
func TestTrustNamesWhatChecksTheCertificateInUse(t *testing.T) {
	upload := func(t *testing.T, f *fixture, ca *testCA, withRoot bool) {
		t.Helper()
		leaf, inter, root, key := ca.leaf(t, []string{host}, leafOpts{})
		chain := cat(leaf, inter)
		if withRoot {
			chain = cat(chain, root)
		}
		if _, err := f.m.SaveUploaded(context.Background(), chain, key); err != nil {
			t.Fatal(err)
		}
		f.use(SourceUploaded)
	}
	named := func(s *Settings) { s.PublicHost = host }
	check := func(t *testing.T, f *fixture) Trust {
		t.Helper()
		got := f.m.Trust()
		if len(got.Authorities) == 0 {
			return got
		}
		b, _ := f.m.Active()
		if err := trusts(got.Authorities[:1], b, host, f.clock.Now()); err != nil {
			t.Errorf("the first authority does not check the certificate: %v", err)
		}
		return got
	}
	t.Run("public", func(t *testing.T) {
		f := newFixture(t, named)
		upload(t, f, f.ca, true)
		if got := f.m.Trust(); !got.Public || len(got.Authorities) != 0 {
			t.Errorf("public %v with %d authorities", got.Public, len(got.Authorities))
		}
	})
	t.Run("a company authority", func(t *testing.T) {
		f, ca := newFixture(t, named), newTestCA(t)
		upload(t, f, ca, true)
		if got := check(t, f); got.Public || len(got.Authorities) != 1 || !got.Authorities[0].Equal(ca.root) {
			t.Errorf("public %v with %d authorities", got.Public, len(got.Authorities))
		}
	})
	t.Run("a company authority the upload leaves out", func(t *testing.T) {
		f := newFixture(t, named)
		upload(t, f, newTestCA(t), false)
		if got := f.m.Trust(); got.Public || len(got.Authorities) != 0 {
			t.Errorf("public %v with %d authorities", got.Public, len(got.Authorities))
		}
	})
	// The self-signed certificate serves until the chosen source has one:
	// phones that got its authority would refuse the one that comes
	t.Run("the server's own for a moment", func(t *testing.T) {
		f := newFixture(t, named)
		upload(t, f, f.ca, true)
		f.set.set(func(s *Settings) { s.PublicHost = "other.example.com" })
		f.m.Refresh(context.Background())
		if _, src := f.m.Active(); src != SourceSelfSigned {
			t.Fatalf("the certificate in use is the %s one", src)
		}
		if got := f.m.Trust(); got.HandedOver() || len(got.Authorities) != 0 {
			t.Errorf("phones are given %d authorities of a certificate that stands in", len(got.Authorities))
		}
		f.use(SourceSelfSigned)
		if got := f.m.Trust(); !got.HandedOver() || len(got.Authorities) != 1 {
			t.Errorf("once it is the chosen one, phones are given %d authorities", len(got.Authorities))
		}
	})
	t.Run("the server's own", func(t *testing.T) {
		f := newFixture(t, named)
		got := check(t, f)
		if len(got.Authorities) != 1 || !got.Names(host) || got.Names("other.example.com") {
			t.Errorf("%d authorities", len(got.Authorities))
		}
	})
}

// A server from before has a certificate that signed itself. It stays until
// its renewal, and phones get the authority before that certificate's
// successor.
func TestAnOlderSelfSignedCertificateHandsOver(t *testing.T) {
	f := newFixture(t, func(s *Settings) { s.PublicHost = host })
	// Its renewal is due already: the hand-over still comes first
	old, err := SelfSigned(host, time.Now().AddDate(0, -9, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.m.Store().Save(SourceSelfSigned, old); err != nil {
		t.Fatal(err)
	}
	f.m.Refresh(context.Background())
	b, _ := f.m.Active()
	got := f.m.Trust()
	if !isSelfSigned(b.TLS.Leaf) || len(got.Authorities) != 2 || !got.Authorities[0].Equal(b.TLS.Leaf) || !got.Authorities[1].IsCA {
		t.Fatalf("the old certificate was replaced at once, or phones do not get both: %d", len(got.Authorities))
	}
	f.clock.Advance(legacyOverlap - 2*time.Hour)
	f.m.Refresh(context.Background())
	if now, _ := f.m.Active(); now.Info.Fingerprint != b.Info.Fingerprint {
		t.Fatal("the certificate changed before phones had time to get the authority")
	}
	f.clock.Advance(3 * time.Hour)
	f.m.Refresh(context.Background())
	next, _ := f.m.Active()
	if next.Info.Fingerprint == b.Info.Fingerprint {
		t.Fatal("the certificate was not renewed")
	}
	if err := trusts(got.Authorities, next, host, f.clock.Now()); err != nil {
		t.Errorf("a phone that got both refuses the new certificate: %v", err)
	}
	if known := f.m.Trust(); !known.Known([]string{Fingerprint(got.Authorities[1])}) || known.Known([]string{Fingerprint(got.Authorities[0])}) {
		t.Error("the authority phones got is not the one that checks the new certificate")
	}
}
