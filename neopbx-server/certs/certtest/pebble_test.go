//go:build asterisk

package certtest

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls/docker"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// The ports the test process answers Pebble's challenges on, inside its
// container on the sandbox's network.
const (
	httpPort  = 5002
	httpsPort = 5001
)

// pebble is a running Pebble on the sandbox's network.
type pebble struct {
	name      string
	directory string
	// client talks to Pebble: it trusts Pebble's own test authority.
	client *http.Client
	// roots are the authorities Pebble issues under, made at its start.
	roots *x509.CertPool
	root  *x509.Certificate
	logs  func() string
}

func startPebble(t *testing.T, s *sandbox.Sandbox) *pebble {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ok, err := s.Docker.ImageExists(ctx, PebbleImage)
	if err != nil || !ok {
		t.Fatalf("no image %s (%v): .github/test-stack/run.sh pulls it, or docker pull it", PebbleImage, err)
	}
	ip, err := s.NewIP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	conf, _ := json.Marshal(map[string]any{"pebble": map[string]any{
		"listenAddress": "0.0.0.0:14000", "managementListenAddress": "0.0.0.0:15000",
		"certificate": "test/certs/localhost/cert.pem", "privateKey": "test/certs/localhost/key.pem",
		"httpPort": httpPort, "tlsPort": httpsPort, "ocspResponderURL": "",
		"externalAccountBindingRequired": false, "retryAfter": map[string]int{"authz": 1, "order": 1},
		"keyAlgorithm": "ecdsa",
		"profiles":     map[string]any{"default": map[string]any{"description": "90 days", "validityPeriod": 7776000}},
	}})
	name := s.Name("pebble")
	id, err := s.Docker.CreateContainer(ctx, docker.ContainerSpec{
		Name: name, Image: PebbleImage, Entrypoint: []string{"/app"}, Cmd: []string{"-config", "/test/config/neopbx.json"},
		// No random pauses and no refused nonces: the tests time what the
		// manager does, not Pebble's chaos.
		Env:     []string{"PEBBLE_VA_NOSLEEP=1", "PEBBLE_WFE_NONCEREJECT=0"},
		Labels:  map[string]string{sandbox.LabelRun: s.Run, "io.neopbx.sandbox.role": "pebble"},
		Network: s.Network, IP: ip,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Docker.RemoveContainer(context.Background(), id) })
	archive, err := docker.Tar([]docker.File{{Path: "neopbx.json", Data: conf}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Docker.Upload(ctx, id, "/test/config", archive); err != nil {
		t.Fatal(err)
	}
	if err := s.Docker.StartContainer(ctx, id); err != nil {
		t.Fatal(err)
	}
	logs := func() string {
		out, _ := s.Docker.Logs(context.Background(), id, 200)
		return out
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("Pebble's log:\n%s", logs())
		}
	})
	minica := download(t, s, id, "/test/certs/pebble.minica.pem")
	trust := x509.NewCertPool()
	trust.AppendCertsFromPEM(minica)
	p := &pebble{name: name, directory: "https://" + net.JoinHostPort(ip, "14000") + "/dir", logs: logs,
		client: &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: trust, ServerName: "pebble", MinVersion: tls.VersionTLS12}}}}
	waitFor(t, "Pebble", 30*time.Second, func() bool {
		res, err := p.client.Get(p.directory)
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == 200
	})
	res, err := p.client.Get("https://" + net.JoinHostPort(ip, "15000") + "/roots/0")
	if err != nil {
		t.Fatal(err)
	}
	root, _ := io.ReadAll(res.Body)
	res.Body.Close()
	p.roots = x509.NewCertPool()
	if !p.roots.AppendCertsFromPEM(root) {
		t.Fatalf("Pebble's root: %q", root)
	}
	block, _ := pem.Decode(root)
	if p.root, err = x509.ParseCertificate(block.Bytes); err != nil {
		t.Fatal(err)
	}
	return p
}

func download(t *testing.T, s *sandbox.Sandbox, id, path string) []byte {
	t.Helper()
	archive, err := s.Docker.Download(context.Background(), id, path)
	if err != nil {
		t.Fatal(err)
	}
	files, err := docker.Untar(archive)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range files {
		return b
	}
	t.Fatalf("%s is empty", path)
	return nil
}

// hostName is the name Pebble validates: the test container's own name,
// which Docker's DNS on the sandbox's network resolves to the test
// process.
func hostName(s *sandbox.Sandbox) string { return sandbox.Prefix + s.Run + "-tests" }

// listeners are the server's HTTP and HTTPS listeners for one manager:
// ACME's challenges, the redirect and a page that says hello.
type listeners struct {
	conns atomic.Int64
	// alpn counts handshakes for ACME's TLS-ALPN-01.
	alpn  atomic.Int64
	close func()
}

func listen(t *testing.T, m *certs.Manager, withHTTP bool) *listeners {
	t.Helper()
	l := &listeners{}
	var servers []*http.Server
	tl, err := net.Listen("tcp", fmt.Sprintf(":%d", httpsPort))
	if err != nil {
		t.Fatal(err)
	}
	cfg := certs.ServerTLSConfig(m)
	get := cfg.GetCertificate
	cfg.GetCertificate = func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if slices.Contains(h.SupportedProtos, "acme-tls/1") {
			l.alpn.Add(1)
		}
		return get(h)
	}
	hs := &http.Server{
		Handler:   http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "hello") }),
		TLSConfig: cfg,
		ConnState: func(_ net.Conn, st http.ConnState) {
			if st == http.StateNew {
				l.conns.Add(1)
			}
		},
	}
	go func() { _ = hs.ServeTLS(tl, "", "") }()
	servers = append(servers, hs)
	if withHTTP {
		pl, err := net.Listen("tcp", fmt.Sprintf(":%d", httpPort))
		if err != nil {
			t.Fatal(err)
		}
		ps := &http.Server{Handler: m.ChallengeHandler(certs.RedirectHandler(httpsPort))}
		go func() { _ = ps.Serve(pl) }()
		servers = append(servers, ps)
	}
	l.close = func() {
		for _, s := range servers {
			_ = s.Close()
		}
	}
	t.Cleanup(l.close)
	return l
}

func newACMEManager(t *testing.T, p *pebble, set *settings, clk *clock.Manual, httpOn bool) *certs.Manager {
	t.Helper()
	m, err := certs.NewManager(certs.Options{
		DataDir: t.TempDir(), Load: set.load, Clock: clk, HTTPClient: p.client, Roots: p.roots,
		HTTPChallenges: httpOn, TLSALPNChallenges: true, CheckInterval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Stop)
	return m
}

func waitActive(t *testing.T, m *certs.Manager, src certs.Source, not string) *certs.Bundle {
	t.Helper()
	var b *certs.Bundle
	waitFor(t, "the "+string(src)+" certificate", 60*time.Second, func() bool {
		var s certs.Source
		b, s = m.Active()
		return s == src && b.Info.Fingerprint != not && !m.Status().ACME.Ordering
	})
	return b
}

// TestACMEAgainstPebble orders, serves and renews certificates from
// Pebble with both challenges, and keeps the self-signed certificate
// with a backoff when the directory cannot reach the server.
func TestACMEAgainstPebble(t *testing.T) {
	s := sandbox.Get(t)
	p := startPebble(t, s)
	host := hostName(s)
	addr := net.JoinHostPort(s.IP, fmt.Sprint(httpsPort))
	trust := &tls.Config{RootCAs: p.roots, ServerName: host, MinVersion: tls.VersionTLS12}
	get := func(c *http.Client) (string, error) {
		res, err := c.Get("https://" + addr + "/")
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		return string(b), err
	}

	t.Run("http-01, an HTTPS round trip and a renewal", func(t *testing.T) {
		clk := clock.NewManual(time.Now())
		set := &settings{s: certs.Settings{Source: certs.SourceACME, PublicHost: host, WarnDays: 21,
			ACMEDirectory: p.directory, ACMEEmail: "admin@example.com", ACMEChallenge: certs.ChallengeHTTP01}}
		m := newACMEManager(t, p, set, clk, true)
		l := listen(t, m, true)
		if err := m.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		first := waitActive(t, m, certs.SourceACME, "")
		st := m.Status()
		if st.Warning != "" || !st.Active.Trusted || st.ACME.Failures != 0 || st.ACME.LastSuccessAt.IsZero() || st.ACME.RenewAt.IsZero() {
			t.Fatalf("status after the order: %+v", st)
		}
		if d := first.Info.NotAfter.Sub(first.Info.NotBefore); d < 89*24*time.Hour {
			t.Errorf("valid for %s", d)
		}
		held := &http.Client{Transport: &http.Transport{TLSClientConfig: trust.Clone()}}
		if body, err := get(held); err != nil || body != "hello" {
			t.Fatalf("HTTPS with Pebble's certificate: %q %v", body, err)
		}
		account := readAccount(t, m)

		// Pebble offers renewal information (RFC 9773): the manager asks for
		// it right after the order and follows it
		waitFor(t, "the directory's renewal window", 30*time.Second, func() bool {
			st = m.Status()
			return st.ACME.RenewByDirectory
		})
		if st.ACME.RenewAt.Before(clk.Now()) || !st.ACME.RenewAt.Before(first.Info.NotAfter) {
			t.Errorf("renewal planned for %s", st.ACME.RenewAt)
		}

		// The renewal is due: the manager orders again by itself, and
		// the new certificate takes the next handshake while the open
		// connection goes on.
		opened := l.conns.Load()
		clk.Set(st.ACME.RenewAt.Add(time.Minute))
		m.Refresh(context.Background())
		second := waitActive(t, m, certs.SourceACME, first.Info.Fingerprint)
		if body, err := get(held); err != nil || body != "hello" || l.conns.Load() != opened {
			t.Errorf("the held connection after the renewal: %q %v, %d new connections", body, err, l.conns.Load()-opened)
		}
		conn, err := tls.Dial("tcp", addr, trust)
		if err != nil {
			t.Fatal(err)
		}
		if got := conn.ConnectionState().PeerCertificates[0].SerialNumber.Text(16); got != second.Info.Serial {
			t.Errorf("a new connection gets serial %s, want %s", got, second.Info.Serial)
		}
		conn.Close()
		if again := readAccount(t, m); again != account {
			t.Errorf("the renewal registered another account: %s, then %s", account, again)
		}
		// The HTTP port sends everything else to HTTPS.
		c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, _ := http.NewRequest("GET", fmt.Sprintf("http://%s/users", net.JoinHostPort(s.IP, fmt.Sprint(httpPort))), nil)
		req.Host = host
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 301 || res.Header.Get("Location") != fmt.Sprintf("https://%s:%d/users", host, httpsPort) {
			t.Errorf("redirect %d %q", res.StatusCode, res.Header.Get("Location"))
		}
		m.Stop()
		l.close()
	})

	t.Run("tls-alpn-01 on the HTTPS port alone", func(t *testing.T) {
		clk := clock.NewManual(time.Now().Add(time.Minute))
		set := &settings{s: certs.Settings{Source: certs.SourceACME, PublicHost: host, WarnDays: 21,
			ACMEDirectory: p.directory, ACMEChallenge: certs.ChallengeAuto}}
		m := newACMEManager(t, p, set, clk, false)
		l := listen(t, m, false)
		if err := m.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		waitActive(t, m, certs.SourceACME, "")
		if body, err := get(&http.Client{Transport: &http.Transport{TLSClientConfig: trust.Clone()}}); err != nil || body != "hello" {
			t.Errorf("HTTPS: %q %v", body, err)
		}
		if l.alpn.Load() == 0 {
			t.Error("no TLS-ALPN-01 handshake reached the HTTPS port")
		}
		m.Stop()
		l.close()
	})

	// The order succeeds by itself. Phones that do not have the directory's
	// authority hold its certificate back, and one that still uses the name
	// from before keeps that name in it (#2986)
	t.Run("phones that are not ready", func(t *testing.T) {
		// Docker's DNS knows the container by its id too
		id, err := os.Hostname()
		if err != nil {
			t.Fatal(err)
		}
		for before, both := range map[string]bool{id: true, p.name: false} {
			desk := &deskPhone{host: before}
			set := &settings{s: certs.Settings{Source: certs.SourceSelfSigned, PublicHost: before, WarnDays: 21,
				ACMEDirectory: p.directory, ACMEChallenge: certs.ChallengeHTTP01}}
			m := newACMEManager(t, p, set, clock.NewManual(time.Now().Add(time.Minute)), true)
			l := listen(t, m, true)
			m.SetPhones(desk)
			if err := m.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			desk.take(m.Trust())
			set.set(func(s *certs.Settings) { s.Source, s.PublicHost = certs.SourceACME, host })
			m.Refresh(context.Background())
			var st certs.Status
			waitFor(t, "the order", 60*time.Second, func() bool {
				st = m.Status()
				return !st.ACME.Ordering && !st.ACME.LastSuccessAt.IsZero()
			})
			if st.Waits == nil || st.Waits.Source != certs.SourceACME || st.ActiveSource != certs.SourceSelfSigned {
				t.Fatalf("%s: the order changed the certificate under the phone: in use %s, waits %+v", before, st.ActiveSource, st.Waits)
			}
			if got := slices.Contains(st.Waits.Certificate.Names, before); got != both || !slices.Contains(st.Waits.Certificate.Names, host) {
				t.Errorf("the certificate names %v; the name from before leads here: %v", st.Waits.Certificate.Names, both)
			}
			if b, _ := m.Active(); !b.Covers(before) || !b.Covers(host) {
				t.Errorf("the certificate in use names %v", b.Info.Names)
			}
			desk.take(*m.Trust().Next)
			if !both {
				desk.move(host)
			}
			m.Refresh(context.Background())
			if st := m.Status(); st.Waits != nil || st.ActiveSource != certs.SourceACME {
				t.Errorf("%s: the phone is ready, and in use is %s", before, st.ActiveSource)
			}
			m.Stop()
			l.close()
		}
	})

	// Let's Encrypt changes its roots over time. A renewal under the same one
	// comes into use at once, one under another waits for a phone that has
	// the first alone (#2986, #2987)
	t.Run("a renewal under another root", func(t *testing.T) {
		second := startPebble(t, s)
		both := *p
		both.roots = p.roots.Clone()
		both.roots.AddCert(second.root)
		desk := &deskPhone{host: host}
		// Ahead of Pebble, which dates its certificates from now: a change does
		// not wait behind one that is not valid yet
		clk := clock.NewManual(time.Now().Add(time.Minute))
		set := &settings{s: certs.Settings{Source: certs.SourceACME, PublicHost: host, WarnDays: 21,
			ACMEDirectory: p.directory, ACMEChallenge: certs.ChallengeHTTP01}}
		m := newACMEManager(t, &both, set, clk, true)
		l := listen(t, m, true)
		if err := m.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		first := waitActive(t, m, certs.SourceACME, "")
		desk.take(m.Trust())
		m.SetPhones(desk)
		if err := m.Order(true); err != nil {
			t.Fatal(err)
		}
		renewed := waitActive(t, m, certs.SourceACME, first.Info.Fingerprint)
		if st := m.Status(); st.Waits != nil {
			t.Fatal("a renewal under the same root waits")
		}
		// A certificate is in use a moment before its order has ended, and a
		// check that comes during an order starts none
		waitFor(t, "the end of the renewal", 30*time.Second, func() bool { return !m.Status().ACME.Ordering })
		set.set(func(s *certs.Settings) { s.ACMEDirectory = second.directory })
		m.Refresh(context.Background())
		waitFor(t, "the order under the other root", 60*time.Second, func() bool { return m.Status().Waits != nil })
		if b, _ := m.Active(); b.Info.Fingerprint != renewed.Info.Fingerprint {
			t.Error("the certificate changed under the phone")
		}
		if got := m.Trust().Next; got == nil || !got.Public || len(got.Authorities) != 1 || !got.Authorities[0].Equal(second.root) {
			t.Fatalf("phones are not given the other root: %+v", got)
		}
		desk.take(*m.Trust().Next)
		m.Refresh(context.Background())
		if b, _ := m.Active(); b.Info.Fingerprint == renewed.Info.Fingerprint || m.Status().Waits != nil {
			t.Error("the phone has the other root, and the certificate still waits")
		}
		m.Stop()
		l.close()
	})

	t.Run("a directory that cannot reach the server", func(t *testing.T) {
		clk := clock.NewManual(time.Now())
		// Pebble's own name: it resolves, and nothing answers there.
		set := &settings{s: certs.Settings{Source: certs.SourceACME, PublicHost: p.name, WarnDays: 21,
			ACMEDirectory: p.directory, ACMEChallenge: certs.ChallengeHTTP01}}
		m := newACMEManager(t, p, set, clk, true)
		l := listen(t, m, true)
		if err := m.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		var st certs.Status
		waitFor(t, "the failed order", 60*time.Second, func() bool {
			st = m.Status()
			return !st.ACME.Ordering && st.ACME.Failures > 0
		})
		if st.ACME.LastErrorCode != certs.ErrorChallenge || st.ActiveSource != certs.SourceSelfSigned || st.Warning != certs.WarningFallback {
			t.Errorf("status %+v", st)
		}
		if want := clk.Now().Add(time.Hour); !st.ACME.NextAttemptAt.Equal(want) {
			t.Errorf("next attempt %s, want %s", st.ACME.NextAttemptAt, want)
		}
		m.Refresh(context.Background())
		if st := m.Status(); st.ACME.Ordering || st.ACME.Failures != 1 {
			t.Errorf("ordered again within the backoff: %+v", st.ACME)
		}
		m.Stop()
		l.close()
	})
}

// deskPhone is a phone that checks with the authorities it took alone.
type deskPhone struct {
	mu   sync.Mutex
	host string
	has  []string
}

func (d *deskPhone) take(t certs.Trust) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range t.Authorities {
		d.has = append(d.has, certs.Fingerprint(c))
	}
}

func (d *deskPhone) move(host string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.host = host
}

func (d *deskPhone) Lacking(_ context.Context, next certs.Trust) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if next.Known(d.has) && next.Names(d.host) {
		return 0, nil
	}
	return 1, nil
}

func (d *deskPhone) Hosts(context.Context) ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return []string{d.host}, nil
}

// readAccount is the ACME account's URL the manager keeps.
func readAccount(t *testing.T, m *certs.Manager) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.Store().Path(), "acme", "account.json"))
	if err != nil {
		t.Fatal(err)
	}
	var a struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(b, &a); err != nil || a.URL == "" {
		t.Fatalf("account.json %s: %v", b, err)
	}
	return a.URL
}
