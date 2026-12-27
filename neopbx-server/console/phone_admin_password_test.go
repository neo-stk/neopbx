package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The admin password the console shows is the one in the phone's file,
// also for a maker whose phones take a shorter one than the server makes
// and after a phone changed its model.
func TestTheAdminPasswordShownIsTheOneInThePhonesFile(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		device, _ := deviceIn(t, owner, dept, "201")
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "00085daabb01", "model": "yealink-t54w", "device_id": device}).
			want(t, 201, "phone").data()["id"].(string)
		phone := s.client("198.51.100.20")
		phone.https = true
		for _, m := range []struct{ model, file, agent, setting string }{
			{"yealink-t54w", "y000000000096.cfg", "Yealink SIP-T54W 96.86.0.100 00:08:5d:aa:bb:01", "static.security.user_password = admin:"},
			{"mitel-6930", "00085DAABB01.cfg", "Mitel 6930 SIP 6.4.0.136 00:08:5d:aa:bb:01", "admin password: "},
			{"snom-c620", "snom-00085DAABB01.xml", "snomC620/1.0.5.17 (MAC=00085DAABB01)", "profile.admin.access_password = "},
		} {
			owner.do("PATCH", "/api/phones/"+id, map[string]any{"model": m.model}).want(t, 200, m.model)
			login := owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "the login").data()
			shown := login["admin_password"].(string)
			// A Snom's URL names its file after the folder
			folder := strings.TrimSuffix(strings.TrimPrefix(login["url"].(string), "https://pbx.example"), "snom-{mac}.xml")
			phone.headers["User-Agent"] = m.agent
			file := phone.send("GET", folder+m.file, nil, "")
			if file.status != 200 || len(shown) < 15 || !strings.Contains(string(file.raw)+"\n", m.setting+shown+"\n") {
				t.Errorf("%s: the password of %d characters the console shows is not in the phone's file (%d)", m.model, len(shown), file.status)
			}
		}
	})
}
