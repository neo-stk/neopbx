package calling

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// logged is what the call log has of a call: its legs by device, with how each
// ended, and its segments by kind.
func logged(t *testing.T, db *store.DB, id string) (out []string) {
	t.Helper()
	all, err := readHistories(context.Background(), db, `SELECT id FROM calls WHERE id = ?`, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range all[id].Legs {
		out = append(out, "leg "+l.DeviceID+" "+string(l.Result))
	}
	for _, s := range all[id].Segments {
		out = append(out, fmt.Sprintf("%s %s %v", s.Kind, s.DeviceID, !s.EndedAt.IsZero()))
	}
	return out
}

// A server takes a call over while the database answers no question for longer
// than it waits (#2942). What the call did before is in the call log all the
// same, as when the database had answered, and also after a second such restart.
func TestTheCallLogKeepsWhatACallDidBeforeALateDatabase(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) { keepsHistory(t, db) })
}

func keepsHistory(t *testing.T, db *store.DB) {
	run := func(t *testing.T, call string, hold bool) []string {
		clk := clock.NewManual(time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
		ast := fake.New(clk, fake.Options{})
		dir := engine.NewMemoryDirectory()
		phone := func(ext, dev string) *fake.Phone {
			dir.AddDevice(engine.Device{ID: dev, ExtensionID: ext, Name: dev})
			return ast.AddPhone(engine.EndpointPrefix+dev, asterisk.Party{Number: "20" + ext}, fake.Behaviour{AnswerAfter: time.Second})
		}
		for _, ext := range []string{"1", "2"} {
			dir.AddExtension(engine.Extension{ID: ext, Number: "20" + ext, Name: "Ext " + ext, DepartmentID: "1"})
		}
		a := phone("1", "a1")
		phone("2", "b1")
		var eng *engine.Engine
		var j *Journal
		start := func() (stop func()) {
			var err error
			j = NewJournal(db)
			eng, err = engine.New(engine.Config{Asterisk: ast, Directory: dir, Journal: j, Clock: clk, RingTimeout: 30 * time.Second,
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), NewID: func() string { return call }})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { defer close(done); _ = eng.Run(ctx) }()
			return func() {
				cancel()
				<-done
				if err := j.Flush(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
		}
		settle := func() {
			for range 5 {
				if err := eng.Sync(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
		}
		advance := func(d time.Duration) {
			for ; d > 0; d -= 500 * time.Millisecond {
				clk.Advance(500 * time.Millisecond)
				settle()
			}
		}
		stop := start()
		settle()
		a.Dial("202")
		advance(3 * time.Second)
		phone("2", "b2")
		if _, err := eng.MoveCall(t.Context(), engine.MoveRequest{CallID: call, ExtensionID: "2", DeviceID: "b2"}); err != nil {
			t.Fatal(err)
		}
		advance(3 * time.Second)
		for range 2 {
			stop()
			clk.Advance(time.Second)
			release := func() {}
			if hold {
				free := make(chan struct{})
				restore := db.SetQueryHook(func(ctx context.Context, query string) {
					if strings.HasPrefix(strings.TrimSpace(query), "SELECT") {
						select {
						case <-free:
						case <-ctx.Done():
						}
					}
				})
				release = func() { close(free); restore() }
			}
			stop = start()
			ast.Disconnect()
			ast.Reconnect()
			for eng.WithCall(t.Context(), call, func(*engine.Call) error { return nil }) != nil {
				time.Sleep(time.Millisecond)
			}
			release()
			if _, err := CloseInterrupted(t.Context(), db, time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			advance(time.Second)
		}
		a.HangUp()
		settle()
		stop()
		return logged(t, db, call)
	}
	want := run(t, "c1", false)
	if len(want) < 6 || !slices.Contains(want, "leg b1 moved") {
		t.Fatalf("with a quick database: %q", want)
	}
	if got := run(t, "c2", true); !slices.Equal(got, want) {
		t.Errorf("the call log\n has  %q\n want %q", got, want)
	}
}
