package console

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

func TestAPIEventsDistinguishPersonalAndDepartmentAudiences(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newLiveServer(t, db)
				url := strings.Replace(server.url, "/ws/console-events", "/ws/api-events", 1)
				owner := server.setup()
				sales := server.department(owner, "Sales")
				support := server.department(owner, "Support")
				if mode == "companies" {
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				salesID := server.addUser(owner, "sales", sales, "manager")
				supportID := server.addUser(owner, "support", support, "manager")
				publish := func(id string, audience live.Audience) {
					server.srv.Deps().Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{
						Type: live.TypeCallRinging, At: httpx.TimeOf(time.Now()), Call: &live.Call{ID: id, State: "ringing"}, Audience: audience,
					}})
				}
				for _, person := range []struct{ name, account, dept, other, otherDept string }{
					{"sales", salesID, sales, supportID, support}, {"support", supportID, support, salesID, sales},
				} {
					user := server.login(person.name, person.name+"-password", "192.0.2.72")
					for _, full := range []bool{false, true} {
						input := map[string]any{"name": "calls " + strconv.FormatBool(full), "full": full}
						if !full {
							input["permissions"] = []string{"call.view"}
						}
						token := user.do("POST", "/api/tokens", input).want(t, 201, "token").data()["token"].(string)
						socket, status := server.dialWithHeaders(url, http.Header{"Authorization": {"Bearer " + token}})
						if socket == nil {
							t.Fatalf("socket refused: %d", status)
						}
						deadline := time.Now().Add(10 * time.Second)
						for {
							publish("ready", live.Audience{})
							frame, closed, _ := next(t, socket, 500*time.Millisecond)
							if strings.Contains(frame, `"id":"ready"`) {
								break
							}
							if closed || time.Now().After(deadline) {
								t.Fatal("socket did not receive the ready frame")
							}
						}
						publish("other", live.Audience{Accounts: []int64{mustID(t, person.other)}})
						publish("outside", live.Audience{Permission: "call.view", Department: mustID(t, person.otherDept)})
						publish("personal", live.Audience{Accounts: []int64{mustID(t, person.account)}})
						publish("allowed", live.Audience{Accounts: []int64{mustID(t, person.account)}, Permission: "call.view", Department: mustID(t, person.dept)})
						want := []string{"allowed"}
						if full {
							want = []string{"personal", "allowed"}
						}
						for _, id := range want {
							frame, _, _ := next(t, socket, 5*time.Second)
							if !strings.Contains(frame, `"id":"`+id+`"`) {
								t.Fatalf("%s full=%v: wanted %s, got %s", person.name, full, id, frame)
							}
						}
						socket.close()
					}
				}
			})
		})
	}
}
