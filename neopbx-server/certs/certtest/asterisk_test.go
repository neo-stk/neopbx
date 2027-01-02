//go:build asterisk

package certtest

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neo-stk/neopbx/neopbx-server/calls/docker"
	"github.com/neo-stk/neopbx/neopbx-server/calls/sandbox"
	"github.com/neo-stk/neopbx/neopbx-server/certs"
	"github.com/neo-stk/neopbx/neopbx-server/console/config"
	"github.com/neo-stk/neopbx/neopbx-server/pbx"
	"github.com/neo-stk/neopbx/neopbx-server/phonefarm"
)

const (
	pbxHost        = "pbx.example.com"
	devicePassword = "test-only-tls-device-password"
)

// tlsDevice is a part with one phone that registers over TLS.
type tlsDevice struct{}

func (tlsDevice) Fill(_ context.Context, m *pbx.Model) error {
	m.Asterisk.Devices = append(m.Asterisk.Devices, astconf.Device{
		ID: "tls1", Extension: "201", DisplayName: "Anna Fernhill", Password: devicePassword,
		Transport: astconf.TransportTLS, Codecs: []string{"ulaw", "alaw"},
	})
	return nil
}

// containerReloader copies the folder into the container and reloads a
// module there, the way the link to Asterisk reloads over ARI.
type containerReloader struct {
	t   *testing.T
	s   *sandbox.Sandbox
	a   *sandbox.Asterisk
	dir string
}

func (r containerReloader) ReloadModule(ctx context.Context, name string) error {
	if err := r.a.Put(ctx, sandbox.Upload{Dir: sandbox.ConfigDir, Files: readTree(r.t, r.dir)}); err != nil {
		return err
	}
	// The upload gives every file the same old time. Asterisk reads the
	// TLS transport's certificate again only when the file's time moved,
	// which the server's atomic write does; the test does it here, on a
	// copy the container's user may write.
	rel := certs.AsteriskKeysDir + "/" + certs.AsteriskFile
	archive, err := docker.Tar([]docker.File{{Path: rel, Data: readTree(r.t, r.dir)[rel], Mode: 0o666}})
	if err != nil {
		return err
	}
	if err := r.s.Docker.Upload(ctx, r.a.ID, sandbox.ConfigDir, archive); err != nil {
		return err
	}
	key := sandbox.ConfigDir + "/" + rel
	if out, code, err := r.a.Exec(ctx, "touch", "-c", key); err != nil || code != 0 {
		return fmt.Errorf("touch %s: %d %v %s", key, code, err, out)
	}
	out, err := r.a.CLI(ctx, "module reload "+name)
	if err != nil {
		return err
	}
	if !strings.Contains(out, "reloaded successfully") {
		return fmt.Errorf("module reload %s: %s", name, out)
	}
	return nil
}

func servedSerial(addr string, trust *tls.Config) (string, error) {
	conn, err := tls.Dial("tcp", addr, trust)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return conn.ConnectionState().PeerCertificates[0].SerialNumber.Text(16), nil
}

// TestPhoneRegistersOverTLS hands the server's certificate to NeoPBX's
// Asterisk through the certificate manager and the TLS part: a phone that
// checks the certificate registers over TLS, one that trusts another
// authority cannot, TLS below 1.2 is refused, and a new certificate is
// taken by a reload of res_pjsip without a restart.
func TestPhoneRegistersOverTLS(t *testing.T) {
	s := sandbox.Get(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ca, other := newCA(t, "Fernhill Test Root"), newCA(t, "Another Test Root")
	etc := t.TempDir()
	set := &settings{s: certs.Settings{Source: certs.SourceUploaded, PublicHost: pbxHost, WarnDays: 21,
		ACMEDirectory: certs.LetsEncryptURL, ACMEChallenge: certs.ChallengeAuto, SIPTLS: true}}
	changed := make(chan struct{}, 4)
	m, err := certs.NewManager(certs.Options{DataDir: t.TempDir(), Load: set.load, AsteriskConfigDir: etc, Roots: ca.pool,
		Changed: func() { changed <- struct{}{} }})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Load(ctx); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, _ := ca.issue(t, pbxHost)
	first, err := m.SaveUploaded(ctx, certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	if _, src := m.Active(); src != certs.SourceUploaded {
		t.Fatalf("in use: %s", src)
	}

	// The server's model with Asterisk's folders as the container sees
	// them, ARI on the container's address.
	ip, err := s.NewIP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"NEOPBX_ASTERISK_CONFIG_DIR": sandbox.ConfigDir, "NEOPBX_MEDIA_DIR": "/var/lib/neopbx/media"}
	source := pbx.NewSettingsSource(func(context.Context) (*config.Config, error) {
		return config.Load(func(k string) string { return env[k] }, nil)
	}, strings.Repeat("ab", 32))
	source.Add(pbx.TLSPart{Source: m})
	source.Add(tlsDevice{})
	render := func() astconf.Files {
		model, err := source.Model(ctx)
		if err != nil {
			t.Fatal(err)
		}
		model.Asterisk.System.HTTP = astconf.HTTPServer{Address: ip, Port: 8088, AllowPrivateAddress: true}
		files, err := astconf.Render(model.Asterisk)
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	if _, err := astconf.Apply(ctx, etc, render(), nil, astconf.Options{}); err != nil {
		t.Fatal(err)
	}
	a := sandbox.StartAsterisk(t, sandbox.AsteriskSpec{Role: "pbx", IP: ip,
		Uploads: []sandbox.Upload{{Dir: sandbox.ConfigDir, Files: readTree(t, etc)},
			// The default class plays from the media folder, where the
			// server puts music (console/media)
			{Dir: "/var/lib", Files: map[string][]byte{"neopbx/media/moh/default/music.wav": sandbox.ToneWAV([]float64{523}, time.Second)}}}})
	if problems, err := a.Problems(ctx); err != nil || len(problems) > 0 {
		t.Fatalf("Asterisk warned at its start (%v):\n%s", err, strings.Join(problems, "\n"))
	}
	addr := net.JoinHostPort(ip, "5061")

	// TLS 1.2 and 1.3 with the certificate checked; 1.0 and 1.1 refused.
	trust := &tls.Config{RootCAs: ca.pool, ServerName: pbxHost, MinVersion: tls.VersionTLS12}
	for _, v := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		c := trust.Clone()
		c.MinVersion, c.MaxVersion = v, v
		if serial, err := servedSerial(addr, c); err != nil || serial != first.Serial {
			t.Errorf("TLS %x: serial %s, %v; want %s", v, serial, err, first.Serial)
		}
	}
	for _, v := range []uint16{tls.VersionTLS10, tls.VersionTLS11} {
		if _, err := servedSerial(addr, &tls.Config{InsecureSkipVerify: true, MinVersion: v, MaxVersion: v}); err == nil {
			t.Errorf("TLS %x was taken", v)
		}
	}
	// TLS 1.2 takes only ECDHE suites with AEAD: a client that knows only
	// CBC suites is refused, one with GCM is taken (#300).
	cbc := trust.Clone()
	cbc.MinVersion, cbc.MaxVersion = tls.VersionTLS12, tls.VersionTLS12
	cbc.CipherSuites = []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA, tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA,
		tls.TLS_ECDHE_RSA_WITH_AES_256_CBC_SHA, tls.TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA}
	if _, err := servedSerial(addr, cbc); err == nil {
		t.Error("a client with CBC suites only was taken over TLS 1.2")
	}
	gcm := cbc.Clone()
	gcm.CipherSuites = []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256, tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}
	if _, err := servedSerial(addr, gcm); err != nil {
		t.Errorf("a client with GCM suites was refused: %v", err)
	}

	// A phone that checks the certificate registers over TLS.
	_, _, phonePair := ca.issue(t, "phone.example.com")
	phone := func(roots *tls.Config) *phonefarm.Phone {
		cfg := roots.Clone()
		cfg.Certificates = []tls.Certificate{phonePair}
		p, err := phonefarm.NewPhone(phonefarm.Config{User: astconf.DeviceEndpoint("tls1"), Password: devicePassword,
			Registrar: addr, Transport: phonefarm.TLS, TLSConfig: cfg, IP: s.IP, RegisterExpires: time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Close() })
		return p
	}
	good := phone(trust)
	if err := good.Register(ctx); err != nil {
		t.Fatalf("register over TLS: %v\n%s", err, good.Log())
	}
	out, err := a.CLI(ctx, "pjsip show aor "+astconf.DeviceEndpoint("tls1"))
	if err != nil || !strings.Contains(strings.ToLower(out), "transport=tls") {
		t.Errorf("the contact is not over TLS (%v):\n%s", err, out)
	}
	wrong := trust.Clone()
	wrong.RootCAs = other.pool
	bad := phone(wrong)
	regCtx, regCancel := context.WithTimeout(ctx, 10*time.Second)
	if err := bad.Register(regCtx); err == nil {
		t.Error("a phone that trusts another authority registered")
	}
	regCancel()

	// A new certificate: the manager writes the file and says so, an
	// apply changes pjsip.conf alone and reloads res_pjsip, and the next
	// handshake gets the new certificate without a restart.
	for len(changed) > 0 {
		<-changed
	}
	certPEM, keyPEM, _ = ca.issue(t, pbxHost)
	second, err := m.SaveUploaded(ctx, certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(10 * time.Second):
		t.Fatal("the manager did not tell the link of the new certificate")
	}
	res, err := astconf.Apply(ctx, etc, render(), containerReloader{t: t, s: s, a: a, dir: etc}, astconf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.RestartNeeded || !slices.Contains(res.Reloaded, "res_pjsip.so") || len(res.Changes) != 1 || res.Changes[0].File != astconf.FilePJSIP {
		t.Fatalf("the apply of a new certificate: %+v", res)
	}
	waitFor(t, "the new certificate on port 5061", 20*time.Second, func() bool {
		serial, err := servedSerial(addr, trust)
		return err == nil && serial == second.Serial
	})
	if err := phone(trust).Register(ctx); err != nil {
		t.Errorf("a new phone after the reload: %v", err)
	}
	if err := good.Register(ctx); err != nil {
		t.Errorf("the first phone registers again: %v", err)
	}
	// The refused handshakes above are the only warnings.
	problems, err := a.Problems(ctx)
	problems = slices.DeleteFunc(problems, func(l string) bool { return strings.Contains(l, "SSL_ERROR_SSL (Handshake)") })
	if err != nil || len(problems) > 0 {
		t.Errorf("Asterisk warned (%v): %q", err, problems)
	}
}
