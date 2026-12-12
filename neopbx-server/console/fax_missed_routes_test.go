package console

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A call fax detection took from Alice's ringing phone counts as her
// missed call when no page arrived, and says so (missed_as_fax); one that
// brought a fax does not (#1461, docs/fax.md).
func TestACallMissedAsAFaxIsAMissedCall(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		dept := defaultDepartment(t, owner)
		aliceID := ls.addUser(owner, "alice", dept, "user")
		aliceExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice", "department_id": dept, "account_id": aliceID}).
			want(t, 201, "alice ext").data()["id"].(string)
		base := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
		faxCall := func(id, detail string, at time.Time) engine.CallRecord {
			return engine.CallRecord{
				ID: id, Direction: engine.DirectionInbound, DepartmentID: dept,
				StartedAt: at, AnsweredAt: at.Add(2 * time.Second), EndedAt: at.Add(40 * time.Second),
				From: engine.Party{Number: "+493023125950"}, To: engine.Party{ExtensionID: aliceExt, Number: "201", Name: "Alice"},
				Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedBySystem,
				Legs: []engine.LegRecord{{Channel: asterisk.ChannelID(id + "-a"), Role: engine.RoleCallee, ExtensionID: aliceExt, StartedAt: at,
					EndedAt: at.Add(time.Second), Result: engine.LegAnsweredElsewhere}},
				Segments: []engine.Segment{
					{Kind: engine.SegmentFaxDetect, StartedAt: at, EndedAt: at.Add(time.Second), Result: engine.FaxHeard, Detail: detail,
						Target: engine.Ref{Kind: engine.DestinationFax, ID: "1"}},
					{Kind: engine.SegmentFax, StartedAt: at.Add(2 * time.Second), EndedAt: at.Add(40 * time.Second), Result: "fax_failed"},
				},
			}
		}
		recs := []engine.CallRecord{faxCall("fax-no-page", engine.FaxMissed, base), faxCall("fax-with-pages", "", base.Add(time.Minute))}
		if err := db.InTx(context.Background(), func(tx *store.Tx) error { return calling.WriteCalls(context.Background(), tx, recs) }); err != nil {
			t.Fatal(err)
		}
		alice := ls.login("alice", "alice-password", "192.0.2.141")
		if got := alice.do("GET", "/api/me/missed-calls", nil).want(t, 200, "missed").data(); got["unseen"] != float64(1) {
			t.Fatalf("unseen %v, want the call without a page", got)
		}
		items := owner.do("GET", "/api/calls?missed=true", nil).want(t, 200, "missed list").items()
		if len(items) != 1 || items[0].(map[string]any)["id"] != "fax-no-page" || items[0].(map[string]any)["missed_as_fax"] != true {
			t.Fatalf("missed calls %v", items)
		}
		if got := owner.do("GET", "/api/calls/fax-with-pages", nil).want(t, 200, "fax with pages").data(); got["missed_as_fax"] != false {
			t.Fatalf("a fax with pages is missed: %v", got["missed_as_fax"])
		}
	})
}
