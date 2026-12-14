package console

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

func TestLiveCallFollowsThePartiesAfterTransfer(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				source := &controlSource{dir: t.TempDir()}
				phones := fake.New(intclock.Real(), fake.Options{})
				journal := calling.NewJournal(db)
				service, err := pbx.New(pbx.Options{ConfigDir: source.dir, Source: source, Control: &pbxControl{}, Link: controlLink{phones}, Journal: journal})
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
				server.addUser(owner, "inside", department, "receptionist")
				server.addUser(owner, "outside", server.department(owner, "Support"), "receptionist")
				inside := server.login("inside", "inside-password", "192.0.2.61")
				outside := server.login("outside", "outside-password", "192.0.2.62")
				desk := func(name, number, address string) (*client, *fake.Phone) {
					t.Helper()
					account := server.addUser(owner, name, department, "user")
					body := map[string]any{"number": number, "name": name, "department_id": department, "account_id": account}
					id := owner.do("POST", "/api/extensions", body).want(t, 201, "extension").data()["id"].(string)
					source.mu.Lock()
					source.users = append(source.users, engine.Extension{ID: id, Number: number, DepartmentID: department})
					source.devices = append(source.devices, engine.Device{ID: number, ExtensionID: id})
					source.mu.Unlock()
					phone := phones.AddPhone("dev-"+number, asterisk.Party{Number: number}, fake.Behaviour{AnswerAfter: time.Millisecond})
					return server.login(name, name+"-password", address), phone
				}
				alice, caller := desk("alice", "201", "192.0.2.63")
				ben, transferor := desk("ben", "202", "192.0.2.64")
				kim, _ := desk("kim", "203", "192.0.2.65")
				if _, err := service.Apply(t.Context()); err != nil {
					t.Fatal(err)
				}
				for _, kind := range []string{"blind", "attended"} {
					t.Run(kind, func(t *testing.T) {
						caller.Dial("202")
						id := waitLive(t, ben, func(call map[string]any) bool { return call["state"] == "talking" })["id"].(string)
						path := "/api/calls/" + id
						body := map[string]any{"number": "203"}
						if kind == "attended" {
							transferor.Hold()
							transferor.Dial("203")
							other := waitLive(t, ben, func(call map[string]any) bool { return call["id"] != id && call["state"] == "talking" })
							body = map[string]any{"call_id": other["id"]}
						}
						ben.do("POST", path+"/transfer", body).want(t, 200, kind)
						waitLive(t, kim, func(call map[string]any) bool { return call["id"] == id && call["state"] == "talking" })
						for person, want := range map[*client]bool{ben: false, outside: false, alice: true, kim: true, inside: true} {
							items := person.do("GET", "/api/calls/live", nil).want(t, 200, "live calls").items()
							if want && (len(items) != 1 || items[0].(map[string]any)["id"] != id) || !want && len(items) != 0 {
								t.Errorf("live calls after transfer: %d, want visible=%v", len(items), want)
							}
							if !want {
								answer := person.do("POST", path+"/hold", nil)
								if answer.status != 404 || answer.code() != "call_not_found" {
									t.Errorf("hold after transfer: %d %s", answer.status, answer.code())
								}
							}
						}
						for person, want := range map[*client]bool{ben: false, kim: true} {
							seen := false
							for _, row := range person.do("GET", "/api/switchboard", nil).want(t, 200, "switchboard").data()["extensions"].([]any) {
								for _, call := range row.(map[string]any)["calls"].([]any) {
									seen = seen || call.(map[string]any)["call_id"] == id
								}
							}
							if seen != want {
								t.Errorf("switchboard shows the call: %v, want %v", seen, want)
							}
						}
						kim.do("POST", path+"/hold", nil).want(t, 200, "recipient holds")
						kim.do("POST", path+"/resume", nil).want(t, 200, "recipient resumes")
						alice.do("POST", path+"/hangup", nil).want(t, 200, "caller hangs up")
						if err := journal.Flush(t.Context()); err != nil {
							t.Fatal(err)
						}
						ben.do("GET", path, nil).want(t, 200, "Ben's call log")
						outside.do("GET", path, nil).want(t, 404, "other department's call log")
					})
				}
			})
		})
	}
}
