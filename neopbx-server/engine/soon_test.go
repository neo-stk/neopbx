package engine

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// slowEnd is an Asterisk that takes its time with what ends a call, while the rest works:
// hang-ups and bridges wait until answer is closed, or for good. asked is what came in.
type slowEnd struct {
	asterisk.Port
	mu     sync.Mutex
	answer chan struct{}
	asked  []string
}

func (p *slowEnd) slow() (release func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ch := make(chan struct{})
	p.answer = ch
	return sync.OnceFunc(func() {
		p.mu.Lock()
		p.answer = nil
		p.mu.Unlock()
		close(ch)
	})
}

func (p *slowEnd) wait(ctx context.Context, what string) error {
	p.mu.Lock()
	p.asked = append(p.asked, what)
	ch := p.answer
	p.mu.Unlock()
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return &asterisk.Error{Op: what, Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
	}
}

func (p *slowEnd) got() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

func (p *slowEnd) Hangup(ctx context.Context, id asterisk.ChannelID, cause asterisk.Cause) error {
	if err := p.wait(ctx, "hang up "+string(id)); err != nil {
		return err
	}
	return p.Port.Hangup(ctx, id, cause)
}

func (p *slowEnd) DestroyBridge(ctx context.Context, id asterisk.BridgeID) error {
	if err := p.wait(ctx, "destroy "+string(id)); err != nil {
		return err
	}
	return p.Port.DestroyBridge(ctx, id)
}

func slowEndHarness(t *testing.T, timeout time.Duration, change ...func(*Routing)) (*routingHarness, *slowEnd) {
	t.Helper()
	h := newRoutingHarness(t, change...)
	port := &slowEnd{Port: h.ast}
	h.stopEngine()
	h.cfg.Asterisk, h.cfg.CommandTimeout = port, timeout
	h.startEngine()
	h.settle()
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	return h, port
}

// loopTakes is how long anybody else waits for the engine's loop now.
func loopTakes(t *testing.T, h *routingHarness) time.Duration {
	t.Helper()
	began := time.Now()
	if err := h.eng.Exec(t.Context(), func() {}); err != nil {
		t.Fatal(err)
	}
	return time.Since(began)
}

// A call ends, and Asterisk answers about neither its channels nor its bridge, for good. All
// others wait a moment once, at the end, and not at the retries; a 112 call placed right then
// is dialled at once. On main it was the command timeout for each request, every time.
func TestACallThatCannotBeHungUpHoldsNobodyUp(t *testing.T) {
	const timeout = 900 * time.Millisecond
	h, port := slowEndHarness(t, timeout)
	h.a1.Dial("202")
	h.advance(3 * time.Second)
	release := port.slow()
	h.a1.HangUp()
	began := time.Now()
	h.a2.Dial("112")
	for lineDials(h) == "" {
		if time.Since(began) > 5*time.Second {
			t.Fatal("112 is not dialled")
		}
		time.Sleep(time.Millisecond)
	}
	if took := time.Since(began); took > 2*moment {
		t.Errorf("112 was dialled after %s", took)
	}
	for try := range 2 {
		for tries := 2 * (try + 1); len(port.got()) < tries; time.Sleep(time.Millisecond) {
			if time.Since(began) > 20*time.Second {
				t.Fatalf("try %d did not come: %q", try+1, port.got())
			}
			h.clk.Advance(100 * time.Millisecond)
			if took := loopTakes(t, h); took > moment/2 {
				t.Errorf("at retry %d all others wait %s", try, took)
			}
		}
	}
	release()
	h.a2.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// The same calls end with an Asterisk that answers at once and with one that is slow: the
// record is the same, and so is the order in which Asterisk was asked.
func TestASlowEndLeavesTheSameRecord(t *testing.T) {
	for name, tc := range map[string]struct{ start, end func(h *routingHarness) }{
		"between two people, the caller hangs up": {func(h *routingHarness) { h.a1.Dial("202") }, func(h *routingHarness) { h.a1.HangUp() }},
		"between two people, the other hangs up":  {func(h *routingHarness) { h.a1.Dial("202") }, func(h *routingHarness) { h.b1.HangUp() }},
		"to an outside number":                    {func(h *routingHarness) { h.a1.Dial("03023125099") }, func(h *routingHarness) { h.a1.HangUp() }},
		"to an emergency service":                 {func(h *routingHarness) { h.a1.Dial("112") }, func(h *routingHarness) { h.a1.HangUp() }},
		"which the emergency service ends":        {func(h *routingHarness) { h.a1.Dial("112") }, func(h *routingHarness) { h.carrierA.HangUp() }},
		"before anybody answered": {func(h *routingHarness) {
			h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
			h.a1.Dial("202")
		}, func(h *routingHarness) { h.a1.HangUp() }},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(slow bool) (CallRecord, []string) {
				h, port := slowEndHarness(t, 5*time.Second)
				ends := 0
				if err := h.eng.Exec(t.Context(), func() { h.eng.OnCallEnd(func(*Call) { ends++ }) }); err != nil {
					t.Fatal(err)
				}
				tc.start(h)
				h.advance(3 * time.Second)
				release := func() {}
				if slow {
					release = port.slow()
				}
				tc.end(h)
				if slow {
					h.handled()
					if h.eng.stopsOut.Load() == 0 {
						t.Fatal("no answer is out")
					}
					if asked := port.got(); len(asked) != 1 || !strings.HasPrefix(asked[0], "hang up ") {
						t.Errorf("before the hang-up is answered Asterisk was asked %q", asked)
					}
				}
				release()
				h.settle()
				rec := h.call("c1")
				asked := port.got()
				h.advance(time.Minute)
				h.assertClean()
				if again := h.call("c1"); !reflect.DeepEqual(again, rec) {
					t.Errorf("the record changed later:\n%+v\n%+v", rec, again)
				}
				if ends != 1 {
					t.Errorf("the call ended %d times", ends)
				}
				return rec, asked
			}
			want, order := run(false)
			got, asked := run(true)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("the record is\n%+v, at once\n%+v", got, want)
			}
			if !slices.Equal(asked, order) {
				t.Errorf("Asterisk was asked %q, at once %q", asked, order)
			}
		})
	}
}

// Bob's call is over and his phone is not hung up yet: he counts as on the phone, and somebody
// who calls him reaches the phone once it is hung up, not beside the old call and not as if he
// were out of reach.
func TestAPhoneWhoseHangupIsOutGetsItsNextCallAfterIt(t *testing.T) {
	h, port := slowEndHarness(t, 5*time.Second)
	h.a1.Dial("202")
	h.advance(3 * time.Second)
	release := port.slow()
	h.a1.HangUp()
	h.handled()
	busy := func() (is bool) {
		if err := h.eng.Exec(t.Context(), func() { is = h.eng.BusyExtensions()["bob"] }); err != nil {
			t.Fatal(err)
		}
		return is
	}
	if !busy() {
		t.Error("bob is free before his phone is hung up")
	}
	dials := func() (n int) {
		for _, a := range h.ast.Actions() {
			if strings.HasPrefix(a, "originate ") && strings.HasSuffix(a, h.b1.Endpoint()) {
				n++
			}
		}
		return n
	}
	h.a2.Dial("202")
	h.handled()
	time.Sleep(20 * time.Millisecond)
	if h.b1.Calls() != 1 || dials() != 1 {
		t.Fatalf("the phone has %d calls and was dialled %d times", h.b1.Calls(), dials())
	}
	release()
	h.settle()
	h.advance(2 * time.Second)
	if !h.a2.TalksTo(h.b1) || h.b1.Calls() != 1 || dials() != 2 {
		t.Errorf("a2 talks to bob: %v, the phone has %d calls", h.a2.TalksTo(h.b1), h.b1.Calls())
	}
	h.a2.HangUp()
	h.advance(time.Minute)
	if busy() {
		t.Error("bob is on the phone for good")
	}
	h.assertClean()
}

// A line takes one call, and the hang-up of its last one is out: the next outside call waits
// for it, and is neither refused nor beside it at the provider.
func TestALineWhoseHangupIsOutTakesItsNextCallAfterIt(t *testing.T) {
	h, port := slowEndHarness(t, 5*time.Second, func(r *Routing) {
		line := r.Trunks["1"]
		line.CallLimit = 1
		r.Trunks["1"] = line
		r.Outbound[0].TrunkIDs = []string{"1"}
	})
	h.a1.Dial("03023125099")
	h.advance(3 * time.Second)
	release := port.slow()
	h.a1.HangUp()
	h.handled()
	h.a2.Dial("03023125099")
	time.Sleep(100 * time.Millisecond)
	if n := len(h.carrierA.Dials()); n != 1 {
		t.Fatalf("the line was dialled %d times beside its last call", n)
	}
	release()
	h.settle()
	if n := h.carrierA.Calls(); n != 1 || len(h.carrierA.Dials()) != 2 {
		t.Fatalf("the line has %d calls and was dialled %d times", n, len(h.carrierA.Dials()))
	}
	h.advance(2 * time.Second)
	if !h.a2.TalksTo(h.carrierA) {
		t.Error("the next call has no line")
	}
	h.a2.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// The server stops while the end of a call is out: the next one leaves nothing of it in
// Asterisk, and the record stays as it was.
func TestTheNextServerFinishesTheEndOfACall(t *testing.T) {
	for _, number := range []string{"202", "03023125099"} {
		t.Run(number, func(t *testing.T) {
			h, port := slowEndHarness(t, 5*time.Second)
			h.a1.Dial(number)
			h.advance(3 * time.Second)
			release := port.slow()
			h.a1.HangUp()
			h.handled()
			rec := h.call("c1")
			if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCaller || rec.EndedAt.IsZero() {
				t.Fatalf("the record does not have the end: %+v", rec)
			}
			h.restart(release)
			h.advance(5 * time.Minute)
			if again := h.call("c1"); again.Outcome != rec.Outcome || again.EndedBy != rec.EndedBy || !again.EndedAt.Equal(rec.EndedAt) {
				t.Errorf("the record is\n%+v, before the restart\n%+v", again, rec)
			}
			h.assertClean()
		})
	}
}

// The time of an emergency call that Asterisk takes late never comes after a newer one: the
// failsafe has to know the last one.
func TestTheLastEmergencyCallIsToldLast(t *testing.T) {
	h, _, _ := checkedHarness(t)
	port := &slowGlobals{Port: h.ast, hold: make(chan struct{})}
	h.stopEngine()
	h.cfg.Asterisk = port
	h.startEngine()
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		h.eng.connected = true
		for _, at := range []string{"100", "200", "300"} {
			h.eng.tellEmergencyAt(at)
		}
	}); err != nil {
		t.Fatal(err)
	}
	close(port.hold)
	h.settle()
	if got := port.got(); !slices.Equal(got, []string{"100", "300"}) {
		t.Errorf("Asterisk was told %q", got)
	}
}

type slowGlobals struct {
	asterisk.Port
	hold chan struct{}
	mu   sync.Mutex
	told []string
}

func (p *slowGlobals) SetGlobalVariable(ctx context.Context, name, value string) error {
	if strings.Contains(name, astconf.EmergencyAtVar) {
		<-p.hold
		p.mu.Lock()
		p.told = append(p.told, value)
		p.mu.Unlock()
	}
	return p.Port.SetGlobalVariable(ctx, name, value)
}

func (p *slowGlobals) got() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.told)
}
