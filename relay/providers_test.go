package relay

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/relay/protocol"
)

func TestAPNSErrors(t *testing.T) {
	for _, cases := range []struct {
		status  int
		reasons []string
		want    protocol.Result
	}{
		{400, []string{"BadCollapseId", "BadDeviceToken", "BadExpirationDate", "BadMessageId", "BadPriority", "BadTopic", "DeviceTokenNotForTopic", "DuplicateHeaders", "IdleTimeout", "InvalidPushType", "MissingDeviceToken", "MissingTopic", "PayloadEmpty", "TopicDisallowed"}, protocol.Refused},
		{403, []string{"BadCertificate", "BadCertificateEnvironment", "ExpiredProviderToken", "Forbidden", "InvalidProviderToken", "MissingProviderToken", "UnrelatedKeyIdInToken", "BadEnvironmentKeyIdInToken"}, protocol.Unavailable},
		{404, []string{"BadPath"}, protocol.Refused},
		{405, []string{"MethodNotAllowed"}, protocol.Refused},
		{410, []string{"Unregistered", "ExpiredToken"}, protocol.Gone},
		{413, []string{"PayloadTooLarge"}, protocol.Refused},
		{429, []string{"TooManyProviderTokenUpdates", "TooManyRequests"}, protocol.Unavailable},
		{500, []string{"InternalServerError"}, protocol.Unavailable},
		{503, []string{"ServiceUnavailable", "Shutdown"}, protocol.Unavailable},
	} {
		for _, reason := range cases.reasons {
			if got := appleResult(cases.status, reason, 0).result; got != cases.want {
				t.Errorf("%s: %s, want %s", reason, got, cases.want)
			}
		}
	}
}

func TestFCMErrors(t *testing.T) {
	for _, row := range []struct {
		status int
		body   string
		want   protocol.Result
	}{
		{400, `{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.BadRequest","fieldViolations":[{"field":"message.token"}]}]}}`, protocol.Gone},
		{400, `{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.BadRequest","fieldViolations":[{"field":"message.data"}]}]}}`, protocol.Refused},
		{400, `{"error":{"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"INVALID_ARGUMENT"}]}}`, protocol.Refused},
		{404, `{"error":{"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`, protocol.Gone},
		{404, `{}`, protocol.Refused},
		{403, `{"error":{"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"SENDER_ID_MISMATCH"}]}}`, protocol.Refused},
		{429, `{"error":{"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"QUOTA_EXCEEDED"}]}}`, protocol.Unavailable},
		{500, `{}`, protocol.Unavailable}, {503, `{}`, protocol.Unavailable}, {401, `{}`, protocol.Unavailable},
	} {
		var body googleReply
		if err := json.Unmarshal([]byte(row.body), &body); err != nil {
			t.Fatal(err)
		}
		if got := googleResult(row.status, body, 0).result; got != row.want {
			t.Errorf("%d %s: %s, want %s", row.status, row.body, got, row.want)
		}
	}
}

func TestProviderRetriesAndBreaksCircuit(t *testing.T) {
	now := time.Now()
	requests := 0
	result := attempt{result: protocol.Unavailable}
	p := &provider{now: func() time.Time { return now }, send: func(context.Context, protocol.Wake, string) attempt {
		requests++
		return result
	}}
	for range 7 {
		p.Send(t.Context(), protocol.Wake{}, "")
	}
	if requests != 5 {
		t.Fatalf("circuit breaker sent %d requests", requests)
	}
	now = now.Add(31 * time.Second)
	result = attempt{result: protocol.Sent}
	p.Send(t.Context(), protocol.Wake{}, "")
	result = attempt{result: protocol.Unavailable, retry: true}
	p.Send(t.Context(), protocol.Wake{}, "")
	if requests != 9 {
		t.Fatalf("retry after circuit closed: sent %d requests", requests)
	}
}

// Only what the provider says about itself pauses it for every server.
func TestOneCallerOrDeviceDoesNotPauseTheProvider(t *testing.T) {
	quota := googleReply{}
	if err := json.Unmarshal([]byte(`{"error":{"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"QUOTA_EXCEEDED"}]}}`), &quota); err != nil {
		t.Fatal(err)
	}
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	sent := attempt{result: protocol.Sent}
	device := func(a attempt) attempt { a.retry = false; return a } // no wait for the retry
	for name, c := range map[string]struct {
		ctx    context.Context
		answer attempt
		paused bool
	}{
		"the caller went away":        {gone, sent, false},
		"Apple's limit of a device":   {t.Context(), device(appleResult(429, "TooManyRequests", 0)), false},
		"Google's limit of a device":  {t.Context(), googleResult(429, quota, 0), false},
		"Apple's limit of the relay":  {t.Context(), appleResult(429, "TooManyProviderTokenUpdates", 0), true},
		"Google's limit of the relay": {t.Context(), googleResult(429, googleReply{}, 0), true},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			answer := c.answer
			p := &provider{now: func() time.Time { return now }, send: func(ctx context.Context, _ protocol.Wake, _ string) attempt {
				if ctx.Err() != nil {
					return attempt{result: protocol.Unavailable}
				}
				return answer
			}}
			for range 6 {
				p.Send(c.ctx, protocol.Wake{}, "")
			}
			answer = sent
			if got := p.Send(t.Context(), protocol.Wake{}, "") == protocol.Unavailable; got != c.paused {
				t.Errorf("paused for the next server: %v, want %v", got, c.paused)
			}
			// The probe after a pause opens the provider again
			now = now.Add(2 * time.Minute)
			answer = c.answer
			if c.paused {
				answer = sent
			}
			p.Send(c.ctx, protocol.Wake{}, "")
			answer = sent
			if got := p.Send(t.Context(), protocol.Wake{}, ""); got != protocol.Sent {
				t.Errorf("after the pause: %s", got)
			}
		})
	}
}

func TestRegistrationOnlyTrustsForwardingFromConfiguredProxies(t *testing.T) {
	s := &Service{o: Options{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}}
	r := httptest.NewRequest("POST", protocol.RegisterPath, nil)
	r.Header.Set("X-Forwarded-For", "192.0.2.1, 198.51.100.5, 127.0.0.3")
	r.RemoteAddr = "203.0.113.1:1234"
	if got := s.sourceAddress(r); got != "203.0.113.1" {
		t.Fatalf("untrusted proxy gave %s", got)
	}
	r.RemoteAddr = "127.0.0.1:1234"
	if got := s.sourceAddress(r); got != "198.51.100.5" {
		t.Fatalf("trusted proxy gave %s", got)
	}
}

func TestLimiterEvictsRefilledBucketsBeforeRejectingAtCapacity(t *testing.T) {
	now := time.Now()
	l := limiter{burst: 120, perSecond: 30, capacity: 8}
	for i := range 8 {
		if !l.allow(string(rune('a'+i)), now) {
			t.Fatalf("initial bucket %d rejected", i)
		}
	}
	// After 50ms each single-hit bucket has refilled (0.05 * 30 = 1.5 >= 1), even though a Minute has not passed.
	now = now.Add(50 * time.Millisecond)
	if !l.allow("new-server", now) {
		t.Fatal("limiter rejected new server while existing buckets were already refilled")
	}
}

func TestFCMClampsLongOAuthTokenExpiry(t *testing.T) {
	now := time.Now().UTC()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	var tokenCalls atomic.Int32
	m := http.NewServeMux()
	m.HandleFunc("POST /token", func(w http.ResponseWriter, _ *http.Request) {
		tokenCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":7200,"token_type":"Bearer"}`))
	})
	m.HandleFunc("POST /v1/projects/p1/messages:send", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"projects/p1/messages/1"}`))
	})
	srv := httptest.NewTLSServer(m)
	t.Cleanup(srv.Close)
	sa, _ := json.Marshal(map[string]string{
		"type":           "service_account",
		"project_id":     "p1",
		"client_email":   "sa@example.invalid",
		"private_key_id": "k1",
		"private_key":    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	fcm, err := NewFCM(FCMOptions{Client: srv.Client(), Endpoint: srv.URL, TokenEndpoint: srv.URL + "/token", ServiceAccount: sa, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	w := protocol.Wake{Token: strings.Repeat("a", 64), Platform: protocol.Android, Kind: protocol.IncomingCall, Handle: protocol.Handle()}
	if got := fcm.Send(t.Context(), w, protocol.Handle()); got != protocol.Sent {
		t.Fatalf("FCM rejected expires_in > 3600: %s", got)
	}
	now = now.Add(61 * time.Minute)
	if got := fcm.Send(t.Context(), w, protocol.Handle()); got != protocol.Sent || tokenCalls.Load() != 2 {
		t.Fatalf("FCM did not clamp expiry to 1h: result=%s tokenCalls=%d", got, tokenCalls.Load())
	}
}
