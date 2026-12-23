// Package fakecrm is a stand-in for a CRM that signs its clients in with
// OAuth 2, for the tests of the lookup providers (docs/lookup.md): an
// authorization address that says yes at once, a token address with PKCE,
// client authentication and refresh tokens that work once, a revocation
// address, metadata when a test asks for it, and the contact
// API of the rest_json template behind the access token. Nothing here is a
// real product.
package fakecrm

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// The client the CRM knows.
const (
	ClientID     = "neopbx client"
	ClientSecret = "made-up:secret/+"
)

// Contact is someone the CRM knows.
type Contact struct {
	ID        string `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Company   string `json:"company"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
}

// Server is the CRM.
type Server struct {
	URL string
	srv *httptest.Server

	mu       sync.Mutex
	contacts []Contact
	codes    map[string]grant
	access   map[string]bool
	refresh  map[string]bool
	made     int
	tokens   []url.Values
	lookups  int

	// lifetime is expires_in; 0 leaves it out.
	lifetime int
	// noRefresh gives no refresh token.
	noRefresh bool
	// tokenStatus and tokenBody replace the token answer when set.
	tokenStatus int
	tokenBody   string
	tokenDelay  time.Duration
	// registered are the redirect addresses of the client; none takes any.
	registered []string
	// describes serves the metadata; names puts iss into the answers, and
	// saysSo has the metadata say that they always hold it.
	describes, names, saysSo bool
	// revokeStatus replaces the answer of the revocation address when set.
	revokeStatus int
	revoked      []url.Values
	delay        time.Duration
}

type grant struct{ challenge, redirect string }

// Start serves the CRM on a free port of 127.0.0.1.
func Start(contacts ...Contact) *Server {
	s := &Server{contacts: contacts, codes: map[string]grant{}, access: map[string]bool{}, refresh: map[string]bool{}, lifetime: 3600}
	s.srv = httptest.NewServer(s)
	s.URL = s.srv.URL
	return s
}

// Close stops it.
func (s *Server) Close() { s.srv.Close() }

// Set changes the CRM's behaviour under its lock.
func (s *Server) set(fn func()) { s.mu.Lock(); fn(); s.mu.Unlock() }

// Lifetime sets how many seconds a token says it lives, 0 for no word on it.
func (s *Server) Lifetime(seconds int) { s.set(func() { s.lifetime = seconds }) }

// WithoutRefresh makes it give no refresh tokens.
func (s *Server) WithoutRefresh() { s.set(func() { s.noRefresh = true }) }

// AnswerTokens makes the token address answer status and body; 0 answers
// as usual again.
func (s *Server) AnswerTokens(status int, body string) {
	s.set(func() { s.tokenStatus, s.tokenBody = status, body })
}

// DelayTokens and Delay make the token address and the contact API slow.
func (s *Server) DelayTokens(d time.Duration) { s.set(func() { s.tokenDelay = d }) }
func (s *Server) Delay(d time.Duration)       { s.set(func() { s.delay = d }) }

// Register makes it send the browser back to these addresses alone.
func (s *Server) Register(redirects ...string) { s.set(func() { s.registered = redirects }) }

// Describe serves metadata with the revocation address (RFC 8414). names
// puts iss into its answers (RFC 9207), and saysSo tells so in the metadata.
func (s *Server) Describe(names, saysSo bool) {
	s.set(func() { s.describes, s.names, s.saysSo = true, names, saysSo })
}

// AnswerRevocations makes the revocation address answer status, 0 as usual.
func (s *Server) AnswerRevocations(status int) { s.set(func() { s.revokeStatus = status }) }

// Revocations are the forms the revocation address got.
func (s *Server) Revocations() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]url.Values(nil), s.revoked...)
}

// Open counts the tokens that work, access and refresh tokens.
func (s *Server) Open() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.access) + len(s.refresh) }

// EndSessions forgets every access token, and the refresh tokens too when
// all is set, as when somebody at the CRM takes the access away.
func (s *Server) EndSessions(all bool) {
	s.set(func() {
		clear(s.access)
		if all {
			clear(s.refresh)
		}
	})
}

// TokenRequests are the forms the token address got.
func (s *Server) TokenRequests() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]url.Values(nil), s.tokens...)
}

// Lookups counts the requests to the contact API.
func (s *Server) Lookups() int { s.mu.Lock(); defer s.mu.Unlock(); return s.lookups }

// Contacts lists who it knows.
func (s *Server) Contacts() []Contact {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Contact(nil), s.contacts...)
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func wait(r *http.Request, d time.Duration) {
	select {
	case <-time.After(d):
	case <-r.Context().Done():
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/authorize":
		s.authorize(w, r)
	case "/token":
		s.token(w, r)
	case "/revoke":
		s.revoke(w, r)
	case "/.well-known/oauth-authorization-server":
		s.metadata(w, r)
	case "/api/contacts", "/api/calls":
		s.api(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != ClientID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("state") == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if len(s.registered) > 0 && !slices.Contains(s.registered, q.Get("redirect_uri")) {
		s.mu.Unlock()
		http.Error(w, "this redirect address is not registered", http.StatusBadRequest)
		return
	}
	s.made++
	code := fmt.Sprintf("code-%d", s.made)
	s.codes[code] = grant{q.Get("code_challenge"), q.Get("redirect_uri")}
	back := url.Values{"code": {code}, "state": {q.Get("state")}}
	if s.names {
		back.Set("iss", s.URL)
	}
	s.mu.Unlock()
	http.Redirect(w, r, q.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
}

func (s *Server) metadata(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.describes {
		http.NotFound(w, r)
		return
	}
	answer(w, http.StatusOK, map[string]any{"issuer": s.URL, "authorization_endpoint": s.URL + "/authorize", "token_endpoint": s.URL + "/token",
		"revocation_endpoint": s.URL + "/revoke", "authorization_response_iss_parameter_supported": s.saysSo})
}

// client reports whether r comes with the client's id and secret.
func client(r *http.Request) bool {
	id, secret := r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	if u, p, ok := r.BasicAuth(); ok {
		id, _ = url.QueryUnescape(u)
		secret, _ = url.QueryUnescape(p)
	}
	return id == ClientID && secret == ClientSecret
}

func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.Method != http.MethodPost {
		answer(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked = append(s.revoked, r.PostForm)
	switch {
	case s.revokeStatus/100 == 3:
		w.Header().Set("Location", "/api/contacts")
		w.WriteHeader(s.revokeStatus)
	case s.revokeStatus != 0:
		answer(w, s.revokeStatus, map[string]string{"error": "server_error"})
	case !client(r):
		answer(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
	default:
		delete(s.access, r.PostForm.Get("token"))
		delete(s.refresh, r.PostForm.Get("token"))
	}
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.Method != http.MethodPost {
		answer(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	s.mu.Lock()
	s.tokens = append(s.tokens, r.PostForm)
	delay, status, body := s.tokenDelay, s.tokenStatus, s.tokenBody
	s.mu.Unlock()
	wait(r, delay)
	if status != 0 {
		w.Header().Set("Content-Type", "application/json")
		if status/100 == 3 {
			w.Header().Set("Location", body)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
		return
	}
	if !client(r) {
		answer(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.PostForm.Get("grant_type") {
	case "client_credentials":
	case "authorization_code":
		g, ok := s.codes[r.PostForm.Get("code")]
		delete(s.codes, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || g.redirect != r.PostForm.Get("redirect_uri") || g.challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
			answer(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
	case "refresh_token":
		// Each works once
		if !s.refresh[r.PostForm.Get("refresh_token")] {
			answer(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		delete(s.refresh, r.PostForm.Get("refresh_token"))
	default:
		answer(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	s.made++
	out := map[string]any{"access_token": fmt.Sprintf("made-up-access-%d", s.made), "token_type": "Bearer"}
	s.access[out["access_token"].(string)] = true
	if s.lifetime > 0 {
		out["expires_in"] = s.lifetime
	}
	if r.PostForm.Get("grant_type") != "client_credentials" && !s.noRefresh {
		out["refresh_token"] = fmt.Sprintf("made-up-refresh-%d", s.made)
		s.refresh[out["refresh_token"].(string)] = true
	}
	answer(w, http.StatusOK, out)
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.lookups++
	delay, ok := s.delay, s.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	s.mu.Unlock()
	wait(r, delay)
	if !ok {
		answer(w, http.StatusUnauthorized, map[string]string{"error": "sign in first"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == http.MethodPost {
		var c Contact
		if r.URL.Path != "/api/contacts" || json.NewDecoder(r.Body).Decode(&c) != nil {
			answer(w, http.StatusOK, map[string]any{})
			return
		}
		c.ID = fmt.Sprintf("n%d", len(s.contacts)+1)
		s.contacts = append(s.contacts, c)
		answer(w, http.StatusCreated, map[string]any{"contacts": []Contact{c}})
		return
	}
	phone, email, search := r.URL.Query().Get("phone"), r.URL.Query().Get("email"), strings.ToLower(r.URL.Query().Get("search"))
	found := []Contact{}
	for _, c := range s.contacts {
		if phone != "" && c.Phone == phone || email != "" && strings.EqualFold(c.Email, email) || search != "" && strings.Contains(strings.ToLower(c.FirstName+" "+c.LastName+" "+c.Company), search) {
			found = append(found, c)
		}
	}
	answer(w, http.StatusOK, map[string]any{"contacts": found})
}

// Pia is an invented customer; her number is from the range for made-up
// numbers.
var Pia = Contact{ID: "k7", FirstName: "Pia", LastName: "Krause", Company: "Krause Bau", Email: "pia@krause-bau.example", Phone: "+493023125702"}
