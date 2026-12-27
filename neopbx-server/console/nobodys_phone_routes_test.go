package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Whether phones without a person forward outside (#3260): the server's switch
// takes server.config, and a step-up to turn it on; an extension's own choice takes
// what its other forwarding settings take. Turning either off ends what a phone
// set, with an entry in the audit log.
func TestWhoLetsNobodysPhoneForwardOutside(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		const settings = "/api/calling/settings"
		if got := owner.do("GET", settings, nil).want(t, 200, "settings").data(); got["phones_forward_outside"] != false {
			t.Errorf("a fresh server has %v", got["phones_forward_outside"])
		}
		x := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Workshop"}).want(t, 201, "extension").data()
		id := x["id"].(string)
		path := "/api/extensions/" + id + "/forwarding"
		ended := func() (n int) {
			t.Helper()
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'extension.call_forward_changed' AND target_id = ? AND actor_name <> ''
				AND details LIKE '%"by":"phone_forwards_outside"%' AND details LIKE '%+493023125090%'`, id).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		phoneSets := func() {
			t.Helper()
			if _, err := db.Exec(t.Context(), `INSERT INTO call_forwards (extension_id, forward_case, enabled, target_kind, target_id, by_phone, updated_at)
				VALUES (?, 'all', 1, 'external_number', '+493023125090', 1, '2026-12-05T09:00:00.000Z')
				ON CONFLICT (extension_id, forward_case) DO UPDATE SET enabled = 1`, id); err != nil {
				t.Fatal(err)
			}
		}
		isOn := func() bool {
			t.Helper()
			f := owner.do("GET", path, nil).want(t, 200, "forwarding").data()
			return f["forwards"].(map[string]any)["all"].(map[string]any)["enabled"].(bool)
		}

		if a := owner.do("PATCH", settings, map[string]any{"phones_forward_outside": true}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("on without a step-up: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", settings, map[string]any{"phones_forward_outside": false}).want(t, 200, "off needs none")
		owner.stepUp(ownerPassword)
		if got := owner.do("PATCH", settings, map[string]any{"phones_forward_outside": true}).want(t, 200, "on").data(); got["phones_forward_outside"] != true {
			t.Errorf("settings %v", got)
		}
		if got := owner.do("PATCH", settings, map[string]any{"area_code": "30"}).want(t, 200, "another setting").data(); got["phones_forward_outside"] != true {
			t.Error("another change turned it off")
		}
		f := owner.do("GET", path, nil).want(t, 200, "read").data()
		if f["phone_forwards_outside"] != "server" || f["phones_forward_outside"] != true {
			t.Errorf("the extension has %v, the server %v", f["phone_forwards_outside"], f["phones_forward_outside"])
		}
		phoneSets()
		owner.do("PATCH", settings, map[string]any{"phones_forward_outside": false}).want(t, 200, "off")
		if isOn() || ended() != 1 {
			t.Errorf("after the server's off the forward is on: %v, %d entries", isOn(), ended())
		}

		// The extension's own choice
		if got := owner.do("PATCH", path, map[string]any{"phone_forwards_outside": "on"}).want(t, 200, "extension on").data(); got["phone_forwards_outside"] != "on" {
			t.Errorf("chosen %v", got["phone_forwards_outside"])
		}
		phoneSets()
		owner.do("PATCH", path, map[string]any{"mobile_confirm": true}).want(t, 200, "another setting")
		owner.do("PATCH", settings, map[string]any{"phones_forward_outside": false}).want(t, 200, "off again")
		if !isOn() {
			t.Error("the forward of an extension that allows it ended")
		}
		got := owner.do("PATCH", path, map[string]any{"phone_forwards_outside": "server"}).want(t, 200, "as the server").data()
		if got["forwards"].(map[string]any)["all"].(map[string]any)["enabled"] != false || ended() != 2 {
			t.Errorf("the answer after the extension's off: %v, %d entries", got["forwards"], ended())
		}
		if a := owner.do("PATCH", path, map[string]any{"phone_forwards_outside": "maybe"}); a.status != 400 || a.code() != "phone_forwards_outside_invalid" {
			t.Errorf("a wrong choice: %d %s", a.status, a.raw)
		}

		// Who may not
		department := defaultDepartment(t, owner)
		nora := s.addUser(owner, "nora", department, "user")
		phone := s.login("nora", "nora-password", "192.0.2.28")
		for p, body := range map[string]map[string]any{settings: {"phones_forward_outside": false}, path: {"phone_forwards_outside": "on"}} {
			if a := phone.do("PATCH", p, body); a.status != 403 && a.status != 404 {
				t.Errorf("a user changes %s: %d %s", p, a.status, a.raw)
			}
		}
		own := owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Nora", "account_id": nora}).want(t, 201, "her extension").data()["id"].(string)
		mine := phone.do("GET", "/api/extensions/"+own+"/forwarding", nil).want(t, 200, "her own")
		if strings.Contains(string(mine.raw), "forwards_outside") {
			t.Errorf("a person's extension shows the setting: %s", mine.raw)
		}
		if a := phone.do("PATCH", "/api/extensions/"+own+"/forwarding", map[string]any{"phone_forwards_outside": "on"}); a.status != 400 || a.code() != "phone_forwards_outside_person" {
			t.Errorf("a person sets it at their own extension: %d %s", a.status, a.raw)
		}
	})
}
