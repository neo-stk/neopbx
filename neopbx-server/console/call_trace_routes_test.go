package console

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A trace is for whoever sees the call through call.view, and names only
// what they see on its own page: a call of Sales that touched a rule and an
// extension of the head office hides both from the manager of Sales, in one
// company and with a company each (#537).
func TestACallsTraceNamesOnlyWhatTheReaderMaySee(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		rule := func(name, dept string) string {
			t.Helper()
			var id int64
			if err := db.InTx(context.Background(), func(tx *store.Tx) (err error) {
				id, err = tx.Insert(context.Background(), `INSERT INTO outbound_rules (department_id, position, name, created_at, updated_at)
					VALUES (?, 1, ?, '2026-12-04T10:00:00.000Z', '2026-12-04T10:00:00.000Z')`, dept, name)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return fmt.Sprint(id)
		}
		salesRule, mainRule := rule("Sales out", w.sales), rule("Head office out", w.main)
		at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
		var trace []engine.TraceStep
		for i, ref := range []engine.Ref{{Kind: engine.TargetOutboundRule, ID: mainRule}, {Kind: engine.TargetOutboundRule, ID: salesRule},
			{Kind: engine.DestinationExtension, ID: w.office}, {Kind: engine.DestinationExtension, ID: w.salesX}, {Kind: engine.TargetOutboundRule, ID: "99999"}} {
			trace = append(trace, engine.TraceStep{At: at.Add(time.Duration(i) * time.Second), Kind: engine.TraceOutboundRule, Target: ref})
		}
		if err := db.InTx(context.Background(), func(tx *store.Tx) error {
			return calling.WriteCalls(context.Background(), tx, []engine.CallRecord{{ID: "traced", Direction: engine.DirectionOutbound,
				DepartmentID: w.sales, StartedAt: at, From: engine.Party{ExtensionID: w.miraX, Number: "302"}, Trace: trace}})
		}); err != nil {
			t.Fatal(err)
		}
		read := func(c *client) string {
			t.Helper()
			var out []string
			for _, it := range c.do("GET", "/api/calls/traced/trace", nil).want(t, 200, "trace").items() {
				s := it.(map[string]any)
				if s["hidden"] == true && (s["target_id"] != "" || s["target_name"] != "") {
					t.Errorf("a hidden step says what it is: %v", s)
				}
				out = append(out, fmt.Sprintf("%s|%v", s["target_name"], s["hidden"]))
			}
			return strings.Join(out, ", ")
		}
		if got := read(w.owner); got != "Head office out|false, Sales out|false, 201 Reception|false, 301 Sales desk|false, |true" {
			t.Errorf("the owner reads: %s", got)
		}
		const sales = "|true, Sales out|false, |true, 301 Sales desk|false, |true"
		if got := read(w.mira); got != sales {
			t.Errorf("the manager of Sales reads: %s", got)
		}
		if a := w.mira.do("GET", "/api/calls/callmain1/trace", nil); a.status != 404 {
			t.Errorf("the manager of Sales reads the trace of a call of the head office: %d", a.status)
		}
		// Her own call without call.view: the call opens, its trace does not
		benID := w.s.addUser(w.owner, "ben", w.sales, "user")
		ben := w.s.login("ben", "ben-password", "192.0.2.22")
		w.owner.do("PATCH", "/api/extensions/"+w.salesX, map[string]any{"account_id": benID}).want(t, 200, "ben's extension")
		if err := db.InTx(context.Background(), func(tx *store.Tx) error {
			return calling.WriteCalls(context.Background(), tx, []engine.CallRecord{{ID: "bens", Direction: engine.DirectionOutbound,
				DepartmentID: w.sales, StartedAt: time.Now().Add(time.Minute), From: engine.Party{ExtensionID: w.salesX, Number: "301"}, Trace: trace}})
		}); err != nil {
			t.Fatal(err)
		}
		ben.do("GET", "/api/calls/bens", nil).want(t, 200, "ben's own call")
		if a := ben.do("GET", "/api/calls/bens/trace", nil); a.status != 404 {
			t.Errorf("a person without call.view reads a trace: %d %s", a.status, a.raw)
		}
		// Each department a company of its own
		if _, err := db.Exec(context.Background(), `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)
			ON CONFLICT (key) DO UPDATE SET value = '1'`, access.MultiCompanyKey, store.TimeValue(at)); err != nil {
			t.Fatal(err)
		}
		if got := read(w.mira); got != sales {
			t.Errorf("the manager of the company Sales reads: %s", got)
		}
	})
}
