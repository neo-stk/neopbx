package console

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
)

// Whoever keeps what an account may do hears of each change of it: what a role
// may do, a person's or a role's panel access, and an account that is disabled
// or enabled.
func TestAChangeOfRightsIsAnnounced(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		ben := s.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		owner.do("POST", "/api/roles", map[string]any{"key": "desk", "name": "Front desk", "base_role": "user", "permissions": []string{"chat.view"}}).
			want(t, 201, "role")
		bus := s.srv.Deps().Bus
		sub := bus.Subscribe(events.TypeAccessChanged)
		defer bus.Unsubscribe(sub)
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{"PUT", "/api/roles/desk/permissions", map[string]any{"permissions": []string{}}},
			{"PUT", "/api/roles/desk/panel-access", map[string]any{"sections": map[string]string{}}},
			{"PUT", "/api/users/" + ben + "/panel-access", map[string]any{"sections": map[string]string{}}},
			{"POST", "/api/users/" + ben + "/disable", nil},
			{"POST", "/api/users/" + ben + "/enable", nil},
		} {
			for len(sub.Ch) > 0 {
				<-sub.Ch
			}
			owner.do(c.method, c.path, c.body).want(t, 200, c.path)
			select {
			case <-sub.Ch:
			case <-time.After(5 * time.Second):
				t.Errorf("%s %s is not announced", c.method, c.path)
			}
		}
	})
}
