//go:build calls

package calls_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// refuses makes the database take nothing about recordings until the returned
// function is called.
func (s *recordingSvc) refuses(t *testing.T) (accept func()) {
	t.Helper()
	triggers := map[string]string{"no_insert": "INSERT ON recordings", "no_update": "UPDATE ON recordings", "no_config": "UPDATE ON server_config", "no_first": "INSERT ON server_config"}
	for name, on := range triggers {
		_, err := s.db.Exec(context.Background(), `CREATE TRIGGER `+name+` BEFORE `+on+` BEGIN SELECT RAISE(ABORT, 'no'); END`)
		must(t, err)
	}
	return func() {
		for name := range triggers {
			_, err := s.db.Exec(context.Background(), `DROP TRIGGER `+name)
			must(t, err)
		}
	}
}

// The disk of the database stalls while a call is recorded from its start to a
// stop. The engine, and with it every other call, goes on meanwhile. The server
// dies with nothing written, and the next one still ends the file at the stop
// (#2897).
func TestAStalledDiskHoldsNoCallAndLosesNoStop(t *testing.T) {
	t.Parallel()
	setup, svc := recordingRestartSetup(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways, AllowControl: true}},
		func(s *recording.Settings) { s.Stereo = false })
	var dead atomic.Bool
	run := setup.RunInEngine
	setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		cfg.Asterisk = dyingPort{cfg.Asterisk, &dead}
		return run(cfg)
	}
	pbx := calls.Start(t, setup)
	pbx.WaitRegistered()
	ctx, done := context.WithTimeout(context.Background(), 2*time.Minute)
	defer done()
	release := make(chan struct{})
	restore := svc().db.SetQueryHook(func(_ context.Context, q string) {
		if strings.HasPrefix(q, "INSERT INTO recordings ") || strings.HasPrefix(q, "UPDATE recordings ") {
			<-release
		}
	})
	accept := svc().refuses(t)
	var longest atomic.Int64
	probe, stopProbe := context.WithCancel(ctx)
	probed := make(chan struct{})
	go func(e *engine.Engine) {
		defer close(probed)
		for probe.Err() == nil {
			from := time.Now()
			if e.Sync(probe) == nil {
				longest.Store(max(longest.Load(), int64(time.Since(from))))
			}
			time.Sleep(20 * time.Millisecond)
		}
	}(pbx.Engine())

	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	waitSegment(t, pbx, "recording")
	talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 4*time.Second)
	dead.Store(true)
	act, cancel := context.WithTimeout(ctx, 2*time.Second)
	if _, err := svc().Control(act, pbx.Engine().WithCall, "c1", recording.ActionStop, "", 7); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	cancel()
	stopProbe()
	<-probed
	if d := time.Duration(longest.Load()); d > time.Second {
		t.Errorf("every call waited %v for the database", d)
	}
	pbx.StopEngine()
	close(release)
	time.Sleep(time.Second)
	restore()
	accept()
	dead.Store(false)
	if rows, _, err := recording.List(ctx, svc().db, recording.Filter{Scope: "1=1", Limit: 10}); err != nil || len(rows) != 0 {
		t.Fatalf("the entry was written: %+v %v", rows, err)
	}
	pbx.StartEngine()
	talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 5*time.Second)
	if st, err := svc().CallState(ctx, pbx.Engine().WithCall, "c1", ""); err != nil || st.Recording {
		t.Errorf("after the restart: %+v %v", st, err)
	}
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	r := waitReady(t, svc(), "c1")
	if r.DurationMS < 3000 || r.DurationMS > 6500 || r.Reason != recording.ReasonRule {
		t.Errorf("the recording lasts %d ms (%s), want the four seconds before the stop", r.DurationMS, r.Reason)
	}
	if ch := channels(t, svc(), r)[0]; !anyHeard(ch, a1.Tone()) || !anyHeard(ch, b1.Tone()) {
		t.Error("the file does not hold both")
	}
	pbx.AssertIdle(ctx)
}

// Bob transfers a recorded call to the emergency number of the fake provider
// while the database takes no end of a recording. Alice hears the emergency
// service as soon as it answers, and nothing of that is in the recording, which
// gets its end once the database is back (#2927).
func TestATransferToAnEmergencyNumberDoesNotWaitForTheDatabase(t *testing.T) {
	t.Parallel()
	setup, svc := recordingRestartSetup(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways, AllowControl: true}},
		func(s *recording.Settings) { s.Stereo = false })
	pbx := calls.Start(t, setup)
	pbx.WaitRegistered()
	ctx, done := context.WithTimeout(context.Background(), 2*time.Minute)
	defer done()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	waitSegment(t, pbx, "recording")
	talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 4*time.Second)
	held, release := make(chan struct{}, 10), make(chan struct{})
	restore := svc().db.SetQueryHook(func(_ context.Context, q string) {
		if strings.HasPrefix(q, "UPDATE recordings SET ended_at") {
			held <- struct{}{}
			<-release
		}
	})
	defer restore()
	asked := time.Now()
	must(t, in.Transfer(ctx, "112"))
	must(t, out.Hears(ctx, carriersim.EmergencyTone))
	waited := time.Since(asked)
	t.Logf("the emergency service is heard %v after the transfer", waited)
	if waited > 1500*time.Millisecond {
		t.Errorf("the emergency service is heard only %v after the transfer", waited)
	}
	select {
	case <-held:
	case <-ctx.Done():
		t.Fatal("the end was not written")
	}
	time.Sleep(3 * time.Second)
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	close(release)
	must(t, out.Hangup(ctx))
	r := waitReady(t, svc(), "c1")
	if r.DurationMS < 3000 || r.DurationMS > 6500 {
		t.Errorf("the recording lasts %d ms, want the four seconds before the transfer", r.DurationMS)
	}
	if ch := channels(t, svc(), r)[0]; !anyHeard(ch, a1.Tone()) || !anyHeard(ch, b1.Tone()) || anyHeard(ch, carriersim.EmergencyTone) {
		t.Error("the file must hold both and nothing of the emergency call")
	}
	if rows, _, err := recording.List(ctx, svc().db, recording.Filter{Scope: "1=1", Limit: 10}); err != nil || len(rows) != 1 {
		t.Errorf("%d recordings, want the one before the transfer (%v)", len(rows), err)
	}
	pbx.AssertIdle(ctx)
}

// spoken shows where a file holds one of the tones, a mark for each 100 ms.
func spoken(samples []int16, freqs ...float64) string {
	var b strings.Builder
	for i := 0; i+800 <= len(samples); i += 800 {
		mark := byte('.')
		for _, f := range freqs {
			if anyHeard(samples[i:i+800], f) {
				mark = '#'
			}
		}
		b.WriteByte(mark)
	}
	return b.String()
}

// noUnmute is an Asterisk that lets no recording be heard again.
type noUnmute struct{ asterisk.Recordings }

func (noUnmute) UnmuteRecording(context.Context, string) error { return errors.New("refused") }

// Alice resumes a paused recording and Asterisk does not carry it out: she is
// told, the recording stops, and the file ends there with nothing of the pause
// or of what they say after it (#2899).
func TestARecordingThatCannotGoOnStops(t *testing.T) {
	t.Parallel()
	for _, stereo := range []bool{false, true} {
		t.Run(map[bool]string{false: "mixed", true: "stereo"}[stereo], func(t *testing.T) {
			t.Parallel()
			pbx, svc := recordingPBX(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways, AllowControl: true}},
				func(s *recording.Settings) { s.Stereo = stereo })
			ctx := pbx.Context()
			a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
			out, err := a1.Dial(ctx, "202")
			must(t, err)
			in, err := b1.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			waitSegment(t, pbx, "recording")
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 3*time.Second)
			if _, err := svc.Control(ctx, pbx.Engine().WithCall, "c1", recording.ActionPause, "1", 0); err != nil {
				t.Fatal(err)
			}
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 2*time.Second)
			svc.SetPort(noUnmute{pbx.ARI()})
			if _, err := svc.Control(ctx, pbx.Engine().WithCall, "c1", recording.ActionResume, "1", 0); !errors.Is(err, recording.ErrResumeFailed) {
				t.Errorf("the resume answered %v", err)
			}
			svc.SetPort(pbx.ARI())
			if st, err := svc.CallState(ctx, pbx.Engine().WithCall, "c1", "1"); err != nil || st.Recording || st.Paused {
				t.Errorf("the state is %+v %v", st, err)
			}
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 3*time.Second)
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			r := waitReady(t, svc, "c1")
			if r.DurationMS < 4000 || r.DurationMS > 7500 || r.PausedMS < 1500 {
				t.Errorf("%d ms with %d ms paused, want five seconds, the last two a pause", r.DurationMS, r.PausedMS)
			}
			if len(r.Pauses) != 1 {
				t.Fatalf("the entry has the pauses %+v, want one", r.Pauses)
			}
			for i, s := range channels(t, svc, r) {
				// All of the file from the pause on, so a file that is shorter
				// than the call shows nothing of before it here
				pause := min(len(s), int(r.Pauses[0].FromMS)*8+800)
				if anyHeard(s[pause:], a1.Tone()) || anyHeard(s[pause:], b1.Tone()) {
					t.Errorf("channel %d holds what was said during the pause: speech at %s, the pause began at %d ms",
						i, spoken(s, a1.Tone(), b1.Tone()), r.Pauses[0].FromMS)
				}
				if len(s)-pause < 4000 {
					t.Errorf("channel %d ends %d ms after the pause began, want its silence", i, (len(s)-pause)/8)
				}
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// Carol has the room on hold while the notice plays to her at the door, and the
// database takes nothing of the room's recording from its start on. She comes
// back and speaks while the server is down, and everybody leaves before it is
// back: no file holds her (#2896).
func TestNothingOfCarolIsKeptWhenNothingCouldBeSaved(t *testing.T) {
	t.Parallel()
	r := openRecordedRoom(t)
	ctx := r.ctx
	accept := r.svc().refuses(t)
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))
	c1 := r.pbx.Phone("c1")
	carol, err := c1.Dial(ctx, "800")
	must(t, err)
	must(t, carol.Hears(ctx, noticeTone))
	must(t, carol.Hold(ctx))
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return len(s.Members) == 3 && s.Recording.Recording }))
	time.Sleep(5 * time.Second)
	r.pbx.StopEngine()
	must(t, carol.Resume(ctx))
	must(t, r.alice.Hears(ctx, c1.Tone()))
	time.Sleep(2 * time.Second)
	for _, c := range []interface{ Hangup(context.Context) error }{carol, r.bob, r.alice} {
		must(t, c.Hangup(ctx))
	}
	accept()
	r.pbx.StartEngine()
	rows, files := r.files(1)
	if !anyHeard(files[0], r.a1.Tone()) || !anyHeard(files[0], r.b1.Tone()) || anyHeard(files[0], c1.Tone()) {
		t.Errorf("the file must hold alice and bob, and not carol, who never heard the notice: %+v", rows)
	}
	if rows[0].Cut == nil || rows[0].Cut.Reason != recording.CutNoticeMissed || rows[0].ConferenceRoomID != "1" {
		t.Errorf("the entry says %+v", rows[0])
	}
}
