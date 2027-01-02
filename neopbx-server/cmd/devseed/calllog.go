package main

import (
	"context"
	"fmt"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

// The call log's sample week: calls of every kind on the five days
// before the seed, each with its legs and segments, so the call log, its
// filters, the detail's timeline and the export have something to show.
// Outside numbers come from +49 30 23125 000 to 999 (decision P24); the
// emergency call is a record only, nothing was dialled.

// people are the extensions the sample calls use, with their names.
var callLogPeople = map[string]string{
	"200": "Clara Fernhill", "201": "Jonas Weber", "202": "Lea Brandt", "203": "Lukas Meyer",
	"300": "Mira Novak", "301": "Ben Schulz", "302": "Ada Kim", "400": "Tobias Lang", "500": "Nora Wagner",
}

// callLogPlan is one day's calls, repeated each day with other people.
var callLogPlan = []struct {
	kind     string // inbound, outbound, internal, missed, busy, cancelled, failed
	from, to string // extension numbers; for outside calls the outside number's last three digits
	hour     int    // hour of the day, in the server's zone
	talk     time.Duration
}{
	{"inbound", "910", "202", 8, 4*time.Minute + 12*time.Second},
	{"internal", "200", "300", 9, 2*time.Minute + 5*time.Second},
	{"outbound", "400", "931", 10, 11*time.Minute + 40*time.Second},
	{"missed", "922", "202", 11, 0},
	{"busy", "301", "300", 13, 0},
	{"cancelled", "203", "201", 14, 0},
	{"internal", "302", "301", 15, 48 * time.Second},
	{"outbound", "500", "945", 16, 3*time.Minute + 20*time.Second},
	{"failed", "201", "966", 17, 0},
}

// rotate gives each day other people for the same plan.
var rotate = map[string][]string{
	"200": {"200", "201", "203"}, "202": {"202", "202", "300"}, "300": {"300", "301", "200"},
	"301": {"301", "302", "500"}, "302": {"302", "300", "203"}, "400": {"400", "400", "500"},
	"500": {"500", "203", "400"}, "203": {"203", "200", "302"}, "201": {"201", "500", "202"},
}

func seedCallLog(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	devices := map[string]string{}
	depts := map[string]string{}
	for number, id := range s.extensions {
		x, err := calling.GetExtension(ctx, tx, id)
		if err != nil {
			return "", err
		}
		depts[number] = fmt.Sprint(x.DepartmentID)
		list, _, err := calling.ListDevices(ctx, tx, access.Scope{All: true}, id, 10, 0)
		if err != nil {
			return "", err
		}
		if len(list) > 0 {
			devices[number] = fmt.Sprint(list[0].ID)
		}
	}
	ext := func(n string) string { return fmt.Sprint(s.extensions[n]) }
	party := func(n string) engine.Party {
		return engine.Party{ExtensionID: ext(n), Extension: n, Name: callLogPeople[n], DeviceID: devices[n], Number: n}
	}
	plusnet := fmt.Sprint(s.trunks["plusnet"])
	telekom := fmt.Sprint(s.trunks["telekom"])
	outside := func(tail string) string { return "+4930231250" + tail[1:] }
	day0 := sampleDay0(s.now)
	var recs []engine.CallRecord
	seq := 0
	for d := 5; d >= 1; d-- {
		day := day0.Add(-time.Duration(d) * 24 * time.Hour)
		for i, p := range callLogPlan {
			seq++
			pick := func(n string) string {
				if r, ok := rotate[n]; ok {
					return r[d%len(r)]
				}
				return n
			}
			start := day.Add(time.Duration(p.hour)*time.Hour + time.Duration(7*i+d)*time.Minute + time.Duration(13*d)*time.Second)
			ring := time.Duration(3+((i+d)%5)) * time.Second
			id := fmt.Sprintf("log%04d", seq)
			r := engine.CallRecord{ID: id, StartedAt: start, Cause: asterisk.CauseNormal}
			legCaller := func(pt engine.Party, trunk string) engine.LegRecord {
				return engine.LegRecord{Channel: asterisk.ChannelID(id + "-1"), Role: engine.RoleCaller, ExtensionID: pt.ExtensionID,
					DeviceID: pt.DeviceID, TrunkID: trunk, Number: pt.Number, StartedAt: start}
			}
			switch p.kind {
			case "inbound", "missed":
				to := pick(p.to)
				r.Direction, r.DepartmentID, r.TrunkID, r.DID = engine.DirectionInbound, depts[to], plusnet, "+493023125000"
				r.From = engine.Party{Number: outside(p.from), TrunkID: plusnet}
				r.CallerIDReceived = "0" + outside(p.from)[3:]
				r.To = party(to)
				r.To.Number = "+493023125000"
				caller := legCaller(r.From, plusnet)
				callee := engine.LegRecord{Channel: asterisk.ChannelID(id + "-2"), Role: engine.RoleCallee, ExtensionID: ext(to),
					DeviceID: devices[to], Number: to, StartedAt: start, RingingAt: start.Add(300 * time.Millisecond)}
				if p.kind == "inbound" {
					r.AnsweredAt, r.EndedAt = start.Add(ring), start.Add(ring+p.talk)
					r.AnsweredBy = &engine.Party{ExtensionID: ext(to), DeviceID: devices[to]}
					r.Outcome, r.EndedBy = engine.OutcomeAnswered, engine.EndedByCaller
					caller.AnsweredAt, caller.EndedAt, caller.Result = r.AnsweredAt, r.EndedAt, engine.LegHungUp
					callee.AnsweredAt, callee.EndedAt, callee.Result = r.AnsweredAt, r.EndedAt, engine.LegAnswered
					r.Segments = []engine.Segment{
						{Kind: "ring", ExtensionID: ext(to), StartedAt: start, EndedAt: r.AnsweredAt, Result: "answered"},
						{Kind: "talk", ExtensionID: ext(to), DeviceID: devices[to], StartedAt: r.AnsweredAt, EndedAt: r.EndedAt, Result: "answered"},
					}
				} else {
					r.EndedAt = start.Add(30 * time.Second)
					r.Outcome, r.EndedBy, r.Cause = engine.OutcomeNoAnswer, engine.EndedBySystem, asterisk.CauseNoAnswer
					caller.EndedAt, caller.Result, caller.Cause = r.EndedAt, engine.LegNoAnswer, asterisk.CauseNoAnswer
					callee.EndedAt, callee.Result = r.EndedAt, engine.LegNoAnswer
					r.Segments = []engine.Segment{{Kind: "ring", ExtensionID: ext(to), StartedAt: start, EndedAt: r.EndedAt, Result: "no_answer"}}
				}
				r.Legs = []engine.LegRecord{caller, callee}
			case "outbound", "failed":
				from := pick(p.from)
				trunk := plusnet
				if depts[from] == fmt.Sprint(s.departments["Sales"]) {
					trunk = telekom
				}
				r.Direction, r.DepartmentID, r.TrunkID = engine.DirectionOutbound, depts[from], trunk
				r.From = party(from)
				r.To = engine.Party{Number: outside(p.to), TrunkID: trunk}
				r.CallerIDPresented = "+493023125000"
				caller := legCaller(r.From, "")
				out := engine.LegRecord{Channel: asterisk.ChannelID(id + "-2"), Role: engine.RoleCallee, TrunkID: trunk,
					Number: outside(p.to), StartedAt: start.Add(200 * time.Millisecond), RingingAt: start.Add(900 * time.Millisecond)}
				if p.kind == "outbound" {
					r.AnsweredAt, r.EndedAt = start.Add(ring), start.Add(ring+p.talk)
					r.AnsweredBy = &engine.Party{Number: outside(p.to), TrunkID: trunk}
					r.Outcome, r.EndedBy = engine.OutcomeAnswered, engine.EndedByCallee
					caller.AnsweredAt, caller.EndedAt, caller.Result = r.AnsweredAt, r.EndedAt, engine.LegHungUp
					out.AnsweredAt, out.EndedAt, out.Result = r.AnsweredAt, r.EndedAt, engine.LegAnswered
					r.Segments = []engine.Segment{
						{Kind: "dial", TrunkID: trunk, StartedAt: start, EndedAt: r.AnsweredAt, Result: "answered"},
						{Kind: "talk", TrunkID: trunk, StartedAt: r.AnsweredAt, EndedAt: r.EndedAt, Result: "answered"},
					}
				} else {
					r.EndedAt = start.Add(2 * time.Second)
					r.Outcome, r.EndedBy, r.Cause = engine.OutcomeTrunksFailed, engine.EndedBySystem, asterisk.Cause(34)
					out.RingingAt = time.Time{}
					caller.EndedAt, caller.Result, caller.Cause = r.EndedAt, engine.LegFailed, asterisk.Cause(34)
					out.EndedAt, out.Result, out.Cause = r.EndedAt, engine.LegFailed, asterisk.Cause(34)
					r.Segments = []engine.Segment{{Kind: "dial", TrunkID: trunk, StartedAt: start, EndedAt: r.EndedAt, Result: "failed"}}
				}
				r.Legs = []engine.LegRecord{caller, out}
			default: // internal, busy, cancelled
				from, to := pick(p.from), pick(p.to)
				if from == to {
					to = "203"
				}
				r.Direction, r.DepartmentID = engine.DirectionInternal, depts[from]
				r.From, r.To = party(from), party(to)
				r.To.DeviceID = ""
				caller := legCaller(r.From, "")
				callee := engine.LegRecord{Channel: asterisk.ChannelID(id + "-2"), Role: engine.RoleCallee, ExtensionID: ext(to),
					DeviceID: devices[to], Number: to, StartedAt: start, RingingAt: start.Add(300 * time.Millisecond)}
				switch p.kind {
				case "internal":
					r.AnsweredAt, r.EndedAt = start.Add(ring), start.Add(ring+p.talk)
					r.AnsweredBy = &engine.Party{ExtensionID: ext(to), DeviceID: devices[to]}
					r.Outcome, r.EndedBy = engine.OutcomeAnswered, engine.EndedByCallee
					caller.AnsweredAt, caller.EndedAt, caller.Result = r.AnsweredAt, r.EndedAt, engine.LegHungUp
					callee.AnsweredAt, callee.EndedAt, callee.Result = r.AnsweredAt, r.EndedAt, engine.LegAnswered
					r.Segments = []engine.Segment{
						{Kind: "ring", ExtensionID: ext(to), StartedAt: start, EndedAt: r.AnsweredAt, Result: "answered"},
						{Kind: "talk", ExtensionID: ext(to), DeviceID: devices[to], StartedAt: r.AnsweredAt, EndedAt: r.EndedAt, Result: "answered"},
					}
				case "busy":
					r.EndedAt = start.Add(time.Second)
					r.Outcome, r.EndedBy, r.Cause = engine.OutcomeBusy, engine.EndedBySystem, asterisk.CauseBusy
					callee.RingingAt = time.Time{}
					caller.EndedAt, caller.Result, caller.Cause = r.EndedAt, engine.LegBusy, asterisk.CauseBusy
					callee.EndedAt, callee.Result, callee.Cause = r.EndedAt, engine.LegBusy, asterisk.CauseBusy
					r.Segments = []engine.Segment{{Kind: "ring", ExtensionID: ext(to), StartedAt: start, EndedAt: r.EndedAt, Result: "busy"}}
				case "cancelled":
					r.EndedAt = start.Add(ring)
					r.Outcome, r.EndedBy = engine.OutcomeCancelled, engine.EndedByCaller
					caller.EndedAt, caller.Result = r.EndedAt, engine.LegCancelled
					callee.EndedAt, callee.Result = r.EndedAt, engine.LegCancelled
					r.Segments = []engine.Segment{{Kind: "ring", ExtensionID: ext(to), StartedAt: start, EndedAt: r.EndedAt, Result: "cancelled"}}
				}
				r.Legs = []engine.LegRecord{caller, callee}
			}
			recs = append(recs, r)
		}
	}
	if err := calling.WriteCalls(ctx, tx, recs); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.call_log_seeded", TargetType: "call",
		Details: map[string]any{"calls": len(recs)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d calls of the past week in the journal", len(recs)), nil
}
