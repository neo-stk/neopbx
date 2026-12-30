package console

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/productversion"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc/gateway"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
)

// A site from its creation to its deletion through the API: the devices,
// a pairing code behind a step-up, the gateway's redemption without a
// sign-in, forgetting the gateway, and the audit entries on the way.
func TestSitePairsAGatewayThroughTheAPI(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		site := owner.do("POST", "/api/sites", map[string]any{"name": "Hamburg office", "settings": map[string]any{"pnp": true}}).
			want(t, 201, "create").data()
		id := site["id"].(string)
		settings := site["settings"].(map[string]any)
		if site["state"] != "not_paired" || site["paired"] != false || settings["sip_port"] != float64(5060) || settings["pnp"] != true ||
			settings["media_ports"] != "20000-20999" {
			t.Fatalf("site %v", site)
		}
		if r := owner.do("POST", "/api/sites", map[string]any{"name": "hamburg office"}); r.status != 409 || r.code() != "site_name_taken" {
			t.Fatalf("a second site with the name: %d %s", r.status, r.raw)
		}
		if r := owner.do("PATCH", "/api/sites/"+id, map[string]any{"settings": map[string]any{"sip_port": 70000}}); r.status != 400 ||
			r.code() != "site_settings_invalid" {
			t.Fatalf("a bad port: %d %s", r.status, r.raw)
		}

		if r := owner.do("POST", "/api/sites/"+id+"/code", nil); r.status != 403 || r.code() != "step_up_required" {
			t.Fatalf("a code without a step-up: %d %s", r.status, r.raw)
		}
		owner.stepUp(ownerPassword)

		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()
		desk := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext["id"], "name": "Desk", "kind": "desk_phone"}).
			want(t, 201, "device").data()["id"].(string)
		web := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext["id"], "name": "Browser", "kind": "web"}).
			want(t, 201, "device").data()["id"].(string)
		if r := owner.do("PUT", "/api/sites/"+id+"/devices", map[string]any{"device_ids": []string{web}}); r.status != 400 ||
			r.code() != "site_device_kind" {
			t.Fatalf("a web caller: %d %s", r.status, r.raw)
		}
		list := owner.do("PUT", "/api/sites/"+id+"/devices", map[string]any{"device_ids": []string{desk}}).want(t, 200, "devices").data()
		if items := list["items"].([]any); len(items) != 1 || items[0].(map[string]any)["extension_number"] != "201" {
			t.Fatalf("devices %v", list)
		}

		code := owner.do("POST", "/api/sites/"+id+"/code", nil).want(t, 200, "code").data()
		c := code["code"].(string)
		if len(c) != 24 || !strings.Contains(code["install_command"].(string), "--code "+c) ||
			!strings.Contains(code["install_command"].(string), "sh -s -- --version "+productversion.Product()+" --server https://") ||
			!strings.HasPrefix(code["server"].(string), "https://") {
			t.Fatalf("code %v", code)
		}

		gw := s.client("192.0.2.80")
		if r := gw.do("POST", "/api/sites/pair", map[string]any{"code": "AAAA-BBBB-CCCC-DDDD-EEEE"}); r.status != 400 ||
			r.code() != "site_code_invalid" {
			t.Fatalf("a wrong code: %d %s", r.status, r.raw)
		}
		// The gateway's own pairing against the console over HTTPS, as
		// neopbx-sbc pair runs it: no session, no API token.
		console := httptest.NewTLSServer(s.srv)
		t.Cleanup(console.Close)
		state, err := gateway.Pair(t.Context(), gateway.PairOptions{Server: console.URL, Code: strings.ToLower(c), Version: "0.0.9",
			Pin: "sha256:" + sbc.PinOf(console.Certificate())})
		if err != nil {
			t.Fatalf("neopbx-sbc pair: %v", err)
		}
		secret := state.Secret
		if state.SiteID != id || len(secret) < 40 || !state.Settings.PnP {
			t.Fatalf("pair answer %+v", state)
		}
		if _, err := gateway.Pair(t.Context(), gateway.PairOptions{Server: console.URL, Code: c,
			Pin: "sha256:" + sbc.PinOf(console.Certificate())}); err == nil {
			t.Fatal("a code worked twice")
		}
		host, _ := os.Hostname()
		got := owner.do("GET", "/api/sites/"+id, nil).want(t, 200, "get").data()
		if got["paired"] != true || got["state"] != "disconnected" || got["gateway_host"] != host || got["gateway_arch"] != runtime.GOARCH ||
			got["gateway_version"] != "0.0.9" {
			t.Fatalf("paired site %v", got)
		}
		st := owner.do("GET", "/api/sites/"+id+"/status", nil).want(t, 200, "status").data()
		if st["connected"] != false || st["last_refusal"] != nil {
			t.Fatalf("status %v", st)
		}

		audit := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"site.created", "site.devices_changed", "site.code_made", "site.paired"} {
			if !strings.Contains(audit, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		if strings.Contains(audit, c) || strings.Contains(audit, secret) {
			t.Error("the audit log holds the code or the secret")
		}
		for _, path := range []string{"/api/sites", "/api/sites/" + id} {
			if raw := string(owner.do("GET", path, nil).want(t, 200, path).raw); strings.Contains(raw, secret) {
				t.Errorf("%s shows the secret", path)
			}
		}

		owner.do("POST", "/api/sites/"+id+"/unpair", nil).want(t, 200, "unpair")
		if _, err := sites.BySecret(t.Context(), db, secret); err == nil {
			t.Fatal("a forgotten gateway still gets in")
		}
		owner.do("DELETE", "/api/sites/"+id, nil).want(t, 200, "delete")
		if r := owner.do("GET", "/api/sites/"+id, nil); r.status != 404 || r.code() != "site_not_found" {
			t.Fatalf("after delete: %d %s", r.status, r.raw)
		}
		audit = string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
		if !strings.Contains(audit, `"site.unpaired"`) || !strings.Contains(audit, `"site.deleted"`) {
			t.Error("no audit entries for unpair and delete")
		}
	})
}

func TestSiteSocketLimitsOnlyTheGatewayHello(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		srv := newServer(t, db, nil)
		owner := srv.setup()
		id := owner.do("POST", "/api/sites", map[string]any{"name": "Branch"}).want(t, 201, "site").data()["id"].(string)
		owner.stepUp(ownerPassword)
		code := owner.do("POST", "/api/sites/"+id+"/code", nil).want(t, 200, "code").data()["code"].(string)
		state := srv.client("192.0.2.80").do("POST", sbc.PairPath, map[string]any{"code": code}).want(t, 200, "pair").data()
		hello, err := json.Marshal(sbc.Hello{Secret: state["secret"].(string), Host: "gateway"})
		if err != nil {
			t.Fatal(err)
		}
		front := httptest.NewServer(srv.srv)
		defer front.Close()
		for _, size := range []int{4097, 4096} {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(front.URL, "http")+sbc.SocketPath, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.CloseNow()
			write := func(kind byte, body []byte) {
				t.Helper()
				if err := conn.Write(ctx, websocket.MessageBinary, sbc.EncodeFrame(sbc.Frame{Type: kind, Body: body})); err != nil {
					t.Fatal(err)
				}
			}
			write(sbc.FrameHello, append(hello, bytes.Repeat([]byte(" "), size-len(hello))...))
			_, msg, err := conn.Read(ctx)
			if size == 4097 {
				if websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
					t.Errorf("oversized hello: got %d bytes and %v, want a size refusal", len(msg), err)
				}
				conn.CloseNow()
				continue
			}
			if frame, decodeErr := sbc.DecodeFrame(msg); err != nil || decodeErr != nil || frame.Type != sbc.FrameWelcome {
				t.Fatalf("hello at the limit: %d, %v, %v", frame.Type, err, decodeErr)
			}
			write(sbc.FrameStats, append([]byte("{}"), bytes.Repeat([]byte(" "), 4096)...))
			write(sbc.FramePing, []byte("12345678"))
			_, msg, err = conn.Read(ctx)
			if frame, decodeErr := sbc.DecodeFrame(msg); err != nil || decodeErr != nil || frame.Type != sbc.FramePong || string(frame.Body) != "12345678" {
				t.Fatalf("after a larger stats frame: %d, %v, %v", frame.Type, err, decodeErr)
			}
		}
	})
}

func TestSitesBelongToTheWholeServer(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.171")
		if r := gina.do("POST", "/api/sites", map[string]any{"name": "Own"}); r.status != 403 {
			t.Fatalf("a department role made a site: %d %s", r.status, r.raw)
		}
		main := defaultDepartment(t, owner)
		head := owner.do("POST", "/api/sites", map[string]any{"name": "Head office", "department_id": main}).want(t, 201, "create").data()["id"].(string)
		shared := owner.do("POST", "/api/sites", map[string]any{"name": "Shared"}).want(t, 201, "create").data()["id"].(string)
		if r := gina.do("GET", "/api/sites/"+head, nil); r.status != 404 || r.code() != "site_not_found" {
			t.Fatalf("another department's site: %d %s", r.status, r.raw)
		}
		if r := gina.do("GET", "/api/sites/"+shared, nil); r.status != 200 {
			t.Fatalf("a site of every department: %d %s", r.status, r.raw)
		}
		if r := gina.do("PATCH", "/api/sites/"+shared, map[string]any{"name": "Mine"}); r.status != 403 || r.code() != "permission_denied" {
			t.Fatalf("a department role changed a site: %d %s", r.status, r.raw)
		}
		// A device of Sales does not go into a site of the main department.
		owner.stepUp(ownerPassword)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Gina", "department_id": sales}).
			want(t, 201, "extension").data()
		dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext["id"], "name": "Desk", "kind": "desk_phone"}).
			want(t, 201, "device").data()["id"].(string)
		if r := owner.do("PUT", "/api/sites/"+head+"/devices", map[string]any{"device_ids": []string{dev}}); r.status != 400 ||
			r.code() != "site_device_department" {
			t.Fatalf("a device of another department: %d %s", r.status, r.raw)
		}
	})
}

// The first site opens the UDP port of the tunnel at once. While another program has it,
// the site's page and Admin home say so, and only who manages every site learns which.
func TestTheFirstSiteOpensTheTunnelsPort(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.171")
		other, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		port := other.LocalAddr().(*net.UDPAddr).Port
		s.srv.deps.Sites.KeepQUIC(t.Context(), other.LocalAddr().String(), port, &tls.Config{})
		home := func() bool {
			return strings.Contains(string(owner.do("GET", "/api/console/home", nil).want(t, 200, "home").raw), "sites_port_closed")
		}
		problem := func(c *client, id string) any {
			return c.do("GET", "/api/sites/"+id+"/status", nil).want(t, 200, "status").data()["port_problem"]
		}
		if home() {
			t.Error("Admin home warns without a site")
		}
		id := owner.do("POST", "/api/sites", map[string]any{"name": "Hamburg office"}).want(t, 201, "create").data()["id"].(string)
		p, _ := problem(owner, id).(map[string]any)
		if !home() || p["port"] != float64(port) || p["code"] != "taken" || p["by"] == "" {
			t.Errorf("a port another program has: %v, on Admin home: %v", p, home())
		}
		newSchemaCheck(t).want(owner.do("GET", "/api/sites/"+id+"/status", nil).data(), "SiteStatus")
		if p, _ := problem(gina, id).(map[string]any); p["code"] != "taken" || p["by"] != "" {
			t.Errorf("a department's administrator: %v", p)
		}
		other.Close()
		owner.do("POST", "/api/sites", map[string]any{"name": "Munich branch"}).want(t, 201, "create")
		if home() || problem(owner, id) != nil {
			t.Errorf("the port is free: %v", problem(owner, id))
		}
		if c, err := net.ListenPacket("udp", other.LocalAddr().String()); err == nil {
			c.Close()
			t.Error("the port is not open")
		}
	})
}

// The emergency line of the site's own (#2868): set and removed with a step-up by
// whoever may change the server's lines, its password never given out again nor
// kept for another device, and a test call only while a gateway is there.
func TestASitesOwnEmergencyLine(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		id := owner.do("POST", "/api/sites", map[string]any{"name": "Office"}).want(t, 201, "create").data()["id"].(string)
		path := "/api/sites/" + id + "/emergency-line"
		line := map[string]any{"address": "192.168.1.30", "user": "gateway", "password": "adapter-secret"}
		for route, body := range map[string]map[string]any{"PUT ": line, "DELETE ": nil, "POST /test": {"number": "+493023125000"}} {
			method, rest, _ := strings.Cut(route, " ")
			if r := owner.do(method, path+rest, body); r.status != 403 || r.code() != "step_up_required" {
				t.Fatalf("%s without a step-up: %d %s", route, r.status, r.raw)
			}
		}
		owner.stepUp(ownerPassword)
		got := owner.do("PUT", path, line).want(t, 200, "set").data()["emergency_line"].(map[string]any)
		if got["address"] != "192.168.1.30" || got["port"] != 5060.0 || got["calls"] != 1.0 || got["has_password"] != true || got["user"] != "gateway" {
			t.Fatalf("the line %v", got)
		}
		for _, bad := range []map[string]any{{"address": "203.0.113.7"}, {"address": "adapter.lan"}, {"address": ""},
			{"address": "192.168.1.30", "port": 70000}, {"address": "192.168.1.30", "calls": 31}, {"address": "192.168.1.30", "user": "a b"},
			{"address": "192.168.1.30", "user": "a", "password": "a\r\nb"}} {
			if r := owner.do("PUT", path, bad); r.status != 400 {
				t.Errorf("%v: %d %s", bad, r.status, r.raw)
			}
		}
		keeps := owner.do("PUT", path, map[string]any{"address": "192.168.1.30", "user": "gateway", "calls": 2}).want(t, 200, "calls").data()["emergency_line"].(map[string]any)
		other := owner.do("PUT", path, map[string]any{"address": "192.168.1.31", "user": "gateway"}).want(t, 200, "another device").data()["emergency_line"].(map[string]any)
		if keeps["has_password"] != true || keeps["calls"] != 2.0 || other["has_password"] != false {
			t.Errorf("the password after a change: %v, for another device %v", keeps, other)
		}
		owner.do("PUT", path, line).want(t, 200, "set again")
		st := owner.do("GET", "/api/sites/"+id+"/status", nil).want(t, 200, "status").data()["emergency_line"].(map[string]any)
		if st["state"] != "unknown" || st["test"] != nil {
			t.Errorf("the line's state %v", st)
		}
		if r := owner.do("POST", path+"/test", map[string]any{"number": "112"}); r.status != 400 || r.code() != "site_line_test_number" {
			t.Errorf("a test call to 112: %d %s", r.status, r.raw)
		}
		if r := owner.do("POST", path+"/test", map[string]any{"number": "+493023125000"}); r.status != 409 || r.code() != "site_line_gateway" {
			t.Errorf("a test call without a gateway: %d %s", r.status, r.raw)
		}
		owner.do("DELETE", path, nil).want(t, 200, "remove")
		if r := owner.do("DELETE", path, nil); r.status != 404 || r.code() != "site_line_none" {
			t.Errorf("removed twice: %d %s", r.status, r.raw)
		}
		audit := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
		for _, action := range []string{"site.emergency_line_set", "site.emergency_line_removed"} {
			if !strings.Contains(audit, `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		if all := audit + string(owner.do("GET", "/api/sites", nil).raw); strings.Contains(all, "adapter-secret") {
			t.Error("the password shows")
		}
	})
}
