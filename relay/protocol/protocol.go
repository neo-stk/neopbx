// Package protocol defines the version 1 wire format used by NeoPBX and its relay.
package protocol

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

const (
	RegisterPath    = "/v1/register"
	WakePath        = "/v1/wake"
	TimestampFormat = "2006-01-02T15:04:05.000Z"
	MaxBodyBytes    = 8192
)

type Platform string

const (
	IOSVoIP  Platform = "ios_voip"
	IOSAlert Platform = "ios_alert"
	Android  Platform = "android"
)

type Kind string

const (
	IncomingCall   Kind = "incoming_call"
	EndedElsewhere Kind = "ended_elsewhere"
	Message        Kind = "message"
	Voicemail      Kind = "voicemail"
	// Fax is a fax that arrived in a box the person reads, or the end of
	// one they sent.
	Fax Kind = "fax"
	// Knock says that the people who wait to be let into a meeting of the
	// person changed: the app reads who still waits. Android only, until the
	// iPhone app has a text for it.
	Knock Kind = "knock"
)

type Result string

const (
	Sent         Result = "sent"
	Gone         Result = "gone"
	Off          Result = "platform_off"
	Refused      Result = "provider_refused"
	Unavailable  Result = "provider_unavailable"
	Limited      Result = "rate_limited"
	Unauthorized Result = "unauthorized"
	Invalid      Result = "invalid_request"
	StaleEpoch   Result = "stale_epoch"
)

type Credential struct {
	ServerID string `json:"server_id"`
	Key      string `json:"key"`
}

type Wake struct {
	Token    string   `json:"token"`
	Platform Platform `json:"platform"`
	Kind     Kind     `json:"kind"`
	Handle   string   `json:"handle"`
}

type Answer struct {
	Result Result `json:"result"`
	Epoch  string `json:"epoch,omitempty"`
}

// Handle returns a random, opaque 128-bit identifier with no embedded metadata.
func Handle() string {
	var bytes [16]byte
	rand.Read(bytes[:])
	return base64.RawURLEncoding.EncodeToString(bytes[:])
}

func ValidHandle(value string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(b) == 16 && base64.RawURLEncoding.EncodeToString(b) == value
}

func ValidToken(platform Platform, value string) bool {
	switch platform {
	case IOSVoIP, IOSAlert:
		if len(value) < 64 || len(value) > 200 || len(value)%2 != 0 {
			return false
		}
		_, err := hex.DecodeString(value)
		return err == nil
	case Android:
		if len(value) < 32 || len(value) > 4096 {
			return false
		}
		for _, c := range value {
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("_:-.", c)) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func (w Wake) Valid() bool {
	if !ValidHandle(w.Handle) || !ValidToken(w.Platform, w.Token) {
		return false
	}
	switch w.Kind {
	case IncomingCall:
		return w.Platform != IOSAlert
	case EndedElsewhere, Message, Voicemail, Fax:
		return w.Platform != IOSVoIP
	case Knock:
		return w.Platform == Android
	default:
		return false
	}
}

func Signature(key, serverID, timestamp, nonce, epoch string, body []byte) string {
	hash := sha256.Sum256(body)
	mac := hmac.New(sha256.New, []byte(key))
	fmt.Fprintf(mac, "POST\n%s\n%s\n%s\n%s\n%s\n%x", WakePath, serverID, timestamp, nonce, epoch, hash)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Decode accepts one bounded JSON value with no additional keys or values.
func Decode(r io.Reader, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r, MaxBodyBytes+1))
	if err != nil {
		return err
	}
	if len(body) > MaxBodyBytes {
		return errors.New("body too large")
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected data after JSON")
	}
	return nil
}

// Client uses the configured relay. Its HTTP client must reject redirects to
// keep the registration key and wake credentials on the configured origin.
type Client struct {
	URL   string
	HTTP  *http.Client
	epoch atomic.Pointer[string]
}

func (c *Client) Register(ctx context.Context, registrationKey string) (Credential, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+RegisterPath, nil)
	if err != nil {
		return Credential{}, err
	}
	if registrationKey != "" {
		req.Header.Set("Authorization", "Bearer "+registrationKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Credential{}, errors.New("relay registration connection failed")
	}
	defer resp.Body.Close()
	var out Credential
	if resp.StatusCode != http.StatusCreated || Decode(resp.Body, &out) != nil || !ValidHandle(out.ServerID) || !validKey(out.Key) {
		return Credential{}, fmt.Errorf("relay registration failed (HTTP %d)", resp.StatusCode)
	}
	return out, nil
}

func validKey(key string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(key)
	return err == nil && len(b) == sha256.Size
}

func (c *Client) Send(ctx context.Context, credential Credential, wake Wake, now time.Time) (Result, error) {
	if !wake.Valid() {
		return Invalid, errors.New("invalid wake")
	}
	body, err := json.Marshal(wake)
	if err != nil {
		return Invalid, err
	}
	var epoch string
	if p := c.epoch.Load(); p != nil {
		epoch = *p
	}
	return c.send(ctx, credential, body, now, epoch, true)
}

func (c *Client) send(ctx context.Context, credential Credential, body []byte, now time.Time, epoch string, refresh bool) (Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+WakePath, bytes.NewReader(body))
	if err != nil {
		return Invalid, err
	}
	req.Header.Set("Content-Type", "application/json")
	stamp, nonce := now.UTC().Format(TimestampFormat), Handle()
	req.Header.Set("X-Neopbx-Server", credential.ServerID)
	req.Header.Set("X-Neopbx-Timestamp", stamp)
	req.Header.Set("X-Neopbx-Nonce", nonce)
	req.Header.Set("X-Neopbx-Epoch", epoch)
	req.Header.Set("X-Neopbx-Signature", Signature(credential.Key, credential.ServerID, stamp, nonce, epoch, body))
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Unavailable, errors.New("relay wake connection failed")
	}
	defer resp.Body.Close()
	var out Answer
	if Decode(resp.Body, &out) != nil {
		return Unavailable, fmt.Errorf("relay wake returned HTTP %d", resp.StatusCode)
	}
	if refresh && resp.StatusCode == http.StatusConflict && out.Result == StaleEpoch && ValidHandle(out.Epoch) {
		c.epoch.Store(&out.Epoch)
		return c.send(ctx, credential, body, now, out.Epoch, false)
	}
	if resp.StatusCode == http.StatusOK && (out.Result == Sent || out.Result == Gone) {
		return out.Result, nil
	}
	if !out.Result.Valid() || out.Result == Sent || out.Result == Gone {
		return Unavailable, fmt.Errorf("relay wake returned HTTP %d", resp.StatusCode)
	}
	return out.Result, fmt.Errorf("relay wake: %s", out.Result)
}

func (r Result) Valid() bool {
	switch r {
	case Sent, Gone, Off, Refused, Unavailable, Limited, Unauthorized, Invalid:
		return true
	}
	return false
}
