// Package fakecrm is a stand-in for a CRM that signs its clients in with
// OAuth 2, for the tests of the lookup providers (docs/lookup.md): an
// authorization address that says yes at once, a token address with PKCE,
// client authentication and refresh tokens that work once, and the contact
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
	delay       time.Duration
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
	s.made++
	code := fmt.Sprintf("code-%d", s.made)
	s.codes[code] = grant{q.Get("code_challenge"), q.Get("redirect_uri")}
	s.mu.Unlock()
	http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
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
	id, secret := r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	if u, p, ok := r.BasicAuth(); ok {
		id, _ = url.QueryUnescape(u)
		secret, _ = url.QueryUnescape(p)
	}
	if id != ClientID || secret != ClientSecret {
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
	phone, search := r.URL.Query().Get("phone"), strings.ToLower(r.URL.Query().Get("search"))
	found := []Contact{}
	for _, c := range s.contacts {
		if phone != "" && c.Phone == phone || search != "" && strings.Contains(strings.ToLower(c.FirstName+" "+c.LastName+" "+c.Company), search) {
			found = append(found, c)
		}
	}
	answer(w, http.StatusOK, map[string]any{"contacts": found})
}

// Pia is an invented customer; her number is from the range for made-up
// numbers.
var Pia = Contact{ID: "k7", FirstName: "Pia", LastName: "Krause", Company: "Krause Bau", Email: "pia@krause-bau.example", Phone: "+493023125702"}
