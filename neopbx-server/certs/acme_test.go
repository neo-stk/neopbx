package certs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// fakeDirectory is an ACME directory that registers accounts and answers
// every new order with a problem: enough to test what the manager does
// when a directory refuses. Pebble covers the orders that work (tag
// "acme", pebble_test.go).
type fakeDirectory struct {
	srv      *httptest.Server
	accounts atomic.Int32
	orders   atomic.Int32
	nonce    atomic.Int64

	mu         sync.Mutex
	status     int
	problem    string
	retryAfter string
	// info answers the renewal information of a certificate id, nil offers
	// none; asked counts the questions.
	info  http.HandlerFunc
	asked atomic.Int32
}

func newFakeDirectory(t *testing.T) *fakeDirectory {
	d := &fakeDirectory{status: http.StatusForbidden, problem: "urn:ietf:params:acme:error:unauthorized"}
	mux := http.NewServeMux()
	base := func() string { return d.srv.URL }
	mux.HandleFunc("/dir", func(w http.ResponseWriter, r *http.Request) {
		dir := map[string]string{
			"newNonce": base() + "/nonce", "newAccount": base() + "/account", "newOrder": base() + "/order",
			"revokeCert": base() + "/revoke", "keyChange": base() + "/key",
		}
		d.mu.Lock()
		if d.info != nil {
			dir["renewalInfo"] = base() + "/renewal"
		}
		d.mu.Unlock()
		_ = json.NewEncoder(w).Encode(dir)
	})
	mux.HandleFunc("/renewal/", func(w http.ResponseWriter, r *http.Request) {
		d.asked.Add(1)
		d.mu.Lock()
		info := d.info
		d.mu.Unlock()
		info(w, r)
	})
	mux.HandleFunc("/nonce", func(w http.ResponseWriter, r *http.Request) {
		d.giveNonce(w)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/account", func(w http.ResponseWriter, r *http.Request) {
		d.accounts.Add(1)
		d.giveNonce(w)
		w.Header().Set("Location", base()+"/account/1")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"valid"}`))
	})
	mux.HandleFunc("/order", func(w http.ResponseWriter, r *http.Request) {
		d.orders.Add(1)
		d.giveNonce(w)
		d.mu.Lock()
		status, problem, retry := d.status, d.problem, d.retryAfter
		d.mu.Unlock()
		if retry != "" {
			w.Header().Set("Retry-After", retry)
		}
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"type":%q,"detail":"refused by the test"}`, problem)
	})
	d.srv = httptest.NewTLSServer(mux)
	t.Cleanup(d.srv.Close)
	return d
}

func (d *fakeDirectory) giveNonce(w http.ResponseWriter) {
	w.Header().Set("Replay-Nonce", fmt.Sprintf("nonce%d", d.nonce.Add(1)))
}

func (d *fakeDirectory) answer(status int, problem, retryAfter string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.status, d.problem, d.retryAfter = status, problem, retryAfter
}

type acmeFixture struct {
	*fixture
	dir *fakeDirectory
}

func newACMEFixture(t *testing.T) *acmeFixture {
	t.Helper()
	dir := newFakeDirectory(t)
	f := &fixture{
		set: &memSettings{s: defaultSettings()}, clock: clock.NewManual(time.Now()), ca: newTestCA(t),
		data: t.TempDir(), notes: &recordingNotifier{}, audit: &auditLog{},
	}
	f.set.set(func(s *Settings) {
		s.Source, s.PublicHost, s.ACMEDirectory, s.ACMEEmail = SourceACME, host, dir.srv.URL+"/dir", "admin@example.com"
	})
	m, err := NewManager(Options{DataDir: f.data, Load: f.set.load, Clock: f.clock, Audit: f.audit.write,
		HTTPClient: dir.srv.Client(), HTTPChallenges: true})
	if err != nil {
		t.Fatal(err)
	}
	f.m = m
	return &acmeFixture{fixture: f, dir: dir}
}

// start runs the manager as the server does, until the test ends.
func (f *acmeFixture) start(t *testing.T, m *Manager) {
	t.Helper()
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Stop)
}

// settle waits until no order runs.
func (f *acmeFixture) settle(t *testing.T) Status {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		st := f.m.Status()
		if !st.ACME.Ordering {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatal("the order does not end")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A refused order counts as a failure and holds the next one back for an
// hour, then two; the self-signed certificate stays in use, and the
// account is registered once.
func TestFailedOrdersBackOff(t *testing.T) {
	f := newACMEFixture(t)
	f.start(t, f.m)
	st := f.settle(t)
	if f.dir.orders.Load() != 1 || st.ACME.LastErrorCode != ErrorRefused || st.ACME.Failures != 1 {
		t.Fatalf("after the first order: %d orders, %+v", f.dir.orders.Load(), st.ACME)
	}
	if st.ActiveSource != SourceSelfSigned || st.Warning != WarningFallback {
		t.Errorf("in use: %s, warning %q", st.ActiveSource, st.Warning)
	}
	if want := f.clock.Now().Add(firstBackoff); !st.ACME.NextAttemptAt.Equal(want) {
		t.Errorf("next attempt %s, want %s", st.ACME.NextAttemptAt, want)
	}
	if !f.audit.has("certificate.acme_failed") {
		t.Errorf("audit %v", f.audit.actions)
	}
	f.clock.Advance(30 * time.Minute)
	f.m.Refresh(context.Background())
	f.settle(t)
	if f.dir.orders.Load() != 1 {
		t.Fatal("ordered again within the backoff")
	}
	f.clock.Advance(31 * time.Minute)
	f.m.Refresh(context.Background())
	st = f.settle(t)
	if f.dir.orders.Load() != 2 || st.ACME.Failures != 2 {
		t.Fatalf("after the backoff: %d orders, %d failures", f.dir.orders.Load(), st.ACME.Failures)
	}
	if want := f.clock.Now().Add(2 * firstBackoff); !st.ACME.NextAttemptAt.Equal(want) {
		t.Errorf("second backoff until %s, want %s", st.ACME.NextAttemptAt, want)
	}
	if f.dir.accounts.Load() != 1 {
		t.Errorf("%d accounts registered", f.dir.accounts.Load())
	}
	// A restart keeps the backoff.
	g, err := NewManager(Options{DataDir: f.data, Load: f.set.load, Clock: f.clock, HTTPClient: f.dir.srv.Client(), HTTPChallenges: true})
	if err != nil {
		t.Fatal(err)
	}
	f.start(t, g)
	if g.Status().ACME.Ordering || f.dir.orders.Load() != 2 {
		t.Error("a restart ordered within the backoff")
	}
}

// A rate limit stops the order at once (no retries against the limit),
// holds every order back for as long as the directory says, by hand too,
// and is counted in the metrics' result.
func TestRateLimitIsRespected(t *testing.T) {
	f := newACMEFixture(t)
	f.dir.answer(http.StatusTooManyRequests, "urn:ietf:params:acme:error:rateLimited", "7200")
	f.start(t, f.m)
	st := f.settle(t)
	if f.dir.orders.Load() != 1 {
		t.Fatalf("%d requests for one order: the client retried against the limit", f.dir.orders.Load())
	}
	if !st.ACME.RateLimited || st.ACME.LastErrorCode != ErrorRateLimited {
		t.Fatalf("status %+v", st.ACME)
	}
	if want := f.clock.Now().Add(2 * time.Hour); !st.ACME.NextAttemptAt.Equal(want) {
		t.Errorf("next attempt %s, want %s", st.ACME.NextAttemptAt, want)
	}
	var oe *OrderError
	if err := f.m.Order(true); !errors.As(err, &oe) || oe.Code != ErrorRateLimited || !oe.RetryAt.Equal(st.ACME.NextAttemptAt) {
		t.Errorf("an order by hand during the limit: %v", err)
	}
	// The answer changes before the clock moves: the move wakes the
	// manager's own check, which may order at once
	f.dir.answer(http.StatusTooManyRequests, "urn:ietf:params:acme:error:rateLimited", "")
	f.clock.Advance(2*time.Hour + time.Second)
	f.m.Refresh(context.Background())
	st = f.settle(t)
	if f.dir.orders.Load() != 2 {
		t.Fatalf("no order after the limit: %d", f.dir.orders.Load())
	}
	if want := f.clock.Now().Add(minRateLimitWait); !st.ACME.NextAttemptAt.Equal(want) {
		t.Errorf("a limit without Retry-After holds until %s, want %s", st.ACME.NextAttemptAt, want)
	}
}

// Load alone orders nothing: the server loads the certificate before its
// listeners for the challenges are open and starts the manager after
// them. Stop ends an order that runs and leaves nothing behind.
func TestOrdersWaitForStart(t *testing.T) {
	f := newACMEFixture(t)
	if err := f.m.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.m.Refresh(context.Background())
	if st := f.m.Status(); st.ACME.Ordering || f.dir.orders.Load() != 0 || !st.ACME.LastAttemptAt.IsZero() {
		t.Fatalf("an order before Start: %d orders, %+v", f.dir.orders.Load(), st.ACME)
	}
	if err := f.m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.m.Stop()
	if f.m.Status().ACME.Ordering {
		t.Error("an order runs after Stop")
	}
	if f.m.Status().ACME.LastAttemptAt.IsZero() {
		t.Error("Start ordered nothing")
	}
}

// ACME needs a host name and a listener for a challenge.
func TestOrderNeedsAHostAndAChallenge(t *testing.T) {
	f := newACMEFixture(t)
	for _, c := range []struct {
		host string
		http bool
		want string
	}{{"", true, ErrorNoHost}, {"192.0.2.10", true, ErrorIPHost}, {host, false, ErrorNoChallenge}} {
		f.set.set(func(s *Settings) { s.PublicHost = c.host })
		f.m.o.HTTPChallenges = c.http
		f.m.Refresh(context.Background())
		var oe *OrderError
		if err := f.m.Order(true); !errors.As(err, &oe) || oe.Code != c.want {
			t.Errorf("host %q, http %v: %v", c.host, c.http, err)
		}
	}
	if f.dir.orders.Load() != 0 {
		t.Errorf("%d orders went out", f.dir.orders.Load())
	}
}

func TestChallengeChoice(t *testing.T) {
	m := &Manager{}
	both := []string{"http-01", "dns-01", "tls-alpn-01"}
	for _, c := range []struct {
		httpOn, alpnOn bool
		setting        string
		offered        []string
		want           challengeChoice
	}{
		{true, true, ChallengeAuto, both, "http-01"},
		{false, true, ChallengeAuto, both, "tls-alpn-01"},
		{true, true, ChallengeTLSALPN, both, "tls-alpn-01"},
		{true, false, ChallengeTLSALPN, both, ""},
		{true, true, ChallengeAuto, []string{"dns-01"}, ""},
		{true, true, ChallengeHTTP01, []string{"tls-alpn-01"}, ""},
	} {
		m.o.HTTPChallenges, m.o.TLSALPNChallenges = c.httpOn, c.alpnOn
		if got := m.challengeFor(Settings{ACMEChallenge: c.setting}, c.offered); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

// A certificate from one directory is replaced when the setting names
// another, as when an admin moves from Let's Encrypt's staging directory to
// its production one: the staging certificate covers the host and is far
// from its renewal, so without this it would stay until then. A
// certificate from the same directory, or from before the directory was
// recorded, stays.
func TestNewDirectoryReplacesTheCertificate(t *testing.T) {
	for _, c := range []struct {
		name   string
		issued func(f *acmeFixture) string
		orders int32
	}{
		{"other directory", func(*acmeFixture) string { return LetsEncryptStagingURL }, 1},
		{"same directory", func(f *acmeFixture) string { return f.dir.srv.URL + "/dir" }, 0},
		{"not recorded", func(*acmeFixture) string { return "" }, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newACMEFixture(t)
			leaf, inter, _, key := f.ca.leaf(t, []string{host}, leafOpts{})
			b, err := Parse(cat(leaf, inter), key)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.m.store.Save(SourceACME, b); err != nil {
				t.Fatal(err)
			}
			f.m.acme.Directory = c.issued(f)
			f.start(t, f.m)
			f.settle(t)
			if got := f.dir.orders.Load(); got != c.orders {
				t.Errorf("%d orders, want %d", got, c.orders)
			}
			if st := f.m.Status(); st.ActiveSource != SourceACME {
				t.Errorf("in use: %s; the old certificate must serve until the new one is there", st.ActiveSource)
			}
		})
	}
}

// A good order records its directory, and the record survives a restart.
func TestOrderRecordsItsDirectory(t *testing.T) {
	f := newACMEFixture(t)
	leaf, inter, _, key := f.ca.leaf(t, []string{host}, leafOpts{})
	b, err := Parse(cat(leaf, inter), key)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := f.set.load(context.Background())
	f.m.mu.Lock()
	f.m.ordering = true
	f.m.mu.Unlock()
	f.m.finishOrder(context.Background(), s, b, nil, false)
	g, err := NewManager(Options{DataDir: f.data, Load: f.set.load, Clock: f.clock})
	if err != nil {
		t.Fatal(err)
	}
	if g.acme.Directory != s.ACMEDirectory {
		t.Errorf("after a restart the directory is %q, want %q", g.acme.Directory, s.ACMEDirectory)
	}
}

// A backoff or rate limit belongs to the directory that caused it: once
// the setting names another directory, the next order starts at once and
// counts its failures from one (#357).
func TestANewDirectoryOrdersDespiteTheOldBackoff(t *testing.T) {
	f := newACMEFixture(t)
	f.dir.answer(http.StatusTooManyRequests, "urn:ietf:params:acme:error:rateLimited", "7200")
	f.start(t, f.m)
	if st := f.settle(t); !st.ACME.RateLimited || f.dir.orders.Load() != 1 {
		t.Fatalf("after the first order: %d orders, %+v", f.dir.orders.Load(), st.ACME)
	}
	// The same server under another address stands for the new directory.
	f.dir.answer(http.StatusForbidden, "urn:ietf:params:acme:error:unauthorized", "")
	f.set.set(func(s *Settings) { s.ACMEDirectory = f.dir.srv.URL + "/dir?fixed" })
	f.m.Refresh(context.Background())
	st := f.settle(t)
	if f.dir.orders.Load() != 2 {
		t.Fatalf("the new directory waits for the old one's rate limit: %d orders, %+v", f.dir.orders.Load(), st.ACME)
	}
	if st.ACME.Failures != 1 || st.ACME.RateLimited {
		t.Errorf("after the new directory's first failure: %+v", st.ACME)
	}
	if want := f.clock.Now().Add(firstBackoff); !st.ACME.NextAttemptAt.Equal(want) {
		t.Errorf("next attempt %s, want %s", st.ACME.NextAttemptAt, want)
	}
}

// A settings read that fails right after a start names no directory, so it
// keeps the stored rate limit (#357).
func TestASettingsReadFailureKeepsTheBackoff(t *testing.T) {
	f := newACMEFixture(t)
	f.dir.answer(http.StatusTooManyRequests, "urn:ietf:params:acme:error:rateLimited", "7200")
	f.start(t, f.m)
	if st := f.settle(t); !st.ACME.RateLimited {
		t.Fatalf("after the first order: %+v", st.ACME)
	}
	failing := func(context.Context) (Settings, error) { return Settings{}, errors.New("the store does not answer") }
	g, err := NewManager(Options{DataDir: f.data, Load: failing, Clock: f.clock})
	if err != nil {
		t.Fatal(err)
	}
	g.check(context.Background())
	h, err := NewManager(Options{DataDir: f.data, Load: f.set.load, Clock: f.clock})
	if err != nil {
		t.Fatal(err)
	}
	if !h.acme.RateLimited || !h.acme.NotBefore.After(f.clock.Now()) {
		t.Errorf("the rate limit is gone after a failed settings read: %+v", h.acme)
	}
}

// A directory that was set up again at the same address does not know the
// account any more: the server registers a new one and orders with it.
func TestAnAccountTheDirectoryForgotIsMadeAgain(t *testing.T) {
	f := newACMEFixture(t)
	if err := f.m.store.saveJSON(SourceACME, accountFile, account{Directory: f.dir.srv.URL + "/dir", URL: f.dir.srv.URL + "/account/old", Email: "admin@example.com"}); err != nil {
		t.Fatal(err)
	}
	f.dir.answer(http.StatusBadRequest, "urn:ietf:params:acme:error:accountDoesNotExist", "")
	f.start(t, f.m)
	f.settle(t)
	var acct account
	if err := f.m.store.loadJSON(SourceACME, accountFile, &acct); err != nil || acct.URL != f.dir.srv.URL+"/account/1" {
		t.Errorf("the kept account is %+v, %v", acct, err)
	}
	if n, orders := f.dir.accounts.Load(), f.dir.orders.Load(); n != 1 || orders != 2 {
		t.Errorf("%d accounts and %d orders, want one new account and the order again", n, orders)
	}
}
