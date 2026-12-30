//go:build calls

package calls_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Asterisk's Stasis ends a caller who still hears the ringing tone a minute after the
// server is gone (docker/asterisk/ring-away.patch, #3493). The server has no part in it.

func ringsAway(t *testing.T) *calls.PBX {
	t.Helper()
	var users []calls.Extension
	for _, n := range []string{"201", "202", "203", "204", "205", "206"} {
		users = append(users, calls.Extension{ID: "u" + n, Number: n, Name: "User " + n, Devices: []calls.Device{{ID: "d" + n}}})
	}
	users[1].RingTimeout = 85 * time.Second // 202
	p := calls.Start(t, calls.Setup{
		Extensions:  users,
		Carrier:     &carriersim.Options{RingEmergency: carriersim.Address},
		RingTimeout: 20 * time.Second,
		Routing:     func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
		Engine:      func(_ *calls.PBX, cfg *engine.Config) { cfg.OutboundRingTimeout = 30 * time.Second },
	})
	p.WaitRegistered()
	return p
}

// Whoever hears the ringing tone when the server goes, and stays away, hears that nobody
// answers once nothing the server dialled rings any more, here after the 85 seconds of
// 202's phone: that caller, and one to an outside number. An emergency call waits for the
// next server, also one that became one by a transfer and one the server had no time to mark.
func TestARingingCallEndsWithoutAServer(t *testing.T) {
	t.Parallel()
	p := ringsAway(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	dial := func(device, number string) *phonefarm.Call {
		t.Helper()
		c, err := p.Phone(device).Dial(ctx, number)
		must(t, err)
		must(t, c.WaitRinging(ctx))
		return c
	}
	// 204 talks to 205, who sends the caller on to 112
	turned, err := p.Phone("d204").Dial(ctx, "205")
	must(t, err)
	in, err := p.Phone("d205").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, turned.WaitAnswered(ctx))
	must(t, in.Transfer(ctx, "112"))

	long := dial("d201", "202")
	outside := dial("d203", carriersim.National(carriersim.RingingNumber(1)))
	emergency, unmarked := dial("d205", "112"), dial("d206", "0112")
	time.Sleep(2 * time.Second)
	client := p.ARI()
	p.StopEngine()
	start := time.Now()
	// As when the server died before it could mark the call
	channels, err := client.Channels(ctx)
	must(t, err)
	for _, c := range channels {
		if strings.HasPrefix(c.Name, "PJSIP/dev-d206-") {
			must(t, client.SetVariable(ctx, c.ID, engine.EmergencyVar, ""))
		}
	}

	var wg sync.WaitGroup
	const least = 80 * time.Second
	ends := func(what string, c *phonefarm.Call) {
		wg.Go(func() {
			err := c.WaitEnded(ctx)
			if took := time.Since(start); err != nil || took < least || took > least+30*time.Second {
				t.Errorf("%s ended after %s (%v), want %s or a little more", what, took, err, least)
			}
		})
	}
	ends("the outside call", outside)
	ends("the call whose phone rings longer", long)
	wg.Wait()
	for what, c := range map[string]*phonefarm.Call{"the outside call": outside, "the call whose phone rings longer": long} {
		if c.Status() != 480 {
			t.Errorf("%s ended with %d, want 480", what, c.Status())
		}
	}
	for what, c := range map[string]*phonefarm.Call{"the emergency call": emergency, "the call that became one": turned, "one without a mark": unmarked} {
		if c.State() == phonefarm.Ended {
			t.Errorf("%s ended with %d", what, c.Status())
		}
		must(t, c.Hangup(ctx))
	}
}

// Who was put through by a menu, whose call is up, hears the ringing tone inside the call:
// it ends too, a minute after the server went.
func TestACallerOfAMenuDoesNotRingWithoutAServer(t *testing.T) {
	t.Parallel()
	p := putThrough(t, calling.Destination{Kind: calling.KindExtension, ID: "2"}, nil, "")
	_, out := keyOne(t, p)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := p.Phone("b1").WaitCall(ctx); err != nil {
		t.Fatal(err)
	}
	hearsRinging(t, out, ringFreq(t, "de"), "with the server")
	p.StopEngine()
	start := time.Now()
	must(t, out.WaitEnded(ctx))
	if took := time.Since(start); took < 58*time.Second || took > 90*time.Second {
		t.Errorf("ended after %s, want a minute or a little more", took)
	}
}

// A server that comes back takes the call over, whatever its version: nothing ends the
// talk later, neither with that server nor when it goes again.
func TestATalkNeverEndsBecauseItRangWithoutAServer(t *testing.T) {
	t.Parallel()
	p := ringsAway(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	out, err := p.Phone("d201").Dial(ctx, "202")
	must(t, err)
	in, err := p.Phone("d202").WaitCall(ctx)
	must(t, err)
	must(t, out.WaitRinging(ctx))
	time.Sleep(time.Second) // the engine has saved the call for the next one
	p.StopEngine()
	time.Sleep(40 * time.Second)
	p.StartEngine()
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	talk := func(wait time.Duration) {
		t.Helper()
		time.Sleep(wait)
		if out.State() != phonefarm.Established || in.State() != phonefarm.Established {
			t.Fatal("the talk was cut")
		}
		must(t, out.HearsOnly(ctx, p.Phone("d202").Tone()))
		must(t, in.HearsOnly(ctx, p.Phone("d201").Tone()))
	}
	talk(40 * time.Second)
	p.StopEngine()
	talk(75 * time.Second)
	must(t, out.Hangup(ctx))
	must(t, in.Hangup(ctx))
}
