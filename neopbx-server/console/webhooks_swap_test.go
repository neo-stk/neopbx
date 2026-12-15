package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// webhookPeople is the owner and Ines, who has the integration
// permissions and call.view from a system role, but not fax.view.
func webhookPeople(t *testing.T, db *store.DB) (*webhooks.Service, *client, *client, string) {
	t.Helper()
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
	ines := s.login("ines", "ines-password", "192.0.2.162")
	ines.stepUp("ines-password")
	return hooks, owner, ines, sales
}

func waitDelivery(t *testing.T, owner *client, hook, status string) string {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %s delivery", status)
		}
		for _, raw := range owner.do("GET", "/api/webhooks/"+hook+"/deliveries", nil).items() {
			if d := raw.(map[string]any); d["status"] == status {
				return d["id"].(string)
			}
		}
	}
}

func received(h *hookReceiver) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.body, "\n")
}

// Moving a webhook's deliveries elsewhere is checked against the events it
// carried and the events it carries, and a redelivery against the
// delivery's own event (decision P151a): swapping a fax webhook's events
// for call events in the request that changes its address does not let
// someone without fax.view take its old faxes.
func TestAWebhookSwapNeverHandsItsOldEventsToSomeoneWhoMayNotReadThem(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		hooks, owner, ines, sales := webhookPeople(t, db)
		ownerRecv, mine := newHookReceiver(t), newHookReceiver(t)
		faxes := owner.do("POST", "/api/webhooks", map[string]any{"name": "Fax archive", "url": ownerRecv.URL + "/hook",
			"events": []string{"fax.received"}, "department_id": "", "allowed_networks": []string{"127.0.0.1"}}).
			want(t, 201, "owner's fax webhook").data()["webhook"].(map[string]any)["id"].(string)
		hooks.Emit(t.Context(), webhooks.TypeFaxReceived, sales, map[string]any{"subject": "Contract for Fernhill IT", "remote_number": "+493023125102"})
		delivery := waitDelivery(t, owner, faxes, "succeeded")

		if a := ines.do("PATCH", "/api/webhooks/"+faxes, map[string]any{"url": mine.URL + "/mine", "events": []string{"call.record"}}); a.status != 403 ||
			a.code() != "webhook_events_not_allowed" {
			t.Fatalf("a new address with the fax events swapped out: %d %s", a.status, a.raw)
		}
		// The owner swaps the events; the old fax delivery is still a fax
		owner.do("PATCH", "/api/webhooks/"+faxes, map[string]any{"events": []string{"call.record"}}).want(t, 200, "the owner swaps the events")
		if a := ines.do("POST", "/api/webhooks/"+faxes+"/deliveries/"+delivery+"/redeliver", nil); a.status != 403 || a.code() != "webhook_events_not_allowed" {
			t.Errorf("her redelivery of the old fax of a call webhook: %d %s", a.status, a.raw)
		}
		ines.do("PATCH", "/api/webhooks/"+faxes, map[string]any{"url": mine.URL + "/mine"}).want(t, 200, "the call webhook's new address")
		if a := ines.do("POST", "/api/webhooks/"+faxes+"/deliveries/"+delivery+"/redeliver", nil); a.status != 403 {
			t.Errorf("her redelivery of the old fax to her own receiver: %d %s", a.status, a.raw)
		}
		time.Sleep(500 * time.Millisecond)
		if strings.Contains(received(mine), "Fernhill IT") {
			t.Error("someone without fax.view received an old fax at her own receiver")
		}
	})
}

// A delivery that waits for a retry never goes to a new address, and not
// after its event left the webhook (decision P151a).
func TestAWaitingDeliveryIsDroppedWhenTheAddressChangesOrItsEventLeaves(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		hooks, owner, _, sales := webhookPeople(t, db)
		down := newHookReceiver(t)
		down.Close()
		next := newHookReceiver(t)
		faxes := owner.do("POST", "/api/webhooks", map[string]any{"name": "Fax archive", "url": down.URL + "/hook",
			"events": []string{"fax.received", "call.record"}, "department_id": "", "allowed_networks": []string{"127.0.0.1"}}).
			want(t, 201, "owner's webhook").data()["webhook"].(map[string]any)["id"].(string)
		status := func(subject string) string {
			var st string
			_ = db.QueryRow(t.Context(), `SELECT d.status FROM webhook_deliveries d JOIN webhook_events e ON e.id = d.event_id
				WHERE e.body LIKE ?`, "%"+subject+"%").Scan(&st)
			return st
		}
		waitTry := func(subject string) {
			t.Helper()
			for deadline := time.Now().Add(10 * time.Second); status(subject) != "pending" || func() bool {
				var n int
				_ = db.QueryRow(t.Context(), `SELECT d.attempts FROM webhook_deliveries d JOIN webhook_events e ON e.id = d.event_id WHERE e.body LIKE ?`,
					"%"+subject+"%").Scan(&n)
				return n < 1
			}(); time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("no failed try of %s (%s)", subject, status(subject))
				}
			}
		}

		// The address changes: the waiting fax is dropped, not sent there
		hooks.Emit(t.Context(), webhooks.TypeFaxReceived, sales, map[string]any{"subject": "First contract"})
		waitTry("First contract")
		owner.do("PATCH", "/api/webhooks/"+faxes, map[string]any{"url": next.URL + "/next"}).want(t, 200, "new address")
		if st := status("First contract"); st != "cancelled" {
			t.Errorf("the waiting delivery after the address change: %s", st)
		}

		// Its event leaves the webhook: dropped too
		owner.do("PATCH", "/api/webhooks/"+faxes, map[string]any{"url": down.URL + "/hook"}).want(t, 200, "back to the address that is down")
		hooks.Emit(t.Context(), webhooks.TypeFaxReceived, sales, map[string]any{"subject": "Second contract"})
		waitTry("Second contract")
		owner.do("PATCH", "/api/webhooks/"+faxes, map[string]any{"events": []string{"call.record"}}).want(t, 200, "faxes out")
		if st := status("Second contract"); st != "cancelled" {
			t.Errorf("the waiting fax after faxes left the webhook: %s", st)
		}
		if strings.Contains(received(next), "contract") {
			t.Errorf("a waiting delivery reached the new address: %s", received(next))
		}
	})
}
