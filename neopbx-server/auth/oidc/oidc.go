// Package oidc is the OpenID Connect client (relying party) NeoPBX signs
// people in with: the authorization code flow with state, nonce and PKCE,
// discovery, the token exchange and the ID token's check against the
// provider's published keys. It keeps nothing about sign-ins in progress;
// console/identity stores state, nonce and verifier and calls it.
//
// An ID token passes only when every one of these holds: it is a JWS with
// one signature in one of SigningAlgorithms (never "none" or an HMAC),
// signed by a key of the provider's JWKS; iss is the provider's issuer; aud
// names the client ID (and azp is the client ID when aud names others
// too); exp is not past and iat not ahead, each with Leeway; nonce is the
// one of this sign-in; sub is set; and auth_time is within MaxAge when the
// sign-in asked for one.
package oidc

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// SigningAlgorithms are the ID token signatures the client accepts.
var SigningAlgorithms = []jose.SignatureAlgorithm{
	jose.RS256, jose.RS384, jose.RS512, jose.PS256, jose.PS384, jose.PS512,
	jose.ES256, jose.ES384, jose.ES512, jose.EdDSA,
}

// Leeway is the clock difference allowed for exp and iat.
const Leeway = time.Minute

// maxBody is the largest answer read from a provider. A provider may send
// a person's picture inline in the ID token and the userinfo answer (a
// data: address of up to about 1.5 MB each), so an answer with one must
// still fit.
const maxBody = 4 << 20

// The refusals of a sign-in. Each error of Exchange and Verify wraps one,
// so the caller can say what went wrong without the details.
var (
	// ErrProvider: the provider could not be reached or answered badly.
	ErrProvider = errors.New("oidc: the provider did not answer as expected")
	// ErrToken: the ID token did not pass a check.
	ErrToken = errors.New("oidc: the ID token was refused")
	// ErrNotSignedInAgain: the sign-in asked for MaxAge and the token's
	// auth_time is older. It wraps ErrToken.
	ErrNotSignedInAgain = fmt.Errorf("%w: the provider did not sign the person in again", ErrToken)
	// ErrNoAuthTime: the sign-in asked for MaxAge and the token says
	// nothing of when the person signed in (no auth_time). It wraps
	// ErrToken.
	ErrNoAuthTime = fmt.Errorf("%w: the provider did not say when the person signed in (no auth_time)", ErrToken)
)

// Config is one provider as the client needs it.
type Config struct {
	// Issuer is the provider's issuer identifier; discovery reads
	// Issuer + "/.well-known/openid-configuration".
	Issuer       string
	ClientID     string
	ClientSecret string
	// Scopes always include openid.
	Scopes []string
	// Endpoints typed by an admin; each one set wins over discovery.
	AuthorizationURL string
	TokenURL         string
	UserinfoURL      string
	JWKSURL          string
	EndSessionURL    string
}

// Metadata is what discovery reads.
type Metadata struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	UserinfoEndpoint      string   `json:"userinfo_endpoint"`
	JWKSURI               string   `json:"jwks_uri"`
	EndSessionEndpoint    string   `json:"end_session_endpoint"`
	TokenAuthMethods      []string `json:"token_endpoint_auth_methods_supported"`
	// ClaimsSupported is the claims the provider says it sends; often
	// left out.
	ClaimsSupported []string `json:"claims_supported"`
	// ClaimsParameterSupported: the provider takes the claims request
	// parameter (OpenID Connect Core 1.0, 5.5). Left out means no.
	ClaimsParameterSupported bool `json:"claims_parameter_supported"`
}

// NeverVerifiesAddresses reports whether the discovery document lists the
// claims the provider sends and email_verified is not among them: such a
// provider never says an address is verified.
func (m Metadata) NeverVerifiesAddresses() bool {
	if len(m.ClaimsSupported) == 0 {
		return false
	}
	for _, c := range m.ClaimsSupported {
		if c == "email_verified" {
			return false
		}
	}
	return true
}

// Discover reads the provider's discovery document. Its issuer must be
// the one asked for, and it must name the authorization, token and JWKS
// endpoints.
func Discover(ctx context.Context, client *http.Client, issuer string) (Metadata, error) {
	u := strings.TrimRight(issuer, "/") + "/.well-known/openid-configuration"
	var m Metadata
	if err := getJSON(ctx, client, u, "", &m); err != nil {
		return Metadata{}, err
	}
	if m.Issuer != issuer {
		return Metadata{}, fmt.Errorf("%w: the discovery document names the issuer %q, not %q", ErrProvider, m.Issuer, issuer)
	}
	if m.AuthorizationEndpoint == "" || m.TokenEndpoint == "" || m.JWKSURI == "" {
		return Metadata{}, fmt.Errorf("%w: the discovery document lacks an endpoint", ErrProvider)
	}
	// The browser is sent to the authorization and sign-out endpoints, so a
	// javascript: or data: address from the provider must never pass
	for _, e := range []string{m.AuthorizationEndpoint, m.TokenEndpoint, m.UserinfoEndpoint, m.JWKSURI, m.EndSessionEndpoint} {
		if e != "" && !webURL(e) {
			return Metadata{}, fmt.Errorf("%w: the discovery document names an endpoint that is no http or https address", ErrProvider)
		}
	}
	return m, nil
}

// webURL reports whether s is an absolute http or https address with a host.
func webURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func getJSON(ctx context.Context, client *http.Client, u, bearer string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrProvider, err)
	}
	req.Header.Set("Accept", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrProvider, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrProvider, err)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %s answered %d", ErrProvider, u, res.StatusCode)
	}
	// Numbers stay as written, as in the ID token's claims (Text)
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrProvider, u, err)
	}
	return nil
}

// Client signs people in through one provider. It is safe for concurrent
// use; console/identity keeps one per provider and setting.
type Client struct {
	cfg  Config
	meta Metadata
	http *http.Client
	now  func() time.Time
	mu   sync.Mutex
	keys *jose.JSONWebKeySet
	// keysAt is when the keys were last asked for, and keysErr why that
	// failed, nil when it did not
	keysAt  time.Time
	keysErr error
}

// keyRefresh is how often the keys are read again at most when a token
// names a key the client does not know, and keyRetry after a read that
// failed. Anyone can send a logout token, so what it says never makes the
// server ask the provider more often.
const (
	keyRefresh = time.Minute
	keyRetry   = 5 * time.Second
)

// New makes a client: discovery unless every endpoint it needs was typed,
// then the endpoints typed win. now is the clock of the token checks.
func New(ctx context.Context, cfg Config, client *http.Client, now func() time.Time) (*Client, error) {
	if now == nil {
		now = time.Now
	}
	m := Metadata{Issuer: cfg.Issuer}
	if cfg.AuthorizationURL == "" || cfg.TokenURL == "" || cfg.JWKSURL == "" {
		var err error
		if m, err = Discover(ctx, client, cfg.Issuer); err != nil {
			return nil, err
		}
	}
	for _, o := range []struct {
		dst *string
		v   string
	}{
		{&m.AuthorizationEndpoint, cfg.AuthorizationURL}, {&m.TokenEndpoint, cfg.TokenURL},
		{&m.UserinfoEndpoint, cfg.UserinfoURL}, {&m.JWKSURI, cfg.JWKSURL}, {&m.EndSessionEndpoint, cfg.EndSessionURL},
	} {
		if o.v != "" {
			*o.dst = o.v
		}
	}
	return &Client{cfg: cfg, meta: m, http: client, now: now}, nil
}

// Metadata is the endpoints the client uses.
func (c *Client) Metadata() Metadata { return c.meta }

// RandomText is n random bytes as unpadded base64url, for state, nonce
// and the PKCE verifier.
func RandomText(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Challenge is the S256 code challenge of a PKCE verifier.
func Challenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// AuthRequest is what one sign-in sends to the provider.
type AuthRequest struct {
	// RedirectURL is where the provider sends the browser back to; the
	// exchange sends the same.
	RedirectURL  string
	State, Nonce string
	// Verifier is the PKCE verifier; "" sends no challenge.
	Verifier string
	// MaxAge, when set, asks the provider to sign the person in again if
	// their sign-in there is older (step-up); the token then must carry
	// auth_time. It goes out in whole seconds, rounded up: a part of a
	// second never becomes max_age=0, which providers read differently
	// (authentik takes 0 for "no limit" and only its prompt=login rule
	// applies).
	MaxAge time.Duration
	// Prompt is sent as it is ("login", "select_account"), "" for none.
	Prompt string
	// Offline asks for a refresh token (scope offline_access), with which
	// Refresh later asks whether the person may still sign in.
	Offline bool
}

// AuthURL is where the browser goes to sign in.
func (c *Client) AuthURL(r AuthRequest) string {
	asked := c.cfg.Scopes
	if r.Offline {
		asked = append(slices.Clone(asked), "offline_access")
	}
	q := url.Values{
		"response_type": {"code"},
		"client_id":     {c.cfg.ClientID},
		"redirect_uri":  {r.RedirectURL},
		"scope":         {strings.Join(scopes(asked), " ")},
		"state":         {r.State},
		"nonce":         {r.Nonce},
	}
	if r.Verifier != "" {
		q.Set("code_challenge", Challenge(r.Verifier))
		q.Set("code_challenge_method", "S256")
	}
	if r.MaxAge > 0 {
		q.Set("max_age", strconv.FormatInt(int64((r.MaxAge+time.Second-1)/time.Second), 10))
	}
	if r.Prompt != "" {
		q.Set("prompt", r.Prompt)
	}
	if c.meta.ClaimsParameterSupported {
		// auth_time as an essential claim: a provider that takes the
		// claims parameter sends it even where it is not on by default
		// (OpenID Connect Core 1.0, 5.5.1). Microsoft Entra ID does not
		// say it takes the parameter; there an administrator adds the
		// optional claim.
		q.Set("claims", authTimeClaims)
	}
	sep := "?"
	if strings.Contains(c.meta.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	return c.meta.AuthorizationEndpoint + sep + q.Encode()
}

// authTimeClaims is the claims request parameter that asks for auth_time
// in the ID token.
const authTimeClaims = `{"id_token":{"auth_time":{"essential":true}}}`

// scopes are the configured scopes with openid first.
func scopes(list []string) []string {
	out := []string{"openid"}
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" && s != "openid" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// EndSessionURL is the provider's sign-out address for a person coming
// back to returnTo, "" when the provider has none.
func (c *Client) EndSessionURL(returnTo string) string {
	if c.meta.EndSessionEndpoint == "" {
		return ""
	}
	q := url.Values{"client_id": {c.cfg.ClientID}}
	if returnTo != "" {
		q.Set("post_logout_redirect_uri", returnTo)
	}
	sep := "?"
	if strings.Contains(c.meta.EndSessionEndpoint, "?") {
		sep = "&"
	}
	return c.meta.EndSessionEndpoint + sep + q.Encode()
}

// Identity is a person the provider signed in.
type Identity struct {
	// Subject is the provider's id of the person (sub).
	Subject string
	// Claims are the ID token's claims, with the userinfo endpoint's on
	// top when it answered.
	Claims map[string]any
	// Userinfo is set when the userinfo endpoint answered: a claim that is
	// in neither answer is then one the provider does not give.
	Userinfo bool
	// AuthTime is the ID token's auth_time, zero when it has none.
	AuthTime time.Time
	// SessionID is the ID token's sid, the provider's own session the
	// person signed in with, "" when it has none. A logout token names it.
	SessionID string
	// RefreshToken is the token answer's, "" without one. It is a secret:
	// kept sealed, never logged.
	RefreshToken string
	// Elsewhere are the claims the signed ID token names as too large to be in
	// it (_claim_names, OpenID Connect Core 1.0, 5.6.2). Microsoft Entra ID
	// does so for the groups of a person in many of them.
	Elsewhere map[string]any
	// NotGranted are the scopes the server asks for that the token answer,
	// where it names the granted ones, lacks. A provider names them when they
	// differ from the ones in the request it got (RFC 6749, 5.1).
	NotGranted []string
	// ScopeNamed is set when the token answer names the granted scopes at all.
	ScopeNamed bool
}

// ExchangeRequest is the provider's answer and what the sign-in kept.
type ExchangeRequest struct {
	Code, Verifier, Nonce, RedirectURL string
	// MaxAge is the AuthRequest's.
	MaxAge time.Duration
}

// Exchange trades the code for tokens, checks the ID token (Verify) and
// adds the userinfo claims. The userinfo answer must name the same sub.
func (c *Client) Exchange(ctx context.Context, x ExchangeRequest) (Identity, error) {
	form := url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {x.Code},
		"redirect_uri": {x.RedirectURL},
	}
	if x.Verifier != "" {
		form.Set("code_verifier", x.Verifier)
	}
	status, body, err := c.askToken(ctx, form)
	if err != nil {
		return Identity{}, err
	}
	if status != http.StatusOK {
		return Identity{}, fmt.Errorf("%w: the token endpoint answered %d", ErrProvider, status)
	}
	var tokens struct {
		AccessToken  string `json:"access_token"`
		IDToken      string `json:"id_token"`
		RefreshToken string `json:"refresh_token"`
		// Of any type: only a text counts, and no other stops a sign-in
		Scope any `json:"scope"`
	}
	if err := json.Unmarshal(body, &tokens); err != nil {
		return Identity{}, fmt.Errorf("%w: the token answer: %v", ErrProvider, err)
	}
	if tokens.IDToken == "" {
		return Identity{}, fmt.Errorf("%w: the token answer has no ID token", ErrToken)
	}
	claims, err := c.Verify(ctx, tokens.IDToken, x.Nonce, x.MaxAge)
	if err != nil {
		return Identity{}, err
	}
	id := Identity{Subject: claims["sub"].(string), Claims: claims, RefreshToken: tokens.RefreshToken}
	// The signed token's sid, before the userinfo answer goes on top
	id.SessionID, _ = claims["sid"].(string)
	id.Elsewhere, _ = claims["_claim_names"].(map[string]any)
	if text, _ := tokens.Scope.(string); strings.TrimSpace(text) != "" {
		granted := strings.Fields(text)
		id.ScopeNamed = true
		id.NotGranted = slices.DeleteFunc(scopes(c.cfg.Scopes), func(s string) bool { return slices.Contains(granted, s) })
	}
	id.AuthTime, _ = numericDate(claims["auth_time"])
	if c.meta.UserinfoEndpoint != "" && tokens.AccessToken != "" {
		var info map[string]any
		if err := getJSON(ctx, c.http, c.meta.UserinfoEndpoint, tokens.AccessToken, &info); err != nil {
			return Identity{}, err
		}
		if sub, _ := info["sub"].(string); sub != id.Subject {
			return Identity{}, fmt.Errorf("%w: the userinfo answer is about another person", ErrToken)
		}
		// email_verified speaks of the email claim: an answer that names
		// another address without its own email_verified does not keep
		// the ID token's
		if e, ok := info["email"].(string); ok {
			if _, says := info["email_verified"]; !says && !strings.EqualFold(strings.TrimSpace(e), strings.TrimSpace(Text(id.Claims, "email"))) {
				delete(id.Claims, "email_verified")
			}
		}
		for k, v := range info {
			switch k {
			case "iss", "aud", "exp", "iat", "nonce", "azp", "auth_time", "sid":
				continue
			}
			id.Claims[k] = v
		}
		id.Userinfo = true
	}
	return id, nil
}

// askToken sends a form to the token endpoint with the client's
// credentials and answers the status and the body.
func (c *Client) askToken(ctx context.Context, form url.Values) (int, []byte, error) {
	usePost := c.cfg.ClientSecret != "" && len(c.meta.TokenAuthMethods) > 0 &&
		!slices.Contains(c.meta.TokenAuthMethods, "client_secret_basic") && slices.Contains(c.meta.TokenAuthMethods, "client_secret_post")
	if c.cfg.ClientSecret == "" || usePost {
		form.Set("client_id", c.cfg.ClientID)
	}
	if usePost {
		form.Set("client_secret", c.cfg.ClientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.meta.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %v", ErrProvider, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if c.cfg.ClientSecret != "" && !usePost {
		req.SetBasicAuth(url.QueryEscape(c.cfg.ClientID), url.QueryEscape(c.cfg.ClientSecret))
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	return res.StatusCode, body, nil
}

// Verify checks an ID token as the package comment says and returns its
// claims.
func (c *Client) Verify(ctx context.Context, raw, nonce string, maxAge time.Duration) (map[string]any, error) {
	claims, err := c.signedClaims(ctx, raw)
	if err != nil {
		return nil, err
	}
	if err := c.checkClaims(claims, nonce, maxAge); err != nil {
		return nil, err
	}
	return claims, nil
}

// signedClaims reads the claims of a token one key of the provider signed.
// With types, a token that names its type (typ) must name one of them.
func (c *Client) signedClaims(ctx context.Context, raw string, types ...string) (map[string]any, error) {
	jws, err := jose.ParseSigned(raw, SigningAlgorithms)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrToken, err)
	}
	if len(jws.Signatures) != 1 {
		return nil, fmt.Errorf("%w: not one signature", ErrToken)
	}
	if typ, has := jws.Signatures[0].Header.ExtraHeaders[jose.HeaderType]; has && len(types) > 0 {
		s, _ := typ.(string)
		if !slices.Contains(types, strings.TrimPrefix(strings.ToLower(s), "application/")) {
			return nil, fmt.Errorf("%w: another type of token", ErrToken)
		}
	}
	kid := jws.Signatures[0].Header.KeyID
	payload, err := c.verifySignature(ctx, jws, kid)
	if err != nil {
		return nil, err
	}
	var claims map[string]any
	dec := json.NewDecoder(strings.NewReader(string(payload)))
	dec.UseNumber()
	if err := dec.Decode(&claims); err != nil {
		return nil, fmt.Errorf("%w: the claims: %v", ErrToken, err)
	}
	return claims, nil
}

// verifySignature checks the signature with the provider's key of that
// kid (every key of the set without one), reading the keys again once
// when the kid is unknown.
func (c *Client) verifySignature(ctx context.Context, jws *jose.JSONWebSignature, kid string) ([]byte, error) {
	for attempt := 0; attempt < 2; attempt++ {
		set, err := c.keySet(ctx, attempt == 1)
		if err != nil {
			return nil, err
		}
		candidates := set.Keys
		if kid != "" {
			candidates = set.Key(kid)
		}
		for _, k := range candidates {
			if !k.IsPublic() || (k.Use != "" && k.Use != "sig") {
				continue
			}
			if payload, err := jws.Verify(k); err == nil {
				return payload, nil
			}
		}
		if kid == "" || len(candidates) > 0 {
			break
		}
	}
	return nil, fmt.Errorf("%w: no key of the provider signed it", ErrToken)
}

// keySet is the provider's JWKS, read at the first use and again when
// fresh is set, at most every keyRefresh, or keyRetry after a failure.
func (c *Client) keySet(ctx context.Context, fresh bool) (*jose.JSONWebKeySet, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	wait := keyRefresh
	if c.keysErr != nil {
		wait = keyRetry
	}
	recent := !c.keysAt.IsZero() && c.now().Sub(c.keysAt) < wait
	if c.keys != nil && (!fresh || recent) {
		return c.keys, nil
	}
	if recent {
		return nil, c.keysErr
	}
	var set jose.JSONWebKeySet
	// The answer is for everybody, so a caller who hangs up does not end it
	c.keysErr = getJSON(context.WithoutCancel(ctx), c.http, c.meta.JWKSURI, "", &set)
	c.keysAt = c.now()
	if c.keysErr == nil {
		c.keys = &set
	}
	if c.keys == nil {
		return nil, c.keysErr
	}
	return c.keys, nil
}

// checkIssued checks what an ID token and a logout token share: the
// issuer, the audience and that the token was not issued in the future.
func (c *Client) checkIssued(claims map[string]any) error {
	if iss, _ := claims["iss"].(string); iss == "" || iss != c.meta.Issuer {
		return fmt.Errorf("%w: another issuer than the provider's", ErrToken)
	}
	auds := audiences(claims["aud"])
	if !slices.Contains(auds, c.cfg.ClientID) {
		return fmt.Errorf("%w: the audience does not name the client", ErrToken)
	}
	azp, hasAzp := claims["azp"].(string)
	if hasAzp && azp != c.cfg.ClientID {
		return fmt.Errorf("%w: the token was issued to another client", ErrToken)
	}
	if len(auds) > 1 && !hasAzp {
		return fmt.Errorf("%w: several audiences and no azp", ErrToken)
	}
	if iat, ok := numericDate(claims["iat"]); !ok || iat.After(c.now().Add(Leeway)) {
		return fmt.Errorf("%w: issued in the future or without iat", ErrToken)
	}
	return nil
}

func (c *Client) checkClaims(claims map[string]any, nonce string, maxAge time.Duration) error {
	now := c.now()
	if err := c.checkIssued(claims); err != nil {
		return err
	}
	exp, ok := numericDate(claims["exp"])
	if !ok || !now.Before(exp.Add(Leeway)) {
		return fmt.Errorf("%w: expired", ErrToken)
	}
	if got, _ := claims["nonce"].(string); nonce == "" || subtle.ConstantTimeCompare([]byte(got), []byte(nonce)) != 1 {
		return fmt.Errorf("%w: the nonce is not the one of this sign-in", ErrToken)
	}
	if sub, _ := claims["sub"].(string); sub == "" || len(sub) > 255 {
		return fmt.Errorf("%w: no sub", ErrToken)
	}
	if maxAge > 0 {
		at, ok := numericDate(claims["auth_time"])
		if !ok {
			return ErrNoAuthTime
		}
		if now.Sub(at) > maxAge+Leeway {
			return ErrNotSignedInAgain
		}
	}
	return nil
}

// audiences reads aud: one text or a list of texts.
func audiences(v any) []string {
	switch a := v.(type) {
	case string:
		return []string{a}
	case []any:
		out := make([]string, 0, len(a))
		for _, x := range a {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// numericDate reads a JWT time: seconds since 1970, maybe with a fraction.
func numericDate(v any) (time.Time, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return time.Time{}, false
	}
	f, err := n.Float64()
	if err != nil {
		return time.Time{}, false
	}
	sec := int64(f)
	return time.Unix(sec, int64((f-float64(sec))*1e9)), true
}

// Text is a claim as text: a text as it is, a number or a boolean
// written out, "" for anything else.
func Text(claims map[string]any, name string) string {
	switch v := claims[name].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

// Texts is a claim as a list of texts: a list of texts, or one text split
// at commas and spaces, as some providers send groups.
func Texts(claims map[string]any, name string) []string {
	switch v := claims[name].(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, x := range v {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case string:
		return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
	}
	return nil
}

// EmailVerified reports email_verified: true, or the text "true".
func EmailVerified(claims map[string]any) bool {
	switch v := claims["email_verified"].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	}
	return false
}

// SigningKeys reads a JWKS and counts its public signing keys; a set
// without one is ErrProvider.
func SigningKeys(ctx context.Context, client *http.Client, jwksURL string) (int, error) {
	var set jose.JSONWebKeySet
	if err := getJSON(ctx, client, jwksURL, "", &set); err != nil {
		return 0, err
	}
	n := 0
	for _, k := range set.Keys {
		if k.IsPublic() && (k.Use == "" || k.Use == "sig") {
			n++
		}
	}
	if n == 0 {
		return 0, fmt.Errorf("%w: the key set has no signing key", ErrProvider)
	}
	return n, nil
}

// entraHosts are the sign-in hosts of Microsoft Entra ID: the global
// cloud, US Government, China and the old v1 issuer.
var entraHosts = []string{"login.microsoftonline.com", "login.microsoftonline.us", "login.partner.microsoftonline.cn",
	"login.chinacloudapi.cn", "sts.windows.net"}

// The kinds of provider the console names in its help (ProviderKind).
const (
	KindEntraID   = "microsoft_entra_id"
	KindKeycloak  = "keycloak"
	KindAuthentik = "authentik"
)

// ProviderKind tells a few providers apart by their issuer address, for
// help that names their settings: Microsoft Entra ID
// (entraHosts), Keycloak (/realms/<name>), authentik
// (/application/o/<slug>/). "" for any other.
func ProviderKind(issuer string) string {
	u, err := url.Parse(strings.TrimSpace(issuer))
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case slices.Contains(entraHosts, host):
		return KindEntraID
	case strings.Contains(u.Path, "/realms/"):
		return KindKeycloak
	case strings.Contains(u.Path, "/application/o/"):
		return KindAuthentik
	}
	return ""
}
