package console

import (
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/webpush"
)

func TestPushUsesCurrentSessionLimits(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		service, received := pushServer(t)
		var push *webpush.Service
		server := newServerWith(t, db, map[string]string{
			"NEOPBX_SESSION_IDLE_SECONDS": "3600", "NEOPBX_SESSION_MAX_SECONDS": "7200",
		}, withPush(t, db, service, &push))
		owner := server.setup()
		first := server.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		second := server.addUser(owner, "ada", server.department(owner, "Sales"), "user")
		subscribe := func(browser *client, name string) {
			t.Helper()
			browser.do("POST", "/api/webcaller/push/subscriptions", browserSubscription(service.URL+"/"+name)).want(t, 201, "subscribe")
		}
		subscribe(server.login("ben", "ben-password", "192.0.2.31"), "desk")
		active := server.login("ada", "ada-password", "192.0.2.32")
		subscribe(active, "office")
		remembered := server.client("192.0.2.33")
		remembered.do("POST", "/api/auth/login", map[string]any{"username": "ada", "password": "ada-password", "remember": true}).want(t, 200, "remember")
		subscribe(remembered, "phone")
		check := func(account string, want int) {
			t.Helper()
			id, err := strconv.ParseInt(account, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			before := received.Load()
			sent, failed, err := push.SendTo(t.Context(), []int64{id}, webpush.Message{Type: "test"})
			if got := int(received.Load() - before); err != nil || sent != want || failed != 0 || got != want {
				t.Errorf("sent %d, failed %d, received %d, want %d: %v", sent, failed, got, want, err)
			}
		}
		server.clock.Add(time.Hour - time.Second)
		check(first, 1)
		check(second, 2)
		active.do("GET", "/api/auth/verify", nil).want(t, 200, "activity")
		owner.stepUp(ownerPassword)
		server.clock.Add(time.Second)
		check(first, 0)
		check(second, 2)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company")
		check(first, 0)
		check(second, 2)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"session_max_age_seconds": 3600}).want(t, 200, "shorten sessions")
		check(second, 1)
	})
}
