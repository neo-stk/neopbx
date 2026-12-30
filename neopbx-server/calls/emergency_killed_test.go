//go:build calls

package calls_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// killedServer ends every request to Asterisk of the server that runs, from the first
// one before says yes to, as when the server is killed right before it.
type killedServer struct {
	next http.RoundTripper
	k    *kill
	dead bool
}

type kill struct {
	mu     sync.Mutex
	before func(request string) bool
	came   chan struct{}
}

func (s *killedServer) RoundTrip(r *http.Request) (*http.Response, error) {
	s.k.mu.Lock()
	if !s.dead && s.k.before != nil && s.k.before(r.Method+" "+r.URL.Path) {
		s.dead, s.k.before = true, nil
		close(s.k.came)
	}
	dead := s.dead
	s.k.mu.Unlock()
	if dead {
		return nil, errors.New("the server is gone")
	}
	return s.next.RoundTrip(r)
}

// The server is killed at the worst moments of an emergency call: before it marked the
// call, and between making a line's channel in Asterisk and dialling it. The next server
// places the call again, over the same line when there is no other, and the emergency
// service gets it once. One that rings already is left alone (#3216).
func TestAnEmergencyCallAsItsServerIsKilledIsPlacedOnce(t *testing.T) {
	t.Parallel()
	nth := func(n int, part string) func(string) bool {
		return func(request string) bool {
			if strings.Contains(request, part) {
				n--
			}
			return n == 0
		}
	}
	for _, tc := range []struct {
		name    string
		before  func(string) bool
		oneLine bool
		carrier carriersim.Options
		// most is how long the caller may wait for the service once a server runs
		most time.Duration
	}{
		{name: "before it is marked", before: nth(1, "/variable"), most: 2 * time.Second},
		{name: "before the line is dialled", before: nth(1, "/dial"), most: 6 * time.Second},
		{name: "before the only line is dialled", before: nth(1, "/dial"), oneLine: true, most: 6 * time.Second},
		{name: "before the second line is dialled", before: nth(2, "/dial"),
			carrier: carriersim.Options{RefuseEmergency: carriersim.Address}, most: 6 * time.Second},
		{name: "as the line rings, before that is saved", before: nth(1, "/asterisk/variable"),
			carrier: carriersim.Options{RingEmergency: carriersim.Address, AnswerEmergencyAfter: 6 * time.Second}, most: 9 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			k := &kill{came: make(chan struct{})}
			setup := outsideSetup(func(r *engine.Routing) {
				if tc.oneLine {
					delete(r.Trunks, calls.TrunkRegistration)
				}
			})
			setup.Carrier = &tc.carrier
			setup.ARITransport = func(next http.RoundTripper) http.RoundTripper { return &killedServer{next: next, k: k} }
			pbx := calls.Start(t, setup)
			pbx.WaitRegistered()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			k.mu.Lock()
			k.before = tc.before
			k.mu.Unlock()
			out, err := pbx.Phone("a1").Dial(ctx, "112")
			must(t, err)
			select {
			case <-k.came:
			case <-ctx.Done():
				t.Fatal("the server was not killed")
			}
			pbx.StopEngine()
			pbx.StartEngine()
			began := time.Now()
			must(t, out.WaitRinging(ctx))
			must(t, out.WaitAnswered(ctx))
			if took := time.Since(began); took > tc.most {
				t.Errorf("the emergency service answered %s after the next server came, want %s at most", took, tc.most)
			}
			must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
			must(t, out.Hangup(ctx))
			answered := 0
			for _, r := range waitRecords(t, pbx, answeredEmergencies(1)) {
				if r.Emergency() && r.Answered() {
					answered++
				}
				if tc.carrier.RingEmergency != "" && r.Trunk != carriersim.Address {
					t.Errorf("another line was dialled beside the one that rang: %+v", r)
				}
			}
			if answered != 1 {
				t.Errorf("the emergency service took %d calls, want 1", answered)
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}
