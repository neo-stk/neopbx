package console

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/events"
	"github.com/neo-stk/neopbx/neopbx-server/live"
)

// Route points are records of a department: route.edit adds them, a
// person whose permission does not reach the department gets 404, and
// their numbers come from the number space.
func TestRoutePointRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		p := owner.do("POST", "/api/route-points", map[string]any{"number": "250", "name": "Hotline", "timeout_seconds": 8}).want(t, 201, "create").data()
		id := p["id"].(string)
		if p["fallback"] != nil || p["timeout_seconds"] != float64(8) {
			t.Fatalf("created %v", p)
		}
		if a := owner.do("POST", "/api/route-points", map[string]any{"number": "250", "name": "Again"}); a.code() != "number_taken" {
			t.Errorf("a taken number: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/route-points", map[string]any{"number": "251", "name": "Slow", "timeout_seconds": 900}); a.code() != "route_point_timeout_invalid" {
			t.Errorf("a long timeout: %d %s", a.status, a.raw)
		}
		look := owner.do("GET", "/api/numbers/250", nil).want(t, 200, "number").data()
		if o, _ := look["owner"].(map[string]any); o["kind"] != "route_point" || o["name"] != "Hotline" {
			t.Errorf("the number space says %v", look)
		}
		upd := owner.do("PATCH", "/api/route-points/"+id, map[string]any{"name": "Hotline main"}).want(t, 200, "update").data()
		if upd["number"] != "250" || upd["timeout_seconds"] != float64(8) {
			t.Errorf("update lost members: %v", upd)
		}
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.31")
		gina.do("GET", "/api/route-points/"+id, nil).want(t, 404, "another department's route point")
		if n := len(gina.do("GET", "/api/route-points", nil).want(t, 200, "list").items()); n != 0 {
			t.Errorf("gina lists %d route points of another department", n)
		}
		owner.do("GET", "/api/route-points/"+id+"/calls", nil).want(t, 200, "waiting")
		if a := owner.do("POST", "/api/route-points/"+id+"/calls/c1/route", map[string]any{"number": "201"}); a.code() != "route_point_call_not_waiting" {
			t.Errorf("routing a call that does not wait: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/route-points/"+id+"/calls/c1/route", map[string]any{}); a.status != 409 && a.code() != "route_target_invalid" {
			t.Errorf("no target: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/calls/c1/dtmf", map[string]any{"digits": "1"}).want(t, 404, "dtmf into no call")
		st := owner.do("GET", "/api/call-control/state", nil).want(t, 200, "state").data()
		if _, ok := st["calls"].([]any); !ok {
			t.Errorf("state %v", st)
		}
		owner.do("DELETE", "/api/route-points/"+id, nil).want(t, 200, "delete")
		if free := owner.do("GET", "/api/numbers/250", nil).want(t, 200, "freed number").data(); free["free"] != true {
			t.Errorf("the number stays taken: %v", free)
		}
		rows, _, _ := auditlog.List(context.Background(), db, auditlog.Filter{Action: "route_point."}, 10, 0)
		seen := map[string]bool{}
		for _, r := range rows {
			seen[r.Action] = true
		}
		for _, a := range []string{"route_point.created", "route_point.updated", "route_point.deleted"} {
			if !seen[a] {
				t.Errorf("no audit entry %s", a)
			}
		}
	})
}

// The API's events socket takes API tokens only and sends each token what
// its permissions reach, the own extension's events only to a full token;
// a revoked token's socket closes.
func TestAPIEventsSocketFollowsTheToken(t *testing.T) {
	old := apiEventsCheckEvery
	apiEventsCheckEvery = 50 * time.Millisecond
	t.Cleanup(func() { apiEventsCheckEvery = old })
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db)
		url := strings.Replace(ls.url, "/ws/console-events", "/ws/api-events", 1)
		owner := ls.setup()
		watcher := owner.do("POST", "/api/tokens", map[string]any{"name": "watcher", "permissions": []string{"call.view"}}).want(t, 201, "token").data()
		blind := owner.do("POST", "/api/tokens", map[string]any{"name": "blind", "permissions": []string{"trunk.view"}}).want(t, 201, "token").data()
		dial := func(header http.Header) (*sock, int) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: header})
			if err != nil {
				if res != nil {
					return nil, res.StatusCode
				}
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = conn.CloseNow() })
			s := &sock{frames: make(chan string, 100)}
			go func() {
				defer close(s.frames)
				for {
					_, data, err := conn.Read(context.Background())
					if err != nil {
						var ce websocket.CloseError
						if errors.As(err, &ce) {
							s.reason = ce.Reason
						}
						return
					}
					s.frames <- string(data)
				}
			}()
			return s, 0
		}
		cookies := http.Header{}
		for _, ck := range owner.cookies {
			cookies.Add("Cookie", ck.Name+"="+ck.Value)
		}
		if _, status := dial(cookies); status != 401 {
			t.Fatalf("a session cookie opened the socket: %d", status)
		}
		w, status := dial(http.Header{"Authorization": {"Bearer " + watcher["token"].(string)}})
		if w == nil {
			t.Fatalf("watcher refused: %d", status)
		}
		b, _ := dial(http.Header{"Authorization": {"Bearer " + blind["token"].(string)}})
		dept := defaultDepartment(t, owner)
		call := &live.Call{ID: "c9", State: "ringing", DepartmentID: dept, Ringing: []string{}, Parties: []live.Party{}}
		deadline := time.Now().Add(15 * time.Second)
		var got string
		for got == "" && time.Now().Before(deadline) {
			ls.srv.Deps().Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{Type: live.TypeCallRinging, At: httpx.TimeOf(time.Now()),
				Call: call, Audience: live.Audience{Permission: "call.view", Department: call.Department()}}})
			got, _, _ = next(t, w, 500*time.Millisecond)
		}
		if !strings.Contains(got, `"type":"call.ringing"`) || !strings.Contains(got, `"data":{"id":"c9"`) || !strings.Contains(got, `"department_id":"`+dept+`"`) {
			t.Fatalf("the watcher got %q", got)
		}
		if f, _, _ := next(t, b, 300*time.Millisecond); f != "" {
			t.Fatalf("a token without call.view got %q", f)
		}

		// An event of the owner's own extension reaches a full token's
		// socket, never a scoped token's (#354).
		me := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"]
		ownExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Olivia", "account_id": me}).want(t, 201, "own extension").data()["id"].(string)
		full := owner.do("POST", "/api/tokens", map[string]any{"name": "full", "full": true}).want(t, 201, "full token").data()
		f, _ := dial(http.Header{"Authorization": {"Bearer " + full["token"].(string)}})
		b2, _ := dial(http.Header{"Authorization": {"Bearer " + blind["token"].(string)}})
		own := &live.Call{ID: "c10", State: "ringing", DepartmentID: dept, Ringing: []string{ownExt}, Parties: []live.Party{}}
		got = ""
		deadline = time.Now().Add(15 * time.Second)
		for got == "" && time.Now().Before(deadline) {
			ls.srv.Deps().Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{Type: live.TypeCallRinging, At: httpx.TimeOf(time.Now()),
				Call: own, Audience: live.Audience{Permission: "call.view", Department: own.Department(), Extensions: []string{ownExt}}}})
			got, _, _ = next(t, f, 500*time.Millisecond)
		}
		if !strings.Contains(got, `"data":{"id":"c10"`) {
			t.Fatalf("the full token got %q for its own extension", got)
		}
		for _, s := range []*sock{b, b2} {
			for {
				f, _, _ := next(t, s, 300*time.Millisecond)
				if f == "" {
					break
				}
				if strings.Contains(f, `"c10"`) {
					t.Fatalf("a scoped token got the own extension's call: %q", f)
				}
			}
		}
		owner.do("DELETE", "/api/tokens/"+watcher["item"].(map[string]any)["id"].(string), nil).want(t, 200, "revoke")
		if reason := waitClosed(t, w, "revoked token"); reason != "token refused" {
			t.Errorf("close reason %q", reason)
		}
	})
}
