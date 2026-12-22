package main

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// A line still down after a restart keeps the time it went down. After a
// longer break, or one the event log knows nothing of, it may have been up
// meanwhile, so its since is at least the start (#924).
func TestALinesSinceStandsOnlyOverAShortBreak(t *testing.T) {
	start := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	wentDown := start.Add(-6 * time.Hour)
	for _, c := range []struct {
		name    string
		stopped time.Time
		atLeast bool
	}{
		{"an update", start.Add(-time.Minute), false},
		{"a night switched off", start.Add(-5 * time.Hour), true},
		{"a crash", time.Time{}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			db := storetest.Migrated(t)
			if _, err := db.Exec(ctx, `INSERT INTO trunks (id, name, enabled, created_at, updated_at) VALUES (3, 'Carrier', 1, ?, ?)`,
				"2026-12-01T00:00:00.000Z", "2026-12-01T00:00:00.000Z"); err != nil {
				t.Fatal(err)
			}
			write := func(code string, details map[string]string, at time.Time) {
				if err := eventlog.Write(ctx, db, code, details, at); err != nil {
					t.Fatal(err)
				}
			}
			write(eventlog.CodeServerStarted, map[string]string{"version": "1"}, wentDown.Add(-time.Hour))
			write(eventlog.CodeTrunkDown, map[string]string{"trunk_id": "3", "name": "Carrier", "registration": "Rejected"}, wentDown)
			if !c.stopped.IsZero() {
				write(eventlog.CodeServerStopped, nil, c.stopped)
			}
			hub := live.NewHub(live.Options{Bus: events.NewBus(), Now: func() time.Time { return start }})
			seedLiveTrunks(ctx, db, hub, start)
			go hub.Run(ctx)
			hub.TrunksRegistered(map[string]live.Registration{"trk-3": {Status: "Rejected"}})
			want := wentDown
			if c.atLeast {
				want = start
			}
			var got live.Trunk
			for range 200 {
				if got, _ = hub.TrunkOf("3"); got.Since != nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if got.Since == nil || !got.Since.Time.Equal(want) || got.SinceAtLeast != c.atLeast {
				t.Errorf("since %v at least %v, want %v at least %v", got.Since, got.SinceAtLeast, want, c.atLeast)
			}
		})
	}
}
