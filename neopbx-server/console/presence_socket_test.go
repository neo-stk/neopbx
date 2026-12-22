package console

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// presenceReader is someone who reads presence: over the API, and over a
// socket that stays open through the whole test.
type presenceReader struct {
	name string
	c    *client
	sock *sock
	// token is set for an API token, whose socket is /ws/api-events.
	token bool
}

// hears reads the reader's socket up to the marker, a message everyone
// gets, and reports whether an extension.presence of the extension came
// before it.
func (p *presenceReader) hears(t *testing.T, extension string) bool {
	t.Helper()
	heard := false
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
		frame, closed, reason := next(t, p.sock, 500*time.Millisecond)
		if closed {
			t.Fatalf("%s: the socket closed: %s", p.name, reason)
		}
		if frame == "" {
			continue
		}
		for _, ev := range unpackLiveEvents(t, frame) {
			member := "extension"
			if p.token {
				member = "data"
			}
			switch ev["type"] {
			case live.TypePresence:
				x, _ := ev[member].(map[string]any)
				heard = heard || x["id"] == extension
			case live.TypeLink:
				return heard
			case "resync":
				t.Fatalf("%s: resync", p.name)
			}
		}
	}
	t.Fatalf("%s: no marker on the socket", p.name)
	return false
}

// Whoever sees an extension in GET /api/presence gets its
// extension.presence on an open socket and finds it in
// GET /api/call-control/state, and nobody else does: in one company with
// a department on its own, published and shared, with two companies, for
// scoped and full tokens, and from the moment a membership ends, on the
// socket that is open already (#297). The sockets' own check of every 10
// seconds does not come into it: the test is over the sockets the change
// itself reaches.
func TestAnOpenSocketHearsOfAnExtensionExactlyWhenThePresenceListShowsIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := serveLive(t, newServer(t, db, nil))
		deps := ls.srv.Deps()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() { _ = deps.Presence.Run(ctx) }()

		owner := ls.setup()
		support, sales := ls.department(owner, "Support"), ls.department(owner, "Sales")
		owner.do("POST", "/api/roles", map[string]any{"key": "watcher", "name": "Watcher", "base_role": "group_admin",
			"permissions": []string{"presence.view", "call.view", "token.create"}}).want(t, 201, "role")
		aliceID := ls.addUser(owner, "alice", support, "user")
		carolID := ls.addUser(owner, "carol", support, "watcher")
		ls.addUser(owner, "bob", sales, "watcher")
		alice := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Alice", "account_id": aliceID, "department_id": support}).
			want(t, 201, "alice's extension").data()["id"].(string)

		var readers []*presenceReader
		person := func(name, address string) *client {
			c := ls.login(name, name+"-password", address)
			readers = append(readers, &presenceReader{name: name, c: c})
			return c
		}
		aliceC, carol, bob := person("alice", "192.0.2.210"), person("carol", "192.0.2.211"), person("bob", "192.0.2.212")
		_ = aliceC
		token := func(name string, of *client, body map[string]any) {
			body["name"] = name
			c := ls.client("192.0.2.213")
			c.bearer = of.do("POST", "/api/tokens", body).want(t, 201, name).data()["token"].(string)
			readers = append(readers, &presenceReader{name: name, c: c, token: true})
		}
		token("carol's full token", carol, map[string]any{"full": true})
		token("carol's presence token", carol, map[string]any{"permissions": []string{"presence.view"}})
		token("carol's call token", carol, map[string]any{"permissions": []string{"call.view"}})
		token("bob's presence token", bob, map[string]any{"permissions": []string{"presence.view"}})
		token("bob's call token", bob, map[string]any{"permissions": []string{"call.view"}})
		for _, r := range readers {
			var status int
			if r.token {
				r.sock, status = ls.dialWithHeaders(strings.Replace(ls.url, "/ws/console-events", "/ws/api-events", 1),
					http.Header{"Authorization": {"Bearer " + r.c.bearer}})
			} else {
				r.sock, status = ls.dial(r.c)
			}
			if r.sock == nil {
				t.Fatalf("%s's socket: %d", r.name, status)
			}
		}
		for deadline := time.Now().Add(5 * time.Second); ls.srv.Sockets().Count() < len(readers) && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
		}

		bus := deps.Bus.SubscribeBuffered(live.BusType, 256)
		defer deps.Bus.Unsubscribe(bus)
		ringing := false
		// change makes 301's phone ring, or stop, and returns once its
		// presence and a marker after it are on their way to the sockets.
		change := func() {
			t.Helper()
			ringing = !ringing
			ev := engine.LiveEvent{Type: engine.LiveCallRinging, Call: &engine.CallSnapshot{ID: "c1", State: engine.CallRinging, RingingForIDs: []string{alice}}}
			if !ringing {
				ev.Type, ev.Call.State = engine.LiveCallEnded, engine.CallEnded
			}
			deps.Presence.Publish(ev)
			for {
				select {
				case ev := <-bus.Ch:
					if m := ev.Payload.(*live.Message); m.Type != live.TypePresence || m.Extension.ID != alice || m.Extension.Ringing != ringing {
						continue
					}
				case <-time.After(20 * time.Second):
					t.Fatal("no extension.presence on the bus")
				}
				break
			}
			deps.Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{Type: live.TypeLink, Link: &live.LinkState{Connected: true}}})
		}
		hearing := func() (out []string) {
			t.Helper()
			change()
			for _, r := range readers {
				if r.hears(t, alice) {
					out = append(out, r.name)
				}
			}
			return out
		}
		check := func(stage string, want ...string) {
			t.Helper()
			// The change reaches the open sockets at once, not at their check
			var got []string
			for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				if got = hearing(); slices.Equal(got, want) || time.Now().After(deadline) {
					break
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: %q hear of 301, want %q", stage, got, want)
			}
			for _, r := range readers {
				listed := slices.Contains(numbersOf(r.c.do("GET", "/api/presence", nil).want(t, 200, "presence").items(), "number"), "301")
				inState := false
				for _, x := range r.c.do("GET", "/api/call-control/state", nil).want(t, 200, "state").data()["extensions"].([]any) {
					inState = inState || x.(map[string]any)["id"] == alice
				}
				if should := slices.Contains(want, r.name); listed != should || inState != should {
					t.Errorf("%s: %s: listed %v, in the call control state %v, want %v", stage, r.name, listed, inState, should)
				}
				for _, path := range []string{"/api/presence/" + alice, "/api/extensions/" + alice + "/status"} {
					if a := r.c.do("GET", path, nil); (a.status == 200) != slices.Contains(want, r.name) {
						t.Errorf("%s: %s reads %s: %d", stage, r.name, path, a.status)
					}
				}
				if in := slices.Contains(numbersOf(r.c.do("GET", "/api/statuses", nil).want(t, 200, "statuses").items(), "number"), "301"); in != slices.Contains(want, r.name) {
					t.Errorf("%s: %s has 301 in the status list: %v", stage, r.name, in)
				}
			}
		}
		support1 := []string{"alice", "carol", "carol's full token", "carol's presence token"}
		both := []string{"alice", "carol", "bob", "carol's full token", "carol's presence token", "bob's presence token"}
		check("a department on its own", support1...)
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"published": true}).want(t, 200, "publish")
		check("published", both...)
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"published": false}).want(t, 200, "publish no more")
		check("published no more", support1...)
		owner.do("PATCH", "/api/departments/"+support+"/presence", map[string]any{"shared_with": []string{sales}}).want(t, 200, "share")
		check("shared with Sales", both...)
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"published": true}).want(t, 200, "publish too")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode on")
		check("two companies", support1...)
		owner.stepUp(ownerPassword)
		owner.do("DELETE", "/api/departments/"+support+"/members/"+carolID, nil).want(t, 200, "carol leaves Support")
		check("carol left", "alice")
	})
}
