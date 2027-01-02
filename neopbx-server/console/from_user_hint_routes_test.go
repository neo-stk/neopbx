package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A line set up by hand at a provider that asks for a From user says so with
// what to enter, until it has one, and only to who may read the sign-in name
// (#3490).
func TestALineSetUpByHandSaysThatItsProviderWantsAFromUser(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		settings := map[string]any{"mode": "register", "host": "voip.easybell.de", "username": "fernhill", "codecs": []string{"alaw"}, "caller_id_mode": "from"}
		line := owner.do("POST", "/api/trunks", map[string]any{"name": "By hand", "template_id": "generic", "transport": "udp",
			"settings": settings, "password": "a-sip-password"}).want(t, 201, "line").data()
		path := "/api/trunks/" + line["id"].(string)
		hint, _ := owner.do("GET", path+"/status", nil).want(t, 200, "status").data()["from_user_hint"].(map[string]any)
		if hint["provider"] != "easybell" || hint["value"] != "fernhill" || hint["caller_id_mode"] != "pai" || hint["portal"] != true {
			t.Errorf("the hint is %v", hint)
		}
		token := owner.do("POST", "/api/tokens", map[string]any{"name": "status", "permissions": []string{"trunk.view"}}).want(t, 201, "token").data()["token"].(string)
		reader := s.client("192.0.2.91")
		reader.headers = map[string]string{"Authorization": "Bearer " + token}
		if got := reader.do("GET", path+"/status", nil).want(t, 200, "as a reader").data(); got["from_user_hint"] != nil {
			t.Errorf("who may not read the sign-in name gets %v", got["from_user_hint"])
		}
		settings["from_user"], settings["caller_id_mode"] = "fernhill", "pai"
		owner.do("PATCH", path, map[string]any{"settings": settings}).want(t, 200, "enter it")
		if got := owner.do("GET", path+"/status", nil).want(t, 200, "status").data(); got["from_user_hint"] != nil {
			t.Errorf("with a From user: %v", got["from_user_hint"])
		}
	})
}
