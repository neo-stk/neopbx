package console

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/relay"
	"github.com/neodeskapp/neopbx/relay/protocol"
	"github.com/neodeskapp/neopbx/relay/pushfake"
)

// accountPush is a server with an own relay whose provider is the fake
// Google, an owner and the default department. wrap may stand between the
// server and the relay.
type accountPush struct {
	s      *server
	mobile *mobilepush.Service
	google *pushfake.Fake
	owner  *client
	dept   string
}

func newAccountPush(t *testing.T, db *store.DB, wrap func(http.Handler) http.Handler) accountPush {
	t.Helper()
	google, fcm := pushfake.Google(t, nil)
	_, apns := pushfake.Apple(t, nil)
	r, err := relay.New(relay.Options{MasterKey: make([]byte, 32), RegistrationKey: "example", APNS: apns, FCM: fcm, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	h := r.Handler()
	if wrap != nil {
		h = wrap(h)
	}
	up := httptest.NewTLSServer(h)
	t.Cleanup(up.Close)
	s, mobile := mobileServer(t, db, up, nil)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	owner.do("PATCH", pushSettingsPath, map[string]any{"mode": "own", "url": up.URL, "register": true, "registration_key": "example"}).want(t, 200, "register relay")
	return accountPush{s: s, mobile: mobile, google: google, owner: owner, dept: defaultDepartment(t, owner)}
}

// wakes counts the provider's requests of a kind to a token since from.
func (a accountPush) wakes(from int, kind, token string) int {
	n := 0
	for _, req := range a.google.Requests()[from:] {
		if strings.Contains(string(req.Body), `"`+string(kind)+`"`) && strings.Contains(string(req.Body), token) {
			n++
		}
	}
	return n
}

func (a accountPush) account(t *testing.T, name string) int64 {
	t.Helper()
	id, err := strconv.ParseInt(a.s.addUser(a.owner, name, a.dept, "user"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newCredential() string { return protocol.Handle() + protocol.Handle() }

func countRows(t *testing.T, db *store.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A sign-in with an active calling device registers there, never for the
// account: the server refuses with 409 and the device keeps the phone's
// token (#1614).
func TestASignInWithACallingDeviceDoesNotRegisterForTheAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		a := newAccountPush(t, db, nil)
		vera := a.s.addUser(a.owner, "vera", a.dept, "user")
		ext := a.owner.do("POST", "/api/extensions", map[string]any{"number": "206", "name": "Vera", "account_id": vera}).want(t, 201, "extension").data()["id"].(string)
		app, password := mobileDevice(t, a.owner, ext, "Vera phone")
		phone := a.s.login("vera", "vera-password", "192.0.2.180")
		phone.headers["X-Neopbx-Sip-Password"] = password
		token := strings.Repeat("d", 64)
		phone.do("PUT", "/api/me/devices/"+app+"/push", pushRegistration(protocol.Android, token, newCredential())).want(t, 200, "the calling device")
		if r := phone.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, newCredential())); r.status != 409 || r.code() != "mobile_push_has_device" {
			t.Fatalf("an account registration from a sign-in with a calling device: %d %s", r.status, r.raw)
		}
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_tokens WHERE device_id = ?`, app); n != 1 {
			t.Errorf("the calling device has %d tokens after the refused registration, want 1", n)
		}
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_installs`); n != 0 {
			t.Errorf("%d account registrations after the refusal", n)
		}
	})
}

// The account registration of another sign-in takes the token from the
// calling device; the engine's list of wakeable devices follows at once
// (#1614).
func TestAnAccountRegistrationThatTakesADevicesTokenEndsItsCallWakes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		a := newAccountPush(t, db, nil)
		vera := a.s.addUser(a.owner, "vera", a.dept, "user")
		ext := a.owner.do("POST", "/api/extensions", map[string]any{"number": "206", "name": "Vera", "account_id": vera}).want(t, 201, "extension").data()["id"].(string)
		app, password := mobileDevice(t, a.owner, ext, "Vera phone")
		withDevice := a.s.login("vera", "vera-password", "192.0.2.180")
		withDevice.headers["X-Neopbx-Sip-Password"] = password
		token := strings.Repeat("e", 64)
		withDevice.do("PUT", "/api/me/devices/"+app+"/push", pushRegistration(protocol.Android, token, newCredential())).want(t, 200, "the calling device")
		waitMobile(t, "the device wakeable", func() bool { return a.mobile.Wakeable(app) })
		other := a.s.login("vera", "vera-password", "192.0.2.181")
		other.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, newCredential())).want(t, 200, "the account, same token")
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_tokens WHERE device_id = ?`, app); n != 0 {
			t.Fatalf("the device kept the token the account registration took")
		}
		deadline := time.Now().Add(2 * time.Second)
		for a.mobile.Wakeable(app) {
			if time.Now().After(deadline) {
				t.Fatal("the device still counts as wakeable for calls two seconds after its token went")
			}
			time.Sleep(5 * time.Millisecond)
		}
	})
}

// A new sign-in of the app on the same install ends the earlier sign-in's
// account registration with its credential, token and items (#1614).
func TestAnAppSignInAgainEndsTheAccountRegistration(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		// The app's proofs follow the test server's clock: the relay and
		// the push service too, not the wall clock mobileServer uses
		_, apns := pushfake.Apple(t, nil)
		google, fcm := pushfake.Google(t, nil)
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
		a := accountPush{s: s, mobile: mobile, google: google, owner: owner, dept: defaultDepartment(t, owner)}
		vera := a.account(t, "vera")
		app := newPhoneApp(a.s)
		signIn := func() string {
			return passwordTokens(t, app.request("POST", "/api/app/sign-in/password", "", "",
				map[string]any{"username": "vera", "password": "vera-password", "install": map[string]string{"name": "Pixel", "kind": "mobile"}})).AccessToken
		}
		access := signIn()
		cred := newCredential()
		token := strings.Repeat("p", 64)
		app.request("PUT", "/api/me/push", access, "", pushRegistration(protocol.Android, token, cred)).want(t, 200, "the account with the app session")
		a.mobile.Fax([]int64{vera}, 61, time.Now())
		waitMobile(t, "fax wake", func() bool { return a.wakes(0, "fax", token) == 1 })

		signIn()
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_installs`); n != 0 {
			t.Fatalf("%d account registrations after the app signed in again, want 0", n)
		}
		reader := a.s.client("192.0.2.190")
		reader.headers["Authorization"] = "Device " + cred
		reader.do("GET", "/api/me/push/pending", nil).want(t, 401, "the earlier sign-in's credential")
		before := len(a.google.Requests())
		a.mobile.Fax([]int64{vera}, 62, time.Now())
		time.Sleep(300 * time.Millisecond)
		if n := a.wakes(before, "fax", token); n != 0 {
			t.Errorf("the next fax woke the earlier sign-in's token %d times", n)
		}
	})
}

// The calling device and the account register one token at the same
// moment: it ends up in one table, never in both (#1614).
func TestOneTokenRegisteredTwiceAtOnceEndsUpOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		a := newAccountPush(t, db, nil)
		vera := a.s.addUser(a.owner, "vera", a.dept, "user")
		ext := a.owner.do("POST", "/api/extensions", map[string]any{"number": "206", "name": "Vera", "account_id": vera}).want(t, 201, "extension").data()["id"].(string)
		app, password := mobileDevice(t, a.owner, ext, "Vera phone")
		withDevice := a.s.login("vera", "vera-password", "192.0.2.200")
		withDevice.headers["X-Neopbx-Sip-Password"] = password
		without := a.s.login("vera", "vera-password", "192.0.2.201")
		both := 0
		for i := range 40 {
			token := strings.Repeat(string(rune('a'+i%26)), 60) + strconv.Itoa(1000+i)
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				withDevice.do("PUT", "/api/me/devices/"+app+"/push", pushRegistration(protocol.Android, token, newCredential()))
			}()
			go func() {
				defer wg.Done()
				without.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, newCredential()))
			}()
			wg.Wait()
			if countRows(t, db, `SELECT COUNT(*) FROM mobile_push_tokens WHERE device_id = ?`, app) > 0 &&
				countRows(t, db, `SELECT COUNT(*) FROM mobile_push_install_tokens`) > 0 {
				both++
			}
		}
		if both > 0 {
			t.Errorf("the token was in both tables after %d of 40 registrations at once", both)
		}
	})
}

// A wake on its way while the token moves to the calling device is
// dropped, not sent twice: the device's registration came after it, and
// the account registration has the token no more. Its item stays in the
// account registration's list (decision of the review of #1614).
func TestAWakeOnItsWayWhenTheTokenMovesIsDroppedNotDoubled(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		release := make(chan struct{})
		var once sync.Once
		var armed atomic.Bool
		held := make(chan struct{})
		a := newAccountPush(t, db, func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if armed.Load() && r.URL.Path == protocol.WakePath {
					once.Do(func() { close(held); <-release })
				}
				h.ServeHTTP(w, r)
			})
		})
		veraName := "vera"
		vera := a.s.addUser(a.owner, veraName, a.dept, "user")
		veraID, _ := strconv.ParseInt(vera, 10, 64)
		account := a.s.login(veraName, "vera-password", "192.0.2.210")
		token := strings.Repeat("m", 64)
		cred := newCredential()
		account.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, cred)).want(t, 200, "the account")
		// The first fax's send waits at the relay; the second waits behind it
		armed.Store(true)
		a.mobile.Fax([]int64{veraID}, 91, time.Now())
		select {
		case <-held:
		case <-time.After(5 * time.Second):
			t.Fatal("the first fax never reached the relay")
		}
		a.mobile.Fax([]int64{veraID}, 92, time.Now())
		time.Sleep(100 * time.Millisecond)
		// Now the phone's calling device takes the token
		ext := a.owner.do("POST", "/api/extensions", map[string]any{"number": "207", "name": "Vera", "account_id": vera}).want(t, 201, "extension").data()["id"].(string)
		app, password := mobileDevice(t, a.owner, ext, "Vera phone")
		withDevice := a.s.login(veraName, "vera-password", "192.0.2.211")
		withDevice.headers["X-Neopbx-Sip-Password"] = password
		withDevice.do("PUT", "/api/me/devices/"+app+"/push", pushRegistration(protocol.Android, token, newCredential())).want(t, 200, "the calling device takes the token")
		close(release)
		waitMobile(t, "the first fax's wake", func() bool { return a.wakes(0, "fax", token) >= 1 })
		time.Sleep(500 * time.Millisecond)
		if n := a.wakes(0, "fax", token); n != 1 {
			t.Errorf("%d fax wakes reached the token, want 1: the second is dropped, not sent", n)
		}
		reader := a.s.client("192.0.2.212")
		reader.headers["Authorization"] = "Device " + cred
		items := reader.do("GET", "/api/me/push/pending", nil).want(t, 200, "the account registration's items").items()
		ids := []string{}
		for _, it := range items {
			ids = append(ids, it.(map[string]any)["item_id"].(string))
		}
		if !strings.Contains(strings.Join(ids, ","), "92") {
			t.Errorf("the dropped wake's item is not in the account registration's list: %v", ids)
		}
	})
}

// A credential is one registration's: another account's is refused, the
// account's own earlier sign-in gives it up, and the pending route reads
// it only behind "Device " (#1614).
func TestACredentialBelongsToOneRegistration(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		a := newAccountPush(t, db, nil)
		a.account(t, "vera")
		a.account(t, "ben")
		cred := newCredential()
		vera := a.s.login("vera", "vera-password", "192.0.2.220")
		ben := a.s.login("ben", "ben-password", "192.0.2.221")
		vera.do("PUT", "/api/me/push", pushRegistration(protocol.Android, strings.Repeat("s", 64), cred)).want(t, 200, "vera")
		if r := ben.do("PUT", "/api/me/push", pushRegistration(protocol.Android, strings.Repeat("t", 64), cred)); r.status != 409 || r.code() != "mobile_push_credential_taken" {
			t.Errorf("a credential another registration holds: %d %s", r.status, r.raw)
		}
		vera.do("PUT", "/api/me/push", pushRegistration(protocol.Android, strings.Repeat("s", 64), cred)).want(t, 200, "vera again, her own credential")
		// Her next sign-in on the phone keeps the credential the app stored
		again := a.s.login("vera", "vera-password", "192.0.2.224")
		again.do("PUT", "/api/me/push", pushRegistration(protocol.Android, strings.Repeat("s", 64), cred)).want(t, 200, "vera's next sign-in, the same credential")
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_installs`); n != 1 {
			t.Errorf("%d registrations after vera's next sign-in took her credential, want 1", n)
		}
		bare := a.s.client("192.0.2.222")
		bare.headers["Authorization"] = cred
		bare.do("GET", "/api/me/push/pending", nil).want(t, 401, "the credential without Device")
		withPrefix := a.s.client("192.0.2.223")
		withPrefix.headers["Authorization"] = "Device " + cred
		withPrefix.do("GET", "/api/me/push/pending", nil).want(t, 200, "the credential with Device")
	})
}

// The account registration's rows go with the sign-in, a disabled account
// gets no wake and reads no item, and a new credential drops the earlier
// items (#1614).
func TestTheAccountRegistrationEndsWithItsSignInAndItsCredential(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		a := newAccountPush(t, db, nil)
		vera := a.account(t, "vera")
		phone := a.s.login("vera", "vera-password", "192.0.2.230")
		token := strings.Repeat("u", 64)
		first := newCredential()
		phone.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, first)).want(t, 200, "register")
		a.mobile.Fax([]int64{vera}, 101, time.Now())
		waitMobile(t, "fax wake", func() bool { return a.wakes(0, "fax", token) == 1 })
		// A new credential: the earlier items are gone, the earlier credential too
		second := newCredential()
		phone.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, second)).want(t, 200, "a new credential")
		reader := a.s.client("192.0.2.231")
		reader.headers["Authorization"] = "Device " + second
		if items := reader.do("GET", "/api/me/push/pending", nil).want(t, 200, "the new credential's items").items(); len(items) != 0 {
			t.Errorf("a new credential reads the earlier items: %v", items)
		}
		reader.headers["Authorization"] = "Device " + first
		reader.do("GET", "/api/me/push/pending", nil).want(t, 401, "the earlier credential")

		// Disabled in the database, its sessions still there: no wake, no item
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET status = 'disabled' WHERE id = ?`, vera); err != nil {
			t.Fatal(err)
		}
		before := len(a.google.Requests())
		a.mobile.Fax([]int64{vera}, 102, time.Now())
		time.Sleep(300 * time.Millisecond)
		if n := a.wakes(before, "fax", token); n != 0 {
			t.Errorf("a disabled account's fax woke the phone %d times", n)
		}
		reader.headers["Authorization"] = "Device " + second
		reader.do("GET", "/api/me/push/pending", nil).want(t, 401, "a disabled account's credential")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET status = 'active' WHERE id = ?`, vera); err != nil {
			t.Fatal(err)
		}

		// Signed out: its rows are gone, not only hidden
		phone.do("POST", "/api/auth/logout", nil).want(t, 200, "sign out")
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_installs`); n != 0 {
			t.Errorf("%d account registrations after the sign-out", n)
		}
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_install_tokens`); n != 0 {
			t.Errorf("%d tokens of account registrations after the sign-out", n)
		}
	})
}

// An administrator signed in as someone else and an API token may neither
// register nor remove an account registration (#1614).
func TestImpersonationAndAPITokensMayNotRegisterForTheAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		a := newAccountPush(t, db, nil)
		vera := a.s.addUser(a.owner, "vera", a.dept, "manager")
		a.owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": vera, "reason": "Support check"}).want(t, 200, "impersonate")
		for _, m := range []string{"PUT", "DELETE"} {
			if r := a.owner.do(m, "/api/me/push", pushRegistration(protocol.Android, strings.Repeat("r", 64), newCredential())); r.status != 403 || r.code() != "not_while_impersonating" {
				t.Errorf("%s while signed in as someone else: %d %s", m, r.status, r.raw)
			}
		}
		a.owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		owner := a.s.login("vera", "vera-password", "192.0.2.240")
		script := a.s.client("192.0.2.241")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		for _, m := range []string{"PUT", "DELETE"} {
			if r := script.do(m, "/api/me/push", pushRegistration(protocol.Android, strings.Repeat("r", 64), newCredential())); r.status != 403 || r.code() != "token_not_allowed" {
				t.Errorf("%s by an API token: %d %s", m, r.status, r.raw)
			}
		}
		if n := countRows(t, db, `SELECT COUNT(*) FROM mobile_push_installs`); n != 0 {
			t.Errorf("%d account registrations after the refusals", n)
		}
	})
}

// An account in two departments gets each notice once, and with companies
// on, the other company's account's notices never reach it (#1614).
func TestAnAccountInTwoDepartmentsOrCompaniesGetsEachWakeOnce(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				a := newAccountPush(t, db, nil)
				if mode == "companies" {
					a.owner.stepUp(ownerPassword)
					a.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				support := a.s.department(a.owner, "Support")
				vera := a.account(t, "vera")
				if mode == "departments" {
					// With companies an account belongs to one: ben is in the other
					a.owner.do("PUT", "/api/departments/"+support+"/members/"+strconv.FormatInt(vera, 10), map[string]any{"role": "user"}).want(t, 200, "second membership")
				}
				benID, err := strconv.ParseInt(a.s.addUser(a.owner, "ben", support, "user"), 10, 64)
				if err != nil {
					t.Fatal(err)
				}
				phone := a.s.login("vera", "vera-password", "192.0.2.250")
				token := strings.Repeat("x", 64)
				phone.do("PUT", "/api/me/push", pushRegistration(protocol.Android, token, newCredential())).want(t, 200, "register")
				a.mobile.Fax([]int64{vera}, 111, time.Now())
				a.mobile.Fax([]int64{benID}, 112, time.Now())
				waitMobile(t, "vera's wake", func() bool { return a.wakes(0, "fax", token) >= 1 })
				time.Sleep(300 * time.Millisecond)
				if n := a.wakes(0, "fax", token); n != 1 {
					t.Errorf("%d fax wakes reached vera's phone, want her one", n)
				}
			})
		})
	}
}
