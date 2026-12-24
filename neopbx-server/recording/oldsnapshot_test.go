package recording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A server may stop between a write to the database and the call's snapshot
// in Asterisk, which goes out after the step. What was saved counts then:
// whatever the people on the call were told holds after the restart (#2878).

// dying is an Asterisk that no longer gets the stops of a server that dies.
type dying struct {
	asterisk.Port
	dead atomic.Bool
	// silent: a stop is not even answered.
	silent atomic.Bool
}

func (d *dying) install(cfg *engine.Config) { d.Port, cfg.Asterisk = cfg.Asterisk, d }

func (d *dying) StopRecording(ctx context.Context, name string) error {
	if d.silent.Load() {
		<-ctx.Done()
		return ctx.Err()
	}
	if d.dead.Load() {
		return asterisk.NewError("stop recording", asterisk.ErrUnavailable, "the server is gone")
	}
	return d.Port.StopRecording(ctx, name)
}

func (d *dying) Hangup(ctx context.Context, id asterisk.ChannelID, cause asterisk.Cause) error {
	if d.dead.Load() && strings.HasPrefix(string(id), NamePrefix) {
		return nil
	}
	return d.Port.Hangup(ctx, id, cause)
}

// snapshots reads the adoption snapshots of the application's channels.
func (h *harness) snapshots() map[string]string {
	h.t.Helper()
	app, err := h.ast.Application(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	out := map[string]string{}
	for _, id := range app.Channels {
		if v, _ := h.ast.GlobalVariable(h.t.Context(), engine.SnapshotVar(id)); v != "" {
			out[engine.SnapshotVar(id)] = v
		}
	}
	return out
}

// restartWith restarts the server with older snapshots in Asterisk.
func (h *harness) restartWith(old map[string]string) {
	h.t.Helper()
	h.stop()
	<-h.done
	for name, v := range old {
		if err := h.ast.SetGlobalVariable(h.t.Context(), name, v); err != nil {
			h.t.Fatal(err)
		}
	}
	h.startWith(h.newService())
}

func (h *harness) control(action string) {
	h.t.Helper()
	if _, err := h.svc.Control(h.t.Context(), h.eng.WithCall, "c1", action, "1", 0); err != nil {
		h.t.Fatal(action, err)
	}
}

// stopUnheard asks for a stop that a dying server does not get to Asterisk.
func (h *harness) stopUnheard() {
	h.t.Helper()
	if _, err := h.svc.Control(h.t.Context(), h.eng.WithCall, "c1", ActionStop, "1", 0); !errors.Is(err, ErrStopFailed) {
		h.t.Fatal(err)
	}
}

func (h *harness) live(id string, stereo bool) bool {
	h.t.Helper()
	tracks := []string{NamePrefix + id + "-m"}
	if stereo {
		tracks = []string{NamePrefix + id + "-1", NamePrefix + id + "-2"}
	}
	return h.svc.anyLive(h.t.Context(), tracks)
}

func (h *harness) callUp() (caller *fake.Phone) {
	h.t.Helper()
	a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	return a1
}

func TestARecordingWhoseStopIsSavedIsNotTakenOver(t *testing.T) {
	for _, c := range []struct {
		name    string
		stereo  bool
		journal bool // the journal says why it ended
	}{{"mixed", false, true}, {"stereo", true, true}, {"the journal was not saved", false, false}} {
		t.Run(c.name, func(t *testing.T) {
			rule := serverRule(ModeAlways)
			port := &dying{}
			h := newEngineHarness(t, []Rule{rule}, port.install, func(s *Settings) { s.Stereo = c.stereo })
			a1 := h.callUp()
			h.advance(6 * time.Second)
			id := h.recordings()[0].ID
			old := h.snapshots()
			if c.journal {
				port.dead.Store(true)
				h.stopUnheard()
				h.settle()
				port.dead.Store(false)
			} else if _, err := writeEnd(t.Context(), h.db, ended{ID: id, At: h.clk.Now(), LimitMS: 3000}); err != nil {
				t.Fatal(err)
			}
			if !h.live(id, c.stereo) {
				t.Fatal("Asterisk does not record any more before the restart")
			}
			h.restartWith(old)
			h.advance(2 * time.Second)
			if h.live(id, c.stereo) {
				t.Error("Asterisk still records after the restart")
			}
			st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1")
			if err != nil || st.Recording {
				t.Errorf("after the restart: %+v %v", st, err)
			}
			h.advance(30 * time.Second)
			if !h.svc.recover(t.Context()) {
				t.Fatal("not done")
			}
			rows := h.recordings()
			if len(rows) != 1 || rows[0].State != StateReady || rows[0].DurationMS > 6000 {
				t.Errorf("rows %+v; want one that ends at the stop", rows)
			}
			a1.HangUp()
			h.advance(5 * time.Second)
			h.assertClean()
		})
	}
}

// The parties changed right before the server died: the next one records the
// new ones as the old one would have, after they heard the notice.
func TestWhoeverIsOnTheCallAfterAChangeHearsTheNoticeAcrossARestart(t *testing.T) {
	port := &dying{}
	rule := serverRule(ModeAlways, func(r *Rule) { r.Announcement = AnnounceNotice })
	h := newEngineHarness(t, []Rule{rule}, port.install, func(s *Settings) { s.Stereo = false })
	a1 := h.callUp()
	h.advance(10 * time.Second)
	id := h.recordings()[0].ID
	old := h.snapshots()
	port.dead.Store(true)
	if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
		c.Companion(CompanionName).(*recorder).endSpan(c, "parties_changed")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	port.dead.Store(false)
	notices := h.ast.Count("play")
	h.restartWith(old)
	h.advance(10 * time.Second)
	if h.live(id, false) {
		t.Error("the recording of the parties before goes on")
	}
	if n := h.ast.Count("play"); n != notices+1 {
		t.Errorf("%d notices after the restart, want one", n-notices)
	}
	if rows := h.recordings(); len(rows) != 2 || rows[0].State != StateRecording {
		t.Errorf("rows %+v; want a second recording that runs", rows)
	}
	a1.HangUp()
	h.advance(5 * time.Second)
	h.assertClean()
}

func TestAPauseHoldsWithAnOlderSnapshot(t *testing.T) {
	for _, stereo := range []bool{false, true} {
		rule := serverRule(ModeAlways)
		h := newHarness(t, []Rule{rule}, func(s *Settings) { s.Stereo = stereo })
		a1 := h.callUp()
		h.advance(5 * time.Second)
		old := h.snapshots()
		h.control(ActionPause)
		h.restartWith(old)
		h.advance(5 * time.Second)
		st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1")
		if err != nil || !st.Recording || !st.Paused {
			t.Fatalf("stereo %v: after the restart %+v %v, want paused", stereo, st, err)
		}
		// Somebody resumes; the next server has the snapshot from the pause
		old = h.snapshots()
		h.control(ActionResume)
		h.restartWith(old)
		st, err = h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1")
		if err != nil || !st.Recording || st.Paused {
			t.Fatalf("stereo %v: after the resume and a restart %+v %v, want it to go on", stereo, st, err)
		}
		h.advance(5 * time.Second)
		a1.HangUp()
		h.advance(5 * time.Second)
		rows := h.recordings()
		if len(rows) != 1 || rows[0].State != StateReady || rows[0].PausedMS < 4000 || rows[0].PausedMS > 6000 {
			t.Fatalf("stereo %v: rows %+v, want one with five seconds of pause", stereo, rows)
		}
		_, pcm := h.file(rows[0])
		n := len(pcm)
		if stereo {
			n /= 2
		}
		if !loud(pcm[len(pcm)-len(pcm)/10:]) || n == 0 {
			t.Errorf("stereo %v: nothing is heard after the resume", stereo)
		}
		h.assertClean()
	}
}

// An objection holds: nobody hears the notice again, and nothing is recorded.
func TestAnObjectionHoldsWithAnOlderSnapshot(t *testing.T) {
	rule := serverRule(ModeAlways, func(r *Rule) { r.Announcement, r.ObjectionKey = AnnounceNoticeKey, "5" })
	h := newHarness(t, []Rule{rule}, func(s *Settings) { s.Stereo = false })
	a1 := h.callUp()
	h.advance(2 * time.Second)
	old := h.snapshots()
	a1.SendDTMF("5")
	h.settle()
	if segs := h.segments("c1", "recording"); len(segs) != 1 || segs[0].Result != "objected" {
		t.Fatalf("segments %+v", segs)
	}
	notices := h.ast.Count("play")
	h.restartWith(old)
	h.advance(15 * time.Second)
	if n := h.ast.Count("play"); n != notices {
		t.Errorf("%d prompts after the restart, want no second notice", n-notices)
	}
	if h.ast.Did("record npr-") || len(h.recordings()) != 0 {
		t.Errorf("the call is recorded after an objection: %+v", h.recordings())
	}
	a1.HangUp()
	h.advance(5 * time.Second)
	h.assertClean()
}

// A recording that began after the last snapshot is not left to itself: the
// new server stops it and records on, so a later stop ends all of it.
func TestARecordingTheSnapshotDoesNotNameIsStopped(t *testing.T) {
	for _, stereo := range []bool{false, true} {
		rule := serverRule(ModeOnDemand)
		h := newHarness(t, []Rule{rule}, func(s *Settings) { s.Stereo = stereo })
		a1 := h.callUp()
		h.advance(3 * time.Second)
		old := h.snapshots()
		h.control(ActionStart)
		h.advance(5 * time.Second)
		first := h.recordings()[0].ID
		h.restartWith(old)
		h.advance(5 * time.Second)
		if h.live(first, stereo) {
			t.Errorf("stereo %v: the recording nobody can stop goes on", stereo)
		}
		h.control(ActionStop)
		h.advance(time.Second)
		for _, r := range h.recordings() {
			if h.live(r.ID, stereo) {
				t.Errorf("stereo %v: %s goes on after the stop", stereo, r.ID)
			}
		}
		h.advance(5 * time.Second)
		if rows := h.recordings(); len(rows) != 2 || rows[0].State != StateReady || rows[1].State != StateReady {
			t.Errorf("stereo %v: rows %+v, want both parts", stereo, rows)
		}
		a1.HangUp()
		h.advance(5 * time.Second)
		h.assertClean()
	}
}

// savedFirst is a journal that queues, as the server's does, and an Asterisk
// that looks what the database has of the call when a prompt plays.
type savedFirst struct {
	*engine.MemoryJournal
	stored  *engine.MemoryJournal
	last    engine.CallRecord
	flushes int
}

func (j *savedFirst) Save(ctx context.Context, rec engine.CallRecord) error {
	j.last = rec
	return j.MemoryJournal.Save(ctx, rec)
}

func (j *savedFirst) Flush(ctx context.Context) error {
	j.flushes++
	return j.stored.Save(ctx, j.last)
}

type prompted struct {
	asterisk.Port
	play func(media string)
	// refuses: Asterisk does not take the word of a call.
	refuses bool
	// refusesSpans: nor what it should keep of a recording.
	refusesSpans bool
}

func (p *prompted) SetGlobalVariable(ctx context.Context, name, value string) error {
	if p.refuses && strings.HasPrefix(name, wordPrefix) || p.refusesSpans && strings.HasPrefix(name, spanPrefix) {
		return errors.New("refused")
	}
	return p.Port.SetGlobalVariable(ctx, name, value)
}

func (p *prompted) Play(ctx context.Context, req asterisk.PlayRequest) error {
	p.play(strings.Join(req.Media, ","))
	return p.Port.Play(ctx, req)
}

// Nobody hears that the recording is paused, goes on or will not be before
// Asterisk has the word of it, for which no call waits for the database. Only
// when Asterisk does not take it the database has it first (#2878).
func TestWhatTheCallHearsAboutItsRecordingIsStoredFirst(t *testing.T) {
	for _, refuses := range []bool{false, true} {
		j := &savedFirst{stored: engine.NewMemoryJournal()}
		port := &prompted{refuses: refuses}
		heard := map[string]string{}
		port.play = func(media string) {
			if v, _ := port.Port.GlobalVariable(t.Context(), wordPrefix+"c1"); v != "" {
				var w word
				if err := json.Unmarshal([]byte(v), &w); err != nil {
					t.Error(err)
				}
				heard[media] = fmt.Sprintf("paused %v objected %v", !w.PausedAt.IsZero(), w.Objected)
			} else if rec, _ := j.stored.Get("c1"); len(rec.Segments) > 0 {
				last := rec.Segments[len(rec.Segments)-1]
				heard[media] = fmt.Sprintf("paused %v objected %v", last.Kind == "recording_paused" && last.Result == "", last.Result == "objected")
			}
		}
		rule := serverRule(ModeAlways, func(r *Rule) { r.Announcement, r.ObjectionKey = AnnounceNoticeKey, "5" })
		h := newEngineHarness(t, []Rule{rule}, func(cfg *engine.Config) {
			j.MemoryJournal, cfg.Journal = cfg.Journal.(*engine.MemoryJournal), j
			port.Port, cfg.Asterisk = cfg.Asterisk, port
		}, func(s *Settings) { s.Stereo = false })
		a1 := h.callUp()
		h.advance(10 * time.Second)
		h.control(ActionPause)
		h.advance(5 * time.Second)
		h.control(ActionResume)
		h.advance(5 * time.Second)
		a1.HangUp()
		h.advance(5 * time.Second)
		h.ids = 0
		a1.Dial("202")
		h.advance(2 * time.Second)
		a1.SendDTMF("5")
		h.advance(2 * time.Second)
		for media, want := range map[string]string{"sound:recording.paused": "paused true objected false",
			"sound:recording.resumed": "paused false objected false", "sound:recording.objected": "paused false objected true"} {
			if got, ok := heard[media]; !ok || got != want {
				t.Errorf("refused %v: %s played with %q stored, want %q", refuses, media, got, want)
			}
		}
		if !refuses && j.flushes > 0 {
			t.Errorf("the call waited %d times for the database", j.flushes)
		}
		a1.HangUp()
		h.advance(5 * time.Second)
		if v, _ := port.Port.GlobalVariable(t.Context(), wordPrefix+"c1"); v != "" {
			t.Errorf("left in Asterisk after the call: %s", v)
		}
	}
}

// standing is a journal whose database stands still: it takes nothing.
type standing struct {
	*engine.MemoryJournal
	still bool
}

func (j *standing) Save(ctx context.Context, rec engine.CallRecord) error {
	if j.still {
		return nil
	}
	return j.MemoryJournal.Save(ctx, rec)
}

// The server dies while its database stands still, so neither the journal nor
// the recording's row has what somebody asked for, with the snapshot from before
// it or from after it. The next one never records on.
func TestWhatWasAskedHoldsWhileTheDatabaseStandsStill(t *testing.T) {
	for _, c := range []struct {
		name, action string
		before       []string // done and saved before
		old          bool     // the snapshot is from before it
	}{
		{"a pause", ActionPause, nil, false},
		{"a pause, older snapshot", ActionPause, nil, true},
		{"a second pause", ActionPause, []string{ActionPause, ActionResume}, false},
		{"a second pause, older snapshot", ActionPause, []string{ActionPause, ActionResume}, true},
		{"a stop", ActionStop, nil, false},
		{"a stop, older snapshot", ActionStop, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := &standing{}
			port := &dying{}
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(cfg *engine.Config) {
				j.MemoryJournal, cfg.Journal = cfg.Journal.(*engine.MemoryJournal), j
				port.install(cfg)
			}, func(s *Settings) { s.Stereo = false })
			a1 := h.callUp()
			h.advance(4 * time.Second)
			for _, action := range c.before {
				h.control(action)
				h.advance(2 * time.Second)
			}
			id, snapshots := h.recordings()[0].ID, h.snapshots()
			j.still = true
			at := h.clk.Now()
			port.dead.Store(c.action == ActionStop)
			if c.action == ActionStop {
				h.stopUnheard()
			} else {
				h.control(c.action)
			}
			h.settle()
			if !c.old {
				snapshots = h.snapshots()
			}
			if c.action == ActionStop {
				// The row does not have the stop either
				if _, err := h.db.Exec(t.Context(), `UPDATE recordings SET state = ?, ended_at = NULL, limit_ms = 0 WHERE id = ?`, StateRecording, id); err != nil {
					t.Fatal(err)
				}
			}
			port.dead.Store(false)
			h.advance(3 * time.Second)
			j.still = false
			h.restartWith(snapshots)
			h.advance(6 * time.Second)
			st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1")
			if err != nil || st.Recording && !st.Paused || (c.action == ActionPause) != st.Paused {
				t.Errorf("after the restart: %+v %v", st, err)
			}
			if c.action == ActionStop && h.live(id, false) {
				t.Error("Asterisk still records")
			}
			a1.HangUp()
			h.advance(20 * time.Second)
			rows := h.recordings()
			if len(rows) != 1 || rows[0].State != StateReady {
				t.Fatalf("rows %+v", rows)
			}
			_, pcm := h.file(rows[0])
			from := int(at.Sub(rows[0].StartedAt.Time).Milliseconds()) * 8
			if !loud(pcm[:from/2]) {
				t.Error("nothing is heard before it")
			}
			if len(pcm) > from+800 && loud(pcm[from+800:]) {
				t.Error("what was said after it is in the file")
			}
			h.assertClean()
		})
	}
}

// The server dies right after a door's code went out: the next one stays silent
// until the tones are over, whatever the snapshot says.
func TestARestartWhileADoorsCodeGoesOutStaysSilentUntilItIsOver(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	a1 := h.callUp()
	h.advance(4 * time.Second)
	old := h.snapshots()
	if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
		c.Companion(CompanionName).(*recorder).SecretTones(c, true)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.restartWith(old)
	h.advance(8 * time.Second)
	a1.HangUp()
	h.advance(5 * time.Second)
	_, pcm := h.file(h.recordings()[0])
	const second = 8000
	if !loud(pcm[:2*second]) || loud(pcm[3*second+800:7*second-800]) || !loud(pcm[8*second:]) {
		t.Errorf("sound before the code %v, while it goes out %v, after it %v", loud(pcm[:2*second]), loud(pcm[3*second+800:7*second-800]), loud(pcm[8*second:]))
	}
	h.assertClean()
}

// restartRoomWith restarts the server with older snapshots in Asterisk.
func (w *roomWorld) restartRoomWith(old map[string]string) {
	w.t.Helper()
	w.restartWith(old)
	w.svc.SetRooms(func() { w.eng.ConferencesChanged() })
	w.advance(10 * time.Second)
}

// A moderator's stop and a person's objection hold in a room too: its rule,
// which records it always, does not start again.
func TestARoomThatWasStoppedStaysSoWithAnOlderSnapshot(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice), serverRule(ModeOnDemand))
	w.svc.rulesV.Store(&[]Rule{func() Rule { r := roomRule(ModeAlways, AnnounceNotice); r.AllowControl = true; return r }()})
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(8 * time.Second)
	w.wantRecorded(true, "before the stop")
	old := w.snapshots()
	if err := w.control(ActionStop); err != nil {
		t.Fatal(err)
	}
	notices := w.said("recording.notice")
	w.restartRoomWith(old)
	w.wantRecorded(false, "after the restart")
	if n := w.said("recording.notice"); n != notices {
		t.Errorf("%d notices after the restart", n-notices)
	}
}

func TestAnObjectionInARoomHoldsWithAnOlderSnapshot(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNoticeKey))
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(2 * time.Second)
	old := w.snapshots()
	w.a.SendDTMF(DefaultObjectionKey)
	w.settle()
	notices := w.said("recording.notice")
	w.restartRoomWith(old)
	w.wantRecorded(false, "after the restart")
	if n := w.said("recording.notice"); n != notices {
		t.Errorf("%d notices after the restart", n-notices)
	}
}

// A pause while a door's code goes out is a pause: Asterisk unmutes a recording
// that is muted twice.
func TestAPauseWhileADoorsCodeGoesOutIsSilent(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	a1 := h.callUp()
	h.advance(4 * time.Second)
	secret := func(on bool) {
		t.Helper()
		if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
			c.Companion(CompanionName).(*recorder).SecretTones(c, on)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	secret(true)
	h.advance(time.Second)
	h.control(ActionPause)
	h.advance(time.Second)
	secret(false)
	h.advance(4 * time.Second)
	a1.HangUp()
	h.advance(5 * time.Second)
	_, pcm := h.file(h.recordings()[0])
	const second = 8000
	if !loud(pcm[:second]) || loud(pcm[3*second+800:]) {
		t.Errorf("sound at the start %v, after the code and the pause began %v", loud(pcm[:second]), loud(pcm[3*second+800:]))
	}
	h.assertClean()
}
