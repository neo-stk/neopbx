package engine

import (
	"context"
	"fmt"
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
	only   string        // slow is only what has this in its name
	free   string        // what has this in its name is answered all the same
	each   time.Duration // each answer takes this long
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
	time.Sleep(p.each)
	if ch == nil || !strings.Contains(what, p.only) {
		return nil
	}
	for {
		select {
		case <-ch:
			return nil
		case <-ctx.Done():
			return &asterisk.Error{Op: what, Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
		case <-time.After(time.Millisecond):
			p.mu.Lock()
			free := p.free != "" && strings.Contains(what, p.free)
			p.mu.Unlock()
			if free {
				return nil
			}
		}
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

// Twelve callers hang up one after the other while Asterisk stands still: all others wait a
// moment once, not a moment for each of them, and not for each phone that rings either.
func TestManyCallsThatEndHoldNobodyUpForLong(t *testing.T) {
	h, port := slowEndHarness(t, 4*time.Second)
	var callers []*fake.Phone
	for i := range 12 {
		phone := h.device(h.bob, fmt.Sprintf("c%d", i), fake.Behaviour{})
		phone.Dial("201") // rings a1 and a2
		callers = append(callers, phone)
	}
	h.settle()
	release := port.slow()
	began := time.Now()
	for _, phone := range callers {
		phone.HangUp()
		h.handled()
	}
	if took := time.Since(began); took > 2*moment {
		t.Errorf("the loop waited %s in all", took)
	}
	release()
	h.settle()
	h.advance(time.Minute)
	h.assertClean()
}

// Asterisk is slow and answers each hang-up after 100 ms: a call that ends while six phones ring
// does not have all others wait for each of them.
func TestManyHangupsOfOneCallShareTheTime(t *testing.T) {
	h, port := slowEndHarness(t, 4*time.Second)
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
	for i := range 5 {
		h.device(h.bob, fmt.Sprintf("c%d", i), fake.Behaviour{})
	}
	h.a1.Dial("202")
	h.settle()
	port.each = 100 * time.Millisecond
	began := time.Now()
	h.a1.HangUp()
	h.handled()
	if took := time.Since(began); took > moment+150*time.Millisecond {
		t.Errorf("all others waited %s", took)
	}
	h.settle()
	port.each = 0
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
	dials := func() int { return phoneDials(h, h.b1) }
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

// oneCallOnLine1 has line 1 take one call at a time, and be the only one for calls outside.
func oneCallOnLine1(r *Routing) {
	line := r.Trunks["1"]
	line.CallLimit = 1
	r.Trunks["1"] = line
	r.Outbound[0].TrunkIDs = []string{"1"}
}

// A line takes one call, and the hang-up of its last one is out: the next outside call waits
// for it by itself, and is neither refused nor beside it at the provider. All others go on
// meanwhile, also a 112 call, one more for the line is refused as ever, and the ring time
// begins with the dial.
func TestALineWhoseHangupIsOutTakesItsNextCallAfterIt(t *testing.T) {
	h, port := slowEndHarness(t, 5*time.Second, oneCallOnLine1)
	h.cfg.OutboundRingTimeout = 30 * time.Second
	h.stopEngine()
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("+493023125098", fake.Behaviour{AnswerAfter: 25 * time.Second})
	h.a1.Dial("03023125099")
	h.advance(3 * time.Second)
	release := port.slow()
	h.a1.HangUp()
	h.handled()
	h.a2.Dial("03023125098")
	h.handled()
	if took := loopTakes(t, h); took > moment/2 {
		t.Errorf("all others wait %s for the line", took)
	}
	h.clk.Advance(10 * time.Second)
	h.b1.Dial("03023125097")
	h.handled()
	if n := len(h.carrierA.Dials()); n != 1 {
		t.Fatalf("the line was dialled %d times beside its last call", n)
	}
	h.a1.Dial("112")
	for began := time.Now(); len(h.carrierA.Dials()) != 2; time.Sleep(time.Millisecond) {
		if time.Since(began) > time.Second {
			t.Fatalf("112 is not dialled: %d dials", len(h.carrierA.Dials()))
		}
	}
	h.handled()
	h.a1.HangUp()
	h.handled()
	release()
	h.settle()
	if n := h.carrierA.Calls(); n != 1 || len(h.carrierA.Dials()) != 3 {
		t.Fatalf("the line has %d calls and was dialled %d times", n, len(h.carrierA.Dials()))
	}
	h.advance(27 * time.Second)
	if !h.a2.TalksTo(h.carrierA) {
		t.Error("the next call has no line")
	}
	h.a2.HangUp()
	h.advance(time.Minute)
	if rec := h.call("c3"); rec.Outcome != OutcomeTrunksFailed {
		t.Errorf("a second call for the one place ended %q", rec.Outcome)
	}
	h.assertClean()
}

// What becomes of a call that waits for its line: two wait for two places and get them, a
// caller who hangs up is not dialled for, a hang-up Asterisk never answers holds the place no
// longer than its request, and a call with its caller's number still goes out with the line's
// own when Asterisk has no endpoint for others.
func TestACallThatWaitsForItsLine(t *testing.T) {
	waits := func(t *testing.T, calls int, timeout time.Duration) (*routingHarness, *slowEnd, func()) {
		h, port := slowEndHarness(t, timeout, oneCallOnLine1, func(r *Routing) {
			line := r.Trunks["1"]
			line.CallLimit = calls
			r.Trunks["1"] = line
		})
		first := []*fake.Phone{h.a1, h.b1}[:calls]
		for _, phone := range first {
			phone.Dial("03023125099")
		}
		h.advance(3 * time.Second)
		if h.carrierA.Calls() != calls {
			t.Fatalf("the line has %d calls", h.carrierA.Calls())
		}
		release := port.slow()
		for _, phone := range first {
			phone.HangUp()
			h.handled()
		}
		h.a2.Dial("03023125098")
		h.handled()
		return h, port, release
	}
	t.Run("two of them", func(t *testing.T) {
		h, port, release := waits(t, 2, 5*time.Second)
		h.a1.Dial("03023125097")
		h.handled()
		if n := len(h.carrierA.Dials()); n != 2 {
			t.Fatalf("the line was dialled %d times", n)
		}
		port.mu.Lock()
		port.free = "c1-1" // the first of them has its place
		port.mu.Unlock()
		for began := time.Now(); len(h.carrierA.Dials()) != 3; time.Sleep(time.Millisecond) {
			if time.Since(began) > 3*time.Second {
				t.Fatalf("one place is free and the line was dialled %d times", len(h.carrierA.Dials()))
			}
		}
		h.handled()
		if n := len(h.carrierA.Dials()); n != 3 {
			t.Fatalf("the line was dialled %d times", n)
		}
		release()
		h.settle()
		h.advance(3 * time.Second)
		if h.a1.Calls() != 1 || h.a2.Calls() != 1 || h.carrierA.Calls() != 2 {
			t.Errorf("the line has %d calls", h.carrierA.Calls())
		}
		h.a1.HangUp()
		h.a2.HangUp()
		h.advance(time.Minute)
		h.assertClean()
	})
	t.Run("the caller hangs up", func(t *testing.T) {
		h, _, release := waits(t, 1, 5*time.Second)
		h.a2.HangUp()
		h.handled()
		release()
		h.settle()
		h.advance(time.Minute)
		if n := len(h.carrierA.Dials()); n != 1 {
			t.Errorf("the line was dialled %d times", n)
		}
		h.assertClean()
	})
	t.Run("no answer to the hang-up", func(t *testing.T) {
		h, _, release := waits(t, 1, 900*time.Millisecond)
		for began := time.Now(); len(h.carrierA.Dials()) != 2; time.Sleep(time.Millisecond) {
			if time.Since(began) > 5*time.Second {
				t.Fatal("the call waits for good")
			}
		}
		release()
		h.a2.HangUp()
		h.advance(time.Minute)
		h.assertClean()
	})
	t.Run("the server restarts", func(t *testing.T) {
		// As any outside call nobody answered yet: it ends, and leaves nothing
		h, _, release := waits(t, 1, 5*time.Second)
		h.restart(release)
		h.advance(5 * time.Minute)
		if n := len(h.carrierA.Dials()); n != 1 {
			t.Errorf("the line was dialled %d times", n)
		}
		h.assertClean()
	})
	t.Run("with its caller's number", func(t *testing.T) {
		h, port := slowEndHarness(t, 5*time.Second, oneCallOnLine1, func(r *Routing) {
			line := r.Trunks["1"]
			line.ForeignNumbers = true
			r.Trunks["1"] = line
		})
		h.a1.Dial("03023125099")
		h.advance(3 * time.Second)
		h.a2.Dial("202") // the call that is forwarded
		h.advance(2 * time.Second)
		release := port.slow()
		h.a1.HangUp()
		h.handled()
		if err := h.eng.Exec(t.Context(), func() {
			c := h.eng.calls["c2"]
			choice := TrunkChoice{TrunkID: "1", Number: "+493023125098", E164: "+493023125098", CallerID: "+493023125000", CallerIDE164: "+493023125000", ShownE164: "+494066969123"}
			leg, err := c.DialTrunk(choice, false)
			if err != nil || !leg.awaitsPlace || leg.presentedOn() != "+494066969123" {
				t.Errorf("the leg does not wait with the caller's number: %v, shows %q", err, leg.presentedOn())
			}
		}); err != nil {
			t.Fatal(err)
		}
		release()
		h.settle()
		if n := len(h.carrierA.Dials()); n != 2 {
			t.Errorf("the line was dialled %d times", n)
		}
		h.a2.HangUp()
		h.advance(time.Minute)
		h.assertClean()
	})
}

// A line that says nothing has its four seconds from the dial on, also when the call waited for
// its place there first: not less, and the next line gets the call then.
func TestASilentLineAfterTheWaitForItsPlace(t *testing.T) {
	for name, dial := range map[string]func(t *testing.T, h *routingHarness){
		"a call": func(t *testing.T, h *routingHarness) { h.a2.Dial(silentCallTo) },
		"somebody is added": func(t *testing.T, h *routingHarness) {
			if err := h.eng.AddParty(t.Context(), "c1", "alice", silentCallTo); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, port := slowEndHarness(t, 5*time.Second, func(r *Routing) {
				line := r.Trunks["1"]
				line.CallLimit = 1
				r.Trunks["1"] = line
			})
			h.carrierA.SetNumber(silentCallE164, saysNothing)
			h.carrierB.SetNumber(silentCallTo, fake.Behaviour{AnswerAfter: time.Second})
			phone := h.device(h.alice, "a3", fake.Behaviour{})
			phone.Dial("202")
			h.advance(3 * time.Second)
			h.a1.Dial("03023125099")
			h.advance(3 * time.Second)
			release := port.slow()
			h.a1.HangUp()
			h.handled()
			dial(t, h)
			h.handled()
			for range 6 {
				h.clk.Advance(time.Second)
				h.handled()
			}
			wantDials(t, h, "1")
			release()
			h.settle()
			wantDials(t, h, "1 1")
			h.advance(serverSilence - time.Second)
			wantDials(t, h, "1 1")
			h.advance(3 * time.Second)
			wantDials(t, h, "1 1 2")
			h.a2.HangUp()
			phone.HangUp()
			h.carrierB.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// A listener on a call that ends is hung up before the bridge goes, however late Asterisk
// answers.
func TestTheBridgeGoesAfterTheListener(t *testing.T) {
	h, port := slowEndHarness(t, 5*time.Second)
	h.stopEngine()
	h.cfg.Companions = func(*Call) []Companion { return []Companion{&probe{snoop: true}} }
	h.startEngine()
	h.settle()
	h.a1.Dial("202")
	h.advance(3 * time.Second)
	port.only = "snoop"
	release := port.slow()
	h.a1.HangUp()
	h.handled()
	time.Sleep(20 * time.Millisecond)
	h.handled()
	asked := port.got()
	if n := strings.Count(strings.Join(asked, "\n"), "snoop"); n != 2 || strings.Contains(strings.Join(asked, "\n"), "destroy") {
		t.Errorf("before the listeners are gone Asterisk was asked %q", asked)
	}
	release()
	h.settle()
	if asked := port.got(); !strings.HasPrefix(asked[len(asked)-1], "destroy") {
		t.Errorf("the bridge is left: %q", asked)
	}
	h.advance(time.Minute)
	h.assertClean()
}

// Asterisk never answers the hang-up of bob's phone. He is on the phone only while the first
// request is out: then the call that waited for his phone goes there, and he is free also while
// the hang-up is tried again.
func TestAHangupWithoutAnAnswerHoldsThePhoneOnlyOnce(t *testing.T) {
	const timeout = 900 * time.Millisecond
	h, port := slowEndHarness(t, timeout)
	h.a1.Dial("202")
	h.advance(3 * time.Second)
	release := port.slow()
	h.a1.HangUp()
	h.handled()
	h.a2.Dial("202")
	h.handled()
	dials := func() int { return phoneDials(h, h.b1) }
	if dials() != 1 {
		t.Fatal("bob's phone was dialled beside its old call")
	}
	began := time.Now()
	until := func(what string, is func() bool) {
		t.Helper()
		for !is() {
			if time.Since(began) > 10*time.Second {
				t.Fatal(what)
			}
			time.Sleep(time.Millisecond)
		}
	}
	until("the call waits for good", func() bool { return dials() == 2 })
	h.a2.HangUp()
	until("the hang-up is not tried again", func() (again bool) {
		h.clk.Advance(100 * time.Millisecond)
		if err := h.eng.Exec(t.Context(), func() {
			c := h.eng.calls["c1"]
			if again = c != nil && c.retries > 0 && c.hangups > 0; !again {
				return
			}
			for _, l := range c.legs {
				if l.holds() {
					t.Errorf("%s counts while its hang-up is tried again", l.Channel)
				}
			}
		}); err != nil {
			t.Fatal(err)
		}
		return again
	})
	release()
	h.advance(time.Minute)
	h.assertClean()
}

// The hang-up of the last call of bob's phone is out, and an emergency call needs the phone: it
// rings at once, for one placed by a click and for the service that calls back.
func TestAnEmergencyCallDoesNotWaitForAHangup(t *testing.T) {
	for name, call := range map[string]func(t *testing.T, h *routingHarness){
		"by a click": func(t *testing.T, h *routingHarness) {
			if _, err := h.eng.MakeCall(t.Context(), CallRequest{ExtensionID: "bob", Number: "112"}); err != nil {
				t.Fatal(err)
			}
		},
		"back from the service": func(t *testing.T, h *routingHarness) {
			h.carrierA.CallIn("03023125002", asterisk.Party{Number: "03023125999"}, nil)
			h.handled()
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, port := slowEndHarness(t, 5*time.Second)
			h.a2.Dial("112")
			h.advance(3 * time.Second)
			h.a2.HangUp()
			h.advance(time.Second)
			h.a1.Dial("202")
			h.advance(3 * time.Second)
			release := port.slow()
			h.a1.HangUp()
			h.handled()
			call(t, h)
			for began := time.Now(); phoneDials(h, h.b1) != 2; time.Sleep(time.Millisecond) {
				if time.Since(began) > time.Second {
					t.Fatalf("bob's phone was dialled %d times", phoneDials(h, h.b1))
				}
			}
			release()
			h.settle()
			h.b1.HangUp()
			h.carrierA.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// phoneDials is how often a phone was dialled.
func phoneDials(h *routingHarness, phone *fake.Phone) (n int) {
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "originate ") && strings.HasSuffix(a, phone.Endpoint()) {
			n++
		}
	}
	return n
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
