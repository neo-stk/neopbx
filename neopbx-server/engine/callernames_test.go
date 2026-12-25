package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// slowNames answers a name only when the test lets it, as a lookup
// provider that takes its time.
type slowNames struct {
	name    string
	release chan struct{}
	mu      sync.Mutex
	asked   []string
	done    chan struct{}
}

func newSlowNames(name string) *slowNames {
	return &slowNames{name: name, release: make(chan struct{}), done: make(chan struct{}, 8)}
}

func (s *slowNames) CallerName(ctx context.Context, department, number string, onServer bool) string {
	s.mu.Lock()
	if onServer {
		number += " on the server"
	}
	s.asked = append(s.asked, department+" "+number)
	s.mu.Unlock()
	defer func() { s.done <- struct{}{} }()
	select {
	case <-s.release:
		return s.name
	case <-ctx.Done():
		return ""
	}
}

// wait waits for one lookup to return, for up to ten seconds.
func (s *slowNames) wait(t *testing.T) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Fatal("no lookup returned")
	}
}

// withNames restarts the routing harness's engine with names.
func withNames(h *routingHarness, names CallerNames, timeout time.Duration) {
	h.stopEngine()
	h.cfg.CallerNames, h.cfg.CallerNameTimeout = names, timeout
	h.startEngine()
}

// waitFor settles the engine until ok holds, for up to ten seconds: the
// name comes from a goroutine outside the manual clock.
func waitFor(h *routingHarness, what string, ok func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s", what)
		}
		h.settle()
		time.Sleep(2 * time.Millisecond)
	}
}

func TestALateCallerNameReachesTheRingingPhones(t *testing.T) {
	h := newRoutingHarness(t)
	names := newSlowNames("Clara Fernhill")
	withNames(h, names, time.Minute)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Hamburg"}, nil)
	h.settle()
	// The phones ring before the provider answered, with the name the
	// carrier sent.
	if !h.a1.Ringing() || !h.a2.Ringing() {
		t.Fatal("the phones wait for the lookup")
	}
	if got := h.a1.ShownCaller(); got.Name != "Hamburg" {
		t.Fatalf("a1 shows %+v", got)
	}
	var asked []string
	waitFor(h, "the lookup", func() bool {
		names.mu.Lock()
		defer names.mu.Unlock()
		asked = append([]string(nil), names.asked...)
		return len(asked) > 0
	})
	if len(asked) != 1 || asked[0] != "d1 +494066969123" {
		t.Fatalf("asked %v", asked)
	}
	close(names.release)
	// Each ringing phone gets the name in its own update
	waitFor(h, "the name on both phones", func() bool { return h.a1.ConnectedLine() != "" && h.a2.ConnectedLine() != "" })
	if got := h.a1.ConnectedLine(); got != `"Clara Fernhill" <04066969123>` {
		t.Errorf("a1 shows %q", got)
	}
	if got := h.a2.ConnectedLine(); got != `"Clara Fernhill" <04066969123>` {
		t.Errorf("a2 shows %q", got)
	}
	if calls := h.liveCalls(); len(calls) != 1 || calls[0].From.Name != "Clara Fernhill" {
		t.Errorf("live calls %+v", calls)
	}
	if types := h.sink.Types("c1"); !containsType(types, LiveCallChanged) {
		t.Errorf("live events %v", types)
	}
	h.a1.Answer()
	h.advance(time.Second)
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.From.Name != "Clara Fernhill" || rec.From.Number != "+494066969123" {
		t.Errorf("record from %+v", rec.From)
	}
	h.assertClean()
}

func TestACallerNameThatNeverComesLeavesTheCallAlone(t *testing.T) {
	h := newRoutingHarness(t)
	names := newSlowNames("Clara Fernhill")
	withNames(h, names, 30*time.Millisecond)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Hamburg"}, nil)
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("a1 does not ring")
	}
	names.wait(t) // the lookup gave up
	h.settle()
	h.a1.Answer()
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("no audio")
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.From.Name != "Hamburg" || rec.Outcome != OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	if got := h.a1.ConnectedLine(); got != "" {
		t.Errorf("a1 was sent %q", got)
	}
	h.assertClean()
}

func TestANameAfterTheCallEndedChangesNothing(t *testing.T) {
	h := newRoutingHarness(t)
	names := newSlowNames("Clara Fernhill")
	withNames(h, names, time.Minute)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Hamburg"}, nil)
	h.settle()
	h.carrierA.HangUp()
	h.settle()
	close(names.release)
	names.wait(t)
	h.settle()
	if rec := h.call("c1"); rec.From.Name != "Hamburg" || rec.Outcome != OutcomeCancelled {
		t.Errorf("record %+v", rec)
	}
	h.assertClean()
}

func TestAnAnonymousCallerIsNotLookedUp(t *testing.T) {
	h := newRoutingHarness(t)
	names := newSlowNames("Nobody")
	withNames(h, names, time.Minute)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "anonymous"}, nil)
	h.settle()
	h.carrierA.HangUp()
	h.settle()
	names.mu.Lock()
	defer names.mu.Unlock()
	if len(names.asked) != 0 {
		t.Errorf("asked %v", names.asked)
	}
}

func TestAnOutboundCallGetsTheCalledName(t *testing.T) {
	h := newRoutingHarness(t)
	names := newSlowNames("Hamburg Hafen GmbH")
	withNames(h, names, time.Minute)
	h.a1.Dial("040 66969123")
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("the outbound call waits for the lookup")
	}
	close(names.release)
	waitFor(h, "the called name", func() bool {
		calls := h.liveCalls()
		return len(calls) == 1 && calls[0].To.Name != ""
	})
	if got := h.a1.ConnectedLine(); got != `"Hamburg Hafen GmbH" <+494066969123>` {
		t.Errorf("a1 shows %q", got)
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.To.Name != "Hamburg Hafen GmbH" || rec.To.Number != "+494066969123" {
		t.Errorf("record to %+v", rec.To)
	}
	h.assertClean()
}

func containsType(list []LiveEventType, t LiveEventType) bool {
	for _, x := range list {
		if x == t {
			return true
		}
	}
	return false
}

// A name an application chose (ShowCallerAs, a call flow's "Show the call
// as") reaches the ringing phones and the record, and a lookup that
// answers later does not replace it.
func TestANameTheCallShowsIsKeptAgainstALateLookup(t *testing.T) {
	h := newRoutingHarness(t)
	names := newSlowNames("Clara Fernhill")
	withNames(h, names, time.Minute)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Hamburg"}, nil)
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("a1 does not ring")
	}
	if err := h.eng.Exec(context.Background(), func() { h.eng.calls["c1"].ShowCallerAs("VIP Hamburg") }); err != nil {
		t.Fatal(err)
	}
	waitFor(h, "the shown name on a1", func() bool { return h.a1.ConnectedLine() != "" })
	if got := h.a1.ConnectedLine(); got != `"VIP Hamburg" <04066969123>` {
		t.Errorf("a1 shows %q", got)
	}
	close(names.release)
	names.wait(t)
	h.settle()
	if got := h.a1.ConnectedLine(); got != `"VIP Hamburg" <04066969123>` {
		t.Errorf("after the lookup a1 shows %q", got)
	}
	h.a1.Answer()
	h.advance(time.Second)
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.From.Name != "VIP Hamburg" {
		t.Errorf("record from %+v", rec.From)
	}
	h.assertClean()
}

// While the emergency service may call back, the number of an incoming call goes to
// no lookup provider outside: only the phonebook on the server is asked. Before, an
// hour later and for a call out they are (#2852).
func TestACallBackIsLookedUpOnTheServerOnly(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	names := newSlowNames("")
	close(names.release)
	withNames(h, names, time.Minute)
	in := func(want string) {
		t.Helper()
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		names.wait(t)
		names.mu.Lock()
		got := names.asked[len(names.asked)-1]
		names.mu.Unlock()
		if got != want {
			t.Errorf("asked %q, want %q", got, want)
		}
		h.carrierA.HangUp()
		h.advance(3 * time.Second)
	}
	in("d1 +494066969123")
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	h.a1.HangUp()
	h.advance(3 * time.Second)
	in("d1 +494066969123 on the server")
	h.a1.Dial("04066969123")
	h.settle()
	names.wait(t)
	if got := names.asked[len(names.asked)-1]; got != "d1 +494066969123" {
		t.Errorf("a call out asked %q", got)
	}
	h.a1.HangUp()
	h.advance(EmergencyCallBackWindow)
	in("d1 +494066969123")
	h.assertClean()
}
