package console

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
)

// The routes of parking, conference rooms and hot desking, through the
// whole pipeline.

func TestParkSlotsKeepTheirNumberAndTheirDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.180")
		s.addUser(owner, "ulf", sales, "user")
		ulf := s.login("ulf", "ulf-password", "192.0.2.181")

		slot := owner.do("POST", "/api/park-slots", map[string]any{"number": "701", "name": "Front desk"}).want(t, 201, "slot").data()
		if slot["timeout_seconds"] != float64(180) || slot["capacity"] != float64(1) || slot["return_destination"] != nil {
			t.Fatalf("defaults %v", slot)
		}
		id := slot["id"].(string)
		if a := owner.do("POST", "/api/extensions", map[string]any{"number": "701", "name": "Clash"}); a.status != 409 || a.code() != "number_taken" {
			t.Errorf("an extension on the slot's number: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/park-slots/"+id, map[string]any{"timeout_seconds": 5}); a.status != 400 || a.code() != "park_timeout_invalid" {
			t.Errorf("a timeout of 5 seconds: %d %s", a.status, a.raw)
		}
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Reception"}).want(t, 201, "extension").data()["id"].(string)
		got := owner.do("PATCH", "/api/park-slots/"+id, map[string]any{"return_destination": map[string]any{"kind": "extension", "id": ext}, "capacity": 2}).
			want(t, 200, "update").data()
		if rd := got["return_destination"].(map[string]any); rd["id"] != ext || got["capacity"] != float64(2) {
			t.Errorf("updated %v", got)
		}
		cleared := owner.do("PATCH", "/api/park-slots/"+id, map[string]any{"return_destination": nil}).want(t, 200, "clear").data()
		if cleared["return_destination"] != nil {
			t.Errorf("return destination after null: %v", cleared["return_destination"])
		}
		// Another department's slot is not there for a group admin, and a
		// user may not change slots at all.
		for _, req := range []struct{ method, path string }{{"GET", "/api/park-slots/" + id}, {"PATCH", "/api/park-slots/" + id}, {"DELETE", "/api/park-slots/" + id}} {
			var body any
			if req.method == "PATCH" {
				body = map[string]any{"name": "Taken"}
			}
			if a := gina.do(req.method, req.path, body); a.status != 404 {
				t.Errorf("%s of another department's slot: %d %s", req.method, a.status, a.raw)
			}
		}
		own := gina.do("POST", "/api/park-slots", map[string]any{"number": "702", "name": "Sales slot", "department_id": sales}).want(t, 201, "own").data()
		if list := gina.do("GET", "/api/park-slots", nil).want(t, 200, "list").items(); len(list) != 1 || list[0].(map[string]any)["id"] != own["id"] {
			t.Errorf("the group admin lists %v", list)
		}
		if a := ulf.do("POST", "/api/park-slots", map[string]any{"number": "703", "name": "Mine"}); a.status != 403 {
			t.Errorf("a user added a slot: %d", a.status)
		}
		// Parking a call needs the call engine.
		if a := owner.do("POST", "/api/calls/c1/park", nil); a.status != 409 || a.code() != "asterisk_off" {
			t.Errorf("parking without Asterisk: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/park-slots/"+id, nil).want(t, 200, "delete")
		if a := owner.do("POST", "/api/extensions", map[string]any{"number": "701", "name": "Free again"}); a.status != 201 {
			t.Errorf("701 after the delete: %d %s", a.status, a.raw)
		}
		log := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"park_slot.created", "park_slot.updated", "park_slot.deleted"} {
			if !strings.Contains(log, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

func TestTheParkingSettingsRefuseCodesThatHideEachOther(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		got := owner.do("GET", "/api/parking/settings", nil).want(t, 200, "settings").data()
		if got["park_code"] != "*00*" || got["retrieve_code"] != "*10*" {
			t.Fatalf("defaults %v", got)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("PATCH", "/api/parking/settings", map[string]any{"park_code": "*1"}); a.status != 400 || a.code() != "dial_code_invalid" {
			t.Errorf("a park code that starts the retrieve code: %d %s", a.status, a.raw)
		}
		got = owner.do("PATCH", "/api/parking/settings", map[string]any{"max_parked_calls": 12}).want(t, 200, "save").data()
		if got["max_parked_calls"] != float64(12) || got["park_code"] != "*00*" {
			t.Errorf("saved %v", got)
		}
	})
}

// The parking and hot desking settings need a step-up from a browser
// session and none from an API token with server.config (decisions P26
// and P43, #482).
func TestParkingAndHotDeskingSettingsNeedAStepUpFromSessions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		writes := map[string]map[string]any{
			"/api/parking/settings": {"max_parked_calls": 12},
			"/api/hotdesk/settings": {"dial_code": "*55"},
		}
		for path, body := range writes {
			if a := owner.do("PATCH", path, body); a.status != 403 || a.code() != "step_up_required" {
				t.Errorf("%s without a step-up: %d %s", path, a.status, a.raw)
			}
		}
		owner.stepUp(ownerPassword)
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "feature script", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.186")
		script.bearer = tok
		for path, body := range writes {
			script.do("PATCH", path, body).want(t, 200, "a token saves "+path)
		}
	})
}

func TestConferenceRoomsNeverAnswerTheirPINs(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		room := owner.do("POST", "/api/conference-rooms", map[string]any{"number": "800", "name": "Weekly call",
			"participant_pin": "4711", "moderator_pin": "8264"}).want(t, 201, "room").data()
		if room["has_participant_pin"] != true || room["has_moderator_pin"] != true || room["announce"] != "tones" {
			t.Fatalf("room %v", room)
		}
		id := room["id"].(string)
		for _, path := range []string{"/api/conference-rooms", "/api/conference-rooms/" + id, "/api/audit-log?limit=50"} {
			raw := string(owner.do("GET", path, nil).want(t, 200, path).raw)
			if strings.Contains(raw, "4711") || strings.Contains(raw, "8264") || strings.Contains(raw, "h1:") {
				t.Errorf("%s shows a PIN: %s", path, raw)
			}
		}
		if a := owner.do("PATCH", "/api/conference-rooms/"+id, map[string]any{"moderator_pin": "1234"}); a.status != 400 || a.code() != "pin_too_simple" {
			t.Errorf("a simple PIN: %d %s", a.status, a.raw)
		}
		got := owner.do("PATCH", "/api/conference-rooms/"+id, map[string]any{"participant_pin": ""}).want(t, 200, "remove pin").data()
		if got["has_participant_pin"] != false || got["has_moderator_pin"] != true {
			t.Errorf("after removing the participant PIN: %v", got)
		}
		live := owner.do("GET", "/api/conference-rooms/"+id+"/participants", nil).want(t, 200, "participants").data()
		if live["can_moderate"] != true || len(live["participants"].([]any)) != 0 {
			t.Errorf("live %v", live)
		}
		if a := owner.do("POST", "/api/conference-rooms/"+id+"/lock", map[string]any{"locked": true}); a.status != 409 || a.code() != "asterisk_off" {
			t.Errorf("locking without Asterisk: %d %s", a.status, a.raw)
		}
	})
}

func TestARoomsModeratorExtensionSeesItWithoutThePermission(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		uid := s.addUser(owner, "ulf", main, "user")
		vid := s.addUser(owner, "vera", main, "user")
		ulf := s.login("ulf", "ulf-password", "192.0.2.182")
		vera := s.login("vera", "vera-password", "192.0.2.183")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ulf", "account_id": uid}).want(t, 201, "ulf's extension").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Vera", "account_id": vid}).want(t, 201, "vera's extension")
		room := owner.do("POST", "/api/conference-rooms", map[string]any{"number": "800", "name": "Board",
			"moderator_extension_ids": []string{ext}}).want(t, 201, "room").data()["id"].(string)
		live := ulf.do("GET", "/api/conference-rooms/"+room+"/participants", nil).want(t, 200, "moderator").data()
		if live["can_moderate"] != true {
			t.Errorf("the moderator may not moderate: %v", live)
		}
		if a := vera.do("GET", "/api/conference-rooms/"+room+"/participants", nil); a.status != 404 {
			t.Errorf("another user sees the room: %d %s", a.status, a.raw)
		}
		if a := vera.do("POST", "/api/conference-rooms/"+room+"/end", nil); a.status != 404 {
			t.Errorf("another user ends the room: %d %s", a.status, a.raw)
		}
		if a := ulf.do("PATCH", "/api/conference-rooms/"+room, map[string]any{"name": "Mine"}); a.status != 403 {
			t.Errorf("the moderator changed the room: %d %s", a.status, a.raw)
		}
		// conference.view alone shows the room but does not control it.
		owner.do("POST", "/api/roles", map[string]any{"key": "room_viewer", "name": "Room viewer", "base_role": "user",
			"permissions": []string{"conference.view"}}).want(t, 201, "role")
		s.addUser(owner, "wim", main, "room_viewer")
		wim := s.login("wim", "wim-password", "192.0.2.184")
		if live := wim.do("GET", "/api/conference-rooms/"+room+"/participants", nil).want(t, 200, "viewer").data(); live["can_moderate"] != false {
			t.Errorf("a viewer may moderate: %v", live)
		}
		for path, body := range map[string]any{"/end": nil, "/lock": map[string]any{"locked": true}, "/mute": map[string]any{"muted": true}} {
			if a := wim.do("POST", "/api/conference-rooms/"+room+path, body); a.status != 403 {
				t.Errorf("a viewer got %d on %s: %s", a.status, path, a.raw)
			}
		}
	})
}

func TestHotDeskingNeedsAnAllowedExtensionAndKeepsThePINToItsPerson(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		uid := s.addUser(owner, "ulf", main, "user")
		ulf := s.login("ulf", "ulf-password", "192.0.2.184")
		home := owner.do("POST", "/api/extensions", map[string]any{"number": "290", "name": "Hot desk"}).want(t, 201, "home").data()["id"].(string)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ulf", "account_id": uid}).want(t, 201, "ulf").data()["id"].(string)
		owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
		desk := owner.do("POST", "/api/devices", map[string]any{"extension_id": home, "name": "Window desk", "kind": "desk_phone"}).want(t, 201, "desk").data()["id"].(string)
		web := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Web", "kind": "web"}).want(t, 201, "web").data()["id"].(string)

		if a := owner.do("PUT", "/api/hotdesk/devices/"+web, nil); a.status != 409 || a.code() != "hotdesk_device_kind" {
			t.Errorf("sharing a web caller: %d %s", a.status, a.raw)
		}
		shared := owner.do("PUT", "/api/hotdesk/devices/"+desk, map[string]any{"logout_time": "18:00"}).want(t, 200, "share").data()
		if shared["home_extension"] != "290" || shared["extension_id"] != nil || shared["logout_time"] != "18:00" {
			t.Fatalf("shared %v", shared)
		}
		if a := owner.do("POST", "/api/hotdesk/devices/"+desk+"/login", map[string]any{"extension_id": ext}); a.status != 409 || a.code() != "hotdesk_not_allowed" {
			t.Errorf("a login without the permission: %d %s", a.status, a.raw)
		}
		// Ulf sets his own PIN, but may not allow himself.
		if a := ulf.do("PATCH", "/api/extensions/"+ext+"/hotdesk", map[string]any{"allowed": true}); a.status != 403 {
			t.Errorf("ulf allowed himself: %d %s", a.status, a.raw)
		}
		mine := ulf.do("PATCH", "/api/extensions/"+ext+"/hotdesk", map[string]any{"pin": "5931"}).want(t, 200, "own pin").data()
		if mine["has_pin"] != true || mine["allowed"] != false || strings.Contains(string(mustJSON(t, mine)), "5931") {
			t.Errorf("own PIN %v", mine)
		}
		if a := ulf.do("PATCH", "/api/extensions/"+home+"/hotdesk", map[string]any{"pin": "5931"}); a.status != 404 {
			t.Errorf("ulf set another extension's PIN: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/extensions/"+ext+"/hotdesk", map[string]any{"allowed": true}).want(t, 200, "allow")
		logged := owner.do("POST", "/api/hotdesk/devices/"+desk+"/login", map[string]any{"extension_id": ext}).want(t, 200, "login").data()
		if logged["extension_id"] != ext || logged["extension"] != "201" || logged["logged_in_at"] == nil {
			t.Errorf("logged in %v", logged)
		}
		if list := owner.do("GET", "/api/hotdesk/devices", nil).want(t, 200, "list").items(); len(list) != 1 {
			t.Errorf("list %v", list)
		}
		out := owner.do("POST", "/api/hotdesk/devices/"+desk+"/logout", nil).want(t, 200, "logout").data()
		if out["extension_id"] != nil {
			t.Errorf("after the logout %v", out)
		}
		owner.do("DELETE", "/api/hotdesk/devices/"+desk, nil).want(t, 200, "unshare")
		if a := owner.do("GET", "/api/hotdesk/devices/"+desk, nil); a.status != 404 || a.code() != "hotdesk_device_not_found" {
			t.Errorf("an unshared phone: %d %s", a.status, a.raw)
		}
		log := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"hotdesk.device_added", "hotdesk.user_updated", "hotdesk.logged_in", "hotdesk.logged_out", "hotdesk.device_removed"} {
			if !strings.Contains(log, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		if strings.Contains(log, "5931") {
			t.Error("the audit log holds a PIN")
		}
	})
}

// Every refusal of parking, conference rooms and hot desking has a text
// in every language.
func TestEveryParkingConferenceAndHotDeskRefusalHasAText(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("static", "files", "lang", "*.json"))
	if err != nil || len(files) != 26 {
		t.Fatalf("%d language files: %v", len(files), err)
	}
	var refusals []error
	refusals = append(refusals, parking.Refusals...)
	refusals = append(refusals, conferences.Refusals...)
	refusals = append(refusals, hotdesk.Refusals...)
	codes := []string{"park_full", "park_not_allowed", "parked_call_not_found", "conference_role_invalid", "field_required",
		"conference_recording_action", "conference_recording_quiet", "conference_recording_failed", "conference_recording_not_allowed", "recording_not_running",
		"recording_already_running", "recording_announcing", "recording_stop_failed", "recording_storage_full"}
	for _, err := range refusals {
		p, ok := calling.AsProblem(err)
		if !ok {
			t.Fatalf("%v is no problem", err)
		}
		codes = append(codes, p.Code)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var texts struct {
			APIErrors map[string]string `json:"api_errors"`
		}
		if err := json.Unmarshal(raw, &texts); err != nil {
			t.Fatal(err)
		}
		for _, code := range codes {
			if texts.APIErrors[code] == "" {
				t.Errorf("%s: api_errors.%s has no text", filepath.Base(f), code)
			}
		}
	}
}
