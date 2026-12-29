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
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// slowDial is an Asterisk that takes its time to answer dials, while the rest works. With made it
// has made the channel by then, and tells what the phone does; else it makes it with the answer.
type slowDial struct {
	asterisk.Port
	made   bool
	mu     sync.Mutex
	answer chan struct{}
	asked  []string
}

func (p *slowDial) slow() (release func()) {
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

func (p *slowDial) got() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

func (p *slowDial) Originate(ctx context.Context, req asterisk.OriginateRequest) (ch asterisk.Channel, err error) {
	p.mu.Lock()
	p.asked = append(p.asked, req.Endpoint)
	wait := p.answer
	p.mu.Unlock()
	if wait == nil {
		return p.Port.Originate(ctx, req)
	}
	if p.made {
		if ch, err = p.Port.Originate(ctx, req); err != nil {
			return ch, err
		}
	}
	select {
	case <-wait:
	case <-ctx.Done():
		if p.made {
			// As the ARI client does it
			_ = p.Port.Hangup(context.Background(), req.ID, asterisk.CauseNormal)
		}
		return asterisk.Channel{}, &asterisk.Error{Op: "originate", Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
	}
	if p.made {
		return ch, nil
	}
	return p.Port.Originate(ctx, req)
}

func slowDialHarness(t *testing.T, timeout time.Duration, made bool, change ...func(*Routing)) (*routingHarness, *slowDial) {
	t.Helper()
	h := newRoutingHarness(t, change...)
	port := &slowDial{Port: h.ast, made: made}
	h.stopEngine()
	h.cfg.Asterisk, h.cfg.CommandTimeout = port, timeout
	h.startEngine()
	h.settle()
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	return h, port
}

// eachWay runs a test with an Asterisk that makes the channel before its answer, and with it.
func eachWay(t *testing.T, test func(t *testing.T, made bool)) {
	for name, made := range map[string]bool{"the channel comes first": true, "the channel comes with the answer": false} {
		t.Run(name, func(t *testing.T) { test(t, made) })
	}
}

// asks waits until Asterisk was asked for n dials.
func (p *slowDial) asks(t *testing.T, h *routingHarness, n int) {
	t.Helper()
	for began := time.Now(); len(p.got()) < n; time.Sleep(time.Millisecond) {
		if time.Since(began) > 5*time.Second {
			t.Fatalf("Asterisk was asked for %q", p.got())
		}
	}
	h.handled()
}

// Calls are dialled the same whether Asterisk answers a dial at once or late: each phone and line
// once, in the same order, and with the same record. All others wait a moment at most, and once
// for a call that rings several phones.
func TestASlowDialLeavesTheSameCall(t *testing.T) {
	for name, tc := range map[string]struct {
		dial  string
		dials int
		first fake.Behaviour // what line 1 does with the number
	}{
		"to a person with three phones": {dial: "202", dials: 3},
		"to an outside number":          {dial: "03023125099", dials: 1, first: fake.Behaviour{AnswerAfter: time.Second}},
		"outside, the next line":        {dial: "03023125099", dials: 1, first: fake.Behaviour{FailCause: asterisk.CauseCongestion, FailSIP: 503}},
		"outside, busy":                 {dial: "03023125099", dials: 1, first: fake.Behaviour{FailCause: asterisk.CauseBusy, FailSIP: 486}},
		"to an emergency service":       {dial: "112", dials: 1, first: fake.Behaviour{AnswerAfter: time.Second}},
		"112, the next line":            {dial: "112", dials: 1, first: fake.Behaviour{FailCause: asterisk.CauseCongestion, FailSIP: 503}},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(slow, made bool) (CallRecord, []string) {
				h, port := slowDialHarness(t, 5*time.Second, made)
				h.device(h.bob, "b2", fake.Behaviour{})
				h.device(h.bob, "b3", fake.Behaviour{})
				if tc.dial != "202" {
					h.carrierA.SetNumber(tc.dial, tc.first)
					h.carrierA.SetNumber("+493023125099", tc.first)
				}
				release := func() {}
				if slow {
					release = port.slow()
				}
				h.a1.Dial(tc.dial)
				if slow {
					began := time.Now()
					port.asks(t, h, tc.dials)
					if took := time.Since(began); took > 2*moment {
						t.Errorf("all others waited %s", took)
					}
					if took := loopTakes(t, h); took > moment/2 {
						t.Errorf("all others wait %s more", took)
					}
					if n := len(port.got()); n != tc.dials {
						t.Errorf("Asterisk was asked for %d dials", n)
					}
				}
				release()
				h.settle()
				h.advance(5 * time.Second)
				h.a1.HangUp()
				h.advance(time.Minute)
				h.assertClean()
				asked := port.got()
				if tc.dials > 1 {
					slices.Sort(asked) // phones that ring together
				}
				return h.call("c1"), asked
			}
			want, order := run(false, false)
			eachWay(t, func(t *testing.T, made bool) {
				got, asked := run(true, made)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("the record is\n%+v, at once\n%+v", got, want)
				}
				if !slices.Equal(asked, order) {
					t.Errorf("Asterisk was asked for %q, at once %q", asked, order)
				}
			})
		})
	}
}

// The caller hangs up while the dial is out: whatever Asterisk still makes is hung up, and no
// other phone or line is dialled.
func TestACallThatEndsWhileItsDialIsOut(t *testing.T) {
	for _, number := range []string{"202", "03023125099", "112"} {
		t.Run(number, func(t *testing.T) {
			eachWay(t, func(t *testing.T, made bool) {
				h, port := slowDialHarness(t, 5*time.Second, made)
				h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
				h.carrierA.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
				release := port.slow()
				h.a1.Dial(number)
				port.asks(t, h, 1)
				h.a1.HangUp()
				h.handled()
				if rec := h.call("c1"); rec.Outcome != OutcomeCancelled || rec.EndedBy != EndedByCaller {
					t.Errorf("the call ended %q by %q", rec.Outcome, rec.EndedBy)
				}
				release()
				h.settle()
				if n := h.b1.Calls() + h.carrierA.Calls() + h.carrierB.Calls(); n != 0 {
					t.Errorf("%d still ring: %q", n, h.ast.Leftovers())
				}
				h.advance(time.Minute)
				if n := len(port.got()); n != 1 {
					t.Errorf("Asterisk was asked for %q", port.got())
				}
				h.assertClean()
			})
		})
	}
}

// Asterisk does not answer the dial of an emergency call: the next line has its turn once the
// time of that request is over, not before and not later, and it is the only one that rings.
func TestAnEmergencyCallWhoseDialGetsNoAnswerGoesOn(t *testing.T) {
	const timeout = 900 * time.Millisecond
	eachWay(t, func(t *testing.T, made bool) {
		h, port := slowDialHarness(t, timeout, made)
		release := port.slow()
		h.a1.Dial("112")
		began := time.Now()
		port.asks(t, h, 1)
		h.b1.Dial("201") // what comes meanwhile does not move the call on
		for time.Since(began) < timeout-200*time.Millisecond {
			time.Sleep(50 * time.Millisecond)
			h.clk.Advance(100 * time.Millisecond)
			h.handled()
			if n := lines(port.got()); n != 1 {
				t.Fatalf("after %s the call has %d lines", time.Since(began), n)
			}
		}
		release2 := port.slow() // line 1 stays silent, the next dial is answered
		release2()
		for lines(port.got()) < 2 {
			if time.Since(began) > timeout+time.Second {
				t.Fatalf("after %s no other line is dialled: %q", time.Since(began), port.got())
			}
			time.Sleep(time.Millisecond)
		}
		release()
		h.settle()
		h.b1.HangUp()
		h.advance(2 * time.Second)
		if h.carrierA.Calls() != 0 || !h.a1.TalksTo(h.carrierB) {
			t.Errorf("line 1 has %d calls, and the caller talks on line 2: %v", h.carrierA.Calls(), h.a1.TalksTo(h.carrierB))
		}
		h.a1.HangUp()
		h.advance(time.Minute)
		h.assertClean()
	})
}

// lines counts the dials of lines among them.
func lines(asked []string) (n int) {
	for _, a := range asked {
		if strings.Contains(a, "trk-") {
			n++
		}
	}
	return n
}

// The server stops while the dial of an emergency call is out: the next one has the call on a
// line, and on one only.
func TestTheNextServerHasTheEmergencyCallWhoseDialWasOut(t *testing.T) {
	eachWay(t, func(t *testing.T, made bool) {
		h, port := slowDialHarness(t, 5*time.Second, made)
		release := port.slow()
		h.a1.Dial("112")
		port.asks(t, h, 1)
		h.restart(release)
		h.advance(2 * time.Minute)
		if n := h.carrierA.Calls() + h.carrierB.Calls(); n != 1 || !h.a1.TalksTo(h.carrierA) && !h.a1.TalksTo(h.carrierB) {
			t.Errorf("the call has %d lines: %+v", n, h.call("c1"))
		}
		h.a1.HangUp()
		h.advance(time.Minute)
		h.assertClean()
	})
}

// What comes to an outside call while its dial is out.
func TestWhatComesWhileADialIsOut(t *testing.T) {
	// out is a call whose dial is out, with its application in the loop
	out := func(t *testing.T, number string, made bool, do func(c *Call, o *OutboundDial), change ...func(*routingHarness)) (*routingHarness, *slowDial, func()) {
		t.Helper()
		h, port := slowDialHarness(t, 5*time.Second, made, func(r *Routing) {
			for id, line := range r.Trunks {
				line.ForeignNumbers, line.SendsLocation = true, true
				r.Trunks[id] = line
			}
		})
		if len(change) > 0 {
			h.stopEngine()
			change[0](h)
			h.startEngine()
			h.settle()
		}
		release := port.slow()
		h.a1.Dial(number)
		port.asks(t, h, 1)
		if err := h.eng.Exec(t.Context(), func() {
			c := h.eng.calls["c1"]
			o := c.app.(*OutboundDial)
			if o.dialling == nil {
				t.Fatal("no dial is out")
			}
			do(c, o)
		}); err != nil {
			t.Fatal(err)
		}
		h.handled()
		return h, port, release
	}
	over := func(t *testing.T, h *routingHarness) {
		t.Helper()
		h.a1.HangUp()
		h.advance(time.Minute)
		h.assertClean()
	}
	t.Run("the call goes elsewhere", func(t *testing.T) {
		eachWay(t, func(t *testing.T, made bool) {
			h, port, release := out(t, "03023125099", made, func(c *Call, o *OutboundDial) {
				d := o.d
				d.Trunks = d.Trunks[1:]
				c.Enter(newOutboundDial(d, false))
			})
			port.asks(t, h, 2)
			release()
			h.settle()
			h.advance(3 * time.Second)
			if h.carrierA.Calls() != 0 || !h.a1.TalksTo(h.carrierB) {
				t.Errorf("line 1 has %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
			}
			over(t, h)
		})
	})
	t.Run("the leg is hung up", func(t *testing.T) {
		eachWay(t, func(t *testing.T, made bool) {
			h, _, release := out(t, "112", made, func(c *Call, o *OutboundDial) { c.Hangup(o.dialling, asterisk.CauseNormal, LegCancelled) })
			release()
			h.settle()
			h.advance(3 * time.Second)
			if n := h.carrierA.Calls() + h.carrierB.Calls(); n != 1 {
				t.Errorf("the emergency call has %d lines", n)
			}
			over(t, h)
		})
	})
	t.Run("something has the call go on", func(t *testing.T) {
		h, port, release := out(t, "112", true, func(c *Call, o *OutboundDial) { o.tryNext(c) })
		time.Sleep(20 * time.Millisecond)
		if n := len(port.got()); n != 1 {
			t.Errorf("Asterisk was asked for %q while the first dial was out", port.got())
		}
		release()
		h.settle()
		h.advance(3 * time.Second)
		if !h.a1.TalksTo(h.carrierA) || h.carrierB.Calls() != 0 {
			t.Errorf("line 1 has %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
		}
		over(t, h)
	})
	t.Run("another line is back", func(t *testing.T) {
		// The last line is dialled: it has a ring time from then on, and does not ring for good
		h, _, release := out(t, "112", true, func(c *Call, o *OutboundDial) {
			back := o.choice
			back.TrunkID, back.last = "2", false
			o.resting = append(o.resting, back)
			o.isBack(c, back)
		}, func(h *routingHarness) {
			onlyLines(h, "1")
			h.carrierA.SetNumber("112", rings)
		})
		release()
		h.settle()
		h.advance(DefaultEmergencyRing + 3*time.Second)
		if !h.a1.TalksTo(h.carrierB) {
			t.Errorf("the call is not on the line that is back: %q", h.ast.Leftovers())
		}
		over(t, h)
	})
	t.Run("another of its lines is found", func(t *testing.T) {
		// Both ring then, and the one that answers has the call
		h, _, release := out(t, "112", true, func(c *Call, o *OutboundDial) {
			found, err := c.DialTrunk(o.d.Trunks[o.next], false)
			if err != nil {
				t.Error(err)
			}
			o.leg = found
		}, func(h *routingHarness) { h.carrierA.SetNumber("112", rings) })
		release()
		h.settle()
		h.advance(3 * time.Second)
		if !h.a1.TalksTo(h.carrierB) || h.carrierA.Calls() != 0 {
			t.Errorf("line 1 has %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
		}
		over(t, h)
	})
	t.Run("the time of the line before is over", func(t *testing.T) {
		// A silent line has its four seconds all the same
		h, port, release := out(t, "03023125099", true, func(c *Call, o *OutboundDial) { o.Timer(c, hearTimer) },
			func(h *routingHarness) { h.carrierA.SetNumber("+493023125099", saysNothing) })
		release()
		h.settle()
		h.advance(serverSilence - time.Second)
		if n := len(port.got()); n != 1 {
			t.Errorf("the line was left at once: %q", port.got())
		}
		h.advance(4 * time.Second)
		if !h.a1.TalksTo(h.carrierB) {
			t.Error("the next line does not have the call")
		}
		over(t, h)
	})
	t.Run("the next server reads where it is", func(t *testing.T) {
		h, _, release := out(t, "112", false, func(c *Call, o *OutboundDial) {
			if p := o.place(c); !p.Location {
				t.Error("it does not say that the line was dialled with the caller's location")
			}
		}, func(h *routingHarness) { h.cfg.EmergencyLocation = func(string) string { return "country=DE" } })
		release()
		h.settle()
		over(t, h)
	})
	t.Run("Asterisk has no endpoint for the caller's number", func(t *testing.T) {
		h, port, release := out(t, "03023125099", false, func(c *Call, o *OutboundDial) {
			d := o.d
			d.Trunks = slices.Clone(d.Trunks[:1])
			d.Trunks[0].ShownE164 = "+494066969123"
			c.Enter(newOutboundDial(d, false))
		})
		port.asks(t, h, 2)
		release()
		h.settle()
		h.advance(3 * time.Second)
		if want := []string{"trk-1", ForeignEndpointPrefix + "1", "trk-1"}; !h.a1.TalksTo(h.carrierA) || len(port.got()) != 3 {
			t.Errorf("Asterisk was asked for %q, want %q", port.got(), want)
		}
		over(t, h)
	})
}
