package console

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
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

// Two editors open the same number, office hours, queue or line. What the second one
// saves on the copy from before is refused, and what the first one changed
// stays, whatever the second one's form still says.
func TestARecordOfTheCallPathsOnAnOldCopyIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		made := func(path string, body map[string]any) string {
			t.Helper()
			return path + "/" + owner.do("POST", path, body).want(t, 201, path).data()["id"].(string)
		}
		trunk := made("/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}})
		menu := made("/api/ivr-menus", map[string]any{"number": "805", "name": "Reception"})
		did := made("/api/dids", map[string]any{"number": "+493023125100", "trunk_id": strings.TrimPrefix(trunk, "/api/trunks/")})
		hours := made("/api/schedules", map[string]any{"name": "Shop"})
		agent := made("/api/extensions", map[string]any{"number": "301", "name": "Ben"})
		queue := made("/api/queues", map[string]any{"number": "801", "name": "Support"})
		for _, c := range []struct {
			path          string
			first, second map[string]any
			member        string
		}{
			{did, map[string]any{"destination": map[string]any{"kind": "ivr_menu", "id": strings.TrimPrefix(menu, "/api/ivr-menus/")}},
				map[string]any{"name": "Reception", "destination": nil}, "destination"},
			{hours, map[string]any{"holidays": []any{map[string]any{"date": "2027-05-14", "name": "Closed", "yearly": false}}},
				map[string]any{"hours": []any{map[string]any{"day": "monday", "start": "09:00", "end": "17:00"}}, "holidays": []any{}}, "holidays"},
			{queue, map[string]any{"agents": []any{map[string]any{"extension_id": strings.TrimPrefix(agent, "/api/extensions/")}}},
				map[string]any{"name": "Help desk", "agents": []any{}}, "agents"},
			{trunk, map[string]any{"settings": map[string]any{"mode": "address", "host": "192.0.2.11"}},
				map[string]any{"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "second_server": map[string]any{"host": "192.0.2.12"}}}, "settings"},
		} {
			loaded := owner.do("GET", c.path, nil).want(t, 200, c.path).data()["updated_at"].(string)
			s.clock.Add(1500e6) // a later updated_at, also on a store that keeps seconds
			first := owner.do("PATCH", c.path, c.first).want(t, 200, "the first change of "+c.path).data()
			owner.headers = map[string]string{"If-Match": `"` + loaded + `"`}
			if a := owner.do("PATCH", c.path, c.second); a.status != 412 || a.code() != "changed_meanwhile" {
				t.Errorf("%s on an old copy: %d %s", c.path, a.status, a.raw)
			}
			owner.headers = nil
			got := owner.do("GET", c.path, nil).want(t, 200, c.path).data()
			if !reflect.DeepEqual(got[c.member], first[c.member]) {
				t.Errorf("%s: %s is %v after the refused save, want %v", c.path, c.member, got[c.member], first[c.member])
			}
			owner.headers = map[string]string{"If-Match": `"` + got["updated_at"].(string) + `"`}
			owner.do("PATCH", c.path, c.second).want(t, 200, "on the copy that holds now")
			owner.headers = nil
		}
	})
}

// Ben adds a speed dial to his phone while the owner has its keys open. The
// owner's list, made before it, is refused, and the speed dial stays.
func TestAKeyListMadeOnAnOlderOneIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		ben := s.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		own := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "extension").data()["id"].(string)
		owner.stepUp(ownerPassword)
		path := "/api/devices/" + owner.do("POST", "/api/devices", map[string]any{"extension_id": own, "name": "Desk", "kind": "desk_phone"}).want(t, 201, "phone").data()["id"].(string) + "/keys"
		save := func(c *client, revision string, want int, keys ...any) {
			t.Helper()
			c.headers = map[string]string{"If-Match": `"` + revision + `"`}
			a := c.do("PUT", path, map[string]any{"keys": keys})
			c.headers = nil
			if a.status != want || want == 412 && a.code() != "changed_meanwhile" {
				t.Fatalf("saving %v: %d %s", keys, a.status, a.raw)
			}
		}
		read := func(c *client) (string, []any) {
			t.Helper()
			d := c.do("GET", path, nil).want(t, 200, "keys").data()
			return d["revision"].(string), d["keys"].([]any)
		}
		line := map[string]any{"kind": "line"}
		dial := map[string]any{"kind": "speed_dial", "value": "+493023125000", "label": "Main"}
		stale, _ := read(owner)
		b := s.login("ben", "ben-password", "192.0.2.171")
		save(b, stale, 200, line, dial)
		save(owner, stale, 412, map[string]any{"kind": "line", "label": "Mine"})
		now, keys := read(owner)
		if len(keys) != 2 || keys[1].(map[string]any)["label"] != "Main" || now == stale {
			t.Errorf("after the refused save: %s %v", now, keys)
		}
		save(owner, now, 200, line)
		owner.do("PUT", path, map[string]any{"keys": []any{line, dial}}).want(t, 200, "without If-Match")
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

// Saves on one copy that arrive at the same moment: one goes through, the
// others are refused with 412, because the write transaction checks
// If-Match again (#892). Before, all of them passed the check made before
// the transaction and the last one overwrote the others.
func TestSavesOnOneCopyAtTheSameMomentOneGoesThrough(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		made := owner.do("POST", "/api/people", map[string]any{"username": "lena", "first_name": "Lena", "department_id": sales,
			"password": "lena-password", "extension": map[string]any{"number": "301"}}).want(t, 201, "lena").data()
		uid := made["user"].(map[string]any)["id"].(string)
		ext := made["extension"].(map[string]any)["id"].(string)
		box := made["voicemail_box_id"].(string)
		parts := []struct {
			name, path string
			change     func(i int) map[string]any
		}{
			{"account", "/api/users/" + uid, func(i int) map[string]any { return map[string]any{"last_name": fmt.Sprintf("Name %d", i)} }},
			{"extension", "/api/extensions/" + ext, func(i int) map[string]any { return map[string]any{"name": fmt.Sprintf("Lena %d", i)} }},
			{"box", "/api/voicemail/boxes/" + box, func(i int) map[string]any { return map[string]any{"play_caller_id": i%2 == 0} }},
			{"forwarding", "/api/extensions/" + ext + "/forwarding", func(i int) map[string]any { return map[string]any{"custom_1_name": fmt.Sprintf("Away %d", i)} }},
		}
		const saves = 8
		for _, p := range parts {
			loaded := owner.do("GET", p.path, nil).want(t, 200, p.name).data()["updated_at"].(string)
			s.clock.Add(1500e6)
			owner.headers = map[string]string{"If-Match": `"` + loaded + `"`}
			var wg sync.WaitGroup
			answers := make([]answer, saves)
			for i := range answers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					answers[i] = owner.do("PATCH", p.path, p.change(i))
				}()
			}
			wg.Wait()
			owner.headers = nil
			passed := 0
			for _, a := range answers {
				switch {
				case a.status == 200:
					passed++
				case a.status != 412 || a.code() != "changed_meanwhile":
					t.Fatalf("%s: %d %s", p.name, a.status, a.raw)
				}
			}
			if passed != 1 {
				t.Errorf("%s: %d of %d saves on one copy went through, want 1", p.name, passed, saves)
			}
		}
	})
}

// Two admins have the backup schedule of a new server open. One turns the
// backups on, the other changes only the time on the copy from before, which
// says off: the backups stay on.
func TestAScheduleSavedOnAnOlderCopyDoesNotTurnBackupsOff(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		const path = "/api/backups/schedule"
		on := func(what string) string {
			t.Helper()
			return `"` + owner.do("GET", path, nil).want(t, 200, what).data()["revision"].(string) + `"`
		}
		old := on("the schedule nobody saved yet")
		body := map[string]any{"enabled": true, "frequency": "daily", "time": "02:30", "keep_count": 7, "keep_days": 30}
		owner.headers = map[string]string{"If-Match": old}
		saved := owner.do("PUT", path, body).want(t, 200, "turned on").data()
		stale := map[string]any{"enabled": false, "frequency": "daily", "time": "03:30", "keep_count": 7, "keep_days": 30}
		if a := owner.do("PUT", path, stale).want(t, 412, "the time on the older copy"); a.code() != "changed_meanwhile" {
			t.Errorf("code %s", a.code())
		}
		got := owner.do("GET", path, nil).want(t, 200, "after it").data()
		if got["enabled"] != true || got["time"] != "02:30" || got["next_run_at"] == nil || got["revision"] != saved["revision"] {
			t.Errorf("after the refused save: %v", got)
		}
		body["time"] = "03:30"
		owner.headers = map[string]string{"If-Match": on("loaded again")}
		owner.do("PUT", path, body).want(t, 200, "the time on what holds")
		// Without a copy, as from a script, it saves as before
		owner.headers = nil
		owner.do("PUT", path, stale).want(t, 200, "without If-Match")
	})
}

// Somebody is asked whether a shared box with so many messages may go. A
// message that comes in before they answer, also one that takes another's
// place, keeps the box and all its messages.
func TestASharedBoxGoesOnlyWithTheMessagesSomebodyWasAskedAbout(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		id := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "600", "name": "Support"}).want(t, 201, "shared box").data()["id"].(string)
		path := "/api/voicemail/boxes/" + id
		if _, there := owner.do("GET", path, nil).want(t, 200, "read").data()["messages_revision"]; there {
			t.Error("the revision is in an answer nobody asked it for")
		}
		asked := func(count float64) *client {
			t.Helper()
			b := owner.do("GET", path+"?messages_revision=true", nil).want(t, 200, "the question").data()
			if b["total_messages"] != count {
				t.Fatalf("asked about %v messages, want %v", b["total_messages"], count)
			}
			c := *owner
			c.headers = map[string]string{"If-Match": `"` + b["messages_revision"].(string) + `"`}
			return &c
		}
		empty := asked(0)
		first := leaveMessage(t, s, id, "201")
		if a := empty.do("DELETE", path, nil).want(t, 412, "a message came in"); a.code() != "changed_meanwhile" {
			t.Errorf("code %s", a.code())
		}
		one := asked(1)
		second := leaveMessage(t, s, id, "202")
		owner.do("DELETE", "/api/voicemail/messages/"+first, nil).want(t, 200, "the first message goes")
		one.do("DELETE", path, nil).want(t, 412, "as many messages, another one")
		page := owner.do("GET", path+"/messages", nil).want(t, 200, "the messages").data()
		if items := page["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != second {
			t.Errorf("messages after the refused deletions: %v", page)
		}
		asked(1).do("DELETE", path, nil).want(t, 200, "with the message it has")
		owner.do("GET", path, nil).want(t, 404, "the box after it")
	})
}
