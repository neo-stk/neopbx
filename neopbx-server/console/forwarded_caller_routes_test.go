package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// What a forwarded call shows (#3188): the server's setting, the extension's
// own choice and the line's switch. A line whose provider always allows other
// numbers has the switch on from the start, one that sends its sign-in name
// cannot have it unless its provider reads the display name, and an extension names the lines where its choice has no
// effect.
func TestWhatAForwardedCallShowsIsSetInThreePlaces(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		settings := owner.do("GET", "/api/calling/settings", nil).want(t, 200, "settings").data()
		if settings["forwarded_caller"] != "own" {
			t.Errorf("a fresh server shows %v", settings["forwarded_caller"])
		}
		if got := owner.do("PATCH", "/api/calling/settings", map[string]any{"forwarded_caller": "caller"}).want(t, 200, "set").data(); got["forwarded_caller"] != "caller" {
			t.Errorf("settings %v", got)
		}
		if a := owner.do("PATCH", "/api/calling/settings", map[string]any{"forwarded_caller": "server"}); a.status != 400 || a.code() != "forwarded_caller_invalid" {
			t.Errorf("a wrong value: %d %s", a.status, a.raw)
		}
		line := func(name, template string, more map[string]any) map[string]any {
			body := map[string]any{"name": name, "template_id": template}
			for k, v := range more {
				body[k] = v
			}
			return owner.do("POST", "/api/trunks", body).want(t, 201, name).data()
		}
		generic := map[string]any{"transport": "udp", "settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"}}
		plain := line("Plain", "generic", generic)
		always := line("Always", "htp-business-flex-pure", map[string]any{"inputs": map[string]any{"login": "fernhill"}, "password": "a-sip-password", "main_number": "+493023125000"})
		if plain["foreign_numbers"] != false || always["foreign_numbers"] != true {
			t.Errorf("new lines: %v and %v", plain["foreign_numbers"], always["foreign_numbers"])
		}
		id := plain["id"].(string)
		owner.do("POST", "/api/outbound-rules", map[string]any{"name": "All", "trunk_ids": []string{id, always["id"].(string)}}).want(t, 201, "rule")
		x := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Uma"}).want(t, 201, "extension").data()
		if x["forwarded_caller"] != "server" {
			t.Errorf("a new extension has %v", x["forwarded_caller"])
		}
		path := "/api/extensions/" + x["id"].(string)
		if got := owner.do("PATCH", path, map[string]any{"forwarded_caller": "caller"}).want(t, 200, "choose").data(); got["forwarded_caller"] != "caller" {
			t.Errorf("chosen %v", got)
		}
		if a := owner.do("PATCH", path, map[string]any{"forwarded_caller": "both"}); a.status != 400 || a.code() != "forwarded_caller_invalid" {
			t.Errorf("a wrong choice: %d %s", a.status, a.raw)
		}
		own, _ := owner.do("GET", path, nil).want(t, 200, "read").data()["lines_with_own_number"].([]any)
		if len(own) != 1 || own[0].(map[string]any)["name"] != "Plain" {
			t.Errorf("lines without effect %v", own)
		}
		// The forwarding settings have the same choice, for the person
		fw := owner.do("GET", path+"/forwarding", nil).want(t, 200, "forwarding").data()
		if lines, _ := fw["lines_with_own_number"].([]any); fw["forwarded_caller"] != "caller" || len(lines) != 1 {
			t.Errorf("forwarding %v %v", fw["forwarded_caller"], fw["lines_with_own_number"])
		}
		if a := owner.do("PATCH", path+"/forwarding", map[string]any{"forwarded_caller": "both"}); a.status != 400 || a.code() != "forwarded_caller_invalid" {
			t.Errorf("a wrong choice there: %d %s", a.status, a.raw)
		}
		// The server's setting is the caller's number here: following it names
		// the line too, choosing ours does not
		for choice, want := range map[string]int{"server": 1, "own": 0, "caller": 1} {
			got := owner.do("PATCH", path+"/forwarding", map[string]any{"forwarded_caller": choice}).want(t, 200, choice).data()
			if lines, _ := got["lines_with_own_number"].([]any); len(lines) != want {
				t.Errorf("%s: lines without effect %v, want %d", choice, lines, want)
			}
		}
		owner.do("PATCH", path+"/forwarding", map[string]any{"forwarded_caller": "own"}).want(t, 200, "choose there")
		if got := owner.do("GET", path, nil).want(t, 200, "read").data(); got["forwarded_caller"] != "own" {
			t.Errorf("the extension has %v", got["forwarded_caller"])
		}
		owner.do("PATCH", path, map[string]any{"forwarded_caller": "server"}).want(t, 200, "follow the server")
		owner.do("PATCH", "/api/trunks/"+id, map[string]any{"foreign_numbers": true}).want(t, 200, "switch on")
		if own, ok := owner.do("GET", path, nil).want(t, 200, "read").data()["lines_with_own_number"]; ok {
			t.Errorf("lines without effect after the switch %v", own)
		}
		fixed := map[string]any{"mode": "address", "host": "192.0.2.10", "from_user": "fernhill"}
		if a := owner.do("PATCH", "/api/trunks/"+id, map[string]any{"settings": fixed}); a.status != 400 || a.code() != "foreign_numbers_fixed_from" {
			t.Errorf("a fixed From: %d %s", a.status, a.raw)
		}
		// easybell reads the number from the display name, so its lines with a
		// fixed From can have it, and it stays off until somebody ordered it
		for _, variant := range []string{"registration", "separate-auth"} {
			easybell := line(variant, "easybell-sip-trunk", map[string]any{"variant": variant, "inputs": map[string]any{"login": "fernhill"}, "password": "a-sip-password", "main_number": "+493023125000"})
			if easybell["foreign_numbers"] != false {
				t.Errorf("a new easybell line has %v", easybell["foreign_numbers"])
			}
			owner.do("PATCH", "/api/trunks/"+easybell["id"].(string), map[string]any{"foreign_numbers": true}).want(t, 200, "switch on "+variant)
		}
	})
}
