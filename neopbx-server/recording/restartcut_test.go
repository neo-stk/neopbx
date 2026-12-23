package recording

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The server stops after the stop was asked for but before the service's
// queue got to the end of the span (it was busy, or the process died
// right then): the row has the cut already, and recover keeps the file up
// to the stop (P138b).
func TestARestartBeforeTheQueueRanStillCutsTheFile(t *testing.T) {
	s := &stopFailer{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, s.install, func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(5 * time.Second)
	id := h.segments("c1", "recording")[0].RecordingID
	s.failAll()
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "", 7); !errors.Is(err, ErrStopFailed) {
		t.Fatalf("%v", err)
	}
	ctx := context.Background()
	// The engine goes on 20 s; the old service handles nothing more.
	for range 20 {
		if err := h.eng.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		h.clk.Set(h.clk.Now().Add(time.Second))
	}
	s.fail = nil
	caller.HangUp()
	for range 3 {
		_ = h.eng.Sync(ctx)
		h.clk.Set(h.clk.Now().Add(time.Second))
	}
	s2, err := New(Options{Store: h.db, MediaDir: h.media, Secret: testSecret, Now: h.clk.Now,
		Notice: func(key, objection string) ([]string, error) { return []string{"sound:" + key}, nil },
		Logger: slog.New(slog.NewTextHandler(testLog{t}, nil))})
	if err != nil {
		t.Fatal(err)
	}
	s2.Sync(ctx)
	s2.SetPort(h.ast)
	s2.recover(ctx)
	for _, r := range h.recordings() {
		if r.ID == id {
			t.Logf("after the restart: state %s, duration %d ms (stop asked at 4000 ms)", r.State, r.DurationMS)
			// It ends like the ones whose file was made while the server ran
			if want := r.StartedAt.AddDate(0, 0, 90); r.KeepUntil == nil || r.KeepUntil.Sub(want).Abs() > 2*time.Hour {
				t.Errorf("kept until %v, want %v", r.KeepUntil, want)
			}
			if r.State != StateReady || r.DurationMS > 4100 {
				t.Errorf("the kept file runs %d ms past the stop", r.DurationMS-4000)
			}
		}
	}
}
