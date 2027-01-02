//go:build calls

package calls_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// frozenStart freezes Asterisk as it is asked for its first recording: the
// request waits in its queue and is carried out once Asterisk goes on, after the
// server gave the answer up.
type frozenStart struct {
	asterisk.Port
	freeze func()
	once   *sync.Once
	asked  chan string // the recording, once its start was given up
	dead   *atomic.Bool
	// stopping is when a server began to stop a recording, in nanoseconds, for the
	// first time since it was zero
	stopping *atomic.Int64
}

// StopRecording of a server that dies does not get to Asterisk.
func (p frozenStart) StopRecording(ctx context.Context, name string) error {
	if p.dead.Load() {
		return asterisk.NewError("stop recording", asterisk.ErrUnavailable, "the server is gone")
	}
	p.stopping.CompareAndSwap(0, time.Now().UnixNano())
	return p.Port.StopRecording(ctx, name)
}

func (p frozenStart) Record(ctx context.Context, req asterisk.RecordRequest) error {
	first := false
	p.once.Do(func() { first = true })
	if !first {
		return p.Port.Record(ctx, req)
	}
	p.freeze()
	err := p.Port.Record(ctx, req)
	p.asked <- req.Name
	return err
}

// frozen is a phone system whose Asterisk freezes at the first recording.
type frozen struct {
	t     *testing.T
	pbx   *calls.PBX
	rest  *ari.Client // also while no server runs
	asked chan string
	dead  atomic.Bool

	stopping atomic.Int64
}

func (f *frozen) is(pbx *calls.PBX) { f.pbx, f.rest = pbx, pbx.ARI() }

func (f *frozen) install(setup *calls.Setup) {
	f.asked = make(chan string, 1)
	f.stopping.Store(1) // only a server that starts has time to get there
	var once sync.Once
	run := setup.RunInEngine
	setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		var done func(*engine.Engine)
		if run != nil {
			done = run(cfg)
		}
		cfg.CommandTimeout = time.Second
		cfg.Asterisk = frozenStart{cfg.Asterisk, func() {
			must(f.t, f.pbx.Sandbox.Docker.PauseContainer(context.Background(), f.pbx.Asterisk.ID))
		}, &once, f.asked, &f.dead, &f.stopping}
		return done
	}
}

func (f *frozen) goOn() {
	f.t.Helper()
	must(f.t, f.pbx.Sandbox.Docker.UnpauseContainer(context.Background(), f.pbx.Asterisk.ID))
}

// file is the size of a recording's file, -1 for none.
func (f *frozen) file(ctx context.Context, name string) int {
	f.t.Helper()
	names, err := f.rest.StoredRecordings(ctx)
	must(f.t, err)
	if !slices.Contains(names, name) {
		return -1
	}
	var b strings.Builder
	if f.rest.StoredRecording(ctx, name, &b) != nil {
		return 0
	}
	return b.Len()
}

// notRecorded watches Asterisk's folder while the people talk on: the recording
// may begin once Asterisk goes on, and is gone a moment after the server that runs
// began to stop it. A server that starts takes as long as the machine needs to get there.
func (f *frozen) notRecorded(ctx context.Context, name string) {
	f.t.Helper()
	var began, last time.Time
	size := 0
	for from := time.Now(); time.Since(from) < 8*time.Second; time.Sleep(20 * time.Millisecond) {
		if n := f.file(ctx, name); n >= 0 {
			if last = time.Now(); began.IsZero() {
				began = last
			}
			size = max(size, n)
		}
	}
	f.t.Logf("%s: its file was there for %v, %d bytes at most", name, last.Sub(began), size)
	if began.IsZero() {
		began = last
	} else if at := time.Unix(0, f.stopping.Load()); at.After(began) {
		f.t.Logf("%s: the server began to stop it %v after it was seen", name, at.Sub(began))
		began = at
	}
	if last.Sub(began) > 1500*time.Millisecond {
		f.t.Errorf("Asterisk recorded for %v although the start was given up", last.Sub(began))
	}
	if live, err := f.rest.LiveRecording(ctx, name); err != nil || live || f.file(ctx, name) >= 0 {
		f.t.Errorf("Asterisk records %v, its file is there %v: %v", live, f.file(ctx, name) >= 0, err)
	}
}

// Asterisk stands still as it is asked to record a call, longer than the server
// waits, and carries the request out afterwards. The call says that it is not
// recorded, and it is not, also when the server restarts meanwhile (#2963).
func TestACallIsNotRecordedAfterItsStartWasGivenUp(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		restart, down bool
	}{{name: "the same server"}, {"the next server", true, false}, {"it begins while no server runs", true, true}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := &frozen{t: t}
			setup, svc := recordingRestartSetup(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways, AllowControl: true}},
				func(s *recording.Settings) { s.Stereo = false })
			f.install(&setup)
			f.is(calls.Start(t, setup))
			f.pbx.WaitRegistered()
			ctx, done := context.WithTimeout(context.Background(), 2*time.Minute)
			defer done()
			a1, b1 := f.pbx.Phone("a1"), f.pbx.Phone("b1")
			out, err := a1.Dial(ctx, "202")
			must(t, err)
			in, err := b1.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			name := <-f.asked
			f.dead.Store(c.restart)
			f.goOn()
			if c.restart {
				f.pbx.StopEngine()
			}
			if c.down {
				time.Sleep(3 * time.Second)
				if f.file(ctx, name) < 0 {
					t.Fatal("Asterisk did not carry the request out")
				}
			}
			if c.restart {
				f.dead.Store(false)
				f.stopping.Store(0)
				f.pbx.StartEngine()
			}
			f.notRecorded(ctx, name)
			if st, err := svc().CallState(ctx, f.pbx.Engine().WithCall, "c1", ""); err != nil || st.Recording {
				t.Errorf("the call says %+v %v", st, err)
			}
			if c.restart {
				// What a server left is listed 15 seconds after the next one starts
				time.Sleep(12 * time.Second)
			}
			talk(t, f.pbx, out, in, a1.Tone(), b1.Tone(), time.Second)
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			if rows, _, err := recording.List(ctx, svc().db, recording.Filter{Scope: "1=1", Limit: 10}); err != nil || len(rows) != 0 {
				t.Errorf("listed: %+v %v", rows, err)
			}
			if names, err := f.rest.StoredRecordings(ctx); err != nil || len(names) != 0 {
				t.Errorf("Asterisk keeps %v %v", names, err)
			}
			f.pbx.AssertIdle(ctx)
		})
	}
}

// The same for a conference: the room says that it is not recorded.
func TestARoomIsNotRecordedAfterItsStartWasGivenUp(t *testing.T) {
	t.Parallel()
	f := &frozen{t: t}
	r := openRecordedRoomWith(t, f)
	name := <-f.asked
	f.goOn()
	f.notRecorded(r.ctx, name)
	if s := r.src.state().Recording; s.Recording {
		t.Errorf("the room says %+v", s)
	}
	must(t, r.alice.Hears(r.ctx, r.b1.Tone()))
	for _, c := range []*phonefarm.Call{r.alice, r.bob} {
		must(t, c.Hangup(r.ctx))
	}
	if rows, _, err := recording.List(r.ctx, r.svc().db, recording.Filter{Scope: "1=1", Limit: 10}); err != nil || len(rows) != 0 {
		t.Errorf("listed: %+v %v", rows, err)
	}
	f.pbx.AssertIdle(r.ctx)
}

// Asterisk begins one side of a call's recording late. The call says all along
// that it is recorded, so the recording holds both.
func TestASideOfARecordingThatBeginsLateIsInTheFile(t *testing.T) {
	t.Parallel()
	f := &frozen{t: t}
	setup, svc := recordingRestartSetup(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways, AllowControl: true}},
		func(s *recording.Settings) { s.Stereo = true })
	f.install(&setup)
	f.is(calls.Start(t, setup))
	f.pbx.WaitRegistered()
	ctx, done := context.WithTimeout(context.Background(), 2*time.Minute)
	defer done()
	a1, b1 := f.pbx.Phone("a1"), f.pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	<-f.asked
	f.goOn()
	talk(t, f.pbx, out, in, a1.Tone(), b1.Tone(), 5*time.Second)
	if st, err := svc().CallState(ctx, f.pbx.Engine().WithCall, "c1", ""); err != nil || !st.Recording {
		t.Errorf("the call says %+v %v", st, err)
	}
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	ch := channels(t, svc(), waitReady(t, svc(), "c1"))
	if len(ch) != 2 || !anyHeard(ch[0], a1.Tone()) && !anyHeard(ch[1], a1.Tone()) || !anyHeard(ch[0], b1.Tone()) && !anyHeard(ch[1], b1.Tone()) {
		t.Errorf("the file of %d channels does not hold both", len(ch))
	}
	if names, err := f.rest.StoredRecordings(ctx); err != nil || len(names) != 0 {
		t.Errorf("Asterisk keeps %v %v", names, err)
	}
	f.pbx.AssertIdle(ctx)
}
