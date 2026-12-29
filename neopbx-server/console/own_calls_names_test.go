package console

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A person's own calls name a number by the phonebooks as they are now
// (#3379): a contact saved after the call names it, the personal one before
// the company's, and nobody else sees a name from somebody's own book.
func TestOwnCallsNameANumberByThePhonebooksOfToday(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		people, ext := map[string]*client{}, map[string]string{}
		for i, name := range []string{"mia", "ben"} {
			id := s.addUser(owner, name, dept, "user")
			ext[name] = owner.do("POST", "/api/extensions", map[string]any{"number": []string{"301", "302"}[i], "name": name, "account_id": id}).
				want(t, 201, "extension").data()["id"].(string)
			people[name] = s.login(name, name+"-password", []string{"192.0.2.171", "192.0.2.172"}[i])
		}
		const caller, called, hidden = "+493023125331", "+493023125332", "+493023125333"
		at := time.Now().UTC().Add(-48 * time.Hour)
		outside := func(number, name string) engine.Party { return engine.Party{Number: number, Name: name} }
		record := func(id string, from, to engine.Party, direction engine.Direction, anonymous bool) engine.CallRecord {
			return engine.CallRecord{ID: id, Direction: direction, DepartmentID: dept, StartedAt: at, EndedAt: at.Add(time.Second),
				Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedByCaller, From: from, To: to, Anonymous: anonymous}
		}
		mia := engine.Party{ExtensionID: ext["mia"], Number: "301", Name: "mia"}
		ben := engine.Party{ExtensionID: ext["ben"], Number: "302", Name: "ben"}
		if err := db.InTx(context.Background(), func(tx *store.Tx) error {
			return calling.WriteCalls(context.Background(), tx, []engine.CallRecord{
				record("in", outside(caller, "FERNHILL GMBH"), mia, engine.DirectionInbound, false),
				record("out", mia, outside(called, ""), engine.DirectionOutbound, false),
				record("hidden", outside(hidden, ""), mia, engine.DirectionInbound, true),
				record("ben", outside(caller, ""), ben, engine.DirectionInbound, false),
			})
		}); err != nil {
			t.Fatal(err)
		}
		names := func(c *client, path string) map[string]string {
			t.Helper()
			out := map[string]string{}
			for _, it := range c.do("GET", path, nil).want(t, 200, path).items() {
				call := it.(map[string]any)
				key := "from_name"
				if call["direction"] == string(engine.DirectionOutbound) {
					key = "to_name"
				}
				out[call["id"].(string)] = call[key].(string)
			}
			return out
		}
		check := func(what string, c *client, path string, want map[string]string) {
			t.Helper()
			got := names(c, path)
			for id, name := range want {
				if got[id] != name {
					t.Errorf("%s: the call %q is with %q, want %q", what, id, got[id], name)
				}
			}
		}
		save := func(c *client, scope, first string, numbers ...string) {
			t.Helper()
			body := map[string]any{"scope": scope, "first_name": first, "numbers": []any{}}
			if scope == "company" {
				body["department_id"] = dept
			}
			for i, n := range numbers {
				body["numbers"] = append(body["numbers"].([]any), map[string]any{"kind": []string{"work", "mobile", "home"}[i], "number": n})
			}
			c.do("POST", "/api/phonebook", body).want(t, 201, first)
		}
		const own = "/api/calls?own=true"
		check("before", people["mia"], own, map[string]string{"in": "FERNHILL GMBH", "out": "", "hidden": ""})
		save(owner, "company", "Company", caller)
		check("a company contact", people["mia"], own, map[string]string{"in": "Company", "out": ""})
		save(people["mia"], "personal", "Greta", caller, called, hidden)
		check("a personal contact", people["mia"], own, map[string]string{"in": "Greta", "out": "Greta", "hidden": ""})
		check("somebody else", people["ben"], own, map[string]string{"ben": "Company"})
		check("the call log", owner, "/api/calls", map[string]string{"in": "FERNHILL GMBH", "out": "", "ben": ""})
	})
}
