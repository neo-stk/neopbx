package console

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The follow-up list of abandoned queue calls (#309) shows a call to
// exactly the people who see that queue's waiting callers: its agents, its
// supervisors and queue.view in its company. An agent of another queue and
// a person of another company get none of it. A withheld caller shows no
// number and no name. A call a caller later got through on, one older than
// the queue's followup_days, and one someone handled drop off.
func TestTheFollowUpListShowsAnAbandonedCallToWhoSeesItsQueue(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		other := s.department(owner, "Company B")
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`,
			access.MultiCompanyKey, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		person := func(user, number, dept, role string) (string, *client) {
			id := s.addUser(owner, user, dept, role)
			ext := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": user, "account_id": id,
				"department_id": dept}).want(t, 201, "extension "+user).data()["id"].(string)
			return ext, s.login(user, user+"-password", "192.0.2.1")
		}
		anaExt, ana := person("ana", "201", main, "user")
		beaExt, bea := person("bea", "202", main, "user")
		samExt, sam := person("sam", "203", main, "user")
		carlExt, carl := person("carl", "301", other, "manager")
		queue := func(number, dept, agent string) string {
			return owner.do("POST", "/api/queues", map[string]any{"number": number, "name": "Queue " + number, "department_id": dept,
				"agents": []map[string]any{{"extension_id": agent}}}).want(t, 201, "queue "+number).data()["id"].(string)
		}
		qa := queue("701", main, anaExt)
		qb := queue("702", main, beaExt)
		qc := queue("801", other, carlExt)
		owner.do("PUT", "/api/queues/"+qb+"/supervisors", map[string]any{"extension_ids": []string{samExt}}).want(t, 200, "supervisor")

		now := time.Now().UTC()
		call := func(id, dept, queueID, number, name string, anonymous bool, at time.Time, result string, answered bool) {
			anon := 0
			if anonymous {
				anon = 1
			}
			var ans any
			if answered {
				ans = store.TimeValue(at.Add(5 * time.Second))
			}
			if _, err := db.Exec(ctx, `INSERT INTO calls (id, department_id, direction, from_number, from_name, anonymous, outcome,
				started_at, ended_at, answered_at, ring_ms) VALUES (?, ?, 'inbound', ?, ?, ?, 'cancelled', ?, ?, ?, 42000)`,
				id, dept, number, name, anon, store.TimeValue(at), store.TimeValue(at.Add(time.Minute)), ans); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, `INSERT INTO call_segments (call_id, position, kind, started_at, ended_at, result, target_kind, target_id)
				VALUES (?, 0, 'wait', ?, ?, ?, 'queue', ?)`, id, store.TimeValue(at), store.TimeValue(at.Add(time.Minute)), result, queueID); err != nil {
				t.Fatal(err)
			}
		}
		call("c1", main, qa, "+493023125101", "Nora Wagner", false, now.Add(-time.Hour), "abandoned", false)
		call("c2", main, qb, "+493023125102", "Lukas Meyer", false, now.Add(-time.Hour), "abandoned", false)
		call("c3", other, qc, "+493023125103", "Company B caller", false, now.Add(-time.Hour), "abandoned", false)
		call("c4", main, qa, "+493023125104", "Carrier Name", true, now.Add(-2*time.Hour), "abandoned", false)
		call("c5", main, qa, "+493023125105", "Too old", false, now.AddDate(0, 0, -8), "abandoned", false)
		call("c6", main, qa, "+493023125106", "Got through", false, now.Add(-3*time.Hour), "abandoned", false)
		call("c7", main, qa, "+493023125106", "Got through", false, now.Add(-2*time.Hour), "answered", true)

		list := func(c *client) []string {
			var ids []string
			for _, it := range c.do("GET", "/api/me/queue-missed", nil).want(t, 200, "follow-up list").items() {
				ids = append(ids, it.(map[string]any)["call_id"].(string))
			}
			slices.Sort(ids)
			return ids
		}
		for who, want := range map[string][]string{"ana": {"c1", "c4"}, "bea": {"c2"}, "sam": {"c2"}, "carl": {"c3"}} {
			c := map[string]*client{"ana": ana, "bea": bea, "sam": sam, "carl": carl}[who]
			if got := list(c); !slices.Equal(got, want) {
				t.Errorf("%s sees %v, want %v", who, got, want)
			}
		}
		for _, it := range ana.do("GET", "/api/me/queue-missed", nil).want(t, 200, "ana").items() {
			m := it.(map[string]any)
			if m["call_id"] == "c4" && (m["number"] != "" || m["name"] != "") {
				t.Errorf("a withheld caller shows %v", m)
			}
			if m["call_id"] == "c1" && (m["number"] != "+493023125101" || m["queue"].(map[string]any)["number"] != "701") {
				t.Errorf("an entry shows %v", m)
			}
		}

		// Handling: only one's own entries; another queue's answers as missing
		if a := ana.do("POST", "/api/me/queue-missed/c2/handled", nil); a.status != 404 {
			t.Errorf("ana handled bea's queue's call: %d %s", a.status, a.raw)
		}
		if a := carl.do("POST", "/api/me/queue-missed/c1/handled", nil); a.status != 404 {
			t.Errorf("another company handled the call: %d %s", a.status, a.raw)
		}
		ana.do("POST", "/api/me/queue-missed/c1/handled", map[string]any{"called_back": true}).want(t, 200, "handle")
		if got := list(ana); !slices.Equal(got, []string{"c4"}) {
			t.Errorf("after handling ana sees %v", got)
		}
		if a := ana.do("POST", "/api/me/queue-missed/c1/handled", nil); a.status != 404 {
			t.Errorf("handling twice: %d %s", a.status, a.raw)
		}
		// followup_days 0 turns the queue's list off
		owner.do("PATCH", "/api/queues/"+qb, map[string]any{"followup_days": 0}).want(t, 200, "turn off")
		if got := list(bea); len(got) != 0 {
			t.Errorf("with the list off bea sees %v", got)
		}
	})
}
