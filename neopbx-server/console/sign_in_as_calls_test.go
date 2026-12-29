package console

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// While an admin is signed in as somebody, no call is placed for that person,
// whichever route leads there. Emergency numbers stay possible.
func TestSignedInAsSomebodyNoCallIsPlaced(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		mara := s.addUser(owner, "mara", main, "manager")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Mara", "account_id": mara}).want(t, 201, "extension")
		ben := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ben"}).want(t, 201, "extension").data()["id"].(string)
		room := owner.do("POST", "/api/conference-rooms", map[string]any{"number": "810", "name": "Standup"}).want(t, 201, "room").data()["id"].(string)
		person := s.login("mara", "mara-password", "192.0.2.31")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": mara, "reason": "Ticket 42"}).want(t, 200, "start")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"

		// Every route about calls and rooms that is asked to do something is
		// closed, unless it stands here with what it does instead
		open := map[string]string{
			"POST /api/calls/{id}/hangup":                        "ends a call",
			"POST /api/calls/{id}/hold":                          "of a call that is up",
			"POST /api/calls/{id}/resume":                        "of a call that is up",
			"POST /api/calls/{id}/merge":                         "joins two calls that are up",
			"POST /api/calls/{id}/add/cancel":                    "stops ringing somebody",
			"POST /api/calls/{id}/fax":                           "of a call that is up",
			"POST /api/calls/{id}/park":                          "of a call that is up",
			"POST /api/calls/{id}/dtmf":                          "of a call that is up",
			"POST /api/calls/{id}/recording":                     "of a call that is up",
			"POST /api/calls/{id}/door/open":                     "of a call that is up",
			"POST /api/route-points/{id}/calls/{call_id}/route":  "a caller who is there already",
			"POST /api/route-points/{id}/calls/{call_id}/reject": "a caller who is there already",
			"POST /api/conference-rooms/{id}/lock":               "of the room",
			"POST /api/conference-rooms/{id}/mute":               "of the room",
			"POST /api/conference-rooms/{id}/end":                "of the room",
			"POST /api/conference-rooms/{id}/recording":          "of the room",
		}
		about := regexp.MustCompile(`^/api/(calls|me/calls|clicktocall/call|conference-rooms/\{id\}|park-slots/\{id\}|route-points/\{id\}/calls)(/|$)|/(dial-out|join-by-phone|call-me|record)$`)
		var closed []string
		for _, rt := range s.srv.Deps().Router.Routes() {
			name := rt.Method + " " + rt.Path
			if rt.Method != http.MethodPost || !about.MatchString(rt.Path) || open[name] != "" {
				continue
			}
			closed = append(closed, name)
			path := strings.NewReplacer("{id}", room, "{link}", "abc-defg-hij", "{call_id}", "c1", "{kind}", "busy").Replace(rt.Path)
			if a := owner.do(rt.Method, path, map[string]any{"number": "03023125100"}); a.status != http.StatusForbidden || a.code() != "not_while_impersonating" {
				t.Errorf("%s answers %d %s", name, a.status, a.raw)
			}
		}
		for _, name := range []string{"POST /api/calls", "POST /api/calls/pickup", "POST /api/calls/{id}/transfer", "POST /api/calls/{id}/add",
			"POST /api/calls/{id}/divert", "POST /api/calls/{id}/monitor", "POST /api/clicktocall/call", "POST /api/park-slots/{id}/retrieve",
			"POST /api/conference-rooms/{id}/participants", "POST /api/meetings/{id}/dial-out", "POST /api/meetings/{id}/join-by-phone",
			"POST /api/meet/{link}/dial-out", "POST /api/call-flows/{id}/call-me", "POST /api/voicemail/boxes/{id}/greetings/{kind}/record"} {
			if !slices.Contains(closed, name) {
				t.Errorf("%s was not asked", name)
			}
		}
		// A number of the person's own extension and one of a colleague's
		for _, b := range []map[string]any{{"number": "202"}, {"number": "03023125100"}, {"number": "201", "extension_id": ben}} {
			if a := owner.do("POST", "/api/calls", b); a.code() != "not_while_impersonating" || !strings.Contains(a.errText(), "make or take calls") {
				t.Errorf("a call %v: %d %s", b, a.status, a.raw)
			}
		}
		// Nor does a room call somebody later for the person
		list := map[string]any{"call_list": []map[string]any{{"extension_id": ben}}}
		if a := owner.do("PATCH", "/api/conference-rooms/"+room, list); a.status != 403 || a.code() != "not_while_impersonating" {
			t.Errorf("a room's call list: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/conference-rooms/"+room, map[string]any{"name": "Daily"}).want(t, 200, "another setting of the room")

		// Without a phone system the calls that are let through end there
		for _, x := range []struct {
			what string
			c    *client
			path string
			body map[string]any
		}{
			{"signed in as the person, 112", owner, "/api/calls", map[string]any{"number": "112"}},
			{"signed in as the person, 112 for a colleague", owner, "/api/calls", map[string]any{"number": "112", "extension_id": ben}},
			{"signed in as the person, 112 by click to call", owner, "/api/clicktocall/call", map[string]any{"number": "112"}},
			{"the person", person, "/api/calls", map[string]any{"number": "202"}},
			{"the person by click to call", person, "/api/clicktocall/call", map[string]any{"number": "202"}},
		} {
			if a := x.c.do("POST", x.path, x.body); a.code() != "asterisk_off" {
				t.Errorf("%s: %d %s", x.what, a.status, a.raw)
			}
		}
		for _, path := range []string{"/api/calls/c1/transfer", "/api/calls/c1/divert"} {
			if a := owner.do("POST", path, map[string]any{"number": "112"}); a.code() == "not_while_impersonating" {
				t.Errorf("112 at %s: %d %s", path, a.status, a.raw)
			}
		}
	})
}
