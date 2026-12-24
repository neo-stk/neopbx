package certs

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// A desk phone refuses a certificate whose authority it does not have, or
// that does not name the host it was given, and then it can no longer fetch
// what it lacks. So a certificate phones are not ready for waits (#2986):
// the server goes on with the one in use, hands phones the next one's
// authority with their settings, and changes once every phone took them, an
// admin says so (UseNow), or shortly before the certificate in use ends. That holds for
// every reason a certificate changes: another source, an upload, a file that
// was replaced, an ACME order that succeeded by itself, a new host name.

const (
	// inUse is the folder with a copy of the certificate in use, and
	// inUseFile in it what the server knows about it. The source's own files
	// may hold its successor already.
	inUse     Source = "in_use"
	inUseFile        = "state.json"

	// waitEndsBefore is how long before the end of the certificate in use the
	// one that waits takes its place, but at most a tenth of its time.
	waitEndsBefore = time.Hour

	// maxAlsoNames is how many host names besides the public one a
	// certificate carries for phones that still use them.
	maxAlsoNames = 5
)

// Phones says how the desk phones stand to a certificate (package
// provisioning).
type Phones interface {
	// Lacking counts the phones that would refuse a certificate next checks.
	Lacking(ctx context.Context, next Trust) (int, error)
	// Hosts are the names phones reach the server by over TLS.
	Hosts(ctx context.Context) ([]string, error)
}

// useState is inUseFile.
type useState struct {
	Source      Source `json:"source"`
	Fingerprint string `json:"fingerprint_sha256"`
	// StandIn: it came into use because the chosen source had none
	// (Trust.StandIn).
	StandIn bool `json:"stand_in,omitempty"`
	// Waits is the change that waits for phones, nil for none.
	Waits *waitState `json:"waits,omitempty"`
}

type waitState struct {
	Source Source    `json:"source"`
	Since  time.Time `json:"since"`
	// Authorities are the SHA-256 of what checks it: a renewal of the
	// certificate that waits keeps the time.
	Authorities []string `json:"authorities"`
}

// waiting is a certificate that waits for phones.
type waiting struct {
	b     *Bundle
	src   Source
	since time.Time
}

// ErrNothingWaits is returned by UseNow while no certificate waits.
var ErrNothingWaits = errors.New("certs: no certificate waits for phones")

// SetPhones sets who knows the desk phones and looks at the certificates
// again.
func (m *Manager) SetPhones(p Phones) {
	m.mu.Lock()
	m.phones = p
	m.mu.Unlock()
	m.poke()
}

// UseNow puts the certificate that waits into use although phones are not
// ready for it.
func (m *Manager) UseNow(ctx context.Context) error {
	m.mu.Lock()
	if m.waits == nil {
		m.mu.Unlock()
		return ErrNothingWaits
	}
	m.goAhead = m.waits.b.Info.Fingerprint
	m.mu.Unlock()
	m.check(ctx)
	return nil
}

// restore takes the certificate that was in use before a restart, once.
func (m *Manager) restore(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.restored {
		return
	}
	m.restored = true
	if err := m.store.loadJSON(inUse, inUseFile, &m.use); err != nil {
		log.Printf("WARN: certificates: %s/%s does not read, so what was in use before is not known: %v", inUse, inUseFile, err)
		return
	}
	b, err := m.store.Load(inUse)
	if err != nil || b == nil || b.Info.Fingerprint != m.use.Fingerprint || !validAt(b, now) {
		m.use = useState{}
		return
	}
	b.Info.SelfSigned = b.Info.SelfSigned || m.use.Source == SourceSelfSigned
	m.setTrust(b)
	m.active.Store(b)
	m.activeSource = m.use.Source
}

// keepInUse remembers the certificate in use over a restart. m.mu is held.
func (m *Manager) keepInUse(b *Bundle, src Source, standIn bool) {
	m.use.Source, m.use.StandIn = src, standIn
	if m.use.Fingerprint != b.Info.Fingerprint {
		m.use.Fingerprint = b.Info.Fingerprint
		if err := m.store.Save(inUse, b); err != nil {
			log.Printf("WARN: certificates: keep a copy of the certificate in use: %v", err)
		}
	}
	m.saveUse()
}

func (m *Manager) saveUse() {
	if err := m.store.saveJSON(inUse, inUseFile, m.use); err != nil {
		log.Printf("WARN: certificates: keep which certificate is in use: %v", err)
	}
}

func validAt(b *Bundle, now time.Time) bool {
	return !now.Before(b.TLS.Leaf.NotBefore) && now.Before(b.TLS.Leaf.NotAfter)
}

// waitEnds is when a change that waits behind a certificate comes at the latest.
func waitEnds(old *Bundle) time.Time {
	return old.Info.NotAfter.Add(-min(waitEndsBefore, old.Info.NotAfter.Sub(old.Info.NotBefore)/10))
}

// mayWait reports whether a change can still wait behind a certificate.
func mayWait(old *Bundle, now time.Time) bool {
	return !now.Before(old.TLS.Leaf.NotBefore) && now.Before(waitEnds(old))
}

// setTrust finds out what checks a bundle.
func (m *Manager) setTrust(b *Bundle) {
	b.anchors = publicRoots(b, m.o.Roots)
	b.Info.Trusted = len(b.anchors) > 0
	if b.Info.Trusted {
		return
	}
	chain := b.TLS.Certificate
	if top, err := x509.ParseCertificate(chain[len(chain)-1]); err == nil && isSelfSigned(top) {
		b.anchors = []*x509.Certificate{top}
	}
}

// publicRoots are the authorities the system trusts that check a bundle, the
// one that lasts longest first; none for a bundle no public authority signed.
func publicRoots(b *Bundle, roots *x509.CertPool) []*x509.Certificate {
	inter := x509.NewCertPool()
	for _, der := range b.TLS.Certificate[1:] {
		if c, err := x509.ParseCertificate(der); err == nil {
			inter.AddCert(c)
		}
	}
	chains, err := b.TLS.Leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, CurrentTime: b.TLS.Leaf.NotBefore.Add(time.Minute)})
	if err != nil {
		return nil
	}
	var out []*x509.Certificate
	for _, chain := range chains {
		if root := chain[len(chain)-1]; !slices.ContainsFunc(out, root.Equal) {
			out = append(out, root)
		}
	}
	slices.SortFunc(out, func(a, b *x509.Certificate) int {
		if c := b.NotAfter.Compare(a.NotAfter); c != 0 {
			return c
		}
		return bytes.Compare(a.Raw, b.Raw)
	})
	return out
}

// sameForPhones reports whether every phone that takes the certificate old
// takes next too: the same authorities check it, and it names every host old
// does.
func sameForPhones(old, next *Bundle) bool {
	if old.Info.Trusted && !next.Info.Trusted {
		return false
	}
	if len(old.anchors) == 0 || len(next.anchors) == 0 {
		// An upload that ends before its authority
		top := func(b *Bundle) []byte {
			c, err := x509.ParseCertificate(b.TLS.Certificate[len(b.TLS.Certificate)-1])
			if err != nil {
				return nil
			}
			return c.RawIssuer
		}
		if issuer := top(old); issuer == nil || !bytes.Equal(issuer, top(next)) {
			return false
		}
	}
	for _, c := range old.anchors {
		if len(next.anchors) > 0 && !slices.ContainsFunc(next.anchors, c.Equal) {
			return false
		}
	}
	for _, name := range namesOf(old) {
		if !next.Covers(name) {
			return false
		}
	}
	return true
}

// namesOf are the hosts a certificate names, without those of the machine
// itself.
func namesOf(b *Bundle) []string {
	names := slices.Clone(b.TLS.Leaf.DNSNames)
	for _, ip := range b.TLS.Leaf.IPAddresses {
		names = append(names, ip.String())
	}
	return slices.DeleteFunc(names, func(n string) bool {
		ip := net.ParseIP(n)
		return n == "localhost" || ip != nil && ip.IsLoopback()
	})
}

// phonesKnown is who knows the phones; ok is false while they are not known
// yet (Options.WaitForPhones).
func (m *Manager) phonesKnown() (p Phones, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.phones, m.phones != nil || !m.o.WaitForPhones
}

// lookAtHosts notes the names phones still reach the server by and the
// certificate in use has, besides the public host: the next one carries them
// too, so a changed host name cuts no phone off.
func (m *Manager) lookAtHosts(ctx context.Context, s Settings) {
	p, _ := m.phonesKnown()
	if p == nil {
		return
	}
	hosts, err := p.Hosts(ctx)
	if err != nil {
		log.Printf("WARN: certificates: the names phones use: %v", err)
		return
	}
	b := m.active.Load()
	var also []string
	for _, h := range hosts {
		h, err := CheckHost(h)
		if err != nil || h == "" || h == s.PublicHost || slices.Contains(also, h) || b == nil || !b.Covers(h) || len(also) == maxAlsoNames {
			continue
		}
		also = append(also, h)
	}
	m.mu.Lock()
	m.also = also
	m.mu.Unlock()
}

// mustWait reports whether phones that take the certificate in use would
// refuse next.
func (m *Manager) mustWait(ctx context.Context, old, next *Bundle, src Source) bool {
	if sameForPhones(old, next) {
		return false
	}
	p, ok := m.phonesKnown()
	if p == nil {
		return !ok
	}
	m.mu.Lock()
	t := m.trustOf(next, src)
	m.mu.Unlock()
	n, err := p.Lacking(ctx, t)
	if err != nil {
		log.Printf("WARN: certificates: which phones are ready for the next certificate: %v", err)
		return true
	}
	return n > 0
}

// wait notes a certificate that waits for phones.
func (m *Manager) wait(ctx context.Context, b *Bundle, src Source, now time.Time) {
	authorities := make([]string, len(b.anchors))
	for i, c := range b.anchors {
		authorities[i] = Fingerprint(c)
	}
	m.mu.Lock()
	w := m.use.Waits
	fresh := w == nil || w.Source != src || !slices.Equal(w.Authorities, authorities)
	if fresh {
		w = &waitState{Source: src, Since: now.UTC().Truncate(time.Millisecond), Authorities: authorities}
		m.use.Waits = w
		m.saveUse()
	}
	m.waits = &waiting{b: b, src: src, since: w.Since}
	m.mu.Unlock()
	if fresh {
		log.Printf("Certificates: the %s certificate for %v waits until every desk phone can check it", src, b.Info.Names)
		m.audit(ctx, "certificate.waits_for_phones", map[string]any{"source": string(src), "names": b.Info.Names,
			"fingerprint_sha256": b.Info.Fingerprint, "not_after": httpx.ISOTime(b.Info.NotAfter)})
	}
}

// orderNames are the names an ACME order asks for, the public host first.
func (m *Manager) orderNames(s Settings) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := []string{s.PublicHost}
	for _, h := range m.also {
		if !isIP(h) && h != s.PublicHost {
			names = append(names, h)
		}
	}
	return names
}

// obtainFor orders a certificate for the public host and the names phones
// still use. A name that no longer leads here fails its check at the
// directory; phones that use it do not reach the server either, so the order
// then goes on without them.
func (m *Manager) obtainFor(ctx context.Context, s Settings) (*Bundle, error) {
	names := m.orderNames(s)
	b, err := m.obtain(ctx, s, names)
	if err == nil || len(names) == 1 || ctx.Err() != nil {
		return b, err
	}
	if code := classify(err, m.clock.Now()).Code; code != ErrorChallenge && code != ErrorRefused {
		return nil, err
	}
	log.Printf("Certificates: no certificate for %v (%v), ordering for %s alone", names, fmt.Sprint(err), s.PublicHost)
	return m.obtain(ctx, s, names[:1])
}
