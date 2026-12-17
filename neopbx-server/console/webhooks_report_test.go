package console

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/mailtest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// A report's run that was mailed is a report.sent event for the webhooks
// of the schedule's department that carry the type, with the schedule,
// the period and how many it went to; a run that failed is none, and the
// event names no recipient's address (#611).
func TestASentReportIsAWebhookEvent(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		var hooks *webhooks.Service
		fake := mailtest.Start(t, mailtest.Options{User: "pbx", Password: "relay password"})
		s := newServerWith(t, db, nil, func(o *Options) {
			o.MailTransport = &mail.SMTP{RootCAs: fake.Roots, HelloName: "pbx.test"}
			var err error
			if hooks, err = NewWebhooks(o.Store, o.Secret, o.Config); err != nil {
				t.Fatal(err)
			}
			o.Webhooks = hooks
		})
		owner := s.setup()
		sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
		miraID := s.addUser(owner, "mira", sales, "manager")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'mira@fernhill.example' WHERE id = ?`, miraID); err != nil {
			t.Fatal(err)
		}
		owner.stepUp(ownerPassword)
		hook := func(events []string, department string) *hookReceiver {
			t.Helper()
			recv := newHookReceiver(t)
			owner.do("POST", "/api/webhooks", map[string]any{"name": "Reports", "url": recv.URL + "/hook", "events": events,
				"department_id": department, "allowed_networks": []string{"127.0.0.1"}}).want(t, 201, "webhook")
			return recv
		}
		salesHook, everyDept := hook([]string{webhooks.TypeReportSent}, sales), hook([]string{webhooks.TypeReportSent}, "")
		supportHook, otherType := hook([]string{webhooks.TypeReportSent}, support), hook([]string{webhooks.TypeCallRecord}, sales)
		hooks.FollowAudit(t.Context()) // the feed starts here
		deliver := func() {
			hooks.FollowAudit(t.Context())
			hooks.Step(t.Context(), nil, nil)
		}

		mira := s.login("mira", "mira-password", "192.0.2.21")
		id := mira.do("POST", "/api/report-schedules", map[string]any{"name": "Sales daily", "report_id": "calls_by_extension",
			"frequency": "daily", "hour": 7, "format": "csv", "recipient_ids": []string{miraID}}).want(t, 201, "create").data()["id"].(string)
		// Without mail settings the run fails: no event
		if run := mira.do("POST", "/api/report-schedules/"+id+"/send", nil).want(t, 200, "send").data(); run["status"] != "failed" {
			t.Fatalf("run without mail: %v", run)
		}
		deliver()
		if n := len(salesHook.bodies()); n != 0 {
			t.Fatalf("a failed run is %d events: %v", n, salesHook.bodies())
		}

		configureMail(t, owner, fake)
		run := mira.do("POST", "/api/report-schedules/"+id+"/send", nil).want(t, 200, "send").data()
		if run["status"] != "sent" || run["recipient_count"] != 1.0 {
			t.Fatalf("run: %v", run)
		}
		deliver()
		want := []string{"schedule_id", "name", "report_id", "format", "kind", "run_id", "period_from", "period_to", "row_count",
			"recipient_count", "sent_at"}
		for name, recv := range map[string]*hookReceiver{"Sales": salesHook, "every department's": everyDept} {
			bodies := recv.bodies()
			if len(bodies) != 1 {
				t.Fatalf("%s webhook got %d events, want 1: %v", name, len(bodies), bodies)
			}
			if strings.Contains(bodies[0], "@") {
				t.Errorf("%s: the event names an address: %s", name, bodies[0])
			}
			var p struct {
				Event struct {
					Type         string         `json:"type"`
					DepartmentID string         `json:"department_id"`
					Data         map[string]any `json:"data"`
				} `json:"event"`
			}
			if err := json.Unmarshal([]byte(bodies[0]), &p); err != nil {
				t.Fatal(err)
			}
			var keys []string
			for k := range p.Event.Data {
				keys = append(keys, k)
			}
			if slices.Sort(keys); !slices.Equal(keys, slices.Sorted(slices.Values(want))) {
				t.Errorf("%s: members %v, want %v", name, keys, want)
			}
			d := p.Event.Data
			if p.Event.Type != webhooks.TypeReportSent || p.Event.DepartmentID != sales || d["schedule_id"] != id || d["name"] != "Sales daily" ||
				d["report_id"] != "calls_by_extension" || d["format"] != "csv" || d["kind"] != "manual" || d["run_id"] != run["id"] ||
				d["period_from"] != run["period_from"] || d["period_to"] != run["period_to"] || d["recipient_count"] != 1.0 ||
				d["row_count"] != run["row_count"] || d["sent_at"] == nil {
				t.Errorf("%s: event %s %s %v, run %v", name, p.Event.Type, p.Event.DepartmentID, d, run)
			}
		}
		if n := len(supportHook.bodies()); n != 0 {
			t.Errorf("Support's webhook got %d", n)
		}
		if n := len(otherType.bodies()); n != 0 {
			t.Errorf("a webhook without the type got %d", n)
		}
	})
}

// bodies are the request bodies the receiver got.
func (h *hookReceiver) bodies() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.body)
}
