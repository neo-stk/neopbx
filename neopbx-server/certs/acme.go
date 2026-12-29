package certs

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"golang.org/x/crypto/acme"
)

// acmeTLSProto is the ALPN protocol of TLS-ALPN-01 (RFC 8737).
const acmeTLSProto = "acme-tls/1"

// HTTPChallengePrefix is the path an HTTP-01 challenge is fetched from.
const HTTPChallengePrefix = "/.well-known/acme-challenge/"

// The codes of a failed ACME order, as the status names them.
const (
	ErrorNoHost      = "no_public_host"
	ErrorIPHost      = "ip_public_host"
	ErrorNoChallenge = "no_challenge"
	ErrorRateLimited = "rate_limited"
	ErrorChallenge   = "challenge_failed"
	ErrorDirectory   = "directory_unreachable"
	ErrorRefused     = "order_refused"
	ErrorStore       = "store_failed"
)

// The timing of orders.
const (
	// orderTimeout ends an order that takes longer.
	orderTimeout = 5 * time.Minute
	// firstBackoff and maxBackoff bound the pause after failed orders: it
	// doubles from the first to the largest. Let's Encrypt allows five
	// failed validations per account, name and hour.
	firstBackoff = time.Hour
	maxBackoff   = 24 * time.Hour
	// minRateLimitWait is the pause after a rate limit that names no
	// Retry-After.
	minRateLimitWait = 3 * time.Hour
)

// OrderError is why an order cannot start or did not work.
type OrderError struct {
	Code   string
	Detail string
	// RetryAt is when the directory takes orders again, after a rate
	// limit.
	RetryAt time.Time
}

func (e *OrderError) Error() string { return e.Code + ": " + e.Detail }

// ErrOrdering is returned while an order runs.
var ErrOrdering = errors.New("certs: an ACME order is running")

// dueAt is when a certificate should be renewed: when a third of its time
// is left, a little earlier by a jitter between 0 and 1/30 of its time
// that comes from its fingerprint. Renewals of many servers with the same
// kind of certificate then spread out, and one certificate keeps its date
// over restarts. Let's Encrypt's 90 days give renewal 30 to 33 days before
// the end.
func dueAt(i Info, jitterParts int) time.Time {
	life := i.NotAfter.Sub(i.NotBefore)
	at := i.NotAfter.Add(-life / 3)
	if jitterParts == 0 {
		return at
	}
	sum, err := hex.DecodeString(i.Fingerprint)
	if err != nil || len(sum) < 8 {
		return at
	}
	frac := float64(binary.BigEndian.Uint64(sum[:8])) / float64(^uint64(0))
	return at.Add(-time.Duration(frac * float64(life) / float64(jitterParts)))
}

// RenewAt is when the manager renews an ACME certificate whose directory
// does not say when (renewalOf).
func RenewAt(i Info) time.Time { return dueAt(i, 30) }

// onlyHTTPS refuses a redirect of the directory to an address without TLS,
// where somebody on the way could read and change the answer.
func onlyHTTPS(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return fmt.Errorf("the ACME directory sent the request on to %s, which is not https", req.URL.Redacted())
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

// canOrder says whether the settings allow an order at all.
func (m *Manager) canOrder(s Settings) error {
	switch {
	case s.PublicHost == "":
		return &OrderError{Code: ErrorNoHost, Detail: "no public host name is set"}
	case isIP(s.PublicHost):
		return &OrderError{Code: ErrorIPHost, Detail: "the public host is an IP address; ACME needs a host name"}
	case !m.challengeFor(s, []string{ChallengeHTTP01, ChallengeTLSALPN}).ok():
		return &OrderError{Code: ErrorNoChallenge, Detail: "neither the HTTP listener on port 80 nor the HTTPS listener on port 443 runs"}
	}
	return nil
}

type challengeChoice string

func (c challengeChoice) ok() bool { return c != "" }

// challengeFor picks the challenge to answer from those the directory
// offers: the one the settings name, or with auto HTTP-01 before
// TLS-ALPN-01, each only when its listener runs.
func (m *Manager) challengeFor(s Settings, offered []string) challengeChoice {
	can := map[string]bool{
		ChallengeHTTP01:  m.o.HTTPChallenges && s.ACMEChallenge != ChallengeTLSALPN,
		ChallengeTLSALPN: m.o.TLSALPNChallenges && s.ACMEChallenge != ChallengeHTTP01,
	}
	for _, c := range []string{ChallengeHTTP01, ChallengeTLSALPN} {
		if can[c] && slices.Contains(offered, c) {
			return challengeChoice(c)
		}
	}
	return ""
}

// dueForOrder: the chosen source is ACME, and there is no ACME
// certificate for the public host, another directory issued it, or it is
// due for renewal.
func (m *Manager) dueForOrder(s Settings, now time.Time) bool {
	if s.Source != SourceACME {
		return false
	}
	b := m.bundles[SourceACME]
	if b == nil || !b.Covers(s.PublicHost) || b.TLS.Leaf.NotAfter.Before(now) {
		return true
	}
	if m.acme.Directory != "" && m.acme.Directory != s.ACMEDirectory {
		return true
	}
	at, _ := m.renewalOf(b)
	return !at.After(now)
}

// maybeOrder starts an order in the background when the manager runs, one
// is due and no backoff holds it.
func (m *Manager) maybeOrder(s Settings, now time.Time) {
	m.mu.Lock()
	due := m.started && m.dueForOrder(s, now) && !m.ordering && !now.Before(m.acme.NotBefore)
	m.mu.Unlock()
	if !due || m.canOrder(s) != nil {
		return
	}
	_ = m.startOrder(s, false)
}

// Order starts an ACME order now, also when none is due (force: a renewal
// by hand). It refuses while one runs and while a rate limit lasts.
func (m *Manager) Order(force bool) error {
	m.mu.Lock()
	s := m.settings
	m.mu.Unlock()
	if err := m.canOrder(s); err != nil {
		return err
	}
	m.mu.Lock()
	m.dropForeignBackoff(s)
	limited := m.acme.RateLimited && m.clock.Now().Before(m.acme.NotBefore)
	retry := m.acme.NotBefore
	m.mu.Unlock()
	if limited {
		return &OrderError{Code: ErrorRateLimited, Detail: "the directory limits orders", RetryAt: retry}
	}
	return m.startOrder(s, force)
}

func (m *Manager) startOrder(s Settings, force bool) error {
	m.mu.Lock()
	if m.ordering {
		m.mu.Unlock()
		return ErrOrdering
	}
	m.ordering = true
	m.acme.LastAttemptAt = m.clock.Now()
	base := m.base
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		ctx, cancel := context.WithTimeout(base, orderTimeout)
		defer cancel()
		b, err := m.obtainFor(ctx, s)
		if base.Err() != nil {
			// The server stops: no failure to count, nothing to keep.
			m.mu.Lock()
			m.ordering = false
			m.mu.Unlock()
			return
		}
		m.finishOrder(ctx, s, b, err, force)
	}()
	return nil
}

// finishOrder records the outcome, keeps a new certificate and checks
// again, which puts it into use.
func (m *Manager) finishOrder(ctx context.Context, s Settings, b *Bundle, err error, force bool) {
	now := m.clock.Now()
	m.mu.Lock()
	renewal := force || m.bundles[SourceACME] != nil
	m.mu.Unlock()
	if err == nil {
		if serr := m.store.Save(SourceACME, b); serr != nil {
			err = &OrderError{Code: ErrorStore, Detail: serr.Error()}
		}
	}
	m.mu.Lock()
	if err != nil {
		oe := classify(err, now)
		m.acme.Failures++
		m.acme.LastErrorCode, m.acme.LastError = oe.Code, oe.Detail
		m.acme.RateLimited = oe.Code == ErrorRateLimited
		wait := min(firstBackoff<<min(m.acme.Failures-1, 10), maxBackoff)
		if oe.Code == ErrorRateLimited {
			wait = minRateLimitWait
			if oe.RetryAt.After(now) {
				wait = oe.RetryAt.Sub(now)
			}
		}
		m.acme.NotBefore = now.Add(wait)
		m.acme.BackoffDirectory = s.ACMEDirectory
	} else {
		m.acme.Failures = 0
		m.acme.LastErrorCode, m.acme.LastError = "", ""
		m.acme.RateLimited = false
		m.acme.LastSuccessAt = now
		m.acme.NotBefore = time.Time{}
		m.acme.BackoffDirectory = ""
		m.acme.Directory = s.ACMEDirectory
		m.stamps[SourceACME] = fileStamp{}
	}
	m.saveACMEState()
	state := m.acme
	m.mu.Unlock()
	if m.o.Metrics != nil {
		result := "success"
		if err != nil {
			result = "failure"
			if state.RateLimited {
				result = "rate_limited"
			}
		}
		m.o.Metrics.Order(result)
	}
	// The order counts as running until its outcome is recorded and in
	// use, so the status never shows a finished order without it.
	defer func() {
		m.mu.Lock()
		m.ordering = false
		m.mu.Unlock()
	}()
	if err != nil {
		log.Printf("WARN: certificates: the ACME order for %s failed (%s): %s; next try after %s", s.PublicHost,
			state.LastErrorCode, state.LastError, state.NotBefore.UTC().Format("2006-01-02T15:04:05.000Z"))
		m.audit(ctx, "certificate.acme_failed", map[string]any{"host": s.PublicHost, "error": state.LastErrorCode,
			"next_attempt_at": httpx.ISOTime(state.NotBefore)})
		return
	}
	log.Printf("Certificates: Let's Encrypt or the ACME directory issued a certificate for %s, valid until %s",
		s.PublicHost, b.Info.NotAfter.UTC().Format("2006-01-02T15:04:05.000Z"))
	m.audit(ctx, "certificate.acme_issued", map[string]any{"host": s.PublicHost, "renewal": renewal,
		"fingerprint_sha256": b.Info.Fingerprint, "not_after": httpx.ISOTime(b.Info.NotAfter)})
	m.check(ctx)
}

// classify turns an error of an order into an OrderError.
func classify(err error, now time.Time) *OrderError {
	var oe *OrderError
	if errors.As(err, &oe) {
		return oe
	}
	var ae *acme.Error
	if errors.As(err, &ae) {
		if strings.HasSuffix(strings.ToLower(ae.ProblemType), ":ratelimited") {
			var at time.Time
			if wait, _ := acme.RateLimit(ae); wait > 0 {
				at = now.Add(wait)
			}
			return &OrderError{Code: ErrorRateLimited, Detail: ae.Error(), RetryAt: at}
		}
		return &OrderError{Code: ErrorRefused, Detail: ae.Error()}
	}
	var authz *acme.AuthorizationError
	if errors.As(err, &authz) {
		return &OrderError{Code: ErrorChallenge, Detail: authz.Error()}
	}
	var order *acme.OrderError
	if errors.As(err, &order) {
		if order.Problem != nil && strings.HasSuffix(strings.ToLower(order.Problem.ProblemType), ":ratelimited") {
			return &OrderError{Code: ErrorRateLimited, Detail: order.Error()}
		}
		return &OrderError{Code: ErrorRefused, Detail: order.Error()}
	}
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded) {
		return &OrderError{Code: ErrorDirectory, Detail: err.Error()}
	}
	return &OrderError{Code: ErrorRefused, Detail: err.Error()}
}

// retryBackoff retries server errors and lost nonces a few times and
// never a rate limit: the order fails at once and the manager waits as
// long as the directory says.
func retryBackoff(n int, _ *http.Request, res *http.Response) time.Duration {
	if res != nil && res.StatusCode == http.StatusTooManyRequests {
		return -1
	}
	if n > 4 {
		return -1
	}
	return time.Duration(1<<(n-1)) * time.Second
}

// accountUnknown: the directory does not know the account, as after it was
// set up again at the same address.
func accountUnknown(err error) bool {
	var ae *acme.Error
	return errors.As(err, &ae) && strings.HasSuffix(strings.ToLower(ae.ProblemType), ":accountdoesnotexist")
}

// client is the ACME client with the account of this directory: the
// stored one, or a new one it registers. unknown is the account the
// directory just said it does not know, "" for none.
func (m *Manager) client(ctx context.Context, s Settings, unknown string) (*acme.Client, error) {
	key, err := m.store.AccountKey()
	if err != nil {
		return nil, &OrderError{Code: ErrorStore, Detail: err.Error()}
	}
	c := &acme.Client{Key: key, DirectoryURL: s.ACMEDirectory, HTTPClient: m.o.HTTPClient,
		UserAgent: m.o.UserAgent, RetryBackoff: retryBackoff}
	var acct account
	if err := m.store.loadJSON(SourceACME, accountFile, &acct); err != nil {
		return nil, &OrderError{Code: ErrorStore, Detail: err.Error()}
	}
	var contact []string
	if s.ACMEEmail != "" {
		contact = []string{"mailto:" + s.ACMEEmail}
	}
	if acct.Directory == s.ACMEDirectory && acct.URL != "" && acct.URL != unknown {
		c.KID = acme.KeyID(acct.URL)
		if acct.Email == s.ACMEEmail {
			return c, nil
		}
		_, err := c.UpdateReg(ctx, &acme.Account{Contact: contact})
		if err == nil {
			acct.Email = s.ACMEEmail
			_ = m.store.saveJSON(SourceACME, accountFile, acct)
			return c, nil
		}
		if !accountUnknown(err) {
			return nil, err
		}
		c.KID = ""
	}
	a, err := c.Register(ctx, &acme.Account{Contact: contact}, acme.AcceptTOS)
	if errors.Is(err, acme.ErrAccountAlreadyExists) {
		a, err = c.GetReg(ctx, "")
	}
	if err != nil {
		return nil, err
	}
	acct = account{Directory: s.ACMEDirectory, URL: a.URI, Email: s.ACMEEmail}
	if err := m.store.saveJSON(SourceACME, accountFile, acct); err != nil {
		return nil, &OrderError{Code: ErrorStore, Detail: err.Error()}
	}
	return c, nil
}

// obtain runs one order for names, the public host first: the account, the
// authorization with HTTP-01 or TLS-ALPN-01, the finalization with a new
// key, and the chain.
func (m *Manager) obtain(ctx context.Context, s Settings, names []string) (*Bundle, error) {
	c, err := m.client(ctx, s, "")
	if err != nil {
		return nil, err
	}
	order, err := c.AuthorizeOrder(ctx, acme.DomainIDs(names...))
	if accountUnknown(err) {
		if c, err = m.client(ctx, s, string(c.KID)); err != nil {
			return nil, err
		}
		order, err = c.AuthorizeOrder(ctx, acme.DomainIDs(names...))
	}
	if err != nil {
		return nil, err
	}
	for _, u := range order.AuthzURLs {
		z, err := c.GetAuthorization(ctx, u)
		if err != nil {
			return nil, err
		}
		if z.Status == acme.StatusValid {
			continue
		}
		if err := m.authorize(ctx, c, s, z); err != nil {
			return nil, err
		}
	}
	if order, err = c.WaitOrder(ctx, order.URI); err != nil {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: names}, key)
	if err != nil {
		return nil, err
	}
	// With the order, not only its finalize URL: a directory that answers the
	// finalization without a Location (Pebble) is then still waited for.
	ders, _, err := c.CreateCertFromOrder(ctx, order, csr, true)
	if err != nil {
		return nil, err
	}
	var certPEM []byte
	for _, der := range ders {
		certPEM = append(certPEM, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	b, err := Parse(certPEM, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	if err != nil {
		return nil, &OrderError{Code: ErrorRefused, Detail: "the directory's certificate: " + err.Error()}
	}
	if err := Check(b, m.clock.Now(), s.PublicHost); err != nil {
		return nil, &OrderError{Code: ErrorRefused, Detail: "the directory's certificate: " + err.Error()}
	}
	return b, nil
}

// authorize answers one authorization's challenge and waits for it.
func (m *Manager) authorize(ctx context.Context, c *acme.Client, s Settings, z *acme.Authorization) error {
	offered := make([]string, 0, len(z.Challenges))
	for _, ch := range z.Challenges {
		offered = append(offered, ch.Type)
	}
	pick := m.challengeFor(s, offered)
	if !pick.ok() {
		return &OrderError{Code: ErrorNoChallenge, Detail: fmt.Sprintf("the directory offers %s; this server answers none of them now", strings.Join(offered, ", "))}
	}
	var chal *acme.Challenge
	for _, ch := range z.Challenges {
		if ch.Type == string(pick) {
			chal = ch
			break
		}
	}
	name := z.Identifier.Value
	switch pick {
	case ChallengeHTTP01:
		resp, err := c.HTTP01ChallengeResponse(chal.Token)
		if err != nil {
			return err
		}
		m.challengeMu.Lock()
		m.httpTokens[chal.Token] = resp
		m.challengeMu.Unlock()
		defer func() {
			m.challengeMu.Lock()
			delete(m.httpTokens, chal.Token)
			m.challengeMu.Unlock()
		}()
	case ChallengeTLSALPN:
		cert, err := c.TLSALPN01ChallengeCert(chal.Token, name)
		if err != nil {
			return err
		}
		m.challengeMu.Lock()
		m.alpnCerts[name] = &cert
		m.challengeMu.Unlock()
		defer func() {
			m.challengeMu.Lock()
			delete(m.alpnCerts, name)
			m.challengeMu.Unlock()
		}()
	}
	if _, err := c.Accept(ctx, chal); err != nil {
		return err
	}
	_, err := c.WaitAuthorization(ctx, z.URI)
	return err
}

// ChallengeHandler answers ACME's HTTP-01 challenges and passes every
// other request to next.
func (m *Manager) ChallengeHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.URL.Path, HTTPChallengePrefix)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		m.challengeMu.RLock()
		resp, found := m.httpTokens[token]
		m.challengeMu.RUnlock()
		if !found || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(resp))
	})
}
