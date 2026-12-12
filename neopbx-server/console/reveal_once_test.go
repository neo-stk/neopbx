package console

import (
	"strings"
	"testing"

	callingroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// TestASIPPasswordLeavesOnlyWhenAPersonAsksForIt (decision P91, #1315):
// the provisioning answer of a DECT base and of a desk phone names the
// devices and carries none of their passwords. Show password and New
// password count against one limit of the account that acts, in every
// department it reaches, through its session and its API tokens alike,
// and during "sign in as" against the admin, not the account viewed.
// Every refusal is audited with who acted. The phone's own fetch of its
// file is no reveal and works past the limit.
func TestASIPPasswordLeavesOnlyWhenAPersonAsksForIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		miaID := s.addUser(owner, "mia", sales, "manager")
		baseDev, basePass := storeDevice(t, owner, sales, "201")
		handDev, handPass := storeDevice(t, owner, sales, "202")
		deskDev, deskPass := storeDevice(t, owner, support, "301")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": baseDev}).want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": handDev}).want(t, 200, "handset 2")
		desk := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb31", "model": "yealink-t54w", "device_id": deskDev}).want(t, 201, "desk").data()["id"].(string)

		// The provisioning answers name the devices, without a password
		a := owner.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "the base's provisioning")
		for _, p := range []string{basePass, handPass} {
			if strings.Contains(string(a.raw), p) {
				t.Errorf("the base's provisioning holds a SIP password: %s", a.raw)
			}
		}
		manual := a.data()["manual"].(map[string]any)
		hs := manual["handsets"].([]any)
		if _, has := manual["password"]; has || manual["device_id"] != baseDev || len(hs) != 1 {
			t.Fatalf("the base's manual values: %v", manual)
		}
		if h := hs[0].(map[string]any); h["device_id"] != handDev || h["user"] != "dev-"+handDev || h["password"] != nil {
			t.Errorf("handset 2: %v", h)
		}
		rot := owner.do("POST", "/api/phones/"+desk+"/provisioning/rotate", nil).want(t, 200, "rotate")
		if strings.Contains(string(rot.raw), deskPass) || rot.data()["manual"].(map[string]any)["device_id"] != deskDev {
			t.Errorf("the rotate answer: %s", rot.raw)
		}

		// One limit across departments, the session and a token: 10 reveals
		// in Sales, 10 new passwords in Support, 7 reveals by a token
		reveal := func(c *client, dev string) answer {
			return c.do("POST", "/api/devices/"+dev+"/password/reveal", nil)
		}
		renew := func(c *client, dev string) answer {
			return c.do("POST", "/api/devices/"+dev+"/password", nil)
		}
		for i := 0; i < 10; i++ {
			reveal(owner, handDev).want(t, 200, "a reveal in Sales")
			renew(owner, deskDev).want(t, 200, "a new password in Support")
		}
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "script", "permissions": []string{"device.edit", "device.view"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.70")
		script.bearer = tok
		// Making the base, its handset and the desk phone put three logins
		// into files with open windows: counted too (decision P98); the
		// URLs above showed nothing new
		for i := 0; i < callingroutes.RevealsPerHour-23; i++ {
			reveal(script, baseDev).want(t, 200, "a reveal by the token")
		}
		if a := reveal(script, baseDev); a.status != 429 || a.code() != "password_reveal_limited" || strings.Contains(string(a.raw), "sip_password") {
			t.Errorf("the token past the owner's limit: %d %s", a.status, a.raw)
		}
		if a := renew(owner, deskDev); a.status != 429 || a.code() != "password_reveal_limited" || strings.Contains(string(a.raw), "sip_password") {
			t.Errorf("New password past the limit: %d %s", a.status, a.raw)
		}

		// Signed in as mia, no password leaves at all (no step-up while
		// viewing; which account a sign-in-as reveal would count against is
		// TestSignInAsCountsAgainstTheAdmin); mia keeps her own limit
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": miaID, "reason": "Ticket 42"}).want(t, 200, "sign in as mia")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"
		for _, a := range []answer{reveal(owner, handDev), renew(owner, handDev), owner.do("GET", "/api/phones/"+base+"/provisioning", nil)} {
			if a.status != 403 || strings.Contains(string(a.raw), handPass) {
				t.Errorf("a password while signed in as mia: %d %s", a.status, a.raw)
			}
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop signing in as mia")
		delete(owner.headers, "X-NeoPBX-Viewing-As")
		mia := s.login("mia", "mia-password", "192.0.2.71")
		mia.stepUp("mia-password")
		if got := reveal(mia, handDev).want(t, 200, "mia's own reveal").data()["sip_password"]; got != handPass {
			t.Errorf("mia's reveal: %v", got)
		}
		mia.do("POST", "/api/devices/"+deskDev+"/password/reveal", nil).want(t, 404, "Support's password from Sales")

		// The refusals are audited with who acted and what was asked
		var refused, renewRefused int
		for _, it := range owner.do("GET", "/api/audit-log?action=device.password_reveal_refused&limit=100", nil).want(t, 200, "audit").items() {
			e := it.(map[string]any)
			d, _ := e["details"].(map[string]any)
			refused++
			if e["actor_name"] != "olivia" || e["via"] == "" {
				t.Errorf("a refusal without who acted: %v", e)
			}
			if d["what"] == "new_password" && e["target_id"] == deskDev {
				renewRefused++
			}
		}
		if refused != 2 || renewRefused != 1 {
			t.Errorf("refusals in the audit log: %d, %d of them New password", refused, renewRefused)
		}

		// The phone's own fetch is no reveal: it works past the limit
		owner.stepUp(ownerPassword)
		url := owner.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)
		phone := s.client("198.51.100.70")
		phone.https = true
		phone.headers["User-Agent"] = "Grandstream DP752 1.0.21.33 00:00:5E:00:53:02"
		file := phone.send("GET", strings.TrimPrefix(url, "https://pbx.example")+"cfg00005e005302.xml", nil, "")
		if file.status != 200 || !strings.Contains(string(file.raw), basePass) || !strings.Contains(string(file.raw), handPass) {
			t.Errorf("the base's own fetch past the limit: %d", file.status)
		}
	})
}
