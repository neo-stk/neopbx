package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestPersonalVoicemailFollowsTheAccount(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				srv := newServer(t, db, nil)
				owner := srv.setup()
				sales := srv.department(owner, "Sales")
				support := srv.department(owner, "Support")
				if mode == "companies" {
					owner.do("PATCH", "/api/departments/"+sales, map[string]any{"number_range_start": "200", "number_range_end": "299"}).want(t, 200, "sales range")
					owner.do("PATCH", "/api/departments/"+support, map[string]any{"number_range_start": "300", "number_range_end": "399"}).want(t, 200, "support range")
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				benID := srv.addUser(owner, "ben", sales, "user")
				kimID := srv.addUser(owner, "kim", sales, "user")
				adaID := srv.addUser(owner, "ada", support, "user")
				addExtension := func(number, dept, account string) string {
					t.Helper()
					return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": number, "department_id": dept, "account_id": account}).want(t, 201, "extension").data()["id"].(string)
				}
				ext := addExtension("201", sales, benID)
				addExtension("301", support, adaID)
				ben := srv.login("ben", "ben-password", "192.0.2.181")
				kim := srv.login("kim", "kim-password", "192.0.2.182")
				ada := srv.login("ada", "ada-password", "192.0.2.183")
				mine := func(person *client) map[string]any {
					t.Helper()
					items := person.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "personal voicemail").items()
					if len(items) != 1 || items[0].(map[string]any)["own"] != true {
						t.Fatalf("expected one personal box, got %v", items)
					}
					return items[0].(map[string]any)
				}
				box := mine(ben)["id"].(string)
				message := leaveMessage(t, srv, box, "+493023125017")
				if _, err := db.Exec(t.Context(), `UPDATE voicemail_messages SET transcript = 'Sales invoice' WHERE id = ?`, message); err != nil {
					t.Fatal(err)
				}
				other := leaveMessage(t, srv, mine(ada)["id"].(string), "+493023125018")
				owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": kimID}).want(t, 200, "assign to Kim")
				for _, person := range []*client{kim, ada} {
					if got := person.do("GET", "/api/voicemail/messages/"+message+"/audio", nil); got.status != 404 {
						t.Fatalf("private audio: got %d, want 404", got.status)
					}
					person.do("DELETE", "/api/voicemail/messages/"+message, nil).want(t, 404, "private message")
				}
				ada.do("GET", "/api/voicemail/messages/"+other, nil).want(t, 200, "Support's message")
				ben.do("GET", "/api/voicemail/messages/"+other, nil).want(t, 404, "Sales cannot read Support")
				if got := mine(kim); got["id"] == box || got["extension_id"] != ext || got["total_messages"] != float64(0) {
					t.Fatalf("new owner's box: %v", got)
				}
				if got := mine(ben); got["id"] != box || got["extension_id"] != nil || got["total_messages"] != float64(1) {
					t.Fatalf("previous owner's box: %v", got)
				}
				ben.do("GET", "/api/voicemail/boxes/"+box+"/messages", nil).want(t, 200, "messages without an extension")
				ben.do("GET", "/api/voicemail/messages/"+message+"/audio", nil).want(t, 200, "audio without an extension")
				for person, want := range map[*client]int{ben: 1, kim: 0, ada: 0} {
					hits := person.do("GET", "/api/speech/search?q=invoice&source=voicemail", nil).want(t, 200, "voicemail search").items()
					if len(hits) != want {
						t.Fatalf("transcript search returned %d hits, want %d", len(hits), want)
					}
				}
				newExt := addExtension("202", sales, benID)
				if got := mine(ben); got["id"] != box || got["extension_id"] != newExt || got["total_messages"] != float64(1) {
					t.Fatalf("box on another extension: %v", got)
				}
			})
		})
	}
}
