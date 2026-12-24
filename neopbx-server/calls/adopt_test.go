//go:build calls

package calls_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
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
		must(t, cl.SetGlobalVariable(ctx, engine.SnapshotVar(id), ""))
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

// A call that waits where an exception with a rebound sent it still rings
// back to the person after a server restart (#2705): Carol's phone rings
// over the restart, she does not answer, and Bob's own phone rings.
func TestACallRingsBackAfterAnExceptionAcrossARestart(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	bob := forwarding.DefaultState("bob")
	bob.Exceptions = []forwarding.Exception{{ID: 1, Destination: forwarding.Target{Kind: "extension", ID: "carol"}, Rebound: true}}
	// Bob's own rule for a call he does not answer is not Carol's
	own := forwarding.DefaultProfile(forwarding.Available)
	own.Forward.NoAnswer.Internal = &forwarding.Target{Kind: "extension", ID: "alice"}
	bob.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: own}
	src.Set(bob)
	rules(src, "carol", forwarding.Available, func(p *forwarding.Profile) { p.NoAnswerSeconds = 12 })
	pbx := calls.Start(t, forwardingSetup(t, src))
	ctx := pbx.WaitRegistered()
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	carol, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, carol.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	time.Sleep(500 * time.Millisecond)

	pbx.StopEngine()
	pbx.StartEngine()

	must(t, carol.WaitEnded(ctx))
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if got := segmentsOf(rec); !strings.HasPrefix(got, "forward:bob:exception ring:carol:no_answer ring:bob:answered") {
		t.Errorf("segments %s", got)
	}
	pbx.AssertIdle(ctx)
}

// The server stopped after it had made the call's bridge, with only the
// answering phone or nobody in it: the call goes on after the restart, with
// audio both ways (#2652). The test connects the call, stops the engine and
// puts Asterisk back to that moment: the parties out of the bridge again and
// the snapshots those of the ringing call.
func TestACallHalfInItsBridgeAtARestartIsConnected(t *testing.T) {
	t.Parallel()
	for _, answeredIn := range []bool{true, false} {
		t.Run(fmt.Sprintf("answered side in the bridge %v", answeredIn), func(t *testing.T) {
			t.Parallel()
			src := forwarding.NewMemorySource()
			rules(src, "bob", forwarding.Available, func(*forwarding.Profile) {})
			setup := forwardingSetup(t, src)
			var port asterisk.Port
			setup.Engine = func(_ *calls.PBX, cfg *engine.Config) { port = cfg.Asterisk }
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
			out, err := a1.Dial(ctx, "202")
			must(t, err)
			in, err := b1.WaitCall(ctx)
			must(t, err)
			must(t, in.Ring(ctx))
			must(t, out.WaitRinging(ctx))
			rec, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return len(r.Legs) >= 2 })
			must(t, err)
			time.Sleep(500 * time.Millisecond)
			ringing := map[asterisk.ChannelID]string{}
			for _, l := range rec.Legs {
				ringing[l.Channel], err = port.GlobalVariable(ctx, engine.SnapshotVar(l.Channel))
				must(t, err)
			}
			if ringing[rec.Legs[0].Channel] == "" {
				t.Fatal("no snapshot of the ringing call")
			}
			must(t, in.Answer(ctx))
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, b1.Tone()))

			pbx.StopEngine()
			must(t, port.RemoveFromBridge(ctx, "c1", rec.Legs[0].Channel))
			if !answeredIn {
				must(t, port.RemoveFromBridge(ctx, "c1", rec.Legs[1].Channel))
			}
			for id, v := range ringing {
				must(t, port.SetGlobalVariable(ctx, engine.SnapshotVar(id), v))
			}
			pbx.StartEngine()
			// The phones judge what they heard last: only audio from after
			// the restart may count
			time.Sleep(2 * time.Second)

			must(t, out.HearsOnly(ctx, b1.Tone()))
			must(t, in.HearsOnly(ctx, a1.Tone()))
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			rec, err = pbx.WaitEnded(ctx, "c1")
			must(t, err)
			wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
			pbx.AssertIdle(ctx)
		})
	}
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

// recordingRestartSetup is the server's set-up (forwardingSetup) with the
// recording rules given and, as a restarted server has, a recording
// service of its own for every start of the engine, on one store and one
// media folder. svc returns the service of the engine that runs.
func recordingRestartSetup(t *testing.T, rules []recording.RuleRow, settings func(*recording.Settings)) (setup calls.Setup, svc func() *recordingSvc) {
	t.Helper()
	ctx := context.Background()
	db := storetest.Migrated(t)
	set := recording.DefaultSettings()
	set.MinFreeBytes = 0
	if settings != nil {
		settings(&set)
	}
	must(t, recording.SaveSettings(ctx, db, set, time.Now()))
	for _, r := range rules {
		r.Enabled = true
		must(t, recording.CheckRule(ctx, db, &r))
		_, err := recording.CreateRule(ctx, db, r, time.Now())
		must(t, err)
	}
	media := t.TempDir()
	var (
		mu   sync.Mutex
		cur  *recordingSvc
		stop func()
	)
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		if stop != nil {
			stop()
		}
	})
	setup = forwardingSetup(t, forwarding.NewMemorySource())
	setup.Destinations = nil
	setup.Uploads = []sandbox.Upload{{Dir: "/var/lib", Files: map[string][]byte{
		"neopbx/notice/notice.wav":   sandbox.ToneWAV([]float64{noticeTone}, 3*time.Second),
		"neopbx/notice/left-out.wav": sandbox.ToneWAV([]float64{leftOutTone}, 3*time.Second)}}}
	setup.Observe = func(ev asterisk.Event) {
		mu.Lock()
		s := cur
		mu.Unlock()
		if s != nil {
			s.Observe(ev)
		}
	}
	setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		s, err := recording.New(recording.Options{Store: db, MediaDir: media, Secret: "test-only-secret-0123456789",
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			Notice: func(key, _ string) ([]string, error) {
				if key == "recording.notice" || key == "recording.notice_key" {
					return []string{"sound:" + noticeFile}, nil
				}
				if key == "recording.left_out" {
					return []string{"sound:" + leftOutFile}, nil
				}
				return nil, nil
			}})
		must(t, err)
		must(t, s.Reload(ctx))
		must(t, s.Preload(ctx))
		s.CheckStorage(ctx)
		s.SetPort(cfg.Recordings)
		s.SetFileTime(keepsTime(cfg.Recordings))
		dests := engine.NewDestinations(20 * time.Second)
		forwarding.Register(dests, forwarding.Options{Source: forwarding.NewMemorySource()})
		cfg.Destinations = dests
		cfg.Companions = s.Companions
		cfg.BridgeDTMF = true
		runCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { s.Run(runCtx); close(done) }()
		mu.Lock()
		if stop != nil {
			stop() // the former server's service ended with it
		}
		cur, stop = &recordingSvc{Service: s, db: db}, func() { cancel(); <-done }
		mu.Unlock()
		return nil
	}
	return setup, func() *recordingSvc {
		mu.Lock()
		defer mu.Unlock()
		return cur
	}
}

// A call recorded at a server restart is recorded on in the same file
// (#2016): the new server takes the running recording over instead of
// playing the notice again and starting a second one, and the one
// recording holds the conversation from before and after the restart.
func TestARecordingRunsOnAcrossARestart(t *testing.T) {
	t.Parallel()
	for _, stereo := range []bool{false, true} {
		name := "mixed"
		if stereo {
			name = "stereo"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			setup, svc := recordingRestartSetup(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer,
				Mode: recording.ModeAlways, Announcement: recording.AnnounceNotice}}, func(s *recording.Settings) { s.Stereo = stereo })
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
			out, err := a1.Dial(ctx, "202")
			must(t, err)
			in, err := b1.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, out.Hears(ctx, noticeTone))
			must(t, out.StopsHearing(ctx, noticeTone))
			waitSegment(t, pbx, "recording")
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 2*time.Second)

			pbx.StopEngine()
			must(t, out.HearsOnly(ctx, b1.Tone()))
			pbx.StartEngine()
			// No second notice through the adoption and after it: the
			// call goes on as it was.
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 6*time.Second)

			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			var spans []engine.Segment
			for _, s := range rec.Segments {
				if s.Kind == "recording" {
					spans = append(spans, s)
				}
			}
			if len(spans) != 1 || spans[0].RecordingID == "" || spans[0].EndedAt.IsZero() {
				t.Fatalf("recording segments %v, want one closed one", segments(rec))
			}
			r := waitReady(t, svc(), "c1")
			if r.ID != spans[0].RecordingID || r.Stereo != stereo {
				t.Errorf("recording %+v, want %s stereo=%v", r, spans[0].RecordingID, stereo)
			}
			// Talk before the restart (2 s), the restart (3 s), talk after it (3 s)
			if r.DurationMS < 7000 {
				t.Errorf("the recording lasts %d ms, want the whole call", r.DurationMS)
			}
			ch := channels(t, svc(), r)
			tail := func(c []int16) []int16 { return c[max(0, len(c)-16000):] } // the last 2 s
			if stereo {
				if len(ch) != 2 || !heard(tail(ch[0]), a1.Tone()) || !heard(tail(ch[1]), b1.Tone()) {
					t.Error("the end of the stereo recording does not hold each party in its channel")
				}
			} else if len(ch) != 1 || !anyHeard(tail(ch[0]), a1.Tone()) || !anyHeard(tail(ch[0]), b1.Tone()) {
				t.Error("the end of the recording does not hold both parties")
			}
			pbx.AssertIdle(ctx)
		})
	}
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
	t.Parallel()
	for _, way := range []string{"retrieve", "return", "caller"} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			timeout := 2 * time.Minute
			if way == "return" {
				timeout = 15 * time.Second
			}
			setup, parked := parkRestartSetup(t, timeout)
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
			if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool {
				return len(r.Segments) > 0 && r.Segments[len(r.Segments)-1].Kind == "park"
			}); err != nil {
				t.Fatal(err)
			}
			must(t, pbx.Engine().Sync(ctx)) // Asterisk has the call's snapshot

			pbx.StopEngine()
			must(t, waiting.Hears(ctx, calls.MusicOnHoldTones[0]))
			pbx.StartEngine()
			// The rest of the test has a minute of its own
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			var list map[string][]engine.ParkedCall
			for len(list["s1"]) == 0 {
				time.Sleep(20 * time.Millisecond)
				list, err = pbx.Engine().Parked(ctx)
				must(t, err)
			}
			if len(list["s1"]) != 1 || list["s1"][0].Parker.ExtensionID != parkerExt || parked() != 1 {
				t.Fatalf("parked after the restart %+v, reported %d", list, parked())
			}
			must(t, waiting.Hears(ctx, calls.MusicOnHoldTones[0]))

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
					// By the engine's clock: a busy machine lets the phone ring later
					if took := s.EndedAt.Sub(s.StartedAt); way == "return" && (took < timeout-time.Second || took > timeout+3*time.Second) {
						t.Errorf("the call came back %s after it was parked, want %s", took, timeout)
					}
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

// A conference goes on across a server restart (#2016), with the server's
// set-up and new destinations and conferences on each engine start: the
// three still hear each other, the person muted before is still muted and
// the room's live state shows all three again.
func TestAConferenceGoesOnAcrossARestart(t *testing.T) {
	t.Parallel()
	src := &roomSource{room: engine.ConferenceRoom{ID: "r1", Number: "800", Name: "Weekly call", Announce: engine.AnnounceNone}}
	setup := forwardingSetup(t, forwarding.NewMemorySource())
	setup.Destinations = nil
	setup.Resolve = func(n string) (engine.Destination, bool) {
		return engine.Destination{Kind: engine.DestinationConferenceRoom, ID: src.room.ID, Number: n}, n == src.room.Number
	}
	setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		dests := engine.NewDestinations(20 * time.Second)
		forwarding.Register(dests, forwarding.Options{Source: forwarding.NewMemorySource()})
		cfg.Destinations = dests
		src.mu.Lock()
		src.last = engine.ConferenceState{}
		src.mu.Unlock()
		cfg.Conferences = &engine.Conferences{Source: src, OnChange: func(s engine.ConferenceState) {
			src.mu.Lock()
			src.last = s
			src.mu.Unlock()
		}}
		return nil
	}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	phones := []*phonefarm.Phone{pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")}
	var legs []*phonefarm.Call
	for _, p := range phones {
		c, err := p.Dial(ctx, "800")
		must(t, err)
		must(t, c.WaitAnswered(ctx))
		legs = append(legs, c)
	}
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return len(s.Members) == 3 }))
	bob, _ := memberOf(src.state(), "202")
	must(t, pbx.Engine().ConferenceMute(ctx, "r1", bob.CallID, true))
	must(t, legs[0].StopsHearing(ctx, phones[1].Tone()))

	pbx.StopEngine()
	must(t, legs[0].Hears(ctx, phones[2].Tone()))
	pbx.StartEngine()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return len(s.Members) == 3 }))
	if m, _ := memberOf(src.state(), "202"); !m.Muted {
		t.Errorf("bob is not muted in the live state after the restart: %+v", src.state())
	}
	time.Sleep(2 * time.Second)
	must(t, legs[0].Hears(ctx, phones[2].Tone()))
	must(t, legs[2].Hears(ctx, phones[0].Tone()))
	must(t, legs[1].Hears(ctx, phones[0].Tone()))
	short, cancelShort := context.WithTimeout(ctx, 3*time.Second)
	if err := legs[0].Hears(short, phones[1].Tone()); err == nil {
		t.Error("alice hears bob, who was muted before the restart")
	}
	cancelShort()

	must(t, legs[2].Hangup(ctx))
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return len(s.Members) == 2 }))
	must(t, legs[1].Hears(ctx, phones[0].Tone()))
	must(t, legs[0].Hangup(ctx))
	must(t, legs[1].Hangup(ctx))
	must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return len(s.Members) == 0 }))
	pbx.AssertIdle(ctx)
}

// A dialplan reload, as any change of an extension, device or line makes,
// keeps the snapshots: a talking call is still taken over at a restart
// after it (#2016).
func TestACallIsTakenOverAfterADialplanReload(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, forwardingSetup(t, forwarding.NewMemorySource()))
	ctx := pbx.WaitRegistered()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	must(t, pbx.ARI().ReloadModule(ctx, "pbx_config.so"))
	time.Sleep(time.Second)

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

// A caller in a menu stays in it across a server restart (#2016), with the
// server's destinations (menus and extensions rung by their status, made
// again on each engine start): the greeting starts again and the caller's
// key sends them on as before.
func TestACallerInAMenuStaysInItAcrossARestart(t *testing.T) {
	t.Parallel()
	menus := menuStore{1: salesMenu()}
	s := ivrSetup(menus, nil)
	engineSetup := s.Engine
	s.Engine = func(p *calls.PBX, cfg *engine.Config) {
		engineSetup(p, cfg)
		forwarding.Register(cfg.Destinations, forwarding.Options{Source: forwarding.NewMemorySource()})
	}
	pbx := startIVR(t, s)
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, greetingTone))
	time.Sleep(time.Second)

	pbx.StopEngine()
	pbx.StartEngine()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// The greeting plays again from its start
	must(t, out.StopsHearing(ctx, greetingTone))
	must(t, out.Hears(ctx, greetingTone))
	must(t, out.SendDTMF(ctx, "1"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if seg := ivrSegment(t, rec); seg.Result != ivr.ResultKey || seg.Detail != "1" {
		t.Errorf("segment %+v", seg)
	}
	pbx.AssertIdle(ctx)
}

// A caller in a call flow stays in it across a server restart (#2016),
// with the server's destinations (flows and extensions rung by their
// status, made again on each engine start): the caller is asked for the
// order number again, the flow asks the shop and puts the caller through
// to bob, and the flow's path holds the step once.
func TestACallerInAFlowStaysInItAcrossARestart(t *testing.T) {
	t.Parallel()
	sh := startShop(t)
	flows := flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1},
		Program: orderLine(t, sh.addr), Secrets: map[string]string{"shop_key": "shop-test-key"},
		Hosts: map[string]string{"shop_key": callflows.HostOf("http://" + sh.addr)}}}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone,
		"flow.enter_digits": flowInputTone, "general.goodbye": flowByeTone}}
	rt := &callflows.Runtime{Flows: flows, Speaker: speaker, Requests: callflows.HTTPRequester{
		Settings: func(context.Context) (callflows.Settings, error) {
			return callflows.Settings{AllowedNetworks: []string{"127.0.0.1"}, AllowHTTP: true}, nil
		}}}
	s := flowOutsideSetup("")
	s.Engine = func(p *calls.PBX, cfg *engine.Config) {
		dests := engine.NewDestinations(20 * time.Second)
		forwarding.Register(dests, forwarding.Options{Source: forwarding.NewMemorySource()})
		dests.Register(callflows.Kind, rt)
		cfg.Destinations = dests
	}
	pbx := calls.Start(t, s)
	t.Cleanup(rt.Wait)
	files := map[string][]byte{}
	for _, hz := range speaker.Frequencies() {
		files[fmt.Sprintf("neopbx/flow-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
	}
	must(t, pbx.Asterisk.Put(pbx.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowMenuTone))
	must(t, out.SendDTMF(ctx, "1"))
	must(t, out.Hears(ctx, flowInputTone))
	time.Sleep(time.Second)

	pbx.StopEngine()
	pbx.StartEngine()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// The prompt for the order number plays again from its start
	must(t, out.Hears(ctx, flowInputTone))
	must(t, out.SendDTMF(ctx, "4711#"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if seg := flowSegment(t, rec); seg.Result != callflows.ResultTransfer || seg.Detail != "start,menu,pin,shop,known,bob" {
		t.Errorf("segment %+v", seg)
	}
	if got := sh.requests(); len(got) != 1 {
		t.Errorf("the shop got %v", got)
	}
	pbx.AssertIdle(ctx)
}

// A call bob put through blindly to carol, whose phone rings at a server
// restart, rings on: alice hears the music, and carol's answer connects
// them (#2016).
func TestABlindTransferThatRingsAtARestartIsAnsweredAfterIt(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, forwardingSetup(t, forwarding.NewMemorySource()))
	ctx := pbx.WaitRegistered()
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.Transfer(ctx, "203"))
	must(t, in.WaitEnded(ctx))
	target, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, target.Ring(ctx))
	must(t, out.HearsOtherAudio(ctx))
	time.Sleep(time.Second)

	pbx.StopEngine()
	pbx.StartEngine()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	time.Sleep(3 * time.Second)
	must(t, out.HearsOtherAudio(ctx))
	must(t, target.Answer(ctx))
	must(t, out.HearsOnly(ctx, c1.Tone()))
	must(t, target.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, target.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.AnsweredBy == nil || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

// A call bob put through blindly to carol, who does not answer, rings bob
// again after a server restart once carol's ring time is up, counted from
// when her phone began to ring, and bob's answer connects alice (#2016).
func TestABlindTransferNotAnsweredRingsTheTransferrerAgainAfterARestart(t *testing.T) {
	t.Parallel()
	s := forwardingSetup(t, forwarding.NewMemorySource())
	f := engine.DefaultFeatures()
	f.TransferRingTimeout = 12 * time.Second
	s.Features = &f
	pbx := calls.Start(t, s)
	ctx := pbx.WaitRegistered()
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.Transfer(ctx, "203"))
	must(t, in.WaitEnded(ctx))
	target, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, target.Ring(ctx))
	ringing := time.Now()
	time.Sleep(4 * time.Second)

	pbx.StopEngine()
	pbx.StartEngine()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	must(t, out.HearsOtherAudio(ctx))
	must(t, target.WaitEnded(ctx))
	// A ring time that started again at the restart would end 4 s later
	if rang := time.Since(ringing); rang < f.TransferRingTimeout-time.Second || rang > f.TransferRingTimeout+2*time.Second {
		t.Errorf("carol's phone rang %s, want %s from when it began", rang, f.TransferRingTimeout)
	}
	back, err := b1.WaitCall(ctx)
	must(t, err)
	if got := back.Remote(); got.User != "201" {
		t.Errorf("bob's phone shows %+v when it rings again, want alice", got)
	}
	must(t, back.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, back.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, back.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.AnsweredBy == nil || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

// A call bob holds through the API while he asks carol on another call (the
// console's attended transfer) stays on hold across a server restart, and
// bob joins the two calls after it (#2016).
func TestACallHeldThroughTheAPIGoesOnAcrossARestart(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, forwardingSetup(t, forwarding.NewMemorySource()))
	ctx := pbx.WaitRegistered()
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, pbx.Engine().Hold(ctx, "c1", "bob"))
	must(t, out.HearsOtherAudio(ctx))
	consult, err := b1.Dial(ctx, "203")
	must(t, err)
	target, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, target.Answer(ctx))
	must(t, consult.HearsOnly(ctx, c1.Tone()))
	time.Sleep(time.Second)

	pbx.StopEngine()
	pbx.StartEngine()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	time.Sleep(3 * time.Second)
	must(t, out.HearsOtherAudio(ctx))
	must(t, consult.HearsOnly(ctx, c1.Tone()))
	must(t, pbx.Engine().JoinCalls(ctx, "c1", "c2", "bob"))
	must(t, out.HearsOnly(ctx, c1.Tone()))
	must(t, target.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, target.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}

// A caller who entered a number in a call flow and waits in its menu at a
// server restart goes on in it (#2016) with what they entered, which the
// server kept sealed in its database (the server's variable store): the
// menu plays again, and the flow's condition on the number puts the caller
// through to bob.
func TestACallerInAFlowKeepsWhatTheyEnteredAcrossARestart(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Variables: []callflows.Variable{{Name: "code", Type: "string"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "pin", Type: callflows.TypeInput, Config: cfg(callflows.InputConfig{Prompts: []callflows.Item{{Prompt: "flow.enter_digits"}},
				Variable: "code", MinDigits: 4, MaxDigits: 8, StopKey: "#", TimeoutSeconds: 10, DigitTimeoutSeconds: 5})},
			{ID: "menu", Type: callflows.TypeMenu, Config: cfg(callflows.MenuConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
				Options: []string{"1"}, TimeoutSeconds: 20, Repeats: 1, MaxInvalid: 2})},
			{ID: "known", Type: callflows.TypeCondition, Config: cfg(callflows.ConditionConfig{Branches: []callflows.Branch{
				{ID: "yes", When: "code == '4711'"}}})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
				Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{
			{From: "start", Port: "next", To: "pin"},
			{From: "pin", Port: "valid", To: "menu"}, {From: "pin", Port: "invalid", To: "bye"}, {From: "pin", Port: "timeout", To: "bye"},
			{From: "menu", Port: "1", To: "known"}, {From: "menu", Port: "timeout", To: "bye"}, {From: "menu", Port: "invalid", To: "bye"},
			{From: "known", Port: "yes", To: "bob"}, {From: "known", Port: "else", To: "bye"},
		}}
	prog, fs := callflows.Check(d, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	flows := flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: prog}}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone,
		"flow.enter_digits": flowInputTone, "general.goodbye": flowByeTone}}
	db := storetest.Migrated(t)
	vars, err := callflows.NewDBVars(db, "server secret of the farm test")
	must(t, err)
	rt := &callflows.Runtime{Flows: flows, Speaker: speaker, Vars: vars}
	s := flowOutsideSetup("")
	// The menu playbacks the engine after the restart started: the one the
	// old engine started may still play when the new one takes over, and
	// must not count as the menu playing again.
	var restarted atomic.Bool
	replayed := make(chan struct{}, 1)
	menu := fmt.Sprintf("/%d", int(flowMenuTone))
	s.Observe = func(ev asterisk.Event) {
		if p, ok := ev.(asterisk.PlaybackStarted); ok && restarted.Load() && strings.HasSuffix(p.Playback.MediaURI, menu) {
			select {
			case replayed <- struct{}{}:
			default:
			}
		}
	}
	s.Engine = func(p *calls.PBX, cfg *engine.Config) {
		dests := engine.NewDestinations(20 * time.Second)
		forwarding.Register(dests, forwarding.Options{Source: forwarding.NewMemorySource()})
		dests.Register(callflows.Kind, rt)
		cfg.Destinations = dests
		// As the server: the kept variables are read before the engine
		// starts
		must(t, rt.PreloadVars(context.Background()))
	}
	pbx := calls.Start(t, s)
	t.Cleanup(rt.Wait)
	files := map[string][]byte{}
	for _, hz := range speaker.Frequencies() {
		files[fmt.Sprintf("neopbx/flow-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
	}
	must(t, pbx.Asterisk.Put(pbx.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowInputTone))
	must(t, out.SendDTMF(ctx, "4711#"))
	must(t, out.Hears(ctx, flowMenuTone))
	time.Sleep(time.Second)

	pbx.StopEngine()
	restarted.Store(true)
	pbx.StartEngine()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// The new engine plays the menu again; the key reaches it
	select {
	case <-replayed:
	case <-ctx.Done():
		t.Fatal("the new engine did not play the menu again")
	}
	must(t, out.Hears(ctx, flowMenuTone))
	must(t, out.SendDTMF(ctx, "1"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	// Once the call left the flow its variables are gone
	if ids, err := vars.CallsWithVars(ctx); err != nil || len(ids) != 0 {
		t.Errorf("variables kept after the flow: %v %v", ids, err)
	}
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if seg := flowSegment(t, rec); seg.Result != callflows.ResultTransfer || seg.Detail != "start,pin,menu,known,bob" {
		t.Errorf("segment %+v", seg)
	}
	pbx.AssertIdle(ctx)
}

// An emergency call that rings at its first line when the engine restarts
// goes on to the next line when that line then gives up, through
// Asterisk: the emergency service declines on the address line, the call
// rings again over the registration line and is answered there; the
// caller's phone rings the whole time (#2358). The simulator's 112 is a
// phone here, not its sink, which would answer at once.
func TestAnEmergencyCallThatRingsAtARestartGoesOnToTheNextLineWhenItsLineFails(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(nil)
	setup.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "operator", Number: "112"}}, EmergencyNumbers: []string{"110"}}
	pbx := calls.Start(t, setup)
	pbx.WaitRegistered()
	// Two 10 s windows of the caller's side need more than the start's time
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	operator, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "operator")
	must(t, err)
	a1 := pbx.Phone("a1")
	out, err := a1.Dial(ctx, "112")
	must(t, err)
	in, err := operator.WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return len(r.Legs) >= 2 }); err != nil {
		t.Fatal(err)
	}
	// What the caller's phone carries while the line rings, over 10 s
	// before the restart and over 10 s from the restart on: the call
	// stays unanswered and no audio reaches it either time (no early
	// media; the phone plays its own ringing tone for the 180)
	before := watchCaller(t, out, 10*time.Second)

	pbx.StopEngine()
	pbx.StartEngine()
	after := watchCaller(t, out, 10*time.Second)

	must(t, in.Reject(ctx, 603))
	again, err := operator.WaitCall(ctx)
	must(t, err)
	until := watchCaller(t, out, 0)
	t.Logf("the caller's side: before the restart %s; from the restart %s; until the next line rang %s", before, after, until)
	for _, w := range []callerWindow{before, after, until} {
		if w.answered || w.ended || w.packets != before.packets {
			t.Errorf("the caller's side changed: before the restart %s; from the restart %s; until the next line rang %s", before, after, until)
			break
		}
	}
	must(t, again.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, operator.Tone()))
	var via []carriersim.Trunk
	for _, r := range waitRecords(t, pbx, placedCalls(2, "112")) {
		if r.Source == "pbx" && r.Number == "112" {
			via = append(via, r.Trunk)
		}
	}
	if len(via) != 2 || via[0] != carriersim.Address || via[1] != carriersim.Registration {
		t.Errorf("the emergency service got the call over %v, want the address line, then the registration line", via)
	}
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if !rec.Emergency || rec.TrunkID != calls.TrunkRegistration || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record: emergency %v, line %q, %s; want the registration line, answered", rec.Emergency, rec.TrunkID, rec.Outcome)
	}
	pbx.AssertIdle(ctx)
}

// callerWindow is what a calling phone carried over a time: whether the
// call was answered or ended, and how many RTP packets it had received
// by the end.
type callerWindow struct {
	took             time.Duration
	answered, ended  bool
	packets, samples int
}

func (w callerWindow) String() string {
	return fmt.Sprintf("%s: answered %v, ended %v, %d RTP packets received", w.took.Round(100*time.Millisecond), w.answered, w.ended, w.packets)
}

// watchCaller samples a calling phone every 100 ms for d (once for 0).
func watchCaller(t *testing.T, out *phonefarm.Call, d time.Duration) callerWindow {
	t.Helper()
	start := time.Now()
	var w callerWindow
	for {
		switch out.State() {
		case phonefarm.Established:
			w.answered = true
		case phonefarm.Ended:
			w.ended = true
		}
		w.packets = out.Stats().PacketsReceived
		if time.Since(start) >= d {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.took = time.Since(start)
	return w
}
