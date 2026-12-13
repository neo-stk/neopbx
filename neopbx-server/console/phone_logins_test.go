package console

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/siplogins"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// TestEveryWayToAPhonesLoginsCounts (decision P98): a phone's URL, its QR
// code, its window and a login put into its file count against the same
// hourly limit as Show password, once per line the file holds and once an
// hour per phone, for a manager's session and her API token alike, in her
// department only; past the limit each is refused with its own sentence
// and the wait, and written to the audit log. "Sign in as" reaches none of
// them. The phone's own fetch is no login and works past the limit.
func TestEveryWayToAPhonesLoginsCounts(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		miaID := s.addUser(owner, "mia", sales, "manager")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		phone := func(mac, model, dev string) string {
			t.Helper()
			return owner.do("POST", "/api/phones", map[string]any{"mac": mac, "model": model, "device_id": dev}).want(t, 201, "phone "+mac).data()["id"].(string)
		}
		baseDev, basePass := deviceIn(t, owner, sales, "201")
		base := phone("00005e005302", "grandstream-dp752", baseDev)
		for slot, number := range map[string]string{"2": "202", "3": "203", "4": "204"} {
			dev, _ := deviceIn(t, owner, sales, number)
			owner.do("PUT", "/api/phones/"+base+"/handsets/"+slot, map[string]any{"device_id": dev}).want(t, 200, "handset "+slot)
		}
		var desks []string
		for i, mac := range []string{"001565aabb11", "001565aabb12", "001565aabb13"} {
			dev, _ := deviceIn(t, owner, sales, "21"+string(rune('1'+i)))
			desks = append(desks, phone(mac, "yealink-t54w", dev))
		}
		supportDev, _ := deviceIn(t, owner, support, "301")
		supportPhone := phone("001565aabb31", "yealink-t54w", supportDev)

		mia := s.login("mia", "mia-password", "192.0.2.61")
		mia.stepUp("mia-password")
		tok := mia.do("POST", "/api/tokens", map[string]any{"name": "rollout", "permissions": []string{"device.edit", "device.view"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.62")
		script.bearer = tok

		// The base's URL counts its four lines; its QR code and window in
		// the same hour count nothing more
		url := mia.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "the base's URL").data()["url"].(string)
		mia.do("GET", "/api/phones/"+base+"/provisioning/qr", nil).want(t, 200, "the base's QR code")
		mia.do("POST", "/api/phones/"+base+"/provisioning/window", nil).want(t, 200, "the base's window")
		mia.do("GET", "/api/phones/"+supportPhone+"/provisioning", nil).want(t, 404, "Support's phone from Sales")
		for i := 0; i < siplogins.LoginsPerHour-4-2; i++ {
			mia.do("POST", "/api/devices/"+baseDev+"/password/reveal", nil).want(t, 200, "a reveal")
		}
		// Her token and her session share the limit: one desk phone's URL by
		// the token, another's window by the session fill it
		script.do("GET", "/api/phones/"+desks[0]+"/provisioning", nil).want(t, 200, "a URL by her token")
		mia.do("POST", "/api/phones/"+desks[1]+"/provisioning/window", nil).want(t, 200, "a window by her session")

		refused := func(a answer, what, words string) {
			t.Helper()
			if a.status != 429 || a.code() != siplogins.CodeLogins || a.header.Get("Retry-After") == "" ||
				!strings.Contains(a.body["error"].(string), words) || strings.Contains(string(a.raw), basePass) {
				t.Errorf("%s past the limit: %d %s", what, a.status, a.raw)
			}
		}
		refused(mia.do("GET", "/api/phones/"+desks[2]+"/provisioning", nil), "a URL", "You can show it in")
		refused(script.do("GET", "/api/phones/"+desks[2]+"/provisioning/qr", nil), "a QR code", "You can show it in")
		refused(script.do("POST", "/api/phones/"+desks[2]+"/provisioning/window", nil), "a window", "You can open its window in")
		extra, _ := deviceIn(t, owner, sales, "205")
		refused(mia.do("PUT", "/api/phones/"+base+"/handsets/5", map[string]any{"device_id": extra}), "a handset", "You can add this login")
		refused(mia.do("POST", "/api/devices/"+baseDev+"/password/reveal", nil), "Show password", "You can show this password in")
		// A phone she got this hour is no new login
		mia.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "the base's URL again")

		var whats []string
		for _, it := range owner.do("GET", "/api/audit-log?action=phone.secrets_refused&limit=50", nil).want(t, 200, "audit").items() {
			e := it.(map[string]any)
			raw, _ := json.Marshal(e)
			if e["actor_name"] != "mia" || strings.Contains(string(raw), basePass) {
				t.Errorf("a refusal: %s", raw)
			}
			whats = append(whats, e["details"].(map[string]any)["what"].(string))
		}
		if got := strings.Join(whats, " "); !strings.Contains(got, "phone_url") || !strings.Contains(got, "phone_window") || !strings.Contains(got, "phone_line") {
			t.Errorf("refusals in the audit log: %s", got)
		}
		viewed := owner.do("GET", "/api/audit-log?action=phone.secrets_viewed&limit=50", nil).want(t, 200, "audit")
		if !strings.Contains(string(viewed.raw), `"lines":4`) {
			t.Errorf("the base's URL does not name its lines: %s", viewed.raw)
		}

		// Signed in as mia, no way to a phone's file opens
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": miaID, "reason": "Ticket 42"}).want(t, 200, "sign in as mia")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"
		for _, a := range []answer{
			owner.do("GET", "/api/phones/"+desks[2]+"/provisioning", nil),
			owner.do("GET", "/api/phones/"+desks[2]+"/provisioning/qr", nil),
			owner.do("POST", "/api/phones/"+desks[2]+"/provisioning/window", nil),
		} {
			if a.status != 403 {
				t.Errorf("signed in as mia: %d %s", a.status, a.raw)
			}
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop signing in as mia")
		delete(owner.headers, "X-NeoPBX-Viewing-As")

		// The base's own fetch is no login
		ph := s.client("198.51.100.70")
		ph.https = true
		ph.headers["User-Agent"] = "Grandstream DP752 1.0.21.33 00:00:5E:00:53:02"
		if f := ph.send("GET", strings.TrimPrefix(url, "https://pbx.example")+"cfg00005e005302.xml", nil, ""); f.status != 200 || !strings.Contains(string(f.raw), basePass) {
			t.Errorf("the base's own fetch past the limit: %d", f.status)
		}
	})
}

// TestAddingDevicesHasItsOwnLimit (decision P98): an account adds
// DevicesPerHour devices an hour, through its session and its tokens
// together and in every department it reaches; the next is refused with
// the wait and written to the audit log, while another account goes on
// and Show password is not used up.
func TestAddingDevicesHasItsOwnLimit(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "mia", sales, "manager")
		owner.stepUp(ownerPassword)
		salesExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Rollout", "department_id": sales}).want(t, 201, "extension").data()["id"]
		supportExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Rollout", "department_id": support}).want(t, 201, "extension").data()["id"]
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "rollout", "permissions": []string{"device.edit", "device.view"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.62")
		script.bearer = tok
		add := func(c *client, ext any) answer {
			return c.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Desk phone", "kind": "desk_phone"})
		}
		last := ""
		for i := 0; i < siplogins.DevicesPerHour; i++ {
			c, ext := script, salesExt
			if i%2 == 1 {
				c, ext = owner, supportExt
			}
			last = add(c, ext).want(t, 201, "a device").data()["id"].(string)
		}
		a := add(script, salesExt)
		if a.status != 429 || a.code() != siplogins.CodeDevices || a.header.Get("Retry-After") == "" ||
			!strings.Contains(a.body["error"].(string), "You can add more in") || strings.Contains(string(a.raw), "sip_password") {
			t.Fatalf("one device too many: %d %s", a.status, a.raw)
		}
		if a := add(owner, supportExt); a.status != 429 {
			t.Errorf("the session after its token used the limit: %d", a.status)
		}
		if got := owner.do("GET", "/api/audit-log?action=device.add_refused", nil).want(t, 200, "audit").items(); len(got) != 2 {
			t.Errorf("refused devices in the audit log: %v", got)
		}
		owner.do("POST", "/api/devices/"+last+"/password/reveal", nil).want(t, 200, "Show password after the devices")
		mia := s.login("mia", "mia-password", "192.0.2.61")
		mia.stepUp("mia-password")
		add(mia, salesExt).want(t, 201, "another account's device")
	})
}

func TestPhoneRolloutCountsOnlyDevicesAnotherAccountCreated(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServerWith(t, db, nil, nil)
		owner := server.setup()
		sales := server.department(owner, "Sales")
		server.addUser(owner, "mia", sales, "manager")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		extension := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Rollout", "department_id": sales}).want(t, 201, "extension").data()["id"]
		script := server.client("192.0.2.62")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "rollout", "permissions": []string{"device.edit", "device.view"}}).want(t, 201, "token").data()["token"].(string)
		phone := func(actor *client, index int) (string, string) {
			t.Helper()
			device := actor.do("POST", "/api/devices", map[string]any{"extension_id": extension, "name": "Desk phone", "kind": "desk_phone"})
			if device.status != 201 {
				t.Fatalf("device %d: %d %s", index, device.status, device.code())
			}
			id := device.data()["id"].(string)
			created := actor.do("POST", "/api/phones", map[string]any{"mac": fmt.Sprintf("00005e0053%02x", index), "model": "grandstream-dp752", "device_id": id})
			if created.status != 201 {
				t.Fatalf("phone %d: %d %s", index, created.status, created.code())
			}
			return "/api/phones/" + created.data()["id"].(string) + "/provisioning", id
		}
		var deviceID string
		for index := 1; index <= 60; index++ {
			path, id := phone(script, index)
			deviceID = id
			result := owner.do("GET", path, nil)
			if url, _ := result.data()["url"].(string); result.status != 200 || url == "" {
				t.Fatalf("URL %d: %d %s", index, result.status, result.code())
			}
			owner.do("POST", path+"/window", nil).want(t, 200, "open the window")
		}
		manager := server.login("mia", "mia-password", "192.0.2.61")
		manager.stepUp("mia-password")
		other, _ := phone(manager, 61)
		reveal := "/api/devices/" + deviceID + "/password/reveal"
		for range siplogins.LoginsPerHour - 1 {
			owner.do("POST", reveal, nil).want(t, 200, "Show password after the rollout")
		}
		owner.do("GET", other, nil).want(t, 200, "another account's phone counts once")
		script.do("GET", other, nil).want(t, 200, "the same phone again")
		if result := owner.do("POST", reveal, nil); result.status != 429 || result.code() != siplogins.CodeLogins {
			t.Fatalf("Show password after the last login: %d %s", result.status, result.code())
		}
		inline := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e0053ff", "model": "grandstream-dp752", "new_device": map[string]any{"extension_id": extension}})
		if inline.status != 429 || inline.code() != siplogins.CodeLogins {
			t.Fatalf("a device added inside the phone request: %d %s", inline.status, inline.code())
		}
	})
}

// deviceIn is storeDevice for a session that stepped up already.
func deviceIn(t *testing.T, owner *client, dept, number string) (string, string) {
	t.Helper()
	ext := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": "Lena Hartmann", "department_id": dept}).want(t, 201, "extension").data()
	dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext["id"], "name": "Desk phone", "kind": "desk_phone"}).want(t, 201, "device").data()
	return dev["id"].(string), dev["sip_password"].(string)
}

// TestAPhonesDevicesCountWhateverTheFileWrites (decision P98): a phone's
// URL and window count every device its file can hold, also one that is
// switched off for the moment or a handset the file leaves out, since the
// file writes them again as soon as that changes. An account past its
// limit gets neither by switching the phone's device off first.
func TestAPhonesDevicesCountWhateverTheFileWrites(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mia", sales, "manager")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		baseDev, _ := deviceIn(t, owner, sales, "201")
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": baseDev}).
			want(t, 201, "base").data()["id"].(string)
		var handsets []string
		for slot, number := range map[string]string{"2": "202", "3": "203"} {
			dev, _ := deviceIn(t, owner, sales, number)
			handsets = append(handsets, dev)
			owner.do("PUT", "/api/phones/"+base+"/handsets/"+slot, map[string]any{"device_id": dev}).want(t, 200, "handset "+slot)
		}

		mia := s.login("mia", "mia-password", "192.0.2.61")
		mia.stepUp("mia-password")
		tok := mia.do("POST", "/api/tokens", map[string]any{"name": "rollout", "permissions": []string{"device.edit", "device.view"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.62")
		script.bearer = tok

		// A handset switched off still counts
		script.do("PATCH", "/api/devices/"+handsets[0], map[string]any{"enabled": false}).want(t, 200, "a handset off")
		script.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "the base's URL")
		viewed := owner.do("GET", "/api/audit-log?action=phone.secrets_viewed&limit=50", nil).want(t, 200, "audit")
		if !strings.Contains(string(viewed.raw), `"lines":3`) {
			t.Errorf("the base's URL with a handset off does not count three: %s", viewed.raw)
		}
		for i := 0; i < siplogins.LoginsPerHour-3; i++ {
			mia.do("POST", "/api/devices/"+baseDev+"/password/reveal", nil).want(t, 200, "a reveal")
		}

		// Past the limit, a desk phone whose device is off gives neither
		desk, _ := deviceIn(t, owner, sales, "211")
		deskPhone := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb11", "model": "yealink-t54w", "device_id": desk}).
			want(t, 201, "desk phone").data()["id"].(string)
		script.do("PATCH", "/api/devices/"+desk, map[string]any{"enabled": false}).want(t, 200, "the desk phone's device off")
		for _, a := range []answer{
			script.do("GET", "/api/phones/"+deskPhone+"/provisioning", nil),
			script.do("GET", "/api/phones/"+deskPhone+"/provisioning/qr", nil),
			script.do("POST", "/api/phones/"+deskPhone+"/provisioning/window", nil),
		} {
			if a.status != 429 || a.code() != siplogins.CodeLogins {
				t.Errorf("a way to a phone whose device is off past the limit: %d %s", a.status, a.raw)
			}
		}
	})
}
