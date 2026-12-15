package calling

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// hangingStore makes the directory's next readings wait until release is
// closed, as a database that does not answer.
func hangingStore(t *testing.T, dir *Directory) (release func()) {
	t.Helper()
	gate := make(chan struct{})
	real := dir.load
	dir.mu.Lock()
	dir.load = func(ctx context.Context) (*snapshot, error) {
		select {
		case <-gate:
			return real(ctx)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	dir.mu.Unlock()
	var once bool
	release = func() {
		if !once {
			once = true
			close(gate)
		}
	}
	t.Cleanup(release)
	return release
}

// runDirectory starts the directory's refresher and waits for its first
// reading.
func runDirectory(t *testing.T, dir *Directory) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { dir.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	wctx, wcancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer wcancel()
	if _, err := dir.Fresh(wctx); err != nil {
		t.Fatal(err)
	}
}

func TestTheDirectoryKeepsTheLastReadingWhileTheStoreHangs(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ext, _, _ := seedCalling(f)
		dir := f.s.Directory()
		runDirectory(t, dir)
		release := hangingStore(t, dir)

		f.tx(func(tx *store.Tx) error {
			x, _ := GetExtension(f.ctx, tx, ext)
			x.Number = "205"
			_, err := f.s.UpdateExtension(f.ctx, tx, x)
			return err
		})
		f.s.Changed()
		// The engine's questions answer at once from the last reading.
		began := time.Now()
		dest, err := dir.ResolveNumber(f.ctx, "201")
		if err != nil || dest.Extension.ID != idText(ext) {
			t.Fatalf("201 while the store hangs: %+v %v", dest, err)
		}
		if took := time.Since(began); took > time.Second {
			t.Fatalf("the question waited %v for the store", took)
		}
		// A fresh reading waits for the store and gives up with the caller.
		ctx, cancel := context.WithTimeout(f.ctx, 100*time.Millisecond)
		_, err = dir.Fresh(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Fresh while the store hangs: %v", err)
		}
		// Once the store answers, the change arrives.
		release()
		ctx, cancel = context.WithTimeout(f.ctx, 30*time.Second)
		defer cancel()
		view, err := dir.Fresh(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := view.ResolveNumber(ctx, "205"); err != nil {
			t.Fatalf("205 after the store came back: %v", err)
		}
		if _, err := dir.ResolveNumber(ctx, "201"); !errors.Is(err, engine.ErrUnknown) {
			t.Fatalf("201 after the renumber: %v", err)
		}
	})
}

func TestTheDirectorySaysWhenItWasNeverRead(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	seedCalling(f)
	dir := f.s.Directory()
	hangingStore(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { dir.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	// Run has started once Fresh waits for it instead of reading itself.
	deadline := time.Now().Add(30 * time.Second)
	for {
		dir.mu.Lock()
		running := dir.running
		dir.mu.Unlock()
		if running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Run did not start")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := dir.DeviceByResource(f.ctx, "dev-1"); !errors.Is(err, ErrNotLoaded) || errors.Is(err, engine.ErrUnknown) {
		t.Fatalf("a question before the first reading: %v", err)
	}
}

// An emergency call goes out while the database hangs: the engine answers
// from the directory's last reading and never waits for the store (#239).
func TestAnEmergencyCallGoesOutWhileTheStoreHangs(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	ext, dev1, trunk := seedCalling(f)
	dir := f.s.Directory()
	runDirectory(t, dir)

	clk := clock.NewManual(time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
	ast := fake.New(clk, fake.Options{})
	journal := engine.NewMemoryJournal()
	ids := 0
	eng, err := engine.New(engine.Config{
		Asterisk: ast, Directory: dir, Routing: dir, Journal: journal, Clock: clk,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		RingTimeout: 30 * time.Second,
		NewID:       func() string { ids++; return fmt.Sprintf("c%d", ids) },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- eng.Run(ctx) }()
	defer func() { cancel(); <-runErr }()
	phone := ast.AddPhone("dev-"+idText(dev1), asterisk.Party{Number: "201"}, fake.Behaviour{})
	carrier := ast.AddPhone("trk-"+idText(trunk), asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	sync := func() {
		t.Helper()
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		if err := eng.Sync(sctx); err != nil {
			t.Fatal(err)
		}
	}

	release := hangingStore(t, dir)
	// A change waits to be read while the store hangs.
	f.tx(func(tx *store.Tx) error {
		x, _ := GetExtension(f.ctx, tx, ext)
		x.Name = "Renamed"
		_, err := f.s.UpdateExtension(f.ctx, tx, x)
		return err
	})
	f.s.Changed()

	began := time.Now()
	phone.Dial("112")
	sync()
	clk.Set(clk.Now().Add(2 * time.Second))
	sync()
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("the emergency call waited %v", took)
	}
	dials := carrier.Dials()
	if len(dials) != 1 || dials[0].Number != "112" {
		t.Fatalf("the trunk got %+v", dials)
	}
	if !phone.TalksTo(carrier) {
		t.Fatal("the emergency call is not connected")
	}
	phone.HangUp()
	sync()
	rec, ok := journal.Get("c1")
	if !ok || !rec.Emergency || rec.Outcome != engine.OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	release()
}
