package ari

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// ariServer speaks ARI's wire format: the event WebSocket and REST
// answers set per request.
type ariServer struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	requests []recorded
	answers  map[string]answer
	// first answers are given once each, before answers
	first      map[string][]answer
	rejectWS   int
	wsAttempts int
	// hangWS event connections get no answer, as from an Asterisk that stands
	// still; the deafWS after them are up and bring no events.
	hangWS, deafWS int
	conns          chan *websocket.Conn
	// live is the event connection the application's events go to; nil
	// after deafen, as in an Asterisk that switched the application off.
	live *websocket.Conn
}

// deafen switches the application of the live connection off: it stays up and
// Asterisk goes on answering about the application (#3013).
func (s *ariServer) deafen() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.live = nil
}

type recorded struct {
	Method string
	Path   string
	Query  map[string][]string
	Body   string
	Auth   string
}

type answer struct {
	status int
	body   string
}

func newARIServer(t *testing.T) *ariServer {
	s := &ariServer{t: t, answers: map[string]answer{}, conns: make(chan *websocket.Conn, 8)}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *ariServer) serve(w http.ResponseWriter, r *http.Request) {
	user, pass, _ := r.BasicAuth()
	if user != "neopbx" || pass != "example-secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/ari/events" {
		s.mu.Lock()
		s.wsAttempts++
		if s.hangWS > 0 {
			s.hangWS--
			s.mu.Unlock()
			<-r.Context().Done()
			return
		}
		deaf := s.deafWS > 0
		if deaf {
			s.deafWS--
		}
		reject := s.rejectWS > 0
		if reject {
			s.rejectWS--
		}
		s.mu.Unlock()
		if reject || r.URL.Query().Get("app") != "neopbx,neopbx-holder" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ctx := conn.CloseRead(context.Background())
		s.mu.Lock()
		if s.live = conn; deaf {
			s.live = nil
		}
		s.mu.Unlock()
		s.conns <- conn
		<-ctx.Done()
		return
	}
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/ari")
	s.mu.Lock()
	if name, ok := strings.CutPrefix(path, "/events/user/"); ok && s.live != nil {
		msg := fmt.Sprintf(`{"type":"ChannelUserevent","application":%q,"eventname":%q,"userevent":{}}`, r.URL.Query().Get("application"), name)
		go func(live *websocket.Conn) { _ = live.Write(context.Background(), websocket.MessageText, []byte(msg)) }(s.live)
	}
	s.requests = append(s.requests, recorded{Method: r.Method, Path: path, Query: r.URL.Query(), Body: string(body), Auth: r.Header.Get("Authorization")})
	a, ok := s.answers[r.Method+" "+path]
	if q := s.first[r.Method+" "+path]; len(q) > 0 {
		a, ok = q[0], true
		s.first[r.Method+" "+path] = q[1:]
	}
	s.mu.Unlock()
	if !ok {
		a = answer{status: http.StatusNoContent}
	}
	if a.body != "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(a.status)
	io.WriteString(w, a.body)
}

func (s *ariServer) answer(method, path string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[method+" "+path] = answer{status, body}
}

// answerFirst gives an answer once, before the ones set with answer.
func (s *ariServer) answerFirst(method, path string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.first == nil {
		s.first = map[string][]answer{}
	}
	s.first[method+" "+path] = append(s.first[method+" "+path], answer{status, body})
}

func (s *ariServer) recorded() []recorded {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recorded(nil), s.requests...)
}

func (s *ariServer) client(t *testing.T) *Client {
	c, err := New(Config{
		URL:          s.srv.URL + "/ari",
		Username:     "neopbx",
		Password:     "example-secret",
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		MinBackoff:   5 * time.Millisecond,
		MaxBackoff:   20 * time.Millisecond,
		PingInterval: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// run starts the client and stops it when the test ends.
func run(t *testing.T, c *Client) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Run did not return")
		}
	})
}

func next(t *testing.T, c *Client) asterisk.Event {
	t.Helper()
	select {
	case ev := <-c.Events():
		return ev
	case <-time.After(20 * time.Second): // a connection without events ends after 4.5
		t.Fatal("no event")
		return nil
	}
}

func accept(t *testing.T, s *ariServer) *websocket.Conn {
	t.Helper()
	select {
	case c := <-s.conns:
		return c
	case <-time.After(20 * time.Second):
		t.Fatal("client did not connect")
		return nil
	}
}

func sample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "events", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func at(s string) asterisk.At {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return asterisk.At{At: t}
}

var (
	sampleCaller = asterisk.Channel{
		ID: "1764928800.12", Name: "PJSIP/dev-a1-00000007", State: asterisk.StateRing,
		Caller:    asterisk.Party{Name: "Alice Example", Number: "201"},
		Dialplan:  asterisk.DialplanLocation{Context: "neopbx-devices", Extension: "202", Priority: 2},
		Language:  "en",
		CreatedAt: time.Date(2026, 12, 5, 10, 0, 0, 100e6, time.UTC),
	}
	sampleLeg = asterisk.Channel{
		ID: "c1-1", Name: "PJSIP/dev-b1-00000008", State: asterisk.StateRinging,
		Caller:    asterisk.Party{Name: "Alice Example", Number: "201"},
		Connected: asterisk.Party{Name: "Alice Example", Number: "201"},
		Dialplan:  asterisk.DialplanLocation{Context: "default", Extension: "s", Priority: 1},
		Language:  "en",
		CreatedAt: time.Date(2026, 12, 5, 10, 0, 0, 200e6, time.UTC),
	}
	sampleBridge = asterisk.Bridge{ID: "c1", Type: asterisk.BridgeMixing, Name: "call c1", Channels: []asterisk.ChannelID{"1764928800.12"}}
	sampleEP     = asterisk.Endpoint{Tech: "PJSIP", Resource: "dev-b1", State: asterisk.EndpointOnline}
)

func TestEventsAreDecodedFromTheWireFormat(t *testing.T) {
	cases := []struct {
		name string
		want asterisk.Event
	}{
		{"StasisStart", asterisk.StasisStart{At: at("2026-12-05T10:00:00.123Z"), Channel: sampleCaller, Args: []string{"device"}}},
		{"StasisEnd", asterisk.StasisEnd{At: at("2026-12-05T10:01:00Z"), Channel: sampleCaller}},
		{"ChannelStateChange", asterisk.ChannelStateChange{At: at("2026-12-05T10:00:00.4Z"), Channel: sampleLeg}},
		{"ChannelHangupRequest", asterisk.ChannelHangupRequest{At: at("2026-12-05T10:01:00Z"), Channel: sampleCaller, Cause: 16, SIPCause: 487, Soft: true}},
		{"ChannelDestroyed", asterisk.ChannelDestroyed{At: at("2026-12-05T10:01:00.01Z"), Channel: sampleLeg, Cause: asterisk.CauseBusy, CauseText: "User busy", SIPCause: 486}},
		{"ChannelDtmfReceived", asterisk.ChannelDTMF{At: at("2026-12-05T10:00:10Z"), Channel: sampleCaller, Digit: "#", Duration: 120 * time.Millisecond}},
		{"ChannelHold", asterisk.ChannelHold{At: at("2026-12-05T10:00:20Z"), Channel: sampleCaller, MusicClass: "default"}},
		{"ChannelUnhold", asterisk.ChannelUnhold{At: at("2026-12-05T10:00:25Z"), Channel: sampleCaller}},
		{"ChannelTalkingStarted", asterisk.ChannelTalkingStarted{At: at("2026-12-05T10:00:30Z"), Channel: sampleCaller}},
		{"ChannelTalkingFinished", asterisk.ChannelTalkingFinished{At: at("2026-12-05T10:00:33Z"), Channel: sampleCaller, Duration: 2840 * time.Millisecond}},
		{"ChannelVarset", asterisk.ChannelVarset{At: at("2026-12-05T10:00:01Z"), Channel: &sampleCaller, Variable: "NEOPBX_CALL", Value: "c1"}},
		{"PlaybackStarted", asterisk.PlaybackStarted{At: at("2026-12-05T10:00:05Z"), Playback: asterisk.Playback{ID: "c1-p2", MediaURI: "sound:vm-nobodyavail", Target: "channel:1764928800.12", State: asterisk.PlaybackPlaying}}},
		{"PlaybackFinished", asterisk.PlaybackFinished{At: at("2026-12-05T10:00:07Z"), Playback: asterisk.Playback{ID: "c1-p2", MediaURI: "sound:vm-nobodyavail", Target: "channel:1764928800.12", State: asterisk.PlaybackDone}}},
		{"RecordingStarted", asterisk.RecordingStarted{At: at("2026-12-05T10:00:05Z"), Recording: asterisk.Recording{Name: "greeting-alice", Format: "wav", Target: "channel:1764928800.12", State: asterisk.RecordingStateRecording}}},
		{"RecordingFinished", asterisk.RecordingFinished{At: at("2026-12-05T10:00:12Z"), Recording: asterisk.Recording{Name: "greeting-alice", Format: "wav", Target: "channel:1764928800.12", State: asterisk.RecordingStateDone, Duration: 7 * time.Second}}},
		{"RecordingFailed", asterisk.RecordingFailed{At: at("2026-12-05T10:00:12Z"), Recording: asterisk.Recording{Name: "greeting-alice", Format: "wav", Target: "channel:1764928800.12", State: asterisk.RecordingStateFailed, Cause: "disk full"}}},
		{"ChannelEnteredBridge", asterisk.ChannelEnteredBridge{At: at("2026-12-05T10:00:03.01Z"), Bridge: sampleBridge, Channel: sampleCaller}},
		{"ChannelLeftBridge", asterisk.ChannelLeftBridge{At: at("2026-12-05T10:01:00.005Z"), Bridge: sampleBridge, Channel: sampleCaller}},
		{"BridgeDestroyed", asterisk.BridgeDestroyed{At: at("2026-12-05T10:01:00.02Z"), Bridge: sampleBridge}},
		{"EndpointStateChange", asterisk.EndpointStateChange{At: at("2026-12-05T09:59:00Z"), Endpoint: sampleEP}},
		{"ContactStatusChange", asterisk.ContactStatusChange{At: at("2026-12-05T09:59:00Z"), Endpoint: sampleEP, Contact: asterisk.Contact{URI: "sip:dev-b1@203.0.113.20:5060", AOR: "dev-b1", Status: asterisk.ContactReachable, RoundTrip: 1520 * time.Microsecond}}},
		{"Dial", asterisk.Dial{At: at("2026-12-05T10:00:03Z"), Caller: &sampleCaller, Peer: sampleLeg, Status: asterisk.DialAnswer, DialString: "dev-b1"}},
		{"DeviceStateChanged", asterisk.DeviceStateChanged{At: at("2026-12-05T10:00:03Z"), Name: "user-bob", State: asterisk.DeviceInUse}},
		{"ApplicationReplaced", asterisk.ApplicationReplaced{At: at("2026-12-05T10:02:00Z")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeEvent(sample(t, tc.name))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("decoded\n %#v\nwant\n %#v", got, tc.want)
			}
		})
	}
}

func TestUnusedEventTypesAreSkipped(t *testing.T) {
	ev, err := decodeEvent(sample(t, "BridgeCreated"))
	if err != nil || ev != nil {
		t.Fatalf("BridgeCreated gives %v, %v; want nothing", ev, err)
	}
	if _, err := decodeEvent([]byte("{not json")); err == nil {
		t.Fatal("broken JSON gives no error")
	}
}

func TestRunConnectsSubscribesAndDeliversEvents(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	run(t, c)
	conn := accept(t, s)
	if _, ok := next(t, c).(asterisk.ConnectionRestored); !ok {
		t.Fatal("first event is not ConnectionRestored")
	}
	reqs := s.recorded()
	if len(reqs) != 1 || reqs[0].Method != "POST" || reqs[0].Path != "/applications/neopbx/subscription" || reqs[0].Query["eventSource"][0] != "endpoint:PJSIP" {
		t.Fatalf("subscription requests %+v", reqs)
	}
	for _, name := range []string{"StasisStart", "BridgeCreated", "Dial"} {
		if err := conn.Write(t.Context(), websocket.MessageText, sample(t, name)); err != nil {
			t.Fatal(err)
		}
	}
	if ev, ok := next(t, c).(asterisk.StasisStart); !ok || ev.Channel.ID != "1764928800.12" {
		t.Fatalf("got %#v, want the StasisStart", ev)
	}
	if ev, ok := next(t, c).(asterisk.Dial); !ok || ev.Status != asterisk.DialAnswer {
		t.Fatalf("got %#v, want the Dial (BridgeCreated is skipped)", ev)
	}
}

// Asterisk 24 sends each event of a channel in the application twice, once
// for the channel and once for its PJSIP endpoint (the call tests saw it).
// The engine gets it once.
func TestEventsThatArriveTwiceAreDeliveredOnce(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	run(t, c)
	conn := accept(t, s)
	next(t, c) // ConnectionRestored
	dial, state := sample(t, "Dial"), sample(t, "ChannelStateChange")
	for _, msg := range [][]byte{dial, dial, state, dial, state, sample(t, "StasisEnd")} {
		if err := conn.Write(t.Context(), websocket.MessageText, msg); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"Dial", "ChannelStateChange", "StasisEnd"} {
		if ev := next(t, c); ev.Kind() != want {
			t.Fatalf("got %s, want %s", ev.Kind(), want)
		}
	}
	// The same event on a new connection is a new event.
	conn.Close(websocket.StatusGoingAway, "restart")
	next(t, c) // ConnectionLost
	conn2 := accept(t, s)
	next(t, c) // ConnectionRestored
	conn2.Write(t.Context(), websocket.MessageText, dial)
	if ev := next(t, c); ev.Kind() != "Dial" {
		t.Fatalf("got %s after the reconnect, want Dial", ev.Kind())
	}
}

// Under load other messages come between the two copies of an event: the
// second copy is still dropped when hundreds of messages lie between them
// (#139).
func TestCopiesFarApartAreDeliveredOnce(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	run(t, c)
	conn := accept(t, s)
	next(t, c) // ConnectionRestored
	dial := sample(t, "Dial")
	state := string(sample(t, "ChannelStateChange"))
	const between = 1000
	msgs := [][]byte{dial}
	for i := range between {
		// Distinct events: each has its own timestamp.
		msgs = append(msgs, []byte(strings.Replace(state, "2026-12-05T10:00:00.400+0000", fmt.Sprintf("2026-12-05T10:%02d:%02d.%03d+0000", i/60000, i/1000%60, i%1000), 1)))
	}
	msgs = append(msgs, dial, sample(t, "StasisEnd"))
	go func() {
		for _, m := range msgs {
			if conn.Write(context.Background(), websocket.MessageText, m) != nil {
				return
			}
		}
	}()
	if ev := next(t, c); ev.Kind() != "Dial" {
		t.Fatalf("got %s, want Dial", ev.Kind())
	}
	for i := range between {
		if ev := next(t, c); ev.Kind() != "ChannelStateChange" {
			t.Fatalf("event %d is %s, want ChannelStateChange", i, ev.Kind())
		}
	}
	if ev := next(t, c); ev.Kind() != "StasisEnd" {
		t.Fatalf("got %s after the distinct events, want StasisEnd: the second Dial came through", ev.Kind())
	}
}

// Asterisk 24 refuses endpoint:PJSIP with 422 while no PJSIP endpoint
// exists (the call tests saw it on a server without devices). The client
// keeps trying while it is connected.
func TestSubscriptionIsTriedAgainUntilAsteriskTakesIt(t *testing.T) {
	s := newARIServer(t)
	const path = "/applications/neopbx/subscription"
	s.answer("POST", path, http.StatusUnprocessableEntity, `{"message":"Event source does not exist"}`)
	c := s.client(t)
	run(t, c)
	accept(t, s)
	if ev := next(t, c); ev.Kind() != "ConnectionRestored" {
		t.Fatalf("got %s, want ConnectionRestored", ev.Kind())
	}
	subs := func() int {
		n := 0
		for _, r := range s.recorded() {
			if r.Path == path {
				n++
			}
		}
		return n
	}
	deadline := time.Now().Add(5 * time.Second)
	for subs() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("%d subscription attempts, want the client to keep trying", subs())
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.answer("POST", path, http.StatusNoContent, "")
	for n := subs(); ; n = subs() {
		// Once Asterisk takes it, the client stops: no attempt within ten
		// of its longest pauses.
		time.Sleep(200 * time.Millisecond)
		if subs() == n {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the client kept subscribing after Asterisk took it")
		}
	}
}

func TestRunReconnectsAndResubscribesAfterTheConnectionDrops(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	run(t, c)
	conn := accept(t, s)
	next(t, c) // ConnectionRestored
	conn.Close(websocket.StatusGoingAway, "restart")
	if ev, ok := next(t, c).(asterisk.ConnectionLost); !ok || ev.Err == nil {
		t.Fatalf("got %#v, want ConnectionLost with an error", ev)
	}
	conn2 := accept(t, s)
	if _, ok := next(t, c).(asterisk.ConnectionRestored); !ok {
		t.Fatal("no ConnectionRestored after the reconnect")
	}
	subs := 0
	for _, r := range s.recorded() {
		if r.Path == "/applications/neopbx/subscription" {
			subs++
		}
	}
	if subs != 2 {
		t.Errorf("%d subscriptions, want one per connect", subs)
	}
	conn2.Write(t.Context(), websocket.MessageText, sample(t, "StasisEnd"))
	if _, ok := next(t, c).(asterisk.StasisEnd); !ok {
		t.Fatal("events do not flow after the reconnect")
	}
}

// ApplicationReplaced means Asterisk sends this connection nothing more:
// the client passes the event on, drops the connection and connects again
// after MaxBackoff (#31).
func TestRunReconnectsAfterAnotherClientTookTheApplication(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	run(t, c)
	conn := accept(t, s)
	next(t, c) // ConnectionRestored
	conn.Write(t.Context(), websocket.MessageText, sample(t, "ApplicationReplaced"))
	if _, ok := next(t, c).(asterisk.ApplicationReplaced); !ok {
		t.Fatal("ApplicationReplaced was not passed on")
	}
	lost, ok := next(t, c).(asterisk.ConnectionLost)
	if !ok || !errors.Is(lost.Err, ErrReplaced) {
		t.Fatalf("got %#v, want ConnectionLost with ErrReplaced", lost)
	}
	began := time.Now()
	conn2 := accept(t, s)
	if waited := time.Since(began); waited < 15*time.Millisecond {
		t.Errorf("connected again after %v, want a pause of MaxBackoff (20 ms)", waited)
	}
	if _, ok := next(t, c).(asterisk.ConnectionRestored); !ok {
		t.Fatal("no ConnectionRestored after the takeover")
	}
	conn2.Write(t.Context(), websocket.MessageText, sample(t, "StasisEnd"))
	if _, ok := next(t, c).(asterisk.StasisEnd); !ok {
		t.Fatal("events do not flow after the reconnect")
	}
}

// A replaced client connects again at once when the client that took the
// application over is gone, as a dial that a stalled Asterisk answers after
// its server gave it up (#2520), and not while it is there.
func TestAReplacedClientIsBackOnceTheOtherIsGone(t *testing.T) {
	const holder = "/applications/neopbx-holder"
	s := newARIServer(t)
	s.answer("GET", holder, http.StatusOK, `{"name":"neopbx-holder"}`)
	c, err := New(Config{
		URL: s.srv.URL + "/ari", Username: "neopbx", Password: "example-secret",
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		MinBackoff: 5 * time.Millisecond, MaxBackoff: time.Hour, PingInterval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	run(t, c)
	conn := accept(t, s)
	next(t, c) // ConnectionRestored
	// Only the holder was replaced: the client still has its application
	conn.Write(t.Context(), websocket.MessageText, []byte(`{"type":"ApplicationReplaced","application":"neopbx-holder"}`))
	conn.Write(t.Context(), websocket.MessageText, sample(t, "ApplicationReplaced"))
	if ev := next(t, c); ev.Kind() != "ApplicationReplaced" {
		t.Fatalf("got %s", ev.Kind())
	}
	if ev := next(t, c); ev.Kind() != "ConnectionLost" {
		t.Fatalf("got %s after one takeover", ev.Kind())
	}
	select {
	case <-s.conns:
		t.Fatal("took the application from a client that is there")
	case <-time.After(200 * time.Millisecond):
	}
	s.answer("GET", holder, http.StatusNotFound, `{"message":"Application not found"}`)
	accept(t, s)
	if ev := next(t, c); ev.Kind() != "ConnectionRestored" {
		t.Fatalf("got %s", ev.Kind())
	}
}

// An Asterisk that stood still can remove the application of a connection that
// stays up (#2841), or switch it off while a call holds it and go on answering
// about it (#3013). It says nothing either way: the client asks for an event,
// and connects again when none comes. One that comes behind others is not lost.
func TestAConnectionThatBringsNoEventsIsMadeAgain(t *testing.T) {
	for _, off := range []string{"removed", "switched off"} {
		t.Run(off, func(t *testing.T) {
			t.Parallel()
			s := newARIServer(t)
			s.answer("GET", "/applications/neopbx", http.StatusOK, `{"name":"neopbx"}`)
			c, err := New(Config{
				URL: s.srv.URL + "/ari", Username: "neopbx", Password: "example-secret",
				Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
				MinBackoff: 5 * time.Millisecond, MaxBackoff: time.Hour, PingInterval: time.Hour,
			})
			if err != nil {
				t.Fatal(err)
			}
			if off == "removed" {
				s.answerFirst("POST", "/events/user/"+hearEvent, http.StatusNotFound, `{"message":"Application not found"}`)
			}
			run(t, c)
			accept(t, s)
			if off == "switched off" {
				s.deafen()
			}
			next(t, c) // ConnectionRestored
			ev, ok := next(t, c).(asterisk.ConnectionLost)
			if !ok || !errors.Is(ev.Err, errDeaf) {
				t.Fatalf("got %+v", ev)
			}
			accept(t, s)
			if ev := next(t, c); ev.Kind() != "ConnectionRestored" {
				t.Fatalf("got %s", ev.Kind())
			}
			select {
			case <-s.conns:
				t.Fatal("dropped a connection that brings its events")
			case <-time.After(hearFirst + 2*hearWait + time.Second):
			}
		})
	}
}

// Asterisk stood still until the server gave a dial up, and the next connection
// brings no events: it is replaced at once, before Asterisk refuses the calls that
// wait for the server, some five seconds. That happens once: a second connection
// without events gets the long waits and the pause, so a slow machine is not
// connected again and again (#3168).
func TestAConnectionWithoutEventsAfterAStandstillIsReplacedSoonOnce(t *testing.T) {
	t.Parallel()
	s := newARIServer(t)
	s.hangWS, s.deafWS = 1, 2
	c, err := New(Config{URL: s.srv.URL + "/ari", Username: "neopbx", Password: "example-secret",
		// The pause has grown to 16 s by the second connection
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), PingInterval: time.Hour, MinBackoff: 4 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	c.dialFor = 200 * time.Millisecond
	run(t, c)
	lost := func(why error) {
		t.Helper()
		if ev, ok := next(t, c).(asterisk.ConnectionLost); !ok || !errors.Is(ev.Err, why) {
			t.Fatalf("got %+v, want %v", ev, why)
		}
	}
	up := func() time.Time {
		t.Helper()
		if ev := next(t, c); ev.Kind() != "ConnectionRestored" {
			t.Fatalf("got %s", ev.Kind())
		}
		return time.Now()
	}
	lost(context.DeadlineExceeded)
	first := up()
	lost(errDeaf)
	second := up()
	lost(errDeaf)
	third := up()
	t.Logf("the first was replaced after %v, the second after %v", second.Sub(first).Round(time.Millisecond), third.Sub(second).Round(time.Millisecond))
	if took := second.Sub(first); took > 3*time.Second {
		t.Errorf("the connection without events stood for %v", took)
	}
	if took := third.Sub(second); took < hearFirst+2*hearWait+ConnectPauseMax || took > hearFirst+2*hearWait+ConnectPauseMax+4*time.Second {
		t.Errorf("the second one in a row was replaced after %v", took)
	}
}

// Events that wait because the server is slow to take them are no reason to
// drop the connection: the one the client asked for comes behind them.
func TestAConnectionWithEventsThatWaitIsKept(t *testing.T) {
	s := newARIServer(t)
	c, err := New(Config{
		URL: s.srv.URL + "/ari", Username: "neopbx", Password: "example-secret",
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		MinBackoff: 5 * time.Millisecond, PingInterval: time.Hour, EventBuffer: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	run(t, c)
	conn := accept(t, s)
	next(t, c) // ConnectionRestored
	const waiting = 4
	for i := range waiting {
		msg := bytes.Replace(sample(t, "StasisEnd"), []byte(`"timestamp"`), fmt.Appendf(nil, `"n":%d,"timestamp"`, i), 1)
		if err := conn.Write(t.Context(), websocket.MessageText, msg); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(hearFirst + 2*hearWait + time.Second)
	for range waiting {
		if ev := next(t, c); ev.Kind() != "StasisEnd" {
			t.Fatalf("got %s", ev.Kind())
		}
	}
	select {
	case ev := <-c.Events():
		t.Fatalf("got %s", ev.Kind())
	case <-time.After(2*hearWait + 200*time.Millisecond):
	}
}

// A connection that drops right after it was made does not reset the
// pause: the pauses keep growing (#31).
func TestQuickDropsKeepThePauseGrowing(t *testing.T) {
	s := newARIServer(t)
	clk := clock.NewManual(time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
	const least = 5 * time.Second
	c, err := New(Config{
		URL: s.srv.URL + "/ari", Username: "neopbx", Password: "example-secret",
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		MinBackoff: least, MaxBackoff: 80 * time.Second, PingInterval: time.Hour, Clock: clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	run(t, c)
	for _, want := range []time.Duration{least, 2 * least, 4 * least} {
		conn := accept(t, s)
		next(t, c) // ConnectionRestored
		conn.Close(websocket.StatusGoingAway, "restart")
		next(t, c) // ConnectionLost
		var pause time.Duration
		for end := time.Now().Add(10 * time.Second); pause != want; time.Sleep(time.Millisecond) {
			if at, ok := clk.Next(); ok {
				pause = at.Sub(clk.Now())
			}
			if time.Now().After(end) {
				t.Fatalf("the pause is %s, want %s", pause, want)
			}
		}
		clk.Advance(want)
	}
	accept(t, s)
}

func TestRunReportsAnAsteriskThatIsDownAtStartOnce(t *testing.T) {
	s := newARIServer(t)
	s.rejectWS = 4
	c := s.client(t)
	run(t, c)
	if _, ok := next(t, c).(asterisk.ConnectionLost); !ok {
		t.Fatal("first event is not ConnectionLost")
	}
	accept(t, s)
	if ev := next(t, c); ev.Kind() != "ConnectionRestored" {
		t.Fatalf("got %s, want ConnectionRestored and no second ConnectionLost", ev.Kind())
	}
	s.mu.Lock()
	attempts := s.wsAttempts
	s.mu.Unlock()
	if attempts != 5 {
		t.Errorf("%d connection attempts, want 5", attempts)
	}
}

func TestOriginateCreatesThenDials(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	created := `{"id":"c1-1","name":"PJSIP/dev-b1-00000008","state":"Down","caller":{"name":"","number":""},"connected":{"name":"","number":""},"accountcode":"","dialplan":{"context":"default","exten":"s","priority":1},"creationtime":"2026-12-05T10:00:00.200+0000","language":"en"}`
	s.answer("POST", "/channels/create", 200, created)
	ch, err := c.Originate(t.Context(), asterisk.OriginateRequest{
		ID: "c1-1", Endpoint: "PJSIP/dev-b1", Caller: "1764928800.12",
		CallerID: asterisk.Party{Name: "Alice Example", Number: "201"},
		Timeout:  35 * time.Second, AppArgs: []string{"leg", "c1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ch.ID != "c1-1" || ch.State != asterisk.StateDown || ch.Endpoint() != "PJSIP/dev-b1" {
		t.Errorf("channel %+v", ch)
	}
	reqs := s.recorded()
	if len(reqs) != 2 {
		t.Fatalf("requests %+v", reqs)
	}
	create, dial := reqs[0], reqs[1]
	wantQ := map[string][]string{"endpoint": {"PJSIP/dev-b1"}, "app": {"neopbx"}, "channelId": {"c1-1"}, "appArgs": {"leg,c1"}}
	if create.Method != "POST" || create.Path != "/channels/create" || !reflect.DeepEqual(create.Query, wantQ) {
		t.Errorf("create %+v", create)
	}
	var body struct{ Variables map[string]string }
	json.Unmarshal([]byte(create.Body), &body)
	if body.Variables["CALLERID(num)"] != "201" || body.Variables["CALLERID(name)"] != "Alice Example" {
		t.Errorf("create body %s", create.Body)
	}
	if dial.Path != "/channels/c1-1/dial" || dial.Query["caller"][0] != "1764928800.12" || dial.Query["timeout"][0] != "35" {
		t.Errorf("dial %+v", dial)
	}
	if !strings.HasPrefix(create.Auth, "Basic ") {
		t.Errorf("no basic auth: %q", create.Auth)
	}
}

// Asterisk answers channels/create before the channel is in the
// application; a dial in that moment gets 409 (the call tests saw it).
func TestOriginateDialsAgainUntilTheChannelIsInTheApplication(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	s.answer("POST", "/channels/create", 200, `{"id":"c1-1","name":"PJSIP/dev-b1-00000008","state":"Down"}`)
	s.answerFirst("POST", "/channels/c1-1/dial", 409, `{"message":"Channel not in Stasis application"}`)
	s.answerFirst("POST", "/channels/c1-1/dial", 409, `{"message":"Channel not in Stasis application"}`)
	if _, err := c.Originate(t.Context(), asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"}); err != nil {
		t.Fatal(err)
	}
	var dials int
	for _, r := range s.recorded() {
		switch {
		case r.Path == "/channels/c1-1/dial":
			dials++
		case r.Method == "DELETE":
			t.Errorf("the channel was hung up: %+v", r)
		}
	}
	if dials != 3 {
		t.Errorf("%d dials, want 3", dials)
	}

	// A channel that never enters the application gives up after a
	// second.
	s.answer("POST", "/channels/c1-1/dial", 409, `{"message":"Channel not in Stasis application"}`)
	start := time.Now()
	_, err := c.Originate(t.Context(), asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"})
	if !errors.Is(err, asterisk.ErrNotInApplication) {
		t.Fatalf("error %v, want not in the application", err)
	}
	if d := time.Since(start); d < time.Second || d > 3*time.Second {
		t.Errorf("gave up after %v, want about a second", d)
	}
}

// A channel that takes longer than a second to enter the application is
// dialled once its StasisStart came, not given up (#1048).
func TestOriginateWaitsForTheChannelToEnterTheApplication(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	run(t, c)
	conn := accept(t, s)
	next(t, c) // ConnectionRestored
	s.answer("POST", "/channels/create", 200, `{"id":"c1-1","name":"PJSIP/dev-b1-00000008","state":"Down"}`)
	s.answer("POST", "/channels/c1-1/dial", 409, `{"message":"Channel not in Stasis application"}`)
	done := make(chan error, 1)
	go func() {
		_, err := c.Originate(t.Context(), asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"})
		done <- err
	}()
	time.Sleep(1500 * time.Millisecond)
	s.answer("POST", "/channels/c1-1/dial", 204, "")
	start := strings.Replace(string(sample(t, "StasisStart")), `"id":"1764928800.12"`, `"id":"c1-1"`, 1)
	if err := conn.Write(t.Context(), websocket.MessageText, []byte(start)); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("originate: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("originate did not return after StasisStart")
	}
	if ev := next(t, c); ev.Kind() != "StasisStart" {
		t.Errorf("got %s, want the StasisStart passed on to the engine", ev.Kind())
	}
	dials := 0
	for _, r := range s.recorded() {
		if r.Path == "/channels/c1-1/dial" {
			dials++
		}
	}
	if dials != 1 {
		t.Errorf("%d dials, want one after StasisStart", dials)
	}
}

// Asterisk 24 answers 500 to a stop that comes right after
// PlaybackStarted, before the playback can be controlled; the client tries
// again (#162).
func TestStopPlaybackTriesAgainWhileThePlaybackCannotBeStoppedYet(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	s.answerFirst("DELETE", "/playbacks/c1-p2", http.StatusInternalServerError, `{"message":"Could not stop playback"}`)
	s.answerFirst("DELETE", "/playbacks/c1-p2", http.StatusInternalServerError, `{"message":"Could not stop playback"}`)
	if err := c.StopPlayback(t.Context(), "c1-p2"); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range s.recorded() {
		if r.Method == "DELETE" && r.Path == "/playbacks/c1-p2" {
			n++
		}
	}
	if n != 3 {
		t.Errorf("%d stop requests, want 3", n)
	}
	// A playback that is gone is not tried again.
	s.answer("DELETE", "/playbacks/c1-p3", http.StatusNotFound, `{"message":"Playback not found"}`)
	if err := c.StopPlayback(t.Context(), "c1-p3"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("stop of a finished playback: %v", err)
	}
}

func TestOriginateHangsUpWhenTheDialFails(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	s.answer("POST", "/channels/create", 200, `{"id":"c1-1","name":"PJSIP/dev-b1-00000008","state":"Down"}`)
	s.answer("POST", "/channels/c1-1/dial", 409, `{"message":"Channel cannot be dialed"}`)
	_, err := c.Originate(t.Context(), asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"})
	if !errors.Is(err, asterisk.ErrConflict) {
		t.Fatalf("error %v, want conflict", err)
	}
	// The hang-up runs in the background.
	deadline := time.Now().Add(2 * time.Second)
	for {
		reqs := s.recorded()
		last := reqs[len(reqs)-1]
		if last.Method == "DELETE" && last.Path == "/channels/c1-1" && last.Query["reason_code"][0] == "38" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("last request %+v, want the hangup", last)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestErrorsAreTyped(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	ctx := t.Context()
	s.answer("POST", "/channels/gone/answer", 404, `{"message":"Channel not found"}`)
	s.answer("POST", "/channels/out/answer", 409, `{"message":"Channel not in Stasis application"}`)
	s.answer("POST", "/channels/up/ring", 412, `{"message":"Channel in invalid state"}`)
	s.answer("POST", "/bridges/b1", 409, `{"message":"Bridge with the same bridgeId already exists"}`)
	s.answer("POST", "/bridges/b1/addChannel", 422, `{"message":"Channel not in Stasis application"}`)
	s.answer("POST", "/bridges/b2/addChannel", 400, `{"message":"Channel not found"}`)
	s.answer("POST", "/bridges/b1/removeChannel", 422, `{"message":"Channel not in this bridge"}`)
	s.answer("POST", "/channels/x/redirect", 501, `{"message":"not implemented"}`)
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"not found", c.Answer(ctx, "gone"), asterisk.ErrNotFound},
		{"not in app", c.Answer(ctx, "out"), asterisk.ErrNotInApplication},
		{"invalid state", c.Ring(ctx, "up"), asterisk.ErrInvalidState},
		{"conflict", func() error { _, err := c.CreateBridge(ctx, asterisk.BridgeRequest{ID: "b1"}); return err }(), asterisk.ErrConflict},
		{"add: not in app", c.AddToBridge(ctx, "b1", "x", asterisk.BridgeOptions{}), asterisk.ErrNotInApplication},
		{"add: no channel", c.AddToBridge(ctx, "b2", "x", asterisk.BridgeOptions{}), asterisk.ErrNotFound},
		{"remove: not in bridge", c.RemoveFromBridge(ctx, "b1", "x"), asterisk.ErrInvalidState},
		{"not implemented", c.Redirect(ctx, "x", "PJSIP/dev-a1"), asterisk.ErrNotImplemented},
	}
	for _, tc := range cases {
		if !errors.Is(tc.err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, tc.err, tc.want)
		}
	}
	var aerr *asterisk.Error
	if errors.As(cases[0].err, &aerr); aerr == nil || aerr.Status != 404 || aerr.Message != "Channel not found" {
		t.Errorf("error details %+v", aerr)
	}
}

func TestUnreachableAsteriskIsUnavailable(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	s.srv.Close()
	if err := c.Answer(t.Context(), "x"); !errors.Is(err, asterisk.ErrUnavailable) {
		t.Fatalf("error %v, want unavailable", err)
	}
}

// Asterisk says yes to the stop of a recording it has not begun, and records all
// the same. The stop is asked for again until the recording is over (#2944).
func TestAStopBeforeTheRecordingBeganIsAskedForAgain(t *testing.T) {
	const live = "/recordings/live/r1"
	for name, x := range map[string]struct {
		states []string
		stops  int
	}{
		"it stops":            {[]string{"done"}, 1},
		"it is gone":          {[]string{""}, 1},
		"it had not begun":    {[]string{"canceled", "recording", "done"}, 3},
		"it begins and stops": {[]string{"canceled", ""}, 2},
	} {
		s := newARIServer(t)
		for _, state := range x.states {
			if state == "" {
				s.answerFirst("GET", live, 404, `{"message":"Recording not found"}`)
				continue
			}
			s.answerFirst("GET", live, 200, `{"name":"r1","state":"`+state+`"}`)
		}
		if err := s.client(t).StopRecording(t.Context(), "r1"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		stops := 0
		for _, r := range s.recorded() {
			if r.Method == "POST" && r.Path == live+"/stop" {
				stops++
			}
		}
		if stops != x.stops {
			t.Errorf("%s: %d stops, want %d", name, stops, x.stops)
		}
	}
	// One that never begins does not hold the caller for longer than they wait
	s := newARIServer(t)
	s.answer("GET", live, 200, `{"name":"r1","state":"canceled"}`)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := s.client(t).StopRecording(ctx, "r1"); err == nil {
		t.Error("a recording that goes on counts as stopped")
	}
}

func TestRequestsUseARIsPathsAndParameters(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	ctx := t.Context()
	s.answer("GET", "/channels/c1/variable", 200, `{"value":"42"}`)
	s.answer("GET", "/endpoints/PJSIP/dev-b1", 200, `{"technology":"PJSIP","resource":"dev-b1","state":"offline","channel_ids":[]}`)
	s.answer("GET", "/applications/neopbx", 200, `{"name":"neopbx","channel_ids":["1764928800.12"],"bridge_ids":["c1"],"endpoint_ids":[],"device_names":[]}`)
	s.answer("POST", "/bridges/c1", 200, `{"id":"c1","bridge_type":"mixing","name":"call c1","channels":[]}`)

	c.Hangup(ctx, "c1", asterisk.CauseAnsweredElsewhere)
	c.Mute(ctx, "c1", asterisk.DirectionIn)
	c.SendDTMF(ctx, "c1", asterisk.DTMF{Digits: "12#", Duration: 80 * time.Millisecond})
	c.TransferProgress(ctx, "c1", asterisk.TransferDeclined)
	v, _ := c.Variable(ctx, "c1", "CALLERID(num)")
	c.Continue(ctx, "c1", asterisk.DialplanTarget{Context: "neopbx-failsafe", Extension: "112", Priority: 1})
	c.CreateBridge(ctx, asterisk.BridgeRequest{ID: "c1", Type: asterisk.BridgeMixing, Name: "call c1", DTMFEvents: true, ProxyMedia: true})
	c.AddToBridge(ctx, "c1", "c1-1", asterisk.BridgeOptions{Role: "participant", Mute: true})
	c.Play(ctx, asterisk.PlayRequest{ID: "c1-p2", Bridge: "c1", Media: []string{"sound:a", "tone:ring"}, Language: "de"})
	c.Record(ctx, asterisk.RecordRequest{Name: "rec/c1", Channel: "c1", Format: "wav", MaxDuration: 90 * time.Second, IfExists: "overwrite", Beep: true})
	c.StopRecording(ctx, "rec/c1")
	c.Snoop(ctx, asterisk.SnoopRequest{ID: "s1", Channel: "c1", Spy: asterisk.DirectionBoth, AppArgs: []string{"listen", "c1"}})
	c.ExternalMedia(ctx, asterisk.ExternalMediaRequest{ID: "m1", Host: "127.0.0.1:40000", Format: "slin16", Encapsulation: "audiosocket",
		Transport: "tcp", Data: "0f6c3b5e-1d2a-4b7c-9e8f-102030405060"})
	c.SetDeviceState(ctx, "user-bob", asterisk.DeviceInUse)
	c.SetMailbox(ctx, "bob", asterisk.MailboxState{New: 2, Old: 5})
	ep, _ := c.Endpoint(ctx, "PJSIP", "dev-b1")
	c.ReloadModule(ctx, "res_pjsip.so")
	app, _ := c.Application(ctx)

	if v != "42" || ep.State != asterisk.EndpointOffline || len(app.Channels) != 1 || app.Bridges[0] != "c1" {
		t.Errorf("answers: variable %q, endpoint %+v, application %+v", v, ep, app)
	}
	var got []string
	for _, r := range s.recorded() {
		line := r.Method + " " + r.Path
		if len(r.Query) > 0 {
			line += "?" + encode(r.Query)
		}
		got = append(got, line)
	}
	want := []string{
		"DELETE /channels/c1?reason_code=26",
		"POST /channels/c1/mute?direction=in",
		"POST /channels/c1/dtmf?dtmf=12%23&duration=80",
		"GET /channels/c1/variable?variable=CHANNEL%28pjsip%2Ccall-id%29",
		"POST /channels/c1/transfer_progress?states=channel_declined",
		"GET /channels/c1/variable?variable=CALLERID%28num%29",
		"POST /channels/c1/continue?context=neopbx-failsafe&extension=112&priority=1",
		"POST /bridges/c1?name=call+c1&type=mixing%2Cdtmf_events%2Cproxy_media",
		"POST /bridges/c1/addChannel?channel=c1-1&mute=true&role=participant",
		"POST /bridges/c1/play/c1-p2?lang=de&media=sound%3Aa%2Ctone%3Aring",
		"POST /channels/c1/record?beep=true&format=wav&ifExists=overwrite&maxDurationSeconds=90&name=rec%2Fc1",
		"POST /recordings/live/rec%2Fc1/stop",
		"GET /recordings/live/rec%2Fc1",
		"POST /channels/c1/snoop/s1?app=neopbx&appArgs=listen%2Cc1&spy=both&whisper=none",
		"POST /channels/externalMedia?app=neopbx&channelId=m1&data=0f6c3b5e-1d2a-4b7c-9e8f-102030405060&encapsulation=audiosocket&external_host=127.0.0.1%3A40000&format=slin16&transport=tcp",
		"PUT /deviceStates/Stasis:user-bob?deviceState=INUSE",
		"PUT /mailboxes/bob?newMessages=2&oldMessages=5",
		"GET /endpoints/PJSIP/dev-b1",
		"PUT /asterisk/modules/res_pjsip.so",
		"GET /applications/neopbx",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requests\n got  %q\n want %q", got, want)
	}
}

func encode(q map[string][]string) string { return url.Values(q).Encode() }

func TestPlayRefusesMediaWithCommas(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	err := c.Play(t.Context(), asterisk.PlayRequest{ID: "p1", Channel: "c1", Media: []string{"tone:425/200,0/200"}})
	if !errors.Is(err, asterisk.ErrInvalid) {
		t.Fatalf("error %v, want invalid", err)
	}
	if n := len(s.recorded()); n != 0 {
		t.Fatalf("%d requests sent, want none", n)
	}
}

func captured(t *testing.T, name string) asterisk.Event {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "asterisk-24.0.0", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	ev, err := decodeEvent(b)
	if err != nil || ev == nil {
		t.Fatalf("%s: %v, %v", name, ev, err)
	}
	return ev
}

func TestEventsCapturedFromAsterisk24(t *testing.T) {
	start := captured(t, "StasisStart").(asterisk.StasisStart)
	if start.Channel.ID != "p-leg1;2" || start.Channel.State != asterisk.StateRing || start.Channel.Dialplan.Extension != "202" ||
		start.Channel.Dialplan.Context != "neopbx-devices" || !reflect.DeepEqual(start.Args, []string{"device"}) ||
		start.Channel.Connected.Number != "201" || !start.At.At.Equal(time.Date(2026, 12, 5, 0, 18, 50, 579e6, time.UTC)) {
		t.Errorf("StasisStart %+v", start)
	}
	leg := captured(t, "StasisStart-leg").(asterisk.StasisStart)
	if leg.Channel.ID != "p-leg1" || leg.Channel.State != asterisk.StateDown || !reflect.DeepEqual(leg.Args, []string{"leg", "c1"}) || leg.Channel.Caller.Number != "201" {
		t.Errorf("StasisStart of a created channel %+v", leg)
	}
	if d := captured(t, "Dial-start").(asterisk.Dial); d.Status != asterisk.DialStarted || d.Peer.ID != "p-leg1" || d.DialString != "202@neopbx-devices" || d.Caller != nil {
		t.Errorf("Dial start %+v", d)
	}
	if d := captured(t, "Dial-RINGING").(asterisk.Dial); d.Status != asterisk.DialRinging || d.Peer.State != asterisk.StateRinging {
		t.Errorf("Dial ringing %+v", d)
	}
	if d := captured(t, "Dial-ANSWER").(asterisk.Dial); d.Status != asterisk.DialAnswer || d.Peer.State != asterisk.StateUp {
		t.Errorf("Dial answer %+v", d)
	}
	if s := captured(t, "ChannelStateChange").(asterisk.ChannelStateChange); s.Channel.State != asterisk.StateRinging {
		t.Errorf("state change %+v", s)
	}
	if h := captured(t, "ChannelHangupRequest-soft").(asterisk.ChannelHangupRequest); !h.Soft || h.Cause != 32 {
		t.Errorf("soft hangup request %+v", h)
	}
	if h := captured(t, "ChannelHangupRequest").(asterisk.ChannelHangupRequest); h.Soft || h.Cause != asterisk.CauseNormal {
		t.Errorf("hangup request %+v", h)
	}
	if d := captured(t, "ChannelDestroyed-busy").(asterisk.ChannelDestroyed); d.Cause != asterisk.CauseBusy || d.CauseText != "User busy" || d.Channel.ID != "p-leg2" {
		t.Errorf("destroyed %+v", d)
	}
	if v := captured(t, "ChannelVarset").(asterisk.ChannelVarset); v.Variable != "STASISSTATUS" || v.Channel == nil {
		t.Errorf("varset %+v", v)
	}
	if e := captured(t, "StasisEnd").(asterisk.StasisEnd); e.Channel.ID == "" {
		t.Errorf("StasisEnd %+v", e)
	}
}

// A phone's REFER on a channel with PJSIP_TRANSFER_HANDLING()=ari-only
// reaches the application as ChannelTransfer (captured from Asterisk
// 24.0.0 with the phone farm): blind with the number, attended with the
// channel of the dialog it replaces, and once more with the state the
// application reported.
func TestChannelTransferIsDecoded(t *testing.T) {
	blind := captured(t, "ChannelTransfer-blind").(asterisk.ChannelTransfer)
	if blind.State != "" || blind.Destination != "203" || blind.Channel.ID != "c1-1" || blind.Peer == nil ||
		blind.Peer.ID != "1796491037.0" || blind.Replaced != nil || blind.ReplacesCallID != "" {
		t.Errorf("blind transfer %+v", blind)
	}
	if ch, ok := asterisk.ChannelOf(blind); !ok || ch.ID != "c1-1" {
		t.Errorf("ChannelOf gives %v %v", ch.ID, ok)
	}
	att := captured(t, "ChannelTransfer-attended").(asterisk.ChannelTransfer)
	if att.Destination != "" || att.Channel.ID != "1796491051.0" || att.Peer == nil || att.Peer.ID != "c1-1" ||
		att.Replaced == nil || att.Replaced.ID != "1796491051.2" || att.ReplacedPeer == nil || att.ReplacedPeer.ID != "c2-1" ||
		att.ReplacesCallID != "JxULGuDNxwrqq9EwD450RioV" || att.Params["to"] == "" {
		t.Errorf("attended transfer %+v", att)
	}
	if p := captured(t, "ChannelTransfer-progress").(asterisk.ChannelTransfer); p.State != string(asterisk.TransferAnswered) {
		t.Errorf("progress echo %+v", p)
	}
}

// Info reads the version and the start and reload times of Asterisk 24's
// answer to GET /asterisk/info.
func TestInfo(t *testing.T) {
	s := newARIServer(t)
	s.answer("GET", "/asterisk/info", 200, `{"build":{"os":"Linux","kernel":"linux","machine":"x86_64","options":"OPTIONAL_API","date":"2026-11-05 13:20:25 UTC","user":"neopbx"},"system":{"version":"24.0.0","entity_id":"2e:8f:8f:6a:35:3c"},"config":{"name":"","default_language":"en","setid":{"user":"","group":""}},"status":{"startup_time":"2026-12-05T01:25:11.853+0100","last_reload_time":"2026-12-05T01:28:10.355+0000"}}`)
	info, err := s.client(t).Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Info{
		Version:    "24.0.0",
		BuildUser:  "neopbx",
		StartedAt:  time.Date(2026, 12, 5, 0, 25, 11, 853e6, time.UTC),
		ReloadedAt: time.Date(2026, 12, 5, 1, 28, 10, 355e6, time.UTC),
	}
	if !reflect.DeepEqual(info, want) {
		t.Errorf("info %+v, want %+v", info, want)
	}
	s.answer("GET", "/asterisk/info", 503, `{"message":"down"}`)
	if _, err := s.client(t).Info(context.Background()); !errors.Is(err, asterisk.ErrUnavailable) {
		t.Errorf("error %v", err)
	}
}

// A stop closes the event socket with a close frame and status 1000, so
// Asterisk sees the application leave and not a broken socket; also when
// nobody reads the events.
func TestStopClosesTheSocketNormally(t *testing.T) {
	for _, reading := range []bool{true, false} {
		status := make(chan websocket.StatusCode, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/ari/events" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			if !reading {
				// More events than the client's buffer holds, so its
				// reader blocks on the full channel.
				for i := 0; i < 4; i++ {
					_ = conn.Write(context.Background(), websocket.MessageText, sample(t, "ChannelHold"))
				}
			}
			_, _, err = conn.Read(context.Background())
			status <- websocket.CloseStatus(err)
		}))
		c, err := New(Config{URL: srv.URL + "/ari", Username: "neopbx", Password: "example-secret",
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), EventBuffer: 2})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- c.Run(ctx) }()
		if ev := next(t, c); ev.Kind() != "ConnectionRestored" {
			t.Fatalf("first event %s", ev.Kind())
		}
		if !reading {
			time.Sleep(100 * time.Millisecond)
		}
		cancel()
		select {
		case got := <-status:
			if got != websocket.StatusNormalClosure {
				t.Errorf("reading %v: close status %v, want 1000", reading, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("reading %v: the socket was not closed", reading)
		}
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
		srv.Close()
	}
}

// Asterisk answers the WebSocket's upgrade before it registers the
// application, and the subscription is 404 until then. The connection is
// reported once Asterisk knows the application (#326).
func TestTheConnectionIsReportedOnceAsteriskKnowsTheApplication(t *testing.T) {
	s := newARIServer(t)
	const path = "/applications/neopbx/subscription"
	s.answerFirst("POST", path, http.StatusNotFound, `{"message":"Application not found"}`)
	s.answerFirst("POST", path, http.StatusNotFound, `{"message":"Application not found"}`)
	c := s.client(t)
	run(t, c)
	accept(t, s)
	if ev := next(t, c); ev.Kind() != "ConnectionRestored" {
		t.Fatalf("got %s, want ConnectionRestored", ev.Kind())
	}
	n := 0
	for _, r := range s.recorded() {
		if r.Path == path {
			n++
		}
	}
	if n != 3 {
		t.Errorf("%d subscription attempts before the connection was reported, want 3", n)
	}
}

// SetVariable sends its name and value in a JSON body: Asterisk's HTTP
// server refuses a request line longer than 4 KB, and the adoption
// snapshot can be longer (#2016).
func TestSetVariableSendsAJSONBody(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	s.answer("POST", "/channels/c1/variable", http.StatusNoContent, "")
	value := `{"call":"c1","name":"Ä, \"x\""}` + strings.Repeat("x", 5000)
	if err := c.SetVariable(t.Context(), "c1", "NPBX_ADOPT", value); err != nil {
		t.Fatal(err)
	}
	var got *recorded
	for _, r := range s.recorded() {
		if r.Path == "/channels/c1/variable" {
			got = &r
		}
	}
	if got == nil || got.Method != "POST" || len(got.Query) != 0 {
		t.Fatalf("request %+v", got)
	}
	var body map[string]string
	if err := json.Unmarshal([]byte(got.Body), &body); err != nil || body["variable"] != "NPBX_ADOPT" || body["value"] != value {
		t.Fatalf("body %q: %v", got.Body, err)
	}
}

// A server without devices and lines has no PJSIP endpoint, and Asterisk
// refuses the subscription to endpoint:PJSIP. That is expected: the client
// says so once at info level, without a warning, and tries again at once
// when Resubscribe is called after an apply instead of waiting out its
// pause (#175).
func TestARefusedEndpointSubscriptionIsQuietAndTriesAgainOnResubscribe(t *testing.T) {
	s := newARIServer(t)
	const path = "/applications/neopbx/subscription"
	s.answer("POST", path, http.StatusUnprocessableEntity, `{"message":"Event source does not exist"}`)
	var logged syncBuffer
	c, err := New(Config{
		URL: s.srv.URL + "/ari", Username: "neopbx", Password: "example-secret",
		Logger:     slog.New(slog.NewTextHandler(&logged, nil)),
		MinBackoff: time.Hour, MaxBackoff: time.Hour, PingInterval: time.Second,
		Subscriptions: []string{"endpoint:PJSIP"},
	})
	if err != nil {
		t.Fatal(err)
	}
	run(t, c)
	accept(t, s)
	if ev := next(t, c); ev.Kind() != "ConnectionRestored" {
		t.Fatalf("got %s, want ConnectionRestored", ev.Kind())
	}
	subs := func() int {
		n := 0
		for _, r := range s.recorded() {
			if r.Path == path {
				n++
			}
		}
		return n
	}
	if n := subs(); n != 1 {
		t.Fatalf("%d subscription attempts before the pause, want 1", n)
	}
	out := logged.String()
	if strings.Contains(out, "level=WARN") || !strings.Contains(out, "no PJSIP endpoint yet") {
		t.Errorf("the log says:\n%s", out)
	}

	s.answer("POST", path, http.StatusNoContent, "")
	c.Resubscribe()
	for deadline := time.Now().Add(5 * time.Second); subs() < 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Resubscribe did not try again before the pause ran out")
		}
	}
}

// syncBuffer is a bytes.Buffer for a logger that writes from goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// A phone is told how its transfer went after a value was read in the call's
// own order. When that fails, and on a channel that is gone, it is told
// nothing.
func TestAPhoneIsToldHowItsTransferWent(t *testing.T) {
	const read, tell = "GET /channels/c1/variable", "POST /channels/c1/transfer_progress"
	for _, tc := range []struct {
		name   string
		status int
		want   []string
		gone   bool
	}{
		{"told", http.StatusOK, []string{read, tell}, false},
		{"failed", http.StatusInternalServerError, []string{read}, false},
		{"gone", http.StatusNotFound, []string{read}, true},
	} {
		s := newARIServer(t)
		s.answer("GET", "/channels/c1/variable", tc.status, `{"value":"call-1@198.51.100.7"}`)
		err := s.client(t).TransferProgress(t.Context(), "c1", asterisk.TransferAnswered)
		if (err == nil) != (len(tc.want) == 2) || errors.Is(err, asterisk.ErrNotFound) != tc.gone {
			t.Errorf("%s: error %v", tc.name, err)
		}
		var got []string
		for _, r := range s.recorded() {
			got = append(got, r.Method+" "+r.Path)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: requests %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Nor is it told anything without an answer in time.
func TestAPhoneIsToldNothingWithoutAnAnswerInTime(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Method)
		mu.Unlock()
		<-r.Context().Done()
	}))
	defer srv.Close()
	c, err := New(Config{URL: srv.URL + "/ari", Username: "neopbx", Password: "example-secret"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := c.TransferProgress(ctx, "c1", asterisk.TransferDeclined); !errors.Is(err, asterisk.ErrUnavailable) {
		t.Errorf("error %v, want unavailable", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(got, []string{"GET"}) {
		t.Errorf("requests %q, want only the read", got)
	}
}
