package console

import (
	"context"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A mail about a new recording (EXT-26) goes to the person whose extension
// has it switched on and took part in the call. It names the call, holds no
// audio, and its link leads to the console, where nobody gets the recording
// without signing in and being allowed to see it.
func TestANewRecordingIsMailedToThePeopleWhoAskedForIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "address")
		main := defaultDepartment(t, owner)
		ids := map[string]string{}
		for number, name := range map[string]string{"201": "ben", "202": "mira"} {
			acc := s.addUser(owner, name, main, "user")
			setEmail(t, db, name, name+"@fernhill-it.example")
			ids[name] = owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "account_id": acc}).
				want(t, 201, name).data()["id"].(string)
		}
		s.deliver()
		ready := func(id string) []parsed {
			t.Helper()
			before := len(fake.Mails())
			s.srv.deps.Recording.Ready(context.Background(), id)
			s.deliver()
			var out []parsed
			for _, m := range fake.Mails()[before:] {
				out = append(out, readMail(t, m))
			}
			return out
		}
		addRecording(t, s, "00000000000000e1", main, ids["ben"], ids["mira"])
		if got := ready("00000000000000e1"); len(got) != 0 {
			t.Fatalf("mails while nobody asked for them: %v", got)
		}
		owner.do("PATCH", "/api/extensions/"+ids["ben"], map[string]any{"recording_mail": true}).want(t, 200, "on")
		got := ready("00000000000000e1")
		if len(got) != 1 || got[0].to != "ben@fernhill-it.example" {
			t.Fatalf("mails %+v", got)
		}
		m := got[0]
		if !strings.Contains(m.text, "+493023125001") || !strings.Contains(m.text, "0:01") {
			t.Errorf("the mail does not name the call: %s", m.text)
		}
		if strings.Contains(m.text+m.html, "/audio") || strings.Contains(m.text+m.html, "/download") {
			t.Errorf("the mail links to the audio: %s", m.text)
		}
		if !strings.Contains(m.text, "/phone/recordings?id=00000000000000e1") {
			t.Errorf("no link to the recording: %s", m.text)
		}
		if a := s.client("192.0.2.186").do("GET", "/api/recordings/00000000000000e1", nil); a.status != 401 {
			t.Errorf("the recording without a sign-in: %d", a.status)
		}

		// A recording Ben took no part in, and one from before he got the
		// extension
		addRecording(t, s, "00000000000000e2", main, ids["mira"])
		if got := ready("00000000000000e2"); len(got) != 0 {
			t.Errorf("a mail about a colleague's recording: %+v", got)
		}
		if _, err := db.Exec(context.Background(), `UPDATE extensions SET account_since = '2026-12-06T00:00:00.000Z' WHERE id = ?`, vmID(t, ids["ben"])); err != nil {
			t.Fatal(err)
		}
		if got := ready("00000000000000e1"); len(got) != 0 {
			t.Errorf("a mail about the previous person's recording: %+v", got)
		}
		if _, err := db.Exec(context.Background(), `UPDATE extensions SET account_since = NULL WHERE id = ?`, vmID(t, ids["ben"])); err != nil {
			t.Fatal(err)
		}
		// A help line's call is never recorded; were one, no mail names who
		// called (P86)
		if _, err := db.Exec(context.Background(), `UPDATE recordings SET direction = 'outbound', to_number = '+49116123' WHERE id = '00000000000000e1'`); err != nil {
			t.Fatal(err)
		}
		if got := ready("00000000000000e1"); len(got) != 0 {
			t.Errorf("a mail about a call to a help line: %+v", got)
		}
	})
}
