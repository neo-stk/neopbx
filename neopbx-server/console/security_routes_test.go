package console

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/console/livepush"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

func auditCount(t *testing.T, db *store.DB, action string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTheAddressListCannotLockTheAdminOut(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup() // from 192.0.2.10
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/security/addresses", map[string]any{"action": "block", "address": "192.0.2.0/24"}).
			want(t, 409, "a block of the own network")
		owner.do("POST", "/api/security/addresses", map[string]any{"action": "block", "address": "10.0.0.0/7"}).
			want(t, 400, "a network that is too wide")
		blocked := owner.do("POST", "/api/security/addresses", map[string]any{"action": "block", "address": "198.51.100.0/24", "reason": "Scanner network"}).
			want(t, 201, "block a network").data()
		if blocked["address"] != "198.51.100.0/24" || blocked["source"] != "manual" || blocked["created_by_name"] != "olivia" {
			t.Fatalf("entry %+v", blocked)
		}
		// The blocked network gets 403 everywhere, before any sign-in.
		scanner := s.client("198.51.100.7")
		if a := scanner.send("GET", "/api/auth/state", nil, ""); a.status != 403 || a.code() != "address_blocked" {
			t.Fatalf("blocked API request: %d %s", a.status, a.raw)
		}
		if a := scanner.send("GET", "/", nil, ""); a.status != 403 || !strings.Contains(string(a.raw), "Forbidden") {
			t.Fatalf("blocked page request: %d %s", a.status, a.raw)
		}
		if a := s.client("198.51.101.7").send("GET", "/api/auth/state", nil, ""); a.status != 200 {
			t.Fatalf("another network: %d", a.status)
		}
		// An allow entry wins.
		allow := owner.do("POST", "/api/security/addresses", map[string]any{"action": "allow", "address": "198.51.100.7"}).want(t, 201, "allow").data()
		if a := scanner.send("GET", "/api/auth/state", nil, ""); a.status != 200 {
			t.Fatalf("an allowed address in a blocked network: %d", a.status)
		}
		check := owner.do("POST", "/api/security/addresses/check", map[string]any{"address": "198.51.100.7"}).want(t, 200, "check").data()
		if check["action"] != "allow" || check["entry_id"] != allow["id"] {
			t.Fatalf("check %+v", check)
		}
		// The owner's own address: allowed, then a block over it, then the
		// allow entry cannot go.
		own := owner.do("POST", "/api/security/addresses", map[string]any{"action": "allow", "address": "192.0.2.10"}).want(t, 201, "allow own").data()
		owner.do("POST", "/api/security/addresses", map[string]any{"action": "block", "address": "192.0.2.0/24"}).want(t, 201, "block with the own address allowed")
		owner.do("DELETE", "/api/security/addresses/"+own["id"].(string), nil).want(t, 409, "remove the allow entry that keeps the owner in")
		list := owner.do("GET", "/api/security/addresses?action=block", nil).want(t, 200, "list blocks")
		if n := len(list.items()); n != 2 {
			t.Fatalf("blocks %d: %s", n, list.raw)
		}
		owner.do("DELETE", "/api/security/addresses/"+blocked["id"].(string), nil).want(t, 200, "unblock")
		if a := s.client("198.51.100.8").send("GET", "/api/auth/state", nil, ""); a.status != 200 {
			t.Fatalf("after the unblock: %d", a.status)
		}
		for action, want := range map[string]int{"security.address_added": 4, "security.address_removed": 1} {
			if n := auditCount(t, db, action); n != want {
				t.Errorf("%s: %d audit entries, want %d", action, n, want)
			}
		}
	})
}

func TestFailedSignInsBlockAnAddressForTheWholeConsole(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/security/settings", map[string]any{"web_failures": 3, "web_window_seconds": 600, "web_block_seconds": 3600}).
			want(t, 200, "thresholds")
		guesser := s.client("203.0.113.9")
		for i := range 3 {
			a := guesser.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": "guess"})
			if a.status != 401 && !(i == 2 && a.status == 403) {
				t.Fatalf("guess %d: %d %s", i, a.status, a.raw)
			}
		}
		if a := guesser.send("GET", "/api/auth/state", nil, ""); a.status != 403 || a.code() != "address_blocked" {
			t.Fatalf("after three failed sign-ins: %d %s", a.status, a.raw)
		}
		// The right password from there does not help any more; another
		// address still signs in.
		if a := guesser.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}); a.status != 403 {
			t.Fatalf("right password from a blocked address: %d", a.status)
		}
		s.login("olivia", ownerPassword, "203.0.113.200")
		events := owner.do("GET", "/api/security/events?kind=blocked", nil).want(t, 200, "events").items()
		if len(events) != 1 || events[0].(map[string]any)["service"] != "web" || events[0].(map[string]any)["username"] != "olivia" {
			t.Fatalf("events %+v", events)
		}
		// The owner signed in from 192.0.2.10 and is spared there.
		for range 5 {
			s.client("192.0.2.10").do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": "typo"})
		}
		if a := owner.send("GET", "/api/auth/state", nil, ""); a.status != 200 {
			t.Fatalf("a known address was blocked: %d", a.status)
		}
		if n := auditCount(t, db, "security.address_blocked"); n != 1 {
			t.Errorf("audit entries %d", n)
		}
	})
}

func TestSecurityRoutesNeedServerConfigAndAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "mia", dept, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.20")
		for _, path := range []string{"/api/security/addresses", "/api/security/settings", "/api/security/call-limits", "/api/security/password-policy"} {
			mia.do("GET", path, nil).want(t, 403, "a manager reads "+path)
		}
		// A browser session needs a step-up for changes.
		if a := owner.do("POST", "/api/security/addresses", map[string]any{"action": "block", "address": "203.0.113.1"}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/security/call-limits", map[string]any{"allowed_countries": []string{"43", "999"}}).want(t, 400, "an unknown country code")
		lim := owner.do("PUT", "/api/security/call-limits", map[string]any{"allowed_countries": []string{"43"}, "max_outbound_calls": 2}).
			want(t, 200, "server limits").data()
		owner.do("PUT", "/api/security/call-limits/departments/999999", map[string]any{"max_outbound_calls": 1}).want(t, 404, "an unknown department")
		lim = owner.do("PUT", "/api/security/call-limits/departments/"+dept, map[string]any{"max_outbound_calls": 1}).want(t, 200, "department limits").data()
		d := lim["departments"].([]any)[0].(map[string]any)
		eff := d["effective"].(map[string]any)
		if eff["max_outbound_calls"] != float64(1) || eff["allowed_countries"].([]any)[0] != "43" {
			t.Fatalf("effective limits %+v", d)
		}
		if n := auditCount(t, db, "security.department_call_limits_changed"); n != 1 {
			t.Errorf("audit entries %d", n)
		}
	})
}

func TestThePasswordRulesApplyToNewPasswords(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "ben", dept, "user") // password "ben-password" before the rules
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/security/password-policy", map[string]any{"min_length": 12, "require_mixed_case": true, "require_digit": false,
			"require_symbol": false, "refuse_common": true, "refuse_username": true}).want(t, 200, "rules")
		a := owner.do("POST", "/api/users", map[string]any{"username": "lena", "password": "lena-password-x", "role": "user", "department_id": dept})
		if a.status != 400 || a.code() != "password_policy" {
			t.Fatalf("a password without upper case: %d %s", a.status, a.raw)
		}
		if msg, _ := a.body["error"].(string); !strings.Contains(msg, "upper") {
			t.Errorf("message %q", msg)
		}
		owner.do("POST", "/api/users", map[string]any{"username": "lena", "password": "Lena-Weber-Phone", "role": "user", "department_id": dept}).
			want(t, 400, "a password with the username")
		owner.do("POST", "/api/users", map[string]any{"username": "lena", "password": "Correct-Horse-Battery", "role": "user", "department_id": dept}).
			want(t, 201, "a good password")
		// Ben's old password still signs in and flags his account.
		ben := s.login("ben", "ben-password", "192.0.2.30")
		weak := owner.do("GET", "/api/security/weak-passwords", nil).want(t, 200, "weak passwords").items()
		if len(weak) != 1 || weak[0].(map[string]any)["username"] != "ben" {
			t.Fatalf("weak %+v", weak)
		}
		ben.do("PUT", "/api/me/password", map[string]any{"current_password": "ben-password", "new_password": "short-but-ok"}).
			want(t, 400, "a change to a weak password")
		ben.do("PUT", "/api/me/password", map[string]any{"current_password": "ben-password", "new_password": "Purple-Kettle-Morning"}).
			want(t, 200, "a change to a good password")
		if weak := owner.do("GET", "/api/security/weak-passwords", nil).want(t, 200, "weak passwords").items(); len(weak) != 0 {
			t.Fatalf("still flagged after the change: %+v", weak)
		}
	})
}

// A bulk remove takes the picked entries or a whole source, all or none,
// and never the allow entry that keeps the admin in.
func TestManyAddressesGoAtOnceWithoutLockingTheAdminOut(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup() // from 192.0.2.10
		const path = "/api/security/addresses/remove"
		if a := owner.do("POST", path, map[string]any{"source": "manual"}); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		add := func(action, address string) string {
			t.Helper()
			return owner.do("POST", "/api/security/addresses", map[string]any{"action": action, "address": address}).want(t, 201, address).data()["id"].(string)
		}
		total := func() float64 {
			t.Helper()
			return owner.do("GET", "/api/security/addresses", nil).want(t, 200, "list").data()["total"].(float64)
		}
		own := add("allow", "192.0.2.10")
		network := add("block", "192.0.2.0/24")
		a, b := add("block", "198.51.100.7"), add("block", "198.51.100.8")
		err := db.InTx(context.Background(), func(tx *store.Tx) error {
			for _, address := range []string{"203.0.113.5", "203.0.113.6"} {
				if _, err := security.CreateEntry(context.Background(), tx, time.Now(), security.NewEntry{Action: security.ActionBlock, Address: address,
					Source: security.SourceSIPPassword}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, body := range []map[string]any{{}, {"ids": []string{a}, "source": "manual"}, {"source": "weather"}} {
			if a := owner.do("POST", path, body); a.status != 400 || a.code() != "security_selection_invalid" {
				t.Errorf("%v: %d %s", body, a.status, a.raw)
			}
		}
		owner.do("POST", path, map[string]any{"ids": []string{own, a}}).want(t, 409, "the allow entry that keeps the owner in")
		owner.do("POST", path, map[string]any{"source": "manual"}).want(t, 200, "a source with the allow entry and the block it is for")
		if n := total(); n != 2 {
			t.Fatalf("%v entries stay, want the 2 automatic ones", n)
		}
		// One that is gone already does not stop the rest
		if got := owner.do("POST", path, map[string]any{"source": "sip_password"}).want(t, 200, "a source").data()["removed"]; got != float64(2) {
			t.Errorf("removed %v", got)
		}
		c := add("block", "198.51.100.9")
		if got := owner.do("POST", path, map[string]any{"ids": []string{b, network, c}}).want(t, 200, "ids").data()["removed"]; got != float64(1) || total() != 0 {
			t.Errorf("removed %v, %v stay", got, total())
		}
		if n := auditCount(t, db, "security.addresses_removed"); n != 3 {
			t.Errorf("%d audit entries, want 3", n)
		}
	})
}

// An address blocked after failed SIP requests keeps the console and the
// web caller, whose calls reach Asterisk from the server itself.
func TestABlockAfterFailedSIPRequestsLeavesTheWebCallerOpen(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, devices, _ := webCallerServer(t, db)
		web := httptest.NewServer(s.srv)
		t.Cleanup(web.Close)
		owner := s.setup()
		devices.Add(accountID(t, owner), "web1", "201", "Olivia", "pw-web1")
		ctx := context.Background()
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			_, err := security.CreateEntry(ctx, tx, s.clock.Now(), security.NewEntry{Action: security.ActionBlock, Address: "192.0.2.10",
				Source: security.SourceSIPPassword, ExpiresAt: s.clock.Now().Add(time.Hour)})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		s.srv.security.Changed(ctx)
		if !s.srv.security.Check("192.0.2.10").Blocked() {
			t.Fatal("the address is not blocked for SIP")
		}
		owner.do("GET", "/api/me", nil).want(t, 200, "the console")
		owner.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "the web caller's credentials")
		s.login("olivia", ownerPassword, "192.0.2.10")
		if status := socketFrom(t, web.URL, owner, "/ws/sip?device=web1"); status != http.StatusSwitchingProtocols {
			t.Errorf("the web caller's socket: %d", status)
		}
	})
}

// socketFrom opens a socket of the console with a client's cookies and from
// its address, and returns the status of the answer.
func socketFrom(t *testing.T, base string, c *client, path string) int {
	t.Helper()
	h := http.Header{"Origin": {base}, "X-Forwarded-For": {c.ip}}
	for _, ck := range c.cookies {
		h.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+path, &websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"sip"}})
	if err != nil {
		if resp == nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	_ = conn.CloseNow()
	return resp.StatusCode
}

// After failed sign-ins from an address, whoever is signed in there goes on
// with the console, the web caller and the app, which also renews its
// sign-in. Nobody signs in or proves a password from there, with a session
// or without one. An admin's block shuts everybody out.
func TestFailedSignInsLeaveInWhoeverIsSignedInAtTheAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, devices, _ := webCallerServer(t, db)
		web := httptest.NewServer(s.srv)
		t.Cleanup(web.Close)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "mia", dept, "user")
		s.addUser(owner, "ben", dept, "user")
		mia, ben := s.login("mia", "mia-password", "192.0.2.60"), s.login("ben", "ben-password", "192.0.2.60")
		devices.Add(accountID(t, mia), "web7", "207", "Mia", "pw-web7")
		app := newPhoneApp(s)
		app.ip = "192.0.2.60"
		pair := passwordTokens(t, app.password("mia", "mia-password"))
		script := s.client("192.0.2.60")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		ben.do("POST", "/api/auth/logout", nil).want(t, 200, "sign out")
		block := func(address, source string) {
			t.Helper()
			ctx := context.Background()
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				_, err := security.CreateEntry(ctx, tx, s.clock.Now(), security.NewEntry{Action: security.ActionBlock, Address: address, Source: source})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			s.srv.security.Changed(ctx)
		}
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 403 || a.code() != "address_blocked" {
				t.Errorf("%s: %d %s, want 403 address_blocked", what, a.status, a.raw)
			}
		}
		block("192.0.2.60", security.SourceWebSignIn)

		mia.do("GET", "/api/me", nil).want(t, 200, "signed in")
		mia.send("GET", "/phone", nil, "").want(t, 200, "a page while signed in")
		mia.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "the web caller's credentials")
		if status := socketFrom(t, web.URL, mia, "/ws/sip?device=web7"); status != http.StatusSwitchingProtocols {
			t.Errorf("the web caller's socket: %d", status)
		}
		app.request("GET", "/api/me", pair.AccessToken, "", nil).want(t, 200, "the app")
		app.refresh(pair.RefreshToken).want(t, 200, "the app renews its sign-in")
		if a := app.refresh("not-a-refresh-token"); a.status != 401 {
			t.Errorf("a renewal without a refresh token that holds: %d %s", a.status, a.raw)
		}

		login := map[string]any{"username": "olivia", "password": ownerPassword}
		stranger, stale := s.client("192.0.2.60"), s.client("192.0.2.60")
		stale.cookies["neopbx.sid"] = &http.Cookie{Name: "neopbx.sid", Value: "no-session"}
		for what, c := range map[string]*client{"nobody signed in": stranger, "a cookie without a session": stale, "signed out": ben} {
			refused(what, c.send("GET", "/api/auth/state", nil, ""))
			refused(what+", sign-in", c.send("POST", "/api/auth/login", login, ""))
			if a := c.send("GET", "/phone", nil, ""); a.status != 403 {
				t.Errorf("%s, a page: %d", what, a.status)
			}
			if status := socketFrom(t, web.URL, c, "/ws/sip?device=web7"); status == http.StatusSwitchingProtocols {
				t.Errorf("%s: the web caller's socket opened", what)
			}
		}
		refused("a step-up through a provider", mia.send("GET", "/api/auth/oidc/step-up", nil, ""))
		refused("a password change", mia.do("PUT", "/api/me/password", map[string]any{"current_password": "mia-password", "new_password": "mia-password-2"}))
		refused("an API token", script.do("GET", "/api/me", nil))
		script.cookies["neopbx.sid"] = mia.cookies["neopbx.sid"]
		refused("an API token beside a session's cookie", script.do("GET", "/api/me", nil))
		script.bearer = "npt_none_none"
		refused("a wrong API token beside a session's cookie", script.do("GET", "/api/me", nil))
		refused("an app's sign-in", app.password("mia", "mia-password"))
		if status := socketFrom(t, web.URL, mia, sbc.SocketPath); status != 403 {
			t.Errorf("another socket: %d", status)
		}
		token := mia.token()
		for path, body := range map[string]any{
			"/api/auth/login": login, "/api/auth/password-reset": map[string]any{"username": "olivia"},
			"/api/app/step-up": map[string]any{"password": "mia-password"}, "/api/app/sign-in/password": login,
			"/api//auth/login": login, "/api/setup": login, "/api/auth/password-links/x": map[string]any{"password": "mia-password-2"},
		} {
			if a := mia.send("POST", path, body, token); a.status != 403 || a.code() != "address_blocked" {
				t.Errorf("%s while signed in: %d %s, want 403 address_blocked", path, a.status, a.raw)
			}
		}

		block("192.0.2.0/26", security.SourceManual)
		refused("signed in at an address an admin blocked", mia.send("GET", "/api/me", nil, ""))
		refused("the app there", app.request("GET", "/api/me", pair.AccessToken, "", nil))
		if status := socketFrom(t, web.URL, mia, "/ws/sip?device=web7"); status != 403 {
			t.Errorf("the web caller's socket there: %d", status)
		}
	})
}

// At an address an admin blocked, whoever is signed in reaches what an
// emergency call needs once Asterisk's module lets one through: the web
// caller's page and login, the app's renewal and login, and the SIP socket.
// Everything else stays refused, and so does everybody without a sign-in.
// Before the module does, nothing is open there.
func TestAtAnAddressAnAdminBlockedWhoeverIsSignedInReachesAnEmergencyCallAlone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, devices, _ := webCallerServer(t, db)
		web := httptest.NewServer(s.srv)
		t.Cleanup(web.Close)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/media/settings", map[string]any{"turn_server": "turn.example.net", "turn_secret": "test-only-turn-secret", "turn_transports": []string{"tls"}}).want(t, 200, "a relay")
		department := defaultDepartment(t, owner)
		owner.do("POST", "/api/outbound-rules", map[string]any{"name": "Outside line", "department_id": department, "prefix": "9", "strip_digits": 1, "trunk_ids": []string{newTrunk(t, owner)}}).want(t, 201, "an outside line")
		id := s.addUser(owner, "mia", department, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "207", "name": "Mia", "account_id": id}).want(t, 201, "Mia's extension")
		mia, stranger := s.login("mia", "mia-password", "192.0.2.60"), s.client("192.0.2.60")
		devices.Add(accountID(t, mia), "web7", "207", "Mia", "pw-web7")
		app := newPhoneApp(s)
		app.ip = "192.0.2.60"
		pair := passwordTokens(t, app.password("mia", "mia-password"))
		token := mia.token()
		ctx := context.Background()
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			_, err := security.CreateEntry(ctx, tx, s.clock.Now(), security.NewEntry{Action: security.ActionBlock, Address: "192.0.2.60", Source: security.SourceManual})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		sec := s.srv.security
		sec.Changed(ctx)
		var module atomic.Bool
		sec.SetSIPBlocker(&security.SIPBlocker{S: sec, Reason: security.FirewallOff, InModule: module.Load})
		const socket = "/ws/sip?device=web7"
		blocked := func(a answer) bool {
			return a.status == 403 && (a.code() == "address_blocked" || string(a.raw) == "Forbidden\n")
		}

		for _, open := range []bool{false, true} {
			module.Store(open)
			for _, path := range []string{"/phone", "/console-boot.js", "/api/console/bootstrap", "/api/console/strings/en", "/api/webcaller/me", "/api/media/ice-servers", "/api/emergency/numbers"} {
				if a := mia.send("GET", path, nil, ""); blocked(a) == open {
					t.Errorf("the module holds the list %v: GET %s: %d %s", open, path, a.status, a.raw)
				}
				if a := stranger.send("GET", path, nil, ""); !blocked(a) {
					t.Errorf("GET %s without a sign-in: %d", path, a.status)
				}
			}
			if a := mia.send("POST", "/api/webcaller/credentials", nil, token); blocked(a) == open {
				t.Errorf("the module holds the list %v: the web caller's login: %d %s", open, a.status, a.raw)
			}
			if a := app.request("POST", "/api/app/sip-credentials", pair.AccessToken, "", nil); blocked(a) == open {
				t.Errorf("the module holds the list %v: the app's login: %d %s", open, a.status, a.raw)
			}
			for who, a := range map[string]answer{"web caller": mia.send("GET", "/api/media/ice-servers", nil, ""), "app": app.request("GET", "/api/media/ice-servers", pair.AccessToken, "", nil)} {
				if blocked(a) == open || open && !strings.Contains(string(a.raw), "turns:turn.example.net") {
					t.Errorf("the module holds the list %v: the %s's relay: %d %s", open, who, a.status, a.raw)
				}
			}
			for number, emergency := range map[string]bool{"9112": true, "202": false} {
				dialled := map[string]any{"number": number}
				for who, a := range map[string]answer{"web caller": mia.send("POST", "/api/emergency/check", dialled, token), "app": app.request("POST", "/api/emergency/check", pair.AccessToken, "", dialled)} {
					if blocked(a) == open || open && a.data()["emergency"] != emergency {
						t.Errorf("the module holds the list %v: the %s asks for %s: %d %s", open, who, number, a.status, a.raw)
					}
				}
				if a := stranger.send("POST", "/api/emergency/check", dialled, ""); !blocked(a) {
					t.Errorf("the question without a sign-in: %d %s", a.status, a.raw)
				}
			}
			if status := socketFrom(t, web.URL, mia, socket); (status == http.StatusSwitchingProtocols) != open {
				t.Errorf("the module holds the list %v: the SIP socket: %d", open, status)
			}
			if status := socketFrom(t, web.URL, stranger, socket); status != 403 && status != 401 {
				t.Errorf("the SIP socket without a sign-in: %d", status)
			}
			for _, r := range []struct {
				method, path string
				body         any
			}{
				{"GET", "/", nil}, {"GET", "/admin", nil}, {"GET", "/phone/history", nil}, {"GET", "/api/me", nil}, {"GET", "/api/calls", nil}, {"GET", "/api/auth/state", nil},
				{"GET", "/api/media/settings", nil}, {"PUT", "/api/media/settings", map[string]any{"stun_server": "stun.example.com:3478"}}, {"POST", "/api/media/ice-servers", nil},
				{"GET", "/api/emergency", nil}, {"PUT", "/api/emergency", map[string]any{}}, {"POST", "/api/emergency/dry-run", map[string]any{"number": "112"}}, {"GET", "/api/emergency/check", nil}, {"GET", "/api/me/calls", nil},
				{"POST", "/api/console/bootstrap", nil}, {"PUT", "/api/me/password", map[string]any{"current_password": "mia-password", "new_password": "mia-password-2"}},
				{"POST", "/api/auth/step-up", map[string]any{"password": "mia-password"}}, {"POST", "/api/auth/login", map[string]any{"username": "mia", "password": "mia-password"}},
			} {
				if a := mia.send(r.method, r.path, r.body, token); !blocked(a) {
					t.Errorf("the module holds the list %v: %s %s: %d %s", open, r.method, r.path, a.status, a.raw)
				}
			}
			if a := app.request("GET", "/api/me", pair.AccessToken, "", nil); !blocked(a) {
				t.Errorf("the app: %d %s", a.status, a.raw)
			}
			if status := socketFrom(t, web.URL, mia, livepush.Path); status != 403 {
				t.Errorf("the console's events: %d", status)
			}
		}
		app.refresh(pair.RefreshToken).want(t, 200, "the app renews its sign-in")
		if a := app.refresh("not-a-refresh-token"); a.status != 401 {
			t.Errorf("a renewal without a refresh token that holds: %d %s", a.status, a.raw)
		}
	})
}

// An admin who is signed in at an address blocked after failed sign-ins
// removes the block from there with a step-up. Wrong passwords of a step-up
// lock the account there as they do anywhere else.
func TestAStepUpAtABlockedAddressRemovesTheBlockAndCountsWrongPasswords(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, map[string]string{"NEOPBX_LOGIN_MAX_FAILURES": "3"}, nil)
		s.setup()
		here, elsewhere := s.login("olivia", ownerPassword, "192.0.2.60"), s.login("olivia", ownerPassword, "192.0.2.61")
		ctx := context.Background()
		var id int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			id, err = security.CreateEntry(ctx, tx, s.clock.Now(), security.NewEntry{Action: security.ActionBlock, Address: "192.0.2.60", Source: security.SourceWebSignIn})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		s.srv.security.Changed(ctx)
		entry := "/api/security/addresses/" + strconv.FormatInt(id, 10)
		if a := here.do("DELETE", entry, nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("without a step-up: %d %s", a.status, a.raw)
		}
		// The lockout counts from the last sign-in that worked
		s.clock.Add(time.Minute)
		for what, c := range map[string]*client{"at the blocked address": here, "elsewhere": elsewhere} {
			wrong := map[string]any{"password": "guess"}
			for i := range 3 {
				if a := c.do("POST", "/api/auth/step-up", wrong); a.status != 403 || a.code() != "step_up_failed" {
					t.Errorf("%s, wrong password %d: %d %s", what, i+1, a.status, a.raw)
				}
			}
			if a := c.do("POST", "/api/auth/step-up", map[string]any{"password": ownerPassword}); a.status != 429 || a.code() != "account_locked" {
				t.Errorf("%s, the right password after three wrong ones: %d %s, want 429 account_locked", what, a.status, a.raw)
			}
		}
		s.clock.Add(20 * time.Minute)
		here.stepUp(ownerPassword)
		here.do("DELETE", entry, nil).want(t, 200, "remove the block")
		s.login("olivia", ownerPassword, "192.0.2.60")
	})
}

// Admin Home names a block that keeps somebody out, with whom, and the same
// calls as on the address list lift it: an entry goes, an address of a feed is
// allowed. Blocks nobody misses are not there, and only who may change the list
// sees them.
func TestHomeNamesTheBlocksThatKeepSomebodyOut(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _, _ := webCallerServer(t, db)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "mia", dept, "user")
		s.addUser(owner, "dora", dept, "group_admin")
		dora := s.login("dora", "dora-password", "192.0.2.70")
		schema := newSchemaCheck(t)
		ctx := context.Background()
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			if _, err := security.CreateEntry(ctx, tx, s.clock.Now(), security.NewEntry{Action: security.ActionBlock, Address: "192.0.2.66", Source: security.SourceManual}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE accounts SET first_name = 'Mia', last_name = 'Berg' WHERE username = 'mia'`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO sites (name, department_id, enabled, secret_hash, last_address, created_at, updated_at) VALUES ('Harbour office', ?, 1, 'x', '203.0.113.20:50100', ?, ?)`,
				dept, store.TimeValue(s.clock.Now()), store.TimeValue(s.clock.Now()))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		sec := s.srv.security
		sec.Changed(ctx)
		blocks := func(c *client) []map[string]any {
			t.Helper()
			h := c.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
			schema.want(h, "ConsoleHome")
			var out []map[string]any
			for _, x := range h["attention"].([]any) {
				if item := x.(map[string]any); item["kind"] == "address_blocked" {
					out = append(out, item)
				}
			}
			return out
		}
		if got := blocks(owner); len(got) != 0 {
			t.Fatalf("a block nobody misses: %v", got)
		}

		owner.stepUp(ownerPassword)
		id := owner.do("POST", "/api/security/addresses", map[string]any{"action": "block", "address": "203.0.113.0/24"}).want(t, 201, "block").data()["id"].(string)
		sec.Tried(strconv.FormatInt(accountID(t, s.login("mia", "mia-password", "192.0.2.71")), 10), "203.0.113.9")
		got := blocks(owner)
		if len(got) != 1 || got[0]["count"] != float64(2) {
			t.Fatalf("the block: %v", got)
		}
		if d := got[0]["details"].(map[string]any); d["address"] != "203.0.113.0/24" || d["entry"] != id || d["names"] != "Mia Berg, Harbour office" {
			t.Errorf("details %v", d)
		}
		if got := blocks(dora); len(got) != 0 {
			t.Errorf("a department's admin sees %v", got)
		}
		owner.do("DELETE", "/api/security/addresses/"+id, nil).want(t, 200, "unblock")
		if got := blocks(owner); len(got) != 0 {
			t.Errorf("after the entry went: %v", got)
		}

		if err := db.InTx(ctx, func(tx *store.Tx) error {
			name, url, on := "List", "https://feed.example.com/list.txt", true
			feed, err := security.CreateFeed(ctx, tx, s.clock.Now(), security.FeedFields{Name: &name, URL: &url, Enabled: &on})
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO security_feed_addresses (feed_id, address) VALUES (?, '203.0.113.9/32')`, feed)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		sec.Changed(ctx)
		got = blocks(owner)
		if len(got) != 1 {
			t.Fatalf("the feed's address: %v", got)
		}
		if d := got[0]["details"].(map[string]any); d["address"] != "203.0.113.9" || d["entry"] != nil || d["names"] != "Mia Berg" {
			t.Errorf("details %v", d)
		}
		owner.do("POST", "/api/security/addresses", map[string]any{"action": "allow", "address": "203.0.113.9"}).want(t, 201, "allow")
		if got := blocks(owner); len(got) != 0 {
			t.Errorf("after the address was allowed: %v", got)
		}
	})
}
