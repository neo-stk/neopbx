package reports_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
)

// faxCalls are a fax received on Alice's number and a fax Alice sent that
// found the line busy: calls of the journal with a fax segment.
func faxCalls(p played) []engine.CallRecord {
	at := p.end.Add(-30 * time.Minute)
	box := engine.Ref{Kind: engine.DestinationFax, ID: "4"}
	in := engine.CallRecord{ID: "fax-in", Direction: engine.DirectionInbound, DepartmentID: "2", TrunkID: "1", DID: "+493023125001",
		From: engine.Party{Number: "+493023125950"}, To: engine.Party{Number: "+493023125001"}, StartedAt: at, AnsweredAt: at.Add(time.Second),
		EndedAt: at.Add(3 * time.Minute), Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
		Segments: []engine.Segment{{Kind: engine.SegmentFax, Target: box, StartedAt: at.Add(time.Second), EndedAt: at.Add(3 * time.Minute), Result: "fax_done"}}}
	out := engine.CallRecord{ID: "fax-out", Direction: engine.DirectionOutbound, DepartmentID: "2", TrunkID: "1", OutboundRuleID: "1",
		From: engine.Party{ExtensionID: "1", Extension: "201", Name: "Alice"}, To: engine.Party{Number: "+493023125951"},
		StartedAt: at.Add(5 * time.Minute), EndedAt: at.Add(5*time.Minute + 4*time.Second), Outcome: engine.OutcomeBusy, EndedBy: engine.EndedBySystem,
		Segments: []engine.Segment{{Kind: engine.SegmentFax, Target: box, StartedAt: at.Add(5 * time.Minute), EndedAt: at.Add(5*time.Minute + 4*time.Second), Result: "busy"}}}
	return []engine.CallRecord{in, out}
}

// A fax call counts as a fax: not as an answered or missed call, not in a
// person's calls or answer times. The lines count it, as it used them.
func TestAFaxCallCountsAsAFaxInTheReports(t *testing.T) {
	p := play(t)
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, p)
		ctx := context.Background()
		if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, faxCalls(p)) }); err != nil {
			t.Fatal(err)
		}
		run := func(id string) *reports.Result { return report(t, db, id, all, p.end) }
		res := run("calls_by_direction")
		check(t, res, expect{"direction", map[string]map[string]any{
			"inbound":  {"calls": 4, "faxes": 1, "answered": 2, "missed": 1, "abandoned": 1, "talk_ms": 210000},
			"outbound": {"calls": 2, "faxes": 1, "answered": 2, "missed": 0, "talk_ms": 91000},
		}})
		checkTotals(t, res, map[string]any{"calls": 13, "faxes": 2, "answered": 7, "missed": 3, "talk_ms": 401000, "answered_percent": 53.8})
		check(t, run("calls_by_extension"), expect{"extension", map[string]map[string]any{
			"201": {"received": 2, "answered": 1, "made": 3, "made_answered": 2, "talk_ms": 241000},
		}})
		check(t, run("calls_by_did"), expect{"did", map[string]map[string]any{
			"+493023125001": {"calls": 1, "faxes": 1, "answered": 1, "talk_ms": 120000},
		}})
		check(t, run("calls_by_trunk"), expect{"trunk", map[string]map[string]any{
			"Carrier": {"inbound": 5, "inbound_answered": 3, "outbound": 3, "outbound_answered": 2, "calls": 9},
		}})
		// The journal says which calls were faxes.
		list, _, err := calling.ListCalls(ctx, db, all, calling.CallFilter{}, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		kinds := map[string]string{}
		for _, c := range list {
			kinds[c.ID] = c.Kind + "/" + c.FaxBoxID
		}
		if kinds["fax-in"] != "fax/4" || kinds["fax-out"] != "fax/4" || kinds[p.records[0].ID] != "voice/" {
			t.Fatalf("kinds %v", kinds)
		}
	})
}

// A call that fax detection took from Alice's ringing phone and that
// brought no page is a missed call (#1488, #1492): the call reports count
// it as a missed voice call, not as answered (the fax receive answered
// it), not as a fax, and its fax time is no talk time. The call log calls
// it a voice call too.
func TestACallMissedAsAFaxIsAMissedCallInTheReports(t *testing.T) {
	p := play(t)
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, p)
		ctx := context.Background()
		at := p.end.Add(-20 * time.Minute)
		box := engine.Ref{Kind: engine.DestinationFax, ID: "4"}
		missed := engine.CallRecord{ID: "fax-missed", Direction: engine.DirectionInbound, DepartmentID: "2", TrunkID: "1", DID: "+493023125001",
			From: engine.Party{Number: "+493023125950"}, To: engine.Party{Number: "+493023125001", ExtensionID: "1", Extension: "201", Name: "Alice"},
			StartedAt: at, AnsweredAt: at.Add(4 * time.Second), EndedAt: at.Add(40 * time.Second), Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
			Segments: []engine.Segment{
				{Kind: engine.SegmentFaxDetect, Target: box, StartedAt: at, EndedAt: at.Add(4 * time.Second), Result: engine.FaxHeard, Detail: engine.FaxMissed},
				{Kind: engine.SegmentFax, Target: box, StartedAt: at.Add(4 * time.Second), EndedAt: at.Add(40 * time.Second), Result: "fax_failed"}}}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, append(faxCalls(p), missed)) }); err != nil {
			t.Fatal(err)
		}
		res := report(t, db, "calls_by_direction", all, p.end)
		check(t, res, expect{"direction", map[string]map[string]any{
			"inbound": {"calls": 5, "faxes": 1, "answered": 2, "missed": 2, "abandoned": 1, "talk_ms": 210000},
		}})
		list, _, err := calling.ListCalls(ctx, db, all, calling.CallFilter{}, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.ID == "fax-missed" && (c.Kind != "voice" || c.FaxBoxID != "" || !c.MissedAsFax) {
				t.Fatalf("the call log says %s/%s missed_as_fax %v", c.Kind, c.FaxBoxID, c.MissedAsFax)
			}
		}
	})
}

// A fax machine that took a queue's place counts in none of the queue's
// figures, as the live queue counts it (queues/wait.go), also when it
// brought no page and is a missed call for the agents' phones (#1488).
func TestAFaxMachineInAQueueIsNoQueueCaller(t *testing.T) {
	p := play(t)
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, p)
		ctx := context.Background()
		var visit engine.Segment
		for _, r := range p.records {
			for _, s := range r.Segments {
				if s.Kind == "queue" && visit.Kind == "" {
					visit = s
				}
			}
		}
		if visit.Kind == "" {
			t.Fatal("no queue visit in the played calls")
		}
		at := visit.StartedAt
		box := engine.Ref{Kind: engine.DestinationFax, ID: "4"}
		visit.EndedAt, visit.Result = at.Add(3*time.Second), "fax"
		missed := engine.CallRecord{ID: "fax-in-queue", Direction: engine.DirectionInbound, DepartmentID: "2", TrunkID: "1", DID: "+493023125002",
			From: engine.Party{Number: "+493023125950"}, To: engine.Party{Number: "+493023125002"},
			StartedAt: at, AnsweredAt: at, EndedAt: at.Add(30 * time.Second), Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
			Segments: []engine.Segment{
				{Kind: engine.SegmentFaxDetect, Target: box, StartedAt: at, EndedAt: at.Add(3 * time.Second), Result: engine.FaxHeard, Detail: engine.FaxMissed},
				visit,
				{Kind: engine.SegmentFax, Target: box, StartedAt: at.Add(3 * time.Second), EndedAt: at.Add(30 * time.Second), Result: "fax_failed"}}}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, []engine.CallRecord{missed}) }); err != nil {
			t.Fatal(err)
		}
		check(t, report(t, db, "queue_details", all, p.end), expect{"queue", map[string]map[string]any{
			"700": {"calls": 3, "answered": 1, "abandoned": 1},
		}})
	})
}

// A fax machine that rang a ring group before the detection took it is no call
// of a member, and neither a member's call nor a menu counts a call still up.
func TestAFaxMachineAndACallStillUpAreNoCallsOfAMemberOrAMenu(t *testing.T) {
	p := play(t)
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, p)
		now := store.TimeValue(p.end)
		if _, err := db.Exec(t.Context(), `INSERT INTO ivr_menus (id, number, department_id, name, created_at, updated_at) VALUES (1, '650', 2, 'Welcome', ?, ?)`, now, now); err != nil {
			t.Fatal(err)
		}
		var member engine.Segment
		for _, r := range p.records {
			for _, s := range r.Segments {
				if s.Kind == "ring_group_member" {
					member = s
				}
			}
		}
		at := member.StartedAt
		if at.IsZero() {
			t.Fatal("no played call rang a ring group")
		}
		menu := engine.Segment{Kind: "ivr", Target: engine.Ref{Kind: "ivr_menu", ID: "1"}, StartedAt: at, EndedAt: at.Add(3 * time.Second), Result: "option", Detail: "1"}
		count := func(id, column string) (n int64) {
			for _, row := range report(t, db, id, all, p.end).Rows {
				n += row[column].(int64)
			}
			return n
		}
		rung := count("ring_group_members", "rung")
		member.EndedAt, member.Result = at.Add(3*time.Second), "cancelled"
		box := engine.Ref{Kind: engine.DestinationFax, ID: "4"}
		call := func(id string, segments ...engine.Segment) engine.CallRecord {
			return engine.CallRecord{ID: id, Direction: engine.DirectionInbound, DepartmentID: "2", TrunkID: "1", DID: "+493023125002",
				From: engine.Party{Number: "+493023125950"}, To: engine.Party{Number: "+493023125002"}, StartedAt: at, Segments: segments}
		}
		faxed := call("a-fax", engine.Segment{Kind: engine.SegmentFaxDetect, Target: box, StartedAt: at, EndedAt: at.Add(3 * time.Second), Result: engine.FaxHeard, Detail: engine.FaxMissed},
			member, engine.Segment{Kind: engine.SegmentFax, Target: box, StartedAt: at.Add(3 * time.Second), EndedAt: at.Add(30 * time.Second), Result: "fax_failed"})
		faxed.AnsweredAt, faxed.EndedAt, faxed.Outcome, faxed.EndedBy = at.Add(3*time.Second), at.Add(30*time.Second), engine.OutcomeAnswered, engine.EndedByCaller
		over := call("over", menu)
		over.EndedAt, over.Outcome = at.Add(30*time.Second), engine.OutcomeAnswered
		if err := db.InTx(t.Context(), func(tx *store.Tx) error {
			return calling.WriteCalls(t.Context(), tx, []engine.CallRecord{faxed, over, call("still-up", member, menu)})
		}); err != nil {
			t.Fatal(err)
		}
		if n := count("ring_group_members", "rung"); n != rung {
			t.Errorf("the members were rung %d times, want %d", n, rung)
		}
		if n := count("ivr_paths", "calls"); n != 1 {
			t.Errorf("the menu had %d calls, want 1", n)
		}
	})
}
