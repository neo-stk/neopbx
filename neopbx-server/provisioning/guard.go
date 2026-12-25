package provisioning

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
)

// Guard limits the requests of one address and locks an address out after
// too many refused requests. Counts live in memory, per process.
type Guard struct {
	// MaxRequests is how many requests an address may send in a minute.
	MaxRequests int
	// MaxFailures refused requests in FailureWindow lock the address out
	// for Lockout.
	MaxFailures   int
	FailureWindow time.Duration
	Lockout       time.Duration
	Now           func() time.Time

	mu       sync.Mutex
	requests map[string]*window
	failures map[string]*window
}

type window struct {
	start  time.Time
	count  int
	locked time.Time
	// told is set once the address was told it is blocked in this window
	told bool
}

// NewGuard returns a guard with the defaults docs/provisioning.md names:
// 600 requests a minute (an office of phones behind one address starts at
// once), and 30 refusals in 15 minutes lock the address out for 30.
func NewGuard() *Guard {
	return &Guard{MaxRequests: 600, MaxFailures: 30, FailureWindow: 15 * time.Minute, Lockout: 30 * time.Minute}
}

func (g *Guard) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// addressKey is an IPv4 address, or the /64 of an IPv6 address: an IPv6
// client usually holds a whole /64.
func addressKey(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil {
		return addr
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// Locked reports whether the address is locked out, and whether this is
// the first request the lockout refuses: only that one goes into the fetch
// log.
func (g *Guard) Locked(addr string) (locked, first bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	w := g.failures[addressKey(addr)]
	if w == nil || !g.now().Before(w.locked) {
		return false, false
	}
	first = !w.told
	w.told = true
	return true, first
}

// Allow counts a request; false when the address sent too many this
// minute, with the time until it may send again. first is set on the
// first request over the limit in the minute: only that one goes into the
// fetch log.
func (g *Guard) Allow(addr string) (ok bool, retry time.Duration, first bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.requests == nil {
		g.requests = map[string]*window{}
	}
	now := g.now()
	g.prune(now)
	k := addressKey(addr)
	w := g.requests[k]
	if w == nil || now.Sub(w.start) >= time.Minute {
		w = &window{start: now}
		g.requests[k] = w
	}
	w.count++
	if w.count > g.MaxRequests {
		return false, w.start.Add(time.Minute).Sub(now), w.count == g.MaxRequests+1
	}
	return true, 0, false
}

// Fail counts a refused request and reports whether it locked the address
// out just now.
func (g *Guard) Fail(addr string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failures == nil {
		g.failures = map[string]*window{}
	}
	now := g.now()
	k := addressKey(addr)
	w := g.failures[k]
	if w == nil || (now.Sub(w.start) >= g.FailureWindow && !now.Before(w.locked)) {
		w = &window{start: now}
		g.failures[k] = w
	}
	w.count++
	if w.count >= g.MaxFailures && !now.Before(w.locked) {
		w.locked = now.Add(g.Lockout)
		return true
	}
	return false
}

// prune drops old entries once the maps grow, so a scan from many
// addresses cannot fill the memory.
func (g *Guard) prune(now time.Time) {
	if len(g.requests)+len(g.failures) < 10000 {
		return
	}
	for k, w := range g.requests {
		if now.Sub(w.start) >= time.Minute {
			delete(g.requests, k)
		}
	}
	for k, w := range g.failures {
		if now.Sub(w.start) >= g.FailureWindow && !now.Before(w.locked) {
			delete(g.failures, k)
		}
	}
}

// The results of a device certificate check.
const (
	// CertVerified: the vendor's certificate for this phone.
	CertVerified = "verified"
	// CertNone: no certificate, or none that can be checked.
	CertNone = "none"
	// CertUnknown: a certificate that is not the vendor's, such as one an
	// admin loaded onto the phone. It proves nothing and counts as none.
	CertUnknown = "unknown"
	// CertAuthorityExpired: the vendor's certificate for this phone, whose
	// authority has ended. It counts as none.
	CertAuthorityExpired = "authority_expired"
	// CertExpired: the vendor's certificate for this phone, which has ended
	// itself. It counts as none.
	CertExpired = "expired"
	// CertInvalid: the vendor's certificate for another phone, or one that
	// is not valid yet.
	CertInvalid = "invalid"
)

// maxSentAuthorities is how many of the certificates a phone sends after
// its own are looked at: the longest chain here has three (Algo's). The
// check searches for a chain at several dates, and what a search costs grows
// with every certificate sent.
const maxSentAuthorities = 3

// CheckDeviceCertificate checks the certificate a phone sent in the TLS
// handshake: it must chain to its vendor's authority and name the phone's
// MAC address. A vendor without a known authority, or a request without
// TLS or without a certificate, gives CertNone.
func CheckDeviceCertificate(state *tls.ConnectionState, v *Vendor, mac string, now time.Time) string {
	if state == nil || len(state.PeerCertificates) == 0 || v == nil || v.pool == nil {
		return CertNone
	}
	leaf, sent := state.PeerCertificates[0], state.PeerCertificates[1:]
	sent = sent[:min(len(sent), maxSentAuthorities)]
	// Go refuses SHA-1 signatures in a chain, so a phone with an older
	// SHA-1 certificate cannot prove itself: it counts as a phone without
	// one (vendors/snom/ca/SOURCE.md), not as a forged certificate
	for _, c := range state.PeerCertificates {
		if c.SignatureAlgorithm == x509.SHA1WithRSA || c.SignatureAlgorithm == x509.ECDSAWithSHA1 {
			return CertNone
		}
	}
	chains := func(at time.Time) [][]*x509.Certificate { return chainsOf(leaf, sent, v, at) }
	if len(chains(now)) > 0 {
		if !certificateNamesMAC(leaf, mac) {
			return CertInvalid
		}
		return CertVerified
	}
	// Not the vendor's, or out of its time? A chain that was ever valid was
	// so when the last of its certificates began
	var past [][]*x509.Certificate
	for _, c := range slices.Concat([]*x509.Certificate{leaf}, v.authorities, sent) {
		past = append(past, chains(c.NotBefore)...)
	}
	if len(past) == 0 {
		return CertUnknown
	}
	if !certificateNamesMAC(leaf, mac) {
		return CertInvalid
	}
	ended := func(c *x509.Certificate) bool { return now.After(c.NotAfter) }
	if !slices.ContainsFunc(past, func(chain []*x509.Certificate) bool { return !slices.ContainsFunc(chain[1:], ended) }) {
		return CertAuthorityExpired
	}
	if ended(leaf) {
		return CertExpired
	}
	return CertInvalid
}

// chainsOf are the ways from a phone's certificate to its vendor's authorities at a
// time, through what the phone sent behind it; nil for none.
func chainsOf(leaf *x509.Certificate, sent []*x509.Certificate, v *Vendor, at time.Time) [][]*x509.Certificate {
	inter := x509.NewCertPool()
	for _, c := range sent {
		inter.AddCert(c)
	}
	found, err := leaf.Verify(x509.VerifyOptions{
		Roots: v.pool, Intermediates: inter, CurrentTime: at,
		// Phones' certificates are made for TLS servers and clients alike;
		// the vendors do not document their key usages
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	})
	if err != nil {
		return nil
	}
	return found
}

// authorityEnds is until when a certificate that is good now can be checked: the
// end of the authorities above it, along the way that lasts longest.
func authorityEnds(state *tls.ConnectionState, v *Vendor, now time.Time) time.Time {
	var last time.Time
	leaf, sent := state.PeerCertificates[0], state.PeerCertificates[1:]
	for _, chain := range chainsOf(leaf, sent[:min(len(sent), maxSentAuthorities)], v, now) {
		var ends time.Time
		for _, c := range chain[1:] {
			if ends.IsZero() || c.NotAfter.Before(ends) {
				ends = c.NotAfter
			}
		}
		if ends.After(last) {
			last = ends
		}
	}
	return last
}

// sentCertificate names the certificate a phone sent, for the logs: its
// subject, cut and without characters that do not print, and its SHA-256
// fingerprint.
func sentCertificate(state *tls.ConnectionState) (subject, fingerprint string) {
	c := state.PeerCertificates[0]
	subject = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, c.Subject.String())
	return cleantext.Cut(subject, 256), certs.Fingerprint(c)
}

// certificateNamesMAC looks for the MAC address in the subject's common
// name and the names of the certificate. Snom puts it in the subject ("TLS
// Support"); the form is not documented, so separators are ignored.
func certificateNamesMAC(c *x509.Certificate, mac string) bool {
	names := append([]string{c.Subject.CommonName}, c.DNSNames...)
	names = append(names, c.Subject.SerialNumber)
	names = append(names, c.Subject.OrganizationalUnit...)
	for _, n := range names {
		flat := strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "", " ", "").Replace(n))
		if strings.Contains(flat, mac) {
			return true
		}
	}
	return false
}

// TLSConfig returns base with what the phone-facing listener needs: the
// server asks for a client certificate and leaves the check to the
// handler, which knows the phone's vendor.
//
// A listener that also serves browsers must not ask: a browser with a
// client certificate of its own would offer it to the person. The
// provisioning listener is therefore its own port (docs/provisioning.md).
func TLSConfig(base *tls.Config) *tls.Config {
	c := base.Clone()
	c.ClientAuth = tls.RequestClientCert
	if c.MinVersion < tls.VersionTLS12 {
		c.MinVersion = tls.VersionTLS12
	}
	return c
}
