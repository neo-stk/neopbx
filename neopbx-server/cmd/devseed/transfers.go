package main

import (
	"context"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// seedTransfers writes calls with hold, transfer and conference segments
// into the journal, older than the calls of seedCalls, and saves the call
// handling settings with a transfer ring time of 25 seconds.
func seedTransfers(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	at := s.now.Add(-5 * time.Hour).Truncate(time.Second)
	id := func(n string) string { return fmt.Sprint(s.extensions[n]) }
	party := func(n, name string) engine.Party { return engine.Party{ExtensionID: id(n), Extension: n, Name: name} }
	fernhill, support := fmt.Sprint(s.departments["Fernhill IT"]), fmt.Sprint(s.departments["Support"])
	plusnet := fmt.Sprint(s.trunks["plusnet"])
	sec := func(n int) time.Duration { return time.Duration(n) * time.Second }
	seg := func(kind, user string, from, to time.Duration, result string, base time.Time) engine.Segment {
		return engine.Segment{Kind: kind, ExtensionID: user, StartedAt: base.Add(from), EndedAt: base.Add(to), Result: result}
	}
	leg := func(ch, role, user, number string, from, answered, to time.Duration, result engine.LegResult, base time.Time) engine.LegRecord {
		l := engine.LegRecord{Channel: asterisk.ChannelID(ch), Role: engine.LegRole(role), ExtensionID: user, Number: number,
			StartedAt: base.Add(from), EndedAt: base.Add(to), Result: result, Cause: asterisk.CauseNormal}
		if answered >= 0 {
			l.AnsweredAt = base.Add(answered)
		}
		if role == "caller" && user == "" {
			l.TrunkID = plusnet
		}
		return l
	}

	// A caller from Berlin reaches Lea (202), who holds the call and hands
	// it to Jonas (201).
	t1 := at
	blind := engine.CallRecord{ID: "seed0005", Direction: engine.DirectionInbound, DepartmentID: fernhill, TrunkID: plusnet,
		DID: "+493023125000", CallerIDReceived: "03023125992", StartedAt: t1, AnsweredAt: t1.Add(sec(5)), EndedAt: t1.Add(sec(260)),
		Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCallee, Cause: asterisk.CauseNormal,
		From:       engine.Party{Number: "+493023125992", Name: "Caller from Berlin", TrunkID: plusnet},
		To:         engine.Party{ExtensionID: id("202"), Extension: "202", Name: "Lea Brandt", Number: "+493023125000"},
		AnsweredBy: &engine.Party{ExtensionID: id("202"), Extension: "202", Name: "Lea Brandt"},
		Legs: []engine.LegRecord{
			leg("seed0005-0", "caller", "", "+493023125992", 0, 0, sec(260), engine.LegHungUp, t1),
			leg("seed0005-1", "callee", id("202"), "", 0, sec(5), sec(95), engine.LegTransferred, t1),
			leg("seed0005-2", "callee", id("201"), "", sec(95), sec(104), sec(260), engine.LegAnswered, t1),
		},
		Segments: []engine.Segment{
			seg("ring", id("202"), 0, sec(5), "answered", t1),
			seg("talk", id("202"), sec(5), sec(60), "held", t1),
			seg("hold", id("202"), sec(60), sec(95), "transferred", t1),
			seg("ring", id("201"), sec(95), sec(104), "answered", t1),
			seg("talk", id("201"), sec(104), sec(260), "answered", t1),
		}}

	// Ben (301) calls Mira (300), who asks Clara (200) first and then
	// joins the two (an attended transfer). The consultation call ends
	// when Clara moves into the first call.
	t2 := at.Add(30 * time.Minute)
	first := engine.CallRecord{ID: "seed0006", Direction: engine.DirectionInternal, DepartmentID: support,
		StartedAt: t2, AnsweredAt: t2.Add(sec(3)), EndedAt: t2.Add(sec(400)), Outcome: engine.OutcomeAnswered,
		EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal,
		From: party("301", "Ben Schulz"), To: engine.Party{ExtensionID: id("300"), Extension: "300", Name: "Mira Novak", Number: "300"},
		AnsweredBy: &engine.Party{ExtensionID: id("300"), Extension: "300", Name: "Mira Novak"},
		Legs: []engine.LegRecord{
			leg("seed0006-0", "caller", id("301"), "", 0, 0, sec(400), engine.LegHungUp, t2),
			leg("seed0006-1", "callee", id("300"), "", 0, sec(3), sec(120), engine.LegTransferred, t2),
			leg("seed0007-1", "transfer", id("200"), "", sec(50), sec(58), sec(400), engine.LegHungUp, t2),
		},
		Segments: []engine.Segment{
			seg("ring", id("300"), 0, sec(3), "answered", t2),
			seg("talk", id("300"), sec(3), sec(45), "held", t2),
			seg("hold", id("300"), sec(45), sec(120), "transferred", t2),
			seg("talk", id("200"), sec(120), sec(400), "answered", t2),
		}}
	consult := engine.CallRecord{ID: "seed0007", Direction: engine.DirectionInternal, DepartmentID: fernhill,
		StartedAt: t2.Add(sec(50)), AnsweredAt: t2.Add(sec(58)), EndedAt: t2.Add(sec(120)), Outcome: engine.OutcomeAnswered,
		EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal,
		From: party("300", "Mira Novak"), To: engine.Party{ExtensionID: id("200"), Extension: "200", Name: "Clara Fernhill", Number: "200"},
		AnsweredBy: &engine.Party{ExtensionID: id("200"), Extension: "200", Name: "Clara Fernhill"},
		Legs: []engine.LegRecord{
			leg("seed0007-0", "caller", id("300"), "", sec(50), sec(50), sec(120), engine.LegTransferred, t2),
			leg("seed0007-1", "callee", id("200"), "", sec(50), sec(58), sec(120), engine.LegTransferred, t2),
		},
		Segments: []engine.Segment{
			seg("ring", id("200"), sec(50), sec(58), "answered", t2),
			seg("talk", id("200"), sec(58), sec(120), "transferred", t2),
		}}

	// Jonas (201) calls Lea (202), puts her on hold, calls Clara (200) and
	// merges the two calls into a conference of three.
	t3 := at.Add(60 * time.Minute)
	conference := engine.CallRecord{ID: "seed0008", Direction: engine.DirectionInternal, DepartmentID: fernhill,
		StartedAt: t3, AnsweredAt: t3.Add(sec(4)), EndedAt: t3.Add(sec(600)), Outcome: engine.OutcomeAnswered,
		EndedBy: engine.EndedByCallee, Cause: asterisk.CauseNormal,
		From: party("201", "Jonas Weber"), To: engine.Party{ExtensionID: id("202"), Extension: "202", Name: "Lea Brandt", Number: "202"},
		AnsweredBy: &engine.Party{ExtensionID: id("202"), Extension: "202", Name: "Lea Brandt"},
		Legs: []engine.LegRecord{
			leg("seed0008-0", "caller", id("201"), "", 0, 0, sec(480), engine.LegHungUp, t3),
			leg("seed0008-1", "callee", id("202"), "", 0, sec(4), sec(600), engine.LegAnswered, t3),
			leg("seed0009-1", "transfer", id("200"), "", sec(40), sec(46), sec(600), engine.LegHungUp, t3),
		},
		Segments: []engine.Segment{
			seg("ring", id("202"), 0, sec(4), "answered", t3),
			seg("talk", id("202"), sec(4), sec(30), "held", t3),
			seg("hold", id("201"), sec(30), sec(90), "merged", t3),
			seg("conference", "", sec(90), sec(480), "left", t3),
			seg("talk", id("200"), sec(480), sec(600), "answered", t3),
		}}
	second := engine.CallRecord{ID: "seed0009", Direction: engine.DirectionInternal, DepartmentID: fernhill,
		StartedAt: t3.Add(sec(40)), AnsweredAt: t3.Add(sec(46)), EndedAt: t3.Add(sec(90)), Outcome: engine.OutcomeAnswered,
		EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal,
		From: party("201", "Jonas Weber"), To: engine.Party{ExtensionID: id("200"), Extension: "200", Name: "Clara Fernhill", Number: "200"},
		AnsweredBy: &engine.Party{ExtensionID: id("200"), Extension: "200", Name: "Clara Fernhill"},
		Legs: []engine.LegRecord{
			leg("seed0009-0", "caller", id("201"), "", sec(40), sec(40), sec(90), engine.LegMerged, t3),
			leg("seed0009-1", "callee", id("200"), "", sec(40), sec(46), sec(90), engine.LegMerged, t3),
		},
		Segments: []engine.Segment{
			seg("ring", id("200"), sec(40), sec(46), "answered", t3),
			seg("talk", id("200"), sec(46), sec(90), "merged", t3),
		}}

	recs := []engine.CallRecord{blind, first, consult, conference, second}
	if err := calling.WriteCalls(ctx, tx, recs); err != nil {
		return "", err
	}
	if err := s.calling.SetCallHandling(ctx, tx, calling.CallHandling{MusicClass: "default", TransferRingSeconds: 25, TransferRingBack: true,
		DialByNamePerDay: calling.DefaultDialByNamePerDay}); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.transfers_seeded", TargetType: "call",
		Details: map[string]any{"calls": len(recs)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d calls with hold, transfers and a conference; a transfer ring time of 25 seconds", len(recs)), nil
}
