package calling

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A record of a call to a help line is stored without the number: when
// the engine marked it, and when a record names a help line without the
// mark (the store's own check). The database keeps no form of it, so no
// dump or backup carries it; an ordinary outside number stays (decision
// P86).
func TestTheStoreKeepsNoNumberOfAHelpLine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
		rec := func(id, number string, marked bool) engine.CallRecord {
			return engine.CallRecord{ID: id, Direction: engine.DirectionOutbound, DepartmentID: idText(f.main), TrunkID: "1",
				StartedAt: start, AnsweredAt: start.Add(2 * time.Second), EndedAt: start.Add(time.Minute), HelpLine: marked,
				Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal,
				From:          engine.Party{ExtensionID: "7", Extension: "201", Name: "Ext 201"},
				To:            engine.Party{Number: number, Name: "Matching contact", TrunkID: "1"},
				AnsweredBy:    &engine.Party{Number: number, TrunkID: "1"},
				OutsideFor:    "7",
				OutsideNumber: number,
				Legs: []engine.LegRecord{{Channel: asterisk.ChannelID(id + "-0"), Role: engine.RoleCaller, ExtensionID: "7", Number: "201", StartedAt: start},
					{Channel: asterisk.ChannelID(id + "-1"), Role: engine.RoleCallee, TrunkID: "1", Number: number, StartedAt: start}},
			}
		}
		f.tx(func(tx *store.Tx) error {
			return WriteCalls(f.ctx, tx, []engine.CallRecord{
				rec("help1", "+49116123", true),
				rec("help2", "+498001110111", false),
				rec("help3", "116 111", false),
				rec("plain", "+493023125991", false),
			})
		})
		for _, id := range []string{"help1", "help2", "help3"} {
			c, found, err := GetCall(f.ctx, db, id)
			if err != nil || !found {
				t.Fatal(id, found, err)
			}
			b, _ := json.Marshal(c)
			if !c.HelpLine || c.ToNumber != "" || c.ToName != "" || strings.Contains(string(b), "116") || strings.Contains(string(b), "8001110111") {
				t.Errorf("%s: %s", id, b)
			}
			if c.FromExtensionID != "7" || c.TalkMS != 58000 {
				t.Errorf("%s lost its place in the log: %s", id, b)
			}
		}
		var leaks int
		if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM calls WHERE to_number <> '' AND help_line = 1 OR outside_number LIKE '%116%'
			OR outside_number LIKE '%8001110111%'`).Scan(&leaks); err != nil {
			t.Fatal(err)
		}
		var legLeaks int
		if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM call_legs WHERE number LIKE '%116%' OR number LIKE '%8001110111%'`).Scan(&legLeaks); err != nil {
			t.Fatal(err)
		}
		if leaks != 0 || legLeaks != 0 {
			t.Errorf("the database keeps a help line's number: %d calls, %d legs", leaks, legLeaks)
		}
		plain, _, err := GetCall(f.ctx, db, "plain")
		if err != nil || plain.HelpLine || plain.ToNumber != "+493023125991" {
			t.Errorf("an ordinary call: %+v %v", plain, err)
		}
		// A help line is no internal number.
		for _, n := range []string{"116123", "116111"} {
			wantProblem(t, f.try(func(tx *store.Tx) error {
				_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: n, DepartmentID: f.main, Name: "X", Enabled: true})
				return err
			}), ErrNumberInvalid)
		}
	})
}

// With a site in France, a record that names one of France's help lines
// in E.164, the form in which such a line goes out from the site (#2477),
// is stored without the number even when the engine did not mark it. A
// French number that is no help line stays.
func TestTheStoreKeepsNoNumberOfASitesHelpLine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if _, err := db.Exec(f.ctx, `INSERT INTO sites (name, country, created_at, updated_at) VALUES ('Lyon', 'FR', ?, ?)`, "2026-12-21T00:00:00Z", "2026-12-21T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
		start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
		rec := func(id, number string) engine.CallRecord {
			return engine.CallRecord{ID: id, Direction: engine.DirectionOutbound, DepartmentID: idText(f.main), TrunkID: "1",
				StartedAt: start, EndedAt: start.Add(time.Minute), Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
				From: engine.Party{ExtensionID: "7", Extension: "201"}, To: engine.Party{Number: number}, OutsideFor: "7", OutsideNumber: number}
		}
		f.tx(func(tx *store.Tx) error {
			return WriteCalls(f.ctx, tx, []engine.CallRecord{rec("help", "+333919"), rec("plain", "+33199006000")})
		})
		help, _, err := GetCall(f.ctx, db, "help")
		if err != nil || !help.HelpLine || help.ToNumber != "" {
			t.Errorf("a French help line: %+v %v", help, err)
		}
		plain, _, err := GetCall(f.ctx, db, "plain")
		if err != nil || plain.HelpLine || plain.ToNumber != "+33199006000" {
			t.Errorf("an ordinary French number: %+v %v", plain, err)
		}
	})
}

// An audit entry of a call started through the API or click to call keeps
// no number of a help line of a site's own country either (#2477): the
// entry does not know where the phone is, so any country in use counts.
func TestAnAuditEntryKeepsNoNumberOfASitesHelpLine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if _, err := db.Exec(f.ctx, `INSERT INTO sites (name, country, created_at, updated_at) VALUES ('Lyon', 'FR', ?, ?)`, "2026-12-21T00:00:00Z", "2026-12-21T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"3919", "39 19", "+333919", "116123"} {
			if d := AuditNumber(f.ctx, db, nil, n); d["help_line"] != true || d["number"] != nil {
				t.Errorf("%s: %v", n, d)
			}
		}
		if d := AuditNumber(f.ctx, db, nil, "+493023125991"); d["number"] != "+493023125991" || d["help_line"] != nil {
			t.Errorf("an ordinary number: %v", d)
		}
	})
}
