package main

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestTheSampleWeekHasEveryKindOfCallWithItsLegs(t *testing.T) {
	t.Parallel()
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		if err := mark(ctx, db); err != nil {
			t.Fatal(err)
		}
		if err := seed(ctx, db, testSecret, filepath.Join(t.TempDir(), "secrets"), &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		calls, total, err := calling.ListCalls(ctx, db, access.Scope{All: true}, calling.CallFilter{}, 500, 0)
		if err != nil {
			t.Fatal(err)
		}
		logCalls := 0
		for _, c := range calls {
			if len(c.ID) >= 3 && c.ID[:3] == "log" {
				logCalls++
			}
		}
		if logCalls != 5*len(callLogPlan) || total < logCalls+4 {
			t.Errorf("%d calls of the sample week, %d in the journal", logCalls, total)
		}
		outcomes := map[string]int{}
		for _, c := range calls {
			outcomes[c.Outcome]++
			if len(c.ID) < 3 || c.ID[:3] != "log" {
				continue
			}
			full, found, err := calling.GetCall(ctx, db, c.ID)
			if err != nil || !found {
				t.Fatalf("call %s: %v", c.ID, err)
			}
			if len(full.Legs) != 2 || len(full.Segments) == 0 {
				t.Errorf("call %s has %d legs and %d segments", c.ID, len(full.Legs), len(full.Segments))
			}
			if c.DepartmentID == "" || (c.Direction == "inbound" && c.TrunkID == "") {
				t.Errorf("call %s: department %q, trunk %q", c.ID, c.DepartmentID, c.TrunkID)
			}
		}
		for _, o := range []string{"answered", "no_answer", "busy", "cancelled", "trunks_failed"} {
			if outcomes[o] == 0 {
				t.Errorf("no call with the outcome %s: %v", o, outcomes)
			}
		}
	})
}
