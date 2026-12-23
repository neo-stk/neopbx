package console

import (
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// GET /api/me/conference-rooms lists the rooms a person's extension
// moderates, of whatever department, without a permission; in
// multi-company mode none of another company, whatever row still links
// them. It says nothing about a room's PINs or its other people (#940).
func TestMyConferenceRoomsAreTheOnesIModerate(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		room := func(number, dept string, moderators ...string) string {
			id := w.owner.do("POST", "/api/conference-rooms", map[string]any{"number": number, "name": "Room " + number, "department_id": dept,
				"participant_pin": "582946", "moderator_pin": "710384"}).want(t, 201, "room "+number).data()["id"].(string)
			for _, ext := range moderators {
				w.exec(`INSERT INTO conference_moderators (room_id, extension_id) VALUES (?, ?)`, id, ext)
			}
			return id
		}
		mine := room("800", w.a, w.anaExt)
		both := room("801", w.a, w.anaExt, w.beaExt, w.carlExt)
		theirs := room("802", w.b, w.anaExt, w.carlExt)
		room("803", w.a)
		want := func(when string, c *client, ids ...string) string {
			t.Helper()
			a := c.do("GET", "/api/me/conference-rooms", nil).want(t, 200, when)
			if got := itemIDs(a); !slices.Equal(got, ids) {
				t.Errorf("%s: rooms %v, want %v", when, got, ids)
			}
			return string(a.raw)
		}
		raw := want("ana in company A", w.ana, mine, both)
		want("bea in company A", w.bea, both)
		want("carl in company B", w.carl, theirs)
		for _, secret := range []string{"pin", "moderator", "582946", "710384"} {
			if strings.Contains(raw, secret) {
				t.Errorf("the list says %q: %s", secret, raw)
			}
		}
		if a := w.ana.do("GET", "/api/conference-rooms", nil); a.status != 403 {
			t.Errorf("a plain user lists every room: %d", a.status)
		}

		// One company with departments: a moderator reaches a room of another.
		w.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": false}).want(t, 200, "multi-company mode off")
		want("ana across departments", w.ana, mine, both, theirs)
		if a := w.owner.do("GET", "/api/me/conference-rooms", nil); a.status != 404 || a.code() != "extension_not_found" {
			t.Errorf("without an extension: %d %s", a.status, a.raw)
		}
	})
}
