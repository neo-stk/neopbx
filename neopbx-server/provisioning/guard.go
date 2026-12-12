package provisioning

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"strings"
	"sync"
	"time"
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
	CertVerified = "verified"
	CertNone     = "none"
	CertInvalid  = "invalid"
)

// CheckDeviceCertificate checks the certificate a phone sent in the TLS
// handshake: it must chain to its vendor's authority and name the phone's
// MAC address. A vendor without a known authority, or a request without
// TLS or without a certificate, gives CertNone.
func CheckDeviceCertificate(state *tls.ConnectionState, v *Vendor, mac string, now time.Time) string {
	if state == nil || len(state.PeerCertificates) == 0 || v == nil || v.pool == nil {
		return CertNone
	}
	leaf := state.PeerCertificates[0]
	// Go refuses SHA-1 signatures in a chain, so a phone with an older
	// SHA-1 certificate cannot prove itself: it counts as a phone without
	// one (vendors/snom/ca/SOURCE.md), not as a forged certificate
	for _, c := range state.PeerCertificates {
		if c.SignatureAlgorithm == x509.SHA1WithRSA || c.SignatureAlgorithm == x509.ECDSAWithSHA1 {
			return CertNone
		}
	}
	inter := x509.NewCertPool()
	for _, c := range state.PeerCertificates[1:] {
		inter.AddCert(c)
	}
	_, err := leaf.Verify(x509.VerifyOptions{
		Roots: v.pool, Intermediates: inter, CurrentTime: now,
		// Phones' certificates are made for TLS servers and clients alike;
		// the vendors do not document their key usages
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	})
	if err != nil {
		return CertInvalid
	}
	if !certificateNamesMAC(leaf, mac) {
		return CertInvalid
	}
	return CertVerified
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
