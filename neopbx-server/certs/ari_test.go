package certs

import (
	"context"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The example of RFC 9773, section 4.1.
func TestTheDirectoryIsAskedWithTheCertificatesID(t *testing.T) {
	aki, _ := hex.DecodeString("69885b6b87464041e1b37b847ba0ae2cde01c8d4")
	got, err := certID(&x509.Certificate{AuthorityKeyId: aki, SerialNumber: big.NewInt(0x87654321)})
	if err != nil || got != "aYhba4dGQEHhs3uEe6CuLN4ByNQ.AIdlQyE" {
		t.Errorf("%q %v", got, err)
	}
}

// offer makes the directory suggest a window relative to now.
func (f *acmeFixture) offer(from, to time.Duration, retryAfter string) {
	start, end := f.clock.Now().Add(from).UTC(), f.clock.Now().Add(to).UTC()
	f.dir.mu.Lock()
	defer f.dir.mu.Unlock()
	f.dir.info = func(w http.ResponseWriter, _ *http.Request) {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		_, _ = fmt.Fprintf(w, `{"suggestedWindow":{"start":%q,"end":%q}}`, start.Format(time.RFC3339), end.Format(time.RFC3339))
	}
}

// answered waits for n questions and the end of the work they start.
func (f *acmeFixture) answered(t *testing.T, n int32) Status {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		f.m.mu.Lock()
		asking := f.m.asking
		f.m.mu.Unlock()
		if !asking && f.dir.asked.Load() == n {
			f.m.Refresh(context.Background())
			return f.settle(t)
		}
	}
	t.Fatalf("%d questions, want %d", f.dir.asked.Load(), n)
	return Status{}
}

// issued puts a 90-day certificate of the fake directory in use that is a
// day old.
func (f *acmeFixture) issued(t *testing.T, age time.Duration) *Bundle {
	t.Helper()
	leaf, inter, _, key := f.ca.leaf(t, []string{host}, leafOpts{notBefore: f.clock.Now().Add(-age), notAfter: f.clock.Now().Add(90*24*time.Hour - age)})
	b, err := Parse(cat(leaf, inter), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.m.store.Save(SourceACME, b); err != nil {
		t.Fatal(err)
	}
	f.m.acme.Directory = f.dir.srv.URL + "/dir"
	return b
}

func TestTheDirectoryChoosesWhenToRenew(t *testing.T) {
	f := newACMEFixture(t)
	b := f.issued(t, 10*24*time.Hour)
	f.offer(20*24*time.Hour, 22*24*time.Hour, "3600")
	f.start(t, f.m)
	st := f.answered(t, 1)
	from, to := f.clock.Now().Add(20*24*time.Hour-time.Second), f.clock.Now().Add(22*24*time.Hour)
	at := st.ACME.RenewAt
	if !st.ACME.RenewByDirectory || at.Before(from) || at.After(to) || f.dir.orders.Load() != 0 {
		t.Fatalf("renewal at %s by the directory %v, want between %s and %s", at, st.ACME.RenewByDirectory, from, to)
	}
	// Not before Retry-After, and the same window keeps the time, over a
	// restart too
	f.clock.Advance(30 * time.Minute)
	f.m.Refresh(context.Background())
	f.answered(t, 1)
	f.clock.Advance(31 * time.Minute)
	f.m.Refresh(context.Background())
	if st = f.answered(t, 2); !st.ACME.RenewAt.Equal(at) {
		t.Errorf("the same window moved the renewal from %s to %s", at, st.ACME.RenewAt)
	}
	g, err := NewManager(Options{DataDir: f.data, Load: f.set.load, Clock: f.clock})
	if err != nil {
		t.Fatal(err)
	}
	if got, by := g.renewalOf(b); !by || !got.Equal(at) {
		t.Errorf("after a restart %s, want %s", got, at)
	}
	// A mass revocation: the window is open now
	f.offer(-time.Hour, time.Minute, "")
	f.clock.Advance(time.Hour + time.Second)
	f.m.Refresh(context.Background())
	f.answered(t, 3)
	if f.dir.orders.Load() != 1 {
		t.Errorf("%d orders with an open window, want 1", f.dir.orders.Load())
	}
}

// Whatever the directory says, a new certificate is not replaced again at
// once, and one near its end is.
func TestNonsenseFromTheDirectoryLeavesTheOldRule(t *testing.T) {
	day := 24 * time.Hour
	for name, c := range map[string]struct {
		age    time.Duration
		offer  func(f *acmeFixture)
		orders int32
		check  func(f *acmeFixture, b *Bundle, st Status) string
	}{
		"no renewal information": {age: day, check: func(_ *acmeFixture, b *Bundle, st Status) string {
			if st.ACME.RenewByDirectory || !st.ACME.RenewAt.Equal(RenewAt(b.Info)) {
				return "the old rule does not hold"
			}
			return ""
		}},
		"a new certificate with an open window": {age: time.Hour, offer: func(f *acmeFixture) { f.offer(-2*day, -day, "") },
			check: func(f *acmeFixture, b *Bundle, st Status) string {
				if want := b.Info.NotBefore.Add(minBetweenRenewals); !st.ACME.RenewAt.Equal(want) {
					return fmt.Sprintf("renews at %s, want %s", st.ACME.RenewAt, want)
				}
				return ""
			}},
		"a window after the end":              {age: 65 * day, offer: func(f *acmeFixture) { f.offer(200*day, 201*day, "") }, orders: 1},
		"a window that ends before it starts": {age: 65 * day, offer: func(f *acmeFixture) { f.offer(20*day, 10*day, "") }, orders: 1},
		"an error": {age: 65 * day, offer: func(f *acmeFixture) {
			f.dir.info = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", http.StatusServiceUnavailable) }
		}, orders: 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newACMEFixture(t)
			b := f.issued(t, c.age)
			asked := int32(0)
			if c.offer != nil {
				c.offer(f)
				asked = 1
			}
			f.start(t, f.m)
			st := f.answered(t, asked)
			if got := f.dir.orders.Load(); got != c.orders {
				t.Errorf("%d orders, want %d", got, c.orders)
			}
			if c.check != nil {
				if msg := c.check(f, b, st); msg != "" {
					t.Error(msg)
				}
			}
		})
	}
}

// A window that once was later does not hold the renewal back while the
// directory no longer answers.
func TestASilentDirectoryDoesNotHoldTheRenewalBack(t *testing.T) {
	f := newACMEFixture(t)
	b := f.issued(t, 50*24*time.Hour)
	f.offer(25*24*time.Hour, 26*24*time.Hour, "")
	f.start(t, f.m)
	if st := f.answered(t, 1); !st.ACME.RenewAt.After(RenewAt(b.Info)) {
		t.Fatalf("renewal at %s", st.ACME.RenewAt)
	}
	f.dir.mu.Lock()
	f.dir.info = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", http.StatusInternalServerError) }
	f.dir.mu.Unlock()
	f.clock.Advance(askEvery + time.Second)
	f.m.Refresh(context.Background())
	if st := f.answered(t, 2); st.ACME.RenewByDirectory || !st.ACME.RenewAt.Equal(RenewAt(b.Info)) {
		t.Errorf("renewal at %s by the directory %v, want %s", st.ACME.RenewAt, st.ACME.RenewByDirectory, RenewAt(b.Info))
	}
}

// A redirect of the directory to an address without TLS is not followed.
func TestTheDirectoryCannotSendTheServerToPlainHTTP(t *testing.T) {
	asked := 0
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { asked++; _, _ = w.Write([]byte(`{}`)) }))
	defer plain.Close()
	var secure *httptest.Server
	secure = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plain":
			http.Redirect(w, r, plain.URL, http.StatusFound)
		case "/moved":
			http.Redirect(w, r, secure.URL+"/", http.StatusFound)
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer secure.Close()
	m, err := NewManager(Options{DataDir: t.TempDir(), Load: (&memSettings{}).load, HTTPClient: secure.Client()})
	if err != nil {
		t.Fatal(err)
	}
	var v struct{}
	if _, err := m.getJSON(context.Background(), secure.URL+"/plain", &v); err == nil || asked != 0 {
		t.Errorf("followed to plain http %d times, %v", asked, err)
	}
	if _, err := m.getJSON(context.Background(), secure.URL+"/moved", &v); err != nil {
		t.Errorf("a redirect that stays on https: %v", err)
	}
}
