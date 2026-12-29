package console

import (
	"context"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The browser extension's pairing and its token, through the whole
// pipeline: the extension's requests carry no cookie and no CSRF token,
// the approval is a browser session's, and the token reaches only the
// click to call routes.

const pollSecret = "theExtensionsOwnRandomPollSecret_0123456789abc"

// extensionClient is the browser extension: no cookies, its poll secret or
// its token as the bearer value.
func extensionClient(s *server, bearer string) *client {
	c := s.client("198.51.100.20")
	c.bearer = bearer
	return c
}

// pair runs the pairing for the signed-in person and returns the token.
func pair(t *testing.T, s *server, person *client) string {
	t.Helper()
	ext := extensionClient(s, pollSecret)
	st := ext.do("POST", "/api/clicktocall/pairings", map[string]any{"client_name": "Firefox (Linux)"}).want(t, 201, "start").data()
	if st["verification_path"] != "/phone/click-to-call" || len(st["code"].(string)) != 9 || st["interval_seconds"] != float64(3) {
		t.Fatalf("started %v", st)
	}
	id, code := st["id"].(string), st["code"].(string)
	if a := ext.do("POST", "/api/clicktocall/pairings/"+id+"/token", nil).want(t, 200, "poll"); a.data()["status"] != "pending" || a.data()["token"] != nil {
		t.Fatalf("poll before the approval: %s", a.raw)
	}
	seen := person.do("POST", "/api/clicktocall/pairings/check", map[string]any{"code": strings.ToLower(code)}).want(t, 200, "check").data()
	if seen["id"] != id || seen["client_name"] != "Firefox (Linux)" || seen["client_ip"] != "198.51.100.20" {
		t.Fatalf("check %v", seen)
	}
	person.do("POST", "/api/clicktocall/pairings/approve", map[string]any{"code": code}).want(t, 200, "approve")
	a := ext.do("POST", "/api/clicktocall/pairings/"+id+"/token", nil).want(t, 200, "poll")
	tok, _ := a.data()["token"].(string)
	if a.data()["status"] != "delivered" || !strings.HasPrefix(tok, "npt_") {
		t.Fatalf("poll after the approval: %s", a.raw)
	}
	if again := ext.do("POST", "/api/clicktocall/pairings/"+id+"/token", nil).want(t, 200, "poll again"); again.data()["status"] != "expired" {
		t.Fatalf("second poll: %s", again.raw)
	}
	return tok
}

func TestClickToCallPairingGivesATokenThatOnlyCalls(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		s.addUser(owner, "nox", main, "user")
		x := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Ben Schulz", "account_id": ben}).want(t, 201, "extension").data()["id"].(string)
		benC := s.login("ben", "ben-password", "192.0.2.61")
		noxC := s.login("nox", "nox-password", "192.0.2.62")

		// A wrong poll secret and an unknown code are refused alike
		bad := extensionClient(s, "short")
		if a := bad.do("POST", "/api/clicktocall/pairings", map[string]any{"client_name": "Chrome"}); a.status != 400 || a.code() != "pairing_secret_invalid" {
			t.Fatalf("short secret: %d %s", a.status, a.raw)
		}
		if a := benC.do("POST", "/api/clicktocall/pairings/check", map[string]any{"code": "BCDF-GHJK"}); a.status != 404 || a.code() != "pairing_not_found" {
			t.Fatalf("unknown code: %d %s", a.status, a.raw)
		}
		if a := benC.do("POST", "/api/clicktocall/pairings/check", map[string]any{"code": "1234"}); a.status != 400 || a.code() != "pairing_code_invalid" {
			t.Fatalf("bad code: %d %s", a.status, a.raw)
		}
		// Someone without an extension cannot approve
		ext := extensionClient(s, pollSecret)
		st := ext.do("POST", "/api/clicktocall/pairings", map[string]any{"client_name": "Chrome"}).want(t, 201, "start").data()
		if a := noxC.do("POST", "/api/clicktocall/pairings/approve", map[string]any{"code": st["code"]}); a.status != 409 || a.code() != "no_extension" {
			t.Fatalf("approve without an extension: %d %s", a.status, a.raw)
		}
		noxC.do("POST", "/api/clicktocall/pairings/deny", map[string]any{"code": st["code"]}).want(t, 200, "deny")
		if a := ext.do("POST", "/api/clicktocall/pairings/"+st["id"].(string)+"/token", nil); a.data()["status"] != "denied" {
			t.Fatalf("poll of a denied pairing: %s", a.raw)
		}
		// The approval is a browser session's: an API token cannot approve
		full := owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		if a := extensionClient(s, full).do("POST", "/api/clicktocall/pairings/check", map[string]any{"code": "BCDF-GHJK"}); a.status != 403 || a.code() != "token_not_allowed" {
			t.Fatalf("check with a token: %d %s", a.status, a.raw)
		}

		tok := pair(t, s, benC)
		use := extensionClient(s, tok)
		me := use.do("GET", "/api/clicktocall/me", nil).want(t, 200, "me").data()
		if me["extension"].(map[string]any)["id"] != x || me["account"].(map[string]any)["username"] != "ben" || me["calling"] != false {
			t.Fatalf("me %v", me)
		}
		use.do("GET", "/api/clicktocall/calls", nil).want(t, 200, "calls")
		cur := use.do("GET", "/api/tokens/current", nil).want(t, 200, "current").data()
		if cur["api_token"].(map[string]any)["purpose"] != "click_to_call" || len(cur["permissions"].([]any)) != 0 {
			t.Fatalf("current %v", cur)
		}
		// The server's emergency numbers, so the extension asks before a
		// call to one (#1258), but not the routes behind them
		if got := use.do("GET", "/api/emergency/numbers", nil).want(t, 200, "emergency numbers").data(); got["country"] != "DE" {
			t.Fatalf("emergency numbers with the click to call token: %v", got)
		}
		// Nothing else: not the console's routes, not even one's own calls
		for _, path := range []string{"/api/users", "/api/calls", "/api/me", "/api/webcaller/me", "/api/phonebook/lookup?number=1", "/api/emergency"} {
			if a := use.do("GET", path, nil); a.status != 403 || a.code() != "token_purpose" {
				t.Errorf("GET %s with the click to call token: %d %s", path, a.status, a.raw)
			}
		}
		if a := use.do("POST", "/api/calls", map[string]any{"number": "202"}); a.status != 403 || a.code() != "token_purpose" {
			t.Errorf("POST /api/calls with the click to call token: %d %s", a.status, a.raw)
		}
		// Without Asterisk the call is refused with its reason
		if a := use.do("POST", "/api/clicktocall/call", map[string]any{"number": "+49 30 23125-000"}); a.status != 409 || a.code() != "asterisk_off" {
			t.Errorf("call without Asterisk: %d %s", a.status, a.raw)
		}
		if a := use.do("POST", "/api/clicktocall/call", map[string]any{"number": "call me"}); a.status != 400 || a.code() != "dial_number_invalid" {
			t.Errorf("call to no number: %d %s", a.status, a.raw)
		}
		// The token shows under API tokens with its purpose, and revokes itself
		var listed map[string]any
		for _, it := range benC.do("GET", "/api/tokens", nil).want(t, 200, "tokens").items() {
			if m := it.(map[string]any); m["purpose"] == "click_to_call" {
				listed = m
			}
		}
		if listed == nil || listed["name"] != "Click to call: Firefox (Linux)" {
			t.Fatalf("the token is not listed: %v", listed)
		}
		use.do("DELETE", "/api/tokens/"+listed["id"].(string), nil).want(t, 200, "revoke itself")
		if a := use.do("GET", "/api/clicktocall/me", nil); a.status != 401 || a.code() != "token_invalid" {
			t.Fatalf("after the revoke: %d %s", a.status, a.raw)
		}
		// Every step is in the audit log
		actions := map[string]bool{}
		for _, it := range owner.do("GET", "/api/audit-log?limit=200", nil).want(t, 200, "audit").items() {
			actions[it.(map[string]any)["action"].(string)] = true
		}
		for _, a := range []string{"clicktocall.pairing_approved", "clicktocall.pairing_denied", "clicktocall.token_issued"} {
			if !actions[a] {
				t.Errorf("no audit entry %s", a)
			}
		}
	})
}

// With the call engine on the fake Asterisk, the token places a call from
// its own extension, and only with a device of that extension.
func TestClickToCallTokenPlacesACallFromItsOwnExtension(t *testing.T) {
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
		ben := s.addUser(owner, "ben", main, "user")
		x301 := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Ben Schulz", "account_id": ben}).want(t, 201, "extension").data()["id"].(string)
		x302 := owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Mira Novak"}).want(t, 201, "extension").data()["id"].(string)
		owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
		other := owner.do("POST", "/api/devices", map[string]any{"extension_id": x302, "name": "Desk", "kind": "desk_phone"}).want(t, 201, "device").data()["id"].(string)
		src.mu.Lock()
		src.users = []engine.Extension{{ID: x301, Number: "301", Name: "Ben Schulz", DepartmentID: main}, {ID: x302, Number: "302", Name: "Mira Novak", DepartmentID: main}}
		src.devices = []engine.Device{{ID: "b1", ExtensionID: x301}, {ID: "m1", ExtensionID: x302}}
		src.mu.Unlock()
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		b1 := ast.AddPhone("dev-b1", asterisk.Party{Name: "Ben Schulz", Number: "301"}, fake.Behaviour{AnswerAfter: time.Millisecond})
		ast.AddPhone("dev-m1", asterisk.Party{Name: "Mira Novak", Number: "302"}, fake.Behaviour{AnswerAfter: time.Millisecond})
		_ = b1

		benC := s.login("ben", "ben-password", "192.0.2.63")
		use := extensionClient(s, pair(t, s, benC))
		if a := use.do("POST", "/api/clicktocall/call", map[string]any{"number": "302", "device_id": other}); a.status != 404 || a.code() != "device_not_found" {
			t.Fatalf("a device of another extension: %d %s", a.status, a.raw)
		}
		id := use.do("POST", "/api/clicktocall/call", map[string]any{"number": "tel:302"}).want(t, 201, "call").data()["id"].(string)
		live := waitLive(t, benC, func(m map[string]any) bool { return m["id"] == id && m["state"] == "talking" })
		parties := live["parties"].([]any)
		if len(parties) != 2 {
			t.Fatalf("live call %v", live)
		}
		numbers := []string{}
		for _, p := range parties {
			numbers = append(numbers, p.(map[string]any)["number"].(string))
		}
		if !(strings.Contains(strings.Join(numbers, " "), "301") && strings.Contains(strings.Join(numbers, " "), "302")) {
			t.Fatalf("the call is not between 301 and 302: %v", live)
		}
		var via string
		_ = db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'call.started' AND target_id = ?`, id).Scan(&via)
		if !strings.Contains(via, "click_to_call") {
			t.Fatalf("audit details %q", via)
		}
	})
}

// A call counts as the person's own (P147a) only when they place it
// signed in: their click to call and their own call from the console. A
// call made for them by someone with call.control, and a call by an API
// token (the browser extension's), are not, and click to call places no
// dial code at all. Their desk phone is asked to answer by itself for a call
// of their own and of the browser they paired, and for no other (#315).
func TestOnlyASignedInPersonsOwnCallIsTheirs(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		const asks = "PJSIP_HEADER(add,Call-Info)"
		plan, err := numbering.Get("DE")
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast},
			Tune: func(c *engine.Config) {
				c.Routing = engine.StaticRouting{R: &engine.Routing{Plan: plan}}
				c.AnswersItself = func(engine.Device) map[string]string { return map[string]string{asks: "answer-after=0"} }
			}})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		cs, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX, o.Calling = svc, cs })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		x301 := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Ben Schulz", "account_id": ben}).want(t, 201, "extension").data()["id"].(string)
		me := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		x305 := owner.do("POST", "/api/extensions", map[string]any{"number": "305", "name": "Olivia Example", "account_id": me}).want(t, 201, "extension").data()["id"].(string)
		src.mu.Lock()
		src.users = []engine.Extension{{ID: x301, Number: "301", Name: "Ben Schulz", DepartmentID: main}, {ID: x305, Number: "305", Name: "Olivia Example", DepartmentID: main}}
		src.devices = []engine.Device{{ID: "b1", ExtensionID: x301}, {ID: "o1", ExtensionID: x305}}
		src.mu.Unlock()
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		benPhone := ast.AddPhone("dev-b1", asterisk.Party{Name: "Ben Schulz", Number: "301"}, fake.Behaviour{})
		oliviaPhone := ast.AddPhone("dev-o1", asterisk.Party{Name: "Olivia Example", Number: "305"}, fake.Behaviour{})
		benC := s.login("ben", "ben-password", "192.0.2.64")
		token := extensionClient(s, pair(t, s, benC))
		full := s.client("192.0.2.65")
		full.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "Olivia's script", "full": true}).want(t, 201, "full token").data()["token"].(string)
		var benID string
		for _, it := range owner.do("GET", "/api/users", nil).want(t, 200, "users").items() {
			if u := it.(map[string]any); u["username"] == "ben" {
				benID = u["id"].(string)
			}
		}
		imp := s.login("olivia", ownerPassword, "192.0.2.66")
		imp.stepUp(ownerPassword)
		imp.do("POST", "/api/impersonation/start", map[string]any{"user_id": benID, "reason": "Check Ben's calls"}).want(t, 200, "sign in as Ben")
		handedOn := func(id string, phone *fake.Phone) (got, asked bool) {
			t.Helper()
			deadline := time.Now().Add(5 * time.Second)
			for !phone.Ringing() {
				if time.Now().After(deadline) {
					t.Fatal("the phone does not ring")
				}
				time.Sleep(10 * time.Millisecond)
			}
			v, _ := ast.Variable(context.Background(), asterisk.ChannelID(id+"-1"), asks)
			if err := svc.WithCall(context.Background(), id, func(c *engine.Call) error { got = c.HandedOn(); return nil }); err != nil {
				t.Fatal(err)
			}
			phone.HangUp()
			for phone.Ringing() {
				time.Sleep(10 * time.Millisecond)
			}
			time.Sleep(50 * time.Millisecond)
			return got, v != ""
		}
		for _, tc := range []struct {
			name  string
			call  func() answer
			own   bool
			asked bool
			phone *fake.Phone
		}{
			{"Ben's click to call, signed in", func() answer { return benC.do("POST", "/api/clicktocall/call", map[string]any{"number": "302"}) }, true, true, benPhone},
			{"Ben's own call from the console", func() answer { return benC.do("POST", "/api/calls", map[string]any{"number": "302"}) }, true, true, benPhone},
			{"Olivia's own call from the console", func() answer { return owner.do("POST", "/api/calls", map[string]any{"number": "302"}) }, true, true, oliviaPhone},
			{"a call for Ben by someone with call.control", func() answer {
				return owner.do("POST", "/api/calls", map[string]any{"extension_id": x301, "number": "302"})
			}, false, false, benPhone},
			{"the browser extension's token", func() answer { return token.do("POST", "/api/clicktocall/call", map[string]any{"number": "302"}) }, false, true, benPhone},
			{"Olivia's full API token for her own extension", func() answer { return full.do("POST", "/api/calls", map[string]any{"number": "302"}) }, false, false, oliviaPhone},
			{"Olivia's full API token, by click to call", func() answer {
				return full.do("POST", "/api/clicktocall/call", map[string]any{"number": "302"})
			}, false, false, oliviaPhone},
		} {
			a := tc.call()
			if a.status != 201 {
				t.Fatalf("%s: %d %s", tc.name, a.status, a.raw)
			}
			got, asked := handedOn(a.data()["id"].(string), tc.phone)
			if got == tc.own {
				t.Errorf("%s: handed on %v, want %v", tc.name, got, !tc.own)
			}
			if asked != tc.asked {
				t.Errorf("%s: the phone is asked to answer: %v, want %v", tc.name, asked, tc.asked)
			}
		}
		// An administrator signed in as Ben places no call for him but one to an emergency number
		for _, path := range []string{"/api/calls", "/api/clicktocall/call"} {
			for _, number := range []string{"302", "03023125100", "*63"} {
				if a := imp.do("POST", path, map[string]any{"number": number}); a.status != 403 || a.code() != "not_while_impersonating" {
					t.Errorf("signed in as Ben, %s %s: %d %s", path, number, a.status, a.raw)
				}
			}
			if benPhone.Ringing() {
				t.Fatalf("signed in as Ben, %s rings his phone", path)
			}
			a := imp.do("POST", path, map[string]any{"number": "112"}).want(t, 201, "112 signed in as Ben, "+path)
			handedOn(a.data()["id"].(string), benPhone)
		}
		// An emergency form with a send key and a number with tones are
		// placed; a number that begins with * or # is a dial code
		for _, number := range []string{"112#", "#31#112#", "302,,1234#", "1\u20131\u20132", "112\u2009"} {
			a := benC.do("POST", "/api/clicktocall/call", map[string]any{"number": number})
			if a.code() == "click_to_call_dial_code" || a.code() == "dial_number_invalid" {
				t.Errorf("click to call %q: refused, %s", number, a.code())
			}
			if a.status == 201 {
				handedOn(a.data()["id"].(string), benPhone)
			}
		}
		for _, code := range []string{"*63", "*32*7", "#31#*30"} {
			for _, c := range []*client{benC, token} {
				if a := c.do("POST", "/api/clicktocall/call", map[string]any{"number": code}); a.status != 400 || a.code() != "click_to_call_dial_code" {
					t.Errorf("click to call %s: %d %s", code, a.status, a.raw)
				}
			}
		}
		// A token that may not place calls does not place this one either
		viewer := s.client("192.0.2.66")
		viewer.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "wallboard", "permissions": []string{"call.view"}}).want(t, 201, "scoped token").data()["token"].(string)
		for _, body := range []map[string]any{{"number": "112"}, {"number": "112", "extension_id": x305}} {
			if a := viewer.do("POST", "/api/calls", body); a.status != 403 {
				t.Errorf("a token without the right to place calls, %v: %d %s", body, a.status, a.raw)
			}
		}
		// A person's own call to an emergency number waits for no database
		// once the request is signed in, by either road; one for somebody else
		// is allowed first (#2937)
		stands := make(chan struct{})
		restore := db.SetQueryHook(func(ctx context.Context, _ string) {
			if stack := string(debug.Stack()); strings.Contains(stack, "clicktocall.(*handlers)") || strings.Contains(stack, "calling.(*handlers)") || strings.Contains(stack, "AuditBeside") {
				select {
				case <-stands:
				case <-ctx.Done():
				}
			}
		})
		var ids []string
		for _, x := range []struct {
			c    *client
			path string
			body map[string]any
		}{{benC, "/api/clicktocall/call", map[string]any{"number": "112"}}, {token, "/api/clicktocall/call", map[string]any{"number": "110"}},
			{benC, "/api/calls", map[string]any{"number": "112"}}, {benC, "/api/calls", map[string]any{"number": "112", "extension_id": x301}}} {
			began := time.Now()
			a := x.c.do("POST", x.path, x.body)
			if took := time.Since(began); a.status != 201 || took > 3*time.Second {
				t.Fatalf("%s %v while the database stands still: %d %s after %v", x.path, x.body, a.status, a.raw, took)
			}
			ids = append(ids, a.data()["id"].(string))
			handedOn(ids[len(ids)-1], benPhone)
		}
		close(stands)
		restore()
		for _, id := range ids {
			var details string
			for deadline := time.Now().Add(5 * time.Second); details == "" && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
				_ = db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'call.started' AND target_id = ?`, id).Scan(&details)
			}
			if !strings.Contains(details, `"extension":"301"`) {
				t.Errorf("the audit entry of call %s: %q", id, details)
			}
		}
		// Behind an outside line that starts with *, an emergency number
		// is one for the caller, as the engine reads it: placed, never a
		// dial code. The rest after the line that is no emergency number
		// still is one.
		if _, err := db.Exec(context.Background(), `INSERT INTO outbound_rules (department_id, position, name, prefix, min_length, max_length,
			extensions, strip_digits, prepend, trunk_ids, created_at, updated_at) VALUES (NULL, 0, 'Star line', '*9', 0, 0, '', 2, '', '[]', ?, ?)`,
			store.TimeValue(time.Now()), store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		cs.Changed()
		if a := benC.do("POST", "/api/clicktocall/call", map[string]any{"number": "*9112"}); a.status != 201 {
			t.Errorf("click to call *9112 behind an outside line *9: %d %s", a.status, a.raw)
		} else {
			handedOn(a.data()["id"].(string), benPhone)
		}
		if a := benC.do("POST", "/api/clicktocall/call", map[string]any{"number": "*9300"}); a.code() != "click_to_call_dial_code" {
			t.Errorf("click to call *9300: %d %s", a.status, a.raw)
		}
	})
}

// The pairing names its token after the client; a client name that holds
// a link is cleaned out of the name, never refused, so the pairing never
// fails on it (decision P151b).
func TestAClientNameNeverStopsThePairing(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		benID := s.addUser(owner, "ben", main, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Ben Schulz", "account_id": benID}).want(t, 201, "extension")
		ben := s.login("ben", "ben-password", "192.0.2.61")
		cases := map[string]string{
			"Firefox (Linux)":                    "Click to call: Firefox (Linux)",
			"Outlook.com add-in":                 "Click to call: Outlook.com add-in",
			"Dialer for pbx.fernhill-it.example": "Click to call: Dialer for pbx.fernhill-it.example",
			"Dialer https://elsewhere.example/x": "Click to call",
		}
		// A long name is cut in letters so the token's name fits its 80
		// (decision P151c): 65 letters after the prefix
		for _, letter := range []string{"a", "я"} {
			for _, n := range []int{65, 66, 80} {
				cases[strings.Repeat(letter, n)] = "Click to call: " + strings.Repeat(letter, 65)
			}
		}
		for client, want := range cases {
			ext := extensionClient(s, pollSecret)
			st := ext.do("POST", "/api/clicktocall/pairings", map[string]any{"client_name": client}).want(t, 201, "start").data()
			ben.do("POST", "/api/clicktocall/pairings/approve", map[string]any{"code": st["code"]}).want(t, 200, "approve")
			a := ext.do("POST", "/api/clicktocall/pairings/"+st["id"].(string)+"/token", nil).want(t, 200, "poll "+client)
			if a.data()["status"] != "delivered" {
				t.Errorf("the pairing of %q: %s", client, a.raw)
				continue
			}
			named := false
			for _, it := range ben.do("GET", "/api/tokens", nil).want(t, 200, "tokens").items() {
				named = named || it.(map[string]any)["name"] == want
			}
			if !named {
				t.Errorf("no token named %q for %q", want, client)
			}
		}
	})
}

// The browser extension's token holds no permissions, but it is not a
// scoped token (#1051): when the account loses its extension, me says so
// with a null extension and a call is refused with no_extension.
func TestClickToCallTokenWithoutAnExtensionIsToldSo(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		x := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Ben Schulz", "account_id": ben}).want(t, 201, "extension").data()["id"].(string)
		benC := s.login("ben", "ben-password", "192.0.2.64")
		use := extensionClient(s, pair(t, s, benC))
		owner.do("PATCH", "/api/extensions/"+x, map[string]any{"account_id": ""}).want(t, 200, "unassign 301")
		if me := use.do("GET", "/api/clicktocall/me", nil).want(t, 200, "me without an extension").data(); me["extension"] != nil {
			t.Fatalf("me without an extension: %v", me)
		}
		if a := use.do("POST", "/api/clicktocall/call", map[string]any{"number": "302"}); a.status != 409 || a.code() != "no_extension" {
			t.Fatalf("call without an extension: %d %s", a.status, a.raw)
		}
	})
}
