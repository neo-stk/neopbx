package callflows

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The figures count each call once per step and way, also a call that
// went round a menu twice or came back to the flow after a transfer; they
// leave out older calls, other flows, a node the journal cut in half
// (#954) and a call that tried the draft from one's own phone (#1390).
func TestFiguresCountEachCallOncePerStepAndWay(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
		j := calling.NewJournal(db)
		seg := func(flow, path, result string) engine.Segment {
			return engine.Segment{Kind: SegmentCallFlow, Target: engine.Ref{Kind: Kind, ID: flow}, Result: result, Detail: path}
		}
		call := func(id string, ago time.Duration, segs ...engine.Segment) {
			at := now.Add(-ago)
			for i := range segs {
				segs[i].StartedAt, segs[i].EndedAt = at.Add(time.Duration(i)*time.Second), at.Add(time.Duration(i+1)*time.Second)
			}
			rec := engine.CallRecord{ID: id, Direction: engine.DirectionInbound, DepartmentID: "1", StartedAt: at, EndedAt: at.Add(time.Minute),
				Outcome: engine.OutcomeAnswered, Segments: segs}
			if err := j.Save(ctx, rec); err != nil {
				t.Fatal(err)
			}
		}
		call("c1", time.Hour, seg("4", "start,menu,sales", "transfer"))
		call("c2", 2*time.Hour, seg("4", "start,menu,menu,support", "transfer"))
		// Back after the transfer: the same steps count once
		call("c3", 3*time.Hour, seg("4", "start,menu,sales", "transfer"), seg("4", "start,menu,bye", "disconnect"))
		call("c4", 10*24*time.Hour, seg("4", "start,bye", "disconnect"))
		call("c5", time.Hour, seg("5", "start,menu,sales", "transfer"))
		long := "start," + strings.Repeat("ask,", 248) + "lon"
		call("c6", time.Hour, seg("4", long[:1000], "left"))
		draft := engine.Segment{Kind: SegmentDraft, Target: engine.Ref{Kind: Kind, ID: "4"}}
		call("c7", time.Hour, draft, seg("4", "start,menu,draftonly", "transfer"))
		draft.Target.ID = "5"
		call("c8", time.Hour, draft, seg("5", "start,subflow", "transfer"), seg("4", "start,fromdraft", "disconnect"))
		if err := j.Flush(ctx); err != nil {
			t.Fatal(err)
		}

		week, err := CountFigures(ctx, db, 4, 7, now)
		if err != nil {
			t.Fatal(err)
		}
		if week.Calls != 4 {
			t.Errorf("calls %d, want 4", week.Calls)
		}
		wantSteps := map[string]int{"start": 4, "menu": 3, "sales": 2, "support": 1, "bye": 1, "ask": 1}
		if !reflect.DeepEqual(week.Steps, wantSteps) {
			t.Errorf("steps %v, want %v", week.Steps, wantSteps)
		}
		wantWays := []WayFigure{{"ask", "ask", 1}, {"menu", "bye", 1}, {"menu", "menu", 1}, {"menu", "sales", 2},
			{"menu", "support", 1}, {"start", "ask", 1}, {"start", "menu", 3}}
		if !reflect.DeepEqual(week.Ways, wantWays) {
			t.Errorf("ways %v, want %v", week.Ways, wantWays)
		}
		wantResults := map[string]int{"transfer": 3, "disconnect": 1, "left": 1}
		if !reflect.DeepEqual(week.Results, wantResults) {
			t.Errorf("results %v, want %v", week.Results, wantResults)
		}

		month, err := CountFigures(ctx, db, 4, 30, now)
		if err != nil {
			t.Fatal(err)
		}
		if month.Calls != 5 || month.Steps["bye"] != 2 || month.Steps["start"] != 5 {
			t.Errorf("30 days: calls %d, steps %v", month.Calls, month.Steps)
		}
	})
}
