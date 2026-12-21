//go:build asterisk

package pbx

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// TestRealAsteriskMovesTLSDevicesOnceItHasTheListener gives a running
// Asterisk the server's certificate (#2573). A device set to TLS runs on
// TLS only once the running Asterisk has the TLS transport: the apply that
// writes the listener still runs it on UDP, because Asterisk did not have
// the listener when that configuration was made. The image builds a
// transport new in pjsip_transports.conf at that apply's reload of
// res_pjsip.so, the service reads the transports after the reload, and
// the next apply moves the device; a phone then registers over TLS without
// a restart, and the status owes none. A new certificate under the same
// file takes the reload too. A changed TLS port and a TLS transport gone
// from the file do not: Asterisk keeps the old listener, with its old
// certificate, until it restarts, and the status says so (#2587). The
// device stays on TLS through a restart, and goes back to UDP when the
// certificate is gone. The device follows the rule of core calling's
// part (TLS while written and ServesTLS), which calling's own tests check
// against the store.
//
//	go test -tags asterisk -run TestRealAsteriskMovesTLSDevicesOnceItHasTheListener ./pbx/
func TestRealAsteriskMovesTLSDevicesOnceItHasTheListener(t *testing.T) {
	image := os.Getenv("NEOPBX_ASTERISK_IMAGE")
	if image == "" {
		image = "neopbx-asterisk:dev"
	}
	if out, err := docker("image", "inspect", image); err != nil {
		t.Fatalf("image %s: %v\n%s", image, err, out)
	}
	etc, run, data := t.TempDir(), t.TempDir(), t.TempDir()
	ctl := filepath.Join(run, "asterisk.ctl")
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	prefix := os.Getenv("NEOPBX_TEST_DOCKER_PREFIX")
	if prefix == "" {
		prefix = "neopbx-wiring-"
	}
	name := prefix + "tls-" + hex.EncodeToString(suffix)
	ip, nowhere := internalNetwork(t, name)
	out, err := docker("network", "inspect", "-f", "{{range .IPAM.Config}}{{.Gateway}} {{end}}", name)
	if err != nil {
		t.Fatalf("network inspect: %v\n%s", err, out)
	}
	gateway := strings.Fields(out)[0]
	args := []string{"create", "--name", name, "--network", name, "--ip", ip.String(),
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-e", "TZ=UTC",
		"-v", etc + ":/etc/asterisk:ro",
		"-v", run + ":/run/asterisk",
		"--tmpfs", "/var/log/asterisk:mode=1777", "--tmpfs", "/var/lib/asterisk:mode=1777",
		"--tmpfs", "/var/spool/asterisk:mode=1777", "--tmpfs", "/var/cache/asterisk:mode=1777",
		image}
	if out, err := docker(args...); err != nil {
		t.Fatalf("docker create: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		if t.Failed() {
			logs, _ := docker("logs", "--tail", "100", name)
			t.Logf("container log:\n%s", logs)
		}
		_, _ = docker("rm", "-f", name)
	})

	password, err := LoadARIPassword(data)
	if err != nil {
		t.Fatal(err)
	}
	var envMu sync.Mutex
	env := map[string]string{"NEOPBX_DATA_DIR": data, "NEOPBX_ASTERISK_CONFIG_DIR": etc, "NEOPBX_ASTERISK_CONTROL": ctl, "NEOPBX_SIP_IPV6": "off"}
	settings := NewSettingsSource(func(context.Context) (*config.Config, error) {
		envMu.Lock()
		defer envMu.Unlock()
		return config.Load(func(k string) string { return env[k] }, nil)
	}, password)
	certs := &laterCert{}
	settings.Add(TLSPart{Source: certs})
	settings.Add(failsafePart{trunk: nowhere})
	const devicePassword = "test-only-tls-device-password"
	settings.Add(tlsDevicePart{password: devicePassword})
	control := Control{Path: ctl}
	link, err := ari.New(ari.Config{
		URL: "http://" + netip.AddrPortFrom(ip, 8088).String() + "/ari", Username: astconf.ARIUser, Password: password,
		MinBackoff: 100 * time.Millisecond, MaxBackoff: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := New(Options{
		ConfigDir: etc, Source: certPathSource{containerSource{settings, ip}, etc}, Link: link, Control: control,
		Debounce: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var offers []bool
	svc.OnApplied(func(m Model) {
		mu.Lock()
		defer mu.Unlock()
		offers = append(offers, m.DeviceOffer.TLS)
	})
	applied := func() []bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(offers)
	}
	lastTLS := func() bool { a := applied(); return a[len(a)-1] }
	ctx := context.Background()
	svc.Start(ctx)
	t.Cleanup(svc.Stop)
	waitFor(t, "the first apply", 10*time.Second, func() bool { return svc.Status(ctx).Config.Revision != "" })
	if out, err := docker("start", name); err != nil {
		t.Fatalf("docker start: %v\n%s", err, out)
	}
	waitFor(t, "the link", 60*time.Second, func() bool {
		st := svc.Status(ctx)
		return st.Connected && st.Asterisk != nil
	})
	cli := func(command string) string {
		t.Helper()
		out, err := control.Command(ctx, command)
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		return out
	}
	endpoint := astconf.DeviceEndpoint("d2")
	runsOn := func(step string, tr astconf.Transport) {
		t.Helper()
		waitFor(t, step, 30*time.Second, func() bool {
			return strings.Contains(cli("pjsip show endpoint "+endpoint), astconf.TransportName(tr)+" ")
		})
	}
	farm := phonefarm.New(t, phonefarm.WithRegistrar(ip.String()+":5060"), phonefarm.WithIP(gateway), phonefarm.WithTimeout(20*time.Second))
	udp := farm.Phone(endpoint, phonefarm.Password(devicePassword))

	transports := func() string { return cli("pjsip show transports") }
	tlsPort := "5061"
	tlsPhone := func(pool *x509.CertPool) *phonefarm.Phone {
		return farm.Phone(endpoint, phonefarm.Password(devicePassword), phonefarm.Configure(func(c *phonefarm.Config) {
			c.Registrar, c.Transport = ip.String()+":"+tlsPort, phonefarm.TLS
			c.TLSConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		}))
	}

	runsOn("the device on UDP without a certificate", astconf.TransportUDP)
	if err := udp.Register(farm.Context()); err != nil {
		t.Fatalf("over UDP without a certificate: %v", err)
	}
	if strings.Contains(transports(), "transport-tls") {
		t.Fatalf("Asterisk has TLS without a certificate:\n%s", transports())
	}

	// The certificate arrives while Asterisk runs
	before := len(applied())
	pool := certs.make(t, etc, ip.String())
	if _, err := svc.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if a := applied(); len(a) <= before || a[before] {
		t.Errorf("the apply that wrote the TLS listener ran devices on TLS: %v", a)
	}
	waitFor(t, "TLS offered to devices", 30*time.Second, lastTLS)
	if !strings.Contains(transports(), "transport-tls") {
		t.Fatalf("TLS offered while Asterisk has no TLS transport:\n%s", transports())
	}
	runsOn("the device on TLS", astconf.TransportTLS)
	if err := tlsPhone(pool).Register(farm.Context()); err != nil {
		t.Fatalf("over TLS before a restart: %v", err)
	}
	restartFiles := func() []string { return svc.Status(ctx).Restart.Files }
	if f := restartFiles(); len(f) != 0 {
		t.Errorf("Asterisk has the TLS transport after the reload, but the status owes a restart for %v", f)
	}
	// served is the certificate a TLS client gets on port, or "" when
	// nothing answers there
	served := func(port string) string {
		d := net.Dialer{Timeout: 3 * time.Second}
		c, err := tls.DialWithDialer(&d, "tcp", net.JoinHostPort(ip.String(), port), &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			return ""
		}
		defer c.Close()
		sum := sha256.Sum256(c.ConnectionState().PeerCertificates[0].Raw)
		return hex.EncodeToString(sum[:])
	}

	// A new certificate under the same file: the reload serves it
	pool = certs.make(t, etc, ip.String())
	if _, err := svc.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := served("5061"), certs.current(); got != want {
		t.Errorf("after the reload port 5061 serves certificate %q, want the new one %q", got, want)
	}
	if err := tlsPhone(pool).Register(farm.Context()); err != nil {
		t.Fatalf("over TLS with the new certificate: %v", err)
	}
	if f := restartFiles(); len(f) != 0 {
		t.Errorf("a new certificate owes a restart for %v", f)
	}

	// Another TLS port: the old listener stays until the restart
	envMu.Lock()
	env["NEOPBX_SIP_TLS_PORT"] = "5062"
	envMu.Unlock()
	if _, err := svc.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if f := restartFiles(); !slices.Contains(f, astconf.FilePJSIPTransport) {
		t.Errorf("another TLS port owes no restart: %v", f)
	}
	if served("5061") == "" || served("5062") != "" {
		t.Errorf("the reload moved the TLS listener: 5061 %q, 5062 %q", served("5061"), served("5062"))
	}
	tlsPort = "5062"

	// Through a restart it stays on TLS
	started := svc.Status(ctx).Asterisk.StartedAt
	if err := svc.Restart(ctx, RestartNow); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the restart", 60*time.Second, func() bool {
		st := svc.Status(ctx)
		return st.Connected && st.Asterisk != nil && st.Asterisk.StartedAt.After(started) && !st.Restart.Needed
	})
	if !lastTLS() {
		t.Errorf("TLS not offered after the restart: %v", applied())
	}
	runsOn("the device on TLS after the restart", astconf.TransportTLS)
	if err := tlsPhone(pool).Register(farm.Context()); err != nil {
		t.Fatalf("over TLS after the restart: %v", err)
	}

	// The certificate goes: the device goes back to UDP. Asterisk drops
	// the transport at the reload but keeps its listener until a restart.
	old := certs.current()
	certs.mu.Lock()
	certs.file, certs.id = "", ""
	certs.mu.Unlock()
	if _, err := svc.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(transports(), "transport-tls") {
		t.Errorf("Asterisk has the TLS transport after it left the file:\n%s", transports())
	}
	if got := served("5062"); got != old {
		t.Errorf("port 5062 serves %q after TLS went from the file, want the old certificate %q: if Asterisk now stops the listener at the reload, a removed transport owes no restart (transportsNeedRestart)", got, old)
	}
	if f := restartFiles(); !slices.Contains(f, astconf.FilePJSIPTransport) {
		t.Errorf("TLS gone from the file owes no restart: %v", f)
	}
	if lastTLS() {
		t.Errorf("TLS offered without a certificate: %v", applied())
	}
	runsOn("the device on UDP without the certificate", astconf.TransportUDP)
	if err := udp.Register(farm.Context()); err != nil {
		t.Fatalf("over UDP without the certificate: %v", err)
	}
}

// tlsDevicePart adds a device set to TLS the way core calling's part does
// (calling.Part.Fill): TLS for devices while the configuration writes the
// listener and the running Asterisk has it, another transport otherwise.
type tlsDevicePart struct{ password string }

func (p tlsDevicePart) Fill(ctx context.Context, m *Model) error {
	o := m.Asterisk.System.Offers()
	o.TLS = o.TLS && ServesTLS(ctx)
	m.DeviceOffer = &o
	m.Asterisk.Devices = append(m.Asterisk.Devices, astconf.Device{
		ID: "d2", Extension: "202", DisplayName: "TLS Phone", Password: p.password,
		Transport: o.DeviceTransport(astconf.TransportTLS), Codecs: []string{"alaw"},
	})
	return nil
}

// laterCert is the server's certificate for Asterisk, there once make
// wrote it.
type laterCert struct {
	mu       sync.Mutex
	file, id string
}

// current is the id of the last certificate make wrote.
func (c *laterCert) current() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.id
}

func (c *laterCert) AsteriskTLS() (string, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.file, c.id, c.file != ""
}

// make writes a certificate for ip with its key into the configuration
// folder and returns a pool that trusts it.
func (c *laterCert) make(t *testing.T, etc, ip string) *x509.CertPool {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "neopbx tls test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true,
		IPAddresses: []net.IP{net.ParseIP(ip)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemData := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	if err := os.WriteFile(filepath.Join(etc, "neopbx-tls.pem"), pemData, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	c.mu.Lock()
	c.file, c.id = "neopbx-tls.pem", hex.EncodeToString(sum[:])
	c.mu.Unlock()
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return pool
}

// certPathSource names the certificate file as the container sees it.
type certPathSource struct {
	inner containerSource
	etc   string
}

func (s certPathSource) Model(ctx context.Context) (Model, error) {
	m, err := s.inner.Model(ctx)
	sys := &m.Asterisk.System
	for _, f := range []*string{&sys.TLSCertFile, &sys.TLSKeyFile} {
		if rest, ok := strings.CutPrefix(*f, s.etc); ok {
			*f = "/etc/asterisk" + rest
		}
	}
	return m, err
}
