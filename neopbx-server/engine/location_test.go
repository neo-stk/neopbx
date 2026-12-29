package engine

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

const fifthAvenue = `country="US", A1="NY", A3="New York", RD="Fifth Avenue"`

// locationHarness is a server whose line A takes locations. The phone a1 has
// one, b1 has none.
func locationHarness(t *testing.T) (*routingHarness, *fake.Phone) {
	t.Helper()
	h := newRoutingHarnessWith(t, func(c *Config) {
		c.EmergencyLocation = func(id string) string { return map[string]string{"a1": fifthAvenue}[id] }
	})
	line := h.r.Trunks["1"]
	line.SendsLocation = true
	h.r.Trunks["1"] = line
	return h, h.ast.AddPhone("trk-1"+LocationSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
}

// A call to 112 carries the caller's location over the line's endpoint for it,
// and one from a phone without a location goes out as it always did.
func TestAnEmergencyCallCarriesTheCallersLocation(t *testing.T) {
	h, withLocation := locationHarness(t)
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(withLocation) || len(h.carrierA.Dials()) != 0 {
		t.Fatalf("with a location: %v, without: %v", withLocation.Dials(), h.carrierA.Dials())
	}
	if v := withLocation.Dials()[0].Variables; v["GEOLOC_PROFILE(location_info)"] != fifthAvenue || v["GEOLOC_PROFILE(format)"] != "civicAddress" {
		t.Errorf("the call carries %v", v)
	}
	if rec := h.call("c1"); rec.TrunkID != "1" || !rec.Emergency {
		t.Errorf("record %+v", rec)
	}
	h.a1.HangUp()
	h.settle()
	h.b1.Dial("112")
	h.advance(2 * time.Second)
	if len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != 1 {
		t.Fatalf("without a location: %v, %v", withLocation.Dials(), h.carrierA.Dials())
	}
	for k := range h.carrierA.Dials()[0].Variables {
		if strings.HasPrefix(k, "GEOLOC") {
			t.Errorf("it carries %s", k)
		}
	}
	h.b1.HangUp()
	h.settle()
	// An ordinary call never says where somebody is
	h.a1.Dial("04066969123")
	h.advance(2 * time.Second)
	if len(withLocation.Dials()) != 1 {
		t.Error("an ordinary call carries the location")
	}
	h.a1.HangUp()
	h.assertClean()
}

// A provider that does not take the call with the location gets it once more
// without, at once and before the next line, whatever it answered: a refusal of
// the whole call may mean only the location. Busy goes to the next line.
func TestALineThatRefusesTheLocationGetsTheCallWithoutIt(t *testing.T) {
	for _, c := range []struct {
		name  string
		b     fake.Behaviour
		again bool
	}{
		{"415", fake.Behaviour{FailCause: asterisk.CauseInterworking}, true},
		{"420", fake.Behaviour{FailCause: asterisk.CauseNoRoute}, true},
		{"488", fake.Behaviour{FailCause: 58}, true},
		{"503", fake.Behaviour{FailCause: asterisk.CauseCongestion}, true},
		{"501", fake.Behaviour{FailCause: 29}, true},
		{"403, 603, 401", fake.Behaviour{FailCause: asterisk.CauseRejected}, true},
		{"404, 604", fake.Behaviour{FailCause: asterisk.CauseUnallocated}, true},
		{"484", fake.Behaviour{FailCause: 28}, true},
		{"410", fake.Behaviour{FailCause: 22}, true},
		{"480 before anything rang", fake.Behaviour{FailCause: asterisk.CauseNoAnswer}, true},
		{"busy", fake.Behaviour{Busy: true}, false},
		{"486", fake.Behaviour{FailCause: asterisk.CauseBusy}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, withLocation := locationHarness(t)
			withLocation.SetNumber("112", c.b)
			h.a1.Dial("112")
			h.advance(2 * time.Second)
			want, next := h.carrierA, 0
			if !c.again {
				want, next = h.carrierB, 1
			}
			if len(withLocation.Dials()) != 1 || !h.a1.TalksTo(want) || len(h.carrierB.Dials()) != next {
				t.Fatalf("with the location %v, without %v, next line %v", withLocation.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// Asterisk without the endpoint for locations, as when its module is not
// there, costs the call nothing: it goes out over the line itself.
func TestAnEmergencyCallNeedsNoEndpointForLocations(t *testing.T) {
	h := newRoutingHarnessWith(t, func(c *Config) { c.EmergencyLocation = func(string) string { return fifthAvenue } })
	line := h.r.Trunks["1"]
	line.SendsLocation = true
	h.r.Trunks["1"] = line
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("the line %v, the next one %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// Both attempts share the line's time: a provider that fails the call with
// the location late leaves the next line no later than today.
func TestTheAttemptWithTheLocationCostsNoTimeOfItsOwn(t *testing.T) {
	h, withLocation := locationHarness(t)
	h.r.EmergencyRing = 10 * time.Second
	withLocation.SetNumber("112", fake.Behaviour{RespondAfter: 7 * time.Second, FailCause: asterisk.CauseCongestion})
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.a1.Dial("112")
	h.advance(9 * time.Second)
	if len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("after 9 s: the line %v, the next one %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.advance(2 * time.Second)
	if len(h.carrierB.Dials()) != 1 {
		t.Fatalf("after 11 s the call has not reached the next line: %v", h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// An emergency call that carries a location stays the line's over a restart of
// the engine, also without the snapshot of the engine before.
func TestAnEmergencyCallWithALocationIsTakenOver(t *testing.T) {
	for _, snapshot := range []bool{true, false} {
		h, withLocation := locationHarness(t)
		h.a1.Dial("112")
		h.advance(2 * time.Second)
		ctx := t.Context()
		h.stopEngine()
		if !snapshot {
			app, err := h.ast.Application(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range app.Channels {
				if err := h.ast.SetGlobalVariable(ctx, SnapshotVar(id), ""); err != nil {
					t.Fatal(err)
				}
			}
		}
		h.startEngine()
		h.ast.Disconnect()
		h.ast.Reconnect()
		h.settle()
		h.advance(5 * time.Second)
		if live := h.liveCalls(); !h.a1.TalksTo(withLocation) || len(live) != 1 || !live[0].Emergency {
			t.Fatalf("snapshot %v: live calls %+v, left %v", snapshot, live, h.ast.Leftovers())
		}
		if states, _ := h.eng.TrunkStates(ctx); states["1"].Calls != 1 {
			t.Errorf("snapshot %v: trunk states %+v, want the call on line 1", snapshot, states)
		}
		h.a1.HangUp()
		h.assertClean()
	}
}

// A provider that sends nothing back at all to the call with the location, not
// even that it tries, gets it without after four seconds; the call does not
// wait for the end of the line's time (#2696).
func TestASilentLineGetsTheCallWithoutTheLocation(t *testing.T) {
	h, withLocation := locationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{Unreachable: true})
	h.a1.Dial("112")
	h.advance(3 * time.Second)
	if len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != 0 {
		t.Fatalf("after 3 s: with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
	}
	h.advance(3 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("after 6 s: without the location %v, next line %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A provider that said it is working on the call keeps it for the line's whole
// time, however long it takes to ring.
func TestALineThatWorksOnTheCallIsNotCutShort(t *testing.T) {
	h, withLocation := locationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{RespondAfter: 12 * time.Second, AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(14 * time.Second)
	if !h.a1.TalksTo(withLocation) || len(h.carrierA.Dials()) != 0 {
		t.Fatalf("with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// An engine that takes the call over goes on asking.
func TestASilentLineIsLeftAfterATakeover(t *testing.T) {
	h, withLocation := locationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{Unreachable: true})
	h.a1.Dial("112")
	h.advance(time.Second)
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(7 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("with the location %v, without %v, next line %v", withLocation.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// The only line refuses the call with the location: the caller reaches the
// emergency service over it all the same, and hears no announcement (#2696).
func TestTheOnlyLineRefusesTheLocation(t *testing.T) {
	h, withLocation := locationHarness(t)
	other := h.r.Trunks["2"]
	other.Enabled = false
	h.r.Trunks["2"] = other
	withLocation.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseRejected})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if len(withLocation.Dials()) != 1 || !h.a1.TalksTo(h.carrierA) || len(h.carrierA.Dials()) != 1 {
		t.Fatalf("with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A line that rang and got no answer is no refusal: once is enough there.
func TestALineThatRangGetsNoSecondAttempt(t *testing.T) {
	h, withLocation := locationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !withLocation.Refuse(asterisk.CauseNoAnswer) {
		t.Fatal("the line has no call")
	}
	h.advance(2 * time.Second)
	if len(h.carrierA.Dials()) != 0 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("without the location %v, the next line %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// The provider says that it tries (100) and nothing more. Once the line's time
// is over the call goes to the next line, not to the same one with no time left.
// When that fails too, the call comes back to the first line without the
// location, which may be what it swallowed, also over a restart of the engine
// (#2696).
func TestALineThatOnlyTriesLeavesTheCallToTheNextLine(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprintf("restart %v", restart), func(t *testing.T) { onlyTries(t, restart) })
	}
}

func onlyTries(t *testing.T, restart bool) {
	h, withLocation := locationHarness(t)
	h.r.EmergencyRing = 15 * time.Second
	withLocation.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
	h.carrierB.SetNumber("112", fake.Behaviour{RespondAfter: 5 * time.Second, FailCause: asterisk.CauseCongestion})
	h.a1.Dial("112")
	h.advance(14 * time.Second)
	if len(withLocation.Dials()) != 1 || len(h.carrierA.Dials())+len(h.carrierB.Dials()) != 0 {
		t.Fatalf("after 14 s: with the location %v, without %v, the next line %v", withLocation.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.advance(2 * time.Second)
	if len(h.carrierB.Dials()) != 1 || len(h.carrierA.Dials()) != 0 {
		t.Fatalf("after 16 s: without the location %v, the next line %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	if restart {
		h.stopEngine()
		h.startEngine()
		h.ast.Disconnect()
		h.ast.Reconnect()
		h.settle()
	}
	h.advance(8 * time.Second)
	if len(withLocation.Dials()) != 1 || !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("back on the first line: with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// lineHooks runs a function before Asterisk's answer to a question about a
// channel or its hang-up; an error is the answer. With silent the provider said
// nothing as Asterisk was asked.
type lineHooks struct {
	asterisk.Port
	silent                   bool
	mu                       sync.Mutex
	heard, up, hangup, enter func(ctx context.Context) error
}

func (p *lineHooks) run(ctx context.Context, hook *func(context.Context) error) error {
	p.mu.Lock()
	f := *hook
	p.mu.Unlock()
	if f == nil {
		return nil
	}
	return f(ctx)
}

func (p *lineHooks) set(hook *func(context.Context) error, f func(context.Context) error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	*hook = f
}

func (p *lineHooks) Variable(ctx context.Context, id asterisk.ChannelID, name string) (string, error) {
	v, err := p.Port.Variable(ctx, id, name)
	if name == "HANGUPCAUSE_KEYS()" {
		if err := p.run(ctx, &p.heard); err != nil {
			return "", err
		}
		if p.silent {
			return "", nil
		}
	}
	return v, err
}

func (p *lineHooks) Channel(ctx context.Context, id asterisk.ChannelID) (asterisk.Channel, error) {
	if err := p.run(ctx, &p.up); err != nil {
		return asterisk.Channel{}, err
	}
	return p.Port.Channel(ctx, id)
}

func (p *lineHooks) Hangup(ctx context.Context, id asterisk.ChannelID, cause asterisk.Cause) error {
	if err := p.run(ctx, &p.hangup); err != nil {
		return err
	}
	return p.Port.Hangup(ctx, id, cause)
}

func (p *lineHooks) AddToBridge(ctx context.Context, bridge asterisk.BridgeID, id asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	if err := p.run(ctx, &p.enter); err != nil {
		return err
	}
	return p.Port.AddToBridge(ctx, bridge, id, opts)
}

var errNoAnswer = &asterisk.Error{Op: "ask", Kind: asterisk.ErrUnavailable, Err: context.DeadlineExceeded}

// holdsUntil is a hook that keeps Asterisk silent until release is closed, and
// says on out that it was asked.
func holdsUntil(out chan<- struct{}, release <-chan struct{}) func(context.Context) error {
	return func(ctx context.Context) error {
		select {
		case out <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return errNoAnswer
		}
	}
}

func hookedLocationHarness(t *testing.T) (*routingHarness, *fake.Phone, *lineHooks) {
	t.Helper()
	h, withLocation := locationHarness(t)
	port := &lineHooks{Port: h.ast}
	h.stopEngine()
	h.cfg.Asterisk = port
	h.startEngine()
	return h, withLocation, port
}

func onlyLineOne(h *routingHarness) {
	other := h.r.Trunks["2"]
	other.Enabled = false
	h.r.Trunks["2"] = other
}

// reached waits for what a hook says, in real time.
func reached(t *testing.T, what string, out <-chan struct{}) {
	t.Helper()
	select {
	case <-out:
	case <-time.After(5 * time.Second):
		t.Fatalf("Asterisk was not asked %s", what)
	}
}

// The provider answers just as the four seconds are over. Asterisk was asked
// already whether it had said anything, and does not say whether the line is up,
// or not that it hung it up, or it stood still and reads the answer only now: the
// caller talks to the provider all the same, and no second call goes out.
func TestALineThatAnswersAsItIsAskedIsNotHungUp(t *testing.T) {
	for _, c := range []string{"no answer whether it is up", "no answer to the hang-up", "it reads the answer a moment after it stood still"} {
		t.Run(c, func(t *testing.T) {
			h, withLocation, port := hookedLocationHarness(t)
			port.silent = true
			withLocation.SetNumber("112", fake.Behaviour{RespondAfter: locationSilence - 100*time.Millisecond, AnswerAfter: time.Hour})
			answers := func(context.Context) error {
				port.set(&port.up, nil)
				port.set(&port.hangup, nil)
				if !withLocation.Answer() {
					t.Error("the line has no call")
				}
				h.ast.ReleaseEvents("c1-1")
				return errNoAnswer
			}
			switch c {
			case "no answer to the hang-up":
				port.set(&port.hangup, answers)
			case "no answer whether it is up":
				port.set(&port.heard, func(context.Context) error { port.set(&port.up, answers); return nil })
			default:
				port.set(&port.heard, func(context.Context) error {
					port.set(&port.heard, func(context.Context) error {
						port.set(&port.heard, nil)
						time.AfterFunc(readsOn/3, func() { _ = answers(context.Background()) })
						return nil
					})
					return errNoAnswer
				})
			}
			h.a1.Dial("112")
			h.settle()
			h.ast.HoldEvents("c1-1")
			h.advance(8 * time.Second)
			if !h.a1.TalksTo(withLocation) || len(withLocation.Dials()) != 1 || len(h.carrierA.Dials())+len(h.carrierB.Dials()) != 0 {
				t.Fatalf("with the location %v, without %v, next line %v", withLocation.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// While Asterisk says nothing about the line, nor to its hang-up, other calls go
// on, and the call goes out without the location once it does.
func TestTheQuestionAboutALineHoldsUpNoOtherCall(t *testing.T) {
	h, withLocation, port := hookedLocationHarness(t)
	withLocation.SetNumber("112", fake.Behaviour{Unreachable: true, UnreachableAfter: time.Hour})
	asked, hangs, answer, hungUp := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
	port.set(&port.heard, func(context.Context) error { port.set(&port.up, holdsUntil(asked, answer)); return nil })
	port.set(&port.hangup, holdsUntil(hangs, hungUp))
	goesOn := func(when string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := h.eng.Stats(ctx); err != nil {
			t.Errorf("%s: every call waits: %v", when, err)
		}
	}
	h.a1.Dial("112")
	h.settle()
	h.clk.Advance(locationSilence)
	reached(t, "whether the line is up", asked)
	goesOn("the question is out")
	port.set(&port.up, nil)
	close(answer)
	reached(t, "to hang the line up", hangs)
	goesOn("the hang-up is out")
	if n := len(h.carrierA.Dials()); n != 0 {
		t.Errorf("%d calls beside the line that is not gone yet", n)
	}
	port.set(&port.hangup, nil)
	close(hungUp)
	h.settle()
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("without the location %v, next line %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// The question about one line is still out as the next one swallows the location:
// it is asked about as well, and gets the call without after four seconds.
func TestTheNextLineIsAskedAboutTheLocationToo(t *testing.T) {
	h, withLocation, port := hookedLocationHarness(t)
	line := h.r.Trunks["2"]
	line.SendsLocation = true
	h.r.Trunks["2"] = line
	second := h.ast.AddPhone("trk-2"+LocationSuffix, asterisk.Party{}, fake.Behaviour{})
	second.SetNumber("112", fake.Behaviour{Unreachable: true, UnreachableAfter: time.Hour})
	withLocation.SetNumber("112", fake.Behaviour{Unreachable: true, UnreachableAfter: time.Hour})
	h.carrierA.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseRejected})
	asked, answer := make(chan struct{}, 1), make(chan struct{})
	port.set(&port.heard, holdsUntil(asked, answer))
	h.a1.Dial("112")
	h.settle()
	h.clk.Advance(locationSilence)
	reached(t, "about the first line", asked)
	port.set(&port.heard, nil)
	withLocation.Refuse(asterisk.CauseRejected)
	for end := time.Now().Add(5 * time.Second); len(second.Dials()) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the call does not reach the next line")
		}
		h.clk.Advance(time.Millisecond)
	}
	h.clk.Advance(locationSilence)
	var more time.Duration
	for end := time.Now().Add(5 * time.Second); len(h.carrierB.Dials()) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the next line does not get the call without the location")
		}
		// The engine may have set its timer only after the four seconds went by,
		// or asks once more; the line's ring time is far from over
		if more < locationSilence+time.Second {
			more += 5 * time.Millisecond
			h.clk.Advance(5 * time.Millisecond)
		}
	}
	close(answer)
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierB) || len(second.Dials()) != 1 {
		t.Fatalf("the next line with the location %v, without %v", second.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// The line refuses the location while no engine runs, or an engine that cannot
// read the channel at its start sees the refusal: the call's place says that it
// carried the location, so the line gets the call without it, also when nobody
// knows the location any more and when the line's time is over by then.
func TestALineThatRefusesTheLocationDuringARestart(t *testing.T) {
	for _, only := range []bool{true, false} {
		for _, how := range []string{"gone at the start", "gone at the start, its time over", "not read at the start"} {
			t.Run(fmt.Sprintf("%s, the only line %v", how, only), func(t *testing.T) {
				h, withLocation := locationHarness(t)
				if only {
					onlyLineOne(h)
				}
				withLocation.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
				h.carrierB.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion, RespondAfter: time.Second})
				h.a1.Dial("112")
				h.advance(time.Second)
				app, err := h.ast.Application(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				h.restart(func() {
					h.cfg.EmergencyLocation = func(string) string { return "" }
					switch how {
					case "not read at the start":
						for _, id := range app.Channels {
							if strings.HasPrefix(string(id), "c1-") {
								h.ast.FailChannelReads(id, 3)
							}
						}
						return
					case "gone at the start, its time over":
						h.clk.Advance(h.cfg.OutboundRingTimeout + time.Minute)
					}
					withLocation.Refuse(asterisk.CauseRejected)
					for h.ast.Pending() > 0 {
						<-h.ast.Events()
					}
				})
				h.advance(4 * time.Second)
				if how == "not read at the start" && !withLocation.Refuse(asterisk.CauseRejected) {
					t.Fatal("the line has no call")
				}
				h.advance(4 * time.Second)
				if !h.a1.TalksTo(h.carrierA) || len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != 1 {
					t.Fatalf("with the location %v, without %v, next line %v", withLocation.Dials(), h.carrierA.Dials(), h.carrierB.Dials())
				}
				h.a1.HangUp()
				h.assertClean()
			})
		}
	}
}

// The only line says that it tries (100) and nothing more: once its time is over
// it gets the call without the location, once. When it says nothing to that
// either, the call ends. A line that rang keeps the end it always had.
func TestTheOnlyLineOnlyTriesTheCallWithTheLocation(t *testing.T) {
	for _, c := range []struct {
		name            string
		with, without   fake.Behaviour
		talks, bothGone bool
		dials           int
	}{
		{"then answers", fake.Behaviour{RespondAfter: time.Hour}, fake.Behaviour{AnswerAfter: time.Second}, true, false, 1},
		{"then only tries again", fake.Behaviour{RespondAfter: time.Hour}, fake.Behaviour{RespondAfter: time.Hour}, false, true, 1},
		{"rang", fake.Behaviour{AnswerAfter: time.Hour}, fake.Behaviour{AnswerAfter: time.Second}, false, true, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, withLocation := locationHarness(t)
			onlyLineOne(h)
			withLocation.SetNumber("112", c.with)
			h.carrierA.SetNumber("112", c.without)
			h.a1.Dial("112")
			h.advance(h.eng.cfg.OutboundRingTimeout + 3*time.Second)
			if h.a1.TalksTo(h.carrierA) != c.talks || len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != c.dials {
				t.Fatalf("with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
			}
			if c.bothGone {
				h.advance(h.eng.cfg.OutboundRingTimeout)
				if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer || len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != c.dials {
					t.Errorf("the call ends as %q after %v and %v", rec.Outcome, withLocation.Dials(), h.carrierA.Dials())
				}
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// A standstill of Asterisk that ends just as the question arrives, or that comes
// back at the second one: Asterisk says that nothing came, and reads the
// provider's answer a moment later. The line is not hung up for that (#2696).
func TestAnAnswerReadAMomentAfterTheQuestionConnects(t *testing.T) {
	for _, late := range []int{1, 2} {
		t.Run(fmt.Sprintf("read after question %d", late), func(t *testing.T) {
			h, withLocation, port := hookedLocationHarness(t)
			port.silent = true
			withLocation.SetNumber("112", fake.Behaviour{RespondAfter: locationSilence - 100*time.Millisecond, AnswerAfter: time.Hour})
			asked := 0
			port.set(&port.heard, func(context.Context) error {
				if asked++; asked > late {
					return nil
				}
				if asked == 2 {
					time.Sleep(readsOn + 50*time.Millisecond)
				}
				if asked == late {
					time.AfterFunc(readsOn/8, func() {
						withLocation.Answer()
						h.ast.ReleaseEvents("c1-1")
					})
				}
				return nil
			})
			// The hang-up would come after the answer
			port.set(&port.hangup, func(context.Context) error { time.Sleep(readsOn / 4); return nil })
			h.a1.Dial("112")
			h.settle()
			h.ast.HoldEvents("c1-1")
			h.advance(8 * time.Second)
			if !h.a1.TalksTo(withLocation) || len(h.carrierA.Dials())+len(h.carrierB.Dials()) != 0 {
				t.Fatalf("asked %d times; without the location %v, next line %v", asked, h.carrierA.Dials(), h.carrierB.Dials())
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// The only line refuses the location in the last second of its time: the call
// without it gets the emergency ring time, and no more than that.
func TestARefusalInTheLastSecondLeavesTheOnlyLineTime(t *testing.T) {
	for _, answers := range []bool{true, false} {
		t.Run(fmt.Sprintf("answers %v", answers), func(t *testing.T) {
			h, withLocation := locationHarness(t)
			onlyLineOne(h)
			h.r.EmergencyRing = 20 * time.Second
			withLocation.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
			if answers {
				h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 15 * time.Second})
			}
			h.a1.Dial("112")
			h.advance(h.eng.cfg.OutboundRingTimeout - time.Second)
			if !withLocation.Refuse(asterisk.CauseRejected) {
				t.Fatal("the line has no call")
			}
			h.advance(19 * time.Second)
			if h.a1.TalksTo(h.carrierA) != answers || h.a1.Calls() != 1 || len(h.carrierA.Dials()) != 1 {
				t.Fatalf("after 19 s: talks %v, dials %v", h.a1.TalksTo(h.carrierA), h.carrierA.Dials())
			}
			if !answers {
				h.advance(2 * time.Second)
				if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
					t.Errorf("after 21 s: %q", rec.Outcome)
				}
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// After a restart two lines ring. One refuses the location while the other rings
// on, and gets the call without it once the other is busy, also over one more
// restart in between.
func TestARefusalBesideAnotherLineIsNotForgotten(t *testing.T) {
	for _, again := range []bool{false, true} {
		t.Run(fmt.Sprintf("one more restart %v", again), func(t *testing.T) {
			h, withLocation := locationHarness(t)
			withLocation.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
			h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
			h.a1.Dial("112")
			h.advance(time.Second)
			h.restart(func() {
				if _, err := h.ast.Originate(t.Context(), asterisk.OriginateRequest{ID: "c1-9", Endpoint: "PJSIP/112@" + TrunkEndpointPrefix + "2",
					AppArgs: []string{"leg", "c1"}, Variables: map[string]string{EmergencyVar: "c1:callee"}}); err != nil {
					t.Fatal(err)
				}
				for h.ast.Pending() > 0 {
					<-h.ast.Events()
				}
			})
			h.advance(time.Second)
			if !withLocation.Refuse(asterisk.CauseRejected) {
				t.Fatal("the line has no call")
			}
			h.advance(time.Second)
			if n := len(h.carrierA.Dials()); n != 0 {
				t.Fatalf("%d calls beside a line that rings", n)
			}
			if again {
				h.restart(nil)
			}
			h.advance(time.Second)
			h.carrierB.Refuse(asterisk.CauseBusy)
			h.advance(3 * time.Second)
			if !h.a1.TalksTo(h.carrierA) || len(withLocation.Dials()) != 1 {
				t.Fatalf("with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// A line rang with the location and failed while no engine ran. Nobody saw why, so
// the call comes back to it without the location, after the lines nobody tried.
func TestALineThatRangAndFailedDuringARestartGetsTheCallAgain(t *testing.T) {
	for _, only := range []bool{true, false} {
		t.Run(fmt.Sprintf("the only line %v", only), func(t *testing.T) {
			h, withLocation := locationHarness(t)
			if only {
				onlyLineOne(h)
			}
			withLocation.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
			h.carrierB.SetNumber("112", fake.Behaviour{RespondAfter: 2 * time.Second, FailCause: asterisk.CauseCongestion})
			h.a1.Dial("112")
			h.advance(3 * time.Second)
			h.restart(func() {
				withLocation.Refuse(asterisk.CauseCongestion)
				for h.ast.Pending() > 0 {
					<-h.ast.Events()
				}
			})
			h.advance(time.Second)
			if n := len(h.carrierA.Dials()); !only && (n != 0 || len(h.carrierB.Dials()) != 1) {
				t.Fatalf("the first line %d, the next one %v", n, h.carrierB.Dials())
			}
			h.advance(4 * time.Second)
			if !h.a1.TalksTo(h.carrierA) || len(withLocation.Dials()) != 1 || len(h.carrierA.Dials()) != 1 {
				t.Fatalf("with the location %v, without %v", withLocation.Dials(), h.carrierA.Dials())
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
}

// Asterisk refuses the only line with the location and without it, as it does while
// the line's check gets no answer. Once the provider answers the check the call goes
// out with the location (#3224): it was not what Asterisk refused.
func TestTheLastLinesCheckKeepsTheLocation(t *testing.T) {
	var checked []string
	h, withLocation := locationHarness(t)
	h.cfg.LineAnswers = func(_ context.Context, endpoint string, _ bool) (bool, error) {
		checked = append(checked, endpoint)
		h.carrierA.SetOnline(true)
		withLocation.SetOnline(true)
		return true, nil
	}
	h.restart(func() {})
	onlyLineOne(h)
	h.carrierA.SetOnline(false)
	withLocation.SetOnline(false)
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(withLocation) || len(h.carrierA.Dials()) != 0 || len(checked) != 1 || checked[0] != "trk-1" {
		t.Errorf("with the location %v, without %v, checked %q", withLocation.Dials(), h.carrierA.Dials(), checked)
	}
	h.a1.HangUp()
	h.assertClean()
}
