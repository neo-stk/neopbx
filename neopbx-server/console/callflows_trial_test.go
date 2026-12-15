package console

import (
	"context"
	"testing"
	"testing/fstest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// "Call my phone" rings the person's own phone through the call engine
// and holds one trial per person at a time (P137): a second one is
// refused while the first rings, and the person may try again once it
// ended, also after an attempt that found no phone online.
func TestCallMyPhoneRingsAndHoldsOneTrialAtATime(t *testing.T) {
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
		me := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		x := owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Olivia Example", "account_id": me}).
			want(t, 201, "extension").data()["id"].(string)
		flow := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Head office"}).want(t, 201, "flow").data()["id"].(string)
		devices := func(online bool) {
			t.Helper()
			src.mu.Lock()
			src.users = []engine.Extension{{ID: x, Number: "205", Name: "Olivia Example", DepartmentID: main}}
			src.devices = nil
			if online {
				src.devices = []engine.Device{{ID: "a1", ExtensionID: x}}
			}
			src.mu.Unlock()
			if _, err := svc.Apply(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		devices(true)
		phone := ast.AddPhone("dev-a1", asterisk.Party{Name: "Olivia Example", Number: "205"}, fake.Behaviour{})
		callMe := func() answer { return owner.do("POST", "/api/call-flows/"+flow+"/call-me", nil) }
		ringing := func(want bool) {
			t.Helper()
			deadline := time.Now().Add(5 * time.Second)
			for phone.Ringing() != want {
				if time.Now().After(deadline) {
					t.Fatalf("the phone rings: %v, want %v", phone.Ringing(), want)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		gone := func(id string) {
			t.Helper()
			deadline := time.Now().Add(5 * time.Second)
			for {
				live := false
				for _, it := range owner.do("GET", "/api/calls/live", nil).want(t, 200, "live").items() {
					live = live || it.(map[string]any)["id"] == id
				}
				if !live {
					return
				}
				if time.Now().After(deadline) {
					t.Fatal("the trial call does not end")
				}
				time.Sleep(10 * time.Millisecond)
			}
		}

		first := callMe().want(t, 200, "first trial").data()["call_id"].(string)
		ringing(true)
		if a := callMe(); a.status != 409 || a.code() != "call_flow_trial_running" {
			t.Errorf("a second trial while the first rings: %d %s", a.status, a.raw)
		}
		// The person declines: the trial is over, and the next one rings.
		phone.HangUp()
		ringing(false)
		gone(first)
		second := callMe().want(t, 200, "trial after the first ended").data()["call_id"].(string)
		ringing(true)
		phone.HangUp()
		ringing(false)
		gone(second)
		// No phone online: refused, and the person is not held.
		devices(false)
		if a := callMe(); a.status != 409 || a.code() != "no_device_online" {
			t.Fatalf("a trial with no phone online: %d %s", a.status, a.raw)
		}
		devices(true)
		third := callMe().want(t, 200, "trial once the phone is back").data()["call_id"].(string)
		ringing(true)
		// The person's own trial is their own call (P147a)
		var handedOn bool
		if err := svc.WithCall(context.Background(), third, func(c *engine.Call) error { handedOn = c.HandedOn(); return nil }); err != nil {
			t.Fatal(err)
		}
		if handedOn {
			t.Error("Call my phone is not the person's own call")
		}
		phone.HangUp()
		ringing(false)
		gone(third)
		// An API token's "Call my phone" is not the person's own call,
		// also a full token of their account (P147a)
		script := s.client("192.0.2.71")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		fourth := script.do("POST", "/api/call-flows/"+flow+"/call-me", nil).want(t, 200, "trial by a token").data()["call_id"].(string)
		ringing(true)
		if err := svc.WithCall(context.Background(), fourth, func(c *engine.Call) error { handedOn = c.HandedOn(); return nil }); err != nil {
			t.Fatal(err)
		}
		if !handedOn {
			t.Error("a token's Call my phone counts as the person's own call")
		}
		phone.HangUp()
	})
}

// A console with a phone system starts only with the call engine's call
// flows: a store of its own has no runtime and would answer every "Call
// my phone" with "This server runs without Asterisk". serve passes the
// engine's (TestServeWithoutAsteriskReachable starts it so).
func TestAConsoleWithAPhoneSystemNeedsTheEnginesCallFlows(t *testing.T) {
	db := storetest.Migrated(t)
	dir := t.TempDir()
	svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: &controlSource{dir: dir}, Control: &pbxControl{},
		Link: controlLink{fake.New(intclock.Real(), fake.Options{})}})
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Config: testServerConfig(t, map[string]string{"NEOPBX_DATA_DIR": t.TempDir(), "NEOPBX_METRICS": "off"}),
		Store: db, Bus: events.NewBus(), I18n: consoleLanguages(t).Copy(),
		WebUI: webui.NewFS(fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}, false),
		Jobs:  jobs.New(), Secret: "a-test-secret-of-length", Version: "9.9.9", PBX: svc}
	if _, err := New(o); err == nil {
		t.Fatal("the console started with a phone system and call flows of its own")
	}
	engineFlows(t, &o)
	if _, err := New(o); err != nil {
		t.Fatalf("the console with the engine's call flows: %v", err)
	}
}
