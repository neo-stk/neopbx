// Package fakesfu is LiveKit's server API in memory, for tests of
// meetings: rooms, participants with tracks, and a record of every call.
// It checks each request's token against the secret, as LiveKit does.
package fakesfu

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/go-jose/go-jose/v4"
	josejwt "github.com/go-jose/go-jose/v4/jwt"
)

// Key and Secret are the key pair of the fake, made up for the tests.
const (
	Key    = "neopbx"
	Secret = "fake-sfu-fake-sfu-fake-sfu-fake-sfu-fake-sfu-fake"
)

// Participant is someone in a room.
type Participant struct {
	Identity   string            `json:"identity"`
	Name       string            `json:"name"`
	Attributes map[string]string `json:"attributes"`
	Tracks     []Track           `json:"tracks"`
	Permission map[string]any    `json:"permission"`
}

// Track is a published track.
type Track struct {
	SID    string `json:"sid"`
	Source string `json:"source"`
	Muted  bool   `json:"muted"`
	// Gone is a track that ended after it was listed
	Gone bool `json:"-"`
}

// Call is one request the fake took.
type Call struct {
	Method string
	Body   map[string]any
}

// SFU is the fake.
type SFU struct {
	*httptest.Server
	mu      sync.Mutex
	rooms   map[string]map[string]*Participant
	calls   []Call
	down    bool
	egress  int
	trunks  []map[string]any
	rules   []map[string]any
	Created []string
	busDown bool
	// OnEgress runs before the answer to the start of a recording
	OnEgress func()
	// SIP is a TCP listener in LiveKit SIP's place: the meetings service
	// checks its SIP port (SIPPort) before it offers dial-in
	SIP net.Listener
}

// New starts the fake.
func New() *SFU {
	f := &SFU{rooms: map[string]map[string]*Participant{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	if l, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		f.SIP = l
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_ = c.Close()
			}
		}()
	}
	return f
}

// SIPPort is the port of the listener in LiveKit SIP's place.
func (f *SFU) SIPPort() int {
	if f.SIP == nil {
		return 0
	}
	return f.SIP.Addr().(*net.TCPAddr).Port
}

// Close stops the fake and the listener in LiveKit SIP's place.
func (f *SFU) Close() {
	f.Server.Close()
	f.SetSIPDown()
}

// SetSIPDown closes the listener in LiveKit SIP's place.
func (f *SFU) SetSIPDown() {
	if f.SIP != nil {
		_ = f.SIP.Close()
	}
}

// SetBusDown makes LiveKit's SIP API fail, as it does when the bus
// (Valkey) does not answer.
func (f *SFU) SetBusDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.busDown = down
}

// SetDown makes every request fail as if LiveKit did not run.
func (f *SFU) SetDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
}

// Join puts a participant into a room.
func (f *SFU) Join(room string, p Participant) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rooms[room] == nil {
		f.rooms[room] = map[string]*Participant{}
	}
	cp := p
	f.rooms[room][p.Identity] = &cp
}

// Room lists who is in a room.
func (f *SFU) Room(room string) []Participant {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Participant
	for _, p := range f.rooms[room] {
		out = append(out, *p)
	}
	return out
}

// HasRoom reports whether a room exists.
func (f *SFU) HasRoom(room string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.rooms[room]
	return ok
}

// Calls lists the calls of a method ("RemoveParticipant").
func (f *SFU) Calls(method string) []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Call
	for _, c := range f.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (f *SFU) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	down := f.down
	f.mu.Unlock()
	if down {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	if r.URL.Path == "/" {
		_, _ = w.Write([]byte("OK"))
		return
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	parsed, err := josejwt.ParseSigned(tok, []jose.SignatureAlgorithm{jose.HS256})
	var claims josejwt.Claims
	if err != nil || parsed.Claims([]byte(Secret), &claims) != nil || claims.Issuer != Key {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": "unauthenticated", "msg": "bad token"})
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, Call{Method: method, Body: body})
	room, _ := body["room"].(string)
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	notFound := func() {
		w.WriteHeader(http.StatusNotFound)
		answer(map[string]string{"code": "not_found", "msg": "not found"})
	}
	switch method {
	case "CreateRoom":
		name, _ := body["name"].(string)
		if f.rooms[name] == nil {
			f.rooms[name] = map[string]*Participant{}
		}
		f.Created = append(f.Created, name)
		answer(map[string]any{"name": name})
	case "DeleteRoom":
		if _, ok := f.rooms[room]; !ok {
			notFound()
			return
		}
		delete(f.rooms, room)
		answer(map[string]any{})
	case "ListParticipants":
		list := []map[string]any{}
		for _, p := range f.rooms[room] {
			tracks := []map[string]any{}
			for _, t := range p.Tracks {
				tracks = append(tracks, map[string]any{"sid": t.SID, "source": strings.ToUpper(t.Source), "muted": t.Muted})
			}
			list = append(list, map[string]any{"identity": p.Identity, "name": p.Name, "attributes": p.Attributes, "tracks": tracks})
		}
		answer(map[string]any{"participants": list})
	case "RemoveParticipant":
		id, _ := body["identity"].(string)
		if _, ok := f.rooms[room][id]; !ok {
			notFound()
			return
		}
		delete(f.rooms[room], id)
		answer(map[string]any{})
	case "MutePublishedTrack":
		id, _ := body["identity"].(string)
		sid, _ := body["track_sid"].(string)
		if p, ok := f.rooms[room][id]; ok {
			for i := range p.Tracks {
				if p.Tracks[i].SID == sid && !p.Tracks[i].Gone {
					p.Tracks[i].Muted = true
					answer(map[string]any{})
					return
				}
			}
		}
		notFound()
	case "UpdateParticipant":
		id, _ := body["identity"].(string)
		p, ok := f.rooms[room][id]
		if !ok {
			notFound()
			return
		}
		if attrs, ok := body["attributes"].(map[string]any); ok {
			if p.Attributes == nil {
				p.Attributes = map[string]string{}
			}
			for k, v := range attrs {
				p.Attributes[k] = fmt.Sprint(v)
			}
		}
		if perm, ok := body["permission"].(map[string]any); ok {
			p.Permission = perm
		}
		answer(map[string]any{})
	case "SendData":
		answer(map[string]any{})
	case "StartRoomCompositeEgress":
		f.egress++
		id := fmt.Sprintf("EG_%d", f.egress)
		if hook := f.OnEgress; hook != nil {
			f.mu.Unlock()
			hook()
			f.mu.Lock()
		}
		answer(map[string]any{"egress_id": id})
	case "StopEgress":
		answer(map[string]any{})
	case "ListSIPInboundTrunk":
		if f.busDown {
			http.Error(w, `{"code":"unavailable","msg":"redis: connection refused"}`, http.StatusServiceUnavailable)
			return
		}
		answer(map[string]any{"items": f.trunks})
	case "CreateSIPInboundTrunk":
		t, _ := body["trunk"].(map[string]any)
		t["sip_trunk_id"] = fmt.Sprintf("ST_%d", len(f.trunks)+1)
		f.trunks = append(f.trunks, t)
		answer(t)
	case "ListSIPDispatchRule":
		answer(map[string]any{"items": f.rules})
	case "CreateSIPDispatchRule":
		rule, _ := body["dispatch_rule"].(map[string]any)
		f.rules = append(f.rules, rule)
		answer(rule)
	default:
		w.WriteHeader(http.StatusNotFound)
		answer(map[string]string{"code": "bad_route", "msg": method})
	}
}
