package console

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/relay"
	"github.com/neodeskapp/neopbx/relay/protocol"
	"github.com/neodeskapp/neopbx/relay/pushfake"
)

// When the administrator takes a person's extension away or deletes it
// while the app is closed, the server moves the phone's alert token to the
// sign-in's account registration itself (#1917): the phone keeps its
// message, voicemail and fax wakes, the app reads them with the credential
// it has, and the extension's next holder's wakes never reach it.
func TestAnExtensionTakenAwayLeavesThePhoneItsNotices(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		a := newAccountPush(t, db, nil)
		vera := a.account(t, "vera")
		ben := a.account(t, "ben")
		veraID, benID := strconv.FormatInt(vera, 10), strconv.FormatInt(ben, 10)
		phone := a.s.login("vera", "vera-password", "192.0.2.180")
		token := strings.Repeat("k", 64)
		reader := a.s.client("192.0.2.181")
		pending := func(credential, what string, status int) []any {
			reader.headers["Authorization"] = "Device " + credential
			r := reader.do("GET", "/api/me/push/pending", nil).want(t, status, what)
			if status != 200 {
				return nil
			}
			return r.items()
		}
		device := func(ext, name, token, credential string) string {
			device, password := mobileDevice(t, a.owner, ext, name)
			phone.headers["X-Neopbx-Sip-Password"] = password
			phone.do("PUT", "/api/me/devices/"+device+"/push", pushRegistration(protocol.Android, token, credential)).want(t, 200, "register the calling device")
			delete(phone.headers, "X-Neopbx-Sip-Password")
			return device
		}
		extension := func(number string) string {
			return a.owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": "Vera", "account_id": veraID}).want(t, 201, "extension "+number).data()["id"].(string)
		}
		register := func(number, credential string) string {
			ext := extension(number)
			device(ext, "Vera phone "+number, token, credential)
			return ext
		}

		// An earlier sign-in on the phone registered for the account; the
		// app keeps its credential across sign-ins
		credential := newCredential()
		earlier := a.s.login("vera", "vera-password", "192.0.2.180")
		earlier.do("PUT", "/api/me/push", pushRegistration(protocol.Android, strings.Repeat("j", 64), credential)).want(t, 200, "the earlier sign-in's account registration")
		ext := register("221", credential)
		a.mobile.Fax([]int64{vera}, 70, time.Now())
		waitMobile(t, "fax wake through the device", func() bool { return a.wakes(0, "fax", token) == 1 })

		// Taken away while the app is closed: the next fax still wakes
		// the phone, once, and the app reads it with its credential
		a.owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ""}).want(t, 200, "take the extension away")
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_tokens`); n != 0 {
			t.Errorf("the device kept %d tokens after the phone's moved", n)
		}
		before := len(a.google.Requests())
		a.mobile.Fax([]int64{vera}, 71, time.Now())
		waitMobile(t, "fax wake after the extension went", func() bool { return a.wakes(before, "fax", token) >= 1 })
		time.Sleep(300 * time.Millisecond)
		if n := a.wakes(before, "fax", token); n != 1 {
			t.Errorf("the fax woke the phone %d times, want once", n)
		}
		if items := pending(credential, "the moved registration", 200); len(items) != 1 || items[0].(map[string]any)["item_id"] != "71" {
			t.Errorf("the moved registration's items: %v, want the fax 71 only", items)
		}

		// The extension's next holder: Ben's notices never reach Vera's phone
		a.owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": benID}).want(t, 200, "give the extension to ben")
		before = len(a.google.Requests())
		a.mobile.Fax([]int64{ben}, 72, time.Now())
		a.mobile.Fax([]int64{vera}, 73, time.Now())
		waitMobile(t, "vera's next fax", func() bool { return a.wakes(before, "fax", token) >= 1 })
		time.Sleep(300 * time.Millisecond)
		if n := a.wakes(before, "fax", token); n != 1 {
			t.Errorf("two faxes, one of them Ben's, woke Vera's phone %d times, want once", n)
		}

		// A deleted extension: the phone moves with the calling device's
		// newer credential, the earlier one reads nothing
		newer := newCredential()
		ext = register("222", newer)
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_install_tokens`); n != 0 {
			t.Fatalf("%d account tokens while the device has the phone", n)
		}
		a.owner.do("DELETE", "/api/extensions/"+ext, nil).want(t, 200, "delete the extension")
		before = len(a.google.Requests())
		a.mobile.Fax([]int64{vera}, 74, time.Now())
		waitMobile(t, "fax wake after the extension was deleted", func() bool { return a.wakes(before, "fax", token) == 1 })
		if items := pending(newer, "the registration after the deletion", 200); len(items) != 1 || items[0].(map[string]any)["item_id"] != "74" {
			t.Errorf("items after the deletion: %v, want the fax 74 only", items)
		}
		pending(credential, "the earlier credential", 401)

		// A deleted device of a sign-in with another active calling device:
		// that device takes the phone's wakes, and the account registration
		// stays as it was
		var kept string
		if err := db.QueryRow(t.Context(), `SELECT token_hash FROM mobile_push_install_tokens`).Scan(&kept); err != nil {
			t.Fatal(err)
		}
		ext = extension("223")
		first := device(ext, "Vera phone", strings.Repeat("m", 64), newCredential())
		second := device(ext, "Vera tablet", strings.Repeat("n", 64), newCredential())
		a.owner.do("DELETE", "/api/devices/"+first, nil).want(t, 200, "delete one of two devices")
		var now string
		if err := db.QueryRow(t.Context(), `SELECT token_hash FROM mobile_push_install_tokens`).Scan(&now); err != nil {
			t.Fatal(err)
		}
		if now != kept {
			t.Errorf("a sign-in with another calling device had its account registration's token replaced")
		}

		// Its last device deleted: the account registration takes that
		// device's token
		a.owner.do("DELETE", "/api/devices/"+second, nil).want(t, 200, "delete the last device")
		before = len(a.google.Requests())
		a.mobile.Fax([]int64{vera}, 75, time.Now())
		waitMobile(t, "fax wake after the last device went", func() bool { return a.wakes(before, "fax", strings.Repeat("n", 64)) == 1 })

		// A credential that another account's registration holds stays
		// that account's
		taken := newCredential()
		a.s.login("ben", "ben-password", "192.0.2.182").do("PUT", "/api/me/push", pushRegistration(protocol.Android, strings.Repeat("b", 64), taken)).want(t, 200, "ben's account registration")
		a.owner.do("DELETE", "/api/extensions/"+ext, nil).want(t, 200, "delete the emptied extension")
		ext = register("225", taken)
		a.owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ""}).want(t, 200, "take the last extension away")
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_installs WHERE account_id = ?`, ben); n != 1 {
			t.Errorf("Ben has %d account registrations after Vera's device with his credential went, want 1", n)
		}
	})
}

// Only the alert token moves, and only for a sign-in that goes on: an
// iPhone's VoIP token ends with its calling device, and an app whose
// sign-in ended gets no account registration (#1917).
func TestOnlyAnAlertTokenOfALiveSignInMoves(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		_, apns := pushfake.Apple(t, nil)
		_, fcm := pushfake.Google(t, nil)
		nowFn := time.Now
		r, err := relay.New(relay.Options{MasterKey: make([]byte, 32), APNS: apns, FCM: fcm, Now: func() time.Time { return nowFn() }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatal(err)
		}
		up := httptest.NewTLSServer(r.Handler())
		t.Cleanup(up.Close)
		var mobile *mobilepush.Service
		s := newServerWith(t, db, nil, func(o *Options) {
			nowFn = o.Now
			var err error
			if mobile, err = mobilepush.New(mobilepush.Options{DB: db, Secret: o.Secret, Now: o.Now, HTTP: up.Client()}); err != nil {
				t.Fatal(err)
			}
			o.MobilePush = mobile
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); mobile.Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": up.URL, "register": true}).want(t, 200, "register relay")
		department := defaultDepartment(t, owner)

		// An iPhone app with its calling device, signed in with an app session
		enrol := func(name, number, hex string) (string, string, string) {
			id := s.addUser(owner, name, department, "user")
			ext := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "department_id": department, "account_id": id}).want(t, 201, "extension").data()["id"].(string)
			app := newPhoneApp(s)
			p := passwordTokens(t, app.request("POST", "/api/app/sign-in/password", "", "",
				map[string]any{"username": name, "password": name + "-password", "install": map[string]string{"name": "iPhone", "kind": "mobile"}}))
			sip := app.request("POST", "/api/app/sip-credentials", p.AccessToken, "", nil).want(t, 200, "app sip credentials").data()
			device := sip["device_id"].(string)
			app.headers["X-Neopbx-Sip-Password"] = sip["password"].(string)
			credential := newCredential()
			app.request("PUT", "/api/me/devices/"+device+"/push", p.AccessToken, "", pushRegistration(protocol.IOSVoIP, strings.Repeat(hex+"0", 32), credential)).want(t, 200, "the VoIP token")
			alert := pushRegistration(protocol.IOSAlert, strings.Repeat(hex+"1", 32), credential)
			alert.AlertsOff = []protocol.Kind{protocol.Fax}
			app.request("PUT", "/api/me/devices/"+device+"/push", p.AccessToken, "", alert).want(t, 200, "the alert token, faxes off")
			return id, ext, credential
		}
		tokens := func(platform protocol.Platform, account string) int {
			return countRows(t, db, `SELECT COUNT(*) FROM mobile_push_install_tokens t JOIN mobile_push_installs p ON p.id = t.install_id
				WHERE t.platform = ? AND p.account_id = ?`, string(platform), account)
		}

		vera, ext, credential := enrol("vera", "231", "a")
		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ""}).want(t, 200, "take vera's extension away")
		if n := tokens(protocol.IOSAlert, vera); n != 1 {
			t.Errorf("%d alert tokens in vera's account registration, want 1", n)
		}
		if n := tokens(protocol.IOSVoIP, vera); n != 0 {
			t.Errorf("%d VoIP tokens in vera's account registration, want none", n)
		}
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_tokens`); n != 0 {
			t.Errorf("%d device tokens left after the app's device went", n)
		}
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_installs WHERE account_id = ? AND alert_message = 1 AND alert_voicemail = 1 AND alert_fax = 0`, vera); n != 1 {
			t.Errorf("%d account registrations with the device's switches (faxes off), want 1", n)
		}
		reader := s.client("192.0.2.191")
		reader.headers["Authorization"] = "Device " + credential
		reader.do("GET", "/api/me/push/pending", nil).want(t, 200, "the app's credential reads the account registration")

		// An app that signed out keeps nothing
		olaf, ext, _ := enrol("olaf", "232", "b")
		if _, err := db.Exec(t.Context(), `UPDATE app_sessions SET expires_at = ? WHERE account_id = ?`, store.TimeValue(time.Now().Add(-time.Minute)), olaf); err != nil {
			t.Fatal(err)
		}
		owner.do("DELETE", "/api/extensions/"+ext, nil).want(t, 200, "delete olaf's extension")
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_installs WHERE account_id = ?`, olaf); n != 0 {
			t.Errorf("%d account registrations of a sign-in that ended", n)
		}
	})
}
