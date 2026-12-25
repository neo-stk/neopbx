package reports

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A schedule mails a report with its parameters hourly, daily, weekly or monthly
// to accounts, each in their own language and time zone, as a CSV or PDF
// file through the mail queue.

// The frequencies of a schedule.
const (
	Hourly  = "hourly"
	Daily   = "daily"
	Weekly  = "weekly"
	Monthly = "monthly"
)

// The formats of a scheduled report.
const (
	FormatCSV = "csv"
	FormatPDF = "pdf"
)

// Recipient is an account a scheduled report goes to.
type Recipient struct {
	AccountID int64  `json:"account_id,string"`
	Name      string `json:"name"`
	Email     string `json:"email"`
}

// Schedule is a report sent on a schedule.
type Schedule struct {
	ID           int64             `json:"id,string"`
	DepartmentID int64             `json:"department_id,string"`
	OwnerID      string            `json:"owner_id"`
	OwnerName    string            `json:"owner_name"`
	Name         string            `json:"name"`
	ReportID     string            `json:"report_id"`
	Params       map[string]string `json:"params"`
	Format       string            `json:"format"`
	Frequency    string            `json:"frequency"`
	Hour         int               `json:"hour"`
	Weekday      int               `json:"weekday"`
	MonthDay     int               `json:"month_day"`
	TimeZone     string            `json:"time_zone"`
	Enabled      bool              `json:"enabled"`
	Recipients   []Recipient       `json:"recipients"`
	NextRunAt    *httpx.Time       `json:"next_run_at"`
	LastRunAt    *httpx.Time       `json:"last_run_at"`
	LastStatus   string            `json:"last_status"`
	CreatedAt    httpx.Time        `json:"created_at"`
	UpdatedAt    httpx.Time        `json:"updated_at"`

	// coveredUntil is where the next hourly report begins.
	coveredUntil time.Time
}

// ScheduleRun is one run of a schedule.
type ScheduleRun struct {
	ID             int64      `json:"id,string"`
	ScheduleID     int64      `json:"schedule_id,string"`
	Kind           string     `json:"kind"`
	Status         string     `json:"status"`
	PeriodFrom     httpx.Time `json:"period_from"`
	PeriodTo       httpx.Time `json:"period_to"`
	RowCount       int        `json:"row_count"`
	RecipientCount int        `json:"recipient_count"`
	Error          string     `json:"error"`
	// FailedRecipients are the names of those whose report could not be made or
	// sent: they do not get this period again.
	FailedRecipients []string    `json:"failed_recipients"`
	StartedAt        httpx.Time  `json:"started_at"`
	FinishedAt       *httpx.Time `json:"finished_at"`
}

// ScheduleError is a schedule that does not check out: Field names the
// member, Code the answer's code.
type ScheduleError struct {
	Field string
	Code  string
}

func (e *ScheduleError) Error() string { return "reports: schedule " + e.Field + ": " + e.Code }

// ErrScheduleNotFound is a schedule nobody has.
var ErrScheduleNotFound = errors.New("reports: no such schedule")

// MaxRecipients bounds the recipients of a schedule.
const MaxRecipients = 50

// An hourly report is a mail to every recipient 24 times a day, so it is
// held shorter: HourlyMaxRecipients recipients each, HourlyMaxPerDepartment
// enabled ones in a department, and an hour in which nothing happened sends
// no mail (RunEmpty).
const (
	HourlyMaxRecipients    = 10
	HourlyMaxPerDepartment = 5
)

// Check checks a schedule's own fields and fills its defaults. It does not
// check the recipients' accounts or the report's parameters.
func (s *Schedule) Check() error {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || len([]rune(s.Name)) > 120 {
		return &ScheduleError{"name", "report_schedule_name_invalid"}
	}
	if _, ok := Get(s.ReportID); !ok {
		return &ScheduleError{"report_id", "report_not_found"}
	}
	if s.Format == "" {
		s.Format = FormatCSV
	}
	if s.Format != FormatCSV && s.Format != FormatPDF {
		return &ScheduleError{"format", "report_schedule_invalid"}
	}
	switch s.Frequency {
	case Hourly, Daily, Weekly, Monthly:
	default:
		return &ScheduleError{"frequency", "report_schedule_invalid"}
	}
	if s.Hour < 0 || s.Hour > 23 {
		return &ScheduleError{"hour", "report_schedule_invalid"}
	}
	if s.Weekday == 0 {
		s.Weekday = 1
	}
	if s.Weekday < 1 || s.Weekday > 7 {
		return &ScheduleError{"weekday", "report_schedule_invalid"}
	}
	if s.MonthDay == 0 {
		s.MonthDay = 1
	}
	if s.MonthDay < 1 || s.MonthDay > 28 {
		return &ScheduleError{"month_day", "report_schedule_invalid"}
	}
	if s.TimeZone != "" {
		if _, err := LoadLocation(s.TimeZone); err != nil {
			return &ScheduleError{"time_zone", "time_zone_invalid"}
		}
	}
	if len(s.Recipients) == 0 || len(s.Recipients) > MaxRecipients {
		return &ScheduleError{"recipients", "report_schedule_recipients_invalid"}
	}
	if s.Frequency == Hourly && len(s.Recipients) > HourlyMaxRecipients {
		return &ScheduleError{"recipients", "report_schedule_hourly_recipients"}
	}
	if s.Params == nil {
		s.Params = map[string]string{}
	}
	for k := range s.Params {
		if k == string(ParamFrom) || k == string(ParamTo) || k == string(ParamTimeZone) {
			delete(s.Params, k)
		}
	}
	return nil
}

// Location is the time zone the schedule sends in, def when it names
// none.
func (s *Schedule) Location(def *time.Location) *time.Location {
	if s.TimeZone != "" {
		if l, err := LoadLocation(s.TimeZone); err == nil {
			return l
		}
	}
	if def == nil {
		return time.UTC
	}
	return def
}

// NextRun is the first time after now the schedule sends: at every full
// hour of its time zone, at Hour every day, on Weekday (1 Monday) every week, on MonthDay every
// month.
func (s *Schedule) NextRun(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, s.Hour, 0, 0, 0, loc) }
	switch s.Frequency {
	case Hourly:
		return hourOf(local).Add(time.Hour)
	case Weekly:
		t := at(local.Year(), local.Month(), local.Day())
		for i := 0; i < 8; i++ {
			c := t.AddDate(0, 0, i)
			if int(c.Weekday()+6)%7+1 == s.Weekday && c.After(now) {
				return c
			}
		}
	case Monthly:
		t := at(local.Year(), local.Month(), s.MonthDay)
		if !t.After(now) {
			t = at(local.Year(), local.Month()+1, s.MonthDay)
		}
		return t
	default:
		t := at(local.Year(), local.Month(), local.Day())
		if !t.After(now) {
			t = at(local.Year(), local.Month(), local.Day()+1)
		}
		return t
	}
	return at(local.Year(), local.Month(), local.Day()+1)
}

// hourOf is the start of the hour t is in, by the clock of its time zone.
func hourOf(t time.Time) time.Time {
	return t.Add(-time.Duration(t.Minute())*time.Minute - time.Duration(t.Second())*time.Second - time.Duration(t.Nanosecond()))
}

// RunHour is the hour a run of an hourly schedule at now covers: the full
// one before it, by the clock of the schedule's time zone. It is the same
// hour for every recipient.
func RunHour(now time.Time, loc *time.Location) (start, end time.Time) {
	end = hourOf(now.In(loc))
	return end.Add(-time.Hour), end
}

// RunPeriod is the period in days a run at now covers in a reader's time zone:
// the day before for a daily report, the week before (Monday to Sunday)
// for a weekly one, the month before for a monthly one.
func (s *Schedule) RunPeriod(now time.Time, loc *time.Location) (first, last time.Time) {
	today := day(now.In(loc))
	switch s.Frequency {
	case Weekly:
		monday := today.AddDate(0, 0, -(int(today.Weekday()+6) % 7))
		return monday.AddDate(0, 0, -7), monday.AddDate(0, 0, -1)
	case Monthly:
		start := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, loc)
		return start.AddDate(0, -1, 0), start.AddDate(0, 0, -1)
	}
	return today.AddDate(0, 0, -1), today.AddDate(0, 0, -1)
}

const scheduleColumns = `s.id, s.department_id, s.account_id, COALESCE(a.first_name, ''), COALESCE(a.last_name, ''), COALESCE(a.username, ''),
	s.name, s.report_id, s.params, s.format, s.frequency, s.hour, s.weekday, s.month_day, s.time_zone, s.enabled,
	s.next_run_at, s.last_run_at, s.created_at, s.updated_at, s.covered_until,
	COALESCE((SELECT r.status FROM report_runs r WHERE r.schedule_id = s.id ORDER BY r.started_at DESC, r.id DESC LIMIT 1), '')`

func scanSchedule(sc interface{ Scan(...any) error }) (Schedule, error) {
	var s Schedule
	var owner sql.NullInt64
	var first, last, username, params string
	var enabled int
	var next, lastRun, covered sql.Null[httpx.Time]
	err := sc.Scan(&s.ID, &s.DepartmentID, &owner, &first, &last, &username, &s.Name, &s.ReportID, &params, &s.Format,
		&s.Frequency, &s.Hour, &s.Weekday, &s.MonthDay, &s.TimeZone, &enabled, &next, &lastRun, &s.CreatedAt, &s.UpdatedAt, &covered, &s.LastStatus)
	if err != nil {
		return s, err
	}
	if owner.Valid {
		s.OwnerID = strconv.FormatInt(owner.Int64, 10)
		s.OwnerName = displayName(first, last, username)
	}
	s.Enabled = enabled == 1
	if next.Valid {
		t := next.V
		s.NextRunAt = &t
		s.coveredUntil = t.Time.Add(-time.Hour)
	}
	if covered.Valid {
		s.coveredUntil = covered.V.Time
	}
	if lastRun.Valid {
		t := lastRun.V
		s.LastRunAt = &t
	}
	s.Params = map[string]string{}
	_ = json.Unmarshal([]byte(params), &s.Params)
	s.Recipients = []Recipient{}
	return s, nil
}

func displayName(first, last, username string) string {
	if n := strings.TrimSpace(first + " " + last); n != "" {
		return n
	}
	return username
}

// ListSchedules lists the schedules of the departments in scopeSQL (a
// condition on s.department_id), newest first.
func ListSchedules(ctx context.Context, q store.Querier, scopeSQL string, scopeArgs []any, limit, offset int) ([]Schedule, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM report_schedules s WHERE `+scopeSQL, scopeArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+scheduleColumns+` FROM report_schedules s LEFT JOIN accounts a ON a.id = s.account_id
		WHERE `+scopeSQL+` ORDER BY s.name, s.id LIMIT ? OFFSET ?`, append(scopeArgs, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	var out []Schedule
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	for i := range out {
		if out[i].Recipients, err = recipients(ctx, q, out[i].ID); err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

// GetSchedule reads one schedule.
func GetSchedule(ctx context.Context, q store.Querier, id int64) (Schedule, error) {
	s, err := scanSchedule(q.QueryRow(ctx, `SELECT `+scheduleColumns+` FROM report_schedules s LEFT JOIN accounts a ON a.id = s.account_id
		WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrScheduleNotFound
	}
	if err != nil {
		return s, err
	}
	s.Recipients, err = recipients(ctx, q, id)
	return s, err
}

func recipients(ctx context.Context, q store.Querier, id int64) ([]Recipient, error) {
	rows, err := q.Query(ctx, `SELECT a.id, a.first_name, a.last_name, a.username, a.email FROM report_schedule_recipients r
		JOIN accounts a ON a.id = r.account_id WHERE r.schedule_id = ? ORDER BY a.username`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Recipient{}
	for rows.Next() {
		var r Recipient
		var first, last, username string
		if err := rows.Scan(&r.AccountID, &first, &last, &username, &r.Email); err != nil {
			return nil, err
		}
		r.Name = displayName(first, last, username)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveSchedule writes a new schedule (ID 0) or changes one, with its
// recipients and its next run, in tx. It returns the id.
func SaveSchedule(ctx context.Context, tx *store.Tx, s Schedule, owner int64, now time.Time, loc *time.Location) (int64, error) {
	params, err := json.Marshal(s.Params)
	if err != nil {
		return 0, err
	}
	var next, covered any
	// The reports move covered_until on. Only a new one, one switched on and one
	// that becomes hourly set it here
	keep := false
	if s.Enabled {
		at := s.NextRun(now, s.Location(loc))
		if s.Frequency == Hourly {
			from := at.Add(-time.Hour)
			if s.ID != 0 {
				// A change leaves no call out and counts none twice
				was, err := GetSchedule(ctx, tx, s.ID)
				if err != nil {
					return 0, err
				}
				if was.Enabled && was.Frequency == Hourly && !was.coveredUntil.IsZero() {
					from, keep = was.coveredUntil, true
					if was.NextRunAt != nil && was.NextRunAt.Time.Before(at) {
						at = was.NextRunAt.Time
					}
				}
			}
			covered = store.TimeValue(from)
		}
		next = store.TimeValue(at)
	}
	ts := store.TimeValue(now)
	if s.Frequency == Hourly && s.Enabled {
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM report_schedules WHERE frequency = ? AND enabled = 1 AND department_id = ? AND id <> ?`,
			Hourly, s.DepartmentID, s.ID).Scan(&n); err != nil {
			return 0, err
		}
		if n >= HourlyMaxPerDepartment {
			return 0, &ScheduleError{"frequency", "report_schedule_hourly_limit"}
		}
	}
	if s.ID == 0 {
		s.ID, err = tx.Insert(ctx, `INSERT INTO report_schedules (department_id, account_id, name, report_id, params, format, frequency, hour,
			weekday, month_day, time_zone, enabled, next_run_at, covered_until, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.DepartmentID, owner, s.Name, s.ReportID, string(params), s.Format, s.Frequency, s.Hour, s.Weekday, s.MonthDay, s.TimeZone,
			boolInt(s.Enabled), next, covered, ts, ts)
		if err != nil {
			return 0, err
		}
	} else {
		until := "?"
		if keep {
			// NULL is the hour before next_run_at, which this save may change
			until = "COALESCE(covered_until, ?)"
		}
		res, err := tx.Exec(ctx, `UPDATE report_schedules SET department_id = ?, account_id = ?, name = ?, report_id = ?, params = ?, format = ?,
			frequency = ?, hour = ?, weekday = ?, month_day = ?, time_zone = ?, enabled = ?, next_run_at = ?, covered_until = `+until+`, updated_at = ? WHERE id = ?`,
			s.DepartmentID, owner, s.Name, s.ReportID, string(params), s.Format, s.Frequency, s.Hour, s.Weekday, s.MonthDay, s.TimeZone,
			boolInt(s.Enabled), next, covered, ts, s.ID)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return 0, ErrScheduleNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM report_schedule_recipients WHERE schedule_id = ?`, s.ID); err != nil {
			return 0, err
		}
	}
	for _, r := range s.Recipients {
		if _, err := tx.Exec(ctx, `INSERT INTO report_schedule_recipients (schedule_id, account_id) VALUES (?, ?)`, s.ID, r.AccountID); err != nil {
			return 0, err
		}
	}
	return s.ID, nil
}

// DeleteSchedule deletes a schedule with its recipients and runs.
func DeleteSchedule(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM report_schedules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrScheduleNotFound
	}
	return nil
}

// ListRuns lists a schedule's runs, newest first.
// A schedule is sent by hand at most ManualSendMax times in
// ManualSendWindow, so nobody can keep filling the mail queue with it.
const (
	ManualSendMax    = 3
	ManualSendWindow = 10 * time.Minute
)

// ManualSendWait is how long the schedule has to wait before it may be
// sent by hand again: 0 when it may now.
func ManualSendWait(ctx context.Context, q store.Querier, schedule int64, now time.Time) (time.Duration, error) {
	rows, err := q.Query(ctx, `SELECT started_at FROM report_runs WHERE schedule_id = ? AND kind = 'manual' AND started_at > ?
		ORDER BY started_at DESC LIMIT ?`, schedule, store.TimeValue(now.Add(-ManualSendWindow)), ManualSendMax)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var started []httpx.Time
	for rows.Next() {
		var t httpx.Time
		if err := rows.Scan(&t); err != nil {
			return 0, err
		}
		started = append(started, t)
	}
	if err := rows.Err(); err != nil || len(started) < ManualSendMax {
		return 0, err
	}
	return max(started[len(started)-1].Add(ManualSendWindow).Sub(now), time.Second), nil
}

func ListRuns(ctx context.Context, q store.Querier, schedule int64, limit, offset int) ([]ScheduleRun, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM report_runs WHERE schedule_id = ?`, schedule).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT id, schedule_id, kind, status, period_from, period_to, row_count, recipient_count, error, failed_recipients, started_at, finished_at
		FROM report_runs WHERE schedule_id = ? ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?`, schedule, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ScheduleRun{}
	for rows.Next() {
		var r ScheduleRun
		var finished sql.Null[httpx.Time]
		var failed string
		if err := rows.Scan(&r.ID, &r.ScheduleID, &r.Kind, &r.Status, &r.PeriodFrom, &r.PeriodTo, &r.RowCount, &r.RecipientCount,
			&r.Error, &failed, &r.StartedAt, &finished); err != nil {
			return nil, 0, err
		}
		if json.Unmarshal([]byte(failed), &r.FailedRecipients) != nil || r.FailedRecipients == nil {
			r.FailedRecipients = []string{}
		}
		if finished.Valid {
			t := finished.V
			r.FinishedAt = &t
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// RunsRetention is how long the run history keeps a run.
const RunsRetention = 400 * 24 * time.Hour

func (r ScheduleRun) String() string {
	return fmt.Sprintf("run %d of schedule %d: %s", r.ID, r.ScheduleID, r.Status)
}
