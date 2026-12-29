package console

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// The routes of voicemail, through the whole pipeline.

func voicemailTone(seconds float64) []byte {
	pcm := make([]int16, int(seconds*8000))
	for i := range pcm {
		pcm[i] = int16(9000 * math.Sin(2*math.Pi*700*float64(i)/8000))
	}
	return audio.WAVFromPCM(8000, pcm)
}

// leaveMessage stores a message in a box as a caller would leave it.
func leaveMessage(t *testing.T, s *server, boxID string, from string) string {
	t.Helper()
	files, err := voicemail.NewFiles(s.srv.Deps().Config.MediaDir)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	err = s.db.InTx(context.Background(), func(tx *store.Tx) error {
		b, err := voicemail.GetBox(context.Background(), tx, vmID(t, boxID))
		if err != nil {
			return err
		}
		id, err = files.PutMessage(context.Background(), tx, b, voicemail.SeedMessage{CallerNumber: from, ReceivedAt: time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC), WAV: voicemailTone(3)})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return idString(id)
}

func vmID(t *testing.T, s string) int64 {
	t.Helper()
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func idString(id int64) string { return strconv.FormatInt(id, 10) }

// A person listens to, marks and deletes the messages of their own box
// without any permission; another person's box answers 404; voicemail.view
// listens but may not delete; the PIN is checked, stored hashed and never
// in the audit log; the recording streams with ranges and the listen is
// audited.
func TestVoicemailBoxesBelongToTheirPersonAndAdminsSeeTheirDepartments(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		ada := s.addUser(owner, "ada", main, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ada", "account_id": ada}).want(t, 201, "ada's extension")
		// A custom role that listens to the department's voicemail only.
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/roles", map[string]any{"key": "listener", "name": "Listener", "base_role": "user",
			"permissions": []string{"voicemail.view"}}).want(t, 201, "listener role")
		s.addUser(owner, "mia", main, "listener")
		b := s.login("ben", "ben-password", "192.0.2.181")
		a := s.login("ada", "ada-password", "192.0.2.182")
		m := s.login("mia", "mia-password", "192.0.2.183")

		mine := b.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "ben's boxes").items()
		if len(mine) != 1 {
			t.Fatalf("ben has %d boxes", len(mine))
		}
		box := mine[0].(map[string]any)
		boxID := box["id"].(string)
		if box["extension_id"] != benExt || box["own"] != true || box["number"] != "201" || box["delivery"] != "notify" || box["pin_set"] != false {
			t.Fatalf("ben's box %v", box)
		}
		msg := leaveMessage(t, s, boxID, "+493023125017")

		// Ben reads his messages and the box; Ada may not see them.
		if items := b.do("GET", "/api/voicemail/boxes/"+boxID+"/messages", nil).want(t, 200, "messages").items(); len(items) != 1 {
			t.Fatalf("messages %v", items)
		}
		for _, p := range []string{"/api/voicemail/boxes/" + boxID, "/api/voicemail/boxes/" + boxID + "/messages", "/api/voicemail/messages/" + msg, "/api/voicemail/messages/" + msg + "/audio"} {
			if got := a.do("GET", p, nil); got.status != 404 {
				t.Errorf("ada GET %s: %d", p, got.status)
			}
		}
		if got := a.do("DELETE", "/api/voicemail/messages/"+msg, nil); got.status != 404 {
			t.Errorf("ada deleted ben's message: %d", got.status)
		}
		if got := a.do("GET", "/api/voicemail/boxes", nil); got.status != 403 {
			t.Errorf("a user listed every box: %d", got.status)
		}

		// The recording streams with ranges; a listen from the start is
		// audited, a later range is not.
		full := b.do("GET", "/api/voicemail/messages/"+msg+"/audio", nil)
		if full.status != 200 || full.header.Get("Content-Type") != "audio/wav" || len(full.raw) != len(voicemailTone(3)) || full.header.Get("Accept-Ranges") != "bytes" {
			t.Fatalf("listen: %d %s %d bytes", full.status, full.header.Get("Content-Type"), len(full.raw))
		}
		b.headers["Range"] = "bytes=100-199"
		part := b.do("GET", "/api/voicemail/messages/"+msg+"/audio", nil)
		delete(b.headers, "Range")
		if part.status != 206 || len(part.raw) != 100 {
			t.Fatalf("a range: %d %d bytes", part.status, len(part.raw))
		}

		// Marking heard and back.
		if got := b.do("PATCH", "/api/voicemail/messages/"+msg, map[string]any{"heard": true}).want(t, 200, "heard").data(); got["heard"] != true || got["heard_at"] == nil {
			t.Fatalf("heard %v", got)
		}

		// The PIN rules, and the PIN never shows.
		for pin, code := range map[string]string{"12": "voicemail_pin_length_invalid", "1234": "voicemail_pin_too_simple", "12a4": "voicemail_pin_digits_invalid", "2201": "voicemail_pin_too_simple"} {
			if got := b.do("PUT", "/api/voicemail/boxes/"+boxID+"/pin", map[string]any{"pin": pin}); got.status != 400 || got.code() != code {
				t.Errorf("PIN %q: %d %s", pin, got.status, got.raw)
			}
		}
		if got := b.do("PUT", "/api/voicemail/boxes/"+boxID+"/pin", map[string]any{"pin": "4826"}).want(t, 200, "pin").data(); got["pin_set"] != true {
			t.Fatalf("pin %v", got)
		}
		var hash string
		if err := db.QueryRow(context.Background(), `SELECT pin_hash FROM voicemail_boxes WHERE id = ?`, vmID(t, boxID)).Scan(&hash); err != nil || hash == "" || strings.Contains(hash, "4826") {
			t.Fatalf("stored PIN %q %v", hash, err)
		}

		// The owner may change his own settings but not the admin ones.
		if got := b.do("PATCH", "/api/voicemail/boxes/"+boxID, map[string]any{"delivery": "attach", "mail_address": "ben@fernhill-it.example"}).want(t, 200, "own settings").data(); got["delivery"] != "attach" {
			t.Fatalf("settings %v", got)
		}
		if got := b.do("PATCH", "/api/voicemail/boxes/"+boxID, map[string]any{"max_messages": 5}); got.status != 403 {
			t.Errorf("a user changed the size of his box: %d", got.status)
		}
		if got := b.do("PATCH", "/api/voicemail/boxes/"+boxID, map[string]any{"mail_address": "not an address"}); got.status != 400 || got.code() != "voicemail_mail_address_invalid" {
			t.Errorf("a bad address: %d %s", got.status, got.raw)
		}

		// voicemail.view listens to the department's boxes and may not delete.
		if items := m.do("GET", "/api/voicemail/boxes", nil).want(t, 200, "manager's list").items(); len(items) != 2 {
			t.Errorf("the manager lists %d boxes", len(items))
		}
		m.headers["Range"] = "bytes=1-"
		m.do("GET", "/api/voicemail/messages/"+msg+"/audio", nil).want(t, 206, "manager listens")
		m.do("GET", "/api/voicemail/messages/"+msg+"/audio", nil).want(t, 206, "manager jumps")
		delete(m.headers, "Range")
		if got := m.do("DELETE", "/api/voicemail/messages/"+msg, nil); got.status != 403 {
			t.Errorf("voicemail.view deleted a message: %d", got.status)
		}
		// Nor move it to another box, which takes it from its owner too.
		adaBox := ""
		for _, it := range m.do("GET", "/api/voicemail/boxes", nil).want(t, 200, "listener's list").items() {
			if bx := it.(map[string]any); bx["number"] == "202" {
				adaBox = bx["id"].(string)
			}
		}
		if got := m.do("POST", "/api/voicemail/messages/"+msg+"/move", map[string]any{"box_id": adaBox}); got.status != 403 {
			t.Errorf("voicemail.view moved a message out of its box: %d", got.status)
		}
		b.do("DELETE", "/api/voicemail/messages/"+msg, nil).want(t, 200, "ben deletes")
		if n := len(b.do("GET", "/api/voicemail/boxes/"+boxID+"/messages", nil).want(t, 200, "messages").items()); n != 0 {
			t.Errorf("%d messages left", n)
		}

		log := string(owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"voicemail.message_listened", "voicemail.message_updated", "voicemail.pin_changed", "voicemail.box_updated", "voicemail.message_deleted"} {
			if !strings.Contains(log, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		if n := strings.Count(log, `"voicemail.message_listened"`); n != 2 {
			t.Errorf("%d listens audited, want 2 (ben from the start, the manager)", n)
		}
		if strings.Contains(log, "4826") {
			t.Error("the PIN is in the audit log")
		}
	})
}

// A message goes to the boxes the list of forward targets offers and to no
// other, and a box that is not offered answers as one that is not there.
func TestAMessageIsForwardedToTheOfferedBoxesOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main, closed := defaultDepartment(t, owner), s.department(owner, "Closed")
		owner.do("PATCH", "/api/departments/"+closed, map[string]any{"published": false}).want(t, 200, "unpublish")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": s.addUser(owner, "ben", main, "user")}).want(t, 201, "ben")
		owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ada"}).want(t, 201, "ada")
		hidden := owner.do("POST", "/api/extensions", map[string]any{"number": "203", "name": "Hidden"}).want(t, 201, "hidden").data()["id"].(string)
		owner.do("PATCH", "/api/extensions/"+hidden, map[string]any{"hide_in_phonebook": true}).want(t, 200, "hide")
		owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "661", "name": "Closed team", "department_id": closed}).want(t, 201, "shared box")
		boxes := map[string]string{"none": "999999"}
		for _, it := range owner.do("GET", "/api/voicemail/boxes", nil).want(t, 200, "boxes").items() {
			boxes[it.(map[string]any)["number"].(string)] = it.(map[string]any)["id"].(string)
		}
		msg := leaveMessage(t, s, boxes["201"], "+493023125044")
		ben := s.login("ben", "ben-password", "192.0.2.187")
		for _, to := range []string{"203", "661", "none"} {
			if a := ben.do("POST", "/api/voicemail/messages/"+msg+"/forward", map[string]any{"box_id": boxes[to]}); a.status != 400 || a.code() != "voicemail_target_invalid" {
				t.Errorf("forward to %s: %d %s", to, a.status, a.raw)
			}
		}
		ben.do("POST", "/api/voicemail/messages/"+msg+"/forward", map[string]any{"box_id": boxes["202"]}).want(t, 201, "forward to a colleague")
	})
}

// In multi-company mode a call reaches only the boxes the calling directory
// knows, so it reads them again after each change of a box: a shared one, and
// the one made for a new extension after the directory's reading.
func TestTheDirectoryKnowsABoxAsSoonAsItIsThere(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		d := s.srv.Deps()
		company := func(id string) string {
			t.Helper()
			r, err := d.Calling.Directory().Routing(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			return r.Departments[engine.Ref{Kind: voicemail.KindVoicemail, ID: id}]
		}
		refresh := func() {
			t.Helper()
			if err := d.Voicemail.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		refresh()
		company("")
		box := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "302", "name": "Support", "department_id": dept}).want(t, 201, "shared box").data()["id"].(string)
		if got := company(box); got != dept {
			t.Errorf("a new shared box lies in company %q, want %q", got, dept)
		}
		owner.do("DELETE", "/api/voicemail/boxes/"+box, nil).want(t, 200, "remove the box")
		refresh()
		if got := company(box); got != "" {
			t.Errorf("a deleted box still lies in company %q", got)
		}

		owner.do("POST", "/api/extensions", map[string]any{"number": "215", "name": "Lobby", "department_id": dept}).want(t, 201, "extension")
		company("") // the directory's reading, before the box is made
		refresh()
		var id int64
		if err := db.QueryRow(t.Context(), `SELECT b.id FROM voicemail_boxes b JOIN extensions e ON e.id = b.extension_id WHERE e.number = '215'`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if got := company(idString(id)); got != dept {
			t.Errorf("a new extension's box lies in company %q, want %q", got, dept)
		}
	})
}

// A shared box gets a number of its own, its members listen to it, and it
// goes with its number when deleted.
func TestASharedVoicemailBoxHasANumberAndMembers(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		b := s.login("ben", "ben-password", "192.0.2.184")
		if got := b.do("POST", "/api/voicemail/boxes", map[string]any{"number": "600", "name": "Support"}); got.status != 403 {
			t.Errorf("a user made a shared box: %d", got.status)
		}
		box := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "600", "name": "Support", "members": []string{benExt}}).want(t, 201, "shared box").data()
		id := box["id"].(string)
		if box["kind"] != "shared" || box["number"] != "600" || len(box["members"].([]any)) != 1 {
			t.Fatalf("shared box %v", box)
		}
		if got := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "600", "name": "Again"}); got.status != 409 || got.code() != "number_taken" {
			t.Errorf("a taken number: %d %s", got.status, got.raw)
		}
		if got := owner.do("POST", "/api/extensions", map[string]any{"number": "600", "name": "Clash"}); got.status != 409 {
			t.Errorf("an extension took the box's number: %d %s", got.status, got.raw)
		}
		mine := b.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "ben's boxes").items()
		if len(mine) != 2 {
			t.Fatalf("ben lists %d boxes", len(mine))
		}
		msg := leaveMessage(t, s, id, "+493023125044")
		b.do("GET", "/api/voicemail/messages/"+msg, nil).want(t, 200, "a member reads")
		if got := b.do("PATCH", "/api/voicemail/boxes/"+id, map[string]any{"name": "Mine now"}); got.status != 403 {
			t.Errorf("a member renamed the box: %d", got.status)
		}
		// Forward a copy into Ben's own box.
		own := ""
		for _, it := range mine {
			if it.(map[string]any)["own"] == true {
				own = it.(map[string]any)["id"].(string)
			}
		}
		copied := b.do("POST", "/api/voicemail/messages/"+msg+"/forward", map[string]any{"box_id": own}).want(t, 201, "forward").data()
		if copied["box_id"] != own || copied["forwarded_from_box_id"] != id {
			t.Fatalf("copy %v", copied)
		}
		if got := owner.do("DELETE", "/api/voicemail/boxes/"+own, nil); got.status != 409 || got.code() != "voicemail_box_personal" {
			t.Errorf("deleting an extension's box: %d %s", got.status, got.raw)
		}
		owner.do("DELETE", "/api/voicemail/boxes/"+id, nil).want(t, 200, "delete the shared box")
		owner.do("POST", "/api/extensions", map[string]any{"number": "600", "name": "Now free"}).want(t, 201, "the number is free again")
		if got := b.do("GET", "/api/voicemail/messages/"+copied["id"].(string), nil); got.status != 200 || got.data()["forwarded_from_box_id"] != nil {
			t.Errorf("the copy after the delete: %d %s", got.status, got.raw)
		}
	})
}

// Greetings upload through the prompts' converter, play back as WAV and
// go again; the settings check their ranges.
func TestVoicemailGreetingsAndSettings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		me := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()
		owner.do("POST", "/api/extensions", map[string]any{"number": "200", "name": "Olivia", "account_id": me["id"]}).want(t, 201, "own extension")
		box := owner.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "boxes").items()[0].(map[string]any)["id"].(string)
		up := owner.uploadWith("PUT", "/api/voicemail/boxes/"+box+"/greetings/busy", "file", "busy.wav", voicemailTone(2))
		if up.status != 200 || up.data()["kind"] != "busy" || up.data()["source"] != "upload" {
			t.Fatalf("upload %d %s", up.status, up.raw)
		}
		// One recorded with a microphone says so (#2730)
		mic := owner.uploadWith("PUT", "/api/voicemail/boxes/"+box+"/greetings/busy?recorded=true", "file", "busy.wav", voicemailTone(2))
		if mic.status != 200 || mic.data()["source"] != "microphone" {
			t.Errorf("a recorded greeting %d %s", mic.status, mic.raw)
		}
		if got := owner.uploadWith("PUT", "/api/voicemail/boxes/"+box+"/greetings/busy", "file", "notes.txt", []byte("hello")); got.status != 400 || got.code() != "voicemail_recording_format" {
			t.Errorf("a text file: %d %s", got.status, got.raw)
		}
		if got := owner.uploadWith("PUT", "/api/voicemail/boxes/"+box+"/greetings/shout", "file", "busy.wav", voicemailTone(2)); got.status != 404 {
			t.Errorf("an unknown greeting: %d", got.status)
		}
		play := owner.do("GET", "/api/voicemail/boxes/"+box+"/greetings/busy/audio", nil)
		if play.status != 200 || !strings.HasPrefix(string(play.raw), "RIFF") {
			t.Fatalf("greeting audio %d", play.status)
		}
		if g := owner.do("GET", "/api/voicemail/boxes/"+box, nil).want(t, 200, "box").data(); len(g["greetings"].([]any)) != 1 {
			t.Errorf("greetings %v", g["greetings"])
		}
		owner.do("DELETE", "/api/voicemail/boxes/"+box+"/greetings/busy", nil).want(t, 200, "delete greeting")
		if got := owner.do("DELETE", "/api/voicemail/boxes/"+box+"/greetings/busy", nil); got.status != 404 {
			t.Errorf("deleting it again: %d", got.status)
		}
		// Recording by phone needs the link to Asterisk.
		if got := owner.do("POST", "/api/voicemail/boxes/"+box+"/greetings/name/record", nil); got.status != 409 || got.code() != "voicemail_no_phone" {
			t.Errorf("record by phone without Asterisk: %d %s", got.status, got.raw)
		}

		set := owner.do("GET", "/api/voicemail/settings", nil).want(t, 200, "settings").data()
		if set["max_message_seconds"] != float64(180) || set["default_delivery"] != "notify" {
			t.Fatalf("settings %v", set)
		}
		// A browser session proves the password again first.
		if got := owner.do("PATCH", "/api/voicemail/settings", map[string]any{"retention_days": 30}); got.status != 403 || got.code() != "step_up_required" {
			t.Fatalf("settings without a step-up: %d %s", got.status, got.raw)
		}
		owner.stepUp(ownerPassword)
		got := owner.do("PATCH", "/api/voicemail/settings", map[string]any{"retention_days": 30, "callback": true}).want(t, 200, "save").data()
		if got["retention_days"] != float64(30) || got["callback"] != true || got["max_message_seconds"] != float64(180) {
			t.Fatalf("saved %v", got)
		}
		if bad := owner.do("PATCH", "/api/voicemail/settings", map[string]any{"min_message_seconds": 200}); bad.status != 400 || bad.code() != "voicemail_min_length_invalid" {
			t.Errorf("a minimum above the maximum: %d %s", bad.status, bad.raw)
		}
		owner.do("GET", "/api/voicemail/usage", nil).want(t, 200, "usage")
	})
}

// unpackLiveEvents extracts individual messages from either a single frame
// or a batch frame sent on /ws/console-events.
func unpackLiveEvents(t *testing.T, frame string) []map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(frame), &m); err != nil {
		t.Fatalf("decode frame %q: %v", frame, err)
	}
	if m["type"] == "batch" {
		raw, _ := m["events"].([]any)
		out := make([]map[string]any, 0, len(raw))
		for _, item := range raw {
			if ev, ok := item.(map[string]any); ok {
				out = append(out, ev)
			}
		}
		return out
	}
	return []map[string]any{m}
}

// waitLiveEvent reads frames until one contains an event matching pred.
func waitLiveEvent(t *testing.T, conn *sock, wait time.Duration, pred func(ev map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		rem := time.Until(deadline)
		if rem > 300*time.Millisecond {
			rem = 300 * time.Millisecond
		}
		frame, closed, reason := next(t, conn, rem)
		if closed {
			t.Fatalf("socket closed (%s) while waiting for event", reason)
		}
		if frame == "" {
			continue
		}
		for _, ev := range unpackLiveEvents(t, frame) {
			if pred(ev) {
				return ev
			}
		}
	}
	return nil
}

// assertNoLiveEvent verifies no event matching pred arrives within wait.
func assertNoLiveEvent(t *testing.T, conn *sock, wait time.Duration, pred func(ev map[string]any) bool, desc string) {
	t.Helper()
	if ev := waitLiveEvent(t, conn, wait, pred); ev != nil {
		t.Fatalf("%s: unexpectedly received %v", desc, ev)
	}
}

// Voicemail live events reach the mailbox owner, shared box members and
// accounts with voicemail.view/voicemail.edit in the box's department,
// and never accounts in another department or plain colleagues.
func TestVoicemailLiveEventsAudienceAndLifecycle(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		support := ls.department(owner, "Support")
		sales := ls.department(owner, "Sales")

		miraID := ls.addUser(owner, "mira", support, "user")
		noahID := ls.addUser(owner, "noah", sales, "user")
		supMgrID := ls.addUser(owner, "supmgr", support, "manager")
		saleMgrID := ls.addUser(owner, "salemgr", sales, "manager")
		_ = supMgrID
		_ = saleMgrID

		miraExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Mira", "department_id": support, "account_id": miraID}).want(t, 201, "mira ext").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Noah", "department_id": sales, "account_id": noahID}).want(t, 201, "noah ext")

		mira := ls.login("mira", "mira-password", "192.0.2.21")
		noah := ls.login("noah", "noah-password", "192.0.2.22")
		supMgr := ls.login("supmgr", "supmgr-password", "192.0.2.23")
		saleMgr := ls.login("salemgr", "salemgr-password", "192.0.2.24")

		miraBox := mira.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "mira box").items()[0].(map[string]any)["id"].(string)

		// Open /ws/console-events for all four accounts and wait until sockets are registered.
		miraSock, _ := ls.dial(mira)
		noahSock, _ := ls.dial(noah)
		supMgrSock, _ := ls.dial(supMgr)
		saleMgrSock, _ := ls.dial(saleMgr)
		deadline := time.Now().Add(5 * time.Second)
		for ls.srv.Sockets().Count() < 4 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		// Give livepush's serve goroutines a moment to register clients after WS accept.
		time.Sleep(100 * time.Millisecond)

		isVM := func(typ, boxID string) func(map[string]any) bool {
			return func(ev map[string]any) bool {
				if ev["type"] != typ {
					return false
				}
				vmData, _ := ev["voicemail"].(map[string]any)
				return vmData != nil && vmData["box_id"] == boxID
			}
		}

		// 1. Seed a message in Mira's box and mark it heard.
		msgID := leaveMessage(t, ls.server, miraBox, "+493023125011")
		mira.do("PATCH", "/api/voicemail/messages/"+msgID, map[string]any{"heard": true}).want(t, 200, "mark heard")

		for _, tc := range []struct {
			name string
			s    *sock
		}{{"mira (owner)", miraSock}, {"supmgr (voicemail.view in Support)", supMgrSock}} {
			ev := waitLiveEvent(t, tc.s, 3*time.Second, isVM(live.TypeVoicemailMessageUpdated, miraBox))
			if ev == nil {
				t.Fatalf("%s did not get voicemail.message_updated", tc.name)
			}
			vmData := ev["voicemail"].(map[string]any)
			if vmData["message_id"] != msgID || vmData["new_messages"] != float64(0) || vmData["heard"] != true {
				t.Fatalf("%s got unexpected voicemail payload: %v", tc.name, vmData)
			}
		}
		assertNoLiveEvent(t, noahSock, 400*time.Millisecond, isVM(live.TypeVoicemailMessageUpdated, miraBox), "noah in Sales")
		assertNoLiveEvent(t, saleMgrSock, 400*time.Millisecond, isVM(live.TypeVoicemailMessageUpdated, miraBox), "salemgr in Sales")

		// 2. FinishTranscript emits voicemail.message_updated with transcript_status.
		if err := ls.srv.Deps().Voicemail.FinishTranscript(context.Background(), vmID(t, msgID), "Please call back.", voicemail.TranscriptDone); err != nil {
			t.Fatalf("FinishTranscript: %v", err)
		}
		ev := waitLiveEvent(t, miraSock, 3*time.Second, func(ev map[string]any) bool {
			if ev["type"] != live.TypeVoicemailMessageUpdated {
				return false
			}
			vmData, _ := ev["voicemail"].(map[string]any)
			return vmData != nil && vmData["box_id"] == miraBox && vmData["transcript_status"] == voicemail.TranscriptDone
		})
		if ev == nil {
			t.Fatal("mira did not get transcript voicemail.message_updated")
		}
		assertNoLiveEvent(t, noahSock, 400*time.Millisecond, isVM(live.TypeVoicemailMessageUpdated, miraBox), "noah on transcript")

		// 3. Create a shared box in Support with Mira as member; forward Mira's message to it.
		sharedBox := owner.do("POST", "/api/voicemail/boxes", map[string]any{
			"number": "650", "name": "Support Inbox", "department_id": support, "members": []string{miraExt},
		}).want(t, 201, "shared box").data()["id"].(string)

		if ev := waitLiveEvent(t, miraSock, 3*time.Second, isVM(live.TypeVoicemailBoxUpdated, sharedBox)); ev == nil {
			t.Fatal("mira (shared box member) did not get voicemail.box_updated on create")
		}
		if ev := waitLiveEvent(t, supMgrSock, 3*time.Second, isVM(live.TypeVoicemailBoxUpdated, sharedBox)); ev == nil {
			t.Fatal("supmgr did not get voicemail.box_updated on create")
		}
		assertNoLiveEvent(t, noahSock, 400*time.Millisecond, isVM(live.TypeVoicemailBoxUpdated, sharedBox), "noah on shared box create")
		assertNoLiveEvent(t, saleMgrSock, 400*time.Millisecond, isVM(live.TypeVoicemailBoxUpdated, sharedBox), "salemgr on shared box create")

		copied := mira.do("POST", "/api/voicemail/messages/"+msgID+"/forward", map[string]any{"box_id": sharedBox}).want(t, 201, "forward").data()["id"].(string)
		ev = waitLiveEvent(t, miraSock, 3*time.Second, isVM(live.TypeVoicemailMessageCreated, sharedBox))
		if ev == nil {
			t.Fatal("mira did not get voicemail.message_created for shared box")
		}
		if vmData := ev["voicemail"].(map[string]any); vmData["message_id"] != copied || vmData["new_messages"] != float64(1) {
			t.Fatalf("unexpected forward payload: %v", vmData)
		}
		if ev := waitLiveEvent(t, supMgrSock, 3*time.Second, isVM(live.TypeVoicemailMessageCreated, sharedBox)); ev == nil {
			t.Fatal("supmgr did not get voicemail.message_created for shared box")
		}
		assertNoLiveEvent(t, noahSock, 400*time.Millisecond, isVM(live.TypeVoicemailMessageCreated, sharedBox), "noah on shared forward")
		assertNoLiveEvent(t, saleMgrSock, 400*time.Millisecond, isVM(live.TypeVoicemailMessageCreated, sharedBox), "salemgr on shared forward")

		// 4. Delete Mira's original message -> voicemail.message_deleted.
		mira.do("DELETE", "/api/voicemail/messages/"+msgID, nil).want(t, 200, "delete msg")
		ev = waitLiveEvent(t, miraSock, 3*time.Second, isVM(live.TypeVoicemailMessageDeleted, miraBox))
		if ev == nil {
			t.Fatal("mira did not get voicemail.message_deleted")
		}
		if vmData := ev["voicemail"].(map[string]any); vmData["message_id"] != msgID || vmData["total_messages"] != float64(0) {
			t.Fatalf("unexpected delete payload: %v", vmData)
		}
		assertNoLiveEvent(t, noahSock, 400*time.Millisecond, isVM(live.TypeVoicemailMessageDeleted, miraBox), "noah on delete")

		// 5. Delete shared box -> voicemail.box_updated with deleted: true.
		owner.do("DELETE", "/api/voicemail/boxes/"+sharedBox, nil).want(t, 200, "delete shared box")
		ev = waitLiveEvent(t, miraSock, 3*time.Second, func(ev map[string]any) bool {
			if ev["type"] != live.TypeVoicemailBoxUpdated {
				return false
			}
			vmData, _ := ev["voicemail"].(map[string]any)
			return vmData != nil && vmData["box_id"] == sharedBox && vmData["deleted"] == true
		})
		if ev == nil {
			t.Fatal("mira did not get deleted voicemail.box_updated")
		}
		assertNoLiveEvent(t, noahSock, 400*time.Millisecond, isVM(live.TypeVoicemailBoxUpdated, sharedBox), "noah on shared delete")
	})
}

// GET /api/voicemail/forward-targets returns enabled mailboxes in the caller's
// visible directory to accounts with voicemail access without requiring
// voicemail.view, hides disabled boxes and unpublished departments, returns an
// empty list to accounts without voicemail access, and isolates companies in
// multi-company mode.
func TestVoicemailForwardTargetsWithoutVoicemailView(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		support := s.department(owner, "Support")
		sales := s.department(owner, "Sales")

		aliceID := s.addUser(owner, "alice", support, "user")
		carolID := s.addUser(owner, "carol", support, "user")
		bobID := s.addUser(owner, "bob", sales, "user")
		s.addUser(owner, "noext", support, "user")

		aliceExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice Meier", "department_id": support, "account_id": aliceID}).want(t, 201, "alice ext").data()["id"].(string)
		carolExt := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Carol Brandt", "department_id": support, "account_id": carolID}).want(t, 201, "carol ext").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Bob Richter", "department_id": sales, "account_id": bobID}).want(t, 201, "bob ext")
		disabledExt := owner.do("POST", "/api/extensions", map[string]any{"number": "203", "name": "Disabled Ext", "department_id": support}).want(t, 201, "disabled ext").data()["id"].(string)

		// Shared box in Support and shared box in Sales.
		owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "650", "name": "Support Inbox", "department_id": support, "members": []string{aliceExt}}).want(t, 201, "sup shared")
		owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "660", "name": "Sales Inbox", "department_id": sales}).want(t, 201, "sales shared")

		// Ensure boxes exist and disable 203's box.
		owner.do("GET", "/api/voicemail/boxes", nil).want(t, 200, "ensure boxes")
		boxes := owner.do("GET", "/api/voicemail/boxes?search=203", nil).want(t, 200, "find 203").items()
		if len(boxes) != 1 {
			t.Fatalf("expected 1 box for 203, got %v", boxes)
		}
		disabledBoxID := boxes[0].(map[string]any)["id"].(string)
		owner.do("PATCH", "/api/voicemail/boxes/"+disabledBoxID, map[string]any{"enabled": false}).want(t, 200, "disable 203")
		_ = carolExt
		_ = disabledExt

		alice := s.login("alice", "alice-password", "192.0.2.51")
		bob := s.login("bob", "bob-password", "192.0.2.52")
		noext := s.login("noext", "noext-password", "192.0.2.53")

		// Confirm Alice really lacks voicemail.view (GET /api/voicemail/boxes -> 403).
		if a := alice.do("GET", "/api/voicemail/boxes", nil); a.status != 403 {
			t.Fatalf("alice got %d on /api/voicemail/boxes, want 403", a.status)
		}

		// Account without extension or voicemail permission gets an empty list.
		if items := noext.do("GET", "/api/voicemail/forward-targets", nil).want(t, 200, "noext targets").items(); len(items) != 0 {
			t.Fatalf("noext saw forward targets without voicemail access: %v", items)
		}

		targetNums := func(a answer) map[string]map[string]any {
			out := map[string]map[string]any{}
			for _, it := range a.items() {
				m := it.(map[string]any)
				out[m["number"].(string)] = m
			}
			return out
		}

		// With Sales unpublished, Alice sees enabled Support boxes (201, 202, 650),
		// never disabled 203 and never Sales' boxes (301, 660).
		got := targetNums(alice.do("GET", "/api/voicemail/forward-targets", nil).want(t, 200, "alice targets"))
		for _, want := range []string{"201", "202", "650"} {
			m, ok := got[want]
			if !ok {
				t.Fatalf("alice missing Support target %s: %v", want, got)
			}
			// Minimal payload: only id, number, name, kind.
			if len(m) != 4 {
				t.Errorf("target %s has extra fields: %v", want, m)
			}
		}
		for _, hidden := range []string{"203", "301", "660"} {
			if _, leaked := got[hidden]; leaked {
				t.Errorf("alice saw forbidden/disabled target %s: %v", hidden, got[hidden])
			}
		}
		if got["650"]["kind"] != "shared" || got["202"]["kind"] != "extension" {
			t.Errorf("unexpected target kinds: 650=%v 202=%v", got["650"], got["202"])
		}

		// Search filter works for colleague name.
		searchGot := targetNums(alice.do("GET", "/api/voicemail/forward-targets?search=carol", nil).want(t, 200, "search carol"))
		if len(searchGot) != 1 || searchGot["202"] == nil {
			t.Fatalf("search carol = %v, want only 202", searchGot)
		}

		// Publish Sales: outside multi-company mode, Alice now sees Sales' enabled targets (301, 660).
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"published": true}).want(t, 200, "publish sales")
		gotPub := targetNums(alice.do("GET", "/api/voicemail/forward-targets", nil).want(t, 200, "alice published"))
		if gotPub["301"] == nil || gotPub["660"] == nil {
			t.Fatalf("alice missing published Sales targets: %v", gotPub)
		}

		// Enable multi-company mode: even with Sales published, Alice must not see Sales' targets,
		// and Bob must not see Support's targets.
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		gotMulti := targetNums(alice.do("GET", "/api/voicemail/forward-targets", nil).want(t, 200, "alice multi-company"))
		if gotMulti["301"] != nil || gotMulti["660"] != nil {
			t.Fatalf("alice saw Sales targets in multi-company mode: %v", gotMulti)
		}
		if gotMulti["202"] == nil {
			t.Fatalf("alice lost colleague target 202 in multi-company mode: %v", gotMulti)
		}
		bobMulti := targetNums(bob.do("GET", "/api/voicemail/forward-targets", nil).want(t, 200, "bob multi-company"))
		if bobMulti["201"] != nil || bobMulti["202"] != nil || bobMulti["650"] != nil {
			t.Fatalf("bob saw Support targets in multi-company mode: %v", bobMulti)
		}
		if bobMulti["301"] == nil || bobMulti["660"] == nil {
			t.Fatalf("bob missing own Sales targets in multi-company mode: %v", bobMulti)
		}
	})
}
