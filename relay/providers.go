package relay

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/relay/protocol"
)

const (
	APNSProduction      = "https://api.push.apple.com"
	APNSSandbox         = "https://api.sandbox.push.apple.com"
	FCMEndpoint         = "https://fcm.googleapis.com"
	GoogleTokenEndpoint = "https://oauth2.googleapis.com/token"
	callTTL             = 20 * time.Second
	alertTTL            = 60 * time.Second
)

type Delivery interface {
	Send(context.Context, protocol.Wake, string) protocol.Result
}

type attempt struct {
	result protocol.Result
	retry  bool
	after  time.Duration
	// device marks an answer about the limit of this one device. The provider
	// itself works, so it says nothing about wakes to other devices.
	device bool
}

// provider bounds retries and cuts off a failing upstream. After a pause a
// single probe can close the circuit again.
type provider struct {
	send     func(context.Context, protocol.Wake, string) attempt
	now      func() time.Time
	mu       sync.Mutex
	failures int
	probe    bool
	until    time.Time
}

func (p *provider) Send(ctx context.Context, w protocol.Wake, server string) protocol.Result {
	p.mu.Lock()
	wasOpen := !p.until.IsZero()
	if p.now().Before(p.until) || p.probe {
		p.mu.Unlock()
		return protocol.Unavailable
	}
	p.probe = wasOpen
	p.mu.Unlock()

	// A wake has four seconds, whatever its caller does
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	res := p.send(ctx, w, server)
	for _, backoff := range []time.Duration{200 * time.Millisecond, 400 * time.Millisecond} {
		if !res.retry || ctx.Err() != nil {
			break
		}
		delay := max(res.after, backoff)
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(delay):
			res = p.send(ctx, w, server)
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if wasOpen || p.until.IsZero() {
		if res.result == protocol.Unavailable && !res.device {
			p.failures++
			if p.failures >= 5 {
				p.until = p.now().Add(max(30*time.Second, res.after))
			}
		} else {
			p.failures = 0
			p.until = time.Time{}
		}
	}
	if wasOpen {
		p.probe = false
	}
	return res.result
}

// NewHTTPClient makes provider requests over TLS and allows HTTP/2. Rejecting
// redirects keeps provider credentials and push tokens on their own origin.
func NewHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ForceAttemptHTTP2 = true
	return &http.Client{Transport: transport, Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func keyFromPEM(key []byte) (any, error) {
	block, _ := pem.Decode(key)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errors.New("expected a PKCS#8 private key")
	}
	return x509.ParsePKCS8PrivateKey(block.Bytes)
}

func jwt(header, claims any, sign func([]byte) ([]byte, error)) (string, error) {
	h, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	c, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	msg := enc.EncodeToString(h) + "." + enc.EncodeToString(c)
	hash := sha256.Sum256([]byte(msg))
	sig, err := sign(hash[:])
	if err != nil {
		return "", err
	}
	return msg + "." + enc.EncodeToString(sig), nil
}

func readReply(r io.Reader, dst any) {
	_ = json.NewDecoder(io.LimitReader(r, 16384)).Decode(dst)
}

func request(ctx context.Context, endpoint, contentType string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	return req, nil
}

func retryAfter(h http.Header, now time.Time) time.Duration {
	s := h.Get("Retry-After")
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return time.Duration(min(n, 3600)) * time.Second
	}
	if at, err := http.ParseTime(s); err == nil {
		return min(max(at.Sub(now), 0), time.Hour)
	}
	return 0
}

type APNSOptions struct {
	Client     *http.Client
	Endpoint   string
	TeamID     string
	KeyID      string
	BundleID   string
	PrivateKey []byte
	Now        func() time.Time
}

func NewAPNS(o APNSOptions) (Delivery, error) {
	k, err := keyFromPEM(o.PrivateKey)
	key, ok := k.(*ecdsa.PrivateKey)
	if err != nil || !ok || key.Curve.Params().Name != "P-256" {
		return nil, errors.New("APNs requires a P-256 private key")
	}
	if o.TeamID == "" || o.KeyID == "" || o.BundleID == "" {
		return nil, errors.New("APNs requires a team id, key id and bundle id")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Client == nil {
		o.Client = NewHTTPClient()
	}
	if o.Endpoint == "" {
		o.Endpoint = APNSProduction
	}
	var mu sync.Mutex
	var cached string
	var minted time.Time
	token := func() (string, error) {
		mu.Lock()
		defer mu.Unlock()
		now := o.Now()
		if cached != "" && now.Sub(minted) >= 0 && now.Sub(minted) < 45*time.Minute {
			return cached, nil
		}
		signed, err := jwt(map[string]string{"alg": "ES256", "kid": o.KeyID}, map[string]any{"iss": o.TeamID, "iat": now.Unix()}, func(hash []byte) ([]byte, error) {
			r, s, err := ecdsa.Sign(rand.Reader, key, hash)
			if err != nil {
				return nil, err
			}
			sig := make([]byte, 64)
			r.FillBytes(sig[:32])
			s.FillBytes(sig[32:])
			return sig, nil
		})
		if err == nil {
			cached, minted = signed, now
		}
		return signed, err
	}

	return &provider{now: o.Now, send: func(ctx context.Context, w protocol.Wake, server string) attempt {
		bearer, err := token()
		if err != nil {
			return attempt{result: protocol.Unavailable}
		}
		body, topic, pushType, priority, expiry := applePayload(w, server, o.BundleID, o.Now())
		req, err := request(ctx, o.Endpoint+"/3/device/"+w.Token, "application/json", body)
		if err != nil {
			return attempt{result: protocol.Unavailable}
		}
		req.Header.Set("Authorization", "bearer "+bearer)
		req.Header.Set("apns-topic", topic)
		req.Header.Set("apns-push-type", pushType)
		req.Header.Set("apns-priority", priority)
		req.Header.Set("apns-expiration", expiry)
		resp, err := o.Client.Do(req)
		if err != nil {
			return attempt{result: protocol.Unavailable}
		}
		defer resp.Body.Close()
		var reply struct {
			Reason string `json:"reason"`
		}
		readReply(resp.Body, &reply)
		return appleResult(resp.StatusCode, reply.Reason, retryAfter(resp.Header, o.Now()))
	}}, nil
}

func applePayload(w protocol.Wake, server, bundle string, now time.Time) (body []byte, topic, pushType, priority, expiry string) {
	payload := map[string]any{"handle": w.Handle, "server_id": server, "aps": map[string]any{}}
	topic, pushType, priority, expiry = bundle, "voip", "10", "0"
	if w.Platform == protocol.IOSVoIP {
		topic += ".voip"
	} else {
		payload["kind"] = w.Kind
		if w.Kind == protocol.EndedElsewhere {
			payload["aps"] = map[string]int{"content-available": 1}
			pushType, priority = "background", "5"
		} else {
			payload["aps"] = map[string]any{"alert": map[string]string{"loc-key": "push_" + string(w.Kind)}, "mutable-content": 1}
			pushType = "alert"
			expiry = strconv.FormatInt(now.Add(alertTTL).Unix(), 10)
		}
	}
	body, _ = json.Marshal(payload)
	return
}

func appleResult(status int, reason string, after time.Duration) attempt {
	switch {
	case status == http.StatusOK:
		return attempt{result: protocol.Sent}
	case status == http.StatusGone && (reason == "Unregistered" || reason == "ExpiredToken"):
		return attempt{result: protocol.Gone}
	case status == http.StatusTooManyRequests:
		// TooManyRequests is the limit of one device token, the other reasons
		// are about the whole provider account.
		device := reason == "TooManyRequests"
		return attempt{result: protocol.Unavailable, retry: device, after: after, device: device}
	case status >= 500 || status == http.StatusForbidden:
		// APNs asks senders to wait 15 minutes after a 5xx. Wakes expire first.
		return attempt{result: protocol.Unavailable, after: after}
	default:
		return attempt{result: protocol.Refused}
	}
}

type FCMOptions struct {
	Client         *http.Client
	Endpoint       string
	TokenEndpoint  string
	ServiceAccount []byte
	PackageID      string
	Now            func() time.Time
}

func NewFCM(o FCMOptions) (Delivery, error) {
	var account struct {
		Type    string `json:"type"`
		Project string `json:"project_id"`
		Email   string `json:"client_email"`
		Key     string `json:"private_key"`
		KeyID   string `json:"private_key_id"`
	}
	if json.Unmarshal(o.ServiceAccount, &account) != nil || account.Type != "service_account" || account.Project == "" || account.Email == "" {
		return nil, errors.New("invalid FCM service account")
	}
	k, err := keyFromPEM([]byte(account.Key))
	key, ok := k.(*rsa.PrivateKey)
	if err != nil || !ok || key.N.BitLen() < 2048 {
		return nil, errors.New("FCM requires an RSA private key of at least 2048 bits")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Client == nil {
		o.Client = NewHTTPClient()
	}
	if o.Endpoint == "" {
		o.Endpoint = FCMEndpoint
	}
	if o.PackageID == "" {
		o.PackageID = "org.neopbx.app"
	}
	if o.TokenEndpoint == "" {
		o.TokenEndpoint = GoogleTokenEndpoint
	}

	var mu sync.Mutex
	var cached string
	var expires time.Time
	token := func(ctx context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		now := o.Now()
		if cached != "" && now.Add(time.Minute).Before(expires) {
			return cached, nil
		}
		assertion, err := jwt(map[string]string{"alg": "RS256", "typ": "JWT", "kid": account.KeyID}, map[string]any{
			"iss": account.Email, "aud": o.TokenEndpoint, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
			"scope": "https://www.googleapis.com/auth/firebase.messaging",
		}, func(hash []byte) ([]byte, error) {
			return rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash)
		})
		if err != nil {
			return "", err
		}
		form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
		req, err := request(ctx, o.TokenEndpoint, "application/x-www-form-urlencoded", []byte(form.Encode()))
		if err != nil {
			return "", err
		}
		resp, err := o.Client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		var reply struct {
			Token   string `json:"access_token"`
			Type    string `json:"token_type"`
			Expires int    `json:"expires_in"`
		}
		readReply(resp.Body, &reply)
		if resp.StatusCode != http.StatusOK || reply.Token == "" || !strings.EqualFold(reply.Type, "Bearer") || reply.Expires < 1 {
			return "", errors.New("Google authorization failed")
		}
		cached, expires = reply.Token, now.Add(time.Duration(min(reply.Expires, 3600))*time.Second)
		return cached, nil
	}
	return &provider{now: o.Now, send: func(ctx context.Context, w protocol.Wake, server string) attempt {
		bearer, err := token(ctx)
		if err != nil {
			return attempt{result: protocol.Unavailable}
		}
		body := androidPayload(w, server, o.PackageID)
		endpoint := o.Endpoint + "/v1/projects/" + url.PathEscape(account.Project) + "/messages:send"
		req, err := request(ctx, endpoint, "application/json", body)
		if err != nil {
			return attempt{result: protocol.Unavailable}
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		resp, err := o.Client.Do(req)
		if err != nil {
			return attempt{result: protocol.Unavailable}
		}
		defer resp.Body.Close()
		var reply googleReply
		readReply(resp.Body, &reply)
		if resp.StatusCode == http.StatusUnauthorized {
			mu.Lock()
			if cached == bearer {
				cached = ""
			}
			mu.Unlock()
		}
		return googleResult(resp.StatusCode, reply, retryAfter(resp.Header, o.Now()))
	}}, nil
}

func androidPayload(w protocol.Wake, server, packageID string) []byte {
	ttl := alertTTL
	if w.Kind == protocol.IncomingCall || w.Kind == protocol.EndedElsewhere {
		ttl = callTTL
	}
	body, _ := json.Marshal(map[string]any{"message": map[string]any{
		"token":   w.Token,
		"data":    map[string]any{"handle": w.Handle, "server_id": server, "kind": w.Kind},
		"android": map[string]string{"priority": "high", "restricted_package_name": packageID, "ttl": strconv.FormatInt(int64(ttl/time.Second), 10) + "s"},
	}})
	return body
}

type googleReply struct {
	Error struct {
		Details []struct {
			Type   string `json:"@type"`
			Code   string `json:"errorCode"`
			Fields []struct {
				Field string `json:"field"`
			} `json:"fieldViolations"`
		} `json:"details"`
	} `json:"error"`
}

func googleResult(status int, reply googleReply, after time.Duration) attempt {
	device := false
	for _, detail := range reply.Error.Details {
		// QUOTA_EXCEEDED is the limit of the message's target. Google uses it for
		// the project too, but that quota is far above the relay's own budget.
		if detail.Type == "type.googleapis.com/google.firebase.fcm.v1.FcmError" && detail.Code == "QUOTA_EXCEEDED" {
			device = true
		}
		if status == http.StatusNotFound && detail.Type == "type.googleapis.com/google.firebase.fcm.v1.FcmError" && detail.Code == "UNREGISTERED" {
			return attempt{result: protocol.Gone}
		}
		if status == http.StatusBadRequest && detail.Type == "type.googleapis.com/google.rpc.BadRequest" && len(detail.Fields) == 1 && detail.Fields[0].Field == "message.token" {
			return attempt{result: protocol.Gone}
		}
	}
	switch {
	case status == http.StatusOK:
		return attempt{result: protocol.Sent}
	case status == http.StatusTooManyRequests:
		return attempt{result: protocol.Unavailable, after: max(after, time.Minute), device: device}
	case status >= 500:
		return attempt{result: protocol.Unavailable, retry: true, after: after}
	case status == http.StatusUnauthorized:
		return attempt{result: protocol.Unavailable, retry: true}
	default:
		return attempt{result: protocol.Refused}
	}
}
