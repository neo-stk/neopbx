package console

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/pdfdoc/pdftest"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
)

// reportRows runs a report over the journal world's day (2026-12-04) and
// answers its rows keyed by a column.
func reportRows(t *testing.T, c *client, path, key string) map[string]map[string]any {
	t.Helper()
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	a := c.do("GET", path+sep+"from=2026-12-04&to=2026-12-04&time_zone=UTC", nil).want(t, 200, path)
	out := map[string]map[string]any{}
	for _, it := range a.items() {
		row := it.(map[string]any)
		out[stringOf(row[key])] = row
	}
	return out
}

func stringOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strings.TrimSuffix(strings.TrimRight(strings.TrimRight(json.Number(jsonNumber(x)).String(), "0"), "."), ".")
	}
	return ""
}

func jsonNumber(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}

func TestReportsReadOnlyTheDepartmentsOfTheReader(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		// The owner reads both departments.
		rows := reportRows(t, w.owner, "/api/reports/calls_by_department", "department_id")
		if len(rows) != 2 || rows[w.sales]["calls"] != 2.0 || rows[w.main]["calls"] != 1.0 {
			t.Fatalf("the owner's departments: %v", rows)
		}
		// The manager of Sales reads Sales only, also when she asks for
		// the head office.
		rows = reportRows(t, w.mira, "/api/reports/calls_by_department", "department_id")
		if len(rows) != 1 || rows[w.sales]["calls"] != 2.0 {
			t.Fatalf("the manager's departments: %v", rows)
		}
		if rows := reportRows(t, w.mira, "/api/reports/calls_by_department?department_id="+w.main, "department_id"); len(rows) != 0 {
			t.Errorf("the manager reads the head office: %v", rows)
		}
		exts := reportRows(t, w.mira, "/api/reports/calls_by_extension", "extension")
		if _, ok := exts["201"]; ok || len(exts) != 2 {
			t.Errorf("the manager's extensions: %v", exts)
		}
		if exts["302"]["answered"] != 1.0 || exts["301"]["made"] != 1.0 {
			t.Errorf("Sales' numbers: %v", exts)
		}
		// Totals follow the scope too.
		a := w.mira.do("GET", "/api/reports/calls_by_direction?from=2026-12-04&to=2026-12-04&time_zone=UTC", nil).want(t, 200, "totals")
		if got := a.data()["totals"].(map[string]any)["calls"]; got != 2.0 {
			t.Errorf("the manager's total: %v", got)
		}
		// The filters name only what the manager reaches.
		f := w.mira.do("GET", "/api/reports/filters", nil).want(t, 200, "filters").data()
		if deps := f["departments"].([]any); len(deps) != 1 || deps[0].(map[string]any)["id"] != w.sales {
			t.Errorf("the manager's department choices: %v", deps)
		}
	})
}

func TestReportsNeedThePermissionAndCheckTheirParameters(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		w.s.addUser(w.owner, "ben", w.sales, "user")
		ben := w.s.login("ben", "ben-password", "192.0.2.22")
		if a := ben.do("GET", "/api/reports", nil); a.status != 403 {
			t.Errorf("a user lists the reports: %d", a.status)
		}
		if a := ben.do("GET", "/api/reports/calls_by_extension", nil); a.status != 403 {
			t.Errorf("a user runs a report: %d", a.status)
		}
		list := w.owner.do("GET", "/api/reports", nil).want(t, 200, "catalogue")
		names := map[string]string{}
		for _, it := range list.items() {
			d := it.(map[string]any)
			names[d["id"].(string)] = d["name"].(string)
		}
		if names["queue_sla"] != "SLA" || names["audit"] == "" || len(names) < 30 {
			t.Errorf("the catalogue: %v", names)
		}
		for path, code := range map[string]string{
			"/api/reports/calls_by_extension?from=2026-12-05&to=2026-12-01": "period_invalid",
			"/api/reports/calls_by_extension?from=2025-01-01&to=2026-12-01": "period_too_long",
			"/api/reports/calls_by_extension?time_zone=Nowhere/Land":        "time_zone_invalid",
			"/api/reports/queue_sla?sla_seconds=0":                          "report_filter_invalid",
			"/api/reports/calls_by_extension/export?format=xlsx":            "export_format_invalid",
		} {
			if a := w.owner.do("GET", path, nil); a.status != 400 || a.code() != code {
				t.Errorf("%s: %d %s", path, a.status, a.raw)
			}
		}
		if a := w.owner.do("GET", "/api/reports/no_such_report", nil); a.status != 404 || a.code() != "report_not_found" {
			t.Errorf("an unknown report: %d %s", a.status, a.raw)
		}
	})
}

func TestReportExportsAreFilesInTheReadersLanguageAndAudited(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		a := w.owner.do("GET", "/api/reports/calls_by_department/export?from=2026-12-04&to=2026-12-04&time_zone=UTC", nil)
		if a.status != 200 || !strings.HasPrefix(a.header.Get("Content-Type"), "text/csv") {
			t.Fatalf("CSV export: %d %s", a.status, a.header)
		}
		if !strings.Contains(a.header.Get("Content-Disposition"), `filename="report-calls-by-department-2026-12-04.csv"`) {
			t.Errorf("file name: %s", a.header.Get("Content-Disposition"))
		}
		text := string(a.raw)
		if !strings.Contains(text, "Department,Inbound,Outbound,Internal,Emergency,Calls") || !strings.Contains(text, "Total,") {
			t.Errorf("CSV: %s", text)
		}
		if strings.Contains(text, "department_id") {
			t.Errorf("the CSV names ids: %s", text)
		}
		pdf := w.owner.do("GET", "/api/reports/calls_by_department/export?format=pdf&from=2026-12-04&to=2026-12-04", nil)
		if pdf.status != 200 || pdf.header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(string(pdf.raw), "%PDF-1.7") {
			t.Errorf("PDF export: %d %s %.20q", pdf.status, pdf.header.Get("Content-Type"), pdf.raw)
		}
		audit := w.owner.do("GET", "/api/audit-log?action=report.exported", nil).want(t, 200, "audit")
		if n := len(audit.items()); n != 2 {
			t.Fatalf("%d export entries", n)
		}
		entry := audit.items()[1].(map[string]any)
		details := entry["details"].(map[string]any)
		if entry["target_id"] != "calls_by_department" || details["format"] != "csv" || details["from"] != "2026-12-04" {
			t.Errorf("audit entry: %v", entry)
		}
	})
}

func TestScheduledReportsStayInTheirDepartmentAndKeepARunHistory(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		me := w.mira.do("GET", "/api/me", nil).want(t, 200, "me").data()
		miraID := me["id"].(string)
		if _, err := db.Exec(context.Background(), `UPDATE accounts SET email = 'mira@fernhill.example' WHERE username = 'mira'`); err != nil {
			t.Fatal(err)
		}
		ownerID := w.owner.do("GET", "/api/me", nil).want(t, 200, "owner").data()["id"].(string)
		body := map[string]any{"name": "Sales daily", "report_id": "calls_by_extension", "frequency": "daily", "hour": 7,
			"format": "csv", "recipient_ids": []string{miraID}, "params": map[string]any{"direction": "inbound", "from": "2020-01-01"}}
		// A recipient the manager does not look after is refused.
		bad := map[string]any{}
		for k, v := range body {
			bad[k] = v
		}
		bad["recipient_ids"] = []string{ownerID}
		if a := w.mira.do("POST", "/api/report-schedules", bad); a.status != 400 || a.code() != "report_schedule_recipients_invalid" {
			t.Errorf("a recipient outside Sales: %d %s", a.status, a.raw)
		}
		created := w.mira.do("POST", "/api/report-schedules", body).want(t, 201, "create").data()
		id := created["id"].(string)
		if created["department_id"] != w.sales || created["owner_id"] != miraID || created["next_run_at"] == nil {
			t.Errorf("created: %v", created)
		}
		if p := created["params"].(map[string]any); p["direction"] != "inbound" || p["from"] != nil {
			t.Errorf("saved parameters: %v", p)
		}
		// Another department's manager does not see it.
		w.s.addUser(w.owner, "theo", w.main, "manager")
		theo := w.s.login("theo", "theo-password", "192.0.2.23")
		if a := theo.do("GET", "/api/report-schedules/"+id, nil); a.status != 404 {
			t.Errorf("another department reads it: %d", a.status)
		}
		if n := len(theo.do("GET", "/api/report-schedules", nil).want(t, 200, "theo's list").items()); n != 0 {
			t.Errorf("another department lists %d", n)
		}
		// Without mail settings a run fails and says why.
		run := w.mira.do("POST", "/api/report-schedules/"+id+"/send", nil).want(t, 200, "send").data()
		if run["status"] != "failed" || run["error"] != "mail_not_configured" || run["kind"] != "manual" {
			t.Errorf("run: %v", run)
		}
		runs := w.mira.do("GET", "/api/report-schedules/"+id+"/runs", nil).want(t, 200, "runs")
		if len(runs.items()) != 1 {
			t.Errorf("%d runs", len(runs.items()))
		}
		events, _, _ := eventlog.List(context.Background(), db, eventlog.Filter{Source: eventlog.SourceReports}, 10, 0)
		if len(events) != 1 || events[0].Details["name"] != "Sales daily" {
			t.Errorf("event of the failed run: %+v", events)
		}
		got := w.mira.do("PATCH", "/api/report-schedules/"+id, map[string]any{"enabled": false}).want(t, 200, "disable").data()
		if got["enabled"] != false || got["next_run_at"] != nil {
			t.Errorf("disabled: %v", got)
		}
		w.mira.do("DELETE", "/api/report-schedules/"+id, nil).want(t, 200, "delete")
		audit := w.owner.do("GET", "/api/audit-log?action=report_schedule.", nil).want(t, 200, "audit")
		var actions []string
		for _, it := range audit.items() {
			actions = append(actions, it.(map[string]any)["action"].(string))
		}
		if strings.Join(actions, ",") != "report_schedule.deleted,report_schedule.updated,report_schedule.sent,report_schedule.created" {
			t.Errorf("audit: %v", actions)
		}
	})
}

// A schedule is sent by hand at most reports.ManualSendMax times in
// reports.ManualSendWindow, so nobody fills the mail queue with it.
func TestAScheduleIsSentByHandOnlyAFewTimesInAWindow(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		miraID := w.mira.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		create := func(name string) string {
			return w.mira.do("POST", "/api/report-schedules", map[string]any{"name": name, "report_id": "calls_by_extension",
				"frequency": "daily", "recipient_ids": []string{miraID}}).want(t, 201, "create").data()["id"].(string)
		}
		id, other := create("Sales daily"), create("Sales again")
		for i := 0; i < reports.ManualSendMax; i++ {
			w.mira.do("POST", "/api/report-schedules/"+id+"/send", nil).want(t, 200, "send")
		}
		a := w.mira.do("POST", "/api/report-schedules/"+id+"/send", nil)
		if a.status != 429 || a.code() != "report_send_rate_limited" {
			t.Fatalf("send %d: %d %s", reports.ManualSendMax+1, a.status, a.raw)
		}
		if wait, err := strconv.Atoi(a.header.Get("Retry-After")); err != nil || wait < 1 || wait > int(reports.ManualSendWindow.Seconds()) {
			t.Errorf("Retry-After %q", a.header.Get("Retry-After"))
		}
		if n := len(w.mira.do("GET", "/api/report-schedules/"+id+"/runs", nil).want(t, 200, "runs").items()); n != reports.ManualSendMax {
			t.Errorf("the refused send left a run: %d runs", n)
		}
		// Another schedule has its own count.
		w.mira.do("POST", "/api/report-schedules/"+other+"/send", nil).want(t, 200, "the other schedule")
		// Once the runs are older than the window, it may be sent again.
		old := store.TimeValue(time.Now().Add(-reports.ManualSendWindow - time.Minute))
		if _, err := db.Exec(context.Background(), `UPDATE report_runs SET started_at = ?`, old); err != nil {
			t.Fatal(err)
		}
		w.mira.do("POST", "/api/report-schedules/"+id+"/send", nil).want(t, 200, "send after the window")
	})
}

func TestTheEventLogIsForSystemRolesAndItsPurgeNeedsAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		ctx := context.Background()
		at := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
		if err := eventlog.Write(ctx, db, eventlog.CodeTrunkDown, map[string]string{"name": "Main line", "registration": "Rejected"}, at); err != nil {
			t.Fatal(err)
		}
		if a := w.mira.do("GET", "/api/event-log", nil); a.status != 403 {
			t.Errorf("a manager reads the event log: %d", a.status)
		}
		list := w.owner.do("GET", "/api/event-log?level=warning", nil).want(t, 200, "list")
		if len(list.items()) != 1 || list.items()[0].(map[string]any)["message"] != "The trunk Main line is down (Rejected)." {
			t.Errorf("events: %v", list.items())
		}
		if a := w.owner.do("GET", "/api/event-log?level=fatal", nil); a.status != 400 {
			t.Errorf("an unknown level: %d", a.status)
		}
		if a := w.owner.do("DELETE", "/api/event-log", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("purge without a step-up: %d %s", a.status, a.raw)
		}
		w.owner.stepUp(ownerPassword)
		if got := w.owner.do("DELETE", "/api/event-log", nil).want(t, 200, "purge").data()["deleted"]; got != 1.0 {
			t.Errorf("deleted %v", got)
		}
		if a := w.owner.do("PUT", "/api/settings/logs", map[string]any{"event_retention_days": 0}); a.status != 400 || a.code() != "retention_invalid" {
			t.Errorf("0 days: %d %s", a.status, a.raw)
		}
		got := w.owner.do("PUT", "/api/settings/logs", map[string]any{"event_retention_days": 30}).want(t, 200, "save").data()
		if got["event_retention_days"] != 30.0 || got["agent_state_retention_days"] != float64(eventlog.DefaultAgentStateDays) {
			t.Errorf("saved: %v", got)
		}
		audit := w.owner.do("GET", "/api/audit-log?action=event_log.purged", nil).want(t, 200, "audit")
		if len(audit.items()) != 1 {
			t.Errorf("purge audit entries: %d", len(audit.items()))
		}
	})
}

// A scheduled report goes to each recipient in their language and time
// zone, with the report as a file, through the mail queue.
func TestAScheduledReportIsMailedInTheRecipientsLanguageWithTheFile(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		sales := s.department(owner, "Sales")
		miraID := s.addUser(owner, "mira", sales, "manager")
		if _, err := db.Exec(context.Background(), `UPDATE accounts SET email = 'mira@fernhill.example', language = 'de',
			time_zone = 'Europe/Berlin' WHERE id = ?`, miraID); err != nil {
			t.Fatal(err)
		}
		mira := s.login("mira", "mira-password", "192.0.2.21")
		id := mira.do("POST", "/api/report-schedules", map[string]any{"name": "Queues weekly", "report_id": "queue_performance",
			"frequency": "weekly", "weekday": 1, "format": "pdf", "recipient_ids": []string{miraID}}).want(t, 201, "create").data()["id"].(string)
		run := mira.do("POST", "/api/report-schedules/"+id+"/send", nil).want(t, 200, "send").data()
		if run["status"] != "sent" || run["recipient_count"] != 1.0 {
			t.Fatalf("run: %v", run)
		}
		s.deliver()
		mails := fake.Wait(t, 1, 10*time.Second)
		if len(mails) != 1 || mails[0].To[0] != "mira@fernhill.example" {
			t.Fatalf("mails: %v", mails)
		}
		raw := mails[0].Data
		got := readMail(t, mails[0])
		if got.lang != "de" {
			t.Errorf("the mail's language: %q", got.lang)
		}
		berlin, _ := time.LoadLocation("Europe/Berlin")
		today := time.Now().In(berlin)
		monday := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, berlin).AddDate(0, 0, -(int(today.Weekday()+6) % 7))
		name := "report-queue-performance-" + monday.AddDate(0, 0, -7).Format("2006-01-02") + "--" + monday.AddDate(0, 0, -1).Format("2006-01-02") + ".pdf"
		if !strings.Contains(raw, `filename="`+name+`"`) || !strings.Contains(raw, "Content-Type: application/pdf") {
			t.Errorf("the mail carries no %s: %.2000s", name, raw)
		}
	})
}

// A manager who changes a schedule another account made owns it from then
// on, so the report runs with what the manager may see and not with the
// wider scope of the account that made it.
func TestWhoeverChangesAScheduleOwnsIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		miraID := w.mira.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		ownerID := w.owner.do("GET", "/api/me", nil).want(t, 200, "owner").data()["id"].(string)
		id := w.owner.do("POST", "/api/report-schedules", map[string]any{"name": "Sales daily", "report_id": "calls_by_department",
			"frequency": "daily", "department_id": w.sales, "recipient_ids": []string{miraID}}).want(t, 201, "create").data()["id"].(string)
		if got := w.mira.do("GET", "/api/report-schedules/"+id, nil).want(t, 200, "read").data()["owner_id"]; got != ownerID {
			t.Fatalf("owner before the change: %v", got)
		}
		got := w.mira.do("PATCH", "/api/report-schedules/"+id, map[string]any{"params": map[string]any{"department_id": w.main}}).
			want(t, 200, "change").data()
		if got["owner_id"] != miraID {
			t.Errorf("after the manager's change the schedule runs as %v, want the manager %s", got["owner_id"], miraID)
		}
	})
}

// The trunks the reports' filters offer a department role are those its
// departments may use, as in the trunk list; in multi-company mode not
// even the trunks assigned to nobody.
func TestReportFiltersOfferOnlyTheTrunksOfTheReadersDepartments(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		trunk := func(name, host string) string {
			return w.owner.do("POST", "/api/trunks", map[string]any{"name": name, "template_id": "generic", "transport": "udp",
				"settings": map[string]any{"mode": "address", "host": host}}).want(t, 201, name).data()["id"].(string)
		}
		sales, head, shared := trunk("Sales line", "192.0.2.10"), trunk("Head office line", "192.0.2.11"), trunk("Shared line", "192.0.2.12")
		w.owner.do("PUT", "/api/trunks/"+sales+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": w.sales}}}).
			want(t, 200, "assign sales")
		w.owner.do("PUT", "/api/trunks/"+head+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": w.main}}}).
			want(t, 200, "assign head office")
		trunks := func(c *client) []string {
			var out []string
			for _, it := range c.do("GET", "/api/reports/filters", nil).want(t, 200, "filters").data()["trunks"].([]any) {
				out = append(out, it.(map[string]any)["id"].(string))
			}
			return out
		}
		if got := strings.Join(trunks(w.owner), ","); got != strings.Join([]string{head, sales, shared}, ",") {
			t.Errorf("the owner's trunks: %s", got)
		}
		if got := strings.Join(trunks(w.mira), ","); got != sales+","+shared {
			t.Errorf("the manager's trunks: %s, want %s and %s", got, sales, shared)
		}
		if err := db.InTx(context.Background(), func(tx *store.Tx) error { return access.SetMultiCompany(context.Background(), tx, true) }); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(trunks(w.mira), ","); got != sales {
			t.Errorf("the manager's trunks in multi-company mode: %s, want %s", got, sales)
		}
	})
}

// In multi-company mode a scheduled report covers the schedule's company
// only, also when its owner reaches every company.
func TestAScheduledReportStaysInItsCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		miraID := s.addUser(owner, "mira", sales, "manager")
		ctx := context.Background()
		if _, err := db.Exec(ctx, `UPDATE accounts SET email = 'mira@fernhill.example' WHERE id = ?`, miraID); err != nil {
			t.Fatal(err)
		}
		yesterday := time.Now().UTC().AddDate(0, 0, -1)
		at := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 12, 0, 0, 0, time.UTC)
		recs := []engine.CallRecord{
			{ID: "callmain1", Direction: engine.DirectionInternal, DepartmentID: main, StartedAt: at, EndedAt: at.Add(time.Minute),
				From: engine.Party{Number: "201"}, To: engine.Party{Number: "202"}, Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedBySystem},
			{ID: "callsales1", Direction: engine.DirectionInternal, DepartmentID: sales, StartedAt: at, EndedAt: at.Add(time.Minute),
				From: engine.Party{Number: "301"}, To: engine.Party{Number: "302"}, Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedBySystem},
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, recs) }); err != nil {
			t.Fatal(err)
		}
		id := owner.do("POST", "/api/report-schedules", map[string]any{"name": "Sales daily", "report_id": "calls_by_department",
			"frequency": "daily", "time_zone": "UTC", "department_id": sales, "recipient_ids": []string{miraID}}).want(t, 201, "create").data()["id"].(string)
		if run := owner.do("POST", "/api/report-schedules/"+id+"/send", nil).want(t, 200, "send").data(); run["row_count"] != 2.0 {
			t.Fatalf("outside multi-company mode the owner's report has %v rows, want both departments", run["row_count"])
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return access.SetMultiCompany(ctx, tx, true) }); err != nil {
			t.Fatal(err)
		}
		if run := owner.do("POST", "/api/report-schedules/"+id+"/send", nil).want(t, 200, "send").data(); run["row_count"] != 1.0 {
			t.Errorf("in multi-company mode the report has %v rows, want Sales only", run["row_count"])
		}

		// The company the report is filtered by is the schedule's: without it
		// the report went to the default one, where Mira may not get it and
		// Sales has no calls
		filtered := map[string]any{"name": "Sales again", "report_id": "calls_by_department", "frequency": "daily", "time_zone": "UTC",
			"params": map[string]any{"department_id": sales}, "recipient_ids": []string{miraID}}
		made := owner.do("POST", "/api/report-schedules", filtered).want(t, 201, "a report about Sales").data()
		if made["department_id"] != sales {
			t.Errorf("the report about Sales belongs to %v, not %s", made["department_id"], sales)
		}
		if run := owner.do("POST", "/api/report-schedules/"+made["id"].(string)+"/send", nil).want(t, 200, "send").data(); run["row_count"] != 1.0 {
			t.Errorf("the report about Sales has %v rows, want 1", run["row_count"])
		}
		// One saved in the wrong company before moves with its next change
		if _, err := db.Exec(ctx, `UPDATE report_schedules SET department_id = ? WHERE id = ?`, main, made["id"]); err != nil {
			t.Fatal(err)
		}
		moved := owner.do("PATCH", "/api/report-schedules/"+made["id"].(string), map[string]any{"hour": 8}).want(t, 200, "changed").data()
		if moved["department_id"] != sales {
			t.Errorf("after a change it belongs to %v, not %s", moved["department_id"], sales)
		}
	})
}

// The filters a PDF names are named only when the reader reaches them; an
// id of another department's record stays a number.
func TestAReportPDFNamesOnlyTheFiltersTheReaderReaches(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		texts := func(c *client, ext string) string {
			a := c.do("GET", "/api/reports/calls_by_direction/export?format=pdf&extension_id="+ext, nil)
			if a.status != 200 {
				t.Fatalf("export: %d %s", a.status, a.raw)
			}
			lines, err := pdftest.Texts(a.raw)
			if err != nil {
				t.Fatal(err)
			}
			return strings.Join(lines, "\n")
		}
		if got := texts(w.owner, w.office); !strings.Contains(got, "201 Reception") {
			t.Errorf("the owner's PDF does not name the extension:\n%s", got)
		}
		got := texts(w.mira, w.office)
		if strings.Contains(got, "Reception") || !strings.Contains(got, ": "+w.office) {
			t.Errorf("the manager's PDF names an extension of the head office:\n%s", got)
		}
		if got := texts(w.mira, w.miraX); !strings.Contains(got, "302 Mira Novak") {
			t.Errorf("the manager's PDF does not name her own extension:\n%s", got)
		}
	})
}

// A PDF holds at most reports.PDFMax rows and says so; a CSV holds them all.
func TestAReportPDFHoldsAtMostItsRowLimit(t *testing.T) {
	limit := reports.PDFMax
	reports.PDFMax = 20
	t.Cleanup(func() { reports.PDFMax = limit })
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newJournalWorld(t, db)
		ctx := context.Background()
		at := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
		n := reports.PDFMax + 10
		recs := make([]engine.CallRecord, n)
		for i := range recs {
			start := at.Add(time.Duration(i) * time.Second)
			recs[i] = engine.CallRecord{ID: "gone" + strconv.Itoa(i), Direction: engine.DirectionInbound, DepartmentID: w.sales, StartedAt: start,
				EndedAt: start.Add(time.Second), From: engine.Party{Number: "+493023125000"}, To: engine.Party{Number: "302"},
				Outcome: engine.OutcomeCancelled, EndedBy: engine.EndedByCaller}
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, recs) }); err != nil {
			t.Fatal(err)
		}
		path := "/api/reports/abandoned_calls/export?from=2026-12-03&to=2026-12-03&time_zone=UTC&format="
		if got := w.owner.do("GET", path+"csv", nil).header.Get("X-Report-Rows"); got != strconv.Itoa(n) {
			t.Errorf("the CSV holds %s rows, want %d", got, n)
		}
		pdf := w.owner.do("GET", path+"pdf", nil)
		if got := pdf.header.Get("X-Report-Rows"); got != strconv.Itoa(reports.PDFMax) {
			t.Errorf("the PDF holds %s rows, want %d", got, reports.PDFMax)
		}
	})
}

// An hourly report covers the hour before and one company. An hour without
// a call of that company sends nothing, the file names no help line, and
// the report stops once its owner may no longer run it.
func TestAnHourlyReportCoversItsHourAndItsCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		miraID := s.addUser(owner, "mira", sales, "manager")
		ctx := context.Background()
		if _, err := db.Exec(ctx, `UPDATE accounts SET email = 'mira@fernhill.example', time_zone = 'Asia/Kolkata' WHERE id = ?`, miraID); err != nil {
			t.Fatal(err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return access.SetMultiCompany(ctx, tx, true) }); err != nil {
			t.Fatal(err)
		}
		mira := s.login("mira", "mira-password", "192.0.2.21")
		raw := mira.do("POST", "/api/report-schedules", map[string]any{"name": "Given up", "report_id": "abandoned_calls", "format": "csv",
			"frequency": "hourly", "time_zone": "UTC", "department_id": sales, "recipient_ids": []string{miraID}}).want(t, 201, "create").data()["id"].(string)
		id, _ := strconv.ParseInt(raw, 10, 64)

		hour := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
		call := func(id, dept, number string, at time.Time) engine.CallRecord {
			return engine.CallRecord{ID: id, Direction: engine.DirectionOutbound, DepartmentID: dept, StartedAt: at, EndedAt: at.Add(time.Minute),
				From: engine.Party{Number: "301"}, To: engine.Party{Number: number}, Outcome: engine.OutcomeCancelled}
		}
		write := func(recs ...engine.CallRecord) {
			t.Helper()
			if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, recs) }); err != nil {
				t.Fatal(err)
			}
		}
		send := func() reports.ScheduleRun {
			t.Helper()
			sched, err := reports.GetSchedule(ctx, db, id)
			if err != nil {
				t.Fatal(err)
			}
			sc := &reports.Scheduler{DB: db, Mail: s.srv.deps.Mail, I18n: s.srv.deps.I18n, Now: func() time.Time { return hour.Add(time.Hour + 20*time.Second) }}
			run, err := sc.Send(ctx, sched, "schedule")
			if err != nil {
				t.Fatal(err)
			}
			return run
		}
		// Another company's call in the hour, and one of its own before and
		// after it
		write(call("other", main, "+493023125111", hour.Add(5*time.Minute)), call("before", sales, "+493023125112", hour.Add(-2*time.Minute)),
			call("after", sales, "+493023125113", hour.Add(time.Hour)))
		if run := send(); run.Status != reports.RunEmpty || run.RecipientCount != 0 {
			t.Errorf("an hour without a call of the company: %+v", run)
		}
		write(call("own", sales, "+493023125114", hour), call("help", sales, "116123", hour.Add(30*time.Minute)))
		run := send()
		if run.Status != reports.RunSent || run.RowCount != 2 || !run.PeriodFrom.Time.Equal(hour) || !run.PeriodTo.Time.Equal(hour.Add(time.Hour)) {
			t.Errorf("the run: %+v", run)
		}
		s.deliver()
		mails := fake.Wait(t, 1, 10*time.Second)
		if len(mails) != 1 {
			t.Fatalf("%d mails", len(mails))
		}
		// The file is named by the reader's clock: 10:00 UTC is 15:30 there
		if !strings.Contains(mails[0].Data, `filename="report-abandoned-calls-2026-12-09-1530.csv"`) {
			t.Errorf("the file's name: %.1500s", mails[0].Data)
		}
		file := csvOfMail(t, mails[0].Data)
		if !strings.Contains(file, "125114") || !strings.Contains(file, "Help line") || strings.Contains(file, "116123") ||
			strings.Contains(file, "125111") || strings.Contains(file, "125112") || strings.Contains(file, "125113") {
			t.Errorf("the file: %s", file)
		}
		if _, err := db.Exec(ctx, `UPDATE memberships SET role = 'user' WHERE account_id = ?`, miraID); err != nil {
			t.Fatal(err)
		}
		if run := send(); run.Status != reports.RunSkipped || run.Error != "owner_no_permission" {
			t.Errorf("the owner may no longer schedule reports: %+v", run)
		}
	})
}

// csvOfMail is the CSV file a mail carries.
func csvOfMail(t *testing.T, raw string) string {
	t.Helper()
	_, rest, ok := strings.Cut(raw, "Content-Type: text/csv")
	if !ok {
		t.Fatal("the mail carries no CSV file")
	}
	_, body, _ := strings.Cut(strings.ReplaceAll(rest, "\r\n", "\n"), "\n\n")
	body, _, _ = strings.Cut(body, "\n--")
	b, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(body, "\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Each call that ended is in one hourly report, and only one: those of the
// hours in which no mail could go out, more than a day of them, and a call that
// a restart cut off, whose hour was reported before the server knew its end.
func TestEveryEndedCallIsInOneHourlyReport(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		// The journal notes a late end by the real clock
		start := time.Now().UTC().Truncate(time.Hour)
		s.clock.Add(start.Add(10 * time.Minute).Sub(s.clock.Now()))
		owner := s.setup()
		main := defaultDepartment(t, owner)
		miraID := s.addUser(owner, "mira", main, "manager")
		ctx := context.Background()
		if _, err := db.Exec(ctx, `UPDATE accounts SET email = 'mira@fernhill.example' WHERE id = ?`, miraID); err != nil {
			t.Fatal(err)
		}
		mira := s.login("mira", "mira-password", "192.0.2.21")
		raw := mira.do("POST", "/api/report-schedules", map[string]any{"name": "Calls", "report_id": "calls_by_direction", "format": "csv",
			"frequency": "hourly", "time_zone": "UTC", "department_id": main, "recipient_ids": []string{miraID}}).want(t, 201, "create").data()["id"].(string)
		id, _ := strconv.ParseInt(raw, 10, 64)

		call := func(number string, at time.Time) engine.CallRecord {
			return engine.CallRecord{ID: number, Direction: engine.DirectionOutbound, DepartmentID: main, StartedAt: at, EndedAt: at.Add(time.Minute),
				From: engine.Party{Number: "301"}, To: engine.Party{Number: "+49302312" + number}, Outcome: engine.OutcomeCancelled}
		}
		write := func(recs ...engine.CallRecord) {
			t.Helper()
			if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, recs) }); err != nil {
				t.Fatal(err)
			}
		}
		now := start
		sc := &reports.Scheduler{DB: db, Mail: s.srv.deps.Mail, I18n: s.srv.deps.I18n, Now: func() time.Time { return now }}
		run := func(at time.Duration) reports.ScheduleRun {
			t.Helper()
			now = start.Add(at)
			if _, err := sc.RunDue(ctx); err != nil {
				t.Fatal(err)
			}
			runs, _, err := reports.ListRuns(ctx, db, id, 1, 0)
			if err != nil || len(runs) != 1 {
				t.Fatalf("runs %v: %v", runs, err)
			}
			return runs[0]
		}
		// The call was up two hours before the first report, when the server stopped
		cut := call("5110", start.Add(-2*time.Hour))
		cut.EndedAt, cut.Outcome = time.Time{}, ""
		write(cut, call("5111", start.Add(20*time.Minute)))
		if r := run(time.Hour + time.Minute); r.Status != reports.RunFailed || r.Error != "mail_not_configured" {
			t.Fatalf("without mail settings: %+v", r)
		}
		if _, err := calling.CloseInterrupted(ctx, db, start); err != nil {
			t.Fatal(err)
		}
		write(call("5112", start.Add(90*time.Minute)), call("5113", start.Add(29*time.Hour)), call("5114", start.Add(30*time.Hour)))
		configureMail(t, owner, fake)
		if r := run(30*time.Hour + time.Minute); r.Status != reports.RunSent || !r.PeriodFrom.Time.Equal(start) || !r.PeriodTo.Time.Equal(start.Add(30*time.Hour)) {
			t.Errorf("after 30 hours: %s %s, %v to %v", r.Status, r.Error, r.PeriodFrom.Time, r.PeriodTo.Time)
		}
		if r := run(31*time.Hour + time.Minute); r.Status != reports.RunSent {
			t.Errorf("the next hour: %+v", r)
		}
		s.deliver()
		mails := fake.Wait(t, 2, 10*time.Second)
		if len(mails) != 2 {
			t.Fatalf("%d mails", len(mails))
		}
		// Four of them in the one over 30 hours, the last in the hour after
		for i, want := range []string{"Outbound,4,", "Outbound,1,"} {
			if file := csvOfMail(t, mails[i].Data); !strings.Contains(file, want) {
				t.Errorf("report %d, want %s:\n%s", i+1, want, file)
			}
		}
	})
}

// Each recipient's mail stands for itself: when the report of one cannot be
// made, the others get theirs, the run, an event and the audit log name who got
// none, and nobody gets a call twice. When nobody could get one, the next run
// has these hours too, for seven days at most.
func TestOneRecipientsFailureHoldsNobodyUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		// A saved schedule takes its next hour from the real clock
		start := time.Now().UTC().Truncate(time.Hour)
		s.clock.Add(start.Add(10 * time.Minute).Sub(s.clock.Now()))
		owner := s.setup()
		configureMail(t, owner, fake)
		main := defaultDepartment(t, owner)
		mira, noah := s.addUser(owner, "mira", main, "manager"), s.addUser(owner, "noah", main, "manager")
		ctx := context.Background()
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := db.Exec(ctx, q, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(`UPDATE accounts SET email = 'mira@fernhill.example', language = 'en' WHERE id = ?`, mira)
		exec(`UPDATE accounts SET email = 'noah@fernhill.example', language = '' WHERE id = ?`, noah)
		schedule := func(frequency string) int64 {
			t.Helper()
			raw := owner.do("POST", "/api/report-schedules", map[string]any{"name": "Calls " + frequency, "report_id": "calls_by_direction", "format": "csv",
				"frequency": frequency, "time_zone": "UTC", "department_id": main, "recipient_ids": []string{mira, noah}}).want(t, 201, "create").data()["id"].(string)
			id, _ := strconv.ParseInt(raw, 10, 64)
			return id
		}
		hourly := schedule("hourly")
		call := func(id string, at time.Duration) {
			t.Helper()
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				return calling.WriteCalls(ctx, tx, []engine.CallRecord{{ID: id, Direction: engine.DirectionOutbound, DepartmentID: main, StartedAt: start.Add(at),
					EndedAt: start.Add(at + time.Minute), From: engine.Party{Number: "301"}, To: engine.Party{Number: "+493023125111"}, Outcome: engine.OutcomeCancelled}})
			}); err != nil {
				t.Fatal(err)
			}
		}
		// An account without a language asks for the server's: there the calls
		// cannot be read from then on, until the run is over
		now, breaks, away := start, false, false
		sc := &reports.Scheduler{DB: db, Mail: s.srv.deps.Mail, I18n: s.srv.deps.I18n, Now: func() time.Time { return now }, DefaultLanguage: func() string {
			if breaks && !away {
				exec(`ALTER TABLE calls RENAME TO calls_away`)
				away = true
			}
			return "en"
		}}
		after := func(id int64, send func() error) reports.ScheduleRun {
			t.Helper()
			err := send()
			if away {
				exec(`ALTER TABLE calls_away RENAME TO calls`)
				away = false
			}
			if err != nil {
				t.Fatal(err)
			}
			runs, _, err := reports.ListRuns(ctx, db, id, 1, 0)
			if err != nil || len(runs) != 1 {
				t.Fatalf("runs %v: %v", runs, err)
			}
			return runs[0]
		}
		run := func(at time.Duration, breaking bool) reports.ScheduleRun {
			t.Helper()
			now, breaks = start.Add(at), breaking
			return after(hourly, func() error { _, err := sc.RunDue(ctx); return err })
		}
		got := map[string][]string{}
		mails := 0
		// deliver waits for the mails up to now and keeps what each person got
		deliver := func(want int) {
			t.Helper()
			s.deliver()
			all := fake.Wait(t, want, 10*time.Second)
			if len(all) != want {
				t.Fatalf("%d mails, want %d", len(all), want)
			}
			for _, m := range all[mails:] {
				for _, who := range []string{"mira", "noah"} {
					if strings.Contains(m.Data, who+"@fernhill.example") {
						count, _, _ := strings.Cut(strings.SplitN(csvOfMail(t, m.Data), "Outbound,", 2)[1], ",")
						got[who] = append(got[who], count)
					}
				}
			}
			mails = want
		}

		call("one", 20*time.Minute)
		if r := run(time.Hour+time.Minute, true); r.Status != reports.RunSent || r.Error != "recipients_failed" || r.RecipientCount != 1 || len(r.FailedRecipients) != 1 || r.FailedRecipients[0] != "noah" {
			t.Fatalf("Noah's report failed: %s %s, %d mails, %v", r.Status, r.Error, r.RecipientCount, r.FailedRecipients)
		}
		deliver(1)
		for what, q := range map[string]string{"event": `SELECT details FROM event_log WHERE code = 'reports.recipients_failed'`, "audit entry": `SELECT details FROM audit_log WHERE action = 'report_schedule.sent' ORDER BY id DESC LIMIT 1`} {
			var text string
			if err := db.QueryRow(ctx, q).Scan(&text); err != nil || !strings.Contains(text, "noah") || strings.Contains(text, "mira") {
				t.Errorf("the %s says %s: %v", what, text, err)
			}
		}
		call("two", 80*time.Minute)
		if r := run(2*time.Hour+time.Minute, false); r.Status != reports.RunSent || r.Error != "" || len(r.FailedRecipients) != 0 {
			t.Fatalf("the next hour: %s %s %v", r.Status, r.Error, r.FailedRecipients)
		}
		deliver(3)
		if fmt.Sprint(got) != "map[mira:[1 1] noah:[1]]" {
			t.Errorf("the calls in their reports: %v", got)
		}

		// The others too: a daily one, and one sent by hand
		daily := schedule("daily")
		sched, err := reports.GetSchedule(ctx, db, daily)
		if err != nil {
			t.Fatal(err)
		}
		breaks = true
		if r := after(daily, func() error { _, err := sc.Send(ctx, sched, "manual"); return err }); r.Status != reports.RunSent || r.RecipientCount != 1 || len(r.FailedRecipients) != 1 {
			t.Errorf("a daily report by hand: %s, %d mails, %v", r.Status, r.RecipientCount, r.FailedRecipients)
		}
		deliver(4)
		exec(`UPDATE report_schedules SET enabled = 0 WHERE id = ?`, daily)

		// Nobody's can be made
		exec(`UPDATE accounts SET language = '' WHERE id = ?`, mira)
		call("three", 140*time.Minute)
		if r := run(3*time.Hour+time.Minute, true); r.Status != reports.RunFailed || r.Error != "report_failed" || len(r.FailedRecipients) != 2 {
			t.Errorf("nobody's report: %s %s %v", r.Status, r.Error, r.FailedRecipients)
		}
		if r := run(4*time.Hour+time.Minute, false); r.Status != reports.RunSent || !r.PeriodFrom.Time.Equal(start.Add(2*time.Hour)) {
			t.Errorf("the one after it: %s from %v", r.Status, r.PeriodFrom.Time)
		}
		run(5*time.Hour+time.Minute, true)
		run(300*time.Hour+time.Minute, true)
		if r := run(301*time.Hour+time.Minute, true); !r.PeriodFrom.Time.Equal(start.Add(132 * time.Hour)) {
			t.Errorf("after 12 days of failures the report begins at %v, want %v", r.PeriodFrom.Time, start.Add(132*time.Hour))
		}
	})
}
