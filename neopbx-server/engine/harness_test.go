package engine

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

var start = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

// harness runs an engine against the fake Asterisk on a manual clock.
type harness struct {
	t       *testing.T
	clk     *clock.Manual
	ast     *fake.Fake
	dir     *MemoryDirectory
	journal *MemoryJournal
	sink    *MemorySink
	eng     *Engine
	cfg     Config
	stop    context.CancelFunc
	runErr  chan error
	ids     int
	base    int
	// lenient lets settle sync again while events still come in from
	// work that runs outside the engine's loop, for a few seconds.
	lenient bool
}

// newHarness starts an engine. change may adjust the config first.
func newHarness(t *testing.T, change ...func(*Config)) *harness {
	t.Helper()
	return newHarnessWith(t, fake.Options{}, change...)
}

// newHarnessWith starts an engine on a fake with opts.
func newHarnessWith(t *testing.T, opts fake.Options, change ...func(*Config)) *harness {
	t.Helper()
	h := &harness{t: t, base: runtime.NumGoroutine()}
	h.clk = clock.NewManual(start)
	h.ast = fake.New(h.clk, opts)
	h.dir = NewMemoryDirectory()
	h.journal = NewMemoryJournal()
	h.sink = &MemorySink{}
	h.cfg = Config{
		Asterisk:    h.ast,
		Directory:   h.dir,
		Journal:     h.journal,
		Sink:        h.sink,
		Clock:       h.clk,
		Logger:      slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		RingTimeout: 30 * time.Second,
		NewID: func() string {
			h.ids++
			return fmt.Sprintf("c%d", h.ids)
		},
	}
	for _, fn := range change {
		fn(&h.cfg)
	}
	h.startEngine()
	// The first engine is connected from the start, without the event the real
	// connection sends (ConnectionRestored), to an Asterisk without calls
	if err := h.eng.Exec(t.Context(), func() { h.eng.adopted = true }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.close)
	return h
}

func (h *harness) startEngine() {
	eng, err := New(h.cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	h.eng = eng
	ctx, cancel := context.WithCancel(context.Background())
	h.stop = cancel
	h.runErr = make(chan error, 1)
	go func() { h.runErr <- eng.Run(ctx) }()
}

// stopEngine stops the running engine and waits for Run to return.
func (h *harness) stopEngine() {
	h.stop()
	select {
	case err := <-h.runErr:
		if err != nil {
			h.t.Errorf("Run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		h.t.Fatal("Run did not return after the context ended")
	}
}

// close stops the engine and checks that no goroutine is left.
func (h *harness) close() {
	h.stopEngine()
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > h.base {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<16)
			n := runtime.Stack(buf, true)
			h.t.Errorf("%d goroutines left, %d before the test:\n%s", runtime.NumGoroutine(), h.base, buf[:n])
			return
		}
		time.Sleep(time.Millisecond)
	}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// settle waits until the engine handled everything that happened.
func (h *harness) settle() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.eng.Sync(ctx); err != nil {
		h.t.Fatalf("sync: %v", err)
	}
	for h.lenient && h.ast.Pending() != 0 && ctx.Err() == nil {
		time.Sleep(5 * time.Millisecond)
		if err := h.eng.Sync(ctx); err != nil {
			h.t.Fatalf("sync: %v", err)
		}
	}
	if n := h.ast.Pending(); n != 0 {
		h.t.Fatalf("%d events still wait after sync", n)
	}
}

// advance moves the clock by d, one timer at a time, and lets the engine
// handle what each timer caused before the next one fires.
func (h *harness) advance(d time.Duration) {
	h.t.Helper()
	target := h.clk.Now().Add(d)
	for {
		h.settle()
		next, ok := h.clk.Next()
		if !ok || next.After(target) {
			break
		}
		h.clk.Set(next)
	}
	h.clk.Set(target)
	h.settle()
}

// user adds a user with an extension.
func (h *harness) user(id, ext, name string) Extension {
	u := Extension{ID: id, Number: ext, Name: name}
	h.dir.AddExtension(u)
	return u
}

// device adds a device of a user and the phone behind it.
func (h *harness) device(u Extension, id string, b fake.Behaviour) *fake.Phone {
	h.dir.AddDevice(Device{ID: id, ExtensionID: u.ID, Name: id})
	return h.ast.AddPhone(EndpointPrefix+id, asterisk.Party{Name: u.Name, Number: u.Number}, b)
}

// call returns the journal record of a call and fails the test if there
// is none.
func (h *harness) call(id string) CallRecord {
	h.t.Helper()
	r, ok := h.journal.Get(id)
	if !ok {
		h.t.Fatalf("no journal record for call %s", id)
	}
	return r
}

// assertClean checks that every call is over and nothing is left: no
// channel or bridge in Asterisk, no call, leg, bridge or timer in the
// engine.
func (h *harness) assertClean() {
	h.t.Helper()
	h.settle()
	if left := h.ast.Leftovers(); len(left) != 0 {
		h.t.Errorf("left in Asterisk: %v", left)
	}
	st, err := h.eng.Stats(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	if st != (Stats{}) {
		h.t.Errorf("left in the engine: %+v", st)
	}
	calls, _ := h.eng.Calls(context.Background())
	if len(calls) != 0 {
		h.t.Errorf("live calls left: %+v", calls)
	}
}

func (h *harness) liveCalls() []CallSnapshot {
	h.t.Helper()
	calls, err := h.eng.Calls(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return calls
}

func (h *harness) legResult(rec CallRecord, deviceID string) LegRecord {
	h.t.Helper()
	for _, l := range rec.Legs {
		if l.DeviceID == deviceID && l.Role == RoleCallee {
			return l
		}
	}
	h.t.Fatalf("call %s has no leg for device %s: %+v", rec.ID, deviceID, rec.Legs)
	return LegRecord{}
}
