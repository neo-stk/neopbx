package reports_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
	"github.com/neodeskapp/neopbx/neopbx-server/pdfdoc/pdftest"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
)

// inboundCall is an answered call from outside to a number of a department.
func inboundCall(id, department, did, rule string, tags ...string) engine.CallRecord {
	r := engine.CallRecord{ID: id, Direction: engine.DirectionInbound, DepartmentID: department, TrunkID: "1", DID: did, InboundRuleID: rule,
		From: engine.Party{Number: "+493023125123"}, To: engine.Party{Number: did},
		StartedAt: day, AnsweredAt: day.Add(2 * time.Second), EndedAt: day.Add(12 * time.Second), Outcome: engine.OutcomeAnswered}
	for _, tag := range tags {
		r.Segments = append(r.Segments, engine.Segment{Kind: "tag", StartedAt: day, EndedAt: day, Detail: tag})
	}
	return r
}

func TestInboundCallsAreCountedAndFilteredByTheirRule(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, played{records: []engine.CallRecord{
			inboundCall("a", "2", "+493023125001", "1"), inboundCall("b", "2", "+493023125001", "1"),
			inboundCall("c", "2", "+493023125001", ""), inboundCall("d", "2", "+493023125001", "99"),
			inboundCall("e", "3", "+493023125003", "2"),
		}})
		ts := store.TimeValue(day)
		if _, err := db.Exec(context.Background(), `INSERT INTO dids (id, number, trunk_id, department_id, name, created_at, updated_at)
			VALUES (3, '+493023125003', 1, 3, 'Sales', ?, ?)`, ts, ts); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(context.Background(), `INSERT INTO inbound_rules (id, did_id, department_id, name, caller_pattern, destination_kind, destination_id,
			created_at, updated_at) VALUES (1, 1, 2, '', '+4930*', 'extension', '1', ?, ?), (2, 3, 3, 'Partners', '*', 'extension', '3', ?, ?)`, ts, ts, ts, ts); err != nil {
			t.Fatal(err)
		}
		now := day.Add(time.Hour)
		check(t, report(t, db, "calls_by_did", all, now, "group_by", "rule"), expect{"rule", map[string]map[string]any{
			"+4930*": {"calls": 2, "did": "+493023125001"}, "": {"calls": 1}, "#99": {"calls": 1}, "Partners": {"calls": 1},
		}})
		checkTotals(t, report(t, db, "calls_by_did", all, now, "inbound_rule_id", "1"), map[string]any{"calls": 2})
		// Grouped by number the rule's columns are not there
		res := report(t, db, "calls_by_did", all, now)
		check(t, res, expect{"did", map[string]map[string]any{"+493023125001": {"calls": 4}}})
		if _, ok := res.Rows[0]["rule"]; ok {
			t.Errorf("a report by number has a column for the rule: %v", res.Rows[0])
		}
		// Support reads neither the calls nor the rule of Sales
		support := access.Scope{IDs: []int64{2}}
		for _, r := range report(t, db, "calls_by_did", support, now, "group_by", "rule").Rows {
			if r["rule"] == "Partners" || r["did"] == "+493023125003" {
				t.Errorf("Support reads a rule of Sales: %v", r)
			}
		}
		if n := report(t, db, "calls_by_did", support, now, "inbound_rule_id", "2").Total; n != 0 {
			t.Errorf("Support reads %d rows by a rule of Sales", n)
		}
	})
}

func TestCallReportsFilterByTheTagOfACallFlow(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, played{records: []engine.CallRecord{
			inboundCall("a", "2", "+493023125001", "", "VIP"), inboundCall("b", "2", "+493023125001", "", "vip", "Ärger"),
			inboundCall("c", "2", "+493023125001", ""), inboundCall("d", "3", "+493023125002", "", "Sales only"),
			inboundCall("e", "2", "+493023125001", "", "it's 50% off?"),
		}})
		now := day.Add(time.Hour)
		support := access.Scope{IDs: []int64{2}}
		for tag, want := range map[string]int{"vip": 2, "Ärger": 1, "it's 50% off?": 1, "x' OR 1=1 --": 0, "Sales only": 0} {
			for _, def := range reports.All() {
				if def.Takes(reports.ParamTag) {
					report(t, db, def.ID, support, now, "tag", tag)
				}
			}
			if got := report(t, db, "calls_by_direction", support, now, "tag", tag).Totals["calls"]; got != int64(want) {
				t.Errorf("the tag %q finds %v calls, want %d", tag, got, want)
			}
		}
		got, err := reports.Tags(context.Background(), db, support, 10)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, []string{"VIP", "it's 50% off?", "Ärger"}) {
			t.Errorf("tags of Support: %q, %v", got, err)
		}
	})
}

// measured is a call from Bob's web caller to a number, with what his
// device and, for a call to Carol, hers measured.
func measured(id string, at time.Time, to engine.Party) engine.CallRecord {
	leg := func(channel, extension, device, number string, role engine.LegRole) engine.LegRecord {
		return engine.LegRecord{Channel: asterisk.ChannelID(channel), Role: role, ExtensionID: extension, DeviceID: device, Number: number,
			StartedAt: at, AnsweredAt: at, EndedAt: at.Add(time.Minute)}
	}
	r := engine.CallRecord{ID: id, Direction: engine.DirectionInternal, DepartmentID: "2",
		From: engine.Party{ExtensionID: "2", Extension: "202", Number: "202", Name: "Bob", DeviceID: "11"}, To: to,
		StartedAt: at, AnsweredAt: at, EndedAt: at.Add(time.Minute), Outcome: engine.OutcomeAnswered}
	r.Legs = []engine.LegRecord{leg("a-"+id, "2", "11", "202", engine.RoleCaller), leg("b-"+id, to.ExtensionID, "12", to.Number, engine.RoleCallee)}
	return r
}

func TestTheCallQualityReportsCountWhatTheDevicesMeasured(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		carol := engine.Party{ExtensionID: "3", Extension: "203", Number: "203", Name: "Carol"}
		help := measured("help", day.Add(3*time.Hour), engine.Party{Number: "116123"})
		help.Direction = engine.DirectionOutbound
		listening := measured("listen", day, carol)
		listening.Segments = []engine.Segment{{Kind: "listen", StartedAt: day, EndedAt: day, Target: engine.Ref{Kind: "call", ID: "good"}}}
		salesCall := measured("sales", day, carol)
		salesCall.DepartmentID = "3"
		seed(t, db, played{records: []engine.CallRecord{measured("good", day, carol), measured("poor", day.Add(24*time.Hour), carol), help, listening, salesCall}})
		ts := store.TimeValue(day)
		for id, d := range map[int]struct {
			ext  int
			name string
		}{11: {2, "Laptop"}, 12: {3, "Browser"}} {
			if _, err := db.Exec(ctx, `INSERT INTO devices (id, extension_id, name, kind, sip_password, created_at, updated_at) VALUES (?, ?, ?, 'web', '', ?, ?)`,
				id, d.ext, d.name, ts, ts); err != nil {
				t.Fatal(err)
			}
		}
		put := func(call, channel, device, level, reason string, mos float64, relayed bool) {
			t.Helper()
			s := calling.QualitySummary{DurationMS: 60000, Samples: 30, MOS: mos, Level: level, Relayed: relayed, Worst: calling.QualityWorst{MOS: mos}}
			if reason != "" {
				s.Reason = &reason
			}
			if err := calling.StoreQuality(ctx, db, call, channel, device, day, s); err != nil {
				t.Fatal(err)
			}
		}
		put("good", "a-good", "11", "good", "", 4.4, false)
		put("good", "b-good", "12", "fair", "jitter", 3.6, true)
		put("poor", "a-poor", "11", "poor", "packet_loss", 2.0, true)
		put("help", "a-help", "11", "poor", "latency", 1.8, false)
		put("listen", "a-listen", "11", "poor", "no_audio", 1.0, false)
		put("sales", "a-sales", "11", "poor", "jitter", 1.5, false)

		now := day.Add(48 * time.Hour)
		run := func(id string, scope access.Scope, extra ...string) *reports.Result {
			return report(t, db, id, scope, now, append([]string{"to", "2026-12-08"}, extra...)...)
		}
		check(t, run("call_quality", all), expect{"period", map[string]map[string]any{
			"2026-12-07": {"measured": 4, "quality_good": 1, "quality_fair": 1, "quality_poor": 2, "poor_percent": 50.0, "mos_avg": 2.8},
			"2026-12-08": {"measured": 1, "quality_poor": 1, "poor_percent": 100.0, "mos_avg": 2.0},
		}})
		check(t, run("call_quality", all, "group_by", "extension"), expect{"extension", map[string]map[string]any{
			"202": {"measured": 4, "quality_poor": 3, "poor_percent": 75.0}, "203": {"measured": 1, "quality_poor": 0},
		}})
		check(t, run("call_quality", all, "group_by", "device"), expect{"device", map[string]map[string]any{"Laptop": {"measured": 4}, "Browser": {"measured": 1}}})
		check(t, run("call_quality", all, "group_by", "network"), expect{"network", map[string]map[string]any{"relayed": {"measured": 2}, "not_relayed": {"measured": 3}}})
		check(t, run("call_quality", all, "group_by", "reason"), expect{"quality_reason", map[string]map[string]any{
			"no_problem": {"measured": 1}, "jitter": {"measured": 2}, "packet_loss": {"measured": 1}, "latency": {"measured": 1},
		}})

		worst := run("call_quality_worst", all)
		var ids []string
		for _, r := range worst.Rows {
			ids = append(ids, r["call_id"].(string))
		}
		if !slices.Equal(ids, []string{"sales", "help", "poor", "good"}) {
			t.Errorf("the worst calls in order: %v", ids)
		}
		check(t, worst, expect{"call_id", map[string]map[string]any{
			"help": {"to_number": "help_line", "from_number": "202", "quality_reason": "latency"}, "poor": {"to_number": "203", "device": "Laptop", "network": "relayed"},
		}})
		// Support sees its own extension's side of its own calls only
		support := access.Scope{IDs: []int64{2}}
		check(t, run("call_quality", support, "group_by", "extension"), expect{"extension", map[string]map[string]any{"202": {"measured": 4}}})
		if res := run("call_quality", support, "group_by", "extension"); res.Total != 1 {
			t.Errorf("Support reads the quality of another department: %v", res.Rows)
		}
		for _, r := range run("call_quality_worst", support).Rows {
			if r["extension"] != "202" || r["call_id"] == "sales" {
				t.Errorf("Support reads a call of Sales: %v", r)
			}
		}
	})
}

// No report, as rows, CSV or PDF, has the number of a help line in it
// (P86): the call is there and reads "Help line". An emergency number
// stays readable.
func TestNoReportNamesTheHelpLineSomebodyCalled(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		out := func(id, number string, emergency bool) engine.CallRecord {
			r := measured(id, day, engine.Party{Number: number, Name: number})
			r.Direction, r.TrunkID, r.OutsideNumber, r.Emergency, r.OutboundRuleID = engine.DirectionOutbound, "1", number, emergency, "1"
			if emergency {
				r.Direction = engine.DirectionEmergency
			}
			r.Outcome, r.AnsweredAt = engine.OutcomeCancelled, time.Time{}
			r.Segments = []engine.Segment{{Kind: queues.SegmentCallback, ExtensionID: "2", Target: engine.Ref{Kind: queues.Kind, ID: "1"},
				StartedAt: day, EndedAt: day.Add(time.Minute), Result: "no_answer"}}
			return r
		}
		seed(t, db, played{records: []engine.CallRecord{out("help", "116123", false), out("sos", "112", true)}})
		if err := calling.StoreQuality(context.Background(), db, "help", "a-help", "11", day,
			calling.QualitySummary{Samples: 1, MOS: 2, Level: "poor", Worst: calling.QualityWorst{MOS: 2}}); err != nil {
			t.Fatal(err)
		}
		x := reports.Texts{T: func(key string, _ i18n.Vars) string { return key }, H: humanize.System(time.UTC), Lang: "en"}
		shown := map[string]bool{}
		for _, def := range reports.All() {
			groups := def.GroupBy
			if len(groups) == 0 {
				groups = []string{""}
			}
			for _, by := range groups {
				res := report(t, db, def.ID, all, day.Add(time.Hour), "group_by", by)
				csv, err := x.CSV(res)
				if err != nil {
					t.Fatal(err)
				}
				pdf, err := x.PDF(res, nil, day)
				if err != nil {
					t.Fatal(err)
				}
				words, err := pdftest.Texts(pdf)
				if err != nil {
					t.Fatal(err)
				}
				text := fmt.Sprint(res.Rows, res.Totals) + string(csv) + strings.Join(words, " ")
				if strings.Contains(text, "116123") || strings.Contains(text, "116 123") {
					t.Errorf("%s names the help line: %s", def.ID, text)
				}
				if strings.Contains(string(csv), reports.HelpLine) {
					shown[def.ID] = true
				}
				if def.ID == "abandoned_calls" && !strings.Contains(string(csv), "112") {
					t.Errorf("%s hides an emergency number: %s", def.ID, csv)
				}
			}
		}
		for _, id := range []string{"abandoned_calls", "queue_callbacks_failed", "call_quality_worst"} {
			if !shown[id] {
				t.Errorf("%s does not say that the call went to a help line", id)
			}
		}
	})
}
