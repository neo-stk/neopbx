package console

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A line's status names the other lines at its provider in multi-company
// mode, and to a reader only those they may see (#2761).
func TestALineNamesTheOtherLinesAtItsProviderTheReaderSees(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
		line := func(name, host, dept string) string {
			id := owner.do("POST", "/api/trunks", map[string]any{"name": name, "template_id": "generic", "transport": "udp",
				"settings": map[string]any{"mode": "address", "host": host}}).want(t, 201, name).data()["id"].(string)
			owner.do("PUT", "/api/trunks/"+id+"/departments", map[string]any{"departments": []map[string]any{{"department_id": dept}}}).want(t, 200, "departments")
			return id
		}
		own, other := line("Sales line", "192.0.2.10", sales), line("Support line", "192.0.2.10", support)
		line("Elsewhere", "192.0.2.11", sales)
		mates := func(c *client, id string) []any {
			t.Helper()
			return c.do("GET", "/api/trunks/"+id+"/status", nil).want(t, 200, "status").data()["same_provider"].([]any)
		}
		if got := mates(owner, own); len(got) != 0 {
			t.Errorf("without multi-company mode: %v", got)
		}
		if err := db.InTx(context.Background(), func(tx *store.Tx) error { return access.SetMultiCompany(context.Background(), tx, true) }); err != nil {
			t.Fatal(err)
		}
		s.srv.Deps().Calling.Directory().Invalidate()
		got := mates(owner, own)
		if len(got) != 1 || got[0].(map[string]any)["trunk_id"] != other || got[0].(map[string]any)["name"] != "Support line" || got[0].(map[string]any)["agrees"] != true {
			t.Errorf("the owner sees %v", got)
		}
		s.addUser(owner, "mira", sales, "manager")
		if got := mates(s.login("mira", "mira-password", "192.0.2.21"), own); len(got) != 0 {
			t.Errorf("a manager of another company sees %v", got)
		}
	})
}

// Admin home says when the recordings of voicemail are not in their folder
// (#2763).
func TestTheHomePageSaysWhenTheVoicemailFilesAreAway(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		away := func() map[string]any {
			t.Helper()
			return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["files_away"]
		}
		if item := away(); item != nil {
			t.Fatalf("a new server: %v", item)
		}
		box := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "690", "name": "Support"}).want(t, 201, "box").data()["id"]
		if _, err := db.Exec(t.Context(), `INSERT INTO voicemail_messages (box_id, caller_number, received_at, duration_ms, size_bytes, file)
			VALUES (?, '+493023125417', ?, 3000, 10, 'voicemail/messages/a.wav')`, box, store.TimeValue(s.clock.Now())); err != nil {
			t.Fatal(err)
		}
		item := away()
		if item == nil || item["severity"] != "critical" || item["details"].(map[string]any)["folder"] != "voicemail/messages" {
			t.Errorf("without the file: %v", item)
		}
	})
}
