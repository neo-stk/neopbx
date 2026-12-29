package console

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

// fakeRelay answers registrations and records wakes, answering result.
type fakeRelay struct {
	srv    *httptest.Server
	mu     sync.Mutex
	wakes  []protocol.Wake
	result atomic.Value
}

func newFakeRelay(t *testing.T) *fakeRelay {
	t.Helper()
	f := &fakeRelay{}
	f.result.Store(protocol.Sent)
	serverID := protocol.Handle()
	key := base64.RawURLEncoding.EncodeToString(make([]byte, sha256.Size))
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == protocol.RegisterPath {
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(protocol.Credential{ServerID: serverID, Key: key})
			return
		}
		body, _ := io.ReadAll(r.Body)
		var wake protocol.Wake
		if protocol.Decode(strings.NewReader(string(body)), &wake) != nil {
			http.Error(w, "bad wake", 400)
			return
		}
		f.mu.Lock()
		f.wakes = append(f.wakes, wake)
		f.mu.Unlock()
		result := f.result.Load().(protocol.Result)
		if result != protocol.Sent {
			w.WriteHeader(502)
		}
		_ = json.NewEncoder(w).Encode(protocol.Answer{Result: result})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRelay) sent() []protocol.Wake {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]protocol.Wake(nil), f.wakes...)
}

func pendingState(t *testing.T, device *client, path, handle string) string {
	t.Helper()
	for _, item := range device.do("GET", path+"?handle="+handle, nil).want(t, 200, "pending").items() {
		m := item.(map[string]any)
		if m["handle"] == handle {
			if m["kind"] != "incoming_call" || m["item_id"] != "test" || m["from_name"] != "" || m["from_number"] != "" {
				t.Fatalf("test call item %v", m)
			}
			return m["state"].(string)
		}
	}
	return ""
}

// A person sends a test call to their own app (#859): the wake goes to the
// relay after the delay, the pending item says what became of it, and one
// device may ask once a minute.
func TestATestCallWakesOnlyThePersonsOwnApp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		relay := newFakeRelay(t)
		s, _ := mobileServer(t, db, relay.srv, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": relay.srv.URL, "register": true}).want(t, 200, "register relay")
		department := defaultDepartment(t, owner)
		nora := s.addUser(owner, "nora", department, "user")
		ben := s.addUser(owner, "ben", department, "user")
		phone := s.login("nora", "nora-password", "192.0.2.40")
		other := s.login("ben", "ben-password", "192.0.2.41")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "204", "name": "Nora", "account_id": nora}).want(t, 201, "extension").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "account_id": ben}).want(t, 201, "extension")
		id, password := mobileDevice(t, owner, ext, "Nora phone")
		second, secondPassword := mobileDevice(t, owner, ext, "Nora tablet")
		cred := protocol.Handle() + protocol.Handle()
		phone.headers["X-Neopbx-Sip-Password"] = password
		testPath := "/api/me/devices/" + id + "/push/test"

		// No call registration yet.
		if a := phone.do("POST", testPath, map[string]any{}).want(t, 409, "no call token"); a.code() != "mobile_push_no_call_token" {
			t.Fatalf("code %q", a.code())
		}
		phone.do("PUT", "/api/me/devices/"+id+"/push", pushRegistration(protocol.Android, strings.Repeat("n", 64), cred)).want(t, 200, "register")

		// Only the person's own device, with its SIP password.
		other.headers["X-Neopbx-Sip-Password"] = password
		other.do("POST", testPath, map[string]any{}).want(t, 404, "another person's phone")
		phone.headers["X-Neopbx-Sip-Password"] = "wrong"
		phone.do("POST", testPath, map[string]any{}).want(t, 401, "wrong SIP password")
		phone.headers["X-Neopbx-Sip-Password"] = password
		phone.do("POST", testPath, map[string]any{"delay_seconds": 61}).want(t, 400, "delay too long")
		if len(relay.sent()) != 0 {
			t.Fatal("a refused test call reached the relay")
		}

		test := phone.do("POST", testPath, map[string]any{"delay_seconds": 1}).want(t, 200, "test call").data()
		handle := test["handle"].(string)
		device := s.client("192.0.2.42")
		device.headers["Authorization"] = "Device " + cred
		pending := "/api/me/devices/" + id + "/push/pending"
		if state := pendingState(t, device, pending, handle); state != mobilepush.TestWaiting {
			t.Fatalf("before its time the test call is %q", state)
		}
		waitMobile(t, "the test wake", func() bool { return len(relay.sent()) == 1 })
		if w := relay.sent()[0]; w.Kind != protocol.IncomingCall || w.Handle != handle || w.Platform != protocol.Android {
			t.Fatalf("wake %+v", w)
		}
		waitMobile(t, "the test call sent", func() bool { return pendingState(t, device, pending, handle) == mobilepush.TestSent })

		a := phone.do("POST", testPath, map[string]any{})
		if a.status != 429 || a.code() != "mobile_push_test_too_soon" || a.header.Get("Retry-After") == "" {
			t.Fatalf("a second test call at once: %d %s", a.status, a.raw)
		}

		// A test call the relay refuses says so.
		relay.result.Store(protocol.Refused)
		cred2 := protocol.Handle() + protocol.Handle()
		phone.headers["X-Neopbx-Sip-Password"] = secondPassword
		phone.do("PUT", "/api/me/devices/"+second+"/push", pushRegistration(protocol.Android, strings.Repeat("m", 64), cred2)).want(t, 200, "register tablet")
		handle2 := phone.do("POST", "/api/me/devices/"+second+"/push/test", map[string]any{}).want(t, 200, "tablet test").data()["handle"].(string)
		device2 := s.client("192.0.2.43")
		device2.headers["Authorization"] = "Device " + cred2
		waitMobile(t, "the refused test call", func() bool {
			return pendingState(t, device2, "/api/me/devices/"+second+"/push/pending", handle2) == mobilepush.TestFailed
		})

		// The next registration of each phone says whether its wakes go
		// out, so a phone whose wakes fail stays on SIP (#903).
		again := phone.do("PUT", "/api/me/devices/"+second+"/push", pushRegistration(protocol.Android, strings.Repeat("m", 64), cred2)).want(t, 200, "tablet again").data()
		if again["wakes_failing"] != true {
			t.Fatalf("the tablet's refused wake is not reported: %v", again)
		}
		phone.headers["X-Neopbx-Sip-Password"] = password
		first := phone.do("PUT", "/api/me/devices/"+id+"/push", pushRegistration(protocol.Android, strings.Repeat("n", 64), cred)).want(t, 200, "phone again").data()
		if first["wakes_failing"] != false {
			t.Fatalf("the phone's sent wake is reported as failing: %v", first)
		}
		phone.headers["X-Neopbx-Sip-Password"] = secondPassword

		owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "off"}).want(t, 200, "push off")
		if a := phone.do("POST", "/api/me/devices/"+second+"/push/test", map[string]any{}).want(t, 409, "push off"); a.code() != "mobile_push_off" {
			t.Fatalf("code %q", a.code())
		}
	})
}

// wokenPhone is a server with a call engine, where Nora (204) has a desk phone and
// a sleeping phone app that a call wakes.
type wokenPhone struct {
	*server
	relay        *fakeRelay
	caller, desk *fake.Phone
	asleep       *fake.Phone
	// phone is Nora's session, which registered the app under its id with cred
	phone, owner *client
	app, cred    string
}

func newWokenPhone(t *testing.T, db *store.DB) *wokenPhone {
	t.Helper()
	relay := newFakeRelay(t)
	dir := t.TempDir()
	src := &controlSource{dir: dir}
	ast := fake.New(intclock.Real(), fake.Options{})
	var mobile *mobilepush.Service
	var svc *pbx.Service
	s := newServerWith(t, db, nil, func(o *Options) {
		o.Now = time.Now
		var err error
		mobile, err = mobilepush.New(mobilepush.Options{DB: db, Secret: o.Secret, Now: o.Now, HTTP: relay.srv.Client()})
		if err != nil {
			t.Fatal(err)
		}
		o.MobilePush = mobile
		svc, err = pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast}, Sink: mobile,
			Tune: func(c *engine.Config) { c.Wakeable = mobile.Wakeable }})
		if err != nil {
			t.Fatal(err)
		}
		o.PBX = svc
	})
	svc.Start(context.Background())
	t.Cleanup(svc.Stop)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); mobile.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	owner := s.setup()
	owner.stepUp(ownerPassword)
	owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": relay.srv.URL, "register": true}).want(t, 200, "register relay")
	department := defaultDepartment(t, owner)
	nora := s.addUser(owner, "nora", department, "user")
	phone := s.login("nora", "nora-password", "192.0.2.50")
	ext := owner.do("POST", "/api/extensions", map[string]any{"number": "204", "name": "Nora", "account_id": nora}).want(t, 201, "extension").data()["id"].(string)
	callerExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Caller Example"}).want(t, 201, "caller").data()["id"].(string)
	app, password := mobileDevice(t, owner, ext, "Nora phone")
	desk := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Desk", "kind": "desk_phone"}).want(t, 201, "desk").data()["id"].(string)
	callerDev := owner.do("POST", "/api/devices", map[string]any{"extension_id": callerExt, "name": "Caller desk", "kind": "desk_phone"}).want(t, 201, "caller desk").data()["id"].(string)
	cred := protocol.Handle() + protocol.Handle()
	phone.headers["X-Neopbx-Sip-Password"] = password
	phone.do("PUT", "/api/me/devices/"+app+"/push", pushRegistration(protocol.Android, strings.Repeat("d", 64), cred)).want(t, 200, "register")

	src.mu.Lock()
	src.users = []engine.Extension{{ID: ext, Number: "204", Name: "Nora", DepartmentID: department}, {ID: callerExt, Number: "201", Name: "Caller Example", DepartmentID: department}}
	src.devices = []engine.Device{{ID: app, ExtensionID: ext}, {ID: desk, ExtensionID: ext}, {ID: callerDev, ExtensionID: callerExt}}
	src.mu.Unlock()
	if _, err := svc.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	caller := ast.AddPhone("dev-"+callerDev, asterisk.Party{Name: "Caller Example", Number: "201"}, fake.Behaviour{})
	deskPhone := ast.AddPhone("dev-"+desk, asterisk.Party{Name: "Nora", Number: "204"}, fake.Behaviour{})
	asleep := ast.AddPhone("dev-"+app, asterisk.Party{Name: "Nora", Number: "204"}, fake.Behaviour{})
	asleep.SetOnline(false)
	return &wokenPhone{server: s, owner: owner, relay: relay, caller: caller, desk: deskPhone, asleep: asleep, phone: phone, app: app, cred: cred}
}

// A phone a wake rang declines the call (#860): it stops being offered,
// the person's desk phone rings on, and declining twice or with another
// credential is refused.
func TestAWokenPhoneDeclinesItsCall(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newWokenPhone(t, db)
		s, relay, caller, deskPhone, app, cred := w.server, w.relay, w.caller, w.desk, w.app, w.cred
		caller.Dial("204")
		waitMobile(t, "the desk rings and the phone is woken", func() bool { return deskPhone.Ringing() && len(relay.sent()) == 1 })
		handle := relay.sent()[0].Handle
		declinePath := "/api/me/devices/" + app + "/push/decline"
		pending := "/api/me/devices/" + app + "/push/pending"

		stranger := s.client("192.0.2.51")
		stranger.headers["Authorization"] = "Device " + protocol.Handle() + protocol.Handle()
		stranger.do("POST", declinePath, map[string]any{"handle": handle}).want(t, 401, "another credential")
		session := s.login("nora", "nora-password", "192.0.2.52")
		session.do("POST", declinePath, map[string]any{"handle": handle}).want(t, 401, "a session without the device credential")

		device := s.client("192.0.2.53")
		device.headers["Authorization"] = "Device " + cred
		device.do("POST", declinePath, map[string]any{"handle": handle}).want(t, 200, "decline")
		waitMobile(t, "the call leaves the phone's pending items", func() bool {
			return len(device.do("GET", pending+"?handle="+handle, nil).want(t, 200, "pending").items()) == 0
		})
		if !deskPhone.Ringing() {
			t.Fatal("the desk phone stopped ringing when the woken phone declined")
		}
		if a := device.do("POST", declinePath, map[string]any{"handle": handle}).want(t, 409, "declined twice"); a.code() != "call_not_ringing" {
			t.Fatalf("code %q", a.code())
		}
		// Declined here is no missed call here when the caller gives up.
		caller.HangUp()
		waitMobile(t, "the caller hung up", func() bool { return caller.Calls() == 0 && !deskPhone.Ringing() })
		time.Sleep(200 * time.Millisecond)
		var state string
		if err := db.QueryRow(t.Context(), `SELECT state FROM mobile_push_pending WHERE handle = ?`, handle).Scan(&state); err != nil || state != "closed" {
			t.Fatalf("pending state %q, %v", state, err)
		}
	})
}

// The server restarted while Asterisk checked a phone app: the app counts as
// registered, since the SIP keeper holds its connection, but Asterisk refuses to
// dial it. A call wakes it at once (#3247).
func TestAPhoneAppThatIsNotBackFromARestartIsWoken(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		relay := newFakeRelay(t)
		dir := t.TempDir()
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		var mobile *mobilepush.Service
		var svc *pbx.Service
		s := newServerWith(t, db, nil, func(o *Options) {
			o.Now = time.Now
			var err error
			mobile, err = mobilepush.New(mobilepush.Options{DB: db, Secret: o.Secret, Now: o.Now, HTTP: relay.srv.Client(),
				Registered: func(id string) bool { return svc.OnlineDevices()["dev-"+id] }})
			if err != nil {
				t.Fatal(err)
			}
			o.MobilePush = mobile
			svc, err = pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &noContacts{}, Link: controlLink{ast}, Sink: mobile,
				Kept: func(context.Context) map[string]time.Duration {
					return map[string]time.Duration{"1": 20 * time.Second, "2": 20 * time.Second}
				},
				Tune: func(c *engine.Config) { c.Wakeable, c.Silent = mobile.Wakeable, mobile.Silent }})
			if err != nil {
				t.Fatal(err)
			}
			o.PBX = svc
		})
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); mobile.Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })

		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": relay.srv.URL, "register": true}).want(t, 200, "register relay")
		department := defaultDepartment(t, owner)
		nora := s.addUser(owner, "nora", department, "user")
		phone := s.login("nora", "nora-password", "192.0.2.50")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "204", "name": "Nora", "account_id": nora}).want(t, 201, "extension").data()["id"].(string)
		callerExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Caller Example"}).want(t, 201, "caller").data()["id"].(string)
		app, password := mobileDevice(t, owner, ext, "Nora phone")
		callerDev := owner.do("POST", "/api/devices", map[string]any{"extension_id": callerExt, "name": "Caller desk", "kind": "desk_phone"}).want(t, 201, "caller desk").data()["id"].(string)
		cred := protocol.Handle() + protocol.Handle()
		phone.headers["X-Neopbx-Sip-Password"] = password
		phone.do("PUT", "/api/me/devices/"+app+"/push", pushRegistration(protocol.Android, strings.Repeat("d", 64), cred)).want(t, 200, "register")

		src.mu.Lock()
		src.users = []engine.Extension{{ID: ext, Number: "204", Name: "Nora", DepartmentID: department}, {ID: callerExt, Number: "201", Name: "Caller Example", DepartmentID: department}}
		src.devices = []engine.Device{{ID: app, ExtensionID: ext}, {ID: callerDev, ExtensionID: callerExt}}
		src.mu.Unlock()
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		caller := ast.AddPhone("dev-"+callerDev, asterisk.Party{Name: "Caller Example", Number: "201"}, fake.Behaviour{})
		ast.AddPhone("dev-"+app, asterisk.Party{Name: "Nora", Number: "204"}, fake.Behaviour{}).SetOnline(false)
		ast.Tell(asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "dev-" + app},
			Contact: asterisk.Contact{URI: "sip:dev-" + app + "@203.0.113.10:5060", Status: asterisk.ContactUnreachable}})
		waitMobile(t, "the app to count as registered", func() bool { return svc.OnlineDevices()["dev-"+app] })
		if !mobile.Wakeable(app) {
			t.Error("the app is not wakeable")
		}
		caller.Dial("204")
		waitMobile(t, "the wake", func() bool { return len(relay.sent()) == 1 })
		caller.HangUp()
		waitMobile(t, "the caller hung up", func() bool { return caller.Calls() == 0 })
	})
}

// noContacts is an Asterisk whose list of contacts is empty.
type noContacts struct{ pbxControl }

func (c *noContacts) Command(ctx context.Context, cmd string) (string, error) {
	if _, err := c.pbxControl.Command(ctx, cmd); err != nil || cmd != "pjsip show contacts" {
		return "", err
	}
	return "No objects found.", nil
}

// A call fax detection took from the ringing phones (#1488, #1493): its
// answer by the fax keeps the woken phone's call ringing until the end,
// and the end closes it when the fax brought a page (answered elsewhere,
// no missed call) and makes it missed when it brought none.
func TestAWokenPhonesCallTakenAsAFax(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		relay := newFakeRelay(t)
		s, mobile := mobileServer(t, db, relay.srv, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": relay.srv.URL, "register": true}).want(t, 200, "register relay")
		department := defaultDepartment(t, owner)
		nora := s.addUser(owner, "nora", department, "user")
		phone := s.login("nora", "nora-password", "192.0.2.60")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "204", "name": "Nora", "account_id": nora}).want(t, 201, "extension").data()["id"].(string)
		app, password := mobileDevice(t, owner, ext, "Nora phone")
		cred := protocol.Handle() + protocol.Handle()
		phone.headers["X-Neopbx-Sip-Password"] = password
		phone.do("PUT", "/api/me/devices/"+app+"/push", pushRegistration(protocol.Android, strings.Repeat("f", 64), cred)).want(t, 200, "register")
		device := s.client("192.0.2.61")
		device.headers["Authorization"] = "Device " + cred
		pending := "/api/me/devices/" + app + "/push/pending"
		state := func(handle string) string {
			var st string
			if err := db.QueryRow(t.Context(), `SELECT state FROM mobile_push_pending WHERE handle = ?`, handle).Scan(&st); err != nil {
				t.Fatal(err)
			}
			return st
		}

		for _, c := range []struct {
			name   string
			missed bool
			want   string
		}{
			{"a fax that brought a page", false, "closed"},
			{"a fax without a page", true, "missed"},
		} {
			t.Run(c.name, func(t *testing.T) {
				before := len(relay.sent())
				id := "fax-call-" + c.want
				call := &engine.CallSnapshot{ID: id, WakeDevices: []string{app}, WakeCaller: asterisk.Party{Name: "Nordlicht", Number: "+493023125417"}}
				mobile.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: call})
				waitMobile(t, "the phone is woken", func() bool { return len(relay.sent()) == before+1 })
				handle := relay.sent()[before].Handle
				if len(device.do("GET", pending+"?handle="+handle, nil).want(t, 200, "pending").items()) != 1 {
					t.Fatal("the woken call is not pending")
				}

				// The fax machine answered: the call is still the phone's,
				// whether it was missed is known at its end.
				diverted := &engine.CallSnapshot{ID: id, FaxDiverted: true}
				mobile.Publish(engine.LiveEvent{Type: engine.LiveCallAnswered, At: time.Now(), Call: diverted})
				time.Sleep(200 * time.Millisecond)
				if got := state(handle); got != "ringing" {
					t.Fatalf("after the fax answered the call is %q, want ringing until it ends", got)
				}

				ended := &engine.CallSnapshot{ID: id, FaxDiverted: true, MissedAsFax: c.missed}
				mobile.Publish(engine.LiveEvent{Type: engine.LiveCallEnded, At: time.Now(), Call: ended})
				waitMobile(t, "the call's end", func() bool { return state(handle) == c.want })
				// The ringing notification goes: the phone hears the end.
				waitMobile(t, "the end reaches the phone", func() bool { return len(relay.sent()) == before+2 })
				if w := relay.sent()[before+1]; w.Kind != protocol.EndedElsewhere || w.Handle != handle {
					t.Fatalf("end wake %+v", w)
				}
			})
		}
	})
}

// At an address blocked after failed sign-ins a sleeping app belongs to the
// phones that go on working there: a push wakes it, it reads who calls, and Answer
// takes the call or Decline ends it. Nobody without its credential gets past the
// block, and neither does the app once its sign-in ended.
func TestAWokenAppTakesCallsWhereFailedSignInsBlockedTheAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newWokenPhone(t, db)
		const here = "192.0.2.50" // where Nora signed in
		// Vera has no extension: her app is registered for the account
		w.addUser(w.owner, "vera", defaultDepartment(t, w.owner), "user")
		account := newCredential()
		w.login("vera", "vera-password", here).do("PUT", "/api/me/push", pushRegistration(protocol.Android, strings.Repeat("v", 64), account)).
			want(t, 200, "register Vera's account")
		block := func(address string) {
			t.Helper()
			if err := db.InTx(t.Context(), func(tx *store.Tx) error {
				_, err := security.CreateEntry(t.Context(), tx, w.clock.Now(), security.NewEntry{Action: security.ActionBlock, Address: address, Source: security.SourceWebSignIn})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			w.srv.security.Changed(t.Context())
		}
		block(here)
		// The app sends its device credential and no cookies
		with := func(credential, method, path string, body any) answer {
			c := w.client(here)
			c.headers["Authorization"] = "Device " + credential
			return c.send(method, path, body, "")
		}
		pending, decline := "/api/me/devices/"+w.app+"/push/pending", "/api/me/devices/"+w.app+"/push/decline"
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 403 || a.code() != "address_blocked" {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}
		rings := func() (handle, call string) {
			t.Helper()
			pushes := func() (handles []string) {
				for _, x := range w.relay.sent() {
					if x.Kind == protocol.IncomingCall {
						handles = append(handles, x.Handle)
					}
				}
				return handles
			}
			before := len(pushes())
			w.caller.Dial("204")
			waitMobile(t, "the push", func() bool { return len(pushes()) == before+1 })
			handle = pushes()[before]
			items := with(w.cred, "GET", pending+"?handle="+handle, nil).want(t, 200, "who calls").items()
			if len(items) != 1 || items[0].(map[string]any)["from_name"] != "Caller Example" {
				t.Fatalf("who calls: %v", items)
			}
			return handle, items[0].(map[string]any)["item_id"].(string)
		}

		handle, _ := rings()
		refused("another credential reads", with(newCredential(), "GET", pending+"?handle="+handle, nil))
		refused("another credential declines", with(newCredential(), "POST", decline, map[string]any{"handle": handle}))
		refused("another device's items", with(w.cred, "GET", "/api/me/devices/"+w.app+"1/push/pending", nil))
		refused("the account's items with a device's credential", with(w.cred, "GET", "/api/me/push/pending", nil))
		refused("the credential elsewhere", with(w.cred, "GET", "/api/me", nil))
		refused("no credential", w.client(here).send("GET", pending, nil, ""))
		with(w.cred, "POST", decline, map[string]any{"handle": handle}).want(t, 200, "decline")
		w.caller.HangUp()
		waitMobile(t, "the caller hung up", func() bool { return w.caller.Calls() == 0 })

		_, call := rings()
		w.asleep.SetOnline(true)
		w.phone.do("POST", "/api/me/calls/"+call+"/answer", map[string]any{"device_id": w.app}).want(t, 200, "answer")
		waitMobile(t, "the call at the app", w.asleep.Answer)
		waitMobile(t, "the caller to talk", func() bool { return w.asleep.TalksTo(w.caller) })
		w.caller.HangUp()

		with(account, "GET", "/api/me/push/pending", nil).want(t, 200, "the items of the account's app")
		refused("a device's items with the account's credential", with(account, "GET", pending, nil))

		// The registration is there, but not whose it is
		status := func(s string) {
			t.Helper()
			if _, err := db.Exec(t.Context(), `UPDATE accounts SET status = ? WHERE username IN ('nora', 'vera')`, s); err != nil {
				t.Fatal(err)
			}
		}
		status("disabled")
		refused("the app of a disabled account", with(w.cred, "GET", pending, nil))
		refused("the account's app once it is disabled", with(account, "GET", "/api/me/push/pending", nil))
		status("active")
		with(w.cred, "GET", pending, nil).want(t, 200, "the app of the active account")

		// Many wrong credentials: the address waits, a right one too, and another address does not
		const elsewhere = "192.0.2.51"
		block(elsewhere)
		for range 121 {
			refused("a wrong credential", with(newCredential(), "GET", pending, nil))
		}
		refused("the app after many wrong ones", with(w.cred, "GET", pending, nil))
		there := w.client(elsewhere)
		there.headers["Authorization"] = "Device " + w.cred
		there.send("GET", pending, nil, "").want(t, 200, "the app at another address")

		w.phone.do("POST", "/api/auth/logout", nil).want(t, 200, "sign out")
		refused("the app once it is signed out", func() answer {
			c := w.client(elsewhere)
			c.headers["Authorization"] = "Device " + w.cred
			return c.send("GET", pending, nil, "")
		}())
	})
}

// blockForEmergencies blocks an address as an admin does, on a server whose
// Asterisk lets emergency calls through from there.
func blockForEmergencies(t *testing.T, s *server, db *store.DB, address string) {
	t.Helper()
	if err := db.InTx(t.Context(), func(tx *store.Tx) error {
		_, err := security.CreateEntry(t.Context(), tx, s.clock.Now(), security.NewEntry{Action: security.ActionBlock, Address: address, Source: security.SourceManual})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.srv.security.Changed(t.Context())
	s.srv.security.SetSIPBlocker(&security.SIPBlocker{S: s.srv.security, Reason: security.FirewallOff, InModule: func() bool { return true }})
}

// At a blocked address a woken app reads and answers the call that woke it when
// that is the emergency service calling back, and no other: not a colleague's
// call, not without the wake's handle, not with another device's or for another
// sign-in, and it declines nothing there.
func TestAtABlockedAddressAWokenAppReadsAndAnswersACallBackAlone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		relay := newFakeRelay(t)
		s, mobile := mobileServer(t, db, relay.srv, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": relay.srv.URL, "register": true}).want(t, 200, "register relay")
		department := defaultDepartment(t, owner)
		nora := s.addUser(owner, "nora", department, "user")
		phone, second := s.login("nora", "nora-password", "192.0.2.60"), s.login("nora", "nora-password", "192.0.2.60")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "204", "name": "Nora", "account_id": nora}).want(t, 201, "extension").data()["id"].(string)
		app, password := mobileDevice(t, owner, ext, "Nora phone")
		cred := newCredential()
		phone.headers["X-Neopbx-Sip-Password"] = password
		phone.do("PUT", "/api/me/devices/"+app+"/push", pushRegistration(protocol.Android, strings.Repeat("f", 64), cred)).want(t, 200, "register")
		token, secondToken := phone.token(), second.token()
		device := s.client("192.0.2.60")
		device.headers["Authorization"] = "Device " + cred
		blockForEmergencies(t, s, db, "192.0.2.60")

		wake := func(id string, callsBack ...string) string {
			t.Helper()
			before := len(relay.sent())
			mobile.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: &engine.CallSnapshot{ID: id, WakeDevices: []string{app},
				CallsBackDevices: callsBack, WakeCaller: asterisk.Party{Name: "Nordlicht", Number: "+493023125417"}}})
			waitMobile(t, "the phone is woken", func() bool { return len(relay.sent()) == before+1 })
			return relay.sent()[before].Handle
		}
		pending := func(id, handle string) string { return "/api/me/devices/" + id + "/push/pending?handle=" + handle }
		body := map[string]any{"device_id": app}
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 403 || a.code() != "address_blocked" {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}

		colleague := wake("colleague")
		refused("reads a colleague's call", device.send("GET", pending(app, colleague), nil, ""))
		refused("answers a colleague's call", phone.send("POST", "/api/me/calls/colleague/answer", body, token))

		back := wake("back", app)
		if items := device.do("GET", pending(app, back), nil).want(t, 200, "reads the call back").items(); len(items) != 1 || items[0].(map[string]any)["item_id"] != "back" {
			t.Errorf("the call back: %v", items)
		}
		if a := phone.send("POST", "/api/me/calls/back/answer", body, token); a.code() == "address_blocked" {
			t.Errorf("answers the call back: %d %s", a.status, a.raw)
		}
		refused("reads a colleague's call beside it", device.send("GET", pending(app, colleague), nil, ""))
		refused("reads all its calls", device.send("GET", "/api/me/devices/"+app+"/push/pending", nil, ""))
		refused("reads it as another device", device.send("GET", pending(app+"1", back), nil, ""))
		refused("reads the account's items", device.send("GET", "/api/me/push/pending?handle="+back, nil, ""))
		refused("declines it", device.send("POST", "/api/me/devices/"+app+"/push/decline", map[string]any{"handle": back}, ""))
		refused("another sign-in answers it", second.send("POST", "/api/me/calls/back/answer", body, secondToken))
		refused("answers a colleague's call beside it", phone.send("POST", "/api/me/calls/colleague/answer", body, token))
		refused("takes it elsewhere", phone.send("POST", "/api/me/calls/back/voicemail", nil, token))
		refused("answers it without a sign-in", s.client("192.0.2.60").send("POST", "/api/me/calls/back/answer", body, ""))
		device.headers["Authorization"] = "Device " + newCredential()
		device.do("GET", pending(app, back), nil).want(t, 401, "another credential")

		device.headers["Authorization"] = "Device " + cred
		mobile.Publish(engine.LiveEvent{Type: engine.LiveCallEnded, At: time.Now(), Call: &engine.CallSnapshot{ID: "back"}})
		waitMobile(t, "the app to read that it is over", func() bool {
			items := device.do("GET", pending(app, back), nil).want(t, 200, "the call back that ended").items()
			return len(items) == 1 && items[0].(map[string]any)["state"] == "missed"
		})
	})
}
