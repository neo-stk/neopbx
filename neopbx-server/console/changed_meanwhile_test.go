package console

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A change sent with If-Match (the updated_at of the copy the page loaded)
// is refused with 412 changed_meanwhile when someone changed the record
// since, on the account, the extension, the voicemail box and the
// forwarding settings the person page saves (#813, #890). Without the
// header a change goes through as before.
func TestAChangeOnAnOldCopyIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mira", sales, "manager")
		mira := s.login("mira", "mira-password", "192.0.2.181")
		made := mira.do("POST", "/api/people", map[string]any{"username": "lena", "first_name": "Lena", "department_id": sales,
			"password": "lena-password", "extension": map[string]any{"number": "301"}}).want(t, 201, "lena").data()
		user := made["user"].(map[string]any)
		uid := user["id"].(string)
		ext := made["extension"].(map[string]any)["id"].(string)
		box := made["voicemail_box_id"].(string)

		// One part each: the account, the extension and the box, loaded by
		// both admins, changed by the owner first, then by mira on her copy
		parts := []struct {
			name, read, path string
			first, second    map[string]any
		}{
			{"account", "/api/users/" + uid, "/api/users/" + uid, map[string]any{"language": "de"}, map[string]any{"last_name": "Hoffmann"}},
			{"extension", "/api/extensions/" + ext, "/api/extensions/" + ext, map[string]any{"name": "Lena H."}, map[string]any{"outbound_caller_id": "+493023125301"}},
			{"box", "/api/voicemail/boxes/" + box, "/api/voicemail/boxes/" + box, map[string]any{"play_caller_id": false}, map[string]any{"enabled": false}},
			// The forwarding settings, which the web caller changes too (#890)
			{"forwarding", "/api/extensions/" + ext + "/forwarding", "/api/extensions/" + ext + "/forwarding",
				map[string]any{"custom_1_name": "Lunch"}, map[string]any{"custom_2_name": "At a customer"}},
		}
		for _, p := range parts {
			loaded := mira.do("GET", p.read, nil).want(t, 200, p.name).data()["updated_at"].(string)
			s.clock.Add(1500e6) // a later updated_at, also on a store that keeps seconds
			owner.do("PATCH", p.path, p.first).want(t, 200, p.name+" by the owner")
			mira.headers = map[string]string{"If-Match": `"` + loaded + `"`}
			a := mira.do("PATCH", p.path, p.second)
			mira.headers = nil
			if a.status != 412 || a.code() != "changed_meanwhile" {
				t.Fatalf("%s on an old copy: %d %s", p.name, a.status, a.raw)
			}
			// The current copy goes through, and so does a change without the header
			now := mira.do("GET", p.read, nil).want(t, 200, p.name).data()["updated_at"].(string)
			mira.headers = map[string]string{"If-Match": now}
			mira.do("PATCH", p.path, p.second).want(t, 200, p.name+" on the current copy")
			mira.headers = nil
			mira.do("PATCH", p.path, p.second).want(t, 200, p.name+" without If-Match")
		}
		// What the owner changed is still there: the old copy overwrote nothing
		if got := owner.do("GET", "/api/users/"+uid, nil).want(t, 200, "lena").data(); got["language"] != "de" || got["last_name"] != "Hoffmann" {
			t.Fatalf("lena %v", got)
		}
		if got := owner.do("GET", "/api/extensions/"+ext+"/forwarding", nil).want(t, 200, "forwarding").data(); got["custom_1_name"] != "Lunch" {
			t.Fatalf("forwarding %v", got)
		}
		// A status change is no change of the forwarding settings: a save on
		// the copy loaded before it goes through
		loaded := mira.do("GET", "/api/extensions/"+ext+"/forwarding", nil).want(t, 200, "forwarding").data()["updated_at"].(string)
		s.clock.Add(1500e6)
		owner.do("PUT", "/api/extensions/"+ext+"/status", map[string]any{"status": "away"}).want(t, 200, "status")
		mira.headers = map[string]string{"If-Match": `"` + loaded + `"`}
		mira.do("PATCH", "/api/extensions/"+ext+"/forwarding", map[string]any{"custom_1_name": "Lunch break"}).want(t, 200, "forwarding after a status change")
		mira.headers = nil
	})
}

// What the person changes for themselves (their language and accessibility
// settings, their voicemail PIN) is no change to what the person page
// edits, so an admin's save on the copy loaded before still goes through
// and is not refused as changed meanwhile (#891).
func TestThePersonsOwnSettingsDoNotRefuseAnAdminsSave(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		made := owner.do("POST", "/api/people", map[string]any{"username": "lena", "first_name": "Lena", "department_id": sales,
			"password": "lena-password", "extension": map[string]any{"number": "301"}}).want(t, 201, "lena").data()
		uid := made["user"].(map[string]any)["id"].(string)
		box := made["voicemail_box_id"].(string)
		account := owner.do("GET", "/api/users/"+uid, nil).want(t, 200, "lena").data()["updated_at"].(string)
		boxLoaded := owner.do("GET", "/api/voicemail/boxes/"+box, nil).want(t, 200, "box").data()["updated_at"].(string)

		s.clock.Add(1500e6)
		lena := s.login("lena", "lena-password", "192.0.2.182")
		lena.do("PUT", "/api/console/language", map[string]any{"code": "de"}).want(t, 200, "her language")
		lena.do("PUT", "/api/accessibility", map[string]any{"reduce_motion": "on", "more_contrast": "system",
			"underline_links": true, "readable_font": false, "no_single_key_shortcuts": false, "pause_live_updates": false}).want(t, 200, "her accessibility")
		lena.do("PUT", "/api/voicemail/boxes/"+box+"/pin", map[string]any{"pin": "482916"}).want(t, 200, "her PIN")
		lena.do("PUT", "/api/me/password", map[string]any{"current_password": "lena-password", "new_password": "lena-new-password-1"}).
			want(t, 200, "her password")
		lena = s.login("lena", "lena-new-password-1", "192.0.2.183")
		lena.stepUp("lena-new-password-1")
		enrol(t, s, lena)
		var pin string
		if err := db.QueryRow(context.Background(), `SELECT pin_hash FROM voicemail_boxes WHERE id = ?`, box).Scan(&pin); err != nil || pin == "" {
			t.Fatalf("her PIN: %q %v", pin, err)
		}

		owner.headers = map[string]string{"If-Match": `"` + account + `"`}
		owner.do("PATCH", "/api/users/"+uid, map[string]any{"last_name": "Hoffmann"}).want(t, 200, "the account on the copy before")
		owner.headers = map[string]string{"If-Match": `"` + boxLoaded + `"`}
		owner.do("PATCH", "/api/voicemail/boxes/"+box, map[string]any{"enabled": false}).want(t, 200, "the box on the copy before")
		owner.headers = nil

		// The saves on the old copies undid nothing the person set herself
		if u := owner.do("GET", "/api/users/"+uid, nil).want(t, 200, "lena").data(); u["language"] != "de" || u["second_factor"] != "totp" ||
			u["last_name"] != "Hoffmann" {
			t.Fatalf("after the admin's saves: %v", u)
		}
		var after string
		if err := db.QueryRow(context.Background(), `SELECT pin_hash FROM voicemail_boxes WHERE id = ?`, box).Scan(&after); err != nil || after != pin {
			t.Fatalf("the admin's save changed her PIN: %v", err)
		}
	})
}
