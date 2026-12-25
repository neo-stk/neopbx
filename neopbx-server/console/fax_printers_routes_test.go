package console

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp/ipptest"
)

// Only who changes the fax settings says where the server sends a fax: a
// department's manager picks a printer by its name for a box and sees no
// address. Who reads a fax prints it, a read-only token does not. A printer
// that stands still shows on Admin home and on the fax.
func TestPrintersAreSetUpInTheSettingsAndPickedByName(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		p := ipptest.New(t, false)
		s.addUser(w.owner, "mia", w.sales, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.241")
		mia.stepUp("mia-password")
		body := map[string]any{"address": p.Address(), "name": "Office"}
		for name, c := range map[string]*client{"a manager": mia, "a user": w.ben} {
			if a := c.do("POST", "/api/fax/printers", body); a.status != 403 {
				t.Errorf("%s added a printer: %d %s", name, a.status, a.raw)
			}
		}
		if p.Asked != nil {
			t.Error("the server spoke to an address somebody without the right chose")
		}
		id := w.owner.do("POST", "/api/fax/printers", body).want(t, 201, "a printer").data()["id"].(string)
		for _, bad := range []struct{ address, code string }{{"169.254.169.254", "fax_printer_address_invalid"}, {"127.0.0.1:1", "fax_printer_unreachable"}} {
			if a := w.owner.do("POST", "/api/fax/printers", map[string]any{"address": bad.address}); a.status != 422 || a.code() != bad.code {
				t.Errorf("%s: %d %s", bad.address, a.status, a.raw)
			}
		}

		list := mia.do("GET", "/api/fax/printers", nil).want(t, 200, "the manager's choice")
		if got := list.items(); len(got) != 1 || got[0].(map[string]any)["name"] != "Office" || strings.Contains(string(list.raw), p.Address()) {
			t.Errorf("the manager sees %s", list.raw)
		}
		if a := w.ben.do("GET", "/api/fax/printers", nil); a.status != 403 {
			t.Errorf("a user lists printers: %d", a.status)
		}
		for _, path := range []string{"/api/fax/printers/" + id, "/api/fax/printers/found"} {
			if a := mia.do("GET", path, nil); a.status != 403 {
				t.Errorf("a manager reads %s: %d", path, a.status)
			}
		}
		if a := w.tina.do("POST", "/api/faxes/"+w.salesFax+"/print", nil); a.status != 409 || a.code() != "fax_no_printer" {
			t.Errorf("without a printer: %d %s", a.status, a.raw)
		}
		box := mia.do("PATCH", "/api/fax/boxes/"+w.salesBox, map[string]any{"printer_id": id}).want(t, 200, "a printer for the box").data()
		if box["printer_name"] != "Office" || box["allowed"].(map[string]any)["print"] != true {
			t.Errorf("the box is %v", box)
		}

		p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"media-empty"} })
		if a := w.ben.do("POST", "/api/faxes/"+w.salesFax+"/print", nil); a.status != 404 {
			t.Errorf("somebody who does not read the fax printed it: %d", a.status)
		}
		look := w.token(t, w.owner, "192.0.2.242", map[string]any{"name": "look", "read_only": true, "full": true})
		if a := look.do("POST", "/api/faxes/"+w.salesFax+"/print", nil); a.status != 403 {
			t.Errorf("a read-only token printed: %d", a.status)
		}
		w.tina.do("POST", "/api/faxes/"+w.salesFax+"/print", nil).want(t, 200, "print")
		state := func(want string) map[string]any {
			t.Helper()
			var got map[string]any
			for range 100 {
				if _, err := s.srv.Deps().Fax.PrintOnce(t.Context()); err != nil {
					t.Fatal(err)
				}
				got, _ = w.tina.do("GET", "/api/faxes/"+w.salesFax, nil).want(t, 200, "the fax").data()["print"].(map[string]any)
				if got["state"].(string)+" "+got["reason"].(string) == want {
					return got
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Fatalf("the print is %v, want %s", got, want)
			return nil
		}
		if got := state("waiting no_paper"); got["reason_text"] != "The printer is out of paper." || got["printer_name"] != "Office" {
			t.Errorf("the fax says %v", got)
		}
		if _, err := db.Exec(t.Context(), `UPDATE fax_printers SET problem_since = ?`, store.TimeValue(s.clock.Now().Add(-5*time.Minute))); err != nil {
			t.Fatal(err)
		}
		home := func() map[string]any {
			for _, it := range w.owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()["attention"].([]any) {
				if item := it.(map[string]any); item["kind"] == "fax_printer_stopped" {
					return item
				}
			}
			return nil
		}
		if item := home(); item == nil || item["count"].(float64) != 1 || item["details"].(map[string]any)["reason"] != "no_paper" {
			t.Errorf("home says %v", item)
		}

		p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 3, nil })
		if got := w.owner.do("POST", "/api/fax/printers/"+id+"/test", nil).want(t, 200, "a test page").data(); got["printed"] != true || got["paper"] != "A4" {
			t.Errorf("the test page: %v", got)
		}
		state("printing ")
		if home() != nil {
			t.Error("home still names the printer")
		}

		w.owner.do("DELETE", "/api/fax/printers/"+id, nil).want(t, 200, "delete it")
		if got := mia.do("GET", "/api/fax/boxes/"+w.salesBox, nil).want(t, 200, "the box").data(); got["printer_id"] != nil {
			t.Errorf("the box still has %v", got["printer_id"])
		}
		log := string(w.owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"fax_printer.created", "fax_printer.tested", "fax_printer.deleted", "fax.print_requested"} {
			if !strings.Contains(log, `"`+action+`"`) {
				t.Errorf("the audit log misses %s", action)
			}
		}
	})
}

// A computer that got a fax and never came back: who reads the fax prints it on
// another printer, once there is one, and Admin home leads there. The computer's printers outlive the account that offered them.
func TestAComputerWithAFaxThatNeverComesBack(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		miaID := s.addUser(w.owner, "mia", w.sales, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.241")
		mia.stepUp("mia-password")
		const computer = "/api/fax/computers/0123456789abcdef0123456789abcdef"
		report := func(held ...string) map[string]any {
			t.Helper()
			return mia.do("PUT", computer, map[string]any{"name": "Front desk", "printers": []map[string]any{{"name": "hp", "label": "Upstairs", "model": ""}},
				"jobs": []any{}, "held": append([]string{}, held...)}).want(t, 200, "report").data()
		}
		report()
		p := ipptest.New(t, false)
		office := ""
		addOffice := func() {
			t.Helper()
			office = w.owner.do("POST", "/api/fax/printers", map[string]any{"address": p.Address(), "name": "Office"}).want(t, 201, "a printer").data()["id"].(string)
		}
		upstairs := ""
		for _, it := range mia.do("GET", "/api/fax/printers", nil).want(t, 200, "printers").items() {
			if x := it.(map[string]any); x["computer"] == "Front desk" {
				upstairs = x["id"].(string)
			}
		}
		mia.do("PATCH", "/api/fax/boxes/"+w.salesBox, map[string]any{"printer_id": upstairs}).want(t, 200, "the box's printer")
		w.tina.do("POST", "/api/faxes/"+w.salesFax+"/print", nil).want(t, 200, "print")
		job := report()["jobs"].([]any)[0].(map[string]any)["id"].(string)
		if _, err := db.Exec(t.Context(), `UPDATE fax_printers SET seen_at = ? WHERE computer_id <> ''`, store.TimeValue(s.clock.Now().Add(-25*time.Hour))); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(t.Context(), `UPDATE fax_prints SET next_at = ?`, store.TimeValue(s.clock.Now().Add(-time.Second))); err != nil {
			t.Fatal(err)
		}
		read := func(c *client) map[string]any {
			t.Helper()
			return c.do("GET", "/api/faxes/"+w.salesFax, nil).want(t, 200, "the fax").data()["print"].(map[string]any)
		}
		for range 100 {
			if _, err := s.srv.Deps().Fax.PrintOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if read(w.tina)["reason"] == "computer_gone" {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if got := read(w.tina); got["reason"] != "computer_gone" || got["elsewhere"] != nil {
			t.Errorf("with no other printer the fax says %v", got)
		}
		addOffice()
		look := w.token(t, w.owner, "192.0.2.242", map[string]any{"name": "look", "read_only": true, "full": true})
		for name, c := range map[string]*client{"who edits the box": mia, "who only reads it": w.tina} {
			if got := read(c); got["elsewhere"] != true {
				t.Errorf("%s sees %v", name, got)
			}
		}
		if got := read(look); got["elsewhere"] != nil {
			t.Errorf("a read-only token is offered %v", got)
		}
		// The one that has the fax is not among the others, nor is another one of
		// its computer, which has no problem noted
		if _, err := db.Exec(t.Context(), `INSERT INTO fax_printers (name, department_id, host, port, path, computer_id, computer_name, system_name, account_id, seen_at, created_at, updated_at)
			SELECT 'Hall', department_id, '', 0, '', computer_id, computer_name, 'hall', account_id, seen_at, created_at, updated_at FROM fax_printers WHERE name = 'Upstairs'`); err != nil {
			t.Fatal(err)
		}
		if got := w.tina.do("GET", "/api/faxes/"+w.salesFax+"/printers", nil).want(t, 200, "the others").items(); len(got) != 1 || got[0].(map[string]any)["name"] != "Office" {
			t.Errorf("the other printers are %v", got)
		}
		if _, err := db.Exec(t.Context(), `UPDATE fax_printers SET problem_since = ? WHERE problem <> ''`, store.TimeValue(s.clock.Now().Add(-5*time.Minute))); err != nil {
			t.Fatal(err)
		}
		home := func(kind string) map[string]any {
			for _, it := range w.owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()["attention"].([]any) {
				if item := it.(map[string]any); item["kind"] == kind {
					return item
				}
			}
			return nil
		}
		if item := home("fax_printer_stopped"); item == nil || item["href"] != "/supervisor/calls/faxes?fax="+w.salesFax {
			t.Errorf("home says %v", item)
		}

		body := map[string]any{"printer_id": office}
		if a := w.ben.do("POST", "/api/faxes/"+w.salesFax+"/print", body); a.status != 404 {
			t.Errorf("who does not read it picked a printer: %d %s", a.status, a.raw)
		}
		if a := mia.do("POST", "/api/faxes/"+w.salesFax+"/print", map[string]any{"printer_id": "999999"}); a.status != 404 {
			t.Errorf("no such printer: %d %s", a.status, a.raw)
		}
		if got := w.tina.do("POST", "/api/faxes/"+w.salesFax+"/print", body).want(t, 200, "elsewhere").data()["print"].(map[string]any); got["printer_name"] != "Office" {
			t.Errorf("the print is %v", got)
		}
		if got := report(job); len(got["drop"].([]any)) != 1 || len(got["jobs"].([]any)) != 0 {
			t.Errorf("back again: %v", got)
		}

		w.owner.do("DELETE", "/api/users/"+miaID, nil).want(t, 200, "delete the account")
		if got := w.owner.do("GET", "/api/fax/boxes/"+w.salesBox, nil).want(t, 200, "the box").data(); got["printer_id"] != upstairs {
			t.Errorf("the box prints on %v", got["printer_id"])
		}
		if item := home("fax_printer_left"); item == nil || item["count"].(float64) != 1 || item["details"].(map[string]any)["computer"] != "Front desk" || item["href"] != "/supervisor/calls/faxes?tab=boxes&edit="+w.salesBox {
			t.Errorf("home says %v", item)
		}
		if log := string(w.owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit").raw); !strings.Contains(log, `"fax_printer.computer_left"`) {
			t.Error("the audit log does not say so")
		}
	})
}

// Who asked for a print is in the audit log and with the print, also when it
// only moves one that waits: a fax the box prints by itself and one somebody
// else asked for. A token prints as it sends faxes, with fax.send. A person
// prints 20 faxes in five minutes, and one that is on its way already is none.
func TestWhoAsksForAPrint(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		ids := map[string]string{}
		for _, name := range []string{"Upstairs", "Office"} {
			addPrinter(t, db, name, nil)
			var id int64
			if err := db.QueryRow(t.Context(), `SELECT id FROM fax_printers WHERE name = ?`, name).Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids[name] = strconv.FormatInt(id, 10)
		}
		w.owner.do("PATCH", "/api/fax/boxes/"+w.salesBox, map[string]any{"printer_id": ids["Upstairs"]}).want(t, 200, "the box's printer")
		// Nothing runs the printers here, so every print waits
		w.ben.sendFax(map[string]string{"box_id": w.benBox, "number": "888"}, faxPNG()).want(t, 201, "a fax the box prints by itself")
		auto := ""
		for _, it := range w.tina.do("GET", "/api/faxes?direction=in&box_id="+w.salesBox, nil).want(t, 200, "inbox").items() {
			if f := it.(map[string]any); f["id"] != w.salesFax {
				auto = f["id"].(string)
			}
		}
		// asked is the newest entry and who the print says asked last
		asked := func(fax string) string {
			t.Helper()
			var who, details string
			var last sql.NullString
			if err := db.QueryRow(t.Context(), `SELECT a.username, l.details FROM audit_log l JOIN accounts a ON a.id = l.actor_id
				WHERE l.action = 'fax.print_requested' AND l.target_id = ? ORDER BY l.id DESC LIMIT 1`, fax).Scan(&who, &details); err != nil {
				t.Fatalf("no entry for the print of fax %s: %v", fax, err)
			}
			if err := db.QueryRow(t.Context(), `SELECT a.username FROM fax_prints p LEFT JOIN accounts a ON a.id = p.requested_by WHERE p.fax_id = ? ORDER BY p.id DESC LIMIT 1`, fax).Scan(&last); err != nil {
				t.Fatal(err)
			}
			var d map[string]any
			_ = json.Unmarshal([]byte(details), &d)
			return fmt.Sprint(who, " ", last.String, " ", d["printer_before"], " ", d["printer"])
		}
		to := func(c *client, fax, printer string) answer {
			if printer == "" {
				return c.do("POST", "/api/faxes/"+fax+"/print", nil)
			}
			return c.do("POST", "/api/faxes/"+fax+"/print", map[string]any{"printer_id": ids[printer]})
		}
		to(w.vera, auto, "Office").want(t, 200, "move what the box prints by itself")
		if got := asked(auto); got != "vera vera Upstairs Office" {
			t.Errorf("a print of the box's own that moved: %s", got)
		}
		to(w.tina, w.salesFax, "").want(t, 200, "print")
		if got := asked(w.salesFax); got != "tina tina <nil> Upstairs" {
			t.Errorf("a print: %s", got)
		}
		to(w.vera, w.salesFax, "Office").want(t, 200, "move what tina asked for")
		if got := asked(w.salesFax); got != "vera vera Upstairs Office" {
			t.Errorf("tina's print that vera moved: %s", got)
		}

		views := w.token(t, w.owner, "192.0.2.243", map[string]any{"name": "views", "permissions": []string{"fax.view"}})
		sends := w.token(t, w.owner, "192.0.2.244", map[string]any{"name": "sends", "permissions": []string{"fax.view", "fax.send"}})
		for name, tc := range map[string]struct {
			c      *client
			prints bool
		}{"a token that views": {views, false}, "a token that sends": {sends, true}, "a person who views": {w.vera, true}} {
			box := tc.c.do("GET", "/api/fax/boxes/"+w.salesBox, nil).want(t, 200, "the box").data()["allowed"].(map[string]any)
			if box["print"] != tc.prints || box["pick_printer"] != tc.prints {
				t.Errorf("%s: allowed %v", name, box)
			}
			for _, printer := range []string{"", "Office", "Upstairs"} {
				if a := to(tc.c, w.salesFax, printer); a.status != map[bool]int{true: 200, false: 403}[tc.prints] {
					t.Errorf("%s prints on %q: %d %s", name, printer, a.status, a.raw)
				}
			}
		}

		// Tina asked for one so far
		to(w.tina, w.salesFax, "Office").want(t, 200, "print")
		for range 5 {
			to(w.tina, w.salesFax, "Office").want(t, 200, "it waits there already")
		}
		for i := range 18 {
			to(w.tina, w.salesFax, []string{"Upstairs", "Office"}[i%2]).want(t, 200, "print")
		}
		if a := to(w.tina, w.salesFax, "Upstairs"); a.status != 429 || a.code() != "fax_print_rate_limited" || a.header.Get("Retry-After") == "" {
			t.Errorf("the 21st: %d %s", a.status, a.raw)
		}
		to(w.vera, w.salesFax, "Upstairs").want(t, 200, "somebody else's")
		s.clock.Add(5*time.Minute + time.Second)
		to(w.tina, w.salesFax, "Office").want(t, 200, "five minutes later")
	})
}
