package console

import (
	"context"
	"encoding/json"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

// The routes of the call centre's live tools, through the whole pipeline
// (docs/supervisor.md). The server runs without the call engine here; the
// engine's side is tested in package monitor and the call tests.

// supervisedQueue makes a queue 801 with the agent Ben (202) and an
// account anna (role user) with extension 201.
func supervisedQueue(t *testing.T, s *server, owner *client) (queue, anna, ben string) {
	t.Helper()
	uid := s.addUser(owner, "anna", "", "user")
	anna = owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna", "account_id": uid}).want(t, 201, "anna").data()["id"].(string)
	ben = owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ben"}).want(t, 201, "ben").data()["id"].(string)
	queue = owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "Support",
		"agents": []any{map[string]any{"extension_id": ben}}}).want(t, 201, "queue").data()["id"].(string)
	return queue, anna, ben
}

func TestQueueSupervisorsWatchTheirQueueAndChangeItsAgents(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		q, anna, ben := supervisedQueue(t, s, owner)
		other := owner.do("POST", "/api/queues", map[string]any{"number": "802", "name": "Sales"}).want(t, 201, "other").data()["id"].(string)
		a := s.login("anna", "anna-password", "192.0.2.181")

		// Before she is a supervisor, the queue is not hers to see.
		if r := a.do("GET", "/api/supervisor/queues/"+q, nil); r.status != 404 {
			t.Fatalf("a queue before she supervises it: %d %s", r.status, r.raw)
		}
		if items := a.do("GET", "/api/supervisor/queues", nil).want(t, 200, "none").items(); len(items) != 0 {
			t.Fatalf("queues before she supervises one: %v", items)
		}
		list := owner.do("PUT", "/api/queues/"+q+"/supervisors", map[string]any{"extension_ids": []string{anna}}).want(t, 200, "set").items()
		if len(list) != 1 || list[0].(map[string]any)["number"] != "201" {
			t.Fatalf("supervisors %v", list)
		}
		if r := owner.do("PUT", "/api/queues/"+q+"/supervisors", map[string]any{"extension_ids": []string{"999999"}}); r.status != 400 || r.code() != "queue_supervisor_invalid" {
			t.Fatalf("an unknown extension: %d %s", r.status, r.raw)
		}
		// She is no admin: she cannot change the list herself.
		if r := a.do("PUT", "/api/queues/"+q+"/supervisors", map[string]any{"extension_ids": []string{}}); r.status != 403 {
			t.Fatalf("a supervisor changing supervisors: %d %s", r.status, r.raw)
		}

		items := a.do("GET", "/api/supervisor/queues", nil).want(t, 200, "mine").items()
		if len(items) != 1 {
			t.Fatalf("queues %v", items)
		}
		it := items[0].(map[string]any)
		if it["id"] != q || it["supervised"] != true || it["may_change_agents"] != true || it["may_listen"] != true || it["waiting"] != nil {
			t.Fatalf("item %v", it)
		}
		live := a.do("GET", "/api/supervisor/queues/"+q, nil).want(t, 200, "live").data()
		agents := live["agents"].([]any)
		if live["live"] != false || len(agents) != 1 || agents[0].(map[string]any)["state"] != nil || agents[0].(map[string]any)["logged_in"] != true {
			t.Fatalf("live %v", live)
		}
		// The other queue stays closed to her.
		if r := a.do("GET", "/api/supervisor/queues/"+other, nil); r.status != 404 {
			t.Fatalf("a queue she does not supervise: %d %s", r.status, r.raw)
		}
		if r := a.do("PATCH", "/api/supervisor/queues/"+other+"/agents/"+ben, map[string]any{"logged_in": false}); r.status != 404 {
			t.Fatalf("an agent of another queue: %d %s", r.status, r.raw)
		}
		// A break holds in every queue of the agent: she starts or ends it
		// only while Ben is signed in to her queue, never together with
		// signing him out, and nothing changes when she is refused.
		if r := a.do("PATCH", "/api/supervisor/queues/"+q+"/agents/"+ben, map[string]any{"logged_in": false, "on_break": true}); r.status != 409 || r.code() != "queue_agent_signed_out" {
			t.Fatalf("a break while signing out: %d %s", r.status, r.raw)
		}
		got := a.do("PATCH", "/api/supervisor/queues/"+q+"/agents/"+ben, map[string]any{"on_break": true}).want(t, 200, "break").data()
		if got["logged_in"] != true || got["on_break"] != true {
			t.Fatalf("agent %v", got)
		}
		got = a.do("PATCH", "/api/supervisor/queues/"+q+"/agents/"+ben, map[string]any{"logged_in": false}).want(t, 200, "agent").data()
		if got["logged_in"] != false || got["on_break"] != true {
			t.Fatalf("agent %v", got)
		}
		if r := a.do("PATCH", "/api/supervisor/queues/"+q+"/agents/"+ben, map[string]any{"on_break": false}); r.status != 409 || r.code() != "queue_agent_signed_out" {
			t.Fatalf("a break of an agent signed out of the queue: %d %s", r.status, r.raw)
		}
		if got := a.do("GET", "/api/supervisor/queues/"+q, nil).want(t, 200, "after").data()["agents"].([]any)[0].(map[string]any); got["on_break"] != true {
			t.Fatalf("a refused change ended the break: %v", got)
		}
		if r := a.do("PATCH", "/api/supervisor/queues/"+q+"/agents/"+anna, map[string]any{"logged_in": true}); r.status != 404 || r.code() != "queue_not_an_agent" {
			t.Fatalf("someone who is no agent: %d %s", r.status, r.raw)
		}
		if r := a.do("PATCH", "/api/supervisor/queues/"+q+"/agents/"+ben, map[string]any{}); r.status != 400 {
			t.Fatalf("an empty change: %d %s", r.status, r.raw)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw
		for _, action := range []string{"queue.supervisors_updated", "queue.agent_logged_out", "queue.break_started"} {
			if !strings.Contains(string(log), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		// Removing her ends it.
		owner.do("PUT", "/api/queues/"+q+"/supervisors", map[string]any{"extension_ids": []string{}}).want(t, 200, "clear")
		if r := a.do("GET", "/api/supervisor/queues/"+q, nil); r.status != 404 {
			t.Fatalf("after she was removed: %d %s", r.status, r.raw)
		}
	})
}

func TestQueueSupervisorRoutesKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		q, _, _ := supervisedQueue(t, s, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.182")
		for _, req := range []struct{ method, path string }{
			{"GET", "/api/queues/" + q + "/supervisors"}, {"PUT", "/api/queues/" + q + "/supervisors"},
			{"GET", "/api/supervisor/queues/" + q},
		} {
			var body any
			if req.method == "PUT" {
				body = map[string]any{"extension_ids": []string{}}
			}
			if r := gina.do(req.method, req.path, body); r.status != 404 {
				t.Errorf("%s %s of another department: %d %s", req.method, req.path, r.status, r.raw)
			}
		}
		board := owner.do("POST", "/api/wallboards", map[string]any{"name": "Floor", "department_id": defaultDepartment(t, owner), "queue_ids": []string{q}}).
			want(t, 201, "board").data()["id"].(string)
		for _, path := range []string{"/api/wallboards/" + board, "/api/wallboards/" + board + "/live"} {
			if r := gina.do("GET", path, nil); r.status != 404 {
				t.Errorf("GET %s of another department: %d %s", path, r.status, r.raw)
			}
		}
		if items := gina.do("GET", "/api/wallboards", nil).want(t, 200, "list").items(); len(items) != 0 {
			t.Errorf("another department's boards: %v", items)
		}
		// A board of her department may not show another department's queue.
		if r := gina.do("POST", "/api/wallboards", map[string]any{"name": "Mine", "department_id": sales, "queue_ids": []string{q}}); r.status != 400 || r.code() != "wallboard_queues_invalid" {
			t.Errorf("a board with another department's queue: %d %s", r.status, r.raw)
		}
		// A queue that moves to another department leaves the board: those
		// who watch the board may not see it any more.
		if got := owner.do("GET", "/api/wallboards/"+board+"/live", nil).want(t, 200, "before the move").data(); len(got["queues"].([]any)) != 1 {
			t.Fatalf("board before the move %v", got)
		}
		owner.do("PATCH", "/api/queues/"+q, map[string]any{"department_id": sales}).want(t, 200, "move")
		if got := owner.do("GET", "/api/wallboards/"+board+"/live", nil).want(t, 200, "after the move").data(); len(got["queues"].([]any)) != 0 {
			t.Errorf("a queue of another department on the board: %v", got["queues"])
		}
	})
}

func TestWallboardsAndTheirKioskLink(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		q, anna, _ := supervisedQueue(t, s, owner)
		dept := defaultDepartment(t, owner)
		b := owner.do("POST", "/api/wallboards", map[string]any{"name": "Support floor", "department_id": dept, "queue_ids": []string{q}}).want(t, 201, "create").data()
		id := b["id"].(string)
		if b["kiosk"] != false || b["may_edit"] != true || len(b["queue_ids"].([]any)) != 1 {
			t.Fatalf("board %v", b)
		}
		for _, bad := range []map[string]any{
			{"name": "", "department_id": dept, "queue_ids": []string{q}},
			{"name": "Empty", "department_id": dept, "queue_ids": []string{}},
			{"name": "Twice", "department_id": dept, "queue_ids": []string{q, q}},
		} {
			if r := owner.do("POST", "/api/wallboards", bad); r.status != 400 {
				t.Errorf("%v: %d %s", bad, r.status, r.raw)
			}
		}
		upd := owner.do("PATCH", "/api/wallboards/"+id, map[string]any{"name": "Support"}).want(t, 200, "update").data()
		if upd["name"] != "Support" {
			t.Fatalf("updated %v", upd)
		}
		board := owner.do("GET", "/api/wallboards/"+id+"/live", nil).want(t, 200, "live").data()
		if board["live"] != false || board["name"] != "Support" || len(board["queues"].([]any)) != 1 {
			t.Fatalf("live board %v", board)
		}

		// A browser session needs a step-up for the kiosk link.
		if r := owner.do("POST", "/api/wallboards/"+id+"/kiosk-link", nil); r.status != 403 || r.code() != "step_up_required" {
			t.Fatalf("kiosk link without a step-up: %d %s", r.status, r.raw)
		}
		owner.stepUp(ownerPassword)
		link := owner.do("POST", "/api/wallboards/"+id+"/kiosk-link", nil).want(t, 200, "kiosk").data()
		token := link["token"].(string)
		if !strings.HasPrefix(token, supervisor.KioskPrefix) || link["path"] != "/kiosk#"+token {
			t.Fatalf("link %v", link)
		}
		kiosk := s.client("192.0.2.190")
		kiosk.headers["X-NeoPBX-Kiosk"] = token
		if got := kiosk.do("GET", "/api/kiosk/wallboard", nil).want(t, 200, "kiosk board").data(); got["name"] != "Support" {
			t.Fatalf("kiosk board %v", got)
		}
		// The token reads that board and nothing else.
		if r := kiosk.do("GET", "/api/wallboards/"+id, nil); r.status != 401 {
			t.Fatalf("the kiosk token on another route: %d %s", r.status, r.raw)
		}
		// The token with its last two characters changed; a random token
		// can end in 00 itself.
		changed := token[:len(token)-2] + "00"
		if changed == token {
			changed = token[:len(token)-2] + "ff"
		}
		for _, bad := range []string{"", "npk_nothing", changed} {
			kiosk.headers["X-NeoPBX-Kiosk"] = bad
			if r := kiosk.do("GET", "/api/kiosk/wallboard", nil); r.status != 401 || r.code() != "kiosk_token_invalid" {
				t.Fatalf("token %q: %d %s", bad, r.status, r.raw)
			}
		}
		// A new link replaces the old one.
		second := owner.do("POST", "/api/wallboards/"+id+"/kiosk-link", nil).want(t, 200, "again").data()["token"].(string)
		kiosk.headers["X-NeoPBX-Kiosk"] = token
		if r := kiosk.do("GET", "/api/kiosk/wallboard", nil); r.status != 401 {
			t.Fatalf("the replaced token: %d %s", r.status, r.raw)
		}
		got := owner.do("GET", "/api/wallboards/"+id, nil).want(t, 200, "get").data()
		if got["kiosk"] != true || got["kiosk_hint"] != second[4:16] || got["kiosk_created_at"] == nil {
			t.Fatalf("board with a link %v", got)
		}
		// The queue's supervisor sees the board; nobody else without
		// queue.view does.
		owner.do("PUT", "/api/queues/"+q+"/supervisors", map[string]any{"extension_ids": []string{anna}}).want(t, 200, "sup")
		a := s.login("anna", "anna-password", "192.0.2.183")
		if items := a.do("GET", "/api/wallboards", nil).want(t, 200, "anna list").items(); len(items) != 1 || items[0].(map[string]any)["may_edit"] != false {
			t.Fatalf("the supervisor's boards: %v", items)
		}
		a.do("GET", "/api/wallboards/"+id+"/live", nil).want(t, 200, "anna live")
		if r := a.do("PATCH", "/api/wallboards/"+id, map[string]any{"name": "Mine"}); r.status != 403 {
			t.Fatalf("a supervisor changing the board: %d %s", r.status, r.raw)
		}
		s.addUser(owner, "carl", "", "user")
		c := s.login("carl", "carl-password", "192.0.2.184")
		if r := c.do("GET", "/api/wallboards/"+id+"/live", nil); r.status != 404 {
			t.Fatalf("someone else: %d %s", r.status, r.raw)
		}
		owner.do("DELETE", "/api/wallboards/"+id+"/kiosk-link", nil).want(t, 200, "revoke")
		kiosk.headers["X-NeoPBX-Kiosk"] = second
		if r := kiosk.do("GET", "/api/kiosk/wallboard", nil); r.status != 401 {
			t.Fatalf("the revoked token: %d %s", r.status, r.raw)
		}
		owner.do("DELETE", "/api/wallboards/"+id, nil).want(t, 200, "delete")
		if r := owner.do("GET", "/api/wallboards/"+id, nil); r.status != 404 || r.code() != "wallboard_not_found" {
			t.Fatalf("deleted board: %d %s", r.status, r.raw)
		}
		log := string(owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"wallboard.created", "wallboard.updated", "wallboard.kiosk_link_created", "wallboard.kiosk_link_revoked", "wallboard.deleted"} {
			if !strings.Contains(log, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		if strings.Contains(log, second) || strings.Contains(log, token) {
			t.Error("a kiosk token is in the audit log")
		}
	})
}

func TestListenInNeedsTheEngineAnExtensionAndAMode(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		_, _, _ = supervisedQueue(t, s, owner)
		if r := owner.do("POST", "/api/calls/c1/monitor", map[string]any{"mode": "spy"}); r.status != 400 || r.code() != "monitor_mode_invalid" {
			t.Fatalf("an unknown mode: %d %s", r.status, r.raw)
		}
		if r := owner.do("POST", "/api/calls/c1/monitor", map[string]any{"mode": "listen"}); r.status != 409 || r.code() != "monitor_no_extension" {
			t.Fatalf("without an extension: %d %s", r.status, r.raw)
		}
		a := s.login("anna", "anna-password", "192.0.2.185")
		if r := a.do("POST", "/api/calls/c1/monitor", map[string]any{"mode": "listen"}); r.status != 409 || r.code() != "asterisk_off" {
			t.Fatalf("without the engine: %d %s", r.status, r.raw)
		}
		if items := a.do("GET", "/api/monitor/sessions", nil).want(t, 200, "sessions").items(); len(items) != 0 {
			t.Fatalf("sessions %v", items)
		}
		if r := a.do("PATCH", "/api/monitor/sessions/c2", map[string]any{"mode": "barge"}); r.status != 409 || r.code() != "asterisk_off" {
			t.Fatalf("a mode without the engine: %d %s", r.status, r.raw)
		}
		if r := a.do("POST", "/api/calls/c1/divert", map[string]any{"number": "201"}); r.status != 404 {
			t.Fatalf("divert without the engine: %d %s", r.status, r.raw)
		}
	})
}

func TestListenInSettingsNeedAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		if got := owner.do("GET", "/api/settings/monitor", nil).want(t, 200, "get").data(); got["tone"] != false {
			t.Fatalf("default %v", got)
		}
		if r := owner.do("PATCH", "/api/settings/monitor", map[string]any{"tone": true}); r.status != 403 || r.code() != "step_up_required" {
			t.Fatalf("without a step-up: %d %s", r.status, r.raw)
		}
		owner.stepUp(ownerPassword)
		if got := owner.do("PATCH", "/api/settings/monitor", map[string]any{"tone": true}).want(t, 200, "set").data(); got["tone"] != true {
			t.Fatalf("set %v", got)
		}
		if got := owner.do("GET", "/api/settings/monitor", nil).want(t, 200, "again").data(); got["tone"] != true {
			t.Fatalf("saved %v", got)
		}
		if r := owner.do("PATCH", "/api/settings/monitor", map[string]any{}); r.status != 400 {
			t.Fatalf("an empty change: %d %s", r.status, r.raw)
		}
		s.addUser(owner, "mia", "", "manager")
		mia := s.login("mia", "mia-password", "192.0.2.186")
		if r := mia.do("GET", "/api/settings/monitor", nil); r.status != 403 {
			t.Fatalf("a manager reads server settings: %d %s", r.status, r.raw)
		}
		if !strings.Contains(string(owner.do("GET", "/api/audit-log?limit=20", nil).want(t, 200, "audit").raw), `"settings.monitor_updated"`) {
			t.Error("no audit entry settings.monitor_updated")
		}
	})
}

func TestSwitchboardShowsTheExtensionsAndTheAgentsQueues(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		uid := s.addUser(owner, "rita", "", "receptionist")
		rita := owner.do("POST", "/api/extensions", map[string]any{"number": "200", "name": "Rita", "account_id": uid}).want(t, 201, "rita").data()["id"].(string)
		owner.do("POST", "/api/queues", map[string]any{"number": "801", "name": "Support",
			"agents": []any{map[string]any{"extension_id": rita}}}).want(t, 201, "queue")
		r := s.login("rita", "rita-password", "192.0.2.187")
		sb := r.do("GET", "/api/switchboard", nil).want(t, 200, "switchboard").data()
		own := sb["own_extension"].(map[string]any)
		if own["number"] != "200" || sb["live"] != false || len(sb["waiting"].([]any)) != 0 {
			t.Fatalf("switchboard %v", sb)
		}
		exts := sb["extensions"].([]any)
		if len(exts) != 1 || exts[0].(map[string]any)["number"] != "200" || len(exts[0].(map[string]any)["calls"].([]any)) != 0 {
			t.Fatalf("extensions %v", exts)
		}
		agent := sb["agent"].(map[string]any)
		qs := agent["queues"].([]any)
		if agent["on_break"] != false || len(qs) != 1 || qs[0].(map[string]any)["number"] != "801" || qs[0].(map[string]any)["logged_in"] != true {
			t.Fatalf("agent %v", agent)
		}
		// Someone without an extension sees the board without an agent part.
		sb = owner.do("GET", "/api/switchboard", nil).want(t, 200, "owner").data()
		if sb["own_extension"] != nil || sb["agent"] != nil {
			t.Fatalf("owner's switchboard %v", sb)
		}
	})
}

func TestEverySupervisorRefusalHasItsText(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("static", "files", "lang", "en.json"))
	if err != nil {
		t.Fatal(err)
	}
	var en struct {
		APIErrors map[string]string `json:"api_errors"`
	}
	if err := json.Unmarshal(raw, &en); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{supervisor.ErrWallboardNotFound, supervisor.ErrWallboardName, supervisor.ErrWallboardQueues,
		supervisor.ErrSupervisorInvalid, supervisor.ErrKioskInvalid, supervisor.ErrNoExtension} {
		p, _ := calling.AsProblem(err)
		if en.APIErrors[p.Code] == "" {
			t.Errorf("no text for %s", p.Code)
		}
	}
	for _, code := range []string{"monitor_no_device", "monitor_not_allowed", "monitor_emergency", "call_not_waiting", "monitor_mode_invalid"} {
		if en.APIErrors[code] == "" {
			t.Errorf("no text for %s", code)
		}
	}
}

// TestSupervisorLiveBoardEnforcesPermissionsDepartmentsAndCompanies proves
// GET /api/supervisor/live refuses plain users, scopes queues, ring groups,
// parking slots and agents across two departments and two companies in
// multi-company mode, and respects panel access levels.
func TestSupervisorLiveBoardEnforcesPermissionsDepartmentsAndCompanies(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		deptA := defaultDepartment(t, owner)
		deptB := s.department(owner, "Company B")

		// Accounts in both departments.
		plainID := s.addUser(owner, "plain", deptA, "user")
		supID := s.addUser(owner, "qsup", deptA, "user")
		mgrAID := s.addUser(owner, "mgra", deptA, "manager")
		mgrBID := s.addUser(owner, "mgrb", deptB, "manager")

		extPlain := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Plain User", "department_id": deptA, "account_id": plainID}).want(t, 201, "ext plain").data()["id"].(string)
		extSup := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Queue Sup", "department_id": deptA, "account_id": supID}).want(t, 201, "ext sup").data()["id"].(string)
		extMgrA := owner.do("POST", "/api/extensions", map[string]any{"number": "203", "name": "Manager A", "department_id": deptA, "account_id": mgrAID}).want(t, 201, "ext mgrA").data()["id"].(string)
		extMgrB := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Manager B", "department_id": deptB, "account_id": mgrBID}).want(t, 201, "ext mgrB").data()["id"].(string)

		// Queues, ring groups and parking slots in both departments.
		qA := owner.do("POST", "/api/queues", map[string]any{
			"number": "701", "name": "Support A", "department_id": deptA,
			"agents": []any{map[string]any{"extension_id": extPlain}},
		}).want(t, 201, "qA").data()["id"].(string)
		owner.do("POST", "/api/queues", map[string]any{
			"number": "702", "name": "Other A", "department_id": deptA,
			"agents": []any{map[string]any{"extension_id": extMgrA}},
		}).want(t, 201, "qA2")
		owner.do("POST", "/api/queues", map[string]any{
			"number": "801", "name": "Support B", "department_id": deptB,
			"agents": []any{map[string]any{"extension_id": extMgrB}},
		}).want(t, 201, "qB")
		owner.do("PUT", "/api/queues/"+qA+"/supervisors", map[string]any{"extension_ids": []string{extSup}}).want(t, 200, "set sup")

		owner.do("POST", "/api/ring-groups", map[string]any{
			"number": "601", "name": "Front A", "department_id": deptA, "member_ids": []string{extPlain},
		}).want(t, 201, "rgA")
		owner.do("POST", "/api/ring-groups", map[string]any{
			"number": "602", "name": "Front B", "department_id": deptB, "member_ids": []string{extMgrB},
		}).want(t, 201, "rgB")

		owner.do("POST", "/api/park-slots", map[string]any{"number": "70", "name": "Lot A", "department_id": deptA}).want(t, 201, "slotA")
		owner.do("POST", "/api/park-slots", map[string]any{"number": "71", "name": "Lot B", "department_id": deptB}).want(t, 201, "slotB")

		// 1. Plain user without supervisor role or supervised queue gets 403.
		plain := s.login("plain", "plain-password", "192.0.2.210")
		if r := plain.do("GET", "/api/supervisor/live", nil); r.status != 403 {
			t.Fatalf("plain user on live board: %d %s", r.status, r.raw)
		}

		// 2. Plain user who supervises qA sees ONLY qA and its agent (extPlain),
		// never qA2, qB, ring groups, parking slots or unrelated extensions.
		qsup := s.login("qsup", "qsup-password", "192.0.2.211")
		supBoard := qsup.do("GET", "/api/supervisor/live", nil).want(t, 200, "qsup board").data()
		supSecs := supBoard["sections"].(map[string]any)
		if supSecs["queues"] != true || supSecs["agents"] != true || supSecs["calls"] != false || supSecs["parking"] != false || supSecs["ring_groups"] != false {
			t.Fatalf("qsup sections %v", supSecs)
		}
		supQueues := supBoard["queues"].([]any)
		if len(supQueues) != 1 || supQueues[0].(map[string]any)["name"] != "Support A" {
			t.Fatalf("qsup queues %v", supQueues)
		}
		supAgents := supBoard["agents"].([]any)
		if len(supAgents) != 1 || supAgents[0].(map[string]any)["number"] != "201" {
			t.Fatalf("qsup agents %v", supAgents)
		}
		if len(supBoard["ring_groups"].([]any)) != 0 || len(supBoard["park_slots"].([]any)) != 0 {
			t.Fatalf("qsup saw ring groups or park slots: %v", supBoard)
		}

		// 3. Manager of Dept A sees ONLY Dept A's queues, ring groups and parking slots.
		mgrA := s.login("mgra", "mgra-password", "192.0.2.212")
		mgrB := s.login("mgrb", "mgrb-password", "192.0.2.213")
		namesOf := func(list []any) []string {
			out := make([]string, 0, len(list))
			for _, it := range list {
				out = append(out, it.(map[string]any)["name"].(string))
			}
			return out
		}
		bA := mgrA.do("GET", "/api/supervisor/live", nil).want(t, 200, "mgrA board").data()
		if got := strings.Join(namesOf(bA["queues"].([]any)), ","); got != "Support A,Other A" {
			t.Errorf("mgrA queues: %s", got)
		}
		if got := strings.Join(namesOf(bA["ring_groups"].([]any)), ","); got != "Front A" {
			t.Errorf("mgrA ring groups: %s", got)
		}
		if got := strings.Join(namesOf(bA["park_slots"].([]any)), ","); got != "Lot A" {
			t.Errorf("mgrA park slots: %s", got)
		}
		if strings.Contains(string(mgrA.do("GET", "/api/supervisor/live", nil).raw), "Support B") {
			t.Error("mgrA response mentions Support B")
		}

		// 4. Multi-company mode: departments become separate companies; even presence
		// must never cross between Company A and Company B.
		if _, err := db.Exec(context.Background(), `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`,
			access.MultiCompanyKey, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		bAMulti := mgrA.do("GET", "/api/supervisor/live", nil).want(t, 200, "mgrA multi").data()
		for _, a := range bAMulti["agents"].([]any) {
			if a.(map[string]any)["number"] == "301" {
				t.Errorf("mgrA saw Company B extension 301 in multi-company mode: %v", bAMulti["agents"])
			}
		}
		bBMulti := mgrB.do("GET", "/api/supervisor/live", nil).want(t, 200, "mgrB multi").data()
		if got := strings.Join(namesOf(bBMulti["queues"].([]any)), ","); got != "Support B" {
			t.Errorf("mgrB queues in multi-company: %s", got)
		}
		if got := strings.Join(namesOf(bBMulti["ring_groups"].([]any)), ","); got != "Front B" {
			t.Errorf("mgrB ring groups in multi-company: %s", got)
		}
		if got := strings.Join(namesOf(bBMulti["park_slots"].([]any)), ","); got != "Lot B" {
			t.Errorf("mgrB park slots in multi-company: %s", got)
		}
		for _, a := range bBMulti["agents"].([]any) {
			num := a.(map[string]any)["number"].(string)
			if num == "201" || num == "202" || num == "203" {
				t.Errorf("mgrB saw Company A extension %s in multi-company mode", num)
			}
		}

		// 5. Panel access cap: stripping queues and live_calls leaves only parking visible.
		if err := db.InTx(context.Background(), func(tx *store.Tx) error {
			uid, _ := strconv.ParseInt(mgrBID, 10, 64)
			return access.SetPanelRows(context.Background(), tx, signinproof.ForTest(), access.AccountSubject(uid), map[string]string{
				"live_calls":  "none",
				"queues":      "none",
				"ring_groups": "none",
				"parking":     "read",
			})
		}); err != nil {
			t.Fatal(err)
		}
		bBCapped := mgrB.do("GET", "/api/supervisor/live", nil).want(t, 200, "mgrB capped").data()
		secsCapped := bBCapped["sections"].(map[string]any)
		if secsCapped["calls"] != false || secsCapped["queues"] != false || secsCapped["ring_groups"] != false || secsCapped["parking"] != true {
			t.Fatalf("mgrB capped sections: %v", secsCapped)
		}
		if len(bBCapped["queues"].([]any)) != 0 || len(bBCapped["ring_groups"].([]any)) != 0 {
			t.Errorf("mgrB capped saw queues or ring groups: %v", bBCapped)
		}
		if len(bBCapped["park_slots"].([]any)) != 1 {
			t.Errorf("mgrB capped park slots: %v", bBCapped["park_slots"])
		}
	})
}

// boardNumbers joins the numbers of a list of board rows.
func boardNumbers(list []any) string {
	out := make([]string, 0, len(list))
	for _, it := range list {
		out = append(out, it.(map[string]any)["number"].(string))
	}
	return strings.Join(out, ",")
}

// TestSupervisorLiveBoardLiveCallsQueuesParkingAndActionsAcrossRolesAndSessions
// exercises GET /api/supervisor/live and every live call/queue/parking action
// against a running call engine (fake Asterisk) with active talking calls,
// non-queue ringing calls, callers waiting in queues, and parked calls across:
//   - a plain user,
//   - a queue agent without queue.view (both plain user and parking-only role),
//   - a queue supervisor without queue.view or call.view,
//   - supervisors/managers, receptionists and group admins across departments,
//   - another company in multi-company mode,
//   - a restricted (MustEnrol 2FA / scoped read-only token) session, and
//   - an impersonating session.
func TestSupervisorLiveBoardLiveCallsQueuesParkingAndActionsAcrossRolesAndSessions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		dir := t.TempDir()
		bus := events.NewBus()
		secret := "a-test-secret-of-length"
		callsStore, err := calling.New(db, secret)
		if err != nil {
			t.Fatal(err)
		}
		qs := queuestore.NewService(db, bus, time.UTC, nil)
		qs.Follow(callsStore)
		pres := presence.New(presence.Options{DB: db, Bus: bus})
		callsStore.OnChange(pres.Invalidate)
		supSvc := supervisor.New(db, nil, "en")
		parkStore := parking.For(callsStore)

		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		dests := engine.NewDestinations(30 * time.Second)
		qs.Manager.Register(dests)
		svc, err := pbx.New(pbx.Options{
			Destinations: dests,
			Directory:    parkStore.Directory(qs.Manager.Directory(callsStore.Directory())),
			ConfigDir:    dir,
			Source:       src,
			Control:      &pbxControl{},
			Link:         controlLink{ast},
			Bus:          bus,
			Sink:         pres,
			Observe:      pres.Observe,
			Tune: func(c *engine.Config) {
				c.Parking = parkStore.Engine(bus, nil)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		pres.Attach(svc)
		svc.Start(ctx)
		t.Cleanup(svc.Stop)
		supSvc.Monitor.Attach(svc.Engine())
		if err := qs.Manager.Attach(ctx, svc.Engine()); err != nil {
			t.Fatal(err)
		}
		go callsStore.Directory().Run(ctx)
		go qs.Run(ctx)
		go supSvc.Run(ctx)

		s := newServerWith(t, db, nil, func(o *Options) {
			o.Bus = bus
			o.Secret = secret
			o.Calling = callsStore
			o.Queues = qs
			o.Presence = pres
			o.Supervisor = supSvc
			o.PBX = svc
		})
		owner := s.setup()
		deptA := defaultDepartment(t, owner)
		deptB := s.department(owner, "Company B")

		// Accounts in Dept A and Dept B.
		plainID := s.addUser(owner, "plain", deptA, "user")
		qAgentID := s.addUser(owner, "qagent", deptA, "user")
		qAgentParkID := s.addUser(owner, "qagent_park", deptA, "receptionist")
		qSupID := s.addUser(owner, "qsup", deptA, "user")
		gadmAID := s.addUser(owner, "gadma", deptA, "group_admin")
		recAID := s.addUser(owner, "reca", deptA, "receptionist")
		mgrAID := s.addUser(owner, "mgra", deptA, "manager")
		mgrBID := s.addUser(owner, "mgrb", deptB, "manager")

		// Cap qagent_park to parking:read only (no call.view, no queue.view, no ringgroup.view).
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			uid, _ := strconv.ParseInt(qAgentParkID, 10, 64)
			return access.SetPanelRows(ctx, tx, signinproof.ForTest(), access.AccountSubject(uid), map[string]string{
				"live_calls":  "none",
				"queues":      "none",
				"ring_groups": "none",
				"parking":     "read",
			})
		}); err != nil {
			t.Fatal(err)
		}

		owner.stepUp(ownerPassword)
		addExt := func(num, name, dept, acct string, answerAfter time.Duration) (string, *fake.Phone) {
			body := map[string]any{"number": num, "name": name, "department_id": dept}
			if acct != "" {
				body["account_id"] = acct
			}
			xid := owner.do("POST", "/api/extensions", body).want(t, 201, "ext "+num).data()["id"].(string)
			dev := owner.do("POST", "/api/devices", map[string]any{
				"extension_id": xid, "name": name + " Desk", "kind": "desk_phone",
			}).want(t, 201, "dev "+num).data()
			devID := dev["id"].(string)
			src.mu.Lock()
			src.users = append(src.users, engine.Extension{ID: xid, Number: num, Name: name, DepartmentID: dept})
			src.devices = append(src.devices, engine.Device{ID: devID, ExtensionID: xid})
			src.mu.Unlock()
			ph := ast.AddPhone("dev-"+devID, asterisk.Party{Name: name, Number: num}, fake.Behaviour{AnswerAfter: answerAfter})
			return xid, ph
		}

		extPlain, phPlain := addExt("201", "Plain A", deptA, plainID, 0)
		extPeerA, _ := addExt("202", "Peer A", deptA, "", time.Millisecond)
		extQAgent, phQAgent := addExt("203", "QAgent A", deptA, qAgentID, 0)
		extQAgentPark, _ := addExt("204", "QAgentPark A", deptA, qAgentParkID, 0)
		extQSup, _ := addExt("205", "QSup A", deptA, qSupID, time.Millisecond)
		_, _ = addExt("206", "Gadm A", deptA, gadmAID, 0)
		_, phRecA := addExt("207", "Rec A", deptA, recAID, time.Millisecond)
		_, _ = addExt("208", "Mgr A", deptA, mgrAID, time.Millisecond)
		_, phRingA := addExt("209", "Ringing Colleague A", deptA, "", 0)
		_, phParkCallerA := addExt("210", "ParkCaller A", deptA, "", 0)
		extParkPeerA, _ := addExt("211", "ParkPeer A", deptA, "", time.Millisecond)

		extMgrB, phMgrB := addExt("301", "Mgr B", deptB, mgrBID, 0)
		_, _ = addExt("302", "Peer B", deptB, "", time.Millisecond)

		callsStore.Changed()
		if _, err := svc.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		// Wait until callsStore.Directory() has loaded all extensions and devices.
		dirDeadline := time.Now().Add(5 * time.Second)
		for {
			if devs, err := callsStore.Directory().Devices(ctx, extMgrB); err == nil && len(devs) == 1 {
				break
			}
			if time.Now().After(dirDeadline) {
				t.Fatal("calling directory did not load extensions/devices")
			}
			time.Sleep(10 * time.Millisecond)
		}

		// Queues, ring groups and park slots in both departments.
		// Agents of qA start logged_out so callers placed into qA stay waiting.
		// Rec A (207) is a priority caller of qA, whose service level is one
		// second, and its agents wrap up for three seconds after a call.
		qA := owner.do("POST", "/api/queues", map[string]any{
			"number": "701", "name": "Support A", "department_id": deptA,
			"sla_seconds": 1, "wrap_up_seconds": 3, "priority_callers": []string{"207"},
			"agents": []any{
				map[string]any{"extension_id": extQAgent, "logged_in": false},
				map[string]any{"extension_id": extQAgentPark, "logged_in": false},
			},
		}).want(t, 201, "qA").data()["id"].(string)
		qB := owner.do("POST", "/api/queues", map[string]any{
			"number": "801", "name": "Support B", "department_id": deptB,
			"agents": []any{map[string]any{"extension_id": extMgrB, "logged_in": false}},
		}).want(t, 201, "qB").data()["id"].(string)
		owner.do("PUT", "/api/queues/"+qA+"/supervisors", map[string]any{"extension_ids": []string{extQSup}}).want(t, 200, "qsup")

		owner.do("POST", "/api/ring-groups", map[string]any{
			"number": "601", "name": "Front A", "department_id": deptA, "member_ids": []string{extPlain},
		}).want(t, 201, "rgA")
		owner.do("POST", "/api/ring-groups", map[string]any{
			"number": "602", "name": "Front B", "department_id": deptB, "member_ids": []string{extMgrB},
		}).want(t, 201, "rgB")

		slotA := owner.do("POST", "/api/park-slots", map[string]any{"number": "70", "name": "Lot A", "department_id": deptA}).want(t, 201, "slotA").data()["id"].(string)
		slotB := owner.do("POST", "/api/park-slots", map[string]any{"number": "71", "name": "Lot B", "department_id": deptB}).want(t, 201, "slotB").data()["id"].(string)

		// Wait until qs.Manager has loaded qA and qB.
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, err1 := qs.Manager.Live(ctx, qA); err1 == nil {
				if _, err2 := qs.Manager.Live(ctx, qB); err2 == nil {
					break
				}
			}
			if time.Now().After(deadline) {
				t.Fatal("queues did not load into engine")
			}
			time.Sleep(10 * time.Millisecond)
		}

		plain := s.login("plain", "plain-password", "192.0.2.221")
		qagent := s.login("qagent", "qagent-password", "192.0.2.222")
		qagentPark := s.login("qagent_park", "qagent_park-password", "192.0.2.223")
		qsup := s.login("qsup", "qsup-password", "192.0.2.224")
		gadma := s.login("gadma", "gadma-password", "192.0.2.225")
		reca := s.login("reca", "reca-password", "192.0.2.226")
		mgra := s.login("mgra", "mgra-password", "192.0.2.227")
		mgrb := s.login("mgrb", "mgrb-password", "192.0.2.228")

		// Enable multi-company mode so Company A and Company B are completely isolated.
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`,
			access.MultiCompanyKey, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}

		// Place live calls:
		// (a) Dept A talking call: Plain (201) -> Peer A (202, answers at once)
		phPlain.Dial("202")
		talkA := waitLive(t, owner, func(m map[string]any) bool {
			return m["state"] == "talking" && m["department_id"] == deptA
		})
		talkAID := talkA["id"].(string)

		// (b) Dept A parked call: ParkCaller (210) -> ParkPeer (211, answers), then parked on slotA
		phParkCallerA.Dial("211")
		toParkA := waitLive(t, owner, func(m map[string]any) bool {
			return m["state"] == "talking" && m["id"] != talkAID && m["department_id"] == deptA
		})
		parkAID := toParkA["id"].(string)
		mgra.do("POST", "/api/calls/"+parkAID+"/park", map[string]any{"slot_id": slotA, "extension_id": extParkPeerA}).want(t, 200, "park A")

		// (c) Dept A internal ringing call (NOT in any queue): QAgent (203) -> Ringing Colleague (209, does not answer)
		phQAgent.Dial("209")
		ringDeadline := time.Now().Add(5 * time.Second)
		for !phRingA.Ringing() && time.Now().Before(ringDeadline) {
			time.Sleep(10 * time.Millisecond)
		}
		ringA := waitLive(t, owner, func(m map[string]any) bool {
			return m["state"] == "ringing" && m["department_id"] == deptA
		})
		ringAID := ringA["id"].(string)

		// (d) Dept A caller waiting in queue qA (701): Rec A dials 701.
		phRecA.Dial("701")
		deadline = time.Now().Add(5 * time.Second)
		for {
			lq, _ := qs.Manager.Live(ctx, qA)
			if lq.Waiting == 1 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("caller did not enter queue 701")
			}
			time.Sleep(10 * time.Millisecond)
		}

		// (e) Dept B talking call: Mgr B (301) -> Peer B (302, answers at once)
		phMgrB.Dial("302")
		talkB := waitLive(t, owner, func(m map[string]any) bool {
			return m["state"] == "talking" && m["department_id"] == deptB
		})
		talkBID := talkB["id"].(string)

		// What each role sees on the board and may do.

		// 1. Plain user and pure-user queue agent without queue.view get 403 on GET /api/supervisor/live.
		if r := plain.do("GET", "/api/supervisor/live", nil); r.status != 403 {
			t.Fatalf("plain user got %d", r.status)
		}
		if r := qagent.do("GET", "/api/supervisor/live", nil); r.status != 403 {
			t.Fatalf("queue agent without queue.view got %d", r.status)
		}

		// 2. Queue agent with parking.view only (no queue.view, no call.view) sees ONLY parking + own_agent,
		// zero active calls, zero waiting callers, zero queues, zero ring groups.
		bAgentPark := qagentPark.do("GET", "/api/supervisor/live", nil).want(t, 200, "qagent_park").data()
		if len(bAgentPark["calls"].([]any)) != 0 || len(bAgentPark["waiting"].([]any)) != 0 ||
			len(bAgentPark["queues"].([]any)) != 0 || len(bAgentPark["ring_groups"].([]any)) != 0 {
			t.Fatalf("qagent_park leaked non-parking sections: %v", bAgentPark)
		}
		if len(bAgentPark["parked"].([]any)) != 1 {
			t.Fatalf("qagent_park expected 1 parked call in deptA, got %v", bAgentPark["parked"])
		}
		if bAgentPark["own_agent"] == nil {
			t.Fatal("qagent_park missing own_agent panel")
		}
		// The dial codes of parking come with parking.view, as on the old
		// Parking page
		if codes, ok := bAgentPark["park_codes"].(map[string]any); !ok || codes["park_code"] == "" || codes["retrieve_code"] == "" {
			t.Fatalf("qagent_park park codes: %v", bAgentPark["park_codes"])
		}
		// An agent of qA without queue.view: their own queue with the
		// reduced fields (how many wait), never the callers, their marks or
		// the other agents.
		if len(bAgentPark["agents"].([]any)) != 0 {
			t.Fatalf("qagent_park saw agents: %v", bAgentPark["agents"])
		}
		ownQs := bAgentPark["own_agent"].(map[string]any)["queues"].([]any)
		if len(ownQs) != 1 || ownQs[0].(map[string]any)["number"] != "701" || ownQs[0].(map[string]any)["waiting"] != float64(1) {
			t.Fatalf("qagent_park own queues: %v", ownQs)
		}
		if strings.Contains(string(qagentPark.do("GET", "/api/supervisor/live", nil).raw), `"position"`) {
			t.Fatal("qagent_park got the waiting callers' places")
		}

		// 3. Manager of Dept A: numbers agree.
		// - 1 caller waiting in qA -> waiting has 1 item (kind=queue), qA.waiting == 1.
		// - Internal ringing call (203 -> 209) is in calls ("up now"), NEVER in waiting.
		// - Active talking call (201 <-> 202) is in calls ("up now").
		// - Parked call is in parked (1), NOT in calls.
		// - Zero Dept B calls, callers, queues, ring groups, agents or parked slots leak.
		bMgrA := mgra.do("GET", "/api/supervisor/live", nil).want(t, 200, "mgra live").data()
		waitA := bMgrA["waiting"].([]any)
		queuesA := bMgrA["queues"].([]any)
		callsA := bMgrA["calls"].([]any)
		parkedA := bMgrA["parked"].([]any)
		if len(waitA) != 1 || waitA[0].(map[string]any)["kind"] != "queue" {
			t.Fatalf("mgra waiting should hold only the 1 queue caller, got %v", waitA)
		}
		if int(queuesA[0].(map[string]any)["waiting"].(float64)) != len(waitA) {
			t.Fatalf("queue card waiting (%v) disagrees with board waiting (%d)", queuesA[0].(map[string]any)["waiting"], len(waitA))
		}
		waitCallID := waitA[0].(map[string]any)["call_id"].(string)
		if waitCallID == "" || waitCallID == ringAID {
			t.Fatalf("waiting call_id=%q must be queue call and not ringing internal call %q", waitCallID, ringAID)
		}
		seenRingInCalls, seenTalkInCalls, seenWaitInCalls := false, false, false
		for _, raw := range callsA {
			cm := raw.(map[string]any)
			cid := cm["id"].(string)
			if cid == ringAID {
				seenRingInCalls = true
			}
			if cid == talkAID {
				seenTalkInCalls = true
			}
			if cid == waitCallID {
				seenWaitInCalls = true
			}
			if cm["department_id"] == deptB || cid == talkBID {
				t.Fatalf("mgra saw Company B call: %v", cm)
			}
		}
		if !seenRingInCalls || !seenTalkInCalls || seenWaitInCalls {
			t.Fatalf("mgra calls mismatch: ring=%v talk=%v waitDuplicated=%v calls=%v", seenRingInCalls, seenTalkInCalls, seenWaitInCalls, callsA)
		}
		if len(parkedA) != 1 {
			t.Fatalf("mgra parked: %v", parkedA)
		}
		// The queue monitor's details of the waiting caller: place 1, a
		// priority caller, over the one-second service level soon, no
		// callback booked; the queue's counts of the day.
		w0 := waitA[0].(map[string]any)
		if w0["position"] != float64(1) || w0["priority"] != true || w0["callback"] != false {
			t.Fatalf("mgra waiting caller marks: %v", w0)
		}
		for _, k := range []string{"answered", "abandoned", "service_level_percent"} {
			if _, ok := queuesA[0].(map[string]any)[k]; !ok {
				t.Fatalf("mgra queue card without %s: %v", k, queuesA[0])
			}
		}
		deadline = time.Now().Add(5 * time.Second)
		for {
			b := mgra.do("GET", "/api/supervisor/live", nil).want(t, 200, "mgra sla").data()
			if w := b["waiting"].([]any); len(w) == 1 && w[0].(map[string]any)["sla_breached"] == true {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the caller never went over the service level: %v", b["waiting"])
			}
			time.Sleep(50 * time.Millisecond)
		}
		// Agents are the members of the queues mgra may watch (203 and 204
		// of qA), never a colleague who takes no queue calls; people are
		// every extension of her company presence shows.
		if got := boardNumbers(bMgrA["agents"].([]any)); got != "203,204" {
			t.Errorf("mgra agents: %s", got)
		}
		peopleA := mgra.do("GET", "/api/supervisor/live/people", nil).want(t, 200, "mgra people").items()
		people := boardNumbers(peopleA)
		if !strings.Contains(people, "201") || !strings.Contains(people, "209") || strings.Contains(people, "301") {
			t.Errorf("mgra people: %s", people)
		}
		if bMgrA["sections"].(map[string]any)["people"] != true {
			t.Errorf("mgra may list people: %v", bMgrA["sections"])
		}
		// The calls of the people come with each reload, for her people only
		idsA := map[string]bool{}
		for _, raw := range peopleA {
			idsA[raw.(map[string]any)["extension_id"].(string)] = true
		}
		callsOfA := bMgrA["people_calls"].(map[string]any)
		if len(callsOfA) == 0 {
			t.Errorf("mgra people_calls is empty during calls of her company")
		}
		for ext, list := range callsOfA {
			if !idsA[ext] || len(list.([]any)) == 0 {
				t.Errorf("mgra people_calls of %s: %v", ext, list)
			}
		}
		for _, raw := range peopleA {
			pm := raw.(map[string]any)
			want, _ := callsOfA[pm["extension_id"].(string)].([]any)
			if got := pm["calls"].([]any); len(got) != len(want) {
				t.Errorf("person %s has calls %v on the people route and %v in people_calls", pm["number"], got, want)
			}
		}
		// One person per page, searched on the server
		page := mgra.do("GET", "/api/supervisor/live/people?limit=1&offset=1&q=20", nil).want(t, 200, "mgra people page").data()
		if items := page["items"].([]any); len(items) != 1 || page["total"].(float64) < 2 ||
			!strings.HasPrefix(items[0].(map[string]any)["number"].(string), "20") {
			t.Errorf("mgra people page: %v", page)
		}
		for _, raw := range bMgrA["agents"].([]any) {
			am := raw.(map[string]any)
			if am["free"] != false {
				t.Errorf("an agent signed out of every queue counts as free: %v", am)
			}
			if am["may_set_status"] != true {
				t.Errorf("a manager with status.edit cannot set the status of %v", am)
			}
		}
		if strings.Contains(string(mgra.do("GET", "/api/supervisor/live", nil).raw), "Mgr B") ||
			strings.Contains(string(mgra.do("GET", "/api/supervisor/live", nil).raw), "Support B") {
			t.Fatal("mgra board leaked Company B data")
		}

		// 4. Manager of Dept B sees ONLY Company B's talking call, queue and park slot; 0 waiting, 0 parked.
		bMgrB := mgrb.do("GET", "/api/supervisor/live", nil).want(t, 200, "mgrb live").data()
		if len(bMgrB["waiting"].([]any)) != 0 || len(bMgrB["parked"].([]any)) != 0 {
			t.Fatalf("mgrb saw Company A waiting or parked calls: waiting=%v parked=%v", bMgrB["waiting"], bMgrB["parked"])
		}
		if got := boardNumbers(bMgrB["agents"].([]any)); got != "301" {
			t.Errorf("mgrb agents: %s", got)
		}
		if people := boardNumbers(mgrb.do("GET", "/api/supervisor/live/people", nil).want(t, 200, "mgrb people").items()); strings.Contains(people, "20") || strings.Contains(people, "21") {
			t.Errorf("mgrb people from Company A: %s", people)
		}
		for ext := range bMgrB["people_calls"].(map[string]any) {
			if idsA[ext] {
				t.Errorf("mgrb people_calls holds a call of Company A's %s", ext)
			}
		}
		callsB := bMgrB["calls"].([]any)
		if len(callsB) != 1 || callsB[0].(map[string]any)["id"] != talkBID {
			t.Fatalf("mgrb calls: %v", callsB)
		}
		// Cross-company actions from mgrb on Dept A's calls/queues/slots are all refused (404).
		for _, act := range []struct {
			method, path string
			body         any
		}{
			{"POST", "/api/calls/" + talkAID + "/hangup", nil},
			{"POST", "/api/calls/" + talkAID + "/transfer", map[string]any{"number": "301"}},
			{"POST", "/api/calls/" + talkAID + "/park", map[string]any{"slot_id": slotB}},
			{"POST", "/api/calls/" + ringAID + "/divert", map[string]any{"number": "301"}},
			{"POST", "/api/calls/" + talkAID + "/monitor", map[string]any{"mode": "listen"}},
			{"POST", "/api/park-slots/" + slotA + "/retrieve", map[string]any{"call_id": parkAID}},
			{"PATCH", "/api/supervisor/queues/" + qA + "/agents/" + extQAgent, map[string]any{"on_break": true}},
			{"PUT", "/api/queues/" + qA + "/supervisors", map[string]any{"extension_ids": []string{}}},
			{"PUT", "/api/extensions/" + extQAgent + "/status", map[string]any{"status": "dnd"}},
		} {
			if r := mgrb.do(act.method, act.path, act.body); r.status != 404 && r.status != 403 {
				t.Errorf("mgrb cross-company %s %s: got %d %s", act.method, act.path, r.status, r.raw)
			}
		}

		// 5. Queue supervisor (qsup: user role, supervises qA, NO call.view, NO queue.view):
		// Sees qA, qA's 1 waiting caller, and qA's 2 agents; sees ZERO active calls, ring groups, or parked calls.
		bQSup := qsup.do("GET", "/api/supervisor/live", nil).want(t, 200, "qsup live").data()
		if len(bQSup["calls"].([]any)) != 0 || len(bQSup["ring_groups"].([]any)) != 0 || len(bQSup["parked"].([]any)) != 0 {
			t.Fatalf("qsup leaked non-queue sections: %v", bQSup)
		}
		if len(bQSup["waiting"].([]any)) != 1 || bQSup["waiting"].([]any)[0].(map[string]any)["may_divert"] != false {
			t.Fatalf("qsup waiting mismatch: %v", bQSup["waiting"])
		}
		// A supervisor of the queue gets the caller's marks as the queue
		// monitor gave them, the queue's agents and nobody else: no
		// presence.view, so no people.
		if w := bQSup["waiting"].([]any)[0].(map[string]any); w["position"] != float64(1) || w["priority"] != true {
			t.Errorf("qsup waiting caller marks: %v", w)
		}
		if got := boardNumbers(bQSup["agents"].([]any)); got != "203,204" {
			t.Errorf("qsup agents: %s", got)
		}
		// Watching the agents is not setting their status: the board does
		// not offer it and the server refuses it.
		for _, raw := range bQSup["agents"].([]any) {
			if am := raw.(map[string]any); am["may_set_status"] != false {
				t.Errorf("qsup may set the status of %v", am)
			}
		}
		if r := qsup.do("PUT", "/api/extensions/"+extQAgent+"/status", map[string]any{"status": "dnd"}); r.status != 403 && r.status != 404 {
			t.Errorf("qsup set an agent's status: %d %s", r.status, r.raw)
		}
		if bQSup["sections"].(map[string]any)["people"] != false || len(bQSup["people_calls"].(map[string]any)) != 0 {
			t.Errorf("qsup people without presence.view: %v %v", bQSup["sections"], bQSup["people_calls"])
		}
		qsup.do("GET", "/api/supervisor/live/people", nil).want(t, 403, "qsup people without presence.view")
		if bQSup["park_codes"] != nil {
			t.Errorf("qsup park codes without parking.view: %v", bQSup["park_codes"])
		}
		// qsup cannot monitor a non-queue call (talkAID), nor divert/hangup/transfer/park (P23: 404 without call.view).
		if r := qsup.do("POST", "/api/calls/"+talkAID+"/monitor", map[string]any{"mode": "listen", "extension_id": extPlain}); r.status != 404 && r.status != 403 && r.status != 409 {
			t.Errorf("qsup monitored non-queue call: %d %s", r.status, r.raw)
		}
		if r := qsup.do("POST", "/api/calls/"+waitCallID+"/divert", map[string]any{"number": "205"}); r.status != 404 && r.status != 403 {
			t.Errorf("qsup diverted waiting call without call.control: %d %s", r.status, r.raw)
		}

		// 6. Group Admin (gadma: call.view + extension.view, NO status.edit, NO call.control, NO call.listen):
		// may_open_status is true (via extension.view), may_control and may_listen are false, and control/listen actions are refused.
		bGadm := gadma.do("GET", "/api/supervisor/live", nil).want(t, 200, "gadma live").data()
		for _, raw := range bGadm["agents"].([]any) {
			am := raw.(map[string]any)
			if am["department_id"] == deptA && am["may_open_status"] != true {
				t.Errorf("group_admin with extension.view should have may_open_status=true on %v", am)
			}
		}
		for _, raw := range bGadm["calls"].([]any) {
			cm := raw.(map[string]any)
			if cm["may_control"] != false || cm["may_listen"] != false {
				t.Errorf("group_admin should have may_control=false and may_listen=false: %v", cm)
			}
		}
		for _, act := range []struct {
			path string
			body any
			want int
		}{
			{"/api/calls/" + talkAID + "/hangup", nil, 403},
			{"/api/calls/" + talkAID + "/transfer", map[string]any{"number": "206", "extension_id": extPlain}, 403},
			{"/api/calls/" + talkAID + "/park", map[string]any{"slot_id": slotA, "extension_id": extPlain}, 403},
			{"/api/calls/" + ringAID + "/divert", map[string]any{"number": "206"}, 403},
			{"/api/calls/" + talkAID + "/monitor", map[string]any{"mode": "listen", "extension_id": extPlain}, 409},
		} {
			if r := gadma.do("POST", act.path, act.body); r.status != act.want {
				t.Errorf("group_admin POST %s: got %d %s, want %d", act.path, r.status, r.raw, act.want)
			}
		}

		// 7. Receptionist (reca: call.view + call.control, NO ringgroup.view, NO call.listen):
		// ring_groups is empty; cannot monitor (409 monitor_not_allowed); CAN divert ringing call.
		bRecA := reca.do("GET", "/api/supervisor/live", nil).want(t, 200, "reca live").data()
		if len(bRecA["ring_groups"].([]any)) != 0 {
			t.Errorf("receptionist without ringgroup.view saw ring groups: %v", bRecA["ring_groups"])
		}
		if r := reca.do("POST", "/api/calls/"+talkAID+"/monitor", map[string]any{"mode": "listen", "extension_id": extPlain}); r.status != 409 {
			t.Errorf("receptionist without call.listen monitored call: %d %s", r.status, r.raw)
		}
		// Divert internal ringing call to Peer A (202, auto-answers).
		reca.do("POST", "/api/calls/"+ringAID+"/divert", map[string]any{"number": "202"}).want(t, 200, "reca divert")

		// Now log QSup's supervised agent (QAgent, 203, first hang up ringAID) into qA so QAgent answers waitCallID,
		// then verify qsup CAN Listen -> Whisper -> Barge -> Stop on that queue call.
		mgra.do("POST", "/api/calls/"+ringAID+"/hangup", nil).want(t, 200, "end diverted call")
		deadline = time.Now().Add(5 * time.Second)
		for phQAgent.Calls() != 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		qsup.do("PATCH", "/api/supervisor/queues/"+qA+"/agents/"+extQAgent, map[string]any{"logged_in": true}).want(t, 200, "qsup log in agent")
		// Wait for QAgent's phone to ring with the queued call, then answer it.
		deadline = time.Now().Add(5 * time.Second)
		for !phQAgent.Ringing() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if !phQAgent.Answer() {
			t.Fatal("qagent could not answer queued call")
		}
		waitLive(t, owner, func(m map[string]any) bool {
			return m["id"] == waitCallID && m["state"] == "talking"
		})
		// Queue waiting count drops back to 0.
		bQSupAfter := qsup.do("GET", "/api/supervisor/live", nil).want(t, 200, "qsup after answer").data()
		if len(bQSupAfter["waiting"].([]any)) != 0 {
			t.Fatalf("waiting should be 0 once queue call is answered: %v", bQSupAfter["waiting"])
		}
		qsupQ0 := bQSupAfter["queues"].([]any)[0].(map[string]any)
		if int(qsupQ0["waiting"].(float64)) != 0 {
			t.Fatalf("queue card waiting should be 0: %v", qsupQ0)
		}
		// Each agent comes once with the queue call it talks in; the queue
		// card repeats neither its agents nor its callers (#873)
		if _, ok := qsupQ0["agents"]; ok {
			t.Errorf("the queue card repeats its agents: %v", qsupQ0)
		}
		if _, ok := qsupQ0["callers"]; ok {
			t.Errorf("the queue card repeats its callers: %v", qsupQ0)
		}
		var talking map[string]any
		for _, raw := range bQSupAfter["agents"].([]any) {
			if raw.(map[string]any)["extension_id"] == extQAgent {
				talking = raw.(map[string]any)
			}
		}
		if talking == nil || talking["call_id"] != waitCallID {
			t.Fatalf("the agent in the supervised queue's call should carry call_id %q: %v", waitCallID, talking)
		}
		// qsup starts listening on their supervised queue's answered call, switches to whisper & barge, then stops.
		mon := qsup.do("POST", "/api/calls/"+waitCallID+"/monitor", map[string]any{"mode": "listen", "extension_id": extQAgent}).want(t, 200, "qsup listen").data()
		monID := mon["call_id"].(string)
		// Wait until QSup's phone answers the monitor call so the monitor session is live.
		deadline = time.Now().Add(5 * time.Second)
		for {
			sessions := qsup.do("GET", "/api/supervisor/live", nil).want(t, 200, "qsup session live").data()["sessions"].([]any)
			if len(sessions) > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("qsup monitor session did not start")
			}
			time.Sleep(15 * time.Millisecond)
		}
		qsup.do("PATCH", "/api/monitor/sessions/"+monID, map[string]any{"mode": "whisper"}).want(t, 200, "qsup whisper")
		qsup.do("PATCH", "/api/monitor/sessions/"+monID, map[string]any{"mode": "barge"}).want(t, 200, "qsup barge")
		qsup.do("DELETE", "/api/monitor/sessions/"+monID, nil).want(t, 200, "qsup stop")
		// Once waitCallID ends, signed-in QAgent wraps up for three seconds:
		// the countdown's end is on the board and the agent is not free.
		mgra.do("POST", "/api/calls/"+waitCallID+"/hangup", nil).want(t, 200, "end queue call")
		deadline = time.Now().Add(3 * time.Second)
		for {
			b := qsup.do("GET", "/api/supervisor/live", nil).want(t, 200, "qsup wrap-up").data()
			var agent map[string]any
			for _, raw := range b["agents"].([]any) {
				if raw.(map[string]any)["extension_id"] == extQAgent {
					agent = raw.(map[string]any)
				}
			}
			m := agent["queues"].([]any)[0].(map[string]any)
			if m["state"] == "wrap_up" {
				if m["wrap_up_until"] == nil || m["free"] != false || agent["free"] != false {
					t.Fatalf("an agent wrapping up: %v", agent)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the agent never wrapped up: %v", agent)
			}
			time.Sleep(15 * time.Millisecond)
		}
		// After it QAgent becomes available and qA.free_agents reports 1
		// (never 0), and the agent's own row agrees.
		deadline = time.Now().Add(10 * time.Second)
		for {
			bIdle := qsup.do("GET", "/api/supervisor/live", nil).want(t, 200, "qsup idle").data()
			q0 := bIdle["queues"].([]any)[0].(map[string]any)
			if int(q0["free_agents"].(float64)) == 1 && int(q0["total_agents"].(float64)) == 2 {
				free := 0
				for _, raw := range bIdle["agents"].([]any) {
					if raw.(map[string]any)["free"] == true {
						free++
					}
				}
				if free != 1 || len(bIdle["agents"].([]any)) != 2 {
					t.Fatalf("the agents list counts %d of %d free, the queue card 1 of 2", free, len(bIdle["agents"].([]any)))
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("expected qA free_agents=1 logged_in=1 once signed-in agent is idle, got %v", q0)
			}
			time.Sleep(15 * time.Millisecond)
		}

		// 8. Impersonating session: owner viewing as plain gets 403; owner viewing as mgra sees ONLY Company A.
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": plainID, "reason": "Check plain"}).want(t, 200, "impersonate plain")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"
		if r := owner.do("GET", "/api/supervisor/live", nil); r.status != 403 {
			t.Errorf("owner impersonating plain got %d, want 403", r.status)
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop plain")
		delete(owner.headers, "X-NeoPBX-Viewing-As")

		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": mgrAID, "reason": "Check mgra"}).want(t, 200, "impersonate mgra")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"
		impBoard := owner.do("GET", "/api/supervisor/live", nil).want(t, 200, "impersonated mgra board").data()
		for _, raw := range impBoard["calls"].([]any) {
			if raw.(map[string]any)["id"] == talkBID {
				t.Error("owner impersonating mgra leaked Company B active call")
			}
		}
		if r := owner.do("POST", "/api/calls/"+talkBID+"/hangup", nil); r.status != 404 {
			t.Errorf("owner impersonating mgra hung up Company B call: %d", r.status)
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop mgra")
		delete(owner.headers, "X-NeoPBX-Viewing-As")

		// 9. Restricted API token (parking.view only, read-only) and MustEnrol 2FA session.
		parkTok := mgra.do("POST", "/api/tokens", map[string]any{"name": "park-reader", "permissions": []string{"parking.view"}, "read_only": true}).want(t, 201, "park token").data()["token"].(string)
		tokClient := s.client("192.0.2.229")
		tokClient.bearer = parkTok
		tokBoard := tokClient.do("GET", "/api/supervisor/live", nil).want(t, 200, "park token board").data()
		if len(tokBoard["calls"].([]any)) != 0 || len(tokBoard["queues"].([]any)) != 0 || len(tokBoard["parked"].([]any)) != 1 {
			t.Errorf("park-only token board mismatch: calls=%v queues=%v parked=%v", tokBoard["calls"], tokBoard["queues"], tokBoard["parked"])
		}
		if r := tokClient.do("POST", "/api/calls/"+talkAID+"/hangup", nil); r.status != 403 {
			t.Errorf("read-only park token hung up call: %d", r.status)
		}

		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require 2fa")
		mustEnrol := s.client("192.0.2.230")
		if ans := mustEnrol.do("POST", "/api/auth/login", map[string]any{"username": "mgra", "password": "mgra-password"}).want(t, 200, "must enrol"); ans.data()["must_enrol"] != true {
			t.Fatalf("expected must_enrol: %s", ans.raw)
		}
		if r := mustEnrol.do("GET", "/api/supervisor/live", nil); r.status != 403 || r.code() != "second_factor_enrolment_required" {
			t.Errorf("must_enrol session on live board: %d %s", r.status, r.raw)
		}
		if r := mustEnrol.do("POST", "/api/calls/"+talkAID+"/hangup", nil); r.status != 403 || r.code() != "second_factor_enrolment_required" {
			t.Errorf("must_enrol session on hangup: %d %s", r.status, r.raw)
		}

		// Clean up active calls before shutdown.
		owner.do("POST", "/api/park-slots/"+slotA+"/retrieve", map[string]any{"call_id": parkAID, "extension_id": extPeerA}).want(t, 200, "retrieve parked")
		for _, cid := range []string{talkAID, parkAID, waitCallID, talkBID} {
			owner.do("POST", "/api/calls/"+cid+"/hangup", nil)
		}
	})
}

// A break holds in every queue the agent is signed in to, so a supervisor
// or admin starts or ends it only when they may change the agents of each
// of those queues; the live answers say where they may (may_break). The
// agent's own break and the owner are not limited (#567).
func TestABreakReachesOnlyQueuesThePersonMayChange(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		q, anna, _ := supervisedQueue(t, s, owner)
		owner.do("PUT", "/api/queues/"+q+"/supervisors", map[string]any{"extension_ids": []string{anna}}).want(t, 200, "supervisor")
		// Ben has an account of his own, and is an agent of Support and of
		// a queue of another department
		benUser := s.addUser(owner, "ben", "", "user")
		ben := owner.do("POST", "/api/extensions", map[string]any{"number": "203", "name": "Ben B", "account_id": benUser}).want(t, 201, "ben").data()["id"].(string)
		owner.do("PATCH", "/api/queues/"+q, map[string]any{"agents": []any{map[string]any{"extension_id": ben}}}).want(t, 200, "agent of Support")
		sales := s.department(owner, "Sales")
		q2 := owner.do("POST", "/api/queues", map[string]any{"number": "802", "name": "Sales", "department_id": sales,
			"agents": []any{map[string]any{"extension_id": ben}}}).want(t, 201, "Sales queue").data()["id"].(string)
		a := s.login("anna", "anna-password", "192.0.2.182")
		path := "/api/supervisor/queues/" + q + "/agents/" + ben
		mayBreak := func(c *client) any {
			t.Helper()
			for _, it := range c.do("GET", "/api/supervisor/queues/"+q, nil).want(t, 200, "live").data()["agents"].([]any) {
				if m := it.(map[string]any); m["extension_id"] == ben {
					return m["may_break"]
				}
			}
			t.Fatal("Ben is not on the queue")
			return nil
		}

		// A supervisor of some of his queues: refused, both ways, with what to do instead
		r := a.do("PATCH", path, map[string]any{"on_break": true})
		if r.status != 403 || r.code() != "queue_break_other_queues" || !strings.Contains(string(r.raw), "Log them out of this queue instead") {
			t.Fatalf("a supervisor of one of his queues started his break: %d %s", r.status, r.raw)
		}
		if got := mayBreak(a); got != false {
			t.Errorf("may_break for a supervisor of one of his queues: %v", got)
		}
		owner.do("PATCH", path, map[string]any{"on_break": true}).want(t, 200, "the owner starts the break")
		if r := a.do("PATCH", path, map[string]any{"on_break": false}); r.status != 403 || r.code() != "queue_break_other_queues" {
			t.Fatalf("a supervisor of one of his queues ended his break: %d %s", r.status, r.raw)
		}
		owner.do("PATCH", path, map[string]any{"on_break": false}).want(t, 200, "the owner ends the break")

		// A manager of Support alone, which Sales is not: refused too
		s.addUser(owner, "mara", defaultDepartment(t, owner), "manager")
		mara := s.login("mara", "mara-password", "192.0.2.183")
		if r := mara.do("PATCH", path, map[string]any{"on_break": true}); r.status != 403 || r.code() != "queue_break_other_queues" {
			t.Fatalf("a manager of one of his departments started his break: %d %s", r.status, r.raw)
		}

		// Supervisor of none: the Sales queue stays closed to her
		if r := a.do("PATCH", "/api/supervisor/queues/"+q2+"/agents/"+ben, map[string]any{"on_break": true}); r.status != 404 {
			t.Fatalf("a queue she does not supervise: %d %s", r.status, r.raw)
		}

		// Ben himself takes his own break, whatever his queues
		b := s.login("ben", "ben-password", "192.0.2.184")
		b.do("PATCH", "/api/me/agent", map[string]any{"on_break": true}).want(t, 200, "his own break")
		b.do("PATCH", "/api/me/agent", map[string]any{"on_break": false}).want(t, 200, "his own break ended")

		// A supervisor of all his queues may
		owner.do("PUT", "/api/queues/"+q2+"/supervisors", map[string]any{"extension_ids": []string{anna}}).want(t, 200, "supervisor of Sales")
		if got := mayBreak(a); got != true {
			t.Errorf("may_break for a supervisor of all his queues: %v", got)
		}
		a.do("PATCH", path, map[string]any{"on_break": true}).want(t, 200, "a supervisor of all his queues starts the break")
		a.do("PATCH", path, map[string]any{"on_break": false}).want(t, 200, "and ends it")

		// Signed out of Sales, his break reaches Support alone: the manager of Support may
		owner.do("PATCH", "/api/supervisor/queues/"+q2+"/agents/"+ben, map[string]any{"logged_in": false}).want(t, 200, "out of Sales")
		mara.do("PATCH", path, map[string]any{"on_break": true}).want(t, 200, "the manager of Support")
	})
}
