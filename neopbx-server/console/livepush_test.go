package console

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// liveServer is the console over a real listener with its jobs running,
// so the events socket and its push work as in the server.
type liveServer struct {
	*server
	url string
}

func newLiveServer(t *testing.T, db *store.DB, env ...map[string]string) *liveServer {
	t.Helper()
	old := livePushCheckEvery
	livePushCheckEvery = 50 * time.Millisecond
	t.Cleanup(func() { livePushCheckEvery = old })
	var settings map[string]string
	if len(env) > 0 {
		settings = env[0]
	}
	return serveLive(t, newServer(t, db, settings))
}

func serveLive(t *testing.T, s *server) *liveServer {
	t.Helper()
	ts := httptest.NewServer(s.srv)
	ctx, cancel := context.WithCancel(context.Background())
	s.srv.Deps().Jobs.Start(ctx)
	t.Cleanup(func() {
		cancel()
		s.srv.Sockets().Close(5 * time.Second)
		ts.Close()
		s.srv.Deps().Jobs.Stop()
	})
	return &liveServer{server: s, url: "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/console-events"}
}

// sock is an open events socket read by its own goroutine: a read
// with a deadline would close the connection.
type sock struct {
	conn   *websocket.Conn
	frames chan string
	// reason is the close reason, set before frames is closed.
	reason string
}

func (s *sock) close() {
	if s.conn != nil {
		_ = s.conn.Close(websocket.StatusNormalClosure, "bye")
	}
}

// dial opens the events socket with the client's cookies. status is the
// refusal's status when it was refused.
func (ls *liveServer) dial(c *client) (*sock, int) {
	ls.t.Helper()
	h := http.Header{}
	for _, ck := range c.cookies {
		h.Add("Cookie", ck.Name+"="+ck.Value)
	}
	return ls.dialWithHeaders(ls.url, h)
}

func (ls *liveServer) dialWithHeaders(url string, headers http.Header) (*sock, int) {
	ls.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		if res != nil {
			return nil, res.StatusCode
		}
		ls.t.Fatalf("dial: %v", err)
	}
	ls.t.Cleanup(func() { _ = conn.CloseNow() })
	s := &sock{conn: conn, frames: make(chan string, 1000)}
	go func() {
		defer close(s.frames)
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				var ce websocket.CloseError
				if errors.As(err, &ce) {
					s.reason = ce.Reason
				} else {
					s.reason = err.Error()
				}
				return
			}
			s.frames <- string(data)
		}
	}()
	return s, 0
}

// next returns the next frame, or "" when none comes within wait. closed
// is set when the socket was closed; reason is the close reason.
func next(t *testing.T, s *sock, wait time.Duration) (frame string, closed bool, reason string) {
	t.Helper()
	select {
	case f, ok := <-s.frames:
		if !ok {
			return "", true, s.reason
		}
		return f, false, ""
	case <-time.After(wait):
		return "", false, ""
	}
}

// waitClosed reads until the socket closes, failing after a generous
// deadline.
func waitClosed(t *testing.T, conn *sock, what string) string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if _, closed, reason := next(t, conn, time.Second); closed {
			return reason
		}
	}
	t.Fatalf("%s: the socket is still open", what)
	return ""
}

// publishCall puts a live call of a department on the bus.
func (ls *liveServer) publishCall(id string, department int64, extensions ...string) {
	ls.srv.Deps().Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{
		Type: live.TypeCallStarted, Call: &live.Call{ID: id, Ringing: []string{}},
		Audience: live.Audience{Permission: "call.view", Department: department, Extensions: extensions},
	}})
}

// receives publishes a call again and again until a frame names it,
// failing after a generous deadline: the socket joins the push a moment
// after its handshake.
func (ls *liveServer) receives(t *testing.T, conn *sock, id string, department int64) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		ls.publishCall(id, department)
		frame, closed, reason := next(t, conn, 300*time.Millisecond)
		if closed {
			t.Fatalf("the socket closed (%s) before the call %s came", reason, id)
		}
		if strings.Contains(frame, `"id":"`+id+`"`) {
			return
		}
	}
	t.Fatalf("the call %s did not come", id)
}

// none checks that no frame naming the call comes within a second.
func none(t *testing.T, conn *sock, id string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		frame, closed, _ := next(t, conn, 200*time.Millisecond)
		if closed {
			return
		}
		if strings.Contains(frame, `"id":"`+id+`"`) {
			t.Fatalf("the call %s came: %s", id, frame)
		}
	}
}

func TestConsoleEventsSocketRefusesWithoutASession(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		ls.setup()
		if _, status := ls.dial(ls.client("192.0.2.30")); status != http.StatusUnauthorized {
			t.Errorf("without a session: %d, want 401", status)
		}
	})
}

// #85: the socket honours the allow list when it opens and while it is
// open.
func TestConsoleEventsSocketFollowsTheAllowList(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		conn, status := ls.dial(owner)
		if conn == nil {
			t.Fatalf("socket refused with %d", status)
		}
		// The owner's browser is at 192.0.2.10; the socket comes from
		// 127.0.0.1, which the new list leaves out.
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"console_allow_from": []string{"192.0.2.0/24"}}).want(t, 200, "allow list")
		if reason := waitClosed(t, conn, "after the allow list changed"); reason != "session ended" {
			t.Errorf("close reason %q", reason)
		}
		if _, status := ls.dial(owner); status != http.StatusForbidden {
			t.Errorf("from outside the allow list: %d, want 403", status)
		}
	})
}

func TestConsoleEventsSocketTakesOnlyShortMessages(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		s, status := ls.dial(ls.setup())
		if s == nil {
			t.Fatalf("socket refused with %d", status)
		}
		say := func(msg string) {
			t.Helper()
			if err := s.conn.Write(t.Context(), websocket.MessageText, []byte(msg)); err != nil {
				t.Fatal(err)
			}
		}
		say(`{"type":"rest","on":true}`)
		if err := s.conn.Ping(t.Context()); err != nil {
			t.Fatalf("after a message it knows: %v", err)
		}
		say(`{"type":"rest","pad":"` + strings.Repeat("x", 300) + `"}`)
		waitClosed(t, s, "after a long message")
	})
}

func TestConsoleEventsSocketEndsWithTheSession(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		id := ls.addUser(owner, "mira", "", "user")
		mira := ls.login("mira", "mira-password", "192.0.2.21")
		conn, _ := ls.dial(mira)
		mira.do("POST", "/api/auth/logout", nil).want(t, 200, "logout")
		waitClosed(t, conn, "after the sign-out")

		mira = ls.login("mira", "mira-password", "192.0.2.21")
		conn, _ = ls.dial(mira)
		owner.do("POST", "/api/users/"+id+"/disable", nil).want(t, 200, "disable")
		waitClosed(t, conn, "after the account was disabled")
		if _, status := ls.dial(mira); status != http.StatusUnauthorized {
			t.Errorf("a disabled account: %d, want 401", status)
		}
	})
}

// The account's status is checked on its own: an account that is no longer
// active closes its socket even when its sessions were left in place.
func TestConsoleEventsSocketEndsWhenTheAccountIsNoLongerActive(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		ls.addUser(owner, "mira", "", "user")
		mira := ls.login("mira", "mira-password", "192.0.2.21")
		conn, status := ls.dial(mira)
		if conn == nil {
			t.Fatalf("socket refused with %d", status)
		}
		if _, err := db.Exec(context.Background(), `UPDATE accounts SET status = 'disabled' WHERE username = ?`, "mira"); err != nil {
			t.Fatal(err)
		}
		waitClosed(t, conn, "after the account was set to disabled")
		if _, status := ls.dial(mira); status != http.StatusUnauthorized {
			t.Errorf("an account that is not active: %d, want 401", status)
		}
	})
}

func TestConsoleEventsSocketFollowsThePermissions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		support := ls.department(owner, "Support")
		sales := ls.department(owner, "Sales")
		userID := ls.addUser(owner, "mira", support, "manager")
		mira := ls.login("mira", "mira-password", "192.0.2.21")
		conn, _ := ls.dial(mira)
		dept := func(id string) int64 {
			var n int64
			_ = json.Unmarshal([]byte(id), &n)
			return n
		}
		ls.receives(t, conn, "c-support", dept(support))
		ls.publishCall("c-sales", dept(sales))
		none(t, conn, "c-sales")

		// Mira is a user in Support from now on: no call.view there.
		owner.do("PUT", "/api/departments/"+support+"/members/"+userID, map[string]any{"role": "user"}).want(t, 200, "role")
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			ls.publishCall("c-probe", dept(support))
			frame, closed, _ := next(t, conn, 300*time.Millisecond)
			if closed {
				t.Fatal("the socket closed")
			}
			if frame == "" {
				break
			}
		}
		ls.publishCall("c-after", dept(support))
		none(t, conn, "c-after")
	})
}

// An idle session closes its socket, and the browser's next request still
// learns that the session ended for being idle: the socket's checks do
// not use up the reason.
func TestConsoleEventsSocketLeavesTheIdleReasonToTheBrowser(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db, map[string]string{"NEOPBX_SESSION_IDLE_SECONDS": "600"})
		ls.setup()
		owner := ls.login("olivia", ownerPassword, "192.0.2.41")
		conn, status := ls.dial(owner)
		if conn == nil {
			t.Fatalf("socket refused with %d", status)
		}
		// The socket counts once its handshake is through and it is tracked
		deadline := time.Now().Add(20 * time.Second)
		for ls.srv.Sockets().Count() == 0 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		ls.clock.Add(11 * time.Minute)
		waitClosed(t, conn, "after the session went idle")
		if a := owner.do("GET", "/api/auth/verify", nil); a.status != 401 || a.code() != "session_idle" {
			t.Errorf("the next request: %d %s", a.status, a.raw)
		}
	})
}

// A session that must enrol a second factor first opens the socket, as the
// console's shell does, but gets nothing that needs a permission.
func TestConsoleEventsSocketOfAnEnrollingSessionGetsNoCalls(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		support := ls.department(owner, "Support")
		ls.addUser(owner, "mira", support, "manager")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require")
		mira := ls.client("192.0.2.22")
		if a := mira.do("POST", "/api/auth/login", map[string]any{"username": "mira", "password": "mira-password"}).want(t, 200, "login"); a.data()["must_enrol"] != true {
			t.Fatalf("no enrolment asked: %s", a.raw)
		}
		conn, status := ls.dial(mira)
		if conn == nil {
			t.Fatalf("socket refused with %d", status)
		}
		var dept int64
		_ = json.Unmarshal([]byte(support), &dept)
		for range 5 {
			ls.publishCall("c-enrolling", dept)
			none(t, conn, "c-enrolling")
		}
	})
}

// #690: direct chat peers carry extension and extension_id; user-selected
// status changes publish extension.status and console-events connections
// publish chat.online only to accounts that may see the person over HTTP.
func TestExtensionStatusAndChatOnlineLiveEventsAndPeerExtension(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		owner := ls.setup()
		support := ls.department(owner, "Support")
		sales := ls.department(owner, "Sales")
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"published": false}).want(t, 200, "unpublish support")
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"published": false}).want(t, 200, "unpublish sales")

		aliceID := ls.addUser(owner, "alice", support, "user")
		carolID := ls.addUser(owner, "carol", support, "user")
		bobID := ls.addUser(owner, "bob", sales, "user")

		aliceExt := owner.do("POST", "/api/extensions", map[string]any{
			"number": "201", "name": "Alice", "department_id": support, "account_id": aliceID,
		}).want(t, 201, "alice ext").data()["id"].(string)
		carolExt := owner.do("POST", "/api/extensions", map[string]any{
			"number": "202", "name": "Carol", "department_id": support, "account_id": carolID,
		}).want(t, 201, "carol ext").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{
			"number": "301", "name": "Bob", "department_id": sales, "account_id": bobID,
		}).want(t, 201, "bob ext")

		alice := ls.login("alice", "alice-password", "192.0.2.31")
		carol := ls.login("carol", "carol-password", "192.0.2.32")
		bob := ls.login("bob", "bob-password", "192.0.2.33")

		// 1. Direct chat peer and members include extension and extension_id.
		conv := alice.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": carolID}).want(t, 201, "direct chat").data()
		peer, _ := conv["peer"].(map[string]any)
		if peer["extension"] != "202" || peer["extension_id"] != carolExt {
			t.Fatalf("peer %v, want extension 202 and extension_id %s", peer, carolExt)
		}
		members := alice.do("GET", "/api/chat/conversations/"+conv["id"].(string)+"/members", nil).want(t, 200, "members").items()
		var sawCarol bool
		for _, raw := range members {
			m := raw.(map[string]any)
			if m["id"] == carolID {
				sawCarol = true
				if m["extension"] != "202" || m["extension_id"] != carolExt {
					t.Errorf("member %v, want extension 202 and extension_id %s", m, carolExt)
				}
			}
		}
		if !sawCarol {
			t.Fatalf("carol missing from members: %v", members)
		}

		// Helper to unwrap a frame (single event or batch) and wait for a matching event.
		unpack := func(frame string) []map[string]any {
			var top map[string]any
			if err := json.Unmarshal([]byte(frame), &top); err != nil {
				return nil
			}
			if top["type"] == "batch" {
				raw, _ := top["events"].([]any)
				out := make([]map[string]any, 0, len(raw))
				for _, e := range raw {
					if m, ok := e.(map[string]any); ok {
						out = append(out, m)
					}
				}
				return out
			}
			return []map[string]any{top}
		}
		waitEvent := func(s *sock, match func(map[string]any) bool, what string) map[string]any {
			t.Helper()
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				f, closed, reason := next(t, s, 200*time.Millisecond)
				if closed {
					t.Fatalf("%s: socket closed (%s)", what, reason)
				}
				if f == "" {
					continue
				}
				for _, ev := range unpack(f) {
					if match(ev) {
						return ev
					}
				}
			}
			t.Fatalf("did not receive %s", what)
			return nil
		}
		expectNoEvent := func(s *sock, match func(map[string]any) bool, what string) {
			t.Helper()
			deadline := time.Now().Add(700 * time.Millisecond)
			for time.Now().Before(deadline) {
				f, closed, _ := next(t, s, 150*time.Millisecond)
				if closed {
					return
				}
				if f == "" {
					continue
				}
				for _, ev := range unpack(f) {
					if match(ev) {
						t.Fatalf("unexpected %s: %v", what, ev)
					}
				}
			}
		}
		isChatOnline := func(accountID string, online bool) func(map[string]any) bool {
			return func(ev map[string]any) bool {
				if ev["type"] != live.TypeChatOnline {
					return false
				}
				ch, _ := ev["chat"].(map[string]any)
				return ch["account_id"] == accountID && ch["online"] == online
			}
		}
		isStatus := func(extID, wantStatus string) func(map[string]any) bool {
			return func(ev map[string]any) bool {
				if ev["type"] != live.TypeStatus {
					return false
				}
				st, _ := ev["status"].(map[string]any)
				return st["extension_id"] == extID && st["status"] == wantStatus
			}
		}

		// 2. Connect Carol (Support) and Bob (unpublished Sales) first, then Alice (Support).
		carolSock, _ := ls.dial(carol)
		bobSock, _ := ls.dial(bob)
		// Wait briefly for Carol and Bob to register with livepush.
		deadline := time.Now().Add(5 * time.Second)
		for ls.srv.Sockets().Count() < 2 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}

		aliceSock, _ := ls.dial(alice)
		waitEvent(carolSock, isChatOnline(aliceID, true), "carol gets alice chat.online=true")
		expectNoEvent(bobSock, isChatOnline(aliceID, true), "bob in unpublished sales gets alice chat.online=true")

		// 3. Alice changes her status: Alice and Carol get extension.status, Bob does not.
		alice.do("PUT", "/api/extensions/"+aliceExt+"/status", map[string]any{"status": "dnd", "message": "In a call"}).want(t, 200, "alice dnd")
		ev := waitEvent(carolSock, isStatus(aliceExt, "dnd"), "carol gets alice extension.status=dnd")
		st := ev["status"].(map[string]any)
		if st["extension"] != "201" || st["department_id"] != support || st["message"] != "In a call" || st["until"] != nil {
			t.Errorf("status payload: %v", st)
		}
		waitEvent(aliceSock, isStatus(aliceExt, "dnd"), "alice gets own extension.status=dnd")
		expectNoEvent(bobSock, isStatus(aliceExt, "dnd"), "bob in unpublished sales gets alice extension.status")

		// 4. Alice disconnects: Carol gets chat.online=false, Bob does not.
		aliceSock.close()
		waitEvent(carolSock, isChatOnline(aliceID, false), "carol gets alice chat.online=false")
		expectNoEvent(bobSock, isChatOnline(aliceID, false), "bob in unpublished sales gets alice chat.online=false")

		// 5. Publish Support (single-company mode): Bob now sees Alice's chat.online and extension.status.
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"published": true}).want(t, 200, "publish support")
		aliceSock2, _ := ls.dial(alice)
		waitEvent(bobSock, isChatOnline(aliceID, true), "bob gets alice chat.online=true after publish")
		alice.do("PUT", "/api/extensions/"+aliceExt+"/status", map[string]any{"status": "away", "message": "Lunch"}).want(t, 200, "alice away")
		waitEvent(bobSock, isStatus(aliceExt, "away"), "bob gets alice extension.status=away after publish")

		// 6. Enable multi-company mode: published Support no longer crosses into Sales.
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		ls.refreshPresenceWorld(t) // the setting's route does it (AccessChanged)
		alice.do("PUT", "/api/extensions/"+aliceExt+"/status", map[string]any{"status": "available"}).want(t, 200, "alice available")
		waitEvent(carolSock, isStatus(aliceExt, "available"), "carol gets alice extension.status=available in multi-company")
		expectNoEvent(bobSock, isStatus(aliceExt, "available"), "bob gets alice extension.status across companies")
		aliceSock2.close()
		waitEvent(carolSock, isChatOnline(aliceID, false), "carol gets alice chat.online=false in multi-company")
		expectNoEvent(bobSock, isChatOnline(aliceID, false), "bob gets alice chat.online=false across companies")
	})
}

// The console's saved address says that browsers reach the server over
// https, also behind a proxy it does not know: a page over plain http at that
// address opens no socket. The server's other addresses go on as before.
func TestASocketOfAnHTTPSConsoleTakesNoPlainHTTPPage(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		opens := func(host, origin string) bool {
			t.Helper()
			owner.headers = map[string]string{"Host": host, "Origin": origin, "Connection": "Upgrade", "Upgrade": "websocket",
				"Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": base64.StdEncoding.EncodeToString([]byte("the sample nonce"))}
			defer func() { owner.headers = map[string]string{} }()
			// Past the origin the recorder is no connection to take over
			return owner.do("GET", "/ws/console-events", nil).status != 403
		}
		if !opens("pbx.example.com", "http://pbx.example.com") {
			t.Error("a server on plain http refuses its own page")
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.example.com"}).want(t, 200, "the console's address")
		for _, c := range []struct {
			host, origin string
			want         bool
		}{
			{"pbx.example.com", "https://pbx.example.com", true},
			{"pbx.example.com", "http://pbx.example.com", false},
			{"192.0.2.5:8080", "http://192.0.2.5:8080", true},
			{"192.0.2.5:8080", "http://pbx.example.com", false},
		} {
			if got := opens(c.host, c.origin); got != c.want {
				t.Errorf("host %s, page %s: opens %v, want %v", c.host, c.origin, got, c.want)
			}
		}
	})
}
