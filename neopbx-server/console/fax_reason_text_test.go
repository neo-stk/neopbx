package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A fax with a reason says it in words too, in the reader's language, so
// the command line can show what the console shows (#1558).
func TestAFaxSaysItsReasonInWords(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension")
		b := s.login("ben", "ben-password", "192.0.2.82")
		id := b.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()).want(t, 201, "send").data()["id"].(string)
		if got := b.do("GET", "/api/faxes/"+id, nil).want(t, 200, "a queued fax").data(); got["error_text"] != nil {
			t.Errorf("a fax without a reason has a text: %v", got["error_text"])
		}
		if _, err := db.Exec(t.Context(), `UPDATE faxes SET status = 'failed', error = 'maybe_sent' WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		reason := func(c *client) (string, string) {
			one := c.do("GET", "/api/faxes/"+id, nil).want(t, 200, "the fax").data()
			inList := ""
			for _, it := range c.do("GET", "/api/faxes", nil).want(t, 200, "the faxes").items() {
				if f := it.(map[string]any); f["id"] == id {
					inList, _ = f["error_text"].(string)
				}
			}
			text, _ := one["error_text"].(string)
			return text, inList
		}
		one, inList := reason(b)
		if !strings.HasPrefix(one, "The server restarted during this fax") || inList != one {
			t.Errorf("the reason in English: %q, in the list %q", one, inList)
		}
		// A reason with the page it happened at names that page
		if _, err := db.Exec(t.Context(), `UPDATE faxes SET error = 'line_dropped', pages_done = 2 WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		if one, _ := reason(b); one != "The line dropped at page 3." {
			t.Errorf("the reason with a page: %q", one)
		}
		if _, err := db.Exec(t.Context(), `UPDATE faxes SET error = 'maybe_sent', pages_done = 0 WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		b.do("PATCH", "/api/me", map[string]any{"language": "de"}).want(t, 200, "German")
		if one, _ := reason(b); !strings.HasPrefix(one, "Der Server wurde während dieses Faxes neu gestartet") {
			t.Errorf("the reason in German: %q", one)
		}
	})
}
