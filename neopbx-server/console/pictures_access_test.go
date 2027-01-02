package console

import (
	"image/color"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// Who may change a picture and who reaches one with what: an admin of
// one department only there, tokens only what their account sees and
// never a change, a click to call token and no session nothing.
func TestPictureChangesAndTokensStayInsideWhatTheAccountMay(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		benID := s.addUser(owner, "ben", main, "manager")
		samID := s.addUser(owner, "sam", sales, "user")
		s.addUser(owner, "gus", sales, "group_admin")
		giaID := s.addUser(owner, "gia", sales, "group_admin")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": benID}).want(t, 201, "201")
		gus := s.login("gus", "gus-password", "192.0.2.150")
		pic := colourField(t, color.NRGBA{G: 200, A: 255}, 40)

		// An admin of Sales sets and removes pictures in Sales only
		upload(gus, "/api/users/"+samID+"/avatar", pic).want(t, 200, "gus sets sam's")
		gus.do("DELETE", "/api/users/"+samID+"/avatar", nil).want(t, 200, "gus removes sam's")
		if a := upload(gus, "/api/users/"+benID+"/avatar", pic); a.status != 403 && a.status != 404 {
			t.Errorf("an admin of Sales set a picture in another department: %d %s", a.status, a.raw)
		}
		// nor of an admin of the same rank there
		if a := upload(gus, "/api/users/"+giaID+"/avatar", pic); a.status != 403 {
			t.Errorf("an admin of Sales set another admin's picture: %d %s", a.status, a.raw)
		}
		upload(owner, "/api/users/"+benID+"/avatar", pic).want(t, 200, "the owner sets ben's")
		if a := gus.do("DELETE", "/api/users/"+benID+"/avatar", nil); a.status != 403 && a.status != 404 {
			t.Errorf("an admin of Sales removed a picture in another department: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company on")
		if a := upload(gus, "/api/users/"+benID+"/avatar", pic); a.status != 403 && a.status != 404 {
			t.Errorf("an admin of one company set another company's picture: %d %s", a.status, a.raw)
		}
		owner.do("GET", "/api/users/"+benID+"/avatar", nil).want(t, 200, "ben's picture is still there")

		// Ben's tokens see Ben's directory and change nothing
		ben := s.login("ben", "ben-password", "192.0.2.151")
		upload(owner, "/api/users/"+samID+"/avatar", pic).want(t, 200, "the owner sets sam's")
		for _, body := range []map[string]any{
			{"name": "full", "full": true},
			{"name": "reader", "full": true, "read_only": true},
			{"name": "calls", "permissions": []string{"call.view"}},
		} {
			c := s.client("192.0.2.152")
			c.bearer = ben.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
			name := body["name"].(string)
			c.do("GET", "/api/users/"+benID+"/avatar", nil).want(t, 200, name+": own picture")
			if a := c.do("GET", "/api/users/"+samID+"/avatar", nil); a.status != 404 {
				t.Errorf("%s token: sam of another company: %d", name, a.status)
			}
			for _, it := range c.do("GET", "/api/users/avatars", nil).want(t, 200, name+": avatars").items() {
				if it.(map[string]any)["id"] == samID {
					t.Errorf("%s token: sam listed", name)
				}
			}
			if a := upload(c, "/api/me/avatar", pic); a.status != 403 {
				t.Errorf("%s token set the picture: %d %s", name, a.status, a.raw)
			}
			if a := c.do("DELETE", "/api/me/avatar", nil); a.status != 403 {
				t.Errorf("%s token removed the picture: %d %s", name, a.status, a.raw)
			}
		}

		// A click to call token reaches no picture, nor does a request
		// without a session
		c2c := extensionClient(s, pair(t, s, ben))
		anon := s.client("192.0.2.153")
		for _, path := range []string{"/api/users/avatars", "/api/users/" + benID + "/avatar"} {
			if a := c2c.do("GET", path, nil); a.status != 403 {
				t.Errorf("click to call token %s: %d", path, a.status)
			}
			if a := anon.do("GET", path, nil); a.status != 401 {
				t.Errorf("no session %s: %d", path, a.status)
			}
		}
	})
}
