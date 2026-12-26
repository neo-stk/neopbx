package console

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

// The routes of the call queues, through the whole pipeline.

func TestQueuesAreMadeChangedAndDeletedWithTheirAgents(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		a := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "ext").data()["id"].(string)
		b := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ben"}).want(t, 201, "ext").data()["id"].(string)
		q := owner.do("POST", "/api/queues", map[string]any{
			"number": "801", "name": "Support", "strategy": "round_robin", "wrap_up_seconds": 15,
			"agents": []any{map[string]any{"extension_id": a}, map[string]any{"extension_id": b, "skill": 2, "logged_in": false}},
		}).want(t, 201, "create").data()
		id := q["id"].(string)
		if q["strategy"] != "round_robin" || q["ring_seconds"] != float64(20) || q["stats_reset"] != "daily" ||
			q["timeout_destination"] != nil || len(q["agents"].([]any)) != 2 {
			t.Fatalf("queue %v", q)
		}
		second := q["agents"].([]any)[1].(map[string]any)
		if second["number"] != "202" || second["skill"] != float64(2) || second["logged_in"] != false {
			t.Fatalf("agent %v", second)
		}
		// The number is taken in the number space.
		if a := owner.do("POST", "/api/extensions", map[string]any{"number": "801", "name": "Clash"}); a.code() != "number_taken" {
			t.Fatalf("an extension on the queue's number: %d %s", a.status, a.raw)
		}
		if got := owner.do("GET", "/api/numbers/801", nil).want(t, 200, "lookup").data(); got["free"] != false {
			t.Fatalf("lookup %v", got)
		}
		// Nor a queue on an extension's number.
		if a := owner.do("POST", "/api/queues", map[string]any{"number": "201", "name": "Clash"}); a.status != 409 || a.code() != "number_taken" {
			t.Fatalf("a queue on an extension's number: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "Twin"}); a.status != 409 || a.code() != "number_taken" {
			t.Fatalf("a queue on another queue's number: %d %s", a.status, a.raw)
		}
		upd := owner.do("PATCH", "/api/queues/"+id, map[string]any{
			"name": "Support line", "timeout_destination": map[string]any{"kind": "extension", "id": a},
			"agents": []any{map[string]any{"extension_id": b}},
		}).want(t, 200, "update").data()
		if upd["name"] != "Support line" || upd["timeout_destination"].(map[string]any)["id"] != a || len(upd["agents"].([]any)) != 1 ||
			upd["agents"].([]any)[0].(map[string]any)["logged_in"] != false || upd["wrap_up_seconds"] != float64(15) {
			t.Fatalf("updated %v", upd)
		}
		cleared := owner.do("PATCH", "/api/queues/"+id, map[string]any{"timeout_destination": nil}).want(t, 200, "clear").data()
		if cleared["timeout_destination"] != nil {
			t.Fatalf("cleared %v", cleared)
		}
		list := owner.do("GET", "/api/queues?q=support", nil).want(t, 200, "list")
		items := list.items()
		if len(items) != 1 || items[0].(map[string]any)["live"] != nil {
			t.Fatalf("list %s", list.raw)
		}
		owner.do("DELETE", "/api/queues/"+id, nil).want(t, 200, "delete")
		if a := owner.do("GET", "/api/queues/"+id, nil); a.status != 404 || a.code() != "queue_not_found" {
			t.Fatalf("deleted queue: %d %s", a.status, a.raw)
		}
		if got := owner.do("GET", "/api/numbers/801", nil).want(t, 200, "lookup").data(); got["free"] != true {
			t.Fatalf("the number stays taken: %v", got)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"queue.created", "queue.updated", "queue.deleted"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

func TestQueueSettingsAreChecked(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "ext").data()["id"].(string)
		cases := []struct {
			body map[string]any
			code string
		}{
			{map[string]any{"strategy": "loudest"}, "queue_strategy_invalid"},
			{map[string]any{"ring_seconds": 2}, "queue_timing_invalid"},
			{map[string]any{"position_interval_seconds": 5}, "queue_timing_invalid"},
			{map[string]any{"comfort_prompts": []string{"Not a prompt"}}, "queue_prompt_invalid"},
			{map[string]any{"callback": "offer", "callback_key": "22"}, "queue_callback_invalid"},
			{map[string]any{"priority_callers": []string{"+49*30*"}}, "queue_pattern_invalid"},
			{map[string]any{"agents": []any{map[string]any{"extension_id": ext}, map[string]any{"extension_id": ext}}}, "queue_agent_invalid"},
			{map[string]any{"agents": []any{map[string]any{"extension_id": ext, "skill": 6}}}, "queue_agent_invalid"},
			{map[string]any{"agents": []any{map[string]any{"extension_id": "999999"}}}, "queue_agent_invalid"},
			{map[string]any{"music_class": "Jazz Night"}, "queue_music_invalid"},
			{map[string]any{"language": "german"}, "queue_language_invalid"},
			{map[string]any{"full_destination": map[string]any{"kind": "extension", "id": "999999"}}, "destination_invalid"},
			{map[string]any{"number": "110"}, "number_invalid"},
			{map[string]any{"name": ""}, "name_invalid"},
		}
		for _, tc := range cases {
			body := map[string]any{"number": "801", "name": "Support"}
			for k, v := range tc.body {
				body[k] = v
			}
			if a := owner.do("POST", "/api/queues", body); a.status != 400 || a.code() != tc.code {
				t.Errorf("%v: %d %s, want %s", tc.body, a.status, a.raw, tc.code)
			}
		}
	})
}

func TestQueuesThatWouldLoopAreRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		q1 := owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "First"}).want(t, 201, "q1").data()["id"].(string)
		q2 := owner.do("POST", "/api/queues", map[string]any{"number": "802", "name": "Second",
			"no_agents_destination": map[string]any{"kind": "queue", "id": q1}}).want(t, 201, "q2").data()["id"].(string)
		if a := owner.do("PATCH", "/api/queues/"+q1, map[string]any{"full_destination": map[string]any{"kind": "queue", "id": q2}}); a.code() != "queue_loop" {
			t.Fatalf("a loop of two queues: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/queues/"+q1, map[string]any{"timeout_destination": map[string]any{"kind": "queue", "id": q1}}); a.code() != "queue_loop" {
			t.Fatalf("a queue into itself: %d %s", a.status, a.raw)
		}
		// Deleting q1 clears q2's destination.
		owner.do("DELETE", "/api/queues/"+q1, nil).want(t, 200, "delete")
		if got := owner.do("GET", "/api/queues/"+q2, nil).want(t, 200, "q2").data(); got["no_agents_destination"] != nil {
			t.Fatalf("q2 still points at the deleted queue: %v", got)
		}
	})
}

func TestADIDCanSendCallsToAQueue(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		q := owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "Support"}).want(t, 201, "queue").data()["id"].(string)
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
		did := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125100", "trunk_id": trunk,
			"destination": map[string]any{"kind": "queue", "id": q}}).want(t, 201, "did").data()
		if did["destination"].(map[string]any)["kind"] != "queue" {
			t.Fatalf("did %v", did)
		}
		owner.do("DELETE", "/api/queues/"+q, nil).want(t, 200, "delete")
		if got := owner.do("GET", "/api/dids/"+did["id"].(string), nil).want(t, 200, "did").data(); got["destination"] != nil {
			t.Fatalf("the DID still points at the deleted queue: %v", got)
		}
	})
}

func TestQueueRoutesKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.171")
		other := owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "Head office"}).want(t, 201, "owner").data()["id"].(string)
		mine := gina.do("POST", "/api/queues", map[string]any{"number": "802", "name": "Sales", "department_id": sales}).want(t, 201, "own").data()["id"].(string)
		for _, req := range []struct{ method, path string }{
			{"GET", "/api/queues/" + other}, {"PATCH", "/api/queues/" + other}, {"DELETE", "/api/queues/" + other},
			{"GET", "/api/queues/" + other + "/live"},
		} {
			var body any
			if req.method == "PATCH" {
				body = map[string]any{"name": "Taken over"}
			}
			if a := gina.do(req.method, req.path, body); a.status != 404 {
				t.Errorf("%s %s of another department: %d %s", req.method, req.path, a.status, a.raw)
			}
		}
		list := gina.do("GET", "/api/queues", nil).want(t, 200, "list").items()
		if len(list) != 1 || list[0].(map[string]any)["id"] != mine {
			t.Errorf("the group admin lists %v", list)
		}
		// A group admin has no queue.agents: logging agents in for others is refused.
		if a := gina.do("PATCH", "/api/queues/"+mine+"/agents/1", map[string]any{"logged_in": true}); a.status != 403 {
			t.Errorf("queue.agents without the permission: %d %s", a.status, a.raw)
		}
		// Without the engine the live state answers asterisk_off.
		if a := gina.do("GET", "/api/queues/"+mine+"/live", nil); a.status != 409 || a.code() != "asterisk_off" {
			t.Errorf("live without the engine: %d %s", a.status, a.raw)
		}
	})
}

func TestAgentsLogInAndOutAndTakeABreak(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		uid := s.addUser(owner, "anna", "", "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna", "account_id": uid}).want(t, 201, "ext").data()["id"].(string)
		q1 := owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "Support",
			"agents": []any{map[string]any{"extension_id": ext}}}).want(t, 201, "q1").data()["id"].(string)
		owner.do("POST", "/api/queues", map[string]any{"number": "802", "name": "Sales",
			"agents": []any{map[string]any{"extension_id": ext, "logged_in": false}}}).want(t, 201, "q2")
		anna := s.login("anna", "anna-password", "192.0.2.172")

		mine := anna.do("GET", "/api/me/queues", nil).want(t, 200, "mine").items()
		if len(mine) != 2 || mine[0].(map[string]any)["logged_in"] != true || mine[1].(map[string]any)["logged_in"] != false ||
			mine[0].(map[string]any)["state"] != nil {
			t.Fatalf("my queues %v", mine)
		}
		got := anna.do("PATCH", "/api/me/queues/"+q1, map[string]any{"logged_in": false}).want(t, 200, "logout").data()
		if got["logged_in"] != false || got["queue_id"] != q1 {
			t.Fatalf("after logout %v", got)
		}
		agent := anna.do("PATCH", "/api/me/agent", map[string]any{"logged_in": true, "on_break": true}).want(t, 200, "agent").data()
		if agent["queues"] != float64(2) || agent["logged_in_queues"] != float64(2) || agent["on_break"] != true || agent["break_started_at"] == nil {
			t.Fatalf("agent %v", agent)
		}
		agent = anna.do("PATCH", "/api/me/agent", map[string]any{"on_break": false}).want(t, 200, "break off").data()
		if agent["on_break"] != false || agent["break_started_at"] != nil {
			t.Fatalf("agent %v", agent)
		}
		// A reason without a break is refused, and the login stays as it was
		if a := anna.do("PATCH", "/api/me/agent", map[string]any{"logged_in": false, "reason": "Coffee"}); a.status != 400 {
			t.Fatalf("a reason without a break: %d %s", a.status, a.raw)
		}
		if agent = anna.do("GET", "/api/me/agent", nil).want(t, 200, "after the refusal").data(); agent["logged_in_queues"] != float64(2) {
			t.Fatalf("the refused request logged out: %v", agent)
		}
		// Someone who is no agent of a queue cannot log into it.
		other := owner.do("POST", "/api/queues", map[string]any{"number": "803", "name": "Other"}).want(t, 201, "q3").data()["id"].(string)
		if a := anna.do("PATCH", "/api/me/queues/"+other, map[string]any{"logged_in": true}); a.status != 404 || a.code() != "queue_not_an_agent" {
			t.Fatalf("login into a queue one is no agent of: %d %s", a.status, a.raw)
		}
		// A supervisor logs her out.
		sup := owner.do("PATCH", "/api/queues/"+q1+"/agents/"+ext, map[string]any{"logged_in": false}).want(t, 200, "supervisor").data()
		if sup["logged_in"] != false {
			t.Fatalf("supervisor %v", sup)
		}
		// An account without an extension has no queues.
		if a := owner.do("GET", "/api/me/queues", nil); a.status != 409 || a.code() != "queue_no_extension" {
			t.Fatalf("own queues without an extension: %d %s", a.status, a.raw)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"queue.agent_logged_in", "queue.agent_logged_out", "queue.break_started", "queue.break_ended"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

// queue.changed reaches the queue's own agents with only the fields of
// GET /api/me/queues, reaches queue.view in the queue's department with
// the full numbers, and never reaches non-agents or other departments.
func TestQueueChangedLiveEventsForAgentsAndSupervisors(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		support := ls.department(owner, "Support")
		sales := ls.department(owner, "Sales")

		// Start PushQueues alongside the live server's jobs.
		pqCtx, pqCancel := context.WithCancel(context.Background())
		pqDone := make(chan struct{})
		go func() {
			defer close(pqDone)
			supervisor.PushQueues(pqCtx, db, ls.srv.Deps().Bus)
		}()
		t.Cleanup(func() {
			pqCancel()
			<-pqDone
		})

		agentID := ls.addUser(owner, "agent1", support, "user")
		otherSupID := ls.addUser(owner, "plain1", support, "user")
		salesUserID := ls.addUser(owner, "sales1", sales, "user")
		ls.addUser(owner, "supmgr", support, "manager")
		ls.addUser(owner, "salemgr", sales, "manager")

		agentExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Agent", "department_id": support, "account_id": agentID}).want(t, 201, "agent ext").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Plain", "department_id": support, "account_id": otherSupID}).want(t, 201, "plain ext")
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sales", "department_id": sales, "account_id": salesUserID}).want(t, 201, "sales ext")

		qID := owner.do("POST", "/api/queues", map[string]any{
			"number": "801", "name": "Support Queue", "department_id": support,
			"agents": []any{map[string]any{"extension_id": agentExt}},
		}).want(t, 201, "queue").data()["id"].(string)

		agentClient := ls.login("agent1", "agent1-password", "192.0.2.31")
		plainClient := ls.login("plain1", "plain1-password", "192.0.2.32")
		salesClient := ls.login("sales1", "sales1-password", "192.0.2.33")
		supMgrClient := ls.login("supmgr", "supmgr-password", "192.0.2.34")
		saleMgrClient := ls.login("salemgr", "salemgr-password", "192.0.2.35")

		agentSock, _ := ls.dial(agentClient)
		plainSock, _ := ls.dial(plainClient)
		salesSock, _ := ls.dial(salesClient)
		supMgrSock, _ := ls.dial(supMgrClient)
		saleMgrSock, _ := ls.dial(saleMgrClient)

		deadline := time.Now().Add(5 * time.Second)
		for ls.srv.Sockets().Count() < 5 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)

		ls.srv.Deps().Bus.Publish(events.Event{
			Type: queuestore.EventQueueChanged,
			Data: map[string]string{
				"queue_id":              qID,
				"waiting":               "2",
				"longest_waiting_since": "2026-12-07T10:00:00.000Z",
				"agents_available":      "0",
				"agents_on_break":       "1",
			},
			Payload: queues.LiveSummary{
				QueueID: qID,
				Waiting: 2,
				Members: map[string]queues.AgentState{
					agentExt: queues.AgentOnBreak,
				},
			},
		})

		isQ := func(ev map[string]any) bool {
			if ev["type"] != live.TypeQueue {
				return false
			}
			q, _ := ev["queue"].(map[string]any)
			return q != nil && q["id"] == qID
		}

		// Plain agent gets only id, waiting, logged_in and state.
		ev := waitLiveEvent(t, agentSock, 3*time.Second, isQ)
		if ev == nil {
			t.Fatal("agent did not receive queue.changed")
		}
		q := ev["queue"].(map[string]any)
		if q["waiting"] != float64(2) || q["logged_in"] != true || q["state"] != "on_break" {
			t.Fatalf("agent got unexpected queue payload: %v", q)
		}
		for _, forbidden := range []string{"agents", "longest_waiting_since", "department_id"} {
			if _, exists := q[forbidden]; exists {
				t.Errorf("plain agent received restricted field %q: %v", forbidden, q)
			}
		}

		// Manager in Support gets the full queue payload.
		mgrEv := waitLiveEvent(t, supMgrSock, 3*time.Second, isQ)
		if mgrEv == nil {
			t.Fatal("support manager did not receive queue.changed")
		}
		mq := mgrEv["queue"].(map[string]any)
		if mq["agents"] == nil || mq["department_id"] != support || mq["longest_waiting_since"] == nil {
			t.Fatalf("support manager missing full fields: %v", mq)
		}

		// Plain colleague in Support, plain user in Sales, and manager in Sales get nothing.
		assertNoLiveEvent(t, plainSock, 400*time.Millisecond, isQ, "non-agent user in Support")
		assertNoLiveEvent(t, salesSock, 400*time.Millisecond, isQ, "user in Sales")
		assertNoLiveEvent(t, saleMgrSock, 400*time.Millisecond, isQ, "manager in Sales")
	})
}

// Queue break reasons are scoped by department (plus server-wide reasons):
// plain agents see and may choose only server-wide and own-department reasons,
// free-text reasons work, ending a break clears the reason, and managers may
// manage only their own department's reasons.
func TestQueueBreakReasonsAndDepartmentIsolation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		support := s.department(owner, "Support")
		sales := s.department(owner, "Sales")

		aliceID := s.addUser(owner, "alice", support, "user")
		bobID := s.addUser(owner, "bob", sales, "user")
		s.addUser(owner, "noext", support, "user")
		s.addUser(owner, "supmgr", support, "manager")
		s.addUser(owner, "salemgr", sales, "manager")

		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice", "department_id": support, "account_id": aliceID}).want(t, 201, "alice ext")
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Bob", "department_id": sales, "account_id": bobID}).want(t, 201, "bob ext")

		alice := s.login("alice", "alice-password", "192.0.2.41")
		bob := s.login("bob", "bob-password", "192.0.2.42")
		noext := s.login("noext", "noext-password", "192.0.2.43")
		supMgr := s.login("supmgr", "supmgr-password", "192.0.2.44")
		saleMgr := s.login("salemgr", "salemgr-password", "192.0.2.45")

		// Account without extension gets 409 queue_no_extension.
		if a := noext.do("GET", "/api/me/agent/break-reasons", nil); a.status != 409 || a.code() != "queue_no_extension" {
			t.Fatalf("noext break reasons: %d %s", a.status, a.raw)
		}

		// Plain users cannot call admin break reason routes.
		if a := alice.do("GET", "/api/queues/break-reasons", nil); a.status != 403 {
			t.Fatalf("plain user admin list: %d %s", a.status, a.raw)
		}
		if a := alice.do("POST", "/api/queues/break-reasons", map[string]any{"name": "Hack", "department_id": support}); a.status != 403 {
			t.Fatalf("plain user admin create: %d %s", a.status, a.raw)
		}

		// Owner creates a server-wide break reason.
		globalID := owner.do("POST", "/api/queues/break-reasons", map[string]any{
			"name": "Lunch", "position": 1,
		}).want(t, 201, "global reason").data()["id"].(string)

		// Support manager cannot create server-wide (403) or Sales (404) reasons.
		if a := supMgr.do("POST", "/api/queues/break-reasons", map[string]any{"name": "Global try"}); a.status != 403 {
			t.Fatalf("dept manager created global reason: %d %s", a.status, a.raw)
		}
		if a := supMgr.do("POST", "/api/queues/break-reasons", map[string]any{"name": "Sales try", "department_id": sales}); a.status != 404 {
			t.Fatalf("support manager created sales reason: %d %s", a.status, a.raw)
		}

		// Each manager creates a reason in their own department.
		supReasonID := supMgr.do("POST", "/api/queues/break-reasons", map[string]any{
			"name": "Ticket triage", "department_id": support, "position": 2,
		}).want(t, 201, "support reason").data()["id"].(string)
		salesReasonID := saleMgr.do("POST", "/api/queues/break-reasons", map[string]any{
			"name": "Field visit", "department_id": sales, "position": 2,
		}).want(t, 201, "sales reason").data()["id"].(string)

		reasonNames := func(a answer) []string {
			var out []string
			for _, it := range a.items() {
				out = append(out, it.(map[string]any)["name"].(string))
			}
			return out
		}

		// Support manager sees server-wide + Support only, and cannot edit/delete global or Sales reasons.
		if got := strings.Join(reasonNames(supMgr.do("GET", "/api/queues/break-reasons", nil).want(t, 200, "supmgr list")), ","); got != "Lunch,Ticket triage" {
			t.Fatalf("supmgr break reasons = %q, want Lunch,Ticket triage", got)
		}
		if got := supMgr.do("GET", "/api/queues/break-reasons?department_id="+sales, nil).want(t, 200, "supmgr sales filter").items(); len(got) != 0 {
			t.Fatalf("supmgr saw sales reasons via filter: %v", got)
		}
		if a := supMgr.do("PATCH", "/api/queues/break-reasons/"+globalID, map[string]any{"name": "Nope"}); a.status != 403 {
			t.Fatalf("supmgr patched global reason: %d %s", a.status, a.raw)
		}
		if a := supMgr.do("PATCH", "/api/queues/break-reasons/"+salesReasonID, map[string]any{"name": "Nope"}); a.status != 404 {
			t.Fatalf("supmgr patched sales reason: %d %s", a.status, a.raw)
		}
		if a := supMgr.do("DELETE", "/api/queues/break-reasons/"+salesReasonID, nil); a.status != 404 {
			t.Fatalf("supmgr deleted sales reason: %d %s", a.status, a.raw)
		}

		// Plain agents see only server-wide + their own department's break reasons.
		if got := strings.Join(reasonNames(alice.do("GET", "/api/me/agent/break-reasons", nil).want(t, 200, "alice reasons")), ","); got != "Lunch,Ticket triage" {
			t.Fatalf("alice break reasons = %q, want Lunch,Ticket triage", got)
		}
		if got := strings.Join(reasonNames(bob.do("GET", "/api/me/agent/break-reasons", nil).want(t, 200, "bob reasons")), ","); got != "Lunch,Field visit" {
			t.Fatalf("bob break reasons = %q, want Lunch,Field visit", got)
		}

		// Alice cannot start a break with Sales' reason_id (404).
		if a := alice.do("PATCH", "/api/me/agent", map[string]any{"on_break": true, "reason_id": salesReasonID}); a.status != 404 {
			t.Fatalf("alice took sales break reason: %d %s", a.status, a.raw)
		}
		// Updating reason while not on break is refused (400).
		if a := alice.do("PATCH", "/api/me/agent", map[string]any{"reason": "Coffee"}); a.status != 400 {
			t.Fatalf("alice set reason while not on break: %d %s", a.status, a.raw)
		}

		// Alice starts a break with Support's reason.
		ag := alice.do("PATCH", "/api/me/agent", map[string]any{"on_break": true, "reason_id": supReasonID}).want(t, 200, "alice break").data()
		if ag["on_break"] != true || ag["break_reason"] != "Ticket triage" || ag["break_reason_id"] != supReasonID {
			t.Fatalf("alice on break: %v", ag)
		}
		startedAt := ag["break_started_at"]

		// Updating active break to free-text keeps started_at and clears break_reason_id.
		ag = alice.do("PATCH", "/api/me/agent", map[string]any{"reason": "Coffee run"}).want(t, 200, "alice free text").data()
		if ag["on_break"] != true || ag["break_reason"] != "Coffee run" || ag["break_reason_id"] != nil || ag["break_started_at"] != startedAt {
			t.Fatalf("alice free-text update: %v", ag)
		}
		got := alice.do("GET", "/api/me/agent", nil).want(t, 200, "alice get").data()
		if got["break_reason"] != "Coffee run" || got["break_reason_id"] != nil {
			t.Fatalf("alice GET after update: %v", got)
		}

		// Ending break clears break_reason and break_reason_id.
		ag = alice.do("PATCH", "/api/me/agent", map[string]any{"on_break": false}).want(t, 200, "alice end break").data()
		if ag["on_break"] != false || ag["break_started_at"] != nil || ag["break_reason"] != "" || ag["break_reason_id"] != nil {
			t.Fatalf("alice after ending break: %v", ag)
		}

		// Bob starts a break with Sales' reason; deleting that reason preserves Bob's text and nulls break_reason_id.
		bobAg := bob.do("PATCH", "/api/me/agent", map[string]any{"on_break": true, "reason_id": salesReasonID}).want(t, 200, "bob break").data()
		if bobAg["break_reason"] != "Field visit" || bobAg["break_reason_id"] != salesReasonID {
			t.Fatalf("bob on break: %v", bobAg)
		}
		saleMgr.do("DELETE", "/api/queues/break-reasons/"+salesReasonID, nil).want(t, 200, "delete sales reason")
		bobAfter := bob.do("GET", "/api/me/agent", nil).want(t, 200, "bob get after delete").data()
		if bobAfter["on_break"] != true || bobAfter["break_reason"] != "Field visit" || bobAfter["break_reason_id"] != nil {
			t.Fatalf("bob after reason deleted: %v", bobAfter)
		}
	})
}
