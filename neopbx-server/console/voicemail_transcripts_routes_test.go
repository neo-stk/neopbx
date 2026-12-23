package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Who may switch the transcripts of a mailbox (#2843): its owner only off,
// voicemail.edit in its department also back to the server's setting, and
// on with server.config and a password proved lately.
func TestVoicemailTranscriptsOfAMailbox(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", main, "manager")
		s.addUser(owner, "sam", sales, "manager")
		s.addUser(owner, "greta", main, "group_admin")
		greta := s.login("greta", "greta-password", "192.0.2.195")
		pia := s.addUser(owner, "pia", main, "user")
		gina, sam := s.login("gina", "gina-password", "192.0.2.191"), s.login("sam", "sam-password", "192.0.2.192")
		own := s.login("pia", "pia-password", "192.0.2.193")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Pia", "department_id": main, "account_id": pia}).want(t, 201, "extension").data()
		mine := own.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "own box").items()[0].(map[string]any)
		shared := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "600", "name": "Support", "department_id": main}).want(t, 201, "shared box").data()
		if mine["transcripts"] != "server" || shared["transcripts"] != "server" {
			t.Fatalf("new ones do not follow the server: %v, %v", mine["transcripts"], shared["transcripts"])
		}
		differ := func() any {
			return owner.do("GET", "/api/speech/settings", nil).want(t, 200, "settings").data()["voicemail_transcripts_differ"]
		}
		if differ() != false {
			t.Error("the settings page says some differ")
		}
		owner.stepUp(ownerPassword)
		patch := func(c *client, box map[string]any, v string) answer {
			return c.do("PATCH", "/api/voicemail/boxes/"+box["id"].(string), map[string]any{"transcripts": v})
		}
		refused := func(what string, a answer, status int, code string) {
			t.Helper()
			if a.status != status || a.code() != code {
				t.Errorf("%s: %d %s, want %d %s", what, a.status, a.raw, status, code)
			}
		}
		for _, box := range []map[string]any{mine, shared} {
			refused("a department's admin turns them on", patch(gina, box, "on"), 403, "voicemail_transcripts_on_denied")
			refused("another department's admin", patch(sam, box, "off"), 404, "voicemail_box_not_found")
			refused("an unknown value", patch(gina, box, "sometimes"), 400, "voicemail_transcripts_invalid")
			patch(gina, box, "off").want(t, 200, "off")
			patch(gina, box, "server").want(t, 200, "back to the server's setting")
			patch(owner, box, "on").want(t, 200, "on")
			// Another field and the value it has need nothing more
			gina.do("PATCH", "/api/voicemail/boxes/"+box["id"].(string), map[string]any{"play_caller_id": false}).want(t, 200, "another field")
			if got := patch(gina, box, "on").want(t, 200, "the value it has").data()["transcripts"]; got != "on" {
				t.Errorf("after another field it is %v", got)
			}
		}
		if differ() != true {
			t.Error("the settings page does not say that some differ")
		}
		if got := patch(own, mine, "off").want(t, 200, "the owner turns them off").data()["transcripts"]; got != "off" {
			t.Errorf("it is %v", got)
		}
		refused("the owner turns them on", patch(own, mine, "on"), 403, "voicemail_transcripts_own_denied")
		refused("the owner follows the server", patch(own, mine, "server"), 403, "voicemail_transcripts_own_denied")
		refused("a stranger's shared box", patch(own, shared, "off"), 404, "voicemail_box_not_found")
		// The extension names the same setting: its edit right is enough
		// there, without a right over the mailboxes
		path := "/api/extensions/" + ext["id"].(string)
		viaExtension := func(c *client, v string) answer {
			return c.do("PATCH", path, map[string]any{"voicemail_transcripts": v})
		}
		if got := viaExtension(greta, "server").want(t, 200, "via the extension").data()["voicemail_transcripts"]; got != "server" {
			t.Errorf("the extension has %v", got)
		}
		refused("on via the extension", viaExtension(greta, "on"), 403, "voicemail_transcripts_on_denied")
		refused("another department's admin via the extension", viaExtension(sam, "off"), 404, "extension_not_found")
		refused("an unknown value via the extension", viaExtension(greta, "sometimes"), 400, "voicemail_transcripts_invalid")
		several := map[string]any{"ids": []any{ext["id"]}, "voicemail_transcripts": "off"}
		greta.do("POST", "/api/extensions/bulk/update", several).want(t, 200, "several off")
		several["voicemail_transcripts"] = "on"
		refused("several on", greta.do("POST", "/api/extensions/bulk/update", several), 403, "voicemail_transcripts_on_denied")
		if got := own.do("GET", "/api/voicemail/boxes/"+mine["id"].(string), nil).want(t, 200, "box").data()["transcripts"]; got != "off" {
			t.Errorf("the mailbox has %v", got)
		}
		fields := map[string]any{"number": "202", "name": "Two", "department_id": main, "voicemail_transcripts": "on"}
		refused("a new extension with transcripts on", greta.do("POST", "/api/extensions", fields), 403, "voicemail_transcripts_on_denied")
		if got := owner.do("POST", "/api/extensions", fields).want(t, 201, "new").data()["voicemail_transcripts"]; got != "on" {
			t.Errorf("the new extension has %v", got)
		}
		fresh := s.login("olivia", ownerPassword, "192.0.2.194")
		refused("on without a step-up", patch(fresh, mine, "on"), 403, "step_up_required")
		var n int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'voicemail.box_updated'
			AND details LIKE '%"transcripts":"on"%' AND details LIKE '%"transcripts_before":"server"%'`).Scan(&n); err != nil || n != 2 {
			t.Errorf("%d audit entries name the switch, want 2 (%v)", n, err)
		}
	})
}

// On was set for the company an extension leaves: its mailbox stays there,
// and the one it gets in the new company follows the server (#2843).
func TestVoicemailTranscriptsStayWithTheCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
		other := s.department(owner, "Other company")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "N", "department_id": main}).want(t, 201, "extension").data()["id"].(string)
		box := func() (id, transcripts string) {
			t.Helper()
			if err := s.srv.deps.Voicemail.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(t.Context(), `SELECT id, transcripts FROM voicemail_boxes WHERE extension_id = ?`, ext).Scan(&id, &transcripts); err != nil {
				t.Fatal(err)
			}
			return id, transcripts
		}
		old, _ := box()
		owner.do("PATCH", "/api/voicemail/boxes/"+old, map[string]any{"transcripts": "on"}).want(t, 200, "on")
		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"department_id": other}).want(t, 200, "move")
		if id, transcripts := box(); id == old || transcripts != "server" {
			t.Errorf("in the new company it has mailbox %s with %s, before %s", id, transcripts, old)
		}
	})
}
