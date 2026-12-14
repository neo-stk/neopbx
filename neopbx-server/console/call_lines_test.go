package console

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

type lineTeam struct {
	dept, extension, device, line, name string
	admin, user                         *client
}

func TestCallLineVisibility(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				calls, err := calling.New(db, "a-test-secret-of-length")
				if err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				ast := fake.New(intclock.Real(), fake.Options{})
				service, err := pbx.New(pbx.Options{ConfigDir: dir, Source: &controlSource{dir: dir}, Control: &pbxControl{},
					Link: controlLink{ast}, Directory: calls.Directory(), Routing: calls.Directory()})
				if err != nil {
					t.Fatal(err)
				}
				service.Start(t.Context())
				t.Cleanup(service.Stop)
				server := serveLive(t, newServerWith(t, db, nil, func(options *Options) {
					options.Calling, options.PBX = calls, service
				}))
				owner := server.setup()
				owner.stepUp(ownerPassword)
				line := func(name, number, department string) string {
					id := owner.do("POST", "/api/trunks", map[string]any{"name": name, "template_id": "generic", "transport": "udp",
						"main_number": number, "numbers": []string{number}, "settings": map[string]any{"mode": "address", "host": "192.0.2.20", "caller_id_mode": "pai"}}).want(t, 201, name).data()["id"].(string)
					if department != "" {
						owner.do("PUT", "/api/trunks/"+id+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": department}}}).want(t, 200, "assign line")
					}
					return id
				}
				team := func(name, number, main string) lineTeam {
					department := server.department(owner, name)
					server.addUser(owner, name+"admin", department, "group_admin")
					account := server.addUser(owner, name+"user", department, "user")
					ext := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "account_id": account,
						"department_id": department}).want(t, 201, "extension").data()["id"].(string)
					device := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": name, "kind": "desk_phone"}).want(t, 201, "device").data()["id"].(string)
					return lineTeam{dept: department, extension: ext, device: device, line: line(name, main, department), name: name,
						admin: server.login(name+"admin", name+"admin-password", "192.0.2.11"), user: server.login(name+"user", name+"user-password", "192.0.2.12")}
				}
				sales := team("sales", "201", "+493023125001")
				support := team("support", "301", "+493023125002")
				shared := line("shared", "+493023125003", "")
				owner.do("POST", "/api/outbound-rules", map[string]any{"name": "All", "trunk_ids": []string{sales.line, support.line, shared}}).want(t, 201, "rule")
				if mode == "companies" {
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				hub := live.NewHub(live.Options{Bus: server.srv.Deps().Bus, Lookup: calls.Directory()})
				go hub.Run(t.Context())
				for _, pair := range [][2]lineTeam{{sales, support}, {support, sales}} {
					own, other := pair[0], pair[1]
					visible := map[string]string{own.line: own.name}
					if mode == "departments" {
						visible[shared] = "shared"
					}
					t.Run(own.name+"/filters", func(t *testing.T) {
						got := map[string]string{}
						for _, raw := range own.admin.do("GET", "/api/calls/filters", nil).want(t, 200, "filters").data()["trunks"].([]any) {
							item := raw.(map[string]any)
							got[item["id"].(string)] = item["name"].(string)
						}
						if !reflect.DeepEqual(got, visible) {
							t.Errorf("filter lines %v, want %v", got, visible)
						}
					})
					t.Run(own.name+"/dry-runs", func(t *testing.T) {
						checkDryRunLines(t, owner, own, other, visible)
					})
					t.Run(own.name+"/sockets", func(t *testing.T) {
						checkSocketLines(t, server, hub, own, other, shared, visible)
					})
					t.Run(own.name+"/live", func(t *testing.T) {
						phone := ast.AddPhone("dev-"+own.device, asterisk.Party{Name: own.name}, fake.Behaviour{})
						ast.AddPhone("trk-"+own.line, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Millisecond})
						phone.Dial("+493023125909")
						defer phone.HangUp()
						for viewer, want := range map[*client]string{own.user: "", own.admin: own.name, owner: own.name} {
							got := waitLive(t, viewer, func(call map[string]any) bool { return call["trunk_id"] == own.line })
							if got["trunk_name"] != want {
								t.Errorf("live name %q, want %q", got["trunk_name"], want)
							}
						}
					})
				}
			})
		})
	}
}

func checkDryRunLines(t *testing.T, owner *client, own, other lineTeam, visible map[string]string) {
	t.Helper()
	for path, number := range map[string]string{"/api/emergency/dry-run": "112", "/api/outbound-rules/dry-run": "+493023125909"} {
		body := map[string]any{"extension_id": own.extension, "number": number}
		other.admin.do("POST", path, body).want(t, 404, "other department")
		all := owner.do("POST", path, body).want(t, 200, "owner").data()
		got := own.admin.do("POST", path, body).want(t, 200, "department").data()
		rows, full := got["trunks"].([]any), all["trunks"].([]any)
		if len(rows) != 3 || len(rows) != len(full) || all["caller_id_warning"] != got["caller_id_warning"] {
			t.Fatalf("%s: %v, owner sees %v", path, got, all)
		}
		for position, raw := range full {
			want := raw.(map[string]any)
			if visible[want["trunk_id"].(string)] == "" {
				for _, field := range []string{"trunk_id", "trunk_name", "number", "caller_id", "caller_id_e164"} {
					want[field] = ""
				}
				want["carries_caller_id"] = false
			}
			if !reflect.DeepEqual(rows[position], want) {
				t.Errorf("%s position %d: %v, want %v", path, position, rows[position], want)
			}
		}
	}
}

func checkSocketLines(t *testing.T, server *liveServer, hub *live.Hub, own, other lineTeam, shared string, visible map[string]string) {
	t.Helper()
	url := strings.Replace(server.url, "/ws/console-events", "/ws/api-events", 1)
	admin, _ := server.dial(own.admin)
	user, _ := server.dial(own.user)
	body := map[string]any{"name": "calls", "permissions": []string{"call.view"}}
	token := own.admin.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
	api, _ := server.dialWithHeaders(url, http.Header{"Authorization": {"Bearer " + token}})
	if admin == nil || user == nil || api == nil {
		t.Fatal("an events socket was refused")
	}
	defer admin.close()
	defer user.close()
	defer api.close()
	for _, id := range []string{own.line, other.line, shared} {
		call := &engine.CallSnapshot{ID: own.name + id, State: engine.CallRinging, DepartmentID: own.dept, TrunkID: id,
			From: engine.Party{ExtensionID: own.extension}, StartedAt: time.Now()}
		publish := func() { hub.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, Call: call}) }
		publish()
		for _, viewer := range []struct {
			socket            *sock
			name, field, want string
		}{{user, "user", "call", ""}, {admin, "admin", "call", visible[id]}, {api, "token", "data", visible[id]}} {
			var received map[string]any
			waitFor(t, func() bool {
				if waitLiveEvent(t, viewer.socket, time.Second, func(event map[string]any) bool {
					received, _ = event[viewer.field].(map[string]any)
					return received["id"] == call.ID
				}) != nil {
					return true
				}
				publish()
				return false
			})
			if received["trunk_name"] != viewer.want {
				t.Errorf("%s on %s: got %q, want %q", id, viewer.name, received["trunk_name"], viewer.want)
			}
		}
	}
}
