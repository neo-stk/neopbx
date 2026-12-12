package console

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// phoneServer is the console with a phone store the test fills with
// devices, as the device model of phase 1 will.
func phoneServer(t *testing.T, db *store.DB) (*server, *provisioning.MemoryStore) {
	t.Helper()
	phones := provisioning.NewMemoryStore()
	s := newServerWith(t, db, nil, func(o *Options) { o.PhoneStore = phones })
	return s, phones
}

func deptID(t *testing.T, s string) int64 {
	t.Helper()
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAPhoneFromTheAPIToItsFiles(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, phones := phoneServer(t, db)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		phones.AddDevice(provisioning.Device{ID: "17", DepartmentID: deptID(t, head), Username: "dev-17", Password: "sip-pass-17",
			Name: "Anna Fischer", Extension: "201", Enabled: true})

		// No URL before the server's address for phones is set. A phone with
		// a device needs a step-up from a browser session (#579).
		owner.stepUp(ownerPassword)
		created := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:AA:BB:01", "model": "yealink-t54w", "device_id": "17",
			"keys": []map[string]any{{"index": 3, "kind": "blf", "value": "202", "label": "Ben"}}}).want(t, 201, "create")
		id := created.data()["id"].(string)
		if created.data()["mac"] != "00:15:65:aa:bb:01" || created.data()["department_id"] != head || created.data()["window_until"] == nil {
			t.Errorf("created: %s", created.raw)
		}
		if strings.Contains(string(created.raw), "admin_password") {
			t.Error("the phone's answer holds its admin password")
		}
		fresh := s.login("olivia", ownerPassword, "192.0.2.189")
		fresh.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 403, "the URL without a step-up")
		fresh.do("GET", "/api/phones/"+id+"/provisioning/qr", nil).want(t, 403, "the QR code without a step-up")
		fresh.do("POST", "/api/phones/"+id+"/provisioning/rotate", nil).want(t, 403, "a new URL without a step-up")
		fresh.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 403, "settings without a step-up")
		owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 409, "provisioning without an address")
		owner.do("POST", "/api/phones/"+id+"/provisioning/rotate", nil).want(t, 409, "a new URL without an address")
		if ph, err := phones.Phone(context.Background(), id); err != nil || ph.TokenGeneration != 0 {
			t.Errorf("a refused rotation changed the URL: %+v %v", ph, err)
		}
		set := owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/", "transport": "udp", "srtp": "optional"})
		if set.status != 400 || set.code() != "settings_invalid" || !strings.Contains(set.body["error"].(string), "srtp") {
			t.Errorf("SRTP over UDP: %d %s", set.status, set.raw)
		}
		if a := owner.do("PATCH", "/api/provisioning/settings", map[string]any{"pnp": true, "pnp_interface": "eth0; rm"}); a.status != 400 || !strings.Contains(a.body["error"].(string), "pnp_interface") {
			t.Errorf("a bad interface: %d %s", a.status, a.raw)
		}
		set = owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		if set.data()["pnp"] != false {
			t.Errorf("PnP is on without being asked: %s", set.raw)
		}
		if set.data()["mac_url"] != "https://pbx.example/provisioning/mac/" {
			t.Errorf("settings: %s", set.raw)
		}

		prov := owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "provisioning").data()
		url := prov["url"].(string)
		if !strings.HasPrefix(url, "https://pbx.example/provisioning/"+id+"/") || len(prov["admin_password"].(string)) != 20 {
			t.Fatalf("provisioning: %v", prov)
		}
		if m := prov["manual"].(map[string]any); m["user"] != "dev-17" || m["device_id"] != "17" || m["password"] != nil || m["sip_server"] != "pbx.example" {
			t.Errorf("manual: %v", m)
		}
		qr := owner.do("GET", "/api/phones/"+id+"/provisioning/qr", nil).want(t, 200, "qr")
		if qr.header.Get("Content-Type") != "image/svg+xml" || !strings.HasPrefix(string(qr.raw), "<svg") {
			t.Errorf("qr: %s %.60s", qr.header.Get("Content-Type"), qr.raw)
		}

		// The phone fetches its MAC file through the whole pipeline, over HTTPS
		phone := s.client("198.51.100.20")
		phone.https = true
		phone.headers["User-Agent"] = "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01"
		path := strings.TrimPrefix(url, "https://pbx.example")
		file := phone.send("GET", path+"001565aabb01.cfg", nil, "")
		if file.status != 200 || !strings.Contains(string(file.raw), "account.1.password = sip-pass-17") {
			t.Fatalf("the phone's file: %d %s", file.status, file.raw)
		}
		phone.https = false
		if got := phone.send("GET", path+"001565aabb01.cfg", nil, ""); got.status != 404 {
			t.Errorf("over plain HTTP: %d", got.status)
		}

		cfg := owner.do("GET", "/api/phones/"+id+"/config", nil).want(t, 200, "config")
		if strings.Contains(string(cfg.raw), "sip-pass-17") || !strings.Contains(string(cfg.raw), "account.1.password = ********") {
			t.Errorf("the preview: %s", cfg.raw)
		}
		// The token opens the files like a password: the preview hides it
		// too, so only the provisioning route, which is audited, shows it
		token := strings.TrimSuffix(strings.TrimPrefix(url, "https://pbx.example/provisioning/"+id+"/"), "/")
		if strings.Contains(string(cfg.raw), token) || !strings.Contains(string(cfg.raw), "/provisioning/"+id+"/********/") {
			t.Errorf("the preview shows the phone's URL: %s", cfg.raw)
		}
		log := owner.do("GET", "/api/phones/"+id+"/fetches", nil).want(t, 200, "fetches").items()
		if len(log) != 2 || log[0].(map[string]any)["reason"] != "needs_https" || log[1].(map[string]any)["result"] != "served" {
			t.Errorf("fetch log: %v", log)
		}

		// Without Asterisk there is nobody to send the NOTIFY
		if a := owner.do("POST", "/api/phones/"+id+"/resync", nil); a.status != 409 || a.code() != "asterisk_off" {
			t.Errorf("resync: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/phones/"+id+"/redirect", nil); a.status != 409 || a.code() != "redirect_not_set_up" {
			t.Errorf("redirect: %d %s", a.status, a.raw)
		}

		// A new URL makes the old one useless
		owner.do("POST", "/api/phones/"+id+"/provisioning/rotate", nil).want(t, 200, "rotate")
		phone.https = true
		if got := phone.send("GET", path+"001565aabb01.cfg", nil, ""); got.status != 404 {
			t.Errorf("the old URL after rotate: %d", got.status)
		}

		up := owner.do("PATCH", "/api/phones/"+id, map[string]any{"model": "yealink-t31g", "keys": []map[string]any{{"index": 30, "kind": "blf", "value": "202"}}})
		if up.status != 400 || up.code() != "phone_invalid" {
			t.Errorf("a key a T31G does not have: %d %s", up.status, up.raw)
		}
		owner.do("PATCH", "/api/phones/"+id, map[string]any{"model": "yealink-t31g", "keys": []map[string]any{}}).want(t, 200, "model change")

		var actions []string
		rows, err := db.Query(context.Background(), `SELECT action FROM audit_log WHERE target_type = 'phone' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var a string
			_ = rows.Scan(&a)
			actions = append(actions, a)
		}
		rows.Close()
		want := "phone.created phone.secrets_viewed phone.secrets_viewed phone.config_fetched phone.config_refused phone.url_rotated phone.config_refused phone.updated"
		if strings.Join(actions, " ") != want {
			t.Errorf("audit log:\n got %s\nwant %s", strings.Join(actions, " "), want)
		}
		owner.do("DELETE", "/api/phones/"+id, nil).want(t, 200, "delete")
		owner.do("GET", "/api/phones/"+id, nil).want(t, 404, "deleted")
	})
}

func TestPhonesStayInTheirDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, phones := phoneServer(t, db)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "mia", sales, "manager")
		phones.AddDevice(provisioning.Device{ID: "1", DepartmentID: deptID(t, sales), Username: "dev-1", Password: "p1", Extension: "201", Enabled: true})
		phones.AddDevice(provisioning.Device{ID: "2", DepartmentID: deptID(t, support), Username: "dev-2", Password: "p2", Extension: "301", Enabled: true})
		owner.stepUp(ownerPassword) // a phone with a device needs one (#579)
		inSupport := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb02", "model": "yealink-t54w", "device_id": "2"}).want(t, 201, "support phone").data()["id"].(string)
		owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb03", "model": "yealink-t54w"}).want(t, 201, "a phone without a device")

		mia := s.login("mia", "mia-password", "192.0.2.60")
		mia.stepUp("mia-password")
		if mia.do("GET", "/api/phones", nil).want(t, 200, "list").data()["total"] != float64(0) {
			t.Error("a manager of Sales sees phones of Support or without a device")
		}
		mia.do("GET", "/api/phones/"+inSupport, nil).want(t, 404, "a phone of Support")
		mia.do("PATCH", "/api/phones/"+inSupport, map[string]any{"device_id": "1"}).want(t, 404, "taking a phone of Support")
		if a := mia.do("POST", "/api/phones", map[string]any{"mac": "001565aabb04", "model": "yealink-t54w", "device_id": "2"}); a.status != 400 || a.code() != "device_not_found" {
			t.Errorf("a phone on a device of Support: %d %s", a.status, a.raw)
		}
		if a := mia.do("POST", "/api/phones", map[string]any{"mac": "001565aabb04", "model": "yealink-t54w"}); a.status != 400 || a.code() != "device_not_found" {
			t.Errorf("a phone without a device from a department role: %d %s", a.status, a.raw)
		}
		mine := mia.do("POST", "/api/phones", map[string]any{"mac": "001565aabb04", "model": "snom-d385", "device_id": "1"}).want(t, 201, "own phone")
		if mine.data()["department_id"] != sales {
			t.Errorf("own phone: %s", mine.raw)
		}
		if a := mia.do("POST", "/api/phones", map[string]any{"mac": "00-15-65-AA-BB-04", "model": "yealink-t54w", "device_id": "1"}); a.status != 409 || a.code() != "mac_taken" {
			t.Errorf("the same MAC twice: %d %s", a.status, a.raw)
		}
		if owner.do("GET", "/api/phones", nil).want(t, 200, "owner list").data()["total"] != float64(3) {
			t.Error("the owner does not see every phone")
		}
		models := mia.do("GET", "/api/provisioning/models?vendor=snom", nil).want(t, 200, "models")
		catalog, err := provisioning.LoadCatalog()
		if err != nil {
			t.Fatal(err)
		}
		if models.data()["total"] != float64(len(catalog.Vendor("snom").Models)) {
			t.Errorf("snom models: %s", models.raw)
		}
		mia.do("GET", "/api/provisioning/models/yealink-t54w", nil).want(t, 200, "model")
		mia.do("GET", "/api/provisioning/settings", nil).want(t, 403, "settings need server.config")
		// Phones that asked over SIP PnP belong to no department yet
		mia.do("GET", "/api/provisioning/discovered", nil).want(t, 403, "discovered phones for a department role")
		owner.do("GET", "/api/provisioning/discovered", nil).want(t, 200, "discovered phones for the owner")
	})
}
