package console

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// After an extension goes to someone else, the previous person's calls are
// not the new person's own: marking one seen answers as for a call that is
// not theirs, and the caller lookup does not count it.
func TestAnExtensionsEarlierCallsAreNotTheNewPersons(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		owner.stepUp(ownerPassword)
		sales := server.department(owner, "Sales")
		ada := server.addUser(owner, "ada", sales, "user")
		ben := server.addUser(owner, "ben", sales, "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Desk", "department_id": sales, "account_id": ada}).
			want(t, 201, "extension").data()["id"].(string)

		at := time.Now().UTC().Add(-time.Hour)
		j := calling.NewJournal(db)
		if err := j.Save(context.Background(), engine.CallRecord{ID: "earlier", Direction: engine.DirectionInbound, DepartmentID: sales,
			StartedAt: at, EndedAt: at.Add(time.Minute), Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedByCaller,
			From: engine.Party{Number: "+493023125011"}, To: engine.Party{ExtensionID: ext, Extension: "201"}}); err != nil {
			t.Fatal(err)
		}
		if err := j.Flush(context.Background()); err != nil {
			t.Fatal(err)
		}
		lookup := "/api/phonebook/lookup?number=" + url.QueryEscape("+493023125011")
		adaC := server.login("ada", "ada-password", "192.0.2.31")
		adaC.do("GET", lookup, nil).want(t, 200, "the lookup of the person who had the call")

		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ben}).want(t, 200, "hand over")
		benC := server.login("ben", "ben-password", "192.0.2.32")
		if a := benC.do("POST", "/api/me/missed-calls/seen", map[string]any{"call_id": "earlier"}); a.status != 404 {
			t.Errorf("marking the previous person's call seen: %d", a.status)
		}
		if a := benC.do("GET", lookup, nil); a.status != 404 {
			t.Errorf("the caller lookup counts the previous person's call: %d", a.status)
		}
	})
}
