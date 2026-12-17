package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// Subscribing a webhook to a group of events and reading the request
// bodies of its deliveries need the permission over that group's data in
// every department the webhook reaches, besides the integration
// permission (decision P130, #1496). Someone with the integration
// permission alone sees that a delivery happened, not what it carried.
func TestWebhookEventsNeedThePermissionOverTheirData(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		var hooks *webhooks.Service
		s := newServerWith(t, db, nil, func(o *Options) {
			var err error
			if hooks, err = NewWebhooks(o.Store, o.Secret, o.Config); err != nil {
				t.Fatal(err)
			}
			o.Webhooks = hooks
		})
		go hooks.Run(t.Context())
		owner := s.setup()
		sales := s.department(owner, "Sales")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/roles", map[string]any{"key": "integrations", "name": "Integrations", "base_role": "system_admin",
			"permissions": []string{"integration.view", "integration.edit", "call.view"}}).want(t, 201, "system role")
		account := s.addUser(owner, "ines", sales, "user")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET system_role = 'integrations' WHERE id = ?`, account); err != nil {
			t.Fatal(err)
		}
		ines := s.login("ines", "ines-password", "192.0.2.160")
		ines.stepUp("ines-password")
		recv := newHookReceiver(t)
		hook := func(events []string, department string) map[string]any {
			return map[string]any{"name": "Fax archive", "url": recv.URL + "/hook", "events": events, "department_id": department,
				"allowed_networks": []string{"127.0.0.1"}}
		}

		for _, c := range []struct {
			what       string
			events     []string
			department string
		}{
			{"fax events of every department", []string{"fax.received"}, ""},
			{"fax events of her own department", []string{"fax.sent"}, sales},
			{"fax next to call events", []string{"call.record", "fax.failed"}, ""},
			{"voicemail events", []string{"voicemail.received"}, ""},
			{"report events", []string{"report.sent"}, sales},
			{"listen-in events", []string{"supervision.started"}, sales},
			// she may be offered conversations in Sales (chat.view), not read them all
			{"chat events", []string{"chat.conversation_started", "chat.message_received"}, sales},
		} {
			if a := ines.do("POST", "/api/webhooks", hook(c.events, c.department)); a.status != 403 || a.code() != "webhook_events_not_allowed" {
				t.Errorf("%s without the permission: %d %s", c.what, a.status, a.raw)
			}
		}
		// Whether a department exists is no answer to someone who may not
		// read the events in it: 403 first, 400 only for whoever may
		if a := ines.do("POST", "/api/webhooks", hook([]string{"fax.received"}, "999999")); a.status != 403 || a.code() != "webhook_events_not_allowed" {
			t.Errorf("fax events of a department that does not exist, without the permission: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/webhooks", hook([]string{"fax.received"}, "999999")); a.status != 400 || a.code() != "department_invalid" {
			t.Errorf("fax events of a department that does not exist, by the owner: %d %s", a.status, a.raw)
		}
		ownersFaxes := owner.do("POST", "/api/webhooks", hook([]string{"fax.received"}, sales)).want(t, 201, "the owner's fax webhook").data()["webhook"].(map[string]any)["id"].(string)
		if a := ines.do("PATCH", "/api/webhooks/"+ownersFaxes, map[string]any{"department_id": "999999"}); a.status != 403 || a.code() != "webhook_events_not_allowed" {
			t.Errorf("a fax webhook moved to a department that does not exist, without the permission: %d %s", a.status, a.raw)
		}
		calls := ines.do("POST", "/api/webhooks", hook([]string{"call.record", "webhook.paused"}, "")).want(t, 201, "call events with call.view").
			data()["webhook"].(map[string]any)["id"].(string)
		if a := ines.do("PATCH", "/api/webhooks/"+calls, map[string]any{"events": []string{"call.record", "fax.received"}}); a.code() != "webhook_events_not_allowed" {
			t.Errorf("fax events added to her webhook: %d %s", a.status, a.raw)
		}
		ines.do("PATCH", "/api/webhooks/"+calls, map[string]any{"name": "Call log"}).want(t, 200, "rename her webhook")
		ines.do("PATCH", "/api/webhooks/"+calls, map[string]any{"url": recv.URL + "/calls"}).want(t, 200, "her webhook's new address")

		// Max reads faxes in Sales only: a fax webhook of Sales, yes; of
		// Support or of every department, no
		support := s.department(owner, "Support")
		maxID := s.addUser(owner, "max", sales, "manager")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET system_role = 'integrations' WHERE id = ?`, maxID); err != nil {
			t.Fatal(err)
		}
		max := s.login("max", "max-password", "192.0.2.161")
		max.stepUp("max-password")
		salesFax := max.do("POST", "/api/webhooks", hook([]string{"fax.received"}, sales)).want(t, 201, "fax events of Sales").
			data()["webhook"].(map[string]any)["id"].(string)
		for what, department := range map[string]string{"Support": support, "every department": ""} {
			if a := max.do("POST", "/api/webhooks", hook([]string{"fax.received"}, department)); a.code() != "webhook_events_not_allowed" {
				t.Errorf("fax events of %s by a Sales manager: %d %s", what, a.status, a.raw)
			}
		}
		if a := max.do("PATCH", "/api/webhooks/"+salesFax, map[string]any{"department_id": ""}); a.code() != "webhook_events_not_allowed" {
			t.Errorf("his Sales fax webhook moved to every department: %d %s", a.status, a.raw)
		}
		// He schedules reports, listens in and supervises the chat in Sales
		// only (#611)
		for _, typ := range []string{"report.sent", "supervision.started", "chat.conversation_started", "chat.message_received"} {
			max.do("POST", "/api/webhooks", hook([]string{typ}, sales)).want(t, 201, typ+" of Sales")
			for what, department := range map[string]string{"Support": support, "every department": ""} {
				if a := max.do("POST", "/api/webhooks", hook([]string{typ}, department)); a.code() != "webhook_events_not_allowed" {
					t.Errorf("%s of %s by a Sales manager: %d %s", typ, what, a.status, a.raw)
				}
			}
		}

		// The owner's fax webhook: its deliveries happen for everyone with
		// the integration permission, its fax data only for those who may
		// read faxes
		faxes := owner.do("POST", "/api/webhooks", hook([]string{"fax.received"}, "")).want(t, 201, "owner's fax webhook").
			data()["webhook"].(map[string]any)["id"].(string)
		ines.do("PATCH", "/api/webhooks/"+faxes, map[string]any{"name": "Fax archive (old)"}).want(t, 200, "rename the owner's webhook")
		// Where its fax events go is decided only by someone who may read
		// faxes: the address, the networks, the secret (P151)
		mine := newHookReceiver(t)
		for _, c := range []struct {
			what, method, path string
			body               map[string]any
		}{
			{"address", "PATCH", "/api/webhooks/" + faxes, map[string]any{"url": mine.URL + "/hook"}},
			{"networks", "PATCH", "/api/webhooks/" + faxes, map[string]any{"allowed_networks": []string{"127.0.0.0/8"}}},
			{"secret", "POST", "/api/webhooks/" + faxes + "/secret", nil},
		} {
			if a := ines.do(c.method, c.path, c.body); a.status != 403 || a.code() != "webhook_events_not_allowed" {
				t.Errorf("the %s of the owner's fax webhook by someone who may not read faxes: %d %s", c.what, a.status, a.raw)
			}
		}
		if got := owner.do("GET", "/api/webhooks/"+faxes, nil).data(); got["url"] != recv.URL+"/hook" {
			t.Errorf("the owner's fax webhook points elsewhere: %v", got["url"])
		}
		hooks.Emit(t.Context(), webhooks.TypeFaxReceived, sales, map[string]any{"subject": "Contract for Fernhill IT", "remote_number": "+493023125102"})
		var delivery string
		for deadline := time.Now().Add(10 * time.Second); delivery == ""; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the fax event was not delivered")
			}
			for _, raw := range owner.do("GET", "/api/webhooks/"+faxes+"/deliveries", nil).want(t, 200, "deliveries").items() {
				if d := raw.(map[string]any); d["status"] == "succeeded" {
					delivery = d["id"].(string)
				}
			}
		}
		path := "/api/webhooks/" + faxes + "/deliveries/" + delivery
		if d := owner.do("GET", path, nil).want(t, 200, "owner's delivery").data(); d["body_hidden"] != false ||
			!strings.Contains(d["request"].(map[string]any)["body"].(string), "Fernhill IT") {
			t.Errorf("the owner does not see the fax: %v", d)
		}
		seen := ines.do("GET", "/api/webhooks/"+faxes+"/deliveries", nil).want(t, 200, "her list")
		one := ines.do("GET", path, nil).want(t, 200, "her delivery")
		if a := ines.do("POST", path+"/redeliver", nil); a.status != 403 || a.code() != "webhook_events_not_allowed" {
			t.Errorf("her redelivery of a fax: %d %s", a.status, a.raw)
		}
		owner.do("POST", path+"/redeliver", nil).want(t, 200, "the owner's redelivery")
		if n := mine.count(); n != 0 {
			t.Errorf("her receiver got %d requests", n)
		}
		for what, a := range map[string]answer{"list": seen, "delivery": one} {
			if strings.Contains(string(a.raw), "Fernhill IT") || strings.Contains(string(a.raw), "23125102") {
				t.Errorf("her %s shows the fax: %s", what, a.raw)
			}
		}
		// The log judges a delivery by the department its event came from
		// (P151b): a Sales fax is the Sales manager's to read, also through
		// a webhook of every department
		if a := max.do("GET", path, nil).want(t, 200, "his delivery"); !strings.Contains(string(a.raw), "Fernhill IT") {
			t.Errorf("the Sales manager does not read a Sales fax: %s", a.raw)
		}
		if d := one.data(); d["body_hidden"] != true || d["status"] != "succeeded" || d["event_type"] != "fax.received" {
			t.Errorf("her delivery does not say it happened: %v", d)
		}
	})
}

// count is how many requests the receiver got.
func (h *hookReceiver) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.body)
}
