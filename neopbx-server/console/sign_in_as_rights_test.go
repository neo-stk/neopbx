package console

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An admin who is signed in as somebody has the rights both hold (#3159): on
// every route, in the live socket and in what the console shows.
func TestSignedInAsSomebodyAnAdminHasTheRightsBothHold(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		mara := s.addUser(owner, "mara", main, "manager")
		uma := s.addUser(owner, "uma", main, "user")
		adam := s.addUser(owner, "adam", main, "user")
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/users/"+adam+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Mara", "account_id": mara}).
			want(t, 201, "extension").data()["id"].(string)
		addRecording(t, s, "00000000000000c1", main, ext)
		const audio = "/api/recordings/00000000000000c1/audio"

		as := func(c *client, password, id string) {
			t.Helper()
			c.stepUp(password)
			c.do("POST", "/api/impersonation/start", map[string]any{"user_id": id, "reason": "Ticket 42"}).want(t, 200, "start")
			c.headers["X-NeoPBX-Viewing-As"] = "1"
		}
		stop := func(c *client) {
			t.Helper()
			c.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
			delete(c.headers, "X-NeoPBX-Viewing-As")
		}
		boot := func(c *client) (permissions, leftOut []string) {
			t.Helper()
			b := c.do("GET", "/api/console/bootstrap", nil).want(t, 200, "bootstrap").data()
			for _, p := range b["permissions"].([]any) {
				permissions = append(permissions, p.(string))
			}
			for _, p := range b["impersonation"].(map[string]any)["left_out"].([]any) {
				leftOut = append(leftOut, p.(string))
			}
			return permissions, leftOut
		}

		admin, _ := auth.BuiltIn("system_admin")
		manager, _ := auth.BuiltIn("manager")
		var both, only []string
		for _, p := range manager.Defaults {
			if slices.Contains(admin.Defaults, p) {
				both = append(both, p)
			} else {
				only = append(only, p)
			}
		}
		slices.Sort(both)
		slices.Sort(only)

		c := s.login("adam", "adam-password", "192.0.2.31")
		as(c, "adam-password", mara)
		has, left := boot(c)
		slices.Sort(left)
		if !slices.Equal(has, both) || !slices.Equal(left, only) {
			t.Errorf("a system admin signed in as a manager holds %v, left out %v; want %v and %v", has, left, both, only)
		}
		ws, _ := http.NewRequest("GET", "http://console.test/ws/events", nil)
		ws.RemoteAddr = "192.0.2.31:12345"
		ws.AddCookie(c.cookies["neopbx.sid"])
		cs, reason, ok := s.srv.Auth().OpenConsoleSocket(ws)
		if !ok {
			t.Fatalf("the live socket: %s", reason)
		}
		if g, err := s.srv.Auth().ConsoleSocketGrants(t.Context(), cs); err != nil || !slices.Equal(g.Permissions(), both) {
			t.Errorf("the live socket holds %v, %v", g.Permissions(), err)
		}
		asked := 0
		for _, rt := range s.srv.Deps().Router.Routes() {
			if len(rt.Permissions) == 0 || slices.ContainsFunc(rt.Permissions, func(p string) bool { return !slices.Contains(only, p) }) {
				continue
			}
			asked++
			path := strings.NewReplacer("{id}", "1", "{file}", "1").Replace(rt.Path)
			if a := c.do(rt.Method, path, nil); a.status != http.StatusForbidden {
				t.Errorf("%s %s takes %v and answers %d %s", rt.Method, rt.Path, rt.Permissions, a.status, a.raw)
			}
		}
		if asked < 5 {
			t.Errorf("only %d routes take a right that was left out", asked)
		}
		// The person's own recording takes the right to play those of others
		for _, path := range []string{audio, "/api/recordings/00000000000000c1/download", "/api/recordings/00000000000000c1"} {
			if a := c.do("GET", path, nil); a.status != 404 {
				t.Errorf("a system admin signed in as the manager, %s: %d", path, a.status)
			}
		}
		if n := len(c.do("GET", "/api/recordings", nil).items()); n != 0 {
			t.Errorf("%d of the manager's own recordings are listed", n)
		}
		stop(c)

		// Nothing of the admin's own comes on top
		as(c, "adam-password", uma)
		user, _ := auth.BuiltIn("user")
		has, left = boot(c)
		want := slices.Sorted(slices.Values(user.Defaults))
		if !slices.Equal(has, want) || len(left) != 0 {
			t.Errorf("a system admin signed in as a user holds %v, left out %v; want %v", has, left, want)
		}
		// A right the person gets meanwhile gives the admin nothing they lack
		owner.do("PUT", "/api/departments/"+main+"/members/"+uma, map[string]any{"role": "manager"}).
			want(t, 200, "uma becomes a manager")
		if has, _ = boot(c); !slices.Equal(has, both) {
			t.Errorf("after the person got more rights the admin holds %v", has)
		}
		stop(c)

		// The owner holds every right, so nothing is left out
		as(owner, ownerPassword, mara)
		if has, left = boot(owner); !slices.Equal(has, slices.Sorted(slices.Values(manager.Defaults))) || len(left) != 0 {
			t.Errorf("the owner signed in as a manager holds %v, left out %v", has, left)
		}
		owner.do("GET", audio, nil).want(t, 200, "the owner plays the manager's own recording")
		// What goes on with the person's rights once the admin has stopped is
		// made by the person alone
		later := func(c *client, who string, requests ...[2]string) {
			t.Helper()
			for _, x := range requests {
				if a := c.do(x[0], x[1], map[string]any{"pin": "4711"}); a.status != 403 || a.code() != "not_while_impersonating" {
					t.Errorf("signed in as %s, %s %s: %d %s", who, x[0], x[1], a.status, a.raw)
				}
			}
		}
		later(owner, "a manager", [2]string{"POST", "/api/report-schedules"}, [2]string{"PATCH", "/api/report-schedules/1"},
			[2]string{"POST", "/api/report-schedules/1/send"}, [2]string{"POST", "/api/fax/mail-to-fax/me/secret"},
			[2]string{"PATCH", "/api/extensions/" + ext + "/hotdesk"}, [2]string{"POST", "/api/tokens"},
			[2]string{"POST", "/api/webcaller/push/subscriptions"}, [2]string{"POST", "/api/clicktocall/pairings/approve"},
			[2]string{"POST", "/api/wallboards/1/kiosk-link"}, [2]string{"POST", "/api/users/" + uma + "/password-link"})
		stop(owner)
		as(owner, ownerPassword, adam)
		later(owner, "a system admin", [2]string{"POST", "/api/webhooks"}, [2]string{"PATCH", "/api/webhooks/1"}, [2]string{"POST", "/api/devices"})
	})
}
