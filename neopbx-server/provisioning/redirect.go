package provisioning

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Redirector is a vendor's redirect service: a factory-new phone asks it
// where to go, and it answers with the URL NeoPBX gave it for the phone's
// MAC address.
type Redirector interface {
	// Assign points the phone at url, replacing what the service had.
	Assign(ctx context.Context, mac, url string) error
	// Remove takes the phone off the service.
	Remove(ctx context.Context, mac string) error
}

// The redirect services NeoPBX knows (vendor.json, redirect).
const (
	RedirectYealinkRPS = "yealink-rps"
	RedirectSnomSRAPS  = "snom-sraps"
)

// ErrRedirectNotSetUp is the error while the service's account is not
// stored in the settings.
var ErrRedirectNotSetUp = errors.New("provisioning: the redirect service's account is not set up")

// ErrRedirectNotBuilt is the error of a service NeoPBX has no client for
// yet. Snom documents the SRAPS API only inside the SRAPS portal, behind a
// sign-in; the client waits for an account (docs/provisioning.md).
var ErrRedirectNotBuilt = errors.New("provisioning: NeoPBX has no client for this redirect service yet")

// RedirectError is a refusal of the redirect service, with its words.
type RedirectError struct {
	Status  int
	Code    string
	Message string
}

func (e *RedirectError) Error() string {
	return fmt.Sprintf("redirect service: HTTP %d, %s %s", e.Status, e.Code, e.Message)
}

// RedirectUnclear reports whether the service may have taken a phone
// although asking it ended in err: no answer came, or none that says yes or
// no. After a refusal, or when the service was never reached, it took nothing.
func RedirectUnclear(err error) bool {
	if err == nil || errors.Is(err, ErrRedirectNotSetUp) || errors.Is(err, ErrRedirectNotBuilt) {
		return false
	}
	if e := (*RedirectError)(nil); errors.As(err, &e) {
		return e.Code == "" && (e.Status < 400 || e.Status >= 500)
	}
	if e := (*net.OpError)(nil); errors.As(err, &e) && e.Op == "dial" {
		return false
	}
	return true
}

// YealinkRPS is a client of Yealink's redirect service through the API of
// the Yealink Management Cloud Service (guide version 38.10.0.2, part 1,
// chapter 1.15 "Managing RPS Devices"). Every request is signed with the
// account's AccessKey (chapter 1.3, "Calculating the Signature").
type YealinkRPS struct {
	// BaseURL is https://api-dm.yealink.com:8445 for Yealink's cloud.
	BaseURL string
	// KeyID and Secret are the AccessKey ID and AccessKey Secret from
	// System Management > AccessKey of the account.
	KeyID, Secret string
	Client        *http.Client
	Now           func() time.Time
	// Nonce makes X-Ca-Nonce; nil makes 16 random bytes in hex.
	Nonce func() string
}

// YealinkRPSURL is the API's address in the guide's examples.
const YealinkRPSURL = "https://api-dm.yealink.com:8445"

// Assign adds the device with its own URL: POST
// /api/open/v1/manager/rpsDevice/batchAdd with macs and uniqueServerUrl
// (1.15.1 "Adding Devices").
func (y *YealinkRPS) Assign(ctx context.Context, mac, url string) error {
	return y.call(ctx, http.MethodPost, "/api/open/v1/manager/rpsDevice/batchAdd", nil,
		map[string]any{"macs": []string{mac}, "uniqueServerUrl": url}, nil)
}

// Remove deletes the device: POST /api/open/v1/manager/rpsDevice/batchDelete
// with macs (1.15.7 "Deleting a Batch of Devices").
func (y *YealinkRPS) Remove(ctx context.Context, mac string) error {
	return y.call(ctx, http.MethodPost, "/api/open/v1/manager/rpsDevice/batchDelete", nil,
		map[string]any{"macs": []string{mac}}, nil)
}

// Check asks whether the service knows the device: GET
// /api/open/v1/manager/rpsDevice/checkDevice?mac= (1.15.8 "Checking
// Devices"). It returns the answer's data as it comes.
func (y *YealinkRPS) Check(ctx context.Context, mac string) (json.RawMessage, error) {
	var data json.RawMessage
	err := y.call(ctx, http.MethodGet, "/api/open/v1/manager/rpsDevice/checkDevice", url.Values{"mac": {mac}}, nil, &data)
	return data, err
}

// yealinkAnswer is the envelope of every answer: ret 1 for success, -1
// with error for a refusal (chapter 1.4).
type yealinkAnswer struct {
	Ret   int             `json:"ret"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		ErrorCode int    `json:"errorCode"`
		Msg       string `json:"msg"`
		Message   string `json:"message"`
	} `json:"error"`
}

func (y *YealinkRPS) call(ctx context.Context, method, path string, query url.Values, body any, out *json.RawMessage) error {
	if y.KeyID == "" || y.Secret == "" {
		return ErrRedirectNotSetUp
	}
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
	}
	u := strings.TrimSuffix(y.BaseURL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	y.sign(req, path, query, raw)
	client := y.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var a yealinkAnswer
	if err := json.Unmarshal(data, &a); err != nil || resp.StatusCode != http.StatusOK || a.Ret < 0 {
		e := &RedirectError{Status: resp.StatusCode}
		if a.Error != nil {
			e.Code = strconv.Itoa(a.Error.ErrorCode)
			e.Message = firstString(a.Error.Msg, a.Error.Message)
		}
		return e
	}
	if out != nil {
		*out = a.Data
	}
	return nil
}

// sign adds the five headers of chapter 1.3: X-Ca-Key, X-Ca-Timestamp
// (milliseconds), X-Ca-Nonce, Content-MD5 (base64 of the body's MD5, only
// with a body) and X-Ca-Signature, the base64 of HMAC-SHA256 under the
// AccessKey Secret over StringToSign.
func (y *YealinkRPS) sign(req *http.Request, path string, query url.Values, body []byte) {
	now := time.Now
	if y.Now != nil {
		now = y.Now
	}
	nonce := ""
	if y.Nonce != nil {
		nonce = y.Nonce()
	} else {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		nonce = hex.EncodeToString(b)
	}
	contentMD5 := ""
	if len(body) > 0 {
		sum := md5.Sum(body)
		contentMD5 = base64.StdEncoding.EncodeToString(sum[:])
		req.Header.Set("Content-MD5", contentMD5)
	}
	ts := strconv.FormatInt(now().UnixMilli(), 10)
	req.Header.Set("X-Ca-Key", y.KeyID)
	req.Header.Set("X-Ca-Timestamp", ts)
	req.Header.Set("X-Ca-Nonce", nonce)
	m := hmac.New(sha256.New, []byte(y.Secret))
	m.Write([]byte(YealinkStringToSign(req.Method, contentMD5, y.KeyID, nonce, ts, path, query)))
	req.Header.Set("X-Ca-Signature", base64.StdEncoding.EncodeToString(m.Sum(nil)))
}

// YealinkStringToSign is the text the signature covers: the method, the
// headers in alphabetical order (Content-MD5 only with a body), the path
// without its first "/", and for query parameters the keys in alphabetical
// order as key=value joined by "&", where an empty value leaves only the
// key. No line break follows the last line.
func YealinkStringToSign(method, contentMD5, keyID, nonce, timestamp, path string, query url.Values) string {
	var b strings.Builder
	b.WriteString(method + "\n")
	if contentMD5 != "" {
		b.WriteString("Content-MD5:" + contentMD5 + "\n")
	}
	b.WriteString("X-Ca-Key:" + keyID + "\n")
	b.WriteString("X-Ca-Nonce:" + nonce + "\n")
	b.WriteString("X-Ca-Timestamp:" + timestamp + "\n")
	b.WriteString(strings.TrimPrefix(path, "/"))
	if len(query) > 0 {
		keys := make([]string, 0, len(query))
		for k := range query {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			v := strings.TrimSpace(query.Get(k))
			if v == "" {
				parts = append(parts, k)
			} else {
				parts = append(parts, k+"="+v)
			}
		}
		b.WriteString("\n" + strings.Join(parts, "&"))
	}
	return b.String()
}

// FakeRedirector records what it was asked, for tests. Fail makes every
// call fail with that error.
type FakeRedirector struct {
	mu       sync.Mutex
	Assigned map[string]string
	Calls    []string
	Fail     error
}

// NewFakeRedirector returns an empty fake.
func NewFakeRedirector() *FakeRedirector { return &FakeRedirector{Assigned: map[string]string{}} }

func (f *FakeRedirector) Assign(_ context.Context, mac, url string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "assign "+mac)
	if f.Fail != nil {
		return f.Fail
	}
	f.Assigned[mac] = url
	return nil
}

func (f *FakeRedirector) Remove(_ context.Context, mac string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "remove "+mac)
	if f.Fail != nil {
		return f.Fail
	}
	delete(f.Assigned, mac)
	return nil
}

// URL returns what the fake holds for a MAC address.
func (f *FakeRedirector) URL(mac string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Assigned[mac]
}

// Redirect points a phone at its own URL through its vendor's redirect
// service. With an error it names the service only when it was asked
// (RedirectUnclear).
func (s *Service) Redirect(ctx context.Context, set Settings, ph Phone) (string, error) {
	m := s.Catalog.Model(ph.Model)
	if m == nil {
		return "", ErrUnknownModel
	}
	v := s.Catalog.Vendor(m.VendorID)
	if v.Redirect == "" {
		return "", ErrRedirectNotBuilt
	}
	url, err := s.PhoneURL(set, ph)
	if err != nil {
		return "", err
	}
	r, err := s.redirector(ctx, v.Redirect)
	if err != nil {
		return "", err
	}
	return v.Redirect, r.Assign(ctx, ph.MAC, url)
}

// Unredirect takes a phone off its vendor's redirect service.
func (s *Service) Unredirect(ctx context.Context, ph Phone) error {
	if ph.Redirect == "" {
		return nil
	}
	r, err := s.redirector(ctx, ph.Redirect)
	if err != nil {
		return err
	}
	return r.Remove(ctx, ph.MAC)
}

func (s *Service) redirector(ctx context.Context, service string) (Redirector, error) {
	if s.Redirector == nil {
		return nil, ErrRedirectNotSetUp
	}
	r, err := s.Redirector(ctx, service)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, ErrRedirectNotSetUp
	}
	return r, nil
}
