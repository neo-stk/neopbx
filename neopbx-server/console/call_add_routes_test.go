package console

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Holding, transferring, merging and adding for someone else needs
// call.control in the call's department and in the extension's, in two
// departments as in two companies; the live board says the same of each
// call as the routes do; and an emergency call belongs to its own people.
func TestCallControlForSomeoneElse(t *testing.T) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { callControlForSomeoneElse(t, db, multi) })
		})
	}
}

func callControlForSomeoneElse(t *testing.T, db *store.DB, multi bool) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	src := &controlSource{dir: t.TempDir()}
	ast := fake.New(intclock.Real(), fake.Options{})
	svc, err := pbx.New(pbx.Options{ConfigDir: src.dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast},
		Routing: engine.StaticRouting{R: &engine.Routing{Plan: plan,
			Trunks:    map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Outbound: true, MainNumber: "+493023125000"}},
			Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"}}}})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start(t.Context())
	t.Cleanup(svc.Stop)
	s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
	owner := s.setup()
	sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
	uma := s.addUser(owner, "uma", sales, "user")
	sam := s.addUser(owner, "sam", sales, "receptionist")
	if multi {
		if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
	} else {
		// Sam sees Support's calls and controls none
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/roles", map[string]any{"key": "watcher", "name": "Watcher", "base_role": "group_admin",
			"permissions": []string{"call.view"}}).want(t, 201, "role")
		owner.do("PUT", "/api/departments/"+support+"/members/"+sam, map[string]any{"role": "watcher"}).want(t, 200, "sam watches Support")
	}
	ids, phones := map[string]string{}, map[string]*fake.Phone{}
	for number, department := range map[string]string{"201": sales, "202": sales, "203": sales, "204": sales, "301": support, "302": support} {
		body := map[string]any{"number": number, "name": "Desk " + number, "department_id": department}
		if number == "201" {
			body["account_id"] = uma
		}
		if number == "204" {
			body["account_id"] = sam
		}
		id := owner.do("POST", "/api/extensions", body).want(t, 201, "extension "+number).data()["id"].(string)
		ids[number] = id
		src.mu.Lock()
		src.users = append(src.users, engine.Extension{ID: id, Number: number, Name: "Desk " + number, DepartmentID: department})
		src.devices = append(src.devices, engine.Device{ID: "d" + number, ExtensionID: id})
		src.mu.Unlock()
		phones[number] = ast.AddPhone("dev-d"+number, asterisk.Party{Number: number}, fake.Behaviour{AnswerAfter: time.Millisecond})
	}
	line := ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	line.SetNumber("112", fake.Behaviour{AnswerAfter: time.Millisecond})
	if _, err := svc.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	umaC := s.login("uma", "uma-password", "192.0.2.181")
	samC := s.login("sam", "sam-password", "192.0.2.182")
	talks := func(from, to string) string {
		phones[from].Dial(to)
		return waitLive(t, owner, func(m map[string]any) bool {
			return m["state"] == "talking" && m["from"].(map[string]any)["extension"] == from
		})["id"].(string)
	}
	// controls is what the board lets the person act for on a call
	controls := func(c *client, id string) string {
		board := c.do("GET", "/api/supervisor/live", nil).want(t, 200, "board").data()
		for _, it := range board["calls"].([]any) {
			if m := it.(map[string]any); m["id"] == id {
				return fmt.Sprint(m["control_extension_ids"])
			}
		}
		return "no call"
	}

	// A call of Sales: Sam adds 203 for 202
	id := talks("201", "202")
	path := "/api/calls/" + id
	if got, want := controls(samC, id), fmt.Sprint([]any{ids["202"], ids["201"]}); got != want {
		t.Errorf("sam may act for %s, want %s", got, want)
	}
	phones["203"].SetBehaviour(fake.Behaviour{})
	samC.do("POST", path+"/add", map[string]any{"number": "203", "extension_id": ids["202"]}).want(t, 200, "add")
	live := waitLive(t, umaC, func(m map[string]any) bool { return m["adding"] != nil })
	if a := live["adding"].(map[string]any); a["state"] != "ringing" || a["party"].(map[string]any)["extension"] != "203" {
		t.Errorf("adding %v", a)
	}
	if a := umaC.do("POST", path+"/add", map[string]any{"number": "203"}); a.status != 409 || a.code() != "party_being_added" {
		t.Errorf("a second party: %d %s", a.status, a.raw)
	}
	umaC.do("POST", path+"/add/cancel", nil).want(t, 200, "cancel")
	if a := umaC.do("POST", path+"/add/cancel", nil); a.code() != "nobody_being_added" {
		t.Errorf("cancel again: %d %s", a.status, a.raw)
	}
	// Sam may add others to a colleague's call, and himself only with the
	// right to listen in on it (#2671)
	himself := map[string]any{"number": "204", "extension_id": ids["202"]}
	if a := samC.do("POST", path+"/add", himself); a.status != 403 || !strings.Contains(string(a.raw), "call.listen") {
		t.Errorf("sam adds himself without call.listen: %d %s", a.status, a.raw)
	}
	owner.stepUp(ownerPassword)
	owner.do("PUT", "/api/departments/"+sales+"/members/"+sam, map[string]any{"role": "manager"}).want(t, 200, "sam manages Sales")
	phones["204"].SetBehaviour(fake.Behaviour{})
	samC.do("POST", path+"/add", himself).want(t, 200, "sam adds himself with call.listen")
	samC.do("POST", path+"/add/cancel", map[string]any{"extension_id": ids["202"]}).want(t, 200, "sam cancels")
	owner.do("PUT", "/api/departments/"+sales+"/members/"+sam, map[string]any{"role": "receptionist"}).want(t, 200, "sam is at the reception again")
	for number, code := range map[string]string{"": "number_invalid", "999": "transfer_refused", "202": "number_not_addable", "112": "emergency_not_addable"} {
		if a := umaC.do("POST", path+"/add", map[string]any{"number": number}); a.code() != code {
			t.Errorf("add %q: %d %s, want %s", number, a.status, a.raw, code)
		}
	}
	phones["203"].SetBehaviour(fake.Behaviour{AnswerAfter: time.Millisecond})
	umaC.do("POST", path+"/add", map[string]any{"number": "203"}).want(t, 200, "uma adds")
	waitLive(t, umaC, func(m map[string]any) bool { return len(m["parties"].([]any)) == 3 })
	if a := umaC.do("POST", path+"/add", map[string]any{"number": "301"}); a.code() != "call_has_three_parties" {
		t.Errorf("a fourth party: %d %s", a.status, a.raw)
	}
	log := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
	if strings.Count(log, `"call.party_added"`) != 3 || strings.Count(log, `"call.party_add_cancelled"`) != 2 {
		t.Errorf("audit entries: %s", log)
	}
	owner.do("POST", path+"/hangup", nil).want(t, 200, "end")

	// A call of Support with 202 in it: Sam controls 202, not the call.
	// Two companies never call each other
	if !multi {
		id = talks("301", "202")
		path = "/api/calls/" + id
		if got := controls(samC, id); got != "[]" {
			t.Errorf("sam may act for %s on a call of Support", got)
		}
		for route, body := range map[string]map[string]any{"hold": {}, "transfer": {"number": "203"}, "add": {"number": "203"}, "add/cancel": {}, "merge": {"call_id": id},
			"park": {}, "dtmf": {"digits": "1"}} {
			body["extension_id"] = ids["202"]
			if a := samC.do("POST", path+"/"+route, body); a.status != 403 {
				t.Errorf("%s on a call of Support: %d %s", route, a.status, a.raw)
			}
		}
		owner.do("POST", path+"/hangup", nil).want(t, 200, "end")
	} else {
		id = talks("301", "302")
	}
	for _, m := range []string{"hold", "add"} {
		if a := umaC.do("POST", "/api/calls/"+id+"/"+m, map[string]any{"number": "203"}); a.status != 404 {
			t.Errorf("%s by someone outside the call: %d %s", m, a.status, a.raw)
		}
	}

	// Uma's emergency call: nobody acts for her, she does herself
	phones["201"].Dial("112")
	id = waitLive(t, umaC, func(m map[string]any) bool { return m["emergency"] == true && m["state"] == "talking" })["id"].(string)
	path = "/api/calls/" + id
	if got := controls(samC, id); got != "[]" {
		t.Errorf("sam may act for %s on an emergency call", got)
	}
	for route, body := range map[string]map[string]any{"hold": {}, "transfer": {"number": "203"}, "park": {}, "add": {"number": "203"}, "dtmf": {"digits": "1"}} {
		body["extension_id"] = ids["201"]
		if a := samC.do("POST", path+"/"+route, body); a.status != 409 || a.code() != "call_is_emergency" {
			t.Errorf("%s on an emergency call by someone else: %d %s", route, a.status, a.raw)
		}
	}
	for _, c := range []*client{samC, owner} {
		if a := c.do("POST", path+"/recording", map[string]any{"action": "stop"}); a.status != 409 || a.code() != "call_is_emergency" {
			t.Errorf("the recording of an emergency call by someone else: %d %s", a.status, a.raw)
		}
		if a := c.do("POST", path+"/hangup", nil); a.status != 409 || a.code() != "emergency_call_not_yours" {
			t.Errorf("ending an emergency call by someone else: %d %s", a.status, a.raw)
		}
	}
	for _, it := range owner.do("GET", "/api/supervisor/live", nil).want(t, 200, "board").data()["calls"].([]any) {
		if m := it.(map[string]any); m["id"] == id && m["may_control"] != false {
			t.Error("the board lets the owner end uma's emergency call")
		}
	}
	if !phones["201"].TalksTo(line) {
		t.Fatal("uma lost the emergency call")
	}
	umaC.do("POST", path+"/hold", nil).want(t, 200, "uma holds")
	umaC.do("POST", path+"/resume", nil).want(t, 200, "uma resumes")
	// Sam gets her extension meanwhile: the call is still nobody's but hers
	// (#2777)
	owner.do("PATCH", "/api/extensions/"+ids["204"], map[string]any{"account_id": ""}).want(t, 200, "sam's own")
	time.Sleep(3 * time.Millisecond)
	owner.do("PATCH", "/api/extensions/"+ids["201"], map[string]any{"account_id": sam}).want(t, 200, "201 to sam")
	if a := samC.do("POST", path+"/hangup", nil); a.status != 409 || a.code() != "emergency_call_not_yours" {
		t.Errorf("the next person of the extension ends the emergency call: %d %s", a.status, a.raw)
	}
	if a := samC.do("POST", path+"/hold", nil); a.status == 200 {
		t.Error("the next person of the extension holds the emergency call")
	}
	umaC.do("POST", path+"/hangup", nil).want(t, 200, "uma hangs up")
}
