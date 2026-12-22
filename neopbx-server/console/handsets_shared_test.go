package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A base with one SIP setting for all its handsets (#2616): its handsets'
// devices follow it when its own device's transport changes or it gets
// another device, and a change that would leave one with another
// transport or other encryption than the base is refused where it is
// saved, with the base and the handset in the reason.
func TestHandsetsFollowABaseWithOneSetting(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		device := func(number string) string {
			id, _ := storeDevice(t, owner, dept, number)
			owner.do("PATCH", "/api/devices/"+id, map[string]any{"transport": "udp"}).want(t, 200, "device")
			return id
		}
		transport := func(id string) any {
			return owner.do("GET", "/api/devices/"+id, nil).want(t, 200, "device").data()["transport"]
		}
		refused := func(a answer, code string) {
			t.Helper()
			if a.status != 409 || a.code() != code || !strings.Contains(string(a.raw), "00:00:5e:00:53:02") {
				t.Errorf("got %d %s, want 409 %s with the base's address", a.status, a.raw, code)
			}
		}
		own, hand, other := device("201"), device("202"), device("203")
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": own}).want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": hand}).want(t, 200, "handset 2")

		owner.do("PATCH", "/api/devices/"+own, map[string]any{"transport": "tcp"}).want(t, 200, "the base's transport")
		if got := transport(hand); got != "tcp" {
			t.Errorf("the handset's device is on %v after the base moved to tcp", got)
		}
		refused(owner.do("PATCH", "/api/devices/"+hand, map[string]any{"transport": "udp"}), "handset_transport")
		if got := transport(hand); got != "tcp" {
			t.Errorf("the refused change moved the handset's device to %v", got)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/phones/"+base, map[string]any{"device_id": other}).want(t, 200, "another device")
		if got := transport(hand); got != "udp" {
			t.Errorf("the handset's device is on %v after the base got a device on udp", got)
		}

		// Encryption: both on TLS, then one of them alone requires it
		owner.do("PATCH", "/api/devices/"+other, map[string]any{"transport": "tls"}).want(t, 200, "tls")
		srtp := map[string]any{"srtp": "required", "tls": "required"}
		owner.stepUp(ownerPassword)
		refused(owner.do("PUT", "/api/media/devices/"+hand, srtp), "handset_encryption")
		refused(owner.do("PUT", "/api/media/devices/"+other, srtp), "handset_encryption")
		third := device("204")
		owner.do("PATCH", "/api/devices/"+third, map[string]any{"transport": "tls"}).want(t, 200, "tls")
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/media/devices/"+third, srtp).want(t, 200, "a device on no base")
		refused(owner.do("PUT", "/api/phones/"+base+"/handsets/3", map[string]any{"device_id": third}), "handset_encryption")
		// The setting of every desk phone moves the base and its handsets together
		phones := owner.do("GET", "/api/media/settings", nil).want(t, 200, "media").data()["kinds"].(map[string]any)["desk_phone"].(map[string]any)
		phones["srtp"], phones["tls"] = "required", "required"
		owner.do("PATCH", "/api/media/settings", map[string]any{"kinds": map[string]any{"desk_phone": phones}}).want(t, 200, "every desk phone")
	})
}

// A handset that differs from its base since before such changes were
// refused is named under Needs attention until it is changed (#2628).
func TestAHandsetUnlikeItsBaseNeedsAttention(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		own, _ := storeDevice(t, owner, dept, "201")
		hand, _ := storeDevice(t, owner, dept, "202")
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": own}).want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": hand}).want(t, 200, "handset 2")
		item := func() map[string]any {
			return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())[overview.AttentionHandsetsDiffer]
		}
		if got := item(); got != nil {
			t.Errorf("a handset like its base: %v", got)
		}
		if _, err := db.Exec(t.Context(), `UPDATE devices SET transport = CASE transport WHEN 'tcp' THEN 'udp' ELSE 'tcp' END WHERE id = ?`, hand); err != nil {
			t.Fatal(err)
		}
		got := item()
		if got == nil || got["count"] != float64(1) || got["href"] != "/admin/devices/phones/"+base ||
			!strings.HasPrefix(got["details"].(map[string]any)["names"].(string), "202") {
			t.Errorf("a handset on another transport: %v", got)
		}
	})
}

// A base that takes each handset's settings by itself refuses nothing.
func TestAYealinkBaseKeepsItsHandsetsOwnTransport(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		own, _ := storeDevice(t, owner, dept, "201")
		hand, _ := storeDevice(t, owner, dept, "202")
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb70", "model": "yealink-w70b", "device_id": own}).want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": hand}).want(t, 200, "handset 2")
		owner.do("PATCH", "/api/devices/"+own, map[string]any{"transport": "tcp"}).want(t, 200, "the base's transport")
		owner.do("PATCH", "/api/devices/"+hand, map[string]any{"transport": "udp"}).want(t, 200, "the handset's transport")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example.com"}).want(t, 200, "base url")
		// By hand, the handset's login comes with its own port and transport (#2611)
		manual := owner.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "by hand").data()["manual"].(map[string]any)
		h := manual["handsets"].([]any)[0].(map[string]any)
		if manual["transport"] != "tcp" || h["transport"] != "udp" || h["sip_port"] != float64(5060) {
			t.Errorf("by hand: %v", manual)
		}
	})
}
