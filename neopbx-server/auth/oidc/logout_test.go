package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// logoutRig is a client of a provider with one key, and what it was asked.
type logoutRig struct {
	client      *Client
	key, other  *rsa.PrivateKey
	now         time.Time
	reads       atomic.Int64
	down        atomic.Bool
	issuer, kid string
}

func newLogoutRig(t *testing.T) *logoutRig {
	t.Helper()
	g := &logoutRig{now: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC), kid: "k1"}
	g.key, _ = rsa.GenerateKey(rand.Reader, 2048)
	g.other, _ = rsa.GenerateKey(rand.Reader, 2048)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		g.reads.Add(1)
		if g.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: g.key.Public(), KeyID: g.kid, Use: "sig"}}})
	}))
	t.Cleanup(srv.Close)
	g.issuer = srv.URL
	c, err := New(t.Context(), Config{Issuer: srv.URL, ClientID: "neopbx", AuthorizationURL: srv.URL + "/authorize", TokenURL: srv.URL + "/token",
		JWKSURL: srv.URL + "/jwks"}, srv.Client(), func() time.Time { return g.now })
	if err != nil {
		t.Fatal(err)
	}
	g.client = c
	return g
}

// token signs a logout token that is good but for how it is signed.
func (g *logoutRig) token(t *testing.T, alg jose.SignatureAlgorithm, key any, kid string, o *jose.SignerOptions) string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"iss": g.issuer, "aud": "neopbx", "iat": g.now.Unix(), "exp": g.now.Add(time.Minute).Unix(), "jti": "one",
		"sub": "p1", "events": map[string]any{logoutEvent: map[string]any{}}})
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: jose.JSONWebKey{Key: key, KeyID: kid}}, o)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := s.Sign(body)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := signed.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Only a key of the provider's own set proves a logout token, never the
// public key as a shared secret or a key the token brings along, and a
// token that names its type is a logout token or a plain JWT.
func TestALogoutTokenIsSignedByAKeyOfTheProvider(t *testing.T) {
	g := newLogoutRig(t)
	public, err := x509.MarshalPKIXPublicKey(g.key.Public())
	if err != nil {
		t.Fatal(err)
	}
	typed := func(typ jose.ContentType) *jose.SignerOptions { return (&jose.SignerOptions{}).WithType(typ) }
	for _, tc := range []struct {
		what, token string
		good        bool
	}{
		{"the provider's key", g.token(t, jose.RS256, g.key, "k1", nil), true},
		{"typ logout+jwt", g.token(t, jose.RS256, g.key, "k1", typed("logout+jwt")), true},
		{"typ JWT", g.token(t, jose.RS256, g.key, "k1", typed("JWT")), true},
		{"typ of an access token", g.token(t, jose.RS256, g.key, "k1", typed("at+jwt")), false},
		{"an HMAC with the public key", g.token(t, jose.HS256, public, "k1", nil), false},
		{"another key under the provider's kid", g.token(t, jose.RS256, g.other, "k1", nil), false},
		{"another key without a kid", g.token(t, jose.RS256, g.other, "", nil), false},
		{"another key in the token itself", g.token(t, jose.RS256, g.other, "k1", &jose.SignerOptions{EmbedJWK: true}), false},
	} {
		if _, err := g.client.VerifyLogout(t.Context(), tc.token); (err == nil) != tc.good || err != nil && !errors.Is(err, ErrToken) {
			t.Errorf("%s: %v", tc.what, err)
		}
	}
}

// Tokens nobody can check make the server read the provider's keys once a
// minute at most, and every few seconds while that fails; a caller who
// hangs up does not count as a failure of the provider.
func TestLogoutTokensDoNotMakeTheServerAskTheProviderMoreOften(t *testing.T) {
	g := newLogoutRig(t)
	unknown := g.token(t, jose.RS256, g.other, "unknown", nil)
	burst := func(what string, want error) {
		t.Helper()
		before := g.reads.Load()
		for range 20 {
			if _, err := g.client.VerifyLogout(t.Context(), unknown); !errors.Is(err, want) {
				t.Fatalf("%s: %v", what, err)
			}
		}
		if n := g.reads.Load() - before; n > 1 {
			t.Errorf("%s: 20 tokens made %d reads of the keys", what, n)
		}
	}
	g.down.Store(true)
	burst("no keys yet, provider down", ErrProvider)
	g.down.Store(false)
	g.now = g.now.Add(keyRetry)
	burst("provider up again", ErrToken)
	g.down.Store(true)
	g.now = g.now.Add(keyRefresh)
	burst("keys known, provider down", ErrToken)

	// The provider changed its key; the first to ask hangs up at once
	g.down.Store(false)
	g.kid = "k2"
	g.now = g.now.Add(keyRefresh)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	_, _ = g.client.VerifyLogout(gone, unknown)
	if _, err := g.client.VerifyLogout(t.Context(), g.token(t, jose.RS256, g.key, "k2", nil)); err != nil {
		t.Errorf("the provider's new key: %v", err)
	}
}

// Only a request that went out can have replaced the refresh token: an
// answer that is lost then says so, a connection that was never made or
// not trusted does not (#2645).
func TestOnlyARequestThatWentOutCanLoseItsAnswer(t *testing.T) {
	drop := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	plain, secure, gone := httptest.NewServer(drop), httptest.NewTLSServer(drop), httptest.NewServer(drop)
	t.Cleanup(plain.Close)
	t.Cleanup(secure.Close)
	gone.Close()
	for _, c := range []struct {
		what, url string
		client    *http.Client
		lost      bool
	}{
		{"the connection breaks after the request", plain.URL, plain.Client(), true},
		{"the same over TLS", secure.URL, secure.Client(), true},
		{"a certificate that is not trusted", secure.URL, &http.Client{}, false},
		{"nobody listens", gone.URL, &http.Client{}, false},
	} {
		p, err := New(t.Context(), Config{Issuer: c.url, ClientID: "neopbx", AuthorizationURL: c.url + "/authorize", TokenURL: c.url + "/token",
			JWKSURL: c.url + "/jwks"}, c.client, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Refresh(t.Context(), "r1")
		if !errors.Is(err, ErrProvider) || errors.Is(err, ErrAnswerLost) != c.lost {
			t.Errorf("%s: %v", c.what, err)
		}
	}
}
