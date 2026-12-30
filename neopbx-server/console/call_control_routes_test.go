package console

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The call control routes with a real call engine on the fake Asterisk.
// The engine's directory comes from the model, which the test fills with
// the extensions the API made.

type controlSource struct {
	dir     string
	mu      sync.Mutex
	users   []engine.Extension
	devices []engine.Device
}

func (s *controlSource) Model(context.Context) (pbx.Model, error) {
	cfg, err := config.Load(func(k string) string {
		return map[string]string{"NEOPBX_DATA_DIR": "/srv/neopbx", "NEOPBX_ASTERISK_CONFIG_DIR": s.dir}[k]
	}, nil)
	if err != nil {
		return pbx.Model{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return pbx.Model{Asterisk: pbx.SystemConfig(cfg, "test-only-ari-password-0123456789", pbx.Modules()),
		Extensions: append([]engine.Extension(nil), s.users...), Devices: append([]engine.Device(nil), s.devices...)}, nil
}

// controlLink is the fake Asterisk as the link, with its own event stream
// (calls happen on it), connected once Run starts.
type controlLink struct{ *fake.Fake }

func (l controlLink) Run(ctx context.Context) error {
	l.Disconnect()
	l.Reconnect()
	<-ctx.Done()
	return nil
}

func (l controlLink) Info(context.Context) (ari.Info, error) {
	return ari.Info{Version: "24.0.0", StartedAt: time.Now().Add(time.Hour)}, nil
}

// waitLive polls the live list until a call meets cond.
func waitLive(t *testing.T, c *client, cond func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		for _, it := range c.do("GET", "/api/calls/live", nil).want(t, 200, "live").items() {
			if m := it.(map[string]any); cond(m) {
				return m
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no live call as expected")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCallControlRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{},
			Link: controlLink{ast}})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		uma := s.addUser(owner, "uma", main, "user")
		owner.do("POST", "/api/roles", map[string]any{"key": "watcher", "name": "Watcher", "base_role": "group_admin",
			"permissions": []string{"call.view", "extension.view"}}).want(t, 201, "watcher")
		s.addUser(owner, "gus", main, "watcher")
		ritaID := s.addUser(owner, "rita", main, "receptionist")
		s.addUser(owner, "vic", main, "user")

		ext := func(number, name, account string) string {
			body := map[string]any{"number": number, "name": name}
			if account != "" {
				body["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", body).want(t, 201, "extension "+number).data()["id"].(string)
		}
		x201, x202, x203 := ext("201", "Uma Example", uma), ext("202", "Bob Example", ""), ext("203", "Carol Example", "")
		src.mu.Lock()
		for _, u := range []engine.Extension{{ID: x201, Number: "201", Name: "Uma Example"}, {ID: x202, Number: "202", Name: "Bob Example"},
			{ID: x203, Number: "203", Name: "Carol Example"}} {
			u.DepartmentID = main
			src.users = append(src.users, u)
		}
		src.devices = []engine.Device{{ID: "a1", ExtensionID: x201}, {ID: "b1", ExtensionID: x202}, {ID: "c1", ExtensionID: x203}}
		src.mu.Unlock()
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		a1 := ast.AddPhone("dev-a1", asterisk.Party{Name: "Uma Example", Number: "201"}, fake.Behaviour{})
		b1 := ast.AddPhone("dev-b1", asterisk.Party{Name: "Bob Example", Number: "202"}, fake.Behaviour{AnswerAfter: time.Millisecond})
		c1 := ast.AddPhone("dev-c1", asterisk.Party{Name: "Carol Example", Number: "203"}, fake.Behaviour{})

		umaC := s.login("uma", "uma-password", "192.0.2.171")
		gus := s.login("gus", "gus-password", "192.0.2.172")
		rita := s.login("rita", "rita-password", "192.0.2.173")
		vic := s.login("vic", "vic-password", "192.0.2.174")

		a1.Dial("202")
		call := waitLive(t, umaC, func(m map[string]any) bool { return m["state"] == "talking" })
		id := call["id"].(string)
		if parties := call["parties"].([]any); len(parties) != 2 || call["on_hold"] != false {
			t.Fatalf("live call %v", call)
		}
		path := "/api/calls/" + id

		// Someone who cannot see the call gets 404, also for an unknown id.
		if a := vic.do("POST", path+"/hold", map[string]any{"extension_id": x201}); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("hold by a person outside the call: %d %s", a.status, a.raw)
		}
		if a := umaC.do("POST", "/api/calls/0000000000000000/hold", nil); a.status != 404 {
			t.Errorf("hold of an unknown call: %d %s", a.status, a.raw)
		}
		// Whoever only sees the call may not control another
		// extension's part.
		if a := gus.do("POST", path+"/hold", map[string]any{"extension_id": x201}); a.status != 403 {
			t.Errorf("hold by a watcher: %d %s", a.status, a.raw)
		}

		// Uma holds her own call without a body.
		umaC.do("POST", path+"/hold", nil).want(t, 200, "hold")
		held := waitLive(t, umaC, func(m map[string]any) bool { return m["id"] == id })
		if held["on_hold"] != true || held["held_by"].(map[string]any)["extension"] != "201" {
			t.Errorf("live call after hold %v", held)
		}
		if b1.Hears() != "moh" {
			t.Errorf("bob hears %s while uma holds", b1.Hears())
		}
		// The receptionist acts for uma's extension with call.control.
		if a := rita.do("POST", path+"/resume", map[string]any{"extension_id": x202}); a.code() != "call_held_by_other" {
			t.Errorf("resume for bob, who does not hold: %d %s", a.status, a.raw)
		}
		rita.do("POST", path+"/resume", map[string]any{"extension_id": x201}).want(t, 200, "resume for uma")
		if !a1.TalksTo(b1) {
			t.Error("uma and bob do not talk after resume")
		}

		// Taking the call as a fax: only uma, who is on it, for herself and
		// into her own box; nobody acts for her.
		if a := vic.do("POST", path+"/fax", nil); a.status != 404 {
			t.Errorf("fax by a person outside the call: %d %s", a.status, a.raw)
		}
		if a := rita.do("POST", path+"/fax", map[string]any{"extension_id": x201}); a.status != 400 {
			t.Errorf("fax for another extension: %d %s", a.status, a.raw)
		}
		// Uma has her own box without anyone making it, so the call is
		// refused only because bob's phone is no fax machine: the call
		// stays as it is.
		if a := umaC.do("POST", path+"/fax", nil); a.status != 409 || a.code() != "call_not_faxable" {
			t.Errorf("an internal call taken as fax: %d %s", a.status, a.raw)
		}
		if !a1.TalksTo(b1) {
			t.Error("the refused fax changed the call")
		}

		for _, tc := range []struct {
			body any
			code string
		}{
			{map[string]any{}, "transfer_target_missing"},
			{map[string]any{"number": "203", "call_id": "x"}, "transfer_target_missing"},
			{map[string]any{"number": "999"}, "extension_not_found"},
			{map[string]any{"number": "999", "extension_id": x201}, "transfer_refused"},
			{map[string]any{"number": "203", "extension_id": x203}, "call_party_not_found"},
		} {
			if a := rita.do("POST", path+"/transfer", tc.body); a.code() != tc.code {
				t.Errorf("transfer %v: %d %s, want %s", tc.body, a.status, a.raw, tc.code)
			}
		}
		if a := umaC.do("POST", path+"/merge", map[string]any{"call_id": "0000000000000000"}); a.status != 404 {
			t.Errorf("merge with an unknown call: %d %s", a.status, a.raw)
		}
		// An admin who is signed in as rita sends the call nowhere, except to an
		// emergency number (which the engine refuses this call)
		as := s.login("olivia", ownerPassword, "192.0.2.175")
		as.stepUp(ownerPassword)
		as.do("POST", "/api/impersonation/start", map[string]any{"user_id": ritaID, "reason": "Ticket 42"}).want(t, 200, "sign in as rita")
		if a := as.do("POST", path+"/transfer", map[string]any{"number": "203", "extension_id": x201}); a.status != 403 || a.code() != "not_while_impersonating" {
			t.Errorf("transfer signed in as rita: %d %s", a.status, a.raw)
		}
		if a := as.do("POST", path+"/transfer", map[string]any{"number": "112", "extension_id": x201}); a.code() != "transfer_refused" {
			t.Errorf("transfer to 112 signed in as rita: %d %s", a.status, a.raw)
		}
		if !a1.TalksTo(b1) {
			t.Error("the refused transfers changed the call")
		}
		umaC.do("POST", path+"/transfer", map[string]any{"number": "203"}).want(t, 200, "transfer")
		deadline := time.Now().Add(5 * time.Second)
		for !c1.Ringing() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if !c1.Ringing() || a1.Calls() != 0 {
			t.Fatalf("after the transfer: carol rings %v, uma has %d calls", c1.Ringing(), a1.Calls())
		}
		if got := umaC.do("GET", "/api/calls/live", nil).want(t, 200, "while Carol rings").items(); len(got) != 0 {
			t.Errorf("Uma sees the call she handed on while Carol rings: %v", got)
		}
		if a := umaC.do("POST", path+"/hold", nil); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("uma acts on the call she handed on: %d %s", a.status, a.raw)
		}
		if a := as.do("POST", path+"/divert", map[string]any{"number": "201", "extension_id": x203}); a.status != 403 || a.code() != "not_while_impersonating" || !c1.Ringing() {
			t.Errorf("divert signed in as rita: %d %s, carol rings %v", a.status, a.raw, c1.Ringing())
		}
		if a := as.do("POST", path+"/divert", map[string]any{"number": "112", "extension_id": x203}); a.code() == "not_while_impersonating" || a.code() == "extension_not_found" {
			t.Errorf("divert to 112 signed in as rita: %d %s", a.status, a.raw)
		}
		// Nor may she end it: it is bob's and carol's call now.
		if a := umaC.do("POST", path+"/hangup", nil); a.status != 404 {
			t.Errorf("uma ended the call she handed on: %d %s", a.status, a.raw)
		}

		log := owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit")
		for _, action := range []string{"call.held", "call.resumed", "call.transferred"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		owner.do("POST", path+"/hangup", nil).want(t, 200, "hang up")
	})
}

func TestCallHandlingSettings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		s.addUser(owner, "mona", defaultDepartment(t, owner), "manager")
		mona := s.login("mona", "mona-password", "192.0.2.175")
		got := owner.do("GET", "/api/calling/call-handling", nil).want(t, 200, "read").data()
		if got["music_on_hold_class"] != "default" || got["transfer_ring_seconds"] != float64(20) || got["transfer_ring_back"] != true ||
			got["dial_by_name_per_day"] != float64(30) || got["transfer_code"] != "" {
			t.Errorf("defaults %v", got)
		}
		if a := mona.do("PATCH", "/api/calling/call-handling", map[string]any{"transfer_ring_back": false}); a.status != 403 {
			t.Errorf("a manager changed the settings: %d", a.status)
		}
		for _, tc := range []struct {
			body map[string]any
			code string
		}{
			{map[string]any{"music_on_hold_class": "Office Music"}, "music_class_invalid"},
			{map[string]any{"music_on_hold_class": ""}, "music_class_invalid"},
			{map[string]any{"transfer_ring_seconds": 301}, "setting_out_of_range"},
			{map[string]any{"transfer_ring_seconds": -1}, "setting_out_of_range"},
			{map[string]any{"dial_by_name_per_day": 1001}, "setting_out_of_range"},
			{map[string]any{"dial_by_name_per_day": -1}, "setting_out_of_range"},
			{map[string]any{"transfer_code": "5"}, "transfer_code_invalid"},
			{map[string]any{"transfer_code": "#1234"}, "transfer_code_invalid"},
			// The recording's codes are *1 and *2
			{map[string]any{"transfer_code": "*"}, "transfer_code_taken"},
			{map[string]any{"transfer_code": "*2"}, "transfer_code_taken"},
			{map[string]any{"transfer_code": "*15"}, "transfer_code_taken"},
		} {
			if a := owner.do("PATCH", "/api/calling/call-handling", tc.body); a.status != 400 || a.code() != tc.code {
				t.Errorf("%v: %d %s", tc.body, a.status, a.raw)
			}
		}
		// Only a class that exists (#2297)
		if a := owner.do("PATCH", "/api/calling/call-handling", map[string]any{"music_on_hold_class": "office"}); a.code() != "music_class_not_found" {
			t.Errorf("a class that does not exist: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/music/classes", map[string]any{"name": "office", "sort": "alpha"}).want(t, 201, "class")
		got = owner.do("PATCH", "/api/calling/call-handling", map[string]any{"music_on_hold_class": "office", "transfer_ring_seconds": 25,
			"transfer_ring_back": false, "dial_by_name_per_day": 0, "transfer_code": "#"}).want(t, 200, "change").data()
		if got["music_on_hold_class"] != "office" || got["transfer_ring_seconds"] != float64(25) || got["transfer_ring_back"] != false {
			t.Errorf("after the change %v", got)
		}
		got = owner.do("GET", "/api/calling/call-handling", nil).want(t, 200, "read again").data()
		if got["transfer_ring_seconds"] != float64(25) || got["transfer_ring_back"] != false || got["dial_by_name_per_day"] != float64(0) || got["transfer_code"] != "#" {
			t.Errorf("read back %v", got)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("PATCH", "/api/recordings/settings", map[string]any{"toggle_code": "#1"}); a.status != 400 || a.code() != "transfer_code_taken" {
			t.Errorf("a code of the recording that begins with the transfer code: %d %s", a.status, a.raw)
		}
		log := owner.do("GET", "/api/audit-log?limit=20", nil).want(t, 200, "audit")
		if !strings.Contains(string(log.raw), `"calling.call_handling_updated"`) {
			t.Error("no audit entry")
		}
	})
}
