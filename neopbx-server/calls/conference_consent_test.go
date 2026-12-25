//go:build calls

package calls_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// recordedRoom is a phone system with the room 800, which is always
// recorded after a notice, and new services on each engine start, as a
// restarted server has.
type recordedRoom struct {
	t   *testing.T
	pbx *calls.PBX
	src *roomSource
	svc func() *recordingSvc
	a1  *phonefarm.Phone
	b1  *phonefarm.Phone
	// ctx is longer than the phone system's own: these conferences last.
	ctx context.Context
	// alice and bob are in the room.
	alice, bob *phonefarm.Call
}

// newRecordedRoom starts it with alice in the room and bob, who had the
// room on hold for a part of the notice, and waits for the recording.
func newRecordedRoom(t *testing.T) *recordedRoom {
	t.Helper()
	r := openRecordedRoom(t)
	r.missNotice()
	return r
}

// The room's answer to a key, a tone of its own.
const (
	answerTone = 2100
	answerFile = "/var/lib/neopbx/notice/answer"
)

// What a person hears who is left out of the room's recording.
const (
	leftOutTone = 1950
	leftOutFile = "/var/lib/neopbx/notice/left-out"
)

// openRecordedRoom starts it with alice and bob in the room, who are about
// to hear the notice.
func openRecordedRoom(t *testing.T) *recordedRoom {
	t.Helper()
	return openRecordedRoomWith(t, nil)
}

// openRecordedRoomWith does it on an Asterisk that freezes, when f is set.
func openRecordedRoomWith(t *testing.T, f *frozen, change ...func(*calls.Setup, *engine.ConferenceRoom)) *recordedRoom {
	t.Helper()
	src := &roomSource{room: engine.ConferenceRoom{ID: "1", Number: "800", Name: "Weekly call", DepartmentID: "1", Announce: engine.AnnounceNone}}
	setup, svc := recordingRestartSetup(t, nil, func(*recording.Settings) {})
	setup.Extensions = append(setup.Extensions, calls.Extension{ID: "dave", Number: "204", Name: "Dave Example", DepartmentID: "d1",
		Devices: []calls.Device{{ID: "d1"}}})
	setup.Resolve = func(n string) (engine.Destination, bool) {
		return engine.Destination{Kind: engine.DestinationConferenceRoom, ID: src.room.ID, Number: n}, n == src.room.Number
	}
	setup.Uploads[0].Files["neopbx/notice/answer.wav"] = sandbox.ToneWAV([]float64{answerTone}, 2*time.Second)
	services := setup.RunInEngine
	setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		started := services(cfg)
		s := svc()
		cfg.Conferences = &engine.Conferences{Source: src, Companion: func() engine.ConferenceCompanion { return s.Room() },
			Speak: func(_ *engine.Call, items ...engine.Say) ([]string, error) {
				if items[0].Key == "conference.muted" {
					return []string{"sound:" + answerFile}, nil
				}
				return nil, nil
			},
			OnChange: func(st engine.ConferenceState) {
				src.mu.Lock()
				src.last = st
				src.mu.Unlock()
			}}
		return started
	}
	if f != nil {
		f.install(&setup)
	}
	for _, fn := range change {
		fn(&setup, &src.room)
	}
	r := &recordedRoom{t: t, pbx: calls.Start(t, setup), src: src, svc: svc}
	if f != nil {
		f.is(r.pbx)
	}
	r.pbx.WaitRegistered()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	r.ctx = ctx
	db, now := svc().db, store.TimeValue(time.Now())
	_, err := db.Exec(ctx, `INSERT INTO conference_rooms (id, department_id, number, name, created_at, updated_at) VALUES (1, 1, '800', 'Weekly call', ?, ?)`, now, now)
	must(t, err)
	rule := recording.RuleRow{Name: "Weekly call", Enabled: true, AppliesTo: recording.AppliesConferenceRoom, TargetID: "1", Mode: recording.ModeAlways,
		Announcement: recording.AnnounceNotice}
	must(t, recording.CheckRule(ctx, db, &rule))
	_, err = recording.CreateRule(ctx, db, rule, time.Now())
	must(t, err)
	must(t, svc().Reload(ctx))

	r.a1, r.b1 = r.pbx.Phone("a1"), r.pbx.Phone("b1")
	r.alice, err = r.a1.Dial(ctx, "800")
	must(t, err)
	must(t, r.alice.WaitAnswered(ctx))
	r.bob, err = r.b1.Dial(ctx, "800")
	must(t, err)
	must(t, r.bob.WaitAnswered(ctx))
	return r
}

// missNotice has bob put the room on hold while the notice plays, and
// waits until the recording runs.
func (r *recordedRoom) missNotice() {
	r.t.Helper()
	ctx := r.ctx
	must(r.t, r.alice.Hears(ctx, noticeTone))
	must(r.t, r.bob.Hold(ctx))
	must(r.t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))
}

// files waits until n recordings are ready and answers them, oldest first.
func (r *recordedRoom) files(n int) ([]recording.Row, [][]int16) {
	r.t.Helper()
	var rows []recording.Row
	for deadline := time.Now().Add(100 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		var err error
		rows, _, err = recording.List(context.Background(), r.svc().db, recording.Filter{Scope: "1=1", Limit: 10})
		must(r.t, err)
		if len(rows) == n && !slices.ContainsFunc(rows, func(x recording.Row) bool { return x.State != recording.StateReady }) {
			break
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("want %d ready recordings: %+v", n, rows)
		}
		r.svc().Changed()
	}
	slices.SortFunc(rows, func(a, b recording.Row) int { return a.StartedAt.Compare(b.StartedAt.Time) })
	var out [][]int16
	for i, row := range rows {
		file := channels(r.t, r.svc(), row)[0]
		if anyHeard(file, noticeTone) {
			r.t.Errorf("file %d holds the notice", i+1)
		}
		out = append(out, file)
	}
	return rows, out
}

// Bob, who missed the notice, comes back and speaks while the server is
// down. The file ends before that, though alice talks on, and he is in the
// next one only after he heard the notice (#2760).
func TestWhatBobSaysWhileTheServerIsDownIsCut(t *testing.T) {
	t.Parallel()
	r := newRecordedRoom(t)
	ctx := r.ctx
	time.Sleep(8 * time.Second)
	r.pbx.StopEngine()
	must(t, r.bob.Resume(ctx))
	must(t, r.alice.Hears(ctx, r.b1.Tone()))
	time.Sleep(3 * time.Second)
	r.pbx.StartEngine()
	must(t, r.bob.Hears(ctx, noticeTone))
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))
	time.Sleep(3 * time.Second)
	must(t, r.bob.Hangup(ctx))
	must(t, r.alice.Hangup(ctx))

	rows, files := r.files(2)
	if !anyHeard(files[0], r.a1.Tone()) || anyHeard(files[0], r.b1.Tone()) {
		t.Error("the first file must hold alice and not bob, who had not heard the notice")
	}
	if ms := rows[0].DurationMS; ms < 3000 || ms > 9000 {
		t.Errorf("the first file lasts %d ms, want most of the 8 s before the server stopped and nothing after", ms)
	}
	if !anyHeard(files[1], r.b1.Tone()) {
		t.Error("the second file does not hold bob, who heard the notice")
	}
	r.pbx.AssertIdle(ctx)
}

// The same when everybody has left before the server is back: nobody hears
// a notice any more, and the file still ends before bob came back.
func TestWhatBobSaysIsCutWhenTheConferenceEndsWithoutTheServer(t *testing.T) {
	t.Parallel()
	r := newRecordedRoom(t)
	ctx := r.ctx
	time.Sleep(8 * time.Second)
	r.pbx.StopEngine()
	must(t, r.bob.Resume(ctx))
	must(t, r.alice.Hears(ctx, r.b1.Tone()))
	time.Sleep(2 * time.Second)
	must(t, r.bob.Hangup(ctx))
	must(t, r.alice.Hangup(ctx))
	r.pbx.StartEngine()

	rows, files := r.files(1)
	if !anyHeard(files[0], r.a1.Tone()) || anyHeard(files[0], r.b1.Tone()) {
		t.Error("the file must hold alice and not bob, who never heard the notice")
	}
	if ms := rows[0].DurationMS; ms < 3000 || ms > 9000 {
		t.Errorf("the file lasts %d ms, want most of the 8 s before the server stopped and nothing after", ms)
	}
}

// miss has a person put the room on hold while the notice plays, waits until the
// recording runs, and has them come back.
func (r *recordedRoom) miss(c *phonefarm.Call) {
	r.t.Helper()
	must(r.t, waitState(r.ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Announcing }))
	time.Sleep(500 * time.Millisecond)
	must(r.t, c.Hold(r.ctx))
	must(r.t, waitState(r.ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))
	time.Sleep(1500 * time.Millisecond)
	must(r.t, c.Resume(r.ctx))
}

// toldAlone waits until bob heard that the room is recorded without him, and
// checks that the others heard nothing of it (#2931).
func (r *recordedRoom) toldAlone(others ...*phonefarm.Call) {
	r.t.Helper()
	must(r.t, r.bob.Hears(r.ctx, leftOutTone))
	must(r.t, r.bob.StopsHearing(r.ctx, leftOutTone))
	for i, c := range others {
		// The last five seconds; what bob hears lasts three
		blocks, rate := c.Received()
		var heard []int16
		for _, b := range blocks {
			heard = append(heard, b.Samples...)
		}
		if len(heard) < 4*rate || anyHeard(heard, leftOutTone*8000/float64(rate)) {
			r.t.Errorf("person %d heard in %d samples what only bob was to hear", i+1, len(heard))
		}
		with := 0
		for _, b := range blocks {
			if share(b.Samples, r.b1.Tone()*8000/float64(rate)) > 0.1 {
				with++
			}
		}
		r.t.Logf("person %d heard bob in %d of the last %d blocks", i+1, with, len(blocks))
	}
}

// Bob comes back a second time without having heard the notice. The recording
// goes on without him, at once and without a notice, for the rest of the
// conference, also after he called in again. Alice goes on hearing him. What a
// muted person says is not in it either, and it keeps its time line (#2895).
func TestWhoeverKeepsMissingTheNoticeIsInNoFile(t *testing.T) {
	t.Parallel()
	r := newRecordedRoom(t)
	ctx := r.ctx
	time.Sleep(2 * time.Second)
	must(t, r.bob.Resume(ctx))
	r.miss(r.bob)
	leftOut := func(s engine.ConferenceState) bool {
		return s.Recording.Recording && !s.Recording.Announcing && len(s.Recording.LeftOut) == 1
	}
	must(t, waitState(ctx, r.src, leftOut))
	began := time.Now()
	r.toldAlone(r.alice)
	must(t, r.alice.HearsOnly(ctx, r.b1.Tone()))
	time.Sleep(3 * time.Second)
	c1 := r.pbx.Phone("c1")
	carol, err := c1.Dial(ctx, "800")
	must(t, err)
	must(t, carol.Hears(ctx, noticeTone))
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return len(s.Members) == 3 && s.Recording.Recording }))
	must(t, r.bob.Hangup(ctx))
	for _, m := range r.src.state().Members {
		if m.Party.Extension == "203" {
			must(t, r.pbx.Engine().ConferenceMute(ctx, "1", m.CallID, true))
		}
	}
	muted := time.Since(began)
	time.Sleep(3 * time.Second)
	r.bob, err = r.b1.Dial(ctx, "800")
	must(t, err)
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return len(s.Members) == 3 && leftOut(s) }))
	r.toldAlone(r.alice, carol) // again in his next call
	must(t, r.alice.Hears(ctx, r.b1.Tone()))
	time.Sleep(3 * time.Second)
	lasted := time.Since(began)
	must(t, carol.Hangup(ctx))
	must(t, r.bob.Hangup(ctx))
	must(t, r.alice.Hangup(ctx))

	rows, files := r.files(3)
	for i, file := range files {
		if !anyHeard(file, r.a1.Tone()) || anyHeard(file, r.b1.Tone()) || anyHeard(file, leftOutTone) {
			t.Errorf("file %d must hold alice and not bob, who never heard the whole notice, nor what he was told", i+1)
		}
		if cut := rows[i].Cut; (cut != nil) != (i == 2) || cut != nil && cut.Reason != recording.CutLeftOut {
			t.Errorf("file %d says %+v; only the third leaves somebody out", i+1, cut)
		}
	}
	tail := files[2][min(len(files[2]), int(muted.Seconds()*8000)+8000):]
	if len(tail) < 16000 || anyHeard(tail, c1.Tone()) || !anyHeard(tail, r.a1.Tone()) {
		t.Errorf("%d samples after carol was muted: carol is in them, or alice is not", len(tail))
	}
	if d := time.Duration(rows[2].DurationMS)*time.Millisecond - lasted; d < -2*time.Second || d > 2*time.Second {
		t.Errorf("the file lasts %d ms, the recording %v", rows[2].DurationMS, lasted)
	}
	r.pbx.AssertIdle(ctx)
}

// The recording is held up six times, by more than one person: it ends, no
// notice plays, and nothing is recorded while they talk on. A moderator records
// again, though the room's rule lets nobody stop it. Everybody hears the notice,
// and what is said after it is in a file of its own, also of those who were left
// out before (#2795, #2895).
func TestAModeratorRecordsTheRoomAgainOnceEverybodyHeardTheNotice(t *testing.T) {
	t.Parallel()
	r := openRecordedRoom(t)
	ctx := r.ctx
	c1, d1 := r.pbx.Phone("c1"), r.pbx.Phone("d1")
	carol, err := c1.Dial(ctx, "800")
	must(t, err)
	dave, err := d1.Dial(ctx, "800")
	must(t, err)
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return len(s.Members) == 4 && s.Recording.Recording }))
	db := r.svc().db
	_, err = db.Exec(ctx, `UPDATE recording_rules SET allow_control = 1`)
	must(t, err)
	must(t, r.svc().Reload(ctx))
	for i, who := range []*phonefarm.Call{r.bob, r.bob, carol, carol, dave, r.alice} {
		if i%2 == 0 {
			// The recording goes on without whoever missed it twice, and no
			// notice plays any more
			must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording && len(s.Recording.LeftOut) == i/2 }))
			must(t, r.svc().ControlRoom(ctx, r.pbx.Engine(), "1", recording.ActionStop, "", 0))
			must(t, r.svc().ControlRoom(ctx, r.pbx.Engine(), "1", recording.ActionStart, "", 0))
		}
		r.miss(who)
	}
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Halted && !s.Recording.Recording }))
	for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
		must(t, r.alice.Hears(ctx, r.b1.Tone()))
	}
	if s := r.src.state().Recording; s.Recording || s.Announcing || len(s.LeftOut) != 2 {
		t.Errorf("the room is recorded again: %+v", s)
	}
	before, _, err := recording.List(ctx, db, recording.Filter{Scope: "1=1", Limit: 50})
	must(t, err)
	heard := make(chan error, 4)
	for _, c := range []*phonefarm.Call{r.alice, dave, r.bob, carol} {
		go func() { heard <- c.Hears(ctx, noticeTone) }()
	}
	must(t, r.svc().ControlRoom(ctx, r.pbx.Engine(), "1", recording.ActionStart, "", 0))
	if s := r.src.state().Recording; s.Recording || !s.Announcing || s.Halted {
		t.Errorf("before anybody heard the notice: %+v", s)
	}
	for range cap(heard) {
		must(t, <-heard)
	}
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))
	time.Sleep(3 * time.Second)
	for _, c := range []*phonefarm.Call{r.bob, carol, dave, r.alice} {
		must(t, c.Hangup(ctx))
	}
	rows, files := r.files(len(before) + 1)
	last := len(files) - 1
	for i, file := range files {
		if i != last && anyHeard(file, r.b1.Tone()) && rows[i].Cut != nil && rows[i].Cut.Reason == recording.CutLeftOut {
			t.Errorf("file %d leaves bob out and holds him", i+1)
		}
	}
	for _, p := range []*phonefarm.Phone{r.a1, r.b1, c1, d1} {
		in := false
		for i := 0; i+800 <= len(files[last]); i += 800 {
			in = in || share(files[last][i:i+800], p.Tone()) > 0.1 // of four alike
		}
		if !in {
			t.Errorf("the last file does not hold %s, who heard the notice", p.User())
		}
	}
	if cut := rows[last-1].Cut; cut == nil || cut.Reason != recording.CutHalted || !cut.LeftOut {
		t.Errorf("the file before says %+v, want that it was ended and leaves somebody out", cut)
	}
	r.pbx.AssertIdle(ctx)
}

// Bob mutes himself with a key while the notice plays: he is muted at once,
// hears the notice on, and hears that he is muted once it is over (#2760).
func TestAKeyDuringTheNoticeLeavesBobTheNotice(t *testing.T) {
	t.Parallel()
	r := openRecordedRoom(t)
	ctx := r.ctx
	must(t, r.alice.Hears(ctx, noticeTone))
	must(t, r.bob.SendDTMF(ctx, "1"))
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool {
		m, ok := memberOf(s, "202")
		return ok && m.Muted
	}))
	if !r.src.state().Recording.Announcing {
		t.Fatal("the notice was over before the key worked")
	}
	must(t, r.bob.Hears(ctx, noticeTone))
	must(t, r.bob.Hears(ctx, answerTone))
	if s := r.src.state().Recording; s.Announcing || !s.Recording {
		t.Errorf("the answer to the key came before the notice was over: %+v", s)
	}
	must(t, r.bob.Hangup(ctx))
	must(t, r.alice.Hangup(ctx))
	r.pbx.AssertIdle(ctx)
}

// The database takes no entry for the room's recording before the server
// stops. The next server takes the recording over (#2855): it is listed, who
// comes in hears the notice, a stop ends it, and nothing said after the stop
// is in the file.
func TestARoomsRecordingWithoutItsEntryGoesOnAcrossARestart(t *testing.T) {
	t.Parallel()
	r := openRecordedRoom(t)
	ctx := r.ctx
	db := r.svc().db
	_, err := db.Exec(ctx, `CREATE TRIGGER no_entry BEFORE INSERT ON recordings BEGIN SELECT RAISE(ABORT, 'no entry'); END`)
	must(t, err)
	_, err = db.Exec(ctx, `UPDATE recording_rules SET allow_control = 1`)
	must(t, err)
	must(t, r.svc().Reload(ctx))
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))
	time.Sleep(4 * time.Second)
	r.pbx.StopEngine()
	list := func() []recording.Row {
		rows, _, err := recording.List(ctx, db, recording.Filter{Scope: "1=1", Limit: 10})
		must(t, err)
		return rows
	}
	if rows := list(); len(rows) != 0 {
		t.Fatalf("the entry was written: %+v", rows)
	}
	_, err = db.Exec(ctx, `DROP TRIGGER no_entry`)
	must(t, err)
	r.pbx.StartEngine()
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording && len(s.Members) == 2 }))
	c1 := r.pbx.Phone("c1")
	carol, err := c1.Dial(ctx, "800")
	must(t, err)
	must(t, carol.Hears(ctx, noticeTone))
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording && len(s.Members) == 3 }))
	time.Sleep(3 * time.Second)
	rows := list()
	if len(rows) != 1 || rows[0].State != recording.StateRecording || rows[0].ConferenceRoomID != "1" {
		t.Fatalf("listed while it runs: %+v", rows)
	}
	must(t, r.svc().ControlRoom(ctx, r.pbx.Engine(), "1", recording.ActionStop, "", 0))
	stopped := time.Now()
	if s := r.src.state().Recording; s.Recording || s.Announcing {
		t.Errorf("after the stop: %+v", s)
	}
	time.Sleep(4 * time.Second)
	must(t, carol.Hangup(ctx))
	must(t, r.bob.Hangup(ctx))
	must(t, r.alice.Hangup(ctx))
	ready, files := r.files(1)
	for _, p := range []interface{ Tone() float64 }{r.a1, r.b1, c1} {
		if !anyHeard(files[0], p.Tone()) {
			t.Errorf("the file does not hold the tone of %v Hz", p.Tone())
		}
	}
	if want := stopped.Sub(ready[0].StartedAt.Time).Milliseconds(); ready[0].DurationMS < 7000 || ready[0].DurationMS > want {
		t.Errorf("the file lasts %d ms, want it to end at the stop, %d ms after its start", ready[0].DurationMS, want)
	}
	r.pbx.AssertIdle(ctx)
}
