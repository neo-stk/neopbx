package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A widget's offer of a call (#516) through the admin routes: it is set,
// read and listed, refused without calls or outside its bounds, goes off
// with the calls, and the public config carries it only while calls are
// offered.
func TestLiveChatAWidgetOffersACallAfterItsSeconds(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		lc.ready = true
		rg := lc.owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Front desk"}).want(t, 201, "ring group").data()["id"].(string)
		calls := map[string]any{"kind": "ring_group", "id": rg}

		plain, _ := lc.widget(t, nil)
		if w := lc.owner.do("GET", "/api/live-chat/widgets/"+plain, nil).want(t, 200, "read").data(); w["offer_call_after_seconds"] != float64(0) {
			t.Errorf("a new widget offers a call after %v", w["offer_call_after_seconds"])
		}
		if a := lc.owner.do("PATCH", "/api/live-chat/widgets/"+plain, map[string]any{"offer_call_after_seconds": 60}); a.code() != "widget_limits_invalid" {
			t.Errorf("an offer without calls: %d %s", a.status, a.raw)
		}

		id, key := lc.widget(t, map[string]any{"call_enabled": true, "call_destination": calls, "offer_call_after_seconds": 90})
		if w := lc.owner.do("GET", "/api/live-chat/widgets/"+id, nil).want(t, 200, "read").data(); w["offer_call_after_seconds"] != float64(90) {
			t.Errorf("read back an offer after %v", w["offer_call_after_seconds"])
		}
		found := false
		for _, x := range lc.owner.do("GET", "/api/live-chat/widgets", nil).want(t, 200, "list").items() {
			if m := x.(map[string]any); m["id"] == id {
				found = m["offer_call_after_seconds"] == float64(90)
			}
		}
		if !found {
			t.Error("the list does not carry the offer")
		}
		v := lc.visitor("198.51.100.70")
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["offer_call_after_seconds"] != float64(90) {
			t.Errorf("the config with calls on: %v", cfg["offer_call_after_seconds"])
		}
		lc.ready = false
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["offer_call_after_seconds"] != float64(0) {
			t.Errorf("the config while calls are not offered: %v", cfg["offer_call_after_seconds"])
		}
		lc.ready = true

		for _, bad := range []any{29, 1801, -1} {
			if a := lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"offer_call_after_seconds": bad}); a.code() != "widget_limits_invalid" {
				t.Errorf("an offer after %v seconds: %d %s", bad, a.status, a.raw)
			}
		}
		if a := lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"call_enabled": false, "offer_call_after_seconds": 60}); a.code() != "widget_limits_invalid" {
			t.Errorf("calls off with an offer named: %d %s", a.status, a.raw)
		}
		// Calls off without naming the offer turns the offer off with them.
		w := lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"call_enabled": false}).want(t, 200, "calls off").data()
		if w["offer_call_after_seconds"] != float64(0) {
			t.Errorf("calls off kept the offer after %v", w["offer_call_after_seconds"])
		}
		w = lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"call_enabled": true, "offer_call_after_seconds": 1800}).want(t, 200, "1800").data()
		if w["offer_call_after_seconds"] != float64(1800) {
			t.Errorf("after the change: %v", w["offer_call_after_seconds"])
		}

		// The call destination goes: the calls and their offer go off, and
		// the widget can be changed again.
		lc.owner.do("DELETE", "/api/ring-groups/"+rg, nil).want(t, 200, "delete the ring group")
		w = lc.owner.do("GET", "/api/live-chat/widgets/"+id, nil).want(t, 200, "read").data()
		if w["call_enabled"] != false || w["offer_call_after_seconds"] != float64(0) {
			t.Errorf("after the call destination went: %v %v", w["call_enabled"], w["offer_call_after_seconds"])
		}
		lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"name": "Shop"}).want(t, 200, "a change after the delete")
	})
}
