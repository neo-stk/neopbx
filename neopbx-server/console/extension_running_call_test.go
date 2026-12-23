package console

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// An extension goes from Ada to Ben while Ada talks on it (#2777). The call
// stays hers in every view and with every control, now and in the call log;
// Ben neither sees nor reaches it. A supervisor's rights stay as they are.
// A call that comes to the extension after the change is Ben's, also when
// it began before it.
func TestARunningCallStaysWithThePersonOnItWhenTheExtensionChangesHands(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		calls, err := calling.New(db, "a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		dir, journal, sink := t.TempDir(), calling.NewJournal(db), &hubSink{}
		phones := fake.New(intclock.Real(), fake.Options{})
		service, err := pbx.New(pbx.Options{ConfigDir: dir, Source: &controlSource{dir: dir}, Control: &pbxControl{}, Link: controlLink{phones},
			Directory: calls.Directory(), Routing: calls.Directory(), Journal: journal, Sink: sink})
		if err != nil {
			t.Fatal(err)
		}
		service.Start(t.Context())
		t.Cleanup(service.Stop)
		hubs := make(chan *live.Hub, 1)
		server := newServerWith(t, db, nil, func(o *Options) {
			o.Calling, o.PBX = calls, service
			o.Live = live.NewHub(live.Options{Bus: o.Bus, Lookup: calls.Directory()})
			hubs <- o.Live
		})
		hub := <-hubs
		go hub.Run(t.Context())
		sink.hub.Store(hub)
		sockets := serveLive(t, server)
		owner := server.setup()
		sales := server.department(owner, "Sales")
		accounts, people := map[string]string{}, map[string]*client{}
		for i, name := range []string{"bob", "ada", "ben", "carol"} {
			accounts[name] = server.addUser(owner, name, sales, "user")
			people[name] = server.login(name, name+"-password", "192.0.2.19"+string(rune('0'+i)))
		}
		server.addUser(owner, "mira", sales, "group_admin")
		bob, ada, ben, mira := people["bob"], people["ada"], people["ben"], server.login("mira", "mira-password", "192.0.2.199")
		extension := func(number, name string) string {
			body := map[string]any{"number": number, "name": "Desk " + number, "department_id": sales}
			if name != "" {
				body["account_id"] = accounts[name]
			}
			return owner.do("POST", "/api/extensions", body).want(t, 201, number).data()["id"].(string)
		}
		phone := func(ext, number string) (string, *fake.Phone) {
			id := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Phone " + number, "kind": "desk_phone"}).
				want(t, 201, "phone").data()["id"].(string)
			return id, phones.AddPhone("dev-"+id, asterisk.Party{Number: number}, fake.Behaviour{})
		}
		give := func(ext, who string) {
			t.Helper()
			account := ""
			if who != "" {
				account = accounts[who]
			}
			time.Sleep(3 * time.Millisecond)
			owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": account}).want(t, 200, "to "+who)
			time.Sleep(3 * time.Millisecond)
		}
		x201, x202, x203, x204 := extension("201", "bob"), extension("202", "ada"), extension("203", ""), extension("204", "carol")
		_, bobs := phone(x201, "201")
		_, desk := phone(x202, "202")
		second, _ := phone(x202, "202")
		phone(x203, "203")
		_, carols := phone(x204, "204")

		sees := func(c *client, id string) map[string]bool {
			t.Helper()
			out := map[string]bool{}
			for _, path := range []string{"/api/calls/live", "/api/me/calls"} {
				a := c.do("GET", path, nil)
				if a.status == 409 && a.code() == "no_extension" {
					continue
				}
				for _, it := range a.want(t, 200, path).items() {
					out[path] = out[path] || it.(map[string]any)["id"] == id
				}
			}
			for _, it := range c.do("GET", "/api/call-control/state", nil).want(t, 200, "state").data()["calls"].([]any) {
				out["state"] = out["state"] || it.(map[string]any)["id"] == id
			}
			out["switchboard"] = onSwitchboard(t, c, id)
			return out
		}
		all := func(who string, c *client, id string, want bool) {
			t.Helper()
			got := sees(c, id)
			for _, view := range []string{"/api/calls/live", "/api/me/calls", "state", "switchboard"} {
				if got[view] != want {
					t.Errorf("%s sees the call in %s: %v, want %v", who, view, got[view], want)
				}
			}
		}
		talkingTo := func(c *client, number string) string {
			t.Helper()
			return waitLive(t, c, func(call map[string]any) bool { return call["state"] == "talking" })["id"].(string)
		}

		bobs.Dial("202")
		waitFor(t, desk.Ringing)
		desk.Answer()
		id := talkingTo(ada, "202")
		path := "/api/calls/" + id
		give(x202, "ben")
		give(x203, "ada")
		all("Ada", ada, id, true)
		all("Ben", ben, id, false)

		adas, _ := sockets.dial(ada)
		bens, _ := sockets.dial(ben)
		if adas == nil || bens == nil {
			t.Fatal("a socket was refused")
		}
		for name, a := range map[string]answer{
			"hold":           ben.do("POST", path+"/hold", nil),
			"hold by number": ben.do("POST", path+"/hold", map[string]any{"extension_id": x202}),
			"resume":         ben.do("POST", path+"/resume", nil),
			"transfer":       ben.do("POST", path+"/transfer", map[string]any{"number": "204"}),
			"add":            ben.do("POST", path+"/add", map[string]any{"number": "204"}),
			"park":           ben.do("POST", path+"/park", nil),
			"dtmf":           ben.do("POST", path+"/dtmf", map[string]any{"digits": "1"}),
			"divert":         ben.do("POST", path+"/divert", map[string]any{"number": "204"}),
			"fax":            ben.do("POST", path+"/fax", nil),
			"recording":      ben.do("GET", path+"/recording", nil),
			"take":           ben.do("POST", "/api/me/calls/"+id+"/take", map[string]any{"device_id": second}),
			"answer":         ben.do("POST", "/api/me/calls/"+id+"/answer", map[string]any{"device_id": second}),
			"listen":         ben.do("POST", path+"/monitor", map[string]any{"mode": "listen"}),
			"hangup":         ben.do("POST", path+"/hangup", nil),
		} {
			if a.status != 404 {
				t.Errorf("Ben's %s: %d %s", name, a.status, a.raw)
			}
		}
		if bobs.Calls() != 1 || !bobs.TalksTo(desk) {
			t.Fatal("Bob and Ada no longer talk")
		}
		ada.do("POST", path+"/hold", nil).want(t, 200, "Ada holds")
		ada.do("POST", path+"/resume", map[string]any{"extension_id": x202}).want(t, 200, "Ada resumes")
		ada.do("POST", path+"/dtmf", map[string]any{"digits": "1"}).want(t, 200, "Ada's digits")
		if a := ada.do("POST", "/api/me/calls/"+id+"/move", map[string]any{"device_id": second}); a.status != 404 {
			t.Errorf("Ada moves the call to a phone that is Ben's now: %d %s", a.status, a.raw)
		}
		mira.do("POST", path+"/hold", map[string]any{"extension_id": x202}).want(t, 200, "a supervisor holds")
		mira.do("POST", path+"/resume", map[string]any{"extension_id": x202}).want(t, 200, "a supervisor resumes")
		told := func(s *sock) bool {
			for {
				select {
				case frame, ok := <-s.frames:
					if !ok {
						return false
					}
					if strings.Contains(frame, id) {
						return true
					}
				case <-time.After(700 * time.Millisecond):
					return false
				}
			}
		}
		if !told(adas) || told(bens) {
			t.Error("the sockets do not follow the person on the call")
		}
		// Without any extension Ada keeps it too
		give(x203, "")
		if !sees(ada, id)["/api/calls/live"] || !sees(ada, id)["/api/me/calls"] {
			t.Error("Ada lost the call with her last extension")
		}
		ada.do("POST", path+"/hangup", nil).want(t, 200, "Ada hangs up")
		waitFor(t, func() bool { return bobs.Calls() == 0 })

		// Carol hands a call that began before the change on to 202
		bobs.Dial("204")
		waitFor(t, carols.Ringing)
		carols.Answer()
		later := talkingTo(people["carol"], "204")
		give(x202, "ada")
		people["carol"].do("POST", "/api/calls/"+later+"/transfer", map[string]any{"number": "202"}).want(t, 200, "Carol hands on")
		waitFor(t, desk.Ringing)
		all("Ada", ada, later, true)
		all("Ben", ben, later, false)
		desk.Answer()
		waitFor(t, func() bool { return bobs.TalksTo(desk) })
		ada.do("POST", "/api/calls/"+later+"/hold", nil).want(t, 200, "Ada holds the later call")
		bob.do("POST", "/api/calls/"+later+"/hangup", nil).want(t, 200, "Bob hangs up")

		if err := journal.Flush(context.Background()); err != nil {
			t.Fatal(err)
		}
		for _, x := range []struct {
			who  string
			call string
			want int
		}{{"ada", id, 200}, {"ben", id, 404}, {"ada", later, 200}, {"ben", later, 404}, {"carol", later, 200}} {
			c := people[x.who]
			if a := c.do("GET", "/api/calls/"+x.call, nil); a.status != x.want {
				t.Errorf("%s opens the finished call: %d, want %d", x.who, a.status, x.want)
			}
			listed := false
			for _, it := range c.do("GET", "/api/calls?own=true", nil).want(t, 200, "own calls").items() {
				if it := it.(map[string]any); it["id"] == x.call {
					listed = true
					if x.who == "ada" && it["own_extension_id"] != x202 {
						t.Errorf("Ada's call was hers with %v, want %s", it["own_extension_id"], x202)
					}
				}
			}
			if listed != (x.want == 200) {
				t.Errorf("%s lists the finished call: %v", x.who, listed)
			}
		}
	})
}
