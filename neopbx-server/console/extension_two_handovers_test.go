package console

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// An extension that changes hands twice (#2098): Ada, then Ben, then Kim,
// and Ada gets another one. Everyone keeps the calls, the recordings, the
// voicemail, the faxes and the customer chats of the time it was theirs,
// wherever the server lists or opens them, and sees nothing of the others.
// Whoever has call.view in the department sees them all.
func TestAnExtensionThatChangesHandsTwiceKeepsEachPersonsOwn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		srv := newServer(t, db, nil)
		owner := srv.setup()
		sales := srv.department(owner, "Sales")
		accounts, people := map[string]string{}, map[string]*client{}
		for i, name := range []string{"ada", "ben", "kim"} {
			accounts[name] = srv.addUser(owner, name, sales, "user")
			people[name] = srv.login(name, name+"-password", []string{"192.0.2.181", "192.0.2.182", "192.0.2.183"}[i])
		}
		srv.addUser(owner, "mira", sales, "manager")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Desk", "department_id": sales, "account_id": accounts["ada"]}).
			want(t, 201, "201").data()["id"].(string)
		second := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Other desk", "department_id": sales}).
			want(t, 201, "202").data()["id"].(string)

		messages, chats, faxes := map[string]string{}, map[string]string{}, map[string]string{}
		// leave writes a call with a recording, a message in the box of
		// the person who has the extension, a fax in theirs, and a chat
		// they took
		leave := func(who, x string) {
			t.Helper()
			at := time.Now().UTC()
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				if err := calling.WriteCalls(ctx, tx, []engine.CallRecord{{ID: "call-" + who, Direction: engine.DirectionInbound, DepartmentID: sales,
					StartedAt: at, EndedAt: at.Add(time.Second), Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedByCaller,
					From: engine.Party{Number: "+493023125017"}, To: engine.Party{ExtensionID: x, Number: "201"}}}); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO recordings (id, call_id, department_id, reason, started_at, state, transcript, transcript_state, created_at)
					VALUES (?, ?, ?, 'always', ?, 'ready', 'the invoice', 'done', ?)`, "rec-"+who, "call-"+who, sales, store.TimeValue(at), store.TimeValue(at)); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `INSERT INTO recording_parties (recording_id, extension_id) VALUES (?, ?)`, "rec-"+who, x)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			box := people[who].do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, who+"'s box").items()
			if len(box) != 1 {
				t.Fatalf("%s has %d boxes", who, len(box))
			}
			messages[who] = leaveMessage(t, srv, box[0].(map[string]any)["id"].(string), "+493023125017")
			var faxBox any
			for _, b := range people[who].do("GET", "/api/fax/boxes", nil).want(t, 200, who+"'s fax boxes").items() {
				if b := b.(map[string]any); b["kind"] == "user" {
					faxBox = b["id"]
				}
			}
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				fax, err := tx.Insert(ctx, `INSERT INTO faxes (box_id, department_id, direction, status, created_at) VALUES (?, ?, 'in', 'received', ?)`,
					faxBox, sales, store.TimeValue(at))
				if err != nil {
					return err
				}
				faxes[who] = strconv.FormatInt(fax, 10)
				id, err := tx.Insert(ctx, `INSERT INTO chat_conversations (kind, department_id, title, channel, channel_address, state, assignee_id,
				destination_kind, destination_id, created_at, updated_at) VALUES ('external', ?, ?, 'web', '', 'active', ?, 'extension', ?, ?, ?)`,
					sales, who, accounts[who], x, store.TimeValue(at), store.TimeValue(at))
				chats[who] = strconv.FormatInt(id, 10)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(3 * time.Millisecond)
		}
		give := func(x, who string) {
			t.Helper()
			owner.do("PATCH", "/api/extensions/"+x, map[string]any{"account_id": accounts[who]}).want(t, 200, "to "+who)
			time.Sleep(3 * time.Millisecond)
		}
		leave("ada", ext)
		give(ext, "ben")
		leave("ben", ext)
		give(ext, "kim")
		leave("kim", ext)
		give(second, "ada")

		for who, c := range people {
			if a := c.do("GET", "/api/reports/calls_by_extension", nil); a.status != 403 {
				t.Errorf("%s reads a report: %d", who, a.status)
			}
			for _, list := range []struct{ path, key, want string }{
				{"/api/calls", "id", "call-" + who},
				{"/api/calls?own=true&extension_id=" + ext, "id", "call-" + who},
				{"/api/calls?recorded=true", "id", "call-" + who},
				{"/api/recordings", "id", "rec-" + who},
				{"/api/clicktocall/calls", "id", "call-" + who},
				{"/api/faxes", "id", faxes[who]},
				{"/api/speech/search?q=invoice&source=recording", "source_id", "rec-" + who},
			} {
				if who == "ben" && strings.HasPrefix(list.path, "/api/clicktocall/") {
					// Without an extension there is nothing to call with
					list.want = ""
				}
				got := []string{}
				for _, it := range c.do("GET", list.path, nil).want(t, 200, list.path).items() {
					got = append(got, it.(map[string]any)[list.key].(string))
				}
				if strings.Join(got, ",") != list.want {
					t.Errorf("%s reads %s: %v, want only %s", who, list.path, got, list.want)
				}
			}
			if x := c.do("GET", "/api/calls?own=true", nil).want(t, 200, "own calls").items(); len(x) != 1 || x[0].(map[string]any)["own_extension_id"] != ext {
				t.Errorf("%s's call does not name the extension it was theirs with: %v", who, x)
			}
			if a := c.do("GET", "/api/calls/export", nil).want(t, 200, "export"); strings.Count(string(a.raw), "call-") != 1 || !strings.Contains(string(a.raw), "call-"+who) {
				t.Errorf("%s exports: %s", who, a.raw)
			}
			for whose := range people {
				want := 404
				if whose == who {
					want = 200
				}
				for _, path := range []string{"/api/calls/call-" + whose, "/api/recordings/rec-" + whose, "/api/speech/recordings/rec-" + whose,
					"/api/voicemail/messages/" + messages[whose], "/api/faxes/" + faxes[whose], "/api/chat/conversations/" + chats[whose]} {
					if a := c.do("GET", path, nil); a.status != want {
						t.Errorf("%s opens %s's %s: %d, want %d", who, whose, path, a.status, want)
					}
				}
			}
		}

		manager := srv.login("mira", "mira-password", "192.0.2.184")
		if n := len(manager.do("GET", "/api/calls", nil).want(t, 200, "the department's calls").items()); n != 3 {
			t.Errorf("the manager sees %d calls of the department, want 3", n)
		}

		// Kim's one new call is missed, not the ones before
		if n := people["kim"].do("GET", "/api/me/missed-calls", nil).want(t, 200, "missed").data()["unseen"]; n != 1.0 {
			t.Errorf("Kim has %v missed calls, want 1", n)
		}
		// A call from the extension Ada had is one she got, not one she made
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return calling.WriteCalls(ctx, tx, []engine.CallRecord{{ID: "kim-to-ada", Direction: engine.DirectionInternal, DepartmentID: sales,
				StartedAt: time.Now().UTC(), From: engine.Party{ExtensionID: ext, Number: "201"}, To: engine.Party{ExtensionID: second, Number: "202"}}})
		}); err != nil {
			t.Fatal(err)
		}
		for who, want := range map[string]string{"ada": "incoming", "kim": "outgoing"} {
			last := people[who].do("GET", "/api/clicktocall/calls?limit=1", nil).want(t, 200, "last call").items()[0].(map[string]any)
			if last["id"] != "kim-to-ada" || last["direction"] != want {
				t.Errorf("%s's last call: %v, want %s", who, last, want)
			}
		}

		// Ada keeps her call when the extension is deleted
		owner.do("DELETE", "/api/extensions/"+ext, nil).want(t, 200, "delete 201")
		people["ada"].do("GET", "/api/calls/call-ada", nil).want(t, 200, "after the extension is gone")
		people["ben"].do("GET", "/api/calls/call-ada", nil).want(t, 404, "Ben still sees nothing of it")
	})
}

// In multi-company mode a person who went to another company no longer
// reads what they did in the one before.
func TestAPersonKeepsNoCallsOfACompanyTheyLeft(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		srv := newServer(t, db, nil)
		owner := srv.setup()
		sales, support := srv.department(owner, "Sales"), srv.department(owner, "Support")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
		id := srv.addUser(owner, "ada", sales, "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ada", "department_id": sales, "account_id": id}).
			want(t, 201, "201").data()["id"].(string)
		at := time.Now().UTC()
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return calling.WriteCalls(ctx, tx, []engine.CallRecord{{ID: "old", Direction: engine.DirectionInternal, DepartmentID: sales, StartedAt: at,
				From: engine.Party{ExtensionID: ext}}})
		}); err != nil {
			t.Fatal(err)
		}
		ada := srv.login("ada", "ada-password", "192.0.2.181")
		ada.do("GET", "/api/calls/old", nil).want(t, 200, "in her company")
		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ""}).want(t, 200, "let go")
		ada.do("GET", "/api/calls/old", nil).want(t, 200, "without the extension")
		if _, err := db.Exec(ctx, `UPDATE memberships SET department_id = ? WHERE account_id = ?`, support, id); err != nil {
			t.Fatal(err)
		}
		if a := ada.do("GET", "/api/calls/old", nil); a.status != 404 {
			t.Errorf("a call of the company she left: %d, want 404", a.status)
		}
	})
}
