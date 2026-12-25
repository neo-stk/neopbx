package recording

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An Asterisk that writes nothing while a key is pressed makes a file that runs
// behind the clock. The server cuts it earlier: each key takes its length and a
// little more off, also one from before a restart, and none of a stereo file, or
// of an Asterisk that keeps the time (#2996).
func TestACutLeavesOutWhatKeysTookOutOfTheFile(t *testing.T) {
	const key = 140 // ms a key of 100 ms takes off
	for _, tc := range []struct {
		name        string
		old, stereo bool
		restart     bool
		keys        string
		wantLimit   int64 // ms it is cut before the stop
	}{
		{name: "it keeps the time", keys: "12345"},
		{name: "it does not", old: true, keys: "12345", wantLimit: 5 * key},
		{name: "across a restart", old: true, restart: true, keys: "12345", wantLimit: 5 * key},
		{name: "stereo", old: true, stereo: true, keys: "12345"},
		{name: "no keys", old: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = tc.stereo })
			h.oldAsterisk = tc.old
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			h.advance(3 * time.Second)
			caller.SendDTMF(tc.keys)
			h.advance(3 * time.Second)
			if tc.restart {
				h.restart()
			}
			h.advance(5 * time.Second)
			h.control(ActionStop)
			h.advance(5 * time.Second)
			rows := h.recordings()
			if len(rows) != 1 || rows[0].DurationMS != 10000-tc.wantLimit {
				t.Errorf("recordings %+v, want one of %d ms", rows, 10000-tc.wantLimit)
			}
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// The same for a conference somebody comes back to without having heard the
// notice. Its entry says where the file ends.
func TestAConferencesCutLeavesOutWhatKeysTookOutOfTheFile(t *testing.T) {
	for _, old := range []bool{false, true} {
		w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
		w.oldAsterisk = old
		w.a.Dial("800")
		w.c.Dial("800")
		w.advance(time.Second)
		w.c.Hold()
		w.advance(8 * time.Second)
		w.wantRecorded(true, "carol is on hold")
		w.a.SendDTMF("55555")
		w.advance(10 * time.Second)
		before := w.limitOf()
		w.down()
		w.c.Resume()
		w.clk.Advance(3 * time.Second)
		w.back()
		w.advance(5 * time.Second)
		first := w.recordings()[0]
		for _, r := range w.recordings() {
			if r.StartedAt.Before(first.StartedAt.Time) {
				first = r
			}
		}
		if first.DurationMS != before || first.Cut == nil {
			t.Fatalf("the file lasts %d ms, want the %d kept before the server stopped: %+v", first.DurationMS, before, first)
		}
		if at := first.Cut.From.Sub(first.StartedAt.Time).Milliseconds(); at != first.DurationMS {
			t.Errorf("old %v: the entry says the cut is at %d ms, the file lasts %d", old, at, first.DurationMS)
		}
		clock := before % 1000
		if old != (clock != 0) {
			t.Errorf("old %v: the kept end %d ms, want whole seconds only without a key's margin", old, before)
		}
	}
}

// What a file lacks beyond the keys the server heard comes off its cut too: a key
// that was still held, or was pressed while no server ran, and the time Asterisk
// stood still.
func TestAShortFileIsCutByWhatItLacks(t *testing.T) {
	lasts := func(seconds int) string {
		path := filepath.Join(t.TempDir(), "track.wav")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := writeWAVHeader(f, 8000, 1, int64(16000*seconds)); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(make([]byte, 16000*seconds)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	long := lasts(18)
	one := []track{{Path: long}}
	for _, tc := range []struct {
		name  string
		parts []track
		cut   fileCut
		want  int64
	}{
		{"two seconds missing", one, fileCut{LimitMS: 10000, Began: start, Over: start.Add(20 * time.Second)}, 8000},
		{"half of them heard", one, fileCut{LimitMS: 9000, Lost: time.Second, Began: start, Over: start.Add(20 * time.Second)}, 8000},
		{"nothing missing", one, fileCut{LimitMS: 10000, Began: start, Over: start.Add(18 * time.Second)}, 10000},
		{"nobody knows when it ended", one, fileCut{LimitMS: 10000, Began: start}, 10000},
		{"no cut", one, fileCut{Began: start, Over: start.Add(20 * time.Second)}, 0},
		{"more missing than was before the cut", one, fileCut{LimitMS: 1000, Began: start, Over: start.Add(20 * time.Second)}, 1},
		{"both sides of a stereo file", []track{{Path: long}, {Path: long, OffsetMS: 500}}, fileCut{LimitMS: 10000, Began: start, Over: start.Add(20 * time.Second)}, 8500},
		{"a side that ended before", []track{{Path: long}, {Path: lasts(3), OffsetMS: 500}}, fileCut{LimitMS: 10000, Began: start, Over: start.Add(18 * time.Second)}, 10000},
	} {
		if got, _ := cutAt(tc.parts, tc.cut); got != tc.want {
			t.Errorf("%s: cut at %d ms, want %d", tc.name, got, tc.want)
		}
	}
}

// The entry of a conference whose file lacks something says where the file ends.
func TestTheEntrySaysWhereAShortFileIsCut(t *testing.T) {
	h := newHarness(t, nil)
	const id = "0123456789abcdef"
	track := NamePrefix + id + "-r"
	h.ast.Store(track, 18*time.Second)
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	if _, err := h.db.Exec(t.Context(), `INSERT INTO recordings (id, call_id, reason, started_at, ended_at, state, cut_reason, cut_from, created_at)
		VALUES (?, 'c9', ?, ?, ?, ?, ?, ?, ?)`, id, ReasonRule, store.TimeValue(start), store.TimeValue(at(20)), StateProcessing, CutHalted,
		store.TimeValue(at(10)), store.TimeValue(start)); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.makeFile(t.Context(), id, []trackInfo{{Name: track}}, nil, start, at(20),
		fileCut{LimitMS: 10000, Began: start, Over: at(20)}, false); err != nil {
		t.Fatal(err)
	}
	r := h.recordings()[0]
	if r.DurationMS != 8000 || r.Cut == nil || !r.Cut.From.Equal(at(8)) {
		t.Errorf("the entry says %d ms, cut %+v, want both at 8 s", r.DurationMS, r.Cut)
	}
}

// stoodStill gives a mixed recording's file two seconds less than Asterisk
// recorded.
type stoodStill struct{ asterisk.Recordings }

func (p stoodStill) StoredRecording(ctx context.Context, name string, w io.Writer) error {
	var b bytes.Buffer
	if err := p.Recordings.StoredRecording(ctx, name, &b); err != nil {
		return err
	}
	const lost = 2 * 16000
	n := b.Len() - 44 - lost
	if err := writeWAVHeader(w, 8000, 1, int64(n)); err != nil {
		return err
	}
	_, err := w.Write(b.Bytes()[44 : 44+n])
	return err
}

func (p stoodStill) GlobalVariable(ctx context.Context, name string) (string, error) {
	return p.Recordings.(globals).GlobalVariable(ctx, name)
}

func (p stoodStill) SetGlobalVariable(ctx context.Context, name, value string) error {
	return p.Recordings.(globals).SetGlobalVariable(ctx, name, value)
}

func (p stoodStill) LiveRecording(ctx context.Context, name string) (bool, error) {
	return p.Recordings.(liveRecordings).LiveRecording(ctx, name)
}

// away has no file for the server yet: it stops before it made one.
type away struct{ stoodStill }

func (away) LiveRecording(context.Context, string) (bool, error) { return true, nil }

// The server stops before it made the file of a recording that was stopped. The
// next one compares the file with the time Asterisk recorded too, whoever heard
// when it ended, and when nobody did, by when Asterisk wrote the file last
// (#3027).
func TestTheNextServerCutsAShortFileByWhatItLacks(t *testing.T) {
	for _, heardBy := range []string{"the former server", "the next server", "nobody"} {
		t.Run(heardBy, func(t *testing.T) {
			f := &stopFailer{}
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, f.install, func(s *Settings) { s.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			h.svc.SetPort(away{stoodStill{h.ast}})
			caller.Dial("202")
			h.advance(11 * time.Second)
			f.failAll()
			if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "", 7); !errors.Is(err, ErrStopFailed) {
				t.Fatal(err)
			}
			h.advance(4 * time.Second)
			ends := func() {
				if err := h.ast.StopRecording(t.Context(), f.names[0]); err != nil {
					t.Fatal(err)
				}
			}
			if heardBy == "the former server" {
				ends()
				h.advance(3 * time.Second)
			}
			if rows := h.recordings(); len(rows) != 1 || rows[0].State != StateProcessing {
				t.Fatalf("the file is not to be made yet: %+v", rows)
			}
			h.stop()
			<-h.done
			f.fail = nil
			if heardBy == "nobody" {
				h.ast.SetObserver(func(asterisk.Event) {})
				ends()
				h.spool = t.TempDir()
				h.spoolFile(h.spool, f.names[0], h.clk.Now())
			}
			if heardBy != "the next server" {
				h.clk.Advance(time.Minute)
			}
			next := h.newService()
			next.SetPort(stoodStill{h.ast})
			h.startWith(next)
			h.advance(5 * time.Second)
			if !h.svc.recover(t.Context()) {
				t.Fatal("not done")
			}
			want := int64(8000)
			if heardBy == "nobody" {
				want -= fileTimeStep.Milliseconds()
			}
			rows := h.recordings()
			if len(rows) != 1 || rows[0].State != StateReady || rows[0].DurationMS != want {
				t.Errorf("recordings %+v, want one of %d ms: stopped after ten, and two are missing in the file", rows, want)
			}
			if left := h.ast.Globals(spanPrefix); len(left) != 0 {
				t.Errorf("Asterisk keeps %v", left)
			}
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// A server that takes over a recording the former one ended learns only later
// that it is over, as Asterisk does not know it any more: that moment says
// nothing about the file. What the former one kept does, or else the time of
// Asterisk's file.
func TestALateWordOfTheEndDoesNotShortenTheFile(t *testing.T) {
	const id = "0123456789abcdef"
	track := NamePrefix + id + "-m"
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	for _, tc := range []struct {
		name string
		kept time.Time
		want int64
	}{{"kept", at(14), 8000}, {"by the file", time.Time{}, 8000 - fileTimeStep.Milliseconds()}} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, nil)
			h.svc.SetPort(stoodStill{h.ast})
			h.ast.Store(track, 14*time.Second)
			h.svc.o.SpoolDir = t.TempDir()
			h.spoolFile(h.svc.o.SpoolDir, track, at(14))
			m := started{ID: id, CallID: "c9", Reason: ReasonRule, At: start, Tracks: []string{track}}
			end := &ended{ID: id, At: at(10), LimitMS: 10000, Began: start, Over: tc.kept, Tracks: []trackInfo{{Name: track}}}
			b, err := json.Marshal(spanWord{Start: m, End: end})
			if err != nil {
				t.Fatal(err)
			}
			h.clk.Advance(time.Hour)
			h.svc.enqueue(adopted{started: m})
			h.svc.enqueue(*parseSpan(string(b), id).End)
			h.svc.trackDone(track, false)
			h.settle()
			if rows := h.recordings(); len(rows) != 1 || rows[0].State != StateReady || rows[0].DurationMS != tc.want {
				t.Errorf("recordings %+v, want one of %d ms", rows, tc.want)
			}
		})
	}
}

// spoolFile leaves a track's file in Asterisk's spool folder, written last at at.
func (h *harness) spoolFile(spool, track string, at time.Time) {
	h.t.Helper()
	path := filepath.Join(spool, "recording", track+".wav")
	if err := errors.Join(os.Mkdir(filepath.Dir(path), 0o700), os.WriteFile(path, nil, 0o600), os.Chtimes(path, at, at)); err != nil {
		h.t.Fatal(err)
	}
}

// A server that stops right after the file is made leaves what Asterisk kept of
// the recording: the next one removes it.
func TestTheNextServerRemovesWhatIsKeptOfAFinishedRecording(t *testing.T) {
	for _, state := range []string{StateReady, StateFailed} {
		h := newHarness(t, nil)
		const id = "0123456789abcdef"
		h.ast.Store(NamePrefix+id+"-m", 10*time.Second)
		if _, err := h.db.Exec(t.Context(), `INSERT INTO recordings (id, call_id, reason, started_at, state, created_at) VALUES (?, 'c9', ?, ?, ?, ?)`,
			id, ReasonRule, store.TimeValue(start), state, store.TimeValue(start)); err != nil {
			t.Fatal(err)
		}
		if err := h.ast.SetGlobalVariable(t.Context(), spanPrefix+id, "{}"); err != nil {
			t.Fatal(err)
		}
		if !h.newService().recover(t.Context()) {
			t.Fatal("not done")
		}
		if left := h.ast.Globals(spanPrefix); len(left) != 0 {
			t.Errorf("%s: Asterisk keeps %v", state, left)
		}
	}
}

// whenDropped tells when a recording's word and its tracks go.
type whenDropped struct {
	*fake.Fake
	order []string
}

func (w *whenDropped) SetGlobalVariable(ctx context.Context, name, value string) error {
	if value == "" {
		w.order = append(w.order, "word")
	}
	return w.Fake.SetGlobalVariable(ctx, name, value)
}

func (w *whenDropped) DeleteStoredRecording(ctx context.Context, name string) error {
	w.order = append(w.order, "track")
	return w.Fake.DeleteStoredRecording(ctx, name)
}

// The next server finds a word by the tracks, so it goes before them.
func TestTheWordOfARecordingGoesBeforeItsTracks(t *testing.T) {
	h := newHarness(t, nil)
	port := &whenDropped{Fake: h.ast}
	h.svc.SetPort(port)
	const id = "0123456789abcdef"
	h.ast.Store(NamePrefix+id+"-m", time.Second)
	// Its entry is gone already
	if err := h.svc.makeFile(t.Context(), id, []trackInfo{{Name: NamePrefix + id + "-m"}}, nil, start, start, fileCut{}, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(port.order, []string{"word", "track"}) {
		t.Errorf("removed %v", port.order)
	}
}
