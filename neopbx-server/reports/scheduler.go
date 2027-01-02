package reports

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Scheduler sends the scheduled reports that are due.
type Scheduler struct {
	DB   *store.DB
	Mail *pbxmail.Service
	I18n *i18n.Bundle
	// DefaultLanguage is the server's language for an account without one.
	DefaultLanguage func() string
	// Zone is the server's time zone.
	Zone func() *time.Location
	// PublicURL is the console's address for the link in the mail, "" for
	// none.
	PublicURL func(ctx context.Context) string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// The statuses of a run.
const (
	RunSent    = "sent"
	RunFailed  = "failed"
	RunSkipped = "skipped"
	// RunEmpty is an hourly run that sent nothing: nothing happened in its
	// hour.
	RunEmpty = "empty"
)

// CheckEvery is how often the scheduler looks for due reports.
const CheckEvery = 30 * time.Second

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Scheduler) zone() *time.Location {
	if s.Zone != nil {
		if z := s.Zone(); z != nil {
			return z
		}
	}
	return time.UTC
}

// Run sends due reports until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(CheckEvery)
	defer t.Stop()
	for {
		if _, err := s.RunDue(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("reports", "WARN: scheduled reports: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// settle is how long an hourly report waits after the full hour, so a call that
// ended right before it is in the journal. An end the journal takes later than
// that counts when it does (calls.end_noted_at).
const settle = 30 * time.Second

// stretch is what an hourly report covers: from the end of the one before, to a
// full hour. It is longer than an hour after the server was away or a run
// failed.
type stretch struct{ from, to time.Time }

// maxHeld is how far back the next hourly report begins after a run in which
// nobody could get one: a report that keeps failing does not grow for ever.
const maxHeld = 7 * 24 * time.Hour

// tryAgain is when a due report is tried again that could not be run at all,
// because the database did not answer.
const tryAgain = 5 * time.Minute

// RunDue sends every enabled schedule whose time has come and sets its
// next time. It returns how many it sent or tried.
func (s *Scheduler) RunDue(ctx context.Context) (int, error) {
	now := s.now()
	rows, err := s.DB.Query(ctx, `SELECT id FROM report_schedules WHERE enabled = 1 AND next_run_at IS NOT NULL AND next_run_at <= ?
		AND (frequency <> ? OR next_run_at <= ?) ORDER BY next_run_at, id LIMIT 100`, store.TimeValue(now), Hourly, store.TimeValue(now.Add(-settle)))
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		sched, err := GetSchedule(ctx, s.DB, id)
		if err != nil {
			continue
		}
		at, hours := now, stretch{}
		if sched.Frequency == Hourly {
			at = now.Add(-settle)
			_, end := RunHour(at, sched.Location(s.zone()))
			hours = stretch{sched.coveredUntil, end}
		}
		due := &dueRun{next: sched.NextRun(at, sched.Location(s.zone())), again: now.Add(tryAgain)}
		// Set first, so a report that cannot be run is not tried again every
		// half minute. The run sets its next time with its mails: without a
		// run, the report still comes
		if _, err := s.DB.Exec(ctx, `UPDATE report_schedules SET next_run_at = ?, last_run_at = ? WHERE id = ?`,
			store.TimeValue(due.again), store.TimeValue(now), id); err != nil {
			return 0, err
		}
		if sched.Frequency == Hourly && !hours.from.Before(hours.to) {
			if err := due.done(ctx, s.DB, id); err != nil {
				return 0, err
			}
			continue
		}
		if _, err := s.send(ctx, sched, "schedule", due, hours); err != nil {
			logging.Logf("reports", "WARN: scheduled report %d: %v", id, err)
		}
	}
	return len(ids), nil
}

// dueRun is the run of a schedule whose time has come.
type dueRun struct{ next, again time.Time }

// done sets the schedule's next time, unless a save has set another one
// since.
func (d *dueRun) done(ctx context.Context, q store.Querier, id int64) error {
	_, err := q.Exec(ctx, `UPDATE report_schedules SET next_run_at = ? WHERE id = ? AND next_run_at = ?`,
		store.TimeValue(d.next), id, store.TimeValue(d.again))
	return err
}

// recipientAccount is what a mail to a recipient needs.
type recipientAccount struct {
	id                                int64
	email, language, timeZone, name   string
	formats, clock, status, firstName string
}

// Send runs a schedule now for each recipient and queues the mails, and
// records the run. kind is "schedule" or "manual". The run's error is a
// code: owner_gone, owner_no_permission, mail_not_configured,
// no_recipients, report_failed, and recipients_failed for one that was sent,
// though not to everybody (ScheduleRun.FailedRecipients).
func (s *Scheduler) Send(ctx context.Context, sched Schedule, kind string) (ScheduleRun, error) {
	var hours stretch
	if sched.Frequency == Hourly {
		hours.from, hours.to = RunHour(s.now(), sched.Location(s.zone()))
	}
	return s.send(ctx, sched, kind, nil, hours)
}

// send is Send with the hours an hourly report covers, and with the next time
// of a run that is due. An error says that nothing was sent or recorded.
func (s *Scheduler) send(ctx context.Context, sched Schedule, kind string, due *dueRun, hours stretch) (ScheduleRun, error) {
	now := s.now()
	run := ScheduleRun{ScheduleID: sched.ID, Kind: kind, Status: RunSent, FailedRecipients: []string{}}
	first, last := sched.RunPeriod(now, sched.Location(s.zone()))
	run.PeriodFrom.Time, run.PeriodTo.Time = first, last.AddDate(0, 0, 1)
	if sched.Frequency == Hourly {
		run.PeriodFrom.Time, run.PeriodTo.Time = hours.from, hours.to
	}
	def, ok := Get(sched.ReportID)
	fail := func(status, code string) {
		run.Status, run.Error = status, code
	}
	var scope access.Scope
	owner, _ := strconv.ParseInt(sched.OwnerID, 10, 64)
	switch {
	case !ok:
		fail(RunFailed, "report_not_found")
	case owner == 0:
		fail(RunSkipped, "owner_gone")
	default:
		g, err := access.Load(ctx, s.DB, owner)
		if errors.Is(err, access.ErrNoAccount) {
			fail(RunSkipped, "owner_gone")
			break
		}
		if err != nil {
			return run, err
		}
		scope = g.Scope(def.ScopePermission())
		// In multi-company mode the report stays in the schedule's
		// company, also for an owner who reaches every company.
		multi, err := access.MultiCompany(ctx, s.DB)
		if err != nil {
			return run, err
		}
		if multi {
			if scope.Contains(sched.DepartmentID) {
				scope = access.Scope{IDs: []int64{sched.DepartmentID}}
			} else {
				scope = access.Scope{}
			}
		}
		if !g.Has("report.view") || !g.Has("report.schedule") || scope.None() {
			fail(RunSkipped, "owner_no_permission")
		}
	}
	var accounts []recipientAccount
	if run.Status == RunSent {
		var err error
		if accounts, err = s.recipients(ctx, sched); err != nil {
			return run, err
		}
		if len(accounts) == 0 {
			fail(RunSkipped, "no_recipients")
		}
	}
	if run.Status == RunSent && s.Mail != nil {
		if _, ready, err := s.Mail.Ready(ctx, nil); err != nil || !ready {
			fail(RunFailed, "mail_not_configured")
		}
	} else if run.Status == RunSent {
		fail(RunFailed, "mail_not_configured")
	}
	// Each recipient's mail stands for itself: what is wrong with one report
	// holds nobody else's up
	type letter struct {
		mail pbxmail.Mail
		name string
	}
	var mails []letter
	if run.Status == RunSent {
		for _, a := range accounts {
			m, rows, empty, err := s.render(ctx, sched, def, scope, a, now, hours)
			if err != nil {
				logging.Logf("reports", "WARN: scheduled report %d for account %d: %v", sched.ID, a.id, err)
				run.FailedRecipients = append(run.FailedRecipients, a.name)
				continue
			}
			if empty && sched.Frequency == Hourly && kind == "schedule" {
				// The same for all: nobody misses anything
				run.Status, run.FailedRecipients = RunEmpty, []string{}
				break
			}
			run.RowCount = max(run.RowCount, rows)
			mails = append(mails, letter{m, a.name})
		}
		if run.Status == RunSent && len(mails) == 0 {
			fail(RunFailed, "report_failed")
		}
	}
	err := s.DB.InTx(ctx, func(tx *store.Tx) error {
		for _, m := range mails {
			if err := s.Mail.Enqueue(ctx, tx, m.mail); err != nil {
				if errors.Is(err, pbxmail.ErrAddress) {
					run.FailedRecipients = append(run.FailedRecipients, m.name)
					continue
				}
				return err
			}
			run.RecipientCount++
		}
		if run.Status == RunSent && run.RecipientCount == 0 {
			run.Status, run.Error = RunSkipped, "no_recipients"
		} else if run.Status == RunSent && len(run.FailedRecipients) > 0 {
			run.Error = "recipients_failed"
		}
		if due != nil {
			if err := due.done(ctx, tx, sched.ID); err != nil {
				return err
			}
		}
		if sched.Frequency == Hourly && kind == "schedule" {
			// With the mails, so nobody gets a call twice. Once somebody got
			// theirs the next one begins here for all, and the run names who
			// missed these hours. When nobody did, the next one has them too
			until := hours.to
			if run.Status == RunFailed {
				if until = hours.from; until.Before(hours.to.Add(-maxHeld)) {
					until = hours.to.Add(-maxHeld)
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE report_schedules SET covered_until = ? WHERE id = ?`, store.TimeValue(until), sched.ID); err != nil {
				return err
			}
		}
		failed, err := json.Marshal(run.FailedRecipients)
		if err != nil {
			return err
		}
		finished := s.now()
		id, err := tx.Insert(ctx, `INSERT INTO report_runs (schedule_id, kind, status, period_from, period_to, row_count, recipient_count, error,
			failed_recipients, started_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, sched.ID, kind, run.Status, store.TimeValue(run.PeriodFrom.Time),
			store.TimeValue(run.PeriodTo.Time), run.RowCount, run.RecipientCount, run.Error, string(failed), store.TimeValue(now), store.TimeValue(finished))
		if err != nil {
			return err
		}
		run.ID = id
		run.StartedAt = httpx.Time{Time: now}
		done := httpx.Time{Time: finished}
		run.FinishedAt = &done
		if run.Status == RunEmpty {
			// Nothing went out: the run history says so, the audit log
			// needs no entry an hour
			return nil
		}
		return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "report_schedule.sent",
			TargetType: "report_schedule", TargetID: strconv.FormatInt(sched.ID, 10), DepartmentID: sched.DepartmentID,
			Details: map[string]any{"kind": kind, "status": run.Status, "error": run.Error, "recipients": run.RecipientCount, "failed_recipients": run.FailedRecipients, "rows": run.RowCount,
				"report_id": sched.ReportID, "name": sched.Name, "format": sched.Format, "run_id": strconv.FormatInt(id, 10),
				"period_from": httpx.ISOTime(run.PeriodFrom.Time), "period_to": httpx.ISOTime(run.PeriodTo.Time)}})
	})
	if err != nil {
		return run, err
	}
	if len(mails) > 0 && s.Mail != nil {
		s.Mail.Wake()
	}
	if run.Error == "recipients_failed" {
		zone := sched.Location(s.zone())
		if err := eventlog.Write(ctx, s.DB, eventlog.CodeReportRecipientsFail, map[string]string{"name": sched.Name, "people": strings.Join(run.FailedRecipients, ", "),
			"from": run.PeriodFrom.Time.In(zone).Format("2006-01-02 15:04"), "to": run.PeriodTo.Time.In(zone).Format("2006-01-02 15:04"),
			"schedule_id": strconv.FormatInt(sched.ID, 10)}, s.now()); err != nil {
			logging.Logf("reports", "WARN: event of scheduled report %d: %v", sched.ID, err)
		}
	}
	if run.Status == RunFailed {
		if err := eventlog.Write(ctx, s.DB, eventlog.CodeScheduledReportFails, map[string]string{"name": sched.Name, "error": run.Error,
			"schedule_id": strconv.FormatInt(sched.ID, 10)}, s.now()); err != nil {
			logging.Logf("reports", "WARN: event of scheduled report %d: %v", sched.ID, err)
		}
	}
	return run, nil
}

// recipients reads the active accounts with an address a schedule goes to,
// in multi-company mode those of the schedule's company (#766).
func (s *Scheduler) recipients(ctx context.Context, sched Schedule) ([]recipientAccount, error) {
	rows, err := s.DB.Query(ctx, `SELECT a.id, a.email, a.language, a.time_zone, a.first_name, a.last_name, a.username, a.formats, a.clock, a.status
		FROM report_schedule_recipients r JOIN accounts a ON a.id = r.account_id
		WHERE r.schedule_id = ? AND `+access.AccountInCompanySQL("a.id", "?")+` ORDER BY a.id`, sched.ID, sched.DepartmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recipientAccount
	for rows.Next() {
		var a recipientAccount
		var last, username string
		if err := rows.Scan(&a.id, &a.email, &a.language, &a.timeZone, &a.firstName, &last, &username, &a.formats, &a.clock, &a.status); err != nil {
			return nil, err
		}
		a.name = displayName(a.firstName, last, username)
		if a.status != access.StatusActive || strings.TrimSpace(a.email) == "" {
			continue
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// render runs the report for one recipient, in their time zone and
// language, and writes the mail with the file. empty says that nothing
// happened in the period.
func (s *Scheduler) render(ctx context.Context, sched Schedule, def *Definition, scope access.Scope, a recipientAccount, now time.Time, hours stretch) (mail pbxmail.Mail, count int, empty bool, err error) {
	lang := a.language
	if lang == "" || s.I18n == nil || !s.I18n.Has(lang) {
		lang = i18n.Fallback
		if s.DefaultLanguage != nil {
			if d := s.DefaultLanguage(); d != "" && s.I18n != nil && s.I18n.Has(d) {
				lang = d
			}
		}
	}
	loc := s.zone()
	if a.timeZone != "" {
		if l, err := LoadLocation(a.timeZone); err == nil {
			loc = l
		}
	}
	first, last := sched.RunPeriod(now, loc)
	vals := map[string]string{}
	for k, v := range sched.Params {
		vals[k] = v
	}
	vals[string(ParamFrom)], vals[string(ParamTo)] = first.Format("2006-01-02"), last.Format("2006-01-02")
	vals[string(ParamTimeZone)] = loc.String()
	p, err := Parse(def, func(k string) string { return vals[k] }, now, loc)
	if err != nil {
		return pbxmail.Mail{}, 0, false, err
	}
	if sched.Frequency == Hourly {
		p = p.Within(hours.from, hours.to)
	}
	res, err := Run(ctx, s.DB, def, p, scope, MaxRows(sched.Format), 0, now)
	if err != nil {
		return pbxmail.Mail{}, 0, false, err
	}
	t := func(key string, vars i18n.Vars) string {
		if s.I18n == nil {
			return key
		}
		return s.I18n.T(lang, key, vars)
	}
	x := Texts{T: t, H: humanize.ForAccount(humanize.Account{Language: lang, Zone: loc, Formats: a.formats, Clock: a.clock}), Lang: lang, RTL: isRTL(lang)}
	name := sched.Name
	period := x.Period(p)
	var file pbxmail.Attachment
	stem := exportfile.PeriodName("report-"+strings.ReplaceAll(def.ID, "_", "-"), sched.Format, first, last, loc)
	if sched.Frequency == Hourly {
		// Each with a name of its own
		stem = exportfile.HourName("report-"+strings.ReplaceAll(def.ID, "_", "-"), sched.Format, p.From())
	}
	switch sched.Format {
	case FormatPDF:
		body, err := x.PDF(res, x.Filters(def, p, nil), now)
		if err != nil {
			return pbxmail.Mail{}, 0, false, err
		}
		file = pbxmail.Attachment{Name: stem, ContentType: "application/pdf", Data: body}
	default:
		body, err := x.CSV(res)
		if err != nil {
			return pbxmail.Mail{}, 0, false, err
		}
		file = pbxmail.Attachment{Name: stem, ContentType: "text/csv", Data: body}
	}
	subject := t("server.reports.mail.subject", i18n.Vars{"name": name, "period": period})
	c := brandmail.Content{Lang: lang, RTL: x.RTL,
		Heading:  subject,
		Greeting: t("server.mail.greeting", i18n.Vars{"name": a.name}),
		Paragraphs: []string{t("server.reports.mail.lead", i18n.Vars{"report": x.Name(def), "period": period,
			"file": strings.ToUpper(sched.Format)})},
		Facts: []brandmail.Fact{
			{Label: t("server.reports.mail.fact_report", nil), Value: x.Name(def)},
			{Label: t("server.reports.mail.fact_period", nil), Value: period},
			{Label: t("server.reports.mail.fact_rows", nil), Value: x.H.Int(int64(res.Total))},
			{Label: t("server.reports.mail.fact_owner", nil), Value: sched.OwnerName},
		},
		Footer: []string{t("server.reports.mail.why", nil), t("server.mail.footer_auto", nil)},
	}
	if res.Total > len(res.Rows) {
		c.Note = []string{t("server.reports.mail.cut", i18n.Vars{"count": x.H.Int(int64(len(res.Rows)))})}
	}
	if s.PublicURL != nil {
		if u := strings.TrimRight(s.PublicURL(ctx), "/"); u != "" {
			c.Button, c.URL, c.LinkHint = t("server.reports.mail.open", nil), u+"/supervisor/reports?schedule="+strconv.FormatInt(sched.ID, 10), t("server.mail.link_hint", nil)
		}
	}
	c.Preheader = c.Paragraphs[0]
	text, html, err := brandmail.Render(c)
	if err != nil {
		return pbxmail.Mail{}, 0, false, err
	}
	return pbxmail.Mail{Kind: "scheduled_report", AccountID: a.id, To: strings.TrimSpace(a.email), Lang: lang, Subject: subject,
		Text: text, HTML: html, Attachments: []pbxmail.Attachment{file}}, len(res.Rows), res.empty(), nil
}

// isRTL reports a language read right to left.
func isRTL(code string) bool {
	for _, l := range i18n.Languages {
		if l.Code == code {
			return l.RTL
		}
	}
	return false
}
