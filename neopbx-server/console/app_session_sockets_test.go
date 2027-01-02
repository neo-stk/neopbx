package console

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neo-stk/neopbx/neopbx-server/console/appsession"
	"github.com/neo-stk/neopbx/neopbx-server/console/sipws"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// appSocketRig is the console with a fake of Asterisk's WebSocket
// transport and a periodic socket check of an hour, so a socket that
// closes in the test closed because the removal said so (#746).
type appSocketRig struct {
	s       *server
	web     *httptest.Server
	changed atomic.Int64
	owner   *client
	dept    string
}

func newAppSocketRig(t *testing.T, db *store.DB) *appSocketRig {
	t.Helper()
	ast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}})
		if err != nil {
			return
		}
		for {
			if _, _, err := c.Read(context.Background()); err != nil {
				return
			}
		}
	}))
	t.Cleanup(ast.Close)
	rig := &appSocketRig{}
	rig.s = newServerWith(t, db, nil, func(o *Options) {
		o.WebCaller = sipws.Options{Upstream: "ws" + strings.TrimPrefix(ast.URL, "http") + "/ws", CheckEvery: time.Hour}
	})
	rig.s.srv.Deps().Calling.OnChange(func() { rig.changed.Add(1) })
	rig.web = httptest.NewServer(rig.s.srv)
	t.Cleanup(rig.web.Close)
	rig.owner = rig.s.setup()
	rig.owner.https = true
	rig.dept = defaultDepartment(t, rig.owner)
	return rig
}

// extension gives the account an extension, so its app gets a calling device.
func (rig *appSocketRig) extension(t *testing.T, account, number string) {
	t.Helper()
	rig.owner.do("POST", "/api/extensions", map[string]any{
		"number": number, "name": "Ext " + number, "department_id": rig.dept, "account_id": account,
	}).want(t, 201, "extension "+number)
}

// appSocket signs a phone app in and opens the SIP socket of its calling
// device.
func (rig *appSocketRig) appSocket(t *testing.T, username, password string) (appsession.Pair, string, *websocket.Conn) {
	t.Helper()
	app := newPhoneApp(rig.s)
	p := passwordTokens(t, app.password(username, password))
	device := app.request("POST", "/api/app/sip-credentials", p.AccessToken, "", nil).want(t, 200, "sip credentials").data()["device_id"].(string)
	target := rig.web.URL + sipws.Path
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(rig.web.URL, "http")+sipws.Path+"?device="+device,
		&websocket.DialOptions{Subprotocols: []string{"sip"}, HTTPHeader: http.Header{
			"Authorization": {"DPoP " + p.AccessToken},
			"DPoP":          {app.dpop("GET", target, p.AccessToken)},
		}})
	if err != nil {
		t.Fatalf("SIP socket of %s: %v", username, err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return p, device, conn
}

// closedAtOnce fails unless the socket closes well inside the hour of the
// periodic check.
func closedAtOnce(t *testing.T, conn *websocket.Conn, what string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatalf("%s: the SIP socket stayed open", what)
			}
			return
		}
	}
}

// stillOpen fails when the device's socket closed. It asks the proxy:
// a read with a deadline would close the socket itself.
func (rig *appSocketRig) stillOpen(t *testing.T, device, what string) {
	t.Helper()
	time.Sleep(100 * time.Millisecond)
	if !rig.s.srv.WebCaller().Connected(device) {
		t.Fatalf("%s: another install's SIP socket closed", what)
	}
}

// Every way an app session or its device goes closes the install's open
// SIP socket at once and tells Asterisk, also when housekeeping removes
// an expired session (#746).
func TestRemovingAnAppSessionClosesItsSIPSocketAtOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		rig := newAppSocketRig(t, db)
		owner := rig.owner
		ownerID := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		rig.extension(t, ownerID, "201")
		miaID := rig.s.addUser(owner, "mia", rig.dept, "user")
		rig.extension(t, miaID, "202")

		// A bystander install that must survive every removal below.
		_, bystander, _ := rig.appSocket(t, "mia", "mia-password")

		before := rig.changed.Load()
		p, _, conn := rig.appSocket(t, "olivia", ownerPassword)
		owner.do("DELETE", "/api/me/app-sessions/"+p.SessionID, nil).want(t, 200, "remove own app session")
		closedAtOnce(t, conn, "own app session removed")
		if rig.changed.Load() == before {
			t.Fatal("removing an app session did not tell Asterisk")
		}

		_, kept, _ := rig.appSocket(t, "olivia", ownerPassword)
		pm, _, mine := rig.appSocket(t, "mia", "mia-password")
		owner.do("DELETE", "/api/users/"+miaID+"/app-sessions/"+pm.SessionID, nil).want(t, 200, "admin removes mia's app session")
		closedAtOnce(t, mine, "app session removed by an admin")
		rig.stillOpen(t, kept, "admin removed another account's app session")

		// The admin deletes the owner's own app device on the devices page.
		_, device, conn := rig.appSocket(t, "olivia", ownerPassword)
		before = rig.changed.Load()
		owner.do("DELETE", "/api/devices/"+device, nil).want(t, 200, "delete app device")
		closedAtOnce(t, conn, "app device deleted")
		if rig.changed.Load() == before {
			t.Fatal("deleting an app device did not tell Asterisk")
		}

		// Housekeeping removes a session that expired: Asterisk hears of it
		// and the socket closes without waiting for the periodic check.
		p, device, conn = rig.appSocket(t, "olivia", ownerPassword)
		ctx := context.Background()
		if _, err := db.Exec(ctx, `UPDATE app_sessions SET expires_at = ? WHERE id = ?`,
			store.TimeValue(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)), p.SessionID); err != nil {
			t.Fatal(err)
		}
		before = rig.changed.Load()
		if _, err := rig.s.srv.Deps().Housekeeping.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		var left int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE id = ?`, device).Scan(&left); err != nil || left != 0 {
			t.Fatalf("expired app session's device left: %d %v", left, err)
		}
		if rig.changed.Load() == before {
			t.Fatal("housekeeping removed an expired app session without telling Asterisk")
		}
		closedAtOnce(t, conn, "expired app session removed by housekeeping")

		// A run with nothing to remove does not rebuild Asterisk's configuration.
		before = rig.changed.Load()
		if _, err := rig.s.srv.Deps().Housekeeping.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if rig.changed.Load() != before {
			t.Fatal("housekeeping told Asterisk although no app session expired")
		}
		rig.stillOpen(t, bystander, "after every removal")
	})
}
