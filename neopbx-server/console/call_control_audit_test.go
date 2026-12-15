package console

import (
	"bytes"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

func TestCallControlReportsFailedAuditWrites(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				source := &controlSource{dir: t.TempDir()}
				phones := fake.New(intclock.Real(), fake.Options{})
				service, err := pbx.New(pbx.Options{ConfigDir: source.dir, Source: source, Control: &pbxControl{}, Link: controlLink{phones}})
				if err != nil {
					t.Fatal(err)
				}
				service.Start(t.Context())
				t.Cleanup(service.Stop)
				server := newServerWith(t, db, nil, func(options *Options) { options.PBX = service })
				owner := server.setup()
				if mode == "companies" {
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				department := defaultDepartment(t, owner)
				account := server.addUser(owner, "ben", department, "user")
				server.addUser(owner, "ada", server.department(owner, "Support"), "receptionist")
				var desk *fake.Phone
				for _, number := range []string{"201", "202", "203"} {
					body := map[string]any{"number": number, "name": "Desk " + number, "department_id": department}
					if number == "201" {
						body["account_id"] = account
					}
					id := owner.do("POST", "/api/extensions", body).want(t, 201, "extension").data()["id"].(string)
					source.mu.Lock()
					source.users = append(source.users, engine.Extension{ID: id, Number: number, DepartmentID: department})
					source.devices = append(source.devices, engine.Device{ID: number, ExtensionID: id})
					source.mu.Unlock()
					phone := phones.AddPhone("dev-"+number, asterisk.Party{Number: number}, fake.Behaviour{AnswerAfter: time.Millisecond})
					if number == "201" {
						desk = phone
					}
				}
				if _, err := service.Apply(t.Context()); err != nil {
					t.Fatal(err)
				}
				ben := server.login("ben", "ben-password", "192.0.2.61")
				ada := server.login("ada", "ada-password", "192.0.2.62")
				refuse := `CREATE TRIGGER reject_call_audit BEFORE INSERT ON audit_log WHEN NEW.target_type = 'call'
					BEGIN SELECT RAISE(FAIL, 'reject_call_audit'); END`
				if db.Dialect() == store.Postgres {
					refuse = `ALTER TABLE audit_log ADD CONSTRAINT reject_call_audit CHECK (target_type <> 'call')`
				}
				if _, err := db.Exec(t.Context(), refuse); err != nil {
					t.Fatal(err)
				}
				var captured bytes.Buffer
				previous := log.Writer()
				log.SetOutput(&captured)
				defer log.SetOutput(previous)
				id := ben.do("POST", "/api/calls", map[string]any{"number": "202"}).want(t, 201, "start").data()["id"].(string)
				path := "/api/calls/" + id
				waitLive(t, ben, func(call map[string]any) bool { return call["id"] == id && call["state"] == "talking" })
				ada.do("POST", path+"/hold", nil).want(t, 404, "outside the department")
				ben.do("POST", path+"/hold", nil).want(t, 200, "hold")
				ben.do("POST", path+"/resume", nil).want(t, 200, "resume")
				ben.do("POST", path+"/transfer", map[string]any{"number": "203"}).want(t, 200, "transfer")
				waitLive(t, owner, func(call map[string]any) bool { return call["id"] == id && call["state"] == "talking" })
				owner.do("POST", path+"/hangup", nil).want(t, 200, "hang up")
				expected := map[string]string{"call.started": id, "call.held": id, "call.resumed": id, "call.transferred": id, "call.ended": id}
				for _, operation := range []struct{ route, action string }{{"transfer", "call.joined"}, {"merge", "call.merged"}} {
					desk.Dial("202")
					first := waitLive(t, ben, func(call map[string]any) bool { return call["state"] == "talking" })["id"].(string)
					desk.Hold()
					desk.Dial("203")
					second := waitLive(t, ben, func(call map[string]any) bool { return call["id"] != first && call["state"] == "talking" })
					ben.do("POST", "/api/calls/"+first+"/"+operation.route, map[string]any{"call_id": second["id"]}).want(t, 200, operation.action)
					expected[operation.action] = first
					owner.do("POST", "/api/calls/"+first+"/hangup", nil).want(t, 200, "end joined call")
				}
				log.SetOutput(previous)
				for action, callID := range expected {
					found := 0
					for _, line := range strings.Split(captured.String(), "\n") {
						if strings.Contains(line, action) && strings.Contains(line, callID) && strings.Contains(line, "reject_call_audit") {
							found++
						}
					}
					if found != 1 {
						t.Errorf("got %d failure reports for %s on call %s, want one", found, action, callID)
					}
				}
			})
		})
	}
}
