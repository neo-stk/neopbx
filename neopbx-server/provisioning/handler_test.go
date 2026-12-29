package provisioning

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *testClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type testEnv struct {
	t      *testing.T
	svc    *Service
	store  *MemoryStore
	clock  *testClock
	set    Settings
	audits []AuditEvent
}

const (
	yealinkUAStr = "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01"
	snomUAStr    = "Mozilla/4.0 (compatible; snomD385-SIP 10.1.159.12 1.1.5-dev 000413AABB01 SXM:0 UXM:0 UXMC:0)"
)

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	e := &testEnv{t: t, store: NewMemoryStore(), clock: &testClock{t: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}}
	e.set = DefaultSettings()
	e.set.BaseURL = "https://pbx.example.com"
	e.set.TimeZone = "Europe/Berlin"
	svc, err := NewService(e.store, NewTokens("test-secret"), func(context.Context) (Settings, error) { return e.set, nil })
	if err != nil {
		t.Fatal(err)
	}
	svc.Now = e.clock.Now
	svc.Guard.Now = e.clock.Now
	svc.Audit = func(_ context.Context, a AuditEvent) { e.audits = append(e.audits, a) }
	e.svc = svc
	e.store.AddDevice(Device{ID: "17", DepartmentID: 1, Username: "dev-17", Password: "sip-pass-17", Name: "Anna Fischer", Extension: "201", Enabled: true})
	e.store.AddDevice(Device{ID: "18", DepartmentID: 2, Username: "dev-18", Password: "sip-pass-18", Name: "Ben", Extension: "202", Enabled: true})
	return e
}

func (e *testEnv) phone(mac, model, device string) Phone {
	e.t.Helper()
	ph := Phone{MAC: mac, Model: model, DeviceID: device, AdminPassword: "phone-admin-pw"}
	e.svc.OpenWindow(e.set, &ph)
	ph, err := e.store.CreatePhone(context.Background(), ph)
	if err != nil {
		e.t.Fatal(err)
	}
	return ph
}

func (e *testEnv) reload(id string) Phone {
	ph, err := e.store.Phone(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return ph
}

type result struct {
	status int
	body   string
	header http.Header
}

func (e *testEnv) get(req PhoneRequest) result {
	e.t.Helper()
	if req.Address == "" {
		req.Address = "192.0.2.10"
	}
	r := httptest.NewRequest(http.MethodGet, "/provisioning/x", nil)
	w := httptest.NewRecorder()
	e.svc.ServePhone(w, r, req)
	return result{status: w.Code, body: w.Body.String(), header: w.Header()}
}

func (e *testEnv) own(ph Phone, file, ua string) PhoneRequest {
	return PhoneRequest{PhoneID: ph.ID, Token: e.svc.Tokens.For(ph.ID, ph.TokenGeneration), File: file, Secure: true, UserAgent: ua}
}

func (e *testEnv) lastFetch() Fetch {
	e.t.Helper()
	f, _, _ := e.store.Fetches(context.Background(), FetchFilter{AllDepartments: true}, 1, 0)
	if len(f) == 0 {
		e.t.Fatal("no fetch was logged")
	}
	return f[0]
}

func TestAPhoneGetsItsFilesInTheVendorsOrder(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	common := e.get(e.own(ph, "y000000000096.cfg", yealinkUAStr))
	if common.status != 200 || !strings.Contains(common.body, "static.auto_provision.server.url = https://pbx.example.com/provisioning/") {
		t.Fatalf("common file: %d\n%s", common.status, common.body)
	}
	if strings.Contains(common.body, "sip-pass-17") {
		t.Error("the common file holds the SIP password")
	}
	mac := e.get(e.own(ph, "001565aabb01.cfg", yealinkUAStr))
	if mac.status != 200 || !strings.Contains(mac.body, "account.1.password = sip-pass-17") || !strings.Contains(mac.body, "account.1.user_name = dev-17") {
		t.Fatalf("MAC file: %d\n%s", mac.status, mac.body)
	}
	if mac.header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control %q", mac.header.Get("Cache-Control"))
	}
	f := e.lastFetch()
	if f.Result != "served" || f.Reason != ReasonConfig || f.PhoneID != ph.ID || f.DepartmentID != 1 || f.File != "001565aabb01.cfg" {
		t.Errorf("the fetch log says %+v", f)
	}
	got := e.reload(ph.ID)
	if len(got.KnownAddresses) != 1 || got.KnownAddresses[0] != "192.0.2.10" || got.LastFetch == nil || got.LastFetch.Firmware != "96.86.0.100" {
		t.Errorf("the phone remembers %v and %+v", got.KnownAddresses, got.LastFetch)
	}
	if len(e.audits) != 2 || e.audits[1].Action != "phone.config_fetched" || e.audits[1].PhoneID != ph.ID {
		t.Errorf("audits: %+v", e.audits)
	}
}

// TestRefusalsLookAlike: an unknown phone, a wrong token, a wrong MAC, a
// wrong model and a closed window get the same answer, byte for byte.
func TestRefusalsLookAlike(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	other := e.phone("001565aabb02", "yealink-t54w", "18")
	right := e.own(ph, "001565aabb01.cfg", yealinkUAStr)
	cases := map[string]PhoneRequest{}
	r := right
	r.PhoneID = "999"
	cases["unknown phone"] = r
	r = right
	r.Token = e.svc.Tokens.For(other.ID, 0)
	cases["another phone's token"] = r
	r = right
	r.Token = right.Token[:42] + "A"
	cases["wrong token"] = r
	r = right
	r.UserAgent = "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:02"
	cases["another MAC in the user agent"] = r
	r = right
	r.UserAgent = "Yealink SIP-T31G 124.86.0.40"
	cases["another model"] = r
	r = right
	r.UserAgent = snomUAStr
	cases["another vendor"] = r
	r = right
	r.UserAgent = "curl/8.0"
	cases["no phone"] = r
	r = right
	r.Secure = false
	cases["plain HTTP"] = r
	var first *result
	for name, req := range cases {
		got := e.get(req)
		if got.status != http.StatusNotFound {
			t.Errorf("%s: %d\n%s", name, got.status, got.body)
			continue
		}
		if first == nil {
			first = &got
		} else if got.body != first.body || got.header.Get("Content-Type") != first.header.Get("Content-Type") {
			t.Errorf("%s answers %q, others %q", name, got.body, first.body)
		}
		if strings.Contains(got.body, "sip-pass") {
			t.Errorf("%s leaked the password", name)
		}
	}
	if got := e.get(right); got.status != 200 {
		t.Errorf("the right request after the refusals: %d", got.status)
	}
}

func TestTheFirstContactRules(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	req := e.own(ph, "001565aabb01.cfg", yealinkUAStr)
	if got := e.get(req); got.status != 200 {
		t.Fatalf("inside the window: %d", got.status)
	}
	e.clock.Add(25 * time.Hour)
	if got := e.get(req); got.status != 200 {
		t.Errorf("after the window, from the known address: %d", got.status)
	}
	req.Address = "198.51.100.7"
	if got := e.get(req); got.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Errorf("after the window, from a new address: %d, %s", got.status, e.lastFetch().Reason)
	}
	e.set.FirstContact = FirstContactOpen
	if got := e.get(req); got.status != 200 {
		t.Errorf("with first contact open: %d", got.status)
	}
	// The MAC path keeps the window rule whatever the setting says
	boot := PhoneRequest{File: "001565aabb01.cfg", Secure: true, UserAgent: yealinkUAStr, Address: "203.0.113.9"}
	if got := e.get(boot); got.status != 404 {
		t.Errorf("MAC path after the window from a new address: %d", got.status)
	}
	cur := e.reload(ph.ID)
	e.svc.OpenWindow(e.set, &cur)
	if err := e.store.UpdatePhone(context.Background(), cur); err != nil {
		t.Fatal(err)
	}
	got := e.get(boot)
	if got.status != 200 || !strings.Contains(got.body, "static.auto_provision.server.url = "+mustURL(t, e, cur)) {
		t.Errorf("MAC path with the window open: %d\n%s", got.status, got.body)
	}
	if strings.Contains(got.body, "sip-pass") {
		t.Error("the bootstrap file holds the password")
	}
}

func mustURL(t *testing.T, e *testEnv, ph Phone) string {
	u, err := e.svc.PhoneURL(e.set, ph)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestTheMACPath(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("000413aabb01", "snom-d385", "17")
	// The placeholder is the same for everyone and needs no HTTPS
	if got := e.get(PhoneRequest{File: "snomD385.htm", UserAgent: snomUAStr}); got.status != 200 || strings.Contains(got.body, "provisioning/") {
		t.Errorf("placeholder: %d\n%s", got.status, got.body)
	}
	got := e.get(PhoneRequest{File: "snomD385-000413AABB01.htm", Secure: true, UserAgent: snomUAStr})
	want := strings.ReplaceAll(mustURL(t, e, ph), "{mac}", "000413AABB01")
	if got.status != 200 || !strings.Contains(got.body, `<file url="`+want+`"/>`) {
		t.Fatalf("bootstrap: %d, want %s\n%s", got.status, want, got.body)
	}
	for name, req := range map[string]PhoneRequest{
		"unknown MAC":         {File: "snomD385-000413AABB99.htm", Secure: true, UserAgent: strings.Replace(snomUAStr, "000413AABB01", "000413AABB99", 1)},
		"another phone type":  {File: "snomD735-000413AABB01.htm", Secure: true, UserAgent: snomUAStr},
		"plain HTTP":          {File: "snomD385-000413AABB01.htm", UserAgent: snomUAStr},
		"MAC not in the name": {File: "000413aabb01.cfg", Secure: true, UserAgent: yealinkUAStr},
	} {
		if got := e.get(req); got.status != 404 {
			t.Errorf("%s: %d\n%s", name, got.status, got.body)
		}
	}
	// The phone's own file follows
	own := e.get(e.own(ph, "snom-000413AABB01.xml", snomUAStr))
	if own.status != 200 || !strings.Contains(own.body, `<user_pass idx="1" perm="R">sip-pass-17</user_pass>`) {
		t.Errorf("own file: %d\n%s", own.status, own.body)
	}
}

func TestAProbedFileIsNoFailure(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Guard.MaxFailures = 3
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	for i := 0; i < 5; i++ {
		if got := e.get(e.own(ph, "001565aabb01.boot", yealinkUAStr)); got.status != 404 {
			t.Fatalf("a boot file: %d", got.status)
		}
	}
	if got := e.get(e.own(ph, "001565aabb01.cfg", yealinkUAStr)); got.status != 200 {
		t.Errorf("after five probes of the boot file: %d", got.status)
	}
}

func TestTooManyRefusalsLockAnAddressOut(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	right := e.own(ph, "001565aabb01.cfg", yealinkUAStr)
	wrong := right
	wrong.Token = "x"
	for i := 0; i < 30; i++ {
		e.get(wrong)
	}
	if got := e.get(right); got.status != 404 || e.lastFetch().Reason != ReasonLocked {
		t.Fatalf("the right request from a locked address: %d, %s", got.status, e.lastFetch().Reason)
	}
	locked := 0
	for _, a := range e.audits {
		if a.Action == "provisioning.address_locked" {
			locked++
		}
	}
	if locked != 1 {
		t.Errorf("%d lockout entries in the audit log, want 1", locked)
	}
	other := right
	other.Address = "192.0.2.11"
	if got := e.get(other); got.status != 200 {
		t.Errorf("another address: %d", got.status)
	}
	e.clock.Add(31 * time.Minute)
	if got := e.get(right); got.status != 200 {
		t.Errorf("after the lockout: %d", got.status)
	}
}

func TestTheRequestLimit(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Guard.MaxRequests = 3
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	req := e.own(ph, "001565aabb01.cfg", yealinkUAStr)
	for i := 0; i < 3; i++ {
		if got := e.get(req); got.status != 200 {
			t.Fatalf("request %d: %d", i+1, got.status)
		}
	}
	got := e.get(req)
	if got.status != 429 || got.header.Get("Retry-After") == "" {
		t.Errorf("the fourth request: %d, Retry-After %q", got.status, got.header.Get("Retry-After"))
	}
}

func TestUnknownPhonesStayOutOfTheAuditLog(t *testing.T) {
	e := newTestEnv(t)
	e.get(PhoneRequest{PhoneID: "42", Token: "nope", File: "001565aabb01.cfg", Secure: true, UserAgent: yealinkUAStr})
	e.get(PhoneRequest{File: "001565aabb77.cfg", Secure: true, UserAgent: yealinkUAStr})
	if len(e.audits) != 0 {
		t.Errorf("audits: %+v", e.audits)
	}
	if f := e.lastFetch(); f.Result != "refused" || f.Reason != ReasonUnknownPhone || f.MAC != "001565aabb77" {
		t.Errorf("the fetch log says %+v", f)
	}
}

func TestTheFirmwareRule(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	ph.Settings.Firmware = &FirmwareSet{URL: "https://pbx.example.com/fw/t54w.rom", Version: "96.86.0.100"}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	req := e.own(ph, "y000000000096.cfg", "Yealink SIP-T54W 96.86.0.90 00:15:65:aa:bb:01")
	if got := e.get(req); !strings.Contains(got.body, "static.firmware.url = https://pbx.example.com/fw/t54w.rom") {
		t.Errorf("a phone on 96.86.0.90 gets no firmware:\n%s", got.body)
	}
	req.UserAgent = yealinkUAStr
	e.get(req)
	if got := e.get(req); strings.Contains(got.body, "static.firmware.url") {
		t.Errorf("a phone on the version gets the image again")
	}
}

// The rule goes by the version a request names: a Snom that replaces one on the
// wanted version, or went back to an older one itself, is told of the image
// with its first file.
func TestAnOlderPhoneGetsTheFirmwareAtOnce(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("000413aabb01", "snom-d385", "17")
	ph.Settings.Firmware = &FirmwareSet{URL: "https://pbx.example.com/fw/d385.bin", Version: "10.1.159.12"}
	if err := e.store.UpdatePhone(t.Context(), ph); err != nil {
		t.Fatal(err)
	}
	asks := func(ph Phone, ua string) bool {
		t.Helper()
		m := e.svc.Catalog.Model(ph.Model)
		got := e.get(e.own(ph, e.svc.Drivers[m.VendorID].Files(m, ph.MAC)[0].Name, ua))
		if got.status != 200 {
			t.Fatalf("status %d: %+v", got.status, e.lastFetch())
		}
		return strings.Contains(got.body, "d385.bin")
	}
	older := strings.Replace(snomUAStr, "10.1.159.12", "10.1.141.13", 1)
	if asks(ph, snomUAStr) {
		t.Error("a phone on the version gets the image")
	}
	if !asks(e.reload(ph.ID), older) {
		t.Error("the same phone on an older version gets no image")
	}
	if asks(e.reload(ph.ID), snomUAStr) {
		t.Error("a phone that just updated gets the image again")
	}
	ph = e.reload(ph.ID)
	ph.MAC = "000413aabb02"
	if err := e.store.UpdatePhone(t.Context(), ph); err != nil {
		t.Fatal(err)
	}
	if ph = e.reload(ph.ID); ph.LastFetch != nil {
		t.Errorf("a phone with another MAC address has fetched already: %+v", ph.LastFetch)
	}
	if !asks(ph, strings.Replace(older, "000413AABB01", "000413AABB02", 1)) {
		t.Error("the replacement gets no image")
	}
}

// The addresses the old phone fetched from do not vouch for the one that took
// its place: it needs a window a person opened, once, and is not counted
// against its office's address until then.
func TestAReplacedPhoneNeedsAWindow(t *testing.T) {
	for _, first := range []string{FirstContactWindow, FirstContactOpen} {
		t.Run(first, func(t *testing.T) { replacedPhone(t, first) })
	}
}

// Behind a proxy, where no window opens, an open first contact lets the phone
// that took another's place in like a new one, once: then it is known.
func TestAReplacedPhoneBehindAProxy(t *testing.T) {
	e := newTestEnv(t)
	e.set.FirstContact = FirstContactOpen
	ph := e.phone("000413aabb01", "snom-d385", "17")
	m := e.svc.Catalog.Model(ph.Model)
	get := func(ua string) int {
		t.Helper()
		ph := e.reload(ph.ID)
		req := e.own(ph, e.svc.Drivers[m.VendorID].Files(m, ph.MAC)[0].Name, ua)
		req.Proxied = true
		return e.get(req).status
	}
	if status := get(snomUAStr); status != 200 {
		t.Fatalf("the first phone: %d %+v", status, e.lastFetch())
	}
	next := e.reload(ph.ID)
	next.MAC = "000413aabb02"
	if err := e.store.UpdatePhone(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	ua := strings.Replace(snomUAStr, "000413AABB01", "000413AABB02", 1)
	if status := get(ua); status != 200 || !e.lastFetch().IdentityChanged {
		t.Fatalf("the replacement: %d %+v", status, e.lastFetch())
	}
	if status := get(strings.Replace(ua, "10.1.159.12", "8.9.3.80", 1)); status != 404 || e.lastFetch().Reason != ReasonIdentity {
		t.Fatalf("something else after it: %d %+v", status, e.lastFetch())
	}
}

func replacedPhone(t *testing.T, first string) {
	e := newTestEnv(t)
	e.set.FirstContact = first
	ph := e.phone("000413aabb01", "snom-d385", "17")
	m := e.svc.Catalog.Model(ph.Model)
	get := func(mac string) (int, Fetch) {
		t.Helper()
		ph := e.reload(ph.ID)
		req := e.own(ph, e.svc.Drivers[m.VendorID].Files(m, ph.MAC)[0].Name, strings.Replace(snomUAStr, "000413AABB01", mac, 1))
		return e.get(req).status, e.lastFetch()
	}
	if status, f := get("000413AABB01"); status != 200 {
		t.Fatalf("the first phone: %d %+v", status, f)
	}
	e.clock.Add(48 * time.Hour)
	if status, f := get("000413AABB01"); status != 200 {
		t.Fatalf("the first phone from its known address: %d %+v", status, f)
	}
	next := e.reload(ph.ID)
	next.MAC = "000413aabb02"
	if err := e.store.UpdatePhone(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	for range 30 {
		if status, f := get("000413AABB02"); status != 404 || f.Reason != ReasonIdentity {
			t.Fatalf("the replacement without a window: %d %+v", status, f)
		}
		e.clock.Add(time.Minute)
	}
	next = e.reload(ph.ID)
	e.svc.OpenWindow(e.set, &next)
	if err := e.store.UpdatePhone(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	for _, wait := range []time.Duration{0, 48 * time.Hour} {
		e.clock.Add(wait)
		if status, f := get("000413AABB02"); status != 200 {
			t.Fatalf("the replacement after %s: %d %+v", wait, status, f)
		}
	}
}

// testCA is a certificate authority standing in for a vendor's.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newTestCA(t *testing.T, name string) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &testCA{cert: cert, key: key, pool: pool}
}

// device makes a device certificate with cn as the common name.
func (ca *testCA) device(t *testing.T, cn string) tls.Certificate {
	t.Helper()
	return ca.deviceBetween(t, cn, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
}

// deviceBetween is device with the days of the certificate.
func (ca *testCA) deviceBetween(t *testing.T, cn string, from, until time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: from, NotAfter: until,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

func stateWith(c tls.Certificate) *tls.ConnectionState {
	return &tls.ConnectionState{PeerCertificates: []*x509.Certificate{c.Leaf}}
}

func TestDeviceCertificates(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Now = time.Now
	e.svc.Guard.Now = time.Now
	vendorCA := newTestCA(t, "Snom stand-in CA")
	e.svc.Catalog.Vendor("snom").UseClientCA(vendorCA.cert)
	ph := e.phone("000413aabb01", "snom-d385", "17")
	ph.WindowUntil = time.Time{}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	req := e.own(ph, "snom-000413AABB01.xml", snomUAStr)
	// The window is closed and the address unknown: only a valid
	// certificate lets the phone in
	if got := e.get(req); got.status != 404 {
		t.Fatalf("without a certificate after the window: %d", got.status)
	}
	req.TLS = stateWith(vendorCA.device(t, "000413AABB01"))
	if got := e.get(req); got.status != 200 || e.lastFetch().Certificate != CertVerified {
		t.Errorf("with the phone's certificate: %d, %s", got.status, e.lastFetch().Certificate)
	}
	req.TLS = stateWith(vendorCA.device(t, "000413AABB02"))
	if got := e.get(req); got.status != 404 || e.lastFetch().Reason != ReasonCertInvalid {
		t.Errorf("with another phone's certificate: %d, %s", got.status, e.lastFetch().Reason)
	}
	req.TLS = stateWith(newTestCA(t, "Other CA").device(t, "000413AABB01"))
	if got := e.get(req); got.status != 404 || e.lastFetch().Reason != ReasonCertRequired || e.lastFetch().Certificate != CertUnknown {
		t.Errorf("with a certificate of another authority: %d, %+v", got.status, e.lastFetch())
	}
	// require: the window does not help a phone without a certificate
	e.set.ClientCertificates = CertificatesRequire
	cur := e.reload(ph.ID)
	e.svc.OpenWindow(e.set, &cur)
	_ = e.store.UpdatePhone(context.Background(), cur)
	req.TLS = nil
	if got := e.get(req); got.status != 404 || e.lastFetch().Reason != ReasonCertRequired {
		t.Errorf("require without a certificate: %d, %s", got.status, e.lastFetch().Reason)
	}
	// A vendor without a known authority is not held to require
	y := e.phone("001565aabb01", "yealink-t54w", "18")
	if got := e.get(e.own(y, "001565aabb01.cfg", yealinkUAStr)); got.status != 200 {
		t.Errorf("a Yealink phone under require: %d", got.status)
	}
}

func TestTheSnomAuthorityIsShippedAndChains(t *testing.T) {
	c, _ := testDrivers(t)
	v := c.Vendor("snom")
	if !v.HasClientCA() {
		t.Fatal("the Snom authority did not load")
	}
	if c.Vendor("yealink").HasClientCA() {
		t.Error("Yealink documents no authority, but one loaded")
	}
}

// rotatingStore rotates a phone's URL while a fetch of it is being
// answered, as an admin would at the same moment.
type rotatingStore struct {
	*MemoryStore
	rotate string
}

func (s *rotatingStore) Device(ctx context.Context, id string) (Device, error) {
	if s.rotate != "" {
		ph, err := s.MemoryStore.Phone(ctx, s.rotate)
		if err != nil {
			return Device{}, err
		}
		ph.TokenGeneration++
		ph.DeviceID = "18"
		if err := s.MemoryStore.UpdatePhone(ctx, ph); err != nil {
			return Device{}, err
		}
		s.rotate = ""
	}
	return s.MemoryStore.Device(ctx, id)
}

// TestAFetchKeepsWhatAnAdminChangedMeanwhile: the fetch writes only what
// the phone showed, so a new URL or another device stays in place.
func TestAFetchKeepsWhatAnAdminChangedMeanwhile(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	rs := &rotatingStore{MemoryStore: e.store, rotate: ph.ID}
	e.svc.Store = rs
	if got := e.get(e.own(ph, "001565aabb01.cfg", yealinkUAStr)); got.status != 200 {
		t.Fatalf("fetch: %d", got.status)
	}
	got := e.reload(ph.ID)
	if got.TokenGeneration != 1 || got.DeviceID != "18" {
		t.Errorf("the fetch put back the old URL or device: generation %d, device %s", got.TokenGeneration, got.DeviceID)
	}
	if got.LastFetch == nil || len(got.KnownAddresses) != 1 {
		t.Errorf("the fetch was not remembered: %v %+v", got.KnownAddresses, got.LastFetch)
	}
	if e.get(e.own(ph, "001565aabb01.cfg", yealinkUAStr)).status != 404 {
		t.Error("the old URL still opens the files")
	}
}

// TestABlockedAddressCannotFloodTheFetchLog: once an address is locked out
// or over its limit, its further requests add no lines, so a scanner
// cannot fill the store or push the phones' lines out.
func TestABlockedAddressCannotFloodTheFetchLog(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Guard.MaxRequests = 5
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	req := e.own(ph, "001565aabb01.cfg", yealinkUAStr)
	for i := 0; i < 50; i++ {
		e.get(req)
	}
	count := func(reason string) int {
		all, _, _ := e.store.Fetches(context.Background(), FetchFilter{AllDepartments: true}, 1000, 0)
		n := 0
		for _, f := range all {
			if f.Reason == reason {
				n++
			}
		}
		return n
	}
	if n := count(ReasonRateLimited); n != 1 {
		t.Errorf("%d lines for a rate-limited address, want 1", n)
	}
	e.clock.Add(time.Minute)
	e.svc.Guard.MaxRequests = 1000
	wrong := req
	wrong.Token = "x"
	for i := 0; i < 80; i++ {
		e.get(wrong)
	}
	if n := count(ReasonLocked); n != 1 {
		t.Errorf("%d lines for a locked address, want 1", n)
	}
	// The next lockout writes its line again
	e.clock.Add(31 * time.Minute)
	for i := 0; i < 40; i++ {
		e.get(wrong)
	}
	if n := count(ReasonLocked); n != 2 {
		t.Errorf("%d lines after the second lockout, want 2", n)
	}
}

// Every request is in the fetch log, whatever its header and file name
// hold: what is not text is left out.
func TestTheFetchLogHoldsTextOnly(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	long := yealinkUAStr + strings.Repeat(" ", 255-len(yealinkUAStr))
	for _, agent := range []string{yealinkUAStr + "\xff\x00", long + "ü"} {
		if got := e.get(e.own(ph, "001565aabb01.cfg", agent)); got.status != 200 {
			t.Fatalf("the phone's file: %d", got.status)
		}
		if f, last := e.lastFetch(), e.reload(ph.ID).LastFetch; !strings.HasPrefix(agent, f.UserAgent) || !strings.HasPrefix(agent, last.UserAgent) ||
			!strings.HasPrefix(f.UserAgent, yealinkUAStr) || !utf8.ValidString(f.UserAgent+last.UserAgent) || strings.Contains(f.UserAgent+last.UserAgent, "\x00") {
			t.Errorf("the fetch log says %q, the phone %q", f.UserAgent, last.UserAgent)
		}
	}
	e.get(e.own(ph, "a\xff\x00b.cfg", yealinkUAStr))
	if f := e.lastFetch(); f.File != "ab.cfg" || f.Result != "refused" {
		t.Errorf("the fetch log says %q", f.File)
	}
}

// A phone whose header is not all text stays the same phone after its
// window, also when an older version stored the header as it came.
func TestAPhoneIsKnownAgainByTheTextOfItsHeader(t *testing.T) {
	for _, agent := range []string{yealinkUAStr + " B\xfcro", yealinkUAStr + strings.Repeat(" x", 200)} {
		e := newTestEnv(t)
		req := e.own(e.phone("001565aabb01", "yealink-t54w", "17"), "001565aabb01.cfg", agent)
		if got := e.get(req); got.status != 200 {
			t.Fatalf("in the window: %d", got.status)
		}
		e.clock.Add(25 * time.Hour)
		if got := e.get(req); got.status != 200 {
			t.Errorf("after the window: %d (%s)", got.status, e.lastFetch().Reason)
		}
		ph := e.reload(req.PhoneID)
		ph.LastFetch.UserAgent = agent[:min(len(agent), 256)]
		if err := e.store.UpdatePhone(t.Context(), ph); err != nil {
			t.Fatal(err)
		}
		if got := e.get(req); got.status != 200 {
			t.Errorf("with the header an older version stored: %d (%s)", got.status, e.lastFetch().Reason)
		}
		req.UserAgent = strings.Replace(agent, "SIP-T54W 96.86", "SIP-T54W 97.86", 1)
		if got := e.get(req); got.status != 404 || e.lastFetch().Reason != ReasonIdentity {
			t.Errorf("another header: %d (%s)", got.status, e.lastFetch().Reason)
		}
	}
}
