package console

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

// endpointSource is a controlSource whose devices have endpoints in Asterisk.
type endpointSource struct {
	*controlSource
	endpoints []astconf.Device
}

func (s *endpointSource) Model(ctx context.Context) (pbx.Model, error) {
	m, err := s.controlSource.Model(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	m.Asterisk.Devices = slices.Clone(s.endpoints)
	return m, err
}

// A phone app in the background whose device was taken away after its
// emergency call is woken when the emergency service calls back, signs in with
// the login it had and takes the call (#2858). It gets the login back for that
// moment only, nobody else gets it, and no wake goes out once its sign-in
// ended.
func TestTheCallBackWakesAnAppWhoseDeviceWasTakenAway(t *testing.T) {
	theCallBackWakesAnAppWhoseDeviceWasTakenAway(t, false)
}

// The same with the phone at an address an admin blocked.
func TestTheCallBackWakesAnAppAtABlockedAddress(t *testing.T) {
	theCallBackWakesAnAppWhoseDeviceWasTakenAway(t, true)
}

func theCallBackWakesAnAppWhoseDeviceWasTakenAway(t *testing.T, blocked bool) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		relay := newFakeRelay(t)
		dir := t.TempDir()
		src := &endpointSource{controlSource: &controlSource{dir: dir}}
		ast := fake.New(intclock.Real(), fake.Options{})
		plan, err := numbering.Get("DE")
		if err != nil {
			t.Fatal(err)
		}
		routing := &engine.Routing{Plan: plan, Trunks: map[string]engine.Trunk{"1": {ID: "1", Enabled: true, Inbound: true, Outbound: true, MainNumber: "+493023125000",
			Domain: "carrier.example", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164, InboundFormat: numbering.FormatE164, InboundSource: "request_uri"}},
			DIDs:      map[string]engine.DID{},
			Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"}}
		var mobile *mobilepush.Service
		var svc *pbx.Service
		var owner atomic.Value
		owner.Store("")
		s := newServerWith(t, db, nil, func(o *Options) {
			var err error
			if mobile, err = mobilepush.New(mobilepush.Options{DB: db, Secret: o.Secret, Now: o.Now, HTTP: relay.srv.Client()}); err != nil {
				t.Fatal(err)
			}
			o.MobilePush = mobile
			svc, err = pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast}, Sink: mobile, Routing: engine.StaticRouting{R: routing},
				Tune: func(c *engine.Config) { c.Wakeable = mobile.Wakeable }})
			if err != nil {
				t.Fatal(err)
			}
			o.PBX = svc
		})
		s.clock.Add(time.Until(s.clock.Now()))
		s.srv.WebCaller().EndCallsThrough(svc)
		svc.SetEmergencyDetails(func(ctx context.Context, id string) pbx.EmergencyDetails {
			return pbx.EmergencyDetails{Owner: owner.Load().(string), Push: mobile.KeptFor(ctx, id)}
		})
		// during runs once in the middle of the next reload of who can be woken
		var during atomic.Pointer[func()]
		mobile.SetKept(func() map[string]json.RawMessage {
			if f := during.Swap(nil); f != nil {
				(*f)()
			}
			return svc.KeptPush()
		})
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); mobile.Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })

		admin := s.setup()
		admin.https = true
		admin.stepUp(ownerPassword)
		admin.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": relay.srv.URL, "register": true}).want(t, 200, "register relay")
		department := defaultDepartment(t, admin)
		vera, ben := s.addUser(admin, "vera", department, "user"), s.addUser(admin, "ben", department, "user")
		ext := admin.do("POST", "/api/extensions", map[string]any{"number": "231", "name": "Vera", "department_id": department, "account_id": vera}).want(t, 201, "extension").data()["id"].(string)
		signIn := func(name string) (*phoneApp, string) {
			app := newPhoneApp(s)
			return app, passwordTokens(t, app.password(name, name+"-password")).AccessToken
		}
		app, access := signIn("vera")
		sip := app.request("POST", "/api/app/sip-credentials", access, "", nil).want(t, 200, "credentials").data()
		device, password := sip["device_id"].(string), sip["password"].(string)
		var session string
		if err := db.QueryRow(ctx, `SELECT app_session_id FROM devices WHERE id = `+device).Scan(&session); err != nil {
			t.Fatal(err)
		}
		owner.Store(vera + ":app:" + session)
		app.headers["X-Neopbx-Sip-Password"] = password
		credential := newCredential()
		app.request("PUT", "/api/me/devices/"+device+"/push", access, "", pushRegistration(protocol.Android, strings.Repeat("v", 64), credential)).want(t, 200, "push")
		delete(app.headers, "X-Neopbx-Sip-Password")

		routing.DIDs["+493023125001"] = engine.DID{Number: "+493023125001", TrunkID: "1", DepartmentID: department, Destination: engine.Ref{Kind: engine.DestinationExtension, ID: ext}}
		apply := func(there bool) {
			t.Helper()
			src.mu.Lock()
			src.users = []engine.Extension{{ID: ext, Number: "231", Name: "Vera", DepartmentID: department}}
			src.devices, src.endpoints = nil, nil
			if there {
				src.devices = []engine.Device{{ID: device, ExtensionID: ext}}
				src.endpoints = []astconf.Device{{ID: device, Extension: "231", DisplayName: "Vera", Password: password, Transport: astconf.TransportWS, WebRTC: true, Codecs: []string{"opus"}}}
			}
			src.mu.Unlock()
			if _, err := svc.Apply(ctx); err != nil {
				t.Fatal(err)
			}
		}
		apply(true)
		phone := ast.AddPhone("dev-"+device, asterisk.Party{Name: "Vera", Number: "231"}, fake.Behaviour{})
		carrier := ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Millisecond})
		waitMobile(t, "the link", svc.Connected)
		phone.Dial("112")
		waitMobile(t, "the emergency call and its device's registration", func() bool { return phone.Calls() == 1 && len(svc.KeptPush()) == 1 })
		// Switched off it keeps what the server knows, as when it is removed
		for _, on := range []bool{false, true} {
			patch := func() {
				admin.do("PATCH", "/api/devices/"+device, map[string]any{"enabled": on}).want(t, 200, "switch the device")
			}
			during.Store(&patch)
			if err := mobile.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
			if !mobile.Wakeable(device) {
				t.Errorf("switched on %v during a reload: the app cannot be woken", on)
			}
			if got := mobile.KeptFor(ctx, device); (len(got) > 2) != on || !on && got != nil {
				t.Fatalf("switched on %v: registration %q", on, got)
			}
		}
		phone.HangUp()
		phone.SetOnline(false)
		admin.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ben}).want(t, 200, "give the extension to ben")
		apply(false)

		credentials := func(app *phoneApp, access, what string, status int) map[string]any {
			t.Helper()
			a := app.request("POST", "/api/app/sip-credentials", access, "", nil).want(t, status, what)
			if status != 200 {
				return nil
			}
			return a.data()
		}
		credentials(app, access, "her app while nobody calls back", 409)
		callIn := func() {
			carrier.CallIn("+493023125001", asterisk.Party{Number: "04066969123"}, nil)
		}
		waitMobile(t, "the app can be woken", func() bool { return mobile.Wakeable(device) })
		callIn()
		waitMobile(t, "the wake", func() bool { return len(relay.sent()) == 1 })
		wake := relay.sent()[0]
		if wake.Kind != protocol.IncomingCall || wake.Token != strings.Repeat("v", 64) {
			t.Fatalf("wake %+v", wake)
		}
		pending := "/api/me/devices/" + device + "/push/pending?handle=" + wake.Handle
		other, otherAccess := signIn("vera")
		reader := s.client("192.0.2.61")
		app.ip = reader.ip
		if blocked {
			blockForEmergencies(t, s, db, reader.ip)
		}
		reader.headers["Authorization"] = "Device " + newCredential()
		reader.do("GET", pending, nil).want(t, 401, "another credential")
		reader.headers["Authorization"] = "Device " + credential
		items := reader.do("GET", pending, nil).want(t, 200, "the item").items()
		if len(items) != 1 || items[0].(map[string]any)["state"] != "ringing" {
			t.Fatalf("items %v", items)
		}
		call := items[0].(map[string]any)["item_id"].(string)

		answer := "/api/me/calls/" + call + "/answer"
		credentials(other, otherAccess, "another phone of hers", 409)
		other.request("POST", answer, otherAccess, "", map[string]any{"device_id": device}).want(t, 409, "another phone of hers answers")
		if got := credentials(app, access, "her app while it is woken", 200); got["device_id"] != device || got["password"] != password {
			t.Fatalf("login of device %v, want %s with its own password", got["device_id"], device)
		}
		phone.SetOnline(true)
		app.request("POST", answer, access, "", map[string]any{"device_id": device}).want(t, 200, "answer")
		waitMobile(t, "the call at her phone", phone.Answer)
		waitMobile(t, "the call to be hers", func() bool { return phone.Calls() == 1 && !phone.Ringing() })
		waitMobile(t, "the login to be hers no more", func() bool {
			return app.request("POST", "/api/app/sip-credentials", access, "", nil).status == 409
		})

		// Signed out, nothing wakes the phone any more
		phone.HangUp()
		carrier.HangUp()
		phone.SetOnline(false)
		if _, err := db.Exec(ctx, `DELETE FROM app_sessions WHERE id = ?`, session); err != nil {
			t.Fatal(err)
		}
		if err := mobile.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		sent := len(relay.sent())
		callIn()
		time.Sleep(300 * time.Millisecond)
		if n := len(relay.sent()); n != sent {
			t.Errorf("%d wakes after the sign-out", n-sent)
		}
	})
}
