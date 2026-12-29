package console

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// deskPhone makes an extension in a department with a provisioned phone and
// returns the ids of the phone and its device.
func deskPhone(t *testing.T, by *client, number, department, mac, account string) (phone, device string) {
	t.Helper()
	in := map[string]any{"number": number, "name": "Desk " + number, "department_id": department}
	if account != "" {
		in["account_id"] = account
	}
	ext := by.do("POST", "/api/extensions", in).want(t, 201, "extension "+number).data()["id"]
	by.stepUp(ownerPassword)
	made := by.do("POST", "/api/phones", map[string]any{"mac": mac, "model": "yealink-t54w",
		"new_device": map[string]any{"extension_id": ext}}).want(t, 201, "phone "+number).data()
	return made["id"].(string), made["device_id"].(string)
}

// A change of a device's keys tells its phone to fetch them at once, also
// when the phone's own person makes it, and opens no provisioning window:
// that needs device.edit (#293). The same keys again tell nobody.
func TestNewKeysTellThePhoneAndOpenNoWindow(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		n := &notified{}
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneNotifier = n })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		phone, dev := deskPhone(t, owner, "201", main, "001565aabb40", ben)
		_, other := deskPhone(t, owner, "202", main, "001565aabb41", "")
		if _, err := db.Exec(context.Background(), `UPDATE phones SET window_until = NULL, window_address = '',
			last_fetch_at = created_at, last_fetch_address = '198.51.100.7', last_fetch_user_agent = 'Yealink SIP-T54W 96.86.0.100'`); err != nil {
			t.Fatal(err)
		}
		n.take()
		b := s.login("ben", "ben-password", "192.0.2.173")
		keys := map[string]any{"keys": []any{map[string]any{"kind": "speed_dial", "value": "202", "label": "Ada"}}}
		b.do("PUT", "/api/devices/"+dev+"/keys", keys).want(t, 200, "own keys")
		if got := n.take(); len(got) != 1 || got[0] != provisioning.NotifyCheckSync+" dev-"+dev {
			t.Errorf("told %v", got)
		}
		if v := owner.do("GET", "/api/phones/"+phone, nil).want(t, 200, "phone").data(); v["window_until"] != nil || v["window_address"] != nil {
			t.Errorf("a person's keys opened the window: %v %v", v["window_until"], v["window_address"])
		}
		b.do("PUT", "/api/devices/"+dev+"/keys", keys).want(t, 200, "the same keys")
		b.do("PUT", "/api/devices/"+other+"/keys", keys).want(t, 404, "somebody else's keys")
		if got := n.take(); len(got) != 0 {
			t.Errorf("told %v without a change", got)
		}
		audits := 0
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'phone.resynced' AND target_id = ? AND details LIKE '%keys_changed%' AND details LIKE '%sent%'`,
			phone).Scan(&audits); err != nil || audits != 1 {
			t.Errorf("%d audit entries: %v", audits, err)
		}
	})
}

// A DECT base has no keys: the person of its first handset does not make
// it fetch the files of everybody's handsets.
func TestKeysOfOneHandsetDoNotReachTheBase(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		n := &notified{}
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneNotifier = n })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "department_id": main, "account_id": ben}).want(t, 201, "extension").data()["id"]
		owner.stepUp(ownerPassword)
		dev := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb70", "model": "yealink-w70b",
			"new_device": map[string]any{"extension_id": ext}}).want(t, 201, "base").data()["device_id"].(string)
		n.take()
		s.login("ben", "ben-password", "192.0.2.174").do("PUT", "/api/devices/"+dev+"/keys",
			map[string]any{"keys": []any{map[string]any{"kind": "speed_dial", "value": "202", "label": "Ada"}}}).want(t, 200, "own keys")
		if got := n.take(); len(got) != 0 {
			t.Errorf("told the base: %v", got)
		}
	})
}

// The firmware address and the log server of a phone are set with
// device.edit in its department alone, are held to the server's rules, and
// the audit log says where a phone loads its firmware from now (#431). It
// holds between departments and between companies.
func TestAPhonesFirmwareAndLogServerAreHeldToTheRules(t *testing.T) {
	for _, multi := range []bool{false, true} {
		t.Run(fmt.Sprintf("companies=%v", multi), func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				s := newServer(t, db, nil)
				owner := s.setup()
				sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
				if multi {
					if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
						t.Fatal(err)
					}
				}
				s.addUser(owner, "mia", sales, "manager")
				s.addUser(owner, "tom", sales, "user")
				mine, _ := deskPhone(t, owner, "201", sales, "001565aabb42", "")
				theirs, _ := deskPhone(t, owner, "301", support, "001565aabb43", "")
				mia := s.login("mia", "mia-password", "192.0.2.61")
				patch := func(c *client, id string, settings map[string]any) answer {
					return c.do("PATCH", "/api/phones/"+id, map[string]any{"settings": settings})
				}
				firmware := func(url string) map[string]any { return map[string]any{"firmware": map[string]any{"url": url}} }
				syslog := func(host string) map[string]any { return map[string]any{"syslog": map[string]any{"host": host}} }

				patch(mia, theirs, firmware("https://firmware.example.com/t54w.rom")).want(t, 404, "a phone of another department")
				patch(s.login("tom", "tom-password", "192.0.2.62"), mine, firmware("https://firmware.example.com/t54w.rom")).want(t, 403, "without device.edit")
				for url, code := range map[string]string{"http://firmware.example.com/t54w.rom": "firmware_address", "https://u:p@firmware.example.com/t54w.rom": "firmware_address"} {
					if a := patch(mia, mine, firmware(url)); a.status != 400 || a.code() != code {
						t.Errorf("%s: %d %s", url, a.status, a.raw)
					}
				}
				if a := patch(mia, mine, syslog("198.51.100.7")); a.status != 400 || a.code() != "syslog_address" {
					t.Errorf("a log server outside: %d %s", a.status, a.raw)
				}
				patch(mia, mine, syslog("192.168.1.9")).want(t, 200, "a log server inside")
				mia.stepUp("mia-password")
				mia.do("PATCH", "/api/provisioning/settings", map[string]any{"syslog_outside": true}).want(t, 403, "a manager's own exception")
				owner.do("PATCH", "/api/provisioning/settings", map[string]any{"syslog_outside": true, "key_transfer": "blind"}).want(t, 200, "allow outside")
				patch(mia, mine, syslog("198.51.100.7")).want(t, 200, "a log server outside, allowed")
				if a := patch(mia, mine, firmware("https://firmware.example.com/t54w.rom")); a.status != 400 || a.code() != "firmware_address" {
					t.Errorf("a host nobody allowed: %d %s", a.status, a.raw)
				}
				mia.do("PATCH", "/api/provisioning/settings", map[string]any{"firmware_hosts": []string{"firmware.example.com"}}).want(t, 403, "a manager's own firmware host")
				if a := owner.do("PATCH", "/api/provisioning/settings", map[string]any{"firmware_hosts": []string{"https://firmware.example.com/"}}); a.status != 400 || a.code() != "settings_invalid" {
					t.Errorf("an address as a firmware host: %d %s", a.status, a.raw)
				}
				owner.do("PATCH", "/api/provisioning/settings", map[string]any{"firmware_hosts": []string{" Firmware.example.com "}}).want(t, 200, "a firmware host")
				patch(mia, mine, firmware("https://firmware.example.com/t54w.rom?key=hush")).want(t, 200, "firmware on an allowed host")
				details := ""
				if err := db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'phone.updated' AND target_id = ? ORDER BY id DESC LIMIT 1`, mine).Scan(&details); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(details, `"firmware_url":"https://firmware.example.com/t54w.rom"`) || !strings.Contains(details, `"syslog_host_before":"198.51.100.7"`) || strings.Contains(details, "hush") {
					t.Errorf("audit: %s", details)
				}
				if a := owner.do("PATCH", "/api/provisioning/settings", map[string]any{"key_transfer": "maybe"}); a.status != 400 || a.code() != "settings_invalid" {
					t.Errorf("an unknown transfer method: %d %s", a.status, a.raw)
				}
			})
		})
	}
}

// A phone found by SIP PnP is a line in a list for a system role: nothing
// is made of it and the MAC path refuses it until it is added (#432).
func TestAFoundPhoneGetsNothingUntilItIsAdded(t *testing.T) {
	for _, multi := range []bool{false, true} {
		t.Run(fmt.Sprintf("companies=%v", multi), func(t *testing.T) { foundPhoneGetsNothing(t, multi) })
	}
}

func foundPhoneGetsNothing(t *testing.T, multi bool) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		if multi {
			if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
				t.Fatal(err)
			}
		}
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mia", sales, "manager")
		from := &net.UDPAddr{IP: net.ParseIP("192.168.1.20"), Port: 5060}
		packet := strings.ReplaceAll("SUBSCRIBE sip:MAC%3a001565aabb44@pbx SIP/2.0\r\nVia: SIP/2.0/UDP 192.168.1.20:5060;rport\r\n"+
			"From: <sip:MAC%3a001565aabb44@pbx>;tag=1\r\nTo: <sip:MAC%3a001565aabb44@pbx>\r\nCall-ID: 1\r\nCSeq: 1 SUBSCRIBE\r\n"+
			"Event: ua-profile;vendor=\"Yealink\";model=\"SIP-T54W\";version=\"96.86.0.100\"\r\nContact: <sip:192.168.1.20:5060>\r\n\r\n", "\n\n", "\n")
		if err := s.srv.Phones().PnP.Handle(context.Background(), []byte(packet), from, from, func([]byte, *net.UDPAddr) error { return nil }); err != nil {
			t.Fatal(err)
		}
		found := owner.do("GET", "/api/provisioning/discovered", nil).want(t, 200, "found").items()
		if len(found) != 1 {
			t.Fatalf("found %v", found)
		}
		if f := found[0].(map[string]any); f["mac"] != "00:15:65:aa:bb:44" || f["model_id"] != "yealink-t54w" || f["phone_id"] != nil {
			t.Errorf("found %v", f)
		}
		s.login("mia", "mia-password", "192.0.2.63").do("GET", "/api/provisioning/discovered", nil).want(t, 403, "a department's manager")
		if owner.do("GET", "/api/phones", nil).want(t, 200, "phones").data()["total"] != float64(0) {
			t.Error("a found phone became a phone")
		}
		owner.do("GET", "/provisioning/mac/001565aabb44.cfg", nil).want(t, 404, "a file for a found phone")
		id, _ := deskPhone(t, owner, "201", sales, "001565aabb44", "")
		if f := owner.do("GET", "/api/provisioning/discovered", nil).items()[0].(map[string]any); f["phone_id"] != id {
			t.Errorf("after adding it: %v", f)
		}
	})
}

// The catalog says which of a phone's own settings a model's files carry.
func TestTheCatalogSaysWhichSettingsAModelCarries(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		owner := newServer(t, db, nil).setup()
		for model, want := range map[string]string{
			"yealink-t54w":      "[phonebook firmware syslog vlan lldp paging key_transfer]",
			"snom-d385":         "[phonebook firmware syslog vlan lldp key_transfer]",
			"grandstream-wp856": "[phonebook syslog paging]",
			"fanvil-x1s":        "[]",
		} {
			if got := fmt.Sprint(owner.do("GET", "/api/provisioning/models/"+model, nil).want(t, 200, model).data()["settings"]); got != want {
				t.Errorf("%s: %s, want %s", model, got, want)
			}
		}
	})
}
