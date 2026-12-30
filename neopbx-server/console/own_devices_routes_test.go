package console

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// A person's own devices and their live calls on them
// (docs/own-devices.md): every browser is a device of its own, the person
// lists, renames and removes the ones their clients made, sees where each
// live call is and moves it, and nobody else moves it.
func TestOwnDevicesRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast}})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		uma := s.addUser(owner, "uma", main, "user")
		s.addUser(owner, "vic", main, "user")
		ownerID := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)

		ext := func(number, name, account string) string {
			body := map[string]any{"number": number, "name": name}
			if account != "" {
				body["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", body).want(t, 201, "extension "+number).data()["id"].(string)
		}
		x201, x202 := ext("201", "Uma Example", uma), ext("202", "Bob Example", "")
		ext("205", "Olivia Example", ownerID)
		owner.stepUp(ownerPassword)
		desk := owner.do("POST", "/api/devices", map[string]any{"extension_id": x201, "name": "Desk phone", "kind": "desk_phone"}).
			want(t, 201, "desk phone").data()["id"].(string)
		bob := owner.do("POST", "/api/devices", map[string]any{"extension_id": x202, "name": "Bob's phone", "kind": "desk_phone"}).
			want(t, 201, "bob's phone").data()["id"].(string)

		// Two browsers of uma: two devices with their own logins (#270).
		office := s.login("uma", "uma-password", "192.0.2.181")
		office.headers["User-Agent"] = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
		laptop := s.login("uma", "uma-password", "192.0.2.182")
		laptop.headers["User-Agent"] = "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0"
		c1 := office.do("POST", "/api/webcaller/credentials", map[string]any{"client_id": "office-browser-00001"}).want(t, 200, "office").data()
		c2 := laptop.do("POST", "/api/webcaller/credentials", map[string]any{"client_id": "laptop-browser-00002"}).want(t, 200, "laptop").data()
		if c1["device_id"] == c2["device_id"] || c1["password"] == c2["password"] ||
			c1["device_name"] != "Chrome on Windows" || c2["device_name"] != "Firefox on Linux" || c1["client_kind"] != "web" {
			t.Fatalf("two browsers: %v and %v", c1, c2)
		}
		if a := office.do("POST", "/api/webcaller/credentials", map[string]any{"client_id": "short"}); a.status != 400 || a.code() != "client_invalid" {
			t.Errorf("a client id that is too short: %d %s", a.status, a.raw)
		}
		web1, web2 := c1["device_id"].(string), c2["device_id"].(string)

		list := office.do("GET", "/api/me/devices", nil).want(t, 200, "list").items()
		if len(list) != 3 {
			t.Fatalf("devices %v", list)
		}
		if d := list[0].(map[string]any); d["id"] != desk || d["own"] != false || d["kind"] != "desk_phone" {
			t.Errorf("desk phone %v", d)
		}
		if d := list[1].(map[string]any); d["id"] != web1 || d["own"] != true || d["client_kind"] != "web" || d["last_seen_at"] == nil {
			t.Errorf("office browser %v", d)
		}
		vic := s.login("vic", "vic-password", "192.0.2.183")
		if a := vic.do("GET", "/api/me/devices", nil); a.status != 409 || a.code() != "no_extension" {
			t.Errorf("devices without an extension: %d %s", a.status, a.raw)
		}

		// Renaming: own devices only.
		if d := office.do("PATCH", "/api/me/devices/"+web1, map[string]any{"name": "Office PC"}).want(t, 200, "rename").data(); d["name"] != "Office PC" {
			t.Errorf("renamed %v", d)
		}
		if a := office.do("PATCH", "/api/me/devices/"+desk, map[string]any{"name": "Mine"}); a.status != 409 || a.code() != "device_not_own" {
			t.Errorf("renaming the desk phone: %d %s", a.status, a.raw)
		}
		if a := vic.do("PATCH", "/api/me/devices/"+web1, map[string]any{"name": "Taken"}); a.status != 404 {
			t.Errorf("someone else renaming it: %d %s", a.status, a.raw)
		}

		// The engine knows the devices.
		src.mu.Lock()
		src.users = []engine.Extension{{ID: x201, Number: "201", Name: "Uma Example", DepartmentID: main}, {ID: x202, Number: "202", Name: "Bob Example", DepartmentID: main}}
		src.devices = []engine.Device{{ID: desk, ExtensionID: x201}, {ID: web1, ExtensionID: x201}, {ID: web2, ExtensionID: x201}, {ID: bob, ExtensionID: x202}}
		src.mu.Unlock()
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		phones := map[string]*fake.Phone{}
		for _, id := range []string{desk, web1, web2} {
			phones[id] = ast.AddPhone("dev-"+id, asterisk.Party{Name: "Uma Example", Number: "201"}, fake.Behaviour{})
		}
		b1 := ast.AddPhone("dev-"+bob, asterisk.Party{Name: "Bob Example", Number: "202"}, fake.Behaviour{})

		b1.Dial("201")
		waitFor(t, func() bool { return phones[desk].Ringing() && phones[web1].Ringing() && phones[web2].Ringing() })
		ringing := office.do("GET", "/api/me/calls", nil).want(t, 200, "own calls").items()
		if len(ringing) != 1 || len(ringing[0].(map[string]any)["ringing_device_ids"].([]any)) != 3 {
			t.Fatalf("ringing %v", ringing)
		}
		// Called straight at the extension: no line to name
		if c, ok := ringing[0].(map[string]any)["called"]; !ok || c != nil {
			t.Errorf("a call to the extension itself names a line: %v", ringing[0])
		}
		phones[desk].Answer()
		var call map[string]any
		waitFor(t, func() bool {
			items := office.do("GET", "/api/me/calls", nil).want(t, 200, "own calls").items()
			if len(items) == 1 && items[0].(map[string]any)["device_id"] == desk {
				call = items[0].(map[string]any)
				return true
			}
			return false
		})
		if call["device_name"] != "Desk phone" || call["movable"] != true || call["state"] != "talking" ||
			call["remote"].(map[string]any)["extension"] != "202" || call["move"] != nil || call["sip_call_id"] != "" {
			t.Fatalf("own call %v", call)
		}
		id := call["id"].(string)

		// Nobody else moves it: not an admin with an extension of their own,
		// not someone without one.
		if a := owner.do("POST", "/api/me/calls/"+id+"/move", map[string]any{"device_id": web1}); a.status != 404 {
			t.Errorf("the owner moving uma's call: %d %s", a.status, a.raw)
		}
		if a := vic.do("POST", "/api/me/calls/"+id+"/move", map[string]any{"device_id": web1}); a.status != 409 || a.code() != "no_extension" {
			t.Errorf("vic moving it: %d %s", a.status, a.raw)
		}
		for _, c := range []struct {
			body map[string]any
			code string
		}{
			{map[string]any{}, "move_target_missing"},
			{map[string]any{"to": "mobile"}, "no_mobile"},
			{map[string]any{"device_id": desk}, "same_device"},
			{map[string]any{"device_id": bob}, "device_not_found"},
		} {
			if a := office.do("POST", "/api/me/calls/"+id+"/move", c.body); a.code() != c.code {
				t.Errorf("move %v: %d %s, want %s", c.body, a.status, a.raw, c.code)
			}
		}

		// Take it in the office browser: only it rings, with the mark.
		m := office.do("POST", "/api/me/calls/"+id+"/take", map[string]any{"device_id": web1}).want(t, 200, "take").data()
		if m["state"] != "ringing" || m["take"] != true || m["from_device_id"] != desk || m["to_device_id"] != web1 {
			t.Fatalf("take %v", m)
		}
		waitFor(t, func() bool { return phones[web1].Ringing() })
		if phones[web2].Ringing() {
			t.Error("the laptop rings for a take in the office")
		}
		if got := phones[web1].Variables()["PJSIP_HEADER(add,"+engine.TakeHeader+")"]; got != id {
			t.Errorf("take mark %q", got)
		}
		if a := office.do("POST", "/api/me/calls/"+id+"/move", map[string]any{"device_id": web2}); a.code() != "move_in_progress" {
			t.Errorf("a second move at once: %d %s", a.status, a.raw)
		}
		phones[web1].Answer()
		waitFor(t, func() bool {
			items := office.do("GET", "/api/me/calls", nil).want(t, 200, "own calls").items()
			return len(items) == 1 && items[0].(map[string]any)["device_id"] == web1
		})
		waitFor(t, func() bool { return phones[desk].Calls() == 0 && b1.TalksTo(phones[web1]) })

		// The audit log has the take.
		entries := owner.do("GET", "/api/audit-log?action=call.take_started", nil).want(t, 200, "audit").items()
		if len(entries) != 1 {
			t.Errorf("audit %v", entries)
		}

		// The page in the office is loaded anew and takes its own call back:
		// only for the device that has it, and as itself
		take := "/api/me/calls/" + id + "/take"
		if a := office.do("POST", take, map[string]any{"device_id": web1}); a.code() != "same_device" {
			t.Errorf("without a word of the page: %d %s", a.status, a.raw)
		}
		if a := office.do("POST", "/api/me/calls/"+id+"/move", map[string]any{"device_id": web1, "back": true}); a.code() != "same_device" {
			t.Errorf("a move to the device itself: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", take, map[string]any{"device_id": web1, "back": true}); a.status != 404 {
			t.Errorf("the owner taking uma's call: %d %s", a.status, a.raw)
		}
		m = office.do("POST", take, map[string]any{"device_id": web1, "back": true}).want(t, 200, "back").data()
		if m["from_device_id"] != web1 || m["to_device_id"] != web1 || m["take"] != true {
			t.Errorf("back %v", m)
		}
		waitFor(t, func() bool { return phones[web1].Ringing() })
		phones[web1].Answer()
		waitFor(t, func() bool { return phones[web1].Calls() == 1 && b1.TalksTo(phones[web1]) })
		if raw := owner.do("GET", "/api/audit-log?action=call.take_started", nil).want(t, 200, "audit").raw; !strings.Contains(string(raw), `"back":true`) {
			t.Errorf("audit %s", raw)
		}

		// Removing the laptop ends it; the desk phone stays the admin's.
		laptop.do("DELETE", "/api/me/devices/"+web2, nil).want(t, 200, "remove")
		if a := laptop.do("DELETE", "/api/me/devices/"+desk, nil); a.status != 409 || a.code() != "device_not_own" {
			t.Errorf("removing the desk phone: %d %s", a.status, a.raw)
		}
		if n := len(office.do("GET", "/api/me/devices", nil).want(t, 200, "list").items()); n != 2 {
			t.Errorf("%d devices after the removal", n)
		}
		admin := owner.do("GET", "/api/devices?extension_id="+x201, nil).want(t, 200, "admin list").items()
		for _, it := range admin {
			d := it.(map[string]any)
			if d["id"] == web1 && (d["client_kind"] != "web" || d["last_seen_at"] == nil || d["name"] != "Office PC") {
				t.Errorf("the admin's view of the browser %v", d)
			}
		}
		b1.HangUp()
		waitFor(t, func() bool { return len(office.do("GET", "/api/me/calls", nil).want(t, 200, "own calls").items()) == 0 })

		// A call the browser makes carries its INVITE's Call-ID, so the
		// app finds it among her calls (#761).
		out := phones[web1].Dial("202")
		waitFor(t, func() bool {
			items := office.do("GET", "/api/me/calls", nil).want(t, 200, "own calls").items()
			return len(items) == 1 && items[0].(map[string]any)["sip_call_id"] == fake.SIPCallID(out)
		})
		phones[web1].HangUp()
		waitFor(t, func() bool { return len(office.do("GET", "/api/me/calls", nil).want(t, 200, "own calls").items()) == 0 })

		// An admin signed in as uma changes none of her devices or calls.
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": uma, "reason": "Ticket 42"}).want(t, 200, "sign in as")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"
		for _, c := range []struct{ method, path string }{
			{"PATCH", "/api/me/devices/" + web1}, {"DELETE", "/api/me/devices/" + web1},
			{"POST", "/api/me/calls/" + id + "/move"}, {"POST", "/api/me/calls/" + id + "/take"},
			{"POST", "/api/me/calls/" + id + "/answer"},
			{"POST", "/api/me/calls/" + id + "/voicemail"}, {"POST", "/api/me/calls/" + id + "/reply"},
		} {
			if a := owner.do(c.method, c.path, map[string]any{"name": "Taken", "device_id": web1, "body": "Busy"}); a.status != 403 || a.code() != "not_while_impersonating" {
				t.Errorf("%s %s while signed in as uma: %d %s", c.method, c.path, a.status, a.raw)
			}
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		delete(owner.headers, "X-NeoPBX-Viewing-As")

		// Exact pending call pickup (#654): two calls ring Uma at once and her
		// waking app device takes the second call specifically via POST /api/me/calls/{id}/answer.
		x203 := ext("203", "Carol Example", "")
		owner.stepUp(ownerPassword)
		carolDev := owner.do("POST", "/api/devices", map[string]any{"extension_id": x203, "name": "Carol's phone", "kind": "desk_phone"}).
			want(t, 201, "carol's phone").data()["id"].(string)
		appCred := office.do("POST", "/api/webcaller/credentials", map[string]any{
			"client_id": "mobile-app-0000001", "client_kind": "mobile", "client_name": "Pixel 8",
		}).want(t, 200, "app creds").data()
		app1 := appCred["device_id"].(string)
		src.mu.Lock()
		src.users = append(src.users, engine.Extension{ID: x203, Number: "203", Name: "Carol Example", DepartmentID: main})
		src.devices = append(src.devices,
			engine.Device{ID: carolDev, ExtensionID: x203},
			engine.Device{ID: app1, ExtensionID: x201},
		)
		src.mu.Unlock()
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		c1Phone := ast.AddPhone("dev-"+carolDev, asterisk.Party{Name: "Carol Example", Number: "203"}, fake.Behaviour{})
		appPhone := ast.AddPhone("dev-"+app1, asterisk.Party{Name: "Uma Example", Number: "201"}, fake.Behaviour{})
		appPhone.SetOnline(false)

		// Bob dials Uma first, then Carol dials Uma second.
		b1.Dial("201")
		waitFor(t, func() bool {
			return len(office.do("GET", "/api/me/calls", nil).want(t, 200, "first ringing").items()) == 1
		})
		firstCallID := office.do("GET", "/api/me/calls", nil).want(t, 200, "first call").items()[0].(map[string]any)["id"].(string)

		c1Phone.Dial("201")
		var secondCallID string
		waitFor(t, func() bool {
			items := office.do("GET", "/api/me/calls", nil).want(t, 200, "two ringing").items()
			if len(items) == 2 {
				secondCallID = items[1].(map[string]any)["id"].(string)
				return true
			}
			return false
		})

		// Validation & authorization checks.
		if a := office.do("POST", "/api/me/calls/"+secondCallID+"/answer", map[string]any{}); a.status != 400 || a.code() != "move_target_missing" {
			t.Errorf("missing device_id: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/me/calls/"+secondCallID+"/answer", map[string]any{"device_id": app1}); a.status != 404 {
			t.Errorf("another account using uma's device: %d %s", a.status, a.raw)
		}
		if a := vic.do("POST", "/api/me/calls/"+secondCallID+"/answer", map[string]any{"device_id": app1}); a.status != 409 || a.code() != "no_extension" {
			t.Errorf("account without extension: %d %s", a.status, a.raw)
		}

		// App comes online and answers the second call specifically.
		appPhone.SetOnline(true)
		ans := office.do("POST", "/api/me/calls/"+secondCallID+"/answer", map[string]any{"device_id": app1}).want(t, 200, "answer pending").data()
		if ans["call_id"] != secondCallID || ans["device_id"] != app1 || ans["state"] != "ringing" {
			t.Fatalf("answer pending response: %v", ans)
		}
		waitFor(t, func() bool { return appPhone.Ringing() })
		if got := appPhone.Variables()["PJSIP_HEADER(add,"+engine.TakeHeader+")"]; got != secondCallID {
			t.Fatalf("take header on pending answer = %q, want %q", got, secondCallID)
		}
		appPhone.Answer()
		waitFor(t, func() bool { return c1Phone.TalksTo(appPhone) && appPhone.TalksTo(c1Phone) })
		if b1.TalksTo(appPhone) {
			t.Fatal("app picked up first call instead of second")
		}
		if a := office.do("POST", "/api/me/calls/"+secondCallID+"/answer", map[string]any{"device_id": app1}); a.status != 409 || a.code() != "call_not_ringing" {
			t.Errorf("answering already answered call: %d %s", a.status, a.raw)
		}
		// Audit log recorded the answer.
		if entries := owner.do("GET", "/api/audit-log?action=call.answer_started", nil).want(t, 200, "audit answer").items(); len(entries) != 1 {
			t.Errorf("call.answer_started audit entries: %v", entries)
		}
		// First call is still ringing and stops cleanly on hangup.
		items := office.do("GET", "/api/me/calls", nil).want(t, 200, "calls after second answered").items()
		foundFirstRinging := false
		for _, raw := range items {
			it := raw.(map[string]any)
			if it["id"] == firstCallID && it["state"] == "ringing" {
				foundFirstRinging = true
			}
		}
		if !foundFirstRinging {
			t.Fatalf("first call %s did not stay ringing: %v", firstCallID, items)
		}
		b1.HangUp()
		appPhone.HangUp()
		waitFor(t, func() bool { return len(office.do("GET", "/api/me/calls", nil).want(t, 200, "clean").items()) == 0 })
	})
}

func TestOwnCallVoicemailAndReplyRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		dir := t.TempDir()
		callsStore, err := calling.New(db, "a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		rgStore := ringgroups.For(callsStore)
		dests := engine.NewDestinations(30 * time.Second)
		rgRuntime := &ringgroups.Runtime{Source: rgStore, Destinations: dests}
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		var divertedMu sync.Mutex
		var divertedTo engine.Ref
		dests.Register("voicemail", engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
			divertedMu.Lock()
			divertedTo = ref
			divertedMu.Unlock()
			return &fakeVoicemailApp{}, nil
		}))
		rgRuntime.Register(dests)
		svc, err := pbx.New(pbx.Options{
			ConfigDir:    dir,
			Source:       src,
			Control:      &pbxControl{},
			Link:         controlLink{ast},
			Destinations: dests,
			Directory:    rgRuntime.Directory(callsStore.Directory()),
			Routing:      callsStore.Directory(),
		})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(ctx)
		t.Cleanup(svc.Stop)
		s := newServerWith(t, db, nil, func(o *Options) {
			o.Calling = callsStore
			o.PBX = svc
		})
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := owner.do("POST", "/api/departments", map[string]any{"name": "Sales"}).want(t, 201, "sales dept").data()["id"].(string)
		uma := s.addUser(owner, "uma", main, "manager")
		bob := s.addUser(owner, "bob", main, "user")
		carol := s.addUser(owner, "carol", main, "user")
		dave := s.addUser(owner, "dave", sales, "user")
		s.addUser(owner, "vic", main, "user")

		ext := func(number, name, account, dept string) string {
			return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "account_id": account, "department_id": dept}).
				want(t, 201, "extension "+number).data()["id"].(string)
		}
		x201 := ext("201", "Uma Example", uma, main)
		x202 := ext("202", "Bob Example", bob, main)
		x203 := ext("203", "Carol Example", carol, main)
		x204 := ext("204", "Dave Sales", dave, sales)
		owner.stepUp(ownerPassword)
		desk1 := owner.do("POST", "/api/devices", map[string]any{"extension_id": x201, "name": "Desk 1", "kind": "desk_phone"}).
			want(t, 201, "desk 1").data()["id"].(string)
		desk2 := owner.do("POST", "/api/devices", map[string]any{"extension_id": x202, "name": "Desk 2", "kind": "desk_phone"}).
			want(t, 201, "desk 2").data()["id"].(string)
		desk3 := owner.do("POST", "/api/devices", map[string]any{"extension_id": x203, "name": "Desk 3", "kind": "desk_phone"}).
			want(t, 201, "desk 3").data()["id"].(string)
		desk4 := owner.do("POST", "/api/devices", map[string]any{"extension_id": x204, "name": "Desk 4", "kind": "desk_phone"}).
			want(t, 201, "desk 4").data()["id"].(string)

		// Enable voicemail boxes for Uma, Carol and Dave; leave Bob's voicemail off.
		var umaBoxID string
		for _, pair := range []struct{ id, dept, account, name string }{
			{x201, main, uma, "Uma Example"},
			{x203, main, carol, "Carol Example"},
			{x204, sales, dave, "Dave Sales"},
		} {
			if _, err := db.Exec(ctx, `INSERT INTO voicemail_boxes (department_id, kind, extension_id, account_id, name, enabled, delivery, pin_hash, created_at, updated_at)
				VALUES (?, 'extension', ?, ?, ?, 1, 'keep', '', '2026-12-07T00:00:00.000Z', '2026-12-07T00:00:00.000Z')`, pair.dept, pair.id, pair.account, pair.name); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.QueryRow(ctx, `SELECT id FROM voicemail_boxes WHERE extension_id = ?`, x201).Scan(&umaBoxID); err != nil {
			t.Fatal(err)
		}

		// Ring group 600 rings Uma (201) and Carol (203) together.
		owner.do("POST", "/api/ring-groups", map[string]any{
			"name":          "Support",
			"number":        "600",
			"department_id": main,
			"member_ids":    []string{x201, x203},
		}).want(t, 201, "ring group")

		// Trunk + DID +493023125005 routed to Uma (201), plus outbound barred international on Uma,
		// and a blocked number +493023125999.
		trunkID := owner.do("POST", "/api/trunks", map[string]any{
			"name":        "Carrier",
			"template_id": "generic",
			"transport":   "udp",
			"main_number": "+493023125005",
			"numbers":     []string{"+493023125005"},
			"settings":    map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai", "number_format": "e164"},
		}).want(t, 201, "trunk").data()["id"].(string)
		didID := owner.do("GET", "/api/dids?q=23125005", nil).want(t, 200, "did list").items()[0].(map[string]any)["id"].(string)
		owner.do("PATCH", "/api/dids/"+didID, map[string]any{
			"department_id": main,
			"destination":   map[string]any{"kind": "extension", "id": x201},
		}).want(t, 200, "route did")
		owner.do("PATCH", "/api/extensions/"+x201, map[string]any{"outbound_calls": "national"}).want(t, 200, "bar intl")
		owner.do("POST", "/api/blocked-numbers", map[string]any{"pattern": "+493023125999", "direction": "outbound"}).want(t, 201, "block")

		p1 := ast.AddPhone("dev-"+desk1, asterisk.Party{Name: "Uma Example", Number: "201"}, fake.Behaviour{})
		p2 := ast.AddPhone("dev-"+desk2, asterisk.Party{Name: "Bob Example", Number: "202"}, fake.Behaviour{})
		p3 := ast.AddPhone("dev-"+desk3, asterisk.Party{Name: "Carol Example", Number: "203"}, fake.Behaviour{})
		p4 := ast.AddPhone("dev-"+desk4, asterisk.Party{Name: "Dave Sales", Number: "204"}, fake.Behaviour{})
		trunkPhone := ast.AddPhone("trk-"+trunkID, asterisk.Party{Number: "+493023125417"}, fake.Behaviour{})
		_ = p4

		u := s.login("uma", "uma-password", "192.0.2.185")
		u2 := s.login("uma", "uma-password", "192.0.2.188")
		v := s.login("vic", "vic-password", "192.0.2.186")
		b := s.login("bob", "bob-password", "192.0.2.187")
		c := s.login("carol", "carol-password", "192.0.2.189")
		dv := s.login("dave", "dave-password", "192.0.2.190")

		// Profile reports features accurately: Uma has voicemail+reply, Bob has reply only, Vic has neither.
		if f := u.do("GET", "/api/webcaller/me", nil).want(t, 200, "uma me").data()["features"].(map[string]any); f["voicemail"] != true || f["reply"] != true {
			t.Fatalf("uma features: %v", f)
		}
		if f := b.do("GET", "/api/webcaller/me", nil).want(t, 200, "bob me").data()["features"].(map[string]any); f["voicemail"] != false || f["reply"] != true {
			t.Fatalf("bob features: %v", f)
		}
		if f := v.do("GET", "/api/webcaller/me", nil).want(t, 200, "vic me").data()["features"].(map[string]any); f["voicemail"] != false || f["reply"] != false {
			t.Fatalf("vic features: %v", f)
		}

		// No extension -> 409 no_extension; Bob without box -> 409 voicemail_off; empty/overlong body -> 400.
		if a := v.do("POST", "/api/me/calls/missing/voicemail", nil); a.status != 409 || a.code() != "no_extension" {
			t.Errorf("vic voicemail: %d %s", a.status, a.raw)
		}
		if a := v.do("POST", "/api/me/calls/missing/reply", map[string]any{"body": "Busy"}); a.status != 409 || a.code() != "no_extension" {
			t.Errorf("vic reply: %d %s", a.status, a.raw)
		}
		if a := b.do("POST", "/api/me/calls/missing/voicemail", nil); a.status != 409 || a.code() != "voicemail_off" {
			t.Errorf("bob voicemail_off: %d %s", a.status, a.raw)
		}
		if a := u.do("POST", "/api/me/calls/missing/reply", map[string]any{"body": "   "}); a.status != 400 || a.code() != "reply_body_invalid" {
			t.Errorf("empty reply body: %d %s", a.status, a.raw)
		}

		// 1) Direct call to Uma: another person (Carol, same dept) and another department (Dave) get 404;
		// the caller himself (Bob) gets 409 call_not_waiting; Uma diverts to her own mailbox + audit entry.
		p2.Dial("201")
		waitFor(t, func() bool { return p1.Ringing() })
		calls := u.do("GET", "/api/me/calls", nil).want(t, 200, "ringing").items()
		if len(calls) != 1 {
			t.Fatalf("expected 1 ringing call, got %v", calls)
		}
		callID := calls[0].(map[string]any)["id"].(string)
		if a := c.do("POST", "/api/me/calls/"+callID+"/voicemail", nil); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("carol (same dept) voicemail on uma's call: %d %s", a.status, a.raw)
		}
		if a := c.do("POST", "/api/me/calls/"+callID+"/reply", map[string]any{"body": "Not mine"}); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("carol (same dept) reply on uma's call: %d %s", a.status, a.raw)
		}
		if a := dv.do("POST", "/api/me/calls/"+callID+"/voicemail", nil); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("dave (other dept) voicemail on uma's call: %d %s", a.status, a.raw)
		}
		if a := dv.do("POST", "/api/me/calls/"+callID+"/reply", map[string]any{"body": "Not mine"}); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("dave (other dept) reply on uma's call: %d %s", a.status, a.raw)
		}
		if a := b.do("POST", "/api/me/calls/"+callID+"/reply", map[string]any{"body": "Self"}); a.status != 409 || a.code() != "call_not_waiting" {
			t.Errorf("bob (caller) reply on own outgoing call: %d %s", a.status, a.raw)
		}
		u.do("POST", "/api/me/calls/"+callID+"/voicemail", nil).want(t, 200, "send to voicemail")
		waitFor(t, func() bool {
			divertedMu.Lock()
			defer divertedMu.Unlock()
			return !p1.Ringing() && divertedTo.Kind == "voicemail" && divertedTo.ID == umaBoxID
		})
		var vmAudits int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'call.sent_to_voicemail' AND target_id = ?`, callID).Scan(&vmAudits); err != nil || vmAudits != 1 {
			t.Fatalf("voicemail audit count = %d, err = %v", vmAudits, err)
		}
		p2.HangUp()
		waitFor(t, func() bool { return len(u.do("GET", "/api/me/calls", nil).want(t, 200, "empty").items()) == 0 })
		// Ended call -> 404 call_not_found.
		if a := u.do("POST", "/api/me/calls/"+callID+"/voicemail", nil); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("ended call voicemail: %d %s", a.status, a.raw)
		}
		if a := u.do("POST", "/api/me/calls/"+callID+"/reply", map[string]any{"body": "Late"}); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("ended call reply: %d %s", a.status, a.raw)
		}

		// 2) Already answered call -> 409 call_not_waiting for both voicemail and reply.
		p2.Dial("201")
		waitFor(t, func() bool { return p1.Ringing() })
		answeredID := u.do("GET", "/api/me/calls", nil).want(t, 200, "ringing answered").items()[0].(map[string]any)["id"].(string)
		if !p1.Answer() {
			t.Fatal("p1 could not answer")
		}
		waitFor(t, func() bool { return p1.TalksTo(p2) })
		if a := u.do("POST", "/api/me/calls/"+answeredID+"/voicemail", nil); a.status != 409 || a.code() != "call_not_waiting" {
			t.Errorf("answered call voicemail: %d %s", a.status, a.raw)
		}
		if a := u.do("POST", "/api/me/calls/"+answeredID+"/reply", map[string]any{"body": "Talking"}); a.status != 409 || a.code() != "call_not_waiting" {
			t.Errorf("answered call reply: %d %s", a.status, a.raw)
		}
		p1.HangUp()
		waitFor(t, func() bool {
			return len(u.do("GET", "/api/me/calls", nil).want(t, 200, "empty after answer").items()) == 0
		})

		// 3) Two devices acting at once on a ringing call: only one reply is sent and audited.
		p2.Dial("201")
		waitFor(t, func() bool { return p1.Ringing() })
		raceID := u.do("GET", "/api/me/calls", nil).want(t, 200, "ringing race").items()[0].(map[string]any)["id"].(string)
		var wg sync.WaitGroup
		var res1, res2 answer
		wg.Add(2)
		go func() {
			defer wg.Done()
			res1 = u.do("POST", "/api/me/calls/"+raceID+"/reply", map[string]any{"body": "I'll call you back in a few minutes."})
		}()
		go func() {
			defer wg.Done()
			res2 = u2.do("POST", "/api/me/calls/"+raceID+"/reply", map[string]any{"body": "I'll call you back in a few minutes."})
		}()
		wg.Wait()
		okCount := 0
		var convID string
		for _, r := range []answer{res1, res2} {
			if r.status == 200 {
				okCount++
				d := r.data()
				if d["channel"] != "chat" {
					t.Fatalf("expected chat channel, got %v", d)
				}
				convID = d["conversation_id"].(string)
			} else if r.status != 404 && r.status != 409 {
				t.Fatalf("unexpected losing race status: %d %s", r.status, r.raw)
			}
		}
		if okCount != 1 {
			t.Fatalf("expected exactly 1 winning reply across two devices, got %d (%d, %d)", okCount, res1.status, res2.status)
		}
		waitFor(t, func() bool { return !p1.Ringing() && p2.Calls() == 0 })
		msgs := b.do("GET", "/api/chat/conversations/"+convID+"/messages", nil).want(t, 200, "messages").items()
		if len(msgs) != 1 || msgs[0].(map[string]any)["body"] != "I'll call you back in a few minutes." {
			t.Fatalf("bob's chat messages after race: %v", msgs)
		}
		var replyAudits int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'call.replied' AND target_id = ?`, raceID).Scan(&replyAudits); err != nil || replyAudits != 1 {
			t.Fatalf("reply audit count = %d, err = %v", replyAudits, err)
		}

		// 4) Shared ring-group call ringing Uma (201) and Carol (203):
		// Uma's "send to voicemail" is refused (409 transfer_refused) and does NOT take the call away from Carol;
		// Uma's "reply" sends a chat message to Bob and stops Uma's phone while Carol keeps ringing and answers!
		p2.Dial("600")
		waitFor(t, func() bool { return p1.Ringing() && p3.Ringing() })
		groupCallID := u.do("GET", "/api/me/calls", nil).want(t, 200, "group call").items()[0].(map[string]any)["id"].(string)
		if a := u.do("POST", "/api/me/calls/"+groupCallID+"/voicemail", nil); a.status != 409 || a.code() != "transfer_refused" {
			t.Fatalf("group call voicemail should be refused: %d %s", a.status, a.raw)
		}
		if !p1.Ringing() || !p3.Ringing() {
			t.Fatal("refused group voicemail stopped ringing agents")
		}
		u.do("POST", "/api/me/calls/"+groupCallID+"/reply", map[string]any{"body": "Carol can help you."}).want(t, 200, "uma group reply")
		waitFor(t, func() bool { return !p1.Ringing() })
		if !p3.Ringing() {
			t.Fatal("uma's reply stopped carol's ringing phone on the group call")
		}
		if !p3.Answer() {
			t.Fatal("carol could not answer group call after uma replied")
		}
		waitFor(t, func() bool { return p3.TalksTo(p2) })
		p3.HangUp()
		waitFor(t, func() bool { return p2.Calls() == 0 })

		// 4b) /answer follows the same token, serialization, audit and ring-group rules:
		// Purpose-scoped ("click-to-call") and read-only tokens are refused across /answer, /voicemail and /reply;
		// concurrent /answer requests are serialized to a single dial and audit entry; and starting /answer on a
		// shared ring-group call keeps other agents ringing until the waking device actually picks up.
		umaApp := u.do("POST", "/api/webcaller/credentials", map[string]any{
			"client_id": "uma-mobile-0000001", "client_kind": "mobile", "client_name": "Pixel 9",
		}).want(t, 200, "uma mobile creds").data()["device_id"].(string)
		umaAppPhone := ast.AddPhone("dev-"+umaApp, asterisk.Party{Name: "Uma Example", Number: "201"}, fake.Behaviour{})
		umaAppPhone.SetOnline(false)

		c2cTok := pair(t, s, u)
		c2cClient := extensionClient(s, c2cTok)
		roTok := u.do("POST", "/api/tokens", map[string]any{"name": "uma-ro", "full": true, "read_only": true}).
			want(t, 201, "uma read-only token").data()["token"].(string)
		roClient := s.client("192.0.2.191")
		roClient.bearer = roTok
		for _, path := range []string{"/api/me/calls/missing/answer", "/api/me/calls/missing/voicemail", "/api/me/calls/missing/reply"} {
			if a := c2cClient.do("POST", path, map[string]any{"device_id": umaApp, "body": "Busy"}); a.status != 403 || a.code() != "token_purpose" {
				t.Fatalf("purpose token on %s: %d %s", path, a.status, a.raw)
			}
			if a := roClient.do("POST", path, map[string]any{"device_id": umaApp, "body": "Busy"}); a.status != 403 || a.code() != "token_read_only" {
				t.Fatalf("read-only token on %s: %d %s", path, a.status, a.raw)
			}
		}

		p2.Dial("600")
		waitFor(t, func() bool { return p1.Ringing() && p3.Ringing() })
		groupAnswerID := u.do("GET", "/api/me/calls", nil).want(t, 200, "group answer call").items()[0].(map[string]any)["id"].(string)
		if a := c.do("POST", "/api/me/calls/"+groupAnswerID+"/answer", map[string]any{"device_id": umaApp}); a.status != 404 {
			t.Fatalf("carol answering on uma's device: %d %s", a.status, a.raw)
		}
		if a := dv.do("POST", "/api/me/calls/"+groupAnswerID+"/answer", map[string]any{"device_id": desk4}); a.status != 404 {
			t.Fatalf("dave (not in group) answering group call: %d %s", a.status, a.raw)
		}

		umaAppPhone.SetOnline(true)
		var ansWg sync.WaitGroup
		var ans1, ans2 answer
		ansWg.Add(2)
		go func() {
			defer ansWg.Done()
			ans1 = u.do("POST", "/api/me/calls/"+groupAnswerID+"/answer", map[string]any{"device_id": umaApp})
		}()
		go func() {
			defer ansWg.Done()
			ans2 = u2.do("POST", "/api/me/calls/"+groupAnswerID+"/answer", map[string]any{"device_id": umaApp})
		}()
		ansWg.Wait()
		ansOK, ansInProg := 0, 0
		for _, r := range []answer{ans1, ans2} {
			if r.status == 200 {
				ansOK++
			} else if r.status == 409 && r.code() == "answer_in_progress" {
				ansInProg++
			} else {
				t.Fatalf("unexpected concurrent /answer result: %d %s", r.status, r.raw)
			}
		}
		if ansOK != 1 || ansInProg != 1 {
			t.Fatalf("expected 1 winning /answer and 1 answer_in_progress, got ok=%d inProg=%d", ansOK, ansInProg)
		}
		waitFor(t, func() bool { return umaAppPhone.Ringing() })
		// While Uma's waking app device is merely ringing (RolePickup), Carol's phone in the ring group keeps ringing!
		if !p3.Ringing() {
			t.Fatal("pending /answer stopped carol's ringing phone before uma's app answered")
		}
		var ansAudits int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'call.answer_started' AND target_id = ?`, groupAnswerID).Scan(&ansAudits); err != nil || ansAudits != 1 {
			t.Fatalf("answer audit count = %d, err = %v", ansAudits, err)
		}
		if !umaAppPhone.Answer() {
			t.Fatal("umaAppPhone could not answer group call")
		}
		waitFor(t, func() bool { return umaAppPhone.TalksTo(p2) && !p3.Ringing() })
		umaAppPhone.HangUp()
		waitFor(t, func() bool { return p2.Calls() == 0 })

		// 5) Outside caller over trunk:
		// First with an enabled SMS number in DB but NO SMS provider configured -> 409 reply_unavailable and zero orphan conversations.
		if err := db.SetConfig(ctx, "devseed_test_stack", "1"); err != nil {
			t.Fatal(err)
		}
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/chat/sms/numbers", map[string]any{
			"did_id":      didID,
			"destination": map[string]any{"kind": "extension", "id": x201},
		}).want(t, 201, "sms number")

		var extConvsBefore int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM chat_conversations WHERE kind = 'external'`).Scan(&extConvsBefore); err != nil {
			t.Fatal(err)
		}
		trunkPhone.CallIn("+493023125005", asterisk.Party{Name: "Nordlicht", Number: "+493023125417"}, nil)
		waitFor(t, func() bool { return p1.Ringing() })
		noRouteID := u.do("GET", "/api/me/calls", nil).want(t, 200, "trunk call no provider").items()[0].(map[string]any)["id"].(string)
		if a := u.do("POST", "/api/me/calls/"+noRouteID+"/reply", map[string]any{"body": "Back soon"}); a.status != 409 || a.code() != "reply_unavailable" {
			t.Fatalf("reply without SMS provider: %d %s", a.status, a.raw)
		}
		var extConvsAfter int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM chat_conversations WHERE kind = 'external'`).Scan(&extConvsAfter); err != nil || extConvsAfter != extConvsBefore {
			t.Fatalf("orphan external conversation created without SMS provider: before=%d after=%d err=%v", extConvsBefore, extConvsAfter, err)
		}
		trunkPhone.HangUp()
		waitFor(t, func() bool { return !p1.Ringing() })

		// Enable the test SMS provider: national outside caller succeeds over SMS, while spoofed emergency,
		// barred international, and blocked numbers are refused with 409 reply_unavailable.
		owner.do("PATCH", "/api/chat/sms", map[string]any{"provider": "test"}).want(t, 200, "enable test sms")

		for _, badFrom := range []string{"112", "+33639981234", "+493023125999"} {
			trunkPhone.CallIn("+493023125005", asterisk.Party{Number: badFrom}, nil)
			waitFor(t, func() bool { return p1.Ringing() })
			badID := u.do("GET", "/api/me/calls", nil).want(t, 200, "spoofed "+badFrom).items()[0].(map[string]any)["id"].(string)
			if a := u.do("POST", "/api/me/calls/"+badID+"/reply", map[string]any{"body": "No"}); a.status != 409 || a.code() != "reply_unavailable" {
				t.Fatalf("spoofed caller %s was not refused: %d %s", badFrom, a.status, a.raw)
			}
			trunkPhone.HangUp()
			waitFor(t, func() bool { return !p1.Ringing() })
		}

		trunkPhone.CallIn("+493023125005", asterisk.Party{Name: "Nordlicht", Number: "+493023125417"}, nil)
		waitFor(t, func() bool { return p1.Ringing() })
		smsCallID := u.do("GET", "/api/me/calls", nil).want(t, 200, "valid sms trunk call").items()[0].(map[string]any)["id"].(string)
		smsAns := u.do("POST", "/api/me/calls/"+smsCallID+"/reply", map[string]any{"body": "Calling you back shortly."}).
			want(t, 200, "sms reply").data()
		if smsAns["channel"] != "sms" || smsAns["conversation_id"] == "" {
			t.Fatalf("expected sms reply answer, got %v", smsAns)
		}
		waitFor(t, func() bool { return !p1.Ringing() })
		smsConv := u.do("GET", "/api/chat/conversations/"+smsAns["conversation_id"].(string), nil).want(t, 200, "sms conv").data()
		if contact := smsConv["contact"].(map[string]any); contact["address"] != "+493023125417" {
			t.Fatalf("sms sent to wrong contact: %v", contact)
		}
	})
}

type fakeVoicemailApp struct{}

func (a *fakeVoicemailApp) Name() string                                    { return "voicemail" }
func (a *fakeVoicemailApp) Enter(c *engine.Call)                            { _ = c.Answer() }
func (a *fakeVoicemailApp) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (a *fakeVoicemailApp) Timer(*engine.Call, string)                      {}
func (a *fakeVoicemailApp) Leave(*engine.Call)                              {}

// quietLink is an Asterisk that is not there before connected is closed.
type quietLink struct {
	controlLink
	connected chan struct{}
}

func (l quietLink) Run(ctx context.Context) error {
	select {
	case <-l.connected:
		l.Disconnect()
		l.Reconnect()
	case <-ctx.Done():
	}
	<-ctx.Done()
	return nil
}

// A list without a call says that the call is over, so until the server knows
// which calls are up it answers 503, not an empty list (#3346).
func TestOwnCallsAreUnavailableUntilTheServerKnowsThem(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ast := fake.New(intclock.Real(), fake.Options{})
		link := quietLink{controlLink{ast}, make(chan struct{})}
		svc, err := pbx.New(pbx.Options{ConfigDir: t.TempDir(), Source: &controlSource{dir: t.TempDir()}, Control: &pbxControl{}, Link: link})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
		owner := s.setup()
		id := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Olivia Example", "account_id": id}).want(t, 201, "extension")

		if a := owner.do("GET", "/api/me/calls", nil); a.status != 503 || a.code() != "asterisk_unavailable" {
			t.Fatalf("before Asterisk is there: %d %s", a.status, a.raw)
		}
		close(link.connected)
		waitFor(t, func() bool { return owner.do("GET", "/api/me/calls", nil).status == 200 })
		svc.Stop()
		if a := owner.do("GET", "/api/me/calls", nil); a.status != 503 || a.code() != "asterisk_unavailable" {
			t.Errorf("of a server that stops: %d %s", a.status, a.raw)
		}
	})
}
