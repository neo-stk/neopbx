package console

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// recordingMailDoc is a flow that takes a message and mails it, with the
// recording unless recording is "".
func recordingMailDoc(to, recording string) map[string]any {
	node := func(id, typ string, cfg map[string]any) map[string]any {
		return map[string]any{"id": id, "type": typ, "label": "", "x": 0, "y": 0, "config": cfg}
	}
	edge := func(from, port, to string) map[string]any {
		return map[string]any{"from": from, "port": port, "to": to}
	}
	return map[string]any{"format": callflows.Format, "version": 1, "variables": []any{map[string]any{"name": "message", "type": "string"}},
		"nodes": []any{node("start", "start", map[string]any{}),
			node("rec", "record", map[string]any{"variable": "message", "max_seconds": 60, "silence_seconds": 5}),
			node("mail", "email", map[string]any{"to": to, "subject": "Message", "body": "A message", "recording": recording}),
			node("bye", "disconnect", map[string]any{"prompts": []any{map[string]any{"prompt": "general.goodbye"}}})},
		"edges": []any{edge("start", "next", "rec"), edge("rec", "recorded", "mail"), edge("rec", "empty", "bye"),
			edge("mail", "sent", "bye"), edge("mail", "failed", "bye")}}
}

// A mail step that sends a recording along needs the permission to listen
// to the recordings of the flow's department besides callflow.edit (#545),
// at every way such a step gets into a flow, runs, or comes to another
// department, with departments as with companies.
func TestAMailWithARecordingNeedsThePermissionToListen(t *testing.T) {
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
				owner.do("POST", "/api/roles", map[string]any{"key": "hears", "name": "Flows and recordings", "base_role": "group_admin",
					"permissions": []string{"callflow.view", "callflow.edit", "recording.view"}}).want(t, 201, "hears role")
				s.addUser(owner, "flo", sales, "flows")
				hanID := s.addUser(owner, "han", sales, "hears")
				if !multi {
					owner.do("PUT", "/api/departments/"+support+"/members/"+hanID, map[string]any{"role": "flows"}).want(t, 200, "han edits in Support")
				}
				flo, han := s.login("flo", "flo-password", "192.0.2.184"), s.login("han", "han-password", "192.0.2.185")
				refused := func(a answer, what string) {
					t.Helper()
					if a.status != 403 || a.code() != "call_flow_recording_mail_not_allowed" {
						t.Errorf("%s: %d %s", what, a.status, a.raw)
					}
				}
				const office = "office@fernhill.example"
				with, without := recordingMailDoc(office, "message"), recordingMailDoc(office, "")
				refused(flo.do("POST", "/api/call-flows", map[string]any{"number": "310", "name": "Night", "department_id": sales, "document": with}), "an import")
				check := func(c *client) any {
					return c.do("POST", "/api/call-flows/check", map[string]any{"department_id": sales, "document": with}).
						want(t, 200, "check").data()["recording_permission_required_in"]
				}
				if a, b := check(flo), check(han); a != "Sales" || b != nil {
					t.Errorf("the check says %v and %v", a, b)
				}
				id := han.do("POST", "/api/call-flows", map[string]any{"number": "310", "name": "Night", "department_id": sales, "document": with}).
					want(t, 201, "han's flow").data()["id"].(string)
				path := "/api/call-flows/" + id
				refused(flo.do("POST", path+"/publish", map[string]any{}), "a publish")
				han.do("POST", path+"/publish", map[string]any{}).want(t, 200, "han publishes")
				if d := flo.do("GET", path, nil).want(t, 200, "flow").data(); d["recording_permission_required_in"] != "Sales" {
					t.Errorf("the flow does not say what flo lacks: %v", d["recording_permission_required_in"])
				}
				refused(flo.do("PUT", path+"/draft", map[string]any{"document": recordingMailDoc("someone@fernhill.example", "message")}), "another address")
				refused(flo.do("POST", path+"/versions/1/publish", map[string]any{}), "the old version again")
				flo.do("PUT", path+"/draft", map[string]any{"document": without}).want(t, 200, "without the recording")
				refused(flo.do("PUT", path+"/draft", map[string]any{"document": with}), "adding it again")
				refused(flo.do("POST", path+"/versions/1/restore", nil), "restoring it")
				if v := flo.do("GET", path+"/versions/1", nil).want(t, 200, "version").data()["sms_unavailable"]; v == nil {
					t.Error("the version does not say why flo cannot publish it")
				}
				if !multi {
					refused(han.do("PATCH", path, map[string]any{"department_id": support}), "a move into Support")
				}
				// A ready flow starts without it for flo, with it for han
				for name, c := range map[string]*client{"flo": flo, "han": han} {
					number := map[string]string{"flo": "311", "han": "312"}[name]
					d := c.do("POST", "/api/call-flows", map[string]any{"number": number, "name": "After hours " + name, "department_id": sales,
						"template": "closed_hours"}).want(t, 201, name+"'s ready flow").data()["draft"].(map[string]any)
					for _, n := range d["nodes"].([]any) {
						if n := n.(map[string]any); n["type"] == "email" {
							got, _ := n["config"].(map[string]any)["recording"].(string)
							if want := map[string]string{"flo": "", "han": "message"}[name]; got != want {
								t.Errorf("%s's ready flow mails %q", name, got)
							}
						}
					}
				}
			})
		})
	}
}
