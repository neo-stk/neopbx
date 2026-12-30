//go:build calls

package sites

import (
	"context"
	"crypto/tls"
	"fmt"
	"math"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// ear listens to what a phone hears and keeps the longest time without sound.
type ear struct {
	stop func() (longest time.Duration, at time.Time)
}

func listen(c *phonefarm.Call) ear {
	quit, done := make(chan struct{}), make(chan struct{})
	var longest time.Duration
	var when, last time.Time
	look := func() {
		blocks, _ := c.Received()
		for _, b := range blocks {
			var sum float64
			for _, x := range b.Samples {
				sum += float64(x) * float64(x)
			}
			if !b.At.After(last) || math.Sqrt(sum/float64(max(len(b.Samples), 1))) < 150 {
				continue
			}
			if d := b.At.Sub(last); !last.IsZero() && d > longest {
				longest, when = d, last
			}
			last = b.At
		}
	}
	go func() {
		defer close(done)
		for {
			select {
			case <-quit:
				look()
				if d := time.Since(last); d > longest {
					longest, when = d, last
				}
				return
			case <-time.After(time.Second):
				look()
			}
		}
	}()
	return ear{stop: sync.OnceValues(func() (time.Duration, time.Time) { close(quit); <-done; return longest, when })}
}

// Calls and emergency calls of an office go on, without a gap in the sound, while the
// server gets the tunnel's UDP port that another program had, and its gateway moves there
// from the WebSocket (#3587).
func TestCallsGoOnWhileTheGatewayMovesToTheTunnelsPort(t *testing.T) {
	t.Parallel()
	port := freePort(t, "127.0.0.1")
	// Another program, such as a reverse proxy with HTTP/3, has the port
	other, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	o := newFarmOffice(t, phonefarm.UDP, "websocket", "42400-42599",
		func(svc *Service, ctx context.Context, conf *tls.Config) {
			svc.KeepQUIC(ctx, fmt.Sprintf("127.0.0.1:%d", port), port, conf)
		},
		func(s *calls.Setup) {
			s.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "operator", Number: "112"}}, EmergencyNumbers: []string{"110"}}
			s.Routing = func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) }
		})
	o.pbx.WaitRegistered()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	operator, err := o.pbx.Carrier.RegisterPhone(ctx, o.pbx.Farm, "operator")
	must(t, err)
	over := func() string { return o.svc.State(o.office.ID).Transport }

	type talk struct {
		name       string
		out, in    *phonefarm.Call
		outE, inE  ear
		from, to   *phonefarm.Phone
		began      time.Time
		answeredIn time.Duration
	}
	call := func(name string, from *phonefarm.Phone, number string, to *phonefarm.Phone) *talk {
		t.Helper()
		began := time.Now()
		out, err := from.Dial(ctx, number)
		if err != nil {
			t.Fatalf("%s: dial: %v", name, err)
		}
		in, err := to.WaitCall(ctx)
		if err != nil {
			t.Fatalf("%s: it does not ring: %v", name, err)
		}
		must(t, in.Answer(ctx))
		must(t, out.WaitAnswered(ctx))
		up := time.Since(began)
		must(t, out.HearsOnly(ctx, to.Tone()))
		must(t, in.HearsOnly(ctx, from.Tone()))
		return &talk{name: name, out: out, in: in, outE: listen(out), inE: listen(in), from: from, to: to, began: began, answeredIn: up}
	}
	// end hangs up and answers the longest time either side heard nothing.
	end := func(c *talk) time.Duration {
		t.Helper()
		if c.out.State() != phonefarm.Established || c.in.State() != phonefarm.Established {
			t.Fatalf("%s: the call ended by itself", c.name)
		}
		a, _ := c.outE.stop()
		b, _ := c.inE.stop()
		t.Logf("%s: %v long over %s, answered after %v; the longest silence for the caller %v, for the other side %v", c.name,
			time.Since(c.began).Round(time.Second), over(), c.answeredIn.Round(time.Millisecond), a.Round(time.Millisecond), b.Round(time.Millisecond))
		must(t, c.out.HearsOnly(ctx, c.to.Tone()))
		must(t, c.in.HearsOnly(ctx, c.from.Tone()))
		must(t, c.out.Hangup(ctx))
		must(t, c.in.WaitEnded(ctx))
		return max(a, b)
	}

	// Both calls are up while the port becomes the server's: they stay where they are
	ordinary := call("an ordinary call while the port becomes free", o.annaPhone, "203", o.claraPhone)
	urgent := call("a 112 call while the port becomes free", o.benPhone, "112", operator)
	other.Close()
	if o.svc.port.look(ctx, true); o.svc.PortProblem() != nil {
		t.Fatalf("the port is free: %+v", o.svc.PortProblem())
	}
	time.Sleep(20 * time.Second) // it finds the port and waits
	if over() != "websocket" {
		t.Error("the gateway moved under a call")
	}
	for _, c := range []*talk{ordinary, urgent} {
		if d := end(c); d > 500*time.Millisecond {
			t.Errorf("%s: %v without sound", c.name, d)
		}
	}

	// One 112 call after another, over the moment of the move
	moved := 0
	for n := 1; moved < 4; n++ {
		if n > 40 {
			t.Fatal("the gateway never moved")
		}
		before := over()
		c := call(fmt.Sprintf("112 call %d", n), o.benPhone, "112", operator)
		if c.answeredIn > 3*time.Second {
			t.Errorf("112 call %d was answered after %v", n, c.answeredIn)
		}
		if d := end(c); d > 500*time.Millisecond {
			t.Errorf("112 call %d: %v without sound", n, d)
		}
		if over() == "quic" {
			moved++
		}
		t.Logf("112 call %d: %s to %s", n, before, over())
		time.Sleep(time.Duration(n%7) * 150 * time.Millisecond)
	}
	o.pbx.AssertIdle(ctx)
}
