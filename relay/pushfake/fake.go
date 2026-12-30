// Package pushfake runs local HTTPS push services for tests.
package pushfake

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/relay"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

const bundle = "org.neopbx.app"
const project = "example-project"
const email = "fake@example.invalid"

type Request struct {
	Path    string
	Headers http.Header
	Body    []byte
}

type Response struct {
	Status     int
	Body       string
	RetryAfter string
}

type Fake struct {
	mu        sync.Mutex
	requests  []Request
	responses []Response
	auth      map[string]time.Time
}

func (f *Fake) Respond(replies ...Response) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses = append(f.responses, replies...)
}

func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.requests...)
}

func (f *Fake) reply(w http.ResponseWriter, r *http.Request, body []byte, success string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, Request{Path: r.URL.Path, Headers: r.Header.Clone(), Body: body})
	res := Response{Status: 200, Body: success}
	if len(f.responses) > 0 {
		res = f.responses[0]
		f.responses = f.responses[1:]
	}
	if res.RetryAfter != "" {
		w.Header().Set("Retry-After", res.RetryAfter)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.Status)
	_, _ = io.WriteString(w, res.Body)
}

func Apple(t testing.TB, now func() time.Time) (*Fake, relay.Delivery) {
	t.Helper()
	if now == nil {
		now = time.Now
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := &Fake{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.ProtoMajor != 2 || r.Header.Get("Content-Type") != "application/json" || !strings.HasPrefix(r.URL.Path, "/3/device/") {
			http.Error(w, "APNs request", 400)
			return
		}
		jwt, ok := strings.CutPrefix(r.Header.Get("Authorization"), "bearer ")
		token := decodeJWT(jwt)
		if !ok || token.header["alg"] != "ES256" || token.header["kid"] != "example" || token.claims["iss"] != "example" || !issued(token.claims, now(), time.Hour) ||
			len(token.sig) != 64 || !ecdsa.Verify(&key.PublicKey, token.hash[:], new(big.Int).SetBytes(token.sig[:32]), new(big.Int).SetBytes(token.sig[32:])) {
			http.Error(w, "APNs authorization", 403)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 5121))
		pushType := r.Header.Get("apns-push-type")
		limit := 4096
		if pushType == "voip" {
			limit = 5120
		}
		var payload map[string]any
		if err != nil || len(body) > limit || json.Unmarshal(body, &payload) != nil || !validFields(payload) {
			http.Error(w, "APNs payload", 400)
			return
		}
		aps, ok := payload["aps"].(map[string]any)
		topic, priority, expiry := r.Header.Get("apns-topic"), r.Header.Get("apns-priority"), r.Header.Get("apns-expiration")
		device := strings.TrimPrefix(r.URL.Path, "/3/device/")
		if !ok || !protocol.ValidToken(protocol.IOSVoIP, device) {
			http.Error(w, "APNs device or aps", 400)
			return
		}
		switch pushType {
		case "voip":
			ok = topic == bundle+".voip" && priority == "10" && expiry == "0" && len(aps) == 0 && len(payload) == 3
		case "background":
			ok = topic == bundle && priority == "5" && expiry == "0" && len(aps) == 1 && aps["content-available"] == float64(1) && payload["kind"] == "ended_elsewhere" && len(payload) == 4
		case "alert":
			exp, err := strconv.ParseInt(expiry, 10, 64)
			kind, _ := payload["kind"].(string)
			notice, _ := aps["alert"].(map[string]any)
			ok = topic == bundle && priority == "10" && err == nil && exp > now().Unix() && exp <= now().Add(time.Minute).Unix() && len(aps) == 2 &&
				aps["mutable-content"] == float64(1) && len(notice) == 1 && notice["loc-key"] == "push_"+kind && (kind == "message" || kind == "voicemail" || kind == "fax") && len(payload) == 4
		default:
			ok = false
		}
		if !ok {
			http.Error(w, "APNs headers or fields", 400)
			return
		}
		f.reply(w, r, body, "")
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	d, err := relay.NewAPNS(relay.APNSOptions{Client: srv.Client(), Endpoint: srv.URL, TeamID: "example", KeyID: "example", BundleID: bundle, PrivateKey: privatePEM(t, key), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	return f, d
}

func Google(t testing.TB, now func() time.Time) (*Fake, relay.Delivery) {
	t.Helper()
	f, d, stop, err := NewGoogle(now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return f, d
}

// NewGoogle runs a fake Firebase Cloud Messaging service (OAuth token and
// messages:send) outside a test, for the phone app's emulator test, and
// answers the relay's delivery to it. stop ends the service.
func NewGoogle(now func() time.Time) (*Fake, relay.Delivery, func(), error) {
	if now == nil {
		now = time.Now
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, nil, err
	}
	f := &Fake{auth: make(map[string]time.Time)}
	m := http.NewServeMux()
	srv := httptest.NewTLSServer(m)
	m.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.ParseForm() != nil || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.PostForm.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
			http.Error(w, "FCM OAuth form", 400)
			return
		}
		token := decodeJWT(r.PostForm.Get("assertion"))
		iat, _ := token.claims["iat"].(float64)
		exp, _ := token.claims["exp"].(float64)
		if token.header["alg"] != "RS256" || token.header["typ"] != "JWT" || token.header["kid"] != "example" || token.claims["iss"] != email || token.claims["aud"] != srv.URL+"/token" ||
			!issued(token.claims, now(), time.Minute) || exp <= float64(now().Unix()) || exp-iat > 3600 || token.claims["scope"] != "https://www.googleapis.com/auth/firebase.messaging" ||
			rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, token.hash[:], token.sig) != nil {
			http.Error(w, "FCM JWT", 401)
			return
		}
		access := "fake." + protocol.Handle()
		f.mu.Lock()
		f.auth[access] = now().Add(time.Hour)
		f.mu.Unlock()
		_, _ = fmt.Fprintf(w, "{\"access_token\":%q,\"expires_in\":3600,\"token_type\":\"Bearer\"}", access)
	})
	m.HandleFunc("POST /v1/projects/"+project+"/messages:send", func(w http.ResponseWriter, r *http.Request) {
		access, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		f.mu.Lock()
		exp := f.auth[access]
		f.mu.Unlock()
		if !ok || !now().Before(exp) {
			http.Error(w, "FCM OAuth token", 401)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 8193))
		var top map[string]map[string]json.RawMessage
		if err != nil || len(body) > 8192 || r.Header.Get("Content-Type") != "application/json" || json.Unmarshal(body, &top) != nil || len(top) != 1 || len(top["message"]) != 3 {
			http.Error(w, "FCM request", 400)
			return
		}
		msg := top["message"]
		var token string
		var data map[string]any
		var android map[string]string
		if json.Unmarshal(msg["token"], &token) != nil || json.Unmarshal(msg["data"], &data) != nil || json.Unmarshal(msg["android"], &android) != nil ||
			!protocol.ValidToken(protocol.Android, token) || len(msg["data"]) > 4096 || len(data) != 3 || !validFields(data) || len(android) != 3 || android["priority"] != "high" || android["restricted_package_name"] != bundle {
			http.Error(w, "FCM payload", 400)
			return
		}
		switch data["kind"] {
		case "incoming_call", "ended_elsewhere":
			ok = android["ttl"] == "20s"
		case "message", "voicemail", "fax", "knock":
			ok = android["ttl"] == "60s"
		default:
			ok = false
		}
		if !ok {
			http.Error(w, "FCM wake kind or TTL", 400)
			return
		}
		f.reply(w, r, body, `{"name":"projects/example-project/messages/1"}`)
	})
	pemKey, err := pemOf(key)
	if err != nil {
		srv.Close()
		return nil, nil, nil, err
	}
	jsonKey, _ := json.Marshal(map[string]string{"type": "service_account", "project_id": project, "client_email": email, "private_key_id": "example", "private_key": string(pemKey)})
	d, err := relay.NewFCM(relay.FCMOptions{Client: srv.Client(), Endpoint: srv.URL, TokenEndpoint: srv.URL + "/token", ServiceAccount: jsonKey, Now: now})
	if err != nil {
		srv.Close()
		return nil, nil, nil, err
	}
	return f, d, srv.Close, nil
}

func validFields(data map[string]any) bool {
	handle, _ := data["handle"].(string)
	server, _ := data["server_id"].(string)
	return protocol.ValidHandle(handle) && protocol.ValidHandle(server)
}

func privatePEM(t testing.TB, key any) []byte {
	t.Helper()
	b, err := pemOf(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func pemOf(key any) ([]byte, error) {
	b, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b}), nil
}

type jwtParts struct {
	header, claims map[string]any
	hash           [32]byte
	sig            []byte
}

func decodeJWT(s string) (out jwtParts) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return
	}
	enc := base64.RawURLEncoding
	h, e1 := enc.DecodeString(parts[0])
	c, e2 := enc.DecodeString(parts[1])
	sig, e3 := enc.DecodeString(parts[2])
	if e1 != nil || e2 != nil || e3 != nil || json.Unmarshal(h, &out.header) != nil || json.Unmarshal(c, &out.claims) != nil {
		return jwtParts{}
	}
	out.hash = sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	out.sig = sig
	return
}

func issued(claims map[string]any, now time.Time, age time.Duration) bool {
	iat, ok := claims["iat"].(float64)
	return ok && iat >= float64(now.Add(-age).Unix()) && iat <= float64(now.Unix())
}
