// Package fakeoidc is an OpenID Connect provider for tests and the test
// stack: discovery, an authorization endpoint, the token endpoint with
// PKCE and client authentication, userinfo and a JWKS. It signs ID tokens
// with an RSA key it makes at start.
//
// A test picks who signs in (Next) and can spoil the next ID token
// (Spoil) to check that the server refuses it: another audience, an
// expired token, another nonce, alg "none", no signature, a key the
// JWKS does not have, another client in azp or aud, or a userinfo answer
// that is about another person or names another address.
//
// Without Next, the authorization endpoint shows a small page with a
// button per person (the test stack's browser tests click one).
//
// How it answers a request for a fresh sign-in (prompt=login, max_age)
// is its Behaviour: by default every authorization is a new sign-in, as
// with a provider that asks every time. SetBehaviour(LikeAuthentik)
// gives it authentik's rules, and NeverAgain a provider that ignores
// both.
package fakeoidc

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// Person is someone the provider can sign in.
type Person struct {
	Subject       string
	Username      string
	Email         string
	EmailVerified bool
	Name          string
	Groups        []string
	// Picture is the picture claim (an https or data: address), left
	// out when "".
	Picture string
	// NoGroups leaves the groups claim out of both answers. ManyGroups does
	// too, and the ID token names it in _claim_names.
	NoGroups, ManyGroups bool
}

// claims takes out of an answer what the person's settings leave out.
func (p Person) claims(answer map[string]any, idToken bool) {
	if p.NoGroups || p.ManyGroups {
		delete(answer, "groups")
	}
	if p.ManyGroups && idToken {
		answer["_claim_names"] = map[string]any{"groups": "src1"}
	}
}

// Spoil names a way to spoil the next ID token.
type Spoil string

// The ways to spoil a token.
const (
	SpoilNone        Spoil = ""
	WrongAudience    Spoil = "wrong_audience"
	Expired          Spoil = "expired"
	WrongNonce       Spoil = "wrong_nonce"
	AlgNone          Spoil = "alg_none"
	Unsigned         Spoil = "unsigned"
	WrongKey         Spoil = "wrong_key"
	WrongIssuer      Spoil = "wrong_issuer"
	OtherUserinfoSub Spoil = "other_userinfo_sub"
	// OtherAuthorizedParty names another client in azp; aud stays the
	// client.
	OtherAuthorizedParty Spoil = "other_azp"
	// ExtraAudience names another client next to the client in aud,
	// without azp.
	ExtraAudience Spoil = "extra_audience"
	// UserinfoOtherEmail answers userinfo with OtherEmail and no
	// email_verified; the ID token keeps the person's verified address.
	UserinfoOtherEmail Spoil = "userinfo_other_email"
)

// Behaviour is how the provider treats a person it already signed in.
type Behaviour string

// The behaviours.
const (
	// AlwaysAgain: every authorization is a new sign-in with auth_time
	// now, as with a provider that honours prompt=login every time.
	AlwaysAgain Behaviour = ""
	// LikeAuthentik keeps a session per person and follows authentik's
	// authorize view (providers/oauth2/views/authorize.py): max_age above
	// 0 asks for a new sign-in when the session's is older; prompt=login
	// or max_age=0 asks only while the session has not remembered a
	// sign-in, or remembered the current one, and then remembers it. So
	// prompt=login works once per session and never again.
	LikeAuthentik Behaviour = "authentik"
	// NeverAgain keeps a session per person and never asks again.
	NeverAgain Behaviour = "never_again"
)

// session is a person's sign-in at the provider.
type session struct {
	at time.Time
	// id names the sign-in; last is the one prompt=login remembered. The
	// ID token's sid is id.
	id, last string
}

// OtherEmail is the address of UserinfoOtherEmail.
const OtherEmail = "someone.else@fernhill.test"

// Request is an authorization request the provider got.
type Request struct {
	Query url.Values
}

// Provider is a running fake provider.
type Provider struct {
	URL          string
	ClientID     string
	ClientSecret string
	People       []Person

	// Granted, when set, is the scope the token answer names.
	Granted string

	server *httptest.Server
	key    *rsa.PrivateKey
	other  *rsa.PrivateKey
	kid    string
	now    func() time.Time

	mu      sync.Mutex
	browser string
	// noVerified leaves email_verified out of the claims the discovery
	// document lists, as a provider that never verifies addresses does
	noVerified bool
	next       *Person
	spoil      Spoil
	codes      map[string]grant
	access     map[string]Person
	infoSpoil  map[string]Spoil
	requests   []Request
	signOuts   int
	// noAuthTime leaves auth_time out of ID tokens, unless takesClaims
	// and the request asked for it as an essential claim
	noAuthTime  bool
	takesClaims bool
	behaviour   Behaviour
	// refresh are the refresh tokens it takes, each with its person's sub;
	// refreshes counts the times one was used, and refreshDown makes the
	// token endpoint answer every one with 503
	refresh     map[string]string
	refreshes   int
	refreshDown bool
	loseAnswer  bool
	onToken     func()
	sessions    map[string]*session
	signIns     int
}

type grant struct {
	person      Person
	sid         string
	offline     bool
	nonce       string
	challenge   string
	redirectURI string
	authTime    time.Time
	// askedAuthTime: the request's claims parameter asked for auth_time
	// in the ID token as an essential claim
	askedAuthTime bool
}

// Start runs a provider on a free port of 127.0.0.1.
func Start(clientID, clientSecret string, people ...Person) *Provider {
	return StartOn("127.0.0.1:0", clientID, clientSecret, people...)
}

// StartOn runs a provider on addr ("127.0.0.1:0" picks a port).
func StartOn(addr, clientID, clientSecret string, people ...Person) *Provider {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	p := &Provider{
		ClientID: clientID, ClientSecret: clientSecret, People: people,
		key: key, other: other, kid: "fake-1", now: time.Now,
		codes: map[string]grant{}, access: map[string]Person{}, infoSpoil: map[string]Spoil{},
		sessions: map[string]*session{}, refresh: map[string]string{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /authorize", p.authorize)
	mux.HandleFunc("POST /authorize", p.approve)
	mux.HandleFunc("POST /token", p.token)
	mux.HandleFunc("GET /userinfo", p.userinfo)
	mux.HandleFunc("GET /jwks", p.jwks)
	mux.HandleFunc("GET /logout", p.logout)
	mux.HandleFunc("POST /test/behaviour", p.setBehaviour)
	srv := httptest.NewUnstartedServer(mux)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		panic(err)
	}
	srv.Listener = ln
	srv.Start()
	p.server = srv
	p.URL = srv.URL
	return p
}

// Close stops the provider.
func (p *Provider) Close() { p.server.Close() }

// SetClock sets the provider's clock (iat, exp, auth_time).
func (p *Provider) SetClock(now func() time.Time) {
	p.mu.Lock()
	p.now = now
	p.mu.Unlock()
}

// SetBehaviour sets how the provider treats a person it already signed
// in (the sessions so far stay).
func (p *Provider) SetBehaviour(b Behaviour) {
	p.mu.Lock()
	p.behaviour = b
	p.mu.Unlock()
}

// setBehaviour is SetBehaviour for a browser test: POST /test/behaviour
// with behaviour= one of the Behaviours. It also ends every session.
func (p *Provider) setBehaviour(w http.ResponseWriter, r *http.Request) {
	if v := r.FormValue("auth_time"); v != "" {
		// auth_time=omit leaves it out of ID tokens, auth_time=send puts
		// it back
		p.mu.Lock()
		p.noAuthTime = v == "omit"
		p.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	b := Behaviour(r.FormValue("behaviour"))
	if b != AlwaysAgain && b != LikeAuthentik && b != NeverAgain {
		http.Error(w, "unknown behaviour", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	p.behaviour = b
	p.sessions = map[string]*session{}
	p.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// SignIns counts the times a person signed in at the provider: each new
// sign-in, not the authorizations it answered on an older one.
func (p *Provider) SignIns() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.signIns
}

// Next makes the next authorization sign this person in at once.
func (p *Provider) Next(person Person) {
	p.mu.Lock()
	p.next = &person
	p.mu.Unlock()
}

// SpoilNext spoils the next ID token the token endpoint hands out.
func (p *Provider) SpoilNext(s Spoil) {
	p.mu.Lock()
	p.spoil = s
	p.mu.Unlock()
}

// Requests are the authorization requests so far.
func (p *Provider) Requests() []Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Request(nil), p.requests...)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// SetBrowserURL sets the address browsers reach the provider at, when it
// is not URL (a proxy in front): the authorization and sign-out endpoints
// the discovery names are on it, the rest stays on URL for the server.
func (p *Provider) SetBrowserURL(u string) {
	p.mu.Lock()
	p.browser = strings.TrimSuffix(u, "/")
	p.mu.Unlock()
}

// WithoutAuthTime leaves auth_time out of the ID tokens, as Microsoft
// Entra ID does until an administrator adds it as an optional claim.
func (p *Provider) WithoutAuthTime() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noAuthTime = true
}

// TakesClaimsParameter makes the discovery document say
// claims_parameter_supported, and a request whose claims parameter asks for
// auth_time in the ID token as an essential claim gets it even
// WithoutAuthTime (OpenID Connect Core 1.0, 5.5).
func (p *Provider) TakesClaimsParameter() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.takesClaims = true
}

// asksAuthTime reads a claims request parameter: does it ask for auth_time
// in the ID token as an essential claim?
func asksAuthTime(raw string) bool {
	var req struct {
		IDToken map[string]*struct {
			Essential bool `json:"essential"`
		} `json:"id_token"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &req) != nil {
		return false
	}
	c := req.IDToken["auth_time"]
	return c != nil && c.Essential
}

// NeverVerifiesAddresses makes the discovery document list the claims the
// provider sends without email_verified, as Microsoft Entra ID's does.
func (p *Provider) NeverVerifiesAddresses() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noVerified = true
}

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	p.mu.Lock()
	browser := p.browser
	claims := []string{"sub", "iss", "aud", "exp", "iat", "nonce", "name", "preferred_username", "email", "email_verified", "groups"}
	if p.noVerified {
		claims = []string{"sub", "iss", "aud", "exp", "iat", "nonce", "name", "preferred_username", "email", "groups"}
	}
	takesClaims := p.takesClaims
	p.mu.Unlock()
	if browser == "" {
		browser = p.URL
	}
	doc := map[string]any{
		"issuer":                                p.URL,
		"authorization_endpoint":                browser + "/authorize",
		"token_endpoint":                        p.URL + "/token",
		"userinfo_endpoint":                     p.URL + "/userinfo",
		"jwks_uri":                              p.URL + "/jwks",
		"end_session_endpoint":                  browser + "/logout",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"code_challenge_methods_supported":      []string{"S256"},
		"claims_supported":                      claims,
		"backchannel_logout_supported":          true,
		"backchannel_logout_session_supported":  true,
	}
	if takesClaims {
		doc["claims_parameter_supported"] = true
	}
	writeJSON(w, 200, doc)
}

func (p *Provider) jwks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &p.key.PublicKey, KeyID: p.kid, Algorithm: "RS256", Use: "sig"}}})
}

var page = template.Must(template.New("p").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Fake identity provider</title></head>
<body><main><h1>Fake identity provider</h1><p>Sign in to the test stack as:</p>
<form method="post" action="/authorize">{{range $k, $v := .Query}}{{range $v}}<input type="hidden" name="{{$k}}" value="{{.}}">{{end}}{{end}}
{{range .People}}<p><button type="submit" name="person" value="{{.Subject}}">{{.Name}}</button></p>{{end}}</form></main></body></html>`))

// authorize checks the client and the redirect address, then signs the
// Next person in, or shows the page to pick one.
func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != p.ClientID || q.Get("response_type") != "code" || q.Get("redirect_uri") == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	p.requests = append(p.requests, Request{Query: q})
	next := p.next
	p.next = nil
	who := next
	if who == nil {
		// A browser at the page: its session cookie names the person
		if c, err := r.Cookie(sessionCookie); err == nil {
			for i := range p.People {
				if p.People[i].Subject == c.Value {
					who = &p.People[i]
				}
			}
		}
	}
	var earlier time.Time
	if who != nil && p.behaviour != AlwaysAgain {
		if s := p.sessions[who.Subject]; s != nil && !p.mustSignIn(s, q) {
			earlier = s.at
		}
	}
	p.mu.Unlock()
	if !earlier.IsZero() {
		p.answer(w, r, q, *who, earlier)
		return
	}
	if next != nil {
		p.redirect(w, r, q, *next)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = page.Execute(w, map[string]any{"Query": q, "People": p.People})
}

func (p *Provider) approve(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	for _, person := range p.People {
		if person.Subject == r.PostForm.Get("person") {
			p.redirect(w, r, r.PostForm, person)
			return
		}
	}
	http.Error(w, "no such person", http.StatusBadRequest)
}

// sessionCookie names the person a browser signed in as at the page.
const sessionCookie = "fakeoidc_person"

// mustSignIn is whether the request makes the person sign in again on
// their session s, as authentik decides it (LikeAuthentik). It may
// remember s's sign-in for prompt=login. p.mu is held.
func (p *Provider) mustSignIn(s *session, q url.Values) bool {
	if p.behaviour != LikeAuthentik {
		return false
	}
	maxAge, err := strconv.Atoi(q.Get("max_age"))
	hasMaxAge := err == nil && maxAge >= 0
	// "if self.params.max_age:" is false for 0
	if hasMaxAge && maxAge > 0 && p.now().Sub(s.at) > time.Duration(maxAge)*time.Second {
		s.last = s.id
		return true
	}
	if slices.Contains(strings.Fields(q.Get("prompt")), "login") || (hasMaxAge && maxAge == 0) {
		if s.last == "" || s.last == s.id {
			s.last = s.id
			return true
		}
	}
	return false
}

// redirect signs the person in anew and sends the browser back with a
// code.
func (p *Provider) redirect(w http.ResponseWriter, r *http.Request, q url.Values, person Person) {
	p.mu.Lock()
	now := p.now()
	p.signIns++
	s := p.sessions[person.Subject]
	if s == nil {
		s = &session{}
		p.sessions[person.Subject] = s
	}
	s.at, s.id = now, base64.RawURLEncoding.EncodeToString(randomBytes(9))
	p.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: person.Subject, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
	p.answer(w, r, q, person, now)
}

// answer sends the browser back with a code for the person signed in at
// authTime.
func (p *Provider) answer(w http.ResponseWriter, r *http.Request, q url.Values, person Person, authTime time.Time) {
	code := base64.RawURLEncoding.EncodeToString(randomBytes(24))
	p.mu.Lock()
	sid := ""
	if s := p.sessions[person.Subject]; s != nil {
		sid = s.id
	}
	p.codes[code] = grant{person: person, sid: sid, offline: slices.Contains(strings.Fields(q.Get("scope")), "offline_access"), nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirectURI: q.Get("redirect_uri"), authTime: authTime,
		askedAuthTime: asksAuthTime(q.Get("claims"))}
	p.mu.Unlock()
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		http.Error(w, "bad redirect", http.StatusBadRequest)
		return
	}
	bq := back.Query()
	bq.Set("code", code)
	bq.Set("state", q.Get("state"))
	back.RawQuery = bq.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func (p *Provider) clientOK(r *http.Request) bool {
	id, secret, basic := r.BasicAuth()
	if basic {
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	return id == p.ClientID && (p.ClientSecret == "" || subtle.ConstantTimeCompare([]byte(secret), []byte(p.ClientSecret)) == 1)
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, 400, map[string]string{"error": "invalid_request"})
		return
	}
	if !p.clientOK(r) {
		writeJSON(w, 401, map[string]string{"error": "invalid_client"})
		return
	}
	p.mu.Lock()
	hook := p.onToken
	p.mu.Unlock()
	if hook != nil {
		hook()
	}
	if r.PostForm.Get("grant_type") == "refresh_token" {
		p.refreshToken(w, r.PostForm.Get("refresh_token"))
		return
	}
	p.mu.Lock()
	g, ok := p.codes[r.PostForm.Get("code")]
	delete(p.codes, r.PostForm.Get("code"))
	spoil := p.spoil
	p.spoil = SpoilNone
	now := p.now()
	p.mu.Unlock()
	if !ok || r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("redirect_uri") != g.redirectURI {
		writeJSON(w, 400, map[string]string{"error": "invalid_grant"})
		return
	}
	if g.challenge != "" {
		h := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(h[:]) != g.challenge {
			writeJSON(w, 400, map[string]string{"error": "invalid_grant", "error_description": "PKCE"})
			return
		}
	}
	claims := map[string]any{
		"iss": p.URL, "aud": p.ClientID, "sub": g.person.Subject, "nonce": g.nonce,
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "auth_time": g.authTime.Unix(),
		"preferred_username": g.person.Username, "email": g.person.Email, "email_verified": g.person.EmailVerified,
		"name": g.person.Name, "groups": g.person.Groups,
	}
	if g.sid != "" {
		claims["sid"] = g.sid
	}
	p.mu.Lock()
	if p.noAuthTime && !(p.takesClaims && g.askedAuthTime) {
		delete(claims, "auth_time")
	}
	p.mu.Unlock()
	if g.person.Picture != "" {
		claims["picture"] = g.person.Picture
	}
	switch spoil {
	case WrongAudience:
		claims["aud"] = "another-client"
	case Expired:
		claims["iat"] = now.Add(-2 * time.Hour).Unix()
		claims["exp"] = now.Add(-time.Hour).Unix()
	case WrongNonce:
		claims["nonce"] = "not-the-nonce"
	case WrongIssuer:
		claims["iss"] = "https://idp.example"
	case OtherAuthorizedParty:
		claims["azp"] = "another-client"
	case ExtraAudience:
		claims["aud"] = []string{p.ClientID, "another-client"}
	}
	g.person.claims(claims, true)
	idToken := p.sign(claims, spoil)
	access := base64.RawURLEncoding.EncodeToString(randomBytes(24))
	person := g.person
	if spoil == OtherUserinfoSub {
		person.Subject = "someone-else"
	}
	p.mu.Lock()
	p.access[access] = person
	p.infoSpoil[access] = spoil
	answer := map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": 300, "id_token": idToken}
	if p.Granted != "" {
		answer["scope"] = p.Granted
	}
	if g.offline {
		token := base64.RawURLEncoding.EncodeToString(randomBytes(24))
		p.refresh[token] = g.person.Subject
		answer["refresh_token"] = token
	}
	p.mu.Unlock()
	writeJSON(w, 200, answer)
}

// sign makes the JWT, spoiled as asked.
func (p *Provider) sign(claims map[string]any, spoil Spoil) string {
	payload, _ := json.Marshal(claims)
	enc := base64.RawURLEncoding.EncodeToString
	switch spoil {
	case AlgNone:
		return enc([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + enc(payload) + "."
	case Unsigned:
		return enc([]byte(`{"alg":"RS256","typ":"JWT","kid":"`+p.kid+`"}`)) + "." + enc(payload) + "."
	}
	key := p.key
	if spoil == WrongKey {
		key = p.other
	}
	header := enc([]byte(`{"alg":"RS256","typ":"JWT","kid":"` + p.kid + `"}`))
	signing := header + "." + enc(payload)
	h := sha256.Sum256([]byte(signing))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
	return signing + "." + enc(sig)
}

func (p *Provider) userinfo(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	p.mu.Lock()
	person, ok := p.access[token]
	spoil := p.infoSpoil[token]
	p.mu.Unlock()
	if !ok {
		writeJSON(w, 401, map[string]string{"error": "invalid_token"})
		return
	}
	info := map[string]any{
		"sub": person.Subject, "preferred_username": person.Username, "email": person.Email,
		"email_verified": person.EmailVerified, "name": person.Name, "groups": person.Groups,
	}
	if person.Picture != "" {
		info["picture"] = person.Picture
	}
	person.claims(info, false)
	if spoil == UserinfoOtherEmail {
		info["email"] = OtherEmail
		delete(info, "email_verified")
	}
	writeJSON(w, 200, info)
}

func (p *Provider) logout(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.signOuts++
	if c, err := r.Cookie(sessionCookie); err == nil {
		delete(p.sessions, c.Value)
	}
	p.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
	if back := r.URL.Query().Get("post_logout_redirect_uri"); back != "" {
		http.Redirect(w, r, back, http.StatusFound)
		return
	}
	_, _ = w.Write([]byte("signed out"))
}
