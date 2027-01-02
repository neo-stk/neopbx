package console

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// storeDevice makes an extension with a desk phone device through the API
// and returns the device's id and SIP password.
func storeDevice(t *testing.T, owner *client, dept, number string) (string, string) {
	t.Helper()
	owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
	ext := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": "Lena Hartmann", "department_id": dept}).want(t, 201, "extension").data()
	dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext["id"], "name": "Desk phone", "kind": "desk_phone"}).want(t, 201, "device").data()
	return dev["id"].(string), dev["sip_password"].(string)
}

func TestAPhoneInTheDatabaseGetsItsDevicesPasswordAndSurvivesARestart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		devID, password := storeDevice(t, owner, head, "201")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:AA:BB:01", "model": "yealink-t54w", "device_id": devID}).
			want(t, 201, "create").data()["id"].(string)
		url := owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)

		// A second server on the same database knows the phone
		again := newServerWith(t, db, nil, nil)
		phone := again.client("198.51.100.20")
		phone.https = true
		phone.headers["User-Agent"] = "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01"
		file := phone.send("GET", strings.TrimPrefix(url, "https://pbx.example")+"001565aabb01.cfg", nil, "")
		if file.status != 200 || !strings.Contains(string(file.raw), "account.1.password = "+password) ||
			!strings.Contains(string(file.raw), "account.1.user_name = dev-"+devID) || !strings.Contains(string(file.raw), "account.1.display_name = Lena Hartmann") {
			t.Fatalf("the phone's file from the database: %d %s", file.status, file.raw)
		}
		list := owner.do("GET", "/api/phones", nil).want(t, 200, "list")
		item := list.items()[0].(map[string]any)
		if item["last_fetch"] == nil || item["department_id"] != head {
			t.Errorf("the list after the fetch: %s", list.raw)
		}
		log := owner.do("GET", "/api/provisioning/fetches", nil).want(t, 200, "fetches").items()
		if len(log) != 1 || log[0].(map[string]any)["reason"] != "config" {
			t.Errorf("the fetch log: %v", log)
		}
	})
}

// A phone refused for a changed identification keeps its old settings and
// nobody notices: Admin home names it to who sees its department, until
// its next served fetch (#1433).
func TestARefusedPhoneNeedsAttentionUntilItsNextFetch(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		sales := owner.do("POST", "/api/departments", map[string]any{"name": "Sales"}).want(t, 201, "department").data()["id"].(string)
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.150")
		devID, _ := storeDevice(t, owner, head, "201")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:AA:BB:01", "model": "yealink-t54w", "device_id": devID}).
			want(t, 201, "create").data()["id"].(string)
		url := owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)
		phone := s.client("198.51.100.20")
		phone.https = true
		fetch := func(firmware string) int {
			phone.headers["User-Agent"] = "Yealink SIP-T54W " + firmware + " 00:15:65:aa:bb:01"
			s.clock.Add(time.Minute)
			return phone.send("GET", strings.TrimPrefix(url, "https://pbx.example")+"001565aabb01.cfg", nil, "").status
		}
		item := func(c *client) map[string]any {
			t.Helper()
			return homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["phone_identity_changed"]
		}
		if got := fetch("96.86.0.100"); got != 200 {
			t.Fatalf("the first fetch: %d", got)
		}
		// The window the add opened ends
		if _, err := db.Exec(context.Background(), `UPDATE phones SET window_until = NULL`); err != nil {
			t.Fatal(err)
		}
		if got := item(owner); got != nil {
			t.Fatalf("a served phone needs attention: %v", got)
		}
		for range 2 {
			if got := fetch("97.10.0.1"); got != 404 {
				t.Fatalf("the changed phone: %d", got)
			}
		}
		got := item(owner)
		if got == nil || got["count"] != 1.0 || got["href"] != "/admin/devices/phones/"+id || got["details"].(map[string]any)["name"] != "201 Lena Hartmann" {
			t.Fatalf("the refused phone under Needs attention: %v", got)
		}
		if got := item(gina); got != nil {
			t.Errorf("another department's admin sees it: %v", got)
		}
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/phones/"+id+"/provisioning/window", nil).want(t, 200, "window")
		if got := fetch("97.10.0.1"); got != 200 {
			t.Fatalf("the fetch in the window: %d", got)
		}
		if got := item(owner); got != nil {
			t.Errorf("still there after the served fetch: %v", got)
		}
	})
}

// A phone that asks for its own URL while its window is closed waits for a
// person: Admin home and its page name it until its next served fetch. One
// that got its files at the same start does not wait.
func TestAPhoneWaitsForItsWindowUntilItsNextFetch(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		devID, _ := storeDevice(t, owner, defaultDepartment(t, owner), "201")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:AA:BB:01", "model": "yealink-t54w", "device_id": devID}).
			want(t, 201, "create").data()["id"].(string)
		url := owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)
		phone := s.client("198.51.100.20")
		phone.https = true
		phone.headers["User-Agent"] = "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01"
		fetch := func(path string, want int) {
			t.Helper()
			if got := phone.send("GET", path, nil, "").status; got != want {
				t.Fatalf("%s: %d, want %d", path, got, want)
			}
		}
		waits := func(want bool, when string) {
			t.Helper()
			item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["phone_identity_changed"]
			if (item != nil) != want {
				t.Fatalf("%s, under Needs attention: %v", when, item)
			}
			if want && (item["href"] != "/admin/devices/phones/"+id || item["details"].(map[string]any)["window"] != "true") {
				t.Errorf("%s, under Needs attention: %v", when, item)
			}
			data := owner.do("GET", "/api/phones/"+id, nil).want(t, 200, "phone").data()
			newSchemaCheck(t).want(data, "Phone")
			warned := false
			list, _ := data["warnings"].([]any)
			for _, w := range list {
				warned = warned || w.(map[string]any)["code"] == "window_closed"
			}
			if warned != want {
				t.Errorf("%s, on its page: %v", when, list)
			}
		}
		own, asked := strings.TrimPrefix(url, "https://pbx.example"), "/provisioning/mac/001565aabb01.cfg"
		fetch(own+"y000000000096.cfg", 200)
		fetch(own+"001565aabb01.cfg", 200)
		if _, err := db.Exec(context.Background(), `UPDATE phones SET window_until = NULL`); err != nil {
			t.Fatal(err)
		}
		waits(false, "served")
		fetch(asked, 404)
		waits(false, "refused right after its files")
		fetch(asked, 404)
		waits(false, "refused twice at the start that gave it its files")
		// Its last files are from three minutes earlier: a later start
		ph, err := s.srv.Phones().Store.Phone(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(context.Background(), `UPDATE phones SET last_fetch_at = ?`, store.TimeValue(ph.LastFetch.At.Add(-3*time.Minute))); err != nil {
			t.Fatal(err)
		}
		log := owner.do("GET", "/api/phones/"+id+"/fetches", nil).want(t, 200, "fetches").items()
		newSchemaCheck(t).want(log[0], "PhoneFetch")
		if log[0].(map[string]any)["reason"] != "window_closed" {
			t.Fatalf("the fetch log: %v", log[0])
		}
		waits(true, "refused at a later start")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/phones/"+id+"/provisioning/window", nil).want(t, 200, "window")
		fetch(asked, 200)
		waits(false, "let in")
	})
}

func TestTheRedirectServiceFollowsANewURLAMoveAndADelete(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		fake := provisioning.NewFakeRedirector()
		s := newServerWith(t, db, nil, func(o *Options) {
			o.PhoneRedirector = func(context.Context, string) (provisioning.Redirector, error) { return fake, nil }
		})
		owner := s.setup()
		head := defaultDepartment(t, owner)
		dev1, _ := storeDevice(t, owner, head, "201")
		dev2, _ := storeDevice(t, owner, head, "202")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example"}).want(t, 200, "settings")
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb01", "model": "yealink-t54w", "device_id": dev1}).
			want(t, 201, "create").data()["id"].(string)
		owner.do("POST", "/api/phones/"+id+"/redirect", nil).want(t, 200, "redirect")
		first := fake.URL("001565aabb01")
		if first == "" {
			t.Fatal("the service got no URL")
		}

		rotated := owner.do("POST", "/api/phones/"+id+"/provisioning/rotate", nil).want(t, 200, "rotate").data()
		if fake.URL("001565aabb01") != rotated["url"] || rotated["url"] == first || rotated["redirect_error"] != nil {
			t.Fatalf("after the rotation the service has %q, the phone %v", fake.URL("001565aabb01"), rotated)
		}
		owner.do("PATCH", "/api/phones/"+id, map[string]any{"device_id": dev2}).want(t, 200, "move")
		moved := owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "provisioning").data()["url"]
		if fake.URL("001565aabb01") != moved || moved == rotated["url"] {
			t.Fatalf("after the move the service has %q, the phone %v", fake.URL("001565aabb01"), moved)
		}
		owner.do("PATCH", "/api/phones/"+id, map[string]any{"mac": "001565aabb09"}).want(t, 200, "new MAC")
		if fake.URL("001565aabb01") != "" || fake.URL("001565aabb09") == "" {
			t.Fatalf("after a new MAC: %v", fake.Assigned)
		}
		// A rotation while the service fails stands, and says so
		fake.Fail = errors.New("service down")
		r := owner.do("POST", "/api/phones/"+id+"/provisioning/rotate", nil).want(t, 200, "rotate while down").data()
		if r["redirect_error"] != "redirect_failed" {
			t.Errorf("the rotation's answer: %v", r)
		}
		// A delete while the service fails is refused, unless asked to keep it
		if a := owner.do("DELETE", "/api/phones/"+id, nil); a.status != 502 || a.code() != "redirect_failed" {
			t.Fatalf("delete while the service fails: %d %s", a.status, a.raw)
		}
		fake.Fail = nil
		owner.do("DELETE", "/api/phones/"+id, nil).want(t, 200, "delete")
		if len(fake.Assigned) != 0 {
			t.Errorf("the deleted phone stays at the service: %v", fake.Assigned)
		}
		var actions []string
		rows, err := db.Query(context.Background(), `SELECT action FROM audit_log WHERE action LIKE 'phone.redirect%' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var a string
			_ = rows.Scan(&a)
			actions = append(actions, a)
		}
		rows.Close()
		want := "phone.redirect_set phone.redirect_set phone.redirect_set phone.redirect_removed phone.redirect_set phone.redirect_failed phone.redirect_removed"
		if strings.Join(actions, " ") != want {
			t.Errorf("audit:\n got %s\nwant %s", strings.Join(actions, " "), want)
		}
	})
}

func TestPhonesGetThePhonesPortOnThePublicHostUntilAnAddressIsSet(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, map[string]string{"NEOPBX_PROVISIONING_PORT": "3377", "NEOPBX_PUBLIC_HOST": "pbx.example.com"}, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		dev, _ := storeDevice(t, owner, head, "201")
		set := owner.do("GET", "/api/provisioning/settings", nil).want(t, 200, "settings").data()
		if set["default_base_url"] != "https://pbx.example.com:3377" || set["base_url"] != "" || set["mac_url"] != "https://pbx.example.com:3377/provisioning/mac/" {
			t.Fatalf("settings: %v", set)
		}
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "000413aabb01", "model": "snom-d385", "device_id": dev}).want(t, 201, "create").data()["id"].(string)
		owner.stepUp(ownerPassword)
		url := owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)
		if !strings.HasPrefix(url, "https://pbx.example.com:3377/provisioning/"+id+"/") {
			t.Fatalf("the phone's URL: %s", url)
		}
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://phones.example.com"}).want(t, 200, "settings")
		url = owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)
		if !strings.HasPrefix(url, "https://phones.example.com/provisioning/") {
			t.Fatalf("the phone's URL after an address was set: %s", url)
		}
	})
}

// A Snom phone asks for its phonebook with POST and without a browser's token,
// through the whole pipeline, and with POST for nothing else (#2664).
func TestASnomPhoneAsksForItsPhonebookWithPost(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		devID, _ := storeDevice(t, owner, head, "201")
		owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ben Krause", "department_id": head}).want(t, 201, "a colleague")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example", "phonebook": true}).want(t, 200, "settings")
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "00:04:13:AA:BB:01", "model": "snom-d385", "device_id": devID}).
			want(t, 201, "create").data()["id"].(string)
		path := strings.TrimPrefix(owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string), "https://pbx.example")
		path = path[:strings.LastIndexByte(path, '/')+1]
		phone := s.client("198.51.100.20")
		phone.https = true
		phone.headers["User-Agent"] = "Mozilla/4.0 (compatible; snomD385-SIP 10.1.198.19 1.1.5-dev 000413AABB01 SXM:0 UXM:0 UXMC:0)"
		file := phone.send("GET", path+"snom-000413AABB01.xml", nil, "")
		if file.status != 200 || !strings.Contains(string(file.raw), path+"phonebook.xml</extdir_url>") {
			t.Fatalf("the phone's file: %d %s", file.status, file.raw)
		}
		if len(phone.cookies) != 0 {
			t.Errorf("the phone got cookies: %v", phone.cookies)
		}
		for _, method := range []string{"POST", "GET"} {
			if book := phone.send(method, path+"phonebook.xml", nil, ""); book.status != 200 || !strings.Contains(string(book.raw), "<first_name>Ben Krause</first_name>") {
				t.Errorf("%s: %d %s", method, book.status, book.raw)
			}
		}
		// A phone still has the token's cookie of an earlier version; one that
		// comes with a session is a browser's
		phone.cookies["neopbx_csrf"] = &http.Cookie{Name: "neopbx_csrf", Value: "old"}
		if book := phone.send("POST", path+"phonebook.xml", nil, ""); book.status != 200 {
			t.Errorf("with an old token cookie: %d %s", book.status, book.raw)
		}
		phone.cookies["neopbx.sid"] = owner.cookies["neopbx.sid"]
		if book := phone.send("POST", path+"phonebook.xml", nil, ""); book.status != 403 {
			t.Errorf("with a session and no token: %d", book.status)
		}
		clear(phone.cookies)
		if got := phone.send("POST", path+"snom-000413AABB01.xml", nil, ""); got.status != 404 || strings.Contains(string(got.raw), "user_pass") {
			t.Errorf("its file with POST: %d", got.status)
		}
		if got := phone.send("POST", strings.Replace(path, id+"/", id+"/x", 1)+"phonebook.xml", nil, ""); got.status != 404 {
			t.Errorf("with another token: %d", got.status)
		}
	})
}
