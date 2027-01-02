package appsession

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// ErrInvalid is the same refusal for invalid, expired or unknown app credentials.
var ErrInvalid = errors.New("app session: invalid credential")

const proofWindow = time.Minute

var encoding = base64.RawURLEncoding.Strict()

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return encoding.EncodeToString(sum[:])
}

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// AccessToken reads a DPoP authorization header. A malformed header with that
// scheme still selects app authentication and is refused there.
func AccessToken(r *http.Request) (string, bool) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return strings.TrimSpace(token), strings.EqualFold(scheme, "DPoP")
}

// Target is the public HTTP URL a proof signs. A WebSocket upgrade signs its
// HTTPS (or local HTTP) handshake URL. Query strings are excluded by RFC 9449.
func Target(r *http.Request, scheme, host string) string {
	u := url.URL{Scheme: scheme, Host: strings.ToLower(host), Path: r.URL.Path, RawPath: r.URL.RawPath}
	if u.Port() == "443" && scheme == "https" || u.Port() == "80" && scheme == "http" {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	return u.String()
}

type jwk struct {
	Type  string `json:"kty"`
	Curve string `json:"crv"`
	X     string `json:"x"`
	Y     string `json:"y"`
	D     string `json:"d,omitempty"`
}

type header struct {
	Type string `json:"typ"`
	Alg  string `json:"alg"`
	Key  jwk    `json:"jwk"`
}

type claims struct {
	ID     string `json:"jti"`
	Method string `json:"htm"`
	Target string `json:"htu"`
	Issued int64  `json:"iat"`
	Hash   string `json:"ath"`
}

// Prove verifies an ES256 DPoP proof, consumes its jti and returns the
// RFC 7638 thumbprint of the install key. token is empty on public requests
// that do not present a token, and the access or refresh token otherwise.
func (s *Store) Prove(ctx context.Context, jwt, method, target, token string) (string, error) {
	if len(jwt) > 2048 {
		return "", ErrInvalid
	}
	head, rest, ok := strings.Cut(jwt, ".")
	if !ok {
		return "", ErrInvalid
	}
	body, sig, ok := strings.Cut(rest, ".")
	if !ok {
		return "", ErrInvalid
	}
	hb, err := encoding.DecodeString(head)
	if err != nil {
		return "", ErrInvalid
	}
	var h header
	if json.Unmarshal(hb, &h) != nil || h.Type != "dpop+jwt" || h.Alg != "ES256" ||
		h.Key.Type != "EC" || h.Key.Curve != "P-256" || h.Key.D != "" {
		return "", ErrInvalid
	}
	x, xerr := encoding.DecodeString(h.Key.X)
	y, yerr := encoding.DecodeString(h.Key.Y)
	signature, serr := encoding.DecodeString(sig)
	if xerr != nil || yerr != nil || serr != nil || len(x) != 32 || len(y) != 32 || len(signature) != 64 {
		return "", ErrInvalid
	}
	key := ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
	if _, err := key.ECDH(); err != nil {
		return "", ErrInvalid
	}
	hash := sha256.Sum256([]byte(head + "." + body))
	if !ecdsa.Verify(&key, hash[:],
		new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		return "", ErrInvalid
	}
	b, err := encoding.DecodeString(body)
	if err != nil {
		return "", ErrInvalid
	}
	var c claims
	now := s.now()
	if json.Unmarshal(b, &c) != nil || c.Method != method || c.Target != target || len(c.ID) < 16 || len(c.ID) > 100 ||
		c.Issued < now.Add(-proofWindow).Unix() || c.Issued > now.Add(proofWindow).Unix() {
		return "", ErrInvalid
	}
	want := ""
	if token != "" {
		want = digest(token)
	}
	if !equal(c.Hash, want) {
		return "", ErrInvalid
	}
	// The coordinates have already passed strict base64url decoding.
	thumbprint := digest(`{"crv":"P-256","kty":"EC","x":"` + h.Key.X + `","y":"` + h.Key.Y + `"}`)
	res, err := s.db.Exec(ctx, `INSERT INTO app_proofs (id, seen_at) VALUES (?, ?) ON CONFLICT (id) DO NOTHING`,
		digest(thumbprint+":"+c.ID), store.TimeValue(now))
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		if err != nil {
			return "", err
		}
		return "", ErrInvalid
	}
	return thumbprint, nil
}

// SecureOrigin accepts HTTPS and loopback HTTP for local development.
func SecureOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		u.Path != "" && u.Path != "/" || strings.ContainsAny(raw, "\\#") {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Host)
	if u.Port() == "443" && scheme == "https" || u.Port() == "80" && scheme == "http" {
		host = strings.TrimSuffix(host, ":"+u.Port())
	}
	ip := net.ParseIP(u.Hostname())
	loopback := strings.EqualFold(u.Hostname(), "localhost") || ip != nil && ip.IsLoopback()
	if scheme != "https" && !(scheme == "http" && loopback) {
		return "", false
	}
	return scheme + "://" + host, true
}
