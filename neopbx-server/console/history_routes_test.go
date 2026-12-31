package console

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// GET /api/me/history puts one's own calls, voicemail, faxes and chats with
// somebody into one list, and shows nothing the person's own lists leave
// out: not a colleague's calls, boxes or conversations, and not that a
// caller who hid their number is who the number belongs to.
func TestTheHistoryWithSomebodyHoldsOnlyOnesOwn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := owner.do("POST", "/api/departments", map[string]any{"name": "Sales"}).want(t, 201, "department").data()["id"].(string)
		person := func(user, number, dept string) (account, ext string, c *client) {
			account = s.addUser(owner, user, dept, "user")
			ext = owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": user, "account_id": account,
				"department_id": dept}).want(t, 201, "extension "+user).data()["id"].(string)
			return account, ext, s.login(user, user+"-password", "192.0.2.1")
		}
		_, anaExt, ana := person("ana", "201", main)
		beaAccount, beaExt, bea := person("bea", "202", main)
		_, caiExt, _ := person("cai", "203", sales)
		const kohl = "+493023125418"
		now := time.Now().UTC().Truncate(time.Second)
		at := func(minutes int) any { return store.TimeValue(now.Add(-time.Duration(minutes) * time.Minute)) }
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := db.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		call := func(id, from, fromExt, to, toExt string, anonymous, answered bool, minutes int) {
			t.Helper()
			var ans any
			if answered {
				ans = at(minutes)
			}
			direction := "inbound"
			if fromExt != "" {
				direction = "outbound"
			}
			anon := 0
			if anonymous {
				anon = 1
			}
			exec(`INSERT INTO calls (id, department_id, direction, from_number, from_extension_id, to_number, to_extension_id, anonymous,
				outcome, started_at, ended_at, answered_at, talk_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'answered', ?, ?, ?, 185000)`,
				id, main, direction, from, fromExt, to, toExt, anon, at(minutes), at(minutes-1), ans)
		}
		call("to-ana", kohl, "", "201", anaExt, false, false, 10)
		call("from-ana", "201", anaExt, kohl, "", false, true, 50)
		call("hidden", kohl, "", "201", anaExt, true, true, 20)
		call("to-bea", kohl, "", "202", beaExt, false, true, 30)
		call("other-company", "203", caiExt, "201", anaExt, false, true, 45)
		call("inside", "202", beaExt, "201", anaExt, false, true, 40)
		box := func(account string) (id int64) {
			t.Helper()
			if err := db.QueryRow(ctx, `SELECT id FROM voicemail_boxes WHERE account_id = ?`, account).Scan(&id); err != nil {
				t.Fatal(err)
			}
			return id
		}
		for _, c := range []*client{ana, bea} {
			c.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "boxes")
		}
		message := func(box int64, call string, minutes int) {
			t.Helper()
			exec(`INSERT INTO voicemail_messages (box_id, call_id, caller_number, caller_name, received_at, duration_ms, size_bytes, file)
				VALUES (?, ?, ?, '', ?, 24000, 10, ?)`, box, call, kohl, at(minutes), call+".wav")
		}
		anaAccount := ana.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		message(box(anaAccount), "to-ana", 9)
		message(box(beaAccount), "to-bea", 29)
		chat := ana.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": beaAccount}).data()["id"].(string)
		bea.do("POST", "/api/chat/conversations/"+chat+"/messages", map[string]any{"body": "At my desk until five"}).want(t, 201, "message")
		exec(`UPDATE chat_messages SET created_at = ?`, at(5))

		list := func(c *client, query string) []string {
			t.Helper()
			var out []string
			a := c.do("GET", "/api/me/history?"+query, nil).want(t, 200, query)
			for _, it := range a.items() {
				e := it.(map[string]any)
				id := e["id"]
				if e["kind"] != "call" {
					id = ""
				}
				out = append(out, fmt.Sprintf("%v %v %v %v", e["kind"], id, e["direction"], e["failed"]))
			}
			return out
		}
		check := func(what string, got []string, want ...string) {
			t.Helper()
			if !slices.Equal(got, want) {
				t.Errorf("%s: %q, want %q", what, got, want)
			}
		}
		// The number as people write it, the newest first; neither the hidden caller nor bea's call and message
		check("ana with the family", list(ana, "number=030+23125+418"),
			"voicemail  in false", "call to-ana in true", "call from-ana out false")
		check("a page of it", list(ana, "number=030+23125+418&limit=1&offset=1"), "call to-ana in true")
		check("bea with the family", list(bea, "number=%2B493023125418"), "voicemail  in false", "call to-bea in false")
		check("ana with bea", list(ana, "extension_id="+beaExt), "message  in false", "call inside in false")
		check("bea with ana", list(bea, "extension_id="+anaExt), "message  out false", "call inside out false")
		// A colleague ana does not see in the directory is nobody, for every kind
		check("ana with cai", list(ana, "extension_id="+caiExt))
		for _, bad := range []string{"", "number=", "extension_id=x", "number=1,2,3,4,5,6,7,8,9,10,11"} {
			ana.do("GET", "/api/me/history?"+bad, nil).want(t, 400, "refused: "+bad)
		}
	})
}

// History stops at maxHistoryDepth (1000): pages at or past the reported total
// return no items past it, even when several kinds together hold more.
func TestHistoryDoesNotReturnItemsPastReportedTotal(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		anaAccount := s.addUser(owner, "ana", main, "user")
		anaExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "ana", "account_id": anaAccount,
			"department_id": main}).want(t, 201, "extension").data()["id"].(string)
		ana := s.login("ana", "ana-password", "192.0.2.2")
		ana.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "boxes")
		var box int64
		if err := db.QueryRow(ctx, `SELECT id FROM voicemail_boxes WHERE account_id = ?`, anaAccount).Scan(&box); err != nil {
			t.Fatal(err)
		}
		const remote = "+493023125418"
		base := time.Now().UTC().Truncate(time.Second)
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			for i := range 600 {
				at := store.TimeValue(base.Add(-time.Duration(i*2) * time.Second))
				if _, err := tx.Exec(ctx, `INSERT INTO calls (id, department_id, direction, from_number, to_number, to_extension_id,
					outcome, started_at, ended_at, answered_at, talk_ms) VALUES (?, ?, 'inbound', ?, '201', ?, 'answered', ?, ?, ?, 1000)`,
					fmt.Sprintf("call-%04d", i), main, remote, anaExt, at, at, at); err != nil {
					return err
				}
			}
			for i := range 500 {
				at := store.TimeValue(base.Add(-time.Duration(i*2+1) * time.Second))
				if _, err := tx.Exec(ctx, `INSERT INTO voicemail_messages (box_id, call_id, caller_number, caller_name, received_at, duration_ms, size_bytes, file)
					VALUES (?, ?, ?, '', ?, 5000, 10, ?)`, box, fmt.Sprintf("vm-%04d", i), remote, at, fmt.Sprintf("vm-%04d.wav", i)); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		edge := ana.do("GET", "/api/me/history?number=%2B493023125418&limit=20&offset=990", nil).want(t, 200, "edge")
		if total := edge.data()["total"].(float64); total != 1000 || len(edge.items()) != 10 {
			t.Errorf("offset 990: total=%v items=%d, want total=1000 items=10", total, len(edge.items()))
		}
		past := ana.do("GET", "/api/me/history?number=%2B493023125418&limit=20&offset=1000", nil).want(t, 200, "past")
		if total := past.data()["total"].(float64); total != 1000 || len(past.items()) != 0 {
			t.Errorf("offset 1000: total=%v items=%d, want total=1000 items=0", total, len(past.items()))
		}
	})
}
