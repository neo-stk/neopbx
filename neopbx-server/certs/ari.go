package certs

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ACME renewal information (RFC 9773): the directory says for each
// certificate it issued in which window it should be renewed, and moves
// the window forward when it has to revoke certificates. The manager asks
// as often as the directory wants, picks a time inside the window and
// renews then. A directory without it, one that does not answer or one
// that answers nonsense leaves the manager's own rule (RenewAt).
// golang.org/x/crypto/acme does not have it, so this file reads the two
// answers itself; neither needs the account.

const (
	// askTimeout ends one question to the directory.
	askTimeout = time.Minute
	// askEvery is how often the directory is asked when it does not say
	// (Retry-After); what it says is kept within minAsk and maxAsk.
	askEvery = 6 * time.Hour
	minAsk   = time.Minute
	maxAsk   = 24 * time.Hour
	// askBackoff is the pause after a failed question; it doubles up to
	// maxAsk.
	askBackoff = time.Hour
	// minBetweenRenewals keeps a directory that asks for every new
	// certificate's renewal at once from being asked for one after the
	// other: Let's Encrypt takes five a week for one name.
	minBetweenRenewals = 48 * time.Hour
	// maxRenewalAnswer caps an answer.
	maxRenewalAnswer = 1 << 20
)

// renewalInfo is what the directory said about one certificate, kept over
// a restart so the picked time stays.
type renewalInfo struct {
	Fingerprint string    `json:"fingerprint"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	// RenewAt is the time picked in the window, zero without a usable one.
	RenewAt time.Time `json:"renew_at"`
	NextAsk time.Time `json:"next_ask"`
	// Failures counts the questions without an answer since the last good
	// one.
	Failures int `json:"failures"`
}

// errNoRenewalInfo: the directory does not offer renewal information, or
// the certificate does not name its authority's key.
var errNoRenewalInfo = errors.New("no renewal information")

// renewalOf is when the certificate is renewed, and whether the directory
// chose the time. m.mu is held.
func (m *Manager) renewalOf(b *Bundle) (at time.Time, byDirectory bool) {
	rule := RenewAt(b.Info)
	r := m.acme.Renewal
	if r == nil || r.Fingerprint != b.Info.Fingerprint || r.RenewAt.IsZero() {
		return rule, false
	}
	// While the directory does not answer, its last word cannot hold a
	// renewal back
	if r.Failures > 0 && rule.Before(r.RenewAt) {
		return rule, false
	}
	issued := b.Info.NotBefore
	if m.acme.LastSuccessAt.After(issued) {
		issued = m.acme.LastSuccessAt
	}
	first := issued.Add(min(minBetweenRenewals, b.Info.NotAfter.Sub(b.Info.NotBefore)/3))
	if r.RenewAt.Before(first) {
		return first, true
	}
	return r.RenewAt, true
}

// maybeAsk asks the directory in the background when the manager runs and
// the last answer is old enough.
func (m *Manager) maybeAsk(s Settings, now time.Time) {
	m.mu.Lock()
	b, r := m.bundles[SourceACME], m.acme.Renewal
	due := m.started && !m.asking && s.Source == SourceACME && b != nil && now.Before(b.Info.NotAfter) && b.Covers(s.PublicHost) &&
		(m.acme.Directory == "" || m.acme.Directory == s.ACMEDirectory) &&
		(r == nil || r.Fingerprint != b.Info.Fingerprint || !now.Before(r.NextAsk))
	if !due {
		m.mu.Unlock()
		return
	}
	m.asking = true
	base := m.base
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		ctx, cancel := context.WithTimeout(base, askTimeout)
		defer cancel()
		w, after, err := m.askRenewal(ctx, s.ACMEDirectory, b.TLS.Leaf)
		m.mu.Lock()
		m.asking = false
		if base.Err() == nil {
			m.keepRenewal(b, w, after, err)
		}
		m.mu.Unlock()
		// A window that is already open renews now
		m.poke()
	}()
}

// keepRenewal records an answer. m.mu is held.
func (m *Manager) keepRenewal(b *Bundle, w window, after time.Duration, err error) {
	now := m.clock.Now()
	next := renewalInfo{Fingerprint: b.Info.Fingerprint}
	if r := m.acme.Renewal; r != nil && r.Fingerprint == b.Info.Fingerprint {
		next = *r
	}
	switch {
	case errors.Is(err, errNoRenewalInfo):
		next.Start, next.End, next.RenewAt, next.Failures = time.Time{}, time.Time{}, time.Time{}, 0
		next.NextAsk = now.Add(maxAsk)
	case err != nil:
		next.Failures++
		wait := min(askBackoff<<min(next.Failures-1, 10), maxAsk)
		if after > 0 {
			wait = bounded(after)
		}
		next.NextAsk = now.Add(wait)
		log.Printf("WARN: certificates: the ACME directory's renewal information: %v; asking again after %s", err,
			next.NextAsk.UTC().Format("2006-01-02T15:04:05.000Z"))
	default:
		if after <= 0 {
			after = askEvery
		}
		next.Failures, next.NextAsk = 0, now.Add(bounded(after))
		if next.RenewAt.IsZero() || !next.Start.Equal(w.Start) || !next.End.Equal(w.End) {
			next.Start, next.End = w.Start, w.End
			next.RenewAt = w.pick(b.Info)
			if next.RenewAt.IsZero() {
				log.Printf("WARN: certificates: the ACME directory's renewal window %s to %s does not fit the certificate; renewing by its age", w.Start, w.End)
			} else {
				log.Printf("Certificates: the ACME directory wants the certificate renewed between %s and %s (%q); planned for %s",
					w.Start.UTC().Format("2006-01-02T15:04:05.000Z"), w.End.UTC().Format("2006-01-02T15:04:05.000Z"), w.Why,
					next.RenewAt.UTC().Format("2006-01-02T15:04:05.000Z"))
			}
		}
	}
	m.acme.Renewal = &next
	m.saveACMEState()
}

func bounded(d time.Duration) time.Duration { return min(max(d, minAsk), maxAsk) }

// window is the directory's suggestion; Why is a page about it, "" for
// none.
type window struct {
	Start, End time.Time
	Why        string
}

// pick chooses a time in the window by chance, so the renewals of many
// servers spread out. A tenth of the certificate's time always stays for
// failed attempts; a window later than that is not used (zero).
func (w window) pick(i Info) time.Time {
	end := w.End
	if last := i.NotAfter.Add(-i.NotAfter.Sub(i.NotBefore) / 10); end.After(last) {
		end = last
	}
	if !w.Start.Before(end) {
		return time.Time{}
	}
	return w.Start.Add(rand.N(end.Sub(w.Start)))
}

// certID names a certificate for the directory (RFC 9773, section 4.1):
// its authority's key identifier and its serial number.
func certID(leaf *x509.Certificate) (string, error) {
	if len(leaf.AuthorityKeyId) == 0 || leaf.SerialNumber == nil || leaf.SerialNumber.Sign() <= 0 {
		return "", errNoRenewalInfo
	}
	serial := leaf.SerialNumber.Bytes()
	if serial[0]&0x80 != 0 {
		// As DER writes a positive number
		serial = append([]byte{0}, serial...)
	}
	enc := base64.RawURLEncoding
	return enc.EncodeToString(leaf.AuthorityKeyId) + "." + enc.EncodeToString(serial), nil
}

// askRenewal reads the window of a certificate; after is what the
// directory's Retry-After says, 0 for nothing.
func (m *Manager) askRenewal(ctx context.Context, directory string, leaf *x509.Certificate) (w window, after time.Duration, err error) {
	id, err := certID(leaf)
	if err != nil {
		return w, 0, err
	}
	var dir struct {
		RenewalInfo string `json:"renewalInfo"`
	}
	if after, err = m.getJSON(ctx, directory, &dir); err != nil {
		return w, after, err
	}
	if dir.RenewalInfo == "" {
		return w, 0, errNoRenewalInfo
	}
	if !strings.HasPrefix(dir.RenewalInfo, "https://") {
		return w, 0, fmt.Errorf("the address %q is not https", dir.RenewalInfo)
	}
	var in struct {
		SuggestedWindow struct {
			Start time.Time `json:"start"`
			End   time.Time `json:"end"`
		} `json:"suggestedWindow"`
		ExplanationURL string `json:"explanationURL"`
	}
	if after, err = m.getJSON(ctx, strings.TrimRight(dir.RenewalInfo, "/")+"/"+id, &in); err != nil {
		return w, after, err
	}
	w = window{Start: in.SuggestedWindow.Start, End: in.SuggestedWindow.End, Why: in.ExplanationURL}
	if w.Start.IsZero() || !w.Start.Before(w.End) {
		return w, after, errors.New("the window does not end after it starts")
	}
	return w, after, nil
}

// getJSON reads an answer that needs no account.
func (m *Manager) getJSON(ctx context.Context, url string, v any) (after time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	if m.o.UserAgent != "" {
		req.Header.Set("User-Agent", m.o.UserAgent)
	}
	res, err := m.o.HTTPClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	after = m.retryAfter(res.Header.Get("Retry-After"))
	if res.StatusCode != http.StatusOK {
		return after, fmt.Errorf("%s answered %s", req.URL.Host, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxRenewalAnswer))
	if err != nil {
		return after, err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return after, fmt.Errorf("%s answered no JSON: %w", req.URL.Host, err)
	}
	return after, nil
}

// retryAfter reads the header's seconds or date, 0 for none.
func (m *Manager) retryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		return max(time.Duration(min(n, int(maxAsk/time.Second)))*time.Second, 0)
	}
	if at, err := http.ParseTime(v); err == nil {
		return max(at.Sub(m.clock.Now()), 0)
	}
	return 0
}
