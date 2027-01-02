package console

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/eventlog"
)

// The Lines routes show a department role only the lines GET /api/trunks
// shows it, and test a line only with trunk.edit of a system role.
func TestLineRoutesKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.171")
		support := s.department(owner, "Support")
		s.addUser(owner, "sam", support, "group_admin")
		sam := s.login("sam", "sam-password", "192.0.2.172")

		mk := func(name, host, dept string) string {
			id := owner.do("POST", "/api/trunks", map[string]any{"name": name, "template_id": "generic", "transport": "udp",
				"password": "test-only-trunk-password", "settings": map[string]any{"mode": "register", "host": host, "username": "acct-1", "from_user": "acct-1", "caller_id_mode": "pai"}}).
				want(t, 201, name).data()["id"].(string)
			owner.do("PUT", "/api/trunks/"+id+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": dept}}}).
				want(t, 200, "assign "+name)
			return id
		}
		salesLine := mk("Sales line", "sip.sales.example.com", sales)
		officeLine := mk("Head office line", "sip.office.example.com", main)
		owner.do("PATCH", "/api/trunks/"+officeLine, map[string]any{"enabled": false}).want(t, 200, "turn off")

		ids := func(c *client) map[string]map[string]any {
			out := map[string]map[string]any{}
			for _, it := range c.do("GET", "/api/trunks/states", nil).want(t, 200, "states").items() {
				m := it.(map[string]any)
				out[m["trunk_id"].(string)] = m
			}
			return out
		}
		all := ids(owner)
		if len(all) != 2 || all[salesLine]["state"] != "no_engine" || all[salesLine]["reason"] != "engine_off" || all[officeLine]["state"] != "off" {
			t.Errorf("the owner's states: %v", all)
		}
		if got := ids(gina); len(got) != 1 || got[salesLine] == nil {
			t.Errorf("sales sees the states %v", got)
		}
		if got := ids(sam); len(got) != 0 {
			t.Errorf("support sees the states %v", got)
		}

		// The status names the state in the same words, and the address
		st := owner.do("GET", "/api/trunks/"+salesLine+"/status", nil).want(t, 200, "status").data()
		if st["state"] != "no_engine" || st["reason"] != "engine_off" || st["host"] != "sip.sales.example.com" || st["transport"] != "udp" {
			t.Errorf("status: %v", st)
		}

		// The test needs trunk.edit of a system role; it says why it could
		// not try without the phone engine
		res := owner.do("POST", "/api/trunks/"+salesLine+"/test", nil).want(t, 200, "test").data()
		if res["result"] != "engine_off" || res["host"] != "sip.sales.example.com" {
			t.Errorf("test without the engine: %v", res)
		}
		// The same line again right away waits its turn (#880)
		if a := owner.do("POST", "/api/trunks/"+salesLine+"/test", nil); a.status != 429 || a.code() != "trunk_test_too_soon" {
			t.Errorf("a second test right away: %d %s", a.status, a.raw)
		}
		// A line from a provider's template: its address comes from the
		// template, without the saved password, and only a role that reads
		// the account's fields gets it
		plusnet := owner.do("POST", "/api/trunks", map[string]any{"name": "Plusnet line", "template_id": "plusnet-ipfonie-extended",
			"enabled": false, "inputs": map[string]any{"login": "3023125"}, "password": "test-only-trunk-password"}).want(t, 201, "plusnet").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+plusnet+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": sales}}}).
			want(t, 200, "assign plusnet")
		if res := owner.do("POST", "/api/trunks/"+plusnet+"/test", nil).want(t, 200, "test plusnet").data(); res["result"] != "engine_off" || res["host"] != "sip.ipfonie.de" {
			t.Errorf("test of a template's line: %v", res)
		}
		if st := owner.do("GET", "/api/trunks/"+plusnet+"/status", nil).want(t, 200, "plusnet status").data(); st["host"] != "sip.ipfonie.de" {
			t.Errorf("the owner's status of a template's line: %v", st)
		}
		if st := gina.do("GET", "/api/trunks/"+plusnet+"/status", nil).want(t, 200, "plusnet status for sales").data(); st["host"] != "" || st["port"] != 0.0 {
			t.Errorf("sales reads the address of a template's line: %v", st)
		}
		owner.do("DELETE", "/api/trunks/"+plusnet, nil).want(t, 200, "delete plusnet")
		if a := gina.do("POST", "/api/trunks/"+salesLine+"/test", nil); a.status != 403 {
			t.Errorf("a department role tested a line: %d %s", a.status, a.raw)
		}
		if a := sam.do("POST", "/api/trunks/"+salesLine+"/test", nil); a.status != 403 && a.status != 404 {
			t.Errorf("another department tested a line: %d %s", a.status, a.raw)
		}

		// History: only the line's own changes, only for whoever sees it
		ctx := context.Background()
		at := time.Date(2026, 12, 8, 6, 0, 0, 0, time.UTC)
		// A Rejected whose provider did not answer Asterisk's checks went
		// down as unreachable, as the line's state says it (#877).
		for i, ev := range []struct{ code, id, reg, reachable string }{
			{eventlog.CodeTrunkDown, salesLine, "Rejected", "false"},
			{eventlog.CodeTrunkDown, officeLine, "Unregistered", ""},
			{eventlog.CodeTrunkUp, salesLine, "Registered", "true"},
			{eventlog.CodeTrunkDown, salesLine, "Rejected", "true"},
			{eventlog.CodeTrunkUp, salesLine, "Registered", ""},
			{eventlog.CodeTrunkDown, salesLine, "Unregistered", ""},
		} {
			details := map[string]string{"trunk_id": ev.id, "name": "x", "registration": ev.reg}
			if ev.reachable != "" {
				details["reachable"] = ev.reachable
			}
			if err := eventlog.Write(ctx, db, ev.code, details, at.Add(time.Duration(i)*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		h := gina.do("GET", "/api/trunks/"+salesLine+"/history", nil).want(t, 200, "history").items()
		var said []string
		for _, it := range h {
			e := it.(map[string]any)
			said = append(said, fmt.Sprintf("%s/%s", e["state"], e["reason"]))
		}
		if want := []string{"down/not_registered", "up/", "down/rejected", "up/", "down/unreachable"}; !reflect.DeepEqual(said, want) {
			t.Errorf("history of the sales line: %v, want %v", said, want)
		}
		if a := gina.do("GET", "/api/trunks/"+officeLine+"/history", nil); a.status != 404 {
			t.Errorf("history of another department's line: %d %s", a.status, a.raw)
		}
		if a := sam.do("GET", "/api/trunks/"+salesLine+"/history", nil); a.status != 404 {
			t.Errorf("support read the sales line's history: %d %s", a.status, a.raw)
		}

		// In multi-company mode a line of no department is the server's:
		// no department role sees its state
		spare := owner.do("POST", "/api/trunks", map[string]any{"name": "Spare", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.20", "caller_id_mode": "pai"}}).want(t, 201, "spare").data()["id"].(string)
		if got := ids(gina); got[spare] == nil {
			t.Errorf("single company: sales does not see the line of no department: %v", got)
		}
		if err := db.SetConfig(ctx, access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		if got := ids(gina); got[spare] != nil || got[salesLine] == nil {
			t.Errorf("multi-company: sales sees %v", got)
		}
		if a := gina.do("GET", "/api/trunks/"+spare+"/history", nil); a.status != 404 {
			t.Errorf("multi-company: history of the server's line: %d", a.status)
		}

		// What an emergency call does: the engine's order, naming only the
		// lines a person sees
		order := func(c *client) ([]any, float64, string) {
			e := c.do("GET", "/api/emergency", nil).want(t, 200, "emergency").data()
			r := e["routes"].([]any)[0].(map[string]any)
			named := []any{}
			for _, h := range r["lines"].([]any) {
				if id := h.(map[string]any)["trunk_id"]; id != "" {
					named = append(named, id)
				}
			}
			return named, r["hidden_lines"].(float64), r["gap"].(string)
		}
		if o, hidden, gap := order(owner); len(o) != 2 || hidden != 0 || gap != "no_trunk_set" {
			t.Errorf("the owner's emergency order: %v hidden %v gap %q", o, hidden, gap)
		}
		if o, hidden, _ := order(gina); len(o) != 1 || o[0] != salesLine || hidden != 1 {
			t.Errorf("sales' emergency order: %v hidden %v", o, hidden)
		}
		if o, hidden, _ := order(sam); len(o) != 0 || hidden != 2 {
			t.Errorf("support's emergency order: %v hidden %v", o, hidden)
		}
		owner.do("PUT", "/api/emergency", map[string]any{"trunk_id": officeLine, "caller_id": "+493023125100"}).want(t, 200, "choose the line that is off")
		if _, _, gap := order(owner); gap != "trunk_off" {
			t.Errorf("the chosen line is off: gap %q", gap)
		}
		owner.do("PUT", "/api/emergency", map[string]any{"trunk_id": salesLine, "caller_id": "+493023125100"}).want(t, 200, "choose the sales line")
		if o, _, gap := order(owner); gap != "" || len(o) == 0 || o[0] != salesLine {
			t.Errorf("ready: %v gap %q", o, gap)
		}
	})
}
