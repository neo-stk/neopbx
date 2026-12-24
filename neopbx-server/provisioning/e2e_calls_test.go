//go:build calls

package provisioning

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// With the tag "calls" the package's tests run in the sandbox (package
// calls/sandbox), and the tests below provision a phone and register it
// to NeoPBX's Asterisk:
//
//	go test -tags calls ./provisioning/
func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }

// cliNotifier sends NOTIFYs through the test Asterisk's console, as the
// server does through its control socket.
type cliNotifier struct{ pbx *calls.PBX }

func (n cliNotifier) Notify(ctx context.Context, notifyType, endpoint string) error {
	out, err := n.pbx.Asterisk.CLI(ctx, "pjsip send notify "+notifyType+" endpoint "+endpoint)
	if err != nil {
		return err
	}
	if !strings.Contains(out, "Sending NOTIFY") || strings.Contains(out, "Unable") {
		return fmt.Errorf("pjsip send notify: %s", out)
	}
	return nil
}

// e2e is a provisioning server over TLS in front of a running phone
// system.
type e2e struct {
	t     *testing.T
	pbx   *calls.PBX
	env   *testEnv
	srv   *httptest.Server
	ca    *testCA
	roots *x509.CertPool
}

func startE2E(t *testing.T) *e2e {
	t.Helper()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", Offline: true}}},
		{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		{ID: "carol", Number: "203", Name: "Carol Example", Devices: []calls.Device{{ID: "c1", Offline: true}}},
	}})
	env := newTestEnv(t)
	env.svc.Now, env.svc.Guard.Now = time.Now, time.Now
	env.svc.Notifier = cliNotifier{pbx: pbx}
	// The vendor's authority is a test CA here; the phone below has a
	// certificate from it with its MAC address, as a Snom phone has one
	// from Snom
	ca := newTestCA(t, "Vendor stand-in CA")
	env.svc.Catalog.Vendor("snom").UseClientCA(ca.cert)
	env.store.AddDevice(Device{ID: "a1", DepartmentID: 1, Username: "dev-a1", Password: pbx.DevicePassword("a1"),
		Name: "Alice Example", Extension: "201", Enabled: true,
		Codecs: []string{CodecPCMU, CodecPCMA}})
	env.store.AddDevice(Device{ID: "c1", DepartmentID: 1, Username: "dev-c1", Password: pbx.DevicePassword("c1"),
		Name: "Carol Example", Extension: "203", Enabled: true,
		Codecs: []string{CodecPCMU, CodecPCMA}})

	mux := http.NewServeMux()
	serve := func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		req := RequestOf(r, host, r.TLS != nil)
		// The fake phones fetch from the loopback address, which the
		// handler takes for a proxy on the same machine
		req.Proxied = false
		env.svc.ServePhone(w, r, req)
	}
	mux.HandleFunc("GET /provisioning/{id}/{token}/{file}", serve)
	mux.HandleFunc("GET /provisioning/mac/{file}", serve)
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = TLSConfig(&tls.Config{})
	srv.StartTLS()
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())

	env.set.BaseURL = srv.URL
	env.set.SIPHost = pbx.Asterisk.IP
	env.set.Transport = TransportUDP
	return &e2e{t: t, pbx: pbx, env: env, srv: srv, ca: ca, roots: roots}
}

// fakePhone fetches like a desk phone: HTTPS that checks the server, its
// vendor's User-Agent, its device certificate when it has one.
type fakePhone struct {
	t      *testing.T
	ua     string
	client *http.Client
	got    []string
}

func (e *e2e) phone(ua string, cert *tls.Certificate) *fakePhone {
	cfg := &tls.Config{RootCAs: e.roots, MinVersion: tls.VersionTLS12}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	return &fakePhone{t: e.t, ua: ua, client: &http.Client{Timeout: 10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: cfg}}}
}

func (p *fakePhone) fetch(url string) (int, string) {
	p.t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	req.Header.Set("User-Agent", p.ua)
	resp, err := p.client.Do(req)
	if err != nil {
		p.t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	p.got = append(p.got, url[strings.LastIndex(url, "/")+1:])
	return resp.StatusCode, string(body)
}

// register starts a phone of the farm with what the files said and
// registers it.
func (e *e2e) register(user, password, registrar string) *phonefarm.Phone {
	e.t.Helper()
	ph := e.pbx.Farm.Phone(user, phonefarm.Password(password), phonefarm.DisplayName("Alice Example"),
		phonefarm.Configure(func(c *phonefarm.Config) { c.Registrar = registrar }))
	if err := ph.Register(e.pbx.Context()); err != nil {
		e.t.Fatalf("the phone did not register with the provisioned credentials: %v", err)
	}
	return ph
}

// callBob proves the registration carries calls: audio both ways.
func (e *e2e) callBob(alice *phonefarm.Phone) {
	e.t.Helper()
	ctx := e.pbx.Context()
	bob := e.pbx.Phone("b1")
	out, err := alice.Dial(ctx, "202")
	must(e.t, err)
	in, err := bob.WaitCall(ctx)
	must(e.t, err)
	must(e.t, in.Answer(ctx))
	must(e.t, out.WaitAnswered(ctx))
	must(e.t, out.HearsOnly(ctx, bob.Tone()))
	must(e.t, in.HearsOnly(ctx, alice.Tone()))
	must(e.t, out.Hangup(ctx))
	must(e.t, in.WaitEnded(ctx))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TestASnomPhoneProvisionsRegistersAndResyncs walks the way of a
// factory-new Snom D385 that DHCP option 66 points at NeoPBX: the MAC
// path, its own file, registration with the credentials in it, a call,
// then a check-sync NOTIFY through Asterisk that makes it fetch again.
func TestASnomPhoneProvisionsRegistersAndResyncs(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	ph := e.env.phone("000413aabb01", "snom-d385", "a1")
	cert := e.ca.device(t, "000413AABB01")
	snom := e.phone("Mozilla/4.0 (compatible; snomD385-SIP 10.1.159.12 1.1.5 000413AABB01 SXM:0 UXM:0 UXMC:0)", &cert)

	base, err := e.env.svc.MACURL(e.env.set)
	must(t, err)
	// Without a file name in the URL the phone asks for <type>.htm, then
	// <type>-<MAC>.htm ("Auto Provisioning")
	if code, _ := snom.fetch(base + "snomD385.htm"); code != 200 {
		t.Fatalf("snomD385.htm: %d", code)
	}
	code, body := snom.fetch(base + "snomD385-000413AABB01.htm")
	if code != 200 {
		t.Fatalf("the bootstrap file: %d\n%s", code, body)
	}
	var files struct {
		Files []struct {
			URL string `xml:"url,attr"`
		} `xml:"file"`
	}
	if err := xml.Unmarshal([]byte(body), &files); err != nil || len(files.Files) != 1 {
		t.Fatalf("the bootstrap file lists no file: %v\n%s", err, body)
	}
	code, body = snom.fetch(files.Files[0].URL)
	if code != 200 {
		t.Fatalf("the phone's own file: %d\n%s", code, body)
	}
	s := parseSnom(t, []byte(body))
	get := func(name string) string {
		v := s.settings(name)
		if len(v) == 0 {
			t.Fatalf("the file has no %s", name)
		}
		return v[0]
	}
	outbound := get("user_outbound")
	hostport, transport, _ := strings.Cut(outbound, ";transport=")
	if transport != "udp" {
		t.Fatalf("user_outbound %q", outbound)
	}
	alice := e.register(get("user_name"), get("user_pass"), hostport)
	e.callBob(alice)
	if f := e.env.lastFetch(); f.Certificate != CertVerified {
		t.Errorf("the device certificate was %s", f.Certificate)
	}

	// Resync: the server asks Asterisk, Asterisk sends check-sync to the
	// registered phone, the phone fetches its file again
	before := len(snom.got)
	must(t, e.env.svc.Resync(context.Background(), e.env.reload(ph.ID), false))
	note, err := alice.WaitNotification(e.pbx.Context(), func(n phonefarm.Notification) bool { return n.Event == "check-sync" })
	must(t, err)
	if note.EventHeader != "check-sync;reboot=false" {
		t.Errorf("the resync NOTIFY says %q", note.EventHeader)
	}
	if code, _ := snom.fetch(get("setting_server")[:strings.LastIndex(get("setting_server"), "/")+1] + "snom-000413AABB01.xml"); code != 200 {
		t.Errorf("the fetch after check-sync: %d", code)
	}
	must(t, e.env.svc.Resync(context.Background(), e.env.reload(ph.ID), true))
	note, err = alice.WaitNotification(e.pbx.Context(), func(n phonefarm.Notification) bool { return n.EventHeader == "check-sync;reboot=true" })
	must(t, err)
	if len(snom.got) != before+1 {
		t.Errorf("fetches: %v", snom.got)
	}

	// Another phone's certificate is refused over the same TLS
	other := e.ca.device(t, "000413AABB02")
	if code, _ := e.phone(snom.ua, &other).fetch(files.Files[0].URL); code != 404 {
		t.Errorf("a certificate of another MAC: %d", code)
	}
	must(t, alice.Unregister(e.pbx.Context()))
}

// TestASnomD8PhoneProvisionsAndRegisters walks a Snom D865 of the D8xx
// firmware line with its own URL typed in and no device certificate: its
// file over the phones' TLS listener, the D8xx admin login, registration
// and a call with what the file holds.
func TestASnomD8PhoneProvisionsAndRegisters(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	ph := e.env.phone("000413aabb03", "snom-d865", "a1")
	url, err := e.env.svc.PhoneURL(e.env.set, ph)
	must(t, err)
	d865 := e.phone("Mozilla/4.0 (compatible; snomD865-SIP 10.1.226.13 1.1.5 000413AABB03 SXM:0 UXM:0 UXMC:0)", nil)
	code, body := d865.fetch(strings.ReplaceAll(url, "{mac}", "000413AABB03"))
	if code != 200 {
		t.Fatalf("the phone's own file: %d\n%s", code, body)
	}
	s := parseSnom(t, []byte(body))
	get := func(name string) string {
		v := s.settings(name)
		if len(v) == 0 {
			t.Fatalf("the file has no %s", name)
		}
		return v[0]
	}
	if get("webserver_admin_name") != "admin" || len(s.settings("http_user")) != 0 {
		t.Errorf("a D865 gets the admin login of another firmware line:\n%s", body)
	}
	hostport, _, _ := strings.Cut(get("user_outbound"), ";transport=")
	alice := e.register(get("user_name"), get("user_pass"), hostport)
	e.callBob(alice)
	if f := e.env.lastFetch(); f.Certificate != CertNone {
		t.Errorf("the fetch log names a certificate: %s", f.Certificate)
	}
	must(t, alice.Unregister(e.pbx.Context()))
}

// TestADECTBaseGivesEachHandsetItsOwnLogin walks a Grandstream DP752 with
// handset 2 on Carol's device: the base's file holds both logins and binds
// each to its handset, and each login registers and calls on its own.
func TestADECTBaseGivesEachHandsetItsOwnLogin(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	ph := e.env.phone("00005e005306", "grandstream-dp752", "a1")
	ph.Handsets = []Handset{{Slot: 2, DeviceID: "c1"}}
	must(t, e.env.store.UpdatePhone(context.Background(), ph))
	folder, err := e.env.svc.PhoneURL(e.env.set, ph)
	must(t, err)
	base := e.phone("Grandstream DP752 1.0.21.33 00:00:5E:00:53:06", nil)
	status, body := base.fetch(folder + "cfg00005e005306.xml")
	if status != http.StatusOK {
		t.Fatalf("the base's file: HTTP %d", status)
	}
	_, p := grandstreamParameters(t, []byte(body))
	if one(t, p, "P4300") != "1" || one(t, p, "P4310") != "2" || one(t, p, "P4320") != "0" {
		t.Fatalf("handset accounts: %s %s %s", one(t, p, "P4300"), one(t, p, "P4310"), one(t, p, "P4320"))
	}
	registrar := one(t, p, "P47")
	alice := e.register(one(t, p, "P4060"), one(t, p, "P4120"), registrar)
	carol := e.register(one(t, p, "P4061"), one(t, p, "P4121"), registrar)
	if one(t, p, "P4061") != "dev-c1" {
		t.Fatalf("handset 2's login is %s", one(t, p, "P4061"))
	}
	e.callBob(carol)
	must(t, carol.Unregister(e.pbx.Context()))
	must(t, alice.Unregister(e.pbx.Context()))
}

// TestAnAuerswaldPhoneProvisionsAndRegisters walks a COMfortel D-210 on
// the MAC path (DHCP option 67): the reference file, then its own file,
// registration and a call with what identity 1 holds.
func TestAnAuerswaldPhoneProvisionsAndRegisters(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	e.env.phone("00005e005304", "auerswald-d210", "a1")
	base, err := e.env.svc.MACURL(e.env.set)
	must(t, err)
	d210 := e.phone(auerswaldTestAgent, nil)
	code, body := d210.fetch(base + "auerswald-00005E005304.xml")
	if code != http.StatusOK {
		t.Fatalf("the reference file: %d", code)
	}
	var refs struct {
		URLs []string `xml:"URL"`
	}
	if err := xml.Unmarshal([]byte(body), &refs); err != nil || len(refs.URLs) != 1 {
		t.Fatalf("the reference file: %v\n%s", err, body)
	}
	code, body = d210.fetch(refs.URLs[0])
	if code != http.StatusOK {
		t.Fatalf("the phone's own file: %d", code)
	}
	var cfg struct {
		Identities []struct {
			Active    bool   `xml:"active"`
			User      string `xml:"username"`
			Password  string `xml:"password"`
			Registrar string `xml:"registrar"`
			Port      string `xml:"registrarPort"`
			Protocol  string `xml:"protocolType"`
		} `xml:"identities>identity"`
	}
	must(t, xml.Unmarshal([]byte(body), &cfg))
	id := cfg.Identities[0]
	if !id.Active || id.Protocol != "udp" || len(cfg.Identities) != 6 {
		t.Fatalf("identities: %+v", cfg.Identities)
	}
	alice := e.register(id.User, id.Password, net.JoinHostPort(id.Registrar, id.Port))
	e.callBob(alice)
	must(t, alice.Unregister(e.pbx.Context()))
}

// TestAnAvayaPhoneProvisionsAndRegisters walks a J179 on the MAC path
// (DHCP option 242): the two common scripts, $MACADDR.txt with its own
// folder, then the scripts there, registration and a call with the login
// of its own $MACADDR.txt.
func TestAnAvayaPhoneProvisionsAndRegisters(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	mac := macFor("avaya")
	e.env.phone(mac, "avaya-j179", "a1")
	base, err := e.env.svc.MACURL(e.env.set)
	must(t, err)
	j179 := e.phone(strings.Replace(avayaTestAgent, "00:00:5e:00:53:a2", FormatMAC(mac), 1), nil)
	for _, name := range []string{"J100Supgrade.txt", "46xxsettings.txt"} {
		if code, _ := j179.fetch(base + name); code != http.StatusOK {
			t.Fatalf("%s on the MAC path: %d", name, code)
		}
	}
	code, body := j179.fetch(base + mac + ".txt")
	if code != http.StatusOK {
		t.Fatalf("the MAC file: %d", code)
	}
	boot, _ := avayaScript(t, []byte(body))
	folder := "https://" + net.JoinHostPort(one(t, boot, "TLSSRVR"), one(t, boot, "TLSPORT")) + "/" + one(t, boot, "TLSDIR") + "/"
	if u, err := url.Parse(base); err != nil || !strings.HasPrefix(folder, u.Scheme+"://"+u.Host+"/") {
		t.Fatalf("the MAC file points to %s, not to this server (%s)", folder, base)
	}
	for _, name := range []string{"J100Supgrade.txt", "46xxsettings.txt"} {
		if code, _ := j179.fetch(folder + name); code != http.StatusOK {
			t.Fatalf("%s in the phone's folder: %d", name, code)
		}
	}
	code, body = j179.fetch(folder + mac + ".txt")
	if code != http.StatusOK {
		t.Fatalf("the phone's own script: %d", code)
	}
	s, _ := avayaScript(t, []byte(body))
	controller, transport, _ := strings.Cut(one(t, s, "SIP_CONTROLLER_LIST"), ";transport=")
	if transport != "udp" {
		t.Fatalf("transport %s", transport)
	}
	alice := e.register(one(t, s, "FORCE_SIP_EXTENSION"), one(t, s, "FORCE_SIP_PASSWORD"), controller)
	e.callBob(alice)
	must(t, alice.Unregister(e.pbx.Context()))
}

// TestAYealinkPhoneProvisionsAndRegisters walks a Yealink T54W with its
// own URL typed in: the common file, then <mac>.cfg, registration and a
// call with what they hold.
func TestAYealinkPhoneProvisionsAndRegisters(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	ph := e.env.phone("001565aabb01", "yealink-t54w", "a1")
	url, err := e.env.svc.PhoneURL(e.env.set, ph)
	must(t, err)
	yl := e.phone("Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01", nil)
	// Without a boot file on the server the phone asks for the common
	// file, then the MAC file (Auto Provisioning Guide V1.3)
	if code, _ := yl.fetch(url + "001565aabb01.boot"); code != 404 {
		t.Errorf("a boot file: %d", code)
	}
	code, common := yl.fetch(url + "y000000000096.cfg")
	if code != 200 {
		t.Fatalf("the common file: %d", code)
	}
	code, mac := yl.fetch(url + "001565aabb01.cfg")
	if code != 200 {
		t.Fatalf("the MAC file: %d", code)
	}
	if !strings.Contains(common, "static.auto_provision.server.url = "+url) {
		t.Errorf("the common file does not keep the phone at its URL:\n%s", common)
	}
	lines := yealinkLines(t, []byte(mac))
	registrar := one(t, lines, "account.1.sip_server.1.address") + ":" + one(t, lines, "account.1.sip_server.1.port")
	if one(t, lines, "account.1.sip_server.1.transport_type") != "0" {
		t.Fatalf("transport %s", one(t, lines, "account.1.sip_server.1.transport_type"))
	}
	alice := e.register(one(t, lines, "account.1.user_name"), one(t, lines, "account.1.password"), registrar)
	e.callBob(alice)

	// A wrong password does not register: the test above proves the file's
	if bad := e.pbx.Farm.Phone("dev-a1", phonefarm.Password("not-the-password"),
		phonefarm.Configure(func(c *phonefarm.Config) { c.Registrar = registrar })); bad.Register(e.pbx.Context()) == nil {
		t.Error("a wrong password registered")
	}
	must(t, alice.Unregister(e.pbx.Context()))
}

// TestAYealinkT46GProvisionsOverThePhonesTLS walks a Yealink T46G on its
// last firmware through the phones' own listener as the server sets it up
// (certs.ServerTLSConfig with an ECDSA certificate, as ACME issues it, and
// TLSConfig on top): TLS 1.2 at most, ECDHE suites (the DHE-free firmware
// 28.83.0.136), the User-Agent form the guide shows with its MAC address.
// It fetches the common and the MAC file, registers with what they hold
// and calls. The same phone on firmware 28.83.0.120 offers no ECDHE suite,
// as 3CX documented, and gets no handshake.
func TestAYealinkT46GProvisionsOverThePhonesTLS(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	ca := newTestCA(t, "Server stand-in CA")
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "pbx.example.com"},
		DNSNames: []string{"pbx.example.com"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	must(t, err)
	// The phones connect by address, without a server name: the
	// certificate goes into Certificates, where httptest would put its own
	base := certs.ServerTLSConfig(nil)
	base.GetCertificate = nil
	base.Certificates = []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}
	srv := httptest.NewUnstartedServer(e.srv.Config.Handler)
	srv.TLS = TLSConfig(base)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	e.env.set.BaseURL = srv.URL

	ph := e.env.phone("001565aabb01", "yealink-t46g", "a1")
	url, err := e.env.svc.PhoneURL(e.env.set, ph)
	must(t, err)
	t46g := func(firmware string, suites []uint16) *fakePhone {
		p := e.phone("Yealink SIP-T46G "+firmware+" 00:15:65:aa:bb:01", nil)
		cfg := p.client.Transport.(*http.Transport).TLSClientConfig
		cfg.RootCAs, cfg.MaxVersion, cfg.CipherSuites = ca.pool, tls.VersionTLS12, suites
		return p
	}
	// Before 28.83.0.136: DHE and plain RSA key exchange only (Go has no
	// DHE; the RSA suites stand for the whole list)
	old := t46g("28.83.0.120", []uint16{tls.TLS_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_AES_256_CBC_SHA})
	req, _ := http.NewRequest(http.MethodGet, url+"y000000000028.cfg", nil)
	req.Header.Set("User-Agent", old.ua)
	if resp, err := old.client.Do(req); err == nil {
		resp.Body.Close()
		t.Fatalf("a T46G without ECDHE got an answer: %d", resp.StatusCode)
	}

	yl := t46g("28.83.0.136", []uint16{
		tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256, tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
		tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256, tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
		tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA, tls.TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA,
		tls.TLS_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_AES_256_CBC_SHA,
	})
	if code, _ := yl.fetch(url + "001565aabb01.boot"); code != 404 {
		t.Errorf("a boot file: %d", code)
	}
	code, common := yl.fetch(url + "y000000000028.cfg")
	if code != 200 || !strings.Contains(common, "static.auto_provision.server.url = "+url) {
		t.Fatalf("the common file: %d\n%s", code, common)
	}
	code, mac := yl.fetch(url + "001565aabb01.cfg")
	if code != 200 {
		t.Fatalf("the MAC file: %d", code)
	}
	lines := yealinkLines(t, []byte(mac))
	if _, ok := lines["account.1.codec.opus.enable"]; ok {
		t.Error("the T46G's file names Opus, which its firmware lacks")
	}
	registrar := one(t, lines, "account.1.sip_server.1.address") + ":" + one(t, lines, "account.1.sip_server.1.port")
	alice := e.register(one(t, lines, "account.1.user_name"), one(t, lines, "account.1.password"), registrar)
	e.callBob(alice)
	must(t, alice.Unregister(e.pbx.Context()))
}

func TestFanvilGrandstreamAndAlePhonesProvisionAndRegister(t *testing.T) {
	for _, tc := range []struct {
		vendor, model, ua string
	}{
		{"fanvil", "fanvil-x303", fanvilTestAgent},
		{"grandstream", "grandstream-grp2624", grandstreamTestAgent},
		{"ale", "ale-m5", strings.Replace(aleTestAgent, "00:00:5e:00:53:a1", FormatMAC(macFor("ale")), 1)},
	} {
		t.Run(tc.vendor, func(t *testing.T) {
			t.Parallel()
			e := startE2E(t)
			ph := e.env.phone(macFor(tc.vendor), tc.model, "a1")
			folder, err := e.env.svc.PhoneURL(e.env.set, ph)
			must(t, err)
			d := e.env.svc.Drivers[tc.vendor]
			m := e.env.svc.Catalog.Model(tc.model)
			spec := d.Files(m, ph.MAC)[0]
			fake := e.phone(tc.ua, nil)
			if tc.vendor == "grandstream" {
				macPath, err := e.env.svc.MACURL(e.env.set)
				must(t, err)
				status, body := fake.fetch(macPath + spec.Name)
				if status != http.StatusOK {
					t.Fatalf("Grandstream bootstrap: HTTP %d", status)
				}
				_, params := grandstreamParameters(t, []byte(body))
				if got := one(t, params, "provisioning.config.serverPath"); got != folder {
					t.Fatalf("Grandstream bootstrap pointed to %q", got)
				}
				status, _ = fake.fetch(folder + strings.TrimSuffix(spec.Name, ".xml"))
				if status != http.StatusNotFound {
					t.Fatalf("Grandstream binary probe: HTTP %d", status)
				}
			}
			status, body := fake.fetch(folder + spec.Name)
			if status != http.StatusOK {
				t.Fatalf("%s configuration: HTTP %d", tc.vendor, status)
			}
			var user, password, registrar string
			switch tc.vendor {
			case "fanvil":
				// Fanvil transport is selected on the phone.
				p := fanvilParameters(t, []byte(body))
				user = one(t, p, "SIP1 Register User")
				password = one(t, p, "SIP1 Register Pswd")
				registrar = net.JoinHostPort(one(t, p, "SIP1 Register Addr"), one(t, p, "SIP1 Register Port"))
			case "ale":
				p, _ := aleSettings(t, []byte(body))
				user = p["SIPGroup1AuthenticationName"]
				password = p["SIPGroup1AuthenticationPassword"]
				registrar = net.JoinHostPort(p["SIPServer1Address"], p["SIPServer1Port"])
				if got := p["SIPGroup1TransportMode"]; got != "0" {
					t.Fatalf("ALE transport: %s", got)
				}
			case "grandstream":
				_, p := grandstreamParameters(t, []byte(body))
				user = one(t, p, "account.1.sip.subscriber.userid")
				password = one(t, p, "account.1.sip.subscriber.password")
				registrar = one(t, p, "account.1.sip.server.1.address")
				if got := one(t, p, "account.1.sip.transport"); got != "UDP" {
					t.Fatalf("Grandstream transport: %s", got)
				}
			}
			alice := e.register(user, password, registrar)
			e.callBob(alice)
			must(t, alice.Unregister(e.pbx.Context()))
		})
	}
}
