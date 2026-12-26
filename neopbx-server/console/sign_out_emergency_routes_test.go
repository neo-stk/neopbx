package console

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A sign-out during an emergency call signs the person out for every request
// and in every tab at once; only what the call's phone socket needs is still
// answered, and the session is gone with the call (#2598).
func TestASignOutDuringAnEmergencyCallLeavesTheSessionToThatCall(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		onCall := true
		s.srv.Auth().SetOnEmergency(func(_ context.Context, p *authn.Principal) (string, bool) { return "7", onCall && p.Session != nil })
		rows := func() (all, ending int) {
			t.Helper()
			if err := db.QueryRow(context.Background(), `SELECT COUNT(*), COUNT(ending_at) FROM sessions`).Scan(&all, &ending); err != nil {
				t.Fatal(err)
			}
			return all, ending
		}
		// The page of the call keeps the token it has
		page := owner.token()
		post := func(path string) answer { return owner.send("POST", path, nil, page) }
		post("/api/auth/logout").want(t, 200, "sign out during the call")
		if all, ending := rows(); all != 1 || ending != 1 {
			t.Fatalf("%d sessions, %d ending", all, ending)
		}
		for _, req := range [][2]string{{"GET", "/api/auth/verify"}, {"GET", "/api/auth/me"}, {"GET", "/api/extensions"}, {"POST", "/api/auth/logout-everywhere"},
			{"GET", "/api/webcaller/credentials"}, {"GET", "/api/media/ice-servers"}, {"POST", "/api/app/sip-credentials"}} {
			if a := owner.send(req[0], req[1], nil, page); a.status < 400 || req[0] == "GET" && a.status != 401 && a.status != 404 && a.status != 405 {
				t.Errorf("%s %s answers %d", req[0], req[1], a.status)
			}
		}
		// The sign-in page opens in another tab: it leaves the call's page
		// the token it has
		if tok := owner.token(); tok != page {
			t.Error("another tab replaced the token of the call's page")
		}
		// The call's phone asks for its credentials: no 401, though this
		// account has no extension to give any for
		if a := post("/api/webcaller/credentials"); a.status != 409 {
			t.Errorf("the phone socket's credentials answer %d", a.status)
		}
		// Nobody sees it as a sign-in any more
		if own, err := s.srv.Auth().Sessions().List(context.Background(), 1); err != nil || len(own) != 0 {
			t.Errorf("the account's sessions: %+v %v", own, err)
		}
		if _, n, err := s.srv.Auth().Sessions().ListActive(context.Background(), "1 = 1", nil, 10, 0); err != nil || n != 0 {
			t.Errorf("%d active sessions (%v)", n, err)
		}
		// Again during the call: nothing changes
		post("/api/auth/logout").want(t, 200, "sign out twice")
		if all, ending := rows(); all != 1 || ending != 1 {
			t.Fatalf("after a second sign-out: %d sessions, %d ending", all, ending)
		}
		onCall = false
		post("/api/auth/logout").want(t, 200, "sign out after the call")
		if all, _ := rows(); all != 0 {
			t.Fatalf("after the call: %d sessions", all)
		}
		if tok := owner.token(); tok == page {
			t.Error("the token of the ended session still counts")
		}
		var said int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'auth.signed_out'`).Scan(&said); err != nil || said != 1 {
			t.Errorf("%d sign-outs in the audit log (%v)", said, err)
		}
	})
}
