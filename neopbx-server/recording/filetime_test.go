package recording

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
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
// that was still held, or was pressed while no server ran.
func TestAShortFileIsCutByWhatItLacks(t *testing.T) {
	h := newHarness(t, nil)
	path := filepath.Join(t.TempDir(), "track.wav")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeWAVHeader(f, 8000, 1, 16*18000); err != nil { // 18 seconds
		t.Fatal(err)
	}
	if _, err := f.Write(make([]byte, 16*18000)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	one := []track{{Path: path}}
	for _, tc := range []struct {
		name  string
		old   bool
		parts []track
		cut   fileCut
		want  int64
	}{
		{"two seconds missing", true, one, fileCut{LimitMS: 10000, Began: start, Over: start.Add(20 * time.Second)}, 8000},
		{"half of them heard", true, one, fileCut{LimitMS: 9000, Lost: time.Second, Began: start, Over: start.Add(20 * time.Second)}, 8000},
		{"nothing missing", true, one, fileCut{LimitMS: 10000, Began: start, Over: start.Add(18 * time.Second)}, 10000},
		{"nobody knows when it ended", true, one, fileCut{LimitMS: 10000, Began: start}, 10000},
		{"no cut", true, one, fileCut{Began: start, Over: start.Add(20 * time.Second)}, 0},
		{"more missing than was before the cut", true, one, fileCut{LimitMS: 1000, Began: start, Over: start.Add(20 * time.Second)}, 1},
		{"an Asterisk that keeps the time", false, one, fileCut{LimitMS: 10000, Began: start, Over: start.Add(20 * time.Second)}, 10000},
		{"stereo", true, append(one, one...), fileCut{LimitMS: 10000, Began: start, Over: start.Add(20 * time.Second)}, 10000},
	} {
		h.oldAsterisk = tc.old
		if got, _ := h.svc.cutAt(tc.parts, tc.cut); got != tc.want {
			t.Errorf("%s: cut at %d ms, want %d", tc.name, got, tc.want)
		}
	}
}
