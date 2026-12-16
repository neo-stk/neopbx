package console

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/relay"
	"github.com/neodeskapp/neopbx/relay/protocol"
	"github.com/neodeskapp/neopbx/relay/pushfake"
)

// A person without an extension registers their phone for the account's
// notices (#1614): message, voicemail and fax wakes reach it, calls never
// do, its switches hold, and the registration ends with the sign-in, with
// the account's disabling, and never passes to the phone's next sign-in.
func TestAPhoneRegistersForTheAccountsNoticesWithoutAnExtension(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		google, fcm := pushfake.Google(t, nil)
		apple, apns := pushfake.Apple(t, nil)
		r, err := relay.New(relay.Options{MasterKey: make([]byte, 32), RegistrationKey: "example", APNS: apns, FCM: fcm, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatal(err)
		}
		up := httptest.NewTLSServer(r.Handler())
		t.Cleanup(up.Close)
		s, mobile := mobileServer(t, db, up, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": up.URL, "register": true, "registration_key": "example"}).want(t, 200, "register relay")
		department := defaultDepartment(t, owner)
		vera := s.addUser(owner, "vera", department, "user")
		veraID, err := strconv.ParseInt(vera, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		phone := s.login("vera", "vera-password", "192.0.2.180")
		credential := protocol.Handle() + protocol.Handle()
		token := strings.Repeat("v", 64)
		phone.do("PUT", "/api/me/push", pushRegistration(protocol.IOSVoIP, strings.Repeat("0b", 32), credential)).want(t, 400, "a call token without a calling device")
		phone.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, "short")).want(t, 400, "a bad credential")
		phone.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, credential)).want(t, 200, "register for the account")
		reader := s.client("192.0.2.181")
		reader.headers["Authorization"] = "Device " + credential
		pending := func(what string) []any {
			return reader.do("GET", "/api/me/push/pending", nil).want(t, 200, what).items()
		}
		faxWakes := func(from int) int {
			n := 0
			for _, req := range google.Requests()[from:] {
				if strings.Contains(string(req.Body), `"fax"`) && strings.Contains(string(req.Body), token) {
					n++
				}
			}
			return n
		}

		mobile.Fax([]int64{veraID}, 41, time.Now())
		waitMobile(t, "fax wake to the account's phone", func() bool { return faxWakes(0) == 1 })
		if items := pending("pending fax"); len(items) != 1 || items[0].(map[string]any)["kind"] != "fax" || items[0].(map[string]any)["item_id"] != "41" {
			t.Fatalf("pending items: %v", items)
		}
		other := s.client("192.0.2.182")
		other.headers["Authorization"] = "Device " + protocol.Handle() + protocol.Handle()
		other.do("GET", "/api/me/push/pending", nil).want(t, 401, "another credential")

		// Faxes off in the app: no fax wake, no item; voicemail still wakes
		body := pushRegistration(protocol.Android, token, credential)
		body.AlertsOff = []protocol.Kind{protocol.Fax}
		phone.do("PUT", "/api/me/push", body).want(t, 200, "faxes off")
		before := len(google.Requests())
		mobile.Fax([]int64{veraID}, 42, time.Now())
		mobile.Message([]int64{veraID}, "c1", time.Now())
		waitMobile(t, "message wake with faxes off", func() bool {
			for _, req := range google.Requests()[before:] {
				if strings.Contains(string(req.Body), `"message"`) {
					return true
				}
			}
			return false
		})
		if n := faxWakes(before); n != 0 {
			t.Errorf("%d fax wakes with faxes off", n)
		}
		if n := len(apple.Requests()); n != 0 {
			t.Errorf("Apple got %d wakes: no iPhone is registered", n)
		}

		// A sign-in that ran out gets nothing, though its row is still there
		if _, err := db.Exec(t.Context(), `UPDATE sessions SET expires_at = ? WHERE account_id = ?`, store.TimeValue(time.Now().Add(-time.Minute)), veraID); err != nil {
			t.Fatal(err)
		}
		before = len(google.Requests())
		mobile.Message([]int64{veraID}, "c-expired", time.Now())
		time.Sleep(200 * time.Millisecond)
		if n := len(google.Requests()) - before; n != 0 {
			t.Errorf("the phone of an expired sign-in got %d wakes", n)
		}
		reader.do("GET", "/api/me/push/pending", nil).want(t, 401, "the phone of an expired sign-in")
		phone = s.login("vera", "vera-password", "192.0.2.180")
		phone.do("PUT", "/api/me/push", body).want(t, 200, "register with the new sign-in")

		// A disabled account gets nothing, and its phone reads nothing
		owner.do("POST", "/api/users/"+vera+"/disable", nil).want(t, 200, "disable vera")
		before = len(google.Requests())
		mobile.Message([]int64{veraID}, "c2", time.Now())
		time.Sleep(200 * time.Millisecond)
		if n := len(google.Requests()) - before; n != 0 {
			t.Errorf("a disabled account's phone got %d wakes", n)
		}
		reader.do("GET", "/api/me/push/pending", nil).want(t, 401, "a disabled account's phone")
		owner.do("POST", "/api/users/"+vera+"/enable", nil).want(t, 200, "enable vera")

		// Sign-out ends the registration; the next sign-in on the phone
		// starts without it
		phone = s.login("vera", "vera-password", "192.0.2.180")
		phone.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, credential)).want(t, 200, "register again")
		mobile.Fax([]int64{veraID}, 43, time.Now())
		waitMobile(t, "fax wake after the new sign-in", func() bool { return len(pending("pending after the new sign-in")) == 1 })
		if a := phone.do("DELETE", "/api/me/push", nil).want(t, 200, "remove"); a.data()["removed"] != true {
			t.Errorf("remove: %s", a.raw)
		}
		reader.do("GET", "/api/me/push/pending", nil).want(t, 401, "after the removal")
		phone.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, credential)).want(t, 200, "register before the sign-out")
		phone.do("POST", "/api/auth/logout", nil).want(t, 200, "sign out")
		reader.do("GET", "/api/me/push/pending", nil).want(t, 401, "after the sign-out")
		before = len(google.Requests())
		mobile.Fax([]int64{veraID}, 44, time.Now())
		time.Sleep(200 * time.Millisecond)
		if n := faxWakes(before); n != 0 {
			t.Errorf("a signed-out phone got %d fax wakes", n)
		}
		next := s.login("vera", "vera-password", "192.0.2.180")
		if a := next.do("DELETE", "/api/me/push", nil).want(t, 200, "nothing to remove"); a.data()["removed"] != false {
			t.Errorf("the next sign-in found a registration: %s", a.raw)
		}
	})
}

// Once the person has an extension, the phone registers its calling device
// with the same alert token (#1614): the device takes the token over, so
// each wake reaches the phone once, through the device.
func TestAPhoneMovesToItsCallingDeviceOnceThePersonHasAnExtension(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		google, fcm := pushfake.Google(t, nil)
		_, apns := pushfake.Apple(t, nil)
		r, err := relay.New(relay.Options{MasterKey: make([]byte, 32), RegistrationKey: "example", APNS: apns, FCM: fcm, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatal(err)
		}
		up := httptest.NewTLSServer(r.Handler())
		t.Cleanup(up.Close)
		s, mobile := mobileServer(t, db, up, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": up.URL, "register": true, "registration_key": "example"}).want(t, 200, "register relay")
		department := defaultDepartment(t, owner)
		vera := s.addUser(owner, "vera", department, "user")
		veraID, err := strconv.ParseInt(vera, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		phone := s.login("vera", "vera-password", "192.0.2.180")
		token := strings.Repeat("w", 64)
		phone.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, protocol.Handle()+protocol.Handle())).want(t, 200, "register for the account")
		faxWakes := func() int {
			n := 0
			for _, req := range google.Requests() {
				if strings.Contains(string(req.Body), `"fax"`) && strings.Contains(string(req.Body), token) {
					n++
				}
			}
			return n
		}
		mobile.Fax([]int64{veraID}, 50, time.Now())
		waitMobile(t, "fax wake to the account's phone", func() bool { return faxWakes() == 1 })

		// The administrator gives her an extension; the app registers the
		// calling device with the phone's token and a new credential
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "206", "name": "Vera", "account_id": vera}).want(t, 201, "extension").data()["id"].(string)
		app, password := mobileDevice(t, owner, ext, "Vera phone")
		cred := protocol.Handle() + protocol.Handle()
		phone.headers["X-Neopbx-Sip-Password"] = password
		phone.do("PUT", "/api/me/devices/"+app+"/push", pushRegistration(protocol.Android, token, cred)).want(t, 200, "register the calling device")

		mobile.Fax([]int64{veraID}, 51, time.Now())
		waitMobile(t, "fax wake through the device", func() bool { return faxWakes() >= 2 })
		time.Sleep(300 * time.Millisecond)
		if n := faxWakes(); n != 2 {
			t.Errorf("the second fax woke the phone %d times, want once", n-1)
		}
		device := s.client("192.0.2.183")
		device.headers["Authorization"] = "Device " + cred
		items := device.do("GET", "/api/me/devices/"+app+"/push/pending", nil).want(t, 200, "the device's items").items()
		if len(items) != 1 || items[0].(map[string]any)["item_id"] != "51" {
			t.Errorf("the device's items: %v", items)
		}
	})
}
