package main

import (
	"context"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The sample data of core calling. Every number comes from the
// Bundesnetzagentur's range for made-up numbers in Berlin, +49 30 23125
// 000 to 999 (decision P24); the trunks' logins are made up and the
// trunks are off, so nothing ever registers anywhere.

// extensionPlan gives Fernhill's people their extensions: number,
// username, and the devices they have.
var extensionPlan = []struct {
	number, username string
	devices          []string
}{
	{"200", "e2e_owner", []string{calling.DeviceDeskPhone, calling.DeviceWeb}},
	{"201", "e2e_system_admin", []string{calling.DeviceDeskPhone}},
	{"202", "e2e_receptionist", []string{calling.DeviceDeskPhone, calling.DeviceWeb, calling.DeviceApp}},
	{"203", "l.meyer", []string{calling.DeviceDeskPhone}},
	{"300", "e2e_manager", []string{calling.DeviceDeskPhone, calling.DeviceWeb}},
	{"301", "e2e_user", []string{calling.DeviceDeskPhone}},
	{"302", "e2e_second_factor", []string{calling.DeviceWeb}},
	{"400", "e2e_group_admin", []string{calling.DeviceDeskPhone}},
	{"500", "n.wagner", []string{calling.DeviceDeskPhone}},
}

func deviceName(kind string) string {
	switch kind {
	case calling.DeviceWeb:
		return "Web caller"
	case calling.DeviceApp:
		return "Phone app"
	}
	return "Desk phone"
}

// seedExtensions gives the seeded accounts their extensions and devices.
// The device passwords are random and not written anywhere: the sample
// company has no real phones.
func seedExtensions(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	s.extensions = map[string]int64{}
	devices := 0
	for _, e := range extensionPlan {
		a, found, err := authn.FindAccount(ctx, tx, e.username)
		if err != nil {
			return "", err
		}
		if !found {
			return "", fmt.Errorf("no account %s", e.username)
		}
		var dept int64
		if err := tx.QueryRow(ctx, `SELECT department_id FROM memberships WHERE account_id = ? ORDER BY department_id LIMIT 1`, a.ID).Scan(&dept); err != nil {
			return "", fmt.Errorf("%s: %w", e.username, err)
		}
		id, err := s.calling.CreateExtension(ctx, tx, calling.Extension{
			Number: e.number, DepartmentID: dept, AccountID: &a.ID, Name: a.DisplayName(), Enabled: true,
			OutboundCalls: calling.OutboundAll,
		})
		if err != nil {
			return "", fmt.Errorf("%s: %w", e.username, err)
		}
		s.extensions[e.number] = id
		for _, kind := range e.devices {
			if _, _, err := s.calling.CreateDevice(ctx, tx, calling.Device{ExtensionID: id, Name: deviceName(kind), Kind: kind, Enabled: true}); err != nil {
				return "", fmt.Errorf("%s: %w", e.username, err)
			}
			devices++
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.extensions_seeded", TargetType: "extension",
		Details: map[string]any{"extensions": len(extensionPlan), "devices": devices}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d extensions with %d devices", len(extensionPlan), devices), nil
}

// seedTrunks adds two trunks from templates, both off, with made-up
// logins, and their numbers as DIDs.
func seedTrunks(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	plusnet, err := s.calling.CreateTrunk(ctx, tx, calling.Trunk{
		Name: "Main line", TemplateID: "plusnet-ipfonie-extended", Inbound: true, Outbound: true,
		MainNumber: "+493023125000", Inputs: calling.TrunkInputs{Login: "3023125"},
	}, "seed-only-not-a-login")
	if err != nil {
		return "", fmt.Errorf("plusnet: %w", err)
	}
	telekom, err := s.calling.CreateTrunk(ctx, tx, calling.Trunk{
		Name: "Sales line", TemplateID: "telekom-companyflex", Inbound: true, Outbound: true, CallLimit: 4,
		MainNumber: "+493023125100",
		Inputs:     calling.TrunkInputs{Login: "+493023125100", AuthLogin: "sales@fernhill.example", Proxy: "proxy.example.net"},
	}, "seed-only-not-a-login")
	if err != nil {
		return "", fmt.Errorf("telekom: %w", err)
	}
	s.trunks = map[string]int64{"plusnet": plusnet, "telekom": telekom}
	d := s.departments
	if err := s.calling.SetTrunkDepartments(ctx, tx, plusnet, []calling.TrunkDepartment{
		{DepartmentID: d["Fernhill IT"]}, {DepartmentID: d["Support"], CallLimit: 4}, {DepartmentID: d["Accounting"], CallLimit: 2},
	}); err != nil {
		return "", err
	}
	if err := s.calling.SetTrunkDepartments(ctx, tx, telekom, []calling.TrunkDepartment{{DepartmentID: d["Sales"]}}); err != nil {
		return "", err
	}
	dids := 0
	for i := 0; i < 10; i++ {
		for _, t := range []struct {
			trunk int64
			base  int
			dept  string
		}{{plusnet, 0, "Fernhill IT"}, {telekom, 100, "Sales"}} {
			number := fmt.Sprintf("+4930231%05d", 25000+t.base+i)
			if _, err := s.calling.CreateDID(ctx, tx, calling.DID{Number: number, TrunkID: t.trunk, DepartmentID: d[t.dept]}); err != nil {
				return "", fmt.Errorf("%s: %w", number, err)
			}
			dids++
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.trunks_seeded", TargetType: "trunk",
		Details: map[string]any{"trunks": 2, "dids": dids}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("2 trunks, both off, with %d DIDs", dids), nil
}

// seedCallRules points the DIDs at extensions and adds rules, a blocked
// number, the refused ranges and the emergency route.
func seedCallRules(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	ext := func(number string) *calling.Destination {
		return &calling.Destination{Kind: calling.KindExtension, ID: fmt.Sprint(s.extensions[number])}
	}
	targets := map[string]string{
		"+493023125000": "202", "+493023125001": "200", "+493023125002": "201", "+493023125003": "300",
		"+493023125004": "301", "+493023125100": "400",
	}
	var reception int64
	for number, extension := range targets {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM dids WHERE number = ?`, number).Scan(&id); err != nil {
			return "", fmt.Errorf("%s: %w", number, err)
		}
		d, err := calling.GetDID(ctx, tx, id)
		if err != nil {
			return "", err
		}
		d.Destination = ext(extension)
		d.Name = "Line of " + extension
		if err := s.calling.UpdateDID(ctx, tx, d); err != nil {
			return "", fmt.Errorf("%s: %w", number, err)
		}
		if number == "+493023125000" {
			reception = id
		}
	}
	// Anonymous callers on the main number go to Support.
	if _, err := s.calling.CreateInboundRule(ctx, tx, calling.InboundRule{DIDID: reception, Name: "Anonymous callers",
		CallerPattern: "anonymous", Destination: *ext("300")}); err != nil {
		return "", err
	}
	sales := s.departments["Sales"]
	telekom, plusnet := fmt.Sprint(s.trunks["telekom"]), fmt.Sprint(s.trunks["plusnet"])
	if _, err := s.calling.CreateOutboundRule(ctx, tx, calling.OutboundRule{DepartmentID: &sales, Position: 1, Name: "Sales calls",
		TrunkIDs: []string{telekom}}); err != nil {
		return "", err
	}
	if _, err := s.calling.CreateOutboundRule(ctx, tx, calling.OutboundRule{Position: 10, Name: "Everyone else",
		TrunkIDs: []string{plusnet}}); err != nil {
		return "", err
	}
	if _, err := s.calling.CreateBlockedNumber(ctx, tx, calling.BlockedNumber{Pattern: "+4930231259*", Direction: calling.BlockInbound,
		Note: "Sample block of a whole range"}); err != nil {
		return "", err
	}
	if err := s.calling.SeedRefusedRangesIn(ctx, tx); err != nil {
		return "", err
	}
	if err := s.calling.SetServerEmergency(ctx, tx, "DE", "30", plusnet, "+493023125000"); err != nil {
		return "", err
	}
	if err := s.calling.SetDepartmentEmergency(ctx, tx, calling.DepartmentEmergency{DepartmentID: sales, TrunkID: telekom,
		CallerID: "+493023125100"}); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.call_rules_seeded", TargetType: "outbound_rule"}); err != nil {
		return "", err
	}
	return "DID destinations, an inbound rule, two outbound rules, a blocked range, the emergency route", nil
}

// seedCalls writes some calls into the journal: an answered call from
// outside, an outside call, a missed internal call, a busy one and two
// calls to help lines.
func seedCalls(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	at := s.now.Add(-3 * time.Hour).Truncate(time.Second)
	id := func(n string) string { return fmt.Sprint(s.extensions[n]) }
	fernhill, sales := fmt.Sprint(s.departments["Fernhill IT"]), fmt.Sprint(s.departments["Sales"])
	plusnet, telekom := fmt.Sprint(s.trunks["plusnet"]), fmt.Sprint(s.trunks["telekom"])
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	answered := func(start time.Time, ring, talk time.Duration) (time.Time, time.Time) {
		return start.Add(ring), start.Add(ring + talk)
	}
	a1, e1 := answered(at, ms(4200), 3*time.Minute+ms(12500))
	a2, e2 := answered(at.Add(40*time.Minute), ms(6100), 7*time.Minute+ms(3000))
	recs := []engine.CallRecord{
		{ID: "seed0001", Direction: engine.DirectionInbound, DepartmentID: fernhill, TrunkID: plusnet, DID: "+493023125000",
			CallerIDReceived: "03023125990", StartedAt: at, AnsweredAt: a1, EndedAt: e1, Outcome: engine.OutcomeAnswered,
			EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal,
			From:       engine.Party{Number: "+493023125990", Name: "Caller from Berlin", TrunkID: plusnet},
			To:         engine.Party{ExtensionID: id("202"), Extension: "202", Name: "Lea Brandt", Number: "+493023125000"},
			AnsweredBy: &engine.Party{ExtensionID: id("202"), Extension: "202", Name: "Lea Brandt"},
			Segments: []engine.Segment{{Kind: "ring", ExtensionID: id("202"), StartedAt: at, EndedAt: a1, Result: "answered"},
				{Kind: "talk", ExtensionID: id("202"), StartedAt: a1, EndedAt: e1, Result: "answered"}}},
		{ID: "seed0002", Direction: engine.DirectionOutbound, DepartmentID: sales, TrunkID: telekom, OutboundRuleID: "",
			CallerIDPresented: "+493023125100", StartedAt: at.Add(40 * time.Minute), AnsweredAt: a2, EndedAt: e2,
			Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCallee, Cause: asterisk.CauseNormal,
			From:       engine.Party{ExtensionID: id("400"), Extension: "400", Name: "Tobias Lang"},
			To:         engine.Party{Number: "+493023125991", TrunkID: telekom},
			AnsweredBy: &engine.Party{Number: "+493023125991", TrunkID: telekom},
			Segments:   []engine.Segment{{Kind: "talk", TrunkID: telekom, StartedAt: a2, EndedAt: e2, Result: "answered"}}},
		{ID: "seed0003", Direction: engine.DirectionInternal, DepartmentID: fernhill, StartedAt: at.Add(90 * time.Minute),
			EndedAt: at.Add(90*time.Minute + 30*time.Second), Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedBySystem,
			Cause: asterisk.CauseNoAnswer,
			From:  engine.Party{ExtensionID: id("200"), Extension: "200", Name: "Clara Fernhill"},
			To:    engine.Party{ExtensionID: id("201"), Extension: "201", Name: "Jonas Weber", Number: "201"}},
		{ID: "seed0004", Direction: engine.DirectionInternal, DepartmentID: fmt.Sprint(s.departments["Support"]),
			StartedAt: at.Add(2 * time.Hour), EndedAt: at.Add(2*time.Hour + 2*time.Second), Outcome: engine.OutcomeBusy,
			EndedBy: engine.EndedBySystem, Cause: asterisk.CauseBusy,
			From: engine.Party{ExtensionID: id("301"), Extension: "301", Name: "Ben Schulz"},
			To:   engine.Party{ExtensionID: id("300"), Extension: "300", Name: "Mira Novak", Number: "300"}},
	}
	// Two calls to help lines (decision P86), written with the number and
	// without the mark, as an engine that knew no help lines wrote them:
	// the store marks them and keeps no number (calling.writeCall). The
	// contract goldens hold them, and a test of the suite looks for their
	// numbers in every golden.
	a3, e3 := answered(at.Add(150*time.Minute), ms(3100), 11*time.Minute+ms(4000))
	a4, e4 := answered(at.Add(170*time.Minute), ms(2800), 4*time.Minute+ms(9000))
	for _, h := range []struct {
		id, dept, ext, name, trunk, number string
		answered, ended                    time.Time
	}{
		{"seed0201", fernhill, "202", "Lea Brandt", plusnet, "116123", a3, e3},
		{"seed0202", sales, "400", "Tobias Lang", telekom, "+498001110111", a4, e4},
	} {
		start := h.answered.Add(-3 * time.Second)
		recs = append(recs, engine.CallRecord{ID: h.id, Direction: engine.DirectionOutbound, DepartmentID: h.dept, TrunkID: h.trunk,
			StartedAt: start, AnsweredAt: h.answered, EndedAt: h.ended, Outcome: engine.OutcomeAnswered,
			EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal, OutsideFor: id(h.ext), OutsideNumber: h.number,
			From:       engine.Party{ExtensionID: id(h.ext), Extension: h.ext, Name: h.name},
			To:         engine.Party{Number: h.number, TrunkID: h.trunk},
			AnsweredBy: &engine.Party{Number: h.number, TrunkID: h.trunk},
			Segments:   []engine.Segment{{Kind: "talk", TrunkID: h.trunk, StartedAt: h.answered, EndedAt: h.ended, Result: "answered"}}})
	}
	step := func(at time.Time, kind engine.TraceKind, target engine.DestinationKind, id, result string, cause int) engine.TraceStep {
		return engine.TraceStep{At: at, Kind: kind, Target: engine.Ref{Kind: target, ID: id}, Result: result, Cause: cause}
	}
	in := func(d int) time.Time { return at.Add(ms(d)) }
	recs[0].Trace = []engine.TraceStep{
		step(in(0), engine.TraceNumber, "", "", engine.TraceKnown, 0),
		step(in(0), engine.TraceIncomingLine, engine.TargetTrunk, plusnet, engine.TraceTaken, 0),
		step(in(10), engine.TraceDestination, engine.DestinationExtension, id("202"), "", 0),
	}
	if rules, _, err := calling.ListOutboundRules(ctx, tx, access.Scope{All: true}, 10, 0); err == nil && len(rules) > 0 {
		rule := fmt.Sprint(rules[0].ID)
		recs[1].OutboundRuleID = rule
		out := func(d int) time.Time { return recs[1].StartedAt.Add(ms(d)) }
		recs[1].Trace = []engine.TraceStep{
			step(out(0), engine.TraceDialled, "", "", string(engine.DecideOutbound), 0),
			step(out(0), engine.TraceOutboundRule, engine.TargetOutboundRule, rule, engine.TraceUsed, 0),
			step(out(5), engine.TraceLine, engine.TargetTrunk, plusnet, engine.TraceTried, 0),
			step(out(900), engine.TraceLine, engine.TargetTrunk, plusnet, string(engine.LegUnavailable), int(asterisk.CauseCongestion)),
			step(out(905), engine.TraceLine, engine.TargetTrunk, telekom, engine.TraceTried, 0),
		}
	}
	if err := calling.WriteCalls(ctx, tx, recs); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.calls_seeded", TargetType: "call",
		Details: map[string]any{"calls": len(recs)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d calls in the journal", len(recs)), nil
}
