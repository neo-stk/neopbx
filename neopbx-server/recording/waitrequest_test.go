package recording

// A change of parties that waits for a recording to stop, and emergency
// calls made by a transfer or a join (P138b). Only the fake Asterisk and
// the fake provider; the emergency number is the test plan's.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// limitGuard is a call guard with a maximum duration and an Admit answer.
type limitGuard struct {
	max    time.Duration
	refuse string
}

func (g limitGuard) CountryAllowed(engine.Extension, string) bool                { return true }
func (g limitGuard) Admit(engine.Extension, string, []engine.LiveOutside) string { return g.refuse }
func (g limitGuard) OutsideEnded(string, string, engine.LiveOutside)             {}
func (g limitGuard) MaxDuration(engine.Extension) time.Duration                  { return g.max }
func (g limitGuard) MaxInternalDuration(engine.Extension) time.Duration          { return 0 }

// stopHolder2 holds the next n stops until released; later stops go
// through.
type stopHolder2 struct {
	stopFailer
	hmu     sync.Mutex
	left    int
	hold    chan struct{}
	waiting sync.WaitGroup
}

func (s *stopHolder2) StopRecording(ctx context.Context, name string) error {
	s.hmu.Lock()
	var ch chan struct{}
	if s.left > 0 {
		s.left--
		ch = s.hold
		s.waiting.Done()
	}
	s.hmu.Unlock()
	if ch != nil {
		<-ch
	}
	return s.stopFailer.StopRecording(ctx, name)
}

func (s *stopHolder2) holdStops(t *testing.T, n int) (release func()) {
	s.hmu.Lock()
	s.hold, s.left = make(chan struct{}), n
	s.waiting.Add(n)
	ch := s.hold
	s.hmu.Unlock()
	var once sync.Once
	release = func() { once.Do(func() { close(ch) }) }
	t.Cleanup(release)
	return release
}

// waitConfig is withEmergency with an optional call guard and an Asterisk
// whose stops can be held.
func waitConfig(t *testing.T, s *stopHolder2, guard engine.CallGuard) func(*engine.Config) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	testPlan := *plan
	testPlan.EmergencyPlan.Numbers = []string{strings.TrimPrefix(emergencyNumber, "+")}
	r := &engine.Routing{
		Plan: &testPlan,
		Trunks: map[string]engine.Trunk{
			"1": {ID: "1", Name: "Carrier A", Enabled: true, Inbound: true, Outbound: true, MainNumber: "+493023125000",
				Numbers: []string{"+493023125000"}, Domain: "carrier-a.example", NetworkHeader: "pai",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"},
		},
		Outbound:  []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
		Guard:     guard,
	}
	return func(cfg *engine.Config) {
		cfg.Routing = engine.StaticRouting{R: r}
		s.install(cfg)
		cfg.Asterisk = s
	}
}

// eventually polls cond without Sync (Sync waits for held stops).
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// ranContext closes ran when the engine's loop takes up the request that
// carries it: the loop looks at its context's error before it acts.
type ranContext struct {
	context.Context
	once sync.Once
	ran  chan struct{}
}

func (c *ranContext) Err() error {
	c.once.Do(func() { close(c.ran) })
	return c.Context.Err()
}

// askLoop makes a request of the engine and returns once the loop's step
// that took it up is over: by then it is carried out, or waits for a stop.
// However slow that step is, it says nothing about which of the two.
func askLoop(h *harness, request func(context.Context) error) <-chan error {
	ctx := &ranContext{Context: context.Background(), ran: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- request(ctx) }()
	<-ctx.ran
	// The loop runs one step at a time.
	callEnded(h, "c1")
	return done
}

func callEnded(h *harness, id string) bool {
	err := h.eng.WithCall(context.Background(), id, func(*engine.Call) error { return nil })
	return errors.Is(err, engine.ErrCallNotFound)
}

// A party hangs up while a transfer waits for the stop's answer: the
// request gets an answer, nobody rings, nothing is left.
func TestACallThatEndsDuringTheWaitAnswersTheRequest(t *testing.T) {
	for _, way := range []string{"api/caller hangs up", "api/agent hangs up", "phone/caller hangs up"} {
		t.Run(way, func(t *testing.T) {
			s := &stopHolder2{}
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, waitConfig(t, s, nil), func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			colleague := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Hour})
			caller.Dial("202")
			h.advance(5 * time.Second)
			release := s.holdStops(t, 1)
			done := make(chan error, 1)
			if strings.HasPrefix(way, "api") {
				go func() { done <- h.eng.Transfer(context.Background(), "c1", "2", "203") }()
			} else if !agent.Transfer("203") {
				t.Fatal("no phone transfer")
			}
			s.waiting.Wait()
			if strings.Contains(way, "agent hangs up") {
				agent.HangUp()
			} else {
				caller.HangUp()
			}
			eventually(t, "the call ends", func() bool { return callEnded(h, "c1") })
			release()
			if strings.HasPrefix(way, "api") {
				select {
				case err := <-done:
					t.Logf("the waiting transfer answers %v", err)
					if err == nil {
						t.Error("a transfer of a call that ended during the wait reported success")
					}
				case <-time.After(3 * time.Second):
					t.Fatal("the API request never got an answer")
				}
			}
			h.settle()
			t.Logf("agent transfer states %v", agent.TransferStates())
			if colleague.Calls() != 0 {
				t.Error("the colleague rings for a call that ended during the wait")
			}
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// A second transfer is asked for while the first waits: exactly one goes
// out, and an emergency transfer goes out at once.
func TestOneTransferGoesOutWhenASecondIsAskedDuringTheWait(t *testing.T) {
	for _, second := range []string{"api", "phone", "emergency"} {
		t.Run(second, func(t *testing.T) {
			s := &stopHolder2{}
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, waitConfig(t, s, nil), func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			c3 := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Hour})
			c4 := h.phone(h.ext("4", "204", "10"), "d1", fake.Behaviour{AnswerAfter: time.Hour})
			service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Hour})
			caller.Dial("202")
			h.advance(5 * time.Second)
			release := s.holdStops(t, 1)
			first := make(chan error, 1)
			go func() { first <- h.eng.Transfer(context.Background(), "c1", "2", "203") }()
			s.waiting.Wait()
			var secondDone <-chan error
			switch second {
			case "api":
				secondDone = askLoop(h, func(ctx context.Context) error { return h.eng.Transfer(ctx, "c1", "2", "204") })
			case "phone":
				if !agent.Transfer("204") {
					t.Fatal("no phone transfer")
				}
				answered := make(chan error, 1)
				answered <- nil
				secondDone = answered
				time.Sleep(50 * time.Millisecond)
			case "emergency":
				done := askLoop(h, func(ctx context.Context) error { return h.eng.Transfer(ctx, "c1", "2", emergencyNumber) })
				// The first transfer's stop is still held, so an emergency
				// transfer that waited for it would not have rung anyone.
				if service.Calls() != 1 {
					t.Fatal("the emergency transfer waits behind the first transfer")
				}
				if err := <-done; err != nil {
					t.Fatalf("the emergency transfer during the wait: %v", err)
				}
				answered := make(chan error, 1)
				answered <- nil
				secondDone = answered
			}
			release()
			var e1, e2 error
			select {
			case e1 = <-first:
			case <-time.After(3 * time.Second):
				t.Fatal("first transfer never answered")
			}
			select {
			case e2 = <-secondDone:
			case <-time.After(3 * time.Second):
				t.Fatal("second transfer never answered")
			}
			h.settle()
			t.Logf("first %v, second %v; 203 calls %d, 204 calls %d, service calls %d; agent transfer states %v",
				e1, e2, c3.Calls(), c4.Calls(), service.Calls(), agent.TransferStates())
			targets := c3.Calls() + c4.Calls() + service.Calls()
			if targets != 1 {
				t.Errorf("%d transfer targets were called, want exactly one", targets)
			}
			if second == "emergency" && (service.Calls() != 1 || e1 == nil) {
				t.Errorf("after the emergency transfer the first transfer answered %v", e1)
			}
			caller.HangUp()
			agent.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// The API request ends while the transfer waits: it answers its context's
// error and nothing is carried out afterwards (P138b).
func TestARequestThatGivesUpDuringTheWaitCarriesNothingOut(t *testing.T) {
	s := &stopHolder2{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, waitConfig(t, s, nil), func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	colleague := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Hour})
	caller.Dial("202")
	h.advance(5 * time.Second)
	release := s.holdStops(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := h.eng.Transfer(ctx, "c1", "2", "203")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the API answered %v, not that it gave up", err)
	}
	release()
	h.settle()
	if colleague.Calls() != 0 {
		t.Errorf("the API answered %v, yet the transfer went out afterwards (colleague rings %v)", err, colleague.Ringing())
	}
	caller.HangUp()
	h.advance(40 * time.Second)
}

// An outside call with a maximum duration is transferred to the emergency
// number: it is an emergency call now, and the limit does not end it
// (P138b).
func TestAnEmergencyCallByTransferIsFreeOfTheCallLimit(t *testing.T) {
	s := &stopHolder2{}
	h := newEngineHarness(t, nil, waitConfig(t, s, limitGuard{max: 60 * time.Second}), func(set *Settings) { set.Stereo = false })
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{})
	trunk := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	agent.Dial("03023125100")
	h.advance(10 * time.Second)
	if rec, _ := h.journal.Get("c1"); rec.AnsweredAt.IsZero() {
		t.Fatalf("the outside call was not answered: %+v", rec.Outcome)
	}
	if err := h.eng.Transfer(t.Context(), "c1", "2", emergencyNumber); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	rec, _ := h.journal.Get("c1")
	if !rec.Emergency {
		t.Fatal("not an emergency call after the transfer")
	}
	h.advance(2 * time.Minute)
	rec, _ = h.journal.Get("c1")
	ended := false
	for _, sg := range rec.Segments {
		if sg.Result == engine.SegmentMaxDuration {
			ended = true
		}
	}
	t.Logf("trunk dials %d, ended at %v, outcome %s", len(trunk.Dials()), rec.EndedAt, rec.Outcome)
	if ended || !rec.EndedAt.IsZero() {
		t.Errorf("the emergency call (by transfer) was ended by the outside call's maximum duration")
	}
	trunk.HangUp()
	h.advance(40 * time.Second)
}

// A merge with an emergency call is an emergency call while the
// emergency service is on it. Once it left, the two who stay are an
// ordinary call again: the ordinary rule records them and the call guard
// refuses what it refuses for anyone (P138b).
func TestAMergeIsAnOrdinaryCallAgainOnceTheEmergencyServiceLeft(t *testing.T) {
	s := &stopHolder2{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, waitConfig(t, s, limitGuard{refuse: engine.GuardTooManyCalls}), func(set *Settings) { set.Stereo = false })
	a := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	b := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	a.Dial("202")
	h.advance(5 * time.Second)
	b.Hold()
	b.Dial(emergencyNumber)
	h.advance(5 * time.Second)
	if err := h.eng.Merge(t.Context(), "c1", "c2", "2"); err != nil {
		t.Fatal(err)
	}
	b.Resume()
	h.advance(5 * time.Second)
	service.HangUp()
	h.advance(5 * time.Second)
	rec, _ := h.journal.Get("c1")
	st, _ := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "2")
	t.Logf("after the service left: a talks to b %v, c1 emergency %v, recording %+v", a.TalksTo(b), rec.Emergency, st)
	if a.TalksTo(b) && rec.Emergency {
		t.Error("201 and 202 talk on as an emergency call after the emergency service left")
	}
	if a.TalksTo(b) && !st.Recording {
		t.Error("the ordinary rule no longer records 201 and 202 after the emergency service left")
	}
	err := h.eng.Transfer(t.Context(), "c1", "2", "03023125100")
	t.Logf("a transfer to an outside number that the guard refuses for 202 answers %v", err)
	if err == nil {
		t.Error("the call guard's refusal does not apply to the call any more")
	}
	a.HangUp()
	b.HangUp()
	h.advance(40 * time.Second)
}
