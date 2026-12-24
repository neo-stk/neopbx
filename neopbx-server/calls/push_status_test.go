//go:build calls

package calls_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// Bob's phone app sleeps, and his status has push off (EXT-14): a call from
// outside rings his desk phone and leaves the app out. After Bob called the
// emergency number, the emergency service calling back wakes the app too,
// which registers, rings and takes the call. Every number is the carrier
// simulator's, the emergency number its sink.
func TestAStatusWithPushOffLeavesTheAppOutButNotOfAnEmergencyCallBack(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	rules(src, "bob", forwarding.Available, func(p *forwarding.Profile) { p.Push = false })
	s := forwardingSetup(t, src)
	for i := range s.Extensions {
		if s.Extensions[i].ID == "bob" {
			s.Extensions[i].Devices = append(s.Extensions[i].Devices, calls.Device{ID: "b2", Offline: true})
		}
	}
	s.Engine = func(_ *calls.PBX, cfg *engine.Config) {
		cfg.Wakeable = func(id string) bool { return id == "b2" }
		cfg.PushOff = forwarding.PushOff(src, time.Now)
	}
	pbx := calls.Start(t, s)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	woken := func(call string) bool {
		t.Helper()
		live, err := pbx.Engine().Calls(ctx)
		must(t, err)
		for _, c := range live {
			if c.ID == call {
				return slices.Contains(c.WakeDevices, "b2")
			}
		}
		t.Fatalf("call %s is not up: %+v", call, live)
		return false
	}

	out, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	desk, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	if woken("c1") {
		t.Error("the app is woken although the status has push off")
	}
	must(t, desk.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rang(rec, "b2") {
		t.Errorf("the app was rung: %+v", rec.Legs)
	}

	emergency, err := pbx.Phone("b1").Dial(ctx, "112")
	must(t, err)
	must(t, emergency.WaitAnswered(ctx))
	must(t, emergency.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, emergency.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)

	ctx = pbx.Context()
	back, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	_, err = pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	if !woken("c3") {
		t.Fatal("the emergency service calls back and the app is not woken")
	}
	// What the woken app does: it registers and answers
	must(t, pbx.Phone("b2").Register(ctx))
	must(t, pbx.WaitOnline(ctx, "b2"))
	_, err = pbx.Engine().AnswerPending(ctx, engine.AnswerPendingRequest{CallID: "c3", ExtensionID: "bob", DeviceID: "b2"})
	must(t, err)
	app, err := pbx.Phone("b2").WaitCall(ctx)
	must(t, err)
	must(t, app.Answer(ctx))
	must(t, back.WaitAnswered(ctx))
	must(t, back.HearsOnly(ctx, pbx.Phone("b2").Tone()))
	must(t, app.HearsOnly(ctx, outside.Tone()))
	must(t, back.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c3")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// Bob is in do not disturb. A call from outside rings none of his devices
// and ends. After Alice of his department called the emergency number, the
// same call rings his desk phone and wakes his sleeping app, and each of
// them takes it with audio both ways.
func TestAnEmergencyCallBackRingsThroughDoNotDisturb(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	src.SetStatus("bob", forwarding.DND)
	s := forwardingSetup(t, src)
	for i := range s.Extensions {
		if s.Extensions[i].ID == "bob" {
			s.Extensions[i].Devices = append(s.Extensions[i].Devices, calls.Device{ID: "b2", Offline: true})
		}
	}
	s.Engine = func(_ *calls.PBX, cfg *engine.Config) {
		cfg.Wakeable = func(id string) bool { return id == "b2" }
		cfg.PushOff = forwarding.PushOff(src, time.Now)
	}
	pbx := calls.Start(t, s)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)

	quiet, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	must(t, quiet.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rang(rec, "b1") || rang(rec, "b2") || !rec.AnsweredAt.IsZero() {
		t.Errorf("without an emergency call do not disturb rang: %+v", rec)
	}

	emergency, err := pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, emergency.WaitAnswered(ctx))
	must(t, emergency.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, emergency.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)

	for _, c := range []struct{ call, takes string }{{"c3", "b1"}, {"c4", "b2"}} {
		ctx := pbx.Context()
		back, err := outside.Dial(ctx, carriersim.AddressDID(2))
		must(t, err)
		in, err := pbx.Phone("b1").WaitCall(ctx)
		must(t, err)
		live, err := pbx.Engine().Calls(ctx)
		must(t, err)
		if len(live) != 1 || !slices.Contains(live[0].WakeDevices, "b2") {
			t.Errorf("%s does not wake the app: %+v", c.call, live)
		}
		desk := in
		if c.takes == "b2" {
			must(t, pbx.Phone("b2").Register(ctx))
			must(t, pbx.WaitOnline(ctx, "b2"))
			_, err = pbx.Engine().AnswerPending(ctx, engine.AnswerPendingRequest{CallID: c.call, ExtensionID: "bob", DeviceID: "b2"})
			must(t, err)
			in, err = pbx.Phone("b2").WaitCall(ctx)
			must(t, err)
		}
		must(t, in.Answer(ctx))
		must(t, back.WaitAnswered(ctx))
		must(t, back.HearsOnly(ctx, pbx.Phone(c.takes).Tone()))
		must(t, in.HearsOnly(ctx, outside.Tone()))
		if c.takes == "b2" {
			must(t, desk.WaitEnded(ctx))
		}
		must(t, back.Hangup(ctx))
		_, err = pbx.WaitEnded(ctx, c.call)
		must(t, err)
	}
	pbx.AssertIdle(ctx)
}

// Bob is a queue's only agent, his only device is a sleeping phone app and
// his status has push off and rings his mobile. The mobile rings alone,
// with one outside call per offer that lasts the offer's whole ring time;
// the caller hears the music until he takes the second one with 1. The
// carrier simulator counts the outside calls.
func TestAQueueRingsTheMobileOnceAnOfferWhenTheAppIsKeptAsleep(t *testing.T) {
	t.Parallel()
	const ring = 8 * time.Second
	src := forwarding.NewMemorySource()
	m := queues.New(queues.Options{RetryPause: time.Second})
	m.SetMobile(forwarding.QueueMobile(src))
	q := support(func(q *queues.Queue) {
		q.RingMobiles, q.Ring = true, ring
		q.Agents = q.Agents[:1]
	})
	s := outsideSetup(nil)
	s.PhoneTimeout = 40 * time.Second
	for i := range s.Extensions {
		if s.Extensions[i].ID == "bob" {
			s.Extensions[i].Devices[0].Offline = true
		}
	}
	s.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		dests := engine.NewDestinations(20 * time.Second)
		m.Register(dests)
		cfg.Destinations = dests
		cfg.Directory = m.Directory(cfg.Directory)
		cfg.Wakeable = func(id string) bool { return id == "b1" }
		cfg.PushOff = forwarding.PushOff(src, time.Now)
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
	p.RingMobile, p.Push = true, false
	state.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
	src.Set(state)
	// The calls to the mobile, once want of them were placed
	placed := func(want int) int {
		t.Helper()
		n := 0
		for _, r := range waitRecords(t, pbx, placedCalls(want, "")) {
			if r.Source == "pbx" {
				n++
			}
		}
		return n
	}

	out, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	first, err := mobile.WaitCall(ctx)
	must(t, err)
	began := time.Now()
	must(t, out.Hears(ctx, calls.MusicOnHoldTones[0]))
	must(t, first.WaitEnded(ctx))
	if d := time.Since(began); d < ring-2*time.Second {
		t.Errorf("the mobile rang %s of the offer's %s", d.Round(time.Second), ring)
	}
	if n := placed(1); n != 1 {
		t.Errorf("%d outside calls for the first offer, want one", n)
	}
	second, err := mobile.WaitCall(ctx)
	must(t, err)
	must(t, second.Answer(ctx))
	must(t, second.Hears(ctx, float64(queues.DefaultTones[queues.PromptMobileOffer])))
	must(t, second.SendDTMF(ctx, "1"))
	must(t, out.HearsOnly(ctx, mobile.Tone()))
	must(t, second.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	if n := placed(2); n != 2 {
		t.Errorf("%d outside calls for two offers", n)
	}
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// Bob is in do not disturb and Alice adds him to her call from outside.
// Before an emergency call he is refused as away; to the emergency
// service's call-back his desk phone rings, and all three hear each other.
func TestAPersonInDoNotDisturbIsAddedToAnEmergencyCallBack(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	src.SetStatus("bob", forwarding.DND)
	pbx := calls.Start(t, forwardingSetup(t, src))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")

	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err := a1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, a1.Tone()))
	if err := pbx.Engine().AddParty(ctx, "c1", "alice", "202"); !errors.Is(err, engine.ErrPartyAway) {
		t.Errorf("adding Bob in do not disturb: %v, want %v", err, engine.ErrPartyAway)
	}
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)

	emergency, err := a1.Dial(ctx, "112")
	must(t, err)
	must(t, emergency.WaitAnswered(ctx))
	must(t, emergency.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)

	ctx = pbx.Context()
	out, err = outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err = a1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, a1.Tone()))
	must(t, pbx.Engine().AddParty(ctx, "c3", "alice", "202"))
	bob, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, bob.Answer(ctx))
	must(t, bob.Hears(ctx, a1.Tone()))
	must(t, bob.Hears(ctx, outside.Tone()))
	must(t, out.Hears(ctx, b1.Tone()))
	must(t, in.Hears(ctx, b1.Tone()))
	must(t, in.Hangup(ctx))
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c3")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// Alice is on the emergency call when outside calls come in, to her and to
// Bob, who is in do not disturb. Bob's phone rings and takes the call; none
// of Alice's rings, although her status takes a second call, the caller
// hears busy, and she and the emergency service hear each other all along.
func TestAnOutsideCallDuringTheEmergencyCallRingsEveryoneButItsCaller(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	src.SetStatus("bob", forwarding.DND)
	s := forwardingSetup(t, src)
	for i := range s.Extensions {
		if s.Extensions[i].ID == "alice" {
			s.Extensions[i].Devices = append(s.Extensions[i].Devices, calls.Device{ID: "a2"})
		}
	}
	pbx := calls.Start(t, s)
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)

	emergency, err := pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, emergency.WaitAnswered(ctx))
	must(t, emergency.HearsOnly(ctx, carriersim.EmergencyTone))

	toAlice, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, toAlice.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c2")
	must(t, err)
	if rang(rec, "a1") || rang(rec, "a2") || rec.Outcome != engine.OutcomeBusy {
		t.Errorf("a call to alice during her emergency call: %+v", rec)
	}
	must(t, emergency.HearsOnly(ctx, carriersim.EmergencyTone))

	toBob, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, toBob.WaitAnswered(ctx))
	must(t, toBob.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, emergency.HearsOnly(ctx, carriersim.EmergencyTone))
	live, err := pbx.Engine().Calls(ctx)
	must(t, err)
	if len(live) != 2 || live[0].Held || live[0].State != engine.CallTalking || !live[0].Emergency {
		t.Errorf("the emergency call: %+v", live)
	}

	must(t, toBob.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c3")
	must(t, err)
	must(t, emergency.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// Alice's extension goes to someone else while she is on the emergency call,
// and she gets Bob's (#2777, #2838). The call stays hers alone, calls to
// either extension hear busy and leave it as it is, and when the emergency
// service calls back afterwards, the phone she called from rings.
func TestAnEmergencyCallStaysWithItsCallerWhenExtensionsChangeHands(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	src.SetStatus("bob", forwarding.DND)
	pbx := calls.Start(t, forwardingSetup(t, src))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	emergency, err := pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, emergency.WaitAnswered(ctx))
	must(t, emergency.HearsOnly(ctx, carriersim.EmergencyTone))

	now := pbx.Engine().Now()
	alice := engine.Person{{ExtensionID: "alice", Until: now}, {ExtensionID: "bob", Since: now}}
	next := engine.Person{{ExtensionID: "alice", Since: now}}
	for id, person := range map[string]engine.Person{"alice": next, "bob": alice} {
		x, err := pbx.Directory.Extension(ctx, id)
		must(t, err)
		x.HandedAt, x.Person = now, person
		pbx.Directory.AddExtension(x)
	}
	if err := pbx.Engine().Hold(ctx, "c1", "alice", engine.As(next)); !errors.Is(err, engine.ErrNotParty) {
		t.Errorf("whoever has the extension now holds the emergency call: %v", err)
	}
	live, err := pbx.Engine().Calls(ctx)
	must(t, err)
	if len(live) != 1 || live[0].PresentAs(alice) != "alice" || live[0].PartOf(next) != "" {
		t.Errorf("the emergency call is not its caller's alone: %+v", live)
	}
	for i, did := range []string{carriersim.RegistrationDID(1), carriersim.AddressDID(2)} {
		in, err := outside.Dial(ctx, did)
		must(t, err)
		must(t, in.WaitEnded(ctx))
		rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", i+2))
		must(t, err)
		if rang(rec, "a1") || rang(rec, "b1") || rec.Outcome != engine.OutcomeBusy {
			t.Errorf("a call to %s during the emergency call: %+v", did, rec)
		}
	}
	must(t, emergency.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, emergency.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)

	back, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, back.WaitAnswered(ctx))
	must(t, back.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, back.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c4")
	must(t, err)
	pbx.AssertIdle(ctx)
}
