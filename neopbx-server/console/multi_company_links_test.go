package console

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

// linkedCompanies are two companies, A (the default department) and B,
// with links across them made while multi-company mode was off: Carl of
// B is a member of A's shared voicemail and fax boxes, an agent and a
// supervisor of A's queue, and in a group chat Ana of A made, and Ana and
// Carl have a direct chat. Ana and Bea of A are in all of it too. The
// mode is on when newLinkedCompanies returns (#766).
type linkedCompanies struct {
	t                       *testing.T
	s                       *server
	db                      *store.DB
	owner, ana, bea, carl   *client
	a, b                    string
	anaID, beaID, carlID    string
	anaExt, beaExt, carlExt string
	vmBox, faxBox, queue    string
	group, direct           string
	switchOn                answer
}

func newLinkedCompanies(t *testing.T, s *server, db *store.DB) *linkedCompanies {
	t.Helper()
	w := &linkedCompanies{t: t, s: s, db: db, owner: s.setup()}
	w.a = defaultDepartment(t, w.owner)
	w.b = w.s.department(w.owner, "Company B")
	person := func(user, number, dept string) (string, string, *client) {
		id := s.addUser(w.owner, user, dept, "user")
		ext := w.owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": user, "account_id": id,
			"department_id": dept}).want(t, 201, "extension "+user).data()["id"].(string)
		return id, ext, s.login(user, user+"-password", "192.0.2."+number[1:])
	}
	w.anaID, w.anaExt, w.ana = person("ana", "201", w.a)
	w.beaID, w.beaExt, w.bea = person("bea", "202", w.a)
	w.carlID, w.carlExt, w.carl = person("carl", "301", w.b)
	w.vmBox = w.owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "600", "name": "Team messages", "department_id": w.a,
		"members": []string{w.anaExt, w.beaExt}}).want(t, 201, "voicemail box").data()["id"].(string)
	w.faxBox = w.owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Team fax", "kind": "shared", "department_id": w.a,
		"number": "889", "member_ids": []string{w.anaID, w.beaID}}).want(t, 201, "fax box").data()["id"].(string)
	w.queue = w.owner.do("POST", "/api/queues", map[string]any{"number": "701", "name": "Support", "department_id": w.a,
		"agents": []map[string]any{{"extension_id": w.beaExt}}}).want(t, 201, "queue").data()["id"].(string)
	w.owner.do("PUT", "/api/queues/"+w.queue+"/supervisors", map[string]any{"extension_ids": []string{w.beaExt}}).want(t, 200, "supervisor")
	// The links into company B, as they were saved before the switch
	now := store.TimeValue(time.Now())
	w.exec(`INSERT INTO voicemail_box_members (box_id, extension_id) VALUES (?, ?)`, w.vmBox, w.carlExt)
	w.exec(`INSERT INTO fax_box_members (box_id, account_id) VALUES (?, ?)`, w.faxBox, w.carlID)
	w.exec(`INSERT INTO queue_agents (queue_id, extension_id, position) VALUES (?, ?, 2)`, w.queue, w.carlExt)
	w.exec(`INSERT INTO queue_supervisors (queue_id, extension_id) VALUES (?, ?)`, w.queue, w.carlExt)
	group, err := db.Insert(context.Background(), `INSERT INTO chat_conversations (kind, title, created_by, state, created_at, updated_at)
		VALUES ('group', 'Launch', ?, 'open', ?, ?)`, w.anaID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := db.Insert(context.Background(), `INSERT INTO chat_conversations (kind, direct_key, created_by, state, created_at, updated_at)
		VALUES ('direct', ?, ?, 'open', ?, ?)`, w.anaID+":"+w.carlID, w.anaID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	w.group, w.direct = strconv.FormatInt(group, 10), strconv.FormatInt(direct, 10)
	for _, m := range [][2]string{{w.group, w.anaID}, {w.group, w.beaID}, {w.group, w.carlID}, {w.direct, w.anaID}, {w.direct, w.carlID}} {
		w.exec(`INSERT INTO chat_members (conversation_id, account_id, role, joined_at) VALUES (?, ?, 'member', ?)`, m[0], m[1], now)
	}
	w.owner.stepUp(ownerPassword)
	w.switchOn = w.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode on")
	return w
}

func (w *linkedCompanies) exec(query string, args ...any) {
	w.t.Helper()
	if _, err := w.db.Exec(context.Background(), query, args...); err != nil {
		w.t.Fatal(err)
	}
}

// moveToB moves the account from company A to company B, the way an
// admin does it: out of A's department, into B's. It returns the answer
// of leaving A.
func (w *linkedCompanies) moveToB(id string) map[string]any {
	w.t.Helper()
	left := w.owner.do("DELETE", "/api/departments/"+w.a+"/members/"+id, nil).want(w.t, 200, "leave A").data()
	w.owner.do("PUT", "/api/departments/"+w.b+"/members/"+id, map[string]any{"role": "user"}).want(w.t, 200, "join B")
	return left
}

func id64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func itemIDs(a answer) []string {
	var out []string
	for _, it := range a.items() {
		m := it.(map[string]any)
		id, _ := m["id"].(string)
		if q, ok := m["queue_id"].(string); ok {
			id = q
		}
		out = append(out, id)
	}
	return out
}

func TestACompanyLinkGrantsNoVoicemail(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		reads := func(c *client) bool {
			mine := slices.Contains(itemIDs(c.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "my boxes")), w.vmBox)
			got := c.do("GET", "/api/voicemail/boxes/"+w.vmBox, nil).status
			if mine != (got == 200) {
				t.Errorf("my boxes lists the box %v, reading it answers %d", mine, got)
			}
			return got == 200
		}
		// Read: Carl's extension is a member of A's box, Carl reads none of it
		if reads(w.carl) || !reads(w.ana) {
			t.Error("carl reads A's box, or ana does not")
		}
		// Delivery: a new message wakes the phones of A's members only
		accounts, err := mobilepush.VoicemailAccounts(context.Background(), db, id64(t, w.vmBox))
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(accounts)
		if want := []int64{id64(t, w.anaID), id64(t, w.beaID)}; !slices.Equal(accounts, want) {
			t.Errorf("a new message is for %v, want %v", accounts, want)
		}
		// Moved: Bea leaves for company B and reads nothing of A's box
		// from that moment
		w.moveToB(w.beaID)
		if reads(w.bea) {
			t.Error("bea still reads A's box after the move")
		}
	})
}

func TestACompanyLinkGrantsNoChat(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		reads := func(c *client, conv string) bool {
			listed := slices.Contains(itemIDs(c.do("GET", "/api/chat/conversations", nil).want(t, 200, "conversations")), conv)
			got := c.do("GET", "/api/chat/conversations/"+conv, nil).status
			if listed != (got == 200) {
				t.Errorf("the list has %s %v, reading it answers %d", conv, listed, got)
			}
			return got == 200
		}
		// Read: the direct chat across companies is gone for both; the
		// group stays with the company of Ana, who made it
		if reads(w.carl, w.direct) || reads(w.ana, w.direct) {
			t.Error("the direct chat between the companies is readable")
		}
		if reads(w.carl, w.group) || !reads(w.bea, w.group) {
			t.Error("carl reads A's group, or bea does not")
		}
		// Delivery: a message in the group reaches A's members only
		sub := w.s.srv.Deps().Bus.SubscribeBuffered(live.BusType, 64)
		defer w.s.srv.Deps().Bus.Unsubscribe(sub)
		w.ana.do("POST", "/api/chat/conversations/"+w.group+"/messages", map[string]any{"body": "Launch at nine"}).want(t, 201, "message")
		var to []int64
		for len(to) == 0 {
			select {
			case ev := <-sub.Ch:
				if m, ok := ev.Payload.(*live.Message); ok && m.Type == live.TypeChatMessage {
					to = m.Audience.Accounts
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no chat message on the bus")
			}
		}
		if slices.Contains(to, id64(t, w.carlID)) || !slices.Contains(to, id64(t, w.beaID)) {
			t.Errorf("the message goes to %v", to)
		}
		// Moved: Bea leaves for company B and loses the group at once
		w.moveToB(w.beaID)
		if reads(w.bea, w.group) {
			t.Error("bea still reads A's group after the move")
		}
	})
}

func TestACompanyLinkGrantsNoFaxes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		reads := func(c *client) bool { return c.do("GET", "/api/fax/boxes/"+w.faxBox, nil).status == 200 }
		// Read
		if reads(w.carl) || !reads(w.ana) {
			t.Error("carl reads A's fax box, or ana does not")
		}
		// Delivery: the readers the push, the live events and the mail of
		// a received fax go to
		box, err := fax.GetBox(context.Background(), db, id64(t, w.faxBox))
		if err != nil {
			t.Fatal(err)
		}
		readers, err := fax.Readers(context.Background(), db, box)
		if err != nil {
			t.Fatal(err)
		}
		if want := []int64{id64(t, w.anaID), id64(t, w.beaID)}; !slices.Equal(readers, want) {
			t.Errorf("a received fax goes to %v, want %v", readers, want)
		}
		// Moved
		w.moveToB(w.beaID)
		if reads(w.bea) {
			t.Error("bea still reads A's fax box after the move")
		}
	})
}

func TestACompanyLinkGrantsNoQueue(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		sees := func(c *client) (agent, supervises bool) {
			agent = slices.Contains(itemIDs(c.do("GET", "/api/me/queues", nil).want(t, 200, "my queues")), w.queue)
			supervises = slices.Contains(itemIDs(c.do("GET", "/api/supervisor/queues", nil).want(t, 200, "supervised queues")), w.queue)
			return agent, supervises
		}
		// Read: Carl is an agent and a supervisor of A's queue on paper
		if agent, sup := sees(w.carl); agent || sup {
			t.Errorf("carl sees A's queue as agent %v, as supervisor %v", agent, sup)
		}
		if agent, sup := sees(w.bea); !agent || !sup {
			t.Errorf("bea sees A's queue as agent %v, as supervisor %v", agent, sup)
		}
		// Delivery: the queue's live numbers reach A's supervisor and
		// agent only
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		bus := events.NewBus()
		sub := bus.SubscribeBuffered(live.BusType, 64)
		go supervisor.PushQueues(ctx, db, bus)
		changed := func(waiting string) *live.Message {
			for tries := 0; tries < 100; tries++ {
				bus.Publish(events.Event{Type: queuestore.EventQueueChanged, Data: map[string]string{"queue_id": w.queue, "waiting": waiting}})
				select {
				case ev := <-sub.Ch:
					if m, _ := ev.Payload.(*live.Message); m != nil {
						return m
					}
				case <-time.After(50 * time.Millisecond):
				}
			}
			t.Fatal("no queue.changed")
			return nil
		}
		// reaches says whether the message reaches the agent's extension
		reaches := func(m *live.Message, ext string) bool { return m.For != nil && m.For(false, ext) != nil }
		m := changed("1")
		if !slices.Equal(m.Audience.Extensions, []string{w.beaExt}) || reaches(m, w.carlExt) || !reaches(m, w.beaExt) {
			t.Errorf("queue.changed goes to supervisors %v, agent carl %v", m.Audience.Extensions, reaches(m, w.carlExt))
		}
		// Moved: Bea leaves for company B. Her extension stays A's
		// supervisor and agent without her, so the next queue.changed,
		// right after the move, reaches nothing of hers
		w.moveToB(w.beaID)
		if a := w.bea.do("GET", "/api/me/queues", nil); a.status != 409 || a.code() != "queue_no_extension" {
			t.Errorf("after the move bea's queues: %d %s", a.status, a.raw)
		}
		if slices.Contains(itemIDs(w.bea.do("GET", "/api/supervisor/queues", nil).want(t, 200, "supervised queues")), w.queue) {
			t.Error("after the move bea supervises A's queue")
		}
		var holder *int64
		if err := db.QueryRow(context.Background(), `SELECT account_id FROM extensions WHERE id = ?`, w.beaExt).Scan(&holder); err != nil {
			t.Fatal(err)
		}
		if m := changed("2"); holder != nil || reaches(m, w.carlExt) {
			t.Errorf("after the move queue.changed goes to supervisors %v, bea's old extension is held by %v", m.Audience.Extensions, holder)
		}
	})
}

// A scheduled report of company A goes to A's recipients only.
func TestACompanyLinkGetsNoScheduledReport(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		w := newLinkedCompanies(t, s, db)
		configureMail(t, w.owner, fake)
		w.exec(`UPDATE accounts SET email = username || '@fernhill.example'`)
		w.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": false}).want(t, 200, "mode off")
		id := w.owner.do("POST", "/api/report-schedules", map[string]any{"name": "Daily calls", "report_id": "calls_by_extension",
			"frequency": "daily", "department_id": w.a, "recipient_ids": []string{w.anaID, w.carlID}}).want(t, 201, "schedule").data()["id"].(string)
		w.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "mode on")
		sent := func() any {
			run := w.owner.do("POST", "/api/report-schedules/"+id+"/send", nil).want(t, 200, "send").data()
			return run["recipient_count"]
		}
		// Delivery
		if got := sent(); got != 1.0 {
			t.Errorf("the report went to %v recipients, want ana alone", got)
		}
		// Moved
		w.moveToB(w.anaID)
		if got := sent(); got != 0.0 {
			t.Errorf("after ana's move the report went to %v recipients", got)
		}
	})
}

// With the mode off again every link counts as before.
func TestCompanyLinksCountAgainWithTheModeOff(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		w.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": false}).want(t, 200, "mode off")
		for path, what := range map[string]string{"/api/voicemail/boxes/" + w.vmBox: "voicemail box", "/api/fax/boxes/" + w.faxBox: "fax box",
			"/api/chat/conversations/" + w.group: "group", "/api/chat/conversations/" + w.direct: "direct chat"} {
			w.carl.do("GET", path, nil).want(t, 200, "carl reads the "+what)
		}
	})
}

// Switching the mode on writes what stopped counting, per area.
func TestSwitchingCompaniesOnAuditsTheInactiveLinks(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		newLinkedCompanies(t, newServer(t, db, nil), db)
		var raw string
		if err := db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'settings.multi_company_links_inactive'`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var got struct{ Links map[string]int }
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err)
		}
		want := map[string]int{"voicemail_box_members": 1, "fax_box_members": 1, "chat_members": 3, "queue_supervisors": 1, "queue_agents": 1,
			"report_recipients": 0, "device_keys": 0}
		if len(got.Links) != len(want) {
			t.Errorf("links: %v", got.Links)
		}
		for area, n := range want {
			if got.Links[area] != n {
				t.Errorf("%s: %d inactive, want %d", area, got.Links[area], n)
			}
		}
	})
}

// The mode does not go on while an account is in two departments or two
// number ranges overlap; the refusal names them.
func TestSwitchingCompaniesOnNamesWhatStandsInTheWay(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		id := s.addUser(owner, "mira", sales, "user")
		owner.do("PUT", "/api/departments/"+support+"/members/"+id, map[string]any{"role": "user"}).want(t, 200, "second department")
		owner.stepUp(ownerPassword)
		on := func() answer {
			return owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true})
		}
		if a := on(); a.status != 409 || a.code() != "many_memberships" || !strings.Contains(a.errText(), "(mira)") {
			t.Errorf("an account in two departments: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/departments/"+support+"/members/"+id, nil).want(t, 200, "one department")
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"number_range_start": "100", "number_range_end": "199"}).want(t, 200, "sales range")
		if _, err := db.Exec(context.Background(), `UPDATE departments SET number_range_start = '150', number_range_end = '249' WHERE id = ?`, support); err != nil {
			t.Fatal(err)
		}
		if a := on(); a.status != 409 || a.code() != "number_ranges_overlap" || !strings.Contains(a.errText(), "Sales 100-199 / Support 150-249") {
			t.Errorf("overlapping ranges: %d %s", a.status, a.raw)
		}
	})
}

// A group a system role made without a department belongs to no single
// company: once its members are in two companies, they lose it, and the
// system role keeps it.
func TestAGroupAcrossCompaniesMadeByTheHostIsGoneForItsMembers(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		w.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": false}).want(t, 200, "mode off")
		ownerID := w.owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		now := store.TimeValue(time.Now())
		id, err := db.Insert(context.Background(), `INSERT INTO chat_conversations (kind, title, created_by, state, created_at, updated_at)
			VALUES ('group', 'Partners', ?, 'open', ?, ?)`, ownerID, now, now)
		if err != nil {
			t.Fatal(err)
		}
		group := strconv.FormatInt(id, 10)
		for _, m := range []string{ownerID, w.beaID, w.carlID} {
			w.exec(`INSERT INTO chat_members (conversation_id, account_id, role, joined_at) VALUES (?, ?, 'member', ?)`, group, m, now)
		}
		w.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "mode on")
		for name, c := range map[string]*client{"bea": w.bea, "carl": w.carl} {
			if a := c.do("GET", "/api/chat/conversations/"+group, nil); a.status != 404 {
				t.Errorf("%s reads the group across companies: %d", name, a.status)
			}
		}
		w.owner.do("GET", "/api/chat/conversations/"+group, nil).want(t, 200, "the owner reads the group")
	})
}
