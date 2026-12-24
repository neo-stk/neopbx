package ari

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// stuckServer is an Asterisk that answers the requests in answers and
// never answers any other: such a request waits until the client gives
// up. It records each request and when the client gave up on it.
type stuckServer struct {
	srv     *httptest.Server
	answers map[string]string // "METHOD path" to a JSON body, status 200

	release chan struct{}

	mu      sync.Mutex
	seen    []string
	gaveUp  []string
	changed chan struct{}
}

func newStuckServer(t *testing.T, answers map[string]string) *stuckServer {
	s := &stuckServer{answers: answers, changed: make(chan struct{}, 64), release: make(chan struct{})}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/ari")
		s.note(&s.seen, key)
		if body, ok := s.answers[key]; ok {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, body)
			return
		}
		select {
		case <-r.Context().Done():
			s.note(&s.gaveUp, key)
		case <-s.release:
		}
	}))
	t.Cleanup(s.srv.Close)
	// Runs before Close, so a request nobody gave up on cannot block it.
	t.Cleanup(func() { close(s.release) })
	return s
}

func (s *stuckServer) note(list *[]string, key string) {
	s.mu.Lock()
	*list = append(*list, key)
	s.mu.Unlock()
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// waitFor waits until key is in the list that pick returns.
func (s *stuckServer) waitFor(t *testing.T, what string, pick func() []string, key string, within time.Duration) {
	t.Helper()
	deadline := time.After(within)
	for {
		s.mu.Lock()
		found := false
		for _, k := range pick() {
			if k == key {
				found = true
			}
		}
		s.mu.Unlock()
		if found {
			return
		}
		select {
		case <-s.changed:
		case <-deadline:
			t.Fatalf("%s %s did not happen within %v", what, key, within)
		}
	}
}

func (s *stuckServer) client(t *testing.T, requestTimeout time.Duration) *Client {
	c, err := New(Config{
		URL:            s.srv.URL + "/ari",
		Username:       "neopbx",
		Password:       "example-secret",
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		RequestTimeout: requestTimeout,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// within runs fn and fails the test when it does not return within d.
func within(t *testing.T, d time.Duration, what string, fn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(d):
		t.Fatalf("%s still blocks after %v", what, time.Since(start))
		return nil
	}
}

const createdB1 = `{"id":"c1-1","name":"PJSIP/dev-b1-00000001","state":"Down"}`

// Issue #55: a dial request Asterisk does not answer made Originate hang
// the channel up with no deadline at all, which held the engine's loop.
func TestOriginateKeepsTheCallersDeadlineWhenTheDialHangs(t *testing.T) {
	s := newStuckServer(t, map[string]string{"POST /channels/create": createdB1})
	c := s.client(t, 10*time.Second)
	err := within(t, time.Second, "Originate with a 200 ms context", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_, err := c.Originate(ctx, asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"})
		return err
	})
	if !errors.Is(err, asterisk.ErrUnavailable) {
		t.Fatalf("error %v, want unavailable", err)
	}
	// The channel is still hung up.
	s.waitFor(t, "hang-up", func() []string { return s.seen }, "DELETE /channels/c1-1", 2*time.Second)
}

func TestTheHangUpAfterAFailedDialHasADeadline(t *testing.T) {
	s := newStuckServer(t, map[string]string{"POST /channels/create": createdB1})
	c := s.client(t, 300*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	c.Originate(ctx, asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"})
	s.waitFor(t, "giving up on", func() []string { return s.gaveUp }, "DELETE /channels/c1-1", 2*time.Second)
}

func TestOriginateHangsUpWhenTheCreateGetsNoAnswer(t *testing.T) {
	s := newStuckServer(t, map[string]string{"DELETE /channels/c1-1": `{}`})
	c := s.client(t, time.Second)
	err := within(t, 2*time.Second, "Originate", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_, err := c.Originate(ctx, asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"})
		return err
	})
	if !errors.Is(err, asterisk.ErrUnavailable) {
		t.Fatalf("error %v, want unavailable", err)
	}
	// Asterisk may have made the channel: it is hung up to be sure.
	s.waitFor(t, "hang-up", func() []string { return s.seen }, "DELETE /channels/c1-1", 2*time.Second)
}

// Asterisk carries the create out after the client gave it up: the first
// hang-ups find nothing, and it is hung up once it is there (#2964).
func TestOriginateHangsUpAChannelThatIsMadeLate(t *testing.T) {
	var hangups atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodDelete:
			select {
			case <-r.Context().Done():
			case <-release:
			}
		case hangups.Add(1) < 3:
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	c, err := New(Config{URL: srv.URL + "/ari", RequestTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Originate(ctx, asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"}); !errors.Is(err, asterisk.ErrUnavailable) {
		t.Fatalf("error %v, want unavailable", err)
	}
	for deadline := time.Now().Add(5 * time.Second); hangups.Load() < 3; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d hang-ups, want them until the channel is there", hangups.Load())
		}
	}
	time.Sleep(time.Second)
	if n := hangups.Load(); n != 3 {
		t.Errorf("%d hang-ups, want none after the channel was hung up", n)
	}
}

func TestOriginateLeavesTheChannelAloneWhenAsteriskRefusedTheCreate(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	// Another channel has this id: it must not be hung up.
	s.answer("POST", "/channels/create", 409, `{"message":"Channel with given unique ID already exists"}`)
	_, err := c.Originate(t.Context(), asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"})
	if !errors.Is(err, asterisk.ErrConflict) {
		t.Fatalf("error %v, want conflict", err)
	}
	time.Sleep(100 * time.Millisecond)
	for _, r := range s.recorded() {
		if r.Method == "DELETE" {
			t.Fatalf("hung up %s after a refused create", r.Path)
		}
	}
}

func TestRequestsWithoutADeadlineGetOne(t *testing.T) {
	s := newStuckServer(t, nil)
	c := s.client(t, 200*time.Millisecond)
	err := within(t, 2*time.Second, "Answer with a context without deadline", func() error {
		return c.Answer(context.Background(), "c1-1")
	})
	if !errors.Is(err, asterisk.ErrUnavailable) {
		t.Fatalf("error %v, want unavailable", err)
	}
}
