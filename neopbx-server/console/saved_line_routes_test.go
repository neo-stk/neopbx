package console

import (
	"strconv"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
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

// A new line of a variant that signs in for its whole block of numbers does
// so. One saved before Asterisk could send that keeps signing in for its one
// number, also across other changes, until a request switches it over (#211).
func TestASavedBlockLineSignsInAsBeforeUntilItIsSwitched(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		inputs := map[string]any{"login": "+493023125100", "auth_login": "line@example.net"}
		made := owner.do("POST", "/api/trunks", map[string]any{"name": "Head office", "template_id": "telekom-deutschlandlan",
			"variant": "bulk-registration", "transport": "tls", "password": "test-only-trunk-password", "inputs": inputs}).want(t, 201, "create").data()
		id, err := strconv.ParseInt(made["id"].(string), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		check := func(what string, line map[string]any, says any, block bool) {
			t.Helper()
			if v := line["inputs"].(map[string]any)["bulk_registration"]; v != says {
				t.Errorf("%s: the line says %v, want %v", what, v, says)
			}
			tr, err := calling.GetTrunk(t.Context(), db, id)
			if err != nil {
				t.Fatal(err)
			}
			at, _, err := calling.TrunkConfig(tr, "test-only-trunk-password", nil)
			if err != nil {
				t.Fatal(err)
			}
			if at.BulkRegistration != block {
				t.Errorf("%s: signs in for the block: %v, want %v", what, at.BulkRegistration, block)
			}
		}
		check("a new line", made, true, true)
		if _, err := db.Exec(t.Context(), `UPDATE trunks SET inputs = '{"login":"+493023125100","auth_login":"line@example.net"}' WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		path := "/api/trunks/" + made["id"].(string)
		patch := func(body map[string]any) map[string]any {
			t.Helper()
			return owner.do("PATCH", path, body).want(t, 200, "update").data()
		}
		check("a saved line", owner.do("GET", path, nil).want(t, 200, "read").data(), false, false)
		check("another change", patch(map[string]any{"name": "Office", "inputs": inputs}), false, false)
		check("switched", patch(map[string]any{"inputs": map[string]any{"login": "+493023125100", "auth_login": "line@example.net", "bulk_registration": true}}), true, true)
		check("a change after it", patch(map[string]any{"inputs": inputs}), true, true)
		check("another variant", patch(map[string]any{"variant": "registration"}), nil, false)
	})
}
