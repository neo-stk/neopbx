package console

import (
	callingroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/calling"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// deskDevice makes an extension in a department with one device of a kind
// and returns the device's id.
func deskDevice(t *testing.T, owner *client, dept, number, name, kind string) string {
	t.Helper()
	ext := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "department_id": dept}).want(t, 201, "extension "+number).data()
	body := map[string]any{"extension_id": ext["id"], "name": "Desk phone", "kind": kind}
	if kind == "web" {
		body["transport"] = "ws"
	}
	return owner.do("POST", "/api/devices", body).want(t, 201, "device "+number).data()["id"].(string)
}

func deskItems(t *testing.T, c *client, query string) ([]map[string]any, float64) {
	t.Helper()
	got := c.do("GET", "/api/desk-phones"+query, nil).want(t, 200, "desk phones"+query)
	var out []map[string]any
	for _, it := range got.items() {
		out = append(out, it.(map[string]any))
	}
	return out, got.data()["total"].(float64)
}

// TestEveryDeskPhoneIsInTheList: a desk phone device somebody made on a
// person's page is in the list as set up by hand without anything else
// done, a provisioned phone as automatic, a softphone and the web caller
// are not desk phones; the filters, the search and the pages work over
// both kinds.
func TestEveryDeskPhoneIsInTheList(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		byHand := deskDevice(t, owner, head, "201", "Anna Fischer", "desk_phone")
		provisioned := deskDevice(t, owner, head, "202", "Ben Wagner", "desk_phone")
		deskDevice(t, owner, head, "203", "Clara Weber", "sip")
		deskDevice(t, owner, head, "204", "David Becker", "web")
		adapter := deskDevice(t, owner, head, "205", "Door", "adapter")

		items, total := deskItems(t, owner, "")
		if total != 3 || len(items) != 3 {
			t.Fatalf("before any phone is provisioned: %v", items)
		}
		owner.stepUp(ownerPassword)
		phoneID := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:aa:bb:02", "model": "yealink-t54w", "device_id": provisioned}).
			want(t, 201, "provision 202").data()["id"].(string)

		items, total = deskItems(t, owner, "")
		if total != 3 {
			t.Fatalf("total %v: %v", total, items)
		}
		want := []struct{ number, setup, device string }{{"201", "manual", byHand}, {"202", "automatic", provisioned}, {"205", "manual", adapter}}
		for i, w := range want {
			it := items[i]
			if it["extension_number"] != w.number || it["setup"] != w.setup || it["device_id"] != w.device || it["registration"] != "unknown" {
				t.Errorf("item %d: %v, want %v", i, it, w)
			}
		}
		if items[0]["phone_id"] != nil || items[0]["mac"] != "" || items[0]["extension_name"] != "Anna Fischer" || items[0]["department_id"] != head {
			t.Errorf("the phone set up by hand: %v", items[0])
		}
		if items[1]["phone_id"] != phoneID || items[1]["mac"] != "00:15:65:aa:bb:02" || items[1]["model"] != "yealink-t54w" || items[1]["vendor"] != "yealink" {
			t.Errorf("the provisioned phone: %v", items[1])
		}

		for query, numbers := range map[string]string{
			"?setup=manual":                  "201 205",
			"?setup=automatic":               "202",
			"?vendor=yealink":                "202",
			"?search=anna":                   "201",
			"?search=00-15-65-AA-BB-02":      "202",
			"?search=t54w":                   "202",
			"?search=20":                     "201 202 205",
			"?limit=1&offset=1":              "202",
			"?setup=manual&limit=1&offset=1": "205",
		} {
			items, _ := deskItems(t, owner, query)
			var got []string
			for _, it := range items {
				got = append(got, it["extension_number"].(string))
			}
			if strings.Join(got, " ") != numbers {
				t.Errorf("%s: %v, want %s", query, got, numbers)
			}
		}
		if _, total := deskItems(t, owner, "?limit=1"); total != 3 {
			t.Errorf("a page counts every phone: %v", total)
		}
		owner.do("GET", "/api/desk-phones?setup=other", nil).want(t, 400, "an unknown setup")
		owner.do("GET", "/api/desk-phones?vendor=nobody", nil).want(t, 400, "an unknown vendor")
	})
}

// A phone whose maker has no tones for its country says so in the list of
// phones, once and in the reader's language, and so does the preview of
// its files; a country with the same tones ends it (#1285).
func TestAPhoneWithoutItsCountrysTonesSaysSoInTheList(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		device := deskDevice(t, owner, defaultDepartment(t, owner), "202", "Ben Wagner", "desk_phone")
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example", "transport": "udp"}).want(t, 200, "settings")
		owner.stepUp(ownerPassword)
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:aa:bb:02", "model": "yealink-t54w", "device_id": device,
			"settings": map[string]any{"country": "IE"}}).want(t, 201, "phone").data()["id"].(string)
		de := s.client("192.0.2.90")
		de.cookies, de.headers = owner.cookies, map[string]string{"Accept-Language": "de"}
		for c, want := range map[*client]string{owner: "Yealink has no tones for this phone's country (Ireland)", de: "Yealink hat keine Töne für das Land dieses Telefons (Irland)"} {
			items, _ := deskItems(t, c, "")
			warnings, _ := items[0]["warnings"].([]any)
			if len(warnings) != 1 {
				t.Fatalf("warnings %v", items[0]["warnings"])
			}
			w := warnings[0].(map[string]any)
			if w["code"] != "no_tones" || !strings.HasPrefix(w["message"].(string), want) {
				t.Errorf("warning %v, want %q", w, want)
			}
			if got := c.do("GET", "/api/phones/"+id+"/config", nil).want(t, 200, "preview"); !strings.Contains(string(got.raw), want) {
				t.Errorf("the preview does not say %q", want)
			}
		}
		// Luxembourg's tones are Germany's, which Yealink has
		for _, country := range []string{"DE", "LU"} {
			owner.do("PATCH", "/api/phones/"+id, map[string]any{"settings": map[string]any{"country": country}}).want(t, 200, country)
			if items, _ := deskItems(t, owner, ""); items[0]["warnings"] != nil {
				t.Errorf("%s still warns: %v", country, items[0]["warnings"])
			}
		}
	})
}

// TestDeskPhonesStayInTheirDepartment: a manager of Sales sees the desk
// phones of Sales of both kinds, none of Support and no phone without a
// device, and reads the SIP login of Sales' phones only.
func TestDeskPhonesStayInTheirDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "mia", sales, "manager")
		owner.stepUp(ownerPassword)
		salesHand := deskDevice(t, owner, sales, "201", "Anna Fischer", "desk_phone")
		salesAuto := deskDevice(t, owner, sales, "202", "Ben Wagner", "desk_phone")
		supportHand := deskDevice(t, owner, support, "301", "Clara Weber", "desk_phone")
		supportAuto := deskDevice(t, owner, support, "302", "David Becker", "desk_phone")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb02", "model": "yealink-t54w", "device_id": salesAuto}).want(t, 201, "sales phone")
		owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb03", "model": "yealink-t54w", "device_id": supportAuto}).want(t, 201, "support phone")
		owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb04", "model": "yealink-t54w"}).want(t, 201, "a phone without a device")

		mia := s.login("mia", "mia-password", "192.0.2.61")
		items, total := deskItems(t, mia, "")
		if total != 2 || items[0]["device_id"] != salesHand || items[1]["device_id"] != salesAuto {
			t.Errorf("a manager of Sales sees: %v", items)
		}
		if _, total := deskItems(t, owner, ""); total != 5 {
			t.Errorf("the owner sees %v desk phones, want 5 (with the phone without a device)", total)
		}
		if a := mia.do("GET", "/api/devices/"+salesHand+"/sip", nil).want(t, 200, "the SIP login of Sales").data(); a["sip_username"] != "dev-"+salesHand {
			t.Errorf("SIP login: %v", a)
		}
		mia.do("GET", "/api/devices/"+supportHand+"/sip", nil).want(t, 404, "the SIP login of a Support phone")
		mia.do("POST", "/api/devices/"+supportHand+"/password/reveal", nil).want(t, 404, "the password of a Support phone")
	})
}

// TestAPhoneSetUpByHandSwitchesToAutomaticAndStaysTheSameDevice: the
// by-hand values come without the password; the password comes only
// after a step-up and is written to the audit log; giving the MAC address
// and model makes the same device a provisioned phone, with its keys.
func TestAPhoneSetUpByHandSwitchesToAutomaticAndStaysTheSameDevice(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		dev := deskDevice(t, owner, head, "201", "Anna Fischer", "desk_phone")
		owner.do("PUT", "/api/devices/"+dev+"/keys", map[string]any{"keys": []any{
			map[string]any{"kind": "speed_dial", "value": "+493023125000", "label": "Reception"},
		}}).want(t, 200, "keys")

		sip := owner.do("GET", "/api/devices/"+dev+"/sip", nil).want(t, 200, "the by-hand values")
		d := sip.data()
		if d["extension_number"] != "201" || d["extension_name"] != "Anna Fischer" || d["extension_id"] == "" || d["registration"] != "unknown" {
			t.Errorf("whose phone and its registration: %s", sip.raw)
		}
		if d["sip_username"] != "dev-"+dev || d["transport"] != "udp" || d["sip_server"] == "" || d["phone_id"] != nil || d["device_id"] != dev {
			t.Errorf("by-hand values: %s", sip.raw)
		}
		if strings.Contains(string(sip.raw), "sip_password") {
			t.Error("the by-hand values hold the password")
		}
		fresh := s.login("olivia", ownerPassword, "192.0.2.190")
		fresh.do("POST", "/api/devices/"+dev+"/password/reveal", nil).want(t, 403, "the password without a step-up")
		shown := owner.do("POST", "/api/devices/"+dev+"/password/reveal", nil).want(t, 200, "the password after a step-up").data()
		if len(shown["sip_password"].(string)) < 20 {
			t.Errorf("revealed: %v", shown)
		}
		if !strings.Contains(string(owner.do("GET", "/api/audit-log?limit=20", nil).raw), "device.password_revealed") {
			t.Error("showing the password is not in the audit log")
		}

		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		phone := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:aa:bb:46", "model": "yealink-t54w", "device_id": dev}).
			want(t, 201, "switch to automatic").data()
		if phone["device_id"] != dev {
			t.Fatalf("the phone took another device: %v", phone)
		}
		items, _ := deskItems(t, owner, "")
		if len(items) != 1 || items[0]["setup"] != "automatic" || items[0]["device_id"] != dev || items[0]["phone_id"] != phone["id"] {
			t.Errorf("after the switch: %v", items)
		}
		if d := owner.do("GET", "/api/devices/"+dev+"/sip", nil).want(t, 200, "by-hand values after").data(); d["phone_id"] != phone["id"] {
			t.Errorf("the device does not name its phone: %v", d)
		}
		// The device's keys and its SIP user go into the phone's file
		url := owner.do("GET", "/api/phones/"+phone["id"].(string)+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)
		ph := s.client("198.51.100.46")
		ph.https = true
		ph.headers["User-Agent"] = "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:46"
		common := ph.send("GET", strings.TrimPrefix(url, "https://pbx.example")+"y000000000096.cfg", nil, "")
		file := ph.send("GET", strings.TrimPrefix(url, "https://pbx.example")+"001565aabb46.cfg", nil, "")
		if !strings.Contains(string(file.raw), "account.1.user_name = dev-"+dev) || !strings.Contains(string(common.raw), "linekey.1.value = +493023125000") {
			t.Errorf("the phone's files do not carry the device:\n%s\n%s", file.raw, common.raw)
		}
	})
}

// TestShowPasswordIsLimitedPerAccount: one account shows at most
// RevealsPerHour SIP passwords an hour; the next is refused with a
// sentence and goes into the audit log (#1152).
func TestShowPasswordIsLimitedPerAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		dev := deskDevice(t, owner, head, "201", "Anna Fischer", "desk_phone")
		owner.stepUp(ownerPassword)
		for i := 0; i < callingroutes.RevealsPerHour; i++ {
			owner.do("POST", "/api/devices/"+dev+"/password/reveal", nil).want(t, 200, "a reveal within the limit")
		}
		a := owner.do("POST", "/api/devices/"+dev+"/password/reveal", nil)
		if a.status != 429 || a.code() != "password_reveal_limited" || a.header.Get("Retry-After") == "" || strings.Contains(string(a.raw), "sip_password") {
			t.Fatalf("one reveal too many: %d %s", a.status, a.raw)
		}
		if !strings.Contains(string(owner.do("GET", "/api/audit-log?action=device.password_reveal_refused", nil).want(t, 200, "audit").raw), dev) {
			t.Error("the refused reveal is not in the audit log")
		}
	})
}
