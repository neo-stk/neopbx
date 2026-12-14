//go:build calls

package dbstore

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
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// With the tag "calls" the package's tests run in the sandbox (package
// calls/sandbox), and the test below provisions a phone from the database
// through the phones' own listener and registers it to a real Asterisk:
//
//	go test -tags calls ./provisioning/dbstore/
func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }

// cli sends NOTIFYs and reads contacts through the test Asterisk's
// console, as the server does through its control socket.
type cli struct{ pbx *calls.PBX }

func (c cli) Notify(ctx context.Context, notifyType, endpoint string) error {
	out, err := c.pbx.Asterisk.CLI(ctx, "pjsip send notify "+notifyType+" endpoint "+endpoint)
	if err != nil {
		return err
	}
	if !strings.Contains(out, "Sending NOTIFY") || strings.Contains(out, "Unable") {
		return fmt.Errorf("pjsip send notify: %s", out)
	}
	return nil
}

func (c cli) ContactHosts(ctx context.Context, endpoint string) ([]string, error) {
	out, err := c.pbx.Asterisk.CLI(ctx, "pjsip show aor "+endpoint)
	if err != nil {
		return nil, err
	}
	return pbx.ParseContactHosts(out), nil
}

// testCA stands in for Snom's authority: it signs device certificates
// with a MAC address in the common name, as Snom does for its phones.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newTestCA(t *testing.T) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Vendor stand-in CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	must(t, err)
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &testCA{cert: cert, key: key, pool: pool}
}

func (ca *testCA) device(t *testing.T, cn string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	must(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// localIP is the test container's address towards Asterisk: the phones'
// listener serves there, so requests do not come from the loopback
// address, which the handler takes for a proxy on the same machine.
func localIP(t *testing.T, asterisk string) string {
	t.Helper()
	c, err := net.Dial("udp", net.JoinHostPort(asterisk, "5060"))
	must(t, err)
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

type fakePhone struct {
	t      *testing.T
	ua     string
	client *http.Client
}

func newPhone(t *testing.T, ua string, roots *x509.CertPool, cert *tls.Certificate) *fakePhone {
	cfg := &tls.Config{RootCAs: roots, ServerName: "pbx.example.com", MinVersion: tls.VersionTLS12}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	return &fakePhone{t: t, ua: ua, client: &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{TLSClientConfig: cfg}}}
}

func (p *fakePhone) fetch(url string) (int, string) {
	p.t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	must(p.t, err)
	req.Header.Set("User-Agent", p.ua)
	resp, err := p.client.Do(req)
	must(p.t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func snomSetting(t *testing.T, body, name string) string {
	t.Helper()
	m := regexp.MustCompile(`<` + name + `(?: [^>]*)?>([^<]*)</` + name + `>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the file has no %s:\n%s", name, body)
	}
	return m[1]
}

// TestASnomPhoneProvisionsFromTheDatabaseThroughThePhonesListener walks a
// factory-new Snom D385 with its device certificate through the phones'
// own HTTPS listener: the MAC path, its own file with the device's SIP
// password from the database, registration and a call with audio both
// ways, a resync that opens a short window for its registered address and
// a fetch after the NOTIFY. A certificate for another MAC address, and no
// certificate under the rule "require", are refused over the same TLS.
func TestASnomPhoneProvisionsFromTheDatabaseThroughThePhonesListener(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	callStore, err := calling.New(db, testSecret)
	must(t, err)
	phones, err := New(db, callStore, testSecret)
	must(t, err)
	dept, err := access.DefaultDepartment(ctx, db)
	must(t, err)
	var devID int64
	var password string
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		ext, err := callStore.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Alice Example", Enabled: true})
		if err != nil {
			return err
		}
		devID, password, err = callStore.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true})
		return err
	}))
	dev := strconv.FormatInt(devID, 10)
	// Asterisk gets the device with the store's id and password, as the
	// server's configuration writer gives it
	p := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: dev, Offline: true, Password: password}}},
		{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
	}})

	ca := newTestCA(t)
	set := prov.DefaultSettings()
	svc, err := prov.NewService(phones, prov.NewTokens(testSecret), func(context.Context) (prov.Settings, error) { return set, nil })
	must(t, err)
	svc.Catalog.Vendor("snom").UseClientCA(ca.pool)
	svc.Notifier, svc.Contacts = cli{p}, cli{p}

	// The phones' listener with the server's certificate
	bundle, err := certs.SelfSigned("pbx.example.com", time.Now())
	must(t, err)
	serverCert, err := tls.X509KeyPair(bundle.CertPEM, bundle.KeyPEM)
	must(t, err)
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(bundle.CertPEM)
	mux := http.NewServeMux()
	serve := func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		svc.ServePhone(w, r, prov.RequestOf(r, host, r.TLS != nil))
	}
	mux.HandleFunc("GET /provisioning/{id}/{token}/{file}", serve)
	mux.HandleFunc("GET /provisioning/mac/{file}", serve)
	ip := localIP(t, p.Asterisk.IP)
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	must(t, err)
	srv := prov.PhoneServer(mux, &tls.Config{Certificates: []tls.Certificate{serverCert}}, nil)
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })

	set.BaseURL = "https://" + ln.Addr().String()
	set.SIPHost = p.Asterisk.IP
	set.Transport, set.SRTP = prov.TransportUDP, prov.SRTPOff
	set.Codecs = []string{prov.CodecPCMU, prov.CodecPCMA}

	now := time.Now().UTC()
	ph, err := phones.CreatePhone(ctx, prov.Phone{MAC: "000413aabb01", Model: "snom-d385", DeviceID: dev, AdminPassword: "phone-admin-pw",
		CreatedAt: now, UpdatedAt: now, WindowUntil: now.Add(time.Hour)})
	must(t, err)

	cert := ca.device(t, "000413AABB01")
	ua := "Mozilla/4.0 (compatible; snomD385-SIP 10.1.159.12 1.1.5 000413AABB01 SXM:0 UXM:0 UXMC:0)"
	snom := newPhone(t, ua, roots, &cert)
	macPath, err := svc.MACURL(set)
	must(t, err)
	if code, _ := snom.fetch(macPath + "snomD385.htm"); code != 200 {
		t.Fatalf("snomD385.htm: %d", code)
	}
	code, body := snom.fetch(macPath + "snomD385-000413AABB01.htm")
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
	own := files.Files[0].URL
	code, body = snom.fetch(own)
	if code != 200 {
		t.Fatalf("the phone's own file: %d\n%s", code, body)
	}
	user, pass := snomSetting(t, body, "user_name"), snomSetting(t, body, "user_pass")
	if user != "dev-"+dev || pass != password {
		t.Fatalf("the file holds %s with another password than the database's device", user)
	}
	hostport, _, _ := strings.Cut(snomSetting(t, body, "user_outbound"), ";transport=")
	alice := p.Farm.Phone(user, phonefarm.Password(pass), phonefarm.DisplayName("Alice Example"),
		phonefarm.Configure(func(c *phonefarm.Config) { c.Registrar = hostport }))
	must(t, alice.Register(p.Context()))
	bob := p.Phone("b1")
	out, err := alice.Dial(p.Context(), "202")
	must(t, err)
	in, err := bob.WaitCall(p.Context())
	must(t, err)
	must(t, in.Answer(p.Context()))
	must(t, out.WaitAnswered(p.Context()))
	must(t, out.HearsOnly(p.Context(), bob.Tone()))
	must(t, in.HearsOnly(p.Context(), alice.Tone()))
	must(t, out.Hangup(p.Context()))
	must(t, in.WaitEnded(p.Context()))

	log, _, err := phones.Fetches(ctx, prov.FetchFilter{AllDepartments: true, PhoneID: ph.ID}, 1, 0)
	must(t, err)
	if len(log) != 1 || log[0].Certificate != prov.CertVerified || log[0].Reason != prov.ReasonConfig || !log[0].Secure {
		t.Fatalf("the fetch log in the database: %+v", log)
	}

	// The add's window is over; a resync opens a short one for the
	// address the phone is registered from, and the NOTIFY makes it fetch
	must(t, phones.SetWindow(ctx, ph.ID, time.Time{}, ""))
	cur, err := phones.Phone(ctx, ph.ID)
	must(t, err)
	res, err := svc.ResyncPhone(ctx, cur, false)
	must(t, err)
	if !res.WindowOpened || res.WindowAddress != ip {
		t.Fatalf("the resync's window: %+v, the phone is at %s", res, ip)
	}
	note, err := alice.WaitNotification(p.Context(), func(n phonefarm.Notification) bool { return n.Event == "check-sync" })
	must(t, err)
	if note.EventHeader != "check-sync;reboot=false" {
		t.Errorf("the resync NOTIFY says %q", note.EventHeader)
	}
	if code, _ := snom.fetch(own); code != 200 {
		t.Errorf("the fetch after check-sync: %d", code)
	}

	// Another phone's certificate is refused, and under "require" a phone
	// without one too
	other := ca.device(t, "000413AABB02")
	if code, _ := newPhone(t, ua, roots, &other).fetch(own); code != 404 {
		t.Errorf("a certificate of another MAC: %d", code)
	}
	without := newPhone(t, ua, roots, nil)
	if code, _ := without.fetch(own); code != 404 {
		t.Fatalf("no certificate before the reset: %d", code)
	}
	current, err := phones.Phone(ctx, ph.ID)
	must(t, err)
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		return ResetCertificate(ctx, tx, &current, time.Now())
	}))
	set.ClientCertificates = prov.CertificatesRequire
	if code, _ := newPhone(t, ua, roots, nil).fetch(own); code != 404 {
		t.Errorf("no certificate under require: %d", code)
	}
	set.ClientCertificates = prov.CertificatesVerify
	if code, _ := without.fetch(own); code != 200 {
		t.Fatalf("no certificate after the reset: %d", code)
	}
	if code, _ := snom.fetch(own); code != 200 {
		t.Fatalf("new certified fetch: %d", code)
	}
	if code, _ := without.fetch(own); code != 404 {
		t.Errorf("no certificate after a new certified fetch: %d", code)
	}
	reasons := map[string]bool{}
	all, _, err := phones.Fetches(ctx, prov.FetchFilter{AllDepartments: true, PhoneID: ph.ID}, 10, 0)
	must(t, err)
	for _, f := range all {
		reasons[f.Reason] = true
	}
	if !reasons[prov.ReasonCertInvalid] || !reasons[prov.ReasonCertRequired] {
		t.Errorf("the fetch log lacks the refusals: %v", reasons)
	}
	must(t, alice.Unregister(p.Context()))
}
