//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// A queue that rings agents' mobiles, through the real Asterisk and the
// carrier simulator (#313). Bob's status rings his mobile. The first time
// the mobile answers and presses nothing, as a mailbox would: the caller
// hears none of it, stays in the queue and Carol is offered the call. The
// second time the mobile presses 1: it talks to the caller, Bob's desk
// phone stops, and the answer and Bob's wrap-up count.
func TestAQueueOfferRingsTheAgentsMobileWhichTakesItWithOne(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	m := queues.New(queues.Options{RetryPause: time.Second})
	m.SetMobile(forwarding.QueueMobile(src))
	q := support(func(q *queues.Queue) {
		q.RingMobiles, q.Ring, q.WrapUp = true, 15*time.Second, 30*time.Second
	})
	s := outsideSetup(nil)
	s.PhoneTimeout = 40 * time.Second
	s.Extensions = append(s.Extensions, calls.Extension{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "d1",
		Devices: []calls.Device{{ID: "c1"}}})
	s.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		dests := engine.NewDestinations(20 * time.Second)
		m.Register(dests)
		cfg.Destinations = dests
		cfg.Directory = m.Directory(cfg.Directory)
		return func(eng *engine.Engine) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			must(t, m.Attach(ctx, eng))
			must(t, m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{q}}))
		}
	}
	pbx := calls.Start(t, s)
	ctx := pbx.WaitRegistered()
	mobile, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	state := forwarding.DefaultState("bob")
	state.MobileNumber = pbx.Carrier.Phones()[0].Number
	p := forwarding.DefaultProfile(forwarding.Available)
	p.RingMobile = true
	state.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
	src.Set(state)
	offerTone := float64(queues.DefaultTones[queues.PromptMobileOffer])

	// The mobile answers and presses nothing
	out, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	desk, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	in, err := mobile.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, in.Hears(ctx, offerTone))
	must(t, in.WaitEnded(ctx))
	must(t, out.Hears(ctx, calls.MusicOnHoldTones[0]))
	must(t, desk.WaitEnded(ctx))
	carol, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, carol.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("c1").Tone()))
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)

	// The mobile presses 1
	out, err = pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	desk, err = pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	in, err = mobile.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, in.Hears(ctx, offerTone))
	must(t, in.SendDTMF(ctx, "1"))
	must(t, desk.WaitEnded(ctx))
	must(t, out.HearsOnly(ctx, mobile.Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	l, err := m.Live(ctx, q.ID)
	must(t, err)
	if l.Counters.Answered != 2 {
		t.Errorf("answered %d, want 2", l.Counters.Answered)
	}
	for _, a := range l.Members {
		if a.ExtensionID == "bob" && a.State != queues.AgentBusy {
			t.Errorf("Bob is %s while he talks on his mobile, want busy", a.State)
		}
	}
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)
	l, err = m.Live(ctx, q.ID)
	must(t, err)
	for _, a := range l.Members {
		if a.ExtensionID == "bob" && a.State != queues.AgentWrapUp {
			t.Errorf("Bob is %s after the call, want wrap_up", a.State)
		}
	}
}
