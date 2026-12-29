package engine

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// slowTone is an Asterisk that carries out the ringing tone, and who handles transfers, only once
// release is called, while the rest works. asked is what came in.
type slowTone struct {
	asterisk.Port
	mu    sync.Mutex
	hold  chan struct{}
	asked []string
}

func (p *slowTone) slow() (release func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ch := make(chan struct{})
	p.hold = ch
	return sync.OnceFunc(func() {
		p.mu.Lock()
		p.hold = nil
		p.mu.Unlock()
		close(ch)
	})
}

func (p *slowTone) wait(ctx context.Context, what string) error {
	p.mu.Lock()
	p.asked = append(p.asked, what)
	hold := p.hold
	p.mu.Unlock()
	if hold == nil {
		return nil
	}
	select {
	case <-hold:
		return nil
	case <-ctx.Done():
		return &asterisk.Error{Op: what, Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
	}
}

func (p *slowTone) got() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.asked, " ")
}

func (p *slowTone) Ring(ctx context.Context, id asterisk.ChannelID) error {
	if err := p.wait(ctx, "ring"); err != nil {
		return err
	}
	return p.Port.Ring(ctx, id)
}

func (p *slowTone) StopRing(ctx context.Context, id asterisk.ChannelID) error {
	if err := p.wait(ctx, "stop"); err != nil {
		return err
	}
	return p.Port.StopRing(ctx, id)
}

func (p *slowTone) SetVariable(ctx context.Context, id asterisk.ChannelID, name, value string) error {
	if name == asterisk.TransferHandlingVar {
		if err := p.wait(ctx, "transfers"); err != nil {
			return err
		}
	}
	return p.Port.SetVariable(ctx, id, name, value)
}

func slowToneHarness(t *testing.T) (*routingHarness, *slowTone) {
	t.Helper()
	h := newRoutingHarness(t)
	port := &slowTone{Port: h.ast}
	h.stopEngine()
	h.cfg.Asterisk = port
	h.startEngine()
	h.settle()
	return h, port
}

// Asterisk does not answer about the ringing tone, nor about who handles a phone's transfers. All
// others wait a moment once, the call rings and is connected, and a tone that comes only then does
// not go on over the talk. The phone's transfers are the server's all the same.
func TestALateRingingToneIsNotHeardInTheTalk(t *testing.T) {
	for _, number := range []string{"202", "112"} {
		t.Run(number, func(t *testing.T) {
			h, port := slowToneHarness(t)
			other := h.b1
			if number == "112" {
				other = h.carrierA
			}
			other.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
			release := port.slow()
			began := time.Now()
			h.a1.Dial(number)
			for other.Calls() == 0 {
				if time.Since(began) > 3*time.Second {
					t.Fatal("nobody is called")
				}
				time.Sleep(time.Millisecond)
			}
			if took := time.Since(began); took > 2*moment {
				t.Errorf("the call went on after %s", took)
			}
			if took := loopTakes(t, h); took > moment/2 {
				t.Errorf("all others wait %s", took)
			}
			h.handled()
			other.Answer()
			h.handled()
			if !h.a1.TalksTo(other) {
				t.Fatal("they do not talk")
			}
			release()
			h.settle()
			if got := h.a1.Hears(); got != other.Endpoint() {
				t.Errorf("the caller hears %q", got)
			}
			if !h.ast.Did("set "+string(h.a1.CallerChannel())+" "+asterisk.TransferHandlingVar) && !strings.Contains(port.got(), "transfers") {
				t.Error("nobody said who handles the transfers")
			}
			h.a1.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// While Asterisk has not answered about the tone it is asked nothing else about it, and its answer
// is followed by what holds then.
func TestTheToneIsWhatWasAskedForLast(t *testing.T) {
	for name, tc := range map[string]struct {
		last  bool
		asked string
	}{"it stops": {false, "ring stop"}, "it goes on": {true, "ring"}} {
		t.Run(name, func(t *testing.T) {
			h, port := slowToneHarness(t)
			h.a1.Dial("202")
			h.settle()
			h.b1.Answer()
			h.advance(time.Second)
			port.mu.Lock()
			port.asked = nil
			port.mu.Unlock()
			release := port.slow()
			if err := h.eng.Exec(t.Context(), func() {
				c := h.eng.calls["c1"]
				c.tone(c.caller, true)
				c.tone(c.caller, false)
				if tc.last {
					c.tone(c.caller, true)
				}
			}); err != nil {
				t.Fatal(err)
			}
			release()
			h.settle()
			if got := port.got(); got != tc.asked {
				t.Errorf("Asterisk was asked %q, want %q", got, tc.asked)
			}
			if rings := h.a1.Hears() == "ringback"; rings != tc.last {
				t.Errorf("the caller hears the tone: %v", rings)
			}
			h.a1.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}
