//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// slowPhone freezes Asterisk while it is asked for a phone's channel, for longer
// than the server waits, as often as left says once it is set.
type slowPhone struct {
	asterisk.Port
	pbx  func() *calls.PBX
	left chan struct{}
}

func (p slowPhone) Originate(ctx context.Context, req asterisk.OriginateRequest) (asterisk.Channel, error) {
	select {
	case <-p.left:
	default:
		return p.Port.Originate(ctx, req)
	}
	docker, id := p.pbx().Sandbox.Docker, p.pbx().Asterisk.ID
	if err := docker.PauseContainer(context.Background(), id); err != nil {
		return asterisk.Channel{}, err
	}
	ch, err := p.Port.Originate(ctx, req)
	if uerr := docker.UnpauseContainer(context.Background(), id); uerr != nil {
		return ch, uerr
	}
	return ch, err
}

// Asterisk stands still, longer than the server waits for a channel, as a parked
// call comes back or a transferred one is to ring: the caller is not hung up, the
// phone rings a moment later, and no channel of the tries before stays (#2995).
func TestACallerIsNotHungUpWhenTheNextPhonesChannelIsSlow(t *testing.T) {
	t.Parallel()
	for _, way := range []string{"a parked call comes back", "a transfer"} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			setup, _ := parkRestartSetup(t, 5*time.Second)
			left := make(chan struct{}, 2)
			var pbx *calls.PBX
			run := setup.RunInEngine
			setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
				done := run(cfg)
				cfg.CommandTimeout = time.Second
				cfg.Asterisk = slowPhone{cfg.Asterisk, func() *calls.PBX { return pbx }, left}
				return done
			}
			pbx = calls.Start(t, setup)
			pbx.WaitRegistered()
			ctx, done := context.WithTimeout(context.Background(), time.Minute)
			defer done()
			a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
			out, err := a1.Dial(ctx, "202")
			must(t, err)
			in, err := b1.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, out.HearsOnly(ctx, b1.Tone()))
			rings, number := b1, "700"
			if way == "a transfer" {
				rings, number = c1, "203"
			}
			left <- struct{}{}
			left <- struct{}{}
			must(t, in.Transfer(ctx, number))
			must(t, in.WaitEnded(ctx))
			var back *phonefarm.Call
			for back == nil {
				// A try that came too late may have reached the phone and ended
				c, err := rings.WaitCall(ctx)
				must(t, err)
				if c.Answer(ctx) == nil && c.HearsOnly(ctx, a1.Tone()) == nil {
					back = c
				}
			}
			must(t, out.HearsOnly(ctx, rings.Tone()))
			must(t, out.Hangup(ctx))
			must(t, back.WaitEnded(ctx))
			if len(left) != 0 {
				t.Errorf("%d of the two tries were not slow", len(left))
			}
			pbx.AssertIdle(ctx)
		})
	}
}
