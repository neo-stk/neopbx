package ari

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// closingARI is an ARI server that closes a connection that served a
// request before as the next request on it arrives, without an answer:
// what Asterisk does when it closes an idle connection (session_keep_alive)
// in the moment a request goes out on it. It knows bridges, playbacks and
// DTMF.
type closingARI struct {
	srv *httptest.Server

	mu sync.Mutex
	// keepAlive closes a connection idle this long under the next request
	keepAlive time.Duration
	// closeNext closes the next request on a used connection, however
	// short its pause (the race); with carryOut the request is carried out
	// first and only its answer is lost
	closeNext, carryOut bool
	// closeOn closes the next request that is exactly "METHOD path"
	closeOn        string
	channels       map[string]bool
	created, dials int
	// dialAnswers are the answers of the dials carried out, in order;
	// after them a dial answers 204
	dialAnswers  []dialAnswer
	served       map[net.Conn]int
	idleSince    map[net.Conn]time.Time
	arrived      []string
	bridges      map[string]bool
	plays, tones int
}

type connKey struct{}

func newClosingARI(t *testing.T) *closingARI {
	s := &closingARI{served: map[net.Conn]int{}, idleSince: map[net.Conn]time.Time{}, bridges: map[string]bool{},
		channels: map[string]bool{}}
	s.srv = httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	s.srv.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		return context.WithValue(ctx, connKey{}, c)
	}
	s.srv.Config.ConnState = func(c net.Conn, st http.ConnState) {
		if st == http.StateIdle {
			s.mu.Lock()
			s.idleSince[c] = time.Now()
			s.mu.Unlock()
		}
	}
	s.srv.Start()
	t.Cleanup(s.srv.Close)
	return s
}

func (s *closingARI) client(t *testing.T, cfg Config) *Client {
	cfg.URL, cfg.Username, cfg.Password = s.srv.URL+"/ari", "neopbx", "example-secret"
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (s *closingARI) serve(w http.ResponseWriter, r *http.Request) {
	conn := r.Context().Value(connKey{}).(net.Conn)
	s.mu.Lock()
	req := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/ari/")
	s.arrived = append(s.arrived, req)
	used := s.served[conn] > 0
	s.served[conn]++
	idle := time.Since(s.idleSince[conn])
	named := s.closeOn != "" && req == s.closeOn
	closing := used && (s.closeNext || named || (s.keepAlive > 0 && idle >= s.keepAlive))
	carry := !closing || s.carryOut
	if closing && (s.closeNext || named) {
		s.closeNext, s.closeOn, s.carryOut = false, "", false
	}
	status, body := http.StatusNoContent, any(nil)
	if carry {
		status, body = s.carryOutLocked(r)
	}
	s.mu.Unlock()
	if closing {
		c, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = c.Close()
		}
		return
	}
	if body == nil {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *closingARI) carryOutLocked(r *http.Request) (int, any) {
	path := strings.TrimPrefix(r.URL.Path, "/ari/")
	switch {
	case path == "asterisk/info":
		return http.StatusOK, map[string]any{}
	case strings.HasPrefix(path, "bridges/"):
		id := strings.TrimPrefix(path, "bridges/")
		bridge := map[string]any{"id": id, "bridge_type": "mixing", "name": r.URL.Query().Get("name"), "channels": []string{}}
		if r.Method == http.MethodGet {
			if !s.bridges[id] {
				return http.StatusNotFound, map[string]string{"message": "Bridge not found"}
			}
			return http.StatusOK, bridge
		}
		if s.bridges[id] {
			return http.StatusConflict, map[string]string{"message": "Bridge with id '" + id + "' already exists"}
		}
		s.bridges[id] = true
		return http.StatusOK, bridge
	case path == "channels" || path == "channels/create":
		id := r.URL.Query().Get("channelId")
		if s.channels[id] {
			return http.StatusConflict, map[string]string{"message": "Channel with given unique ID already exists"}
		}
		s.channels[id] = true
		s.created++
		return http.StatusOK, map[string]any{"id": id, "name": "PJSIP/" + id, "state": "Down"}
	case strings.HasSuffix(path, "/dial"):
		if len(s.dialAnswers) > 0 {
			a := s.dialAnswers[0]
			s.dialAnswers = s.dialAnswers[1:]
			return a.status, map[string]string{"message": a.message}
		}
		s.dials++
		return http.StatusNoContent, nil
	case strings.HasPrefix(path, "channels/") && strings.Count(path, "/") == 1:
		id := strings.TrimPrefix(path, "channels/")
		if !s.channels[id] {
			return http.StatusNotFound, map[string]string{"message": "Channel not found"}
		}
		if r.Method == http.MethodDelete {
			delete(s.channels, id)
			return http.StatusNoContent, nil
		}
		return http.StatusOK, map[string]any{"id": id, "name": "PJSIP/" + id, "state": "Down"}
	case strings.Contains(path, "/play/"):
		s.plays++
		return http.StatusCreated, map[string]any{"id": path[strings.LastIndex(path, "/")+1:], "state": "queued"}
	case strings.HasSuffix(path, "/dtmf"):
		s.tones++
		return http.StatusNoContent, nil
	}
	return http.StatusNotFound, map[string]string{"message": "Not found"}
}

type dialAnswer struct {
	status  int
	message string
}

func (s *closingARI) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *closingARI) seen() ([]string, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.arrived...), s.plays, s.tones
}

// warm sends one request, so the client keeps a used connection.
func warm(t *testing.T, c *Client) {
	t.Helper()
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTheClientLetsGoOfIdleConnectionsBeforeAsteriskClosesThem(t *testing.T) {
	// Asterisk closes an idle connection after 15 s by default; the
	// default client lets go of it well before
	if IdleTimeout > 15*time.Second/2 {
		t.Errorf("IdleTimeout %s is not well below Asterisk's 15 s", IdleTimeout)
	}
	if got := newTransport().IdleConnTimeout; got != IdleTimeout {
		t.Errorf("the default transport keeps idle connections %s, want %s", got, IdleTimeout)
	}

	// A command after a pause longer than the client keeps a connection
	// and as long as Asterisk keeps it goes out on a new one; DTMF is never
	// sent twice, so only a new connection brings it through
	s := newClosingARI(t)
	s.set(func() { s.keepAlive = 300 * time.Millisecond })
	c := s.client(t, Config{})
	c.http.Transport.(*http.Transport).IdleConnTimeout = 100 * time.Millisecond
	warm(t, c)
	time.Sleep(400 * time.Millisecond)
	if err := c.SendDTMF(context.Background(), "ch-1", asterisk.DTMF{Digits: "1"}); err != nil {
		t.Fatalf("DTMF after a pause: %v", err)
	}
	if _, _, tones := s.seen(); tones != 1 {
		t.Errorf("Asterisk got %d tones, want 1", tones)
	}
}

func TestACommandWhoseConnectionClosesUnderItGoesOutOnceMoreWhenThatCannotActTwice(t *testing.T) {
	ctx := context.Background()

	t.Run("a bridge the first request did not make", func(t *testing.T) {
		s := newClosingARI(t)
		c := s.client(t, Config{})
		warm(t, c)
		s.set(func() { s.closeNext = true })
		b, err := c.CreateBridge(ctx, asterisk.BridgeRequest{ID: "c1", Name: "call c1"})
		if err != nil {
			t.Fatalf("create bridge: %v", err)
		}
		if b.ID != "c1" {
			t.Errorf("bridge %q, want c1", b.ID)
		}
		if arrived, _, _ := s.seen(); strings.Join(arrived, ", ") != "GET asterisk/info, POST bridges/c1, POST bridges/c1" {
			t.Errorf("Asterisk got %v", arrived)
		}
	})

	t.Run("a bridge the first request made before its answer was lost", func(t *testing.T) {
		s := newClosingARI(t)
		c := s.client(t, Config{})
		warm(t, c)
		s.set(func() { s.closeNext, s.carryOut = true, true })
		b, err := c.CreateBridge(ctx, asterisk.BridgeRequest{ID: "c2", Name: "call c2"})
		if err != nil {
			t.Fatalf("create bridge: %v", err)
		}
		if b.ID != "c2" || b.Type != asterisk.BridgeMixing {
			t.Errorf("bridge %+v, want c2 read back after 409", b)
		}
		if arrived, _, _ := s.seen(); strings.Join(arrived, ", ") != "GET asterisk/info, POST bridges/c2, POST bridges/c2, GET bridges/c2" {
			t.Errorf("Asterisk got %v", arrived)
		}
	})

	t.Run("a playback goes out once even when its answer is lost", func(t *testing.T) {
		s := newClosingARI(t)
		c := s.client(t, Config{})
		warm(t, c)
		s.set(func() { s.closeNext, s.carryOut = true, true })
		err := c.Play(ctx, asterisk.PlayRequest{ID: "pb-1", Channel: "ch-1", Media: []string{"sound:beep"}})
		if !errors.Is(err, asterisk.ErrUnavailable) {
			t.Errorf("play: %v, want unavailable", err)
		}
		if _, plays, _ := s.seen(); plays != 1 {
			t.Errorf("Asterisk played %d times, want 1", plays)
		}
	})

	t.Run("DTMF is not sent again", func(t *testing.T) {
		s := newClosingARI(t)
		c := s.client(t, Config{})
		warm(t, c)
		s.set(func() { s.closeNext = true })
		err := c.SendDTMF(ctx, "ch-1", asterisk.DTMF{Digits: "1"})
		if !errors.Is(err, asterisk.ErrUnavailable) {
			t.Errorf("DTMF: %v, want unavailable", err)
		}
		if arrived, _, tones := s.seen(); len(arrived) != 2 || tones != 0 {
			t.Errorf("Asterisk got %v and %d tones, want the one DTMF request and none carried out", arrived, tones)
		}
	})
}

func TestARepeatedDialThatFindsTheChannelOutsideTheApplicationKeepsDialling(t *testing.T) {
	// The first dial closes under its request; the repeat comes before the
	// channel entered the application and gets 409 "not in Stasis"; the
	// dial is tried again until it goes out (review 77)
	s := newClosingARI(t)
	c := s.client(t, Config{})
	warm(t, c)
	s.set(func() {
		s.closeOn = "POST channels/c1-1/dial"
		s.dialAnswers = []dialAnswer{{http.StatusConflict, "Channel not in Stasis application"}}
	})
	if _, err := c.Originate(context.Background(), asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1", AppArgs: []string{"leg", "c1"}}); err != nil {
		t.Fatalf("originate: %v", err)
	}
	arrived, _, _ := s.seen()
	dials := 0
	for _, a := range arrived {
		if a == "POST channels/c1-1/dial" {
			dials++
		}
	}
	s.mu.Lock()
	done := s.dials
	s.mu.Unlock()
	if dials != 3 || done != 1 {
		t.Errorf("Asterisk got %d dial requests and dialled %d times, want 3 and 1: %v", dials, done, arrived)
	}
}

func TestARepeatedDialOfAChannelTheFirstDialledCountsAsDone(t *testing.T) {
	s := newClosingARI(t)
	c := s.client(t, Config{})
	warm(t, c)
	s.set(func() {
		s.closeOn, s.carryOut = "POST channels/c1-1/dial", true
		s.dialAnswers = []dialAnswer{{http.StatusNoContent, ""}, {http.StatusConflict, "Channel is not in the 'Down' state"}}
	})
	if _, err := c.Originate(context.Background(), asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"}); err != nil {
		t.Fatalf("originate: %v", err)
	}
}

func TestAnOriginateWhoseAnswerIsLostMakesOneChannel(t *testing.T) {
	for _, tc := range []struct {
		name, closeOn string
		req           asterisk.OriginateRequest
	}{
		{"an emergency call's trunk leg", "POST channels/create", asterisk.OriginateRequest{
			ID: "c7-2", Endpoint: "PJSIP/112@trk-1", AppArgs: []string{"leg", "c7"}, Variables: map[string]string{"CALLERID(pres)": "allowed"}}},
		{"an originate into the dialplan", "POST channels", asterisk.OriginateRequest{
			ID: "c8-2", Endpoint: "PJSIP/+493023125999@trk-1", Dialplan: &asterisk.DialplanTarget{Context: "neopbx-out", Extension: "s"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newClosingARI(t)
			c := s.client(t, Config{})
			warm(t, c)
			s.set(func() { s.closeOn, s.carryOut = tc.closeOn, true })
			ch, err := c.Originate(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("originate: %v", err)
			}
			if string(ch.ID) != string(tc.req.ID) {
				t.Errorf("channel %q, want %q read back", ch.ID, tc.req.ID)
			}
			s.mu.Lock()
			created, channels := s.created, len(s.channels)
			s.mu.Unlock()
			if created != 1 || channels != 1 {
				t.Errorf("Asterisk made %d channels (%d alive), want 1", created, channels)
			}
		})
	}
}

func TestAFirstRequestsNotFoundStaysAnError(t *testing.T) {
	// 404 counts as done only on the repeat after a connection failure
	s := newClosingARI(t)
	c := s.client(t, Config{})
	warm(t, c)
	if err := c.Hangup(context.Background(), "gone-1", asterisk.CauseNormal); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("hang up of an unknown channel: %v, want not found", err)
	}
}
