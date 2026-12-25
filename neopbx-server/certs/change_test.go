package certs

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"slices"
	"testing"
	"time"
)

// phone is a desk phone for the tests: what it was given, whether it has a
// list of public authorities, and the host it was given.
type phone struct {
	list bool
	has  []string
	host string
}

// phoneBook answers the manager about its phones.
type phoneBook struct {
	phones []*phone
	err    error
}

func (p *phoneBook) Lacking(_ context.Context, next Trust) (n int, err error) {
	for _, ph := range p.phones {
		if !(next.Public && ph.list || next.Known(ph.has)) || !next.Names(ph.host) {
			n++
		}
	}
	return n, p.err
}

func (p *phoneBook) Hosts(context.Context) (out []string, err error) {
	for _, ph := range p.phones {
		out = append(out, ph.host)
	}
	return out, p.err
}

// fetch hands a phone what the server hands out now.
func (ph *phone) fetch(t Trust) {
	for _, x := range []*Trust{&t, t.Next} {
		if x == nil {
			continue
		}
		for _, c := range x.Authorities {
			if f := Fingerprint(c); !slices.Contains(ph.has, f) {
				ph.has = append(ph.has, f)
			}
		}
	}
}

// takes reports whether a phone takes the certificate in use.
func (ph *phone) takes(m *Manager) bool {
	t := m.Trust()
	t.Next = nil
	return (t.Public && ph.list || t.Known(ph.has)) && t.Names(ph.host)
}

func withPhones(t *testing.T, phones ...*phone) (*fixture, *phoneBook) {
	t.Helper()
	f, book := newFixture(t, func(s *Settings) { s.PublicHost = host }), &phoneBook{phones: phones}
	f.m.SetPhones(book)
	for _, ph := range phones {
		ph.host = host
		ph.fetch(f.m.Trust())
	}
	return f, book
}

// put uploads a certificate of an authority for names and chooses it.
func (f *fixture) put(t *testing.T, ca *testCA, names ...string) {
	t.Helper()
	leaf, inter, root, key := ca.leaf(t, names, leafOpts{})
	if _, err := f.m.SaveUploaded(context.Background(), cat(leaf, inter, root), key); err != nil {
		t.Fatal(err)
	}
	f.use(SourceUploaded)
}

func (f *fixture) serves(t *testing.T, want Source, waits bool) {
	t.Helper()
	st := f.m.Status()
	if st.ActiveSource != want || (st.Waits != nil) != waits {
		t.Fatalf("in use is the %s certificate, one waits: %v; want %s and %v", st.ActiveSource, st.Waits != nil, want, waits)
	}
}

// From the server's own certificate to a public one and back: the change
// comes after every phone has what it needs, and no phone is cut off on the
// way (#2986).
func TestACertificateOfAnotherAuthorityWaitsForPhones(t *testing.T) {
	ctx := context.Background()
	list, given := &phone{list: true}, &phone{}
	f, _ := withPhones(t, list, given)
	f.put(t, f.ca, host)
	f.serves(t, SourceSelfSigned, true)
	if st := f.m.Status(); st.Warning != WarningWaits || st.Waits.Source != SourceUploaded || !st.Waits.Since.Equal(f.clock.Now().UTC().Truncate(time.Millisecond)) {
		t.Errorf("the status says %q, %+v", st.Warning, st.Waits)
	}
	if got := f.m.Trust(); got.Next == nil || !got.Next.Public || !got.Next.Authorities[0].Equal(f.ca.root) || got.StandIn {
		t.Fatal("phones are not given what checks the next certificate")
	}
	if !list.takes(f.m) || !given.takes(f.m) {
		t.Fatal("a phone is cut off while the certificate waits")
	}
	since := f.m.Status().Waits.Since
	f.clock.Advance(time.Hour)
	f.m.Refresh(ctx)
	f.serves(t, SourceSelfSigned, true)
	if got := f.m.Status().Waits.Since; !got.Equal(since) {
		t.Errorf("it waits since %s, before %s", got, since)
	}
	given.fetch(f.m.Trust())
	f.m.Refresh(ctx)
	f.serves(t, SourceUploaded, false)
	if !list.takes(f.m) || !given.takes(f.m) {
		t.Fatal("a phone is cut off after the change")
	}
	if !f.audit.has("certificate.waits_for_phones") || !f.audit.has("certificate.activated") {
		t.Error("the audit log lacks the wait or the change")
	}

	// The way back: the phone with a list of its own needs the server's
	// authority now, the other one kept it
	list.has = nil
	f.use(SourceSelfSigned)
	f.serves(t, SourceUploaded, true)
	list.fetch(f.m.Trust())
	f.m.Refresh(ctx)
	f.serves(t, SourceSelfSigned, false)
	if !list.takes(f.m) || !given.takes(f.m) {
		t.Fatal("a phone is cut off on the way back")
	}
}

func TestAnAdminCanGoAheadAndAnEndDoesNotWait(t *testing.T) {
	ctx := context.Background()
	f, _ := withPhones(t, &phone{})
	if err := f.m.UseNow(ctx); !errors.Is(err, ErrNothingWaits) {
		t.Errorf("without one that waits: %v", err)
	}
	f.put(t, f.ca, host)
	f.serves(t, SourceSelfSigned, true)
	if err := f.m.UseNow(ctx); err != nil {
		t.Fatal(err)
	}
	f.serves(t, SourceUploaded, false)

	// Another authority again. Nobody goes ahead, and the certificate in use
	// ends in 90 days
	other := newTestCA(t)
	leaf, inter, root, key := other.leaf(t, []string{host}, leafOpts{notAfter: time.Now().AddDate(1, 0, 0)})
	if _, err := f.m.SaveUploaded(ctx, cat(leaf, inter, root), key); err != nil {
		t.Fatal(err)
	}
	f.serves(t, SourceUploaded, true)
	if got := f.m.Trust(); !got.Public || got.Next == nil || got.Next.Public {
		t.Fatal("the upload that waits is in use")
	}
	f.clock.Advance(91 * 24 * time.Hour)
	f.m.Refresh(ctx)
	f.serves(t, SourceUploaded, false)
	if f.m.Trust().Public {
		t.Error("the certificate that ended is still in use")
	}
}

// The server's own certificate renews itself, and so may files. The change
// still comes with the end of the one that was in use when the wait began,
// and before it, never after.
func TestAWaitEndsBeforeTheCertificateItStartedBehind(t *testing.T) {
	ctx := context.Background()
	long := leafOpts{notAfter: time.Now().AddDate(3, 0, 0)}
	upload := func(f *fixture, ca *testCA) {
		t.Helper()
		leaf, inter, root, key := ca.leaf(t, []string{host}, long)
		if _, err := f.m.SaveUploaded(ctx, cat(leaf, inter, root), key); err != nil {
			t.Fatal(err)
		}
		f.use(SourceUploaded)
	}
	f, _ := withPhones(t, &phone{})
	upload(f, f.ca)
	f.serves(t, SourceSelfSigned, true)
	end := f.m.Status().Active.NotAfter
	for f.clock.Now().Add(2 * waitEndsBefore).Before(end) {
		f.serves(t, SourceSelfSigned, true)
		f.clock.Advance(min(30*24*time.Hour, end.Sub(f.clock.Now())-waitEndsBefore-time.Minute))
		f.m.Refresh(ctx)
	}
	f.serves(t, SourceSelfSigned, true)
	if got := f.m.Status().Waits.Latest; !got.Equal(end.Add(-waitEndsBefore)) {
		t.Errorf("it comes into use on %s at the latest, want an hour before %s", got, end)
	}
	f.clock.Advance(2 * time.Minute)
	f.m.Refresh(ctx)
	f.serves(t, SourceUploaded, false)
	if !f.clock.Now().Before(end) {
		t.Error("the change came after the end")
	}
}

// A renewal by the same authority never waits, whatever phones have, nor
// does any change without phones.
func TestARenewalDoesNotWait(t *testing.T) {
	f, book := withPhones(t, &phone{}, &phone{list: true})
	for _, ph := range book.phones {
		ph.has = nil
	}
	before, _ := f.m.Active()
	if _, err := f.m.NewSelfSigned(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.serves(t, SourceSelfSigned, false)
	if after, _ := f.m.Active(); after.Info.Fingerprint == before.Info.Fingerprint {
		t.Error("the certificate was not renewed")
	}
	book.phones = nil
	f.put(t, f.ca, host)
	f.serves(t, SourceUploaded, false)
}

// The source's files hold the successor already when the server restarts:
// it goes on with the certificate it had, also before it knows its phones.
func TestARestartDoesNotChangeTheCertificateUnderPhones(t *testing.T) {
	ctx := context.Background()
	ph := &phone{}
	f, book := withPhones(t, ph)
	f.put(t, f.ca, host)
	since := f.m.Status().Waits.Since
	again := func() *Manager {
		t.Helper()
		m, err := NewManager(Options{DataDir: f.data, Load: f.set.load, Clock: f.clock, Roots: f.ca.pool, WaitForPhones: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Load(ctx); err != nil {
			t.Fatal(err)
		}
		return m
	}
	f.m = again()
	f.serves(t, SourceSelfSigned, true)
	if got := f.m.Status().Waits.Since; !got.Equal(since) {
		t.Errorf("after the restart it waits since %s, before %s", got, since)
	}
	f.m.SetPhones(book)
	f.m.Refresh(ctx)
	f.serves(t, SourceSelfSigned, true)
	ph.fetch(f.m.Trust())
	f.m.Refresh(ctx)
	f.serves(t, SourceUploaded, false)

	// A certificate of another authority came while the server was off
	leaf, inter, root, key := newTestCA(t).leaf(t, []string{host}, leafOpts{})
	b, err := Parse(cat(leaf, inter, root), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.m.Store().Save(SourceUploaded, b); err != nil {
		t.Fatal(err)
	}
	f.m = again()
	if got := f.m.Trust(); !got.Public || got.Next == nil {
		t.Error("the restart put a certificate into use that phones do not know")
	}

	// Phones that cannot be asked are not ready
	book.err = errors.New("the database is away")
	f.m.SetPhones(book)
	f.m.Refresh(ctx)
	if got := f.m.Trust(); got.Next == nil {
		t.Error("the certificate changed although nobody could say what phones have")
	}
}

// A new host name: the next certificate names the old one too while phones
// use it, and a browser at the new name gets a certificate for it at once.
func TestANewHostNameKeepsPhonesAtTheOldOne(t *testing.T) {
	ctx := context.Background()
	const moved = "sip.example.com"
	ph := &phone{}
	f, _ := withPhones(t, ph)
	rename := func(to string) {
		f.set.set(func(s *Settings) { s.PublicHost = to })
		f.m.Refresh(ctx)
	}
	rename(moved)
	f.serves(t, SourceSelfSigned, false)
	if b, _ := f.m.Active(); !b.Covers(moved) || !b.Covers(host) || !ph.takes(f.m) {
		t.Fatalf("the certificate names %v", b.Info.Names)
	}
	// The phone moved, and the next renewal drops the old name
	ph.host = moved
	f.m.Refresh(ctx)
	if _, err := f.m.NewSelfSigned(ctx); err != nil {
		t.Fatal(err)
	}
	if b, _ := f.m.Active(); b.Covers(host) || !ph.takes(f.m) {
		t.Errorf("after the phone moved the certificate names %v", b.Info.Names)
	}

	// With an upload only the admin can add a name: it stays in use, and the
	// server's own does not take its place under phones
	f.put(t, f.ca, moved)
	ph.fetch(f.m.Trust())
	f.m.Refresh(ctx)
	f.serves(t, SourceUploaded, false)
	// It has nothing but the authority of the certificate in use
	ph.has = []string{Fingerprint(f.ca.root)}
	rename("pbx2.example.com")
	f.serves(t, SourceUploaded, true)
	if !ph.takes(f.m) {
		t.Error("the phone is cut off by a new host name")
	}
	for name, own := range map[string]bool{"pbx2.example.com": true, moved: false, "": false} {
		c, err := f.m.GetCertificate(&tls.ClientHelloInfo{ServerName: name})
		if err != nil {
			t.Fatal(err)
		}
		leaf, _ := x509.ParseCertificate(c.Certificate[0])
		if got := leaf.VerifyHostname("pbx2.example.com") == nil; got != own {
			t.Errorf("asked for %q the certificate names the new host: %v", name, got)
		}
	}
}

// A server from before #110 has a certificate that signed itself. Phones get
// the authority next to it, and its successor comes once they have it.
func TestAnOlderSelfSignedCertificateHandsOver(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, func(s *Settings) { s.PublicHost = host })
	old, err := SelfSigned(host, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.m.KeepSelfSigned(old); err != nil {
		t.Fatal(err)
	}
	f.m.Refresh(ctx)
	ph := &phone{host: host}
	f.m.SetPhones(&phoneBook{phones: []*phone{ph}})
	got := f.m.Trust()
	if len(got.Authorities) != 2 || !got.Authorities[0].Equal(old.TLS.Leaf) || !got.Authorities[1].IsCA {
		t.Fatalf("phones do not get both: %d", len(got.Authorities))
	}
	ph.has = []string{Fingerprint(got.Authorities[0])}
	f.clock.Advance(300 * 24 * time.Hour)
	f.m.Refresh(ctx)
	f.serves(t, SourceSelfSigned, true)
	if !ph.takes(f.m) {
		t.Fatal("the renewal cut the phone off")
	}
	ph.fetch(f.m.Trust())
	f.m.Refresh(ctx)
	f.serves(t, SourceSelfSigned, false)
	if b, _ := f.m.Active(); isSelfSigned(b.TLS.Leaf) || !ph.takes(f.m) {
		t.Error("the certificate was not renewed, or the phone refuses it")
	}
}
