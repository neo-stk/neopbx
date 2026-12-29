package provisioning

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTheDeviceKeysWinOverThePhonesOwnAndOddKeysBecomeEmpty(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	ph.Keys = []Key{{Index: 3, Kind: KeyBLF, Value: "299", Label: "Phone key"}}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	file := func() string {
		t.Helper()
		r := e.get(e.own(e.reload(ph.ID), "y000000000096.cfg", yealinkUAStr))
		if r.status != 200 {
			t.Fatalf("common file: %d", r.status)
		}
		return r.body
	}
	if body := file(); !strings.Contains(body, "linekey.3.value = 299") {
		t.Fatalf("without device keys the phone's own keys are written:\n%s", body)
	}
	e.store.AddDevice(Device{ID: "17", DepartmentID: 1, Username: "dev-17", Password: "sip-pass-17", Name: "Anna Fischer", Extension: "201", Enabled: true,
		Keys: []Key{
			{Index: 3, Kind: KeyBLF, Value: "202", Label: "Ben Wagner, sales and support team lead"},
			{Index: 4, Kind: KeyDTMF, Value: "ABCD"},
			{Index: 5, Kind: KeyLine, Line: 2},
			{Index: 999, Kind: KeySpeedDial, Value: "203"},
		}})
	body := file()
	for _, want := range []string{"linekey.3.value = 202", "linekey.3.label = Ben Wagner, sales and support te", "linekey.4.type = 0", "linekey.5.type = 0"} {
		if !strings.Contains(body, want) {
			t.Errorf("the file lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "299") || strings.Contains(body, "ABCD") {
		t.Errorf("the file holds a key the device keys replaced or one the phone cannot carry:\n%s", body)
	}
}

type fakeNotifier struct {
	sent []string
	fail error
}

func (n *fakeNotifier) Notify(_ context.Context, notifyType, endpoint string) error {
	n.sent = append(n.sent, notifyType+" "+endpoint)
	return n.fail
}

type fakeContacts map[string][]string

func (c fakeContacts) ContactHosts(_ context.Context, endpoint string) ([]string, error) {
	return c[endpoint], nil
}

func TestAResyncOpensAShortWindowForThePhonesAddressOnly(t *testing.T) {
	e := newTestEnv(t)
	n := &fakeNotifier{}
	e.svc.Notifier = n
	e.svc.Contacts = fakeContacts{"dev-17": {"198.51.100.7"}}
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	// The window of the add is over
	e.clock.Add(2 * 24 * time.Hour)
	ph = e.reload(ph.ID)
	res, err := e.svc.ResyncPhone(context.Background(), ph, false)
	if err != nil {
		t.Fatal(err)
	}
	if !res.WindowOpened || res.WindowAddress != "198.51.100.7" || !res.WindowUntil.Equal(e.clock.Now().Add(ShortWindow)) {
		t.Fatalf("resync: %+v", res)
	}
	if len(n.sent) != 1 || n.sent[0] != "neopbx-check-sync dev-17" {
		t.Fatalf("notify: %v", n.sent)
	}
	cur := e.reload(ph.ID)
	stranger := e.own(cur, "001565aabb01.cfg", yealinkUAStr)
	stranger.Address = "203.0.113.50"
	if r := e.get(stranger); r.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Fatalf("another address in the resync's window: %d %s", r.status, e.lastFetch().Reason)
	}
	own := e.own(cur, "001565aabb01.cfg", yealinkUAStr)
	own.Address = "198.51.100.7"
	if r := e.get(own); r.status != 200 {
		t.Fatalf("the phone's own address: %d %s", r.status, e.lastFetch().Reason)
	}
	// After the short window only the remembered address gets in
	e.clock.Add(ShortWindow + time.Second)
	if r := e.get(own); r.status != 200 {
		t.Fatalf("the remembered address after the window: %d", r.status)
	}
	other := e.own(cur, "001565aabb01.cfg", yealinkUAStr)
	other.Address = "198.51.100.8"
	if r := e.get(other); r.status != 404 {
		t.Fatalf("a new address after the window: %d", r.status)
	}
}

// A phone that got another device is told through the one it had, whose
// password others may know: whoever is registered with it gets no window
// for the new files (#2628).
func TestAPhoneWithAnotherDeviceIsToldWithoutAWindow(t *testing.T) {
	e := newTestEnv(t)
	n := &fakeNotifier{}
	e.svc.Notifier = n
	e.svc.Contacts = fakeContacts{"dev-17": {"203.0.113.50"}}
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	e.clock.Add(2 * 24 * time.Hour)
	ph = e.reload(ph.ID)
	if err := e.svc.ResyncMoved(context.Background(), ph, "17"); err != nil || len(n.sent) != 1 || n.sent[0] != "neopbx-check-sync dev-17" {
		t.Fatalf("notify: %v %v", n.sent, err)
	}
	stranger := e.own(e.reload(ph.ID), "001565aabb01.cfg", yealinkUAStr)
	stranger.Address = "203.0.113.50"
	if r := e.get(stranger); r.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Fatalf("the address the old device is registered from: %d %s", r.status, e.lastFetch().Reason)
	}
}

func TestAResyncThatFailsLeavesNoWindowAndAFullWindowStays(t *testing.T) {
	e := newTestEnv(t)
	n := &fakeNotifier{fail: errors.New("asterisk is away")}
	e.svc.Notifier = n
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	e.clock.Add(2 * 24 * time.Hour)
	if err := e.store.RecordPhoneFetch(context.Background(), ph.ID, LastFetch{At: e.clock.Now(), Address: "2001:db8:1:2::9"}, ""); err != nil {
		t.Fatal(err)
	}
	before := e.reload(ph.ID)
	if _, err := e.svc.ResyncPhone(context.Background(), before, true); err == nil {
		t.Fatal("a failed NOTIFY passed")
	}
	after := e.reload(ph.ID)
	if !after.WindowUntil.Equal(before.WindowUntil) || after.WindowAddress != before.WindowAddress {
		t.Fatalf("a failed resync left a window: %v %q", after.WindowUntil, after.WindowAddress)
	}
	// Without a contact the last fetch's address is used, as its /64
	n.fail = nil
	res, err := e.svc.ResyncPhone(context.Background(), after, true)
	if err != nil || res.WindowAddress != "2001:db8:1:2::/64" || len(n.sent) != 2 || n.sent[1] != "neopbx-reboot dev-17" {
		t.Fatalf("reboot: %+v %v %v", res, err, n.sent)
	}
	// A full window that is open stays as it is
	full := e.reload(ph.ID)
	e.svc.OpenWindow(e.set, &full)
	if err := e.store.UpdatePhone(context.Background(), full); err != nil {
		t.Fatal(err)
	}
	res, err = e.svc.ResyncPhone(context.Background(), e.reload(ph.ID), false)
	if err != nil || res.WindowOpened || res.WindowAddress != "" || !res.WindowUntil.Equal(full.WindowUntil) {
		t.Fatalf("resync in a full window: %+v %v", res, err)
	}
	// A phone that never fetched and has no contact gets no window at all
	fresh := e.phone("001565aabb02", "yealink-t54w", "18")
	e.clock.Add(2 * 24 * time.Hour)
	res, err = e.svc.ResyncPhone(context.Background(), e.reload(fresh.ID), false)
	if err != nil || res.WindowOpened {
		t.Fatalf("resync without an address: %+v %v", res, err)
	}
}

func TestBehindAnUntrustedProxyTheAddressRulesFailClosed(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	req := e.own(ph, "001565aabb01.cfg", yealinkUAStr)
	req.Address, req.Proxied = "127.0.0.1", true
	// Even in the open window: the proxy's address says nothing
	if r := e.get(req); r.status != 404 || e.lastFetch().Reason != ReasonProxy {
		t.Fatalf("through the proxy in the window: %d %s", r.status, e.lastFetch().Reason)
	}
	if got := e.reload(ph.ID); len(got.KnownAddresses) != 0 {
		t.Fatalf("the proxy's address was remembered: %v", got.KnownAddresses)
	}
	if e.svc.UntrustedProxySeen().IsZero() {
		t.Error("the untrusted proxy was not noticed")
	}
	// Refusals through the proxy do not lock it out for every phone
	for range 40 {
		e.get(req)
	}
	direct := e.own(ph, "001565aabb01.cfg", yealinkUAStr)
	direct.Address = "127.0.0.1"
	if r := e.get(direct); r.status != 200 {
		t.Fatalf("the proxy's address is locked out: %d %s", r.status, e.lastFetch().Reason)
	}
	// With first_contact open the token alone still serves the own URL
	e.set.FirstContact = FirstContactOpen
	e.clock.Add(2 * 24 * time.Hour)
	other := e.phone("001565aabb02", "yealink-t54w", "18")
	e.clock.Add(2 * 24 * time.Hour)
	open := e.own(e.reload(other.ID), "001565aabb02.cfg", "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:02")
	open.Address, open.Proxied = "127.0.0.1", true
	if r := e.get(open); r.status != 200 {
		t.Fatalf("first_contact open through the proxy: %d %s", r.status, e.lastFetch().Reason)
	}
}

func TestUntrustedProxyIsToldByForwardingHeadersAndLoopback(t *testing.T) {
	for _, c := range []struct {
		name, remote, client string
		header               string
		want                 bool
	}{
		{"a phone on the network", "192.0.2.10:5555", "192.0.2.10", "", false},
		{"a forwarding header", "192.0.2.1:5555", "192.0.2.1", "X-Forwarded-For", true},
		{"Forwarded", "192.0.2.1:5555", "192.0.2.1", "Forwarded", true},
		{"loopback without headers", "127.0.0.1:5555", "127.0.0.1", "", true},
		{"a trusted proxy named the client", "127.0.0.1:5555", "192.0.2.10", "X-Forwarded-For", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/provisioning/mac/x.cfg", nil)
		r.RemoteAddr = c.remote
		if c.header != "" {
			r.Header.Set(c.header, "for=192.0.2.10")
		}
		if got := UntrustedProxy(r, c.client); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Of what a phone may send with POST the listeners let the request for the
// phonebook through alone, as Snom phones ask for it.
func TestThePhonesListenersTakeAPostForThePhonebookAlone(t *testing.T) {
	h := PhoneOnly(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for path, want := range map[string]int{"/provisioning/7/TOKEN/phonebook.xml": 204, "/provisioning/7/TOKEN/snom-000413AABB01.xml": 404,
		"/provisioning/../phonebook.xml": 404, "/api/phonebook.xml": 404} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "http://pbx.example.com/", nil)
		r.URL.Path = path
		if h.ServeHTTP(w, r); w.Code != want {
			t.Errorf("POST %s: %d, want %d", path, w.Code, want)
		}
	}
}

// On the phones' own listeners nobody stands in front of the server, so a
// forwarding header is the sender's claim: RequestOf takes the socket's
// address and the connection's TLS, whatever the console's trusted proxy
// view said. Only a loopback peer counts as a proxy there.
func TestThePhonesListenersTakeNoProxysWordForAddressOrScheme(t *testing.T) {
	var got PhoneRequest
	h := PhoneOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// What the console's view gives with NEOPBX_TRUST_PROXY=on
		got = RequestOf(r, "198.51.100.7", true)
	}))
	r := httptest.NewRequest(http.MethodGet, "/provisioning/mac/x.cfg", nil)
	r.RemoteAddr = "192.0.2.50:5555"
	r.Header.Set("X-Forwarded-For", "198.51.100.7")
	r.Header.Set("X-Forwarded-Proto", "https")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got.Address != "192.0.2.50" || got.Secure || got.Proxied {
		t.Errorf("on the phones' plain listener: address %q, secure %v, proxied %v", got.Address, got.Secure, got.Proxied)
	}
	r = httptest.NewRequest(http.MethodGet, "/provisioning/mac/x.cfg", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got.Address != "127.0.0.1" || !got.Proxied {
		t.Errorf("a loopback peer on the phones' listener: address %q, proxied %v", got.Address, got.Proxied)
	}

	// The console's listener keeps the view it was given
	r = httptest.NewRequest(http.MethodGet, "/provisioning/mac/x.cfg", nil)
	r.RemoteAddr = "192.0.2.50:5555"
	r.Header.Set("X-Forwarded-For", "198.51.100.7")
	if req := RequestOf(r, "198.51.100.7", true); req.Address != "198.51.100.7" || !req.Secure || req.Proxied {
		t.Errorf("on the console's listener: %+v", req)
	}
}

// The console's pipeline runs behind the phones' listeners, and its
// address list and rate limits read the client's address from the
// forwarding headers when NEOPBX_TRUST_PROXY trusts the sender. On these
// listeners the headers are the sender's claim, so none reaches it: a
// blocked scanner cannot name another address.
func TestThePhonesListenersHandNoForwardingHeaderOn(t *testing.T) {
	var seen http.Header
	h := PhoneOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
	}))
	r := httptest.NewRequest(http.MethodGet, "/provisioning/mac/x.cfg", nil)
	r.RemoteAddr = "192.0.2.50:5555"
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Real-Ip", "X-Forwarded-Proto", "X-Forwarded-Host"} {
		r.Header.Set(name, "198.51.100.7")
	}
	r.Header.Set("User-Agent", "Yealink SIP-T54W")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if seen == nil {
		t.Fatal("the phone-facing path did not reach the handler")
	}
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Real-Ip", "X-Forwarded-Proto", "X-Forwarded-Host"} {
		if v := seen.Get(name); v != "" {
			t.Errorf("%s reached the console's pipeline: %q", name, v)
		}
	}
	if seen.Get("User-Agent") == "" {
		t.Error("the phone's other headers were dropped too")
	}
}
