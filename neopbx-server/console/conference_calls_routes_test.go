package console

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// Recording a conference room and calling people into it, over two
// companies: the moderators start and stop, only recording.view in the
// room's department hears the result, and another company reaches nothing.
func TestAConferenceRoomsRecordingAndCallsStayInItsDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		dir, secret, bus := t.TempDir(), "a-test-secret-of-length", events.NewBus()
		callsStore, err := calling.New(db, secret)
		if err != nil {
			t.Fatal(err)
		}
		rooms := conferences.For(callsStore)
		rec, err := recording.New(recording.Options{Store: db, MediaDir: dir, Bus: bus,
			Notice: func(string, string) ([]string, error) { return []string{"sound:notice"}, nil }})
		if err != nil {
			t.Fatal(err)
		}
		journal := calling.NewJournal(db)
		go journal.Run(ctx)
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{MediaLength: 20 * time.Millisecond})
		svc, err := pbx.New(pbx.Options{Directory: rooms.Directory(callsStore.Directory()), ConfigDir: dir, Source: src,
			Control: &pbxControl{}, Link: controlLink{ast}, Bus: bus, Observe: rec.Observe, Journal: journal, Routing: callsStore.Directory(),
			Companions: rec.Companions,
			Tune: func(c *engine.Config) {
				c.Conferences = rooms.Engine(bus, nil)
				c.Conferences.Companion = rec.Room
			}})
		if err != nil {
			t.Fatal(err)
		}
		rec.SetPort(ast)
		rec.SetRooms(svc.Engine().ConferencesChanged)
		svc.Start(ctx)
		t.Cleanup(svc.Stop)
		go callsStore.Directory().Run(ctx)
		go rec.Run(ctx)

		s := newServerWith(t, db, nil, func(o *Options) {
			o.Bus, o.Secret, o.Calling, o.PBX, o.Recording = bus, secret, callsStore, svc, rec
		})
		owner := s.setup()
		if err := db.SetConfig(ctx, access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		deptA := defaultDepartment(t, owner)
		deptB := s.department(owner, "Company B")
		ids := map[string]string{}
		for name, who := range map[string][2]string{"mgra": {deptA, "manager"}, "mira": {deptA, "user"}, "bob": {deptA, "user"},
			"nora": {deptA, "manager"}, "mgrb": {deptB, "manager"}} {
			ids[name] = s.addUser(owner, name, who[0], who[1])
		}
		owner.stepUp(ownerPassword)
		phones := map[string]*fake.Phone{}
		exts := map[string]string{}
		// nora is a manager without an extension
		for num, name := range map[string]string{"201": "mgra", "202": "mira", "203": "bob", "301": "mgrb"} {
			dept := deptA
			if name == "mgrb" {
				dept = deptB
			}
			x := owner.do("POST", "/api/extensions", map[string]any{"number": num, "name": name, "department_id": dept, "account_id": ids[name]}).want(t, 201, name).data()["id"].(string)
			dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": x, "name": name, "kind": "desk_phone"}).want(t, 201, name).data()["id"].(string)
			src.mu.Lock()
			src.users = append(src.users, engine.Extension{ID: x, Number: num, Name: name, DepartmentID: dept})
			src.devices = append(src.devices, engine.Device{ID: dev, ExtensionID: x})
			src.mu.Unlock()
			exts[name] = x
			phones[name] = ast.AddPhone("dev-"+dev, asterisk.Party{Name: name, Number: num}, fake.Behaviour{})
		}
		mgra := s.login("mgra", "mgra-password", "192.0.2.231")
		mira := s.login("mira", "mira-password", "192.0.2.232")
		bob := s.login("bob", "bob-password", "192.0.2.233")
		mgrb := s.login("mgrb", "mgrb-password", "192.0.2.234")
		nora := s.login("nora", "nora-password", "192.0.2.235")

		opens := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
		room := mgra.do("POST", "/api/conference-rooms", map[string]any{"number": "800", "name": "Weekly call", "announce": "none",
			"moderator_extension_ids": []string{exts["mira"]}}).want(t, 201, "room").data()["id"].(string)
		path := "/api/conference-rooms/" + room

		// The room's rule belongs to its department
		if a := mgrb.do("POST", "/api/recording-rules", map[string]any{"name": "Theirs", "applies_to": "conference_room", "target_id": room,
			"mode": "always"}); a.status != 403 {
			t.Errorf("another company made a rule for the room: %d %s", a.status, a.raw)
		}
		rule := mgra.do("POST", "/api/recording-rules", map[string]any{"name": "Weekly call", "applies_to": "conference_room", "target_id": room,
			"mode": "on_demand", "announcement": "notice"}).want(t, 201, "rule").data()
		if rule["department_id"] != deptA || rule["target_id"] != room {
			t.Errorf("rule %v", rule)
		}
		if a := mgra.do("POST", "/api/recording-rules", map[string]any{"name": "Bad", "applies_to": "conference_room", "target_id": room,
			"mode": "always", "direction": "inbound"}); a.code() != "recording_rule_invalid" {
			t.Errorf("a direction for a room's rule: %d %s", a.status, a.raw)
		}

		// Two people talk; mira moderates by her extension, bob does not
		if _, err := callsStore.Directory().Fresh(ctx); err != nil {
			t.Fatal(err)
		}
		if err := rec.Reload(ctx); err != nil {
			t.Fatal(err)
		}
		waitFor(t, svc.Connected)
		phones["mira"].Dial("800")
		phones["bob"].Dial("800")
		live := func(c *client) map[string]any {
			return c.do("GET", path+"/participants", nil).want(t, 200, "live").data()
		}
		waitFor(t, func() bool { return len(live(mira)["participants"].([]any)) == 2 })
		start := map[string]any{"action": "start"}
		for name, c := range map[string]*client{"bob": bob, "mgrb": mgrb} {
			if a := c.do("POST", path+"/recording", start); a.status != 404 {
				t.Errorf("%s started the recording: %d %s", name, a.status, a.raw)
			}
		}
		if a := mira.do("POST", path+"/recording", map[string]any{"action": "pause"}); a.code() != "conference_recording_action" {
			t.Errorf("an unknown action: %d %s", a.status, a.raw)
		}
		mira.do("POST", path+"/recording", start).want(t, 200, "start")
		recording := func() map[string]any { return live(mira)["recording"].(map[string]any) }
		waitFor(t, func() bool { return recording()["recording"] == true })
		if a := mira.do("POST", path+"/recording", start); a.code() != "recording_already_running" {
			t.Errorf("a second start: %d %s", a.status, a.raw)
		}
		time.Sleep(50 * time.Millisecond)
		mira.do("POST", path+"/recording", map[string]any{"action": "stop"}).want(t, 200, "stop")

		// Only recording.view in the department hears it: neither the people
		// who were in the room nor another company
		var id string
		waitFor(t, func() bool {
			items := mgra.do("GET", "/api/recordings", nil).want(t, 200, "list").items()
			if len(items) != 1 || items[0].(map[string]any)["state"] != "ready" {
				return false
			}
			r := items[0].(map[string]any)
			id = r["id"].(string)
			return r["conference_room_id"] == room && r["department_id"] == deptA && r["call_id"] == "" && len(r["extension_ids"].([]any)) == 0
		})
		mgra.do("GET", "/api/recordings/"+id+"/audio", nil).want(t, 200, "play")
		for name, c := range map[string]*client{"mira": mira, "bob": bob, "mgrb": mgrb} {
			if n := len(c.do("GET", "/api/recordings", nil).want(t, 200, "list").items()); n != 0 {
				t.Errorf("%s lists %d recordings of the room", name, n)
			}
			for _, sub := range []string{"", "/audio", "/download"} {
				if a := c.do("GET", "/api/recordings/"+id+sub, nil); a.status != 404 {
					t.Errorf("%s reads the recording%s: %d", name, sub, a.status)
				}
			}
		}
		// The call log names it to those who may hear it only
		phones["mira"].HangUp()
		phones["bob"].HangUp()
		waitFor(t, func() bool { return len(live(mira)["participants"].([]any)) == 0 })
		var bobs string
		waitFor(t, func() bool {
			items := bob.do("GET", "/api/calls", nil).want(t, 200, "calls").items()
			if len(items) == 1 {
				bobs = items[0].(map[string]any)["id"].(string)
			}
			return bobs != ""
		})
		if raw := string(bob.do("GET", "/api/calls/"+bobs, nil).want(t, 200, "bob's call").raw); strings.Contains(raw, id) {
			t.Errorf("bob's call names the recording he may not hear: %s", raw)
		}
		if raw := string(mgra.do("GET", "/api/calls/"+bobs, nil).want(t, 200, "bob's call").raw); !strings.Contains(raw, id) {
			t.Errorf("the manager does not find the recording in bob's call: %s", raw)
		}
		if n := len(mgra.do("GET", "/api/calls?recorded=true", nil).want(t, 200, "recorded").items()); n != 2 {
			t.Errorf("the call log shows %d recorded calls to the manager, want both people's", n)
		}

		// Calling numbers in: another company and a person without an
		// extension reach nothing, and no emergency number is ever called
		for name, c := range map[string]struct {
			who    *client
			body   map[string]any
			status int
			code   string
		}{
			"another company":        {mgrb, map[string]any{"number": "+493023125990"}, 404, "conference_room_not_found"},
			"not a moderator":        {bob, map[string]any{"number": "+493023125990"}, 404, "conference_room_not_found"},
			"without an extension":   {nora, map[string]any{"number": "+493023125990"}, 409, "conference_call_extension"},
			"an emergency number":    {mira, map[string]any{"number": "112"}, 400, "conference_number_not_callable"},
			"a help line":            {mira, map[string]any{"number": "116123"}, 400, "conference_number_not_callable"},
			"no outbound rule":       {mira, map[string]any{"number": "+493023125990"}, 409, "conference_number_refused"},
			"their extension":        {mgra, map[string]any{"extension_id": exts["mgrb"]}, 404, "extension_not_found"},
			"their extension number": {mgra, map[string]any{"number": "301"}, 409, "conference_number_refused"},
		} {
			if a := c.who.do("POST", path+"/participants", c.body); a.status != c.status || a.code() != c.code {
				t.Errorf("%s: %d %s, want %d %s", name, a.status, a.raw, c.status, c.code)
			}
		}
		list := []map[string]any{{"extension_id": exts["bob"]}, {"number": "+493023125990", "name": "Dana"}}
		if a := nora.do("PATCH", path, map[string]any{"opens_at": opens, "call_list": list}); a.code() != "conference_call_extension" {
			t.Errorf("a call list with a number by someone without an extension: %d %s", a.status, a.raw)
		}
		if a := mgra.do("PATCH", path, map[string]any{"opens_at": opens, "call_list": []map[string]any{{"extension_id": exts["mgrb"]}}}); a.code() != "conference_call_list_invalid" {
			t.Errorf("another company's extension on the list: %d %s", a.status, a.raw)
		}
		// Someone who may change rooms of both companies, with an extension
		// in the other one, calls no numbers for this room
		owners := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()
		owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Owner", "department_id": deptB,
			"account_id": owners["id"]}).want(t, 201, "the owner's extension")
		if a := owner.do("PATCH", path, map[string]any{"opens_at": opens, "call_list": list}); a.code() != "conference_call_extension" {
			t.Errorf("a call list with another company's extension: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", path+"/participants", map[string]any{"number": "+493023125990"}); a.code() != "conference_call_extension" {
			t.Errorf("a number called with another company's extension: %d %s", a.status, a.raw)
		}
		got := mgra.do("PATCH", path, map[string]any{"opens_at": opens, "call_list": list}).want(t, 200, "list").data()
		if got["call_out_extension_id"] != exts["mgra"] || len(got["call_list"].([]any)) != 2 {
			t.Errorf("the planned room %v", got)
		}

		if a := mgra.do("PATCH", "/api/conference-rooms/settings", map[string]any{"max_participants": 10}); a.status != 403 {
			t.Errorf("a manager changed the server's limits: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/conference-rooms/settings", map[string]any{"max_participants": 10}).want(t, 200, "limits")
		if a := mgra.do("PATCH", path, map[string]any{"max_participants": 60}); a.code() != "conference_size_limited" {
			t.Errorf("a room past the server's limit: %d %s", a.status, a.raw)
		}
		log := string(owner.do("GET", "/api/audit-log?limit=200", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"conference.recording_started", "conference.recording_stopped", "conference.settings_updated", "recording.played"} {
			if !strings.Contains(log, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}
