package recording

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// holdReads makes the database answer no question until the returned function
// is called.
func (h *harness) holdReads() (release func()) {
	free := make(chan struct{})
	restore := h.db.SetQueryHook(func(ctx context.Context, query string) {
		if strings.HasPrefix(strings.TrimSpace(query), "SELECT") {
			select {
			case <-free:
			case <-ctx.Done():
			}
		}
	})
	var once sync.Once
	release = func() { once.Do(func() { close(free); restore() }) }
	h.t.Cleanup(release)
	return release
}

// takeOver starts an engine with svc and waits until it has the call. The
// database may stand still.
func (h *harness) takeOver(svc *Service, call string) (took time.Duration) {
	h.t.Helper()
	h.svc = svc
	h.cfg.Companions = svc.Companions
	began := time.Now()
	h.runEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	for h.eng.WithCall(h.t.Context(), call, func(*engine.Call) error { return nil }) != nil {
		if time.Since(began) > 10*time.Second {
			h.t.Fatal("the call is not taken over")
		}
		time.Sleep(time.Millisecond)
	}
	return time.Since(began)
}

// A server takes a recorded call over while the database answers nothing. No
// call waits for it, and the recording goes on. What the database says of it is
// done once it answers: a recording that was stopped or deleted meanwhile ends
// for certain (#2922).
func TestATakeoverDoesNotWaitForTheDatabase(t *testing.T) {
	for _, c := range []struct {
		name string
		// meanwhile happens while no server runs
		meanwhile func(h *harness, id string)
		preload   bool // the recordings were read before the database stood still
		silent    bool // it is still recorded while the database is silent
		after     bool // and once it answered
		rows      int
		atMostMS  int64
	}{
		{name: "it goes on", preload: true, silent: true, after: true, rows: 1},
		{name: "it goes on, nothing was read before", silent: true, after: true, rows: 1},
		{name: "deleted", silent: true, meanwhile: func(h *harness, id string) {
			if _, err := h.db.Exec(h.t.Context(), `DELETE FROM recordings`); err != nil {
				h.t.Fatal(err)
			}
			if err := auditlog.Write(h.t.Context(), h.db, auditlog.Actor{Via: auditlog.ViaSystem},
				auditlog.Entry{Action: "recording.deleted", TargetType: "recording", TargetID: id}); err != nil {
				h.t.Fatal(err)
			}
		}},
		{name: "stopped, and only its row says so", silent: true, rows: 1, atMostMS: 2000, meanwhile: func(h *harness, id string) {
			if _, err := writeEnd(h.t.Context(), h.db, ended{ID: id, At: h.clk.Now(), LimitMS: 2000}); err != nil {
				h.t.Fatal(err)
			}
		}},
		{name: "Asterisk has no word of it", rows: 1, meanwhile: func(h *harness, _ string) { h.asteriskForgets() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
			a1 := h.callUp()
			h.advance(5 * time.Second)
			id := h.recordings()[0].ID
			h.stop()
			<-h.done
			svc := h.newService()
			if !c.preload {
				svc.atStart.Store(nil)
			}
			if c.meanwhile != nil {
				c.meanwhile(h, id)
			}
			release := h.holdReads()
			if took := h.takeOver(svc, "c1"); took > rowWriteTimeout/2 {
				t.Errorf("the call waited %v for the database", took)
			}
			// The first answer is that there is none yet
			ctx, cancel := context.WithTimeout(t.Context(), 2*rowWriteTimeout)
			defer cancel()
			if err := h.eng.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			if got := h.live(id, false); got != c.silent {
				t.Errorf("recorded while the database is silent: %v, want %v", got, c.silent)
			}
			release()
			h.advance(5 * time.Second)
			if got := h.live(id, false); got != c.after {
				t.Errorf("recorded once the database answered: %v, want %v", got, c.after)
			}
			a1.HangUp()
			h.advance(20 * time.Second)
			if !h.svc.recover(t.Context()) {
				t.Fatal("not done")
			}
			rows := h.recordings()
			if len(rows) != c.rows {
				t.Fatalf("%d recordings, want %d: %+v", len(rows), c.rows, rows)
			}
			for _, r := range rows {
				if r.State != StateReady || c.atMostMS > 0 && r.DurationMS > c.atMostMS || c.after && r.DurationMS < 8000 {
					t.Errorf("the recording is %s and lasts %d ms", r.State, r.DurationMS)
				}
			}
			h.assertClean()
		})
	}
}
