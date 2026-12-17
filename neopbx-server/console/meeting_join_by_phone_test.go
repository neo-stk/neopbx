package console

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings/fakesfu"
)

// Join by phone (#939): the meeting calls only the signed-in person's own
// extension, for its invitees and for those who may see it; nobody else,
// no token that does not act for the person, and no one without an
// extension.
func TestMeetingJoinByPhoneCallsOnlyTheInviteesOwnExtension(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		sfu := fakesfu.New()
		t.Cleanup(sfu.Close)
		dialer := new(meetingDialer)
		srv := newServerWith(t, db, nil, func(opts *Options) {
			svc, err := meetings.New(meetings.Options{DB: db, Secret: opts.Secret, Settings: meetings.Settings{On: true, DialIn: true, SIPPort: sfu.SIPPort()}})
			if err != nil {
				t.Fatal(err)
			}
			svc.SetSFU(&meetings.SFU{URL: sfu.URL, Key: fakesfu.Key, Secret: fakesfu.Secret})
			svc.SetDialer(dialer, func(ctx context.Context, account int64) (string, error) {
				ext, found, err := calling.ExtensionOfAccount(ctx, db, account)
				if !found {
					return "", err
				}
				return strconvID(ext.ID), nil
			})
			opts.Meetings = svc
		})
		users := clientsForExtension(t, db, srv, false)
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'uma@fernhill.example' WHERE username = 'uma'`); err != nil {
			t.Fatal(err)
		}
		start := time.Now().Add(time.Hour).UTC().Truncate(time.Minute)
		created := users.person.do("POST", "/api/meetings", map[string]any{"kind": "scheduled", "title": "Supplier review", "lobby": true,
			"starts_at": start.Format(time.RFC3339), "ends_at": start.Add(time.Hour).Format(time.RFC3339),
			"invitees": []map[string]any{{"email": "uma@fernhill.example", "name": "Uma"}}}).want(t, 201, "meeting").data()
		path := "/api/meetings/" + created["id"].(string) + "/join-by-phone"
		hidden := users.other.do("POST", "/api/meetings", map[string]any{"title": "Main only"}).want(t, 201, "other meeting").data()

		refused := func(label string, caller *client, p string, status int, code string) {
			t.Helper()
			if reply := caller.do("POST", p, map[string]any{}); reply.status != status || reply.code() != code {
				t.Errorf("%s: %d %s, want %d %s", label, reply.status, reply.code(), status, code)
			}
		}
		refused("not invited, may not see", users.delegate, "/api/meetings/"+hidden["id"].(string)+"/join-by-phone", 404, "meeting_not_found")
		refused("a token that does not act for the person", users.scoped, path, 403, "meeting_dial_out_refused")
		refused("no extension", users.unassigned, path, 403, "meeting_dial_out_refused")
		if len(dialer.rings) != 0 {
			t.Fatalf("a refused join rang %v", dialer.rings)
		}

		if got := users.other.do("POST", path, map[string]any{}).want(t, 200, "invitee").data()["state"]; got != "ringing" {
			t.Errorf("state %v", got)
		}
		users.delegate.do("POST", path, map[string]any{}).want(t, 200, "department manager who may see it")
		users.person.do("POST", path, map[string]any{}).want(t, 200, "organiser")
		if want := []string{users.otherExtension, users.delegateExtension, users.extension}; !slices.Equal(dialer.rings, want) {
			t.Errorf("rang %v, want each caller's own extension %v", dialer.rings, want)
		}
		var audited int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'meeting.joined_by_phone'`).Scan(&audited); err != nil || audited != 3 {
			t.Errorf("audit entries %d, %v", audited, err)
		}

		// The invitee's list: the meeting, without who else it invites.
		list := users.other.do("GET", "/api/meetings?scope=invited", nil).want(t, 200, "invited list").data()
		items := list["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["id"] != created["id"] {
			t.Fatalf("invited list %v", items)
		}
		if inv := items[0].(map[string]any)["invitees"].([]any); len(inv) != 0 {
			t.Errorf("an invitee sees the invitees %v", inv)
		}
		if mine := users.other.do("GET", "/api/meetings", nil).want(t, 200, "own list").data()["items"].([]any); len(mine) != 1 {
			t.Errorf("own list %d, want only Main only", len(mine))
		}
	})
}
