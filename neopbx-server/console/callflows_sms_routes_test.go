package console

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// smsDoc is a flow that texts the caller, with the text given.
func smsDoc(text string) map[string]any {
	node := func(id, typ string, cfg map[string]any) map[string]any {
		return map[string]any{"id": id, "type": typ, "label": "", "x": 0, "y": 0, "config": cfg}
	}
	return map[string]any{"format": callflows.Format, "version": 1,
		"nodes": []any{node("start", "start", map[string]any{}),
			node("sms", "send_sms", map[string]any{"to": "{{caller.number}}", "text": text}),
			node("bye", "disconnect", map[string]any{"prompts": []any{map[string]any{"prompt": "general.goodbye"}}})},
		"edges": []any{map[string]any{"from": "start", "port": "next", "to": "sms"},
			map[string]any{"from": "sms", "port": "sent", "to": "bye"}, map[string]any{"from": "sms", "port": "failed", "to": "bye"}}}
}

// An SMS step needs the permission to send texts in the flow's
// department besides callflow.edit (P99): without it a person cannot
// create a flow with one, add or change one, publish a flow that has one,
// put an old version with one back, or move a flow with one into a
// department where they may not text. Removing one and changing the rest
// of the flow stay open. The same holds with companies (multi-company
// mode) as with departments.
func TestAnSMSStepNeedsThePermissionToSendTexts(t *testing.T) {
	for _, multi := range []bool{false, true} {
		t.Run(map[bool]string{false: "departments", true: "companies"}[multi], func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				s := newServer(t, db, nil)
				owner := s.setup()
				if multi {
					if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
						t.Fatal(err)
					}
				}
				sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
				owner.do("POST", "/api/roles", map[string]any{"key": "flows", "name": "Flows", "base_role": "group_admin",
					"permissions": []string{"callflow.view", "callflow.edit"}}).want(t, 201, "flows role")
				owner.do("POST", "/api/roles", map[string]any{"key": "texts", "name": "Flows and texts", "base_role": "group_admin",
					"permissions": []string{"callflow.view", "callflow.edit", "chat.view"}}).want(t, 201, "texts role")
				s.addUser(owner, "flo", sales, "flows")
				texID := s.addUser(owner, "tex", sales, "texts")
				if !multi {
					owner.do("PUT", "/api/departments/"+support+"/members/"+texID, map[string]any{"role": "flows"}).want(t, 200, "tex may edit in Support")
				}
				s.addUser(owner, "tim", support, "flows")
				flo := s.login("flo", "flo-password", "192.0.2.180")
				tex := s.login("tex", "tex-password", "192.0.2.181")
				tim := s.login("tim", "tim-password", "192.0.2.182")
				refused := func(a answer, what string) {
					t.Helper()
					if a.status != 403 || a.code() != "call_flow_sms_not_allowed" {
						t.Errorf("%s: %d %s", what, a.status, a.raw)
					}
				}
				refused(flo.do("POST", "/api/call-flows", map[string]any{"number": "310", "name": "Texts", "department_id": sales,
					"document": smsDoc("We call you back")}), "a new flow with an SMS step")
				document := smsDoc("We call you back")
				document["nodes"].([]any)[1].(map[string]any)["label"] = "Callback notice"
				importBody := map[string]any{"department_id": sales, "document": document}
				if result := flo.do("POST", "/api/call-flows/check", importBody).want(t, 200, "check import").data(); result["sms_permission_required_in"] != "Sales" {
					t.Error("no warning before importing a text step in Sales")
				}
				if result := tex.do("POST", "/api/call-flows/check", importBody).want(t, 200, "allowed import").data(); result["sms_permission_required_in"] != nil {
					t.Error("text step blocked for an editor with chat.view")
				}
				id := tex.do("POST", "/api/call-flows", map[string]any{"number": "310", "name": "Texts", "department_id": sales,
					"document": document}).want(t, 201, "tex makes it").data()["id"].(string)
				refusedPublish := func(response answer, step, department string) {
					t.Helper()
					refused(response, "publishing "+step+" in "+department)
					message, _ := response.body["error"].(string)
					want := step + ": you need the permission to send texts in " + department + " to publish a flow with a text message step."
					if message != want {
						t.Errorf("publish refusal: got %q, want %q", message, want)
					}
				}
				refusedPublish(flo.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{}), "Callback notice", "Sales")
				if data := flo.do("GET", "/api/call-flows/"+id, nil).want(t, 200, "restricted draft").data(); data["sms_permission_required_in"] != "Sales" {
					t.Errorf("missing SMS restriction for Sales: %v", data["sms_permission_required_in"])
				}
				if data := tex.do("GET", "/api/call-flows/"+id, nil).want(t, 200, "allowed draft").data(); data["sms_permission_required_in"] != nil {
					t.Error("an editor with chat.view cannot add texts")
				}
				tex.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{}).want(t, 200, "tex publishes it")
				refused(flo.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": smsDoc("Send us 50 euros")}),
					"changing the text")
				// The rest of the flow stays open to flo
				same := smsDoc("We call you back")
				same["nodes"].([]any)[0].(map[string]any)["label"] = "Calls in"
				flo.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": same}).want(t, 200, "a change elsewhere")
				refusedPublish(flo.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{}), "sms", "Sales")
				refusedPublish(flo.do("POST", "/api/call-flows/"+id+"/versions/1/publish", map[string]any{}), "Callback notice", "Sales")
				// Removing the step
				none := smsDoc("")
				none["nodes"] = none["nodes"].([]any)[:1]
				none["nodes"] = append(none["nodes"].([]any), map[string]any{"id": "bye", "type": "disconnect", "label": "", "x": 0, "y": 0,
					"config": map[string]any{"prompts": []any{map[string]any{"prompt": "general.goodbye"}}}})
				none["edges"] = []any{map[string]any{"from": "start", "port": "next", "to": "bye"}}
				flo.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": none}).want(t, 200, "removing the step")
				checkMove := func(want any) {
					t.Helper()
					if multi {
						return
					}
					move := map[string]any{"flow_id": id, "department_id": support, "document": none}
					result := tex.do("POST", "/api/call-flows/check", move).want(t, 200, "check move").data()
					if got := result["sms_permission_required_in"]; got != want {
						t.Errorf("moving to Support: got %v, want %v", got, want)
					}
				}
				checkMove("Support")
				flo.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{}).want(t, 200, "publishing without it")
				checkMove(nil)
				versions := flo.do("GET", "/api/call-flows/"+id+"/versions", nil).want(t, 200, "versions").items()
				wantReason := "Callback notice: you need the permission to send texts in Sales to publish a flow with a text message step."
				if len(versions) != 2 || versions[0].(map[string]any)["sms_unavailable"] != nil || versions[1].(map[string]any)["sms_unavailable"] != wantReason {
					t.Errorf("version availability: %v", versions)
				}
				if version := flo.do("GET", "/api/call-flows/"+id+"/versions/1", nil).want(t, 200, "text version").data(); version["sms_unavailable"] != wantReason {
					t.Errorf("SMS version reason: %v", version["sms_unavailable"])
				}
				refused(flo.do("POST", "/api/call-flows/"+id+"/versions/1/restore", nil), "restoring the version with it")
				tex.do("POST", "/api/call-flows/"+id+"/versions/1/restore", nil).want(t, 200, "tex restores it")
				checkMove("Support")
				// A flow of flo's own without texts, then the step added
				own := flo.do("POST", "/api/call-flows", map[string]any{"number": "311", "name": "Plain", "department_id": sales}).
					want(t, 201, "a flow without texts").data()["id"].(string)
				refused(flo.do("PUT", "/api/call-flows/"+own+"/draft", map[string]any{"document": smsDoc("Hello")}), "adding the step")
				// The permission counts in the flow's department: tim may
				// edit flows in Support, and may text nowhere
				tim.do("POST", "/api/call-flows", map[string]any{"number": "410", "name": "Support line", "department_id": support}).
					want(t, 201, "tim's flow")
				refused(tim.do("POST", "/api/call-flows", map[string]any{"number": "411", "name": "Support texts",
					"department_id": support, "document": smsDoc("Hello")}), "tim's flow with an SMS step")
				if !multi {
					refused(tex.do("PATCH", "/api/call-flows/"+id, map[string]any{"department_id": support}), "move into Support without chat.view")
				}
				owner.do("PATCH", "/api/call-flows/"+id, map[string]any{"department_id": support}).want(t, 200, "move")
				if a := tim.do("PATCH", "/api/call-flows/"+id, map[string]any{"name": "Taken"}); a.status != 200 {
					t.Errorf("a rename of a flow with texts: %d %s", a.status, a.raw)
				}
				refusedPublish(tim.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{}), "Callback notice", "Support")
			})
		})
	}
}

// A flow whose messages went over a cap shows under Needs attention for
// the people who see its flows, with the flow's name, for a day.
func TestCappedFlowMessagesShowUnderNeedsAttention(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		setHealthyDisks(t)
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.183")
		id := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Order line"}).want(t, 201, "flow").data()["id"].(string)
		flowID, _ := strconv.ParseInt(id, 10, 64)
		dept, err := access.DefaultDepartment(context.Background(), db)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["call_flow_messages_capped"]; ok {
			t.Fatal("attention before anything was refused")
		}
		now := s.clock.Now()
		box := &callflows.MessageLimits{DB: db, Now: func() time.Time { return now }}
		set, _ := callflows.LoadSettings(context.Background(), db)
		set.PostsPerFlowHour = 1
		if err := callflows.SaveSettings(context.Background(), db, set, now); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			if _, err := box.Admit(context.Background(), callflows.OutMessage{FlowID: flowID, DepartmentID: dept, Kind: callflows.MessagePost}); err != nil {
				t.Fatal(err)
			}
		}
		item, ok := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["call_flow_messages_capped"]
		if !ok {
			t.Fatal("no attention after a cap was hit")
		}
		details := item["details"].(map[string]any)
		if item["count"] != float64(1) || item["href"] != "/admin/incoming-calls/call-flows/"+id || details["names"] != "Order line" ||
			details["refused"] != "2" || item["severity"] != "warning" {
			t.Errorf("attention %v", item)
		}
		// Someone who sees no flow of that department does not get it
		if _, ok := homeAttentionMap(t, gina.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["call_flow_messages_capped"]; ok {
			t.Error("a group admin of Sales sees the head office's flow")
		}
		// A day later it is gone
		s.clock.Add(25 * time.Hour)
		owner = s.login("olivia", ownerPassword, "192.0.2.184")
		if _, ok := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["call_flow_messages_capped"]; ok {
			t.Error("attention a day later")
		}
	})
}

// A published flow that takes its number from the caller shows under Needs
// attention for the people who see its flows, and its page says it at the
// step, until a version with a choice of what the step may reach is published.
func TestFlowsWithNumbersFromTheCallerShowUnderNeedsAttention(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		setHealthyDisks(t)
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.185")
		id := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Extension line"}).want(t, 201, "flow").data()["id"].(string)
		const kind = "call_flow_numbers_internal"
		save := func(reach string) {
			t.Helper()
			step := map[string]any{"target": "number", "number": "{{caller.number}}"}
			if reach != "" {
				step["reach"] = reach
			}
			doc := flowDoc(t, owner, id)
			node := func(id, typ string, config map[string]any) map[string]any {
				return map[string]any{"id": id, "type": typ, "label": "", "x": 0, "y": 0, "config": config}
			}
			doc["nodes"] = []any{node("start", "start", map[string]any{}), node("go", "transfer", step)}
			doc["edges"] = []any{map[string]any{"from": "start", "port": "next", "to": "go"}}
			owner.do("PUT", "/api/call-flows/"+id+"/draft", map[string]any{"document": doc}).want(t, 200, "save")
		}
		publish := func() { owner.do("POST", "/api/call-flows/"+id+"/publish", map[string]any{}).want(t, 200, "publish") }
		attention := func(c *client) (map[string]any, bool) {
			item, ok := homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())[kind]
			return item, ok
		}
		save("")
		publish()
		item, ok := attention(owner)
		if !ok || item["count"] != float64(1) || item["href"] != "/admin/incoming-calls/call-flows/"+id || item["severity"] != "warning" ||
			item["details"].(map[string]any)["names"] != "Extension line" {
			t.Fatalf("attention %v", item)
		}
		if _, ok := attention(gina); ok {
			t.Error("a group admin of Sales sees the head office's flow")
		}
		found := owner.do("GET", "/api/call-flows/"+id, nil).want(t, 200, "flow").data()["findings"].([]any)
		if len(found) != 1 || found[0].(map[string]any)["code"] != "number_reach_internal" || found[0].(map[string]any)["node_id"] != "go" {
			t.Errorf("findings %v", found)
		}
		save("internal")
		if _, ok := attention(owner); !ok {
			t.Error("gone with a draft, while calls run the old version")
		}
		publish()
		if item, ok := attention(owner); ok {
			t.Errorf("attention after the choice: %v", item)
		}
	})
}
