package gateway

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/sbc"
)

// PairOptions are the inputs of a pairing.
type PairOptions struct {
	// Server is the console's address: https://pbx.example.com.
	Server string
	// Code is the one-time code from the console.
	Code string
	// Pin is the pin of the server's certificate, for a server whose
	// certificate no public authority signed; empty trusts the system's
	// roots only.
	Pin string
	// Roots replaces the system's roots (tests).
	Roots   *x509.CertPool
	Version string
}

// ParseServer reads the server's address: https, a host, no path.
func ParseServer(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("%q is no server address: give it as https://pbx.example.com", s)
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("the server's address must start with https://, not %s://", u.Scheme)
	}
	u.Path, u.RawQuery, u.Fragment = "", "", ""
	return u, nil
}

// httpClient is the gateway's client toward the server, with the rule of
// sbc.ClientTLS.
func httpClient(u *url.URL, roots *x509.CertPool, pins func() []string) *http.Client {
	tr := &http.Transport{
		TLSClientConfig:     sbc.ClientTLS(u.Hostname(), roots, pins),
		TLSHandshakeTimeout: 10 * time.Second,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		Proxy:               http.ProxyFromEnvironment,
	}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// ServerError is a refusal of the server with its code.
type ServerError struct {
	Status  int
	Code    string
	Message string
}

func (e *ServerError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("the server refused: %s (HTTP %d, %s)", e.Message, e.Status, e.Code)
	}
	return fmt.Sprintf("the server refused with HTTP %d %s", e.Status, e.Code)
}

// Pair redeems the code at the server and returns the state to save.
func Pair(ctx context.Context, o PairOptions) (State, error) {
	u, err := ParseServer(o.Server)
	if err != nil {
		return State{}, err
	}
	code, ok := sbc.NormalizeCode(o.Code)
	if !ok {
		return State{}, errors.New("the code is 20 letters and digits, as the console shows it")
	}
	var pins []string
	if o.Pin != "" {
		p, ok := sbc.NormalizePin(o.Pin)
		if !ok {
			return State{}, errors.New("the pin is sha256: and 64 hex digits, as the console shows it")
		}
		pins = []string{p}
	}
	host, _ := os.Hostname()
	body, _ := json.Marshal(sbc.PairRequest{Code: code, Version: o.Version, Host: host, Arch: runtime.GOARCH})
	client := httpClient(u, o.Roots, func() []string { return pins })
	untrusted := func(err error) error {
		if errors.Is(err, sbc.ErrUntrusted) || strings.Contains(err.Error(), "not trusted") {
			return fmt.Errorf("%w: give the pin the console shows with --pin", err)
		}
		return err
	}
	// The console takes a write without an API token only with its CSRF
	// token, which the sign-in state hands out with its cookie, as to a
	// browser.
	client.Jar, _ = cookiejar.New(nil)
	csrf, err := csrfToken(ctx, client, u)
	if err != nil {
		return State{}, untrusted(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String()+sbc.PairPath, bytes.NewReader(body))
	if err != nil {
		return State{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(csrfHeader, csrf)
	resp, err := client.Do(req)
	if err != nil {
		return State{}, untrusted(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return State{}, err
	}
	var env struct {
		Success bool            `json:"success"`
		Data    sbc.PairAnswer  `json:"data"`
		Error   string          `json:"error"`
		Code    string          `json:"code"`
		Extra   json.RawMessage `json:"-"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return State{}, fmt.Errorf("the server answered HTTP %d with no JSON: is %s a NeoPBX server?", resp.StatusCode, u)
	}
	if !env.Success || resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return State{}, &ServerError{Status: resp.StatusCode, Code: env.Code, Message: env.Error}
	}
	d := env.Data
	if d.Secret == "" || d.SiteID == "" {
		return State{}, errors.New("the server's answer has no secret")
	}
	all := append([]string{}, pins...)
	for _, p := range d.Pins {
		if n, ok := sbc.NormalizePin(p); ok {
			all = append(all, n)
		}
	}
	return State{Server: u.String(), SiteID: d.SiteID, SiteName: d.SiteName, Secret: d.Secret, TunnelPort: d.TunnelPort, Pins: all,
		Settings: d.Settings}, nil
}

// csrfHeader carries the CSRF token of a write (console/csrf).
const csrfHeader = "X-CSRF-Token"

// statePath answers the sign-in state with a CSRF token, to anyone.
const statePath = "/api/auth/state"

// csrfToken fetches a CSRF token and leaves its cookie in the client's jar.
func csrfToken(ctx context.Context, c *http.Client, u *url.URL) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String()+statePath, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var env struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&env); err != nil || env.Data.CSRFToken == "" {
		return "", fmt.Errorf("the server answered HTTP %d with no sign-in state: is %s a NeoPBX server?", resp.StatusCode, u)
	}
	return env.Data.CSRFToken, nil
}
