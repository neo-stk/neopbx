// Package fakeneodesk is a stand-in for NeoDesk's console on the side
// NeoPBX talks to: the contacts route the NeoDesk lookup template asks
// (GET /api/integrations/neopbx/contacts?number= or ?q=), with a bearer
// token, invented people and their devices. Tests of the lookup providers
// use it, and devseed fake-idp serves it for the test stack.
//
// The answer has the shape NeoDesk's route answers:
//
//	{"success": true, "data": {"items": [{"id", "kind", "name", "company",
//	  "email", "phone", "open_url", "devices": [{"id", "name", "online", "connect_url"}]}],
//	  "total": 1}}
package fakeneodesk

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

// Path is the route it answers.
const Path = "/api/integrations/neopbx/contacts"

// Person is a person or client of the fake with a phone number.
type Person struct {
	ID      string
	Kind    string
	Name    string
	Company string
	Email   string
	// Phone is in E.164.
	Phone   string
	Devices []Device
}

// Device is a computer of a person.
type Device struct {
	ID     string
	Name   string
	Online bool
}

// Server is the fake.
type Server struct {
	srv   *httptest.Server
	token string
	URL   string

	mu      sync.Mutex
	people  []Person
	delay   time.Duration
	status  int
	queries []string
}

// People are the invented people of the sample company's customers. The
// numbers come from the range for made-up numbers (decision P24).
var People = []Person{
	{ID: "u12", Kind: "person", Name: "Nora Vogel", Company: "Vogel Bau GmbH", Email: "nora.vogel@vogel-bau.example", Phone: "+493023125700",
		Devices: []Device{{ID: "481516234", Name: "VOGEL-LAPTOP", Online: true}, {ID: "481516235", Name: "VOGEL-EMPFANG", Online: false}}},
	{ID: "u13", Kind: "person", Name: "Emil Hartmann", Company: "Hartmann Steuerberatung", Email: "emil@hartmann-stb.example", Phone: "+493023125701",
		Devices: []Device{{ID: "623142", Name: "HARTMANN-PC", Online: true}}},
}

// Start serves the fake on a free port of 127.0.0.1.
func Start(token string, people ...Person) *Server {
	s := &Server{token: token, people: people}
	s.srv = httptest.NewServer(s)
	s.URL = s.srv.URL
	return s
}

// StartOn serves the fake on addr, for devseed.
func StartOn(addr, token string, people ...Person) (*Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := &Server{token: token, people: people}
	s.srv = httptest.NewUnstartedServer(s)
	s.srv.Listener.Close()
	s.srv.Listener = ln
	s.srv.Start()
	s.URL = s.srv.URL
	return s, nil
}

// Close stops it.
func (s *Server) Close() { s.srv.Close() }

// SetDelay makes every answer wait, as a slow server.
func (s *Server) SetDelay(d time.Duration) {
	s.mu.Lock()
	s.delay = d
	s.mu.Unlock()
}

// SetStatus makes every answer fail with status; 0 answers again.
func (s *Server) SetStatus(status int) {
	s.mu.Lock()
	s.status = status
	s.mu.Unlock()
}

// Queries lists the query strings it got, in order.
func (s *Server) Queries() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.queries...)
}

type device struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Online     bool   `json:"online"`
	ConnectURL string `json:"connect_url"`
}

type item struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	Company string   `json:"company"`
	Email   string   `json:"email"`
	Phone   string   `json:"phone"`
	OpenURL string   `json:"open_url"`
	Devices []device `json:"devices"`
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	delay, status, people := s.delay, s.status, s.people
	s.queries = append(s.queries, r.URL.RawQuery)
	s.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path != Path || r.Method != http.MethodGet {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"success":false,"error":"Not found"}`))
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+s.token {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"success":false,"error":"Sign in first"}`))
		return
	}
	if status != 0 {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"success":false,"error":"failed"}`))
		return
	}
	number, q := r.URL.Query().Get("number"), strings.ToLower(r.URL.Query().Get("q"))
	// As NeoDesk's route: a number in E.164 or 2 to 100 characters
	bad := false
	if number != "" {
		bad = !strings.HasPrefix(number, "+") || len(number) < 7 || len(number) > 16 || strings.Trim(number[1:], "0123456789") != ""
	} else {
		bad = len([]rune(q)) < 2 || len(q) > 100
	}
	if bad {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"success":false,"error":"Not a number or a search"}`))
		return
	}
	items := []item{}
	base := "http://" + r.Host
	for _, p := range people {
		match := (number != "" && p.Phone == number) ||
			(q != "" && (strings.Contains(strings.ToLower(p.Name), q) || strings.Contains(strings.ToLower(p.Company), q)))
		if !match {
			continue
		}
		it := item{ID: p.ID, Kind: p.Kind, Name: p.Name, Company: p.Company, Email: p.Email, Phone: p.Phone,
			OpenURL: base + "/users/" + p.ID, Devices: []device{}}
		for _, d := range p.Devices {
			it.Devices = append(it.Devices, device{ID: d.ID, Name: d.Name, Online: d.Online, ConnectURL: base + "/remote/" + d.ID})
		}
		items = append(items, it)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"items": items, "total": len(items)}})
}
