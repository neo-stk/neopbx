package relay_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/relay"
	"github.com/neodeskapp/neopbx/relay/protocol"
	"github.com/neodeskapp/neopbx/relay/pushfake"
)

func start(t *testing.T, o relay.Options) *httptest.Server {
	t.Helper()
	if o.MasterKey == nil {
		o.MasterKey = make([]byte, 32)
	}
	if o.Log == nil {
		o.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s, err := relay.New(o)
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(s.Handler())
	t.Cleanup(h.Close)
	return h
}

func TestSignedWakesAndLimits(t *testing.T) {
	now := time.Now().UTC()
	f, d := pushfake.Google(t, func() time.Time { return now })
	o := relay.Options{RegistrationKey: "example", FCM: d, Now: func() time.Time { return now }}
	h := start(t, o)
	c := &protocol.Client{URL: h.URL, HTTP: h.Client()}
	if _, err := c.Register(t.Context(), ""); err == nil {
		t.Fatal("open registration with key required")
	}
	cred, err := c.Register(t.Context(), "example")
	if err != nil {
		t.Fatal(err)
	}
	other, err := c.Register(t.Context(), "example")
	if err != nil || other == cred {
		t.Fatalf("second registration: %v", err)
	}
	w := protocol.Wake{Token: strings.Repeat("a", 64), Kind: protocol.IncomingCall, Platform: protocol.Android, Handle: protocol.Handle()}
	body, _ := json.Marshal(w)
	send := func(h *httptest.Server, body []byte, stamp time.Time, nonce, epoch, sig string) (int, protocol.Answer) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, protocol.WakePath, nil)
		r, err := http.NewRequestWithContext(t.Context(), r.Method, h.URL+protocol.WakePath, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Neopbx-Timestamp", stamp.Format(protocol.TimestampFormat))
		r.Header.Set("X-Neopbx-Server", cred.ServerID)
		r.Header.Set("X-Neopbx-Nonce", nonce)
		r.Header.Set("X-Neopbx-Epoch", epoch)
		r.Header.Set("X-Neopbx-Signature", sig)
		resp, err := h.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var answer protocol.Answer
		if err := protocol.Decode(resp.Body, &answer); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, answer
	}
	sig := func(b []byte, stamp time.Time, nonce, epoch string) string {
		return protocol.Signature(cred.Key, cred.ServerID, stamp.Format(protocol.TimestampFormat), nonce, epoch, b)
	}
	nonce := protocol.Handle()
	if code, _ := send(h, body, now, nonce, "", "wrong"); code != 401 {
		t.Fatalf("bad signature: %d", code)
	}
	if code, _ := send(h, body, now.Add(-time.Minute), nonce, "", sig(body, now.Add(-time.Minute), nonce, "")); code != 401 {
		t.Fatalf("expired signature: %d", code)
	}
	if code, _ := send(h, body, now.Add(time.Minute), nonce, "", sig(body, now.Add(time.Minute), nonce, "")); code != 401 {
		t.Fatalf("future signature: %d", code)
	}
	code, first := send(h, body, now, nonce, "", sig(body, now, nonce, ""))
	if code != 409 || first.Result != protocol.StaleEpoch || !protocol.ValidHandle(first.Epoch) {
		t.Fatalf("epoch challenge: %d %+v", code, first)
	}
	signed := sig(body, now, nonce, first.Epoch)
	if code, _ := send(h, append(bytes.Clone(body), ' '), now, nonce, first.Epoch, signed); code != 401 {
		t.Fatalf("changed body: %d", code)
	}
	for _, want := range []int{200, 409} {
		if code, _ := send(h, body, now, nonce, first.Epoch, signed); code != want {
			t.Fatalf("wake returned %d, want %d", code, want)
		}
	}
	if len(f.Requests()) != 1 {
		t.Fatal("replay delivered a wake")
	}
	extra := append(bytes.Clone(body[:len(body)-1]), []byte(`,"from_name":"example"}`)...)
	nonce2 := protocol.Handle()
	if code, _ := send(h, extra, now, nonce2, first.Epoch, sig(extra, now, nonce2, first.Epoch)); code != 400 {
		t.Fatalf("unexpected payload field: %d", code)
	}
	if code, _ := send(start(t, o), body, now, nonce, first.Epoch, signed); code != 409 {
		t.Fatalf("replay after restart: %d", code)
	}
	for i := 0; i < 120; i++ {
		res, err := c.Send(t.Context(), cred, w, now)
		if res == protocol.Limited {
			break
		}
		if err != nil || i == 119 {
			t.Fatalf("rate limit on request %d: %s %v", i, res, err)
		}
	}
	if res, err := c.Send(t.Context(), other, w, now); res != protocol.Sent || err != nil {
		t.Fatalf("second server throttled: %s %v", res, err)
	}
	if _, err := c.Register(t.Context(), "example"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Register(t.Context(), "example"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Register(t.Context(), "example"); err == nil {
		t.Fatal("registration was not throttled")
	}
}

func TestGlobalLimitsCannotBeStarvedByUnauthenticatedOrSingleClientFloods(t *testing.T) {
	now := time.Now().UTC()
	_, fcm := pushfake.Google(t, func() time.Time { return now })
	svc, err := relay.New(relay.Options{
		MasterKey:       make([]byte, 32),
		RegistrationKey: "closed-secret",
		TrustedProxies:  []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		FCM:             fcm,
		Now:             func() time.Time { return now },
		Log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(svc.Handler())
	t.Cleanup(h.Close)
	c := &protocol.Client{URL: h.URL, HTTP: h.Client()}

	// One noisy source IP and wrong registration keys from many IPs must not drain registerGlobal.
	for i := range 80 {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.URL+protocol.RegisterPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Forwarded-For", "198.51.100.1")
		req.Header.Set("Authorization", "Bearer closed-secret")
		resp, err := h.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		_ = i
	}
	for i := range 80 {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.URL+protocol.RegisterPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Forwarded-For", netip.AddrFrom4([4]byte{203, 0, 113, byte(i + 1)}).String())
		req.Header.Set("Authorization", "Bearer wrong-secret")
		resp, err := h.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.URL+protocol.RegisterPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-For", "192.0.2.50")
	req.Header.Set("Authorization", "Bearer closed-secret")
	resp, err := h.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var legit protocol.Credential
	if resp.StatusCode != http.StatusCreated || protocol.Decode(resp.Body, &legit) != nil {
		resp.Body.Close()
		t.Fatalf("legitimate registration starved by flood: HTTP %d", resp.StatusCode)
	}
	resp.Body.Close()

	req2, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.URL+protocol.RegisterPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	req2.Header.Set("X-Forwarded-For", "192.0.2.51")
	req2.Header.Set("Authorization", "Bearer closed-secret")
	resp2, err := h.Client().Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	var noisyServer protocol.Credential
	if resp2.StatusCode != http.StatusCreated || protocol.Decode(resp2.Body, &noisyServer) != nil {
		resp2.Body.Close()
		t.Fatalf("second registration failed: HTTP %d", resp2.StatusCode)
	}
	resp2.Body.Close()

	// Unsigned wake floods and excess traffic from one throttled server must not starve wakeGlobal.
	for range 600 {
		bad, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.URL+protocol.WakePath, strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		bad.Header.Set("Content-Type", "application/json")
		r, err := h.Client().Do(bad)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
	}
	w := protocol.Wake{Token: strings.Repeat("a", 64), Kind: protocol.IncomingCall, Platform: protocol.Android, Handle: protocol.Handle()}
	for range 600 {
		_, _ = c.Send(t.Context(), noisyServer, w, now)
	}
	if res, err := c.Send(t.Context(), legit, w, now); res != protocol.Sent || err != nil {
		t.Fatalf("legitimate server starved by wake flood: %s %v", res, err)
	}
}

func TestWakesSendOnlyOpaqueData(t *testing.T) {
	apnf, apn := pushfake.Apple(t, nil)
	fcmf, fcm := pushfake.Google(t, nil)
	var logs bytes.Buffer
	h := start(t, relay.Options{APNS: apn, FCM: fcm, Log: slog.New(slog.NewJSONHandler(&logs, nil))})
	c := &protocol.Client{URL: h.URL, HTTP: h.Client()}
	cred, err := c.Register(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	deviceToken := strings.Repeat("0a", 32)
	for _, case_ := range []struct {
		platform protocol.Platform
		kind     protocol.Kind
	}{
		{protocol.IOSVoIP, protocol.IncomingCall}, {protocol.IOSAlert, protocol.EndedElsewhere},
		{protocol.IOSAlert, protocol.Message}, {protocol.IOSAlert, protocol.Voicemail}, {protocol.IOSAlert, protocol.Fax},
		{protocol.Android, protocol.IncomingCall}, {protocol.Android, protocol.EndedElsewhere},
		{protocol.Android, protocol.Message}, {protocol.Android, protocol.Voicemail}, {protocol.Android, protocol.Fax}, {protocol.Android, protocol.Knock},
	} {
		w := protocol.Wake{Token: deviceToken, Platform: case_.platform, Kind: case_.kind, Handle: protocol.Handle()}
		if res, err := c.Send(t.Context(), cred, w, time.Now()); res != protocol.Sent || err != nil {
			t.Fatalf("%s %s: %s %v", w.Platform, w.Kind, res, err)
		}
	}
	if len(apnf.Requests()) != 5 || len(fcmf.Requests()) != 6 {
		t.Fatal("wrong delivery count")
	}
	if strings.Contains(logs.String(), deviceToken) {
		t.Fatal("token in log")
	}
	res, err := h.Client().Get(h.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	metric, _ := io.ReadAll(res.Body)
	if bytes.Contains(metric, []byte(deviceToken)) || bytes.Contains(metric, []byte(cred.ServerID)) ||
		!bytes.Contains(metric, []byte(`neopbx_relay_delivery_seconds_count{platform="android",kind="message",result="sent"} 1`)) {
		t.Fatalf("bad relay metrics: %s", metric)
	}
}

func TestOffWithoutProviderKeys(t *testing.T) {
	h := start(t, relay.Options{})
	r, err := h.Client().Get(h.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var health map[string]any
	if r.StatusCode != 200 || json.NewDecoder(r.Body).Decode(&health) != nil || health["ios_voip"] != false || health["ios_alert"] != false || health["android"] != false {
		t.Fatalf("keyless health: %v", health)
	}
	c := &protocol.Client{URL: h.URL, HTTP: h.Client()}
	cred, err := c.Register(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	w := protocol.Wake{Platform: protocol.IOSVoIP, Kind: protocol.IncomingCall, Handle: protocol.Handle(), Token: strings.Repeat("0a", 32)}
	if result, err := c.Send(t.Context(), cred, w, time.Now()); result != protocol.Off || err == nil {
		t.Fatalf("keyless wake: %s %v", result, err)
	}
}

func TestProvidersMapFakeErrorsAndRetry(t *testing.T) {
	apnf, apn := pushfake.Apple(t, nil)
	fcmf, fcm := pushfake.Google(t, nil)
	h := start(t, relay.Options{APNS: apn, FCM: fcm})
	c := &protocol.Client{URL: h.URL, HTTP: h.Client()}
	cred, err := c.Register(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	iosToken := strings.Repeat("0b", 32)
	androidToken := strings.Repeat("b", 64)
	send := func(platform protocol.Platform, kind protocol.Kind, token string) (protocol.Result, error) {
		return c.Send(t.Context(), cred, protocol.Wake{Token: token, Platform: platform, Kind: kind, Handle: protocol.Handle()}, time.Now())
	}

	apnf.Respond(
		pushfake.Response{Status: 410, Body: `{"reason":"Unregistered"}`},
		pushfake.Response{Status: 410, Body: `{"reason":"ExpiredToken"}`},
		pushfake.Response{Status: 400, Body: `{"reason":"DeviceTokenNotForTopic"}`},
		pushfake.Response{Status: 429, Body: `{"reason":"TooManyRequests"}`},
		pushfake.Response{Status: 200},
		pushfake.Response{Status: 503, Body: `{"reason":"ServiceUnavailable"}`},
	)
	for _, want := range []protocol.Result{protocol.Gone, protocol.Gone, protocol.Refused, protocol.Sent, protocol.Unavailable} {
		got, _ := send(protocol.IOSVoIP, protocol.IncomingCall, iosToken)
		if got != want {
			t.Fatalf("APNs fake result %s, want %s", got, want)
		}
	}
	// 503 must not retry per Apple's guidance: 6 total requests for 5 sends (only 429 retried once).
	if n := len(apnf.Requests()); n != 6 {
		t.Fatalf("APNs received %d requests, want 6", n)
	}

	fcmf.Respond(
		pushfake.Response{Status: 404, Body: `{"error":{"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`},
		pushfake.Response{Status: 400, Body: `{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.BadRequest","fieldViolations":[{"field":"message.token"}]}]}}`},
		pushfake.Response{Status: 403, Body: `{"error":{"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"SENDER_ID_MISMATCH"}]}}`},
		pushfake.Response{Status: 503, Body: `{}`},
		pushfake.Response{Status: 200, Body: `{"name":"projects/example-project/messages/2"}`},
		pushfake.Response{Status: 401, Body: `{}`},
		pushfake.Response{Status: 200, Body: `{"name":"projects/example-project/messages/3"}`},
	)
	for _, want := range []protocol.Result{protocol.Gone, protocol.Gone, protocol.Refused, protocol.Sent, protocol.Sent} {
		got, _ := send(protocol.Android, protocol.IncomingCall, androidToken)
		if got != want {
			t.Fatalf("FCM fake result %s, want %s", got, want)
		}
	}
	reqs := fcmf.Requests()
	if len(reqs) != 7 {
		t.Fatalf("FCM received %d requests, want 7", len(reqs))
	}
	if reqs[5].Headers.Get("Authorization") == reqs[6].Headers.Get("Authorization") {
		t.Fatal("FCM 401 retry did not mint a fresh OAuth token")
	}
}
