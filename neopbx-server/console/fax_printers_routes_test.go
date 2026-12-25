package console

import (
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
