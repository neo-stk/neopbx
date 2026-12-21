package calling

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// TestQualitySummariesAtTheSameMomentTakeOneLegEach (#706): summaries of
// one device that arrive together each take a leg of their own. When
// there are more summaries than legs, the ones left over are told there
// is no call (404), never an internal error. On PostgreSQL the
// transactions run side by side and could pick the same leg.
func TestQualitySummariesAtTheSameMomentTakeOneLegEach(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := time.Now().UTC().Truncate(time.Millisecond)
		sum := QualitySummary{DurationMS: 60_000, Samples: 30, MOS: 4.38, Level: "good", Worst: QualityWorst{MOS: 4.38}}
		for round := range 10 {
			device := fmt.Sprintf("web-%d", round)
			var recs []engine.CallRecord
			for i := range 2 {
				id := fmt.Sprintf("r%d-%d", round, i)
				answered := now.Add(-time.Minute)
				leg := engine.LegRecord{Channel: asterisk.ChannelID("ch-" + id), Role: engine.RoleCaller, DeviceID: device, Number: "201",
					StartedAt: answered.Add(-3 * time.Second), AnsweredAt: answered, EndedAt: now}
				recs = append(recs, engine.CallRecord{ID: id, DepartmentID: "1", Direction: engine.DirectionInternal, StartedAt: leg.StartedAt,
					AnsweredAt: answered, EndedAt: now, From: engine.Party{Number: "201", DeviceID: device}, To: engine.Party{Number: "202"},
					Outcome: engine.OutcomeAnswered, Legs: []engine.LegRecord{leg}})
			}
			if err := db.InTx(ctx, func(tx *store.Tx) error { return WriteCalls(ctx, tx, recs) }); err != nil {
				t.Fatal(err)
			}
			const saves = 4
			errs := make([]error, saves)
			calls := make([]string, saves)
			var wg sync.WaitGroup
			for i := range saves {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, calls[i], errs[i] = SaveQuality(ctx, db, device, sum, now)
				}()
			}
			wg.Wait()
			stored := map[string]bool{}
			for i, err := range errs {
				switch {
				case err == nil:
					if stored[calls[i]] {
						t.Fatalf("round %d: two summaries on call %s", round, calls[i])
					}
					stored[calls[i]] = true
				case !errors.Is(err, ErrQualityNoCall):
					t.Fatalf("round %d: %v", round, err)
				}
			}
			if len(stored) != 2 {
				t.Fatalf("round %d: %d legs got a summary, want 2", round, len(stored))
			}
		}
	})
}
