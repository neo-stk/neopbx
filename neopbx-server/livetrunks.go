package main

import (
	"context"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// maxUnwatched is how long the server may have been away for a line's last
// state in the event log to stand: a restart or an update. A line that is
// down tries its sign-in again after a minute at the earliest, so it does
// not come up and go down again unseen in that time as a rule. After a
// longer break it may have (#924).
const maxUnwatched = 2 * time.Minute

// seedLiveTrunks tells the live hub the lines that exist at the start with
// their last change in the event log, so a line's since survives a
// restart where the log knows when its state began, and says "at least"
// where it does not (#876): when the log has no such change, and when the
// server was away for longer than maxUnwatched or the log does not say for
// how long. It runs before the hub and the event log's watcher start.
func seedLiveTrunks(ctx context.Context, db *store.DB, hub *live.Hub, now time.Time) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	trunks, _, err := calling.ListTrunks(ctx, db, access.Scope{All: true}, 100000, 0)
	if err != nil {
		logging.Logf("live", "WARN: could not read the lines for their since: %v", err)
		return
	}
	marks, err := eventlog.LastTrunkStates(ctx, db)
	if err != nil {
		logging.Logf("live", "WARN: could not read the lines' last states: %v", err)
		marks = nil
	}
	stopped, known, err := eventlog.StoppedAt(ctx, db)
	if err != nil {
		logging.Logf("live", "WARN: could not read when the server stopped: %v", err)
	}
	if !known || now.Sub(stopped) > maxUnwatched {
		marks = nil
	}
	seeds := make(map[string]live.TrunkMark, len(trunks))
	for _, t := range trunks {
		id := strconv.FormatInt(t.ID, 10)
		seeds[id] = marks[id]
	}
	hub.SeedTrunks(seeds)
}
