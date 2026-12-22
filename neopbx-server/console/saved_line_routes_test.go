package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// What an easybell line saved by 1.0.0 registers as (migration 0106) stays
// when the line is changed, goes when it takes another variant, and is
// never taken from a request (#105).
func TestASavedLineKeepsWhatItRegistersAs(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		inputs := map[string]any{"login": "K123456", "auth_login": "", "domain": "", "host": "", "proxy": "", "registration_user": "someone"}
		made := owner.do("POST", "/api/trunks", map[string]any{"name": "easybell", "template_id": "easybell-sip-trunk",
			"variant": "separate-auth", "transport": "udp", "password": "test-only-trunk-password", "inputs": inputs}).want(t, 201, "create").data()
		registers := func(line map[string]any) any { return line["inputs"].(map[string]any)["registration_user"] }
		if v := registers(made); v != nil {
			t.Errorf("a request set what the line registers as: %v", v)
		}
		path := "/api/trunks/" + made["id"].(string)
		if _, err := db.Exec(t.Context(), `UPDATE trunks SET inputs = '{"login":"K123456","auth_login":"","registration_user":"K123456R"}' WHERE id = ?`, made["id"]); err != nil {
			t.Fatal(err)
		}
		inputs["login"] = "K654321"
		if v := registers(owner.do("PATCH", path, map[string]any{"name": "Head office", "inputs": inputs}).want(t, 200, "update").data()); v != "K123456R" {
			t.Errorf("after a change the line registers as %v", v)
		}
		if v := registers(owner.do("PATCH", path, map[string]any{"variant": "registration"}).want(t, 200, "variant").data()); v != nil {
			t.Errorf("another variant keeps %v", v)
		}
	})
}
