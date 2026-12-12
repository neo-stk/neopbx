package console

import (
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// A fax's live events reach who may see the fax over HTTP and nobody else:
// who reads its box, fax.edit in its department, and fax.view there for a
// department's or a shared box but never a person's own (decision P107).
// Two departments, a person and a manager in each, and a front desk in
// Support with fax.view and fax.send.
func TestFaxEventsReachOnlyWhoMaySeeTheFax(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := ls.setup()
		owner.stepUp(ownerPassword)
		support := ls.department(owner, "Support")
		sales := ls.department(owner, "Sales")
		miraID := ls.addUser(owner, "mira", support, "user")
		ls.addUser(owner, "noah", sales, "user")
		ls.addUser(owner, "supmgr", support, "manager")
		ls.addUser(owner, "salemgr", sales, "manager")
		ls.addUser(owner, "front", support, "receptionist")
		miraExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Mira", "department_id": support, "account_id": miraID}).
			want(t, 201, "mira's extension").data()["id"].(string)
		miraBox := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Mira's fax", "kind": "user", "extension_id": miraExt, "department_id": support}).
			want(t, 201, "mira's box").data()["id"].(string)
		salesBox := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Sales fax", "kind": "department", "department_id": sales, "number": "888"}).
			want(t, 201, "sales box").data()["id"].(string)

		mira := ls.login("mira", "mira-password", "192.0.2.31")
		names := []string{"mira", "noah", "supmgr", "salemgr", "front"}
		socks := map[string]*sock{}
		for i, n := range names {
			c := mira
			if n != "mira" {
				c = ls.login(n, n+"-password", fmt.Sprintf("192.0.2.%d", 32+i))
			}
			socks[n], _ = ls.dial(c)
		}
		deadline := time.Now().Add(5 * time.Second)
		for ls.srv.Sockets().Count() < len(names) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)

		about := func(box string) func(map[string]any) bool {
			return func(ev map[string]any) bool {
				f, _ := ev["fax"].(map[string]any)
				return ev["type"] == live.TypeFax && f != nil && f["box_id"] == box
			}
		}
		check := func(what, box string, want map[string]bool) {
			t.Helper()
			for _, n := range names {
				ev := waitLiveEvent(t, socks[n], map[bool]time.Duration{true: 3 * time.Second, false: 700 * time.Millisecond}[want[n]], about(box))
				if (ev != nil) != want[n] {
					t.Errorf("%s: %s got the event: %v, want %v", what, n, ev != nil, want[n])
				}
				if ev != nil {
					if f := ev["fax"].(map[string]any); f["stage"] == "" || f["status"] == "" {
						t.Errorf("%s: %s got %v", what, n, f)
					}
				}
			}
		}
		// Mira sends from her own box: she and Support's manager (fax.edit)
		// see it, the front desk does not.
		mira.sendFax(map[string]string{"box_id": miraBox, "number": "03023125950"}, faxPNG()).want(t, 201, "send")
		check("a fax from Mira's box", miraBox, map[string]bool{"mira": true, "supmgr": true})
		// To the Sales box: its department's people and manager see it
		// arrive, Mira does not read that box.
		mira.sendFax(map[string]string{"box_id": miraBox, "number": "888"}, faxPNG()).want(t, 201, "internal")
		check("a fax into the Sales box", salesBox, map[string]bool{"noah": true, "salemgr": true})
		// Into Support's own box: the front desk sees that one.
		supportBox := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Support fax", "kind": "department", "department_id": support, "number": "889"}).
			want(t, 201, "support box").data()["id"].(string)
		mira.sendFax(map[string]string{"box_id": miraBox, "number": "889"}, faxPNG()).want(t, 201, "to support")
		check("a fax into the Support box", supportBox, map[string]bool{"mira": true, "supmgr": true, "front": true})
	})
}
