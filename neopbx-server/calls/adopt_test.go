//go:build calls

package calls_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// A server restart leaves a talking call up: the new engine adopts it,
// both sides keep hearing each other, and hold, recording, transfer and
// hang-up work on it afterwards (#2016).
func TestANewEngineAdoptsATalkingCall(t *testing.T) {
	t.Parallel()
	pbx, _ := recordingPBXFor(t, []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
		{ID: "3", Number: "203", Name: "Carol", Devices: []calls.Device{{ID: "c1"}}},
	}, []recording.RuleRow{{Name: "On demand", AppliesTo: recording.AppliesServer, Mode: recording.ModeOnDemand}}, nil)
	ctx := pbx.Context()
	alice, bob, carol := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, bob.Tone()))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}

	// The server restarts.
	pbx.StopEngine()
	must(t, out.HearsOnly(ctx, bob.Tone()))
	pbx.StartEngine()
	// Longer than the orphan grace: the call is the new engine's.
	time.Sleep(3 * time.Second)
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 2*time.Second)

	// Hold and resume through the engine.
	must(t, pbx.Engine().Hold(ctx, "c1", "1"))
	must(t, in.HearsOtherAudio(ctx))
	must(t, pbx.Engine().Resume(ctx, "c1", "1"))
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), time.Second)

	// A recording on demand.
	must(t, out.SendDTMF(ctx, "*1"))
	waitSegment(t, pbx, "recording")
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 2*time.Second)

	// Bob hands the call to Carol.
	must(t, in.Transfer(ctx, "203"))
	if code, err := in.WaitTransferResult(ctx); err != nil || code != 200 {
		t.Fatalf("bob's transfer: %d %v", code, err)
	}
	must(t, in.WaitEnded(ctx))
	target, err := carol.WaitCall(ctx)
	must(t, err)
	must(t, target.Answer(ctx))
	must(t, out.HearsOnly(ctx, carol.Tone()))
	must(t, target.HearsOnly(ctx, alice.Tone()))

	must(t, target.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	if l, ok := calls.Leg(rec, "b1"); !ok || l.Result != engine.LegTransferred {
		t.Errorf("bob's leg %+v", l)
	}
	if !slices.ContainsFunc(rec.Segments, func(s engine.Segment) bool { return s.Kind == "recording" && s.RecordingID != "" }) {
		t.Errorf("no recording in the record: %v", segments(rec))
	}
	if n := len(pbx.Journal.All()); n != 1 {
		t.Errorf("%d journal records, want the one call", n)
	}
	pbx.AssertIdle(ctx)
}

// The caller can end an adopted call too.
func TestTheCallerEndsAnAdoptedCall(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")

	pbx.StopEngine()
	pbx.StartEngine()
	time.Sleep(3 * time.Second)
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))

	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
	pbx.AssertIdle(ctx)
}

// On the real Asterisk a call the new engine cannot adopt is still ended
// as an orphan: here its snapshot is gone (#2016). An unset variable reads
// as not found there, so the channels do not count as an emergency call's.
func TestANewEngineStillEndsACallItCannotAdopt(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	cl := pbx.ARI()
	pbx.StopEngine()
	app, err := cl.Application(ctx)
	must(t, err)
	for _, id := range app.Channels {
		must(t, cl.SetVariable(ctx, id, engine.AdoptVar, ""))
	}
	pbx.StartEngine()
	must(t, out.WaitEnded(ctx))
	must(t, in.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}

// A call that rings at a server restart rings on, and the phone that
// answers after the restart talks to the caller (#2016).
func TestACallThatRingsAtARestartIsAnsweredAfterIt(t *testing.T) {
	t.Parallel()
	// The server's destinations: the extension is rung by its status
	// (package forwarding), as in production
	src := forwarding.NewMemorySource()
	rules(src, "bob", forwarding.Available, func(*forwarding.Profile) {})
	pbx := calls.Start(t, forwardingSetup(t, src))
	ctx := pbx.WaitRegistered()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return len(r.Legs) >= 2 }); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)

	pbx.StopEngine()
	pbx.StartEngine()
	time.Sleep(3 * time.Second)

	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
	pbx.AssertIdle(ctx)
}

// With the server's destinations (an extension rung by its status rules,
// package forwarding) a talking call survives a restart too (#2016).
func TestANewEngineAdoptsATalkingCallWithTheServersDestinations(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, forwardingSetup(t, forwarding.NewMemorySource()))
	ctx := pbx.WaitRegistered()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	pbx.StopEngine()
	pbx.StartEngine()
	time.Sleep(3 * time.Second)
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	pbx.AssertIdle(ctx)
}

// queueRestartSetup is the server's set-up for queue calls: extensions rung
// by their status (package forwarding) and a queue Manager. Each engine
// start makes a new Manager, as a new server process does, and gives it
// the queues only a while after the engine started, as the server reads
// them from the database after its engine connected. loaded waits until
// the running engine's Manager has them.
func queueRestartSetup(t *testing.T, q queues.Queue) (setup calls.Setup, loaded func()) {
	s := forwardingSetup(t, forwarding.NewMemorySource())
	s.Extensions = append(s.Extensions, calls.Extension{ID: "dave", Number: "204", Name: "Dave Example", DepartmentID: "d1",
		Devices: []calls.Device{{ID: "d1"}}})
	s.Destinations = nil
	var mu sync.Mutex
	done := make(chan struct{})
	s.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		m := queues.New(queues.Options{RetryPause: time.Second})
		dests := engine.NewDestinations(20 * time.Second)
		forwarding.Register(dests, forwarding.Options{Source: forwarding.NewMemorySource()})
		m.Register(dests)
		cfg.Destinations = dests
		cfg.Directory = m.Directory(cfg.Directory)
		ready := make(chan struct{})
		mu.Lock()
		done = ready
		mu.Unlock()
		return func(eng *engine.Engine) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := m.Attach(ctx, eng); err != nil {
				t.Fatal(err)
			}
			go func() {
				defer close(ready)
				// Longer than the orphan grace after the connect
				time.Sleep(4 * time.Second)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{q}}); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	return s, func() {
		mu.Lock()
		ready := done
		mu.Unlock()
		<-ready
	}
}

// Callers waiting in a queue go on across a server restart (#2016): one the
// queue offers to bob and one waiting behind them. Both keep hearing the
// wait music, are answered after the restart in their old order, and the
// waiting in the call log covers the restart.
func TestQueueCallersGoOnAcrossARestart(t *testing.T) {
	t.Parallel()
	q := queues.Queue{ID: "q1", Number: "801", Name: "Support", Strategy: queues.Hunt, Ring: 60 * time.Second,
		StatsReset: queues.ResetNever, Agents: []queues.Agent{{ExtensionID: "bob", Skill: 1, LoggedIn: true}}}
	setup, loaded := queueRestartSetup(t, q)
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	loaded()
	a1, b1, d1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("d1")

	first, err := a1.Dial(ctx, "801")
	must(t, err)
	must(t, first.WaitAnswered(ctx))
	offer, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, offer.Ring(ctx))
	second, err := d1.Dial(ctx, "801")
	must(t, err)
	must(t, second.WaitAnswered(ctx))
	must(t, second.Hears(ctx, calls.MusicOnHoldTones[0]))
	time.Sleep(time.Second)

	restartAt := time.Now()
	pbx.StopEngine()
	must(t, second.Hears(ctx, calls.MusicOnHoldTones[0]))
	pbx.StartEngine()
	must(t, first.Hears(ctx, calls.MusicOnHoldTones[0]))
	must(t, second.Hears(ctx, calls.MusicOnHoldTones[0]))

	// The first caller is offered to bob again, and answered first
	again, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, again.Answer(ctx))
	must(t, first.HearsOnly(ctx, b1.Tone()))
	must(t, again.HearsOnly(ctx, a1.Tone()))
	must(t, again.Hangup(ctx))
	must(t, first.WaitEnded(ctx))

	// Then the second
	next, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, next.Answer(ctx))
	must(t, second.HearsOnly(ctx, b1.Tone()))
	must(t, next.HearsOnly(ctx, d1.Tone()))
	must(t, second.Hangup(ctx))
	must(t, next.WaitEnded(ctx))

	for _, id := range []string{"c1", "c2"} {
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		if rec.Outcome != engine.OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "bob" {
			t.Errorf("%s: record %+v", id, rec)
		}
		spans := false
		for _, s := range rec.Segments {
			if (s.Kind == queues.SegmentWait || s.Kind == queues.SegmentOffer) && s.StartedAt.Before(restartAt) && s.EndedAt.After(restartAt) {
				spans = true
			}
		}
		if id == "c2" && !spans {
			t.Errorf("%s: no wait segment covers the restart: %+v", id, rec.Segments)
		}
		if rec.From.Extension == "201" && id != "c1" || rec.From.Extension == "204" && id != "c2" {
			t.Errorf("%s came from %s", id, rec.From.Extension)
		}
	}
	pbx.AssertIdle(ctx)
}

// parkRestartSetup is the server's set-up (forwardingSetup) with a parking
// slot 700 of timeout. Each engine start makes new destinations and a new
// parking, as a new server process does; parked counts the calls the
// running engine's parking last reported on the slot (what the slot's
// lamp and the parked lists follow).
func parkRestartSetup(t *testing.T, timeout time.Duration) (setup calls.Setup, parked func() int) {
	slots := engine.StaticParkSlots{{ID: "s1", Number: "700", Name: "Front desk", Timeout: timeout}}
	s := forwardingSetup(t, forwarding.NewMemorySource())
	s.Destinations = nil
	s.Resolve = func(n string) (engine.Destination, bool) {
		ref, ok := engine.ResolveParkNumber(n, engine.DefaultParkCodes, slots)
		return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: n}, ok
	}
	var mu sync.Mutex
	count := 0
	s.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		dests := engine.NewDestinations(20 * time.Second)
		forwarding.Register(dests, forwarding.Options{Source: forwarding.NewMemorySource()})
		cfg.Destinations = dests
		mu.Lock()
		count = 0
		mu.Unlock()
		cfg.Parking = &engine.Parking{Source: slots, OnChange: func(_ engine.ParkSlot, calls []engine.ParkedCall) {
			mu.Lock()
			count = len(calls)
			mu.Unlock()
		}}
		return nil
	}
	return s, func() int {
		mu.Lock()
		defer mu.Unlock()
		return count
	}
}

// A call parked at a server restart stays on its slot with its music
// (#2016). After the restart the parking reports it again, dialling the
// slot takes it, and a call nobody takes comes back to the parker when its
// time is up, counted from when it was parked.
func TestAParkedCallStaysParkedAcrossARestart(t *testing.T) {
	for _, way := range []string{"retrieve", "return", "caller"} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			setup, parked := parkRestartSetup(t, 12*time.Second)
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
			out, err := a1.Dial(ctx, "202")
			must(t, err)
			in, err := b1.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, out.HearsOnly(ctx, b1.Tone()))
			// Bob parks alice; in the "caller" way alice parks bob, whose
			// leg is the call's callee
			parker, waiting, waiter, parkerExt := in, out, a1, "bob"
			if way == "caller" {
				parker, waiting, waiter, parkerExt = out, in, b1, "alice"
			}
			must(t, parker.Transfer(ctx, "700"))
			must(t, parker.WaitEnded(ctx))
			must(t, waiting.Hears(ctx, calls.MusicOnHoldTones[0]))
			parkedAt := time.Now()
			if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool {
				return len(r.Segments) > 0 && r.Segments[len(r.Segments)-1].Kind == "park"
			}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Second)

			pbx.StopEngine()
			must(t, waiting.Hears(ctx, calls.MusicOnHoldTones[0]))
			pbx.StartEngine()
			// The rest of the test has a minute of its own
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			time.Sleep(3 * time.Second)
			must(t, waiting.Hears(ctx, calls.MusicOnHoldTones[0]))
			list, err := pbx.Engine().Parked(ctx)
			must(t, err)
			if len(list["s1"]) != 1 || list["s1"][0].Parker.ExtensionID != parkerExt || parked() != 1 {
				t.Fatalf("parked after the restart %+v, reported %d", list, parked())
			}

			if way != "return" {
				taker, err := c1.Dial(ctx, "700")
				must(t, err)
				must(t, taker.WaitAnswered(ctx))
				must(t, taker.HearsOnly(ctx, waiter.Tone()))
				must(t, waiting.HearsOnly(ctx, c1.Tone()))
				must(t, taker.Hangup(ctx))
			} else {
				back, err := b1.WaitCall(ctx)
				must(t, err)
				if since := time.Since(parkedAt); since < 11*time.Second || since > 15*time.Second {
					t.Errorf("the call came back %s after it was parked, want 12 s", since.Round(time.Second))
				}
				must(t, back.Answer(ctx))
				must(t, back.HearsOnly(ctx, a1.Tone()))
				must(t, out.HearsOnly(ctx, b1.Tone()))
				must(t, back.Hangup(ctx))
			}
			must(t, waiting.WaitEnded(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			park := ""
			for _, s := range rec.Segments {
				if s.Kind == "park" {
					park += s.Result + " "
				}
			}
			if want := map[string]string{"retrieve": "retrieved ", "return": "timeout ", "caller": "retrieved "}[way]; park != want {
				t.Errorf("park segments %q, want one %q: %v", park, want, segments(rec))
			}
			if parked() != 0 {
				t.Errorf("the parking still reports %d calls", parked())
			}
			pbx.AssertIdle(ctx)
		})
	}
}
