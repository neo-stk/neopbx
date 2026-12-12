package console

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A fax answer's retryable says whether Send again goes through for the
// request (#1576): for each reader and each state of the sender, the
// member of GET /api/faxes/{id} and of the list matches what
// POST /api/faxes/{id}/retry then does. The sender with an extension may
// send again, and so may fax.edit; once the sender lost the extension or
// the account, nobody may, though the fax and its box are unchanged.
func TestAFaxSaysWhetherSendAgainGoesThrough(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		b := s.login("ben", "ben-password", "192.0.2.81")
		id := b.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()).want(t, 201, "send").data()["id"].(string)

		// What a reader is told, and what the route does: a fax that went
		// again is stopped once more for the next reader
		check := func(name string, c *client, want bool) {
			t.Helper()
			one := c.do("GET", "/api/faxes/"+id, nil).want(t, 200, name+" reads the fax").data()
			inList := false
			for _, it := range c.do("GET", "/api/faxes", nil).want(t, 200, name+"'s faxes").items() {
				if f := it.(map[string]any); f["id"] == id {
					inList = f["retryable"] == true
				}
			}
			a := c.do("POST", "/api/faxes/"+id+"/retry", nil)
			went := a.status == 200
			if went {
				owner.do("POST", "/api/faxes/"+id+"/cancel", nil).want(t, 200, "stop it again")
			}
			if one["retryable"] != want || inList != want || went != want {
				t.Errorf("%s: retryable %v, in the list %v, the route let it through %v (%d %s); want %v",
					name, one["retryable"], inList, went, a.status, a.raw, want)
			}
		}

		// Queued: nothing to send again
		check("ben, queued", b, false)
		b.do("POST", "/api/faxes/"+id+"/cancel", nil).want(t, 200, "cancel")
		check("ben", b, true)
		check("the owner (fax.edit)", owner, true)

		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ""}).want(t, 200, "ben loses his extension")
		check("ben without an extension", b, false)
		check("the owner, ben without an extension", owner, false)

		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ben}).want(t, 200, "ben has it again")
		check("the owner, ben with it again", owner, true)
		owner.do("POST", "/api/users/"+ben+"/disable", nil).want(t, 200, "ben leaves")
		check("the owner, ben gone", owner, false)
	})
}

// retryable and POST /api/faxes/{id}/retry never disagree (#1576): every
// reader (the built-in roles of two departments, tokens with and without
// fax.send, read-only tokens, a person without an extension, an admin
// signed in as a person) reads faxes in every state, sent by a sender who
// is active, disabled, without an extension, moved to another department
// or deleted, and the member of the fax, of the list and the route answer
// the same. A fax a reader does not see answers 404 to both.
func TestRetryableAgreesWithTheRouteForEveryReader(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		media := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": media, "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		owner := w.owner
		main := defaultDepartment(t, owner)
		s.addUser(owner, "mia", w.sales, "manager")
		rita := s.addUser(owner, "rita", w.sales, "receptionist")
		paul := s.addUser(owner, "paul", w.sales, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "403", "name": "Rita", "account_id": rita, "department_id": w.sales}).want(t, 201, "rita's extension")

		// The senders, in the states the check knows
		senders := map[string]string{"paul (no extension)": paul}
		for i, name := range []string{"sam", "dora", "mo", "del"} {
			id := s.addUser(owner, name, w.sales, "receptionist")
			owner.do("POST", "/api/extensions", map[string]any{"number": fmt.Sprint(410 + i), "name": name, "account_id": id, "department_id": w.sales}).want(t, 201, name+"'s extension")
			senders[name] = id
		}
		owner.do("POST", "/api/users/"+senders["dora"]+"/disable", nil).want(t, 200, "dora leaves")
		owner.do("PUT", "/api/departments/"+main+"/members/"+senders["mo"], map[string]any{"role": "receptionist"}).want(t, 200, "mo to the head office")
		owner.do("DELETE", "/api/departments/"+w.sales+"/members/"+senders["mo"], nil).want(t, 200, "mo out of sales")
		owner.do("GET", "/api/fax/boxes", nil).want(t, 200, "make the boxes")
		senders["tina (own box)"] = w.tinaID

		// Faxes of the sales box and of tina's own, with their pages on disk
		var tinaBox int64
		if err := db.QueryRow(t.Context(), `SELECT id FROM fax_boxes WHERE kind = 'user' AND account_id = ?`, w.tinaID).Scan(&tinaBox); err != nil {
			t.Fatalf("tina's box: %v", err)
		}
		type state struct{ direction, status, reason string }
		states := []state{{"out", "queued", ""}, {"out", "sending", ""}, {"out", "sent", ""}, {"out", "failed", "line_dropped"},
			{"out", "failed", "number_refused"}, {"out", "failed", "maybe_sent"}, {"out", "failed", "sender_left"}, {"out", "cancelled", ""}, {"in", "received", ""}}
		type probe struct {
			id   string
			what string
			st   state
		}
		var probes []probe
		n := 0
		add := func(box, sender, what string, st state) {
			n++
			token := fmt.Sprintf("%032x", n)
			if err := os.MkdirAll(filepath.Join(media, "fax", token), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(media, "fax", token, "fax.tif"), []byte("II*\x00"), 0o640); err != nil {
				t.Fatal(err)
			}
			var by any
			if sender != "" {
				by = sender
			}
			id, err := db.Insert(t.Context(), `INSERT INTO faxes (box_id, department_id, direction, status, error, remote_number, file, sent_by, created_at)
				SELECT id, department_id, ?, ?, ?, '03023125950', ?, ?, ? FROM fax_boxes WHERE id = ?`,
				st.direction, st.status, st.reason, token, by, store.TimeValue(time.Now()), box)
			if err != nil {
				t.Fatal(err)
			}
			probes = append(probes, probe{fmt.Sprint(id), what + " " + st.status + " " + st.reason, st})
		}
		for _, st := range states {
			for name, id := range senders {
				if name == "tina (own box)" {
					add(fmt.Sprint(tinaBox), id, "tina's box, by tina,", st)
					continue
				}
				add(w.salesBox, id, "sales box, by "+name+",", st)
			}
			add(w.salesBox, "", "sales box, by a deleted account,", st)
		}
		owner.do("DELETE", "/api/users/"+senders["del"], nil).want(t, 200, "del is deleted")

		clients := map[string]*client{
			"owner": owner, "ben": w.ben, "tina": w.tina, "vera": w.vera,
			"mia":         s.login("mia", "mia-password", "192.0.2.231"),
			"rita":        s.login("rita", "rita-password", "192.0.2.232"),
			"paul":        s.login("paul", "paul-password", "192.0.2.233"),
			"vera-token":  w.token(t, w.vera, "192.0.2.234", map[string]any{"name": "reader", "permissions": []string{"fax.view"}}),
			"owner-token": w.token(t, owner, "192.0.2.235", map[string]any{"name": "sender", "permissions": []string{"fax.send"}}),
			"owner-look":  w.token(t, owner, "192.0.2.238", map[string]any{"name": "look", "read_only": true, "permissions": []string{"fax.view", "fax.send", "fax.edit"}}),
			"owner-ro":    w.token(t, owner, "192.0.2.239", map[string]any{"name": "look all", "read_only": true, "full": true}),
		}
		as := s.login("olivia", ownerPassword, "192.0.2.236")
		as.stepUp(ownerPassword)
		as.do("POST", "/api/impersonation/start", map[string]string{"user_id": w.tinaID, "reason": "help with a fax"}).want(t, 200, "sign in as tina")
		clients["as-tina"] = as

		yes := 0
		for name, c := range clients {
			listed := map[string]any{}
			for _, it := range c.do("GET", "/api/faxes?limit=500", nil).want(t, 200, name+"'s faxes").items() {
				f := it.(map[string]any)
				listed[f["id"].(string)] = f["retryable"]
			}
			for _, p := range probes {
				one := c.do("GET", "/api/faxes/"+p.id, nil)
				a := c.do("POST", "/api/faxes/"+p.id+"/retry", nil)
				if one.status == 404 {
					if a.status != 404 {
						t.Errorf("%s, %s: unseen, but retry answers %d", name, p.what, a.status)
					}
					continue
				}
				member := one.data()["retryable"]
				went := a.status == 200
				if went {
					yes++
					// Back as it was for the next reader
					if _, err := db.Exec(t.Context(), `UPDATE faxes SET status = ?, error = ? WHERE id = ?`, p.st.status, p.st.reason, p.id); err != nil {
						t.Fatal(err)
					}
				}
				if member != went || listed[p.id] != member {
					t.Errorf("%s, %s: retryable %v, in the list %v, the route %v (%d %s)", name, p.what, member, listed[p.id], went, a.status, a.raw)
				}
			}
		}
		// Some went through, so the comparison compared something
		if yes == 0 {
			t.Fatal("no Send again went through for anyone")
		}
	})
}
