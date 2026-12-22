package console

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An existing device given to a handset moves to the base's transport where
// the base has one for all its handsets, and keeps its own where the base
// takes one per account (#2574).
func TestAHandsetsDeviceFollowsABaseWithOneTransport(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		for i, c := range []struct{ model, mac, want string }{
			{"grandstream-dp752", "00005e005302", "tls"},
			{"yealink-w70b", "001565aabb70", "udp"},
		} {
			baseDevice, _ := storeDevice(t, owner, dept, []string{"201", "203"}[i])
			hand, _ := storeDevice(t, owner, dept, []string{"202", "204"}[i])
			owner.do("PATCH", "/api/devices/"+baseDevice, map[string]any{"transport": "tls"}).want(t, 200, "base's device")
			owner.do("PATCH", "/api/devices/"+hand, map[string]any{"transport": "udp"}).want(t, 200, "handset's device")
			base := owner.do("POST", "/api/phones", map[string]any{"mac": c.mac, "model": c.model, "device_id": baseDevice}).want(t, 201, "base").data()["id"].(string)
			owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": hand}).want(t, 200, "handset 2")
			if got := owner.do("GET", "/api/devices/"+hand, nil).want(t, 200, "device").data()["transport"]; got != c.want {
				t.Errorf("%s: the handset's device is on %v, want %s", c.model, got, c.want)
			}
			var audited int
			if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'device.updated' AND target_id = ? AND details LIKE '%handset_set%'`,
				hand).Scan(&audited); err != nil || audited != map[string]int{"tls": 1, "udp": 0}[c.want] {
				t.Errorf("%s: %d audit lines, %v", c.model, audited, err)
			}
		}
	})
}
