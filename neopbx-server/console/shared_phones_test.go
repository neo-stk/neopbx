package console

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// A shared phone is told to fetch its files when a person logs in or out at
// it, when they roam to another phone and when their keys change, without a
// provisioning window; and its preview names nobody the reader may not see
// (#454).
func TestASharedPhoneIsToldWhoUsesIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		n := &notified{}
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneNotifier = n })
		ctx, cancel := context.WithCancel(context.Background())
		s.srv.Deps().Jobs.Start(ctx)
		defer func() { cancel(); s.srv.Deps().Jobs.Stop() }()
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := owner.do("POST", "/api/departments", map[string]any{"name": "Sales", "number_range_start": "300", "number_range_end": "399"}).want(t, 201, "sales").data()["id"].(string)
		ulf := s.addUser(owner, "ulf", sales, "user")
		phone, desk := deskPhone(t, owner, "290", main, "001565aabb90", "")
		_, desk2 := deskPhone(t, owner, "291", main, "001565aabb91", "")
		_, own := deskPhone(t, owner, "301", sales, "001565aabb92", ulf)
		if _, err := db.Exec(ctx, `UPDATE phones SET window_until = NULL, window_address = ''`); err != nil {
			t.Fatal(err)
		}
		u := s.login("ulf", "ulf-password", "192.0.2.185")
		keys := func(value string) map[string]any {
			return map[string]any{"keys": []any{map[string]any{"kind": "speed_dial", "value": value, "label": "Ulf's bank"}}}
		}
		u.do("PUT", "/api/devices/"+own+"/keys", keys("03023125140")).want(t, 200, "own keys")
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example.com"}).want(t, 200, "address")
		n.take()
		told := func(what string, want ...string) {
			t.Helper()
			for i := range want {
				want[i] = provisioning.NotifyCheckSync + " dev-" + want[i]
			}
			var got []string
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && len(got) < len(want); time.Sleep(20 * time.Millisecond) {
				got = append(got, n.take()...)
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("%s told %v, want %v", what, got, want)
			}
		}
		owner.do("PUT", "/api/hotdesk/devices/"+desk, nil).want(t, 200, "share")
		told("sharing", desk)
		owner.do("PUT", "/api/hotdesk/devices/"+desk2, nil).want(t, 200, "share the second")
		told("sharing the second", desk2)
		ext := u.do("GET", "/api/devices/"+own+"/keys", nil).want(t, 200, "own device").data()["extension_id"].(string)
		u.do("PATCH", "/api/extensions/"+ext+"/hotdesk", map[string]any{"pin": "5931"}).want(t, 200, "own pin")
		owner.do("PATCH", "/api/extensions/"+ext+"/hotdesk", map[string]any{"allowed": true}).want(t, 200, "allow")

		owner.do("POST", "/api/hotdesk/devices/"+desk+"/login", map[string]any{"extension_id": ext}).want(t, 200, "login")
		told("a login", desk)
		preview := func(c *client) string {
			t.Helper()
			return string(c.do("GET", "/api/phones/"+phone+"/config", nil).want(t, 200, "preview").raw)
		}
		if p := preview(owner); !strings.Contains(p, "03023125140") || !strings.Contains(p, "bank") {
			t.Errorf("Ulf's keys are not in the shared phone's file: %s", p)
		}
		u.do("PUT", "/api/devices/"+own+"/keys", keys("03023125141")).want(t, 200, "new own keys")
		told("new keys", desk, own)
		if p := preview(owner); !strings.Contains(p, "03023125141") || strings.Contains(p, "03023125140") {
			t.Error("the shared phone's file does not hold Ulf's new keys alone")
		}
		if v := owner.do("GET", "/api/phones/"+phone, nil).want(t, 200, "phone").data(); v["window_until"] != nil {
			t.Errorf("a login opened the window: %v", v["window_until"])
		}

		owner.do("POST", "/api/hotdesk/devices/"+desk2+"/login", map[string]any{"extension_id": ext}).want(t, 200, "roam")
		told("roaming", desk, desk2)
		if p := preview(owner); strings.Contains(p, "03023125141") || strings.Contains(p, "bank") {
			t.Error("Ulf left the first phone, his keys did not")
		}
		owner.do("DELETE", "/api/hotdesk/devices/"+desk2, nil).want(t, 200, "unshare")
		told("not shared anymore", desk2)
	})
}

// What an idle shared phone may call: emergency numbers alone unless an
// admin says otherwise, and a change of the logout time keeps it.
func TestASharedPhoneSaysWhatItCallsWhileIdle(t *testing.T) {
	s := newServer(t, storetest.Migrated(t), nil)
	owner := s.setup()
	_, desk := deskPhone(t, owner, "290", defaultDepartment(t, owner), "001565aabb90", "")
	put := func(in map[string]any) answer { return owner.do("PUT", "/api/hotdesk/devices/"+desk, in) }
	if got := put(nil).want(t, 200, "share").data()["idle_calls"]; got != "emergency" {
		t.Errorf("a new shared phone calls %v while idle", got)
	}
	put(map[string]any{"idle_calls": "all"}).want(t, 200, "open it")
	if got := put(map[string]any{"logout_time": "18:00"}).want(t, 200, "logout time").data()["idle_calls"]; got != "all" {
		t.Errorf("a new logout time changed what it calls to %v", got)
	}
	if a := put(map[string]any{"idle_calls": "colleagues"}); a.status != 400 || a.code() != "idle_calls_invalid" {
		t.Errorf("an unknown rule: %d %s", a.status, a.raw)
	}
}
