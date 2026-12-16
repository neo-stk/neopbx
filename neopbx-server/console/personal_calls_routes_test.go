package console

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Only the person's own call counts as theirs (P161 (1), P161a): an outside
// call they place for their own extension, through the console or their
// click to call, hides the number their extension hides; one an owner,
// supervisor or integration places for someone else's extension shows it.
func TestOnlyAPersonsOwnCallHidesTheirNumber(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		plan, err := numbering.Get("DE")
		if err != nil {
			t.Fatal(err)
		}
		routing := &engine.Routing{Plan: plan, AreaCode: "30",
			Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Outbound: true, MainNumber: "+493023125000",
				Numbers: []string{"+493023125000"}, Domain: "carrier.example", NetworkHeader: "pai",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164}},
			Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		}
		source := &controlSource{dir: t.TempDir()}
		phones := fake.New(intclock.Real(), fake.Options{})
		carrier := phones.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
		service, err := pbx.New(pbx.Options{ConfigDir: source.dir, Source: source, Control: &pbxControl{}, Link: controlLink{phones},
			Routing: engine.StaticRouting{R: routing}})
		if err != nil {
			t.Fatal(err)
		}
		service.Start(t.Context())
		t.Cleanup(service.Stop)
		server := newServerWith(t, db, nil, func(options *Options) { options.PBX = service })
		owner := server.setup()
		department := defaultDepartment(t, owner)
		// Ben is a user who may make API tokens for his own scripts
		owner.do("POST", "/api/roles", map[string]any{"key": "scripting_user", "name": "Scripting user", "base_role": "user",
			"permissions": []string{"presence.view", "phonebook.view", "chat.view", "meeting.view", "token.create"}}).want(t, 201, "role")
		account := server.addUser(owner, "ben", department, "scripting_user")
		ids := map[string]string{}
		for _, number := range []string{"201", "202"} {
			body := map[string]any{"number": number, "name": "Desk " + number, "department_id": department}
			if number == "201" {
				body["account_id"] = account
			}
			id := owner.do("POST", "/api/extensions", body).want(t, 201, "extension").data()["id"].(string)
			ids[number] = id
			source.mu.Lock()
			source.users = append(source.users, engine.Extension{ID: id, Number: number, DepartmentID: department, HideNumber: true})
			source.devices = append(source.devices, engine.Device{ID: number, ExtensionID: id})
			source.mu.Unlock()
			phones.AddPhone("dev-"+number, asterisk.Party{Number: number}, fake.Behaviour{AnswerAfter: time.Millisecond})
		}
		if _, err := service.Apply(t.Context()); err != nil {
			t.Fatal(err)
		}
		ben := server.login("ben", "ben-password", "192.0.2.71")
		// The desktop app's click to call, through the token ben paired:
		// no session, so only the route itself makes the call ben's
		app := extensionClient(server, pair(t, server, ben))
		// A script with ben's own API token: no session either, so only
		// the route's own check makes a call for his extension his
		token := ben.do("POST", "/api/tokens", map[string]any{"name": "ben's script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script := extensionClient(server, token)
		presented := func(what string, call func() string) string {
			t.Helper()
			before := len(carrier.Dials())
			id := call()
			deadline := time.Now().Add(5 * time.Second)
			for len(carrier.Dials()) == before && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			dials := carrier.Dials()
			if len(dials) == before {
				t.Fatalf("%s: the line was not dialled", what)
			}
			owner.do("POST", "/api/calls/"+id+"/hangup", nil).want(t, 200, "hang up")
			return dials[len(dials)-1].Variables["CALLERID(pres)"]
		}
		cases := []struct {
			name string
			call func() string
			want string
		}{
			{"ben's own call", func() string {
				return ben.do("POST", "/api/calls", map[string]any{"number": "04066969123"}).want(t, 201, "own").data()["id"].(string)
			}, "prohib"},
			{"ben's own extension named", func() string {
				return ben.do("POST", "/api/calls", map[string]any{"extension_id": ids["201"], "number": "04066969124"}).want(t, 201, "own by id").data()["id"].(string)
			}, "prohib"},
			{"ben's click to call", func() string {
				return ben.do("POST", "/api/clicktocall/call", map[string]any{"number": "040 66969125"}).want(t, 201, "click to call").data()["id"].(string)
			}, "prohib"},
			{"ben's click to call through his paired token", func() string {
				return app.do("POST", "/api/clicktocall/call", map[string]any{"number": "040 66969128"}).want(t, 201, "paired").data()["id"].(string)
			}, "prohib"},
			{"ben's own API token for his own extension", func() string {
				return script.do("POST", "/api/calls", map[string]any{"number": "04066969129"}).want(t, 201, "token").data()["id"].(string)
			}, "prohib"},
			{"the owner's call for someone else's extension", func() string {
				return owner.do("POST", "/api/calls", map[string]any{"extension_id": ids["202"], "number": "04066969126"}).want(t, 201, "for 202").data()["id"].(string)
			}, "allowed"},
			{"the owner's call for ben's extension", func() string {
				return owner.do("POST", "/api/calls", map[string]any{"extension_id": ids["201"], "number": "04066969127"}).want(t, 201, "for 201").data()["id"].(string)
			}, "allowed"},
		}
		for _, c := range cases {
			if got := presented(c.name, c.call); got != c.want {
				t.Errorf("%s: presentation %q, want %q", c.name, got, c.want)
			}
		}
	})
}
