package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A person's fax boxes reach their browser session, their full token and a
// token whose permissions name one for faxes. A token made for something
// else has none.
func TestAScopedTokenReachesTheFaxesOnlyWithAFaxPermission(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		mia := s.addUser(w.owner, "mia", w.sales, "manager")
		w.owner.do("POST", "/api/extensions", map[string]any{"number": "405", "name": "Mia", "account_id": mia, "department_id": w.sales}).want(t, 201, "mia's extension")
		miaC := s.login("mia", "mia-password", "192.0.2.241")
		own := ""
		for _, it := range miaC.do("GET", "/api/fax/boxes?mine=true", nil).want(t, 200, "her boxes").items() {
			if b := it.(map[string]any); b["kind"] == "user" {
				own = b["id"].(string)
			}
		}
		if own == "" {
			t.Fatal("mia has no box of her own")
		}
		token := func(permissions ...string) *client {
			body := map[string]any{"name": "script", "full": len(permissions) == 0}
			if len(permissions) > 0 {
				body["permissions"] = permissions
			}
			return w.token(t, miaC, "192.0.2.242", body)
		}

		other := token("phonebook.view")
		for _, path := range []string{"/api/fax/boxes", "/api/fax/boxes?mine=true", "/api/fax/boxes?sendable=true", "/api/faxes", "/api/faxes?box_id=" + own} {
			if a := other.do("GET", path, nil).want(t, 200, path); len(a.items()) != 0 || a.data()["total"] != 0.0 {
				t.Errorf("the phonebook's token on %s: %s", path, a.raw)
			}
		}
		for _, r := range [][2]string{{"GET", "/api/fax/boxes/" + own}, {"GET", "/api/fax/boxes/" + w.salesBox}, {"GET", "/api/faxes/" + w.salesFax},
			{"GET", "/api/faxes/" + w.salesFax + "/document"}, {"GET", "/api/faxes/" + w.salesFax + "/pages/1"}, {"POST", "/api/faxes/" + w.salesFax + "/read"},
			{"POST", "/api/faxes/" + w.salesFax + "/forward"}, {"DELETE", "/api/faxes/" + w.salesFax}} {
			if a := other.do(r[0], r[1], map[string]any{"to": []string{"mia@example.com"}}); a.status != 404 {
				t.Errorf("the phonebook's token on %s %s: %d %s", r[0], r[1], a.status, a.raw)
			}
		}
		if a := other.sendFax(map[string]string{"number": "887"}, faxPNG()); a.status != 403 {
			t.Errorf("the phonebook's token sends: %d %s", a.status, a.raw)
		}

		for name, c := range map[string]*client{"session": miaC, "full": token(), "fax.view": token("fax.view"), "fax.send": token("fax.send"), "fax.edit": token("fax.edit")} {
			c.do("GET", "/api/fax/boxes/"+own, nil).want(t, 200, name+" reads her own box")
			c.do("GET", "/api/faxes/"+w.salesFax+"/document", nil).want(t, 200, name+" reads a fax")
			if n := len(c.do("GET", "/api/fax/boxes?mine=true", nil).want(t, 200, name+" lists").items()); n != 2 {
				t.Errorf("%s lists %d boxes of her own", name, n)
			}
		}
	})
}
