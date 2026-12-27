package console

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/console/sipws"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// webCallerServer is the console with a web device store the test fills
// and a fake of Asterisk's WebSocket transport that answers every
// message with "ok <message>".
func webCallerServer(t *testing.T, db *store.DB) (*server, *sipws.MemoryDevices, string) {
	t.Helper()
	ast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}})
		if err != nil {
			return
		}
		for {
			typ, data, err := c.Read(context.Background())
			if err != nil {
				return
			}
			_ = c.Write(context.Background(), typ, append([]byte("ok "), data...))
		}
	}))
	t.Cleanup(ast.Close)
	devices := sipws.NewMemoryDevices(nil)
	// Sockets come from this machine; X-Forwarded-For gives one an address
	s := newServerWith(t, db, map[string]string{"NEOPBX_TRUST_PROXY": "127.0.0.1"}, func(o *Options) {
		o.WebCaller = sipws.Options{Devices: devices, Upstream: "ws" + strings.TrimPrefix(ast.URL, "http") + "/ws", CheckEvery: 20 * time.Millisecond}
	})
	return s, devices, ast.URL
}

func accountID(t *testing.T, c *client) int64 {
	t.Helper()
	id, err := strconv.ParseInt(c.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestWebCallerCredentialsAreTheAccountsOwn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, devices, _ := webCallerServer(t, db)
		owner := s.setup()
		if a := owner.do("POST", "/api/webcaller/credentials", nil); a.status != 409 || a.code() != "no_extension" {
			t.Fatalf("without an extension: %d %s", a.status, a.raw)
		}
		devices.Add(accountID(t, owner), "web1", "201", "Olivia", "pw-web1")
		a := owner.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "credentials").data()
		for k, want := range map[string]any{
			"device_id": "web1", "username": "dev-web1", "password": "pw-web1", "extension": "201",
			"display_name": "Olivia", "socket_path": "/ws/sip", "domain": "example.com",
		} {
			if a[k] != want {
				t.Errorf("%s = %v, want %v", k, a[k], want)
			}
		}
		if exp, _ := a["expires_at"].(string); !strings.HasSuffix(exp, "Z") || len(exp) != len("2026-12-05T21:00:00.000Z") {
			t.Errorf("expires_at %q", exp)
		}
		owner.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "again")
		entries := owner.do("GET", "/api/audit-log?action=webcaller.", nil).want(t, 200, "audit").items()
		if len(entries) != 1 || entries[0].(map[string]any)["action"] != "webcaller.credentials_issued" {
			t.Fatalf("audit entries %v", entries)
		}

		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.80")
		script.bearer = tok
		if a := script.do("POST", "/api/webcaller/credentials", nil); a.status != 403 || a.code() != "token_not_allowed" {
			t.Errorf("an API token: %d %s", a.status, a.raw)
		}
		if a := s.client("192.0.2.81").do("POST", "/api/webcaller/credentials", nil); a.status != 401 {
			t.Errorf("signed out: %d", a.status)
		}
		devices.SetDisabled(accountID(t, owner), true)
		if a := owner.do("POST", "/api/webcaller/credentials", nil); a.status != 409 || a.code() != "device_disabled" {
			t.Errorf("disabled device: %d %s", a.status, a.raw)
		}
	})
}

// sipSocket opens /ws/sip with a client's cookies.
func sipSocket(t *testing.T, base string, c *client, device string) (*websocket.Conn, int) {
	t.Helper()
	h := http.Header{}
	h.Set("Origin", base)
	for _, ck := range c.cookies {
		h.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+"/ws/sip?device="+device,
		&websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"sip"}})
	if err != nil {
		if resp == nil {
			t.Fatal(err)
		}
		return nil, resp.StatusCode
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn, 101
}

func closeStatus(t *testing.T, c *websocket.Conn) websocket.StatusCode {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

func TestTheSIPSocketFollowsTheSession(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, devices, _ := webCallerServer(t, db)
		web := httptest.NewServer(s.srv)
		t.Cleanup(web.Close)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		id := s.addUser(owner, "mia", dept, "user")
		mia := s.login("mia", "mia-password", "192.0.2.60")
		miaID := accountID(t, mia)
		devices.Add(miaID, "web7", "207", "Mia", "pw-web7")
		devices.Add(accountID(t, owner), "web1", "201", "Olivia", "pw-web1")

		if _, status := sipSocket(t, web.URL, mia, "web7"); status != 401 {
			t.Fatalf("before credentials were issued: %d", status)
		}
		mia.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "credentials")
		owner.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "credentials")
		if _, status := sipSocket(t, web.URL, mia, "web1"); status != 404 {
			t.Fatalf("another account's device: %d", status)
		}
		if _, status := sipSocket(t, web.URL, s.client("192.0.2.9"), "web7"); status != 401 {
			t.Fatalf("signed out: %d", status)
		}

		conn, status := sipSocket(t, web.URL, mia, "web7")
		if status != 101 {
			t.Fatalf("status %d", status)
		}
		msg := "OPTIONS sip:pbx.example SIP/2.0\r\nFrom: <sip:dev-web7@pbx.example>;tag=a\r\nTo: <sip:pbx.example>\r\n\r\n"
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
		if _, got, err := conn.Read(ctx); err != nil || string(got) != "ok "+msg {
			t.Fatalf("got %q %v", got, err)
		}

		// Signing out closes the socket
		mia.do("POST", "/api/auth/logout", nil).want(t, 200, "logout")
		if code := closeStatus(t, conn); code != sipws.CloseSignedOut {
			t.Fatalf("after sign-out: close %d", code)
		}

		// So does disabling the account
		mia = s.login("mia", "mia-password", "192.0.2.61")
		conn, status = sipSocket(t, web.URL, mia, "web7")
		if status != 101 {
			t.Fatalf("status %d", status)
		}
		owner.do("POST", "/api/users/"+id+"/disable", nil).want(t, 200, "disable")
		if code := closeStatus(t, conn); code != sipws.CloseSignedOut {
			t.Fatalf("after disabling: close %d", code)
		}
	})
}

// The socket runs the sign-in checks itself, because upgrades skip the
// pipeline: no socket while signed in as someone else, and none from an
// address outside the console's allow list, also not one opened before.
func TestTheSIPSocketKeepsTheConsolesSignInRules(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, devices, _ := webCallerServer(t, db)
		web := httptest.NewServer(s.srv)
		t.Cleanup(web.Close)
		owner := s.setup()
		uid := s.addUser(owner, "ulf", defaultDepartment(t, owner), "user")
		devices.Add(accountID(t, owner), "web1", "201", "Olivia", "pw-web1")
		owner.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "credentials")

		conn, status := sipSocket(t, web.URL, owner, "web1")
		if status != 101 {
			t.Fatalf("status %d", status)
		}
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": uid, "reason": "Ticket 42"}).want(t, 200, "start")
		if code := closeStatus(t, conn); code != sipws.CloseSignedOut {
			t.Fatalf("after signing in as someone else: close %d", code)
		}
		if _, status := sipSocket(t, web.URL, owner, "web1"); status != 403 {
			t.Fatalf("while signed in as someone else: %d", status)
		}
		if a := owner.do("POST", "/api/webcaller/credentials", map[string]any{
			"client_id": "mobile0000000000000001", "client_kind": "mobile", "client_name": "Pixel 8",
		}); a.status != 403 || a.code() != "not_while_impersonating" {
			t.Fatalf("mobile credentials while signed in as someone else: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		conn, status = sipSocket(t, web.URL, owner, "web1")
		if status != 101 {
			t.Fatalf("after signing in as someone else ended: %d", status)
		}

		// The test server's sockets come from 127.0.0.1, outside this list
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"console_allow_from": []string{"192.0.2.0/24"}}).want(t, 200, "allow list")
		if code := closeStatus(t, conn); code != sipws.CloseSignedOut {
			t.Fatalf("an open socket from outside the allow list: close %d", code)
		}
		if _, status := sipSocket(t, web.URL, owner, "web1"); status != 403 {
			t.Fatalf("from outside the allow list: %d", status)
		}
	})
}

// Without a device store of its own the server gives the web caller core
// calling's: the person's extension gets a web device with credentials
// that expire, the same password comes back while it is fresh, and the
// socket takes that device and refuses another account's (#214).
func TestTheWebCallerUsesTheStoresDevices(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}})
			if err != nil {
				return
			}
			for {
				typ, data, err := c.Read(context.Background())
				if err != nil {
					return
				}
				_ = c.Write(context.Background(), typ, append([]byte("ok "), data...))
			}
		}))
		t.Cleanup(ast.Close)
		s := newServerWith(t, db, nil, func(o *Options) {
			o.WebCaller = sipws.Options{Upstream: "ws" + strings.TrimPrefix(ast.URL, "http") + "/ws", CheckEvery: 20 * time.Millisecond}
		})
		web := httptest.NewServer(s.srv)
		t.Cleanup(web.Close)
		owner := s.setup()
		if a := owner.do("POST", "/api/webcaller/credentials", nil); a.status != 409 || a.code() != "no_extension" {
			t.Fatalf("without an extension: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Olivia", "account_id": strconv.FormatInt(accountID(t, owner), 10)}).
			want(t, 201, "extension")
		a := owner.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "credentials").data()
		dev, _ := a["device_id"].(string)
		pw, _ := a["password"].(string)
		if dev == "" || a["username"] != "dev-"+dev || len(pw) != 40 || a["extension"] != "201" || a["display_name"] != "Olivia" {
			t.Fatalf("credentials %v", a)
		}
		exp, err := time.Parse(time.RFC3339, a["expires_at"].(string))
		if err != nil || exp.Sub(time.Now()) < 11*time.Hour || exp.Sub(time.Now()) > 13*time.Hour {
			t.Fatalf("expires_at %v %v", a["expires_at"], err)
		}
		if again := owner.do("POST", "/api/webcaller/credentials", nil).want(t, 200, "again").data(); again["password"] != pw || again["device_id"] != dev {
			t.Fatalf("a second request made new credentials: %v", again)
		}
		d := owner.do("GET", "/api/devices/"+dev, nil).want(t, 200, "device").data()
		if d["kind"] != "web" || d["name"] != "Web caller" || d["credential_expires_at"] == nil {
			t.Fatalf("the web device %v", d)
		}

		conn, status := sipSocket(t, web.URL, owner, dev)
		if status != 101 {
			t.Fatalf("the socket for the store's device: %d", status)
		}
		msg := "OPTIONS sip:pbx.example SIP/2.0\r\nFrom: <sip:dev-" + dev + "@pbx.example>;tag=a\r\nTo: <sip:pbx.example>\r\n\r\n"
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
		if _, got, err := conn.Read(ctx); err != nil || string(got) != "ok "+msg {
			t.Fatalf("got %q %v", got, err)
		}
		s.addUser(owner, "mia", defaultDepartment(t, owner), "user")
		mia := s.login("mia", "mia-password", "192.0.2.62")
		if _, status := sipSocket(t, web.URL, mia, dev); status != 404 {
			t.Fatalf("another account's device: %d", status)
		}
	})
}

// A phone app gets its own kind=app device on transport ws, opens /ws/sip next
// to the web caller without closing its socket, and loses its socket at once
// when switched off or removed.
func TestAppDeviceUsesWebSocketNextToWebCaller(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}})
			if err != nil {
				return
			}
			for {
				typ, data, err := c.Read(context.Background())
				if err != nil {
					return
				}
				_ = c.Write(context.Background(), typ, append([]byte("ok "), data...))
			}
		}))
		t.Cleanup(ast.Close)
		// CheckEvery is intentionally long so the test proves immediate socket
		// teardown when a device is switched off or removed.
		s := newServerWith(t, db, nil, func(o *Options) {
			o.WebCaller = sipws.Options{Upstream: "ws" + strings.TrimPrefix(ast.URL, "http") + "/ws", CheckEvery: time.Hour}
		})
		web := httptest.NewServer(s.srv)
		t.Cleanup(web.Close)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		miaID := s.addUser(owner, "mia", dept, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Olivia", "account_id": strconv.FormatInt(accountID(t, owner), 10)}).
			want(t, 201, "owner ext")
		owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Mia", "account_id": miaID}).
			want(t, 201, "mia ext")

		webCred := owner.do("POST", "/api/webcaller/credentials", map[string]any{
			"client_id": "web-client-00000001", "client_kind": "web",
		}).want(t, 200, "web creds").data()
		appCred := owner.do("POST", "/api/webcaller/credentials", map[string]any{
			"client_id": "app-client-00000001", "client_kind": "mobile", "client_name": "Pixel 8",
		}).want(t, 200, "app creds").data()

		webDev, _ := webCred["device_id"].(string)
		appDev, _ := appCred["device_id"].(string)
		if appDev == "" || appDev == webDev || appCred["client_kind"] != "mobile" || appCred["device_name"] != "Phone app on Pixel 8" {
			t.Fatalf("app credentials %v", appCred)
		}
		if again := owner.do("POST", "/api/webcaller/credentials", map[string]any{
			"client_id": "app-client-00000001", "client_kind": "mobile", "client_name": "Pixel 8",
		}).want(t, 200, "app creds reuse").data(); again["device_id"] != appDev || again["password"] != appCred["password"] {
			t.Fatalf("app credentials not reused: %v", again)
		}

		// Listed under own devices with kind app and removable by its owner.
		devRec := owner.do("GET", "/api/devices/"+appDev, nil).want(t, 200, "admin app device").data()
		if devRec["kind"] != "app" || devRec["transport"] != "ws" {
			t.Fatalf("app device record %v", devRec)
		}
		ownList := owner.do("GET", "/api/me/devices", nil).want(t, 200, "own devices").items()
		foundApp := false
		for _, raw := range ownList {
			d := raw.(map[string]any)
			if d["id"] == appDev && d["kind"] == "app" && d["client_kind"] == "mobile" && d["own"] == true {
				foundApp = true
			}
		}
		if !foundApp {
			t.Fatalf("app device missing from /api/me/devices: %v", ownList)
		}

		// Both web and app sockets open side by side and carry SIP.
		webConn, st := sipSocket(t, web.URL, owner, webDev)
		if st != 101 {
			t.Fatalf("web socket %d", st)
		}
		appConn, st := sipSocket(t, web.URL, owner, appDev)
		if st != 101 {
			t.Fatalf("app socket %d", st)
		}
		sendAndCheck := func(c *websocket.Conn, devID string) {
			t.Helper()
			msg := "OPTIONS sip:pbx.example SIP/2.0\r\nFrom: <sip:dev-" + devID + "@pbx.example>;tag=a\r\nTo: <sip:pbx.example>\r\n\r\n"
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
				t.Fatal(err)
			}
			if _, got, err := c.Read(ctx); err != nil || string(got) != "ok "+msg {
				t.Fatalf("got %q %v", got, err)
			}
		}
		sendAndCheck(webConn, webDev)
		sendAndCheck(appConn, appDev)

		// Another person cannot open the app device's socket or delete it.
		mia := s.login("mia", "mia-password", "192.0.2.63")
		if _, st := sipSocket(t, web.URL, mia, appDev); st != 404 {
			t.Fatalf("another account's app device: %d", st)
		}
		if a := mia.do("DELETE", "/api/me/devices/"+appDev, nil); a.status != 404 {
			t.Fatalf("another account removing app device: %d", a.status)
		}

		// Switching off the app device closes its socket at once without touching the web socket.
		owner.do("PATCH", "/api/devices/"+appDev, map[string]any{"enabled": false}).want(t, 200, "disable app device")
		if code := closeStatus(t, appConn); code != sipws.CloseDeviceGone {
			t.Fatalf("disabled app device close %d, want %d", code, sipws.CloseDeviceGone)
		}
		sendAndCheck(webConn, webDev)

		// Re-enabling lets it connect again; removing it via /api/me/devices closes it at once.
		owner.do("PATCH", "/api/devices/"+appDev, map[string]any{"enabled": true}).want(t, 200, "reenable app device")
		appConn2, st := sipSocket(t, web.URL, owner, appDev)
		if st != 101 {
			t.Fatalf("reopened app socket %d", st)
		}
		owner.do("DELETE", "/api/me/devices/"+appDev, nil).want(t, 200, "remove app device")
		if code := closeStatus(t, appConn2); code != sipws.CloseDeviceRemoved {
			t.Fatalf("removed app device close %d, want %d", code, sipws.CloseDeviceRemoved)
		}
		sendAndCheck(webConn, webDev)
	})
}
