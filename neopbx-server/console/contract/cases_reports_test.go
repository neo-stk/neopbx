//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The reports, the scheduled reports and the event log. The seed fills
// the week before it with queue, ring group and menu calls, agent
// states, server events and two scheduled reports (docs/reports.md). The
// period of a report moves with the day, so from and to are marked; the
// rows stay the same because the seed's calls lie in the last seven days.
func init() {
	owner := contract.Role("owner")
	period := []string{"data.from", "data.to"}
	contract.Group("reports",
		contract.Case{Name: "manager", Path: "/api/users", Query: url.Values{"q": {"e2e_manager"}}, As: owner,
			Capture: map[string]string{"manager": "data.items[0].id"}},
		contract.Case{Name: "list", Path: "/api/reports", Query: url.Values{"limit": {"3"}}},
		contract.Case{Name: "filters", Path: "/api/reports/filters"},
		contract.Case{Name: "calls-by-direction", Path: "/api/reports/calls_by_direction", Volatile: period},
		contract.Case{Name: "queue-sla", Path: "/api/reports/queue_sla", Query: url.Values{"sla_seconds": {"30"}}, Volatile: period},
		contract.Case{Name: "queue-chats", Path: "/api/reports/queue_chats", Volatile: period},
		contract.Case{Name: "queue-sentiment", Path: "/api/reports/queue_sentiment", Volatile: period},
		contract.Case{Name: "abandoned-queue-calls", Path: "/api/reports/queue_abandoned", Query: url.Values{"limit": {"2"}}, Volatile: period},
		contract.Case{Name: "by-period", Path: "/api/reports/calls_by_period", Query: url.Values{"group_by": {"week"}},
			Volatile: append(period, "data.items", "data.total")},
		contract.Case{Name: "inbound-by-rule", Path: "/api/reports/calls_by_did", Query: url.Values{"group_by": {"rule"}, "limit": {"3"}}, Volatile: period},
		contract.Case{Name: "by-tag", Path: "/api/reports/calls_by_direction", Query: url.Values{"tag": {"no such tag"}}, Volatile: period},
		contract.Case{Name: "call-quality", Path: "/api/reports/call_quality", Query: url.Values{"group_by": {"reason"}}, Volatile: period},
		contract.Case{Name: "call-quality-worst", Path: "/api/reports/call_quality_worst", Query: url.Values{"limit": {"2"}}, Volatile: period},
		contract.Case{Name: "bad-period", Path: "/api/reports/calls_by_extension", Query: url.Values{"from": {"2026-12-05"}, "to": {"2026-12-01"}}},
		contract.Case{Name: "bad-group", Path: "/api/reports/calls_by_period", Query: url.Values{"group_by": {"year"}}},
		contract.Case{Name: "unknown", Path: "/api/reports/no_such_report"},
		contract.Case{Name: "export-csv", Path: "/api/reports/queue_performance/export", Volatile: []string{"$"},
			VolatileHeaders: []string{"Content-Disposition"}},
		contract.Case{Name: "export-pdf", Path: "/api/reports/queue_performance/export", Query: url.Values{"format": {"pdf"}},
			Volatile: []string{"$"}, VolatileHeaders: []string{"Content-Disposition"}},
		contract.Case{Name: "export-bad-format", Path: "/api/reports/queue_performance/export", Query: url.Values{"format": {"xlsx"}}},

		contract.Case{Name: "schedules", Path: "/api/report-schedules"},
		contract.Case{
			Name: "schedule-create", Method: "POST", Path: "/api/report-schedules",
			Body: map[string]any{"name": "Contract schedule", "report_id": "calls_by_extension", "frequency": "weekly", "weekday": 1,
				"hour": 6, "format": "csv", "recipient_ids": []any{"{manager}"}, "params": map[string]any{"direction": "inbound"}},
			Capture: map[string]string{"schedule": "data.id"},
		},
		contract.Case{
			Name: "schedule-create-without-recipients", Method: "POST", Path: "/api/report-schedules", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "No one", "report_id": "calls_by_extension", "frequency": "daily", "recipient_ids": []any{}},
		},
		contract.Case{
			Name: "schedule-create-hourly-for-too-many", Method: "POST", Path: "/api/report-schedules", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Hourly", "report_id": "calls_by_extension", "frequency": "hourly",
				"recipient_ids": []any{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}},
		},
		contract.Case{Name: "schedule-read", Path: "/api/report-schedules/{schedule}"},
		contract.Case{Name: "schedule-update", Method: "PATCH", Path: "/api/report-schedules/{schedule}",
			Body: map[string]any{"format": "pdf", "hour": 7}},
		contract.Case{Name: "schedule-send", Method: "POST", Path: "/api/report-schedules/{schedule}/send"},
		contract.Case{Name: "schedule-runs", Path: "/api/report-schedules/{schedule}/runs"},
		contract.Case{Name: "schedule-delete", Method: "DELETE", Path: "/api/report-schedules/{schedule}"},
		contract.Case{Name: "schedule-delete-left", Method: "DELETE", Path: "/api/report-schedules/{schedule}", As: owner},

		contract.Case{Name: "events", Path: "/api/event-log", Query: url.Values{"source": {"trunk"}}},
		contract.Case{Name: "events-bad-level", Path: "/api/event-log", Query: url.Values{"level": {"fatal"}}},
		contract.Case{Name: "events-export", Path: "/api/event-log/export", Query: url.Values{"level": {"error"}}, Volatile: []string{"$"},
			VolatileHeaders: []string{"Content-Disposition"}},
		contract.Case{Name: "events-purge-without-step-up", Method: "DELETE", Path: "/api/event-log"},
		contract.Case{Name: "log-settings", Path: "/api/settings/logs"},
		contract.Case{Name: "log-settings-without-step-up", Method: "PUT", Path: "/api/settings/logs",
			Body: map[string]any{"event_retention_days": 30}},
		contract.Case{
			Name: "step-up", Method: "POST", Path: "/api/auth/step-up", Roles: contract.Roles("owner"),
			Body: map[string]any{"password": "{secret:e2e_password}"},
		},
		contract.Case{Name: "log-settings-set", Method: "PUT", Path: "/api/settings/logs", Roles: contract.Roles("owner"),
			Body: map[string]any{"event_retention_days": 30}},
		contract.Case{Name: "log-settings-back", Method: "PUT", Path: "/api/settings/logs", Roles: contract.Roles("owner"),
			Body: map[string]any{"event_retention_days": 90}},

		// The call record output is off on a new server and stays off: a
		// session without a step-up changes, tests and sends nothing
		contract.Case{Name: "call-records", Path: "/api/settings/call-records", Volatile: []string{"data.folder"}},
		contract.Case{Name: "call-records-change-without-step-up", Method: "PATCH", Path: "/api/settings/call-records",
			Roles: contract.Roles("system_admin", "manager"), Body: map[string]any{"enabled": true}},
		contract.Case{Name: "call-records-test-without-step-up", Method: "POST", Path: "/api/settings/call-records/test",
			Roles: contract.Roles("system_admin", "manager"), Body: map[string]any{"mode": "file"}},
		contract.Case{Name: "call-records-resend-without-step-up", Method: "POST", Path: "/api/settings/call-records/resend",
			Roles: contract.Roles("system_admin", "manager")},
	)
}
