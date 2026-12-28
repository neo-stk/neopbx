package calling

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The journal adds the steps of a trace as they come, keeps those a server
// before a restart wrote, takes the rule's name off once the call is one to
// a help line, and drops the trace with the call (#537).
func TestTheJournalKeepsATraceAsLongAsItsCall(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
		step := func(s int, kind engine.TraceKind, target engine.DestinationKind, id string) engine.TraceStep {
			return engine.TraceStep{At: at.Add(time.Duration(s) * time.Second), Kind: kind, Target: engine.Ref{Kind: target, ID: id}}
		}
		save := func(helpLine bool, steps ...engine.TraceStep) string {
			t.Helper()
			f.tx(func(tx *store.Tx) error {
				return WriteCalls(f.ctx, tx, []engine.CallRecord{{ID: "c1", Direction: engine.DirectionOutbound, StartedAt: at,
					HelpLine: helpLine, OutboundRuleID: "7", Trace: steps}})
			})
			rows, err := db.Query(f.ctx, `SELECT kind, target_kind, target_id FROM call_trace WHERE call_id = 'c1' ORDER BY at, position`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var out []string
			for rows.Next() {
				var k, tk, id string
				if err := rows.Scan(&k, &tk, &id); err != nil {
					t.Fatal(err)
				}
				out = append(out, fmt.Sprintf("%s %s:%s", k, tk, id))
			}
			return strings.Join(out, ", ")
		}
		rule, line := step(0, engine.TraceOutboundRule, engine.TargetOutboundRule, "7"), step(1, engine.TraceLine, engine.TargetTrunk, "3")
		save(false, rule)
		if got := save(false, rule, line); got != "outbound_rule outbound_rule:7, line trunk:3" {
			t.Fatalf("the trace: %s", got)
		}
		// A server that took the call over knows only its own steps
		if got := save(false, step(9, engine.TraceDestination, engine.DestinationExtension, "5")); got !=
			"outbound_rule outbound_rule:7, line trunk:3, destination extension:5" {
			t.Errorf("after a restart: %s", got)
		}
		if got := save(true, step(12, engine.TraceOutboundRule, engine.TargetOutboundRule, "7")); strings.Contains(got, "outbound_rule:7") {
			t.Errorf("a call to a help line names its rule: %s", got)
		}
		var rule7 string
		if err := db.QueryRow(f.ctx, `SELECT outbound_rule_id FROM calls WHERE id = 'c1'`).Scan(&rule7); err != nil || rule7 != "" {
			t.Errorf("the journal names the rule of a call to a help line: %q %v", rule7, err)
		}
		// The address of a call from a blocked one, for those who see the server's
		if got := save(true, step(15, engine.TraceBlockedAddress, engine.TargetAddress, "192.0.2.66")); !strings.HasSuffix(got, "blocked_address address:192.0.2.66") {
			t.Errorf("a call from a blocked address: %s", got)
		}
		for _, all := range []bool{true, false} {
			steps, err := CallTrace(f.ctx, db, "c1", TraceAccess{ServerWide: all, May: func(string, int64) bool { return true }, Trunk: func(Trunk) bool { return true }})
			if err != nil {
				t.Fatal(err)
			}
			if s := steps[len(steps)-1]; s.Hidden == all || (s.TargetName == "192.0.2.66") != all || (s.TargetID == "") == all {
				t.Errorf("the address, seen by somebody with the whole server %v: %+v", all, s)
			}
		}
		if _, err := db.Exec(f.ctx, `DELETE FROM calls WHERE id = 'c1'`); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM call_trace`).Scan(&n); err != nil || n != 0 {
			t.Errorf("%d steps are left of a deleted call: %v", n, err)
		}
	})
}
