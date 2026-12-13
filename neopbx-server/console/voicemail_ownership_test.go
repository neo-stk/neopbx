package console

import (
	"bytes"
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
				target := mine(kim)["id"].(string)
				targets := ben.do("GET", "/api/voicemail/forward-targets", nil).want(t, 200, "forward targets").items()
				if len(targets) != 1 || targets[0].(map[string]any)["id"] != target {
					t.Errorf("detached owner's targets: %v", targets)
				}
				ben.do("GET", "/api/voicemail/boxes/"+box+"/messages", nil).want(t, 200, "messages without an extension")
				ben.do("GET", "/api/voicemail/messages/"+message+"/audio", nil).want(t, 200, "audio without an extension")
				for person, want := range map[*client]int{ben: 1, kim: 0, ada: 0} {
					hits := person.do("GET", "/api/speech/search?q=invoice&source=voicemail", nil).want(t, 200, "voicemail search").items()
					if len(hits) != want {
						t.Fatalf("transcript search returned %d hits, want %d", len(hits), want)
					}
				}
				srv.addUser(owner, "salesadmin", sales, "manager")
				srv.addUser(owner, "supportadmin", support, "manager")
				salesAdmin := srv.login("salesadmin", "salesadmin-password", "192.0.2.184")
				supportAdmin := srv.login("supportadmin", "supportadmin-password", "192.0.2.185")
				checkDetachedVoicemail(t, supportAdmin, box, message, target, false)
				checkDetachedVoicemail(t, salesAdmin, box, message, target, true)
				message = leaveMessage(t, srv, box, "+493023125019")
				t.Run("forward targets from a specific box", func(t *testing.T) {
					const directory = "/api/voicemail/forward-targets"
					const from = directory + "?source_box_id="
					if got := owner.do("GET", directory, nil).want(t, 200, "all targets").items(); len(got) != 2 {
						t.Fatalf("directory without a source: %v", got)
					}
					want := 2
					if mode == "companies" {
						want = 1
					}
					page := owner.do("GET", from+box, nil).want(t, 200, "system administrator's targets")
					if len(page.items()) != want || page.data()["total"] != float64(want) || page.items()[0].(map[string]any)["id"] != target {
						t.Fatalf("targets for the detached box: %v, want %d starting with Kim", page.data(), want)
					}
					for _, item := range page.items() {
						owner.do("POST", "/api/voicemail/messages/"+message+"/forward", map[string]any{"box_id": item.(map[string]any)["id"]}).want(t, 201, "forward to each offered target")
					}
					attached := owner.do("GET", from+target+"&limit=1", nil).want(t, 200, "attached source")
					if attached.data()["total"] != float64(want-1) || len(attached.items()) != want-1 || want == 2 && attached.items()[0].(map[string]any)["number"] != "301" {
						t.Fatalf("source not excluded before pagination: %v", attached.data())
					}
					for _, person := range []*client{ben, salesAdmin} {
						got := person.do("GET", from+box, nil).want(t, 200, "Sales targets").items()
						if len(got) != 1 || got[0].(map[string]any)["id"] != target {
							t.Fatalf("Sales targets: %v", got)
						}
					}
					for _, id := range []string{box, "999999999", "", "bad"} {
						if got := supportAdmin.do("GET", from+id, nil).want(t, 404, "unknown source").code(); got != "voicemail_box_not_found" {
							t.Errorf("source %q: %s", id, got)
						}
					}
				})
				ben.do("POST", "/api/voicemail/messages/"+message+"/forward", map[string]any{"box_id": target}).want(t, 201, "owner forwards")
				newExt := addExtension("202", sales, benID)
				if got := mine(ben); got["id"] != box || got["extension_id"] != newExt || got["total_messages"] != float64(1) {
					t.Fatalf("box on another extension: %v", got)
				}
			})
		})
	}
}

func checkDetachedVoicemail(t *testing.T, admin *client, box, message, target string, allowed bool) {
	t.Helper()
	found := false
	for _, item := range admin.do("GET", "/api/voicemail/boxes", nil).want(t, 200, "admin boxes").items() {
		found = found || item.(map[string]any)["id"] == box
	}
	if found != allowed {
		t.Errorf("box listed: %v, want %v", found, allowed)
	}
	status, created, matches := 404, 404, 0
	if allowed {
		status, created, matches = 200, 201, 1
	}
	if got := admin.do("GET", "/api/speech/search?q=invoice&source=voicemail", nil).want(t, 200, "search").items(); len(got) != matches {
		t.Errorf("transcript search returned %d hits, want %d", len(got), matches)
	}
	path := "/api/voicemail/messages/" + message
	admin.do("GET", "/api/voicemail/boxes/"+box+"/messages", nil).want(t, status, "admin lists messages")
	transcript := admin.do("GET", "/api/speech/voicemail/"+message, nil).want(t, status, "admin transcript")
	if allowed && transcript.data()["text"] != "Sales invoice" {
		t.Fatal("wrong transcript")
	}
	full := admin.do("GET", path+"/audio", nil)
	if full.status != status || allowed && !bytes.Equal(full.raw, voicemailTone(3)) {
		t.Fatalf("download: %d, want %d", full.status, status)
	}
	admin.headers["Range"] = "bytes=100-199"
	part := admin.do("GET", path+"/audio", nil)
	delete(admin.headers, "Range")
	if allowed && (part.status != 206 || !bytes.Equal(part.raw, full.raw[100:200])) || !allowed && part.status != 404 {
		t.Fatalf("playback: %d, allowed %v", part.status, allowed)
	}
	admin.do("POST", path+"/forward", map[string]any{"box_id": target}).want(t, created, "admin forwards")
	admin.do("DELETE", path, nil).want(t, status, "admin deletes")
}
