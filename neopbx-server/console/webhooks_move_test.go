package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// faxClerk is the owner and Ines: Ines has the integration permissions
// and call.view from a system role, and fax.view only in Support, from a
// department role there. Faxes arrive in Sales.
func faxClerk(t *testing.T, db *store.DB) (hooks *webhooks.Service, owner, ines *client, sales, support string) {
	t.Helper()
	s := newServerWith(t, db, nil, func(o *Options) {
		var err error
		if hooks, err = NewWebhooks(o.Store, o.Secret, o.Config); err != nil {
			t.Fatal(err)
		}
		o.Webhooks = hooks
	})
	go hooks.Run(t.Context())
	owner = s.setup()
	sales = s.department(owner, "Sales")
	support = s.department(owner, "Support")
	owner.stepUp(ownerPassword)
	owner.do("POST", "/api/roles", map[string]any{"key": "integrations", "name": "Integrations", "base_role": "system_admin",
		"permissions": []string{"integration.view", "integration.edit", "call.view"}}).want(t, 201, "system role")
	owner.do("POST", "/api/roles", map[string]any{"key": "fax_clerk", "name": "Fax clerk", "base_role": "user",
		"permissions": []string{"fax.view"}}).want(t, 201, "department role")
	account := s.addUser(owner, "ines", support, "fax_clerk")
	if _, err := db.Exec(t.Context(), `UPDATE accounts SET system_role = 'integrations' WHERE id = ?`, account); err != nil {
		t.Fatal(err)
	}
	ines = s.login("ines", "ines-password", "192.0.2.163")
	ines.stepUp("ines-password")
	return hooks, owner, ines, sales, support
}

func faxHook(t *testing.T, owner *client, url, department string) string {
	t.Helper()
	return owner.do("POST", "/api/webhooks", map[string]any{"name": "Fax archive", "url": url, "events": []string{"fax.received"},
		"department_id": department, "allowed_networks": []string{"127.0.0.1"}}).
		want(t, 201, "the owner's fax webhook").data()["webhook"].(map[string]any)["id"].(string)
}

// Who may see or send a delivery goes by the department its event came
// from, and moving a webhook needs the permission over its events in the
// department it was in and the one it goes to (decision P151b): someone
// who may read faxes only in Support never moves a Sales or server-wide
// fax webhook into Support, and never reads or redelivers a Sales fax
// after its webhook moved there.
func TestAMovedWebhookNeverHandsItsOldDepartmentsEventsOver(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		hooks, owner, ines, sales, support := faxClerk(t, db)
		ownerRecv, mine := newHookReceiver(t), newHookReceiver(t)
		everywhere := faxHook(t, owner, ownerRecv.URL+"/all", "")
		ofSales := faxHook(t, owner, ownerRecv.URL+"/sales", sales)
		hooks.Emit(t.Context(), webhooks.TypeFaxReceived, sales, map[string]any{"subject": "Contract for Fernhill IT", "remote_number": "+493023125102"})
		fromAll, fromSales := waitDelivery(t, owner, everywhere, "succeeded"), waitDelivery(t, owner, ofSales, "succeeded")

		for name, hook := range map[string]string{"every department": everywhere, "Sales": ofSales} {
			if a := ines.do("PATCH", "/api/webhooks/"+hook, map[string]any{"department_id": support}); a.status != 403 || a.code() != "webhook_events_not_allowed" {
				t.Errorf("she moves the owner's fax webhook of %s into Support: %d %s", name, a.status, a.raw)
			}
		}

		// The owner moves the Sales webhook into Support; its old delivery
		// is still a Sales fax
		owner.do("PATCH", "/api/webhooks/"+ofSales, map[string]any{"department_id": support}).want(t, 200, "the owner moves it")
		for name, path := range map[string]string{"every department": everywhere + "/deliveries/" + fromAll, "Sales": ofSales + "/deliveries/" + fromSales} {
			if a := ines.do("GET", "/api/webhooks/"+path, nil).want(t, 200, "her read"); strings.Contains(string(a.raw), "Fernhill IT") ||
				a.data()["body_hidden"] != true {
				t.Errorf("she reads a Sales fax of the webhook of %s: %s", name, a.raw)
			}
			if a := ines.do("GET", "/api/webhooks/"+strings.Split(path, "/")[0]+"/deliveries", nil).want(t, 200, "her log"); strings.Contains(string(a.raw), "Fernhill IT") {
				t.Errorf("her log of the webhook of %s shows a Sales fax: %s", name, a.raw)
			}
		}
		// Support's fax webhook is hers to point elsewhere, but not to take
		// a Sales fax with
		ines.do("PATCH", "/api/webhooks/"+ofSales, map[string]any{"url": mine.URL + "/mine"}).want(t, 200, "her address on Support's webhook")
		if a := ines.do("POST", "/api/webhooks/"+ofSales+"/deliveries/"+fromSales+"/redeliver", nil); a.status != 403 || a.code() != "webhook_events_not_allowed" {
			t.Errorf("her redelivery of the old Sales fax: %d %s", a.status, a.raw)
		}
		time.Sleep(500 * time.Millisecond)
		if strings.Contains(received(mine), "Fernhill IT") {
			t.Error("a Sales fax reached the receiver of someone who may read faxes only in Support")
		}
	})
}

// A delivery waits under the webhook as it was when the event was handed
// out; one whose event the webhook no longer reaches, by department or by
// type, is dropped at its next try and never sent (decision P151b). The
// rows are written as the fan-out writes them, for the moment between its
// reading the webhooks and a change.
func TestAWaitingDeliveryTheWebhookNoLongerReachesIsNeverSent(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		hooks, owner, _, sales, support := faxClerk(t, db)
		recv := newHookReceiver(t)
		hook := owner.do("POST", "/api/webhooks", map[string]any{"name": "Fax archive", "url": recv.URL + "/hook",
			"events": []string{"fax.received"}, "department_id": support, "allowed_networks": []string{"127.0.0.1"}}).
			want(t, 201, "Support's fax webhook").data()["webhook"].(map[string]any)["id"].(string)
		queue := func(typ, department, subject string) int64 {
			now := store.TimeValue(time.Now())
			id, err := db.Insert(t.Context(), `INSERT INTO webhook_events (type, occurred_at, department_id, body, state, created_at)
				VALUES (?, ?, ?, ?, 1, ?)`, typ, now, department, `{"subject":"`+subject+`"}`, now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(t.Context(), `INSERT INTO webhook_deliveries (webhook_id, event_id, event_type, status, test, next_attempt_at,
				created_at, updated_at) VALUES (?, ?, ?, 'pending', 0, ?, ?, ?)`, hook, id, typ, now, now, now); err != nil {
				t.Fatal(err)
			}
			return id
		}
		salesFax := queue("fax.received", sales, "A Sales fax")
		aCall := queue("call.record", support, "A Support call")
		supportFax := queue("fax.received", support, "A Support fax")
		hooks.Changed()
		// The rows were written behind the service's back, which nothing
		// nudges: the running loop would find them only at its next poll,
		// up to 5 s later, as long as the wait below (#1912). Run one step
		// here, which tries every due delivery before it returns; the loop's
		// claim keeps it from trying one twice.
		hooks.Step(t.Context(), nil, nil)
		status := func(event int64) (string, string) {
			var st, msg string
			_ = db.QueryRow(t.Context(), `SELECT status, error FROM webhook_deliveries WHERE event_id = ?`, event).Scan(&st, &msg)
			return st, msg
		}
		// Rows written straight into the table wake no one: the service takes them at its next poll, up to
		// five seconds away (webhooks.Options.Poll)
		waitUpTo(t, 15*time.Second, "the three tries", func() bool {
			a, _ := status(salesFax)
			b, _ := status(aCall)
			c, _ := status(supportFax)
			return a != webhooks.StatusPending && b != webhooks.StatusPending && c != webhooks.StatusPending
		})
		for what, event := range map[string]int64{"a Sales fax": salesFax, "a call of a type it does not carry": aCall} {
			if st, msg := status(event); st == webhooks.StatusSucceeded || !strings.Contains(msg, "no longer carries") {
				t.Errorf("%s waiting for Support's fax webhook: %s %q", what, st, msg)
			}
		}
		if st, _ := status(supportFax); st != webhooks.StatusSucceeded {
			t.Errorf("a Support fax: %s", st)
		}
		if got := received(recv); strings.Contains(got, "A Sales fax") || strings.Contains(got, "A Support call") || !strings.Contains(got, "A Support fax") {
			t.Errorf("the receiver got: %s", got)
		}
	})
}

// Switching a webhook on needs the permission over its events' data, as a
// change of where it delivers does; a test delivery carries sample data and
// needs only the integration permission (decision P151b).
func TestSwitchingAWebhookOnNeedsItsDataAndATestDoesNot(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		_, owner, ines, sales, support := faxClerk(t, db)
		recv := newHookReceiver(t)
		for name, department := range map[string]string{"every department": "", "Sales": sales} {
			hook := faxHook(t, owner, recv.URL+"/hook", department)
			ines.do("PATCH", "/api/webhooks/"+hook, map[string]any{"enabled": false}).want(t, 200, "she switches it off")
			if a := ines.do("PATCH", "/api/webhooks/"+hook, map[string]any{"enabled": true}); a.status != 403 || a.code() != "webhook_events_not_allowed" {
				t.Errorf("she switches the fax webhook of %s back on: %d %s", name, a.status, a.raw)
			}
			owner.do("PATCH", "/api/webhooks/"+hook, map[string]any{"enabled": true}).want(t, 200, "the owner switches it on")
			ines.do("POST", "/api/webhooks/"+hook+"/test", nil).want(t, 200, "her test delivery")
		}
		ofSupport := faxHook(t, owner, recv.URL+"/support", support)
		ines.do("PATCH", "/api/webhooks/"+ofSupport, map[string]any{"enabled": false}).want(t, 200, "she switches Support's off")
		ines.do("PATCH", "/api/webhooks/"+ofSupport, map[string]any{"enabled": true}).want(t, 200, "and on again")
	})
}

// What waits for a retry was meant for the receiver as it was: a change of
// the allowed networks alone, or of the department alone, drops it too. A
// change of the events drops what the webhook no longer carries, but a
// waiting test delivery stays (decision P151a).
func TestAWaitingDeliveryIsDroppedOnEveryChangeOfWhereItGoes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		_, owner, _, sales, _ := faxClerk(t, db)
		recv := newHookReceiver(t)
		hook := faxHook(t, owner, recv.URL+"/hook", "")
		waiting := func(typ string) int64 {
			now := store.TimeValue(time.Now().Add(time.Hour))
			id, err := db.Insert(t.Context(), `INSERT INTO webhook_events (type, occurred_at, department_id, body, state, created_at)
				VALUES (?, ?, ?, '{}', 1, ?)`, typ, now, sales, now)
			if err != nil {
				t.Fatal(err)
			}
			test := 0
			if typ == webhooks.TypeWebhookTest {
				test = 1
			}
			// Its next try is an hour away: only the change can end it
			if _, err := db.Exec(t.Context(), `INSERT INTO webhook_deliveries (webhook_id, event_id, event_type, status, test, attempts,
				next_attempt_at, created_at, updated_at) VALUES (?, ?, ?, 'pending', ?, 1, ?, ?, ?)`, hook, id, typ, test, now, now, now); err != nil {
				t.Fatal(err)
			}
			return id
		}
		status := func(event int64) string {
			var st string
			_ = db.QueryRow(t.Context(), `SELECT status FROM webhook_deliveries WHERE event_id = ?`, event).Scan(&st)
			return st
		}
		for _, c := range []struct {
			what   string
			change map[string]any
		}{
			{"the allowed networks", map[string]any{"allowed_networks": []string{"127.0.0.1", "10.0.0.0/8"}}},
			{"the department", map[string]any{"department_id": sales}},
		} {
			event := waiting("fax.received")
			owner.do("PATCH", "/api/webhooks/"+hook, c.change).want(t, 200, c.what)
			if st := status(event); st != webhooks.StatusCancelled {
				t.Errorf("a waiting fax after a change of %s alone: %s", c.what, st)
			}
		}
		owner.do("PATCH", "/api/webhooks/"+hook, map[string]any{"events": []string{"fax.received", "call.record"}}).want(t, 200, "calls too")
		test, fax := waiting(webhooks.TypeWebhookTest), waiting("fax.received")
		owner.do("PATCH", "/api/webhooks/"+hook, map[string]any{"events": []string{"call.record"}}).want(t, 200, "faxes out")
		if st := status(fax); st != webhooks.StatusCancelled {
			t.Errorf("a waiting fax after faxes left the webhook: %s", st)
		}
		if st := status(test); st != webhooks.StatusPending {
			t.Errorf("a waiting test delivery after an events change: %s", st)
		}
	})
}
