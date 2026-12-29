package certs

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// The server's own authority signs the certificates of the self-signed
// source. A desk phone gets the authority with its settings and goes on
// trusting the server when the certificate is renewed, which happens every
// few months. Each file holds the authority's certificate and its key, so
// neither can be there without the other. They stay in the store like every
// other key: no answer, log line or phone file has the key.
const (
	authorityFile     = "authority.pem"
	nextAuthorityFile = "authority-next.pem"
	// brokenSuffix keeps an authority that does not read, for a person to
	// look at
	brokenSuffix = ".unreadable"

	// authorityYears is how long an authority is valid (authorityEnd).
	authorityYears = 10
	// The next authority is there two years before the end and signs from
	// one year before it, so phones hold both for a year.
	nextAuthorityWithin   = 2 * 365 * 24 * time.Hour
	switchAuthorityWithin = (SelfSignedDays + 1) * 24 * time.Hour
)

// oldClocksEnd is before 19 January 2038, where the clock of an old phone ends.
var oldClocksEnd = time.Date(2037, 12, 31, 0, 0, 0, 0, time.UTC)

// authorityEnd is when an authority made now ends: before the clocks of old
// phones do, unless that is so near that the next one would be due already.
func authorityEnd(now time.Time) time.Time {
	end := now.AddDate(authorityYears, 0, 0)
	if end.After(oldClocksEnd) && oldClocksEnd.Sub(now) > nextAuthorityWithin {
		return oldClocksEnd
	}
	return end
}

// authority is an authority of this server with its key.
type authority struct {
	cert *x509.Certificate
	key  crypto.Signer
}

// newAuthority makes an authority that can sign server certificates and
// nothing else: no further authority (path length 0), no other use.
func newAuthority(now time.Time) (*authority, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("make the authority's key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, nil, fmt.Errorf("make the serial number: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		// Two servers' authorities, or an old and a new one, never share a
		// name
		Subject:               pkix.Name{CommonName: "NeoPBX server authority " + serial.Text(16)[:8], Organization: []string{"NeoPBX"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              authorityEnd(now),
		KeyUsage:              x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("sign the authority: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	data := append(pem.EncodeToMemory(&pem.Block{Type: defaultKeyPEMBlockTyp, Bytes: keyDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	a, err := parseAuthority(data)
	return a, data, err
}

func parseAuthority(data []byte) (*authority, error) {
	key, err := parseKey(data)
	if err != nil {
		return nil, err
	}
	for {
		var block *pem.Block
		if block, data = pem.Decode(data); block == nil {
			return nil, errors.New("holds no certificate")
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		if !cert.IsCA || !samePublicKey(cert.PublicKey, key.Public()) {
			return nil, errors.New("its certificate is no authority of its key")
		}
		return &authority{cert: cert, key: key}, nil
	}
}

// readAuthority reads one of the authority's files, nil without one. One
// that does not read is put aside: the server then makes a new authority.
func (s *Store) readAuthority(name string) (*authority, error) {
	path := filepath.Join(s.dir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a, err := parseAuthority(data)
	if err != nil {
		log.Printf("WARN: certificates: the server's own authority in %s does not read (%v); kept as %s, and a new one is made", path, err, name+brokenSuffix)
		return nil, os.Rename(path, path+brokenSuffix)
	}
	return a, nil
}

// addAuthority makes an authority and keeps it as name, unless another
// process did at the same time: then that one counts.
func (s *Store) addAuthority(name string, now time.Time) (*authority, error) {
	a, data, err := newAuthority(now)
	if err != nil {
		return nil, err
	}
	if err := mkdirPrivate(s.dir); err != nil {
		return nil, err
	}
	path := filepath.Join(s.dir, name)
	tmp, err := writeTemp(path, data, 0o600)
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp)
	err = os.Link(tmp, path)
	if err != nil && !errors.Is(err, fs.ErrExist) {
		// The file system takes no hard link, such as a network share
		err = writeNew(path, data)
	}
	if errors.Is(err, fs.ErrExist) {
		return s.readAuthority(name)
	} else if err != nil {
		return nil, fmt.Errorf("write %s: %w", path, err)
	}
	syncDir(s.dir)
	return a, nil
}

// writeNew writes a file that is not there yet, fs.ErrExist when it is.
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// authorities are the server's own authorities, the one that signs first.
// The first call makes it. Near its end the next one joins it, a year before
// it takes over.
func (s *Store) authorities(now time.Time) ([]*authority, error) {
	cur, err := s.readAuthority(authorityFile)
	if err != nil {
		return nil, err
	}
	next, err := s.readAuthority(nextAuthorityFile)
	if err != nil {
		return nil, err
	}
	if next != nil && (cur == nil || cur.cert.NotAfter.Sub(now) < switchAuthorityWithin) {
		if err := os.Rename(filepath.Join(s.dir, nextAuthorityFile), filepath.Join(s.dir, authorityFile)); err != nil {
			return nil, err
		}
		syncDir(s.dir)
		cur, next = next, nil
	}
	if cur != nil && cur.cert.NotAfter.Sub(now) < switchAuthorityWithin {
		// The server was off through the overlap
		if err := os.Remove(filepath.Join(s.dir, authorityFile)); err != nil {
			return nil, err
		}
		cur = nil
	}
	if cur == nil {
		if cur, err = s.addAuthority(authorityFile, now); err != nil {
			return nil, err
		}
	}
	if next == nil && cur.cert.NotAfter.Sub(now) < nextAuthorityWithin {
		if next, err = s.addAuthority(nextAuthorityFile, now); err != nil {
			return nil, err
		}
	}
	if next == nil {
		return []*authority{cur}, nil
	}
	return []*authority{cur, next}, nil
}

// SelfSigned makes a certificate for host, and for names phones still use,
// that the server's own authority signs, with the authority as its chain. It
// does not keep it.
func (s *Store) SelfSigned(host string, now time.Time, also ...string) (*Bundle, error) {
	list, err := s.authorities(now)
	if err != nil {
		return nil, fmt.Errorf("the server's own authority: %w", err)
	}
	return selfSigned(append([]string{host}, also...), now, list[0])
}

// Trust is what checks a certificate: the one in use, and as Next one that
// waits for phones.
type Trust struct {
	// Public: it leads to an authority the system trusts, and phones and
	// browsers do too.
	Public bool
	// StandIn: the self-signed certificate serves for now, because the chosen
	// source has none to use: an ACME order runs or failed, a file is gone.
	// Phones are told nothing about it: it is meant to go again soon.
	StandIn bool
	// Authorities check the certificate: those that check it now first, then
	// those that will check its successors. Empty when the server does not have
	// the authority: an upload without it.
	Authorities []*x509.Certificate
	// Next is what checks the certificate that waits until phones are ready
	// for it, nil while none does (change.go).
	Next *Trust

	// Leaf is the certificate.
	Leaf *x509.Certificate
}

// HandedOver reports whether phones are given the authorities of a
// certificate no public authority signed.
func (t Trust) HandedOver() bool { return !t.Public && !t.StandIn }

// Names reports whether the certificate in use names a host.
func (t Trust) Names(host string) bool {
	return t.Leaf == nil || t.Leaf.VerifyHostname(host) == nil
}

// Known reports whether one of the fingerprints (Fingerprint) is an
// authority that checks the certificate.
func (t Trust) Known(fingerprints []string) bool {
	if len(t.Authorities) == 0 {
		return false
	}
	// A public certificate may lead to several, each of which checks it; the
	// later ones of any other check its successors
	now := t.Authorities[:1]
	if t.Public {
		now = t.Authorities
	}
	return slices.ContainsFunc(now, func(c *x509.Certificate) bool { return slices.Contains(fingerprints, Fingerprint(c)) })
}

// Fingerprint is a certificate's SHA-256, lowercase hex.
func Fingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	return hex.EncodeToString(sum[:])
}

// Trust says what a phone needs to check the certificate in use and the one
// that waits for phones.
func (m *Manager) Trust() Trust {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.active.Load()
	if b == nil {
		return Trust{Public: true}
	}
	t := m.trustOf(b, m.activeSource)
	if w := m.waits; w != nil {
		next := m.trustOf(w.b, w.src)
		t.Next = &next
	}
	t.StandIn = !t.Public && m.use.StandIn && t.Next == nil
	if t.StandIn {
		t.Authorities = nil
	}
	return t
}

// trustOf is what checks a certificate of a source. m.mu is held.
func (m *Manager) trustOf(b *Bundle, src Source) Trust {
	t := Trust{Public: b.Info.Trusted, Leaf: b.TLS.Leaf, Authorities: slices.Clone(b.anchors)}
	if src == SourceSelfSigned && !t.Public {
		for _, c := range m.own {
			if !slices.ContainsFunc(t.Authorities, c.Equal) {
				t.Authorities = append(t.Authorities, c)
			}
		}
	}
	return t
}

// loadOwn reads the server's own authorities, for Trust.
func (m *Manager) loadOwn(now time.Time) {
	list, err := m.store.authorities(now)
	if err != nil {
		log.Printf("ERROR: certificates: the server's own authority: %v", err)
		return
	}
	own := make([]*x509.Certificate, len(list))
	for i, a := range list {
		own[i] = a.cert
	}
	m.mu.Lock()
	m.own = own
	m.mu.Unlock()
}
